package sched

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

const (
	interruptedRunMessage   = "服务在签到执行期间中断，该次签到未完成；符合规则时会自动补签。"
	dispatchInterruptedText = "调度派发中断，未建立签到执行记录"
)

type terminalJobResult struct {
	RunID            int64
	Status           string
	ErrorType        string
	ErrorMessageSafe string
	SummaryJSON      string
	Linked           bool
}

type finalizeOutcome struct {
	Updated      bool
	Notify       bool
	Notification reconcileNotification
	GraduateKey  string
}

type reconcileNotification struct {
	AccountID         int64
	RunID             int64
	Trigger           string
	Status            string
	ErrorType         string
	Message           string
	SummaryJSON       string
	UseFixedInterrupt bool
}

func (s *Scheduler) ensureRetryJobTx(tx *sql.Tx, firstJob store.ScheduleJob, now time.Time) (int64, bool, error) {
	jobs, err := store.ListScheduleJobsAllTx(tx, firstJob.JobDate)
	if err != nil {
		return 0, false, err
	}
	for _, job := range jobs {
		if job.Wave == "retry" && job.AccountID == firstJob.AccountID {
			return job.ID, true, nil
		}
	}
	if !now.Before(windowEndUTC(firstJob.JobDate, RetryEnd, s.tz)) {
		return 0, false, nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		occupied := map[int]bool{}
		for _, job := range jobs {
			if job.Wave == "retry" && job.SlotValid {
				occupied[job.SlotIndex] = true
			}
		}
		earliest := earliestSlotIndex(now, firstJob.JobDate, RetryStart, RetryEnd, s.tz)
		assignments, overflow := AssignMinuteSlots([]int64{firstJob.AccountID}, RetryEnd-RetryStart, firstJob.JobDate+"|retry", earliest, occupied)
		slot, ok := assignments[firstJob.AccountID]
		if !ok || len(overflow) > 0 {
			return 0, false, nil
		}
		id, created, err := store.InsertScheduleJobTx(tx, store.ScheduleJob{JobDate: firstJob.JobDate, Wave: "retry", AccountID: firstJob.AccountID, SlotIndex: slot, SlotValid: true, ScheduledAt: scheduledUTC(firstJob.JobDate, "retry", RetryStart, int64(slot), firstJob.AccountID, s.tz), Status: "pending", ParentJobID: firstJob.ID})
		if err != nil {
			return 0, false, err
		}
		if created {
			return id, true, nil
		}
		jobs, err = store.ListScheduleJobsAllTx(tx, firstJob.JobDate)
		if err != nil {
			return 0, false, err
		}
		for _, job := range jobs {
			if job.Wave == "retry" && job.AccountID == firstJob.AccountID {
				return job.ID, true, nil
			}
		}
		if attempt == 1 {
			return 0, false, nil
		}
	}
	return 0, false, nil
}

func (s *Scheduler) finalizeJobInTx(tx *sql.Tx, job store.ScheduleJob, result terminalJobResult, now time.Time) (finalizeOutcome, error) {
	outcome := finalizeOutcome{}
	nextStatus := "failed_final"
	if result.Status == "success" {
		nextStatus = "succeeded"
	} else if job.Wave == "first" && isRetryable(result.Status, result.ErrorType) {
		if _, ok, err := s.ensureRetryJobTx(tx, job, now); err != nil {
			return outcome, err
		} else if ok {
			nextStatus = "retry_scheduled"
		}
	}

	var rows int64
	var err error
	if result.Linked {
		rows, err = store.UpdateScheduleJobStatusWhereTx(tx, job.ID, nextStatus, result.RunID, result.Status, result.ErrorType, "status='queued' AND run_id=?", result.RunID)
	} else {
		rows, err = store.UpdateScheduleJobStatusWhereTx(tx, job.ID, nextStatus, 0, result.Status, result.ErrorType, "status='queued' AND run_id IS NULL")
	}
	if err != nil {
		return outcome, err
	}
	if rows != 1 {
		return outcome, nil
	}
	outcome.Updated = true

	if result.Linked && job.Wave == "first" && job.ScheduleMode == egress.ModeEgressGapV1 && job.EgressGroupPosition == 1 && job.EgressGroupKey != "" {
		if err := graduatePosition1Tx(tx, job.EgressGroupKey, job.AccountID); err != nil {
			return outcome, err
		}
		outcome.GraduateKey = job.EgressGroupKey
	}

	if result.Status == "success" || nextStatus == "failed_final" {
		trigger := "schedule"
		if job.Wave == "retry" {
			trigger = "retry"
		}
		outcome.Notify = true
		outcome.Notification = reconcileNotification{AccountID: job.AccountID, RunID: result.RunID, Trigger: trigger, Status: result.Status, ErrorType: result.ErrorType, Message: result.ErrorMessageSafe, SummaryJSON: result.SummaryJSON, UseFixedInterrupt: !result.Linked}
	}
	return outcome, nil
}

