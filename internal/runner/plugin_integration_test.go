package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func referencePluginVersion(t *testing.T, sourceDir string) string {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, "plugins", sourceDir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest pluginapi.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest.Version
}

func buildReferencePackage(t *testing.T, root string) *pluginhost.Package {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	entry := "plugin-linux-amd64"
	if runtime.GOOS == "windows" {
		entry = "plugin-windows-amd64.exe"
	}
	version := referencePluginVersion(t, "bbs-mainline")
	dir := filepath.Join(root, "bbs", "bbs-mainline", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, entry)
	cmd := exec.Command("go", "build", "-o", bin, "./plugins/bbs-mainline")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build reference plugin: %v\n%s", err, out)
	}
	for _, name := range []string{"plugin.json", "profile.json"} {
		data, err := os.ReadFile(filepath.Join(repo, "plugins", "bbs-mainline", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	binary, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	manifestPath := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest pluginapi.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.SHA256[runtime.GOOS+"/"+runtime.GOARCH] = hex.EncodeToString(sum[:])
	data, _ = json.Marshal(manifest)
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	pkg, err := pluginhost.FindPackage(root, "bbs", "bbs-mainline", version)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func buildPluginPackage(t *testing.T, root, kind, sourceDir, pluginID, version string) *pluginhost.Package {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	entry := "plugin-linux-amd64"
	if runtime.GOOS == "windows" {
		entry = "plugin-windows-amd64.exe"
	}
	rootKind := "bbs"
	if kind == "game.cn" {
		rootKind = "games"
	}
	dir := filepath.Join(root, rootKind, pluginID, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, entry)
	cmd := exec.Command("go", "build", "-o", bin, "./plugins/"+sourceDir)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build plugin %s: %v\n%s", sourceDir, err, out)
	}
	for _, name := range []string{"plugin.json", "profile.json"} {
		data, err := os.ReadFile(filepath.Join(repo, "plugins", sourceDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	binary, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	manifestPath := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest pluginapi.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.SHA256[runtime.GOOS+"/"+runtime.GOARCH] = hex.EncodeToString(sum[:])
	data, _ = json.Marshal(manifest)
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	pkg, err := pluginhost.FindPackage(root, kind, pluginID, version)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func buildGameReferencePackage(t *testing.T, root string) *pluginhost.Package {
	return buildPluginPackage(t, root, "game.cn", "game-cn-mainline", "game-cn-mainline", referencePluginVersion(t, "game-cn-mainline"))
}

func TestExternalBBSPluginExecutionPersistsImplAndDebug(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	pkg := buildReferencePackage(t, pluginRoot)
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.ConfigurePlugins(pluginRoot, "test-host")
	manager.pluginHost = &pluginhost.Host{HostVersion: "test-host", HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/apihub/wapi/getUserMissionsState":
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":120,"total_points":120}}`), nil
		case "/apihub/api/querySignInStatus":
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"is_signed":true}}`), nil
		default:
			t.Errorf("unexpected plugin request: %s", req.URL.String())
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		}
	})}}
	if err := db.UpsertGlobalPluginSelection("bbs", pkg.ID, pkg.Version, pkg.EntrySHA256, "test"); err != nil {
		t.Fatal(err)
	}
	cookie := "ltuid=1; cookie_token=secret-cookie-token-123456;"
	enc, err := box.EncryptSecret(cookie)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": true, "checkin": true},
		"games":     map[string]any{"cn": map[string]any{"enable": false}},
	})
	account, err := db.CreateAccount(store.Account{DisplayName: "插件账号", Enabled: true, CNCookieEnc: enc, TaskConfigJSON: string(taskConfig)})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)
	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != "success" {
		t.Fatalf("run status=%q summary=%s message=%s", finished.Status, finished.SummaryJSON, finished.ErrorMessageSafe)
	}
	var summary map[string]any
	if err := json.Unmarshal([]byte(finished.SummaryJSON), &summary); err != nil {
		t.Fatal(err)
	}
	impl, ok := summary["impl"].(map[string]any)
	if !ok {
		t.Fatalf("summary impl is not object: %#v", summary["impl"])
	}
	bbsImpl, ok := impl["bbs"].(map[string]any)
	if !ok || bbsImpl["id"] != "bbs-mainline" || bbsImpl["sha256"] != pkg.EntrySHA256 {
		t.Fatalf("unexpected bbs impl: %#v", impl["bbs"])
	}
	if impl["game.cn"] != "builtin" {
		t.Fatalf("unexpected game impl: %#v", impl["game.cn"])
	}
	var transcript, status string
	if err := db.QueryRow("SELECT transcript_json,status FROM run_plugin_debug WHERE run_id=? AND kind='bbs'", run.ID).Scan(&transcript, &status); err != nil {
		t.Fatal(err)
	}
	if status != "success" || !strings.Contains(transcript, "{{$secret:cn_cookie}}") {
		t.Fatalf("unexpected debug transcript status=%q transcript=%s", status, transcript)
	}
	if strings.Contains(transcript, cookie) || strings.Contains(transcript, "secret-cookie-token-123456") {
		t.Fatalf("debug transcript leaked cookie: %s", transcript)
	}
}

func TestExternalBBSPluginLargePostListDoesNotBreakProtocol(t *testing.T) {
	pluginRoot := t.TempDir()
	pkg := buildReferencePackage(t, pluginRoot)
	padding := strings.Repeat("x", 900*1024)
	unsigned := `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":false},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
	detailCalls := 0
	host := &pluginhost.Host{HostVersion: "test-host", HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/apihub/wapi/getUserMissionsState":
			return fakeJSONResponse(unsigned), nil
		case "/apihub/api/querySignInStatus":
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"is_signed":true}}`), nil
		case "/apihub/app/api/signIn":
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		case "/post/api/getForumPostList":
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"list":[{"post":{"post_id":"12345","subject":"大响应测试帖"}}],"pad":"` + padding + `"}}`), nil
		case "/post/api/getPostFull":
			detailCalls++
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		default:
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		}
	})}}
	out := host.Execute(pkg, pluginhost.ExecInput{
		RunID: 1, Kind: "bbs", Trigger: "manual",
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试", STUID: "100", MID: "mid"},
		SecretRefs: []string{"cn_cookie", "stoken"},
		Secrets:    map[string]string{"cn_cookie": "cookie", "stoken": "stoken"},
		Device:     map[string]any{"id": "device-id"},
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": true, "like": false, "share": false},
	})
	if out.RuntimeError != "" {
		t.Fatalf("runtime error=%q status=%q stderr=%q", out.RuntimeError, out.Status, out.Stderr)
	}
	if out.Status != "success" {
		t.Fatalf("status=%q tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if detailCalls == 0 {
		t.Fatal("complete large post list was not parsed by plugin; post detail was never requested")
	}
	for _, entry := range out.Transcript {
		if _, bad := entry["response_transport_error"]; bad {
			t.Fatalf("unexpected transport error entry: %#v", entry)
		}
	}
}

