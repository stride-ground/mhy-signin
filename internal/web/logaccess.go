package web

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type logAccessTokenCreateIn struct {
	Name           string   `json:"name"`
	ExpiresInHours int      `json:"expires_in_hours"`
	UsageLimit     *int     `json:"usage_limit"`
	LogTypes       []string `json:"log_types"`
	DateFrom       string   `json:"date_from"`
	DateTo         string   `json:"date_to"`
}

func validLogDate(value string) bool {
	if value == "" {
		return false
	}
	_, err := time.ParseInLocation("2006-01-02", value, time.UTC)
	return err == nil
}

func logAccessTokenOut(t store.LogAccessToken) map[string]any {
	return map[string]any{
		"id":           t.ID,
		"name":         t.Name,
		"token_prefix": t.TokenPrefix,
		"created_by":   t.CreatedBy,
		"created_at":   t.CreatedAt,
		"expires_at":   t.ExpiresAt,
		"usage_limit":  t.UsageLimit,
		"unlimited":    t.UsageLimit == 0,
		"use_count":    t.UseCount,
		"last_used_at": nullable(t.LastUsedAt),
		"last_used_ip": nullable(t.LastUsedIP),
		"revoked_at":   nullable(t.RevokedAt),
		"log_types":    t.LogTypes,
		"date_from":    nullable(t.DateFrom),
		"date_to":      nullable(t.DateTo),
	}
}

func (s *Server) adminLogAccessTokens(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/admin/log-access-tokens" {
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
		tokens, err := s.db.ListLogAccessTokens()
		if err != nil {
			writeError(w, 500, "日志访问令牌读取失败")
			return
		}
		out := []map[string]any{}
		for _, token := range tokens {
			out = append(out, logAccessTokenOut(token))
		}
		writeJSON(w, 200, out)
	case http.MethodPost:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in logAccessTokenCreateIn
		if decodeJSON(r, &in) != nil {
			writeError(w, 422, "请求格式不正确")
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len([]rune(name)) > 80 {
			writeError(w, 422, "name 必须为 1-80 个字符")
			return
		}
		if in.ExpiresInHours < 1 || int64(in.ExpiresInHours) > math.MaxInt64/int64(time.Hour) {
			writeError(w, 422, "expires_in_hours 必须至少为 1 小时")
			return
		}
		if in.UsageLimit == nil || *in.UsageLimit < 0 {
			writeError(w, 422, "usage_limit 必须显式提供；0 表示有效期内不限次数，1 表示一次性")
			return
		}
		logTypes, invalid := store.NormalizeLogAccessTypes(in.LogTypes)
		if len(invalid) > 0 {
			writeError(w, 422, "存在未知日志类型")
			return
		}
		if len(logTypes) == 0 {
			writeError(w, 422, "至少选择一种日志类型")
			return
		}
		if (in.DateFrom == "") != (in.DateTo == "") {
			writeError(w, 422, "date_from 和 date_to 必须同时提供，或同时留空表示全部日期")
			return
		}
		if in.DateFrom != "" {
			if !validLogDate(in.DateFrom) || !validLogDate(in.DateTo) || in.DateFrom > in.DateTo {
				writeError(w, 422, "日期范围必须是 YYYY-MM-DD 且 date_from 不晚于 date_to")
				return
			}
		}
		plain, hash, prefix, err := sec.NewLogAccessToken()
		if err != nil {
			writeError(w, 500, "令牌生成失败")
			return
		}
		expiresAt := store.FormatTime(time.Now().Add(time.Duration(in.ExpiresInHours) * time.Hour))
		encodedTypes, _ := json.Marshal(logTypes)
		token, err := s.db.CreateLogAccessToken(store.LogAccessToken{Name: name, TokenHash: hash, TokenPrefix: prefix, CreatedBy: sess.Username, ExpiresAt: expiresAt, UsageLimit: *in.UsageLimit, LogTypesJSON: string(encodedTypes), DateFrom: in.DateFrom, DateTo: in.DateTo})
		if err != nil {
			writeError(w, 500, "令牌保存失败")
			return
		}
		s.audit(sess, r, "log_access_token.create", "log_access_token", fmtInt(token.ID), map[string]any{"name": token.Name, "expires_at": token.ExpiresAt, "usage_limit": token.UsageLimit, "log_types": token.LogTypes, "date_from": token.DateFrom, "date_to": token.DateTo})
		out := logAccessTokenOut(token)
		out["token"] = plain
		writeJSON(w, 201, out)
	default:
		writeError(w, 405, "method not allowed")
	}
}

