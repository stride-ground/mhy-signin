package sched

import (
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/store"
)

const (
	experimentFirstStartMinute = 4*60 + 15
	experimentFirstEndMinute   = 4*60 + 30
)

type PlanMutation struct {
	AffectedGroups []string
	Global         bool
}

type ReplanResult struct {
	Dates          []string          `json:"dates"`
	SkippedDates   map[string]string `json:"skipped_dates"`
	UpdatedJobs    int               `json:"updated_jobs"`
	AffectedGroups []string          `json:"affected_groups"`
}

func newReplanResult() ReplanResult {
	return ReplanResult{Dates: []string{}, SkippedDates: map[string]string{}, AffectedGroups: []string{}}
}

func (s *Scheduler) DoPlanMutation(now time.Time, mutation func() (PlanMutation, error)) (ReplanResult, error) {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	mut, err := mutation()
	if err != nil {
		return newReplanResult(), err
	}
	if !mut.Global && len(mut.AffectedGroups) == 0 {
		return newReplanResult(), nil
	}
	return s.replanCurrentPlanDateLocked(now, mut.AffectedGroups, mut.Global)
}

func (s *Scheduler) ReplanAffected(now time.Time, groupKeys []string) (ReplanResult, error) {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	return s.replanCurrentPlanDateLocked(now, groupKeys, false)
}

func (s *Scheduler) ReplanAll(now time.Time) (ReplanResult, error) {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	return s.replanCurrentPlanDateLocked(now, nil, true)
}

func (s *Scheduler) replanCurrentPlanDateLocked(now time.Time, affectedGroups []string, global bool) (ReplanResult, error) {
	today := localDay(now, s.tz)
	planDate := today
	if !now.Before(windowEndUTC(today, FirstEnd, s.tz)) {
		planDate = now.In(s.tz).AddDate(0, 0, 1).Format("2006-01-02")
	}
	earliest := 0
	if planDate == today {
		earliest = earliestSlotIndex(now, today, FirstStart, FirstEnd, s.tz)
	}
	return s.replanDayLocked(planDate, now, earliest, affectedGroups, global)
}

func experimentCutoffUTC(day string, loc *time.Location) time.Time {
	return parseDay(day, loc).Add(time.Duration(experimentFirstStartMinute) * time.Minute).UTC()
}

func firstWaveJobs(jobs []store.ScheduleJob) map[int64]store.ScheduleJob {
	out := map[int64]store.ScheduleJob{}
	for _, job := range jobs {
		if job.Wave == "first" {
			out[job.AccountID] = job
		}
	}
	return out
}

func dateStarted(jobs []store.ScheduleJob) bool {
	for _, job := range jobs {
		if job.Wave != "first" {
			continue
		}
		if job.Status != "pending" && job.ResultErrorType != "slot_exhausted" {
			return true
		}
	}
	return false
}

