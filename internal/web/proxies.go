package web

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type proxyCreateIn struct {
	Name             string `json:"name"`
	Scheme           string `json:"scheme"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	Username         string `json:"username"`
	Password         string `json:"password"`
	EgressGroupLabel string `json:"egress_group_label"`
	Enabled          *bool  `json:"enabled"`
}

type proxyPatchIn struct {
	Name             *string `json:"name"`
	Scheme           *string `json:"scheme"`
	Host             *string `json:"host"`
	Port             *int    `json:"port"`
	Username         *string `json:"username"`
	Password         *string `json:"password"`
	EgressGroupLabel *string `json:"egress_group_label"`
	Enabled          *bool   `json:"enabled"`
}

type proxyTestIn struct {
	Kind string `json:"kind"`
}

type proxyInputError struct{ message string }

func (e proxyInputError) Error() string { return e.message }

type proxyConflictError struct{ message string }

func (e proxyConflictError) Error() string { return e.message }

func validateProxyName(name string) error {
	if name == "" {
		return fmt.Errorf("代理名称不能为空")
	}
	if utf8.RuneCountInString(name) > 80 {
		return fmt.Errorf("代理名称不能超过 80 个字符")
	}
	if strings.ContainsAny(name, "\r\n\x00") {
		return fmt.Errorf("代理名称包含非法控制字符")
	}
	return nil
}

func proxyNameTaken(db *store.DB, name string, exclude int64) bool {
	proxies, err := db.ListProxies()
	if err != nil {
		return false
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, proxy := range proxies {
		if proxy.ID != exclude && strings.ToLower(strings.TrimSpace(proxy.Name)) == want {
			return true
		}
	}
	return false
}

func proxyOut(p store.Proxy) map[string]any {
	return proxyOutWithBindings(p, store.ProxyBindingCounts{})
}

func proxyOutWithBindings(p store.Proxy, counts store.ProxyBindingCounts) map[string]any {
	var lastTestOK any
	if p.LastTestAt != "" {
		lastTestOK = p.LastTestOK
	}
	return map[string]any{
		"id":                   p.ID,
		"name":                 p.Name,
		"scheme":               p.Scheme,
		"host":                 p.Host,
		"port":                 p.Port,
		"username":             p.Username,
		"has_password":         p.PasswordEnc != "",
		"egress_group_label":   p.EgressGroupLabel,
		"enabled":              p.Enabled,
		"last_test_at":         nullable(p.LastTestAt),
		"last_test_ok":         lastTestOK,
		"last_test_error_safe": p.LastTestErrorSafe,
		"created_by":           p.CreatedBy,
		"created_at":           p.CreatedAt,
		"updated_at":           p.UpdatedAt,
		"binding_count":        counts.ProtectiveTotal,
		"binding_counts":       counts,
	}
}

func proxyOptionOut(p store.Proxy) map[string]any {
	var lastTestOK any
	if p.LastTestAt != "" {
		lastTestOK = p.LastTestOK
	}
	return map[string]any{
		"id":           p.ID,
		"name":         p.Name,
		"enabled":      p.Enabled,
		"last_test_at": nullable(p.LastTestAt),
		"last_test_ok": lastTestOK,
	}
}

func (s *Server) proxyOptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	proxies, err := s.db.ListProxies()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	out := []map[string]any{}
	for _, proxy := range proxies {
		out = append(out, proxyOptionOut(proxy))
	}
	writeJSON(w, 200, out)
}

func validateProxyInput(scheme, host string, port int, username, password string) error {
	return netproxy.ValidateEndpoint(strings.TrimSpace(scheme), strings.TrimSpace(host), port, username, password)
}

func proxyGroupSurrogate(proxy store.Proxy, salt string) string {
	key, _, err := egress.ProxyGroupKey(proxy.EgressGroupLabel, proxy.Scheme, proxy.Host, proxy.Port, proxy.Username, salt)
	if err != nil {
		return ""
	}
	return key
}

func (s *Server) adminProxies(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/admin/proxies" {
		writeError(w, 404, "not found")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		proxies, err := s.db.ListProxies()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		out := []map[string]any{}
		for _, proxy := range proxies {
			counts, err := s.db.ProxyBindingCounts(proxy.ID)
			if err != nil {
				writeError(w, 500, err.Error())
				return
			}
			out = append(out, proxyOutWithBindings(proxy, counts))
		}
		writeJSON(w, 200, out)
	case http.MethodPost:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in proxyCreateIn
		if decodeJSON(r, &in) != nil {
			writeError(w, 422, "请求格式不正确")
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		in.Scheme = strings.ToLower(strings.TrimSpace(in.Scheme))
		in.Host = strings.ToLower(strings.TrimSpace(in.Host))
		in.Username = strings.TrimSpace(in.Username)
		if err := validateProxyName(in.Name); err != nil {
			writeError(w, 422, err.Error())
			return
		}
		if proxyNameTaken(s.db, in.Name, 0) {
			writeError(w, 409, "同名代理已存在")
			return
		}
		if err := validateProxyInput(in.Scheme, in.Host, in.Port, in.Username, in.Password); err != nil {
			writeError(w, 422, err.Error())
			return
		}
		label, err := egress.NormalizeGroupLabel(in.EgressGroupLabel)
		if err != nil {
			writeError(w, 422, err.Error())
			return
		}
		passwordEnc := ""
		if in.Password != "" {
			enc, err := s.box.EncryptSecret(in.Password)
			if err != nil {
				writeError(w, 500, "代理密码加密失败")
				return
			}
			passwordEnc = enc
		}
		var proxy store.Proxy
		_, err = s.scheduler.DoPlanMutation(time.Now(), func() (sched.PlanMutation, error) {
			tx, err := s.db.Begin()
			if err != nil {
				return sched.PlanMutation{}, err
			}
			defer tx.Rollback()
			before, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			proxy, err = store.CreateProxyTx(tx, store.Proxy{Name: in.Name, Scheme: in.Scheme, Host: in.Host, Port: in.Port, Username: in.Username, PasswordEnc: passwordEnc, EgressGroupLabel: label, Enabled: boolDef(in.Enabled, true), CreatedBy: sess.Username})
			if err != nil {
				return sched.PlanMutation{}, err
			}
			after, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			if err := tx.Commit(); err != nil {
				return sched.PlanMutation{}, err
			}
			return sched.PlanMutation{AffectedGroups: egress.AffectedGroupKeys(before, after)}, nil
		})
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		s.audit(sess, r, "proxy.create", "proxy", fmtInt(proxy.ID), map[string]any{"name": proxy.Name, "enabled": proxy.Enabled, "has_password": proxy.PasswordEnc != "", "egress_group_label_present": proxy.EgressGroupLabel != ""})
		writeJSON(w, 201, proxyOut(proxy))
	default:
		writeError(w, 405, "method not allowed")
	}
}

func (s *Server) adminProxySubroutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/proxies/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, 404, "not found")
		return
	}
	id, _ := strconv.ParseInt(parts[0], 10, 64)
	if id == 0 {
		writeError(w, 404, "not found")
		return
	}
	if len(parts) == 2 && parts[1] == "test" {
		s.adminProxyTest(w, r, id)
		return
	}
	if len(parts) != 1 {
		writeError(w, 404, "not found")
		return
	}
	s.adminProxyByID(w, r, id)
}

func (s *Server) adminProxyByID(w http.ResponseWriter, r *http.Request, id int64) {
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	proxy, err := s.db.GetProxy(id)
	if err != nil {
		writeError(w, 404, "代理不存在")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, proxyOut(proxy))
	case http.MethodPatch:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		var in proxyPatchIn
		if decodeJSON(r, &in) != nil {
			writeError(w, 422, "请求格式不正确")
			return
		}
		newPasswordEnc := ""
		if in.Password != nil && *in.Password != "" {
			enc, err := s.box.EncryptSecret(*in.Password)
			if err != nil {
				writeError(w, 500, "代理密码加密失败")
				return
			}
			newPasswordEnc = enc
		}
		var updated store.Proxy
		var bindingCounts store.ProxyBindingCounts
		endpointChanged := false
		labelChanged := false
		oldGroupKey := ""
		newGroupKey := ""
		_, err = s.scheduler.DoPlanMutation(time.Now(), func() (sched.PlanMutation, error) {
			salt, err := s.db.GetRuntimeState(store.RuntimeStateEgressGroupSalt)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			if in.Name != nil {
				name := strings.TrimSpace(*in.Name)
				if err := validateProxyName(name); err != nil {
					return sched.PlanMutation{}, proxyInputError{err.Error()}
				}
				if proxyNameTaken(s.db, name, id) {
					return sched.PlanMutation{}, proxyConflictError{"同名代理已存在"}
				}
			}
			tx, err := s.db.Begin()
			if err != nil {
				return sched.PlanMutation{}, err
			}
			defer tx.Rollback()
			before, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			current, err := store.GetProxyTx(tx, id)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			beforeProxy := current
			if in.Name != nil {
				current.Name = strings.TrimSpace(*in.Name)
			}
			if in.Scheme != nil {
				current.Scheme = strings.ToLower(strings.TrimSpace(*in.Scheme))
			}
			if in.Host != nil {
				current.Host = strings.ToLower(strings.TrimSpace(*in.Host))
			}
			if in.Port != nil {
				current.Port = *in.Port
			}
			if in.Username != nil {
				current.Username = strings.TrimSpace(*in.Username)
			}
			if in.EgressGroupLabel != nil {
				label, err := egress.NormalizeGroupLabel(*in.EgressGroupLabel)
				if err != nil {
					return sched.PlanMutation{}, proxyInputError{err.Error()}
				}
				current.EgressGroupLabel = label
			}
			if in.Password != nil {
				if *in.Password == "" {
					current.PasswordEnc = ""
				} else {
					current.PasswordEnc = newPasswordEnc
				}
			}
			passwordForValidation := ""
			if current.PasswordEnc != "" {
				passwordForValidation = "existing-password"
			}
			if err := validateProxyInput(current.Scheme, current.Host, current.Port, current.Username, passwordForValidation); err != nil {
				return sched.PlanMutation{}, proxyInputError{err.Error()}
			}
			if in.Enabled != nil {
				current.Enabled = *in.Enabled
			}
			if beforeProxy.Enabled && !current.Enabled {
				counts, err := store.ProxyBindingCountsTx(tx, id)
				if err != nil {
					return sched.PlanMutation{}, err
				}
				if counts.ProtectiveTotal > 0 {
					return sched.PlanMutation{}, store.ErrProxyInUse
				}
			}
			if err := store.UpdateProxyTx(tx, current); err != nil {
				return sched.PlanMutation{}, err
			}
			updated, err = store.GetProxyTx(tx, id)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			bindingCounts, err = store.ProxyBindingCountsTx(tx, id)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			after, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			if err := tx.Commit(); err != nil {
				return sched.PlanMutation{}, err
			}
			endpointChanged = beforeProxy.Scheme != updated.Scheme || beforeProxy.Host != updated.Host || beforeProxy.Port != updated.Port || beforeProxy.Username != updated.Username
			labelChanged = beforeProxy.EgressGroupLabel != updated.EgressGroupLabel
			oldGroupKey = proxyGroupSurrogate(beforeProxy, salt)
			newGroupKey = proxyGroupSurrogate(updated, salt)
			return sched.PlanMutation{AffectedGroups: egress.AffectedGroupKeys(before, after)}, nil
		})
		if err != nil {
			var inputErr proxyInputError
			var conflictErr proxyConflictError
			switch {
			case errors.As(err, &inputErr):
				writeError(w, 422, inputErr.Error())
			case errors.As(err, &conflictErr):
				writeError(w, 409, conflictErr.Error())
			case errors.Is(err, store.ErrProxyInUse):
				writeError(w, 409, "该代理仍被账号绑定使用，不能停用；请先调整账号代理配置")
			case errors.Is(err, store.ErrNotFound):
				writeError(w, 404, "代理不存在")
			default:
				writeError(w, 500, err.Error())
			}
			return
		}
		s.audit(sess, r, "proxy.update", "proxy", fmtInt(id), map[string]any{"name": updated.Name, "enabled": updated.Enabled, "has_password": updated.PasswordEnc != "", "endpoint_changed": endpointChanged, "egress_group_label_changed": labelChanged, "old_group_key": oldGroupKey, "new_group_key": newGroupKey})
		writeJSON(w, 200, proxyOutWithBindings(updated, bindingCounts))
	case http.MethodDelete:
		if !s.requireCSRF(w, r, sess) {
			return
		}
		deletedName := ""
		_, err = s.scheduler.DoPlanMutation(time.Now(), func() (sched.PlanMutation, error) {
			tx, err := s.db.Begin()
			if err != nil {
				return sched.PlanMutation{}, err
			}
			defer tx.Rollback()
			before, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			current, err := store.GetProxyTx(tx, id)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			deletedName = current.Name
			if err := store.DeleteProxyTx(tx, id); err != nil {
				return sched.PlanMutation{}, err
			}
			after, err := egress.ComputeSnapshotTx(tx)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			if err := tx.Commit(); err != nil {
				return sched.PlanMutation{}, err
			}
			return sched.PlanMutation{AffectedGroups: egress.AffectedGroupKeys(before, after)}, nil
		})
		if err != nil {
			if errors.Is(err, store.ErrProxyInUse) {
				writeError(w, 409, "该代理仍被账号绑定使用，请先调整账号代理配置")
			} else {
				writeError(w, 404, "代理不存在")
			}
			return
		}
		s.audit(sess, r, "proxy.delete", "proxy", fmtInt(id), map[string]any{"name": deletedName})
		w.WriteHeader(204)
	default:
		writeError(w, 405, "method not allowed")
	}
}

type proxyProbeTarget struct {
	Kind  string
	Label string
	URL   string
	Host  string
}

func proxyProbeTargets(kind string) ([]proxyProbeTarget, error) {
	profile := mhyproto.DefaultProfile()
	targets := []proxyProbeTarget{
		{Kind: netproxy.KindBBS, Label: "米游社社区接口", URL: profile.BBSTasksURL + "?point_sn=myb"},
		{Kind: netproxy.KindGameCN, Label: "国服游戏账号接口", URL: profile.AccountInfoURL + "?game_biz=hk4e_cn"},
	}
	for i := range targets {
		if parsed, err := url.Parse(targets[i].URL); err == nil {
			targets[i].Host = parsed.Host
		}
	}
	switch kind {
	case "", "both":
		return targets, nil
	case netproxy.KindBBS:
		return targets[:1], nil
	case netproxy.KindGameCN:
		return targets[1:], nil
	}
	return nil, fmt.Errorf("测试类型只支持 bbs、game.cn 或 both")
}

type proxyProbeResult struct {
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Host       string `json:"host"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	ErrorSafe  string `json:"error_safe,omitempty"`
	DurationMS int    `json:"duration_ms"`
}

