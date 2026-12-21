package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/buildinfo"
)

// agentCapability 是 agent 服务能力的自描述登记单元。
// /api/agent 下的所有接口（含发现端点自身）都必须登记在能力表中：
// 路由注册与公开使用说明文档都由同一张表驱动，新增 agent 接口只有在表中
// 登记能力才会被路由，从结构上保证每个对 agent 提供服务的接口都复用本能力
// 对外提供使用说明（D-0022）。
type agentCapability struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Summary  string            `json:"summary"`
	Method   string            `json:"method"`
	Path     string            `json:"path"`
	Auth     string            `json:"auth"` // "none" 或 "bearer_token"
	Params   []agentParamDoc   `json:"query_params,omitempty"`
	Success  agentSuccessDoc   `json:"success"`
	Errors   []agentErrorDoc   `json:"errors,omitempty"`
	Examples []agentExampleDoc `json:"examples,omitempty"`
	Notes    []string          `json:"notes,omitempty"`

	handler http.HandlerFunc
}

type agentParamDoc struct {
	Name        string `json:"name"`
	Required    bool   `json:"required"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

type agentSuccessDoc struct {
	Status int    `json:"status"`
	Shape  string `json:"shape"`
}

type agentErrorDoc struct {
	Status int    `json:"status"`
	When   string `json:"when"`
}

type agentExampleDoc struct {
	Title   string `json:"title"`
	Command string `json:"command"`
}

func (s *Server) agentCapabilities() []agentCapability {
	return []agentCapability{
		{
			ID:      "discovery.docs",
			Name:    "服务发现文档（JSON）",
			Summary: "agent 使用说明入口：服务身份、认证获取方式、通用约定和全部 agent 能力的用法。",
			Method:  http.MethodGet,
			Path:    "/api/agent",
			Auth:    "none",
			Success: agentSuccessDoc{Status: 200, Shape: "{service, version, description, documentation, authentication, conventions, announcements, capabilities}"},
			Examples: []agentExampleDoc{
				{Title: "阅读完整使用说明", Command: "curl \"https://<部署域名>/api/agent\""},
			},
			Notes: []string{
				"无需认证；除管理员发布的公告外只包含静态使用说明与非秘密配置事实，不包含运营记录、token 元数据或任何秘密。",
				"announcements 数组是管理员实时发布的公告（可能为空）；公告只是临时通知，不替代接口文档，接口语义以本文档能力条目为准。",
				"拿到 token 前即可阅读本文档；调用任何 bearer_token 能力前应先阅读对应能力条目。",
			},
			handler: s.agentDiscoveryJSON,
		},
		{
			ID:      "discovery.docs_markdown",
			Name:    "服务发现文档（Markdown）",
			Summary: "与本页面 JSON 版本内容完全相同的 Markdown 渲染，适合直接粘贴给 agent 或人工阅读。",
			Method:  http.MethodGet,
			Path:    "/api/agent/guide.md",
			Auth:    "none",
			Success: agentSuccessDoc{Status: 200, Shape: "text/markdown; charset=utf-8 纯文本"},
			Examples: []agentExampleDoc{
				{Title: "阅读 Markdown 版使用说明", Command: "curl \"https://<部署域名>/api/agent/guide.md\""},
			},
			handler: s.agentDiscoveryMarkdown,
		},
		s.logsQueryCapability(),
	}
}

func (s *Server) agentDiscoveryDoc() map[string]any {
	announcements := []map[string]any{}
	if items, err := s.db.ListAgentAnnouncements(); err == nil {
		for _, item := range items {
			announcements = append(announcements, agentAnnouncementPublic(item))
		}
	}
	return map[string]any{
		"service":       buildinfo.ServiceName,
		"announcements": announcements,
		"version":       buildinfo.Version,
		"description":   "米游社/米哈游签到服务。本文档面向运维 agent，说明如何使用本服务为 agent 提供的接口。",
		"documentation": map[string]any{
			"json":     "/api/agent",
			"markdown": "/api/agent/guide.md",
			"note":     "两种格式内容同源，均无需认证，拿到 token 前即可阅读。",
		},
		"authentication": map[string]any{
			"type":          "bearer_token",
			"header":        "Authorization: Bearer <token>",
			"how_to_obtain": "向管理员申请。管理员在 WebUI 后台「日志访问令牌」卡片按用途签发限时、限次数、限日志类型和日期范围的只读 token；完整 token 只在创建时显示一次，服务端只保存哈希。",
			"rules": []string{
				"token 是秘密信息：只能放在 Authorization 请求头中，不得放入 URL 查询参数、日志、截图、commit、issue 或 PR。",
				"只在 HTTPS 部署上使用 token，不要在明文 HTTP 通道传输。",
				"token 有有效期、使用次数和授权范围限制；过期、被撤销或次数用尽后接口返回 401，需要向管理员重新申请。",
			},
		},
		"conventions": map[string]any{
			"error_shape":      map[string]string{"detail": "人类可读的错误信息"},
			"timezone":         s.cfg.ScheduleTimezone,
			"date_semantics":   "日期参数格式 YYYY-MM-DD，按上述调度时区解释，起止日期均为闭区间。",
			"timestamp_format": "响应中的时间戳为 UTC，ISO-8601/RFC3339 风格字符串，例如 2026-12-09T03:00:00+00:00。",
			"cache_control":    "agent 接口响应均为 Cache-Control: no-store，不要缓存响应。",
			"data_boundary":    "agent 接口默认返回脱敏后的结构化运营记录；凭据明文/密文、通知邮件正文、扫码 ticket/二维码和完整 token 永远不会出现在响应中。audit_logs_privileged 是管理员显式授权的高权限审计详情类型，只输出白名单非秘密配置原值（如 public_base_url）；plugin_debug_transcripts 是管理员显式授权的高风险调试类型，可包含 transcript 中除凭据秘密外的原始协议字段（含设备 ID/fp、挑战材料和上游 body），都不要把它们当作日常监控默认权限。",
		},
		"capabilities": s.agentCaps,
	}
}

func (s *Server) agentDiscoveryJSON(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, s.agentDiscoveryDoc())
}

func (s *Server) agentDiscoveryMarkdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(s.agentGuideMarkdown()))
}

func (s *Server) agentGuideMarkdown() string {
	doc := s.agentDiscoveryDoc()
	auth := doc["authentication"].(map[string]any)
	conventions := doc["conventions"].(map[string]any)
	var b strings.Builder
	b.WriteString("# mhy-signin agent 使用说明\n\n")
	fmt.Fprintf(&b, "- 服务：%s\n", doc["service"])
	fmt.Fprintf(&b, "- 版本：%s\n", doc["version"])
	fmt.Fprintf(&b, "- 说明：%s\n", doc["description"])
	b.WriteString("- 本文档另有 JSON 版本：`GET /api/agent`，内容同源。\n\n")

	if announcements, ok := doc["announcements"].([]map[string]any); ok && len(announcements) > 0 {
		b.WriteString("## 公告\n\n")
		for _, item := range announcements {
			fmt.Fprintf(&b, "### %s\n\n%s\n\n发布于 %s", item["title"], item["body"], item["created_at"])
			if item["updated_at"] != item["created_at"] {
				fmt.Fprintf(&b, "，更新于 %s", item["updated_at"])
			}
			b.WriteString("\n\n")
		}
	}

	b.WriteString("## 认证方式\n\n")
	fmt.Fprintf(&b, "- 类型：%s\n", auth["type"])
	fmt.Fprintf(&b, "- 请求头：`%s`\n", auth["header"])
	fmt.Fprintf(&b, "- 获取方式：%s\n", auth["how_to_obtain"])
	b.WriteString("\n使用规则：\n\n")
	for _, rule := range auth["rules"].([]string) {
		fmt.Fprintf(&b, "- %s\n", rule)
	}

	b.WriteString("\n## 通用约定\n\n")
	fmt.Fprintf(&b, "- 错误响应 shape：`{\"detail\": \"人类可读的错误信息\"}`\n")
	fmt.Fprintf(&b, "- 调度时区：%s\n", conventions["timezone"])
	for _, key := range []string{"date_semantics", "timestamp_format", "cache_control", "data_boundary"} {
		fmt.Fprintf(&b, "- %s\n", conventions[key])
	}

	b.WriteString("\n## 能力清单\n\n")
	for _, capability := range s.agentCaps {
		fmt.Fprintf(&b, "### %s（%s）\n\n", capability.Name, capability.ID)
		fmt.Fprintf(&b, "`%s %s` —— 认证：%s\n\n", capability.Method, capability.Path, capability.Auth)
		b.WriteString(capability.Summary + "\n")
		if len(capability.Params) > 0 {
			b.WriteString("\n查询参数：\n\n")
			for _, param := range capability.Params {
				required := "可选"
				if param.Required {
					required = "必填"
				}
				line := fmt.Sprintf("- `%s`（%s）", param.Name, required)
				if param.Default != "" {
					line += "，默认：" + param.Default
				}
				line += "：" + param.Description
				b.WriteString(line + "\n")
			}
		}
		if capability.Success.Shape != "" {
			fmt.Fprintf(&b, "\n成功响应：HTTP %d，shape `%s`\n", capability.Success.Status, capability.Success.Shape)
		}
		if len(capability.Errors) > 0 {
			b.WriteString("\n错误：\n\n")
			for _, failure := range capability.Errors {
				fmt.Fprintf(&b, "- %d：%s\n", failure.Status, failure.When)
			}
		}
		if len(capability.Examples) > 0 {
			b.WriteString("\n示例：\n\n")
			for _, example := range capability.Examples {
				fmt.Fprintf(&b, "%s：\n\n```bash\n%s\n```\n\n", example.Title, example.Command)
			}
		}
		if len(capability.Notes) > 0 {
			b.WriteString("边界与注意：\n\n")
			for _, note := range capability.Notes {
				fmt.Fprintf(&b, "- %s\n", note)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}
