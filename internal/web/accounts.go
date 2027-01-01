package web

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/importer"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func encryptOpt(box *sec.SecretBox, v *string) (string, bool) {
	if v == nil {
		return "", false
	}
	enc, err := box.EncryptSecret(*v)
	if err != nil {
		return "", false
	}
	return enc, true
}
func decryptBox(box *sec.SecretBox, v string) string {
	if v == "" {
		return ""
	}
	out, err := box.DecryptSecret(v)
	if err != nil {
		return ""
	}
	return out
}
func jsonMarshal(v any) string { b, _ := json.Marshal(v); return string(b) }

func cloudKeys(encJSON string, box *sec.SecretBox) map[string]string {
	out := map[string]string{}
	plain := decryptBox(box, encJSON)
	if plain != "" {
		_ = json.Unmarshal([]byte(plain), &out)
	}
	return out
}
func encryptCloud(box *sec.SecretBox, tokens map[string]string) string {
	clean := map[string]string{}
	for k, v := range tokens {
		if v != "" {
			clean[k] = v
		}
	}
	if len(clean) == 0 {
		return ""
	}
	enc, err := box.EncryptSecret(jsonMarshal(clean))
	if err != nil {
		return ""
	}
	return enc
}
func keyString(tokens map[string]string) string {
	keys := make([]string, 0, len(tokens))
	for k := range tokens {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

func accountOut(box *sec.SecretBox, a store.Account) map[string]any {
	keys := map[string]bool{}
	for _, k := range strings.Split(a.CloudTokenKeys, ",") {
		if k != "" {
			keys[k] = true
		}
	}
	return map[string]any{"id": a.ID, "display_name": a.DisplayName, "created_by": a.CreatedBy, "enabled": a.Enabled, "uid_masked": sec.MaskIdentifier(a.UID, 4), "stuid_masked": sec.MaskIdentifier(a.STUID, 4), "mid_masked": sec.MaskIdentifier(a.MID, 4), "has_cn_cookie": a.CNCookieEnc != "", "has_stoken": a.STokenEnc != "", "has_os_cookie": a.OSCookieEnc != "", "credential_schema": a.CredentialSchema, "reauth_required": a.ReauthRequired, "cloud_token_status": map[string]bool{"cn_genshin": keys["cn_genshin"], "cn_zzz": keys["cn_zzz"], "os_genshin": keys["os_genshin"]}, "device": jsonMap(a.DeviceJSON, DefaultDevice()), "task_config": jsonMap(a.TaskConfigJSON, DefaultTaskConfig()), "notify_email_enabled": a.NotifyEmailEnabled, "notify_email": a.NotifyEmail, "notify_on_failure": a.NotifyOnFailure, "notify_on_captcha": a.NotifyOnCaptcha, "notify_on_credential_expired": a.NotifyOnCredentialExpired, "notify_on_success": a.NotifyOnSuccess, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt, "last_run_at": nullable(a.LastRunAt), "last_status": nullable(a.LastStatus), "last_error_type": nullable(a.LastErrorType)}
}
func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func setIfPtrString(dst *string, v *string) {
	if v != nil {
		*dst = *v
	}
}
func applyCredentials(box *sec.SecretBox, a *store.Account, c *credentialsIn) error {
	if c == nil {
		return nil
	}
	for _, item := range []struct {
		in  *string
		out *string
	}{{c.CNCookie, &a.CNCookieEnc}, {c.SToken, &a.STokenEnc}, {c.OSCookie, &a.OSCookieEnc}} {
		if item.in != nil {
			enc, err := box.EncryptSecret(*item.in)
			if err != nil {
				return err
			}
			*item.out = enc
		}
	}
	setIfPtrString(&a.UID, c.UID)
	setIfPtrString(&a.STUID, c.STUID)
	setIfPtrString(&a.MID, c.MID)
	tokens := cloudKeys(a.CloudTokensEncJSON, box)
	changed := false
	for _, item := range []struct {
		in  *string
		key string
	}{{c.CloudGenshinCN, "cn_genshin"}, {c.CloudZZZCN, "cn_zzz"}, {c.CloudGenshinOS, "os_genshin"}} {
		if item.in != nil {
			changed = true
			if *item.in != "" {
				tokens[item.key] = *item.in
			} else {
				delete(tokens, item.key)
			}
		}
	}
	if changed {
		a.CloudTokensEncJSON = encryptCloud(box, tokens)
		a.CloudTokenKeys = keyString(tokens)
	}
	return nil
}

func displayNameTaken(db *store.DB, name string, exclude int64) bool {
	accounts, err := db.ListAccounts(false)
	if err != nil {
		return false
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, a := range accounts {
		if a.ID != exclude && strings.ToLower(strings.TrimSpace(a.DisplayName)) == want {
			return true
		}
	}
	return false
}

func displayNameTakenTx(tx *sql.Tx, name string, exclude int64) (bool, error) {
	accounts, err := store.ListAccountsTx(tx, false)
	if err != nil {
		return false, err
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, a := range accounts {
		if a.ID != exclude && strings.ToLower(strings.TrimSpace(a.DisplayName)) == want {
			return true, nil
		}
	}
	return false, nil
}

type taskResultWithIssue struct {
	signin.TaskResult
	IssueKey string `json:"issue_key,omitempty"`
}

func taskResultsWithIssues(tasks []signin.TaskResult, issueKeys map[string]string) []taskResultWithIssue {
	out := make([]taskResultWithIssue, 0, len(tasks))
	for _, task := range tasks {
		item := taskResultWithIssue{TaskResult: task}
		if task.Status == "failed" || task.Status == "partial" || task.Status == "captcha" || task.Status == "credential_expired" || task.Status == "reauth_required" {
			item.IssueKey = issueKeys[task.Key]
		}
		out = append(out, item)
	}
	return out
}

func (s *Server) accounts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/accounts" {
		writeError(w, 404, "not found")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		list, err := s.db.ListAccounts(false)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		out := []map[string]any{}
		for _, a := range list {
			item := s.accountOutWithSchema(a)
			if next := s.db.NextPendingScheduleAt(a.ID, store.Now()); next != "" {
				item["next_run_at"] = next
			}
			if run, err := s.db.LatestRunForAccount(a.ID); err == nil {
				tasks := signin.TaskResultsFromSummaryJSON(run.SummaryJSON)
				latest := map[string]any{"id": run.ID, "status": run.Status, "error_type": nullable(run.ErrorType), "finished_at": nullable(run.FinishedAt), "duration_ms": run.DurationMS, "trigger_type": run.TriggerType, "task_results": taskResultsWithIssues(tasks, runner.TaskIssueKeysFromSummaryJSON(run.SummaryJSON, tasks))}
				if network, ok := jsonMap(run.SummaryJSON, map[string]any{})["network"]; ok {
					latest["network"] = network
				}
				if sess.Role == "admin" {
					latest["impl"] = jsonMap(run.SummaryJSON, map[string]any{})["impl"]
				}
				var job store.ScheduleJob
				hasJob := false
				var retry store.ScheduleJob
				hasRetry := false
				retryScheduledAt := ""
				if found, err := s.db.GetScheduleJobByRunID(run.ID); err == nil {
					job = found
					hasJob = true
					latest["schedule_wave"] = job.Wave
					latest["schedule_status"] = job.Status
					if job.Wave == "first" {
						if foundRetry, err := s.db.LatestRetryJobForParent(job.ID); err == nil {
							retry = foundRetry
							hasRetry = true
							retryScheduledAt = retry.ScheduledAt
							latest["retry_status"] = retry.Status
							latest["retry_scheduled_at"] = retry.ScheduledAt
							latest["retry_run_id"] = retry.RunID
						}
					}
				}
				state := runGuidanceState(run, job, hasJob, retry, hasRetry)
				latest["guidance"] = buildRunGuidance(run, tasks, state, guidanceTemplateVars(retryScheduledAt, s.cfg.ScheduleTimezone))
				item["latest_run"] = latest
			}
			out = append(out, item)
		}
		writeJSON(w, 200, out)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.requireCSRF(w, r, sess) {
		return
	}
	writeError(w, 404, "not found")
}

func (s *Server) accountSubroutes(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/api/accounts/manual" {
		s.createAccount(w, r)
		return
	}
	if path == "/api/accounts/import-legacy" {
		s.importLegacy(w, r)
		return
	}
	id := idAt(path, "/api/accounts/")
	if id == 0 {
		writeError(w, 404, "not found")
		return
	}
	switch {
	case strings.HasSuffix(path, "/validate-credentials"):
		s.validateCredentials(w, r, id)
	case strings.HasSuffix(path, "/run"):
		s.runAccount(w, r, id)
	case strings.HasSuffix(path, "/runs"):
		s.accountRuns(w, r, id)
	case strings.HasSuffix(path, "/clear-reauth"):
		s.adminClearReauth(w, r, id)
	default:
		s.accountByID(w, r, id)
	}
}

func boolDef(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in accountCreateIn
	if decodeJSON(r, &in) != nil || strings.TrimSpace(in.DisplayName) == "" {
		writeError(w, 422, "请求格式不正确")
		return
	}
	if in.Device == nil {
		in.Device = DefaultDevice()
	}
	if in.TaskConfig == nil {
		in.TaskConfig = DefaultTaskConfig()
	}
	var created store.Account
	var proxyAssignments []store.AccountProxyAssignment
	_, err := s.applyGroupingMutation(time.Now(), func(tx *sql.Tx) error {
		taken, err := displayNameTakenTx(tx, in.DisplayName, 0)
		if err != nil {
			return err
		}
		if taken {
			return mutationConflictError{"同名账号已存在"}
		}
		proxyAssignments, err = validateAccountProxyInputsTx(tx, in.ProxyAssignments)
		if err != nil {
			return mutationInputError{err.Error()}
		}
		a := store.Account{DisplayName: strings.TrimSpace(in.DisplayName), CreatedBy: sess.Username, Enabled: boolDef(in.Enabled, true), DeviceJSON: jsonMarshal(in.Device), TaskConfigJSON: jsonMarshal(in.TaskConfig), NotifyEmailEnabled: boolDef(in.NotifyEmailEnabled, false), NotifyEmail: in.NotifyEmail, NotifyOnFailure: boolDef(in.NotifyOnFailure, true), NotifyOnCaptcha: boolDef(in.NotifyOnCaptcha, true), NotifyOnCredentialExpired: boolDef(in.NotifyOnCredentialExpired, true), NotifyOnSuccess: boolDef(in.NotifyOnSuccess, false)}
		if in.Credentials != nil {
			if err := applyCredentials(s.box, &a, in.Credentials); err != nil {
				return errors.New("凭据加密失败")
			}
		}
		id, err := store.InsertAccountTx(tx, a)
		if err != nil {
			return err
		}
		if len(proxyAssignments) > 0 {
			if err := store.SaveAccountProxyAssignmentsTx(tx, id, proxyAssignments); err != nil {
				return err
			}
		}
		created, err = store.GetAccountTx(tx, id)
		return err
	})
	if err != nil {
		var inputErr mutationInputError
		var conflictErr mutationConflictError
		switch {
		case errors.As(err, &inputErr):
			writeError(w, 422, inputErr.Error())
		case errors.As(err, &conflictErr):
			writeError(w, 409, conflictErr.Error())
		case isGroupingCapacityError(err):
			writeError(w, 409, "该出口组已满，请联系管理员调整")
		default:
			writeError(w, 500, err.Error())
		}
		return
	}
	auditDetail := map[string]any{"display_name": created.DisplayName}
	if len(proxyAssignments) > 0 {
		auditDetail["proxy_assignments"] = proxyAssignmentAuditDetail(proxyAssignments)
	}
	s.audit(sess, r, "account.create", "account", jsonNumber(created.ID), auditDetail)
	writeJSON(w, 201, s.accountOutWithSchema(created))
}
func fmtInt(v int64) string     { return strconv.FormatInt(v, 10) }
func jsonNumber(v int64) string { return fmtInt(v) }

func (s *Server) accountByID(w http.ResponseWriter, r *http.Request, id int64) {
	sess, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	a, err := s.db.GetAccount(id)
	if err != nil {
		writeError(w, 404, "账号不存在")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, s.accountOutWithSchema(a))
	case http.MethodPatch:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in accountPatchIn
		if decodeJSON(r, &in) != nil {
			writeError(w, 422, "请求格式不正确")
			return
		}
		var updated store.Account
		var proxyAssignments []store.AccountProxyAssignment
		_, err = s.applyGroupingMutation(time.Now(), func(tx *sql.Tx) error {
			current, err := store.GetAccountTx(tx, id)
			if err != nil {
				return err
			}
			proxyAssignments, err = validateAccountProxyInputsTx(tx, in.ProxyAssignments)
			if err != nil {
				return mutationInputError{err.Error()}
			}
			if in.DisplayName != nil {
				if strings.TrimSpace(*in.DisplayName) == "" {
					return mutationInputError{"display_name 不能为空"}
				}
				taken, err := displayNameTakenTx(tx, *in.DisplayName, id)
				if err != nil {
					return err
				}
				if taken {
					return mutationConflictError{"同名账号已存在"}
				}
				current.DisplayName = strings.TrimSpace(*in.DisplayName)
			}
			if in.Enabled != nil {
				current.Enabled = *in.Enabled
			}
			if in.NotifyEmailEnabled != nil {
				current.NotifyEmailEnabled = *in.NotifyEmailEnabled
			}
			if in.NotifyEmail != nil {
				current.NotifyEmail = *in.NotifyEmail
			}
			if in.NotifyOnFailure != nil {
				current.NotifyOnFailure = *in.NotifyOnFailure
			}
			if in.NotifyOnCaptcha != nil {
				current.NotifyOnCaptcha = *in.NotifyOnCaptcha
			}
			if in.NotifyOnCredentialExpired != nil {
				current.NotifyOnCredentialExpired = *in.NotifyOnCredentialExpired
			}
			if in.NotifyOnSuccess != nil {
				current.NotifyOnSuccess = *in.NotifyOnSuccess
			}
			if in.Device != nil {
				current.DeviceJSON = jsonMarshal(in.Device)
			}
			if in.TaskConfig != nil {
				current.TaskConfigJSON = jsonMarshal(in.TaskConfig)
			}
			if in.Credentials != nil {
				if !in.CredentialsConfirmed {
					return mutationConflictError{"更新凭据需要显式确认 credentials_confirmed"}
				}
				if err := applyCredentials(s.box, &current, in.Credentials); err != nil {
					return errors.New("凭据加密失败")
				}
			}
			if err := store.UpdateAccountTx(tx, current); err != nil {
				return err
			}
			if len(proxyAssignments) > 0 {
				if err := store.SaveAccountProxyAssignmentsTx(tx, id, proxyAssignments); err != nil {
					return err
				}
			}
			updated, err = store.GetAccountTx(tx, id)
			return err
		})
		if err != nil {
			var inputErr mutationInputError
			var conflictErr mutationConflictError
			switch {
			case errors.As(err, &inputErr):
				writeError(w, 422, inputErr.Error())
			case errors.As(err, &conflictErr):
				writeError(w, 409, conflictErr.Error())
			case isGroupingCapacityError(err):
				writeError(w, 409, "该出口组已满，请联系管理员调整")
			case errors.Is(err, store.ErrNotFound):
				writeError(w, 404, "账号不存在")
			default:
				writeError(w, 500, err.Error())
			}
			return
		}
		auditDetail := map[string]any{"display_name": updated.DisplayName}
		if len(proxyAssignments) > 0 {
			auditDetail["proxy_assignments"] = proxyAssignmentAuditDetail(proxyAssignments)
		}
		s.audit(sess, r, "account.update", "account", fmtInt(id), auditDetail)
		writeJSON(w, 200, s.accountOutWithSchema(updated))
	case http.MethodDelete:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		deletedName := ""
		_, err = s.applyGroupingMutation(time.Now(), func(tx *sql.Tx) error {
			current, err := store.GetAccountTx(tx, id)
			if err != nil {
				return err
			}
			deletedName = current.DisplayName
			return store.DeleteAccountTx(tx, id)
		})
		if err != nil {
			switch {
			case isGroupingCapacityError(err):
				writeError(w, 409, "该出口组人数变化后仍超过上限，请联系管理员调整")
			case errors.Is(err, store.ErrNotFound):
				writeError(w, 404, "账号不存在")
			default:
				writeError(w, 500, err.Error())
			}
			return
		}
		s.audit(sess, r, "account.delete", "account", fmtInt(id), map[string]any{"display_name": deletedName})
		w.WriteHeader(204)
	default:
		writeError(w, 405, "method not allowed")
	}
}

func (s *Server) validateCredentials(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	a, err := s.db.GetAccount(id)
	if err != nil {
		writeError(w, 404, "账号不存在")
		return
	}
	cookie := decryptBox(s.box, a.CNCookieEnc)
	stoken := decryptBox(s.box, a.STokenEnc)
	osCookie := decryptBox(s.box, a.OSCookieEnc)
	checks := map[string]string{}
	if cookie != "" && (strings.Contains(cookie, "cookie_token") || strings.Contains(cookie, "ltoken")) {
		checks["cn_cookie"] = "ok"
	} else {
		checks["cn_cookie"] = "missing_or_incomplete"
	}
	if stoken != "" && a.STUID != "" && a.MID != "" {
		checks["stoken"] = "ok"
	} else {
		checks["stoken"] = "missing_or_incomplete"
	}
	if osCookie != "" && (strings.Contains(osCookie, "cookie_token") || strings.Contains(osCookie, "ltoken")) {
		checks["os_cookie"] = "ok"
	} else {
		checks["os_cookie"] = "not_configured"
	}
	tokens := cloudKeys(a.CloudTokensEncJSON, s.box)
	for _, key := range []string{"cn_genshin", "cn_zzz", "os_genshin"} {
		if tokens[key] != "" {
			checks[key] = "ok"
		} else {
			checks[key] = "not_configured"
		}
	}
	writeJSON(w, 200, map[string]any{"ok": checks["cn_cookie"] == "ok" && checks["stoken"] == "ok", "checks": checks})
}

func runOut(run store.RunRecord) map[string]any {
	return map[string]any{"id": run.ID, "account_id": run.AccountID, "status": run.Status, "summary": jsonMap(run.SummaryJSON, map[string]any{}), "error_type": nullable(run.ErrorType), "error_message_safe": nullable(run.ErrorMessageSafe), "output_tail_safe": run.OutputTailSafe, "started_at": run.StartedAt, "finished_at": nullable(run.FinishedAt), "duration_ms": nullableInt(run.DurationMS), "trigger_type": run.TriggerType}
}
func nullableInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func (s *Server) runAccount(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	runID, err := s.runner.Start(id, "manual")
	if err != nil {
		writeError(w, 404, "账号不存在")
		return
	}
	run, _ := s.db.GetRun(runID)
	s.audit(sess, r, "account.run", "account", fmtInt(id), map[string]any{"run_id": runID})
	writeJSON(w, 202, runOut(run))
}

func (s *Server) accountRuns(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	runs, err := s.db.ListRunsForAccount(id, 20)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for _, run := range runs {
		out = append(out, runOut(run))
	}
	writeJSON(w, 200, out)
}

func (s *Server) runByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id := idAt(r.URL.Path, "/api/runs/")
	run, err := s.db.GetRun(id)
	if err != nil {
		writeError(w, 404, "运行记录不存在")
		return
	}
	out := runOut(run)
	if sess.Role == "admin" {
		out["plugin_debug"] = pluginDebugRows(s.db, run.ID)
	} else if summary, ok := out["summary"].(map[string]any); ok {
		delete(summary, "impl")
	}
	writeJSON(w, 200, out)
}

