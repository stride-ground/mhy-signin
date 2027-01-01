package sched

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func seedRotationStateForTest(t *testing.T, db *store.DB, state egressRotationState) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := saveRotationStateTx(tx, state); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func loadRotationStateForTest(t *testing.T, db *store.DB) egressRotationState {
	t.Helper()
	raw, err := db.GetRuntimeState(store.RuntimeStateEgressOrder)
	if errors.Is(err, store.ErrNotFound) || raw == "" {
		return emptyRotationState()
	}
	if err != nil {
		t.Fatal(err)
	}
	state := emptyRotationState()
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func insertExperimentJobForTest(t *testing.T, db *store.DB, accountID int64, day string, position int, runID int64, status string) store.ScheduleJob {
	t.Helper()
	job := store.ScheduleJob{
		JobDate: day, Wave: "first", AccountID: accountID, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: status, RunID: runID,
		ScheduleMode: egress.ModeEgressGapV1, EgressGroupType: egress.GroupTypeProxy, EgressGroupKey: "label:regression-group",
		EgressScope: netproxy.KindBBS, EgressGroupPosition: position, EgressGapMinutes: 60, EgressJitterSeconds: 20,
	}
	id, created, err := db.InsertScheduleJob(job)
	if err != nil || !created {
		t.Fatalf("insert experiment job id=%d created=%v err=%v", id, created, err)
	}
	job.ID = id
	return job
}

func TestRotationReconcileMemberChangesAndDeterministicOrder(t *testing.T) {
	key := "label:member-reconcile"
	state := emptyRotationState()
	state.Groups[key] = &rotationGroupState{Bucket1: []int64{1, 2}, Bucket2: []int64{3}, Cycle: 2}
	state.Groups["obsolete"] = &rotationGroupState{Bucket1: []int64{9}}
	summaries := map[string]egress.GroupSummary{key: {GroupType: egress.GroupTypeProxy, GroupKey: key, AccountIDs: []int64{2, 3, 4}}}

	reconciled := reconcileRotationState(state, summaries)
	if _, exists := reconciled.Groups["obsolete"]; exists {
		t.Fatalf("obsolete group was not removed: %#v", reconciled.Groups)
	}
	group := reconciled.Groups[key]
	if group == nil {
		t.Fatal("target group missing after reconcile")
	}
	if !reflect.DeepEqual(group.Bucket1, []int64{2, 4}) || !reflect.DeepEqual(group.Bucket2, []int64{3}) || group.Cycle != 2 {
		t.Fatalf("member reconcile mismatch: %#v", group)
	}
	day := "2026-12-07"
	first := orderedRotationMembers(group, "seed", day, key)
	second := orderedRotationMembers(group, "seed", day, key)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("rotation order is not deterministic: %v vs %v", first, second)
	}
	if len(first) != 3 {
		t.Fatalf("rotation order lost members: %v", first)
	}
}

func TestExperimentPlanIsDeterministicAndIdempotent(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "deterministic-proxy", "deterministic")
	for _, name := range []string{"deterministic-a", "deterministic-b"} {
		account := createExperimentAccount(t, db, name, true, false)
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}
	now := shanghai(2026, 12, 7, 4, 0)
	sc.RunOnceAt(now)
	before := firstExperimentJobs(t, db, "2026-12-07")
	if len(before) != 2 {
		t.Fatalf("initial jobs len=%d", len(before))
	}
	result, err := sc.ReplanAll(now)
	if err != nil {
		t.Fatal(err)
	}
	after := firstExperimentJobs(t, db, "2026-12-07")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("same seed replan changed jobs: before=%#v after=%#v", before, after)
	}
	if result.UpdatedJobs != 0 {
		t.Fatalf("idempotent replan reported updates: %#v", result)
	}

	scRestarted := New(db, rm, "Asia/Shanghai")
	result, err = scRestarted.ReplanAll(now)
	if err != nil {
		t.Fatal(err)
	}
	restarted := firstExperimentJobs(t, db, "2026-12-07")
	if !reflect.DeepEqual(before, restarted) || result.UpdatedJobs != 0 {
		t.Fatalf("restarted planner did not reproduce identical plan: before=%#v restarted=%#v result=%#v", before, restarted, result)
	}
}

