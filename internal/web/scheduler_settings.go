package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/stride-ground/mhy-signin/internal/egress"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type schedulerSettingsPatchIn struct {
	EgressGapExperimentEnabled *bool `json:"egress_gap_experiment_enabled"`
}

type schedulerSettingsChangeRecord struct {
	At            string              `json:"at"`
	Enabled       bool                `json:"egress_gap_experiment_enabled"`
	Result        *sched.ReplanResult `json:"replan_result,omitempty"`
	ErrorCategory string              `json:"error_category,omitempty"`
}

func schedulerFixedParametersOut() map[string]any {
	return map[string]any{
		"first_wave_start_local":     "04:15",
		"first_wave_latest_local":    "04:30",
		"group_gap_minutes":          []int{60, 90},
		"jitter_seconds":             []int{20, 39},
		"capacity_per_group":         egress.MaxGroupSize,
		"retry_window_local":         "06:30-08:30",
		"retry_policy":               "规则不变；超出重试窗口后无自动重试",
		"experiment_evidence_notice": "这是实验变量，不承诺降低验证码或风控",
	}
}

func sortedGroupKeys(summaries map[string]egress.GroupSummary) []string {
	out := make([]string, 0, len(summaries))
	for key := range summaries {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (s *Server) schedulerGroupsOut(snapshot egress.Snapshot) ([]map[string]any, error) {
	accounts, err := s.db.ListAccounts(true)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, account := range accounts {
		names[account.ID] = account.DisplayName
	}
	summaries := egress.GroupSummaries(snapshot)
	out := []map[string]any{}
	for _, key := range sortedGroupKeys(summaries) {
		summary := summaries[key]
		hints := []map[string]any{}
		for _, accountID := range summary.AccountIDs {
			membership := snapshot[accountID]
			hints = append(hints, map[string]any{"id": accountID, "display_name": names[accountID], "scope": membership.Scope})
		}
		item := map[string]any{
			"group_type":    summary.GroupType,
			"group_key":     summary.GroupKey,
			"account_count": len(summary.AccountIDs),
			"accounts":      hints,
			"over_capacity": len(summary.AccountIDs) > egress.MaxGroupSize,
		}
		if summary.Label != "" {
			item["label"] = summary.Label
		}
		out = append(out, item)
	}
	return out, nil
}

func capacityViolationsOut(groups []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, group := range groups {
		if over, _ := group["over_capacity"].(bool); over {
			out = append(out, group)
		}
	}
	return out
}

func systemDirectOverlapWarning(groups []map[string]any) bool {
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	hasSystem := false
	hasDirect := false
	for _, group := range groups {
		switch group["group_type"] {
		case egress.GroupTypeSystem:
			hasSystem = true
		case egress.GroupTypeDirect:
			hasDirect = true
		}
	}
	return hasSystem && hasDirect
}

func (s *Server) schedulerGroupingOut() (map[string]any, error) {
	snapshot, err := egress.ComputeSnapshot(s.db)
	if err != nil {
		return nil, err
	}
	groups, err := s.schedulerGroupsOut(snapshot)
	if err != nil {
		return nil, err
	}
	proxies, err := s.db.ListProxies()
	if err != nil {
		return nil, err
	}
	labelWarnings := []map[string]any{}
	for _, warning := range egress.SingleSidedLabelWarnings(proxies) {
		labelWarnings = append(labelWarnings, map[string]any{"proxy_names": warning.ProxyNames, "message": warning.Message})
	}
	violations := capacityViolationsOut(groups)
	out := map[string]any{
		"valid":                         len(violations) == 0,
		"capacity_limit":                egress.MaxGroupSize,
		"groups":                        groups,
		"capacity_violations":           violations,
		"label_warnings":                labelWarnings,
		"system_direct_overlap_warning": systemDirectOverlapWarning(groups),
		"system_direct_overlap_message": "未检测到 HTTP_PROXY/HTTPS_PROXY 环境变量时，system 与 direct 两组可能共用同一宿主机公网 IP；分析时请保守合并判断",
	}
	return out, nil
}

func schedulerFixedSettingsOut(settings store.SchedulerSettings, grouping map[string]any, lastChange map[string]any) map[string]any {
	return map[string]any{
		"egress_gap_experiment_enabled": settings.EgressGapExperimentEnabled,
		"updated_at":                    settings.UpdatedAt,
		"fixed_parameters":              schedulerFixedParametersOut(),
		"grouping":                      grouping,
		"last_change":                   lastChange,
	}
}

func readSchedulerLastChange(db *store.DB) map[string]any {
	raw, err := db.GetRuntimeState(store.RuntimeStateSchedulerChange)
	if err != nil || raw == "" {
		return nil
	}
	var out map[string]any
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func writeSchedulerLastChange(db *store.DB, enabled bool, result *sched.ReplanResult, category string) {
	record := schedulerSettingsChangeRecord{At: time.Now().UTC().Format("2006-01-02T15:04:05.999999+00:00"), Enabled: enabled, Result: result, ErrorCategory: category}
	raw, err := json.Marshal(record)
	if err == nil {
		_ = db.SetRuntimeState(store.RuntimeStateSchedulerChange, string(raw))
	}
}

func (s *Server) schedulerSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		settings, err := s.db.GetSchedulerSettings()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		grouping, err := s.schedulerGroupingOut()
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, schedulerFixedSettingsOut(settings, grouping, readSchedulerLastChange(s.db)))
		return
	}
	if r.Method != http.MethodPatch {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.requireCSRF(w, r, sess) {
		return
	}
	var in schedulerSettingsPatchIn
	if decodeJSON(r, &in) != nil || in.EgressGapExperimentEnabled == nil {
		writeError(w, 422, "只允许修改 egress_gap_experiment_enabled")
		return
	}
	want := *in.EgressGapExperimentEnabled
	var capacityErr *egress.CapacityError
	replan, err := s.scheduler.DoPlanMutation(time.Now(), func() (sched.PlanMutation, error) {
		settings, err := s.db.GetSchedulerSettings()
		if err != nil {
			return sched.PlanMutation{}, err
		}
		if settings.EgressGapExperimentEnabled == want {
			return sched.PlanMutation{Global: false}, nil
		}
		if want {
			snapshot, err := egress.ComputeSnapshot(s.db)
			if err != nil {
				return sched.PlanMutation{}, err
			}
			if err := egress.CheckCapacity(snapshot); err != nil {
				writeSchedulerLastChange(s.db, want, nil, "capacity_exceeded")
				return sched.PlanMutation{}, err
			}
		}
		if err := s.db.SetEgressGapExperimentEnabled(want); err != nil {
			return sched.PlanMutation{}, err
		}
		return sched.PlanMutation{Global: true}, nil
	})
	if err != nil {
		if errors.As(err, &capacityErr) {
			grouping, groupingErr := s.schedulerGroupingOut()
			violations := []map[string]any{}
			if groupingErr == nil {
				violations, _ = grouping["capacity_violations"].([]map[string]any)
			}
			writeJSON(w, 409, map[string]any{"detail": "存在超过 9 人上限的出口组，不能开启实验", "error": "capacity_exceeded", "capacity_violations": violations})
			return
		}
		writeError(w, 500, err.Error())
		return
	}
	writeSchedulerLastChange(s.db, want, &replan, "")
	s.audit(sess, r, "settings.scheduler.update", "scheduler_settings", "1", map[string]any{"egress_gap_experiment_enabled": want, "updated_jobs": replan.UpdatedJobs, "dates": replan.Dates, "skipped_dates": replan.SkippedDates})
	settings, err := s.db.GetSchedulerSettings()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	grouping, err := s.schedulerGroupingOut()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	out := schedulerFixedSettingsOut(settings, grouping, readSchedulerLastChange(s.db))
	out["replan_result"] = replan
	writeJSON(w, 200, out)
}
