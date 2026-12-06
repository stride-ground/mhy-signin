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
func (s *Scheduler) Stop() { close(s.stop) }
func (s *Scheduler) loop() {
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
func scheduledUTC(day, wave string, minuteOfDay, slot, accountID int64, loc *time.Location) string {
	date, _ := time.ParseInLocation("2006-01-02", day, loc)
	local := date.Add(time.Duration(minuteOfDay+slot)*time.Minute + time.Duration(JitterSeconds(day, wave, accountID))*time.Second)
	return local.UTC().Format("2006-01-02T15:04:05.999999+00:00")
}

func (s *Scheduler) RunOnce() {
	defer func() {
		if r := recover(); r != nil {
			s.mu.Lock()
			s.lastError = fmt.Sprint(r)
			s.mu.Unlock()
		}
	}()
	now := time.Now()
	day := localDay(now, s.tz)
	accounts, err := s.db.ListAccounts(true)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return
	}
	ids := []int64{}
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	// 只在当天首波窗口前后建立计划；如果已经过窗口，从下一可用分钟开始。
	startMinute := int64(FirstStart)
	slotCount := FirstEnd - FirstStart
	localNow := now.In(s.tz)
	earliest := 0
	curMinute := localNow.Hour()*60 + localNow.Minute()
	if curMinute > FirstStart {
		earliest = curMinute - FirstStart
	}
	if curMinute < FirstEnd {
		assignments, _ := AssignMinuteSlots(ids, slotCount, day+"|first", earliest, map[int]bool{})
		for id, slot := range assignments {
			_, _ = s.db.UpsertScheduleJob(store.ScheduleJob{JobDate: day, Wave: "first", AccountID: id, SlotIndex: slot, ScheduledAt: scheduledUTC(day, "first", int64(startMinute), int64(slot), id, s.tz), Status: "pending"})
		}
	}
	// 启动到期 job。
	jobs, err := s.db.DueScheduleJobs(store.Now(), 5)
	if err == nil {
		for _, job := range jobs {
			runID, err := s.runner.Start(job.AccountID, "auto")
			if err != nil {
				_ = s.db.UpdateScheduleJobStatus(job.ID, "failed", 0, "", "")
				continue
			}
			_ = s.db.UpdateScheduleJobStatus(job.ID, "running", runID, "", "")
		}
	}
	// 回收 running job 并根据结果安排 retry。
	all, _ := s.db.ListScheduleJobs(day, 300)
	for _, job := range all {
		if job.Status != "running" || job.RunID == 0 {
			continue
		}
		run, err := s.db.GetRun(job.RunID)
		if err != nil || run.Status == "running" {
			continue
		}
		_ = s.db.UpdateScheduleJobStatus(job.ID, "finished", job.RunID, run.Status, run.ErrorType)
		if job.Wave == "first" && (run.Status == "failed" || run.Status == "partial") && run.ErrorType != "credential_expired" && run.ErrorType != "captcha" {
			slotCount := RetryEnd - RetryStart
			seed := day + "|retry"
			assignments, _ := AssignMinuteSlots([]int64{job.AccountID}, slotCount, seed, 0, map[int]bool{})
			slot := assignments[job.AccountID]
			_, _ = s.db.UpsertScheduleJob(store.ScheduleJob{JobDate: day, Wave: "retry", AccountID: job.AccountID, SlotIndex: slot, ScheduledAt: scheduledUTC(day, "retry", RetryStart, int64(slot), job.AccountID, s.tz), Status: "pending", ParentJobID: job.ID})
		}
	}
	s.runner.ProcessDueNotifications(1)
}

func (s *Scheduler) Status() map[string]any {
	now := time.Now()
	day := localDay(now, s.tz)
	jobs, _ := s.db.ListScheduleJobs(day, 200)
	pending, _ := s.db.CountPendingNotifications()
	counts := map[string]int{}
	var next string
	for _, j := range jobs {
		counts[j.Status]++
		if j.Status == "pending" && (next == "" || j.ScheduledAt < next) {
			next = j.ScheduledAt
		}
	}
	s.mu.Lock()
	last := s.lastError
	running := s.running
	s.mu.Unlock()
	return map[string]any{"running": running, "timezone": s.tz.String(), "date": day, "next_run_at": next, "pending_notifications": pending, "status_counts": counts, "jobs": jobs, "last_error": last}
}
