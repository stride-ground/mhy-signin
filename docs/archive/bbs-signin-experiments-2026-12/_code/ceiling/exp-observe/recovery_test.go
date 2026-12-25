package main

import (
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func recoveryProfile() profile {
	p := testProfile()
	p.BBSVerifyVerificationURL = "https://example.test/verifyVerification"
	return p
}

func recoveryHost(signBody, createBody, verifyBody, tasksBody string) *scriptedHost {
	return &scriptedHost{handler: func(req pluginapi.HTTPJSONParams) string {
		switch {
		case strings.Contains(req.URL, "/createVerification"):
			return createBody
		case strings.Contains(req.URL, "/verifyVerification"):
			return verifyBody
		case strings.Contains(req.URL, "/sign"):
			return signBody
		case strings.Contains(req.URL, "/tasks"):
			return tasksBody
		default:
			return `{"retcode":0,"message":"OK","data":{}}`
		}
	}}
}

const recoveryMissionsSigned = `{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":20,"total_points":100,"states":[{"mission_id":58,"is_get_award":true}]}}`

func recoveryMsg(phase int, challenge, resolution map[string]any) pluginapi.RunMessage {
	msg := testRun(recoveryProfile())
	msg.Interaction = &pluginapi.InteractionInput{
		Kind:       "geetest_recovery",
		Phase:      phase,
		Challenge:  challenge,
		Resolution: resolution,
	}
	return msg
}

func TestRecoveryPhase1CreatesChallengeOn1034(t *testing.T) {
	disableSleep(t)
	host := recoveryHost(
		`{"retcode":1034,"message":"captcha","data":{}}`,
		`{"retcode":0,"message":"OK","data":{"gt":"gt-value","challenge":"challenge-value","new_captcha":true}}`,
		"", recoveryMissionsSigned)
	out := execute(recoveryMsg(1, nil, nil), host)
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
	disableSleep(t)
	host := recoveryHost(`{"retcode":0,"message":"OK","data":{}}`, "", "", recoveryMissionsSigned)
	out := execute(recoveryMsg(1, nil, nil), host)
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

func TestRecoveryPhase1V4ShapeFails(t *testing.T) {
	disableSleep(t)
	host := recoveryHost(
		`{"retcode":1034,"message":"captcha","data":{}}`,
		`{"retcode":0,"message":"OK","data":{"captcha_id":"v4-id","risk_type":"slide"}}`,
		"", recoveryMissionsSigned)
	out := execute(recoveryMsg(1, nil, nil), host)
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
		t.Fatalf("expected captcha_v4_unsupported: %#v", out.Tasks)
	}
}

func TestRecoveryPhase2VerifyAndRetrySuccess(t *testing.T) {
	disableSleep(t)
	challenge := map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "validate-value", "geetest_seccode": "validate-value|jordan"}
	host := recoveryHost(
		`{"retcode":0,"message":"OK","data":{}}`, "",
		`{"retcode":0,"message":"OK","data":{"challenge":"business-challenge"}}`,
		recoveryMissionsSigned)
	out := execute(recoveryMsg(2, challenge, resolution), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if out.WriteEvidence != "write_confirmed" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
	var sawVerify, sawChallengeHeader bool
	for _, req := range host.requests {
		if strings.Contains(req.URL, "/verifyVerification") {
			sawVerify = true
			if !strings.Contains(req.Body, `"geetest_validate":"validate-value"`) {
				t.Fatalf("verify body missing validate: %s", req.Body)
			}
		}
		if strings.Contains(req.URL, "/sign") && req.Headers["x-rpc-challenge"] == "business-challenge" {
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
	disableSleep(t)
	challenge := map[string]any{"version": "v3", "challenge": "challenge-value"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "bad-validate"}
	host := recoveryHost("", "", `{"retcode":1034,"message":"captcha failed","data":{}}`, "")
	out := execute(recoveryMsg(2, challenge, resolution), host)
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
	disableSleep(t)
	challenge := map[string]any{"version": "v3", "challenge": "challenge-value"}
	resolution := map[string]any{"geetest_challenge": "other-challenge", "geetest_validate": "validate-value"}
	host := recoveryHost("", "", "", "")
	out := execute(recoveryMsg(2, challenge, resolution), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	if countReq(host, "/sign") != 0 || countReq(host, "/verifyVerification") != 0 {
		t.Fatalf("mismatch should not hit network: %#v", host.requests)
	}
}

func TestRecoveryPhase2StillCaptcha(t *testing.T) {
	disableSleep(t)
	challenge := map[string]any{"version": "v3", "challenge": "challenge-value"}
	resolution := map[string]any{"geetest_challenge": "challenge-value", "geetest_validate": "validate-value"}
	host := recoveryHost(
		`{"retcode":1034,"message":"captcha","data":{}}`, "",
		`{"retcode":0,"message":"OK","data":{"challenge":"business-challenge"}}`, "")
	out := execute(recoveryMsg(2, challenge, resolution), host)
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

func TestRecoveryUnsupportedKindRejected(t *testing.T) {
	disableSleep(t)
	msg := testRun(recoveryProfile())
	msg.Interaction = &pluginapi.InteractionInput{Kind: "other_kind", Phase: 1}
	host := recoveryHost("", "", "", "")
	out := execute(msg, host)
	if out.Status != "failed" {
		t.Fatalf("status=%s", out.Status)
	}
	found := false
	for _, task := range out.Tasks {
		if task.ReasonCode == "interaction_unsupported" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected interaction_unsupported: %#v", out.Tasks)
	}
}

func TestRecoverySkipsChallengeObservation(t *testing.T) {
	disableSleep(t)
	// 恢复通道本身即挑战处理链路，不应再触发普通流量的观测钩子（每运行一次 createVerification 的约束在恢复内由 phase1 自己控制）
	host := recoveryHost(
		`{"retcode":1034,"message":"captcha","data":{}}`,
		`{"retcode":0,"message":"OK","data":{"gt":"gt-value","challenge":"challenge-value","new_captcha":true}}`,
		"", recoveryMissionsSigned)
	out := execute(recoveryMsg(1, nil, nil), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	if got := countReq(host, "/createVerification"); got != 1 {
		t.Fatalf("phase1 should create exactly one challenge, got %d", got)
	}
}
