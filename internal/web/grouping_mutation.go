package web

import (
	"database/sql"
	"errors"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type mutationInputError struct{ message string }

func (e mutationInputError) Error() string { return e.message }

type mutationConflictError struct{ message string }

func (e mutationConflictError) Error() string { return e.message }

type groupingCapacityError struct {
	violations []egress.GroupSummary
}

func (e groupingCapacityError) Error() string { return "出口组启用账号数超过上限" }

func groupingCapacityViolations(err error) ([]egress.GroupSummary, bool) {
	var capacityErr groupingCapacityError
	if errors.As(err, &capacityErr) {
		return capacityErr.violations, true
	}
	return nil, false
}

func isGroupingCapacityError(err error) bool {
	_, ok := groupingCapacityViolations(err)
	return ok
}

func (s *Server) applyGroupingMutation(now time.Time, mutate func(tx *sql.Tx) error) (sched.ReplanResult, error) {
	result, _, err := s.applyGroupingMutationDetailed(now, mutate)
	return result, err
}

func (s *Server) applyGroupingMutationDetailed(now time.Time, mutate func(tx *sql.Tx) error) (sched.ReplanResult, []string, error) {
	var affected []string
	result, err := s.scheduler.DoPlanMutation(now, func() (sched.PlanMutation, error) {
		tx, err := s.db.Begin()
		if err != nil {
			return sched.PlanMutation{}, err
		}
		defer tx.Rollback()
		before, err := egress.ComputeSnapshotTx(tx)
		if err != nil {
			return sched.PlanMutation{}, err
		}
		if err := mutate(tx); err != nil {
			return sched.PlanMutation{}, err
		}
		after, err := egress.ComputeSnapshotTx(tx)
		if err != nil {
			return sched.PlanMutation{}, err
		}
		settings, err := store.GetSchedulerSettingsTx(tx)
		if err != nil {
			return sched.PlanMutation{}, err
		}
		if settings.EgressGapExperimentEnabled {
			if violations := egress.CapacityViolations(after, egress.MaxGroupSize); len(violations) > 0 {
				return sched.PlanMutation{}, groupingCapacityError{violations: violations}
			}
		}
		if err := tx.Commit(); err != nil {
			return sched.PlanMutation{}, err
		}
		affected = egress.AffectedGroupKeys(before, after)
		return sched.PlanMutation{AffectedGroups: affected}, nil
	})
	if err != nil {
		return result, nil, err
	}
	return result, affected, nil
}
