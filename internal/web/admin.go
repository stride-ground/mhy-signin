package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/notifier"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func (s *Server) adminScheduler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, 200, s.scheduler.Status())
}
func adminLogDateRange(r *http.Request) (string, string, string) {
	from := strings.TrimSpace(r.URL.Query().Get("date_from"))
	to := strings.TrimSpace(r.URL.Query().Get("date_to"))
	if (from == "") != (to == "") {
		return "", "", "date_from 和 date_to 必须同时提供，或同时留空表示全部日期"
	}
	if from == "" {
		return "", "", ""
	}
	if !validLogDate(from) || !validLogDate(to) || from > to {
		return "", "", "日期范围必须是 YYYY-MM-DD 且 date_from 不晚于 date_to"
	}
	return from, to, ""
}

func adminLogPage(r *http.Request) (int, int, string) {
	limit := 100
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 500 {
			return 0, 0, "limit 必须在 1-500 之间"
		}
		limit = parsed
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return 0, 0, "offset 必须是非负整数"
		}
		offset = parsed
	}
	return limit, offset, ""
}

func writeAdminLogPageHeaders(w http.ResponseWriter, total, limit, offset int) {
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	w.Header().Set("X-Limit", strconv.Itoa(limit))
	w.Header().Set("X-Offset", strconv.Itoa(offset))
}

func (s *Server) adminNotificationEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	from, to, dateErr := adminLogDateRange(r)
	if dateErr != "" {
		writeError(w, 422, dateErr)
		return
	}
	limit, offset, pageErr := adminLogPage(r)
	if pageErr != "" {
		writeError(w, 422, pageErr)
		return
	}
	filter := store.NotificationEventFilter{
		EventType: strings.TrimSpace(r.URL.Query().Get("event_type")),
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Limit:     limit,
		Offset:    offset,
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("account_id")); raw != "" {
		accountID, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || accountID < 0 {
			writeError(w, 422, "account_id 必须是非负整数；0 表示无关联账号的系统通知")
			return
		}
		filter.AccountSet = true
		filter.AccountID = accountID
	}
	filter.FromUTC, filter.ToUTC = s.logDatesUTC(from, to)
	events, total, err := s.db.ListNotificationEventsFiltered(filter)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	names := s.accountDisplayNames()
	for i := range events {
		events[i].AccountDisplayName = names[events[i].AccountID]
	}
	writeAdminLogPageHeaders(w, total, limit, offset)
	writeJSON(w, 200, events)
}

func (s *Server) adminAuditLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	from, to, dateErr := adminLogDateRange(r)
	if dateErr != "" {
		writeError(w, 422, dateErr)
		return
	}
	limit, offset, pageErr := adminLogPage(r)
	if pageErr != "" {
		writeError(w, 422, pageErr)
		return
	}
	includeRead := true
	if raw := strings.TrimSpace(r.URL.Query().Get("include_read")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, 422, "include_read 必须是布尔值")
			return
		}
		includeRead = parsed
	}
	filter := store.AuditLogFilter{
		Actor:       strings.TrimSpace(r.URL.Query().Get("actor")),
		Action:      strings.TrimSpace(r.URL.Query().Get("action")),
		ExcludeRead: !includeRead,
		Limit:       limit,
		Offset:      offset,
	}
	filter.FromUTC, filter.ToUTC = s.logDatesUTC(from, to)
	logs, total, err := s.db.ListAuditLogsFiltered(filter)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeAdminLogPageHeaders(w, total, limit, offset)
	writeJSON(w, 200, logs)
}

