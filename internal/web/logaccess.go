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

func auditPrivilegedLogOut(row store.AuditLog) map[string]any {
	out := auditLogOut(row)
	out["detail_privileged"] = jsonMap(row.DetailJSONPrivileged, map[string]any{})
	return out
}

func notificationLogOut(row store.NotificationEvent, names map[int64]string) map[string]any {
	return map[string]any{"id": row.ID, "account_id": nullableInt64(row.AccountID), "account_display_name": names[row.AccountID], "event_type": row.EventType, "recipient": row.Recipient, "status": row.Status, "error_message_safe": nullable(row.ErrorMessageSafe), "not_before": nullable(row.NotBefore), "processed_at": nullable(row.ProcessedAt), "created_at": row.CreatedAt}
}

func scheduleJobLogOut(row store.ScheduleJob, names map[int64]string) map[string]any {
	var slot any
	if row.SlotValid {
		slot = row.SlotIndex
	}
	mode := row.ScheduleMode
	if mode == "" {
		mode = "legacy"
	}
	experiment := map[string]any{"mode": mode}
	if mode == "egress_gap_v1" {
		experiment["group_type"] = nullable(row.EgressGroupType)
		experiment["group_key"] = nullable(row.EgressGroupKey)
		experiment["scope"] = nullable(row.EgressScope)
		experiment["position"] = row.EgressGroupPosition
		experiment["gap_minutes"] = row.EgressGapMinutes
		experiment["jitter_seconds"] = row.EgressJitterSeconds
	}
	if row.EgressCensoredReason != "" {
		experiment["censored_reason"] = row.EgressCensoredReason
	}
	out := map[string]any{"id": row.ID, "job_date": row.JobDate, "wave": row.Wave, "account_id": row.AccountID, "account_display_name": names[row.AccountID], "slot_index": slot, "scheduled_at": row.ScheduledAt, "status": row.Status, "run_id": nullableInt64(row.RunID), "parent_job_id": nullableInt64(row.ParentJobID), "result_status": nullable(row.ResultStatus), "result_error_type": nullable(row.ResultErrorType), "created_at": row.CreatedAt, "updated_at": row.UpdatedAt}
	out["egress_experiment"] = experiment
	return out
}

func loginSessionLogOut(row store.LoginSession) map[string]any {
	return map[string]any{"id": row.ID, "flow": row.Flow, "status": row.Status, "display_name": row.DisplayName, "created_by": row.CreatedBy, "bind_account_id": nullableInt64(row.BindAccountID), "result_account_id": nullableInt64(row.ResultAccountID), "error_message_safe": nullable(row.ErrorMessageSafe), "created_at": row.CreatedAt, "expires_at": nullable(row.ExpiresAt)}
}

// pluginDiagnosticLogOut 只暴露 runtime_error 与 stderr 摘录等窄诊断子集；
// raw transcript 由单独的 plugin_debug_transcripts 高风险显式授权类型提供，凭据秘密仍在输出前脱敏。
func pluginDiagnosticLogOut(row store.RunPluginDebug) map[string]any {
	return map[string]any{"id": row.ID, "run_id": row.RunID, "kind": row.Kind, "plugin_id": row.PluginID, "version": row.Version, "sha256": row.SHA256, "status": row.Status, "runtime_error": nullable(row.RuntimeError), "stderr_safe": nullable(row.StderrSafe), "created_at": row.CreatedAt}
}

func logTypeSupportsRunID(value string) bool {
	switch value {
	case "run_records", "plugin_diagnostics", "plugin_observations", "plugin_debug_transcripts":
		return true
	}
	return false
}

