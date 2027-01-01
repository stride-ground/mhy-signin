package egress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestNormalizeGroupLabel(t *testing.T) {
	got, err := NormalizeGroupLabel("  上海　电信\t宽带  ")
	if err == nil {
		t.Fatalf("control character unexpectedly accepted: %q", got)
	}
	got, err = NormalizeGroupLabel("  上海　电信   宽带  ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "上海 电信 宽带" {
		t.Fatalf("unicode whitespace folding=%q", got)
	}
	if _, err := NormalizeGroupLabel(strings.Repeat("界", 81)); err == nil {
		t.Fatal("rune length limit not enforced")
	}
	if got, err := NormalizeGroupLabel(strings.Repeat("界", 80)); err != nil || len([]rune(got)) != 80 {
		t.Fatalf("80 runes should pass len=%d err=%v", len([]rune(got)), err)
	}
}

func TestEndpointFingerprintNormalization(t *testing.T) {
	a := EndpointFingerprint("socks5h", "EXAMPLE.COM.", 1080, "User")
	b := EndpointFingerprint("socks5", "example.com", 1080, "user")
	if a != b {
		t.Fatalf("socks5h/host/username normalization mismatch: %q vs %q", a, b)
	}
	if got := NormalizeHostForFingerprint("[2001:0db8:0:0:0:0:0:1]"); got != "2001:db8::1" {
		t.Fatalf("ipv6 normalization=%q", got)
	}
	if got := NormalizeHostForFingerprint("::ffff:192.0.2.1"); got != "192.0.2.1" {
		t.Fatalf("ipv4-mapped normalization=%q", got)
	}
	if EndpointFingerprint("http", "example.com", 8080, "") == EndpointFingerprint("https", "example.com", 8080, "") {
		t.Fatal("http/https must remain distinct fingerprints")
	}
}

func TestOpaqueGroupKeyStableAndSalted(t *testing.T) {
	key1 := OpaqueGroupKey("label", "上海 电信", "salt-a")
	key2 := OpaqueGroupKey("label", "上海 电信", "salt-a")
	if key1 != key2 || !strings.HasPrefix(key1, "label:") || len(key1) != len("label:")+16 {
		t.Fatalf("unstable or malformed key %q %q", key1, key2)
	}
	if key1 == OpaqueGroupKey("label", "上海 电信", "salt-b") {
		t.Fatal("different salts produced same key")
	}
	if key1 == OpaqueGroupKey("endpoint", "上海 电信", "salt-a") {
		t.Fatal("type prefixes are not separated")
	}
	unsalted := sha256.Sum256([]byte("上海 电信"))
	if key1 == "label:"+hex.EncodeToString(unsalted[:])[:16] {
		t.Fatal("group key regressed to unsalted sha256 digest")
	}
}

