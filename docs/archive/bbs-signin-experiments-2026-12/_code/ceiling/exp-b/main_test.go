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
		WebviewChromeVer: "103.0.5060.129",
		SaltX6:           "x6-salt",
		AppVersion:       "2.120.0",
		AppID:            "app-id",
		CsmSource:        "home",
		BBSSignURL:       "https://example.test/sign",
		BBSStatusURL:     "https://example.test/status",
		Forums: map[string]forum{
			"5": {ID: "5", ForumID: "34", Name: "大别野"},
			"8": {ID: "8", ForumID: "57", Name: "绝区零"},
		},
	}
}

func testRun(p profile) pluginapi.RunMessage {
	raw, _ := json.Marshal(p)
	return pluginapi.RunMessage{
		Job:        pluginapi.Job{Kind: "bbs", Scope: "all"},
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试", STUID: "100", MID: "mid"},
		SecretRefs: []string{"cn_cookie", "stoken"},
		Device:     map[string]any{"id": "", "name": "Xiaomi MI 6", "model": "Mi 6"},
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}},
		Profile:    raw,
	}
}

func disableSleep(t *testing.T) {
	t.Helper()
	old := sleep
	sleep = func() {}
	t.Cleanup(func() { sleep = old })
}

func hostFor(statusBodies []string, signBody string) *scriptedHost {
	calls := 0
	return &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "/status"):
			if calls < len(statusBodies) {
				body := statusBodies[calls]
				calls++
				return body
			}
			return statusBodies[len(statusBodies)-1]
		case strings.Contains(req.URL, "/sign"):
			return signBody
		default:
			return `{"retcode":0,"data":{}}`
		}
	}}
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

func findSign(host *scriptedHost) *pluginapi.HTTPJSONParams {
	for i := range host.requests {
		if strings.Contains(host.requests[i].URL, "/sign") {
			return &host.requests[i]
		}
	}
	return nil
}

func TestAlreadySignedSkipsSubmit(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"data":{"is_signed":true}}`}, `{"retcode":0,"data":{}}`)
	out := execute(testRun(testProfile()), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if countReq(host, "/status") != 1 || countReq(host, "/sign") != 0 {
		t.Fatalf("status=%d sign=%d", countReq(host, "/status"), countReq(host, "/sign"))
	}
}

func TestUnsignedSubmitsAndReadbackConfirms(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{
		`{"retcode":0,"data":{"is_signed":false}}`,
		`{"retcode":0,"data":{"is_signed":true}}`,
	}, `{"retcode":0,"data":{}}`)
	out := execute(testRun(testProfile()), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	if countReq(host, "/status") != 2 || countReq(host, "/sign") != 1 {
		t.Fatalf("status=%d sign=%d", countReq(host, "/status"), countReq(host, "/sign"))
	}
	sign := findSign(host)
	if sign == nil {
		t.Fatal("no sign request")
	}
	// 极简流派的指纹形态：字符串 gids + 2.120.0 + home + 最小头（无 device_model/name）
	if sign.Body != `{"gids":"5"}` {
		t.Fatalf("body=%q", sign.Body)
	}
	if sign.Headers["x-rpc-app_version"] != "2.120.0" || sign.Headers["x-rpc-csm_source"] != "home" {
		t.Fatalf("headers=%#v", sign.Headers)
	}
	if _, ok := sign.Headers["x-rpc-device_model"]; ok {
		t.Fatal("minimal headers must not include device_model")
	}
	if _, ok := sign.Headers["x-rpc-device_fp"]; ok {
		t.Fatal("B 组绝不携带 fp")
	}
	if sign.Headers["DS"] == "" {
		t.Fatal("x6 DS missing")
	}
}

func TestMalformedStatusDoesNotSubmit(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"data":{}}`}, `{"retcode":0,"data":{}}`)
	out := execute(testRun(testProfile()), host)
	if out.Status != "partial" || countReq(host, "/sign") != 0 {
		t.Fatalf("status=%s sign=%d", out.Status, countReq(host, "/sign"))
	}
}

func TestNoTasksNoPostsNoWrites(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"data":{"is_signed":true}}`}, `{"retcode":0,"data":{}}`)
	execute(testRun(testProfile()), host)
	// 极简模式：不得调用任务列表/帖子/点赞/分享任何接口
	for _, part := range []string{"/tasks", "/posts", "/like", "/share", "/detail"} {
		if countReq(host, part) != 0 {
			t.Fatalf("minimal mode must not call %s", part)
		}
	}
}

func TestBackfillsEmptyDeviceIDOnly(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"data":{"is_signed":true}}`}, `{"retcode":0,"data":{}}`)
	out := execute(testRun(testProfile()), host)
	if out.DeviceUpdates == nil {
		t.Fatal("empty device id must be backfilled")
	}
	if len(out.DeviceUpdates) != 1 {
		t.Fatalf("only id may be written, got %#v", out.DeviceUpdates)
	}
	id, _ := out.DeviceUpdates["id"].(string)
	if len(id) != 36 {
		t.Fatalf("backfilled id not uuid4: %q", id)
	}
}

func TestExistingIDNoWrites(t *testing.T) {
	disableSleep(t)
	run := testRun(testProfile())
	run.Device = map[string]any{"id": "existing", "name": "n", "model": "m"}
	host := hostFor([]string{`{"retcode":0,"data":{"is_signed":true}}`}, `{"retcode":0,"data":{}}`)
	out := execute(run, host)
	if out.DeviceUpdates != nil {
		t.Fatalf("no writes expected, got %#v", out.DeviceUpdates)
	}
}

func TestCaptchaStopsAndNoObserve(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"data":{"is_signed":false}}`}, `{"retcode":1034,"data":{}}`)
	run := testRun(testProfile())
	run.TaskConfig["checkin_list"] = []any{float64(5), float64(8)}
	out := execute(run, host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	// 挑战即停：不得签第二个板块；B 组无观测义务，不得调 createVerification
	if countReq(host, "/sign") != 1 {
		t.Fatalf("sign calls=%d", countReq(host, "/sign"))
	}
	if countReq(host, "createVerification") != 0 {
		t.Fatal("B 组不得观测挑战流")
	}
}
