package sched

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type rotationGroupState struct {
	Bucket1 []int64 `json:"bucket1"`
	Bucket2 []int64 `json:"bucket2"`
	Cycle   int     `json:"cycle"`
}

type egressRotationState struct {
	Groups map[string]*rotationGroupState `json:"groups"`
}

func emptyRotationState() egressRotationState {
	return egressRotationState{Groups: map[string]*rotationGroupState{}}
}

func loadRotationStateTx(tx *sql.Tx) (egressRotationState, error) {
	raw, err := store.GetRuntimeStateTx(tx, store.RuntimeStateEgressOrder)
	if errors.Is(err, store.ErrNotFound) || raw == "" {
		return emptyRotationState(), nil
	}
	if err != nil {
		return emptyRotationState(), err
	}
	state := emptyRotationState()
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return emptyRotationState(), err
	}
	if state.Groups == nil {
		state.Groups = map[string]*rotationGroupState{}
	}
	return state, nil
}

func saveRotationStateTx(tx *sql.Tx, state egressRotationState) error {
	if state.Groups == nil {
		state.Groups = map[string]*rotationGroupState{}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return store.SetRuntimeStateTx(tx, store.RuntimeStateEgressOrder, string(raw))
}

func uniqueSortedIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := []int64{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func filterRotationMembers(ids []int64, members map[int64]bool) []int64 {
	out := []int64{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if members[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func reconcileRotationGroup(group *rotationGroupState, memberIDs []int64) {
	members := map[int64]bool{}
	for _, id := range memberIDs {
		members[id] = true
	}
	group.Bucket1 = filterRotationMembers(group.Bucket1, members)
	group.Bucket2 = filterRotationMembers(group.Bucket2, members)
	known := map[int64]bool{}
	for _, id := range group.Bucket1 {
		known[id] = true
	}
	for _, id := range group.Bucket2 {
		known[id] = true
	}
	newIDs := []int64{}
	for _, id := range memberIDs {
		if !known[id] {
			newIDs = append(newIDs, id)
		}
	}
	newIDs = uniqueSortedIDs(newIDs)
	group.Bucket1 = append(group.Bucket1, newIDs...)
	if len(group.Bucket1) == 0 && len(group.Bucket2) > 0 {
		group.Bucket1 = group.Bucket2
		group.Bucket2 = []int64{}
		group.Cycle++
	}
}

func reconcileRotationState(state egressRotationState, summaries map[string]egress.GroupSummary) egressRotationState {
	if state.Groups == nil {
		state.Groups = map[string]*rotationGroupState{}
	}
	for key := range state.Groups {
		if _, ok := summaries[key]; !ok {
			delete(state.Groups, key)
		}
	}
	for key, summary := range summaries {
		group := state.Groups[key]
		if group == nil {
			group = &rotationGroupState{}
			state.Groups[key] = group
		}
		reconcileRotationGroup(group, summary.AccountIDs)
	}
	return state
}

func deterministicBucketOrder(ids []int64, seed, day, groupKey, bucket string, cycle int) []int64 {
	out := append([]int64(nil), ids...)
	sort.Slice(out, func(i, j int) bool {
		keyI := egress.DeterministicOrderKey(seed, fmt.Sprintf("%s|%s|order-%s|cycle-%d|%d", day, groupKey, bucket, cycle, out[i]))
		keyJ := egress.DeterministicOrderKey(seed, fmt.Sprintf("%s|%s|order-%s|cycle-%d|%d", day, groupKey, bucket, cycle, out[j]))
		if keyI == keyJ {
			return out[i] < out[j]
		}
		return keyI < keyJ
	})
	return out
}

func orderedRotationMembers(group *rotationGroupState, seed, day, groupKey string) []int64 {
	out := deterministicBucketOrder(group.Bucket1, seed, day, groupKey, "b1", group.Cycle)
	out = append(out, deterministicBucketOrder(group.Bucket2, seed, day, groupKey, "b2", group.Cycle)...)
	return out
}

func graduatePosition1Tx(tx *sql.Tx, groupKey string, accountID int64) error {
	if groupKey == "" {
		return nil
	}
	state, err := loadRotationStateTx(tx)
	if err != nil {
		return err
	}
	group := state.Groups[groupKey]
	if group == nil {
		group = &rotationGroupState{}
		state.Groups[groupKey] = group
	}
	inBucket1 := false
	kept := []int64{}
	for _, id := range group.Bucket1 {
		if id == accountID {
			inBucket1 = true
			continue
		}
		kept = append(kept, id)
	}
	group.Bucket1 = kept
	if !inBucket1 {
		for _, id := range group.Bucket2 {
			if id == accountID {
				return saveRotationStateTx(tx, state)
			}
		}
	}
	group.Bucket2 = append(group.Bucket2, accountID)
	return saveRotationStateTx(tx, state)
}
