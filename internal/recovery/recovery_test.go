package recovery

import (
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestTokenHashDeterministicAndUnique(t *testing.T) {
	a, b := NewToken(), NewToken()
	if a == b {
		t.Fatal("tokens must be unique")
	}
	if len(a) < 40 {
		t.Fatalf("token too short: %d chars", len(a))
	}
	if HashToken(a) != HashToken(a) {
		t.Fatal("hash must be deterministic")
	}
	if HashToken(a) == HashToken(b) {
		t.Fatal("distinct tokens must hash distinctly")
	}
	if strings.Contains(a, "+") || strings.Contains(a, "/") || strings.Contains(a, "=") {
		t.Fatalf("token must be URL-safe: %q", a)
	}
}

func future(hours float64) string {
	return store.FormatTime(time.Now().UTC().Add(time.Duration(hours * float64(time.Hour))))
}

func past(hours float64) string {
	return store.FormatTime(time.Now().UTC().Add(-time.Duration(hours * float64(time.Hour))))
}

func TestExchangeableLifecycle(t *testing.T) {
	now := time.Now().UTC()
	r := &store.CaptchaRecovery{
		State:              StateIssued,
		BootstrapTokenHash: HashToken("x"),
		BootstrapExpiresAt: future(24),
	}
	if !Exchangeable(r, now) {
		t.Fatal("fresh issued recovery should be exchangeable")
	}
	r.BootstrapExchangedAt = store.FormatTime(now)
	if Exchangeable(r, now) {
		t.Fatal("exchanged recovery must not be exchangeable again")
	}
	r.BootstrapExchangedAt = ""
	r.BootstrapExpiresAt = past(1)
	if Exchangeable(r, now) {
		t.Fatal("expired bootstrap must not be exchangeable")
	}
	r.BootstrapExpiresAt = future(24)
	r.State = StateActive
	if Exchangeable(r, now) {
		t.Fatal("active recovery must not be exchangeable")
	}
}

func TestSessionValidRequiresActiveAndToken(t *testing.T) {
	now := time.Now().UTC()
	token := NewToken()
	r := &store.CaptchaRecovery{
		State:            StateActive,
		SessionTokenHash: HashToken(token),
		SessionExpiresAt: future(2),
	}
	if !SessionValid(r, token, now) {
		t.Fatal("valid session should pass")
	}
	if SessionValid(r, NewToken(), now) {
		t.Fatal("wrong token must fail")
	}
	if SessionValid(r, "", now) {
		t.Fatal("empty token must fail")
	}
	r.SessionExpiresAt = past(1)
	if SessionValid(r, token, now) {
		t.Fatal("expired session must fail")
	}
	r.SessionExpiresAt = future(2)
	r.State = StateIssued
	if SessionValid(r, token, now) {
		t.Fatal("issued (pre-exchange) recovery has no valid session")
	}
	r.State = StateExpired
	if SessionValid(r, token, now) {
		t.Fatal("expired recovery has no valid session")
	}
}

func TestSessionValidTerminalStatesReadable(t *testing.T) {
	now := time.Now().UTC()
	token := NewToken()
	// CR-0003 会话能力包含“查看最终结果”：终态（success/failed/superseded）
	// 下会话必须仍可读，否则用户在轮询中永远看不到恢复结果。
	for _, state := range []string{StateSuccess, StateFailed, StateSuperseded} {
		r := &store.CaptchaRecovery{
			State:            state,
			SessionTokenHash: HashToken(token),
			SessionExpiresAt: future(2),
		}
		if !SessionValid(r, token, now) {
			t.Fatalf("terminal state %q must keep session readable", state)
		}
		if SessionValid(r, NewToken(), now) {
			t.Fatalf("terminal state %q must still reject wrong token", state)
		}
	}
	// 终态下会话时间耗尽后同样不可读。
	r := &store.CaptchaRecovery{
		State:            StateSuccess,
		SessionTokenHash: HashToken(token),
		SessionExpiresAt: past(1),
	}
	if SessionValid(r, token, now) {
		t.Fatal("terminal state with expired session time must not be readable")
	}
}

func TestEvaluateExpiryBeforeExchange(t *testing.T) {
	now := time.Now().UTC()
	r := &store.CaptchaRecovery{
		State:              StateIssued,
		BootstrapExpiresAt: past(1),
		CreatedAt:          past(50),
	}
	if !EvaluateExpiry(r, now) {
		t.Fatal("should expire")
	}
	if r.State != StateExpired || r.ExecState != ExecIdle {
		t.Fatalf("unexpected state after expiry: %#v", r)
	}
	if EvaluateExpiry(r, now) {
		t.Fatal("terminal states must not transition again")
	}
}

func TestEvaluateExpiryFallbackWhenNeverSent(t *testing.T) {
	now := time.Now().UTC()
	r := &store.CaptchaRecovery{
		State:     StateIssued,
		CreatedAt: past(49), // 超过 48h 兜底
	}
	if !EvaluateExpiry(r, now) {
		t.Fatal("unsent recovery older than fallback should expire")
	}
	fresh := &store.CaptchaRecovery{
		State:     StateIssued,
		CreatedAt: past(1),
	}
	if EvaluateExpiry(fresh, now) {
		t.Fatal("fresh unsent recovery must not expire")
	}
}

func TestEvaluateExpiryAfterExchangeUsesSessionTTL(t *testing.T) {
	now := time.Now().UTC()
	r := &store.CaptchaRecovery{
		State:                StateActive,
		BootstrapExchangedAt: past(1),
		SessionExpiresAt:     past(0.5),
		// bootstrap 过期时间已过，但已兑换，应按 session 判定
		BootstrapExpiresAt: past(20),
	}
	if !EvaluateExpiry(r, now) {
		t.Fatal("expired session should expire recovery")
	}
	r2 := &store.CaptchaRecovery{
		State:                StateActive,
		BootstrapExchangedAt: past(1),
		SessionExpiresAt:     future(1),
		BootstrapExpiresAt:   past(20),
	}
	if EvaluateExpiry(r2, now) {
		t.Fatal("valid session must not expire even if bootstrap window passed")
	}
}

func TestResolutionValidV3V4(t *testing.T) {
	v3 := ResolutionPayload{Version: "v3", GeetestChallenge: "c", GeetestValidate: "v", GeetestSeccode: "s"}
	if !v3.Valid() {
		t.Fatal("complete v3 should be valid")
	}
	v3.GeetestSeccode = ""
	if v3.Valid() {
		t.Fatal("incomplete v3 must be invalid")
	}
	v4 := ResolutionPayload{Version: "v4", LotNumber: "l", CaptchaOutput: "o", PassToken: "p", GenTime: "g"}
	if !v4.Valid() {
		t.Fatal("complete v4 should be valid")
	}
	v4.PassToken = ""
	if v4.Valid() {
		t.Fatal("incomplete v4 must be invalid")
	}
}

func TestRedactionValuesFiltersShort(t *testing.T) {
	p := ResolutionPayload{
		GeetestChallenge: "challenge-plaintext",
		GeetestValidate:  "validate-plaintext",
		GeetestSeccode:   "seccode-plaintext",
		LotNumber:        "x", // 太短不入脱敏
	}
	values := p.RedactionValues()
	if len(values) != 3 {
		t.Fatalf("redaction values=%v", values)
	}
	for _, v := range values {
		if v == "x" {
			t.Fatal("short values must be excluded")
		}
	}
}

func TestChallengeRoundTrip(t *testing.T) {
	p := ChallengePayload{Version: "v3", GT: "gt", Challenge: "ch", NewCaptcha: true}
	parsed, err := ParseChallenge(p.MarshalText())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.GT != "gt" || parsed.Challenge != "ch" || !parsed.NewCaptcha {
		t.Fatalf("round trip mismatch: %#v", parsed)
	}
	empty, err := ParseChallenge("")
	if err != nil || empty.GT != "" {
		t.Fatal("empty payload should parse to zero value")
	}
}
