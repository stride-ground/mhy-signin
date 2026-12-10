package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func testRunMessage(t *testing.T, mutate func(*profile)) pluginapi.RunMessage {
	t.Helper()
	data, err := os.ReadFile("profile.json")
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		var p profile
		if err := json.Unmarshal(data, &p); err != nil {
			t.Fatal(err)
		}
		mutate(&p)
		data, _ = json.Marshal(p)
	}
	return pluginapi.RunMessage{
		Job:        pluginapi.Job{Kind: "game.cn", Scope: "all"},
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试"},
		SecretRefs: []string{"cn_cookie"},
		Device:     map[string]any{"id": "device-id"},
		TaskConfig: map[string]any{"enable": true, "genshin": map[string]any{"checkin": true}},
		Profile:    data,
	}
}

func gameFakeHost(signBody string) *pluginapi.FakeHost {
	return &pluginapi.FakeHost{Responses: map[string]string{
		"/binding/api/getUserGameRolesByCookie": `{"retcode":0,"message":"OK","data":{"list":[{"nickname":"测试角色","game_uid":"100000001","region":"cn_gf01"}]}}`,
		"/event/luna/home":                      `{"retcode":0,"message":"OK","data":{"awards":[]}}`,
		"/event/luna/info":                      `{"retcode":0,"message":"OK","data":{"first_bind":false,"is_sign":false,"total_sign_day":1}}`,
		"/event/luna/sign":                      signBody,
	}}
}

func TestGamePluginSuccessUsesSecretReferenceOnly(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := gameFakeHost(`{"retcode":0,"message":"OK","data":{"success":0}}`)
	out := runJob(testRunMessage(t, nil), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if len(out.Tasks) != 1 || out.Tasks[0].Key != "games.cn.genshin" || out.Tasks[0].Status != "success" {
		t.Fatalf("tasks=%#v", out.Tasks)
	}
	if len(host.Requests) == 0 {
		t.Fatal("no host requests")
	}
	cookie := host.Requests[0].Headers["Cookie"]
	if cookie != "{{$secret:cn_cookie}}" || strings.Contains(cookie, "cookie_token") {
		t.Fatalf("cookie header not opaque secret reference: %q", cookie)
	}
}

func TestGamePluginCaptchaAndAlreadySignedSemantics(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	captcha := runJob(testRunMessage(t, nil), gameFakeHost(`{"retcode":0,"message":"OK","data":{"success":1}}`))
	if captcha.Status != "captcha" || captcha.Tasks[0].Status != "captcha" || captcha.Tasks[0].ReasonCode != "captcha" {
		t.Fatalf("captcha result=%#v tasks=%#v", captcha.Status, captcha.Tasks)
	}
	already := runJob(testRunMessage(t, nil), gameFakeHost(`{"retcode":-5003,"message":"already signed","data":{}}`))
	if already.Status != "success" || already.Tasks[0].Status != "success" {
		t.Fatalf("-5003 result=%#v tasks=%#v", already.Status, already.Tasks)
	}
}

func TestGamePluginMultiRoleAndDynamicProfileGame(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := gameFakeHost(`{"retcode":0,"message":"OK","data":{"success":0}}`)
	host.Responses["/binding/api/getUserGameRolesByCookie"] = `{"retcode":0,"message":"OK","data":{"list":[{"nickname":"一号","game_uid":"1","region":"cn_gf01"},{"nickname":"二号","game_uid":"2","region":"cn_gf01"}]}}`
	run := testRunMessage(t, func(p *profile) {
		testGame := p.Games[3]
		testGame.ID = "test_cn"
		testGame.ConfigKey = "testgame"
		testGame.Name = "测试游戏"
		p.Games = append(p.Games, testGame)
	})
	run.TaskConfig["testgame"] = map[string]any{"checkin": true}
	out := runJob(run, host)
	keys := map[string]string{}
	for _, task := range out.Tasks {
		keys[task.Key] = task.Status
	}
	if keys["games.cn.genshin"] != "success" || keys["games.cn.testgame"] != "success" {
		t.Fatalf("dynamic tasks=%#v", out.Tasks)
	}
	signCalls := 0
	for _, req := range host.Requests {
		if strings.HasSuffix(req.URL, "/event/luna/sign") {
			signCalls++
		}
	}
	if signCalls != 4 {
		t.Fatalf("multi-role sign calls=%d", signCalls)
	}
}

func TestGamePluginCredentialExpiredAndRateLimitSemantics(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()

	expiredHost := gameFakeHost(`{"retcode":0,"message":"OK","data":{"success":0}}`)
	expiredHost.Responses["/binding/api/getUserGameRolesByCookie"] = `{"retcode":-100,"message":"expired","data":{}}`
	expired := runJob(testRunMessage(t, nil), expiredHost)
	if expired.Status != "credential_expired" || expired.Tasks[0].Status != "credential_expired" || expired.Tasks[0].ReasonCode != "credential_expired" {
		t.Fatalf("-100 result=%#v tasks=%#v", expired.Status, expired.Tasks)
	}

	rateHost := gameFakeHost(`{"retcode":0,"message":"OK","data":{"success":0}}`)
	rateHost.Responses["/event/luna/sign"] = `{"retcode":0,"message":"OK","data":{"success":0}}`
	rateHost.Responses["/event/luna/sign"] = `{"retcode":0,"message":"OK","data":{"success":0}}`
	rateHost.Statuses = map[string]int{"/event/luna/sign": 429}
	rate := runJob(testRunMessage(t, nil), rateHost)
	if rate.Status != "partial" || rate.Tasks[0].Status != "partial" || rate.Tasks[0].ReasonCode != "api_error" {
		t.Fatalf("HTTP 429 result=%#v tasks=%#v", rate.Status, rate.Tasks)
	}
}
