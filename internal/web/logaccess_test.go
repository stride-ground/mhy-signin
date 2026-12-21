package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func getRawWithHeaders(t *testing.T, base, path, cookie string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func getWithHeaders(t *testing.T, base, path, cookie string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	status, body := getRawWithHeaders(t, base, path, cookie, headers)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return status, out
}

func createLogAccessToken(t *testing.T, base, cookie, csrf string, payload map[string]any) (int, map[string]any) {
	t.Helper()
	return post(t, base, "/api/admin/log-access-tokens", cookie, csrf, payload)
}

func TestAdminLogAccessTokenCreateListAndOneTimeAgentQuery(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	payload := map[string]any{
		"name":             "一次性全量排障",
		"expires_in_hours": 2,
		"usage_limit":      1,
		"log_types":        store.LogAccessTypes,
	}
	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, payload)
	if status != 201 {
		t.Fatalf("create token got %d %#v", status, created)
	}
	plain, _ := created["token"].(string)
	if !strings.HasPrefix(plain, "mhyla_") {
		t.Fatalf("token missing or malformed: %#v", created)
	}
	status, encodedList := getRawWithHeaders(t, ts.URL, "/api/admin/log-access-tokens", cookie, nil)
	if status != 200 {
		t.Fatalf("list status=%d body=%s", status, encodedList)
	}
	var listedTokens []map[string]any
	if err := json.Unmarshal(encodedList, &listedTokens); err != nil || len(listedTokens) != 1 {
		t.Fatalf("list decode len=%d err=%v body=%s", len(listedTokens), err, encodedList)
	}
	if listedTokens[0]["token_prefix"] == "" || listedTokens[0]["token"] != nil {
		t.Fatalf("unexpected list token shape %#v", listedTokens[0])
	}
	if bytes.Contains(encodedList, []byte(plain)) || bytes.Contains(encodedList, []byte("token_hash")) {
		t.Fatal("token plaintext or hash leaked in admin list")
	}

	if _, err := db.CreateLoginSession(store.LoginSession{Flow: "app_bbs", Ticket: "ticket-secret", Status: "confirmed", QRURL: "https://example.invalid/qr-secret", DeviceID: "device-secret", CredentialsEncJSON: "enc:credential-secret", DisplayName: "扫码账号", CreatedBy: "admin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateNotificationEvent(store.NotificationEvent{EventType: "failure", Recipient: "user@example.com", Status: "failed", Subject: "subject-secret", Body: "body-secret"}); err != nil {
		t.Fatal(err)
	}

	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs?types=all&limit=10", "", map[string]string{"Authorization": "Bearer " + plain})
	if status != 200 {
		t.Fatalf("agent query got %d %#v", status, out)
	}
	encoded, _ := json.Marshal(out)
	for _, secret := range []string{plain, "ticket-secret", "qr-secret", "device-secret", "credential-secret", "subject-secret", "body-secret"} {
		if bytes.Contains(encoded, []byte(secret)) {
			t.Fatalf("secret %q leaked in agent response", secret)
		}
	}
	results, _ := out["results"].(map[string]any)
	for _, logType := range store.LogAccessTypes {
		if results[logType] == nil {
			t.Fatalf("missing result type %s in %#v", logType, results)
		}
	}
	tokenMeta, _ := out["token"].(map[string]any)
	if tokenMeta["use_count"].(float64) != 1 || tokenMeta["usage_limit"].(float64) != 1 {
		t.Fatalf("unexpected use metadata %#v", tokenMeta)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=all", "", map[string]string{"Authorization": "Bearer " + plain})
	if status != 401 {
		t.Fatalf("second one-time query got %d %#v", status, out)
	}
}

func TestAgentLogScopeDateTimezoneAndRevocation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	values := []struct {
		actor string
		at    string
	}{
		{"before", "2020-01-01T15:59:59.999999+00:00"},
		{"start", "2020-01-01T16:00:00+00:00"},
		{"inside", "2020-01-02T15:59:59.123456+00:00"},
		{"end", "2020-01-02T16:00:00+00:00"},
	}
	for _, value := range values {
		if _, err := db.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe) VALUES(?,?,?,?,?,?,?)", value.actor, "test", "", "", "", value.at, "{}"); err != nil {
			t.Fatal(err)
		}
	}

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "审计日期范围",
		"expires_in_hours": 24,
		"usage_limit":      0,
		"log_types":        []string{"audit_logs"},
		"date_from":        "2020-01-02",
		"date_to":          "2020-01-02",
	})
	if status != 201 {
		t.Fatalf("create scoped token got %d %#v", status, created)
	}
	plain, _ := created["token"].(string)
	authz := map[string]string{"Authorization": "Bearer " + plain}

	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs?types=run_records", "", authz)
	if status != 403 {
		t.Fatalf("out-of-scope type got %d %#v", status, out)
	}
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs&date_from=2020-01-01&date_to=2020-01-02", "", authz)
	if status != 403 {
		t.Fatalf("out-of-scope date got %d %#v", status, out)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs&date_from=2020-01-02&date_to=2020-01-02&limit=10", "", authz)
	if status != 200 {
		t.Fatalf("scoped query got %d %#v", status, out)
	}
	results, _ := out["results"].(map[string]any)
	auditResult, _ := results["audit_logs"].(map[string]any)
	if auditResult["count"].(float64) != 2 {
		t.Fatalf("timezone filtered count %#v", auditResult)
	}
	items, _ := auditResult["items"].([]any)
	actors := map[string]bool{}
	for _, item := range items {
		row, _ := item.(map[string]any)
		actors[row["actor"].(string)] = true
	}
	if !actors["start"] || !actors["inside"] || actors["before"] || actors["end"] {
		t.Fatalf("wrong timezone rows %#v", actors)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs&date_from=2020-01-02&date_to=2020-01-02", "", authz)
	if status != 200 {
		t.Fatalf("unlimited token second query got %d %#v", status, out)
	}

	id := int64(created["id"].(float64))
	status, revoked := post(t, ts.URL, "/api/admin/log-access-tokens/"+jsonNumber(id)+"/revoke", cookie, csrf, map[string]any{})
	if status != 200 || revoked["revoked_at"] == nil {
		t.Fatalf("revoke got %d %#v", status, revoked)
	}
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs", "", authz)
	if status != 401 {
		t.Fatalf("revoked token query got %d %#v", status, out)
	}
}

func TestAdminLogAccessTokenRequiresCSRFAndValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	payload := map[string]any{"name": "x", "expires_in_hours": 1, "usage_limit": 1, "log_types": []string{"audit_logs"}}
	status, out := createLogAccessToken(t, ts.URL, cookie, "", payload)
	if status != 403 {
		t.Fatalf("missing csrf got %d %#v", status, out)
	}
	payload["expires_in_hours"] = 0
	status, out = createLogAccessToken(t, ts.URL, cookie, csrf, payload)
	if status != 422 {
		t.Fatalf("zero expiry got %d %#v", status, out)
	}
	payload["expires_in_hours"] = 72
	status, out = createLogAccessToken(t, ts.URL, cookie, csrf, payload)
	if status != 201 {
		t.Fatalf("custom expiry over 24h should remain administrator-controlled, got %d %#v", status, out)
	}
	payload["expires_in_hours"] = 1
	payload["log_types"] = []string{"unknown"}
	status, out = createLogAccessToken(t, ts.URL, cookie, csrf, payload)
	if status != 422 {
		t.Fatalf("unknown type got %d %#v", status, out)
	}
}

