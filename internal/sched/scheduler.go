package sched

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/internal/runner"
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
	db            *store.DB
	runner        *runner.Manager
	startRun      func(accountID int64, trigger string) (int64, error)
	tz            *time.Location
	stop          chan struct{}
	mu            sync.Mutex
	planMu        sync.Mutex
	running       bool
	lastError     string
	launchBackoff map[int64]time.Time
	cleanupOnce   sync.Once
}

func New(db *store.DB, r *runner.Manager, tzName string) *Scheduler {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	s := &Scheduler{db: db, runner: r, tz: loc, stop: make(chan struct{}), launchBackoff: map[int64]time.Time{}}
	s.startRun = r.Start
	return s
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.cleanupOnce.Do(func() {
		s.cleanupInterruptedRunsAtStartup(time.Now())
	})
	s.mu.Lock()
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

func parseStoreTime(value string) (time.Time, error) {
	return time.Parse("2006-01-02T15:04:05.999999+00:00", value)
}

func (s *Scheduler) setLastError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.lastError = err.Error()
	s.mu.Unlock()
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
	reconcileHadError := s.reconcileFinishedJobs(now)
	if err := s.ensureFirstWavePlanAt(planDate, now, earliest); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return
	}
	launchHadError := s.launchDueJobs(now)
	s.runner.ProcessDueNotifications(1)
	if !launchHadError && !reconcileHadError {
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
	}
}

func (s *Scheduler) ensureFirstWavePlanAt(day string, now time.Time, earliest int) error {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	_, err := s.replanDayLocked(day, now, earliest, nil, true)
	return err
}

func isRetryable(status, errorType string) bool {
	return (status == "failed" || status == "partial") && errorType != "credential_expired" && errorType != "reauth_required" && errorType != "captcha" && status != "captcha"
}

func (s *Scheduler) Status() map[string]any { return s.StatusAt(time.Now()) }

func (s *Scheduler) StatusAt(now time.Time) map[string]any {
	day := localDay(now, s.tz)
	jobs, _ := s.db.ListUpcomingScheduleJobs(day, 101)
	jobsTruncated := len(jobs) > 100
	if jobsTruncated {
		jobs = jobs[:100]
	}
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
	return map[string]any{"running": running, "timezone": s.tz.String(), "date": day, "next_run_at": next, "pending_notifications": pending, "status_counts": counts, "jobs": jobs, "jobs_truncated": jobsTruncated, "last_error": last}
}