func truncateSafeError(text string, limit int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit])
}

func probeProxyTarget(client *http.Client, target proxyProbeTarget, redaction []string) proxyProbeResult {
	started := time.Now()
	result := proxyProbeResult{Kind: target.Kind, Label: target.Label, Host: target.Host}
	req, err := http.NewRequest(http.MethodGet, target.URL, nil)
	if err != nil {
		result.ErrorSafe = err.Error()
		result.DurationMS = int(time.Since(started) / time.Millisecond)
		return result
	}
	req.Header.Set("User-Agent", "mhy-signin-proxy-probe")
	resp, err := client.Do(req)
	if err != nil {
		result.ErrorSafe = truncateSafeError(sec.RedactText(err.Error(), redaction...), 240)
		result.DurationMS = int(time.Since(started) / time.Millisecond)
		return result
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	result.StatusCode = resp.StatusCode
	result.OK = resp.StatusCode < 400
	if !result.OK {
		result.ErrorSafe = fmt.Sprintf("上游接口返回 HTTP %d", resp.StatusCode)
	}
	result.DurationMS = int(time.Since(started) / time.Millisecond)
	return result
}

func (s *Server) adminProxyTest(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	if !s.proxyTestLimiter.allow(fmt.Sprintf("%s:%d", sess.Username, id), 6, time.Minute) {
		writeError(w, 429, "代理测试过于频繁，请稍后再试")
		return
	}
	proxy, err := s.db.GetProxy(id)
	if err != nil {
		writeError(w, 404, "代理不存在")
		return
	}
	var in proxyTestIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	targets, err := proxyProbeTargets(strings.TrimSpace(in.Kind))
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	password := ""
	if proxy.PasswordEnc != "" {
		password, err = s.box.DecryptSecret(proxy.PasswordEnc)
		if err != nil {
			writeError(w, 500, "代理密码无法解密")
			return
		}
	}
	endpoint := netproxy.Endpoint{ID: proxy.ID, Name: proxy.Name, Scheme: proxy.Scheme, Host: proxy.Host, Port: proxy.Port, Username: proxy.Username, Password: password, Enabled: proxy.Enabled}
	client, cleanup, redaction, err := netproxy.NewProbeClient(endpoint)
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	defer cleanup()
	results := []proxyProbeResult{}
	overallOK := true
	firstError := ""
	for _, target := range targets {
		result := probeProxyTarget(client, target, redaction)
		if !result.OK {
			overallOK = false
			if firstError == "" {
				firstError = result.Label + "：" + result.ErrorSafe
			}
		}
		results = append(results, result)
	}
	_ = s.db.MarkProxyTest(id, overallOK, firstError)
	s.audit(sess, r, "proxy.test", "proxy", fmtInt(id), map[string]any{"name": proxy.Name, "kind": in.Kind, "ok": overallOK})
	writeJSON(w, 200, map[string]any{"ok": overallOK, "results": results, "tested_at": store.Now()})
}

func normalizeAccountProxyInputWithLookup(kind string, in proxyAssignmentIn, lookup func(int64) (store.Proxy, error)) (store.AccountProxyAssignment, error) {
	if kind != netproxy.KindBBS && kind != netproxy.KindGameCN {
		return store.AccountProxyAssignment{}, fmt.Errorf("第一版只开放 bbs 和 game.cn 代理配置")
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = netproxy.ModeSystem
	}
	policy := strings.TrimSpace(in.FailurePolicy)
	if policy == "" {
		policy = netproxy.PolicyFallbackDirect
	}
	if !netproxy.ValidMode(mode) {
		return store.AccountProxyAssignment{}, fmt.Errorf("未知出口模式 %q", mode)
	}
	if !netproxy.ValidFailurePolicy(policy) {
		return store.AccountProxyAssignment{}, fmt.Errorf("未知代理失败策略 %q", policy)
	}
	out := store.AccountProxyAssignment{Kind: kind, Mode: mode, FailurePolicy: policy}
	if mode != netproxy.ModeProxy {
		if in.ProxyID != nil && *in.ProxyID != 0 {
			return out, fmt.Errorf("只有显式代理模式可以选择代理")
		}
		return out, nil
	}
	if in.ProxyID == nil || *in.ProxyID == 0 {
		return out, fmt.Errorf("显式代理模式必须选择代理")
	}
	proxy, err := lookup(*in.ProxyID)
	if err != nil {
		return out, fmt.Errorf("所选代理不存在")
	}
	if !proxy.Enabled {
		return out, fmt.Errorf("所选代理已停用")
	}
	out.ProxyID = proxy.ID
	return out, nil
}

func validateAccountProxyInputsWithLookup(input map[string]proxyAssignmentIn, lookup func(int64) (store.Proxy, error)) ([]store.AccountProxyAssignment, error) {
	if len(input) == 0 {
		return nil, nil
	}
	if len(input) > 2 {
		return nil, fmt.Errorf("代理配置包含不支持的作用域")
	}
	out := make([]store.AccountProxyAssignment, 0, len(input))
	for kind, assignment := range input {
		normalized, err := normalizeAccountProxyInputWithLookup(kind, assignment, lookup)
		if err != nil {
			if kind == netproxy.KindSessionPrep {
				return nil, fmt.Errorf("session_prep 第一版不开放单独配置")
			}
			return nil, err
		}
		out = append(out, normalized)
	}
	return out, nil
}

func validateAccountProxyInputsTx(tx *sql.Tx, input map[string]proxyAssignmentIn) ([]store.AccountProxyAssignment, error) {
	return validateAccountProxyInputsWithLookup(input, func(id int64) (store.Proxy, error) {
		return store.GetProxyTx(tx, id)
	})
}

func (s *Server) accountProxyAssignmentsOut(accountID int64) map[string]any {
	rows, _ := s.db.ListAccountProxyAssignments(accountID)
	byKind := map[string]store.AccountProxyAssignment{}
	for _, row := range rows {
		byKind[row.Kind] = row
	}
	out := map[string]any{}
	for _, kind := range []string{netproxy.KindBBS, netproxy.KindGameCN} {
		row, exists := byKind[kind]
		if !exists {
			out[kind] = map[string]any{"mode": netproxy.ModeSystem, "proxy_id": nil, "proxy_name": "", "proxy_enabled": false, "failure_policy": netproxy.PolicyFallbackDirect, "source": "default"}
			continue
		}
		var proxyID any
		proxyName := ""
		proxyEnabled := false
		invalid := false
		if row.Mode == netproxy.ModeProxy && row.ProxyID != 0 {
			proxyID = row.ProxyID
			if proxy, err := s.db.GetProxy(row.ProxyID); err == nil {
				proxyName = proxy.Name
				proxyEnabled = proxy.Enabled
				invalid = !proxy.Enabled
			} else {
				invalid = true
			}
		}
		out[kind] = map[string]any{"mode": row.Mode, "proxy_id": proxyID, "proxy_name": proxyName, "proxy_enabled": proxyEnabled, "failure_policy": row.FailurePolicy, "source": "explicit", "invalid": invalid}
	}
	return out
}

func proxyAssignmentAuditDetail(assignments []store.AccountProxyAssignment) map[string]any {
	out := map[string]any{}
	for _, assignment := range assignments {
		item := map[string]any{"mode": assignment.Mode, "failure_policy": assignment.FailurePolicy}
		if assignment.ProxyID != 0 {
			item["proxy_id"] = assignment.ProxyID
		}
		out[assignment.Kind] = item
	}
	return out
}
