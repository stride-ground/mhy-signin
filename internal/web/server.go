package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func (s *Server) routes() {
	s.mux.HandleFunc("/", s.static)
	s.mux.HandleFunc("/admin", s.staticAdmin)
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir(s.cfg.StaticDir))))
	s.mux.HandleFunc("/recover/", s.recoverPage)
	s.mux.HandleFunc("/recover/api/", s.recoverAPI)
	s.mux.HandleFunc("/api/auth/login", s.login)
	s.mux.HandleFunc("/api/auth/logout", s.logout)
	s.mux.HandleFunc("/api/auth/session", s.sessionState)
	s.mux.HandleFunc("/api/auth/mihoyo/qr", s.qrCreate)
	s.mux.HandleFunc("/api/auth/mihoyo/qr/", s.qrSubroutes)
	s.mux.HandleFunc("/api/accounts", s.accounts)
	s.mux.HandleFunc("/api/task-schema", s.taskSchema)
	s.mux.HandleFunc("/api/accounts/", s.accountSubroutes)
	s.mux.HandleFunc("/api/runs/", s.runByID)
	s.mux.HandleFunc("/api/admin/scheduler", s.adminScheduler)
	s.mux.HandleFunc("/api/admin/plugins", s.adminPlugins)
	s.mux.HandleFunc("/api/admin/plugins/rescan", s.adminPluginsRescan)
	s.mux.HandleFunc("/api/admin/plugins/preview", s.adminPluginsPreview)
	s.mux.HandleFunc("/api/admin/plugins/selections", s.adminPluginsSelect)
	s.mux.HandleFunc("/api/admin/plugins/selections/delete", s.adminPluginsDeleteSelection)
	s.mux.HandleFunc("/api/proxies/options", s.proxyOptions)
	s.mux.HandleFunc("/api/admin/proxies", s.adminProxies)
	s.mux.HandleFunc("/api/admin/proxies/", s.adminProxySubroutes)
	s.mux.HandleFunc("/api/admin/accounts/proxy-assignments", s.adminAccountProxyAssignmentsView)
	s.mux.HandleFunc("/api/admin/accounts/proxy-assignments/bulk", s.adminAccountProxyAssignmentsBulk)
	s.mux.HandleFunc("/api/admin/notification-events", s.adminNotificationEvents)
	s.mux.HandleFunc("/api/admin/audit-logs", s.adminAuditLogs)
	s.mux.HandleFunc("/api/admin/log-access-tokens", s.adminLogAccessTokens)
	s.mux.HandleFunc("/api/admin/log-access-tokens/", s.adminLogAccessTokenSubroutes)
	s.mux.HandleFunc("/api/admin/agent-announcements", s.adminAgentAnnouncements)
	s.mux.HandleFunc("/api/admin/agent-announcements/", s.adminAgentAnnouncementByID)
	s.agentCaps = s.agentCapabilities()
	for _, capability := range s.agentCaps {
		s.mux.HandleFunc(capability.Path, capability.handler)
	}
	s.mux.HandleFunc("/api/admin/users", s.adminUsers)
	s.mux.HandleFunc("/api/admin/users/", s.adminUserByID)
	s.mux.HandleFunc("/api/settings/scheduler", s.schedulerSettings)
	s.mux.HandleFunc("/api/settings/notifications", s.notificationSettings)
	s.mux.HandleFunc("/api/settings/notifications/digest", s.notificationDigest)
	s.mux.HandleFunc("/api/settings/notifications/test", s.notificationTest)
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, s.cfg.StaticDir+"/index.html")
}
func (s *Server) staticAdmin(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, s.cfg.StaticDir+"/admin.html")
}

func idAt(path, prefix string) int64 {
	part := strings.TrimPrefix(path, prefix)
	part = strings.Split(strings.Trim(part, "/"), "/")[0]
	id, _ := strconv.ParseInt(part, 10, 64)
	return id
}

type loginOut struct {
	OK        bool   `json:"ok"`
	CSRFToken string `json:"csrf_token,omitempty"`
	Role      string `json:"role,omitempty"`
	Username  string `json:"username,omitempty"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	var in loginIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	user, err := s.db.GetUserByUsername(in.Username)
	if err != nil || !user.Enabled || user.ArchivedAt != "" || !sec.VerifyPassword(in.Password, user.PasswordHash) {
		writeError(w, 401, "用户名或密码错误")
		return
	}
	_ = s.db.TouchUserLogin(user.ID)
	sess := s.auth.Create(user.Username, user.Role, user.ID)
	auth.SetCookie(w, sess, r.TLS != nil)
	writeJSON(w, 200, loginOut{OK: true, CSRFToken: sess.CSRF, Role: user.Role, Username: user.Username})
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !s.requireCSRF(w, r, sess) {
		return
	}
	s.auth.Delete(sess.Token)
	auth.ClearCookie(w)
	writeJSON(w, 200, loginOut{OK: true})
}
func (s *Server) sessionState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.session(r)
	if ok && !s.activeSession(sess) {
		s.auth.Delete(sess.Token)
		ok = false
	}
	if !ok {
		writeJSON(w, 200, loginOut{OK: false})
		return
	}
	writeJSON(w, 200, loginOut{OK: true, CSRFToken: sess.CSRF, Role: sess.Role, Username: sess.Username})
}

func bootstrapAdmin(db *store.DB, username, password string) error {
	if username == "" || password == "" {
		return nil
	}
	if _, err := db.GetUserByUsername(username); err == nil {
		return nil
	}
	hash, err := sec.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = db.CreateUser(username, hash, "admin")
	return err
}
func BootstrapAdmin(db *store.DB, username, password string) error {
	return bootstrapAdmin(db, username, password)
}