func (s *Scheduler) finalizeUnlinkedJob(job store.ScheduleJob, now time.Time) (finalizeOutcome, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return finalizeOutcome{}, err
	}
	defer tx.Rollback()
	outcome, err := s.finalizeJobInTx(tx, job, terminalJobResult{Status: "failed", ErrorType: "dispatch_interrupted", ErrorMessageSafe: dispatchInterruptedText, SummaryJSON: "{}"}, now)
	if err != nil {
		return outcome, err
	}
	if !outcome.Updated {
		return outcome, nil
	}
	if err := tx.Commit(); err != nil {
		return finalizeOutcome{}, err
	}
	return outcome, nil
}

func unlinkedGraceExpired(job store.ScheduleJob, now time.Time) bool {
	updated, err := parseStoreTime(job.UpdatedAt)
	if err != nil {
		return false
	}
	return !updated.After(now.Add(-2 * time.Minute))
}

func (s *Scheduler) replanAfterGraduationLocked(now time.Time, keys map[string]bool) error {
	if len(keys) == 0 {
		return nil
	}
	settings, err := s.db.GetSchedulerSettings()
	if err != nil {
		return err
	}
	if !settings.EgressGapExperimentEnabled {
		return nil
	}
	today := localDay(now, s.tz)
	planDate := today
	if !now.Before(windowEndUTC(today, FirstEnd, s.tz)) {
		planDate = now.In(s.tz).AddDate(0, 0, 1).Format("2006-01-02")
	}
	if !now.Before(experimentCutoffUTC(planDate, s.tz)) {
		return nil
	}
	earliest := 0
	if planDate == today {
		earliest = earliestSlotIndex(now, today, FirstStart, FirstEnd, s.tz)
	}
	groupKeys := []string{}
	for key := range keys {
		groupKeys = append(groupKeys, key)
	}
	_, err = s.replanDayLocked(planDate, now, earliest, groupKeys, false)
	return err
}

func (s *Scheduler) reconcileFinishedJobs(now time.Time) bool {
	jobs, err := s.db.ListScheduleJobsByStatusAll("queued")
	if err != nil {
		s.setLastError(err)
		return true
	}
	notifications := []reconcileNotification{}
	graduateKeys := map[string]bool{}
	hadError := false
	cleanupRecorded := false

	s.planMu.Lock()
	for _, job := range jobs {
		var outcome finalizeOutcome
		if job.RunID == 0 {
			if !unlinkedGraceExpired(job, now) {
				continue
			}
			outcome, err = s.finalizeUnlinkedJob(job, now)
			if err != nil {
				hadError = true
				continue
			}
		} else {
			run, runErr := s.db.GetRun(job.RunID)
			if runErr != nil || run.Status == "running" {
				continue
			}
			tx, txErr := s.db.Begin()
			if txErr != nil {
				hadError = true
				continue
			}
			outcome, err = s.finalizeJobInTx(tx, job, terminalJobResult{RunID: run.ID, Status: run.Status, ErrorType: run.ErrorType, ErrorMessageSafe: run.ErrorMessageSafe, SummaryJSON: run.SummaryJSON, Linked: true}, now)
			if err != nil {
				tx.Rollback()
				hadError = true
				continue
			}
			if !outcome.Updated {
				tx.Rollback()
				continue
			}
			if err := tx.Commit(); err != nil {
				hadError = true
				continue
			}
		}
		if job.RunID == 0 && outcome.Updated {
			hadError = true
			cleanupRecorded = true
			s.setLastError(fmt.Errorf("queued job %d dispatch interrupted", job.ID))
		}
		if outcome.Notify {
			notifications = append(notifications, outcome.Notification)
		}
		if outcome.GraduateKey != "" {
			graduateKeys[outcome.GraduateKey] = true
		}
	}
	if err := s.replanAfterGraduationLocked(now, graduateKeys); err != nil {
		hadError = true
	}
	s.planMu.Unlock()

	s.dispatchReconcileNotifications(notifications)
	if hadError && !cleanupRecorded {
		s.setLastError(errors.New("reconcile finished jobs failed"))
	}
	return hadError
}

