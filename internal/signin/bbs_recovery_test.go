package signin

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

// recoveryTransport 是两阶段恢复的 fake 上游；counts 记录各端点命中次数，
// challengeHeader 记录 signIn 重试是否带了 x-rpc-challenge。
type recoveryTransport struct {
	t                  *testing.T
	signInRetcode      int
	verifyRetcode      int
	verifyChallenge    string
	createShape        string // "v3" | "v4" | "unknown"
	missionsSigned     bool
	counts             map[string]int
	sawChallengeHeader bool
	verifyBody         string
}

func (tr *recoveryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	if tr.counts == nil {
		tr.counts = map[string]int{}
	}
	tr.counts[req.URL.Path]++
	switch req.URL.Path {
	case "/apihub/app/api/signIn":
		if req.Header.Get("x-rpc-challenge") != "" {
			tr.sawChallengeHeader = true
			body = `{"retcode":0,"message":"OK","data":{}}`
		} else {
			body = signInBody(tr.signInRetcode)
		}
	case "/misc/api/createVerification":
		switch tr.createShape {
		case "v3":
			body = `{"retcode":0,"message":"OK","data":{"gt":"gt-value","challenge":"challenge-value","new_captcha":true}}`
		case "v4":
			body = `{"retcode":0,"message":"OK","data":{"captcha_id":"v4-id","risk_type":"slide"}}`
		default:
			body = `{"retcode":0,"message":"OK","data":{}}`
		}
	case "/misc/api/verifyVerification":
		if req.Body != nil {
			b, _ := io.ReadAll(req.Body)
			tr.verifyBody = string(b)
		}
		if tr.verifyRetcode == 0 {
			body = `{"retcode":0,"message":"OK","data":{"challenge":"` + tr.verifyChallenge + `"}}`
		} else {
			body = signInBody(tr.verifyRetcode)
		}
	case "/apihub/wapi/getUserMissionsState":
		if tr.missionsSigned {
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":20,"total_points":100,"states":[{"mission_id":58,"is_get_award":true}]}}`
		} else {
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false}]}}`
		}
	default:
		tr.t.Errorf("unexpected request: %s", req.URL.String())
		body = `{"retcode":999,"message":"unexpected","data":{}}`
	}
	return fakeJSONResponse(body), nil
}

func signInBody(code int) string {
	switch code {
	case 0:
		return `{"retcode":0,"message":"OK","data":{}}`
	case -100:
		return `{"retcode":-100,"message":"登录失效","data":{}}`
	default:
		return `{"retcode":1034,"message":"captcha","data":{}}`
	}
}

func recoveryModuleInput(tr *recoveryTransport, phase int, challenge, resolution map[string]any) (*Client, ModuleInput) {
	client := &Client{HTTP: &http.Client{Transport: tr}, RandSleep: false}
	input := ModuleInput{
		Account: AccountMeta{ID: 1, DisplayName: "测试", Enabled: true, UID: "100"},
		Secrets: SecretValues{CNCookie: "ltuid=1; cookie_token=x;", SToken: "stuid=1; stoken=x; mid=mid;"},
		Device:  map[string]any{"id": "device-id"},
		TaskConfig: map[string]any{
			"checkin":      true,
			"checkin_list": []any{5.0},
		},
		Profile: mhyproto.DefaultProfile(),
		Interaction: &pluginapi.InteractionInput{
			Kind:       "geetest_recovery",
			Phase:      phase,
			Challenge:  challenge,
			Resolution: resolution,
		},
	}
	return client, input
}

func TestBuiltinRecoveryPhase1ChallengeOn1034(t *testing.T) {
	tr := &recoveryTransport{t: t, signInRetcode: 1034, createShape: "v3", missionsSigned: false}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	if out.Interaction == nil || out.Interaction.Version != "v3" {
		t.Fatalf("interaction=%#v", out.Interaction)
	}
	if out.Interaction.Challenge["gt"] != "gt-value" || out.Interaction.Challenge["challenge"] != "challenge-value" {
		t.Fatalf("challenge=%#v", out.Interaction.Challenge)
	}
	// 阶段一必须先重试 signIn，不能直接创建挑战
	if tr.counts["/apihub/app/api/signIn"] != 1 {
		t.Fatalf("signIn count=%d", tr.counts["/apihub/app/api/signIn"])
	}
}

func TestBuiltinRecoveryPhase1DirectSuccessConfirmed(t *testing.T) {
	tr := &recoveryTransport{t: t, signInRetcode: 0, createShape: "v3", missionsSigned: true}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "success" {
		t.Fatalf("status=%s", out.Status)
	}
	if out.WriteEvidence != "write_confirmed" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
	if tr.counts["/misc/api/createVerification"] != 0 {
		t.Fatal("direct success should not create challenge")
	}
}

func TestBuiltinRecoveryPhase1SuccessUnconfirmedReadback(t *testing.T) {
	tr := &recoveryTransport{t: t, signInRetcode: 0, createShape: "v3", missionsSigned: false}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "success" {
		t.Fatalf("status=%s", out.Status)
	}
	if out.WriteEvidence != "write_accepted" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
}

func TestBuiltinRecoveryPhase1CredentialExpired(t *testing.T) {
	tr := &recoveryTransport{t: t, signInRetcode: -100, createShape: "v3"}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "credential_expired" {
		t.Fatalf("status=%s", out.Status)
	}
	if tr.counts["/misc/api/createVerification"] != 0 {
		t.Fatal("credential expired should not create challenge")
	}
}

func TestBuiltinRecoveryPhase1V4Unsupported(t *testing.T) {
	tr := &recoveryTransport{t: t, signInRetcode: 1034, createShape: "v4"}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "failed" {
		t.Fatalf("status=%s", out.Status)
	}
	if out.Interaction != nil {
		t.Fatal("v4 should not produce interaction")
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

func v3ChallengeEcho() map[string]any {
	return map[string]any{"version": "v3", "gt": "gt-value", "challenge": "challenge-value", "new_captcha": "1"}
}

func v3Resolution() map[string]any {
	return map[string]any{
		"geetest_challenge": "challenge-value",
		"geetest_validate":  "validate-value",
		"geetest_seccode":   "validate-value|jordan",
	}
}

func TestBuiltinRecoveryPhase2Success(t *testing.T) {
	tr := &recoveryTransport{t: t, verifyRetcode: 0, verifyChallenge: "business-challenge", missionsSigned: true}
	client, input := recoveryModuleInput(tr, 2, v3ChallengeEcho(), v3Resolution())
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	if out.WriteEvidence != "write_confirmed" {
		t.Fatalf("write_evidence=%q", out.WriteEvidence)
	}
	if !tr.sawChallengeHeader {
		t.Fatal("signIn retry missing x-rpc-challenge")
	}
	if !strings.Contains(tr.verifyBody, `"geetest_validate":"validate-value"`) {
		t.Fatalf("verify body=%s", tr.verifyBody)
	}
	if !strings.Contains(tr.verifyBody, `"geetest_seccode":"validate-value|jordan"`) {
		t.Fatalf("verify body missing seccode: %s", tr.verifyBody)
	}
}

func TestBuiltinRecoveryPhase2VerifyRejected(t *testing.T) {
	tr := &recoveryTransport{t: t, verifyRetcode: 1034}
	client, input := recoveryModuleInput(tr, 2, v3ChallengeEcho(), v3Resolution())
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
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

func TestBuiltinRecoveryPhase2ChallengeMismatch(t *testing.T) {
	tr := &recoveryTransport{t: t, verifyRetcode: 0, verifyChallenge: "x"}
	client, input := recoveryModuleInput(tr, 2, v3ChallengeEcho(), map[string]any{
		"geetest_challenge": "different-challenge",
		"geetest_validate":  "validate-value",
		"geetest_seccode":   "validate-value|jordan",
	})
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
	if tr.counts["/misc/api/verifyVerification"] != 0 {
		t.Fatal("mismatch must not hit verify endpoint")
	}
}

func TestBuiltinRecoveryPhase2StillCaptcha(t *testing.T) {
	tr := &recoveryTransport{t: t, verifyRetcode: 0, verifyChallenge: "business-challenge"}
	// signIn 无 challenge 头时返回 1034；但 phase2 重试带头后 fake 返回成功。
	// 构造验证后仍 1034：让带头的重试也失败——通过覆盖 transport 实现太复杂，
	// 这里直接验证 still_captcha 路径：verify 成功但 signIn 重试仍 1034。
	tr2 := &recoveryStillCaptchaTransport{t: t}
	client := &Client{HTTP: &http.Client{Transport: tr2}, RandSleep: false}
	_, input := recoveryModuleInput(tr, 2, v3ChallengeEcho(), v3Resolution())
	out := NewBuiltinBBSModule(client).Run(input)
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

type recoveryStillCaptchaTransport struct{ t *testing.T }

func (tr *recoveryStillCaptchaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	switch req.URL.Path {
	case "/misc/api/verifyVerification":
		body = `{"retcode":0,"message":"OK","data":{"challenge":"business-challenge"}}`
	case "/apihub/app/api/signIn":
		body = `{"retcode":1034,"message":"captcha","data":{}}`
	default:
		tr.t.Errorf("unexpected request: %s", req.URL.String())
		body = `{"retcode":999,"message":"unexpected","data":{}}`
	}
	return fakeJSONResponse(body), nil
}

func TestBuiltinRecoveryUnsupportedInteractionKind(t *testing.T) {
	tr := &recoveryTransport{t: t}
	client, input := recoveryModuleInput(tr, 1, nil, nil)
	input.Interaction.Kind = "other_kind"
	out := NewBuiltinBBSModule(client).Run(input)
	if out.Status != "failed" {
		t.Fatalf("status=%s", out.Status)
	}
}
