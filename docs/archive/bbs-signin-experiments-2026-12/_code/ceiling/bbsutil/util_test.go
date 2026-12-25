package bbsutil

import "testing"

// uuid 向量由 Python uuid 模块生成（与 MiyoQian 同源语义）：
// python3 -c "import uuid; print(uuid.uuid5(uuid.NAMESPACE_URL, 'android_id:test-device-123').hex[:16])"
func TestUUID5MatchesPython(t *testing.T) {
	if got := UUID5Hex(UUIDNamespaceURL, "android_id:test-device-123")[:16]; got != "1786fb5a30b25e87" {
		t.Fatalf("seed hex=%s", got)
	}
	if got := UUID5(UUIDNamespaceURL, "oaid:test-device-123"); got != "fdb5fd1d-56c7-5122-8629-13f539e6de0c" {
		t.Fatalf("oaid uuid=%s", got)
	}
	if got := UUID5Hex(UUIDNamespaceURL, "android_id:")[:16]; got != "b9772f56810a5e20" {
		t.Fatalf("empty seed hex=%s", got)
	}
}

func TestSeedDeviceIDAndOAID(t *testing.T) {
	if got := SeedDeviceID("test-device-123"); got != "1786fb5a30b25e87" {
		t.Fatalf("seed=%s", got)
	}
	if got := DeviceOAID("test-device-123"); got != "fdb5fd1d-56c7-5122-8629-13f539e6de0c" {
		t.Fatalf("oaid=%s", got)
	}
}

func TestUUID4Format(t *testing.T) {
	id := UUID4()
	if len(id) != 36 || id[14] != '4' {
		t.Fatalf("uuid4 format=%s", id)
	}
	if UUID4() == id {
		t.Fatal("uuid4 collision on consecutive calls")
	}
}

func TestSDKFor(t *testing.T) {
	cases := map[string]int{"14": 34, "13": 33, "12": 31, "10": 29, "": 0, "x": 0}
	for in, want := range cases {
		if got := SDKFor(in); got != want {
			t.Fatalf("sdkFor(%q)=%d want %d", in, got, want)
		}
	}
}

func TestPresetLibraryLoadAndSourceFilter(t *testing.T) {
	all := DevicePresets("")
	if len(all) != 8 {
		t.Fatalf("global pool size=%d", len(all))
	}
	myq := DevicePresets("miyoqian")
	if len(myq) != 8 {
		t.Fatalf("miyoqian pool size=%d", len(myq))
	}
	for _, p := range myq {
		if p.Source != "miyoqian" {
			t.Fatalf("unexpected source %q", p.Source)
		}
		if p.Brand == "" || p.Model == "" || p.OSVersion == "" || p.Board == "" {
			t.Fatalf("incomplete preset %#v", p)
		}
	}
	if got := DevicePresets("nonexistent"); len(got) != 0 {
		t.Fatalf("unknown source should be empty, got %d", len(got))
	}
}

func TestPresetForAccountStable(t *testing.T) {
	presets := DevicePresets("miyoqian")
	a1, ok1 := PresetForAccount(presets, 5)
	a2, ok2 := PresetForAccount(presets, 5)
	if !ok1 || !ok2 || a1.Model != a2.Model {
		t.Fatal("same account must map to same preset")
	}
	if a1.Model != presets[5%len(presets)].Model {
		t.Fatalf("account 5 expect %s got %s", presets[5%len(presets)].Model, a1.Model)
	}
	if _, ok := PresetForAccount(nil, 1); ok {
		t.Fatal("empty pool must not be ok")
	}
}

func TestValidateFPResponse(t *testing.T) {
	good := map[string]any{"retcode": float64(0), "data": map[string]any{"code": "200", "device_fp": "abcdef0123456"}}
	fp, ok := ValidateFPResponse(good)
	if !ok || fp != "abcdef0123456" {
		t.Fatalf("valid fp rejected: %q %v", fp, ok)
	}
	// 种子回显冒充：服务器原样返回请求里的随机种子时也满足 13hex——
	// 真正的防御是 retcode/code 校验；此处验证形态校验本身不拦合法值、拦非法形态。
	bad := []map[string]any{
		{"retcode": float64(-1), "data": map[string]any{"code": "200", "device_fp": "abcdef0123456"}},
		{"retcode": float64(0), "data": map[string]any{"code": "500", "device_fp": "abcdef0123456"}},
		{"retcode": float64(0), "data": map[string]any{"code": "200", "device_fp": "too-short"}},
		{"retcode": float64(0), "data": map[string]any{"code": "200", "device_fp": "ABCDEF0123456"}},
		{"retcode": float64(0), "data": map[string]any{"code": "200"}},
		{"retcode": float64(0), "data": map[string]any{}},
	}
	for i, b := range bad {
		if _, ok := ValidateFPResponse(b); ok {
			t.Fatalf("bad case %d accepted", i)
		}
	}
}

func TestChallengeDetection(t *testing.T) {
	if !ChallengeJSON(map[string]any{"retcode": float64(1034)}) {
		t.Fatal("1034 must be challenge")
	}
	if ChallengeJSON(map[string]any{"retcode": float64(0), "data": map[string]any{}}) {
		t.Fatal("clean success must not be challenge")
	}
	if !ChallengeJSON(map[string]any{"retcode": float64(0), "data": map[string]any{"gt": "x"}}) {
		t.Fatal("gt presence must be challenge")
	}
}

func TestAddReasonDedup(t *testing.T) {
	if got := AddReason("a", ""); got != "a" {
		t.Fatalf("got %q", got)
	}
	if got := AddReason("a", "a"); got != "a" {
		t.Fatalf("dup got %q", got)
	}
	if got := AddReason("b", "a"); got != "a；b" {
		t.Fatalf("append got %q", got)
	}
}