func TestLocalReplanLeavesUnaffectedGroupUntouched(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxyA := createExperimentProxy(t, db, "local-a-proxy", "local-a")
	proxyB := createExperimentProxy(t, db, "local-b-proxy", "local-b")
	a1 := createExperimentAccount(t, db, "local-a1", true, false)
	b1 := createExperimentAccount(t, db, "local-b1", true, false)
	assignExperimentProxy(t, db, a1.ID, proxyA.ID, netproxy.KindBBS)
	assignExperimentProxy(t, db, b1.ID, proxyB.ID, netproxy.KindBBS)
	now := shanghai(2026, 12, 6, 20, 0)
	sc.RunOnceAt(now)
	aJob, err := db.FirstWaveJob("2026-12-07", a1.ID)
	if err != nil {
		t.Fatal(err)
	}
	bBefore, err := db.FirstWaveJob("2026-12-07", b1.ID)
	if err != nil {
		t.Fatal(err)
	}
	a2 := createExperimentAccount(t, db, "local-a2", true, false)
	assignExperimentProxy(t, db, a2.ID, proxyA.ID, netproxy.KindBBS)
	if _, err := sc.ReplanAffected(now, []string{aJob.EgressGroupKey}); err != nil {
		t.Fatal(err)
	}
	bAfter, err := db.FirstWaveJob("2026-12-07", b1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bBefore, bAfter) {
		t.Fatalf("unaffected group row changed: before=%#v after=%#v", bBefore, bAfter)
	}
}

