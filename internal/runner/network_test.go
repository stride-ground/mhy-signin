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
	encoded, err := json.Marshal(plan.summary())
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
