package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/recovery"
	"github.com/stride-ground/mhy-signin/internal/store"
)

// recoveryFixture 构造一个已签发 bootstrap token 的恢复与账号。
func recoveryFixture(t *testing.T, db *store.DB) (store.CaptchaRecovery, string) {
	t.Helper()
	account := createCredentialAccount(t, db, "恢复测试账号")
	token := recovery.NewToken()
	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID:           account.ID,
		Kind:                "bbs",
		State:               recovery.StateIssued,
		ExecState:           recovery.ExecIdle,
		BootstrapTokenHash:  recovery.HashToken(token),
		BootstrapExpiresAt:  store.FormatTime(time.Now().UTC().Add(24 * time.Hour)),
		NotificationEventID: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec, token
}

func recoveryGet(t *testing.T, base, path, cookie string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("GET", base+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func recoveryPostRaw(t *testing.T, base, path, cookie, csrf string, body any) (int, map[string]any, http.Header) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

func exchangeOnce(t *testing.T, base string, id int64, key string) (int, map[string]any, string) {
	t.Helper()
	status, out, header := recoveryPostRaw(t, base, fmt.Sprintf("/recover/api/%d/exchange", id), "", "", map[string]any{"key": key})
	cookie := ""
	for _, c := range header.Values("Set-Cookie") {
		if strings.HasPrefix(c, recoveryCookieName+"=") {
			cookie = strings.SplitN(c, ";", 2)[0]
		}
	}
	return status, out, cookie
}

func TestRecoveryExchangeLifecycle(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)

	// 1. 错误密钥 → 403，不落会话。
	status, _, cookie := exchangeOnce(t, ts.URL, rec.ID, "wrong-key")
	if status != 403 {
		t.Fatalf("wrong key status=%d", status)
	}
	if cookie != "" {
		t.Fatal("wrong key must not set cookie")
	}

	// 2. 正确密钥 → 200 + session cookie + csrf。
	status, out, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	if status != 200 {
		t.Fatalf("exchange status=%d out=%#v", status, out)
	}
	if cookie == "" {
		t.Fatal("session cookie missing")
	}
	csrf, _ := out["csrf_token"].(string)
	if csrf == "" {
		t.Fatal("csrf token missing")
	}
	if out["state"] != recovery.StateActive {
		t.Fatalf("state=%v", out["state"])
	}

	// 3. 密钥已消费：无会话重放 → 403。
	status, _, _ = exchangeOnce(t, ts.URL, rec.ID, token)
	if status != 403 {
		t.Fatalf("consumed key status=%d", status)
	}

	// 4. 有会话重放（误刷新重复点击邮件链接）→ 幂等 200。
	status, out, _ = exchangeOnce(t, ts.URL, rec.ID, token)
	_ = out
	// 注意：不带 cookie 的重放已测；带 cookie 的重放应为 200。
	status2, out2, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/exchange", rec.ID), cookie, "", map[string]any{"key": token})
	if status2 != 200 || out2["authenticated"] != true {
		t.Fatalf("session replay status=%d out=%#v", status2, out2)
	}

	// 5. 服务端不落明文 token：数据库只有哈希。
	after, _ := db.GetCaptchaRecovery(rec.ID)
	if after.BootstrapTokenHash == recovery.HashToken(token) && after.State == recovery.StateActive {
		// hash 留存但已兑换，不可再用
		if after.BootstrapExchangedAt == "" {
			t.Fatal("exchanged_at must be stamped")
		}
	} else {
		t.Fatalf("unexpected post-exchange state: %#v", after)
	}
	if after.SessionTokenHash == "" || strings.Contains(after.SessionTokenHash, cookie) {
		t.Fatal("session must be stored as hash only")
	}
}

func TestRecoveryExchangeAttemptBudget(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)

	for i := 0; i < recovery.MaxBootstrapAttempts; i++ {
		status, _, _ := exchangeOnce(t, ts.URL, rec.ID, fmt.Sprintf("wrong-%d", i))
		if status != 403 {
			t.Fatalf("attempt %d status=%d", i, status)
		}
	}
	// 尝试预算用尽后密钥作废：哈希应被清空，正确密钥绝不可能成功
	// （403 密钥作废或 429 限流均可接受，两者都是纵深防御的一部分）。
	after, err := db.GetCaptchaRecovery(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.BootstrapTokenHash != "" {
		t.Fatal("exhausted bootstrap hash must be cleared")
	}
	status, _, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	if status == 200 || cookie != "" {
		t.Fatalf("exhausted key must never succeed: status=%d", status)
	}
}

func TestRecoveryStatusEndpoint(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)

	// 未认证：authenticated=false，不泄露状态细节。
	status, out := recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), "")
	if status != 200 || out["authenticated"] != false {
		t.Fatalf("unauthenticated status=%d out=%#v", status, out)
	}
	if _, leaked := out["account"]; leaked {
		t.Fatal("unauthenticated response must not leak account info")
	}

	// 兑换后带会话：返回账号脱敏信息。
	_, out, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	_ = out
	status, out = recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), cookie)
	if status != 200 || out["authenticated"] != true {
		t.Fatalf("authenticated status=%d", status)
	}
	account, _ := out["account"].(map[string]any)
	if account["display_name"] != "恢复测试账号" {
		t.Fatalf("account=%#v", account)
	}
	// need_csrf 按需签发。
	status, out = recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status?need_csrf=1", rec.ID), cookie)
	if out["csrf_token"] == "" || out["csrf_token"] == nil {
		t.Fatal("need_csrf should issue fresh token")
	}
}

