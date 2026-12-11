package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func createWebTestPlugin(t *testing.T, root, version, schema string) (string, string) {
	t.Helper()
	entry := "plugin-linux-amd64"
	if runtime.GOOS == "windows" {
		entry = "plugin-windows-amd64.exe"
	}
	dir := filepath.Join(root, "bbs", "testplug", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := []byte("test plugin artifact")
	if err := os.WriteFile(filepath.Join(dir, entry), binary, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	manifest := pluginapi.Manifest{ManifestVersion: 1, ID: "testplug", Kind: "bbs", Name: "测试插件", Version: version, PluginAPI: pluginapi.APIVersion, Entry: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: entry}, SHA256: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: hex.EncodeToString(sum[:])}, CredentialSchema: schema, CredentialRequires: []string{"cn_cookie", "device"}, NetworkHosts: []string{"example.com"}, Capabilities: []string{"http_json"}, Description: "测试"}
	manifest.Reauth = &pluginapi.ManifestReauth{CompatibleFrom: []string{}}
	manifest.Timeouts.RunSeconds = 1
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return "testplug", version
}

func pluginTestServer(t *testing.T) (*httptest.Server, *store.DB, string) {
	t.Helper()
	srv, db := newTestParts(t)
	root := t.TempDir()
	srv.runner.ConfigurePlugins(root, "test")
	ts := httptest.NewServer(srv)
	return ts, db, root
}