func TestAgentLogTypesOmittedDefaultsToAuthorizedTypes(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "部分类型默认行为",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"audit_logs", "run_records"},
	})
	if status != 201 {
		t.Fatalf("create subset token got %d %#v", status, created)
	}
	plain, _ := created["token"].(string)
	authz := map[string]string{"Authorization": "Bearer " + plain}

	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs", "", authz)
	if status != 200 {
		t.Fatalf("omitted types query got %d %#v", status, out)
	}
	results, _ := out["results"].(map[string]any)
	if len(results) != 2 || results["audit_logs"] == nil || results["run_records"] == nil {
		t.Fatalf("omitted types must default to exactly the authorized subset %#v", results)
	}
	if results["notification_events"] != nil || results["schedule_jobs"] != nil || results["login_sessions"] != nil {
		t.Fatalf("omitted types must not widen beyond token authorization %#v", results)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=all", "", authz)
	if status != 200 {
		t.Fatalf("explicit all query got %d %#v", status, out)
	}
	resultsAll, _ := out["results"].(map[string]any)
	if len(resultsAll) != len(results) {
		t.Fatalf("types=all must equal omitted types %#v vs %#v", resultsAll, results)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=schedule_jobs", "", authz)
	if status != 403 {
		t.Fatalf("out-of-scope type still got %d %#v", status, out)
	}
}

func TestAgentPluginDiagnosticsScopeAndShape(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	// 造一条诊断行：transcript 含敏感样式内容，agent 通道不得暴露
	account, err := db.CreateAccount(store.Account{DisplayName: "诊断账号", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InsertRunPluginDebug(store.RunPluginDebug{RunID: run.ID, Kind: "bbs", PluginID: "bbs-mainline", Version: "1.0.2", SHA256: "abc", Status: "plugin_runtime", RuntimeError: "start plugin: fork/exec plus/bbs: no such file or directory", TranscriptJSON: `{"entries":[{"response":{"body_text":"upstream-secret-ish"}}]}`, StderrSafe: "panic-ish stderr"}); err != nil {
		t.Fatal(err)
	}

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "诊断范围",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"plugin_diagnostics"},
	})
	if status != 201 {
		t.Fatalf("create token got %d %#v", status, created)
	}
	plain, _ := created["token"].(string)
	authz := map[string]string{"Authorization": "Bearer " + plain}

	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_diagnostics", "", authz)
	if status != 200 {
		t.Fatalf("query got %d %#v", status, out)
	}
	results, _ := out["results"].(map[string]any)
	block, _ := results["plugin_diagnostics"].(map[string]any)
	items, _ := block["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items count=%d %#v", len(items), items)
	}
	item, _ := items[0].(map[string]any)
	if item["runtime_error"] != "start plugin: fork/exec plus/bbs: no such file or directory" {
		t.Fatalf("runtime_error missing/wrong: %#v", item)
	}
	if item["stderr_safe"] != "panic-ish stderr" {
		t.Fatalf("stderr_safe missing: %#v", item)
	}
	if _, exists := item["transcript"]; exists {
		t.Fatalf("transcript must not be exposed to agent channel: %#v", item)
	}
	if _, exists := item["transcript_json"]; exists {
		t.Fatalf("transcript_json must not be exposed to agent channel: %#v", item)
	}
	if int64(item["run_id"].(float64)) != run.ID || item["plugin_id"] != "bbs-mainline" {
		t.Fatalf("identity fields wrong: %#v", item)
	}

	// 无 diagnostics 授权的 token 请求该类型必须 403
	status, created2 := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "无诊断授权",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"run_records"},
	})
	if status != 201 {
		t.Fatalf("create token2 got %d %#v", status, created2)
	}
	plain2, _ := created2["token"].(string)
	authz2 := map[string]string{"Authorization": "Bearer " + plain2}
	status, _ = getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_diagnostics", "", authz2)
	if status != 403 {
		t.Fatalf("out-of-scope diagnostics query got %d, want 403", status)
	}
}

