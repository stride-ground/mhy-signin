package runner

import (
	"fmt"
	"net/http"
	"os"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/internal/taskconfig"
)

type proxyAssignmentSpec struct {
	mode          string
	proxyID       int64
	failurePolicy string
	exists        bool
}

type networkRuntimeEntry struct {
	runtime     netproxy.Runtime
	err         error
	source      string
	derivedFrom string
	spec        proxyAssignmentSpec
	groupType   string
	groupKey    string
}

type accountNetworkPlan struct {
	entries map[string]networkRuntimeEntry
}

func nestedMapValue(source map[string]any, keys ...string) map[string]any {
	cur := source
	for _, key := range keys {
		next, _ := cur[key].(map[string]any)
		if next == nil {
			return map[string]any{}
		}
		cur = next
	}
	return cur
}

func configBoolDefault(source map[string]any, key string, fallback bool) bool {
	if value, ok := source[key].(bool); ok {
		return value
	}
	return fallback
}

func moduleNetworkEnabled(task map[string]any, kind string) bool {
	return taskconfig.ModuleEnabled(task, kind)
}

func firstRelatedNetworkModule(task map[string]any) string {
	return taskconfig.FirstEnabledModule(task)
}

func specFromAssignment(assignment store.AccountProxyAssignment) proxyAssignmentSpec {
	return proxyAssignmentSpec{mode: assignment.Mode, proxyID: assignment.ProxyID, failurePolicy: assignment.FailurePolicy, exists: true}
}

func defaultProxySpec() proxyAssignmentSpec {
	return proxyAssignmentSpec{mode: netproxy.ModeSystem, failurePolicy: netproxy.PolicyFallbackDirect}
}

func validateProxySpec(spec proxyAssignmentSpec) error {
	if spec.mode == "" {
		spec.mode = netproxy.ModeSystem
	}
	if spec.failurePolicy == "" {
		spec.failurePolicy = netproxy.PolicyFallbackDirect
	}
	if !netproxy.ValidMode(spec.mode) {
		return fmt.Errorf("未知出口模式 %q", spec.mode)
	}
	if !netproxy.ValidFailurePolicy(spec.failurePolicy) {
		return fmt.Errorf("未知代理失败策略 %q", spec.failurePolicy)
	}
	if spec.mode == netproxy.ModeProxy && spec.proxyID == 0 {
		return fmt.Errorf("显式代理模式缺少代理配置")
	}
	return nil
}

func (m *Manager) runtimeForProxySpec(kind string, spec proxyAssignmentSpec) (netproxy.Runtime, error) {
	if err := validateProxySpec(spec); err != nil {
		return netproxy.Runtime{}, err
	}
	endpoint := netproxy.Endpoint{}
	if spec.mode == netproxy.ModeProxy {
		proxy, err := m.db.GetProxy(spec.proxyID)
		if err != nil {
			return netproxy.Runtime{}, fmt.Errorf("代理配置不存在或已删除")
		}
		password := ""
		if proxy.PasswordEnc != "" {
			password, err = m.box.DecryptSecret(proxy.PasswordEnc)
			if err != nil {
				return netproxy.Runtime{}, fmt.Errorf("代理密码无法解密")
			}
		}
		endpoint = netproxy.Endpoint{ID: proxy.ID, Name: proxy.Name, Scheme: proxy.Scheme, Host: proxy.Host, Port: proxy.Port, Username: proxy.Username, Password: password, Enabled: proxy.Enabled}
	}
	return netproxy.NewRuntime(kind, spec.mode, spec.failurePolicy, endpoint)
}

func (m *Manager) egressGroupForSpec(spec proxyAssignmentSpec) (string, string) {
	mode := spec.mode
	if mode == "" {
		mode = netproxy.ModeSystem
	}
	switch mode {
	case netproxy.ModeSystem:
		return egress.GroupTypeSystem, egress.FixedGroupKey(egress.GroupTypeSystem)
	case netproxy.ModeDirect:
		return egress.GroupTypeDirect, egress.FixedGroupKey(egress.GroupTypeDirect)
	case netproxy.ModeProxy:
		proxy, err := m.db.GetProxy(spec.proxyID)
		if err != nil {
			return "", ""
		}
		salt, err := m.db.GetRuntimeState(store.RuntimeStateEgressGroupSalt)
		if err != nil || salt == "" {
			return "", ""
		}
		key, _, err := egress.ProxyGroupKey(proxy.EgressGroupLabel, proxy.Scheme, proxy.Host, proxy.Port, proxy.Username, salt)
		if err != nil {
			return "", ""
		}
		return egress.GroupTypeProxy, key
	}
	return "", ""
}

func (m *Manager) resolveNetworkEntry(kind string, spec proxyAssignmentSpec, source string) networkRuntimeEntry {
	runtime, err := m.runtimeForProxySpec(kind, spec)
	if source == "" {
		if spec.exists {
			source = "explicit"
		} else {
			source = "default"
		}
	}
	groupType, groupKey := m.egressGroupForSpec(spec)
	return networkRuntimeEntry{runtime: runtime, err: err, source: source, spec: spec, groupType: groupType, groupKey: groupKey}
}

