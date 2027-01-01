package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

type pluginSelectionIn struct {
	Scope     string `json:"scope"`
	Kind      string `json:"kind"`
	AccountID int64  `json:"account_id"`
	PluginID  string `json:"plugin_id"`
	Version   string `json:"version"`
}

type pluginPreviewRow struct {
	AccountID        int64    `json:"account_id"`
	DisplayName      string   `json:"display_name"`
	Enabled          bool     `json:"enabled"`
	Tier             string   `json:"tier"`
	Missing          []string `json:"missing,omitempty"`
	CredentialSchema string   `json:"credential_schema"`
	UsesOverride     bool     `json:"uses_override"`
	EffectivePlugin  string   `json:"effective_plugin"`
}

func pluginPackageOut(pkg *pluginhost.Package) map[string]any {
	return map[string]any{
		"kind": pkg.Kind, "id": pkg.ID, "version": pkg.Version, "name": pkg.Manifest.Name,
		"description": pkg.Manifest.Description, "credential_schema": pkg.Manifest.CredentialSchema,
		"requires": pkg.Manifest.CredentialRequires, "optional": pkg.Manifest.CredentialOptional,
		"sha256": pkg.EntrySHA256, "warning": nullable(pkg.ManifestHashWarning),
	}
}

func pluginSelectionOut(sel store.PluginSelection) map[string]any {
	return map[string]any{"scope": sel.Scope, "kind": sel.Kind, "account_id": sel.AccountID, "plugin_id": sel.PluginID, "version": sel.Version, "sha256": sel.SHA256, "operator": sel.Operator, "created_at": sel.CreatedAt, "updated_at": sel.UpdatedAt}
}

func normalizePluginKind(kind string) string {
	if kind == "" {
		return "bbs"
	}
	return kind
}

func (s *Server) selectablePackage(kind, id, version string) (*pluginhost.Package, string) {
	pkg, err := pluginhost.FindPackage(s.runner.PluginRoot(), kind, id, version)
	if err != nil {
		return nil, "插件包不存在、损坏或不符合 manifest 校验"
	}
	if pkg.ManifestHashWarning != "" {
		return nil, "插件包 manifest 声明 hash 与实际 artifact 不一致，不能选择"
	}
	return pkg, ""
}

func (s *Server) credentialFacts(a store.Account) pluginhost.CredentialFacts {
	return pluginhost.CredentialFacts{
		Schema:      a.CredentialSchema,
		HasCNCookie: decryptBox(s.box, a.CNCookieEnc) != "",
		HasSToken:   decryptBox(s.box, a.STokenEnc) != "",
		HasOSCookie: decryptBox(s.box, a.OSCookieEnc) != "",
		HasMID:      a.MID != "",
		DeviceJSON:  a.DeviceJSON,
	}
}

func (s *Server) selectionForAccount(accountID int64, kind string) (store.PluginSelection, bool) {
	if sel, err := s.db.GetAccountPluginSelection(accountID, kind); err == nil {
		return sel, true
	}
	if sel, err := s.db.GetGlobalPluginSelection(kind); err == nil {
		return sel, true
	}
	return store.PluginSelection{}, false
}

func builtinManifestForKind(kind string) pluginapi.Manifest {
	if kind == "game.cn" {
		return pluginhost.BuiltinGameCNManifest()
	}
	return pluginhost.BuiltinBBSManifest()
}

func (s *Server) accountRequiresReauth(account store.Account) bool {
	for _, kind := range []string{"bbs", "game.cn"} {
		manifest := builtinManifestForKind(kind)
		if sel, ok := s.selectionForAccount(account.ID, kind); ok {
			if selected, _, valid := s.manifestForSelection(sel); valid {
				manifest = selected
			} else {
				continue
			}
		}
		tier, _ := pluginhost.EvaluateCredentialCompatibility(manifest, s.credentialFacts(account))
		if tier == pluginhost.PreflightReauthRequired {
			return true
		}
	}
	return false
}

func (s *Server) manifestForSelection(sel store.PluginSelection) (pluginapi.Manifest, string, bool) {
	if sel.PluginID == "" {
		return pluginhost.BuiltinBBSManifest(), "builtin", true
	}
	pkg, err := pluginhost.FindPackage(s.runner.PluginRoot(), sel.Kind, sel.PluginID, sel.Version)
	if err != nil || pkg.ManifestHashWarning != "" {
		return pluginapi.Manifest{}, sel.PluginID + "@" + sel.Version, false
	}
	return pkg.Manifest, sel.PluginID + "@" + sel.Version, true
}

