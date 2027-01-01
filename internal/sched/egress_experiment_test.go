package sched

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func enableExperiment(t *testing.T, db *store.DB, enabled bool) {
	t.Helper()
	settings, err := db.GetSchedulerSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.EgressGapExperimentEnabled = enabled
	if err := db.SetEgressGapExperimentEnabled(settings.EgressGapExperimentEnabled); err != nil {
		t.Fatal(err)
	}
}

func experimentTaskConfig(bbsEnabled, gameEnabled bool) string {
	raw, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": bbsEnabled},
		"games":     map[string]any{"cn": map[string]any{"enable": gameEnabled}},
	})
	return string(raw)
}

func createExperimentAccount(t *testing.T, db *store.DB, name string, bbsEnabled, gameEnabled bool) store.Account {
	t.Helper()
	account, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: experimentTaskConfig(bbsEnabled, gameEnabled)})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func createExperimentProxy(t *testing.T, db *store.DB, name, label string) store.Proxy {
	t.Helper()
	proxy, err := db.CreateProxy(store.Proxy{Name: name, Scheme: "http", Host: name + ".example.invalid", Port: 8080, EgressGroupLabel: label, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return proxy
}

func assignExperimentProxy(t *testing.T, db *store.DB, accountID, proxyID int64, kind string) {
	t.Helper()
	_, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: accountID, Kind: kind, Mode: netproxy.ModeProxy, ProxyID: proxyID, FailurePolicy: netproxy.PolicyFailClosed})
	if err != nil {
		t.Fatal(err)
	}
}

func firstExperimentJobs(t *testing.T, db *store.DB, day string) []store.ScheduleJob {
	t.Helper()
	jobs, err := db.ListScheduleJobsAll(day)
	if err != nil {
		t.Fatal(err)
	}
	out := []store.ScheduleJob{}
	for _, job := range jobs {
		if job.Wave == "first" {
			out = append(out, job)
		}
	}
	return out
}

func TestExperimentChainShapeAndBounds(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "chain-proxy", "  同一出口  ")
	for _, name := range []string{"链账号一", "链账号二", "链账号三"} {
		account := createExperimentAccount(t, db, name, true, false)
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}

	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	jobs := firstExperimentJobs(t, db, "2026-12-07")
	if len(jobs) != 3 {
		t.Fatalf("first jobs len=%d", len(jobs))
	}
	byPosition := map[int]store.ScheduleJob{}
	groupKey := ""
	for _, job := range jobs {
		if job.ScheduleMode != egress.ModeEgressGapV1 || job.EgressGroupType != egress.GroupTypeProxy || job.EgressScope != netproxy.KindBBS {
			t.Fatalf("unexpected experiment metadata %#v", job)
		}
		if job.SlotValid {
			t.Fatalf("experiment job must not occupy minute slot: %#v", job)
		}
		if job.EgressGroupKey == "" {
			t.Fatal("group key missing")
		}
		if groupKey == "" {
			groupKey = job.EgressGroupKey
		} else if groupKey != job.EgressGroupKey {
			t.Fatalf("same proxy accounts split into different groups: %q vs %q", groupKey, job.EgressGroupKey)
		}
		if job.EgressGroupPosition < 1 || job.EgressGroupPosition > 3 {
			t.Fatalf("bad position %d", job.EgressGroupPosition)
		}
		if byPosition[job.EgressGroupPosition].ID != 0 {
			t.Fatalf("duplicate position %d", job.EgressGroupPosition)
		}
		byPosition[job.EgressGroupPosition] = job
		if job.EgressJitterSeconds < 20 || job.EgressJitterSeconds > 39 {
			t.Fatalf("jitter out of range: %#v", job)
		}
		if job.EgressGroupPosition == 1 {
			if job.EgressGapMinutes != 0 {
				t.Fatalf("position 1 gap=%d", job.EgressGapMinutes)
			}
		} else if job.EgressGapMinutes < 60 || job.EgressGapMinutes > 90 {
			t.Fatalf("gap out of range: %#v", job)
		}
	}
	if len(byPosition) != 3 {
		t.Fatalf("positions missing: %#v", byPosition)
	}
	firstAt, err := parseStoreTime(byPosition[1].ScheduledAt)
	if err != nil {
		t.Fatal(err)
	}
	firstLocal := firstAt.In(sc.tz)
	firstMinute := firstLocal.Hour()*60 + firstLocal.Minute()
	if firstMinute < 4*60+15 || firstMinute > 4*60+30 || firstLocal.Second() < 20 || firstLocal.Second() > 39 {
		t.Fatalf("first node out of window: %s", firstLocal)
	}
	for position := 2; position <= 3; position++ {
		prev, err := parseStoreTime(byPosition[position-1].ScheduledAt)
		if err != nil {
			t.Fatal(err)
		}
		cur, err := parseStoreTime(byPosition[position].ScheduledAt)
		if err != nil {
			t.Fatal(err)
		}
		diff := cur.Sub(prev)
		if diff < 60*time.Minute+20*time.Second || diff > 90*time.Minute+39*time.Second {
			t.Fatalf("position %d interval %s out of bounds", position, diff)
		}
	}
}