func (m *Manager) buildAccountNetworkPlan(accountID int64, task map[string]any) *accountNetworkPlan {
	plan := &accountNetworkPlan{entries: map[string]networkRuntimeEntry{}}
	rows, listErr := m.db.ListAccountProxyAssignments(accountID)
	specs := map[string]proxyAssignmentSpec{}
	if listErr == nil {
		for _, row := range rows {
			specs[row.Kind] = specFromAssignment(row)
		}
	}
	specFor := func(kind string) proxyAssignmentSpec {
		if spec, ok := specs[kind]; ok {
			return spec
		}
		return defaultProxySpec()
	}
	resolve := func(kind string, spec proxyAssignmentSpec, source string) networkRuntimeEntry {
		if listErr != nil {
			return networkRuntimeEntry{err: fmt.Errorf("代理绑定读取失败"), source: source}
		}
		return m.resolveNetworkEntry(kind, spec, source)
	}

	if moduleNetworkEnabled(task, signin.ModuleKindBBS) {
		plan.entries[signin.ModuleKindBBS] = resolve(signin.ModuleKindBBS, specFor(signin.ModuleKindBBS), "")
	}
	if moduleNetworkEnabled(task, signin.ModuleKindGameCN) {
		plan.entries[signin.ModuleKindGameCN] = resolve(signin.ModuleKindGameCN, specFor(signin.ModuleKindGameCN), "")
	}

	if spec, ok := specs[netproxy.KindSessionPrep]; ok {
		plan.entries[netproxy.KindSessionPrep] = resolve(netproxy.KindSessionPrep, spec, "explicit")
	} else if related := firstRelatedNetworkModule(task); related != "" {
		entry := resolve(netproxy.KindSessionPrep, specFor(related), "derived")
		entry.derivedFrom = related
		plan.entries[netproxy.KindSessionPrep] = entry
	} else {
		plan.entries[netproxy.KindSessionPrep] = resolve(netproxy.KindSessionPrep, defaultProxySpec(), "default")
	}
	return plan
}

func standardNetworkSnapshotScopes(account store.Account, task map[string]any, cookie, stoken string) map[string]bool {
	out := map[string]bool{}
	if !account.Enabled || cookie == "" {
		return out
	}
	if stoken != "" && account.MID != "" {
		out[netproxy.KindSessionPrep] = true
	}
	if moduleNetworkEnabled(task, signin.ModuleKindBBS) {
		out[signin.ModuleKindBBS] = true
	}
	if moduleNetworkEnabled(task, signin.ModuleKindGameCN) {
		out[signin.ModuleKindGameCN] = true
	}
	return out
}

func recoveryNetworkSnapshotScopes(account store.Account, cookie, stoken string) map[string]bool {
	out := map[string]bool{}
	if !account.Enabled || cookie == "" || stoken == "" {
		return out
	}
	if account.MID != "" {
		out[netproxy.KindSessionPrep] = true
	}
	out[signin.ModuleKindBBS] = true
	return out
}

func (p *accountNetworkPlan) cleanup() {
	if p == nil {
		return
	}
	for _, entry := range p.entries {
		if entry.runtime.Cleanup != nil {
			entry.runtime.Cleanup()
		}
	}
}

func (p *accountNetworkPlan) redactionValues() []string {
	values := []string{}
	if p == nil {
		return values
	}
	for _, entry := range p.entries {
		values = append(values, entry.runtime.Redaction...)
	}
	return values
}

func (p *accountNetworkPlan) moduleHTTP() map[string]*http.Client {
	out := map[string]*http.Client{}
	if p == nil {
		return out
	}
	for _, kind := range []string{signin.ModuleKindBBS, signin.ModuleKindGameCN} {
		entry, ok := p.entries[kind]
		if ok && entry.err == nil && entry.runtime.Mode != netproxy.ModeSystem && entry.runtime.Client != nil {
			out[kind] = entry.runtime.Client
		}
	}
	return out
}

func (p *accountNetworkPlan) sessionPrepClient(base *signin.Client) (*signin.Client, bool) {
	if p == nil {
		return base, true
	}
	entry, ok := p.entries[netproxy.KindSessionPrep]
	if !ok {
		return base, true
	}
	if entry.err != nil {
		return base, false
	}
	if entry.runtime.Client == nil || entry.runtime.Mode == netproxy.ModeSystem {
		return base, true
	}
	return base.WithHTTP(entry.runtime.Client), true
}

func (p *accountNetworkPlan) wrapModule(kind string, module signin.Module) signin.Module {
	if module == nil || p == nil {
		return module
	}
	if _, isReauth := module.(reauthModule); isReauth {
		return module
	}
	entry, ok := p.entries[kind]
	if !ok {
		return module
	}
	if entry.err != nil {
		return networkFailureModule{kind: kind, err: entry.err}
	}
	return proxyAwareModule{delegate: module, runtime: entry.runtime}
}

func envProxySet() bool {
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}

func entryFallbackUsed(entry networkRuntimeEntry) bool {
	return entry.err == nil && entry.runtime.FallbackUsed != nil && entry.runtime.FallbackUsed()
}

