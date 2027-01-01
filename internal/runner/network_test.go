package runner

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func networkTestBox(t *testing.T) *sec.SecretBox {
	t.Helper()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func networkTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func networkTaskConfig(bbsEnabled, gameEnabled bool) map[string]any {
	return map[string]any{
		"mihoyobbs": map[string]any{"enable": bbsEnabled},
		"games":     map[string]any{"cn": map[string]any{"enable": gameEnabled}},
	}
}

func TestNetworkPlanSessionPrepFollowsFirstRelatedModule(t *testing.T) {
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "network", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "bbs-proxy", Scheme: "http", Host: "localhost", Port: 8080, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "proxy", ProxyID: proxy.ID, FailurePolicy: "fallback_direct"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "game.cn", Mode: "direct"}); err != nil {
		t.Fatal(err)
	}

	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, true))
	defer plan.cleanup()
	session := plan.entries[netproxy.KindSessionPrep]
	if session.err != nil {
		t.Fatal(session.err)
	}
	if session.source != "derived" || session.derivedFrom != "bbs" || session.runtime.Mode != "proxy" || session.runtime.ProxyID != proxy.ID {
		t.Fatalf("session_prep derivation mismatch: %+v", session)
	}
	if plan.entries["game.cn"].runtime.Mode != "direct" {
		t.Fatalf("game.cn mode=%q", plan.entries["game.cn"].runtime.Mode)
	}
}

func TestNetworkPlanExplicitSessionPrepOverridesDerivedModule(t *testing.T) {
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "network", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "bbs-proxy", Scheme: "http", Host: "localhost", Port: 8080, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "proxy", ProxyID: proxy.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "session_prep", Mode: "direct"}); err != nil {
		t.Fatal(err)
	}

	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, false))
	defer plan.cleanup()
	session := plan.entries[netproxy.KindSessionPrep]
	if session.err != nil {
		t.Fatal(session.err)
	}
	if session.source != "explicit" || session.runtime.Mode != "direct" {
		t.Fatalf("explicit session_prep not respected: %+v", session)
	}
}

func TestNetworkPlanSummaryDoesNotLeakProxyEndpointOrCredentials(t *testing.T) {
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "network", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.EncryptSecret("proxy-password-123")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "safe-proxy-name", Scheme: "http", Host: "internal-proxy.example", Port: 8080, Username: "proxy-user", PasswordEnc: enc, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "proxy", ProxyID: proxy.ID, FailurePolicy: "fail_closed"}); err != nil {
		t.Fatal(err)
	}
	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, false))
	defer plan.cleanup()
	encoded, err := json.Marshal(plan.summary(map[string]bool{netproxy.KindSessionPrep: true, signin.ModuleKindBBS: true, signin.ModuleKindGameCN: true}))
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if !strings.Contains(text, "safe-proxy-name") {
		t.Fatalf("summary missing proxy display name: %s", text)
	}
	for _, forbidden := range []string{"internal-proxy.example", "proxy-user", "proxy-password-123", "8080"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("summary leaked %q: %s", forbidden, text)
		}
	}
}

func clearProxyEnvForTest(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(key, "")
	}
}