func TestRecoveryStartRequiresCSRF(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)
	_, out, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	csrf, _ := out["csrf_token"].(string)

	// 无 CSRF → 403。
	status, _, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/start", rec.ID), cookie, "", nil)
	if status != 403 {
		t.Fatalf("no csrf status=%d", status)
	}
	// 错误 CSRF → 403。
	status, _, _ = recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/start", rec.ID), cookie, "wrong", nil)
	if status != 403 {
		t.Fatalf("wrong csrf status=%d", status)
	}
	// 正确 CSRF → 200（阶段一被排队）。
	status, out2, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/start", rec.ID), cookie, csrf, nil)
	if status != 200 {
		t.Fatalf("start status=%d out=%#v", status, out2)
	}
}

func TestRecoverySubmitValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)
	_, out, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	csrf, _ := out["csrf_token"].(string)

	// 非 awaiting_user 状态提交 → 409。
	status, _, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/submit", rec.ID), cookie, csrf, map[string]any{
		"version": "v3", "geetest_challenge": "c", "geetest_validate": "v", "geetest_seccode": "s",
	})
	if status != 409 {
		t.Fatalf("submit without challenge status=%d", status)
	}

	// 手工置为 awaiting_user 并附挑战材料。
	rec2, _ := db.GetCaptchaRecovery(rec.ID)
	rec2.ExecState = recovery.ExecAwaitingUser
	rec2.ChallengeVersion = "v3"
	rec2.ChallengePayload = recovery.ChallengePayload{Version: "v3", GT: "gt", Challenge: "ch", NewCaptcha: true}.MarshalText()
	if err := db.UpdateCaptchaRecovery(rec2); err != nil {
		t.Fatal(err)
	}

	// 不完整结果 → 422。
	status, _, _ = recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/submit", rec.ID), cookie, csrf, map[string]any{
		"version": "v3", "geetest_challenge": "ch",
	})
	if status != 422 {
		t.Fatalf("incomplete submit status=%d", status)
	}

	// 完整 v3 结果 → 200，resolution 落库，但数据库不得有明文哈希外的泄露通道。
	status, out3, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/submit", rec.ID), cookie, csrf, map[string]any{
		"version":           "v3",
		"geetest_challenge": "ch",
		"geetest_validate":  "validate-user-secret",
		"geetest_seccode":   "validate-user-secret|jordan",
	})
	if status != 200 {
		t.Fatalf("submit status=%d out=%#v", status, out3)
	}
	rec3, _ := db.GetCaptchaRecovery(rec.ID)
	if !strings.Contains(rec3.ResolutionPayload, "validate-user-secret") {
		t.Fatal("resolution must persist for phase2 execution")
	}
	// status 响应不得回显 resolution 材料。
	_, stateOut := recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), cookie)
	if strings.Contains(fmt.Sprintf("%v", stateOut), "validate-user-secret") {
		t.Fatal("resolution material must never be echoed back")
	}
}

