package web

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/store"
)

type agentAnnouncementIn struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// 公告内容会出现在无需认证的公开发现页。下列高置信度秘密形状必须在写入前拒绝；
// 这只是纵深防御，不替代管理员自律（D-0022）。
var announcementSecretPatterns = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"日志访问令牌", regexp.MustCompile(`mhyla_[A-Za-z0-9_-]{16,}`)},
	{"加密密文信封", regexp.MustCompile(`enc:v1:`)},
	{"cookie/token 赋值", regexp.MustCompile(`(?i)(cookie_token_v2|cookie_token|stoken_v2|stoken|ltoken_v2|ltoken|login_ticket|ltuid_v2|ltuid|account_mid_v2|account_mid)\s*=\s*[^\s;]{4,}`)},
	{"私钥块", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----`)},
	{"GitHub token", regexp.MustCompile(`(?:github_pat_|gh[pousr]_)[A-Za-z0-9_]{20,}`)},
	{"OpenAI 风格 key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`)},
}

func announcementSecretShape(text string) string {
	for _, item := range announcementSecretPatterns {
		if item.pattern.MatchString(text) {
			return item.name
		}
	}
	return ""
}

func validateAgentAnnouncement(in agentAnnouncementIn) (string, string, string) {
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	if title == "" || len([]rune(title)) > 80 {
		return "", "", "title 必须为 1-80 个字符"
	}
	if body == "" || len([]rune(body)) > 2000 {
		return "", "", "body 必须为 1-2000 个字符"
	}
	if shape := announcementSecretShape(title + "\n" + body); shape != "" {
		return "", "", "内容疑似包含秘密材料（" + shape + "）；公告是公开内容，请移除后再提交"
	}
	return title, body, ""
}

func agentAnnouncementOut(a store.AgentAnnouncement) map[string]any {
	return map[string]any{
		"id":         a.ID,
		"title":      a.Title,
		"body":       a.Body,
		"created_by": a.CreatedBy,
		"created_at": a.CreatedAt,
		"updated_at": a.UpdatedAt,
	}
}

// agentAnnouncementPublic 是公开发现页使用的形状：刻意不包含 created_by，
// 避免把可登录的用户名暴露给未认证访问者（D-0022）。
func agentAnnouncementPublic(a store.AgentAnnouncement) map[string]any {
	return map[string]any{
		"id":         a.ID,
		"title":      a.Title,
		"body":       a.Body,
		"created_at": a.CreatedAt,
		"updated_at": a.UpdatedAt,
	}
}

func (s *Server) adminAgentAnnouncements(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/admin/agent-announcements" {
		writeError(w, 404, "not found")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		items, err := s.db.ListAgentAnnouncements()
		if err != nil {
			writeError(w, 500, "公告读取失败")
			return
		}
		out := []map[string]any{}
		for _, item := range items {
			out = append(out, agentAnnouncementOut(item))
		}
		writeJSON(w, 200, out)
	case http.MethodPost:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in agentAnnouncementIn
		if decodeJSON(r, &in) != nil {
			writeError(w, 422, "请求格式不正确")
			return
		}
		title, body, errMsg := validateAgentAnnouncement(in)
		if errMsg != "" {
			writeError(w, 422, errMsg)
			return
		}
		count, err := s.db.CountAgentAnnouncements()
		if err != nil {
			writeError(w, 500, "公告读取失败")
			return
		}
		if count >= store.MaxAgentAnnouncements {
			writeError(w, 422, "公告数量已达上限，请先删除不再需要的公告")
			return
		}
		item, err := s.db.CreateAgentAnnouncement(store.AgentAnnouncement{Title: title, Body: body, CreatedBy: sess.Username})
		if err != nil {
			writeError(w, 500, "公告保存失败")
			return
		}
		s.audit(sess, r, "agent_announcement.create", "agent_announcement", fmtInt(item.ID), map[string]any{"title": item.Title})
		writeJSON(w, 201, agentAnnouncementOut(item))
	default:
		writeError(w, 405, "method not allowed")
	}
}

func (s *Server) adminAgentAnnouncementByID(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id := idAt(r.URL.Path, "/api/admin/agent-announcements/")
	if id == 0 {
		writeError(w, 404, "公告不存在")
		return
	}
	switch r.Method {
	case http.MethodPatch, http.MethodDelete:
	default:
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.requireCSRF(w, r, sess) {
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.db.DeleteAgentAnnouncement(id); err != nil {
			writeError(w, 404, "公告不存在")
			return
		}
		s.audit(sess, r, "agent_announcement.delete", "agent_announcement", fmtInt(id), map[string]any{})
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	var in agentAnnouncementIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	title, body, errMsg := validateAgentAnnouncement(in)
	if errMsg != "" {
		writeError(w, 422, errMsg)
		return
	}
	item, err := s.db.UpdateAgentAnnouncement(id, title, body)
	if err != nil {
		writeError(w, 404, "公告不存在")
		return
	}
	s.audit(sess, r, "agent_announcement.update", "agent_announcement", fmtInt(id), map[string]any{"title": item.Title})
	writeJSON(w, 200, agentAnnouncementOut(item))
}