func (s *Server) adminLogAccessTokenSubroutes(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/revoke") {
		writeError(w, 404, "not found")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id := idAt(r.URL.Path, "/api/admin/log-access-tokens/")
	if id == 0 {
		writeError(w, 404, "令牌不存在")
		return
	}
	token, err := s.db.RevokeLogAccessToken(id)
	if err != nil {
		writeError(w, 404, "令牌不存在")
		return
	}
	s.audit(sess, r, "log_access_token.revoke", "log_access_token", fmtInt(id), map[string]any{"name": token.Name})
	writeJSON(w, 200, logAccessTokenOut(token))
}

func bearerLogToken(r *http.Request) string {
	parts := strings.Fields(strings.TrimSpace(r.Header.Get("Authorization")))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

func tokenAllowsType(token store.LogAccessToken, value string) bool {
	for _, item := range token.LogTypes {
		if item == value {
			return true
		}
	}
	return false
}

func requestedLogTypes(r *http.Request, token store.LogAccessToken) ([]string, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("types"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("type"))
	}
	if raw == "" || raw == "all" {
		out := append([]string(nil), token.LogTypes...)
		return out, len(out) > 0
	}
	requested := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !store.ValidLogAccessType(part) || !tokenAllowsType(token, part) {
			return nil, false
		}
		requested[part] = true
	}
	out := []string{}
	for _, item := range store.LogAccessTypes {
		if requested[item] {
			out = append(out, item)
		}
	}
	return out, len(out) > 0
}

func effectiveLogDates(r *http.Request, token store.LogAccessToken) (string, string, bool) {
	from := strings.TrimSpace(r.URL.Query().Get("date_from"))
	to := strings.TrimSpace(r.URL.Query().Get("date_to"))
	if (from == "") != (to == "") {
		return "", "", false
	}
	if from == "" {
		from = token.DateFrom
		to = token.DateTo
	}
	if from == "" && to == "" {
		return "", "", true
	}
	if !validLogDate(from) || !validLogDate(to) || from > to {
		return "", "", false
	}
	if token.DateFrom != "" && (from < token.DateFrom || to > token.DateTo) {
		return "", "", false
	}
	return from, to, true
}

func (s *Server) logDatesUTC(from, to string) (string, string) {
	loc, err := time.LoadLocation(s.cfg.ScheduleTimezone)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	fromUTC := ""
	toUTC := ""
	if from != "" {
		start, _ := time.ParseInLocation("2006-01-02", from, loc)
		fromUTC = start.UTC().Format("2006-01-02 15:04:05")
	}
	if to != "" {
		end, _ := time.ParseInLocation("2006-01-02", to, loc)
		toUTC = end.AddDate(0, 0, 1).UTC().Format("2006-01-02 15:04:05")
	}
	return fromUTC, toUTC
}

func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func (s *Server) accountDisplayNames() map[int64]string {
	out := map[int64]string{}
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		return out
	}
	for _, account := range accounts {
		out[account.ID] = account.DisplayName
	}
	return out
}

func runLogOut(run store.RunRecord, names map[int64]string) map[string]any {
	return map[string]any{"id": run.ID, "account_id": run.AccountID, "account_display_name": names[run.AccountID], "status": run.Status, "summary": jsonMap(run.SummaryJSON, map[string]any{}), "error_type": nullable(run.ErrorType), "error_message_safe": nullable(run.ErrorMessageSafe), "output_tail_safe": run.OutputTailSafe, "started_at": run.StartedAt, "finished_at": nullable(run.FinishedAt), "duration_ms": nullableInt(run.DurationMS), "trigger_type": run.TriggerType}
}

func auditLogOut(row store.AuditLog) map[string]any {
	return map[string]any{"id": row.ID, "actor": row.Actor, "action": row.Action, "target_type": row.TargetType, "target_id": row.TargetID, "ip": row.IP, "created_at": row.CreatedAt, "detail": jsonMap(row.DetailJSONSafe, map[string]any{})}
}

func notificationLogOut(row store.NotificationEvent, names map[int64]string) map[string]any {
	return map[string]any{"id": row.ID, "account_id": nullableInt64(row.AccountID), "account_display_name": names[row.AccountID], "event_type": row.EventType, "recipient": row.Recipient, "status": row.Status, "error_message_safe": nullable(row.ErrorMessageSafe), "not_before": nullable(row.NotBefore), "processed_at": nullable(row.ProcessedAt), "created_at": row.CreatedAt}
}