func sortedKeys[T any](in map[string]T) []string {
	out := make([]string, 0, len(in))
	for key := range in {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (s *Scheduler) replanDayLocked(day string, now time.Time, earliest int, affectedGroups []string, global bool) (ReplanResult, error) {
	result := newReplanResult()
	settings, err := s.db.GetSchedulerSettings()
	if err != nil {
		return result, err
	}
	snapshot, err := egress.ComputeSnapshot(s.db)
	if err != nil {
		return result, err
	}
	if settings.EgressGapExperimentEnabled {
		if err := egress.CheckCapacity(snapshot); err != nil {
			return result, err
		}
	}
	seed, err := s.db.GetRuntimeState(store.RuntimeStateEgressOrderSeed)
	if err != nil {
		return result, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	jobs, err := store.ListScheduleJobsAllTx(tx, day)
	if err != nil {
		return result, err
	}
	enabled := settings.EgressGapExperimentEnabled
	eligible := !enabled || now.Before(experimentCutoffUTC(day, s.tz))
	if dateStarted(jobs) {
		result.SkippedDates[day] = "already_started"
		if enabled && !eligible {
			updated, err := s.writeCutoffFallbackPlanTx(tx, day, earliest, snapshot, jobs)
			if err != nil {
				return result, err
			}
			result.UpdatedJobs += updated
		}
		return result, tx.Commit()
	}

	updated := 0
	if enabled && eligible {
		updated, err = s.writeExperimentPlanTx(tx, day, seed, snapshot, jobs, affectedGroups, global)
		if err != nil {
			return result, err
		}
		result.UpdatedJobs += updated
		jobs, err = store.ListScheduleJobsAllTx(tx, day)
		if err != nil {
			return result, err
		}
		legacyUpdated, err := s.writeLegacyPlanTx(tx, day, earliest, snapshot, jobs, func(accountID int64) (bool, string) {
			membership := snapshot[accountID]
			return membership.Scope == egress.ScopeNone, ""
		}, false)
		if err != nil {
			return result, err
		}
		result.UpdatedJobs += legacyUpdated
	} else if enabled {
		updated, err := s.writeCutoffFallbackPlanTx(tx, day, earliest, snapshot, jobs)
		if err != nil {
			return result, err
		}
		result.UpdatedJobs += updated
	} else {
		updated, err := s.writeLegacyPlanTx(tx, day, earliest, snapshot, jobs, func(accountID int64) (bool, string) {
			return true, ""
		}, true)
		if err != nil {
			return result, err
		}
		result.UpdatedJobs += updated
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	result.Dates = append(result.Dates, day)
	if global {
		result.AffectedGroups = sortedKeys(egress.GroupSummaries(snapshot))
	} else {
		result.AffectedGroups = append([]string(nil), affectedGroups...)
		sort.Strings(result.AffectedGroups)
	}
	return result, nil
}

func (s *Scheduler) writeExperimentPlanTx(tx *sql.Tx, day, seed string, snapshot egress.Snapshot, jobs []store.ScheduleJob, affectedGroups []string, global bool) (int, error) {
	summaries := egress.GroupSummaries(snapshot)
	state, err := loadRotationStateTx(tx)
	if err != nil {
		return 0, err
	}
	state = reconcileRotationState(state, summaries)
	if err := saveRotationStateTx(tx, state); err != nil {
		return 0, err
	}

	targets := map[string]bool{}
	if global {
		for key := range summaries {
			targets[key] = true
		}
	} else {
		for _, key := range affectedGroups {
			targets[key] = true
		}
	}
	updated := 0
	firstByAccount := firstWaveJobs(jobs)
	for _, job := range jobs {
		if job.Wave != "first" || job.Status != "pending" || job.ScheduleMode != egress.ModeEgressGapV1 || !targets[job.EgressGroupKey] {
			continue
		}
		summary, ok := summaries[job.EgressGroupKey]
		member := false
		if ok {
			for _, accountID := range summary.AccountIDs {
				if accountID == job.AccountID {
					member = true
					break
				}
			}
		}
		if member {
			continue
		}
		if err := store.DeleteScheduleJobTx(tx, job.ID); err != nil {
			return updated, err
		}
		delete(firstByAccount, job.AccountID)
		updated++
	}

	for _, key := range sortedKeys(targets) {
		summary, ok := summaries[key]
		if !ok || len(summary.AccountIDs) == 0 {
			continue
		}
		groupState := state.Groups[key]
		if groupState == nil {
			return updated, fmt.Errorf("missing rotation state for group %s", key)
		}
		ordered := orderedRotationMembers(groupState, seed, day, key)
		nodes := buildExperimentChain(day, key, summary.GroupType, ordered, snapshot, seed, s.tz)
		for _, node := range nodes {
			existing, exists := firstByAccount[node.AccountID]
			if exists && existing.Status != "pending" {
				continue
			}
			if exists {
				if sameExperimentPlan(existing, node) {
					continue
				}
				if err := updatePlanJobTx(tx, existing.ID, node); err != nil {
					return updated, err
				}
			} else {
				if _, created, err := store.InsertScheduleJobTx(tx, node); err != nil {
					return updated, err
				} else if !created {
					return updated, fmt.Errorf("insert experiment schedule job for account %d was ignored", node.AccountID)
				}
			}
			firstByAccount[node.AccountID] = node
			updated++
		}
	}
	return updated, nil
}

func buildExperimentChain(day, groupKey, groupType string, ordered []int64, snapshot egress.Snapshot, seed string, loc *time.Location) []store.ScheduleJob {
	base := parseDay(day, loc)
	firstMinute := egress.DeterministicInt(seed, fmt.Sprintf("%s|%s|first-minute", day, groupKey), experimentFirstStartMinute, experimentFirstEndMinute)
	prev := base.Add(time.Duration(firstMinute) * time.Minute)
	out := []store.ScheduleJob{}
	for index, accountID := range ordered {
		position := index + 1
		jitter := egress.DeterministicInt(seed, fmt.Sprintf("%s|%s|jitter|%d", day, groupKey, position), 20, 39)
		gap := 0
		if position == 1 {
			prev = prev.Add(time.Duration(jitter) * time.Second)
		} else {
			gap = egress.DeterministicInt(seed, fmt.Sprintf("%s|%s|gap|%d", day, groupKey, position), 60, 90)
			prev = prev.Add(time.Duration(gap)*time.Minute + time.Duration(jitter)*time.Second)
		}
		membership := snapshot[accountID]
		out = append(out, store.ScheduleJob{JobDate: day, Wave: "first", AccountID: accountID, ScheduledAt: utcString(prev), Status: "pending", ScheduleMode: egress.ModeEgressGapV1, EgressGroupType: groupType, EgressGroupKey: groupKey, EgressScope: membership.Scope, EgressGroupPosition: position, EgressGapMinutes: gap, EgressJitterSeconds: jitter})
	}
	return out
}

func sameExperimentPlan(existing, job store.ScheduleJob) bool {
	return !existing.SlotValid && existing.ScheduledAt == job.ScheduledAt && existing.Status == "pending" && existing.RunID == 0 && existing.ResultStatus == "" && existing.ResultErrorType == "" && existing.ScheduleMode == job.ScheduleMode && existing.EgressGroupType == job.EgressGroupType && existing.EgressGroupKey == job.EgressGroupKey && existing.EgressScope == job.EgressScope && existing.EgressGroupPosition == job.EgressGroupPosition && existing.EgressGapMinutes == job.EgressGapMinutes && existing.EgressJitterSeconds == job.EgressJitterSeconds && existing.EgressCensoredReason == job.EgressCensoredReason
}

func updatePlanJobTx(tx *sql.Tx, id int64, job store.ScheduleJob) error {
	_, err := tx.Exec(`UPDATE schedule_jobs SET slot_index=NULL,scheduled_at=?,status='pending',run_id=NULL,result_status=NULL,result_error_type=NULL,schedule_mode=?,egress_group_type=?,egress_group_key=?,egress_scope=?,egress_group_position=?,egress_gap_minutes=?,egress_jitter_seconds=?,egress_censored_reason=?,updated_at=? WHERE id=? AND status='pending'`, job.ScheduledAt, job.ScheduleMode, job.EgressGroupType, job.EgressGroupKey, job.EgressScope, job.EgressGroupPosition, job.EgressGapMinutes, job.EgressJitterSeconds, job.EgressCensoredReason, store.Now(), id)
	return err
}

type legacyRequirement func(accountID int64) (bool, string)

func (s *Scheduler) writeLegacyPlanTx(tx *sql.Tx, day string, earliest int, snapshot egress.Snapshot, jobs []store.ScheduleJob, requirement legacyRequirement, rewriteExisting bool) (int, error) {
	firstByAccount := firstWaveJobs(jobs)
	targets := []int64{}
	censored := map[int64]string{}
	for accountID := range snapshot {
		needed, reason := requirement(accountID)
		if !needed {
			continue
		}
		job, exists := firstByAccount[accountID]
		if exists && job.Status != "pending" {
			continue
		}
		if exists && !rewriteExisting {
			continue
		}
		targets = append(targets, accountID)
		censored[accountID] = reason
	}
	if len(targets) == 0 {
		return 0, nil
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i] < targets[j] })
	targetSet := map[int64]bool{}
	for _, id := range targets {
		targetSet[id] = true
	}
	occupied := map[int]bool{}
	for _, job := range jobs {
		if job.Wave != "first" || !job.SlotValid || targetSet[job.AccountID] {
			continue
		}
		occupied[job.SlotIndex] = true
	}
	assignments, overflow := AssignMinuteSlots(targets, FirstEnd-FirstStart, day+"|first", earliest, occupied)
	overflowSet := map[int64]bool{}
	for _, accountID := range overflow {
		overflowSet[accountID] = true
	}
	desired := map[int64]store.ScheduleJob{}
	for accountID, slot := range assignments {
		desired[accountID] = store.ScheduleJob{JobDate: day, Wave: "first", AccountID: accountID, SlotIndex: slot, SlotValid: true, ScheduledAt: scheduledUTC(day, "first", FirstStart, int64(slot), accountID, s.tz), Status: "pending", ScheduleMode: egress.ModeLegacy, EgressCensoredReason: censored[accountID]}
	}
	for _, accountID := range overflow {
		desired[accountID] = store.ScheduleJob{JobDate: day, Wave: "first", AccountID: accountID, ScheduledAt: utcString(windowEndUTC(day, FirstEnd, s.tz)), Status: "skipped", ResultErrorType: "slot_exhausted", ScheduleMode: egress.ModeLegacy, EgressCensoredReason: censored[accountID]}
	}
	for _, accountID := range targets {
		node, ok := desired[accountID]
		if !ok {
			return 0, fmt.Errorf("missing desired legacy plan for account %d", accountID)
		}
		existing, exists := firstByAccount[accountID]
		if !exists || sameLegacyPlan(existing, node) {
			continue
		}
		if _, err := tx.Exec("UPDATE schedule_jobs SET slot_index=NULL,updated_at=? WHERE id=? AND status='pending'", store.Now(), existing.ID); err != nil {
			return 0, err
		}
	}
	updated := 0
	writeNode := func(accountID int64, node store.ScheduleJob) error {
		existing, exists := firstByAccount[accountID]
		if exists {
			if sameLegacyPlan(existing, node) {
				return nil
			}
			if err := updateLegacyPlanJobTx(tx, existing.ID, node); err != nil {
				return err
			}
			updated++
			return nil
		}
		_, created, err := store.InsertScheduleJobTx(tx, node)
		if err != nil {
			return err
		}
		if !created {
			if overflowSet[accountID] {
				return fmt.Errorf("insert slot-exhausted schedule job for account %d was ignored", accountID)
			}
			return fmt.Errorf("insert legacy schedule job for account %d was ignored", accountID)
		}
		updated++
		return nil
	}
	for accountID, slot := range assignments {
		node := desired[accountID]
		node.SlotIndex = slot
		if err := writeNode(accountID, node); err != nil {
			return updated, err
		}
	}
	for _, accountID := range overflow {
		if err := writeNode(accountID, desired[accountID]); err != nil {
			return updated, err
		}
	}
	return updated, nil
}

func sameLegacyPlan(existing, job store.ScheduleJob) bool {
	return existing.SlotValid == job.SlotValid && (!job.SlotValid || existing.SlotIndex == job.SlotIndex) && existing.ScheduledAt == job.ScheduledAt && existing.Status == job.Status && existing.RunID == 0 && existing.ResultStatus == "" && existing.ResultErrorType == job.ResultErrorType && existing.ScheduleMode == egress.ModeLegacy && existing.EgressGroupType == "" && existing.EgressGroupKey == "" && existing.EgressScope == "" && existing.EgressGroupPosition == 0 && existing.EgressGapMinutes == 0 && existing.EgressJitterSeconds == 0 && existing.EgressCensoredReason == job.EgressCensoredReason
}

func updateLegacyPlanJobTx(tx *sql.Tx, id int64, job store.ScheduleJob) error {
	var slot any
	if job.SlotValid {
		slot = job.SlotIndex
	}
	_, err := tx.Exec(`UPDATE schedule_jobs SET slot_index=?,scheduled_at=?,status=?,run_id=NULL,result_status=NULL,result_error_type=?,schedule_mode='legacy',egress_group_type='',egress_group_key='',egress_scope='',egress_group_position=0,egress_gap_minutes=0,egress_jitter_seconds=0,egress_censored_reason=?,updated_at=? WHERE id=?`, slot, job.ScheduledAt, job.Status, nullStringForSQL(job.ResultErrorType), job.EgressCensoredReason, store.Now(), id)
	return err
}

func nullStringForSQL(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Scheduler) writeCutoffFallbackPlanTx(tx *sql.Tx, day string, earliest int, snapshot egress.Snapshot, jobs []store.ScheduleJob) (int, error) {
	updated := 0
	for _, job := range jobs {
		if job.Wave != "first" || job.Status != "pending" || job.ScheduleMode != egress.ModeEgressGapV1 {
			continue
		}
		membership, ok := snapshot[job.AccountID]
		if !ok || membership.Scope == egress.ScopeNone {
			if err := store.DeleteScheduleJobTx(tx, job.ID); err != nil {
				return updated, err
			}
			updated++
		}
	}
	for _, job := range jobs {
		if job.Wave != "first" || job.Status != "pending" || job.ScheduleMode != egress.ModeLegacy || job.EgressCensoredReason != "" {
			continue
		}
		membership, ok := snapshot[job.AccountID]
		if !ok || membership.Scope == egress.ScopeNone {
			continue
		}
		if _, err := tx.Exec("UPDATE schedule_jobs SET egress_censored_reason='after_cutoff',updated_at=? WHERE id=? AND status='pending'", store.Now(), job.ID); err != nil {
			return updated, err
		}
		updated++
	}
	currentJobs, err := store.ListScheduleJobsAllTx(tx, day)
	if err != nil {
		return updated, err
	}
	missingSnapshot := egress.Snapshot{}
	for accountID, membership := range snapshot {
		hasJob := false
		for _, job := range currentJobs {
			if job.Wave == "first" && job.AccountID == accountID {
				hasJob = true
				break
			}
		}
		if !hasJob {
			missingSnapshot[accountID] = membership
		}
	}
	legacyUpdated, err := s.writeLegacyPlanTx(tx, day, earliest, missingSnapshot, currentJobs, func(accountID int64) (bool, string) {
		membership := snapshot[accountID]
		if membership.Scope == egress.ScopeNone {
			return true, ""
		}
		return true, "after_cutoff"
	}, false)
	if err != nil {
		return updated, err
	}
	return updated + legacyUpdated, nil
}