func (s *Server) previewRows(in pluginSelectionIn) ([]pluginPreviewRow, map[string]int, string) {
	kind := normalizePluginKind(in.Kind)
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		return nil, nil, err.Error()
	}
	targetPkg, errText := s.selectablePackage(kind, in.PluginID, in.Version)
	if errText != "" {
		return nil, nil, errText
	}
	rows := []pluginPreviewRow{}
	counts := map[string]int{pluginhost.PreflightSeamless: 0, pluginhost.PreflightAutoMigrate: 0, pluginhost.PreflightReauthRequired: 0}
	for _, account := range accounts {
		if in.Scope == "account" && account.ID != in.AccountID {
			continue
		}
		if in.Scope != "account" && !account.Enabled {
			continue
		}
		manifest := targetPkg.Manifest
		effective := targetPkg.ID + "@" + targetPkg.Version
		usesOverride := false
		if in.Scope == "global" {
			if override, err := s.db.GetAccountPluginSelection(account.ID, kind); err == nil {
				usesOverride = true
				if current, label, ok := s.manifestForSelection(override); ok {
					manifest = current
					effective = label
				} else {
					effective = label
				}
			}
		}
		tier, missing := pluginhost.EvaluateCredentialCompatibility(manifest, s.credentialFacts(account))
		counts[tier]++
		rows = append(rows, pluginPreviewRow{AccountID: account.ID, DisplayName: account.DisplayName, Enabled: account.Enabled, Tier: tier, Missing: missing, CredentialSchema: account.CredentialSchema, UsesOverride: usesOverride, EffectivePlugin: effective})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].AccountID < rows[j].AccountID })
	return rows, counts, ""
}

func pluginInventoryResponse(s *Server) (map[string]any, error) {
	pkgs, problems, err := s.runner.ScanPluginInventory()
	if err != nil {
		return nil, err
	}
	packageOut := []map[string]any{}
	for _, pkg := range pkgs {
		packageOut = append(packageOut, pluginPackageOut(pkg))
	}
	selections, err := s.db.ListPluginSelections("")
	if err != nil {
		return nil, err
	}
	selectionOut := []map[string]any{}
	for _, sel := range selections {
		selectionOut = append(selectionOut, pluginSelectionOut(sel))
	}
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		return nil, err
	}
	accountOuts := []map[string]any{}
	for _, account := range accounts {
		accountOuts = append(accountOuts, map[string]any{"id": account.ID, "display_name": account.DisplayName, "enabled": account.Enabled, "credential_schema": account.CredentialSchema, "reauth_required": account.ReauthRequired})
	}
	degraded := []map[string]any{}
	for _, sel := range selections {
		pkg, err := pluginhost.FindPackage(s.runner.PluginRoot(), sel.Kind, sel.PluginID, sel.Version)
		reason := ""
		if err != nil {
			reason = "插件包缺失、损坏或版本不存在"
		} else if pkg.ManifestHashWarning != "" {
			reason = "manifest 声明 hash 与实际 artifact 不一致"
		} else if pkg.EntrySHA256 != sel.SHA256 {
			reason = "artifact hash 与选择时钉住值不一致"
		}
		if reason != "" {
			degraded = append(degraded, map[string]any{"scope": sel.Scope, "kind": sel.Kind, "account_id": sel.AccountID, "plugin_id": sel.PluginID, "version": sel.Version, "expected_sha256": sel.SHA256, "reason": reason})
		}
	}
	return map[string]any{"packages": packageOut, "problems": problems, "selections": selectionOut, "accounts": accountOuts, "degraded": degraded}, nil
}

func (s *Server) adminPlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	out, err := pluginInventoryResponse(s)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) adminPluginsRescan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	out, err := pluginInventoryResponse(s)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "plugin.rescan", "plugin", "", map[string]any{"packages": len(out["packages"].([]map[string]any))})
	writeJSON(w, 200, out)
}

func decodePluginSelectionInput(w http.ResponseWriter, r *http.Request) (pluginSelectionIn, bool) {
	var in pluginSelectionIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return in, false
	}
	in.Kind = normalizePluginKind(in.Kind)
	if in.Scope != "global" && in.Scope != "account" {
		writeError(w, 422, "scope 必须是 global 或 account")
		return in, false
	}
	if in.Scope == "account" && in.AccountID == 0 {
		writeError(w, 422, "账号覆盖缺少 account_id")
		return in, false
	}
	if in.PluginID == "" || in.Version == "" {
		writeError(w, 422, "缺少插件 id 或版本")
		return in, false
	}
	return in, true
}

func (s *Server) adminPluginsPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	in, valid := decodePluginSelectionInput(w, r)
	if !valid {
		return
	}
	rows, counts, errText := s.previewRows(in)
	if errText != "" {
		writeError(w, 422, errText)
		return
	}
	writeJSON(w, 200, map[string]any{"counts": counts, "accounts": rows})
}

func (s *Server) queueReauthNotification(account store.Account) {
	lines := []string{"当前签到方案需要重新授权；请扫码重新授权同一米哈游账号。"}
	s.runner.QueueRunNotification(account, 0, "manual", "failed", "reauth_required", "当前签到方案需要重新授权", lines, "米游社社区签到", []string{"reauth_required"}, nil)
}

