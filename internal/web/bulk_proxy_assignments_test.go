package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func createBulkTestAccount(t *testing.T, db *store.DB, name string) store.Account {
	t.Helper()
	account, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func createBulkTestProxy(t *testing.T, base, cookie, csrf, name, label string) int64 {
	t.Helper()
	status, out := post(t, base, "/api/admin/proxies", cookie, csrf, map[string]any{"name": name, "scheme": "http", "host": name + ".example.invalid", "port": 8080, "egress_group_label": label})
	if status != 201 {
		t.Fatalf("create proxy %s status=%d out=%#v", name, status, out)
	}
	return int64(out["id"].(float64))
}

func TestBulkProxyAssignmentsSuccessAtomicAndAudit(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	proxyID := createBulkTestProxy(t, ts.URL, cookie, csrf, "批量代理", "批量出口")
	a1 := createBulkTestAccount(t, db, "批量账号一")
	a2 := createBulkTestAccount(t, db, "批量账号二")
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: a1.ID, Kind: netproxy.KindGameCN, Mode: netproxy.ModeDirect, FailurePolicy: netproxy.PolicyFallbackDirect}); err != nil {
		t.Fatal(err)
	}

	status, out := post(t, ts.URL, "/api/admin/accounts/proxy-assignments/bulk", cookie, csrf, map[string]any{
		"account_ids": []int64{a1.ID, a2.ID, a2.ID},
		"assignments": map[string]any{
			"bbs": map[string]any{"mode": "proxy", "proxy_id": proxyID, "failure_policy": "fail_closed"},
		},
	})
	if status != 200 {
		t.Fatalf("bulk status=%d out=%#v", status, out)
	}
	if out["updated_accounts"].(float64) != 2 {
		t.Fatalf("updated_accounts=%#v", out)
	}
	if affected, ok := out["affected_groups"].([]any); !ok || len(affected) < 2 {
		t.Fatalf("affected_groups missing old/new surrogate keys: %#v", out)
	}
	modules := out["modules"].([]any)
	if len(modules) != 1 || modules[0] != "bbs" {
		t.Fatalf("modules=%#v", modules)
	}
	for _, accountID := range []int64{a1.ID, a2.ID} {
		row, err := db.GetAccountProxyAssignment(accountID, netproxy.KindBBS)
		if err != nil {
			t.Fatal(err)
		}
		if row.Mode != netproxy.ModeProxy || row.ProxyID != proxyID || row.FailurePolicy != netproxy.PolicyFailClosed {
			t.Fatalf("assignment for %d=%#v", accountID, row)
		}
	}
	game, err := db.GetAccountProxyAssignment(a1.ID, netproxy.KindGameCN)
	if err != nil {
		t.Fatal(err)
	}
	if game.Mode != netproxy.ModeDirect {
		t.Fatalf("unmentioned game.cn module was changed: %#v", game)
	}

	status, out = post(t, ts.URL, "/api/admin/accounts/proxy-assignments/bulk", cookie, csrf, map[string]any{
		"account_ids": []int64{a1.ID, 999999},
		"assignments": map[string]any{"bbs": map[string]any{"mode": "direct"}},
	})
	if status != 422 {
		t.Fatalf("atomic rejection status=%d out=%#v", status, out)
	}
	row, err := db.GetAccountProxyAssignment(a1.ID, netproxy.KindBBS)
	if err != nil {
		t.Fatal(err)
	}
	if row.Mode != netproxy.ModeProxy || row.ProxyID != proxyID {
		t.Fatalf("failed bulk partially updated account: %#v", row)
	}

	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, log := range logs {
		if log.Action != "account.proxy_assignments.bulk" {
			continue
		}
		found = true
		if strings.Contains(log.DetailJSONSafe, "example.invalid") || strings.Contains(log.DetailJSONSafe, "批量出口") {
			t.Fatalf("bulk audit leaked endpoint or raw label: %s", log.DetailJSONSafe)
		}
		for _, required := range []string{"account_ids", "assignments", "affected_groups", "updated_accounts", "success"} {
			if !strings.Contains(log.DetailJSONSafe, required) {
				t.Fatalf("bulk audit missing %s: %s", required, log.DetailJSONSafe)
			}
		}
	}
	if !found {
		t.Fatal("bulk audit missing")
	}
}

