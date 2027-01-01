package sched

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func schedulerFixture(t *testing.T) (*store.DB, *runner.Manager, *Scheduler) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "scheduler-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	rm := runner.NewManager(db, box, "Asia/Shanghai", "")
	sc := New(db, rm, "Asia/Shanghai")
	return db, rm, sc
}

func createEnabledAccount(t *testing.T, db *store.DB, name string) store.Account {
	t.Helper()
	device, _ := json.Marshal(map[string]any{})
	task, _ := json.Marshal(map[string]any{})
	a, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, DeviceJSON: string(device), TaskConfigJSON: string(task)})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func shanghai(y int, mo time.Month, d, h, mi int) time.Time {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	return time.Date(y, mo, d, h, mi, 0, 0, loc)
}

func TestAddedAccountAfterWindowIsScheduledForTomorrowAndVisible(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	a := createEnabledAccount(t, db, "下午新增账号")
	now := shanghai(2026, 12, 6, 16, 0)
	sc.RunOnceAt(now)
	jobs, err := db.ListUpcomingScheduleJobs("2026-12-06", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs len %d", len(jobs))
	}
	job := jobs[0]
	if job.AccountID != a.ID || job.JobDate != "2026-12-07" || job.Wave != "first" || job.Status != "pending" {
		t.Fatalf("unexpected job %#v", job)
	}
	status := sc.StatusAt(now)
	if status["next_run_at"] == "" || status["next_run_at"] == nil {
		t.Fatalf("next_run_at missing: %#v", status)
	}
	statusJobs := status["jobs"].([]store.ScheduleJob)
	if len(statusJobs) != 1 || statusJobs[0].DisplayName != "下午新增账号" {
		t.Fatalf("display name missing: %#v", statusJobs)
	}
}

func TestAccountsAddedBeforeWindowArePlannedIncrementally(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	first := createEnabledAccount(t, db, "第一账号")
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 0))
	second := createEnabledAccount(t, db, "第二账号")
	sc.RunOnceAt(shanghai(2026, 12, 7, 4, 40))
	jobs, err := db.ListScheduleJobs("2026-12-07", 20)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	slots := map[int]bool{}
	for _, job := range jobs {
		if job.Wave != "first" || job.Status != "pending" {
			continue
		}
		seen[job.AccountID] = true
		if slots[job.SlotIndex] {
			t.Fatalf("duplicate slot %d", job.SlotIndex)
		}
		slots[job.SlotIndex] = true
	}
	if !seen[first.ID] || !seen[second.ID] {
		t.Fatalf("missing account jobs: %#v", jobs)
	}
}

func TestQueuedSuccessfulJobReconcilesToSucceeded(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	a := createEnabledAccount(t, db, "成功账号")
	now := shanghai(2026, 12, 7, 5, 0)
	run, err := db.CreateRun(a.ID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "success", `{}`, "", "签到成功。", "", 1000); err != nil {
		t.Fatal(err)
	}
	_, _, err = db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: a.ID, SlotIndex: 1, SlotValid: true, ScheduledAt: scheduledUTC("2026-12-07", "first", FirstStart, 1, a.ID, sc.tz), Status: "queued", RunID: run.ID})
	if err != nil {
		t.Fatal(err)
	}
	sc.RunOnceAt(now)
	job, err := db.FirstWaveJob("2026-12-07", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "succeeded" || job.ResultStatus != "success" {
		t.Fatalf("unexpected reconciled job %#v", job)
	}
}

func TestRetryableFailureSchedulesRetryAndUsesFrontendStatuses(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	a := createEnabledAccount(t, db, "失败账号")
	now := shanghai(2026, 12, 7, 6, 40)
	run, err := db.CreateRun(a.ID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "partial", `{}`, "failure", "部分失败", "", 1000); err != nil {
		t.Fatal(err)
	}
	_, _, err = db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: a.ID, SlotIndex: 2, SlotValid: true, ScheduledAt: scheduledUTC("2026-12-07", "first", FirstStart, 2, a.ID, sc.tz), Status: "queued", RunID: run.ID})
	if err != nil {
		t.Fatal(err)
	}
	sc.RunOnceAt(now)
	firstJob, err := db.FirstWaveJob("2026-12-07", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if firstJob.Status != "retry_scheduled" || firstJob.ResultStatus != "partial" {
		t.Fatalf("unexpected first job %#v", firstJob)
	}
	jobs, err := db.ListScheduleJobs("2026-12-07", 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, job := range jobs {
		if job.Wave == "retry" && job.AccountID == a.ID {
			found = true
			if job.Status != "pending" || !job.SlotValid {
				t.Fatalf("unexpected retry job %#v", job)
			}
		}
	}
	if !found {
		t.Fatal("retry job missing")
	}
}

func TestScheduledCaptchaNotificationUsesStoredTaskDetails(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()
	a := createEnabledAccount(t, db, "验证码账号")
	a.NotifyEmailEnabled = true
	a.NotifyEmail = "user@example.com"
	a.NotifyOnCaptcha = true
	if _, err := db.UpdateAccount(a); err != nil {
		t.Fatal(err)
	}
	now := shanghai(2026, 12, 7, 5, 0)
	summary := `{"task_results":[{"key":"mihoyobbs","name":"米游社社区签到","status":"captcha","reason":"触发验证码，社区签到未完成"},{"key":"games.cn.genshin","name":"原神游戏签到","status":"success"}]}`
	run, err := db.CreateRun(a.ID, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "captcha", summary, "captcha", "社区签到触发验证码", "", 1000); err != nil {
		t.Fatal(err)
	}
	_, _, err = db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: a.ID, SlotIndex: 3, SlotValid: true, ScheduledAt: scheduledUTC("2026-12-07", "first", FirstStart, 3, a.ID, sc.tz), Status: "queued", RunID: run.ID})
	if err != nil {
		t.Fatal(err)
	}
	sc.RunOnceAt(now)

	events, err := db.ListNotificationEvents(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("notification events len=%d", len(events))
	}
	if !strings.Contains(events[0].Subject, "需要完成验证码（米游社社区签到）") {
		t.Fatalf("notification subject missing task focus: %q", events[0].Subject)
	}
	body := events[0].Body
	for _, want := range []string{
		"米游社社区签到：需要验证码（触发验证码，社区签到未完成）",
		"原神游戏签到：成功",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("scheduled notification body missing %q:\n%s", want, body)
		}
	}
}
