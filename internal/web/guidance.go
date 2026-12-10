package web

import (
	"time"

	"github.com/stride-ground/mhy-signin/internal/guidance"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type guidanceView struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Tone  string `json:"tone"`
	Text  string `json:"text"`
}

func runGuidanceState(run store.RunRecord, job store.ScheduleJob, hasJob bool, retry store.ScheduleJob, hasRetry bool) string {
	if run.Status == "running" {
		if run.TriggerType == "retry" {
			return "retry_running"
		}
		return "running"
	}
	if run.TriggerType == "manual" {
		return "manual"
	}
	if run.TriggerType == "retry" {
		return "retry_final"
	}
	if run.TriggerType == "schedule" && hasJob && job.Wave == "first" {
		if hasRetry {
			if retry.Status == "pending" {
				return "retry_pending"
			}
			if retry.Status == "queued" {
				return "retry_running"
			}
		}
		if job.Status == "retry_scheduled" {
			return "retry_pending"
		}
		return "schedule_terminal"
	}
	return "terminal"
}

func guidanceTemplateVars(retryScheduledAt, timezone string) map[string]string {
	vars := map[string]string{"retry_at_text": ""}
	if retryScheduledAt == "" {
		return vars
	}
	at, err := time.Parse(time.RFC3339Nano, retryScheduledAt)
	if err != nil {
		return vars
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	vars["retry_at_text"] = "（计划时间：" + at.In(loc).Format("2006-01-02 15:04:05") + "）"
	return vars
}

func appendGuidanceView(out []guidanceView, rendered guidance.Rendered, emittedStates map[string]bool) []guidanceView {
	text := rendered.Text
	if rendered.StateText != "" && emittedStates[rendered.StateText] {
		text = rendered.ActionText
	} else if rendered.StateText != "" {
		emittedStates[rendered.StateText] = true
	}
	if text == "" {
		return out
	}
	return append(out, guidanceView{Key: rendered.Key, Title: rendered.Title, Tone: rendered.Tone, Text: text})
}

func buildRunGuidance(run store.RunRecord, tasks []signin.TaskResult, state string, vars map[string]string) []guidanceView {
	out := []guidanceView{}
	emittedStates := map[string]bool{}
	if state == "running" || state == "retry_running" {
		return appendGuidanceView(out, guidance.Render("running", state, vars), emittedStates)
	}
	keys := runner.IssueKeysFromSummaryJSON(run.SummaryJSON, tasks)
	if len(keys) == 0 {
		switch {
		case run.ErrorType == "credential_expired":
			keys = []string{"credential_expired"}
		case run.ErrorType == "reauth_required":
			keys = []string{"reauth_required"}
		case run.ErrorType == "captcha" || run.Status == "captcha":
			keys = []string{"captcha_generic"}
		case run.Status == "failed" || run.Status == "partial":
			keys = []string{"generic_failure"}
		}
	}
	for _, key := range keys {
		out = appendGuidanceView(out, guidance.Render(key, state, vars), emittedStates)
	}
	return out
}
