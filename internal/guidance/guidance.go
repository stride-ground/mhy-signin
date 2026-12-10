package guidance

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed registry.json
var registryJSON []byte

type StateTemplate struct {
	Text string `json:"text"`
}

type Match struct {
	Keys           []string `json:"keys"`
	KeyPrefixes    []string `json:"key_prefixes"`
	Statuses       []string `json:"statuses"`
	ReasonContains []string `json:"reason_contains"`
	ReasonCodes    []string `json:"reason_codes"`
}

type Issue struct {
	Key           string `json:"key"`
	Title         string `json:"title"`
	Tone          string `json:"tone"`
	Retryable     bool   `json:"retryable"`
	Match         Match  `json:"match"`
	Action        string `json:"action"`
	ProcessAction string `json:"process_action"`
	ManualAction  string `json:"manual_action"`
	FinalAction   string `json:"final_action"`
}

type Registry struct {
	Version int                      `json:"version"`
	States  map[string]StateTemplate `json:"states"`
	Issues  []Issue                  `json:"issues"`
}

type Rendered struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	Tone       string `json:"tone"`
	Text       string `json:"text"`
	StateText  string `json:"state_text"`
	ActionText string `json:"action_text"`
}

func mustLoad() Registry {
	var r Registry
	if err := json.Unmarshal(registryJSON, &r); err != nil {
		panic(err)
	}
	return r
}

var registry = mustLoad()

func Issues() []Issue { return append([]Issue(nil), registry.Issues...) }

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func matches(issue Issue, key, status, reason, reasonCode string) bool {
	if len(issue.Match.Keys) > 0 && !contains(issue.Match.Keys, key) {
		return false
	}
	if len(issue.Match.KeyPrefixes) > 0 {
		found := false
		for _, prefix := range issue.Match.KeyPrefixes {
			if strings.HasPrefix(key, prefix) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(issue.Match.Statuses) > 0 && !contains(issue.Match.Statuses, status) {
		return false
	}
	if len(issue.Match.ReasonCodes) > 0 && !contains(issue.Match.ReasonCodes, reasonCode) {
		return false
	}
	if len(issue.Match.ReasonContains) > 0 {
		found := false
		for _, part := range issue.Match.ReasonContains {
			if strings.Contains(reason, part) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func ClassifyTaskWithCode(key, status, reason, reasonCode string) string {
	if reasonCode != "" {
		for _, issue := range registry.Issues {
			if len(issue.Match.ReasonCodes) > 0 && matches(issue, key, status, reason, reasonCode) {
				return issue.Key
			}
		}
	}
	for _, issue := range registry.Issues {
		if len(issue.Match.ReasonCodes) == 0 && matches(issue, key, status, reason, reasonCode) {
			return issue.Key
		}
	}
	return "generic_failure"
}

func ClassifyTask(key, status, reason string) string {
	return ClassifyTaskWithCode(key, status, reason, "")
}

func renderTemplate(text string, vars map[string]string) string {
	for key, value := range vars {
		text = strings.ReplaceAll(text, "{{"+key+"}}", value)
	}
	for {
		start := strings.Index(text, "{{")
		end := strings.Index(text, "}}")
		if start < 0 || end < start {
			return text
		}
		text = text[:start] + text[end+2:]
	}
}

func issueByKey(key string) Issue {
	for _, issue := range registry.Issues {
		if issue.Key == key {
			return issue
		}
	}
	return registry.Issues[len(registry.Issues)-1]
}

func isProcessState(state string) bool {
	return state == "running" || state == "retry_pending" || state == "retry_running"
}

func Render(issueKey, state string, vars map[string]string) Rendered {
	issue := issueByKey(issueKey)
	if vars == nil {
		vars = map[string]string{}
	}
	if issueKey == "running" && (state == "running" || state == "retry_running") {
		text := renderTemplate(registry.States[state].Text, vars)
		return Rendered{Key: "running", Title: "执行状态", Tone: "warn", Text: text, StateText: text}
	}
	if !issue.Retryable {
		text := renderTemplate(issue.Action, vars)
		return Rendered{Key: issue.Key, Title: issue.Title, Tone: issue.Tone, Text: text, ActionText: text}
	}
	stateText := registry.States["terminal"].Text
	if state != "" {
		if item, ok := registry.States[state]; ok {
			stateText = item.Text
		}
	}
	action := issue.FinalAction
	if isProcessState(state) {
		action = issue.ProcessAction
	} else if state == "manual" {
		action = issue.ManualAction
	}
	stateText = renderTemplate(stateText, vars)
	actionText := renderTemplate(action, vars)
	return Rendered{Key: issue.Key, Title: issue.Title, Tone: issue.Tone, Text: stateText + actionText, StateText: stateText, ActionText: actionText}
}