func TestRecoveryTerminalStatesKeepSessionReadable(t *testing.T) {
	// 回归：恢复进入终态后，用户必须仍能通过会话轮询看到最终结果
	// （生产事故：success 后 SessionValid 失效，页面误显示“链接已失效”）。
	for _, terminal := range []string{recovery.StateSuccess, recovery.StateFailed, recovery.StateSuperseded} {
		t.Run(terminal, func(t *testing.T) {
			ts, db := testServer(t)
			defer ts.Close()
			defer db.Close()
			rec, token := recoveryFixture(t, db)
			_, out, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
			csrf, _ := out["csrf_token"].(string)

			// 手工驱动到终态（模拟 runner 写回结果）。
			rec2, _ := db.GetCaptchaRecovery(rec.ID)
			rec2.State = terminal
			rec2.ExecState = recovery.ExecIdle
			rec2.ResultDetailSafe = "测试终态明细"
			if terminal == recovery.StateSuccess {
				rec2.ResultStatus = recovery.ResultWriteConfirmed
			}
			if err := db.UpdateCaptchaRecovery(rec2); err != nil {
				t.Fatal(err)
			}

			// 会话读 status：必须认证成功且暴露终态与结果。
			status, stateOut := recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), cookie)
			if status != 200 || stateOut["authenticated"] != true {
				t.Fatalf("terminal %s status=%d out=%#v", terminal, status, stateOut)
			}
			if stateOut["state"] != terminal {
				t.Fatalf("state=%v want %s", stateOut["state"], terminal)
			}
			if terminal == recovery.StateSuccess && stateOut["result_status"] != recovery.ResultWriteConfirmed {
				t.Fatalf("result_status=%v", stateOut["result_status"])
			}

			// 终态写操作仍必须拒绝：start/submit 均 409。
			status, _, _ = recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/start", rec.ID), cookie, csrf, nil)
			if status != 409 {
				t.Fatalf("terminal start status=%d", status)
			}
			status, _, _ = recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/submit", rec.ID), cookie, csrf, map[string]any{
				"version": "v3", "geetest_challenge": "c", "geetest_validate": "v", "geetest_seccode": "s",
			})
			if status != 409 {
				t.Fatalf("terminal submit status=%d", status)
			}

			// 无会话者仍不得看到任何状态细节。
			_, anonOut := recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), "")
			if anonOut["authenticated"] != false {
				t.Fatal("anonymous must not read terminal state")
			}
			if _, leaked := anonOut["state"]; leaked {
				t.Fatal("anonymous response must not leak state")
			}
		})
	}
}

func TestRecoveryResendFlow(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)
	// resend 需要账号邮箱与 public_base_url。
	var account store.Account
	account, err := db.GetAccount(rec.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	account.NotifyEmailEnabled = true
	account.NotifyEmail = "user@example.com"
	if _, err := db.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateNotificationSettings(store.NotificationSettings{PublicBaseURL: "https://signin.example.com"}); err != nil {
		t.Fatal(err)
	}

	// 兑换进入 active，模拟挑战进行中等中间态，并设置阶段关联。
	_, _, cookie := exchangeOnce(t, ts.URL, rec.ID, token)
	rec2, _ := db.GetCaptchaRecovery(rec.ID)
	rec2.Phase1RunID = 99
	rec2.Phase2RunID = 100
	rec2.ChallengePayload = recovery.ChallengePayload{Version: "v3", GT: "gt", Challenge: "ch"}.MarshalText()
	rec2.ExecState = recovery.ExecAwaitingUser
	if err := db.UpdateCaptchaRecovery(rec2); err != nil {
		t.Fatal(err)
	}

	// 无会话也可触发 resend（邮件只发往注册邮箱）。
	status, out, _ := recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/resend", rec.ID), "", "", nil)
	if status != 200 || out["ok"] != true {
		t.Fatalf("resend status=%d out=%#v", status, out)
	}
	after, _ := db.GetCaptchaRecovery(rec.ID)
	if after.State != recovery.StateIssued {
		t.Fatalf("state=%q after resend", after.State)
	}
	if after.Phase1RunID != 0 || after.Phase2RunID != 0 {
		t.Fatal("resend must clear phase run associations for stale-run guard")
	}
	if after.SessionTokenHash != "" || after.ChallengePayload != "" || after.BootstrapTokenHash != "" {
		t.Fatal("resend must invalidate session/challenge/bootstrap material")
	}
	if after.ResendCount != 1 {
		t.Fatalf("resend_count=%d", after.ResendCount)
	}
	// 产生了新的通知事件，含占位符待发送时替换。
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM notification_events WHERE event_type='captcha_recovery'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("resend event count=%d err=%v", n, err)
	}
	var body string
	if err := db.QueryRow("SELECT body FROM notification_events WHERE event_type='captcha_recovery'").Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, recovery.LinkPlaceholder) {
		t.Fatal("resend body must contain placeholder for send-time substitution")
	}
	// 旧 session cookie 已失效。
	status, out2 := recoveryGet(t, ts.URL, fmt.Sprintf("/recover/api/%d/status", rec.ID), cookie)
	if status != 200 || out2["authenticated"] != false {
		t.Fatal("old session must be invalidated after resend")
	}
	// 重发限流：10 分钟内第二次 → 429。
	status, _, _ = recoveryPostRaw(t, ts.URL, fmt.Sprintf("/recover/api/%d/resend", rec.ID), "", "", nil)
	if status != 429 {
		t.Fatalf("resend rate limit status=%d", status)
	}
}

