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
		DeviceSource:     "miyoqian",
		FPEndpoint:       "https://fp.test/getFp",
		FPPlatform:       "2",
		FPAppName:        "bbs_cn",
		FPPackageName:    "com.mihoyo.hyperion",
		FPPackageVersion: "2.106.2",
		WebviewChromeVer: "103.0.5060.129",
		SaltApp:          "app-salt",
		SaltWeb:          "web-salt",
		SaltX6:           "x6-salt",
		AppVersion:       "2.106.2",
		AppID:            "app-id",
		CsmSource:        "home",
		BBSTasksURL:      "https://example.test/tasks",
		BBSSignURL:       "https://example.test/sign",
		BBSPostListURL:   "https://example.test/posts",
		BBSDetailURL:     "https://example.test/detail",
		BBSShareURL:      "https://example.test/share",
		BBSLikeURL:       "https://example.test/like",
		Forums: map[string]forum{
			"5": {ID: "5", ForumID: "34", Name: "大别野"},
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
		Device:     map[string]any{"id": "", "name": "Xiaomi MI 6", "model": "Mi 6", "fp": ""},
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": false, "like": false, "share": false},
		Profile:    raw,
	}
}

func hostOK(fpBody string) *scriptedHost {
	return &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "fp.test"):
			return fpBody
		case strings.Contains(req.URL, "/tasks"):
			return missionsUnsigned
		case strings.Contains(req.URL, "/sign"):
			return `{"retcode":0,"message":"OK","data":{}}`
		default:
			return `{"retcode":0,"message":"OK","data":{"list":[]}}`
		}
	}}
}

func disableSleep(t *testing.T) {
	t.Helper()
	old := sleep
	sleep = func() {}
	t.Cleanup(func() { sleep = old })
}

