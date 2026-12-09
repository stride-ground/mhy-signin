package web

import (
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestRunGuidanceState(t *testing.T) {
	first := store.ScheduleJob{Wave: "first", Status: "retry_scheduled"}
	retryPending := store.ScheduleJob{Wave: "retry", Status: "pending"}
	retryQueued := store.ScheduleJob{Wave: "retry", Status: "queued"}
	cases := []struct {
		name string
		run  store.RunRecord
		want string
	}{
		{"running", store.RunRecord{Status: "running", TriggerType: "manual"}, "running"},
		{"retry running", store.RunRecord{Status: "running", TriggerType: "retry"}, "retry_running"},
		{"manual", store.RunRecord{Status: "failed", TriggerType: "manual"}, "manual"},
		{"retry final", store.RunRecord{Status: "failed", TriggerType: "retry"}, "retry_final"},
		{"retry pending", store.RunRecord{Status: "partial", TriggerType: "schedule"}, "retry_pending"},
		{"schedule terminal", store.RunRecord{Status: "partial", TriggerType: "schedule"}, "schedule_terminal"},
	}
	for _, tc := range cases {
		retry := retryPending
		hasRetry := true
		if tc.name == "schedule terminal" {
			first.Status = "failed_final"
			hasRetry = false
		}
		if got := runGuidanceState(tc.run, first, true, retry, hasRetry); got != tc.want {
			t.Fatalf("%s got %s want %s", tc.name, got, tc.want)
		}
	}
	if got := runGuidanceState(store.RunRecord{Status: "partial", TriggerType: "schedule"}, first, true, retryQueued, true); got != "retry_running" {
		t.Fatalf("queued retry got %s", got)
	}
}

func TestBuildRunGuidanceRetryPendingNetwork(t *testing.T) {
	run := store.RunRecord{Status: "partial", ErrorType: "failure", TriggerType: "schedule"}
	tasks := []signin.TaskResult{{Key: "mihoyobbs", Status: "partial", Reason: "大别野签到网络失败"}}
	items := buildRunGuidance(run, tasks, "retry_pending", map[string]string{"retry_at_text": "（计划时间：2026-12-09 16:43:29）"})
	if len(items) != 1 {
		t.Fatalf("items=%#v", items)
	}
	for _, want := range []string{"系统已安排自动重试一次（计划时间：2026-12-09 16:43:29）", "当前无需操作", "第一轮失败"} {
		if !strings.Contains(items[0].Text, want) {
			t.Fatalf("guidance missing %q: %#v", want, items[0])
		}
	}
	if strings.Contains(items[0].Text, "过程态") || strings.Contains(items[0].Text, "终态") {
		t.Fatalf("guidance exposes internal workflow jargon: %#v", items[0])
	}
}

func TestBuildRunGuidanceDedupesStateAcrossIssues(t *testing.T) {
	run := store.RunRecord{Status: "partial", ErrorType: "failure", TriggerType: "manual"}
	tasks := []signin.TaskResult{
		{Key: "mihoyobbs", Status: "partial", Reason: "点赞任务失败"},
		{Key: "games.cn.honkai_sr", Status: "failed", Reason: "获取游戏角色列表失败"},
	}
	items := buildRunGuidance(run, tasks, "manual", nil)
	if len(items) != 2 {
		t.Fatalf("items=%#v", items)
	}
	if !strings.Contains(items[0].Text, "本次手动执行未成功") {
		t.Fatalf("first item missing state: %#v", items[0])
	}
	if strings.Contains(items[1].Text, "本次手动执行未成功") {
		t.Fatalf("second item repeated state: %#v", items[1])
	}
}