func TestPluginRuntimeFailureIsNotMisclassified(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	pkg := buildReferencePackage(t, pluginRoot)
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.ConfigurePlugins(pluginRoot, "test-host")
	if err := db.UpsertGlobalPluginSelection("bbs", pkg.ID, pkg.Version, strings.Repeat("0", 64), "test"); err != nil {
		t.Fatal(err)
	}
	enc, err := box.EncryptSecret("ltuid=1; cookie_token=x;")
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{"mihoyobbs": map[string]any{"enable": true}, "games": map[string]any{"cn": map[string]any{"enable": false}}})
	account, err := db.CreateAccount(store.Account{DisplayName: "插件故障", Enabled: true, CNCookieEnc: enc, TaskConfigJSON: string(taskConfig)})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)
	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]any
	if err := json.Unmarshal([]byte(finished.SummaryJSON), &summary); err != nil {
		t.Fatal(err)
	}
	if finished.ErrorType != "plugin_runtime" {
		t.Fatalf("error_type=%#v summary=%s", finished.ErrorType, finished.SummaryJSON)
	}
	var status, runtimeError string
	if err := db.QueryRow("SELECT status,runtime_error FROM run_plugin_debug WHERE run_id=? AND kind='bbs'", run.ID).Scan(&status, &runtimeError); err != nil {
		t.Fatal(err)
	}
	if status != "plugin_runtime" {
		t.Fatalf("debug status=%q", status)
	}
	if runtimeError != "plugin artifact hash mismatch" {
		t.Fatalf("runtime_error not persisted, got %q", runtimeError)
	}
}

