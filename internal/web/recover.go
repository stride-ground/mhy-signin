package web

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/notifier"
	"github.com/stride-ground/mhy-signin/internal/recovery"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

// recover.go 实现 CR-0003 的恢复 Web 面：一次性 bootstrap 兑换、专用
// 恢复会话、挑战状态查询、验证提交与重发邮件。所有端点都在 /recover
// 前缀下，cookie 路径隔离，不进入正常 WebUI 会话体系。

const recoveryCookieName = "mhy_recovery"

func parseStoreTime(text string) (time.Time, bool) {
	if text == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02T15:04:05.999999+00:00", text)
	return t, err == nil
}

type recoveryRateLimiter struct {
	mu     sync.Mutex
	events map[string][]time.Time
}

func newRecoveryRateLimiter() *recoveryRateLimiter {
	return &recoveryRateLimiter{events: map[string][]time.Time{}}
}

// allow 实现滑动窗口限流：key 在 window 内最多 max 次。
func (l *recoveryRateLimiter) allow(key string, max int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-window)
	kept := []time.Time{}
	for _, t := range l.events[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		l.events[key] = kept
		return false
	}
	l.events[key] = append(kept, now)
	return true
}

func recoveryIDFromPath(path, prefix string) int64 {
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 {
		return 0
	}
	id, _ := strconv.ParseInt(parts[0], 10, 64)
	return id
}

func recoveryActionFromPath(path, prefix string) string {
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

func recoveryCSP() string {
	return "default-src 'self'; script-src 'self' https://static.geetest.com https://*.geetest.com https://*.geevisit.com; connect-src 'self' https://*.geetest.com https://*.geevisit.com; img-src 'self' data: blob: https://*.geetest.com https://*.geevisit.com; frame-src https://*.geetest.com https://*.geevisit.com; style-src 'self' 'unsafe-inline' https://*.geetest.com https://*.geevisit.com; font-src 'self' data: https://*.geetest.com https://*.geevisit.com; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}

func (s *Server) recoverPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	id := recoveryIDFromPath(r.URL.Path, "/recover/")
	if id == 0 || recoveryActionFromPath(r.URL.Path, "/recover/") != "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", recoveryCSP())
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.ServeFile(w, r, s.cfg.StaticDir+"/recover.html")
}

func (s *Server) recoverySessionToken(r *http.Request) string {
	c, err := r.Cookie(recoveryCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) loadRecovery(w http.ResponseWriter, id int64) (store.CaptchaRecovery, bool) {
	rec, err := s.db.GetCaptchaRecovery(id)
	if err != nil {
		writeError(w, 404, "链接无效")
		return rec, false
	}
	if recovery.EvaluateExpiry(&rec, time.Now().UTC()) {
		_ = s.db.UpdateCaptchaRecovery(rec)
	}
	return rec, true
}

// recoverySessionValid 校验恢复会话 cookie 与 CSRF（写操作时）。
func (s *Server) recoverySessionValid(rec store.CaptchaRecovery, r *http.Request) bool {
	return recovery.SessionValid(&rec, s.recoverySessionToken(r), time.Now().UTC())
}

func (s *Server) recoveryCSRFValid(rec store.CaptchaRecovery, r *http.Request) bool {
	header := r.Header.Get("X-CSRF-Token")
	if header == "" || rec.SessionCSRFHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(recovery.HashToken(header)), []byte(rec.SessionCSRFHash)) == 1
}

func (s *Server) recoverAPI(w http.ResponseWriter, r *http.Request) {
	id := recoveryIDFromPath(r.URL.Path, "/recover/api/")
	if id == 0 {
		writeError(w, 404, "链接无效")
		return
	}
	switch recoveryActionFromPath(r.URL.Path, "/recover/api/") {
	case "exchange":
		s.recoverExchange(w, r, id)
	case "status":
		s.recoverStatus(w, r, id)
	case "start":
		s.recoverStart(w, r, id)
	case "submit":
		s.recoverSubmit(w, r, id)
	case "resend":
		s.recoverResend(w, r, id)
	default:
		writeError(w, 404, "链接无效")
	}
}

type recoverExchangeIn struct {
	Key string `json:"key"`
}

func recoveryClientIPKey(r *http.Request, id int64, action string) string {
	return fmt.Sprintf("%s:%d:%s", action, id, auth.ClientIP(r))
}