func TestExperimentCapacityAllowsNineAndRejectsTen(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "capacity-proxy", "容量组")
	for i := 0; i < 9; i++ {
		account := createExperimentAccount(t, db, "容量账号"+string(rune('一'+i)), true, false)
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}
	if _, err := sc.ReplanAll(shanghai(2026, 12, 7, 4, 0)); err != nil {
		t.Fatalf("nine accounts must be allowed: %v", err)
	}
	if got := len(firstExperimentJobs(t, db, "2026-12-07")); got != 9 {
		t.Fatalf("nine-account plan jobs=%d", got)
	}

	db2, rm2, sc2 := schedulerFixture(t)
	defer db2.Close()
	defer rm2.Close()
	enableExperiment(t, db2, true)
	proxy2 := createExperimentProxy(t, db2, "capacity-proxy-10", "容量组")
	for i := 0; i < 10; i++ {
		account := createExperimentAccount(t, db2, "容量十账号"+string(rune('一'+i)), true, false)
		assignExperimentProxy(t, db2, account.ID, proxy2.ID, netproxy.KindBBS)
	}
	_, err := sc2.ReplanAll(shanghai(2026, 12, 7, 4, 0))
	var capacityErr *egress.CapacityError
	if !errors.As(err, &capacityErr) {
		t.Fatalf("ten accounts must reject with capacity error, got %v", err)
	}
	if got := len(firstExperimentJobs(t, db2, "2026-12-07")); got != 0 {
		t.Fatalf("rejected capacity must not write partial chain, jobs=%d", got)
	}
}

func TestScopeNoneUsesLegacyAndDoesNotConsumeExperimentCapacity(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "scope-proxy", "scope组")
	for i := 0; i < 9; i++ {
		account := createExperimentAccount(t, db, "实验成员"+string(rune('一'+i)), true, false)
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}
	noneA := createExperimentAccount(t, db, "无流量一", false, false)
	noneB := createExperimentAccount(t, db, "无流量二", false, false)
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	for _, account := range []store.Account{noneA, noneB} {
		job, err := db.FirstWaveJob("2026-12-07", account.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job.ScheduleMode != egress.ModeLegacy || !job.SlotValid || job.EgressGroupPosition != 0 {
			t.Fatalf("scope none account must use legacy minute grid: %#v", job)
		}
	}
	if got := len(firstExperimentJobs(t, db, "2026-12-07")); got != 11 {
		t.Fatalf("expected 9 experiment + 2 legacy jobs, got %d", got)
	}
}

func TestCutoffKeepsExistingChainAndMarksNewFallback(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "cutoff-proxy", "cutoff组")
	first := createExperimentAccount(t, db, "cutoff已有", true, false)
	assignExperimentProxy(t, db, first.ID, proxy.ID, netproxy.KindBBS)
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	before, err := db.FirstWaveJob("2026-12-07", first.ID)
	if err != nil {
		t.Fatal(err)
	}

	second := createExperimentAccount(t, db, "cutoff新增", true, false)
	assignExperimentProxy(t, db, second.ID, proxy.ID, netproxy.KindBBS)
	loc, _ := time.LoadLocation("Asia/Shanghai")
	atCutoff := time.Date(2026, 12, 7, 4, 15, 0, 0, loc)
	sc.RunOnceAt(atCutoff)

	after, err := db.FirstWaveJob("2026-12-07", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.ScheduleMode != egress.ModeEgressGapV1 || after.ScheduledAt != before.ScheduledAt || after.EgressCensoredReason != "" {
		t.Fatalf("existing chain changed or censored before start: before=%#v after=%#v", before, after)
	}
	fallback, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fallback.ScheduleMode != egress.ModeLegacy || !fallback.SlotValid || fallback.EgressCensoredReason != "after_cutoff" {
		t.Fatalf("new cutoff account must use censored legacy fallback: %#v", fallback)
	}
}

