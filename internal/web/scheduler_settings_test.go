package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func schedulerTestTaskConfig() string {
	raw, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": true},
		"games":     map[string]any{"cn": map[string]any{"enable": false}},
	})
	return string(raw)
}

func createSchedulerTestAccount(t *testing.T, db *store.DB, name string) store.Account {
	t.Helper()
	account, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestSchedulerSettingsGetPatchAuditAndValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, out := requestJSON(t, http.MethodGet, ts.URL, "/api/settings/scheduler", "", "", nil)
	if status == 200 {
		t.Fatalf("anonymous scheduler settings GET succeeded: %#v", out)
	}
	status, getOut := requestJSON(t, http.MethodGet, ts.URL, "/api/settings/scheduler", cookie, "", nil)
	if status != 200 {
		t.Fatalf("GET status=%d out=%#v", status, getOut)
	}
	if getOut["egress_gap_experiment_enabled"] != false {
		t.Fatalf("experiment must default off: %#v", getOut)
	}
	fixed := nestedMap(t, getOut, "fixed_parameters")
	if fixed["capacity_per_group"].(float64) != 9 || fixed["retry_window_local"] != "06:30-08:30" {
		t.Fatalf("fixed parameters wrong: %#v", fixed)
	}
	grouping := nestedMap(t, getOut, "grouping")
	if grouping["valid"] != true || grouping["capacity_limit"].(float64) != 9 {
		t.Fatalf("grouping summary wrong: %#v", grouping)
	}

	status, out = patch(t, ts.URL, "/api/settings/scheduler", cookie, "", map[string]any{"egress_gap_experiment_enabled": true})
	if status != 403 {
		t.Fatalf("missing csrf status=%d out=%#v", status, out)
	}
	status, out = patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true, "unexpected": true})
	if status != 422 {
		t.Fatalf("unknown field status=%d out=%#v", status, out)
	}

	createSchedulerTestAccount(t, db, "设置实验账号")
	status, patched := patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true})
	if status != 200 {
		t.Fatalf("PATCH enable status=%d out=%#v", status, patched)
	}
	if patched["egress_gap_experiment_enabled"] != true {
		t.Fatalf("patch did not enable: %#v", patched)
	}
	replan := nestedMap(t, patched, "replan_result")
	if _, ok := replan["updated_jobs"]; !ok {
		t.Fatalf("replan result missing: %#v", replan)
	}
	settings, err := db.GetSchedulerSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !settings.EgressGapExperimentEnabled {
		t.Fatal("setting was not persisted")
	}
	if patched["last_change"] == nil {
		t.Fatalf("last change missing: %#v", patched)
	}
	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, log := range logs {
		if log.Action == "settings.scheduler.update" {
			found = true
			if strings.Contains(log.DetailJSONSafe, "endpoint") || strings.Contains(log.DetailJSONSafe, "label") {
				t.Fatalf("scheduler settings audit leaked grouping detail: %s", log.DetailJSONSafe)
			}
		}
	}
	if !found {
		t.Fatal("settings.scheduler.update audit missing")
	}
}

func TestSchedulerSettingsCapacityConflictDoesNotEnable(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	for i := 0; i < 10; i++ {
		createSchedulerTestAccount(t, db, "容量设置账号"+fmtInt(int64(i)))
	}
	status, out := patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true})
	if status != 409 {
		t.Fatalf("capacity patch status=%d out=%#v", status, out)
	}
	if out["error"] != "capacity_exceeded" {
		t.Fatalf("capacity error missing: %#v", out)
	}
	violations, ok := out["capacity_violations"].([]any)
	if !ok || len(violations) == 0 {
		t.Fatalf("capacity violations missing: %#v", out)
	}
	settings, err := db.GetSchedulerSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.EgressGapExperimentEnabled {
		t.Fatal("capacity rejection must not enable experiment")
	}
}

func TestSchedulerSettingsGroupingWarnings(t *testing.T) {
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(key, "")
	}
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)

	proxyA, err := db.CreateProxy(store.Proxy{Name: "标签代理", Scheme: "http", Host: "shared.example.invalid", Port: 8080, EgressGroupLabel: "共同出口", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProxy(store.Proxy{Name: "未标代理", Scheme: "http", Host: "shared.example.invalid", Port: 8080, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	systemAccount := createSchedulerTestAccount(t, db, "system账号")
	directAccount := createSchedulerTestAccount(t, db, "direct账号")
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: directAccount.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeDirect, FailurePolicy: netproxy.PolicyFallbackDirect}); err != nil {
		t.Fatal(err)
	}
	proxyAccount := createSchedulerTestAccount(t, db, "proxy账号")
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: proxyAccount.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyA.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	_ = systemAccount

	status, out := requestJSON(t, http.MethodGet, ts.URL, "/api/settings/scheduler", cookie, "", nil)
	if status != 200 {
		t.Fatalf("GET status=%d out=%#v", status, out)
	}
	grouping := nestedMap(t, out, "grouping")
	if grouping["system_direct_overlap_warning"] != true {
		t.Fatalf("system/direct overlap warning missing: %#v", grouping)
	}
	warnings, ok := grouping["label_warnings"].([]any)
	if !ok || len(warnings) != 1 {
		t.Fatalf("single-sided label warning missing: %#v", grouping)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "shared.example.invalid") {
		t.Fatal("grouping response leaked endpoint host")
	}
	groups, ok := grouping["groups"].([]any)
	if !ok || len(groups) != 3 {
		t.Fatalf("expected system/direct/proxy groups, got %#v", grouping["groups"])
	}
}

func TestAdminSchedulerJobsTruncatedSentinel(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)
	for i := 0; i < 51; i++ {
		account := createSchedulerTestAccount(t, db, "截断账号"+fmtInt(int64(i)))
		for _, wave := range []string{"first", "retry"} {
			_, _, err := db.InsertScheduleJob(store.ScheduleJob{JobDate: "2099-01-01", Wave: wave, AccountID: account.ID, ScheduledAt: "2099-01-01T00:00:00+00:00", Status: "pending", ScheduleMode: egress.ModeEgressGapV1, EgressGroupType: egress.GroupTypeSystem, EgressGroupKey: egress.GroupTypeSystem, EgressScope: netproxy.KindBBS, EgressGroupPosition: 1})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	status, out := requestJSON(t, http.MethodGet, ts.URL, "/api/admin/scheduler", cookie, "", nil)
	if status != 200 {
		t.Fatalf("scheduler status=%d out=%#v", status, out)
	}
	if out["jobs_truncated"] != true {
		t.Fatalf("jobs_truncated missing: %#v", out)
	}
	jobs, ok := out["jobs"].([]any)
	if !ok || len(jobs) != 100 {
		t.Fatalf("expected exactly 100 displayed jobs, got %d %#v", len(jobs), out)
	}
}
