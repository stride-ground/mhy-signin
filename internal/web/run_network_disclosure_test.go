package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func ordinaryLoginCookie(t *testing.T, base, adminCookie, csrf, username, password string) string {
	t.Helper()
	status, out := post(t, base, "/api/admin/users", adminCookie, csrf, map[string]any{"username": username, "password": password, "role": "user"})
	if status != 201 {
		t.Fatalf("create ordinary user status=%d out=%#v", status, out)
	}
	resp, err := http.Post(base+"/api/auth/login", "application/json", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "session" {
			return c.String()
		}
	}
	t.Fatal("ordinary session cookie missing")
	return ""
}

func assertOrdinaryNetworkRedacted(t *testing.T, network map[string]any, context string) {
	t.Helper()
	if _, exists := network["run"]; exists {
		t.Fatalf("%s ordinary network leaked network.run: %#v", context, network)
	}
	allowed := map[string]bool{"source": true, "derived_from": true, "mode": true, "status": true, "error": true, "proxy_id": true, "proxy_name": true, "failure_policy": true, "fallback_used": true}
	for _, scope := range []string{"session_prep", "bbs", "game.cn"} {
		item, ok := network[scope].(map[string]any)
		if !ok {
			t.Fatalf("%s missing scope %s: %#v", context, scope, network)
		}
		for key := range item {
			if !allowed[key] {
				t.Fatalf("%s ordinary scope %s leaked key %s: %#v", context, scope, key, item)
			}
		}
		if item["mode"] == "" || item["status"] == "" {
			t.Fatalf("%s ordinary scope %s lost existing safe fields: %#v", context, scope, item)
		}
	}
}

func TestOrdinaryRunNetworkSnapshotServerSideRedaction(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	adminCookie, csrf := loginCookieCSRF(t, ts.URL)
	account, err := db.CreateAccount(store.Account{DisplayName: "披露账号", Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	scope := map[string]any{
		"source": "explicit", "mode": "proxy", "status": "configured", "proxy_id": 7, "proxy_name": "安全代理名",
		"failure_policy": "fail_closed", "fallback_used": false,
		"egress_group_key": "label:0123456789abcdef", "egress_group_type": "proxy", "unexpected_detail": "must-drop",
	}
	network := map[string]any{
		"session_prep": scope,
		"bbs":          map[string]any{"source": "explicit", "derived_from": "bbs", "mode": "direct", "status": "configured", "egress_group_key": "direct", "egress_group_type": "direct"},
		"game.cn":      map[string]any{"source": "default", "mode": "system", "status": "configured", "egress_group_key": "system", "egress_group_type": "system"},
		"run":          map[string]any{"fallback_used": false, "mixed_egress_other_module": true, "explicit_session_prep": true, "env_proxy_set": true},
	}
	summaryBytes, _ := json.Marshal(map[string]any{"impl": "builtin", "network": network, "task_results": []any{}})
	if err := db.FinishRun(run.ID, "success", string(summaryBytes), "", "", "", 1); err != nil {
		t.Fatal(err)
	}
	userCookie := ordinaryLoginCookie(t, ts.URL, adminCookie, csrf, "networkuser", "pass12345")

	status, accounts := getJSONArray(t, ts.URL, "/api/accounts", userCookie)
	if status != 200 || len(accounts) != 1 {
		t.Fatalf("accounts status=%d rows=%#v", status, accounts)
	}
	latest := accounts[0]["latest_run"].(map[string]any)
	assertOrdinaryNetworkRedacted(t, latest["network"].(map[string]any), "latest_run")

	status, runs := getJSONArray(t, ts.URL, "/api/accounts/"+fmtInt(account.ID)+"/runs", userCookie)
	if status != 200 || len(runs) != 1 {
		t.Fatalf("account runs status=%d rows=%#v", status, runs)
	}
	runSummary := runs[0]["summary"].(map[string]any)
	assertOrdinaryNetworkRedacted(t, runSummary["network"].(map[string]any), "account runs")

	status, single := requestJSON(t, http.MethodGet, ts.URL, "/api/runs/"+fmtInt(run.ID), userCookie, "", nil)
	if status != 200 {
		t.Fatalf("single run status=%d out=%#v", status, single)
	}
	singleSummary := single["summary"].(map[string]any)
	assertOrdinaryNetworkRedacted(t, singleSummary["network"].(map[string]any), "single run")
	if _, exists := singleSummary["impl"]; exists {
		t.Fatalf("ordinary single run still exposes impl: %#v", singleSummary)
	}

	status, adminSingle := requestJSON(t, http.MethodGet, ts.URL, "/api/runs/"+fmtInt(run.ID), adminCookie, "", nil)
	if status != 200 {
		t.Fatalf("admin single run status=%d out=%#v", status, adminSingle)
	}
	adminNetwork := adminSingle["summary"].(map[string]any)["network"].(map[string]any)
	adminBBS := adminNetwork["session_prep"].(map[string]any)
	if adminBBS["egress_group_key"] != "label:0123456789abcdef" || adminBBS["egress_group_type"] != "proxy" {
		t.Fatalf("admin network snapshot missing group fields: %#v", adminBBS)
	}
	if runMeta, ok := adminNetwork["run"].(map[string]any); !ok || runMeta["env_proxy_set"] != true {
		t.Fatalf("admin network.run missing: %#v", adminNetwork)
	}
}