func createCredentialAccount(t *testing.T, db *store.DB, name string) store.Account {
	t.Helper()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.EncryptSecret("ltuid=1; cookie_token=test-token;")
	if err != nil {
		t.Fatal(err)
	}
	account, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, CNCookieEnc: enc, DeviceJSON: `{"id":""}`, NotifyEmailEnabled: true, NotifyEmail: "user@example.com", NotifyOnCredentialExpired: true})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestPluginSelectionPreviewCanaryReauthAndDeleteRollback(t *testing.T) {
	ts, db, root := pluginTestServer(t)
	defer ts.Close()
	defer db.Close()
	pluginID, version := createWebTestPlugin(t, root, "1.0.0", "mhy.appbbs.v3")
	account := createCredentialAccount(t, db, "灰度账号")
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, inventory := methodWithHeaders(t, "GET", ts.URL, "/api/admin/plugins", cookie, csrf, nil)
	if status != 200 || len(inventory["packages"].([]any)) != 1 {
		t.Fatalf("inventory status=%d out=%#v", status, inventory)
	}
	payload := map[string]any{"scope": "account", "kind": "bbs", "account_id": account.ID, "plugin_id": pluginID, "version": version}
	status, preview := methodWithHeaders(t, "POST", ts.URL, "/api/admin/plugins/preview", cookie, csrf, payload)
	if status != 200 {
		t.Fatalf("preview status=%d out=%#v", status, preview)
	}
	counts := preview["counts"].(map[string]any)
	if counts["reauth_required"] != float64(1) {
		t.Fatalf("preview counts=%#v", counts)
	}
	status, selected := methodWithHeaders(t, "POST", ts.URL, "/api/admin/plugins/selections", cookie, csrf, payload)
	if status != 200 {
		t.Fatalf("select status=%d out=%#v", status, selected)
	}
	updated, err := db.GetAccount(account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.ReauthRequired {
		t.Fatal("account was not marked reauth_required")
	}
	if _, err := db.GetAccountPluginSelection(account.ID, "bbs"); err != nil {
		t.Fatalf("override missing: %v", err)
	}
	events, err := db.ListNotificationEvents(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 || events[0].EventType != "credential_expired" || !strings.Contains(events[0].Body, "重新授权") {
		t.Fatalf("reauth notification missing/wrong: %#v", events)
	}

	status, out := methodWithHeaders(t, "POST", ts.URL, "/api/admin/plugins/selections/delete", cookie, csrf, map[string]any{"scope": "account", "kind": "bbs", "account_id": account.ID})
	if status != 200 {
		t.Fatalf("delete status=%d out=%#v", status, out)
	}
	updated, err = db.GetAccount(account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ReauthRequired {
		t.Fatal("reauth flag was not cleared after rollback preflight")
	}
	logs, err := db.ListAuditLogs(20)
	if err != nil {
		t.Fatal(err)
	}
	seenUpsert, seenDelete := false, false
	for _, row := range logs {
		seenUpsert = seenUpsert || row.Action == "plugin.selection.upsert"
		seenDelete = seenDelete || row.Action == "plugin.selection.delete"
	}
	if !seenUpsert || !seenDelete {
		t.Fatalf("selection audit missing upsert=%v delete=%v", seenUpsert, seenDelete)
	}
}

func httpPost(url, body string) (*http.Response, error) {
	return http.Post(url, "application/json", strings.NewReader(body))
}

func TestPluginDebugOnlyAdminInRunDetail(t *testing.T) {
	ts, db, _ := pluginTestServer(t)
	defer ts.Close()
	defer db.Close()
	account := createCredentialAccount(t, db, "调试账号")
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.FinishRun(run.ID, "success", `{"impl":{"bbs":"builtin"},"task_results":[]}`, "", "", "", 1); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertRunPluginDebug(store.RunPluginDebug{RunID: run.ID, Kind: "bbs", PluginID: "testplug", Version: "1.0.0", SHA256: strings.Repeat("a", 64), Status: "plugin_runtime", RuntimeError: "start plugin: fork/exec: no such file or directory", TranscriptJSON: `{"entries":[]}`, StderrSafe: ""}); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, out := methodWithHeaders(t, "GET", ts.URL, "/api/runs/"+jsonNumber(run.ID), cookie, csrf, nil)
	if status != 200 {
		t.Fatalf("run detail status=%d out=%#v", status, out)
	}
	debug, ok := out["plugin_debug"].([]any)
	if !ok || len(debug) != 1 {
		t.Fatalf("admin plugin_debug missing: %#v", out)
	}
	row0, _ := debug[0].(map[string]any)
	if row0["runtime_error"] != "start plugin: fork/exec: no such file or directory" {
		t.Fatalf("admin plugin_debug runtime_error missing: %#v", row0)
	}
	if summary, ok := out["summary"].(map[string]any); !ok || summary["impl"] == nil {
		t.Fatalf("admin run summary missing actual impl: %#v", out)
	}

	status, createdUser := methodWithHeaders(t, "POST", ts.URL, "/api/admin/users", cookie, csrf, map[string]any{"username": "plainuser", "password": "pass12345", "role": "user"})
	if status != 201 {
		t.Fatalf("create user status=%d out=%#v", status, createdUser)
	}
	loginResp, err := httpPost(ts.URL+"/api/auth/login", `{"username":"plainuser","password":"pass12345"}`)
	if err != nil {
		t.Fatal(err)
	}
	var userCookie string
	for _, c := range loginResp.Cookies() {
		if c.Name == "session" {
			userCookie = c.String()
		}
	}
	loginResp.Body.Close()
	status, userOut := methodWithHeaders(t, "GET", ts.URL, "/api/runs/"+jsonNumber(run.ID), userCookie, "", nil)
	if status != 200 {
		t.Fatalf("user run detail status=%d out=%#v", status, userOut)
	}
	if _, exists := userOut["plugin_debug"]; exists {
		t.Fatalf("ordinary user received plugin_debug: %#v", userOut["plugin_debug"])
	}
	if summary, ok := userOut["summary"].(map[string]any); !ok || summary["impl"] != nil {
		t.Fatalf("ordinary user received implementation detail: %#v", userOut)
	}
	getAccounts := func(cookieValue string) []map[string]any {
		req, err := http.NewRequest("GET", ts.URL+"/api/accounts", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", cookieValue)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("accounts status=%d", resp.StatusCode)
		}
		var rows []map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	adminRows := getAccounts(cookie)
	if latest, ok := adminRows[0]["latest_run"].(map[string]any); !ok || latest["impl"] == nil {
		t.Fatalf("admin accounts missing actual impl: %#v", adminRows)
	}
	userRows := getAccounts(userCookie)
	if latest, ok := userRows[0]["latest_run"].(map[string]any); !ok || latest["impl"] != nil {
		t.Fatalf("ordinary user accounts leaked impl: %#v", userRows)
	}
}

func createWebGamePluginWithTestGame(t *testing.T, root, version string) (string, string, string) {
	t.Helper()
	entry := "plugin-linux-amd64"
	if runtime.GOOS == "windows" {
		entry = "plugin-windows-amd64.exe"
	}
	dir := filepath.Join(root, "games", "game-cn-mainline", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := []byte("test game plugin artifact")
	if err := os.WriteFile(filepath.Join(dir, entry), binary, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	manifestData, err := os.ReadFile(filepath.Join("..", "..", "plugins", "game-cn-mainline", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["version"] = version
	manifest["sha256"] = map[string]any{runtime.GOOS + "/" + runtime.GOARCH: hex.EncodeToString(sum[:])}
	manifest["entry"] = map[string]any{runtime.GOOS + "/" + runtime.GOARCH: entry}
	tasks := manifest["tasks"].(map[string]any)
	groups := tasks["groups"].([]any)
	group := groups[0].(map[string]any)
	items := group["items"].([]any)
	group["items"] = append(items, map[string]any{"key": "testgame", "name": "测试游戏（国服）", "default": false})
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	profileData, err := os.ReadFile(filepath.Join("..", "..", "plugins", "game-cn-mainline", "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	var profile map[string]any
	if err := json.Unmarshal(profileData, &profile); err != nil {
		t.Fatal(err)
	}
	games := profile["games"].([]any)
	first := games[0].(map[string]any)
	testGame := map[string]any{}
	for key, value := range first {
		testGame[key] = value
	}
	testGame["id"] = "test_cn"
	testGame["config_key"] = "testgame"
	testGame["name"] = "测试游戏"
	profile["games"] = append(games, testGame)
	profileData, _ = json.Marshal(profile)
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), profileData, 0o644); err != nil {
		t.Fatal(err)
	}
	return "game-cn-mainline", version, hex.EncodeToString(sum[:])
}

func TestTaskSchemaUsesEffectiveGamePluginMetadata(t *testing.T) {
	ts, db, root := pluginTestServer(t)
	defer ts.Close()
	defer db.Close()
	pluginID, version, sha := createWebGamePluginWithTestGame(t, root, "1.0.0")
	if err := db.UpsertGlobalPluginSelection("game.cn", pluginID, version, sha, "test"); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, schema := methodWithHeaders(t, "GET", ts.URL, "/api/task-schema", cookie, csrf, nil)
	if status != 200 {
		t.Fatalf("task schema status=%d out=%#v", status, schema)
	}
	gameSchema := schema["game.cn"].(map[string]any)
	groups := gameSchema["groups"].([]any)
	items := groups[0].(map[string]any)["items"].([]any)
	found := false
	for _, item := range items {
		if item.(map[string]any)["key"] == "testgame" {
			found = true
		}
	}
	if !found {
		t.Fatalf("testgame metadata missing: %#v", items)
	}
	account := createCredentialAccount(t, db, "动态任务账号")
	status, out := methodWithHeaders(t, "GET", ts.URL, "/api/accounts/"+jsonNumber(account.ID), cookie, csrf, nil)
	if status != 200 || out["task_schema"] == nil {
		t.Fatalf("account schema status=%d out=%#v", status, out)
	}
}
