package pluginhost

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

var reasonCodePattern = regexp.MustCompile(`^[a-z0-9_.:]{1,64}$`)
var deviceKeyPattern = regexp.MustCompile(`^[a-z0-9_]+$`)

func validModuleStatus(status string) bool {
	switch status {
	case "success", "partial", "failed", "captcha", "credential_expired", "reauth_required":
		return true
	}
	return false
}

func validTaskStatus(status string) bool {
	return validModuleStatus(status) || status == "skipped"
}

func validateResult(raw map[string]json.RawMessage, msg *pluginapi.ResultMessage) string {
	if _, ok := raw["tasks"]; !ok {
		return "result missing tasks"
	}
	if !validModuleStatus(msg.Status) {
		return "invalid result status"
	}
	if len(msg.Tasks) > pluginapi.MaxTasks {
		return "result tasks limit exceeded"
	}
	for _, task := range msg.Tasks {
		if task.Key == "" || task.Name == "" || !validTaskStatus(task.Status) {
			return "invalid task result shape"
		}
		if utf8.RuneCountInString(task.Reason) > 200 {
			return "task reason too long"
		}
		if task.ReasonCode != "" && !reasonCodePattern.MatchString(task.ReasonCode) {
			return "invalid task reason_code"
		}
	}
	return ""
}

func severityRank(status string) int {
	switch status {
	case "credential_expired", "reauth_required":
		return 4
	case "captcha":
		return 3
	case "failed":
		return 2
	case "partial":
		return 1
	default:
		return 0
	}
}

func statusForRank(rank int) string {
	switch rank {
	case 4:
		return "credential_expired"
	case 3:
		return "captcha"
	case 2:
		return "failed"
	case 1:
		return "partial"
	default:
		return "success"
	}
}

func recheckStatus(result pluginapi.ResultMessage) (string, bool) {
	best := 0
	for _, task := range result.Tasks {
		if task.Status == "skipped" {
			continue
		}
		if rank := severityRank(task.Status); rank > best {
			best = rank
		}
	}
	computed := statusForRank(best)
	if severityRank(result.Status) < best {
		return computed, true
	}
	if severityRank(result.Status) > best {
		return result.Status, true
	}
	return result.Status, false
}

func validateDeviceUpdates(updates map[string]any) (map[string]any, string) {
	if updates == nil {
		return nil, ""
	}
	data, err := json.Marshal(updates)
	if err != nil || len(data) > pluginapi.MaxDeviceUpdateBytes {
		return nil, "device_updates invalid or too large"
	}
	for key, value := range updates {
		if !deviceKeyPattern.MatchString(key) {
			return nil, "device_updates key invalid"
		}
		switch v := value.(type) {
		case string:
			lower := strings.ToLower(v)
			if strings.Contains(lower, "cookie=") || strings.Contains(lower, "token=") || strings.Contains(lower, "enc:v1:") || strings.Contains(v, "{{$secret:") {
				return nil, "device_updates contains secret-shaped value"
			}
		case float64, bool, nil:
		default:
			return nil, fmt.Sprintf("device_updates value for %s is not scalar", key)
		}
	}
	return updates, ""
}