func TestBulkProxyAssignmentsValidationAndViewDisclosure(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	proxyID := createBulkTestProxy(t, ts.URL, cookie, csrf, "视图代理", "视图出口")
	account := createBulkTestAccount(t, db, "视图账号")
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO account_proxy_assignments(account_id,kind,mode,proxy_id,failure_policy,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, account.ID, "session_prep", netproxy.ModeDirect, proxyID, netproxy.PolicyFallbackDirect, store.Now(), store.Now()); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"unknown field", map[string]any{"account_ids": []int64{account.ID}, "assignments": map[string]any{"bbs": map[string]any{"mode": "direct"}}, "unexpected": true}},
		{"missing explicit policy", map[string]any{"account_ids": []int64{account.ID}, "assignments": map[string]any{"bbs": map[string]any{"mode": "proxy", "proxy_id": proxyID}}}},
		{"session_prep rejected", map[string]any{"account_ids": []int64{account.ID}, "assignments": map[string]any{"session_prep": map[string]any{"mode": "direct"}}}},
		{"empty accounts", map[string]any{"account_ids": []int64{}, "assignments": map[string]any{"bbs": map[string]any{"mode": "direct"}}}},
	} {
		status, out := post(t, ts.URL, "/api/admin/accounts/proxy-assignments/bulk", cookie, csrf, tc.body)
		if status != 422 {
			t.Fatalf("%s status=%d out=%#v", tc.name, status, out)
		}
	}

	status, rows := getJSONArray(t, ts.URL, "/api/admin/accounts/proxy-assignments", cookie)
	if status != 200 || len(rows) != 1 {
		t.Fatalf("view status=%d rows=%#v", status, rows)
	}
	row := rows[0]
	if row["display_name"] != "视图账号" || row["effective_scope"] != netproxy.KindBBS || row["group_type"] != "proxy" || row["group_label"] != "视图出口" {
		t.Fatalf("view row=%#v", row)
	}
	bbs := nestedMap(t, row, "bbs")
	if bbs["mode"] != netproxy.ModeProxy || bbs["invalid"] != false {
		t.Fatalf("bbs view=%#v", bbs)
	}
	sessionPrep := nestedMap(t, row, "session_prep")
	if sessionPrep["exists"] != true || sessionPrep["mode_anomaly"] != true || sessionPrep["needs_dba_cleanup_hint"] != true {
		t.Fatalf("session_prep view=%#v", sessionPrep)
	}
	encoded := fmt.Sprintf("%#v", row)
	for _, forbidden := range []string{"example.invalid", "password", "scheme", "host", "cookie", "stoken"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("bulk view leaked %s: %s", forbidden, encoded)
		}
	}

	status, userOut := post(t, ts.URL, "/api/admin/users", cookie, csrf, map[string]any{"username": "bulkuser", "password": "pass12345", "role": "user"})
	if status != 201 {
		t.Fatalf("create user status=%d out=%#v", status, userOut)
	}
	resp, err := http.Post(ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"bulkuser","password":"pass12345"}`))
	if err != nil {
		t.Fatal(err)
	}
	var userCookie string
	for _, c := range resp.Cookies() {
		if c.Name == "session" {
			userCookie = c.String()
		}
	}
	resp.Body.Close()
	status, forbidden := getJSONArray(t, ts.URL, "/api/admin/accounts/proxy-assignments", userCookie)
	if status != 403 {
		t.Fatalf("ordinary user view status=%d out=%#v", status, forbidden)
	}
}

func TestBulkProxyAssignmentsCapacity409AndOrdinaryMinimalDisclosure(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	proxyID := createBulkTestProxy(t, ts.URL, cookie, csrf, "容量代理", "容量出口-secret-label")
	accounts := make([]store.Account, 0, 9)
	for i := 0; i < 9; i++ {
		account := createBulkTestAccount(t, db, fmt.Sprintf("容量账号%02d", i))
		if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
			t.Fatal(err)
		}
		accounts = append(accounts, account)
	}
	status, out := patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true})
	if status != 200 {
		t.Fatalf("enable experiment status=%d out=%#v", status, out)
	}
	extra := createBulkTestAccount(t, db, "容量账号-extra")
	status, out = post(t, ts.URL, "/api/admin/accounts/proxy-assignments/bulk", cookie, csrf, map[string]any{
		"account_ids": []int64{extra.ID},
		"assignments": map[string]any{"bbs": map[string]any{"mode": "proxy", "proxy_id": proxyID, "failure_policy": "fail_closed"}},
	})
	if status != 409 {
		t.Fatalf("capacity bulk status=%d out=%#v", status, out)
	}
	if _, exists := out["capacity_violations"]; !exists {
		t.Fatalf("admin capacity response missing details: %#v", out)
	}
	row, err := db.GetAccountProxyAssignment(extra.ID, netproxy.KindBBS)
	if err == nil && row.Mode == netproxy.ModeProxy {
		t.Fatalf("capacity-rejected bulk still wrote assignment: %#v", row)
	}

	status, out = post(t, ts.URL, "/api/accounts/manual", cookie, csrf, map[string]any{
		"display_name":      "容量账号-create",
		"proxy_assignments": map[string]any{"bbs": map[string]any{"mode": "proxy", "proxy_id": proxyID, "failure_policy": "fail_closed"}},
	})
	if status != 409 {
		t.Fatalf("single create capacity status=%d out=%#v", status, out)
	}
	if _, err := db.GetAccountByDisplayName("容量账号-create"); err == nil {
		t.Fatal("capacity-rejected create still wrote account")
	}

	manual := createBulkTestAccount(t, db, "容量账号-manual")
	status, out = patch(t, ts.URL, "/api/accounts/"+fmtInt(manual.ID), cookie, csrf, map[string]any{"proxy_assignments": map[string]any{"bbs": map[string]any{"mode": "proxy", "proxy_id": proxyID, "failure_policy": "fail_closed"}}})
	if status != 409 {
		t.Fatalf("single patch capacity status=%d out=%#v", status, out)
	}
	detail, _ := out["detail"].(string)
	if detail != "该出口组已满，请联系管理员调整" || strings.Contains(detail, "容量出口") || strings.Contains(detail, "容量账号") {
		t.Fatalf("ordinary capacity disclosure not minimal: %#v", out)
	}
}
