package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/config"
	"github.com/stride-ground/mhy-signin/internal/notifier"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type Server struct {
	cfg              config.Config
	db               *store.DB
	box              *sec.SecretBox
	auth             *auth.Manager
	runner           *runner.Manager
	scheduler        *sched.Scheduler
	qr               *qrlogin.Client
	mux              *http.ServeMux
	agentCaps        []agentCapability
	recoveryLimiter  *recoveryRateLimiter
	proxyTestLimiter *recoveryRateLimiter
	qrStatusLocks    [64]sync.Mutex
}

func NewServer(cfg config.Config, db *store.DB, box *sec.SecretBox, authm *auth.Manager, rm *runner.Manager, sc *sched.Scheduler) *Server {
	s := &Server{cfg: cfg, db: db, box: box, auth: authm, runner: rm, scheduler: sc, qr: qrlogin.NewClient(), mux: http.NewServeMux(), recoveryLimiter: newRecoveryRateLimiter(), proxyTestLimiter: newRecoveryRateLimiter()}
	s.routes()
	return s
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"detail": msg})
}
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
func pathID(path, prefix string) int64 {
	var id int64
	part := strings.TrimPrefix(path, prefix)
	part = strings.Trim(part, "/")
	_ = json.Unmarshal([]byte(part), &id)
	return id
}

func (s *Server) session(r *http.Request) (auth.Session, bool) { return auth.FromRequest(s.auth, r) }
func (s *Server) activeSession(sess auth.Session) bool {
	user, err := s.db.GetUserByUsername(sess.Username)
	return err == nil && user.ID == sess.UserID && user.Enabled && user.ArchivedAt == ""
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	sess, ok := s.session(r)
	if ok && !s.activeSession(sess) {
		s.auth.Delete(sess.Token)
		ok = false
	}
	if !ok {
		writeError(w, 401, "未登录")
	}
	return sess, ok
}
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	sess, ok := s.requireAuth(w, r)
	if !ok {
		return sess, false
	}
	if sess.Role != "admin" {
		writeError(w, 403, "需要管理员权限")
		return sess, false
	}
	return sess, true
}
func (s *Server) requireCSRF(w http.ResponseWriter, r *http.Request, sess auth.Session) bool {
	if !auth.CheckCSRF(sess, r) {
		writeError(w, 403, "CSRF token 无效")
		return false
	}
	return true
}
func (s *Server) audit(sess auth.Session, r *http.Request, action, targetType, targetID string, detail map[string]any) {
	b, _ := json.Marshal(detail)
	_ = s.db.Audit(sess.Username, action, targetType, targetID, auth.ClientIP(r), string(b))
}
func (s *Server) auditPrivileged(sess auth.Session, r *http.Request, action, targetType, targetID string, detail, privilegedDetail map[string]any) {
	b, _ := json.Marshal(detail)
	privileged, _ := json.Marshal(privilegedDetail)
	_ = s.db.AuditWithPrivilegedDetail(sess.Username, action, targetType, targetID, auth.ClientIP(r), string(b), string(privileged))
}

func DefaultTaskConfig() map[string]any {
	return map[string]any{
		"mihoyobbs":    map[string]any{"enable": true, "checkin": true, "checkin_list": []any{5.0}},
		"games":        map[string]any{"cn": map[string]any{"enable": true, "genshin": map[string]any{"checkin": true}, "honkai2": map[string]any{"checkin": false}, "honkai3rd": map[string]any{"checkin": false}, "tears_of_themis": map[string]any{"checkin": false}, "honkai_sr": map[string]any{"checkin": false}, "zzz": map[string]any{"checkin": false}, "planet": map[string]any{"checkin": false}}, "os": map[string]any{"enable": false, "genshin": map[string]any{"checkin": false}, "honkai3rd": map[string]any{"checkin": false}, "tears_of_themis": map[string]any{"checkin": false}, "honkai_sr": map[string]any{"checkin": false}, "zzz": map[string]any{"checkin": false}, "planet": map[string]any{"checkin": false}}},
		"cloud_games":  map[string]any{"cn": map[string]any{"enable": false, "genshin": map[string]any{"enable": false}, "zzz": map[string]any{"enable": false}}, "os": map[string]any{"enable": false, "genshin": map[string]any{"enable": false}}},
		"web_activity": map[string]any{"enable": false, "activities": []any{}},
	}
}
func DefaultDevice() map[string]any {
	return map[string]any{"name": "Xiaomi MI 6", "model": "Mi 6", "id": "", "fp": ""}
}
func jsonMap(text string, fallback map[string]any) map[string]any {
	out := map[string]any{}
	if json.Unmarshal([]byte(text), &out) != nil {
		return fallback
	}
	return out
}