func userOut(u store.WebUser) map[string]any {
	return map[string]any{"id": u.ID, "username": u.Username, "role": u.Role, "enabled": u.Enabled, "created_at": u.CreatedAt, "last_login_at": nullable(u.LastLoginAt), "archived_at": nullable(u.ArchivedAt), "archived": u.ArchivedAt != ""}
}
func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/admin/users" {
		writeError(w, 404, "not found")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		users, err := s.db.ListUsers()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		out := []map[string]any{}
		for _, u := range users {
			out = append(out, userOut(u))
		}
		writeJSON(w, 200, out)
	case http.MethodPost:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in userCreateIn
		if decodeJSON(r, &in) != nil || in.Username == "" || in.Password == "" {
			writeError(w, 422, "请求格式不正确")
			return
		}
		if in.Role == "" {
			in.Role = "user"
		}
		if in.Role != "admin" && in.Role != "user" {
			writeError(w, 422, "role 必须是 admin 或 user")
			return
		}
		hash, err := sec.HashPassword(in.Password)
		if err != nil {
			writeError(w, 500, "密码哈希失败")
			return
		}
		u, err := s.db.CreateUser(in.Username, hash, in.Role)
		if err != nil {
			writeError(w, 409, "用户名已存在")
			return
		}
		s.audit(sess, r, "user.create", "user", fmtInt(u.ID), map[string]any{"username": u.Username, "role": u.Role})
		writeJSON(w, 201, userOut(u))
	default:
		writeError(w, 405, "method not allowed")
	}
}
func (s *Server) adminUserByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	id := idAt(r.URL.Path, "/api/admin/users/")
	u, err := s.db.GetUser(id)
	if err != nil {
		writeError(w, 404, "用户不存在")
		return
	}
	var in userPatchIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	if in.Archived != nil {
		if !*in.Archived {
			writeError(w, 409, "归档用户不能通过 WebUI 恢复；确需恢复时请创建新用户或由 DBA 处理")
			return
		}
		if in.Password != nil || in.Role != nil || in.Enabled != nil {
			writeError(w, 422, "归档操作不能同时修改密码、角色或启用状态")
			return
		}
		if u.ArchivedAt != "" {
			writeError(w, 409, "用户已归档")
			return
		}
		if u.Username == sess.Username {
			writeError(w, 409, "不能归档自己")
			return
		}
		if u.Role == "admin" && u.Enabled {
			admins, err := s.db.CountActiveAdmins()
			if err != nil {
				writeError(w, 500, err.Error())
				return
			}
			if admins <= 1 {
				writeError(w, 409, "不能归档最后一个启用的管理员")
				return
			}
		}
		originalUsername := u.Username
		archived, err := s.db.ArchiveUser(id)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		s.audit(sess, r, "user.archive", "user", fmtInt(id), map[string]any{"original_username": originalUsername, "archived_username": archived.Username})
		writeJSON(w, 200, userOut(archived))
		return
	}
	if u.ArchivedAt != "" {
		writeError(w, 409, "归档用户为只读审计记录，不能通过 WebUI 修改")
		return
	}
	if in.Password != nil {
		if *in.Password == "" {
			writeError(w, 422, "password 不能为空")
			return
		}
		hash, err := sec.HashPassword(*in.Password)
		if err != nil {
			writeError(w, 500, "密码哈希失败")
			return
		}
		u.PasswordHash = hash
	}
	if in.Role != nil {
		if *in.Role != "admin" && *in.Role != "user" {
			writeError(w, 422, "role 必须是 admin 或 user")
			return
		}
		u.Role = *in.Role
	}
	if in.Enabled != nil {
		u.Enabled = *in.Enabled
	}
	if u.Username == sess.Username {
		if in.Role != nil && u.Role != "admin" {
			writeError(w, 409, "不能移除自己的管理员权限")
			return
		}
		if in.Enabled != nil && !u.Enabled {
			writeError(w, 409, "不能禁用自己")
			return
		}
	}
	enabled := u.Enabled
	updated, err := s.db.PatchUser(id, u.PasswordHash, u.Role, &enabled)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "user.update", "user", fmtInt(id), map[string]any{"username": updated.Username})
	writeJSON(w, 200, userOut(updated))
}