func TestNetworkSummaryEgressSnapshotAndRunMetadata(t *testing.T) {
	clearProxyEnvForTest(t)
	t.Setenv("ALL_PROXY", "http://all-proxy-should-not-count.invalid")
	t.Setenv("NO_PROXY", "localhost")
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "snapshot", Enabled: true, MID: "mid-1"})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "snapshot-proxy", Scheme: "http", Host: "snapshot-proxy.example.invalid", Port: 8080, Enabled: true, EgressGroupLabel: "出口A"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxy.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindGameCN, Mode: netproxy.ModeDirect, FailurePolicy: netproxy.PolicyFallbackDirect}); err != nil {
		t.Fatal(err)
	}

	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, true))
	defer plan.cleanup()
	executed := map[string]bool{netproxy.KindSessionPrep: true, signin.ModuleKindBBS: true, signin.ModuleKindGameCN: true}
	summary := plan.summary(executed)
	bbs := summary[signin.ModuleKindBBS].(map[string]any)
	session := summary[netproxy.KindSessionPrep].(map[string]any)
	game := summary[signin.ModuleKindGameCN].(map[string]any)
	if bbs["egress_group_type"] != "proxy" || session["egress_group_type"] != "proxy" {
		t.Fatalf("proxy scope group types missing: %#v", summary)
	}
	if bbs["egress_group_key"] == "" || bbs["egress_group_key"] != session["egress_group_key"] {
		t.Fatalf("derived session_prep should share bbs proxy group: bbs=%#v session=%#v", bbs, session)
	}
	if game["egress_group_type"] != "direct" || game["egress_group_key"] != "direct" {
		t.Fatalf("direct fixed group missing: %#v", game)
	}
	run := summary["run"].(map[string]any)
	if run["mixed_egress_other_module"] != true || run["fallback_used"] != false || run["explicit_session_prep"] != false {
		t.Fatalf("run metadata mismatch: %#v", run)
	}
	if run["env_proxy_set"] != false {
		t.Fatalf("ALL_PROXY/NO_PROXY must not count as env proxy: %#v", run)
	}
	encoded, _ := json.Marshal(summary)
	for _, forbidden := range []string{"出口A", "snapshot-proxy.example.invalid", "8080"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("network snapshot leaked %q: %s", forbidden, encoded)
		}
	}

	t.Setenv("http_proxy", "http://lower-proxy-example.invalid")
	if !envProxySet() {
		t.Fatal("lowercase http_proxy presence should be detected")
	}
}

func TestNetworkSummaryScopeNoneLeavesGroupFieldsEmpty(t *testing.T) {
	clearProxyEnvForTest(t)
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "scope-none", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(false, false))
	defer plan.cleanup()
	summary := plan.summary(map[string]bool{netproxy.KindSessionPrep: true})
	session := summary[netproxy.KindSessionPrep].(map[string]any)
	if _, exists := session["egress_group_key"]; exists {
		t.Fatalf("scope=none session_prep must not carry a group key: %#v", session)
	}
	run := summary["run"].(map[string]any)
	if run["mixed_egress_other_module"] != false {
		t.Fatalf("scope=none mixed flag must stay false: %#v", run)
	}
}

func TestNetworkRunSummaryFallbackAggregationAndFirstFallbackSemantics(t *testing.T) {
	clearProxyEnvForTest(t)
	runtime := func(fallback bool) netproxy.Runtime {
		return netproxy.Runtime{Mode: netproxy.ModeProxy, FailurePolicy: netproxy.PolicyFallbackDirect, FallbackUsed: func() bool { return fallback }}
	}
	plan := &accountNetworkPlan{entries: map[string]networkRuntimeEntry{
		netproxy.KindSessionPrep: {runtime: runtime(false), source: "derived", groupType: "proxy", groupKey: "label:g1"},
		signin.ModuleKindBBS:     {runtime: runtime(true), source: "explicit", groupType: "proxy", groupKey: "label:g1"},
		signin.ModuleKindGameCN:  {runtime: runtime(false), source: "explicit", groupType: "proxy", groupKey: "label:g1"},
	}}
	executed := map[string]bool{netproxy.KindSessionPrep: true, signin.ModuleKindBBS: true, signin.ModuleKindGameCN: true}
	run := plan.runSummary(executed)
	if run["fallback_used"] != true {
		t.Fatalf("first module fallback should aggregate to run fallback: %#v", run)
	}
	if run["mixed_egress_other_module"] != false {
		t.Fatalf("first module fallback alone must not set mixed egress: %#v", run)
	}

	session := plan.entries[netproxy.KindSessionPrep]
	session.runtime = runtime(true)
	plan.entries[netproxy.KindSessionPrep] = session
	run = plan.runSummary(executed)
	if run["mixed_egress_other_module"] != true {
		t.Fatalf("other scope fallback to direct should differ from proxy baseline: %#v", run)
	}
}