func copyReferencePackageVersion(t *testing.T, root string, fromVersion, toVersion string) *pluginhost.Package {
	t.Helper()
	src := filepath.Join(root, "bbs", "bbs-mainline", fromVersion)
	dst := filepath.Join(root, "bbs", "bbs-mainline", toVersion)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(src, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name() == "plugin.json" {
			var manifest pluginapi.Manifest
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.Version = toVersion
			data, _ = json.Marshal(manifest)
		}
		mode := os.FileMode(0o644)
		if strings.HasPrefix(entry.Name(), "plugin-") && !strings.HasSuffix(entry.Name(), ".json") {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(dst, entry.Name()), data, mode); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := pluginhost.FindPackage(root, "bbs", "bbs-mainline", toVersion)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestAccountOverrideWinsOverGlobalSelection(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	globalPkg := buildReferencePackage(t, pluginRoot)
	canaryPkg := copyReferencePackageVersion(t, pluginRoot, globalPkg.Version, "999.0.0")
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.ConfigurePlugins(pluginRoot, "test-host")
	manager.pluginHost = &pluginhost.Host{HostVersion: "test-host", HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/apihub/api/querySignInStatus" {
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"is_signed":true}}`), nil
		}
		return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":120,"total_points":120}}`), nil
	})}}
	if err := db.UpsertGlobalPluginSelection("bbs", globalPkg.ID, globalPkg.Version, globalPkg.EntrySHA256, "test"); err != nil {
		t.Fatal(err)
	}
	enc, _ := box.EncryptSecret("ltuid=1; cookie_token=x;")
	taskConfig, _ := json.Marshal(map[string]any{"mihoyobbs": map[string]any{"enable": true}, "games": map[string]any{"cn": map[string]any{"enable": false}}})
	account, err := db.CreateAccount(store.Account{DisplayName: "canary", Enabled: true, CNCookieEnc: enc, TaskConfigJSON: string(taskConfig)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertAccountPluginSelection(account.ID, "bbs", canaryPkg.ID, canaryPkg.Version, canaryPkg.EntrySHA256, "test"); err != nil {
		t.Fatal(err)
	}
	run, _ := db.CreateRun(account.ID, "manual")
	manager.execute(run.ID)
	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(finished.SummaryJSON, `"version":"999.0.0"`) {
		t.Fatalf("override version not used: %s", finished.SummaryJSON)
	}
}

func TestReauthRequiredAccountDoesNotExecuteBBSOrNetwork(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
	})
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: transport}, RandSleep: false}
	}
	enc, _ := box.EncryptSecret("ltuid=1; cookie_token=x;")
	taskConfig, _ := json.Marshal(map[string]any{"mihoyobbs": map[string]any{"enable": true}, "games": map[string]any{"cn": map[string]any{"enable": false}}})
	account, err := db.CreateAccount(store.Account{DisplayName: "reauth", Enabled: true, CNCookieEnc: enc, TaskConfigJSON: string(taskConfig), ReauthRequired: true})
	if err != nil {
		t.Fatal(err)
	}
	run, _ := db.CreateRun(account.ID, "manual")
	manager.execute(run.ID)
	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.ErrorType != "reauth_required" || !strings.Contains(finished.SummaryJSON, `"reauth_required"`) {
		t.Fatalf("run error=%q summary=%s", finished.ErrorType, finished.SummaryJSON)
	}
	if calls != 0 {
		t.Fatalf("reauth account generated network traffic calls=%d", calls)
	}
}

func TestExternalGameCNPluginExecutionPersistsImplAndDebug(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	pkg := buildGameReferencePackage(t, pluginRoot)
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.ConfigurePlugins(pluginRoot, "test-host")
	manager.pluginHost = &pluginhost.Host{HostVersion: "test-host", HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/binding/api/getUserGameRolesByCookie":
			body = `{"retcode":0,"message":"OK","data":{"list":[{"nickname":"测试角色","game_uid":"100000001","region":"cn_gf01"}]}}`
		case "/event/luna/home":
			body = `{"retcode":0,"message":"OK","data":{"awards":[]}}`
		case "/event/luna/info":
			body = `{"retcode":0,"message":"OK","data":{"first_bind":false,"is_sign":false,"total_sign_day":1}}`
		case "/event/luna/sign":
			body = `{"retcode":0,"message":"OK","data":{"success":0}}`
		default:
			t.Errorf("unexpected game plugin request: %s", req.URL.String())
			body = `{"retcode":999,"message":"unexpected","data":{}}`
		}
		return fakeJSONResponse(body), nil
	})}}
	if err := db.UpsertGlobalPluginSelection("game.cn", pkg.ID, pkg.Version, pkg.EntrySHA256, "test"); err != nil {
		t.Fatal(err)
	}
	cookie := "ltuid=1; cookie_token=secret-game-cookie-token-123456;"
	enc, err := box.EncryptSecret(cookie)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": false},
		"games":     map[string]any{"cn": map[string]any{"enable": true, "genshin": map[string]any{"checkin": true}}},
	})
	account, err := db.CreateAccount(store.Account{DisplayName: "游戏插件账号", Enabled: true, CNCookieEnc: enc, TaskConfigJSON: string(taskConfig)})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)
	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != "success" {
		t.Fatalf("run status=%q summary=%s message=%s", finished.Status, finished.SummaryJSON, finished.ErrorMessageSafe)
	}
	var summary map[string]any
	if err := json.Unmarshal([]byte(finished.SummaryJSON), &summary); err != nil {
		t.Fatal(err)
	}
	impl := summary["impl"].(map[string]any)
	gameImpl, ok := impl["game.cn"].(map[string]any)
	if !ok || gameImpl["id"] != "game-cn-mainline" || gameImpl["sha256"] != pkg.EntrySHA256 {
		t.Fatalf("unexpected game impl: %#v", impl["game.cn"])
	}
	if impl["bbs"] != "builtin" {
		t.Fatalf("unexpected bbs impl: %#v", impl["bbs"])
	}
	var transcript, status string
	if err := db.QueryRow("SELECT transcript_json,status FROM run_plugin_debug WHERE run_id=? AND kind='game.cn'", run.ID).Scan(&transcript, &status); err != nil {
		t.Fatal(err)
	}
	if status != "success" || !strings.Contains(transcript, "{{$secret:cn_cookie}}") {
		t.Fatalf("unexpected game debug transcript status=%q transcript=%s", status, transcript)
	}
	if strings.Contains(transcript, cookie) || strings.Contains(transcript, "secret-game-cookie-token-123456") {
		t.Fatalf("game debug transcript leaked cookie: %s", transcript)
	}
}