type credentialsIn struct {
	CNCookie       *string `json:"cn_cookie"`
	SToken         *string `json:"stoken"`
	OSCookie       *string `json:"os_cookie"`
	UID            *string `json:"uid"`
	STUID          *string `json:"stuid"`
	MID            *string `json:"mid"`
	CloudGenshinCN *string `json:"cloud_genshin_cn_token"`
	CloudZZZCN     *string `json:"cloud_zzz_cn_token"`
	CloudGenshinOS *string `json:"cloud_genshin_os_token"`
}
type proxyAssignmentIn struct {
	Mode          string `json:"mode"`
	ProxyID       *int64 `json:"proxy_id"`
	FailurePolicy string `json:"failure_policy"`
}

type accountCreateIn struct {
	DisplayName               string                       `json:"display_name"`
	Enabled                   *bool                        `json:"enabled"`
	Credentials               *credentialsIn               `json:"credentials"`
	Device                    map[string]any               `json:"device"`
	TaskConfig                map[string]any               `json:"task_config"`
	ProxyAssignments          map[string]proxyAssignmentIn `json:"proxy_assignments"`
	NotifyEmailEnabled        *bool                        `json:"notify_email_enabled"`
	NotifyEmail               string                       `json:"notify_email"`
	NotifyOnFailure           *bool                        `json:"notify_on_failure"`
	NotifyOnCaptcha           *bool                        `json:"notify_on_captcha"`
	NotifyOnCredentialExpired *bool                        `json:"notify_on_credential_expired"`
	NotifyOnSuccess           *bool                        `json:"notify_on_success"`
}
type accountPatchIn struct {
	DisplayName               *string                      `json:"display_name"`
	Enabled                   *bool                        `json:"enabled"`
	Credentials               *credentialsIn               `json:"credentials"`
	CredentialsConfirmed      bool                         `json:"credentials_confirmed"`
	Device                    map[string]any               `json:"device"`
	TaskConfig                map[string]any               `json:"task_config"`
	ProxyAssignments          map[string]proxyAssignmentIn `json:"proxy_assignments"`
	NotifyEmailEnabled        *bool                        `json:"notify_email_enabled"`
	NotifyEmail               *string                      `json:"notify_email"`
	NotifyOnFailure           *bool                        `json:"notify_on_failure"`
	NotifyOnCaptcha           *bool                        `json:"notify_on_captcha"`
	NotifyOnCredentialExpired *bool                        `json:"notify_on_credential_expired"`
	NotifyOnSuccess           *bool                        `json:"notify_on_success"`
}

type loginIn struct {
	Username string `json:"username"`
	Password string `json:"password"`
}
type userCreateIn struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}
type userPatchIn struct {
	Password *string `json:"password"`
	Role     *string `json:"role"`
	Enabled  *bool   `json:"enabled"`
	Archived *bool   `json:"archived"`
}
type qrCreateIn struct {
	Flow        string `json:"flow"`
	DisplayName string `json:"display_name"`
	AccountID   int64  `json:"account_id"`
}
type legacyItemIn struct {
	Filename    string `json:"filename"`
	DisplayName string `json:"display_name"`
	Content     string `json:"content"`
}
type legacyBatchIn struct {
	UpdateExisting bool           `json:"update_existing"`
	Items          []legacyItemIn `json:"items"`
}

var _ = notifier.BuildEventMessage
var _ = signin.Context{}