func (s *Server) importLegacy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in legacyBatchIn
	if decodeJSON(r, &in) != nil || len(in.Items) == 0 || len(in.Items) > 50 {
		writeError(w, 422, "每批必须包含 1-50 个 YAML 文件")
		return
	}
	results := []map[string]any{}
	succeeded, failed := 0, 0
	for _, item := range in.Items {
		result := map[string]any{"filename": item.Filename, "display_name": item.DisplayName, "warnings": []string{}}
		if len([]byte(item.Content)) > 256*1024 || strings.TrimSpace(item.DisplayName) == "" {
			result["status"] = "failed"
			result["error"] = "文件超过 256 KiB 或 display_name 为空"
			failed++
			results = append(results, result)
			continue
		}
		data, err := importer.Parse(item.Content)
		if err != nil {
			result["status"] = "failed"
			result["error"] = err.Error()
			failed++
			results = append(results, result)
			continue
		}
		conv, err := importer.Convert(data, item.DisplayName)
		if err != nil {
			result["status"] = "failed"
			result["error"] = err.Error()
			failed++
			results = append(results, result)
			continue
		}
		result["warnings"] = conv.Warnings
		existing, findErr := s.db.GetAccountByDisplayName(conv.DisplayName)
		status := "created"
		var a store.Account
		if findErr == nil {
			if !in.UpdateExisting {
				result["status"] = "failed"
				result["error"] = "同名账号已存在；如确认覆盖凭据、设备和任务配置，请显式允许更新既有账号"
				failed++
				results = append(results, result)
				continue
			}
			a = existing
			status = "updated"
		} else {
			a = store.Account{DisplayName: conv.DisplayName, CreatedBy: sess.Username, NotifyOnFailure: true, NotifyOnCaptcha: true, NotifyOnCredentialExpired: true}
		}
		a.Enabled = conv.Enabled
		a.DeviceJSON = jsonMarshal(conv.Device)
		a.TaskConfigJSON = jsonMarshal(conv.TaskConfig)
		creds := credentialsIn{CNCookie: &conv.Credentials.CNCookie, SToken: &conv.Credentials.SToken, OSCookie: &conv.Credentials.OSCookie, UID: &conv.Credentials.UID, STUID: &conv.Credentials.STUID, MID: &conv.Credentials.MID, CloudGenshinCN: &conv.Credentials.CloudGenshinCN, CloudZZZCN: &conv.Credentials.CloudZZZCN, CloudGenshinOS: &conv.Credentials.CloudGenshinOS}
		if err := applyCredentials(s.box, &a, &creds); err != nil {
			result["status"] = "failed"
			result["error"] = "凭据加密失败"
			failed++
			results = append(results, result)
			continue
		}
		var saved store.Account
		if status == "updated" {
			saved, err = s.db.UpdateAccount(a)
		} else {
			saved, err = s.db.CreateAccount(a)
		}
		if err != nil {
			result["status"] = "failed"
			result["error"] = "账号保存失败"
			failed++
			results = append(results, result)
			continue
		}
		result["status"] = status
		result["account_id"] = saved.ID
		succeeded++
		results = append(results, result)
	}
	s.audit(sess, r, "account.import_legacy", "account", "", map[string]any{"total": len(in.Items), "succeeded": succeeded, "failed": failed})
	writeJSON(w, 200, map[string]any{"total": len(in.Items), "succeeded": succeeded, "failed": failed, "results": results})
}
