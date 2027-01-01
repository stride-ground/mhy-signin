package taskconfig

import (
	"encoding/json"

	"github.com/stride-ground/mhy-signin/internal/netproxy"
)

func Parse(raw string) (map[string]any, error) {
	out := map[string]any{}
	if raw == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, err
	}
	return out, nil
}

func NestedMapValue(source map[string]any, keys ...string) map[string]any {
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

func BoolDefault(source map[string]any, key string, fallback bool) bool {
	if value, ok := source[key].(bool); ok {
		return value
	}
	return fallback
}

func ModuleEnabled(task map[string]any, kind string) bool {
	switch kind {
	case netproxy.KindBBS:
		return BoolDefault(NestedMapValue(task, "mihoyobbs"), "enable", true)
	case netproxy.KindGameCN:
		return BoolDefault(NestedMapValue(task, "games", "cn"), "enable", true)
	}
	return false
}

func FirstEnabledModule(task map[string]any) string {
	if ModuleEnabled(task, netproxy.KindBBS) {
		return netproxy.KindBBS
	}
	if ModuleEnabled(task, netproxy.KindGameCN) {
		return netproxy.KindGameCN
	}
	return ""
}