func TestRecoveryResendInvisibleForMissing(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	// 不存在的恢复：统一 200 应答，不泄露存在性。
	status, out, _ := recoveryPostRaw(t, ts.URL, "/recover/api/99999/resend", "", "", nil)
	if status != 200 || out["ok"] != true {
		t.Fatalf("missing resend status=%d out=%#v", status, out)
	}
}

func TestRecoverPageServesWithCSP(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	resp, err := http.Get(ts.URL + "/recover/123")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("page status=%d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"geetest.com", "geevisit.com", "style-src 'self' 'unsafe-inline' https://*.geetest.com https://*.geevisit.com"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP missing %q: %s", want, csp)
		}
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatal("X-Frame-Options missing")
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("recovery page must not be cached")
	}
	// GET 页面无副作用：不存在的恢复也只是渲染页面。
	if resp.Request.URL.Path != "/recover/123" {
		t.Fatal("no redirect expected")
	}
}

func TestRecoverStaticGeetestIntegrationRegression(t *testing.T) {
	js, err := os.ReadFile("../../static/recover.js")
	if err != nil {
		t.Fatal(err)
	}
	text := string(js)
	for _, want := range []string{
		"https://static.geetest.com/static/js/gt.0.5.0.js",
		"product: 'popup'",
		"https: true",
		"geetestLoading = false",
		"abortLoad",
		// 加载反馈：组件加载期间必须渲染占位提示，挂载成功通过 widgetAppended 标记。
		"renderCaptchaLoading",
		"captcha-loading",
		"widgetAppended = true",
		"验证码组件加载中",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("recover.js missing %q", want)
		}
	}
	if strings.Contains(text, "product: 'bind'") || strings.Contains(text, "/static/js/gt.js'") {
		t.Fatal("recover.js must not use invisible bind mode or the removed unversioned gt.js endpoint")
	}
	page, err := os.ReadFile("../../static/recover.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "/static/recover.js?v=recover-3") {
		t.Fatal("recover.html must bump the recover.js cache-buster")
	}
	if !strings.Contains(string(page), ".captcha-loading") {
		t.Fatal("recover.html must style the captcha loading placeholder")
	}
}

func TestRecoveryExchangeExpiredBootstrap(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	rec, token := recoveryFixture(t, db)
	// 手工过期。
	rec.BootstrapExpiresAt = store.FormatTime(time.Now().UTC().Add(-time.Hour))
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}
	status, _, _ := exchangeOnce(t, ts.URL, rec.ID, token)
	if status != 403 {
		t.Fatalf("expired exchange status=%d", status)
	}
	// 惰性过期评估生效。
	after, _ := db.GetCaptchaRecovery(rec.ID)
	if after.State != recovery.StateExpired {
		t.Fatalf("state=%q", after.State)
	}
}
