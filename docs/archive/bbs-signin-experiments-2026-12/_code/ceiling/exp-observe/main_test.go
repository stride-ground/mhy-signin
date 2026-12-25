package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

type scriptedHost struct {
	requests []pluginapi.HTTPJSONParams
	handler  func(pluginapi.HTTPJSONParams) string
}

func (h *scriptedHost) DoJSON(params pluginapi.HTTPJSONParams) (*pluginapi.HTTPJSONResult, *pluginapi.CapabilityError, error) {
	h.requests = append(h.requests, params)
	body := h.handler(params)
	return &pluginapi.HTTPJSONResult{Status: 200, Headers: map[string][]string{}, BodyText: body}, nil, nil
}

func testProfile() profile {
	return profile{
		WebviewChromeVer:         "103.0.5060.129",
		SaltApp:                  "app-salt",
		SaltWeb:                  "web-salt",
		SaltX6:                   "x6-salt",
		AppVersion:               "2.117.0",
		AppID:                    "app-id",
		CsmSource:                "discussion",
		BBSTasksURL:              "https://example.test/tasks",
		BBSSignURL:               "https://example.test/sign",
		BBSPostListURL:           "https://example.test/posts",
		BBSDetailURL:             "https://example.test/detail",
		BBSShareURL:              "https://example.test/share",
		BBSLikeURL:               "https://example.test/like",
		BBSCreateVerificationURL: "https://example.test/createVerification",
		Forums: map[string]forum{
			"5": {ID: "5", ForumID: "34", Name: "大别野"},
			"8": {ID: "8", ForumID: "57", Name: "绝区零"},
		},
	}
}

const missionsUnsigned = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`

func testRun(p profile) pluginapi.RunMessage {
	raw, _ := json.Marshal(p)
	return pluginapi.RunMessage{
		Job:        pluginapi.Job{Kind: "bbs", Scope: "all"},
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试", STUID: "100", MID: "mid"},
		SecretRefs: []string{"cn_cookie", "stoken"},
		Device:     map[string]any{"id": "dev-id", "name": "Xiaomi MI 6", "model": "Mi 6"},
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": false, "like": false, "share": false},
		Profile:    raw,
	}
}

func disableSleep(t *testing.T) {
	t.Helper()
	old := sleep
	sleep = func() {}
	t.Cleanup(func() { sleep = old })
}

func countReq(host *scriptedHost, part string) int {
	n := 0
	for _, r := range host.requests {
		if strings.Contains(r.URL, part) {
			n++
		}
	}
	return n
}

func findReq(host *scriptedHost, part string) *pluginapi.HTTPJSONParams {
	for i := range host.requests {
		if strings.Contains(host.requests[i].URL, part) {
			return &host.requests[i]
		}
	}
	return nil
}

func TestMainlineShapePreserved(t *testing.T) {
	disableSleep(t)
	host := &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "/tasks"):
			return missionsUnsigned
		case strings.Contains(req.URL, "/sign"):
			return `{"retcode":0,"message":"OK","data":{}}`
		default:
			return `{"retcode":0,"data":{"list":[]}}`
		}
	}}
	out := execute(testRun(testProfile()), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	sign := findReq(host, "/sign")
	if sign == nil {
		t.Fatal("no sign request")
	}
	// 忠实 mainline：数字 gids、discussion csm、sys 12、全量头含 device_model
	if sign.Body != `{"gids":5}` {
		t.Fatalf("body must be numeric gids: %q", sign.Body)
	}
	if sign.Headers["x-rpc-csm_source"] != "discussion" {
		t.Fatalf("csm=%q", sign.Headers["x-rpc-csm_source"])
	}
	if sign.Headers["x-rpc-sys_version"] != "12" {
		t.Fatalf("sys_version=%q", sign.Headers["x-rpc-sys_version"])
	}
	if sign.Headers["x-rpc-device_model"] == "" {
		t.Fatal("full headers must include device_model")
	}
	if sign.Headers["x-rpc-app_version"] != "2.117.0" {
		t.Fatalf("version=%q", sign.Headers["x-rpc-app_version"])
	}
}

func TestChallengeObservedOnceNoLeak(t *testing.T) {
	disableSleep(t)
	host := &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "/tasks"):
			return missionsUnsigned
		case strings.Contains(req.URL, "/sign"):
			return `{"retcode":1034,"message":"captcha","data":{}}`
		case strings.Contains(req.URL, "/createVerification"):
			return `{"retcode":0,"data":{"gt":"gt-secret-value","challenge":"challenge-secret-value"}}`
		default:
			return `{"retcode":0,"data":{"list":[]}}`
		}
	}}
	run := testRun(testProfile())
	run.TaskConfig["checkin_list"] = []any{float64(5), float64(8)}
	out := execute(run, host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	// 观测恰好一次（即使多板块触发）
	if countReq(host, "/createVerification") != 1 {
		t.Fatalf("observe calls=%d", countReq(host, "/createVerification"))
	}
	// 日志只记录形态不泄漏挑战值
	joined := strings.Join(out.Logs, "\n")
	if strings.Contains(joined, "gt-secret-value") || strings.Contains(joined, "challenge-secret-value") {
		t.Fatalf("challenge values leaked: %v", out.Logs)
	}
	if !strings.Contains(joined, "gt=present") {
		t.Fatalf("shape observation missing: %v", out.Logs)
	}
	// 挑战即停：第二个板块不得提交
	if countReq(host, "/sign") != 1 {
		t.Fatalf("sign calls=%d", countReq(host, "/sign"))
	}
}

func TestNoDeviceWrites(t *testing.T) {
	disableSleep(t)
	host := &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		if strings.Contains(req.URL, "/tasks") {
			return missionsUnsigned
		}
		if strings.Contains(req.URL, "/sign") {
			return `{"retcode":0,"data":{}}`
		}
		return `{"retcode":0,"data":{"list":[]}}`
	}}
	out := execute(testRun(testProfile()), host)
	if out.DeviceUpdates != nil {
		t.Fatalf("observe 组不做任何设备写回, got %#v", out.DeviceUpdates)
	}
	// 也不得申请 fp
	if countReq(host, "getFp") != 0 {
		t.Fatal("observe 组不得调用 getFp")
	}
}

func TestSuccessNoObserve(t *testing.T) {
	disableSleep(t)
	host := &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		if strings.Contains(req.URL, "/tasks") {
			return missionsUnsigned
		}
		if strings.Contains(req.URL, "/sign") {
			return `{"retcode":0,"message":"OK","data":{}}`
		}
		return `{"retcode":0,"data":{"list":[]}}`
	}}
	execute(testRun(testProfile()), host)
	if countReq(host, "/createVerification") != 0 {
		t.Fatal("未遇挑战不得观测")
	}
}
