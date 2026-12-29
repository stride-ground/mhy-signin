package runner

import (
	"fmt"
	"net/http"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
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
	switch kind {
	case signin.ModuleKindBBS:
		return configBoolDefault(nestedMapValue(task, "mihoyobbs"), "enable", true)
	case signin.ModuleKindGameCN:
		return configBoolDefault(nestedMapValue(task, "games", "cn"), "enable", true)
	}
	return false
}

func firstRelatedNetworkModule(task map[string]any) string {
	if moduleNetworkEnabled(task, signin.ModuleKindBBS) {
		return signin.ModuleKindBBS
	}
	if moduleNetworkEnabled(task, signin.ModuleKindGameCN) {
		return signin.ModuleKindGameCN
	}
	return ""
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

func (m *Manager) resolveNetworkEntry(kind string, spec proxyAssignmentSpec, source string) networkRuntimeEntry {
	runtime, err := m.runtimeForProxySpec(kind, spec)
	if source == "" {
		if spec.exists {
			source = "explicit"
		} else {
			source = "default"
		}
	}
	return networkRuntimeEntry{runtime: runtime, err: err, source: source}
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

func (p *accountNetworkPlan) summary() map[string]any {
	out := map[string]any{}
	if p == nil {
		return out
	}
	for _, kind := range []string{netproxy.KindSessionPrep, signin.ModuleKindBBS, signin.ModuleKindGameCN} {
		entry, ok := p.entries[kind]
		if !ok {
			continue
		}
		item := map[string]any{"source": entry.source}
		if entry.derivedFrom != "" {
			item["derived_from"] = entry.derivedFrom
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