func effectiveEgressGroupKey(entry networkRuntimeEntry) string {
	if entryFallbackUsed(entry) {
		return egress.FixedGroupKey(egress.GroupTypeDirect)
	}
	return entry.groupKey
}

func (p *accountNetworkPlan) runSummary(executed map[string]bool) map[string]any {
	out := map[string]any{"fallback_used": false, "mixed_egress_other_module": false, "explicit_session_prep": false, "env_proxy_set": envProxySet()}
	if p == nil {
		return out
	}
	if entry, ok := p.entries[netproxy.KindSessionPrep]; ok && entry.source == "explicit" {
		out["explicit_session_prep"] = true
	}
	fallback := false
	for _, kind := range []string{netproxy.KindSessionPrep, signin.ModuleKindBBS, signin.ModuleKindGameCN} {
		if !executed[kind] {
			continue
		}
		if entry, ok := p.entries[kind]; ok && entryFallbackUsed(entry) {
			fallback = true
			break
		}
	}
	out["fallback_used"] = fallback

	baselineKind := ""
	baselineKey := ""
	for _, kind := range []string{signin.ModuleKindBBS, signin.ModuleKindGameCN} {
		entry, ok := p.entries[kind]
		if !ok || !executed[kind] || entry.err != nil || entry.groupKey == "" {
			continue
		}
		baselineKind = kind
		baselineKey = entry.groupKey
		break
	}
	if baselineKey != "" {
		for _, kind := range []string{netproxy.KindSessionPrep, signin.ModuleKindBBS, signin.ModuleKindGameCN} {
			if kind == baselineKind || !executed[kind] {
				continue
			}
			entry, ok := p.entries[kind]
			if !ok || entry.err != nil {
				continue
			}
			key := effectiveEgressGroupKey(entry)
			if key != "" && key != baselineKey {
				out["mixed_egress_other_module"] = true
				break
			}
		}
	}
	return out
}

func (p *accountNetworkPlan) summary(executed map[string]bool) map[string]any {
	out := map[string]any{}
	if p == nil {
		return out
	}
	hasModuleScope := executed[signin.ModuleKindBBS] || executed[signin.ModuleKindGameCN]
	for _, kind := range []string{netproxy.KindSessionPrep, signin.ModuleKindBBS, signin.ModuleKindGameCN} {
		entry, ok := p.entries[kind]
		if !ok {
			continue
		}
		item := map[string]any{"source": entry.source}
		if entry.derivedFrom != "" {
			item["derived_from"] = entry.derivedFrom
		}
		if hasModuleScope && executed[kind] && entry.groupKey != "" {
			item["egress_group_key"] = entry.groupKey
			item["egress_group_type"] = entry.groupType
		}
		if entry.err != nil {
			item["mode"] = netproxy.ModeProxy
			item["status"] = "invalid"
			item["error"] = "代理配置无效、缺失或已停用"
			out[kind] = item
			continue
		}
		runtime := entry.runtime
		item["mode"] = runtime.Mode
		item["status"] = "configured"
		if runtime.Mode == netproxy.ModeProxy {
			item["proxy_id"] = runtime.ProxyID
			item["proxy_name"] = runtime.ProxyName
			item["failure_policy"] = runtime.FailurePolicy
			item["fallback_used"] = runtime.FallbackUsed != nil && runtime.FallbackUsed()
		}
		out[kind] = item
	}
	out["run"] = p.runSummary(executed)
	return out
}

type networkFailureModule struct {
	kind string
	err  error
}

func (m networkFailureModule) Kind() string { return m.kind }

func (m networkFailureModule) Run(signin.ModuleInput) signin.ModuleOutput {
	key := m.kind
	name := m.kind
	if m.kind == signin.ModuleKindBBS {
		key = "mihoyobbs"
		name = "米游社社区签到"
	} else if m.kind == signin.ModuleKindGameCN {
		key = "games.cn"
		name = "国服游戏签到"
	}
	reason := "代理配置无效、缺失或已停用，未执行网络请求"
	return signin.ModuleOutput{
		Status:    "failed",
		ErrorType: "failure",
		Tasks:     []signin.TaskResult{{Key: key, Name: name, Status: "failed", Reason: reason, ReasonCode: "proxy_invalid"}},
		Logs:      []string{reason},
	}
}

type proxyAwareModule struct {
	delegate signin.Module
	runtime  netproxy.Runtime
}

func (m proxyAwareModule) Kind() string { return m.delegate.Kind() }

func (m proxyAwareModule) Run(input signin.ModuleInput) signin.ModuleOutput {
	out := m.delegate.Run(input)
	if m.runtime.Mode != netproxy.ModeProxy || m.runtime.FailurePolicy != netproxy.PolicyFailClosed {
		return out
	}
	for i := range out.Tasks {
		if out.Tasks[i].ReasonCode == "net_failure" {
			out.Tasks[i].ReasonCode = "proxy_unavailable"
			if out.Tasks[i].Reason != "" {
				out.Tasks[i].Reason += "（显式代理不可用）"
			}
		}
	}
	return out
}
