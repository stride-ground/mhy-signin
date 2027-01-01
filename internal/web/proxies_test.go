package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
)

func getJSONArray(t *testing.T, base, path, cookie string) (int, []map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := []map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func nestedMap(t *testing.T, parent map[string]any, key string) map[string]any {
	t.Helper()
	child, ok := parent[key].(map[string]any)
	if !ok {
		t.Fatalf("%s missing or wrong type in %#v", key, parent)
	}
	return child
}

func TestAdminProxyCRUDAndAccountAssignments(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, out := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "非法代理", "scheme": "http", "host": "127.0.0.1", "port": 8080, "password": "proxy-secret"})
	if status != 422 {
		t.Fatalf("password without username status=%d out=%#v", status, out)
	}

	status, created := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "测试代理", "scheme": "HTTP", "host": "127.0.0.1", "port": 8080, "username": "proxy-user", "password": "proxy-secret"})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}
	proxyID := int64(created["id"].(float64))
	if created["has_password"] != true || created["password"] != nil {
		t.Fatalf("password handling wrong: %#v", created)
	}
	if created["scheme"] != "http" {
		t.Fatalf("scheme not normalized: %#v", created["scheme"])
	}
	if created["last_test_ok"] != nil {
		t.Fatalf("untested proxy should expose null last_test_ok: %#v", created)
	}

	status, dup := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "测试代理", "scheme": "http", "host": "127.0.0.2", "port": 8080})
	if status != 409 {
		t.Fatalf("duplicate proxy status=%d out=%#v", status, dup)
	}

	status, account := post(t, ts.URL, "/api/accounts/manual", cookie, csrf, map[string]any{
		"display_name": "代理账号",
		"proxy_assignments": map[string]any{
			"bbs":     map[string]any{"mode": "proxy", "proxy_id": proxyID, "failure_policy": "fail_closed"},
			"game.cn": map[string]any{"mode": "direct"},
		},
	})
	if status != 201 {
		t.Fatalf("create account with assignments status=%d out=%#v", status, account)
	}
	accountID := int64(account["id"].(float64))
	assignments := nestedMap(t, account, "proxy_assignments")
	bbs := nestedMap(t, assignments, "bbs")
	if bbs["mode"] != netproxy.ModeProxy || int64(bbs["proxy_id"].(float64)) != proxyID || bbs["failure_policy"] != netproxy.PolicyFailClosed || bbs["proxy_name"] != "测试代理" {
		t.Fatalf("bbs assignment=%#v", bbs)
	}
	game := nestedMap(t, assignments, "game.cn")
	if game["mode"] != netproxy.ModeDirect || game["proxy_id"] != nil {
		t.Fatalf("game assignment=%#v", game)
	}

	status, rejected := patch(t, ts.URL, "/api/accounts/"+fmtInt(accountID), cookie, csrf, map[string]any{"proxy_assignments": map[string]any{"session_prep": map[string]any{"mode": "proxy", "proxy_id": proxyID}}})
	if status != 422 {
		t.Fatalf("session_prep assignment status=%d out=%#v", status, rejected)
	}

	status, disabledProxy := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "停用代理", "scheme": "socks5h", "host": "127.0.0.1", "port": 1080, "enabled": false})
	if status != 201 {
		t.Fatalf("create disabled proxy status=%d out=%#v", status, disabledProxy)
	}
	disabledID := int64(disabledProxy["id"].(float64))
	status, assignDisabled := patch(t, ts.URL, "/api/accounts/"+fmtInt(accountID), cookie, csrf, map[string]any{"proxy_assignments": map[string]any{"bbs": map[string]any{"mode": "proxy", "proxy_id": disabledID}}})
	if status != 422 {
		t.Fatalf("disabled proxy assignment status=%d out=%#v", status, assignDisabled)
	}

	status, delOut := requestJSON(t, http.MethodDelete, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, nil)
	if status != 409 {
		t.Fatalf("delete in-use proxy status=%d out=%#v", status, delOut)
	}
	status, updated := patch(t, ts.URL, "/api/accounts/"+fmtInt(accountID), cookie, csrf, map[string]any{"proxy_assignments": map[string]any{"bbs": map[string]any{"mode": "system"}}})
	if status != 200 {
		t.Fatalf("reset assignment status=%d out=%#v", status, updated)
	}
	status, delOut = requestJSON(t, http.MethodDelete, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID), cookie, csrf, nil)
	if status != 204 {
		t.Fatalf("delete released proxy status=%d out=%#v", status, delOut)
	}

	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	foundCreate := false
	for _, log := range logs {
		if log.Action == "proxy.create" {
			foundCreate = true
			if strings.Contains(log.DetailJSONSafe, "127.0.0.1") || strings.Contains(log.DetailJSONSafe, "proxy-secret") || strings.Contains(log.DetailJSONPrivileged, "proxy-secret") {
				t.Fatalf("proxy audit leaked endpoint or credential: safe=%s privileged=%s", log.DetailJSONSafe, log.DetailJSONPrivileged)
			}
		}
	}
	if !foundCreate {
		t.Fatal("proxy.create audit missing")
	}
}

