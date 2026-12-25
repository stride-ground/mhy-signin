package bbsvariantscore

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
	return &pluginapi.HTTPJSONResult{Status: 200, Headers: map[string][]string{}, BodyText: body, BodyJSON: json.RawMessage(body)}, nil, nil
}

func testProfile() Profile {
	return Profile{
		SaltApp:                  "app-salt",
		SaltWeb:                  "web-salt",
		SaltX6:                   "x6-salt",
		AppVersion:               "2.106.2",
		CommunityAppVersion:      "2.120.0",
		AppID:                    "app-id",
		CsmSource:                "home",
		MinimalSignHeaders:       true,
		SignGIDSString:           true,
		BBSTasksURL:              "https://example.test/tasks",
		BBSSignURL:               "https://example.test/sign",
		BBSStatusURL:             "https://example.test/status",
		BBSPostListURL:           "https://example.test/posts",
		BBSDetailURL:             "https://example.test/detail",
		BBSShareURL:              "https://example.test/share",
		BBSLikeURL:               "https://example.test/like",
		BBSCreateVerificationURL: "https://example.test/createVerification",
		Forums: map[string]Forum{
			"5": {ID: "5", ForumID: "34", Name: "大别野"},
			"8": {ID: "8", ForumID: "57", Name: "绝区零"},
		},
	}
}

const missionsUnsigned = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`

func testRun(profile Profile, forums ...int) pluginapi.RunMessage {
	raw, _ := json.Marshal(profile)
	list := make([]any, 0, len(forums))
	for _, id := range forums {
		list = append(list, float64(id))
	}
	return pluginapi.RunMessage{
		Job:        pluginapi.Job{Kind: "bbs", Scope: "all"},
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试", STUID: "100", MID: "mid"},
		SecretRefs: []string{"cn_cookie", "stoken"},
		Device:     map[string]any{"id": "device-id", "name": "设备", "model": "型号", "fp": "fp"},
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": list, "read": false, "like": false, "share": false},
		Profile:    raw,
	}
}

func hostFor(statusBodies []string, signBody string) *scriptedHost {
	statusCalls := 0
	return &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "/tasks"):
			return missionsUnsigned
		case strings.Contains(req.URL, "/status"):
			if statusCalls < len(statusBodies) {
				body := statusBodies[statusCalls]
				statusCalls++
				return body
			}
			return statusBodies[len(statusBodies)-1]
		case strings.Contains(req.URL, "/sign"):
			return signBody
		case strings.Contains(req.URL, "/createVerification"):
			return `{"retcode":0,"message":"OK","data":{"gt":"gt-value","challenge":"challenge-value"}}`
		default:
			return `{"retcode":0,"message":"OK","data":{"list":[]}}`
		}
	}}
}

func countRequests(host *scriptedHost, part string) int {
	count := 0
	for _, req := range host.requests {
		if strings.Contains(req.URL, part) {
			count++
		}
	}
	return count
}

func disableSleep(t *testing.T) {
	t.Helper()
	old := sleep
	sleep = func() {}
	t.Cleanup(func() { sleep = old })
}

func TestLegacyModernProfileSubmitsWithoutPrecheck(t *testing.T) {
	disableSleep(t)
	host := hostFor(nil, `{"retcode":0,"message":"OK","data":{}}`)
	out := Run(testRun(testProfile(), 5), host, Options{})
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if countRequests(host, "/status") != 0 || countRequests(host, "/sign") != 1 {
		t.Fatalf("status calls=%d sign calls=%d", countRequests(host, "/status"), countRequests(host, "/sign"))
	}
	var signReq pluginapi.HTTPJSONParams
	for _, req := range host.requests {
		if strings.Contains(req.URL, "/sign") {
			signReq = req
		}
	}
	if signReq.Body != `{"gids":"5"}` {
		t.Fatalf("sign body=%q", signReq.Body)
	}
	if signReq.Headers["x-rpc-app_version"] != "2.120.0" || signReq.Headers["x-rpc-csm_source"] != "home" {
		t.Fatalf("modern headers=%#v", signReq.Headers)
	}
	if _, ok := signReq.Headers["x-rpc-device_model"]; ok {
		t.Fatalf("minimal sign headers unexpectedly include device model: %#v", signReq.Headers)
	}
}

func TestPrecheckSkipsAlreadySigned(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"message":"OK","data":{"is_signed":true}}`}, `{"retcode":0,"message":"OK","data":{}}`)
	out := Run(testRun(testProfile(), 5), host, Options{Precheck: true})
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if countRequests(host, "/status") != 1 || countRequests(host, "/sign") != 0 {
		t.Fatalf("status calls=%d sign calls=%d", countRequests(host, "/status"), countRequests(host, "/sign"))
	}
}