func (s *Server) applyPluginPreflight(kind string, accounts []store.Account) {
	for _, account := range accounts {
		if s.accountRequiresReauth(account) {
			if !account.ReauthRequired {
				if err := s.db.SetAccountReauthRequired(account.ID, true); err == nil {
					account.ReauthRequired = true
					s.queueReauthNotification(account)
				}
			}
		} else if account.ReauthRequired {
			_ = s.db.SetAccountReauthRequired(account.ID, false)
		}
	}
}

func (s *Server) affectedAccountsForSelection(in pluginSelectionIn) []store.Account {
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		return nil
	}
	out := []store.Account{}
	for _, account := range accounts {
		if in.Scope == "account" {
			if account.ID == in.AccountID {
				out = append(out, account)
			}
		} else if account.Enabled {
			out = append(out, account)
		}
	}
	return out
}

func (s *Server) adminPluginsSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	in, valid := decodePluginSelectionInput(w, r)
	if !valid {
		return
	}
	pkg, errText := s.selectablePackage(in.Kind, in.PluginID, in.Version)
	if errText != "" {
		writeError(w, 422, errText)
		return
	}
	var err error
	if in.Scope == "global" {
		err = s.db.UpsertGlobalPluginSelection(in.Kind, in.PluginID, in.Version, pkg.EntrySHA256, sess.Username)
	} else {
		if _, accountErr := s.db.GetAccount(in.AccountID); accountErr != nil {
			writeError(w, 404, "账号不存在")
			return
		}
		err = s.db.UpsertAccountPluginSelection(in.AccountID, in.Kind, in.PluginID, in.Version, pkg.EntrySHA256, sess.Username)
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "plugin.selection.upsert", "plugin_selection", in.Scope+":"+in.Kind, map[string]any{"scope": in.Scope, "kind": in.Kind, "account_id": in.AccountID, "plugin_id": in.PluginID, "version": in.Version, "sha256": pkg.EntrySHA256})
	s.applyPluginPreflight(in.Kind, s.affectedAccountsForSelection(in))
	rows, counts, _ := s.previewRows(in)
	writeJSON(w, 200, map[string]any{"ok": true, "counts": counts, "accounts": rows})
}

func (s *Server) adminPluginsDeleteSelection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in struct {
		Scope     string `json:"scope"`
		Kind      string `json:"kind"`
		AccountID int64  `json:"account_id"`
	}
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	in.Kind = normalizePluginKind(in.Kind)
	var err error
	if in.Scope == "global" {
		err = s.db.DeleteGlobalPluginSelection(in.Kind)
	} else if in.Scope == "account" {
		err = s.db.DeleteAccountPluginSelection(in.AccountID, in.Kind)
	} else {
		writeError(w, 422, "scope 必须是 global 或 account")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "选择不存在")
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "plugin.selection.delete", "plugin_selection", in.Scope+":"+in.Kind, map[string]any{"scope": in.Scope, "kind": in.Kind, "account_id": in.AccountID})
	selIn := pluginSelectionIn{Scope: in.Scope, Kind: in.Kind, AccountID: in.AccountID}
	s.applyPluginPreflight(in.Kind, s.affectedAccountsForSelection(selIn))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) clearReauthIfSatisfied(account store.Account) store.Account {
	if !account.ReauthRequired || s.accountRequiresReauth(account) {
		return account
	}
	if err := s.db.SetAccountReauthRequired(account.ID, false); err != nil {
		return account
	}
	updated, err := s.db.GetAccount(account.ID)
	if err != nil {
		account.ReauthRequired = false
		return account
	}
	_ = s.db.Audit("system:qr", "account.reauth.cleared", "account", jsonNumber(account.ID), "", `{"path":"reauth_satisfied"}`)
	return updated
}

func (s *Server) adminClearReauth(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	account, err := s.db.GetAccount(id)
	if err != nil {
		writeError(w, 404, "账号不存在")
		return
	}
	if err := s.db.SetAccountReauthRequired(account.ID, false); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	updated, err := s.db.GetAccount(account.ID)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "account.reauth.clear_manual", "account", fmtInt(id), map[string]any{"display_name": updated.DisplayName})
	writeJSON(w, 200, s.accountOutWithSchema(updated))
}

func pluginDebugOut(row store.RunPluginDebug) map[string]any {
	var transcript any
	if json.Unmarshal([]byte(row.TranscriptJSON), &transcript) != nil {
		transcript = map[string]any{}
	}
	return map[string]any{"kind": row.Kind, "plugin_id": row.PluginID, "version": row.Version, "sha256": row.SHA256, "status": row.Status, "runtime_error": row.RuntimeError, "transcript": transcript, "stderr_safe": row.StderrSafe, "created_at": row.CreatedAt}
}

func pluginDebugRows(db *store.DB, runID int64) []map[string]any {
	rows, err := db.ListRunPluginDebug(runID)
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, row := range rows {
		out = append(out, pluginDebugOut(row))
	}
	return out
}