func findReq(host *scriptedHost, part string) *pluginapi.HTTPJSONParams {
	for i := range host.requests {
		if strings.Contains(host.requests[i].URL, part) {
			return &host.requests[i]
		}
	}
	return nil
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

func TestBootstrapAssignsPresetAndFP(t *testing.T) {
	disableSleep(t)
	host := hostOK(`{"retcode":0,"message":"OK","data":{"code":"200","device_fp":"abcdef0123456"}}`)
	out := execute(testRun(testProfile()), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	// device_updates 必须包含完整档案：id/brand/model/name/os_version/sdk/board/fp/fp_source/fp_time
	for _, key := range []string{"id", "brand", "model", "name", "os_version", "sdk", "board", "fp", "fp_source", "fp_time"} {
		if _, ok := out.DeviceUpdates[key]; !ok {
			t.Fatalf("device_updates missing %s: %#v", key, out.DeviceUpdates)
		}
	}
	if out.DeviceUpdates["fp"] != "abcdef0123456" || out.DeviceUpdates["fp_source"] != "server" {
		t.Fatalf("fp writeback wrong: %#v", out.DeviceUpdates)
	}
	if out.DeviceUpdates["model"] == "Mi 6" {
		t.Fatal("preset must overwrite Mi 6")
	}
	// 签到请求必须携带新指纹与机型一致的 sys_version
	sign := findReq(host, "/sign")
	if sign == nil {
		t.Fatal("no sign request")
	}
	if sign.Headers["x-rpc-device_fp"] != "abcdef0123456" {
		t.Fatalf("sign missing fp header: %#v", sign.Headers)
	}
	if sign.Headers["x-rpc-sys_version"] == "12" {
		t.Fatal("sys_version must follow preset os_version, not hardcoded 12")
	}
	if sign.Body != `{"gids":"5"}` {
		t.Fatalf("sign body must be string gids: %q", sign.Body)
	}
	if sign.Headers["x-rpc-app_version"] != "2.106.2" {
		t.Fatalf("MiyoQian sign version: %q", sign.Headers["x-rpc-app_version"])
	}
	// fp 请求体关键字段
	fpReq := findReq(host, "fp.test")
	if fpReq == nil {
		t.Fatal("no fp request")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(fpReq.Body), &body); err != nil {
		t.Fatalf("fp body not json: %v", err)
	}
	if body["app_name"] != "bbs_cn" || body["platform"] != "2" {
		t.Fatalf("fp body params wrong: %#v", body)
	}
	extStr, _ := body["ext_fields"].(string)
	var ext map[string]any
	if err := json.Unmarshal([]byte(extStr), &ext); err != nil {
		t.Fatalf("ext_fields not json: %v", err)
	}
	if ext["oaid"] == "" || ext["board"] == "" || ext["packageName"] != "com.mihoyo.hyperion" {
		t.Fatalf("ext_fields incomplete: %#v", ext)
	}
}

func TestFPInvalidRejectedAndSignsWithoutFP(t *testing.T) {
	disableSleep(t)
	// 服务器回 code 500（缺 board/oaid 时的真实行为）——必须拒绝并继续签到
	host := hostOK(`{"retcode":0,"message":"OK","data":{"code":"500","msg":"invalid"}}`)
	out := execute(testRun(testProfile()), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	if _, ok := out.DeviceUpdates["fp"]; ok {
		t.Fatal("invalid fp must not be written back")
	}
	sign := findReq(host, "/sign")
	if sign == nil {
		t.Fatal("sign must continue even without fp")
	}
	if _, ok := sign.Headers["x-rpc-device_fp"]; ok {
		t.Fatal("fp header must be absent when provisioning failed")
	}
}

func TestExistingTrustedFPNotReprovisioned(t *testing.T) {
	disableSleep(t)
	run := testRun(testProfile())
	run.Device = map[string]any{
		"id": "existing-id", "brand": "Xiaomi", "model": "23127PN0CC", "name": "Xiaomi 23127PN0CC",
		"os_version": "14", "sdk": "34", "board": "pineapple",
		"fp": "fffeeedddccc0", "fp_source": "server", "fp_time": float64(1),
	}
	host := hostOK(`{"retcode":0,"data":{"code":"200","device_fp":"abcdef0123456"}}`)
	out := execute(run, host)
	if countReq(host, "fp.test") != 0 {
		t.Fatal("trusted fp must not trigger reprovisioning")
	}
	if out.DeviceUpdates != nil {
		t.Fatalf("no updates expected, got %#v", out.DeviceUpdates)
	}
	sign := findReq(host, "/sign")
	if sign.Headers["x-rpc-device_fp"] != "fffeeedddccc0" {
		t.Fatal("existing fp must be used")
	}
}

func TestCaptchaStopsWrites(t *testing.T) {
	disableSleep(t)
	host := &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "fp.test"):
			return `{"retcode":0,"data":{"code":"200","device_fp":"abcdef0123456"}}`
		case strings.Contains(req.URL, "/tasks"):
			return missionsUnsigned
		case strings.Contains(req.URL, "/sign"):
			return `{"retcode":1034,"message":"captcha","data":{}}`
		default:
			return `{"retcode":0,"data":{"list":[]}}`
		}
	}}
	out := execute(testRun(testProfile()), host)
	if out.Status != "captcha" || out.Tasks[0].ReasonCode != "captcha" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	// 挑战后不得有点赞/分享等后续写请求
	if countReq(host, "/like") != 0 || countReq(host, "/share") != 0 {
		t.Fatal("writes must stop after challenge")
	}
}

func TestMissingCredentialReauth(t *testing.T) {
	disableSleep(t)
	run := testRun(testProfile())
	run.SecretRefs = []string{}
	host := hostOK(`{"retcode":0,"data":{"code":"200","device_fp":"abcdef0123456"}}`)
	out := execute(run, host)
	if out.Status != "reauth_required" {
		t.Fatalf("status=%s", out.Status)
	}
}