func TestPrecheckSubmitsOnlyAfterUnsignedAndConfirms(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{
		`{"retcode":0,"message":"OK","data":{"is_signed":false}}`,
		`{"retcode":0,"message":"OK","data":{"is_signed":true}}`,
	}, `{"retcode":0,"message":"OK","data":{}}`)
	out := Run(testRun(testProfile(), 5), host, Options{Precheck: true})
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if countRequests(host, "/status") != 2 || countRequests(host, "/sign") != 1 {
		t.Fatalf("status calls=%d sign calls=%d", countRequests(host, "/status"), countRequests(host, "/sign"))
	}
}

func TestPrecheckMalformedStatusDoesNotSubmit(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"message":"OK","data":{}}`}, `{"retcode":0,"message":"OK","data":{}}`)
	out := Run(testRun(testProfile(), 5), host, Options{Precheck: true})
	if out.Status != "partial" || countRequests(host, "/sign") != 0 {
		t.Fatalf("status=%s sign calls=%d tasks=%#v", out.Status, countRequests(host, "/sign"), out.Tasks)
	}
}

func TestCaptchaStopsFurtherWritesAndObservesOnce(t *testing.T) {
	disableSleep(t)
	host := hostFor([]string{`{"retcode":0,"message":"OK","data":{"is_signed":false}}`}, `{"retcode":1034,"message":"captcha","data":{}}`)
	out := Run(testRun(testProfile(), 5, 8), host, Options{Precheck: true, ChallengeObserve: true})
	if out.Status != "captcha" || out.Tasks[0].ReasonCode != "captcha" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if countRequests(host, "/sign") != 1 || countRequests(host, "/createVerification") != 1 {
		t.Fatalf("sign calls=%d observe calls=%d", countRequests(host, "/sign"), countRequests(host, "/createVerification"))
	}
	joined := strings.Join(out.Logs, "\n")
	if strings.Contains(joined, "gt-value") || strings.Contains(joined, "challenge-value") {
		t.Fatalf("observation leaked challenge values: %v", out.Logs)
	}
}

func TestLegacyProfileCanKeepMainlineShape(t *testing.T) {
	disableSleep(t)
	p := testProfile()
	p.MinimalSignHeaders = false
	p.SignGIDSString = false
	p.CsmSource = "discussion"
	p.AppVersion = "2.117.0"
	p.CommunityAppVersion = "2.117.0"
	host := hostFor(nil, `{"retcode":0,"message":"OK","data":{}}`)
	out := Run(testRun(p, 5), host, Options{})
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	var signReq pluginapi.HTTPJSONParams
	for _, req := range host.requests {
		if strings.Contains(req.URL, "/sign") {
			signReq = req
		}
	}
	if signReq.Body != `{"gids":5}` || signReq.Headers["x-rpc-csm_source"] != "discussion" || signReq.Headers["x-rpc-device_model"] == "" {
		t.Fatalf("legacy body/headers body=%q headers=%#v", signReq.Body, signReq.Headers)
	}
}
