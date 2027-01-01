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
	"github.com/stride-ground/mhy-signin/internal/runner"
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

func TestTerminalLinkedRunsAreNotRewrittenAndReconcileTerminally(t *testing.T) {
	cases := []struct {
		name       string
		runStatus  string
		errorType  string
		wantJob    string
		wantResult string
	}{
		{name: "success", runStatus: "success", wantJob: "succeeded", wantResult: "success"},
		{name: "captcha", runStatus: "captcha", errorType: "captcha", wantJob: "failed_final", wantResult: "captcha"},
		{name: "credential expired", runStatus: "failed", errorType: "credential_expired", wantJob: "failed_final", wantResult: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, rm, sc := schedulerFixture(t)
			defer db.Close()
			defer rm.Close()
			account := createEnabledAccount(t, db, "terminal-"+strings.ReplaceAll(tc.name, " ", "-"))
			run, err := db.CreateRun(account.ID, "schedule")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.FinishRun(run.ID, tc.runStatus, `{}`, tc.errorType, "terminal safe message", "", 100); err != nil {
				t.Fatal(err)
			}
			before, err := db.GetRun(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			job := store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: "queued", RunID: run.ID}
			if _, _, err := db.InsertScheduleJob(job); err != nil {
				t.Fatal(err)
			}

			sc.cleanupInterruptedRunsAtStartup(shanghai(2026, 12, 7, 7, 0))
			afterCleanup, err := db.GetRun(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, afterCleanup) {
				t.Fatalf("terminal run rewritten by startup cleanup: before=%#v after=%#v", before, afterCleanup)
			}
			sc.reconcileFinishedJobs(shanghai(2026, 12, 7, 7, 0))
			updated, err := db.FirstWaveJob("2026-12-07", account.ID)
			if err != nil {
				t.Fatal(err)
			}
			if updated.Status != tc.wantJob || updated.ResultStatus != tc.wantResult || updated.ResultErrorType != tc.errorType {
				t.Fatalf("terminal linked job mismatch: %#v want status=%s result=%s error=%s", updated, tc.wantJob, tc.wantResult, tc.errorType)
			}
			jobs, err := db.ListScheduleJobsAll("2026-12-07")
			if err != nil {
				t.Fatal(err)
			}
			for _, candidate := range jobs {
				if candidate.Wave == "retry" && candidate.AccountID == account.ID {
					t.Fatalf("non-retryable terminal unexpectedly produced retry: %#v", candidate)
				}
			}
		})
	}
}

