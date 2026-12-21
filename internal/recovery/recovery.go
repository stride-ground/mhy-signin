// Package recovery 实现 BBS 1034 人机协作验证码恢复的域逻辑：
// 一次性 bootstrap 链接、专用恢复会话、两阶段挑战状态机。
package recovery

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/stride-ground/mhy-signin/internal/store"
)

const (
	// BootstrapTTL 是一次性兑换密钥自签发（邮件实际发送）起的有效期。
	BootstrapTTL = 24 * time.Hour
	// SessionTTL 是兑换后专用恢复会话的绝对有效期。
	SessionTTL = 2 * time.Hour
	// MaxChallengeRefreshes 是每次恢复会话允许的挑战刷新次数上限（首次创建不计）。
	MaxChallengeRefreshes = 3
	// MaxResendCount 是每次恢复允许的重发邮件次数上限。
	MaxResendCount = 3
	// MaxBootstrapAttempts 是兑换失败尝试次数上限，超出后密钥作废。
	MaxBootstrapAttempts = 10
	// IssueFallbackTTL 是邮件从未成功发送时的兜底过期时间。
	IssueFallbackTTL = 48 * time.Hour

	StateIssued     = "issued"
	StateActive     = "active"
	StateSuccess    = "success"
	StateFailed     = "failed"
	StateExpired    = "expired"
	StateSuperseded = "superseded"

	ExecIdle          = "idle"
	ExecPhase1Running = "phase1_running"
	ExecAwaitingUser  = "awaiting_user"
	ExecPhase2Running = "phase2_running"

	ResultWriteAccepted  = "write_accepted"
	ResultWriteConfirmed = "write_confirmed"

	LinkPlaceholder = "[[CAPTCHA_RECOVERY_LINK]]"
)

func Terminal(state string) bool {
	return state == StateSuccess || state == StateFailed || state == StateExpired || state == StateSuperseded
}

func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ChallengePayload 是下发给用户浏览器的 Geetest 挑战材料。
type ChallengePayload struct {
	Version    string `json:"version"` // "v3" 或 "v4"
	GT         string `json:"gt,omitempty"`
	Challenge  string `json:"challenge,omitempty"`
	NewCaptcha bool   `json:"new_captcha,omitempty"`
	CaptchaID  string `json:"captcha_id,omitempty"`
	RiskType   string `json:"risk_type,omitempty"`
	UserInfo   string `json:"user_info,omitempty"`
}

// ResolutionPayload 是用户浏览器交回的验证结果。
type ResolutionPayload struct {
	Version          string `json:"version"`
	GeetestChallenge string `json:"geetest_challenge,omitempty"`
	GeetestValidate  string `json:"geetest_validate,omitempty"`
	GeetestSeccode   string `json:"geetest_seccode,omitempty"`
	LotNumber        string `json:"lot_number,omitempty"`
	CaptchaOutput    string `json:"captcha_output,omitempty"`
	PassToken        string `json:"pass_token,omitempty"`
	GenTime          string `json:"gen_time,omitempty"`
}

// RedactionValues 返回需要进入脱敏集合的明文值。
func (p ResolutionPayload) RedactionValues() []string {
	out := []string{}
	for _, v := range []string{p.GeetestChallenge, p.GeetestValidate, p.GeetestSeccode, p.LotNumber, p.CaptchaOutput, p.PassToken, p.GenTime} {
		if len(v) >= 6 {
			out = append(out, v)
		}
	}
	return out
}

func ParseChallenge(text string) (ChallengePayload, error) {
	var p ChallengePayload
	if text == "" {
		return p, nil
	}
	err := json.Unmarshal([]byte(text), &p)
	return p, err
}

func ParseResolution(text string) (ResolutionPayload, error) {
	var p ResolutionPayload
	if text == "" {
		return p, nil
	}
	err := json.Unmarshal([]byte(text), &p)
	return p, err
}

func (p ChallengePayload) MarshalText() string {
	b, _ := json.Marshal(p)
	return string(b)
}

func (p ResolutionPayload) MarshalText() string {
	b, _ := json.Marshal(p)
	return string(b)
}

// Valid 检查浏览器提交的最小完整性。
func (p ResolutionPayload) Valid() bool {
	if p.Version == "v4" {
		return p.LotNumber != "" && p.CaptchaOutput != "" && p.PassToken != "" && p.GenTime != ""
	}
	return p.GeetestChallenge != "" && p.GeetestValidate != "" && p.GeetestSeccode != ""
}

func parseTime(text string) (time.Time, bool) {
	if text == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02T15:04:05.999999+00:00", text)
	return t, err == nil
}

// EvaluateExpiry 对非终态恢复做惰性过期评估；返回是否发生了状态迁移。
func EvaluateExpiry(r *store.CaptchaRecovery, now time.Time) bool {
	if Terminal(r.State) {
		return false
	}
	expired := false
	if r.BootstrapExchangedAt == "" {
		if exp, ok := parseTime(r.BootstrapExpiresAt); ok && now.After(exp) {
			expired = true
		}
		if r.BootstrapExpiresAt == "" {
			if created, ok := parseTime(r.CreatedAt); ok && now.After(created.Add(IssueFallbackTTL)) {
				expired = true
			}
		}
	} else if exp, ok := parseTime(r.SessionExpiresAt); ok && now.After(exp) {
		expired = true
	}
	if !expired {
		return false
	}
	r.State = StateExpired
	r.ExecState = ExecIdle
	r.ResultDetailSafe = "恢复链接或会话已过期，请使用重发邮件获取新链接。"
	return true
}

// sessionReadableStates 是恢复会话仍可被使用的状态集合：active 为正常
// 操作期；success/failed/superseded 为终态，用户凭会话只读查看最终结果
// （CR-0003 会话能力包含“查看最终结果”）。终态下的写操作由 web 层状态机
// 前置校验拒绝，不依赖会话失效。issued/expired 不在集合内：issued 表示
// 尚未兑换或已被重发重置（会话材料已清空），expired 的会话按定义已过期。
var sessionReadableStates = map[string]bool{
	StateActive:     true,
	StateSuccess:    true,
	StateFailed:     true,
	StateSuperseded: true,
}

// SessionValid 校验请求侧会话材料是否匹配且未过期。
func SessionValid(r *store.CaptchaRecovery, sessionToken string, now time.Time) bool {
	if !sessionReadableStates[r.State] || sessionToken == "" || r.SessionTokenHash == "" {
		return false
	}
	if HashToken(sessionToken) != r.SessionTokenHash {
		return false
	}
	exp, ok := parseTime(r.SessionExpiresAt)
	return ok && now.Before(exp)
}

// Exchangeable 判断恢复是否处于可兑换状态（密钥已签发、未兑换、未过期）。
func Exchangeable(r *store.CaptchaRecovery, now time.Time) bool {
	if r.State != StateIssued || r.BootstrapTokenHash == "" || r.BootstrapExchangedAt != "" {
		return false
	}
	exp, ok := parseTime(r.BootstrapExpiresAt)
	return ok && now.Before(exp)
}