func TestPositionOneGraduationRotatesTomorrow(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "rotate-proxy", "rotate组")
	a := createExperimentAccount(t, db, "rotateA", true, false)
	b := createExperimentAccount(t, db, "rotateB", true, false)
	assignExperimentProxy(t, db, a.ID, proxy.ID, netproxy.KindBBS)
	assignExperimentProxy(t, db, b.ID, proxy.ID, netproxy.KindBBS)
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
		t.Fatalf("initial chain incomplete %#v", jobs)
	}
	run, err := db.CreateRun(position1.AccountID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "success", `{}`, "", "签到成功。", "", 1000); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(position1.ID, "queued", run.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(other.ID, "skipped", 0, "", "account_disabled"); err != nil {
		t.Fatal(err)
	}
	sc.RunOnceAt(shanghai(2026, 12, 7, 20, 0))

	tomorrow := "2026-12-08"
	otherTomorrow, err := db.FirstWaveJob(tomorrow, other.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if otherTomorrow.EgressGroupPosition != 1 {
		t.Fatalf("graduated position 1 did not rotate to other account: %#v", otherTomorrow)
	}
	graduatedTomorrow, err := db.FirstWaveJob(tomorrow, position1.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if graduatedTomorrow.EgressGroupPosition == 1 {
		t.Fatalf("graduated account incorrectly stayed at position 1: %#v", graduatedTomorrow)
	}
	raw, err := db.GetRuntimeState(store.RuntimeStateEgressOrder)
	if err != nil {
		t.Fatal(err)
	}
	var state egressRotationState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	groupState := state.Groups[position1.EgressGroupKey]
	if groupState == nil || len(groupState.Bucket2) != 1 || groupState.Bucket2[0] != position1.AccountID {
		t.Fatalf("rotation state missing graduation: %s", raw)
	}
}

func TestStartedDateIsFrozen(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "freeze-proxy", "freeze组")
	a := createExperimentAccount(t, db, "freezeA", true, false)
	b := createExperimentAccount(t, db, "freezeB", true, false)
	assignExperimentProxy(t, db, a.ID, proxy.ID, netproxy.KindBBS)
	assignExperimentProxy(t, db, b.ID, proxy.ID, netproxy.KindBBS)
	now := shanghai(2026, 12, 6, 20, 0)
	sc.RunOnceAt(now)
	before, err := db.FirstWaveJob("2026-12-07", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	aJob, err := db.FirstWaveJob("2026-12-07", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(aJob.ID, "succeeded", 0, "success", ""); err != nil {
		t.Fatal(err)
	}
	result, err := sc.ReplanAll(now)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedDates["2026-12-07"] != "already_started" {
		t.Fatalf("started date not reported skipped: %#v", result)
	}
	after, err := db.FirstWaveJob("2026-12-07", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.ScheduledAt != before.ScheduledAt || after.EgressGroupPosition != before.EgressGroupPosition {
		t.Fatalf("started date was replanned: before=%#v after=%#v", before, after)
	}
}

func TestLaunchFailureBackoffPreventsHeadOfLineBlocking(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	account := createEnabledAccount(t, db, "backoff账号")
	now := shanghai(2026, 12, 7, 5, 0)
	jobID, _, err := db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, SlotIndex: 4, SlotValid: true, ScheduledAt: utcString(now.Add(-time.Minute)), Status: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER fail_run_insert BEFORE INSERT ON run_records BEGIN SELECT RAISE(FAIL, 'forced run insert failure'); END"); err != nil {
		t.Fatal(err)
	}
	if !sc.launchDueJobs(now) {
		t.Fatal("first launch failure must report error")
	}
	job, err := db.FirstWaveJob("2026-12-07", account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "pending" || job.RunID != 0 {
		t.Fatalf("failed launch must leave job pending without run: %#v", job)
	}
	if until, ok := sc.launchBackoff[jobID]; !ok || !until.After(now.Add(4*time.Minute)) {
		t.Fatalf("backoff missing: %#v", sc.launchBackoff)
	}
	if sc.launchDueJobs(now.Add(time.Minute)) {
		t.Fatal("backoff job must be excluded before retry deadline")
	}
	if !sc.launchDueJobs(now.Add(5*time.Minute + time.Second)) {
		t.Fatal("backoff job must be retried after deadline")
	}
}

func crashJobFixture(t *testing.T, db *store.DB, wave string, experimentPosition int, linked bool) (store.Account, store.ScheduleJob, store.RunRecord) {
	t.Helper()
	account := createEnabledAccount(t, db, "crash账号")
	job := store.ScheduleJob{JobDate: "2026-12-07", Wave: wave, AccountID: account.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: "queued"}
	if experimentPosition > 0 {
		job.SlotValid = false
		job.ScheduleMode = egress.ModeEgressGapV1
		job.EgressGroupType = egress.GroupTypeProxy
		job.EgressGroupKey = "crash-group"
		job.EgressScope = netproxy.KindBBS
		job.EgressGroupPosition = experimentPosition
	}
	var run store.RunRecord
	if linked {
		var err error
		run, err = db.CreateRun(account.ID, "schedule")
		if err != nil {
			t.Fatal(err)
		}
		job.RunID = run.ID
	}
	id, _, err := db.InsertScheduleJob(job)
	if err != nil {
		t.Fatal(err)
	}
	job.ID = id
	return account, job, run
}

func TestStartupCrashCleanupMatrix(t *testing.T) {
	fixedNow := shanghai(2026, 12, 7, 7, 0)
	type expectation struct {
		name             string
		wave             string
		position         int
		linked           bool
		wantStatus       string
		wantErrorType    string
		wantRetry        bool
		wantGraduation   bool
		wantNotification bool
	}
	cases := []expectation{
		{name: "linked first legacy retryable", wave: "first", position: 0, linked: true, wantStatus: "retry_scheduled", wantErrorType: "interrupted", wantRetry: true},
		{name: "linked first experiment position one", wave: "first", position: 1, linked: true, wantStatus: "retry_scheduled", wantErrorType: "interrupted", wantRetry: true, wantGraduation: true},
		{name: "linked first experiment later position", wave: "first", position: 2, linked: true, wantStatus: "retry_scheduled", wantErrorType: "interrupted", wantRetry: true},
		{name: "linked retry terminal", wave: "retry", position: 0, linked: true, wantStatus: "failed_final", wantErrorType: "interrupted"},
		{name: "linked retry experiment original position", wave: "retry", position: 1, linked: true, wantStatus: "failed_final", wantErrorType: "interrupted"},
		{name: "linked first final after retry window", wave: "first", position: 0, linked: true, wantStatus: "retry_scheduled", wantErrorType: "interrupted", wantRetry: true},
		{name: "unlinked first", wave: "first", position: 0, linked: false, wantStatus: "retry_scheduled", wantErrorType: "dispatch_interrupted", wantRetry: true},
		{name: "unlinked retry", wave: "retry", position: 0, linked: false, wantStatus: "failed_final", wantErrorType: "dispatch_interrupted", wantNotification: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, rm, sc := schedulerFixture(t)
			defer db.Close()
			defer rm.Close()
			account, job, run := crashJobFixture(t, db, tc.wave, tc.position, tc.linked)
			if tc.wantNotification {
				account.NotifyEmailEnabled = true
				account.NotifyEmail = "user@example.com"
				account.NotifyOnFailure = true
				if _, err := db.UpdateAccount(account); err != nil {
					t.Fatal(err)
				}
			}
			sc.cleanupInterruptedRunsAtStartup(fixedNow)

			updated, err := db.FirstWaveJob("2026-12-07", account.ID)
			if tc.wave == "retry" {
				jobs, listErr := db.ListScheduleJobsAll("2026-12-07")
				if listErr != nil {
					t.Fatal(listErr)
				}
				for _, candidate := range jobs {
					if candidate.ID == job.ID {
						updated = candidate
					}
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if updated.Status != tc.wantStatus || updated.ResultErrorType != tc.wantErrorType {
				t.Fatalf("job mismatch %#v, want status=%s error=%s", updated, tc.wantStatus, tc.wantErrorType)
			}
			if tc.linked {
				finishedRun, err := db.GetRun(run.ID)
				if err != nil {
					t.Fatal(err)
				}
				if finishedRun.Status != "failed" || finishedRun.ErrorType != "interrupted" || finishedRun.ErrorMessageSafe != interruptedRunMessage {
					t.Fatalf("run mismatch %#v", finishedRun)
				}
			}
			jobs, err := db.ListScheduleJobsAll("2026-12-07")
			if err != nil {
				t.Fatal(err)
			}
			retryCount := 0
			for _, candidate := range jobs {
				if candidate.Wave == "retry" && candidate.AccountID == account.ID && candidate.ID != job.ID {
					retryCount++
				}
			}
			if tc.wantRetry && retryCount != 1 {
				t.Fatalf("retry count=%d jobs=%#v", retryCount, jobs)
			}
			if !tc.wantRetry && retryCount != 0 {
				t.Fatalf("unexpected retry count=%d jobs=%#v", retryCount, jobs)
			}
			if tc.wantGraduation {
				raw, err := db.GetRuntimeState(store.RuntimeStateEgressOrder)
				if err != nil {
					t.Fatal(err)
				}
				var state egressRotationState
				if err := json.Unmarshal([]byte(raw), &state); err != nil {
					t.Fatal(err)
				}
				group := state.Groups["crash-group"]
				if group == nil || len(group.Bucket2) != 1 || group.Bucket2[0] != account.ID {
					t.Fatalf("graduation missing from rotation state: %s", raw)
				}
			}
			if tc.wantNotification {
				events, err := db.ListNotificationEvents(10)
				if err != nil {
					t.Fatal(err)
				}
				if len(events) != 1 {
					t.Fatalf("fixed interruption notification missing: %#v", events)
				}
			}
		})
	}
}

func TestCutoffStartedDateAddsMissingLegacyFallbackWithoutRewritingChain(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "mixed-cutoff-proxy", "mixed cutoff")
	first := createExperimentAccount(t, db, "mixed已有成功", true, false)
	second := createExperimentAccount(t, db, "mixed已有待跑", true, false)
	assignExperimentProxy(t, db, first.ID, proxy.ID, netproxy.KindBBS)
	assignExperimentProxy(t, db, second.ID, proxy.ID, netproxy.KindBBS)
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	firstJob, err := db.FirstWaveJob("2026-12-07", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondBefore, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(firstJob.ID, "succeeded", 0, "success", ""); err != nil {
		t.Fatal(err)
	}

	late := createExperimentAccount(t, db, "mixed新增", true, false)
	assignExperimentProxy(t, db, late.ID, proxy.ID, netproxy.KindBBS)
	result, err := sc.ReplanAll(shanghai(2026, 12, 7, 5, 0))
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedDates["2026-12-07"] != "already_started" {
		t.Fatalf("started date must still be reported frozen: %#v", result)
	}
	lateJob, err := db.FirstWaveJob("2026-12-07", late.ID)
	if err != nil {
		t.Fatalf("late account must receive additive legacy fallback: %v", err)
	}
	if lateJob.ScheduleMode != egress.ModeLegacy || !lateJob.SlotValid || lateJob.EgressCensoredReason != "after_cutoff" {
		t.Fatalf("late fallback metadata mismatch: %#v", lateJob)
	}
	lateAt, err := parseStoreTime(lateJob.ScheduledAt)
	if err != nil {
		t.Fatal(err)
	}
	if lateAt.Before(windowEndUTC("2026-12-07", 5*60, sc.tz)) {
		t.Fatalf("late fallback should use remaining legacy slots after 05:00: %s", lateAt.In(sc.tz))
	}
	secondAfter, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if secondAfter.ScheduleMode != egress.ModeEgressGapV1 || secondAfter.ScheduledAt != secondBefore.ScheduledAt || secondAfter.EgressGroupPosition != secondBefore.EgressGroupPosition {
		t.Fatalf("existing experiment chain rewritten: before=%#v after=%#v", secondBefore, secondAfter)
	}
}

func TestCutoffStartedDateDeletesPendingExperimentRowForDisabledAccount(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "disable-cutoff-proxy", "disable cutoff")
	a := createExperimentAccount(t, db, "disableA", true, false)
	b := createExperimentAccount(t, db, "disableB", true, false)
	c := createExperimentAccount(t, db, "disableC", true, false)
	for _, account := range []store.Account{a, b, c} {
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	aJob, err := db.FirstWaveJob("2026-12-07", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(aJob.ID, "succeeded", 0, "success", ""); err != nil {
		t.Fatal(err)
	}
	bBefore, err := db.FirstWaveJob("2026-12-07", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	c.Enabled = false
	if _, err := db.UpdateAccount(c); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.ReplanAll(shanghai(2026, 12, 7, 5, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.FirstWaveJob("2026-12-07", c.ID); err == nil {
		t.Fatal("disabled account pending experiment row must be deleted even on mixed started date")
	}
	bAfter, err := db.FirstWaveJob("2026-12-07", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bAfter.ScheduledAt != bBefore.ScheduledAt || bAfter.EgressGroupPosition != bBefore.EgressGroupPosition {
		t.Fatalf("remaining chain must not be re-closed on started date: before=%#v after=%#v", bBefore, bAfter)
	}
}

func TestEnableAfterLegacyStartedMarksPendingRowsCensoredWithoutChangingTimes(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	first := createExperimentAccount(t, db, "legacyStartedA", true, false)
	second := createExperimentAccount(t, db, "legacyStartedB", true, false)
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	firstJob, err := db.FirstWaveJob("2026-12-07", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondBefore, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScheduleJobStatus(firstJob.ID, "succeeded", 0, "success", ""); err != nil {
		t.Fatal(err)
	}
	enableExperiment(t, db, true)
	if _, err := sc.ReplanAll(shanghai(2026, 12, 7, 5, 0)); err != nil {
		t.Fatal(err)
	}
	secondAfter, err := db.FirstWaveJob("2026-12-07", second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if secondAfter.ScheduleMode != egress.ModeLegacy || secondAfter.ScheduledAt != secondBefore.ScheduledAt || secondAfter.SlotIndex != secondBefore.SlotIndex {
		t.Fatalf("legacy pending row timing changed: before=%#v after=%#v", secondBefore, secondAfter)
	}
	if secondAfter.EgressCensoredReason != "after_cutoff" {
		t.Fatalf("pending legacy row was not censored after cutoff enable: %#v", secondAfter)
	}
}

func TestFinalizeUnlinkedJobRowsZeroRollsBackRetryInsert(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	account := createEnabledAccount(t, db, "竞态终态账号")
	job := store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: utcString(shanghai(2026, 12, 7, 5, 0)), Status: "queued"}
	id, _, err := db.InsertScheduleJob(job)
	if err != nil {
		t.Fatal(err)
	}
	job.ID = id
	if err := db.UpdateScheduleJobStatus(id, "succeeded", 0, "success", ""); err != nil {
		t.Fatal(err)
	}
	outcome, err := sc.finalizeUnlinkedJob(job, shanghai(2026, 12, 7, 7, 0))
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Updated || outcome.Notify {
		t.Fatalf("stale job must not update or notify: %#v", outcome)
	}
	jobs, err := db.ListScheduleJobsAll("2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range jobs {
		if candidate.Wave == "retry" && candidate.AccountID == account.ID {
			t.Fatalf("rows=0 finalization must roll back speculative retry insert: %#v", candidate)
		}
	}
}

func shanghaiSecond(y int, mo time.Month, d, h, mi, sec int) time.Time {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	return time.Date(y, mo, d, h, mi, sec, 0, loc)
}

func TestExperimentPlanningBoundaryTable(t *testing.T) {
	cases := []struct {
		name          string
		now           time.Time
		wantDate      string
		wantMode      string
		wantCensored  string
		wantSlotValid bool
	}{
		{name: "before cutoff plans experiment", now: shanghaiSecond(2026, 12, 7, 4, 14, 59), wantDate: "2026-12-07", wantMode: egress.ModeEgressGapV1},
		{name: "cutoff exact falls back", now: shanghaiSecond(2026, 12, 7, 4, 15, 0), wantDate: "2026-12-07", wantMode: egress.ModeLegacy, wantCensored: "after_cutoff", wantSlotValid: true},
		{name: "inside cutoff falls back", now: shanghaiSecond(2026, 12, 7, 4, 20, 0), wantDate: "2026-12-07", wantMode: egress.ModeLegacy, wantCensored: "after_cutoff", wantSlotValid: true},
		{name: "last cutoff second falls back", now: shanghaiSecond(2026, 12, 7, 5, 59, 59), wantDate: "2026-12-07", wantMode: egress.ModeLegacy, wantCensored: "after_cutoff", wantSlotValid: true},
		{name: "first window end rolls to tomorrow experiment", now: shanghaiSecond(2026, 12, 7, 6, 0, 0), wantDate: "2026-12-08", wantMode: egress.ModeEgressGapV1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, rm, sc := schedulerFixture(t)
			defer db.Close()
			defer rm.Close()
			enableExperiment(t, db, true)
			account := createExperimentAccount(t, db, "边界账号", true, false)
			sc.RunOnceAt(tc.now)
			job, err := db.FirstWaveJob(tc.wantDate, account.ID)
			if err != nil {
				t.Fatal(err)
			}
			if job.ScheduleMode != tc.wantMode || job.EgressCensoredReason != tc.wantCensored || job.SlotValid != tc.wantSlotValid {
				t.Fatalf("boundary job mismatch %#v, want mode=%s censored=%q slot=%v", job, tc.wantMode, tc.wantCensored, tc.wantSlotValid)
			}
		})
	}
}

func TestNineMemberChainNeverExceedsDocumentedWorstCase(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	enableExperiment(t, db, true)
	proxy := createExperimentProxy(t, db, "worst-proxy", "worst")
	for i := 0; i < 9; i++ {
		account := createExperimentAccount(t, db, "worst账号"+string(rune('A'+i)), true, false)
		assignExperimentProxy(t, db, account.ID, proxy.ID, netproxy.KindBBS)
	}
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	jobs := firstExperimentJobs(t, db, "2026-12-07")
	if len(jobs) != 9 {
		t.Fatalf("jobs len=%d", len(jobs))
	}
	latest := time.Time{}
	for _, job := range jobs {
		at, err := parseStoreTime(job.ScheduledAt)
		if err != nil {
			t.Fatal(err)
		}
		if at.After(latest) {
			latest = at
		}
	}
	worst := time.Date(2026, 12, 7, 16, 35, 51, 0, sc.tz).UTC()
	if latest.After(worst) {
		t.Fatalf("nine-member chain exceeds documented worst case: latest=%s worst=%s", latest, worst)
	}
}

func TestRotationBucketLifecycleCoversEachMemberOncePerCycle(t *testing.T) {
	db, rm, _ := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	if err := db.SetRuntimeState(store.RuntimeStateEgressOrderSeed, "rotation-test-seed"); err != nil {
		t.Fatal(err)
	}
	members := []int64{11, 12, 13}
	key := "label:rotation-test"
	summaries := map[string]egress.GroupSummary{key: {GroupType: egress.GroupTypeProxy, GroupKey: key, AccountIDs: members}}
	state := reconcileRotationState(emptyRotationState(), summaries)
	func() {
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
	}()

	seen := map[int64]bool{}
	for i := 0; i < len(members); i++ {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := loadRotationStateTx(tx)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		ordered := orderedRotationMembers(loaded.Groups[key], "rotation-test-seed", "2026-12-0"+string(rune('1'+i)), key)
		if len(ordered) == 0 {
			tx.Rollback()
			t.Fatal("rotation order empty before all members graduated")
		}
		position1 := ordered[0]
		if seen[position1] {
			tx.Rollback()
			t.Fatalf("position 1 repeated within cycle: account=%d seen=%v", position1, seen)
		}
		seen[position1] = true
		if err := graduatePosition1Tx(tx, key, position1); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != len(members) {
		t.Fatalf("cycle did not cover every member once: %v", seen)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := loadRotationStateTx(tx)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	group := loaded.Groups[key]
	if len(group.Bucket1) != 0 || len(group.Bucket2) != len(members) {
		tx.Rollback()
		t.Fatalf("bucket state before promotion mismatch: %#v", group)
	}
	loaded = reconcileRotationState(loaded, summaries)
	group = loaded.Groups[key]
	if len(group.Bucket1) != len(members) || len(group.Bucket2) != 0 || group.Cycle != 1 {
		tx.Rollback()
		t.Fatalf("empty bucket did not promote bucket2 and increment cycle: %#v", group)
	}
	tx.Rollback()
}

func TestRotationDailyOrderReshufflesAcrossCycleDays(t *testing.T) {
	seed := "rotation-weekday-seed"
	group := &rotationGroupState{Bucket1: []int64{1, 2, 3, 4, 5}, Cycle: 0}
	firsts := map[int64]bool{}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	for i := 0; i < 14; i++ {
		day := time.Date(2026, 12, 7+i, 0, 0, 0, 0, loc).Format("2006-01-02")
		ordered := orderedRotationMembers(group, seed, day, "label:weekday-test")
		firsts[ordered[0]] = true
	}
	if len(firsts) < 2 {
		t.Fatalf("position 1 appears weekday-locked across 14 days: %v", firsts)
	}
}