func TestSchedulerStartCleanupIsSynchronousAndLaterRunsStayLive(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	account := createEnabledAccount(t, db, "startup-sync-account")
	stale, err := db.CreateRun(account.ID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	sc.Start()
	defer sc.Stop()
	finished, err := db.GetRun(stale.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != "failed" || finished.ErrorType != "interrupted" || finished.FinishedAt == "" {
		t.Fatalf("startup cleanup was not complete when Start returned: %#v", finished)
	}

	live, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	stillLive, err := db.GetRun(live.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stillLive.Status != "running" || stillLive.FinishedAt != "" {
		t.Fatalf("run created after startup cleanup was incorrectly killed: %#v", stillLive)
	}
}

func TestDisabledAccountExperimentRowIsDeletedAndChainReclosesBeforeStart(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "disable-chain-proxy", "disable-chain")
	first := createExperimentAccount(t, db, "disable-chain-first", true, false)
	second := createExperimentAccount(t, db, "disable-chain-second", true, false)
	assignExperimentProxy(t, db, first.ID, proxy.ID, netproxy.KindBBS)
	assignExperimentProxy(t, db, second.ID, proxy.ID, netproxy.KindBBS)
	now := shanghai(2026, 12, 6, 20, 0)
	sc.RunOnceAt(now)
	firstJob, err := db.FirstWaveJob("2026-12-07", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	groupKey := firstJob.EgressGroupKey
	first.Enabled = false
	if _, err := db.UpdateAccount(first); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.ReplanAffected(now, []string{groupKey}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.FirstWaveJob("2026-12-07", first.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("disabled account experiment row was not deleted: err=%v", err)
	}
	secondJob, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if secondJob.Status != "pending" || secondJob.ScheduleMode != egress.ModeEgressGapV1 || secondJob.EgressGroupPosition != 1 {
		t.Fatalf("remaining chain did not reclose to a single position-one member: %#v", secondJob)
	}
	result, err := sc.ReplanAll(now)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedDates["2026-12-07"] == "already_started" {
		t.Fatalf("deleting a pending experiment row must not freeze the date: %#v", result)
	}
}

func TestEnsureRetryJobUsesUntruncatedRowsAndReportsNoFreeSlot(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	const accountCount = 411
	const retrySlots = RetryEnd - RetryStart
	ids := make([]int64, 0, accountCount)
	firstIDs := map[int64]int64{}
	retryIDs := map[int64]int64{}
	day1 := "2026-12-07"
	day2 := "2026-12-08"

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < accountCount; i++ {
		id, err := store.InsertAccountTx(tx, store.Account{DisplayName: fmt.Sprintf("untruncated-%03d", i), Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: `{}`})
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	firstAt := utcString(shanghai(2026, 12, 7, 4, 15))
	for _, accountID := range ids {
		jobID, created, err := store.InsertScheduleJobTx(tx, store.ScheduleJob{JobDate: day1, Wave: "first", AccountID: accountID, ScheduledAt: firstAt, Status: "pending", ScheduleMode: egress.ModeEgressGapV1, EgressGroupKey: "label:untruncated"})
		if err != nil || !created {
			tx.Rollback()
			t.Fatalf("insert day1 first account=%d id=%d created=%v err=%v", accountID, jobID, created, err)
		}
		firstIDs[accountID] = jobID
	}
	retryBase := shanghai(2026, 12, 7, 6, 30)
	for i := 0; i < retrySlots; i++ {
		accountID := ids[i]
		jobID, created, err := store.InsertScheduleJobTx(tx, store.ScheduleJob{JobDate: day1, Wave: "retry", AccountID: accountID, SlotIndex: i, SlotValid: true, ScheduledAt: utcString(retryBase.Add(time.Duration(i) * time.Minute)), Status: "pending", ParentJobID: firstIDs[accountID]})
		if err != nil || !created {
			tx.Rollback()
			t.Fatalf("insert day1 retry slot=%d id=%d created=%v err=%v", i, jobID, created, err)
		}
		retryIDs[accountID] = jobID
	}
	targetID := ids[retrySlots-1]
	targetFirstDay2, created, err := store.InsertScheduleJobTx(tx, store.ScheduleJob{JobDate: day2, Wave: "first", AccountID: targetID, ScheduledAt: utcString(shanghai(2026, 12, 8, 4, 15)), Status: "pending"})
	if err != nil || !created {
		tx.Rollback()
		t.Fatalf("insert day2 target first id=%d created=%v err=%v", targetFirstDay2, created, err)
	}
	fullRetryBase := shanghai(2026, 12, 8, 6, 30)
	for i := 0; i < retrySlots; i++ {
		accountID := ids[retrySlots+i]
		if _, created, err := store.InsertScheduleJobTx(tx, store.ScheduleJob{JobDate: day2, Wave: "retry", AccountID: accountID, SlotIndex: i, SlotValid: true, ScheduledAt: utcString(fullRetryBase.Add(time.Duration(i) * time.Minute)), Status: "pending"}); err != nil || !created {
			tx.Rollback()
			t.Fatalf("insert day2 filler retry slot=%d created=%v err=%v", i, created, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var total int
	if err := db.QueryRow("SELECT COUNT(*) FROM schedule_jobs WHERE job_date=?", day1).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total <= 500 {
		t.Fatalf("regression fixture must exceed the old display limit, total=%d", total)
	}

	firstJob, err := db.FirstWaveJob(day1, targetID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	gotID, ok, err := sc.ensureRetryJobTx(tx, firstJob, shanghai(2026, 12, 7, 7, 0))
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if !ok || gotID != retryIDs[targetID] {
		tx.Rollback()
		t.Fatalf("existing retry beyond old display limit not honored: gotID=%d ok=%v want=%d", gotID, ok, retryIDs[targetID])
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	day2First, err := db.FirstWaveJob(day2, targetID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	gotID, ok, err = sc.ensureRetryJobTx(tx, day2First, shanghai(2026, 12, 8, 7, 0))
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if ok || gotID != 0 {
		tx.Rollback()
		t.Fatalf("fully occupied retry window must report unavailable instead of a false success: gotID=%d ok=%v", gotID, ok)
	}
	var targetRetries int
	if err := tx.QueryRow("SELECT COUNT(*) FROM schedule_jobs WHERE job_date=? AND wave='retry' AND account_id=?", day2, targetID).Scan(&targetRetries); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if targetRetries != 0 {
		tx.Rollback()
		t.Fatalf("fully occupied retry window inserted a conflicting retry row, count=%d", targetRetries)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

type runnerStartFunc func(accountID int64, trigger string) (int64, error)

func (f runnerStartFunc) Start(accountID int64, trigger string) (int64, error) {
	return f(accountID, trigger)
}

func insertDueFirstJob(t *testing.T, db *store.DB, accountID int64, at time.Time) store.ScheduleJob {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Shanghai")
	job := store.ScheduleJob{JobDate: localDay(at, loc), Wave: "first", AccountID: accountID, ScheduledAt: utcString(at), Status: "pending"}
	id, created, err := db.InsertScheduleJob(job)
	if err != nil || !created {
		t.Fatalf("insert due job id=%d created=%v err=%v", id, created, err)
	}
	job.ID = id
	return job
}

func TestLaunchDueJobsRunnerStartStateMachine(t *testing.T) {
	t.Run("success links run id", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		account := createEnabledAccount(t, db, "launch-success-account")
		now := shanghai(2026, 12, 7, 5, 0)
		job := insertDueFirstJob(t, db, account.ID, now)
		calls := 0
		sc.startRun = runnerStartFunc(func(accountID int64, trigger string) (int64, error) {
			calls++
			if accountID != account.ID || trigger != "schedule" {
				t.Errorf("unexpected Start args account=%d trigger=%s", accountID, trigger)
			}
			probe := make(chan struct{})
			go func() {
				sc.planMu.Lock()
				sc.planMu.Unlock()
				close(probe)
			}()
			select {
			case <-probe:
			case <-time.After(200 * time.Millisecond):
				return 0, errors.New("runner Start executed while planMu was held")
			}
			run, err := db.CreateRun(accountID, trigger)
			if err != nil {
				return 0, err
			}
			return run.ID, nil
		})
		sc.launchDueJobs(now.Add(time.Minute))
		updated, err := db.GetScheduleJob(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if calls != 1 || updated.Status != "queued" || updated.RunID == 0 {
			t.Fatalf("successful runner.Start state mismatch calls=%d job=%#v", calls, updated)
		}
	})

	t.Run("queue full returns pending and backs off without blocking others", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		firstAccount := createEnabledAccount(t, db, "queue-full-first")
		secondAccount := createEnabledAccount(t, db, "queue-full-second")
		now := shanghai(2026, 12, 7, 5, 0)
		firstJob := insertDueFirstJob(t, db, firstAccount.ID, now)
		secondJob := insertDueFirstJob(t, db, secondAccount.ID, now.Add(time.Minute))
		calls := map[int64]int{}
		sc.startRun = runnerStartFunc(func(accountID int64, trigger string) (int64, error) {
			calls[accountID]++
			return 0, errors.New("runner queue full")
		})
		launchNow := now.Add(2 * time.Minute)
		if !sc.launchDueJobs(launchNow) {
			t.Fatal("runner.Start failure must be reported as launch error")
		}
		firstAfter, err := db.GetScheduleJob(firstJob.ID)
		if err != nil {
			t.Fatal(err)
		}
		secondAfter, err := db.GetScheduleJob(secondJob.ID)
		if err != nil {
			t.Fatal(err)
		}
		if firstAfter.Status != "pending" || firstAfter.RunID != 0 || secondAfter.Status != "pending" || secondAfter.RunID != 0 {
			t.Fatalf("queue-full jobs must roll back to unlinked pending: first=%#v second=%#v", firstAfter, secondAfter)
		}
		if calls[firstAccount.ID] != 1 || calls[secondAccount.ID] != 1 {
			t.Fatalf("initial launch calls=%v", calls)
		}
		sc.planMu.Lock()
		if _, ok := sc.launchBackoff[firstJob.ID]; !ok {
			sc.planMu.Unlock()
			t.Fatalf("first job missing backoff: %#v", sc.launchBackoff)
		}
		sc.planMu.Unlock()

		sc.launchDueJobs(launchNow.Add(time.Minute))
		if calls[firstAccount.ID] != 1 || calls[secondAccount.ID] != 1 {
			t.Fatalf("active backoff should suppress both failed jobs before expiry: calls=%v", calls)
		}
		successAccount := createEnabledAccount(t, db, "queue-full-later")
		laterJob := insertDueFirstJob(t, db, successAccount.ID, now.Add(2*time.Minute))
		sc.startRun = runnerStartFunc(func(accountID int64, trigger string) (int64, error) {
			calls[accountID]++
			if accountID == successAccount.ID {
				run, err := db.CreateRun(accountID, trigger)
				if err != nil {
					return 0, err
				}
				return run.ID, nil
			}
			return 0, errors.New("runner queue full")
		})
		sc.launchDueJobs(launchNow.Add(2 * time.Minute))
		laterAfter, err := db.GetScheduleJob(laterJob.ID)
		if err != nil {
			t.Fatal(err)
		}
		if calls[successAccount.ID] != 1 || laterAfter.Status != "queued" || laterAfter.RunID == 0 {
			t.Fatalf("backed-off jobs must not block a later due job: calls=%v job=%#v", calls, laterAfter)
		}

		sc.launchDueJobs(launchNow.Add(5*time.Minute + time.Second))
		if calls[firstAccount.ID] != 2 {
			t.Fatalf("first job was not retried after backoff expiry: calls=%v", calls)
		}
	})

	t.Run("account deleted during start leaves no run and clears backoff", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		account := createEnabledAccount(t, db, "delete-during-start")
		now := shanghai(2026, 12, 7, 5, 0)
		job := insertDueFirstJob(t, db, account.ID, now)
		sc.startRun = runnerStartFunc(func(accountID int64, trigger string) (int64, error) {
			if err := db.DeleteAccount(accountID); err != nil {
				t.Errorf("delete account inside Start seam: %v", err)
			}
			return 0, errors.New("runner start failed after deletion")
		})
		sc.launchDueJobs(now.Add(time.Minute))
		if _, err := db.GetScheduleJob(job.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted account job should cascade away, err=%v", err)
		}
		sc.planMu.Lock()
		_, backedOff := sc.launchBackoff[job.ID]
		sc.planMu.Unlock()
		if backedOff {
			t.Fatal("deleted account job must not remain in launch backoff")
		}
	})

	t.Run("disabled during start is skipped without run", func(t *testing.T) {
		db, rm, sc := schedulerFixture(t)
		defer db.Close()
		defer rm.Close()
		account := createEnabledAccount(t, db, "disable-during-start")
		now := shanghai(2026, 12, 7, 5, 0)
		job := insertDueFirstJob(t, db, account.ID, now)
		sc.startRun = runnerStartFunc(func(accountID int64, trigger string) (int64, error) {
			current, err := db.GetAccount(accountID)
			if err != nil {
				t.Errorf("read account inside Start seam: %v", err)
				return 0, errors.New("runner start failed")
			}
			current.Enabled = false
			if _, err := db.UpdateAccount(current); err != nil {
				t.Errorf("disable account inside Start seam: %v", err)
			}
			return 0, errors.New("runner start failed after disable")
		})
		sc.launchDueJobs(now.Add(time.Minute))
		updated, err := db.GetScheduleJob(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Status != "skipped" || updated.ResultErrorType != "account_disabled" || updated.RunID != 0 {
			t.Fatalf("disable-during-start job mismatch: %#v", updated)
		}
	})
}

func TestPositionOneGraduationReplanPreconditions(t *testing.T) {
	setup := func(t *testing.T) (*store.DB, *runner.Manager, *Scheduler, store.ScheduleJob, store.ScheduleJob) {
		t.Helper()
		db, rm, sc := schedulerFixture(t)
		enableExperiment(t, db, true)
		proxy := createExperimentProxy(t, db, "graduate-precondition-proxy", "graduate-precondition")
		first := createExperimentAccount(t, db, "graduate-precondition-a", true, false)
		second := createExperimentAccount(t, db, "graduate-precondition-b", true, false)
		assignExperimentProxy(t, db, first.ID, proxy.ID, netproxy.KindBBS)
		assignExperimentProxy(t, db, second.ID, proxy.ID, netproxy.KindBBS)
		sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
		jobs := firstExperimentJobs(t, db, "2026-12-07")
		var position1, other store.ScheduleJob
		for _, job := range jobs {
			if job.EgressGroupPosition == 1 {
				position1 = job
			} else {
				other = job
			}
		}
		if position1.ID == 0 || other.ID == 0 {
			t.Fatalf("precondition chain incomplete: %#v", jobs)
		}
		run, err := db.CreateRun(position1.AccountID, "schedule")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.FinishRun(run.ID, "success", `{}`, "", "签到成功。", "", 100); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateScheduleJobStatus(position1.ID, "queued", run.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		return db, rm, sc, position1, other
	}
	assertGraduated := func(t *testing.T, db *store.DB, key string, accountID int64) {
		t.Helper()
		raw, err := db.GetRuntimeState(store.RuntimeStateEgressOrder)
		if err != nil {
			t.Fatal(err)
		}
		var state egressRotationState
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			t.Fatal(err)
		}
		group := state.Groups[key]
		if group == nil || len(group.Bucket2) != 1 || group.Bucket2[0] != accountID {
			t.Fatalf("position-one graduation missing: %s", raw)
		}
	}

	t.Run("experiment disabled still graduates but does not replan", func(t *testing.T) {
		db, rm, sc, position1, other := setup(t)
		defer db.Close()
		defer rm.Close()
		enableExperiment(t, db, false)
		sc.reconcileFinishedJobs(shanghai(2026, 12, 7, 4, 5))
		after, err := db.GetScheduleJob(other.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(after, other) {
			t.Fatalf("disabled experiment graduation replanned/rewrote pending chain: before=%#v after=%#v", other, after)
		}
		assertGraduated(t, db, position1.EgressGroupKey, position1.AccountID)
	})

	t.Run("after cutoff still graduates but does not reclose chain", func(t *testing.T) {
		db, rm, sc, position1, other := setup(t)
		defer db.Close()
		defer rm.Close()
		sc.reconcileFinishedJobs(shanghai(2026, 12, 7, 4, 20))
		after, err := db.GetScheduleJob(other.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(after, other) {
			t.Fatalf("after-cutoff graduation reclosed frozen chain: before=%#v after=%#v", other, after)
		}
		assertGraduated(t, db, position1.EgressGroupKey, position1.AccountID)
	})
}