func scheduleJobLogOut(row store.ScheduleJob, names map[int64]string) map[string]any {
	var slot any
	if row.SlotValid {
		slot = row.SlotIndex
	}
	return map[string]any{"id": row.ID, "job_date": row.JobDate, "wave": row.Wave, "account_id": row.AccountID, "account_display_name": names[row.AccountID], "slot_index": slot, "scheduled_at": row.ScheduledAt, "status": row.Status, "run_id": nullableInt64(row.RunID), "parent_job_id": nullableInt64(row.ParentJobID), "result_status": nullable(row.ResultStatus), "result_error_type": nullable(row.ResultErrorType), "created_at": row.CreatedAt, "updated_at": row.UpdatedAt}
}

func loginSessionLogOut(row store.LoginSession) map[string]any {
	return map[string]any{"id": row.ID, "flow": row.Flow, "status": row.Status, "display_name": row.DisplayName, "created_by": row.CreatedBy, "bind_account_id": nullableInt64(row.BindAccountID), "result_account_id": nullableInt64(row.ResultAccountID), "error_message_safe": nullable(row.ErrorMessageSafe), "created_at": row.CreatedAt, "expires_at": nullable(row.ExpiresAt)}
}

// pluginDiagnosticLogOut 只暴露脱敏诊断子集：runtime_error 与 stderr 摘录
// 在写入前已对账号秘密脱敏；transcript（含上游响应 body）不进入 agent 通道，
// 仍仅限管理员 WebUI。
func pluginDiagnosticLogOut(row store.RunPluginDebug) map[string]any {
	return map[string]any{"id": row.ID, "run_id": row.RunID, "kind": row.Kind, "plugin_id": row.PluginID, "version": row.Version, "sha256": row.SHA256, "status": row.Status, "runtime_error": nullable(row.RuntimeError), "stderr_safe": nullable(row.StderrSafe), "created_at": row.CreatedAt}
}

func (s *Server) queryAuthorizedLogs(token store.LogAccessToken, types []string, fromUTC, toUTC string, limit int) (map[string]any, error) {
	results := map[string]any{}
	names := s.accountDisplayNames()
	for _, logType := range types {
		items := []map[string]any{}
		switch logType {
		case "run_records":
			rows, err := s.db.ListRunRecordsRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, runLogOut(row, names))
			}
		case "audit_logs":
			rows, err := s.db.ListAuditLogsRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, auditLogOut(row))
			}
		case "notification_events":
			rows, err := s.db.ListNotificationEventsRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, notificationLogOut(row, names))
			}
		case "schedule_jobs":
			rows, err := s.db.ListScheduleJobsRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, scheduleJobLogOut(row, names))
			}
		case "login_sessions":
			rows, err := s.db.ListLoginSessionsRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, loginSessionLogOut(row))
			}
		case "plugin_diagnostics":
			rows, err := s.db.ListRunPluginDebugRange(limit, fromUTC, toUTC)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				items = append(items, pluginDiagnosticLogOut(row))
			}
		}
		results[logType] = map[string]any{"count": len(items), "items": items}
	}
	return results, nil
}

func (s *Server) agentLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	plain := bearerLogToken(r)
	if plain == "" {
		writeError(w, 401, "缺少 Bearer token")
		return
	}
	token, err := s.db.GetLogAccessTokenByHash(sec.HashLogAccessToken(plain))
	if err != nil {
		writeError(w, 401, "token 无效或已失效")
		return
	}
	types, ok := requestedLogTypes(r, token)
	if !ok {
		writeError(w, 403, "请求日志类型未知或超出 token 授权范围")
		return
	}
	from, to, ok := effectiveLogDates(r, token)
	if !ok {
		writeError(w, 403, "请求日期范围无效或超出 token 授权范围")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || parsed < 1 || parsed > 500 {
			writeError(w, 422, "limit 必须在 1-500 之间")
			return
		}
		limit = parsed
	}
	token, err = s.db.ConsumeLogAccessToken(sec.HashLogAccessToken(plain), auth.ClientIP(r))
	if err != nil {
		writeError(w, 401, "token 无效或已失效")
		return
	}
	fromUTC, toUTC := s.logDatesUTC(from, to)
	results, err := s.queryAuthorizedLogs(token, types, fromUTC, toUTC, limit)
	if err != nil {
		writeError(w, 500, "日志查询失败")
		return
	}
	detail := map[string]any{"types": types, "date_from": from, "date_to": to, "limit": limit}
	encodedDetail, _ := json.Marshal(detail)
	_ = s.db.Audit("agent:"+token.TokenPrefix, "log_access.query", "log_access_token", fmtInt(token.ID), auth.ClientIP(r), string(encodedDetail))
	writeJSON(w, 200, map[string]any{
		"generated_at": store.Now(),
		"timezone":     s.cfg.ScheduleTimezone,
		"date_from":    nullable(from),
		"date_to":      nullable(to),
		"limit":        limit,
		"token": map[string]any{
			"id":           token.ID,
			"name":         token.Name,
			"token_prefix": token.TokenPrefix,
			"expires_at":   token.ExpiresAt,
			"usage_limit":  token.UsageLimit,
			"unlimited":    token.UsageLimit == 0,
			"use_count":    token.UseCount,
			"log_types":    token.LogTypes,
		},
		"results": results,
	})
}

