package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func fmtInt64(v int64) string { return strconv.FormatInt(v, 10) }

func (m *Manager) ConfigurePlugins(root, hostVersion string, limits ...pluginapi.RuntimeLimits) {
	if root == "" {
		root = "plus"
	}
	effectiveLimits := pluginapi.DefaultRuntimeLimits()
	if len(limits) > 0 {
		effectiveLimits = pluginapi.NormalizeRuntimeLimits(limits[0])
	}
	m.pluginRoot = root
	m.pluginHost = &pluginhost.Host{HostVersion: hostVersion, Limits: effectiveLimits}
}

func (m *Manager) ScanPluginInventory() ([]*pluginhost.Package, []string, error) {
	pkgs, problems := pluginhost.Scan(m.pluginRoot)
	entries := []map[string]any{}
	for _, pkg := range pkgs {
		item := map[string]any{"kind": pkg.Kind, "id": pkg.ID, "version": pkg.Version, "sha256": pkg.EntrySHA256}
		if pkg.ManifestHashWarning != "" {
			item["warning"] = pkg.ManifestHashWarning
		}
		entries = append(entries, item)
	}
	payload, err := json.Marshal(map[string]any{"root": m.pluginRoot, "packages": entries, "problems": problems})
	if err != nil {
		return pkgs, problems, err
	}
	return pkgs, problems, m.db.SetRuntimeState("plugin_scan", string(payload))
}

func (m *Manager) ScanPlugins() error {
	_, _, err := m.ScanPluginInventory()
	return err
}

func (m *Manager) PluginRoot() string { return m.pluginRoot }

func parseBootstrapSpec(spec string) (string, string, error) {
	parts := strings.Split(strings.TrimSpace(spec), "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("plugin selection must use <id>@<version>")
	}
	return parts[0], parts[1], nil
}

func (m *Manager) BootstrapPluginSelection(kind, spec string) error {
	if strings.TrimSpace(spec) == "" {
		return nil
	}
	id, version, err := parseBootstrapSpec(spec)
	if err != nil {
		return err
	}
	if _, err := m.db.GetGlobalPluginSelection(kind); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	pkg, err := pluginhost.FindPackage(m.pluginRoot, kind, id, version)
	if err != nil {
		return err
	}
	if err := m.db.UpsertGlobalPluginSelection(kind, id, version, pkg.EntrySHA256, "system:bootstrap"); err != nil {
		return err
	}
	detail := fmt.Sprintf(`{"kind":%q,"plugin_id":%q,"version":%q,"sha256":%q}`, kind, id, version, pkg.EntrySHA256)
	return m.db.Audit("system:bootstrap", "plugin.selection.bootstrap", "plugin", kind+":"+id+":"+version, "", detail)
}

type pluginModule struct {
	manager   *Manager
	kind      string
	runID     int64
	trigger   string
	selection store.PluginSelection
}

func (m *Manager) effectivePluginSelection(accountID int64, kind string) (store.PluginSelection, error) {
	selection, err := m.db.GetAccountPluginSelection(accountID, kind)
	if err == nil {
		return selection, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return selection, err
	}
	return m.db.GetGlobalPluginSelection(kind)
}

func (m *Manager) pluginModule(accountID int64, kind string, runID int64, trigger string) signin.Module {
	if m.pluginRoot == "" {
		return nil
	}
	selection, err := m.effectivePluginSelection(accountID, kind)
	if err != nil {
		return nil
	}
	return &pluginModule{manager: m, kind: kind, runID: runID, trigger: trigger, selection: selection}
}

type reauthModule struct{ kind string }