func TestNetworkSummaryInvalidProxyKeepsIntentGroupKey(t *testing.T) {
	clearProxyEnvForTest(t)
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "invalid-intent", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "invalid-intent-proxy", Scheme: "http", Host: "invalid-intent.example.invalid", Port: 8080, Enabled: false, EgressGroupLabel: "无效意图组"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxy.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, false))
	defer plan.cleanup()
	summary := plan.summary(map[string]bool{signin.ModuleKindBBS: true})
	bbs := summary[signin.ModuleKindBBS].(map[string]any)
	if bbs["status"] != "invalid" || bbs["egress_group_type"] != "proxy" || bbs["egress_group_key"] == "" {
		t.Fatalf("invalid proxy should retain intent group key: %#v", bbs)
	}
	encoded, _ := json.Marshal(summary)
	if strings.Contains(string(encoded), "无效意图组") || strings.Contains(string(encoded), "invalid-intent.example.invalid") {
		t.Fatalf("invalid intent snapshot leaked raw label or endpoint: %s", encoded)
	}

	if _, err := db.Exec("PRAGMA foreign_keys=OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM proxies WHERE id=?", proxy.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	plan = manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, false))
	defer plan.cleanup()
	summary = plan.summary(map[string]bool{signin.ModuleKindBBS: true})
	bbs = summary[signin.ModuleKindBBS].(map[string]any)
	if _, exists := bbs["egress_group_key"]; exists {
		t.Fatalf("deleted proxy cannot derive a group key: %#v", bbs)
	}
}

func TestCaptchaRecoverySnapshotDoesNotCountUnexecutedGame(t *testing.T) {
	clearProxyEnvForTest(t)
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := &Manager{db: db, box: box}
	account, err := db.CreateAccount(store.Account{DisplayName: "recovery-snapshot", Enabled: true, MID: "mid-1"})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := db.CreateProxy(store.Proxy{Name: "recovery-proxy", Scheme: "http", Host: "recovery-proxy.example.invalid", Port: 8080, Enabled: true, EgressGroupLabel: "恢复出口"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxy.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: netproxy.KindGameCN, Mode: netproxy.ModeDirect, FailurePolicy: netproxy.PolicyFallbackDirect}); err != nil {
		t.Fatal(err)
	}
	plan := manager.buildAccountNetworkPlan(account.ID, networkTaskConfig(true, true))
	defer plan.cleanup()
	executed := recoveryNetworkSnapshotScopes(account, "cookie", "stoken")
	summary := plan.summary(executed)
	game := summary[signin.ModuleKindGameCN].(map[string]any)
	if _, exists := game["egress_group_key"]; exists {
		t.Fatalf("unexecuted game.cn must not carry a runtime group key: %#v", game)
	}
	run := summary["run"].(map[string]any)
	if run["mixed_egress_other_module"] != false {
		t.Fatalf("captcha recovery must not be marked mixed by unexecuted game.cn: %#v", run)
	}
}

func TestRecoverySnapshotScopesExcludeGameAndMissingCredentials(t *testing.T) {
	account := store.Account{Enabled: true, MID: "mid-1"}
	scopes := recoveryNetworkSnapshotScopes(account, "cookie", "stoken")
	if !scopes[netproxy.KindSessionPrep] || !scopes[signin.ModuleKindBBS] || scopes[signin.ModuleKindGameCN] {
		t.Fatalf("recovery scopes=%#v", scopes)
	}
	if got := recoveryNetworkSnapshotScopes(account, "", "stoken"); len(got) != 0 {
		t.Fatalf("missing cookie must produce no recovery scopes: %#v", got)
	}
	standardWithoutSToken := standardNetworkSnapshotScopes(account, networkTaskConfig(true, true), "cookie", "")
	if standardWithoutSToken[netproxy.KindSessionPrep] || !standardWithoutSToken[signin.ModuleKindBBS] || !standardWithoutSToken[signin.ModuleKindGameCN] {
		t.Fatalf("missing stoken should exclude only session_prep: %#v", standardWithoutSToken)
	}
}

type staticNetworkModule struct {
	kind  string
	tasks []signin.TaskResult
}

func (m staticNetworkModule) Kind() string { return m.kind }
func (m staticNetworkModule) Run(signin.ModuleInput) signin.ModuleOutput {
	return signin.ModuleOutput{Status: "failed", Tasks: append([]signin.TaskResult(nil), m.tasks...)}
}

