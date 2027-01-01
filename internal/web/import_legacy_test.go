package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func legacyTestYAML(marker string) string {
	return fmt.Sprintf(`version: 16
enable: true
account:
  cookie: "ltuid=%s; cookie_token=dummy-%s;"
  stoken: "dummy-stoken-%s"
  stuid: "%s"
  mid: "mid-%s"
device:
  name: "Xiaomi MI 6"
  model: "Mi 6"
  id: "device-%s"
  fp: "fp-%s"
mihoyobbs:
  enable: true
games:
  cn:
    enable: true
  os:
    enable: false
`, marker, marker, marker, marker, marker, marker, marker)
}

func legacyImportItems(names ...string) []map[string]any {
	items := make([]map[string]any, 0, len(names))
	for i, name := range names {
		items = append(items, map[string]any{"filename": fmt.Sprintf("%s.yaml", name), "display_name": name, "content": legacyTestYAML(fmt.Sprintf("%s-%d", name, i))})
	}
	return items
}

func TestImportLegacyRejectsInvalidBatchAtomically(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	items := legacyImportItems("合法导入")
	items = append(items, map[string]any{"filename": "broken.yaml", "display_name": "失败导入", "content": "version: ["})
	status, out := post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"items": items})
	if status != 422 {
		t.Fatalf("invalid batch status=%d out=%#v", status, out)
	}
	if out["batch_status"] != "rejected" || out["total"].(float64) != 2 || out["succeeded"].(float64) != 0 || out["failed"].(float64) != 2 {
		t.Fatalf("invalid batch counters=%#v", out)
	}
	results := out["results"].([]any)
	first := results[0].(map[string]any)
	second := results[1].(map[string]any)
	if first["status"] != "not_applied" || first["account_id"] != nil {
		t.Fatalf("valid item should be not_applied: %#v", first)
	}
	if second["status"] != "failed" || second["error"] == nil || second["error"] == "" {
		t.Fatalf("invalid item should be failed with error: %#v", second)
	}
	if _, err := db.GetAccountByDisplayName("合法导入"); err == nil {
		t.Fatal("invalid batch partially wrote first account")
	}
	if _, err := db.GetAccountByDisplayName("失败导入"); err == nil {
		t.Fatal("invalid batch partially wrote failed account")
	}

	items = legacyImportItems("DupName", " dupname ")
	status, out = post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"items": items})
	if status != 422 || out["batch_status"] != "rejected" {
		t.Fatalf("batch duplicate status=%d out=%#v", status, out)
	}
	results = out["results"].([]any)
	if results[0].(map[string]any)["status"] != "not_applied" || results[1].(map[string]any)["status"] != "failed" {
		t.Fatalf("batch duplicate results=%#v", results)
	}
	if _, err := db.GetAccountByDisplayName("DupName"); err == nil {
		t.Fatal("duplicate batch partially wrote account")
	}

	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	for _, log := range logs {
		if log.Action == "account.import_legacy" {
			t.Fatalf("validation-rejected import wrote success audit: %#v", log)
		}
	}
	status, out = post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"items": legacyImportItems("未知字段"), "unexpected": true})
	if status != 422 || out["batch_status"] != "rejected" {
		t.Fatalf("unknown top-level field status=%d out=%#v", status, out)
	}
}