// normalizePublicBaseURL 校验并规范化公开访问地址：必须 http/https、
// 无 userinfo/query/fragment，去除尾部斜杠。空字符串表示未配置（禁用恢复链接）。
func normalizePublicBaseURL(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", "public_base_url 必须是合法的 http/https 地址"
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "public_base_url 不能包含用户信息、查询或 fragment"
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), ""
}

type notificationSettingsIn struct {
	SMTPHost                       *string `json:"smtp_host"`
	SMTPPort                       *int    `json:"smtp_port"`
	SMTPUsername                   *string `json:"smtp_username"`
	SMTPPassword                   *string `json:"smtp_password"`
	SMTPFrom                       *string `json:"smtp_from"`
	SMTPUseTLS                     *bool   `json:"smtp_use_tls"`
	AdminNotifyEnabled             *bool   `json:"admin_notify_enabled"`
	AdminNotifyEmail               *string `json:"admin_notify_email"`
	AdminNotifyOnFailure           *bool   `json:"admin_notify_on_failure"`
	AdminNotifyOnCaptcha           *bool   `json:"admin_notify_on_captcha"`
	AdminNotifyOnCredentialExpired *bool   `json:"admin_notify_on_credential_expired"`
	AdminNotifyDigest              *bool   `json:"admin_notify_digest"`
	RateLimitMinutes               *int    `json:"rate_limit_minutes"`
	PublicBaseURL                  *string `json:"public_base_url"`
}

func settingsOut(v store.NotificationSettings) map[string]any {
	return map[string]any{"smtp_host": v.SMTPHost, "smtp_port": v.SMTPPort, "smtp_username": v.SMTPUsername, "smtp_from": v.SMTPFrom, "smtp_use_tls": v.SMTPUseTLS, "has_smtp_password": v.SMTPPasswordEnc != "", "admin_notify_enabled": v.AdminNotifyEnabled, "admin_notify_email": v.AdminNotifyEmail, "admin_notify_on_failure": v.AdminNotifyOnFailure, "admin_notify_on_captcha": v.AdminNotifyOnCaptcha, "admin_notify_on_credential_expired": v.AdminNotifyOnCredentialExpired, "admin_notify_digest": v.AdminNotifyDigest, "rate_limit_minutes": v.RateLimitMinutes, "public_base_url": v.PublicBaseURL}
}
func (s *Server) notificationSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	v, err := s.db.GetNotificationSettings()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, settingsOut(v))
		return
	}
	if r.Method != http.MethodPatch {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.requireCSRF(w, r, sess) {
		return
	}
	var in notificationSettingsIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	previousPublicBaseURL := v.PublicBaseURL
	if in.SMTPHost != nil {
		v.SMTPHost = *in.SMTPHost
	}
	if in.SMTPPort != nil {
		v.SMTPPort = *in.SMTPPort
	}
	if in.SMTPUsername != nil {
		v.SMTPUsername = *in.SMTPUsername
	}
	if in.SMTPFrom != nil {
		v.SMTPFrom = *in.SMTPFrom
	}
	if in.SMTPUseTLS != nil {
		v.SMTPUseTLS = *in.SMTPUseTLS
	}
	if in.AdminNotifyEnabled != nil {
		v.AdminNotifyEnabled = *in.AdminNotifyEnabled
	}
	if in.AdminNotifyEmail != nil {
		v.AdminNotifyEmail = *in.AdminNotifyEmail
	}
	if in.AdminNotifyOnFailure != nil {
		v.AdminNotifyOnFailure = *in.AdminNotifyOnFailure
	}
	if in.AdminNotifyOnCaptcha != nil {
		v.AdminNotifyOnCaptcha = *in.AdminNotifyOnCaptcha
	}
	if in.AdminNotifyOnCredentialExpired != nil {
		v.AdminNotifyOnCredentialExpired = *in.AdminNotifyOnCredentialExpired
	}
	if in.AdminNotifyDigest != nil {
		v.AdminNotifyDigest = *in.AdminNotifyDigest
	}
	if in.RateLimitMinutes != nil {
		if *in.RateLimitMinutes < 1 || *in.RateLimitMinutes > 10080 {
			writeError(w, 422, "rate_limit_minutes 必须在 1-10080 之间")
			return
		}
		v.RateLimitMinutes = *in.RateLimitMinutes
	}
	if in.PublicBaseURL != nil {
		normalized, errText := normalizePublicBaseURL(*in.PublicBaseURL)
		if errText != "" {
			writeError(w, 422, errText)
			return
		}
		v.PublicBaseURL = normalized
	}
	if in.SMTPPassword != nil {
		if *in.SMTPPassword != "" {
			enc, err := s.box.EncryptSecret(*in.SMTPPassword)
			if err != nil {
				writeError(w, 500, "密码加密失败")
				return
			}
			v.SMTPPasswordEnc = enc
		} else {
			v.SMTPPasswordEnc = ""
		}
	}
	updated, err := s.db.UpdateNotificationSettings(v)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.auditPrivileged(sess, r, "settings.notifications.update", "notification_settings", "1", map[string]any{
		"public_base_url_present":    in.PublicBaseURL != nil,
		"public_base_url_configured": updated.PublicBaseURL != "",
		"public_base_url_changed":    previousPublicBaseURL != updated.PublicBaseURL,
	}, map[string]any{
		"public_base_url": map[string]any{
			"before": previousPublicBaseURL,
			"after":  updated.PublicBaseURL,
		},
	})
	writeJSON(w, 200, settingsOut(updated))
}