func TestProxyOptionsHideEndpointAndAdminAPIRequiresAdmin(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	adminCookie, adminCSRF := loginCookieCSRF(t, ts.URL)
	status, created := post(t, ts.URL, "/api/admin/proxies", adminCookie, adminCSRF, map[string]any{"name": "用户可见代理", "scheme": "socks5h", "host": "proxy.internal", "port": 1080, "username": "hidden-user", "password": "hidden-pass"})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}

	status, userOut := post(t, ts.URL, "/api/admin/users", adminCookie, adminCSRF, map[string]any{"username": "proxyuser", "password": "pass12345", "role": "user"})
	if status != 201 {
		t.Fatalf("create user status=%d out=%#v", status, userOut)
	}
	resp, err := http.Post(ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"proxyuser","password":"pass12345"}`))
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
	if userCookie == "" {
		t.Fatal("ordinary user cookie missing")
	}

	status, options := getJSONArray(t, ts.URL, "/api/proxies/options", userCookie)
	if status != 200 || len(options) != 1 {
		t.Fatalf("options status=%d out=%#v", status, options)
	}
	option := options[0]
	if option["name"] != "用户可见代理" || option["enabled"] != true {
		t.Fatalf("option=%#v", option)
	}
	for _, forbidden := range []string{"scheme", "host", "port", "username", "has_password", "password", "egress_group_label", "binding_count", "binding_counts"} {
		if _, exists := option[forbidden]; exists {
			t.Fatalf("ordinary option leaked %s: %#v", forbidden, option)
		}
	}
	status, adminList := getJSONArray(t, ts.URL, "/api/admin/proxies", userCookie)
	if status != 403 {
		t.Fatalf("ordinary admin list status=%d out=%#v", status, adminList)
	}
}

func TestAdminProxyTestFailureIsSanitizedAndStored(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, created := post(t, ts.URL, "/api/admin/proxies", cookie, csrf, map[string]any{"name": "拒绝连接代理", "scheme": "http", "host": "127.0.0.1", "port": 1, "username": "proxy-user", "password": "proxy-secret"})
	if status != 201 {
		t.Fatalf("create proxy status=%d out=%#v", status, created)
	}
	proxyID := int64(created["id"].(float64))

	status, noCSRF := post(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID)+"/test", cookie, "", map[string]any{"kind": "bbs"})
	if status != 403 {
		t.Fatalf("test without csrf status=%d out=%#v", status, noCSRF)
	}
	status, result := post(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID)+"/test", cookie, csrf, map[string]any{"kind": "bbs"})
	if status != 200 {
		t.Fatalf("test status=%d out=%#v", status, result)
	}
	if result["ok"] != false {
		t.Fatalf("refused proxy unexpectedly ok: %#v", result)
	}
	items, ok := result["results"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("results=%#v", result["results"])
	}
	item, _ := items[0].(map[string]any)
	errorSafe, _ := item["error_safe"].(string)
	if errorSafe == "" || strings.Contains(errorSafe, "proxy-secret") || strings.Contains(errorSafe, "proxy-user") {
		t.Fatalf("unsafe or empty error: %#v", item)
	}
	stored, err := db.GetProxy(proxyID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastTestAt == "" || stored.LastTestOK || stored.LastTestErrorSafe == "" {
		t.Fatalf("test state not stored: %#v", stored)
	}
	if strings.Contains(stored.LastTestErrorSafe, "proxy-secret") || strings.Contains(stored.LastTestErrorSafe, "proxy-user") {
		t.Fatalf("stored error leaks credentials: %q", stored.LastTestErrorSafe)
	}

	for i := 0; i < 5; i++ {
		status, _ = post(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID)+"/test", cookie, csrf, map[string]any{"kind": "bbs"})
		if status != 200 {
			t.Fatalf("rate-limit setup iteration %d status=%d", i, status)
		}
	}
	status, limited := post(t, ts.URL, "/api/admin/proxies/"+fmtInt(proxyID)+"/test", cookie, csrf, map[string]any{"kind": "bbs"})
	if status != 429 {
		t.Fatalf("rate limited status=%d out=%#v", status, limited)
	}
}