func testTaskConfig(t *testing.T, bbs, game bool) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"mihoyobbs": map[string]any{"enable": bbs}, "games": map[string]any{"cn": map[string]any{"enable": game}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func createSnapshotAccount(t *testing.T, db *store.DB, name string, bbs, game bool) store.Account {
	t.Helper()
	account, err := db.CreateAccount(store.Account{DisplayName: name, Enabled: true, TaskConfigJSON: testTaskConfig(t, bbs, game)})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestComputeSnapshotGroupingAndCapacity(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	systemAccount := createSnapshotAccount(t, db, "system 账号", true, true)
	directAccount := createSnapshotAccount(t, db, "direct 账号", false, true)
	noneAccount := createSnapshotAccount(t, db, "none 账号", false, false)
	proxyAccountA := createSnapshotAccount(t, db, "proxy A", true, false)
	proxyAccountB := createSnapshotAccount(t, db, "proxy B", false, true)

	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: directAccount.ID, Kind: netproxy.KindGameCN, Mode: netproxy.ModeDirect}); err != nil {
		t.Fatal(err)
	}
	proxyA, err := db.CreateProxy(store.Proxy{Name: "A1", Scheme: "http", Host: "a.example.com", Port: 8080, EgressGroupLabel: "同一出口", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxyB, err := db.CreateProxy(store.Proxy{Name: "A2", Scheme: "socks5h", Host: "b.example.com", Port: 1080, EgressGroupLabel: "同一出口", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: proxyAccountA.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyA.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: proxyAccountB.ID, Kind: netproxy.KindGameCN, Mode: netproxy.ModeProxy, ProxyID: proxyB.ID}); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ComputeSnapshot(db)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot[systemAccount.ID].Scope != netproxy.KindBBS || snapshot[systemAccount.ID].GroupKey != GroupTypeSystem {
		t.Fatalf("system/bbs priority membership=%#v", snapshot[systemAccount.ID])
	}
	if snapshot[directAccount.ID].Scope != netproxy.KindGameCN || snapshot[directAccount.ID].GroupKey != GroupTypeDirect {
		t.Fatalf("direct/game fallback membership=%#v", snapshot[directAccount.ID])
	}
	if snapshot[noneAccount.ID].Scope != ScopeNone || snapshot[noneAccount.ID].GroupKey != "" {
		t.Fatalf("scope none membership=%#v", snapshot[noneAccount.ID])
	}
	if snapshot[proxyAccountA.ID].GroupKey == "" || snapshot[proxyAccountA.ID].GroupKey != snapshot[proxyAccountB.ID].GroupKey {
		t.Fatalf("same label should merge endpoints: %#v %#v", snapshot[proxyAccountA.ID], snapshot[proxyAccountB.ID])
	}
	counts := GroupCounts(snapshot)
	if counts[GroupTypeSystem] != 1 || counts[GroupTypeDirect] != 1 || counts[snapshot[proxyAccountA.ID].GroupKey] != 2 {
		t.Fatalf("group counts=%#v", counts)
	}
	if _, counted := counts[""]; counted {
		t.Fatal("scope=none counted as an egress group")
	}
}

func TestComputeSnapshotEndpointFallbackAndUnilateralLabelSplit(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	accountA := createSnapshotAccount(t, db, "endpoint A", true, false)
	accountB := createSnapshotAccount(t, db, "endpoint B", true, false)
	accountC := createSnapshotAccount(t, db, "endpoint C", true, false)
	proxyA, err := db.CreateProxy(store.Proxy{Name: "PA", Scheme: "socks5h", Host: "EXAMPLE.COM.", Port: 1080, Username: "User", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxyB, err := db.CreateProxy(store.Proxy{Name: "PB", Scheme: "socks5", Host: "example.com", Port: 1080, Username: "user", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxyC, err := db.CreateProxy(store.Proxy{Name: "PC", Scheme: "socks5", Host: "example.com", Port: 1080, Username: "user", EgressGroupLabel: "显式标签", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	for accountID, proxyID := range map[int64]int64{accountA.ID: proxyA.ID, accountB.ID: proxyB.ID, accountC.ID: proxyC.ID} {
		if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: accountID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyID}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := ComputeSnapshot(db)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot[accountA.ID].GroupKey != snapshot[accountB.ID].GroupKey {
		t.Fatalf("same normalized endpoint should merge: %#v %#v", snapshot[accountA.ID], snapshot[accountB.ID])
	}
	if snapshot[accountC.ID].GroupKey == snapshot[accountA.ID].GroupKey {
		t.Fatal("unilateral label must deterministically split from unlabeled endpoint group")
	}
}

func TestEndpointGroupingIgnoresProxyNamePasswordAndFailurePolicy(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	accountA := createSnapshotAccount(t, db, "policy A", true, false)
	accountB := createSnapshotAccount(t, db, "policy B", true, false)
	proxyA, err := db.CreateProxy(store.Proxy{Name: "名称甲", Scheme: "http", Host: "same.example.com", Port: 8080, Username: "user", PasswordEnc: "encrypted-password-a", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	proxyB, err := db.CreateProxy(store.Proxy{Name: "名称乙", Scheme: "http", Host: "same.example.com", Port: 8080, Username: "user", PasswordEnc: "encrypted-password-b", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: accountA.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyA.ID, FailurePolicy: netproxy.PolicyFailClosed}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(store.AccountProxyAssignment{AccountID: accountB.ID, Kind: netproxy.KindBBS, Mode: netproxy.ModeProxy, ProxyID: proxyB.ID, FailurePolicy: netproxy.PolicyFallbackDirect}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ComputeSnapshot(db)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot[accountA.ID].GroupKey == "" || snapshot[accountA.ID].GroupKey != snapshot[accountB.ID].GroupKey {
		t.Fatalf("same endpoint with different proxy metadata must share group: %#v %#v", snapshot[accountA.ID], snapshot[accountB.ID])
	}
}

func TestSingleSidedLabelWarnings(t *testing.T) {
	proxies := []store.Proxy{
		{Name: "labeled", Scheme: "socks5h", Host: "EXAMPLE.COM.", Port: 1080, Username: "User", EgressGroupLabel: "出口甲"},
		{Name: "unlabeled", Scheme: "socks5", Host: "example.com", Port: 1080, Username: "user"},
		{Name: "other", Scheme: "http", Host: "other.example.com", Port: 8080},
	}
	warnings := SingleSidedLabelWarnings(proxies)
	if len(warnings) != 1 {
		t.Fatalf("warnings=%#v", warnings)
	}
	joined := strings.Join(warnings[0].ProxyNames, ",")
	if !strings.Contains(joined, "labeled") || !strings.Contains(joined, "unlabeled") || strings.Contains(joined, "other") {
		t.Fatalf("warning proxy names mismatch: %q", joined)
	}
}