func latestAuditLogByAction(t *testing.T, db *store.DB, action string) store.AuditLog {
	t.Helper()
	logs, err := db.ListAuditLogs(200)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range logs {
		if row.Action == action {
			return row
		}
	}
	t.Fatalf("audit action %s not found in %#v", action, logs)
	return store.AuditLog{}
}

func countAuditLogAction(t *testing.T, db *store.DB, action string) int {
	t.Helper()
	logs, err := db.ListAuditLogs(500)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, row := range logs {
		if row.Action == action {
			count++
		}
	}
	return count
}

func decodeAuditDetail(t *testing.T, raw string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("detail decode %q: %v", raw, err)
	}
	return out
}

func TestNotificationSettingsAuditDetailLayers(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, out := patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{"public_base_url": "https://ops-audit.example.com/"})
	if status != 200 || out["public_base_url"] != "https://ops-audit.example.com" {
		t.Fatalf("save public_base_url got %d %#v", status, out)
	}
	row := latestAuditLogByAction(t, db, "settings.notifications.update")
	safe := decodeAuditDetail(t, row.DetailJSONSafe)
	if safe["public_base_url_present"] != true || safe["public_base_url_configured"] != true || safe["public_base_url_changed"] != true {
		t.Fatalf("first save safe detail %#v", safe)
	}
	if strings.Contains(row.DetailJSONSafe, "ops-audit.example.com") {
		t.Fatalf("safe detail leaked url: %s", row.DetailJSONSafe)
	}
	privileged := decodeAuditDetail(t, row.DetailJSONPrivileged)
	urlDetail, _ := privileged["public_base_url"].(map[string]any)
	if urlDetail["before"] != "" || urlDetail["after"] != "https://ops-audit.example.com" {
		t.Fatalf("first save privileged detail %#v", privileged)
	}

	status, _, body := getAdminLogRaw(t, ts.URL, "/api/admin/audit-logs?action=settings.notifications&limit=1", cookie)
	if status != 200 {
		t.Fatalf("admin audit status=%d body=%s", status, body)
	}
	rows := decodeAdminLogRows(t, body)
	if len(rows) != 1 {
		t.Fatalf("admin audit rows=%#v", rows)
	}
	adminSafe, _ := rows[0]["detail"].(string)
	adminPrivileged, _ := rows[0]["detail_privileged"].(string)
	if strings.Contains(adminSafe, "ops-audit.example.com") || !strings.Contains(adminPrivileged, "https://ops-audit.example.com") {
		t.Fatalf("admin layer split mismatch safe=%q privileged=%q", adminSafe, adminPrivileged)
	}

	status, out = patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{"public_base_url": "https://ops-audit.example.com/"})
	if status != 200 {
		t.Fatalf("normalized unchanged patch got %d %#v", status, out)
	}
	row = latestAuditLogByAction(t, db, "settings.notifications.update")
	safe = decodeAuditDetail(t, row.DetailJSONSafe)
	if safe["public_base_url_present"] != true || safe["public_base_url_configured"] != true || safe["public_base_url_changed"] != false {
		t.Fatalf("normalized unchanged safe detail %#v", safe)
	}

	status, out = patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{})
	if status != 200 {
		t.Fatalf("empty patch got %d %#v", status, out)
	}
	row = latestAuditLogByAction(t, db, "settings.notifications.update")
	safe = decodeAuditDetail(t, row.DetailJSONSafe)
	if safe["public_base_url_present"] != false || safe["public_base_url_configured"] != true || safe["public_base_url_changed"] != false {
		t.Fatalf("field-absent safe detail %#v", safe)
	}
	privileged = decodeAuditDetail(t, row.DetailJSONPrivileged)
	urlDetail, _ = privileged["public_base_url"].(map[string]any)
	if urlDetail["before"] != "https://ops-audit.example.com" || urlDetail["after"] != "https://ops-audit.example.com" {
		t.Fatalf("field-absent privileged detail %#v", privileged)
	}

	status, out = patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{"public_base_url": ""})
	if status != 200 || out["public_base_url"] != "" {
		t.Fatalf("clear public_base_url got %d %#v", status, out)
	}
	row = latestAuditLogByAction(t, db, "settings.notifications.update")
	safe = decodeAuditDetail(t, row.DetailJSONSafe)
	if safe["public_base_url_present"] != true || safe["public_base_url_configured"] != false || safe["public_base_url_changed"] != true {
		t.Fatalf("clear safe detail %#v", safe)
	}
	privileged = decodeAuditDetail(t, row.DetailJSONPrivileged)
	urlDetail, _ = privileged["public_base_url"].(map[string]any)
	if urlDetail["before"] != "https://ops-audit.example.com" || urlDetail["after"] != "" {
		t.Fatalf("clear privileged detail %#v", privileged)
	}

	status, out = patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{"smtp_password": "smtp-secret-canary"})
	if status != 200 || out["has_smtp_password"] != true {
		t.Fatalf("smtp password patch got %d %#v", status, out)
	}
	row = latestAuditLogByAction(t, db, "settings.notifications.update")
	if strings.Contains(row.DetailJSONSafe+row.DetailJSONPrivileged, "smtp-secret-canary") {
		t.Fatalf("smtp secret leaked into audit details safe=%s privileged=%s", row.DetailJSONSafe, row.DetailJSONPrivileged)
	}
	safe = decodeAuditDetail(t, row.DetailJSONSafe)
	if safe["public_base_url_present"] != false || safe["public_base_url_configured"] != false || safe["public_base_url_changed"] != false {
		t.Fatalf("smtp-only safe detail %#v", safe)
	}

	beforeCount := countAuditLogAction(t, db, "settings.notifications.update")
	status, out = patch(t, ts.URL, "/api/settings/notifications", cookie, csrf, map[string]any{"public_base_url": "ftp://ops-audit.example.com"})
	if status != 422 {
		t.Fatalf("invalid public_base_url got %d %#v", status, out)
	}
	if afterCount := countAuditLogAction(t, db, "settings.notifications.update"); afterCount != beforeCount {
		t.Fatalf("invalid validation wrote audit: before=%d after=%d", beforeCount, afterCount)
	}
}

