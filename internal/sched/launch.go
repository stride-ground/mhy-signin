package sched

import (
	"errors"
	"time"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func (s *Scheduler) activeLaunchBackoffIDsLocked(now time.Time) []int64 {
	out := []int64{}
	for jobID, until := range s.launchBackoff {
		if !until.After(now) {
			delete(s.launchBackoff, jobID)
			continue
		}
		out = append(out, jobID)
	}
	return out
}

func (s *Scheduler) markLaunchBackoffLocked(jobID int64, now time.Time) {
	s.launchBackoff[jobID] = now.Add(5 * time.Minute)
}

func (s *Scheduler) launchDueJobs(now time.Time) bool {
	s.planMu.Lock()
	excludeIDs := s.activeLaunchBackoffIDsLocked(now)
	s.planMu.Unlock()

	jobs, err := s.db.DueScheduleJobsExcluding(utcString(now), 5, excludeIDs)
	if err != nil {
		s.setLastError(err)
		return true
	}
	hadError := false
	for _, job := range jobs {
		launchThis := false
		s.planMu.Lock()
		account, accountErr := s.db.GetAccount(job.AccountID)
		if accountErr != nil || !account.Enabled {
			_, err := s.db.UpdateScheduleJobStatusWhere(job.ID, "skipped", 0, "", "account_disabled", "status='pending'")
			if err != nil {
				hadError = true
				s.setLastError(err)
			}
			delete(s.launchBackoff, job.ID)
			s.planMu.Unlock()
			continue
		}
		rows, err := s.db.UpdateScheduleJobStatusWhere(job.ID, "queued", 0, "", "", "status='pending'")
		if err != nil {
			hadError = true
			s.setLastError(err)
			s.planMu.Unlock()
			continue
		}
		if rows == 1 {
			launchThis = true
		}
		s.planMu.Unlock()
		if !launchThis {
			continue
		}

		trigger := "schedule"
		if job.Wave == "retry" {
			trigger = "retry"
		}
		runID, startErr := s.runner.Start(job.AccountID, trigger)
		if startErr == nil {
			s.planMu.Lock()
			_, err := s.db.UpdateScheduleJobStatusWhere(job.ID, "queued", runID, "", "", "status='queued' AND run_id IS NULL")
			if err != nil {
				hadError = true
				s.setLastError(err)
			}
			delete(s.launchBackoff, job.ID)
			s.planMu.Unlock()
			continue
		}

		hadError = true
		s.planMu.Lock()
		currentAccount, currentErr := s.db.GetAccount(job.AccountID)
		if errors.Is(currentErr, store.ErrNotFound) || (currentErr == nil && !currentAccount.Enabled) {
			_, err = s.db.UpdateScheduleJobStatusWhere(job.ID, "skipped", 0, "", "account_disabled", "status='queued' AND run_id IS NULL")
			delete(s.launchBackoff, job.ID)
		} else {
			var moved int64
			moved, err = s.db.UpdateScheduleJobStatusWhere(job.ID, "pending", 0, "", "", "status='queued' AND run_id IS NULL")
			if err == nil && moved == 1 {
				s.markLaunchBackoffLocked(job.ID, now)
			}
		}
		if err != nil {
			s.setLastError(err)
		} else {
			s.setLastError(startErr)
		}
		s.planMu.Unlock()
	}
	return hadError
}