func (s *Scheduler) dispatchReconcileNotifications(notifications []reconcileNotification) {
	for _, notification := range notifications {
		account, err := s.db.GetAccount(notification.AccountID)
		if err != nil {
			continue
		}
		message := notification.Message
		if notification.UseFixedInterrupt {
			message = dispatchInterruptedText
		}
		if message == "" {
			if notification.Status == "success" {
				message = "签到成功。"
			} else {
				message = "签到失败，需要手动处理。"
			}
		}
		tasks := signin.TaskResultsFromSummaryJSON(notification.SummaryJSON)
		s.runner.QueueRunNotification(account, notification.RunID, notification.Trigger, notification.Status, notification.ErrorType, message, signin.UserSafeDetailLines(tasks), signin.UserSafeDetailFocus(tasks), runner.IssueKeysFromSummaryJSON(notification.SummaryJSON, tasks), tasks)
	}
}

func (s *Scheduler) cleanupInterruptedRunsAtStartup(now time.Time) {
	notifications := []reconcileNotification{}
	graduateKeys := map[string]bool{}
	hadError := false

	s.planMu.Lock()
	runs, err := s.db.ListRunningRuns()
	if err != nil {
		hadError = true
		runs = nil
	}
	for _, run := range runs {
		tx, txErr := s.db.Begin()
		if txErr != nil {
			hadError = true
			continue
		}
		duration := 0
		if started, parseErr := parseStoreTime(run.StartedAt); parseErr == nil && now.After(started) {
			duration = int(now.Sub(started) / time.Millisecond)
		}
		rows, finishErr := store.FinishRunIfRunningTx(tx, run.ID, "failed", "{}", "interrupted", interruptedRunMessage, "", utcString(now), duration)
		if finishErr != nil {
			tx.Rollback()
			hadError = true
			continue
		}
		discardTx := false
		if rows == 1 {
			job, jobErr := store.GetScheduleJobByRunIDTx(tx, run.ID)
			if jobErr == nil && job.Status == "queued" {
				outcome, finalizeErr := s.finalizeJobInTx(tx, job, terminalJobResult{RunID: run.ID, Status: "failed", ErrorType: "interrupted", ErrorMessageSafe: interruptedRunMessage, SummaryJSON: "{}", Linked: true}, now)
				if finalizeErr != nil {
					tx.Rollback()
					hadError = true
					continue
				}
				if !outcome.Updated {
					discardTx = true
				} else {
					if outcome.Notify {
						notifications = append(notifications, outcome.Notification)
					}
					if outcome.GraduateKey != "" {
						graduateKeys[outcome.GraduateKey] = true
					}
				}
			} else if jobErr != nil && !errors.Is(jobErr, store.ErrNotFound) {
				tx.Rollback()
				hadError = true
				continue
			}
		}
		if discardTx {
			tx.Rollback()
			continue
		}
		if err := tx.Commit(); err != nil {
			hadError = true
		}
	}

	jobs, jobsErr := s.db.ListScheduleJobsByStatusAll("queued")
	if jobsErr != nil {
		hadError = true
	} else {
		for _, job := range jobs {
			if job.RunID != 0 {
				continue
			}
			outcome, finalizeErr := s.finalizeUnlinkedJob(job, now)
			if finalizeErr != nil {
				hadError = true
				continue
			}
			if outcome.Notify {
				notifications = append(notifications, outcome.Notification)
			}
		}
	}
	if err := s.replanAfterGraduationLocked(now, graduateKeys); err != nil {
		hadError = true
	}
	s.planMu.Unlock()
	s.dispatchReconcileNotifications(notifications)
	if hadError {
		s.setLastError(fmt.Errorf("startup interrupted-run cleanup failed"))
	}
}
