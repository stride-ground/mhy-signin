package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/internal/taskconfig"
)

type bulkProxyAssignmentsIn struct {
	AccountIDs  []int64                      `json:"account_ids"`
	Assignments map[string]proxyAssignmentIn `json:"assignments"`
}

func bulkAssignmentModules(input map[string]proxyAssignmentIn) []string {
	modules := make([]string, 0, len(input))
	for kind := range input {
		modules = append(modules, kind)
	}
	sort.Strings(modules)
	return modules
}

func explicitFailurePolicyRequired(input map[string]proxyAssignmentIn) error {
	for kind, assignment := range input {
		if strings.TrimSpace(assignment.Mode) == netproxy.ModeProxy && strings.TrimSpace(assignment.FailurePolicy) == "" {
			return fmt.Errorf("%s 使用显式代理时必须显式选择 failure_policy", kind)
		}
	}
	return nil
}

func dedupePositiveAccountIDs(ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("account_ids 不能为空")
	}
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, fmt.Errorf("account_ids 必须为正整数")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > 50 {
		return nil, fmt.Errorf("单次最多配置 50 个账号")
	}
	return out, nil
}

func moduleConfigOut(row map[string]any) map[string]any {
	out := map[string]any{
		"mode":           row["mode"],
		"proxy_id":       row["proxy_id"],
		"proxy_name":     row["proxy_name"],
		"proxy_enabled":  row["proxy_enabled"],
		"failure_policy": row["failure_policy"],
		"source":         row["source"],
	}
	if invalid, ok := row["invalid"]; ok {
		out["invalid"] = invalid
	} else {
		out["invalid"] = false
	}
	return out
}

func sessionPrepBindingOut(rows []store.AccountProxyAssignment, proxyExists func(int64) bool) map[string]any {
	for _, row := range rows {
		if row.Kind != netproxy.KindSessionPrep {
			continue
		}
		out := map[string]any{
			"exists":                 true,
			"mode":                   row.Mode,
			"mode_anomaly":           row.Mode != netproxy.ModeProxy,
			"proxy_id":               nil,
			"proxy_missing":          false,
			"needs_dba_cleanup_hint": row.Mode != netproxy.ModeProxy,
		}
		if row.ProxyID != 0 {
			out["proxy_id"] = row.ProxyID
			out["proxy_missing"] = !proxyExists(row.ProxyID)
		}
		return out
	}
	return map[string]any{"exists": false, "mode_anomaly": false}
}

func (s *Server) adminAccountProxyAssignmentsView(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	snapshot, err := egress.ComputeSnapshot(s.db)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	proxyExists := func(id int64) bool {
		_, err := s.db.GetProxy(id)
		return err == nil
	}
	out := []map[string]any{}
	for _, account := range accounts {
		task, taskErr := taskconfig.Parse(account.TaskConfigJSON)
		scope := egress.ScopeNone
		if taskErr == nil {
			scope = taskconfig.FirstEnabledModule(task)
			if scope == "" {
				scope = egress.ScopeNone
			}
		}
		assignments := s.accountProxyAssignmentsOut(account.ID)
		rows, err := s.db.ListAccountProxyAssignments(account.ID)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		membership, grouped := snapshot[account.ID]
		item := map[string]any{
			"account_id":   account.ID,
			"display_name": account.DisplayName,
			"enabled":      account.Enabled,
			"task_enabled": map[string]bool{
				"bbs":     taskErr == nil && taskconfig.ModuleEnabled(task, netproxy.KindBBS),
				"game.cn": taskErr == nil && taskconfig.ModuleEnabled(task, netproxy.KindGameCN),
			},
			"effective_scope": scope,
			"bbs":             moduleConfigOut(assignments[netproxy.KindBBS].(map[string]any)),
			"game.cn":         moduleConfigOut(assignments[netproxy.KindGameCN].(map[string]any)),
			"session_prep":    sessionPrepBindingOut(rows, proxyExists),
			"group_type":      nil,
			"group_key":       nil,
			"group_label":     nil,
		}
		if taskErr != nil {
			item["task_config_error"] = taskErr.Error()
		}
		if grouped && account.Enabled && membership.GroupKey != "" {
			item["group_type"] = membership.GroupType
			item["group_key"] = membership.GroupKey
			if membership.Label != "" {
				item["group_label"] = membership.Label
			}
		}
		out = append(out, item)
	}
	writeJSON(w, 200, out)
}

