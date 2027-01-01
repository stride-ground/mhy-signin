package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestAgentLogsBeforeIDPaginationAndValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	for i := 0; i < 5; i++ {
		if _, err := db.CreateNotificationEvent(store.NotificationEvent{EventType: "failure", Recipient: fmt.Sprintf("page-%d@example.invalid", i), Status: "failed", Subject: "subject", Body: "body"}); err != nil {
			t.Fatal(err)
		}
	}
	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "分页审计",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"notification_events"},
	})
	if status != 201 {
		t.Fatalf("create token status=%d out=%#v", status, created)
	}
	plain := created["token"].(string)
	authz := map[string]string{"Authorization": "Bearer " + plain}

	seen := map[int64]bool{}
	var cursor any
	var firstPageCount float64
	for page := 0; page < 3; page++ {
		path := "/api/agent/logs?types=notification_events&limit=2"
		if page > 0 {
			path += "&before_id=" + fmt.Sprint(cursor)
		}
		status, out := getWithHeaders(t, ts.URL, path, "", authz)
		if status != 200 {
			t.Fatalf("page %d status=%d out=%#v", page, status, out)
		}
		block := out["results"].(map[string]any)["notification_events"].(map[string]any)
		items := block["items"].([]any)
		if page == 0 {
			firstPageCount = block["count"].(float64)
		}
		wantLen := 2
		if page == 2 {
			wantLen = 1
		}
		if len(items) != wantLen || block["count"].(float64) != float64(wantLen) {
			t.Fatalf("page %d count=%v items=%#v", page, block["count"], items)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			id := int64(item["id"].(float64))
			if seen[id] {
				t.Fatalf("page %d duplicated id %d", page, id)
			}
			seen[id] = true
		}
		cursor = block["next_before_id"]
		if page < 2 {
			if block["truncated"] != true || cursor == nil {
				t.Fatalf("page %d should truncate with cursor: %#v", page, block)
			}
			lastID := int64(items[len(items)-1].(map[string]any)["id"].(float64))
			if int64(cursor.(float64)) != lastID {
				t.Fatalf("cursor=%v lastID=%d", cursor, lastID)
			}
		} else if block["truncated"] != false {
			t.Fatalf("last page should not be truncated: %#v", block)
		} else if value, exists := block["next_before_id"]; !exists || value != nil {
			t.Fatalf("last page next_before_id should be explicit null: %#v", block)
		}
	}
	if firstPageCount != 2 || len(seen) != 5 {
		t.Fatalf("pagination did not cover exactly five rows once: first=%v seen=%v", firstPageCount, seen)
	}

	tokenID := int64(created["id"].(float64))
	beforeInvalid, err := db.GetLogAccessToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/agent/logs?types=notification_events&before_id=0",
		"/api/agent/logs?types=notification_events&before_id=abc",
		"/api/agent/logs?types=all&before_id=2",
	} {
		status, out := getWithHeaders(t, ts.URL, path, "", authz)
		if status != 422 {
			t.Fatalf("%s status=%d out=%#v", path, status, out)
		}
	}
	afterInvalid, err := db.GetLogAccessToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if afterInvalid.UseCount != beforeInvalid.UseCount {
		t.Fatalf("invalid before_id consumed token: before=%d after=%d", beforeInvalid.UseCount, afterInvalid.UseCount)
	}

	status, multi := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "多类型分页拒绝",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"audit_logs", "run_records"},
	})
	if status != 201 {
		t.Fatalf("create multi token status=%d out=%#v", status, multi)
	}
	multiAuthz := map[string]string{"Authorization": "Bearer " + multi["token"].(string)}
	for _, path := range []string{
		"/api/agent/logs?before_id=2",
		"/api/agent/logs?types=all&before_id=2",
		"/api/agent/logs?types=audit_logs,run_records&before_id=2",
	} {
		status, out := getWithHeaders(t, ts.URL, path, "", multiAuthz)
		if status != 422 {
			t.Fatalf("%s status=%d out=%#v", path, status, out)
		}
	}
	multiToken, err := db.GetLogAccessToken(int64(multi["id"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	if multiToken.UseCount != 0 {
		t.Fatalf("multi-type before_id rejection consumed token: %#v", multiToken)
	}
}

func TestAgentScheduleJobsEgressExperimentMetadata(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	account, err := db.CreateAccount(store.Account{DisplayName: "实验元数据账号", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	experimentalID, inserted, err := db.InsertScheduleJob(store.ScheduleJob{
		JobDate: "2027-01-02", Wave: "first", AccountID: account.ID, ScheduledAt: store.Now(), Status: "pending",
		ScheduleMode: egress.ModeEgressGapV1, EgressGroupType: egress.GroupTypeProxy, EgressGroupKey: "label:0123456789abcdef",
		EgressScope: netproxy.KindBBS, EgressGroupPosition: 2, EgressGapMinutes: 61, EgressJitterSeconds: 22,
	})
	if err != nil || !inserted {
		t.Fatalf("insert experimental job id=%d inserted=%v err=%v", experimentalID, inserted, err)
	}
	legacyID, inserted, err := db.InsertScheduleJob(store.ScheduleJob{
		JobDate: "2027-01-03", Wave: "first", AccountID: account.ID, ScheduledAt: store.Now(), Status: "pending",
		ScheduleMode: egress.ModeLegacy, EgressCensoredReason: "after_cutoff",
	})
	if err != nil || !inserted {
		t.Fatalf("insert legacy job id=%d inserted=%v err=%v", legacyID, inserted, err)
	}

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "调度元数据",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"schedule_jobs"},
	})
	if status != 201 {
		t.Fatalf("create token status=%d out=%#v", status, created)
	}
	authz := map[string]string{"Authorization": "Bearer " + created["token"].(string)}
	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs?types=schedule_jobs&limit=10", "", authz)
	if status != 200 {
		t.Fatalf("query status=%d out=%#v", status, out)
	}
	items := out["results"].(map[string]any)["schedule_jobs"].(map[string]any)["items"].([]any)
	byID := map[int64]map[string]any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		byID[int64(item["id"].(float64))] = item
	}
	experiment := byID[experimentalID]["egress_experiment"].(map[string]any)
	for key, want := range map[string]any{
		"mode": egress.ModeEgressGapV1, "group_type": egress.GroupTypeProxy, "group_key": "label:0123456789abcdef", "scope": netproxy.KindBBS,
	} {
		if experiment[key] != want {
			t.Fatalf("experiment %s=%v want=%v object=%#v", key, experiment[key], want, experiment)
		}
	}
	if experiment["position"].(float64) != 2 || experiment["gap_minutes"].(float64) != 61 || experiment["jitter_seconds"].(float64) != 22 {
		t.Fatalf("experiment numeric metadata mismatch: %#v", experiment)
	}
	legacy := byID[legacyID]["egress_experiment"].(map[string]any)
	if legacy["mode"] != egress.ModeLegacy || legacy["censored_reason"] != "after_cutoff" {
		t.Fatalf("legacy experiment metadata mismatch: %#v", legacy)
	}
	if _, exists := legacy["group_key"]; exists {
		t.Fatalf("legacy rows must not invent egress keys: %#v", legacy)
	}
	encoded := fmt.Sprintf("%#v", items)
	for _, forbidden := range []string{"raw-label", "example.invalid", "password", "endpoint"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("schedule_jobs output leaked %s: %s", forbidden, encoded)
		}
	}
}
