package main

import (
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func recoveryRunMessage(phase int, challenge, resolution map[string]any) func(*testing.T) pluginapi.RunMessage {
	return func(t *testing.T) pluginapi.RunMessage {
		msg := testRunMessage(t)
		msg.Interaction = &pluginapi.InteractionInput{
			Kind:       "geetest_recovery",
			Phase:      phase,
			Challenge:  challenge,
			Resolution: resolution,
		}
		return msg
	}
}

const unsignedMissionsRecovery = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
const signedMissionsRecovery = `{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":20,"total_points":100,"states":[{"mission_id":58,"is_get_award":true}]}}`

func TestRecoveryPhase1CreatesChallengeOn1034(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/apihub/app/api/signIn":            `{"retcode":1034,"message":"captcha","data":{}}`,
		"/misc/api/createVerification":      `{"retcode":0,"message":"OK","data":{"gt":"gt-value","challenge":"challenge-value","new_captcha":true}}`,
		"/apihub/wapi/getUserMissionsState": unsignedMissionsRecovery,
	}}
	out := runJob(recoveryRunMessage(1, nil, nil)(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if out.Interaction == nil || out.Interaction.Kind != "geetest" || out.Interaction.Version != "v3" {
		t.Fatalf("interaction=%#v", out.Interaction)
	}
	if out.Interaction.Challenge["gt"] != "gt-value" || out.Interaction.Challenge["challenge"] != "challenge-value" {
		t.Fatalf("challenge=%#v", out.Interaction.Challenge)
	}
	if out.Interaction.Challenge["new_captcha"] != "1" {
		t.Fatalf("new_captcha=%#v", out.Interaction.Challenge["new_captcha"])
	}
}

func TestRecoveryPhase1DirectSuccess(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/apihub/app/api/signIn":            `{"retcode":0,"message":"OK","data":{}}`,
		"/apihub/wapi/getUserMissionsState": signedMissionsRecovery,
	}}
	out := runJob(recoveryRunMessage(1, nil, nil)(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if out.Interaction != nil {
		t.Fatalf("unexpected interaction=%#v", out.Interaction)
	}
	if out.WriteEvidence != "write_confirmed" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
}

func TestRecoveryPhase1UnknownChallengeShapeFails(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/apihub/app/api/signIn":       `{"retcode":1034,"message":"captcha","data":{}}`,
		"/misc/api/createVerification": `{"retcode":0,"message":"OK","data":{"captcha_id":"v4-id","risk_type":"slide"}}`,
	}}
	out := runJob(recoveryRunMessage(1, nil, nil)(t), host)
	if out.Status != "failed" {
		t.Fatalf("status=%s", out.Status)
	}
	if out.Interaction != nil {
		t.Fatalf("unexpected interaction=%#v", out.Interaction)
	}
	found := false
	for _, task := range out.Tasks {
		if task.ReasonCode == "captcha_v4_unsupported" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected captcha_v4_unsupported reason code: %#v", out.Tasks)
	}
}

func TestRecoveryPhase2VerifyAndRetrySuccess(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/misc/api/verifyVerification":      `{"retcode":0,"message":"OK","data":{"challenge":"business-challenge"}}`,
		"/apihub/app/api/signIn":            `{"retcode":0,"message":"OK","data":{}}`,
		"/apihub/wapi/getUserMissionsState": signedMissionsRecovery,
	}}
	challenge := map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "validate-value", "geetest_seccode": "validate-value|jordan"}
	out := runJob(recoveryRunMessage(2, challenge, resolution)(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if out.WriteEvidence != "write_confirmed" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
	// 验证 verify 请求体与 x-rpc-challenge 头
	var sawVerify, sawChallengeHeader bool
	for _, req := range host.Requests {
		if strings.Contains(req.URL, "/misc/api/verifyVerification") {
			sawVerify = true
			if !strings.Contains(req.Body, `"geetest_validate":"validate-value"`) {
				t.Fatalf("verify body missing validate: %s", req.Body)
			}
			if !strings.Contains(req.Body, `"geetest_seccode":"validate-value|jordan"`) {
				t.Fatalf("verify body missing seccode: %s", req.Body)
			}
		}
		if strings.Contains(req.URL, "/apihub/app/api/signIn") && req.Headers["x-rpc-challenge"] == "business-challenge" {
			sawChallengeHeader = true
		}
	}
	if !sawVerify {
		t.Fatal("verifyVerification was not requested")
	}
	if !sawChallengeHeader {
		t.Fatal("signIn retry missing x-rpc-challenge header")
	}
}

func TestRecoveryPhase2VerifyRejected(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/misc/api/verifyVerification": `{"retcode":1034,"message":"captcha failed","data":{}}`,
	}}
	challenge := map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "bad-validate", "geetest_seccode": "bad-validate|jordan"}
	out := runJob(recoveryRunMessage(2, challenge, resolution)(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	found := false
	for _, task := range out.Tasks {
		if task.ReasonCode == "verify_rejected" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected verify_rejected: %#v", out.Tasks)
	}
}

func TestRecoveryPhase2ChallengeMismatch(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{}}
	challenge := map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
	resolution := map[string]any{"geetest_challenge": "other-challenge", "geetest_validate": "validate-value", "geetest_seccode": "validate-value|jordan"}
	out := runJob(recoveryRunMessage(2, challenge, resolution)(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.CallCount() != 0 {
		t.Fatalf("mismatch should not hit network, calls=%d", host.CallCount())
	}
}

func TestRecoveryPhase2StillCaptcha(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/misc/api/verifyVerification": `{"retcode":0,"message":"OK","data":{"challenge":"business-challenge"}}`,
		"/apihub/app/api/signIn":       `{"retcode":1034,"message":"captcha","data":{}}`,
	}}
	challenge := map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "validate-value", "geetest_seccode": "validate-value|jordan"}
	out := runJob(recoveryRunMessage(2, challenge, resolution)(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	found := false
	for _, task := range out.Tasks {
		if task.ReasonCode == "still_captcha" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected still_captcha: %#v", out.Tasks)
	}
}