func (s *Server) logsQueryCapability() agentCapability {
	return agentCapability{
		ID:      "logs.query",
		Name:    "只读日志查询",
		Summary: "在 token 授权范围内只读查询结构化运营日志：签到运行记录、用户行为审计、通知发送记录、调度任务记录、脱敏扫码会话状态、插件运行诊断。",
		Method:  http.MethodGet,
		Path:    "/api/agent/logs",
		Auth:    "bearer_token",
		Params: []agentParamDoc{
			{Name: "types", Required: false, Default: "该 token 授权的全部类型", Description: "逗号分隔的日志类型列表；all 与省略等价。可选值：run_records、audit_logs、notification_events、schedule_jobs、login_sessions、plugin_diagnostics。包含未知类型或超出 token 授权范围的类型时整个请求返回 403，不消耗使用次数。"},
			{Name: "date_from / date_to", Required: false, Default: "token 自身的日期范围；token 允许全部日期时不过滤", Description: "必须同时提供或同时省略，格式 YYYY-MM-DD，起止日期均为闭区间，按服务调度时区解释。请求范围超出 token 授权日期范围返回 403，不消耗使用次数。"},
			{Name: "limit", Required: false, Default: "100", Description: "每种日志类型最多返回的条数，必须介于 1-500；超出范围返回 422，不消耗使用次数。"},
		},
		Success: agentSuccessDoc{Status: 200, Shape: "{generated_at, timezone, date_from, date_to, limit, token:{id,name,token_prefix,expires_at,usage_limit,unlimited,use_count,log_types}, results:{<type>:{count, items}}}"},
		Errors: []agentErrorDoc{
			{Status: 401, When: "缺少 Bearer token，或 token 无效、过期、已撤销、使用次数已用尽"},
			{Status: 403, When: "请求日志类型未知或超出 token 授权范围，或日期范围无效/超出 token 授权范围"},
			{Status: 422, When: "limit 不在 1-500 之间"},
			{Status: 405, When: "使用了非 GET 方法"},
		},
		Examples: []agentExampleDoc{
			{Title: "查询授权范围内全部类型的最近 100 条", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs\""},
			{Title: "只查签到运行记录并指定日期范围", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs?types=run_records&date_from=2026-12-01&date_to=2026-12-09&limit=200\""},
		},
		Notes: []string{
			"参数校验通过后、执行查询前会先原子消耗一次使用次数；即使后续数据库查询失败，一次性 token 也可能已被消耗。请先确认参数合法再发起请求。",
			"一次性 token（usage_limit=1）只能成功查询一次；建议省略 types 一次拿全授权范围，避免浪费次数。",
			"响应只包含脱敏后的结构化记录；凭据明文/密文、通知邮件正文、扫码 ticket/二维码、设备 ID 不会出现在响应中，不要尝试索取。",
			"该接口只覆盖 SQLite 中的结构化运营记录，不包含服务器 stdout/systemd journal。",
			"plugin_diagnostics 按运行暴露插件诊断子集：status、runtime_error（宿主侧失败直接原因，如 start plugin/plugin exited without result/write capability response 等）、stderr_safe 摘录；均已在写入前脱敏。transcript 中的上游响应 body 不进入 agent 通道，仅限管理员 WebUI。排查插件失败时应优先用 run_records 定位失败 run，再用 plugin_diagnostics 按时间范围取对应诊断。",
			"插件运行失败同时会写一行脱敏日志到服务 stdout（journalctl 可见），格式：插件运行失败 run=<id> kind=<kind> plugin=<id>@<version> runtime_error=<原因>。",
		},
		handler: s.agentLogs,
	}
}
