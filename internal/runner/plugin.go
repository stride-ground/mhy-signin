package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func fmtInt64(v int64) string { return strconv.FormatInt(v, 10) }

func (m *Manager) ConfigurePlugins(root, hostVersion string) {
	if root == "" {
		root = "plus"
	}
	m.pluginRoot = root
	m.pluginHost = &pluginhost.Host{HostVersion: hostVersion}
}

func (m *Manager) ScanPlugins() error {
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
		return err
	}
	return m.managerlessSetRuntimeState(payload)
}

func (m *Manager) managerlessSetRuntimeState(payload []byte) error {
	return m.db.SetRuntimeState("plugin_scan", string(payload))
}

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

func (m *Manager) pluginModule(kind string, runID int64, trigger string) signin.Module {
	if m.pluginRoot == "" {
		return nil
	}
	selection, err := m.db.GetGlobalPluginSelection(kind)
	if err != nil {
		return nil
	}
	return &pluginModule{manager: m, kind: kind, runID: runID, trigger: trigger, selection: selection}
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

func (m *pluginModule) runtimeFailure(message string, secrets map[string]string) signin.ModuleOutput {
	stderr := ""
	transcript := "{}"
	_ = m.manager.db.InsertRunPluginDebug(store.RunPluginDebug{RunID: m.runID, Kind: m.kind, PluginID: m.selection.PluginID, Version: m.selection.Version, SHA256: m.selection.SHA256, Status: "plugin_runtime", TranscriptJSON: transcript, StderrSafe: stderr})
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
	account := pluginapi.Account{ID: input.Account.ID, DisplayName: input.Account.DisplayName, UID: input.Account.UID, STUID: input.Account.STUID, MID: input.Account.MID}
	out := host.Execute(pkg, pluginhost.ExecInput{RunID: m.runID, Kind: m.kind, Trigger: m.trigger, Account: account, SecretRefs: refs, Secrets: secrets, Device: input.Device, TaskConfig: input.TaskConfig})
	transcript := pluginhost.DebugTranscript(out.Transcript, secrets)
	stderr := out.Stderr
	for _, value := range secrets {
		stderr = sec.RedactText(stderr, value)
	}
	status := out.Status
	if out.RuntimeError != "" {
		status = "plugin_runtime"
	}
	_ = m.manager.db.InsertRunPluginDebug(store.RunPluginDebug{RunID: m.runID, Kind: m.kind, PluginID: out.PluginID, Version: out.PluginVersion, SHA256: out.PluginSHA256, Status: status, TranscriptJSON: transcript, StderrSafe: stderr})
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
	}
}
