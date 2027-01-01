package sched

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

const (
	FirstStart = 4*60 + 30
	FirstEnd   = 6 * 60
	RetryStart = 6*60 + 30
	RetryEnd   = 8*60 + 30
)

func StableInt(parts ...any) uint64 {
	payload := []byte{}
	for i, p := range parts {
		if i > 0 {
			payload = append(payload, '|')
		}
		payload = append(payload, fmt.Sprint(p)...)
	}
	sum := sha256.Sum256(payload)
	return binary.BigEndian.Uint64(sum[:8])
}

func AssignMinuteSlots(accountIDs []int64, slotCount int, seed string, earliest int, occupied map[int]bool) (map[int64]int, []int64) {
	used := map[int]bool{}
	for k, v := range occupied {
		used[k] = v
	}
	ordered := append([]int64(nil), accountIDs...)
	sort.Slice(ordered, func(i, j int) bool {
		a, b := StableInt(seed, "order", ordered[i]), StableInt(seed, "order", ordered[j])
		if a == b {
			return ordered[i] < ordered[j]
		}
		return a < b
	})
	assign := map[int64]int{}
	overflow := []int64{}
	for _, id := range ordered {
		preferred := int(StableInt(seed, "slot", id) % uint64(slotCount))
		candidates := []int{}
		if preferred < earliest {
			for x := earliest; x < slotCount; x++ {
				candidates = append(candidates, x)
			}
		} else {
			for x := preferred; x < slotCount; x++ {
				candidates = append(candidates, x)
			}
			for x := earliest; x < preferred; x++ {
				candidates = append(candidates, x)
			}
		}
		chosen := -1
		for _, candidate := range candidates {
			if !used[candidate] {
				chosen = candidate
				break
			}
		}
		if chosen < 0 {
			overflow = append(overflow, id)
		} else {
			assign[id] = chosen
			used[chosen] = true
		}
	}
	return assign, overflow
}

func JitterSeconds(day, wave string, accountID int64) int {
	return 20 + int(StableInt(day, wave, "jitter", accountID)%20)
}

type Scheduler struct {
	db        *store.DB
	runner    *runner.Manager
	tz        *time.Location
	stop      chan struct{}
	mu        sync.Mutex
	running   bool
	lastError string
}

func New(db *store.DB, r *runner.Manager, tzName string) *Scheduler {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	return &Scheduler{db: db, runner: r, tz: loc, stop: make(chan struct{})}
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	go s.loop()
}

func (s *Scheduler) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
}

func (s *Scheduler) loop() {
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.RunOnce()
		}
	}
}

func localDay(now time.Time, loc *time.Location) string { return now.In(loc).Format("2006-01-02") }

func parseDay(day string, loc *time.Location) time.Time {
	date, _ := time.ParseInLocation("2006-01-02", day, loc)
	return date
}

func windowEndUTC(day string, minuteOfDay int, loc *time.Location) time.Time {
	return parseDay(day, loc).Add(time.Duration(minuteOfDay) * time.Minute).UTC()
}

func scheduledUTC(day, wave string, minuteOfDay, slot, accountID int64, loc *time.Location) string {
	date := parseDay(day, loc)
	local := date.Add(time.Duration(minuteOfDay+slot)*time.Minute + time.Duration(JitterSeconds(day, wave, accountID))*time.Second)
	return local.UTC().Format("2006-01-02T15:04:05.999999+00:00")
}

func earliestSlotIndex(now time.Time, day string, startMinute, endMinute int, loc *time.Location) int {
	localNow := now.In(loc)
	today := localDay(now, loc)
	if today != day {
		if day < today {
			return endMinute - startMinute
		}
		return 0
	}
	curMinute := localNow.Hour()*60 + localNow.Minute()
	if curMinute <= startMinute {
		return 0
	}
	if curMinute >= endMinute {
		return endMinute - startMinute
	}
	return curMinute - startMinute
}

func utcString(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.999999+00:00")
}

func (s *Scheduler) RunOnce() { s.RunOnceAt(time.Now()) }

func (s *Scheduler) RunOnceAt(now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			s.mu.Lock()
			s.lastError = fmt.Sprint(r)
			s.mu.Unlock()
		}
	}()
	today := localDay(now, s.tz)
	planDate := today
	if !now.Before(windowEndUTC(today, FirstEnd, s.tz)) {
		planDate = now.In(s.tz).AddDate(0, 0, 1).Format("2006-01-02")
	}
	earliest := 0
	if planDate == today {
		earliest = earliestSlotIndex(now, today, FirstStart, FirstEnd, s.tz)
	}
	if err := s.ensureFirstWavePlan(planDate, earliest); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return
	}
	launchHadError := s.launchDueJobs(now)
	s.reconcileFinishedJobs(now)
	s.runner.ProcessDueNotifications(1)
	if !launchHadError {
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
	}
}