func truncateLogPage[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

func logPageOut(items []map[string]any, truncated bool) map[string]any {
	var nextBeforeID any
	if truncated && len(items) > 0 {
		nextBeforeID = items[len(items)-1]["id"]
	}
	return map[string]any{"count": len(items), "items": items, "truncated": truncated, "next_before_id": nextBeforeID}
}

func (s *Server) queryAuthorizedLogs(token store.LogAccessToken, types []string, fromUTC, toUTC string, limit int, runID int64, beforeID int64) (map[string]any, error) {
	results := map[string]any{}
	names := s.accountDisplayNames()
	queryLimit := limit + 1
	for _, logType := range types {
		items := []map[string]any{}
		truncated := false
		switch logType {
		case "run_records":
			rows, err := s.db.ListRunRecordsRangeForRun(queryLimit, fromUTC, toUTC, runID, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, runLogOut(row, names))
			}
		case "audit_logs":
			rows, err := s.db.ListAuditLogsRange(queryLimit, fromUTC, toUTC, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, auditLogOut(row))
			}
		case "audit_logs_privileged":
			rows, err := s.db.ListAuditLogsRange(queryLimit, fromUTC, toUTC, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, auditPrivilegedLogOut(row))
			}
		case "notification_events":
			rows, err := s.db.ListNotificationEventsRange(queryLimit, fromUTC, toUTC, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, notificationLogOut(row, names))
			}
		case "schedule_jobs":
			rows, err := s.db.ListScheduleJobsRange(queryLimit, fromUTC, toUTC, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, scheduleJobLogOut(row, names))
			}
		case "login_sessions":
			rows, err := s.db.ListLoginSessionsRange(queryLimit, fromUTC, toUTC, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, loginSessionLogOut(row))
			}
		case "plugin_diagnostics":
			rows, err := s.db.ListRunPluginDebugRangeForRun(queryLimit, fromUTC, toUTC, runID, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, pluginDiagnosticLogOut(row))
			}
		case "plugin_observations":
			rows, err := s.db.ListRunPluginDebugRangeForRun(queryLimit, fromUTC, toUTC, runID, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, pluginObservationLogOut(row))
			}
		case "plugin_debug_transcripts":
			rows, err := s.db.ListRunPluginDebugRangeForRun(queryLimit, fromUTC, toUTC, runID, beforeID)
			if err != nil {
				return nil, err
			}
			rows, truncated = truncateLogPage(rows, limit)
			for _, row := range rows {
				items = append(items, pluginDebugTranscriptLogOut(row))
			}
		}
		results[logType] = logPageOut(items, truncated)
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
	limitExplicit := false
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		limitExplicit = true
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || parsed < 1 || parsed > 500 {
			writeError(w, 422, "limit 必须在 1-500 之间")
			return
		}
		limit = parsed
	}
	runID := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("run_id")); raw != "" {
		parsed, convErr := strconv.ParseInt(raw, 10, 64)
		if convErr != nil || parsed < 1 {
			writeError(w, 422, "run_id 必须是正整数")
			return
		}
		runID = parsed
		for _, logType := range types {
			if !logTypeSupportsRunID(logType) {
				writeError(w, 422, "run_id 只支持 run_records 与插件诊断/观测类日志")
				return
			}
		}
	}
	beforeID := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("before_id")); raw != "" {
		parsed, convErr := strconv.ParseInt(raw, 10, 64)
		if convErr != nil || parsed < 1 {
			writeError(w, 422, "before_id 必须是正整数")
			return
		}
		rawTypes := strings.TrimSpace(r.URL.Query().Get("types"))
		if rawTypes == "" {
			rawTypes = strings.TrimSpace(r.URL.Query().Get("type"))
		}
		if strings.EqualFold(rawTypes, "all") || len(types) != 1 {
			writeError(w, 422, "before_id 只能与显式单一日志类型组合")
			return
		}
		beforeID = parsed
	}
	hasDebugTranscripts := false
	for _, logType := range types {
		if logType == "plugin_debug_transcripts" {
			hasDebugTranscripts = true
			break
		}
	}
	if hasDebugTranscripts && limit > 20 {
		if !limitExplicit {
			limit = 20
		} else {
			writeError(w, 422, "包含 plugin_debug_transcripts 时 limit 必须在 1-20 之间；建议用 run_id 精确查询")
			return
		}
	}
	token, err = s.db.ConsumeLogAccessToken(sec.HashLogAccessToken(plain), auth.ClientIP(r))
	if err != nil {
		writeError(w, 401, "token 无效或已失效")
		return
	}
	fromUTC, toUTC := s.logDatesUTC(from, to)
	results, err := s.queryAuthorizedLogs(token, types, fromUTC, toUTC, limit, runID, beforeID)
	if err != nil {
		writeError(w, 500, "日志查询失败")
		return
	}
	detail := map[string]any{"types": types, "date_from": from, "date_to": to, "limit": limit, "run_id": runID, "before_id": beforeID}
	encodedDetail, _ := json.Marshal(detail)
	_ = s.db.Audit("agent:"+token.TokenPrefix, "log_access.query", "log_access_token", fmtInt(token.ID), auth.ClientIP(r), string(encodedDetail))
	writeJSON(w, 200, map[string]any{
		"generated_at": store.Now(),
		"timezone":     s.cfg.ScheduleTimezone,
		"date_from":    nullable(from),
		"date_to":      nullable(to),
		"limit":        limit,
		"run_id":       nullableInt64(runID),
		"before_id":    nullableInt64(beforeID),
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
	typeList := strings.Join(store.LogAccessTypes, "、")
	return agentCapability{
		ID:      "logs.query",
		Name:    "只读日志查询",
		Summary: "在 token 授权范围内只读查询结构化运营日志、插件运维投影和显式授权的插件调试 transcript。",
		Method:  http.MethodGet,
		Path:    "/api/agent/logs",
		Auth:    "bearer_token",
		Params: []agentParamDoc{
			{Name: "types", Required: false, Default: "该 token 授权的全部类型", Description: "逗号分隔的日志类型列表；all 与省略等价。可选值：" + typeList + "。包含未知类型或超出 token 授权范围的类型时整个请求返回 403，不消耗使用次数。"},
			{Name: "date_from / date_to", Required: false, Default: "token 自身的日期范围；token 允许全部日期时不过滤", Description: "必须同时提供或同时省略，格式 YYYY-MM-DD，起止日期均为闭区间，按服务调度时区解释。请求范围超出 token 授权日期范围返回 403，不消耗使用次数。"},
			{Name: "run_id", Required: false, Default: "不按 run 过滤", Description: "正整数 run id；只支持 run_records、plugin_diagnostics、plugin_observations、plugin_debug_transcripts。用于精确复查某个 run 的写证据或调试 transcript。"},
			{Name: "before_id", Required: false, Default: "从最新记录开始", Description: "正整数游标；只返回 id 小于该值的记录。只能与解析后的单一日志类型组合；与多类型、types=all 或授权多类型 token 的省略默认展开组合时返回 422，且不消耗使用次数。"},
			{Name: "limit", Required: false, Default: "100；包含 plugin_debug_transcripts 且未显式指定时为 20", Description: "每种日志类型最多返回的条数，通常必须介于 1-500；包含 plugin_debug_transcripts 时显式 limit 必须在 1-20 之间，避免单次返回过多大 transcript。"},
		},
		Success: agentSuccessDoc{Status: 200, Shape: "{generated_at, timezone, date_from, date_to, limit, run_id, before_id, token:{id,name,token_prefix,expires_at,usage_limit,unlimited,use_count,log_types}, results:{<type>:{count, items, truncated, next_before_id}}}"},
		Errors: []agentErrorDoc{
			{Status: 401, When: "缺少 Bearer token，或 token 无效、过期、已撤销、使用次数已用尽"},
			{Status: 403, When: "请求日志类型未知或超出 token 授权范围，或日期范围无效/超出 token 授权范围"},
			{Status: 422, When: "limit/run_id/before_id 参数非法，run_id 用于不支持的日志类型，或 before_id 与多类型/all/默认多类型展开组合"},
			{Status: 405, When: "使用了非 GET 方法"},
		},
		Examples: []agentExampleDoc{
			{Title: "查询授权范围内全部类型的最近记录", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs\""},
			{Title: "查询某天签到运行与插件观测投影", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs?types=run_records,plugin_observations&date_from=2026-12-13&date_to=2026-12-13&limit=100\""},
			{Title: "精确复查一个 run 的原始插件调试 transcript", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs?types=plugin_debug_transcripts&run_id=84\""},
			{Title: "复查通知设置公开地址的规范化前后值", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs?types=audit_logs_privileged&date_from=2026-12-21&date_to=2026-12-21\""},
			{Title: "按游标翻下一页审计日志", Command: "curl -H \"Authorization: Bearer <token>\" \"https://<部署域名>/api/agent/logs?types=audit_logs&limit=100&before_id=<上一页 next_before_id>\""},
		},
		Notes: []string{
			"参数校验通过后、执行查询前会先原子消耗一次使用次数；即使后续数据库查询失败，一次性 token 也可能已被消耗。请先确认参数合法再发起请求。类型、日期、limit/run_id/before_id 等前置校验失败不消耗次数。",
			"results.<type> 统一包含 count、items、truncated、next_before_id。记录按 id 降序排列；truncated=true 时用 next_before_id 作为下一次 before_id 继续翻页，语义是 id<cursor，因此不会重复上一页最后一行。truncated=false 时 next_before_id 为 null。id 只保证单调分页顺序，不保证连续。before_id 只能用于单一日志类型；多类型请求不加 before_id 时，各类型仍有各自独立的 truncated/next_before_id。",
			"schedule_jobs.items[].egress_experiment 是 additive 实验元数据对象：legacy 行至少含 mode='legacy'；egress_gap_v1 行含 group_type/group_key/scope/position/gap_minutes/jitter_seconds；如适用另含 censored_reason。这里只输出加盐 surrogate key，绝不输出口组标签原文、代理 endpoint、用户名或密码。",
			"一次性 token（usage_limit=1）只能成功查询一次；日常查询建议省略 types 一次拿全授权范围，包含 plugin_debug_transcripts 时优先用 run_id 精确复查，避免浪费次数。",
			"该接口只覆盖 SQLite 中的结构化运营记录，不包含服务器 stdout/systemd journal。",
			"audit_logs_privileged 是管理员显式授权的高权限审计详情类型：与普通 audit_logs 返回同一批审计行，但额外输出 detail_privileged；当前只用于白名单非秘密配置原值（现阶段为 public_base_url 的规范化前后值），用于排查配置错写。Cookie/SToken/LToken/ticket/云游戏 token/SMTP 密码/加密密钥/日志 token 等秘密不得进入该字段。items[] 形状在 audit_logs 基础上增加 detail_privileged。",
			"plugin_diagnostics 按运行暴露插件诊断子集：status、runtime_error、stderr_safe 摘录；不含 transcript。",
			"plugin_observations 是日常运维/归因投影：从 transcript 派生插件日志、capability 摘要、device/fp 存在性、challenge/mission 白名单事实和 signin_evidence；不包含上游 body 原文、请求/响应头原文、设备 ID/fp 原值或 gt/challenge 原值。",
			"plugin_observations.items[] 形状：{id,run_id,kind,plugin_id,version,sha256,status,created_at,projector_version,transcript:{present,parse_error,truncated_entries,entry_count},logs[],logs_truncated,capability_calls[],device_observations,signin_evidence,challenge_observations?,mission_observations?}。logs 最多 80 条/8000 rune。",
			"capability_calls[] 只保留 method/host/path/有限 query(gids,forum_id)/http_status/retcode/message/error/aigis_header_present/device_id_present/device_id_shape/device_fp_present/truncated/facts，不保留完整 URL query、headers 或 body。",
			"plugin_debug_transcripts 是管理员显式授权的高风险开发调试类型：返回已存储 transcript 原始 entries，可能包含上游 body、设备 ID/fp、gt/challenge 和账号相关内容；Cookie/SToken/LToken/ticket/云游戏 token 等凭据秘密仍会在输出前 redacted；不含秘密值的 {{$secret:...}} 引用占位符会保留以便判断注入形状。items[] 形状：{id,run_id,kind,plugin_id,version,sha256,status,runtime_error,stderr_safe,created_at,transcript_bytes,transcript}.",
			"signin_evidence.overall 枚举：write_confirmed=预查未签→signIn retcode 0→回读已签；write_accepted=signIn retcode 0 但无完整回读；already_signed=预查已签或 retcode 1008；already_signed_inferred=任务状态间接推断已签；captcha=1034/aigis/403/429 证据；no_write_attempt=未提交写；write_rejected=其他 retcode 拒绝；credential_expired=retcode -100 凭据失效；mixed=多板块混合；unknown=证据不足或证据矛盾；not_applicable=非 bbs kind。",
			"signin_evidence.forums[] 按 gids 给出 classification/confidence/write_attempt_count/evidence{precheck_is_signed,signin_retcode,readback_is_signed,signin_call_seq}；confidence 表示投影证据强度，不代表米哈游服务端保证。",
			"判断真假绿时不要把 run.status=success 当作写通过证据；优先使用 signin_evidence，再用 plugin_debug_transcripts 复核异常或 unknown 样本。",
			"插件运行失败同时会写一行脱敏日志到服务 stdout（journalctl 可见），格式：插件运行失败 run=<id> kind=<kind> plugin=<id>@<version> runtime_error=<原因>。",
		},
		handler: s.agentLogs,
	}
}
