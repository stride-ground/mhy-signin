package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestProxyEgressLabelAndInUseDisableProtection(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, created := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "保护代理", "scheme": "http", "host": "protected.example.invalid", "port": 8080, "egress_group_label": "  同一   出口  "})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}
	proxyID := int64(created["id"].(float64))
	if created["egress_group_label"] != "同一 出口" {
		t.Fatalf("label not normalized: %#v", created)
	}

	status, out := patch(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, map[string]any{"egress_group_label": "bad\nlabel"})
	if status != 422 {
		t.Fatalf("control-character label status=%d out=%#v", status, out)
	}

	account, err := db.CreateAccount(store.Account{DisplayName: "保护账号", Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	status, out = patch(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, map[string]any{"enabled": false})
	if status != 409 {
		t.Fatalf("disable in-use proxy status=%d out=%#v", status, out)
	}
	proxy, err := db.GetProxy(proxyID)
	if err != nil {
		t.Fatal(err)
	}
	if !proxy.Enabled {
		t.Fatal("in-use proxy was disabled despite 409")
	}
	status, out = requestJSON(t, http.MethodDelete, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, nil)
	if status != 409 {
		t.Fatalf("delete in-use proxy status=%d out=%#v", status, out)
	}
	if detail, _ := out["detail"].(string); strings.Contains(detail, "停用代理") {
		t.Fatalf("delete error still tells user to disable proxy: %q", detail)
	}

	status, patched := patch(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, map[string]any{"egress_group_label": "新标签"})
	if status != 200 {
		t.Fatalf("label patch status=%d out=%#v", status, patched)
	}
	bindings := nestedMap(t, patched, "binding_counts")
	if bindings["bbs"].(float64) != 1 || bindings["protective_total"].(float64) != 1 {
		t.Fatalf("binding counts wrong: %#v", bindings)
	}
	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	foundUpdate := false
	for _, log := range logs {
		if log.Action == "proxy.update" && strings.Contains(log.DetailJSONSafe, "egress_group_label_changed\":true") {
			foundUpdate = true
			if strings.Contains(log.DetailJSONSafe, "新标签") || strings.Contains(log.DetailJSONSafe, "protected.example.invalid") {
				t.Fatalf("proxy.update audit leaked raw label or endpoint: %s", log.DetailJSONSafe)
			}
			if !strings.Contains(log.DetailJSONSafe, "old_group_key") || !strings.Contains(log.DetailJSONSafe, "new_group_key") {
				t.Fatalf("proxy.update audit missing surrogate keys: %s", log.DetailJSONSafe)
			}
		}
	}
	if !foundUpdate {
		t.Fatal("proxy.update label-change audit missing")
	}
}

func TestUnusedProxyCanDisableAndSessionPrepCountsStayVisible(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, created := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "未用代理", "scheme": "http", "host": "unused.example.invalid", "port": 8080})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}
	proxyID := int64(created["id"].(float64))
	account, err := db.CreateAccount(store.Account{DisplayName: "历史绑定账号", Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO account_proxy_assignments(account_id,kind,mode,proxy_id,failure_policy,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, account.ID, "session_prep", netproxy.ModeDirect, proxyID, netproxy.PolicyFallbackDirect, store.Now(), store.Now()); err != nil {
		t.Fatal(err)
	}

	status, rows := getJSONArray(t, ts.URL, "/api/admin/proxies", cookie)
	if status != 200 || len(rows) == 0 {
		t.Fatalf("list proxies status=%d rows=%#v", status, rows)
	}
	var found map[string]any
	for _, row := range rows {
		if int64(row["id"].(float64)) == proxyID {
			found = row
		}
	}
	if found == nil {
		t.Fatal("created proxy missing from list")
	}
	bindings := nestedMap(t, found, "binding_counts")
	if bindings["session_prep"].(float64) != 1 || bindings["session_prep_non_proxy"].(float64) != 1 || bindings["protective_total"].(float64) != 0 {
		t.Fatalf("session_prep binding counts wrong: %#v", bindings)
	}

	status, out := patch(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, map[string]any{"enabled": false})
	if status != 200 {
		t.Fatalf("unused proxy disable status=%d out=%#v", status, out)
	}
	proxy, err := db.GetProxy(proxyID)
	if err != nil {
		t.Fatal(err)
	}
	if proxy.Enabled {
		t.Fatal("unused proxy was not disabled")
	}
}

func TestProxyLabelPatchReplansAffectedExperimentGroup(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, created := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "重排代理", "scheme": "http", "host": "replan.example.invalid", "port": 8080, "egress_group_label": "旧出口"})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}
	proxyID := int64(created["id"].(float64))
	account, err := db.CreateAccount(store.Account{DisplayName: "重排账号", Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	status, out := patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true})
	if status != 200 {
		t.Fatalf("enable experiment status=%d out=%#v", status, out)
	}
	utc8 := time.FixedZone("UTC+8", 8*60*60)
	day := time.Now().In(utc8).AddDate(0, 0, 1).Format("2006-01-02")
	jobs, err := db.ListScheduleJobsAll(day)
	if err != nil {
		t.Fatal(err)
	}
	var beforeJob store.ScheduleJob
	for _, job := range jobs {
		if job.AccountID == account.ID && job.Wave == "first" {
			beforeJob = job
		}
	}
	if beforeJob.ID == 0 || beforeJob.EgressGroupKey == "" || beforeJob.ScheduleMode != "egress_gap_v1" {
		t.Fatalf("experiment job missing before proxy patch: %#v", beforeJob)
	}

	status, patched := patch(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, map[string]any{"egress_group_label": "新出口"})
	if status != 200 {
		t.Fatalf("proxy label patch status=%d out=%#v", status, patched)
	}
	jobs, err = db.ListScheduleJobsAll(day)
	if err != nil {
		t.Fatal(err)
	}
	var afterJob store.ScheduleJob
	for _, job := range jobs {
		if job.AccountID == account.ID && job.Wave == "first" {
			afterJob = job
		}
	}
	if afterJob.ID == 0 || afterJob.EgressGroupKey == "" || afterJob.EgressGroupKey == beforeJob.EgressGroupKey {
		t.Fatalf("proxy label patch did not replan affected group: before=%#v after=%#v", beforeJob, afterJob)
	}
}
