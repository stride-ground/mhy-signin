package sched

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestScheduleVector(t *testing.T) {
	var v struct {
		AccountIDs  []int64        `json:"account_ids"`
		Seed        string         `json:"seed"`
		SlotCount   int            `json:"slot_count"`
		Earliest    int            `json:"earliest_index"`
		Occupied    []int          `json:"occupied_slots"`
		Assignments map[string]int `json:"assignments"`
		Jitter      map[string]int `json:"jitter_seconds"`
	}
	data, err := os.ReadFile("../../testvectors/scheduler.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	occ := map[int]bool{}
	for _, x := range v.Occupied {
		occ[x] = true
	}
	assign, overflow := AssignMinuteSlots(v.AccountIDs, v.SlotCount, v.Seed, v.Earliest, occ)
	if len(overflow) != 0 {
		t.Fatalf("overflow %v", overflow)
	}
	for id, want := range v.Assignments {
		var got int
		for actual, x := range assign {
			if jsonNumber(actual) == id {
				got = x
			}
		}
		if got != want {
			t.Errorf("%s got %d want %d", id, got, want)
		}
	}
	for id, want := range v.Jitter {
		var actual int64
		for _, x := range v.AccountIDs {
			if jsonNumber(x) == id {
				actual = x
			}
		}
		if got := JitterSeconds("2026-12-07", "first", actual); got != want {
			t.Errorf("jitter %s got %d want %d", id, got, want)
		}
	}
}
func jsonNumber(v int64) string { return fmt.Sprint(v) }