func TestAgentAuditPrivilegedDetailAccess(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	const auditURL = "https://audit-privileged.example.com"
	if err := db.AuditWithPrivilegedDetail("admin", "settings.notifications.update", "notification_settings", "1", "127.0.0.1", `{"public_base_url_present":true,"public_base_url_configured":true,"public_base_url_changed":true}`, `{"public_base_url":{"before":"","after":"https://audit-privileged.example.com"}}`); err != nil {
		t.Fatal(err)
	}

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "普通审计层",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"audit_logs"},
	})
	if status != 201 {
		t.Fatalf("create normal token got %d %#v", status, created)
	}
	normalPlain, _ := created["token"].(string)
	normalAuthz := map[string]string{"Authorization": "Bearer " + normalPlain}

	status, out := getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs&limit=20", "", normalAuthz)
	if status != 200 {
		t.Fatalf("normal audit query got %d %#v", status, out)
	}
	encoded, _ := json.Marshal(out)
	if bytes.Contains(encoded, []byte(auditURL)) || bytes.Contains(encoded, []byte("detail_privileged")) {
		t.Fatalf("normal audit response leaked privileged detail: %s", encoded)
	}
	results, _ := out["results"].(map[string]any)
	items, _ := results["audit_logs"].(map[string]any)["items"].([]any)
	foundNormal := false
	for _, item := range items {
		row, _ := item.(map[string]any)
		if row["action"] != "settings.notifications.update" {
			continue
		}
		foundNormal = true
		detail, _ := row["detail"].(map[string]any)
		if detail["public_base_url_configured"] != true || row["detail_privileged"] != nil {
			t.Fatalf("normal audit row shape %#v", row)
		}
	}
	if !foundNormal {
		t.Fatalf("settings audit row missing in normal results %#v", items)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs_privileged", "", normalAuthz)
	if status != 403 {
		t.Fatalf("unauthorized privileged query got %d %#v", status, out)
	}

	status, created = createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "高权限审计详情",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"audit_logs_privileged"},
	})
	if status != 201 {
		t.Fatalf("create privileged token got %d %#v", status, created)
	}
	privilegedPlain, _ := created["token"].(string)
	privilegedAuthz := map[string]string{"Authorization": "Bearer " + privilegedPlain}
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=audit_logs_privileged&limit=20", "", privilegedAuthz)
	if status != 200 {
		t.Fatalf("privileged audit query got %d %#v", status, out)
	}
	results, _ = out["results"].(map[string]any)
	items, _ = results["audit_logs_privileged"].(map[string]any)["items"].([]any)
	foundPrivileged := false
	for _, item := range items {
		row, _ := item.(map[string]any)
		if row["action"] != "settings.notifications.update" {
			continue
		}
		foundPrivileged = true
		detail, _ := row["detail"].(map[string]any)
		privilegedDetail, _ := row["detail_privileged"].(map[string]any)
		urlDetail, _ := privilegedDetail["public_base_url"].(map[string]any)
		if detail["public_base_url_configured"] != true || urlDetail["before"] != "" || urlDetail["after"] != auditURL {
			t.Fatalf("privileged audit row shape %#v", row)
		}
	}
	if !foundPrivileged {
		t.Fatalf("settings audit row missing in privileged results %#v", items)
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=all&limit=20", "", privilegedAuthz)
	if status != 200 {
		t.Fatalf("privileged types=all query got %d %#v", status, out)
	}
	encoded, _ = json.Marshal(out)
	if !bytes.Contains(encoded, []byte(auditURL)) || !bytes.Contains(encoded, []byte("audit_logs_privileged")) {
		t.Fatalf("privileged types=all missing privileged audit detail: %s", encoded)
	}
}