func (m reauthModule) Kind() string { return m.kind }
func (m reauthModule) Run(input signin.ModuleInput) signin.ModuleOutput {
	key, name, action := "mihoyobbs", "米游社社区签到", "社区签到"
	if m.kind == signin.ModuleKindGameCN {
		key, name, action = "games.cn", "国服游戏签到", "国服游戏签到"
	}
	return signin.ModuleOutput{
		Status:    "reauth_required",
		ErrorType: "reauth_required",
		Tasks: []signin.TaskResult{{
			Key: key, Name: name, Status: "reauth_required", Reason: "当前签到方案需要重新授权", ReasonCode: "reauth_required",
		}},
		Logs: []string{"当前签到方案需要重新授权；本次未执行" + action},
	}
}

func builtinManifest(kind string) pluginapi.Manifest {
	if kind == signin.ModuleKindGameCN {
		return pluginhost.BuiltinGameCNManifest()
	}
	return pluginhost.BuiltinBBSManifest()
}

func (m *Manager) accountNeedsReauth(account store.Account, kind string, facts pluginhost.CredentialFacts) bool {
	if !account.ReauthRequired {
		return false
	}
	manifest := builtinManifest(kind)
	selection, err := m.effectivePluginSelection(account.ID, kind)
	if err == nil {
		if pkg, pkgErr := pluginhost.FindPackage(m.pluginRoot, kind, selection.PluginID, selection.Version); pkgErr == nil && pkg.ManifestHashWarning == "" {
			manifest = pkg.Manifest
		}
	}
	tier, _ := pluginhost.EvaluateCredentialCompatibility(manifest, facts)
	return tier == pluginhost.PreflightReauthRequired
}

func (m *pluginModule) Kind() string { return m.kind }

func secretValues(input signin.ModuleInput) (map[string]string, []string) {
	values := map[string]string{}
	refs := []string{}
	if input.Secrets == nil {
		return values, refs
	}
	for _, ref := range input.Secrets.Refs() {
		refs = append(refs, ref)
		values[ref] = input.Secrets.Resolve(ref)
	}
	return values, refs
}

func convertTasks(tasks []pluginapi.TaskResult) []signin.TaskResult {
	out := make([]signin.TaskResult, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, signin.TaskResult{Key: task.Key, Name: task.Name, Status: task.Status, Reason: task.Reason, ReasonCode: task.ReasonCode})
	}
	return out
}

func implementation(pkg *pluginhost.Package) map[string]any {
	return map[string]any{"type": "plugin", "id": pkg.ID, "version": pkg.Version, "sha256": pkg.EntrySHA256}
}

func redactSecretsText(text string, secrets map[string]string) string {
	for _, value := range secrets {
		text = sec.RedactText(text, value)
	}
	return text
}

// persistPluginDebug 写入插件诊断行；runtime_error 非空时同时写一行脱敏
// stdout 日志，保证 systemd/journal 等进程日志层能定位失败原因。写入错误
// 不再静默吞掉。
func (m *pluginModule) persistPluginDebug(row store.RunPluginDebug, secrets map[string]string) {
	row.RuntimeError = redactSecretsText(row.RuntimeError, secrets)
	row.StderrSafe = redactSecretsText(row.StderrSafe, secrets)
	if err := m.manager.db.InsertRunPluginDebug(row); err != nil {
		log.Printf("插件诊断写入失败 run=%d kind=%s: %v", row.RunID, row.Kind, err)
	}
	if row.RuntimeError != "" {
		log.Printf("插件运行失败 run=%d kind=%s plugin=%s@%s runtime_error=%s", row.RunID, row.Kind, row.PluginID, row.Version, row.RuntimeError)
	}
}

func (m *pluginModule) runtimeFailure(message string, secrets map[string]string) signin.ModuleOutput {
	m.persistPluginDebug(store.RunPluginDebug{RunID: m.runID, Kind: m.kind, PluginID: m.selection.PluginID, Version: m.selection.Version, SHA256: m.selection.SHA256, Status: "plugin_runtime", RuntimeError: message}, secrets)
	return signin.ModuleOutput{
		Status:    "failed",
		ErrorType: "plugin_runtime",
		Tasks: []signin.TaskResult{{
			Key: m.kind, Name: m.kind + " 插件", Status: "failed", Reason: "插件运行失败，请联系管理员查看诊断", ReasonCode: "plugin_runtime",
		}},
		Logs:           []string{"插件运行失败，请联系管理员查看诊断"},
		Implementation: map[string]any{"type": "plugin", "id": m.selection.PluginID, "version": m.selection.Version, "sha256": m.selection.SHA256},
	}
}