func TestProxyAwareModuleReclassifiesFailClosedNetworkFailure(t *testing.T) {
	delegate := staticNetworkModule{kind: "bbs", tasks: []signin.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "failed", Reason: "签到网络失败", ReasonCode: "net_failure"}}}
	wrapped := proxyAwareModule{delegate: delegate, runtime: netproxy.Runtime{Mode: netproxy.ModeProxy, FailurePolicy: netproxy.PolicyFailClosed}}
	out := wrapped.Run(signin.ModuleInput{})
	if out.Tasks[0].ReasonCode != "proxy_unavailable" || !strings.Contains(out.Tasks[0].Reason, "显式代理不可用") {
		t.Fatalf("fail-closed network failure not reclassified: %+v", out.Tasks[0])
	}

	fallback := proxyAwareModule{delegate: delegate, runtime: netproxy.Runtime{Mode: netproxy.ModeProxy, FailurePolicy: netproxy.PolicyFallbackDirect}}
	out = fallback.Run(signin.ModuleInput{})
	if out.Tasks[0].ReasonCode != "net_failure" {
		t.Fatalf("fallback-direct failure should keep original classification: %+v", out.Tasks[0])
	}
}

func TestManualRunInvalidProxyDoesNotPerformNetworkRequests(t *testing.T) {
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			t.Errorf("unexpected network request through invalid proxy configuration: %s", req.URL.String())
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		})}, RandSleep: false}
	}

	proxy, err := db.CreateProxy(store.Proxy{Name: "disabled-proxy", Scheme: "http", Host: "localhost", Port: 8080, Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	cookie := "ltuid=1; cookie_token=network-test-secret;"
	enc, err := box.EncryptSecret(cookie)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(networkTaskConfig(true, false))
	account, err := db.CreateAccount(store.Account{DisplayName: "proxy-invalid", Enabled: true, CNCookieEnc: enc, DeviceJSON: "{}", TaskConfigJSON: string(taskConfig)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "proxy", ProxyID: proxy.ID, FailurePolicy: "fail_closed"}); err != nil {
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
	tasks := signin.TaskResultsFromSummaryJSON(finished.SummaryJSON)
	if len(tasks) != 1 || tasks[0].ReasonCode != "proxy_invalid" {
		t.Fatalf("expected proxy_invalid task, tasks=%+v summary=%s", tasks, finished.SummaryJSON)
	}
	if !strings.Contains(finished.SummaryJSON, `"network"`) || !strings.Contains(finished.SummaryJSON, `"status":"invalid"`) {
		t.Fatalf("network summary missing invalid state: %s", finished.SummaryJSON)
	}
	for _, forbidden := range []string{"network-test-secret", "disabled-proxy"} {
		if strings.Contains(finished.SummaryJSON, forbidden) || strings.Contains(finished.ErrorMessageSafe, forbidden) {
			t.Fatalf("persisted run leaked %q summary=%s message=%s", forbidden, finished.SummaryJSON, finished.ErrorMessageSafe)
		}
	}
}

func TestDisabledAccountRunFailsBeforeAnyNetworkRequest(t *testing.T) {
	db := networkTestDB(t)
	box := networkTestBox(t)
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			t.Errorf("unexpected network request for disabled account: %s", req.URL.String())
			return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{}}`), nil
		})}, RandSleep: false}
	}

	cookie := "ltuid=1; cookie_token=disabled-zero-flow-secret;"
	enc, err := box.EncryptSecret(cookie)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(networkTaskConfig(true, true))
	account, err := db.CreateAccount(store.Account{DisplayName: "disabled-zero-flow", Enabled: false, CNCookieEnc: enc, DeviceJSON: "{}", TaskConfigJSON: string(taskConfig)})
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
	if finished.Status != "failed" || finished.ErrorType != "failure" {
		t.Fatalf("disabled account zero-flow terminal mismatch: %#v", finished)
	}
	if strings.Contains(finished.SummaryJSON, "disabled-zero-flow-secret") || strings.Contains(finished.ErrorMessageSafe, "disabled-zero-flow-secret") {
		t.Fatalf("disabled zero-flow run leaked cookie material: %#v", finished)
	}
}