func TestImportLegacySuccessAndNormalizedUpdatePreservesAssignments(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	existing, err := db.CreateAccount(store.Account{DisplayName: "Alice", Enabled: true, DeviceJSON: `{"old":true}`, TaskConfigJSON: schedulerTestTaskConfig()})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "导入保留代理", Scheme: "http", Host: "legacy-import.example.invalid", Port: 8080, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: existing.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxy.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}

	items := legacyImportItems(" alice ", "Bob")
	status, out := post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"update_existing": true, "items": items})
	if status != 200 {
		t.Fatalf("success batch status=%d out=%#v", status, out)
	}
	if out["batch_status"] != "applied" || out["total"].(float64) != 2 || out["succeeded"].(float64) != 2 || out["failed"].(float64) != 0 {
		t.Fatalf("success counters=%#v", out)
	}
	results := out["results"].([]any)
	first := results[0].(map[string]any)
	second := results[1].(map[string]any)
	if first["status"] != "updated" || int64(first["account_id"].(float64)) != existing.ID {
		t.Fatalf("normalized existing result=%#v want id=%d", first, existing.ID)
	}
	if second["status"] != "created" || second["account_id"] == nil {
		t.Fatalf("created result=%#v", second)
	}
	updated, err := db.GetAccount(existing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated.DeviceJSON, "Xiaomi MI 6") || strings.Contains(updated.DeviceJSON, "old") {
		t.Fatalf("existing device not replaced: %s", updated.DeviceJSON)
	}
	assignment, err := db.GetAccountProxyAssignment(existing.ID, netproxy.KindBBS)
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Mode != netproxy.ModeProxy || assignment.ProxyID != proxy.ID || assignment.FailurePolicy != netproxy.PolicyFailClosed {
		t.Fatalf("import update did not preserve assignment: %#v", assignment)
	}
	if _, err := db.GetAccountByDisplayName("Bob"); err != nil {
		t.Fatalf("Bob not created: %v", err)
	}
	logs, err := db.ListAuditLogs(100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, log := range logs {
		if log.Action != "account.import_legacy" {
			continue
		}
		found = true
		for _, forbidden := range []string{"dummy-stoken", "cookie_token", "legacy-import.example.invalid", "version: 16"} {
			if strings.Contains(log.DetailJSONSafe, forbidden) {
				t.Fatalf("import audit leaked %s: %s", forbidden, log.DetailJSONSafe)
			}
		}
	}
	if !found {
		t.Fatal("successful import audit missing")
	}
}

func TestImportLegacyConflictAndCapacityRollback(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	if _, err := db.CreateAccount(store.Account{DisplayName: "既有账号", Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()}); err != nil {
		t.Fatal(err)
	}
	items := legacyImportItems("既有账号", "不应落库")
	status, out := post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"items": items})
	if status != 422 || out["batch_status"] != "rejected" {
		t.Fatalf("existing conflict status=%d out=%#v", status, out)
	}
	results := out["results"].([]any)
	if results[0].(map[string]any)["status"] != "failed" || results[1].(map[string]any)["status"] != "not_applied" {
		t.Fatalf("existing conflict results=%#v", results)
	}
	if _, err := db.GetAccountByDisplayName("不应落库"); err == nil {
		t.Fatal("name conflict batch partially wrote valid account")
	}

	for i := 0; i < 8; i++ {
		if _, err := db.CreateAccount(store.Account{DisplayName: fmt.Sprintf("系统组账号%d", i), Enabled: true, DeviceJSON: `{}`, TaskConfigJSON: schedulerTestTaskConfig()}); err != nil {
			t.Fatal(err)
		}
	}
	status, out = patch(t, ts.URL, "/api/settings/scheduler", cookie, csrf, map[string]any{"egress_gap_experiment_enabled": true})
	if status != 200 {
		t.Fatalf("enable experiment status=%d out=%#v", status, out)
	}
	status, out = post(t, ts.URL, "/api/accounts/import-legacy", cookie, csrf, map[string]any{"items": legacyImportItems("容量第十人")})
	if status != 409 {
		t.Fatalf("capacity import status=%d out=%#v", status, out)
	}
	if out["batch_status"] != "rejected" || out["succeeded"].(float64) != 0 || out["failed"].(float64) != 1 {
		t.Fatalf("capacity counters=%#v", out)
	}
	result := out["results"].([]any)[0].(map[string]any)
	if result["status"] != "not_applied" || result["account_id"] != nil {
		t.Fatalf("capacity result=%#v", result)
	}
	if _, err := db.GetAccountByDisplayName("容量第十人"); err == nil {
		t.Fatal("capacity-rejected import still wrote account")
	}
}

func TestNormalizedDisplayNameMatchingDeterministicOrder(t *testing.T) {
	ordered := []store.Account{{ID: 2, DisplayName: "alice"}, {ID: 5, DisplayName: "Alice"}, {ID: 7, DisplayName: " ALICE "}}
	match, ok := matchAccountByNormalizedDisplayName(ordered, "Alice")
	if !ok || match.ID != 5 {
		t.Fatalf("exact case should win: %#v", match)
	}
	match, ok = matchAccountByNormalizedDisplayName(ordered, "aLice")
	if !ok || match.ID != 2 {
		t.Fatalf("fallback should pick minimum id in id-ordered input: %#v", match)
	}
}