func (s *Server) recoverExchange(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.recoveryLimiter.allow(recoveryClientIPKey(r, id, "exchange"), 10, time.Minute) {
		writeError(w, 429, "尝试过于频繁，请稍后再试")
		return
	}
	var in recoverExchangeIn
	if decodeJSON(r, &in) != nil || in.Key == "" {
		writeError(w, 422, "请求格式不正确")
		return
	}
	rec, ok := s.loadRecovery(w, id)
	if !ok {
		return
	}
	now := time.Now().UTC()
	// 已有有效会话时直接重放成功（幂等，支持误刷新后重复点击邮件链接）。
	if s.recoverySessionValid(rec, r) {
		s.writeRecoveryState(w, rec, "")
		return
	}
	fail := func() {
		rec.BootstrapAttempts++
		if rec.BootstrapAttempts >= recovery.MaxBootstrapAttempts {
			rec.BootstrapTokenHash = ""
		}
		_ = s.db.UpdateCaptchaRecovery(rec)
		_ = s.db.Audit("recovery", "captcha_recovery.exchange_failed", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
		writeError(w, 403, "链接已失效或已被使用")
	}
	if !recovery.Exchangeable(&rec, now) {
		fail()
		return
	}
	if subtle.ConstantTimeCompare([]byte(recovery.HashToken(in.Key)), []byte(rec.BootstrapTokenHash)) != 1 {
		fail()
		return
	}
	sessionToken := recovery.NewToken()
	csrf := recovery.NewToken()
	rec.State = recovery.StateActive
	rec.BootstrapExchangedAt = store.FormatTime(now)
	rec.SessionTokenHash = recovery.HashToken(sessionToken)
	rec.SessionCSRFHash = recovery.HashToken(csrf)
	rec.SessionExpiresAt = store.FormatTime(now.Add(recovery.SessionTTL))
	if err := s.db.UpdateCaptchaRecovery(rec); err != nil {
		writeError(w, 500, "服务内部错误")
		return
	}
	_ = s.db.Audit("recovery", "captcha_recovery.exchanged", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
	http.SetCookie(w, &http.Cookie{
		Name:     recoveryCookieName,
		Value:    sessionToken,
		Path:     "/recover",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(recovery.SessionTTL),
	})
	s.writeRecoveryState(w, rec, csrf)
}

func (s *Server) recoverStatus(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	rec, err := s.db.GetCaptchaRecovery(id)
	if err != nil {
		writeJSON(w, 200, map[string]any{"authenticated": false})
		return
	}
	if recovery.EvaluateExpiry(&rec, time.Now().UTC()) {
		_ = s.db.UpdateCaptchaRecovery(rec)
	}
	if !s.recoverySessionValid(rec, r) {
		writeJSON(w, 200, map[string]any{"authenticated": false})
		return
	}
	csrf := ""
	if r.URL.Query().Get("need_csrf") == "1" {
		csrf = recovery.NewToken()
		rec.SessionCSRFHash = recovery.HashToken(csrf)
		_ = s.db.UpdateCaptchaRecovery(rec)
	}
	s.writeRecoveryState(w, rec, csrf)
}

func (s *Server) writeRecoveryState(w http.ResponseWriter, rec store.CaptchaRecovery, csrf string) {
	account, err := s.db.GetAccount(rec.AccountID)
	displayName := ""
	maskedUID := ""
	if err == nil {
		displayName = account.DisplayName
		maskedUID = sec.MaskIdentifier(account.UID, 4)
	}
	out := map[string]any{
		"authenticated":      true,
		"state":              rec.State,
		"exec_state":         rec.ExecState,
		"account":            map[string]any{"display_name": displayName, "masked_uid": maskedUID},
		"detail":             rec.ResultDetailSafe,
		"result_status":      rec.ResultStatus,
		"refreshes_left":     recovery.MaxChallengeRefreshes - rec.ChallengeRefreshes,
		"resend_count":       rec.ResendCount,
		"session_expires_at": rec.SessionExpiresAt,
	}
	if csrf != "" {
		out["csrf_token"] = csrf
	}
	if rec.ExecState == recovery.ExecAwaitingUser && rec.ChallengePayload != "" {
		if payload, err := recovery.ParseChallenge(rec.ChallengePayload); err == nil {
			out["challenge"] = map[string]any{
				"version":     payload.Version,
				"gt":          payload.GT,
				"challenge":   payload.Challenge,
				"new_captcha": payload.NewCaptcha,
				"captcha_id":  payload.CaptchaID,
				"risk_type":   payload.RiskType,
			}
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) requireRecoverySession(w http.ResponseWriter, r *http.Request, id int64) (store.CaptchaRecovery, bool) {
	rec, ok := s.loadRecovery(w, id)
	if !ok {
		return rec, false
	}
	if !s.recoverySessionValid(rec, r) {
		writeError(w, 401, "会话已失效，请重新打开恢复链接")
		return rec, false
	}
	if !s.recoveryCSRFValid(rec, r) {
		writeError(w, 403, "CSRF token 无效")
		return rec, false
	}
	return rec, true
}

func (s *Server) recoverStart(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.recoveryLimiter.allow(recoveryClientIPKey(r, id, "start"), 6, time.Minute) {
		writeError(w, 429, "操作过于频繁，请稍后再试")
		return
	}
	rec, ok := s.requireRecoverySession(w, r, id)
	if !ok {
		return
	}
	if recovery.Terminal(rec.State) {
		writeError(w, 409, "恢复已结束")
		return
	}
	if rec.ExecState == recovery.ExecPhase1Running || rec.ExecState == recovery.ExecPhase2Running {
		writeError(w, 409, "正在执行中，请稍候")
		return
	}
	// 首次之后的每次阶段一都算一次挑战刷新，受预算约束。
	if rec.Phase1RunID != 0 {
		if rec.ChallengeRefreshes >= recovery.MaxChallengeRefreshes {
			detail := "验证码重试次数已用尽，请使用官方 App 手动完成一次社区签到验证。"
			rec.State = recovery.StateFailed
			rec.ResultDetailSafe = detail
			_ = s.db.UpdateCaptchaRecovery(rec)
			_ = s.db.Audit("recovery", "captcha_recovery.refresh_exhausted", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
			writeError(w, 409, detail)
			return
		}
		rec.ChallengeRefreshes++
		if err := s.db.UpdateCaptchaRecovery(rec); err != nil {
			writeError(w, 500, "服务内部错误")
			return
		}
	}
	if _, err := s.runner.StartRecovery(rec.ID, 1); err != nil {
		writeError(w, 500, "启动恢复执行失败，请稍后再试")
		return
	}
	_ = s.db.Audit("recovery", "captcha_recovery.phase1_started", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
	if updated, err := s.db.GetCaptchaRecovery(rec.ID); err == nil {
		s.writeRecoveryState(w, updated, "")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

type recoverSubmitIn struct {
	Version          string `json:"version"`
	GeetestChallenge string `json:"geetest_challenge"`
	GeetestValidate  string `json:"geetest_validate"`
	GeetestSeccode   string `json:"geetest_seccode"`
	LotNumber        string `json:"lot_number"`
	CaptchaOutput    string `json:"captcha_output"`
	PassToken        string `json:"pass_token"`
	GenTime          string `json:"gen_time"`
}

func (s *Server) recoverSubmit(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.recoveryLimiter.allow(recoveryClientIPKey(r, id, "submit"), 10, time.Minute) {
		writeError(w, 429, "操作过于频繁，请稍后再试")
		return
	}
	rec, ok := s.requireRecoverySession(w, r, id)
	if !ok {
		return
	}
	// 终态会话仍可读最终结果，但任何写操作都必须拒绝；
	// 防御性显式拦截（exec_state 检查本身也会拦住，这里给出准确语义）。
	if recovery.Terminal(rec.State) {
		writeError(w, 409, "恢复已结束")
		return
	}
	if rec.ExecState != recovery.ExecAwaitingUser || rec.ChallengePayload == "" {
		writeError(w, 409, "当前没有待提交的验证挑战")
		return
	}
	var in recoverSubmitIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	payload := recovery.ResolutionPayload{
		Version:          in.Version,
		GeetestChallenge: in.GeetestChallenge,
		GeetestValidate:  in.GeetestValidate,
		GeetestSeccode:   in.GeetestSeccode,
		LotNumber:        in.LotNumber,
		CaptchaOutput:    in.CaptchaOutput,
		PassToken:        in.PassToken,
		GenTime:          in.GenTime,
	}
	if payload.Version == "" {
		payload.Version = rec.ChallengeVersion
	}
	if !payload.Valid() {
		writeError(w, 422, "验证结果不完整，请重新完成验证")
		return
	}
	if len(in.GeetestValidate) > 4096 || len(in.GeetestSeccode) > 4096 || len(in.GeetestChallenge) > 4096 {
		writeError(w, 422, "验证结果格式不正确")
		return
	}
	rec.ResolutionPayload = payload.MarshalText()
	if err := s.db.UpdateCaptchaRecovery(rec); err != nil {
		writeError(w, 500, "服务内部错误")
		return
	}
	if _, err := s.runner.StartRecovery(rec.ID, 2); err != nil {
		writeError(w, 500, "提交失败，请稍后再试")
		return
	}
	_ = s.db.Audit("recovery", "captcha_recovery.phase2_started", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
	if updated, err := s.db.GetCaptchaRecovery(rec.ID); err == nil {
		s.writeRecoveryState(w, updated, "")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) recoverResend(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	// 重发不需要会话：邮件只发往账号注册邮箱，攻击者触发也得不到任何东西。
	// 但仍按恢复维度限流，避免被用来轰炸本人邮箱。
	if !s.recoveryLimiter.allow(fmt.Sprintf("resend:%d", id), 1, 10*time.Minute) {
		writeError(w, 429, "重发过于频繁，请十分钟后再试")
		return
	}
	rec, err := s.db.GetCaptchaRecovery(id)
	if err != nil {
		// 统一应答，不泄露恢复是否存在。
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	if rec.State == recovery.StateSuccess || rec.State == recovery.StateSuperseded || rec.ResendCount >= recovery.MaxResendCount {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	account, err := s.db.GetAccount(rec.AccountID)
	if err != nil || !account.NotifyEmailEnabled || account.NotifyEmail == "" {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	settings, err := s.db.GetNotificationSettings()
	if err != nil || settings.PublicBaseURL == "" {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	maskedUID := sec.MaskIdentifier(account.UID, 4)
	subject := notifier.SanitizeEmailHeader(fmt.Sprintf("签到提醒：%s 验证码恢复链接（重新发送）", account.DisplayName))
	body := fmt.Sprintf("你请求重新发送米游社社区签到验证码恢复链接。\n\n账号：%s（%s）\n\n验证码恢复链接（24 小时内有效，只能用于本次米游社社区签到验证码恢复，不能查看或修改你的账号信息）：\n%s\n点击链接按页面提示完成验证即可，无需输入密码。\n\n如果这不是你的操作，可以忽略本邮件；原有链接已失效。\n本邮件不包含 Cookie、SToken、Token 或完整请求头。",
		account.DisplayName, or(maskedUID, "未绑定 UID"), recovery.LinkPlaceholder)
	eventID, err := s.db.CreateNotificationEvent(store.NotificationEvent{
		AccountID: account.ID, EventType: "captcha_recovery", Recipient: account.NotifyEmail,
		Status: "pending", Subject: subject, Body: body, NotBefore: store.Now(),
	})
	if err != nil || eventID == 0 {
		writeError(w, 500, "重发失败，请稍后再试")
		return
	}
	// 重置为待兑换：作废旧会话与挑战材料，等待发送时生成新密钥。
	rec.State = recovery.StateIssued
	rec.ExecState = recovery.ExecIdle
	rec.BootstrapTokenHash = ""
	rec.BootstrapExpiresAt = ""
	rec.BootstrapExchangedAt = ""
	rec.BootstrapAttempts = 0
	rec.SessionTokenHash = ""
	rec.SessionCSRFHash = ""
	rec.SessionExpiresAt = ""
	rec.ChallengePayload = ""
	rec.ChallengeVersion = ""
	rec.ChallengeCreatedAt = ""
	rec.ResolutionPayload = ""
	// 清空阶段执行关联：此后到达的旧执行结果会被 stale-run 防护丢弃，
	// 且新一轮阶段一不会被误判为挑战刷新。
	rec.Phase1RunID = 0
	rec.Phase2RunID = 0
	rec.ResendCount++
	rec.NotificationEventID = eventID
	rec.ResultDetailSafe = ""
	if err := s.db.UpdateCaptchaRecovery(rec); err != nil {
		writeError(w, 500, "重发失败，请稍后再试")
		return
	}
	_ = s.db.Audit("recovery", "captcha_recovery.resent", "captcha_recovery", fmtInt64(rec.ID), auth.ClientIP(r), "{}")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func fmtInt64(v int64) string { return strconv.FormatInt(v, 10) }

func or(v, f string) string {
	if v != "" {
		return v
	}
	return f
}

var _ = json.Marshal