func TestUnlinkedDispatchInterruptedPositionOneDoesNotGraduate(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	account := createEnabledAccount(t, db, "unlinked-position-one")
	job := insertExperimentJobForTest(t, db, account.ID, "2026-12-07", 1, 0, "queued")
	seedRotationStateForTest(t, db, egressRotationState{Groups: map[string]*rotationGroupState{job.EgressGroupKey: {Bucket1: []int64{account.ID}}}})

	outcome, err := sc.finalizeUnlinkedJob(job, shanghai(2026, 12, 7, 7, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Updated {
		t.Fatalf("unlinked job was not finalized: %#v", outcome)
	}
	state := loadRotationStateForTest(t, db)
	group := state.Groups[job.EgressGroupKey]
	if group == nil || len(group.Bucket2) != 0 || !reflect.DeepEqual(group.Bucket1, []int64{account.ID}) {
		t.Fatalf("unlinked dispatch interruption must not graduate position 1: %#v", group)
	}
}

func TestZeroFlowTerminalPositionOneGraduatesAndSchedulesRetry(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	account := createEnabledAccount(t, db, "zero-flow-position-one")
	run, err := db.CreateRun(account.ID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "failed", `{}`, "failure", "proxy invalid; no network request was made", "", 100); err != nil {
		t.Fatal(err)
	}
	job := insertExperimentJobForTest(t, db, account.ID, "2026-12-07", 1, run.ID, "queued")
	seedRotationStateForTest(t, db, egressRotationState{Groups: map[string]*rotationGroupState{job.EgressGroupKey: {Bucket1: []int64{account.ID}}}})

	sc.reconcileFinishedJobs(shanghai(2026, 12, 7, 7, 0))
	updated, err := db.FirstWaveJob("2026-12-07", account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "retry_scheduled" {
		t.Fatalf("zero-flow retryable terminal did not schedule retry: %#v", updated)
	}
	state := loadRotationStateForTest(t, db)
	group := state.Groups[job.EgressGroupKey]
	if group == nil || len(group.Bucket1) != 0 || !reflect.DeepEqual(group.Bucket2, []int64{account.ID}) {
		t.Fatalf("zero-flow linked terminal must consume rotation turn: %#v", group)
	}
	jobs, err := db.ListScheduleJobsAll("2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	retryCount := 0
	for _, candidate := range jobs {
		if candidate.Wave == "retry" && candidate.AccountID == account.ID {
			retryCount++
		}
	}
	if retryCount != 1 {
		t.Fatalf("retry count=%d", retryCount)
	}
}

func TestUnlinkedQueuedJobRuntimeGraceAndAfterWindowNotification(t *testing.T) {
	t.Run("runtime grace then retry", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		account := createEnabledAccount(t, db, "grace-account")
		job := store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: "queued"}
		id, created, err := db.InsertScheduleJob(job)
		if err != nil || !created {
			t.Fatalf("insert job id=%d created=%v err=%v", id, created, err)
		}
		base := shanghai(2026, 12, 7, 7, 0)
		if _, err := db.Exec("UPDATE schedule_jobs SET updated_at=? WHERE id=?", utcString(base), id); err != nil {
			t.Fatal(err)
		}
		sc.reconcileFinishedJobs(base.Add(30 * time.Second))
		current, err := db.FirstWaveJob("2026-12-07", account.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status != "queued" {
			t.Fatalf("unlinked job finalized inside grace: %#v", current)
		}
		sc.reconcileFinishedJobs(base.Add(2*time.Minute + time.Second))
		current, err = db.FirstWaveJob("2026-12-07", account.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status != "retry_scheduled" || current.ResultErrorType != "dispatch_interrupted" {
			t.Fatalf("unlinked job after grace mismatch: %#v", current)
		}
	})

	t.Run("after window final failure notifies once", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		account := createEnabledAccount(t, db, "after-window-account")
		settings, err := db.GetNotificationSettings()
		if err != nil {
			t.Fatal(err)
		}
		settings.AdminNotifyEnabled = true
		settings.AdminNotifyEmail = "admin@example.invalid"
		settings.AdminNotifyOnFailure = true
		if _, err := db.UpdateNotificationSettings(settings); err != nil {
			t.Fatal(err)
		}
		job := store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: "queued"}
		id, created, err := db.InsertScheduleJob(job)
		if err != nil || !created {
			t.Fatalf("insert job id=%d created=%v err=%v", id, created, err)
		}
		now := shanghai(2026, 12, 7, 8, 31)
		if _, err := db.Exec("UPDATE schedule_jobs SET updated_at=? WHERE id=?", utcString(now.Add(-3*time.Minute)), id); err != nil {
			t.Fatal(err)
		}
		sc.reconcileFinishedJobs(now)
		current, err := db.FirstWaveJob("2026-12-07", account.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status != "failed_final" || current.ResultErrorType != "dispatch_interrupted" {
			t.Fatalf("after-window unlinked job mismatch: %#v", current)
		}
		sc.reconcileFinishedJobs(now.Add(time.Minute))
		events, err := db.ListNotificationEvents(10)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 1 {
			t.Fatalf("after-window notification count=%d events=%#v", len(events), events)
		}
		if events[0].Body == "" || !strings.Contains(events[0].Body, dispatchInterruptedText) {
			t.Fatalf("fixed interruption notification body mismatch: %#v", events[0])
		}
		if strings.Contains(events[0].Body, "用户可见明细") {
			t.Fatalf("unlinked interruption notification must not contain task detail lines: %#v", events[0])
		}
	})
}

func TestCutoffFallbackSlotExhaustedIsCensoredAndNotResurrected(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	for i := 0; i < 90; i++ {
		createExperimentAccount(t, db, fmt.Sprintf("slot-fill-%02d", i), false, false)
	}
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	systemAccount := createExperimentAccount(t, db, "slot-exhausted-system", true, false)
	if _, err := sc.ReplanAll(shanghai(2026, 12, 7, 4, 20)); err != nil {
		t.Fatal(err)
	}
	job, err := db.FirstWaveJob("2026-12-07", systemAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "skipped" || job.ResultErrorType != "slot_exhausted" || job.EgressCensoredReason != "after_cutoff" {
		t.Fatalf("slot-exhausted cutoff fallback mismatch: %#v", job)
	}
	jobs, err := db.ListScheduleJobsAll("2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	scopeNoneUnchecked := 0
	for _, candidate := range jobs {
		if candidate.AccountID != systemAccount.ID && candidate.EgressCensoredReason != "" {
			scopeNoneUnchecked++
		}
	}
	if scopeNoneUnchecked != 0 {
		t.Fatalf("scope none rows must stay uncensored, count=%d", scopeNoneUnchecked)
	}
	result, err := sc.ReplanAll(shanghai(2026, 12, 7, 5, 0))
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedDates["2026-12-07"] == "already_started" {
		t.Fatalf("slot_exhausted terminal incorrectly froze the date: %#v", result)
	}
	again, err := db.FirstWaveJob("2026-12-07", systemAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != "skipped" || again.ResultErrorType != "slot_exhausted" || again.EgressCensoredReason != "after_cutoff" {
		t.Fatalf("slot_exhausted row was resurrected or rewritten: %#v", again)
	}
}

func TestDisableExperimentRestoresLegacyPlan(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	account := createExperimentAccount(t, db, "disable-restore", true, false)
	now := shanghai(2026, 12, 7, 4, 0)
	sc.RunOnceAt(now)
	before, err := db.FirstWaveJob("2026-12-07", account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.ScheduleMode != egress.ModeEgressGapV1 || before.SlotValid {
		t.Fatalf("initial job is not experimental: %#v", before)
	}
	enableExperiment(t, db, false)
	if _, err := sc.ReplanAll(now); err != nil {
		t.Fatal(err)
	}
	after, err := db.FirstWaveJob("2026-12-07", account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.ScheduleMode != egress.ModeLegacy || !after.SlotValid || after.EgressGroupKey != "" || after.EgressGroupPosition != 0 || after.EgressCensoredReason != "" {
		t.Fatalf("closing experiment did not restore clean legacy row: %#v", after)
	}
}