func (s *Server) capacityViolationsOut(violations []egress.GroupSummary) []map[string]any {
	accounts, _ := s.db.ListAccounts(false)
	names := map[int64]string{}
	for _, account := range accounts {
		names[account.ID] = account.DisplayName
	}
	out := make([]map[string]any, 0, len(violations))
	for _, group := range violations {
		rows := make([]map[string]any, 0, len(group.AccountIDs))
		for _, id := range group.AccountIDs {
			rows = append(rows, map[string]any{"id": id, "display_name": names[id]})
		}
		out = append(out, map[string]any{
			"group_type":    group.GroupType,
			"group_key":     group.GroupKey,
			"group_label":   nullable(group.Label),
			"account_count": len(group.AccountIDs),
			"accounts":      rows,
		})
	}
	return out
}

func (s *Server) adminAccountProxyAssignmentsBulk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAdmin(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in bulkProxyAssignmentsIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	accountIDs, err := dedupePositiveAccountIDs(in.AccountIDs)
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	if len(in.Assignments) == 0 {
		writeError(w, 422, "assignments 至少包含 bbs 或 game.cn 一个模块")
		return
	}
	for kind := range in.Assignments {
		if kind != netproxy.KindBBS && kind != netproxy.KindGameCN {
			writeError(w, 422, "session_prep 不开放单独配置，且只支持 bbs/game.cn")
			return
		}
	}
	if err := explicitFailurePolicyRequired(in.Assignments); err != nil {
		writeError(w, 422, err.Error())
		return
	}
	modules := bulkAssignmentModules(in.Assignments)
	normalized := map[string]store.AccountProxyAssignment{}
	updatedCount := 0
	result, affected, err := s.applyGroupingMutationDetailed(time.Now(), func(tx *sql.Tx) error {
		for kind, assignment := range in.Assignments {
			rows, err := validateAccountProxyInputsTx(tx, map[string]proxyAssignmentIn{kind: assignment})
			if err != nil || len(rows) != 1 {
				if err == nil {
					err = fmt.Errorf("%s 代理配置不完整", kind)
				}
				return mutationInputError{err.Error()}
			}
			normalized[kind] = rows[0]
		}
		for _, accountID := range accountIDs {
			if _, err := store.GetAccountTx(tx, accountID); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return mutationInputError{fmt.Sprintf("账号 #%d 不存在", accountID)}
				}
				return err
			}
			rows := make([]store.AccountProxyAssignment, 0, len(normalized))
			for _, kind := range modules {
				rows = append(rows, normalized[kind])
			}
			if err := store.SaveAccountProxyAssignmentsTx(tx, accountID, rows); err != nil {
				return err
			}
			updatedCount++
		}
		return nil
	})
	if err != nil {
		var inputErr mutationInputError
		switch {
		case errors.As(err, &inputErr):
			writeError(w, 422, inputErr.Error())
		case isGroupingCapacityError(err):
			violations, _ := groupingCapacityViolations(err)
			writeJSON(w, 409, map[string]any{"detail": "出口组启用账号数超过上限", "capacity_violations": s.capacityViolationsOut(violations)})
		default:
			writeError(w, 500, err.Error())
		}
		return
	}
	assignmentAudit := map[string]any{}
	for kind, assignment := range normalized {
		item := map[string]any{"mode": assignment.Mode, "failure_policy": assignment.FailurePolicy}
		if assignment.ProxyID != 0 {
			item["proxy_id"] = assignment.ProxyID
		}
		assignmentAudit[kind] = item
	}
	s.audit(sess, r, "account.proxy_assignments.bulk", "account", "", map[string]any{
		"account_ids":          accountIDs,
		"modules":              modules,
		"assignments":          assignmentAudit,
		"affected_groups":      affected,
		"updated_accounts":     updatedCount,
		"replanned_date_count": len(result.Dates),
		"skipped_date_count":   len(result.SkippedDates),
		"updated_jobs":         result.UpdatedJobs,
		"success":              true,
	})
	writeJSON(w, 200, map[string]any{
		"updated_accounts": updatedCount,
		"modules":          modules,
		"affected_groups":  affected,
		"replanned_dates":  result.Dates,
		"skipped_dates":    result.SkippedDates,
		"updated_jobs":     result.UpdatedJobs,
	})
}
