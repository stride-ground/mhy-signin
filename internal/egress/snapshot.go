package egress

import (
	"database/sql"
	"sort"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/internal/taskconfig"
)

type Membership struct {
	AccountID int64
	Scope     string
	GroupType string
	GroupKey  string
	ProxyID   int64
	Label     string
}

type Snapshot map[int64]Membership

type GroupSummary struct {
	GroupType  string
	GroupKey   string
	Label      string
	AccountIDs []int64
}

func ScopeForTaskConfig(raw string) (string, error) {
	task, err := taskconfig.Parse(raw)
	if err != nil {
		return "", err
	}
	scope := taskconfig.FirstEnabledModule(task)
	if scope == "" {
		return ScopeNone, nil
	}
	return scope, nil
}

func ComputeSnapshot(db *store.DB) (Snapshot, error) {
	salt, err := db.GetRuntimeState(store.RuntimeStateEgressGroupSalt)
	if err != nil {
		return nil, err
	}
	accounts, err := db.ListAccounts(true)
	if err != nil {
		return nil, err
	}
	return computeSnapshot(accounts, salt, db.ListAccountProxyAssignments, db.GetProxy)
}

func ComputeSnapshotTx(tx *sql.Tx) (Snapshot, error) {
	salt, err := store.GetRuntimeStateTx(tx, store.RuntimeStateEgressGroupSalt)
	if err != nil {
		return nil, err
	}
	accounts, err := store.ListAccountsTx(tx, true)
	if err != nil {
		return nil, err
	}
	return computeSnapshot(accounts, salt, func(accountID int64) ([]store.AccountProxyAssignment, error) {
		return store.ListAccountProxyAssignmentsTx(tx, accountID)
	}, func(proxyID int64) (store.Proxy, error) {
		return store.GetProxyTx(tx, proxyID)
	})
}

func computeSnapshot(accounts []store.Account, salt string, assignmentsFor func(int64) ([]store.AccountProxyAssignment, error), proxyFor func(int64) (store.Proxy, error)) (Snapshot, error) {
	out := Snapshot{}
	for _, account := range accounts {
		scope, err := ScopeForTaskConfig(account.TaskConfigJSON)
		if err != nil {
			return nil, err
		}
		membership := Membership{AccountID: account.ID, Scope: scope}
		if scope == ScopeNone {
			out[account.ID] = membership
			continue
		}
		assignments, err := assignmentsFor(account.ID)
		if err != nil {
			return nil, err
		}
		assignment := store.AccountProxyAssignment{Mode: netproxy.ModeSystem}
		for _, row := range assignments {
			if row.Kind == scope {
				assignment = row
				break
			}
		}
		switch assignment.Mode {
		case netproxy.ModeDirect:
			membership.GroupType = GroupTypeDirect
			membership.GroupKey = FixedGroupKey(GroupTypeDirect)
		case netproxy.ModeProxy:
			proxy, err := proxyFor(assignment.ProxyID)
			if err != nil {
				return nil, err
			}
			key, label, err := ProxyGroupKey(proxy.EgressGroupLabel, proxy.Scheme, proxy.Host, proxy.Port, proxy.Username, salt)
			if err != nil {
				return nil, err
			}
			membership.GroupType = GroupTypeProxy
			membership.GroupKey = key
			membership.ProxyID = proxy.ID
			membership.Label = label
		default:
			membership.GroupType = GroupTypeSystem
			membership.GroupKey = FixedGroupKey(GroupTypeSystem)
		}
		out[account.ID] = membership
	}
	return out, nil
}

func GroupSummaries(snapshot Snapshot) map[string]GroupSummary {
	out := map[string]GroupSummary{}
	for _, membership := range snapshot {
		if membership.Scope == ScopeNone || membership.GroupKey == "" {
			continue
		}
		summary := out[membership.GroupKey]
		summary.GroupType = membership.GroupType
		summary.GroupKey = membership.GroupKey
		if summary.Label == "" {
			summary.Label = membership.Label
		}
		summary.AccountIDs = append(summary.AccountIDs, membership.AccountID)
		out[membership.GroupKey] = summary
	}
	for key, summary := range out {
		sort.Slice(summary.AccountIDs, func(i, j int) bool { return summary.AccountIDs[i] < summary.AccountIDs[j] })
		out[key] = summary
	}
	return out
}

func GroupCounts(snapshot Snapshot) map[string]int {
	out := map[string]int{}
	for key, summary := range GroupSummaries(snapshot) {
		out[key] = len(summary.AccountIDs)
	}
	return out
}

func CapacityViolations(snapshot Snapshot, limit int) []GroupSummary {
	out := []GroupSummary{}
	for _, summary := range GroupSummaries(snapshot) {
		if len(summary.AccountIDs) > limit {
			out = append(out, summary)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GroupKey < out[j].GroupKey })
	return out
}

type CapacityError struct {
	Violations []GroupSummary
}

func (e *CapacityError) Error() string {
	return "出口组启用账号数超过上限"
}

func CheckCapacity(snapshot Snapshot) error {
	violations := CapacityViolations(snapshot, MaxGroupSize)
	if len(violations) == 0 {
		return nil
	}
	return &CapacityError{Violations: violations}
}

type LabelConflictWarning struct {
	ProxyNames []string
	Message    string
}

func SingleSidedLabelWarnings(proxies []store.Proxy) []LabelConflictWarning {
	type bucket struct {
		labeled   []string
		unlabeled []string
	}
	byEndpoint := map[string]*bucket{}
	for _, proxy := range proxies {
		fingerprint := EndpointFingerprint(proxy.Scheme, proxy.Host, proxy.Port, proxy.Username)
		entry := byEndpoint[fingerprint]
		if entry == nil {
			entry = &bucket{}
			byEndpoint[fingerprint] = entry
		}
		label, err := NormalizeGroupLabel(proxy.EgressGroupLabel)
		if err == nil && label != "" {
			entry.labeled = append(entry.labeled, proxy.Name)
		} else {
			entry.unlabeled = append(entry.unlabeled, proxy.Name)
		}
	}
	out := []LabelConflictWarning{}
	for _, entry := range byEndpoint {
		if len(entry.labeled) == 0 || len(entry.unlabeled) == 0 {
			continue
		}
		names := append(append([]string{}, entry.labeled...), entry.unlabeled...)
		sort.Strings(names)
		out = append(out, LabelConflictWarning{ProxyNames: names, Message: "同 endpoint 同时存在于标签组与非标签组，请统一出口组标签"})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.Join(out[i].ProxyNames, "\x00") < strings.Join(out[j].ProxyNames, "\x00")
	})
	return out
}

func AffectedGroupKeys(before, after Snapshot) []string {
	keys := map[string]bool{}
	ids := map[int64]bool{}
	for id := range before {
		ids[id] = true
	}
	for id := range after {
		ids[id] = true
	}
	for id := range ids {
		oldMembership := before[id]
		newMembership := after[id]
		if oldMembership == newMembership {
			continue
		}
		if oldMembership.GroupKey != "" {
			keys[oldMembership.GroupKey] = true
		}
		if newMembership.GroupKey != "" {
			keys[newMembership.GroupKey] = true
		}
	}
	out := make([]string, 0, len(keys))
	for key := range keys {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
