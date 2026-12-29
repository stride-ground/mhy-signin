package guidance

import (
	"strings"
	"testing"
)

func TestRegistryShape(t *testing.T) {
	if registry.Version != 1 {
		t.Fatalf("unexpected registry version %d", registry.Version)
	}
	if len(registry.Issues) == 0 {
		t.Fatal("registry has no issues")
	}
	seen := map[string]bool{}
	for i, issue := range registry.Issues {
		if issue.Key == "" || issue.Title == "" {
			t.Fatalf("issue %d missing key/title: %#v", i, issue)
		}
		if seen[issue.Key] {
			t.Fatalf("duplicate issue key %s", issue.Key)
		}
		seen[issue.Key] = true
	}
	if registry.Issues[len(registry.Issues)-1].Key != "generic_failure" {
		t.Fatal("generic_failure must be the final fallback issue")
	}
	for _, key := range []string{"captcha_community", "captcha_generic", "credential_expired", "proxy_invalid", "proxy_unavailable", "network", "tasklist_api", "sign_api", "game_sign_info", "game_sign_rate", "game_sign_api", "post_task", "game_roles"} {
		if !seen[key] {
			t.Fatalf("missing issue %s", key)
		}
	}
}

func TestClassifyTask(t *testing.T) {
	cases := []struct {
		key, status, reason, want string
	}{
		{"mihoyobbs", "captcha", "触发验证码", "captcha_community"},
		{"games.cn.genshin", "captcha", "触发验证码", "captcha_generic"},
		{"games.cn.genshin", "credential_expired", "Cookie 已失效", "credential_expired"},
		{"mihoyobbs", "partial", "大别野签到网络失败", "network"},
		{"mihoyobbs", "failed", "获取任务列表失败", "tasklist_api"},
		{"mihoyobbs", "partial", "大别野签到失败 retcode=500", "sign_api"},
		{"mihoyobbs", "partial", "点赞任务失败", "post_task"},
		{"games.cn.genshin", "failed", "获取游戏角色列表失败", "game_roles"},
		{"games.cn.genshin", "partial", "获取签到信息失败 retcode=500", "game_sign_info"},
		{"games.cn.genshin", "partial", "签到请求失败或触发频率限制", "game_sign_rate"},
		{"games.cn.genshin", "partial", "签到失败 retcode=500", "game_sign_api"},
		{"mihoyobbs", "partial", "大别野签到失败 retcode=500", "sign_api"},
		{"games.cn.genshin", "failed", "其他错误", "generic_failure"},
	}
	for _, tc := range cases {
		if got := ClassifyTask(tc.key, tc.status, tc.reason); got != tc.want {
			t.Fatalf("ClassifyTask(%q,%q,%q)=%q want %q", tc.key, tc.status, tc.reason, got, tc.want)
		}
	}
}

func TestClassifyProxyReasonCodes(t *testing.T) {
	if got := ClassifyTaskWithCode("mihoyobbs", "failed", "代理配置无效、缺失或已停用，未执行网络请求", "proxy_invalid"); got != "proxy_invalid" {
		t.Fatalf("proxy_invalid classified as %s", got)
	}
	if got := ClassifyTaskWithCode("games.cn.genshin", "failed", "签到网络失败（显式代理不可用）", "proxy_unavailable"); got != "proxy_unavailable" {
		t.Fatalf("proxy_unavailable classified as %s", got)
	}
}

func TestRenderUsesUserActionLanguage(t *testing.T) {
	rendered := Render("network", "retry_pending", map[string]string{"retry_at_text": "（计划时间：2026-12-09 16:43:29）"})
	for _, want := range []string{"系统已安排自动重试一次（计划时间：2026-12-09 16:43:29）", "当前无需操作", "第一轮失败"} {
		if !strings.Contains(rendered.Text, want) {
			t.Fatalf("process guidance missing %q: %s", want, rendered.Text)
		}
	}
	for _, forbidden := range []string{"过程态", "终态", "{{", "}}"} {
		if strings.Contains(rendered.Title+rendered.Text, forbidden) {
			t.Fatalf("guidance exposes internal workflow jargon or template marker %q: %#v", forbidden, rendered)
		}
	}
}

func TestRenderNonRetryableIgnoresRetryState(t *testing.T) {
	for _, state := range []string{"manual", "retry_final", "schedule_terminal"} {
		rendered := Render("credential_expired", state, nil)
		if !strings.Contains(rendered.Text, "扫码重新授权") || strings.Contains(rendered.Text, "自动重试后") {
			t.Fatalf("credential guidance wrong for %s: %s", state, rendered.Text)
		}
	}
}