func pluginRedaction(input signin.ModuleInput, secrets map[string]string) map[string]string {
	redaction := map[string]string{}
	for key, value := range secrets {
		redaction[key] = value
	}
	for i, value := range input.Redaction {
		if value != "" {
			redaction[fmt.Sprintf("network_%d", i)] = value
		}
	}
	if input.Interaction != nil {
		for key, value := range input.Interaction.Resolution {
			if text, ok := value.(string); ok && len(text) >= 6 {
				redaction["resolution_"+key] = text
			}
		}
	}
	return redaction
}

func (m *pluginModule) Run(input signin.ModuleInput) signin.ModuleOutput {
	secrets, refs := secretValues(input)
	pkg, err := pluginhost.FindPackage(m.manager.pluginRoot, m.kind, m.selection.PluginID, m.selection.Version)
	if err != nil {
		return m.runtimeFailure("plugin package missing or invalid", secrets)
	}
	if pkg.ManifestHashWarning != "" {
		return m.runtimeFailure(pkg.ManifestHashWarning, secrets)
	}
	if pkg.EntrySHA256 != m.selection.SHA256 {
		return m.runtimeFailure("plugin artifact hash mismatch", secrets)
	}
	host := m.manager.pluginHost
	if host == nil {
		host = &pluginhost.Host{}
	}
	if input.HTTP != nil {
		hostWithNetwork := *host
		hostWithNetwork.HTTP = input.HTTP
		host = &hostWithNetwork
	}
	account := pluginapi.Account{ID: input.Account.ID, DisplayName: input.Account.DisplayName, UID: input.Account.UID, STUID: input.Account.STUID, MID: input.Account.MID}
	redaction := pluginRedaction(input, secrets)
	out := host.Execute(pkg, pluginhost.ExecInput{RunID: m.runID, Kind: m.kind, Trigger: m.trigger, Account: account, SecretRefs: refs, Secrets: secrets, Device: input.Device, TaskConfig: input.TaskConfig, Interaction: input.Interaction})
	transcript := pluginhost.DebugTranscript(out.Transcript, redaction)
	status := out.Status
	if out.RuntimeError != "" {
		status = "plugin_runtime"
	}
	m.persistPluginDebug(store.RunPluginDebug{RunID: m.runID, Kind: m.kind, PluginID: out.PluginID, Version: out.PluginVersion, SHA256: out.PluginSHA256, Status: status, RuntimeError: out.RuntimeError, TranscriptJSON: transcript, StderrSafe: out.Stderr}, redaction)
	impl := map[string]any{"type": "plugin", "id": out.PluginID, "version": out.PluginVersion, "sha256": out.PluginSHA256}
	if out.RuntimeError != "" {
		return signin.ModuleOutput{
			Status:    "failed",
			ErrorType: "plugin_runtime",
			Tasks: []signin.TaskResult{{
				Key: m.kind, Name: m.kind + " 插件", Status: "failed", Reason: "插件运行失败，请联系管理员查看诊断", ReasonCode: "plugin_runtime",
			}},
			Logs:           []string{"插件运行失败，请联系管理员查看诊断"},
			Implementation: impl,
		}
	}
	return signin.ModuleOutput{
		Status:            out.Status,
		Tasks:             convertTasks(out.Tasks),
		Logs:              append([]string(nil), out.Logs...),
		Implementation:    impl,
		DeviceUpdates:     out.DeviceUpdates,
		DeviceUpdateError: out.DeviceUpdateErr,
		Interaction:       out.Interaction,
		WriteEvidence:     out.WriteEvidence,
	}
}