func (s *Scheduler) ensureFirstWavePlan(day string, earliest int) error {
	accounts, err := s.db.ListAccounts(true)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return nil
	}
	jobs, err := s.db.ListScheduleJobs(day, 300)
	if err != nil {
		return err
	}
	existing := map[int64]bool{}
	occupied := map[int]bool{}
	for _, job := range jobs {
		if job.Wave != "first" {
			continue
		}
		existing[job.AccountID] = true
		if job.SlotValid {
			occupied[job.SlotIndex] = true
		}
	}
	missing := []int64{}
	for _, account := range accounts {
		if !existing[account.ID] {
			missing = append(missing, account.ID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	assignments, overflow := AssignMinuteSlots(missing, FirstEnd-FirstStart, day+"|first", earliest, occupied)
	for accountID, slot := range assignments {
		_, _, err := s.db.InsertScheduleJob(store.ScheduleJob{JobDate: day, Wave: "first", AccountID: accountID, SlotIndex: slot, SlotValid: true, ScheduledAt: scheduledUTC(day, "first", FirstStart, int64(slot), accountID, s.tz), Status: "pending"})
		if err != nil {
			return err
		}
	}
	for _, accountID := range overflow {
		_, _, err := s.db.InsertScheduleJob(store.ScheduleJob{JobDate: day, Wave: "first", AccountID: accountID, SlotIndex: 0, ScheduledAt: utcString(windowEndUTC(day, FirstEnd, s.tz)), Status: "skipped", ResultErrorType: "slot_exhausted"})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Scheduler) launchDueJobs(now time.Time) bool {
	jobs, err := s.db.DueScheduleJobs(utcString(now), 5)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return true
	}
	hadError := false
	for _, job := range jobs {
		account, err := s.db.GetAccount(job.AccountID)
		if err != nil || !account.Enabled {
			_ = s.db.UpdateScheduleJobStatus(job.ID, "skipped", 0, "", "account_disabled")
			continue
		}
		trigger := "schedule"
		if job.Wave == "retry" {
			trigger = "retry"
		}
		runID, err := s.runner.Start(job.AccountID, trigger)
		if err != nil {
			s.mu.Lock()
			s.lastError = err.Error()
			s.mu.Unlock()
			hadError = true
			continue
		}
		_ = s.db.UpdateScheduleJobStatus(job.ID, "queued", runID, "", "")
	}
	return hadError
}

func isRetryable(status, errorType string) bool {
	return (status == "failed" || status == "partial") && errorType != "credential_expired" && errorType != "reauth_required" && errorType != "captcha" && status != "captcha"
}

func (s *Scheduler) reconcileFinishedJobs(now time.Time) {
	jobs, err := s.db.ListScheduleJobsByStatus("queued", 500)
	if err != nil {
		return
	}
	for _, job := range jobs {
		if job.Status != "queued" || job.RunID == 0 {
			continue
		}
		run, err := s.db.GetRun(job.RunID)
		if err != nil || run.Status == "running" {
			continue
		}
		nextStatus := "failed_final"
		if run.Status == "success" {
			nextStatus = "succeeded"
		} else if job.Wave == "first" && isRetryable(run.Status, run.ErrorType) {
			if _, ok := s.ensureRetryJob(job, now); ok {
				nextStatus = "retry_scheduled"
			}
		}
		_ = s.db.UpdateScheduleJobStatus(job.ID, nextStatus, job.RunID, run.Status, run.ErrorType)
		if run.Status == "success" || nextStatus == "failed_final" {
			if account, err := s.db.GetAccount(job.AccountID); err == nil {
				message := run.ErrorMessageSafe
				if message == "" {
					if run.Status == "success" {
						message = "签到成功。"
					} else {
						message = "签到失败，需要手动处理。"
					}
				}
				trigger := "schedule"
				if job.Wave == "retry" {
					trigger = "retry"
				}
				tasks := signin.TaskResultsFromSummaryJSON(run.SummaryJSON)
				s.runner.QueueRunNotification(account, run.ID, trigger, run.Status, run.ErrorType, message, signin.UserSafeDetailLines(tasks), signin.UserSafeDetailFocus(tasks), runner.IssueKeysFromSummaryJSON(run.SummaryJSON, tasks), tasks)
			}
		}
	}
}

func (s *Scheduler) ensureRetryJob(firstJob store.ScheduleJob, now time.Time) (int64, bool) {
	jobs, err := s.db.ListScheduleJobs(firstJob.JobDate, 500)
	if err == nil {
		for _, job := range jobs {
			if job.Wave == "retry" && job.AccountID == firstJob.AccountID {
				return job.ID, true
			}
		}
	}
	if !now.Before(windowEndUTC(firstJob.JobDate, RetryEnd, s.tz)) {
		return 0, false
	}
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
		return 0, false
	}
	id, created, err := s.db.InsertScheduleJob(store.ScheduleJob{JobDate: firstJob.JobDate, Wave: "retry", AccountID: firstJob.AccountID, SlotIndex: slot, SlotValid: true, ScheduledAt: scheduledUTC(firstJob.JobDate, "retry", RetryStart, int64(slot), firstJob.AccountID, s.tz), Status: "pending", ParentJobID: firstJob.ID})
	return id, err == nil && (created || id != 0)
}

func (s *Scheduler) Status() map[string]any { return s.StatusAt(time.Now()) }

func (s *Scheduler) StatusAt(now time.Time) map[string]any {
	day := localDay(now, s.tz)
	jobs, _ := s.db.ListUpcomingScheduleJobs(day, 100)
	pending, _ := s.db.CountPendingNotifications()
	counts := map[string]int{}
	var next string
	accountNames := map[int64]string{}
	for i := range jobs {
		j := &jobs[i]
		counts[j.Status]++
		if j.Status == "pending" && (next == "" || j.ScheduledAt < next) {
			next = j.ScheduledAt
		}
		if name, ok := accountNames[j.AccountID]; ok {
			j.DisplayName = name
		} else if account, err := s.db.GetAccount(j.AccountID); err == nil {
			accountNames[j.AccountID] = account.DisplayName
			j.DisplayName = account.DisplayName
		} else {
			j.DisplayName = "已删除账号"
		}
	}
	s.mu.Lock()
	last := s.lastError
	running := s.running
	s.mu.Unlock()
	return map[string]any{"running": running, "timezone": s.tz.String(), "date": day, "next_run_at": next, "pending_notifications": pending, "status_counts": counts, "jobs": jobs, "last_error": last}
}