type digestTestIn struct {
	Recipient string `json:"recipient"`
}

func (s *Server) recordDirectNotification(eventType, recipient, subject, body string, sendErr error) {
	status := "sent"
	errorMessage := ""
	if sendErr != nil {
		status = "failed"
		errorMessage = strings.TrimSpace(sendErr.Error())
	}
	id, err := s.db.CreateNotificationEvent(store.NotificationEvent{EventType: eventType, Recipient: recipient, Status: status, Subject: subject, Body: body})
	if err != nil {
		return
	}
	_ = s.db.MarkNotificationEvent(id, status, errorMessage)
}

func (s *Server) notificationDigest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in digestTestIn
	_ = decodeJSON(r, &in)
	if in.Recipient == "" {
		writeError(w, 422, "recipient 不能为空")
		return
	}
	v, _ := s.db.GetNotificationSettings()
	subject, body := "自动签到日报（手动触发）", "这是手动触发的管理员日报测试。详细逐账号日报将在完整联调阶段对齐。"
	err := notifier.SendEmail(v, decryptBox(s.box, v.SMTPPasswordEnc), in.Recipient, subject, body)
	s.recordDirectNotification("digest", in.Recipient, subject, body, err)
	if err != nil {
		writeError(w, 502, "邮件发送失败")
		return
	}
	s.audit(sess, r, "settings.notifications.digest", "notification_settings", "1", map[string]any{"recipient": in.Recipient})
	writeJSON(w, 200, map[string]any{"ok": true})
}
func (s *Server) notificationTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in digestTestIn
	if decodeJSON(r, &in) != nil || in.Recipient == "" {
		writeError(w, 422, "recipient 不能为空")
		return
	}
	v, _ := s.db.GetNotificationSettings()
	subject, body := "mhy-signin 通知测试", "这是一封通知配置测试邮件。"
	err := notifier.SendEmail(v, decryptBox(s.box, v.SMTPPasswordEnc), in.Recipient, subject, body)
	s.recordDirectNotification("test", in.Recipient, subject, body, err)
	if err != nil {
		writeError(w, 502, "邮件发送失败")
		return
	}
	s.audit(sess, r, "settings.notifications.test", "notification_settings", "1", map[string]any{"recipient": in.Recipient})
	writeJSON(w, 200, map[string]any{"ok": true})
}
