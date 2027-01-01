package sched

import (
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestLaunchDueJobsErrorSurvivesSuccessfulPlanning(t *testing.T) {
	db, rm, sc := schedulerFixture(t)
	defer db.Close()
	defer rm.Close()

	account := createEnabledAccount(t, db, "派发错误账号")
	now := shanghai(2026, 12, 7, 5, 0)
	_, _, err := db.InsertScheduleJob(store.ScheduleJob{JobDate: localDay(now, sc.tz), Wave: "first", AccountID: account.ID, SlotIndex: 4, SlotValid: true, ScheduledAt: utcString(now.Add(-time.Minute)), Status: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE run_records"); err != nil {
		t.Fatal(err)
	}

	sc.RunOnceAt(now)
	status := sc.StatusAt(now)
	lastError, _ := status["last_error"].(string)
	if lastError == "" {
		t.Fatal("launchDueJobs error was cleared by the end of RunOnceAt")
	}
}
