package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/store"
)

const testDeviceID = "123e4567-e89b-42d3-a456-426614174000"
const testDeviceFP = "abcdef1234567"
const testGT = "d019a22590a54475b8e30eeb2854aab9"
const testChallenge = "f019a22590a54475b8e30eeb2854aab9"

func testCapabilityEntry(id int, method, rawurl, requestBody string, status int, responseBody string, headers map[string]string) map[string]any {
	if headers == nil {
		headers = map[string]string{}
	}
	return map[string]any{
		"type": "capability",
		"id":   id,
		"request": map[string]any{
			"method":  method,
			"url":     rawurl,
			"headers": headers,
			"body":    requestBody,
		},
		"response": map[string]any{
			"status":    status,
			"headers":   map[string][]string{},
			"body_text": responseBody,
			"truncated": false,
		},
	}
}

func testTranscript(entries ...map[string]any) string {
	payload, _ := json.Marshal(map[string]any{"entries": entries})
	return string(payload)
}

func testSignHeaders() map[string]string {
	return map[string]string{
		"x-rpc-device_id": testDeviceID,
		"x-rpc-device_fp": testDeviceFP,
		"cookie":          "stoken_v2=secret-stoken; cookie_token_v2=secret-cookie;",
	}
}

func testStatusURL(signedPath string) string {
	return "https://bbs-api.miyoushe.com/apihub/api/querySignInStatus?gids=" + signedPath
}

func testObservationRow(transcript string) store.RunPluginDebug {
	return store.RunPluginDebug{ID: 7, RunID: 42, Kind: "bbs", PluginID: "bbs-exp-b", Version: "0.1.0", SHA256: "abc", Status: "success", TranscriptJSON: transcript, CreatedAt: "2026-12-13T00:00:00+00:00"}
}

func TestPluginObservationWriteConfirmedAndSafeProjection(t *testing.T) {
	headers := testSignHeaders()
	entries := []map[string]any{
		{"type": "log", "level": "info", "message": "设备 " + testDeviceID + " fp " + testDeviceFP + " cookie_token_v2=secret-cookie stuid=123456 account_mid=abc-mid"},
		testCapabilityEntry(1, "GET", "https://bbs-api.miyoushe.com/apihub/wapi/getUserMissionsState?point_sn=myb", "", 200, `{"retcode":0,"message":"OK","data":{"can_get_points":10,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true,"total_num":3}]}}`, headers),
		testCapabilityEntry(2, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":false}}`, headers),
		testCapabilityEntry(3, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":0,"message":"OK","data":{}}`, headers),
		testCapabilityEntry(4, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":true}}`, headers),
		testCapabilityEntry(5, "GET", "https://bbs-api.miyoushe.com/misc/api/createVerification?is_high=true", "", 200, `{"retcode":0,"message":"OK","data":{"gt":"`+testGT+`","challenge":"`+testChallenge+`","success":1,"new_captcha":1,"offline":0,"risk_type":"","captcha_id":""}}`, headers),
		testCapabilityEntry(6, "POST", "https://public-data-api.mihoyo.com/device-fp/api/getFp", `{}`, 200, `{"retcode":0,"message":"OK","data":{"code":"200","device_fp":"`+testDeviceFP+`"}}`, headers),
	}
	out := pluginObservationLogOut(testObservationRow(testTranscript(entries...)))
	evidence := out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "write_confirmed" || evidence["confidence"] != "high" {
		t.Fatalf("evidence=%#v", evidence)
	}
	forums := evidence["forums"].([]map[string]any)
	if len(forums) != 1 || forums[0]["classification"] != "write_confirmed" {
		t.Fatalf("forums=%#v", forums)
	}
	forumEvidence := forums[0]["evidence"].(map[string]any)
	if forumEvidence["precheck_is_signed"] != false || forumEvidence["readback_is_signed"] != true || forumEvidence["signin_retcode"] != 0 {
		t.Fatalf("forum evidence=%#v", forumEvidence)
	}
	encoded, _ := json.Marshal(out)
	for _, forbidden := range []string{testDeviceID, testDeviceFP, testGT, testChallenge, "secret-cookie", "secret-stoken", "123456", "abc-mid", "body_text", "x-rpc-device_id", "x-rpc-device_fp"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("projection leaked %q: %s", forbidden, encoded)
		}
	}
	device := out["device_observations"].(map[string]any)
	if device["device_id_present"] != true || device["device_fp_present"] != true {
		t.Fatalf("device observations=%#v", device)
	}
	challenge := out["challenge_observations"].([]map[string]any)
	if len(challenge) != 1 || challenge[0]["gt_sha256_12"] == "" || challenge[0]["challenge_sha256_12"] == "" || challenge[0]["success"] != float64(1) {
		t.Fatalf("challenge observations=%#v", challenge)
	}
	missions := out["mission_observations"].(map[string]any)
	states := missions["states"].([]map[string]any)
	if len(states) != 2 || states[0]["mission_id"] != 58 {
		t.Fatalf("missions=%#v", missions)
	}
}

func TestPluginObservationClassificationMatrix(t *testing.T) {
	tests := []struct {
		name       string
		entries    []map[string]any
		overall    string
		confidence string
	}{
		{
			name: "write accepted without readback",
			entries: []map[string]any{
				testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":0,"message":"OK","data":{}}`, nil),
			},
			overall:    "write_accepted",
			confidence: "medium",
		},
		{
			name: "accepted write contradicted by unsigned readback",
			entries: []map[string]any{
				testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":0,"message":"OK","data":{}}`, nil),
				testCapabilityEntry(2, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":false}}`, nil),
			},
			overall:    "unknown",
			confidence: "low",
		},
		{
			name: "already signed retcode",
			entries: []map[string]any{
				testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":1008,"message":"already signed","data":{}}`, nil),
			},
			overall:    "already_signed",
			confidence: "high",
		},
		{
			name: "already signed retcode with signed readback",
			entries: []map[string]any{
				testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":1008,"message":"already signed","data":{}}`, nil),
				testCapabilityEntry(2, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":true}}`, nil),
			},
			overall:    "already_signed",
			confidence: "high",
		},
		{
			name: "precheck already signed no write",
			entries: []map[string]any{
				testCapabilityEntry(1, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":true}}`, nil),
			},
			overall:    "already_signed",
			confidence: "high",
		},
		{
			name: "captcha write",
			entries: []map[string]any{
				testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":1034,"message":"captcha","data":{}}`, nil),
			},
			overall:    "captcha",
			confidence: "high",
		},
		{
			name: "mission inferred already signed",
			entries: []map[string]any{
				testCapabilityEntry(1, "GET", "https://bbs-api.miyoushe.com/apihub/wapi/getUserMissionsState?point_sn=myb", "", 200, `{"retcode":0,"message":"OK","data":{"can_get_points":0,"states":[]}}`, nil),
			},
			overall:    "already_signed_inferred",
			confidence: "medium",
		},
		{
			name: "unsigned but no write",
			entries: []map[string]any{
				testCapabilityEntry(1, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":false}}`, nil),
			},
			overall:    "no_write_attempt",
			confidence: "medium",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := pluginObservationLogOut(testObservationRow(testTranscript(tt.entries...)))
			evidence := out["signin_evidence"].(map[string]any)
			if evidence["overall"] != tt.overall || evidence["confidence"] != tt.confidence {
				t.Fatalf("evidence=%#v, want %s/%s", evidence, tt.overall, tt.confidence)
			}
		})
	}
}

func TestPluginObservationMalformedAndNonBBS(t *testing.T) {
	out := pluginObservationLogOut(testObservationRow(`{"entries":[{`))
	evidence := out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "unknown" {
		t.Fatalf("malformed evidence=%#v", evidence)
	}
	row := testObservationRow(testTranscript(testCapabilityEntry(1, "POST", "https://example.test/x", `{}`, 200, `{"retcode":0}`, nil)))
	row.Kind = "game.cn"
	out = pluginObservationLogOut(row)
	evidence = out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "not_applicable" {
		t.Fatalf("non-bbs evidence=%#v", evidence)
	}
}

func TestPluginDebugTranscriptPreservesProtocolAndRedactsCredentials(t *testing.T) {
	headers := testSignHeaders()
	entry := testCapabilityEntry(1, "GET", "https://bbs-api.miyoushe.com/misc/api/createVerification?is_high=true", "", 200, `{"retcode":0,"data":{"gt":"`+testGT+`","challenge":"`+testChallenge+`","stoken":"secret-stoken","cookie_token_v2":"secret-cookie","device_fp":"`+testDeviceFP+`"}}`, headers)
	out := pluginDebugTranscriptLogOut(testObservationRow(testTranscript(entry)))
	encoded, _ := json.Marshal(out)
	text := string(encoded)
	for _, want := range []string{testDeviceID, testDeviceFP, testGT, testChallenge, "body_text", "createVerification"} {
		if !strings.Contains(text, want) {
			t.Fatalf("debug transcript missing %q: %s", want, text)
		}
	}
	for _, forbidden := range []string{"secret-stoken", "secret-cookie"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("debug transcript leaked credential %q: %s", forbidden, text)
		}
	}
	if !strings.Contains(text, "[redacted]") {
		t.Fatalf("debug transcript did not apply credential redaction: %s", text)
	}
}

func TestAgentPluginObservationAndDebugTranscriptAccess(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	account, err := db.CreateAccount(store.Account{DisplayName: "观测账号", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	run1, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	run2, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	confirmed := testTranscript(
		testCapabilityEntry(1, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":false}}`, testSignHeaders()),
		testCapabilityEntry(2, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":0,"message":"OK","data":{}}`, testSignHeaders()),
		testCapabilityEntry(3, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"message":"OK","data":{"is_signed":true}}`, testSignHeaders()),
	)
	if err := db.InsertRunPluginDebug(store.RunPluginDebug{RunID: run1.ID, Kind: "bbs", PluginID: "bbs-exp-b", Version: "0.1.0", SHA256: "abc", Status: "success", TranscriptJSON: confirmed}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertRunPluginDebug(store.RunPluginDebug{RunID: run2.ID, Kind: "bbs", PluginID: "bbs-exp-b", Version: "0.1.0", SHA256: "abc", Status: "success", TranscriptJSON: testTranscript()}); err != nil {
		t.Fatal(err)
	}

	status, created := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "插件观测调试",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"run_records", "plugin_observations", "plugin_debug_transcripts", "audit_logs"},
	})
	if status != 201 {
		t.Fatalf("create token got %d %#v", status, created)
	}
	plain, _ := created["token"].(string)
	authz := map[string]string{"Authorization": "Bearer " + plain}

	path := fmt.Sprintf("/api/agent/logs?types=run_records,plugin_observations,plugin_debug_transcripts&run_id=%d", run1.ID)
	status, out := getWithHeaders(t, ts.URL, path, "", authz)
	if status != 200 {
		t.Fatalf("run-scoped query got %d %#v", status, out)
	}
	if int64(out["run_id"].(float64)) != run1.ID {
		t.Fatalf("run_id metadata wrong %#v", out["run_id"])
	}
	results := out["results"].(map[string]any)
	for _, logType := range []string{"run_records", "plugin_observations", "plugin_debug_transcripts"} {
		block := results[logType].(map[string]any)
		if block["count"].(float64) != 1 {
			t.Fatalf("%s count=%#v", logType, block)
		}
	}
	observation := results["plugin_observations"].(map[string]any)["items"].([]any)[0].(map[string]any)
	evidence := observation["signin_evidence"].(map[string]any)
	if evidence["overall"] != "write_confirmed" {
		t.Fatalf("api observation evidence=%#v", evidence)
	}
	debugItem := results["plugin_debug_transcripts"].(map[string]any)["items"].([]any)[0].(map[string]any)
	encodedDebug, _ := json.Marshal(debugItem)
	if !strings.Contains(string(encodedDebug), testDeviceID) || !strings.Contains(string(encodedDebug), "body_text") {
		t.Fatalf("debug transcript did not expose raw protocol fields: %s", encodedDebug)
	}
	encodedAll, _ := json.Marshal(out)
	for _, forbidden := range []string{"secret-stoken", "secret-cookie"} {
		if strings.Contains(string(encodedAll), forbidden) {
			t.Fatalf("agent response leaked credential %q", forbidden)
		}
	}

	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_debug_transcripts", "", authz)
	if status != 200 || out["limit"].(float64) != 20 {
		t.Fatalf("debug default limit query got %d limit=%#v out=%#v", status, out["limit"], out)
	}
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_debug_transcripts&limit=21", "", authz)
	if status != 422 {
		t.Fatalf("debug oversized limit got %d %#v", status, out)
	}
	status, out = getWithHeaders(t, ts.URL, fmt.Sprintf("/api/agent/logs?types=audit_logs&run_id=%d", run1.ID), "", authz)
	if status != 422 {
		t.Fatalf("unsupported run_id type got %d %#v", status, out)
	}

	status, created2 := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "无插件观测授权",
		"expires_in_hours": 2,
		"usage_limit":      0,
		"log_types":        []string{"run_records"},
	})
	if status != 201 {
		t.Fatalf("create token2 got %d %#v", status, created2)
	}
	plain2, _ := created2["token"].(string)
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_observations", "", map[string]string{"Authorization": "Bearer " + plain2})
	if status != 403 {
		t.Fatalf("out-of-scope observations got %d %#v", status, out)
	}

	status, created3 := createLogAccessToken(t, ts.URL, cookie, csrf, map[string]any{
		"name":             "一次性 debug 参数校验",
		"expires_in_hours": 2,
		"usage_limit":      1,
		"log_types":        []string{"plugin_debug_transcripts"},
	})
	if status != 201 {
		t.Fatalf("create token3 got %d %#v", status, created3)
	}
	plain3, _ := created3["token"].(string)
	authz3 := map[string]string{"Authorization": "Bearer " + plain3}
	status, out = getWithHeaders(t, ts.URL, "/api/agent/logs?types=plugin_debug_transcripts&limit=21", "", authz3)
	if status != 422 {
		t.Fatalf("one-shot invalid limit got %d %#v", status, out)
	}
	status, out = getWithHeaders(t, ts.URL, fmt.Sprintf("/api/agent/logs?types=plugin_debug_transcripts&run_id=%d", run1.ID), "", authz3)
	if status != 200 {
		t.Fatalf("one-shot token was consumed by invalid query or valid query failed: %d %#v", status, out)
	}
}

func TestCredentialRedactionPreservesSecretPlaceholders(t *testing.T) {
	text := redactCredentialMaterial(`stoken={{$secret:stoken}}; cookie_token_v2=actual-secret; "stoken":"{{$secret:stoken}}"`)
	if !strings.Contains(text, `stoken={{$secret:stoken}}`) || !strings.Contains(text, `"stoken":"{{$secret:stoken}}"`) {
		t.Fatalf("secret placeholders must remain useful for debugging: %q", text)
	}
	if strings.Contains(text, "actual-secret") {
		t.Fatalf("actual credential not redacted: %q", text)
	}
}

func TestPluginObservationMixedAndRejected(t *testing.T) {
	entries := []map[string]any{
		testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":0,"message":"OK","data":{}}`, nil),
		testCapabilityEntry(2, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"8"}`, 200, `{"retcode":1008,"message":"already","data":{}}`, nil),
	}
	out := pluginObservationLogOut(testObservationRow(testTranscript(entries...)))
	evidence := out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "mixed" || len(evidence["forums"].([]map[string]any)) != 2 {
		t.Fatalf("mixed evidence=%#v", evidence)
	}

	out = pluginObservationLogOut(testObservationRow(testTranscript(testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":5001,"message":"rejected","data":{}}`, nil))))
	evidence = out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "write_rejected" {
		t.Fatalf("rejected evidence=%#v", evidence)
	}

	out = pluginObservationLogOut(testObservationRow(testTranscript(testCapabilityEntry(1, "POST", "https://bbs-api.miyoushe.com/apihub/app/api/signIn", `{"gids":"5"}`, 200, `{"retcode":-100,"message":"credential expired","data":{}}`, nil))))
	evidence = out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "credential_expired" {
		t.Fatalf("credential evidence=%#v", evidence)
	}
}

func TestDebugTranscriptCredentialKeysKeepShapeAndRedact(t *testing.T) {
	input := map[string]any{
		"request": map[string]any{
			"headers": map[string]any{
				"cookie":          "{{$secret:cookie}}",
				"authorization":   "Bearer actual-secret",
				"x-rpc-device_id": testDeviceID,
			},
		},
		"response": map[string]any{
			"headers": map[string]any{
				"set-cookie": []any{"stoken=actual-secret; Path=/", "other=1"},
			},
		},
	}
	out := redactDebugTranscriptSecrets(input).(map[string]any)
	headers := out["request"].(map[string]any)["headers"].(map[string]any)
	if headers["cookie"] != "{{$secret:cookie}}" {
		t.Fatalf("cookie placeholder not preserved: %#v", headers["cookie"])
	}
	if headers["authorization"] != "[redacted]" {
		t.Fatalf("authorization not redacted: %#v", headers["authorization"])
	}
	if headers["x-rpc-device_id"] != testDeviceID {
		t.Fatalf("debug device id must remain visible: %#v", headers["x-rpc-device_id"])
	}
	cookies, ok := out["response"].(map[string]any)["headers"].(map[string]any)["set-cookie"].([]any)
	if !ok || len(cookies) != 2 || cookies[0] != "[redacted]" || cookies[1] != "[redacted]" {
		t.Fatalf("set-cookie shape/redaction wrong: %#v", out)
	}
}

func TestPluginObservationDirectUnsignedQueryBeatsMissionInference(t *testing.T) {
	entries := []map[string]any{
		testCapabilityEntry(1, "GET", "https://bbs-api.miyoushe.com/apihub/wapi/getUserMissionsState?point_sn=myb", "", 200, `{"retcode":0,"data":{"can_get_points":0,"states":[{"mission_id":58,"is_get_award":true}]}}`, nil),
		testCapabilityEntry(2, "GET", testStatusURL("5"), "", 200, `{"retcode":0,"data":{"is_signed":false}}`, nil),
	}
	out := pluginObservationLogOut(testObservationRow(testTranscript(entries...)))
	evidence := out["signin_evidence"].(map[string]any)
	if evidence["overall"] != "no_write_attempt" {
		t.Fatalf("direct unsigned query should beat mission inference: %#v", evidence)
	}
}

func TestCredentialRedactionKeepsNonCredentialIdentifiersInDebug(t *testing.T) {
	input := map[string]any{"data": map[string]any{"ltuid": "123456789", "account_mid": "abc-mid", "stoken": "secret-stoken"}}
	out := redactDebugTranscriptSecrets(input).(map[string]any)["data"].(map[string]any)
	if out["ltuid"] != "123456789" || out["account_mid"] != "abc-mid" {
		t.Fatalf("non-credential identifiers should remain visible in debug transcript: %#v", out)
	}
	if out["stoken"] != "[redacted]" {
		t.Fatalf("credential not redacted: %#v", out)
	}
	observation := sanitizeObservationText(`ltuid=123456789 "account_mid":"abc-mid"`, 200)
	if strings.Contains(observation, "123456789") || strings.Contains(observation, "abc-mid") {
		t.Fatalf("operational projection should redact account identifiers: %q", observation)
	}
}

func TestDebugTranscriptCompositeCookiePreservesShape(t *testing.T) {
	input := map[string]any{"headers": map[string]any{
		"cookie": "stuid=123456;stoken={{$secret:stoken}};mid=abc-mid;unknown_risk_cookie=risk-value;",
	}}
	out := redactDebugTranscriptSecrets(input).(map[string]any)["headers"].(map[string]any)
	cookie := out["cookie"].(string)
	if !strings.Contains(cookie, "stuid=123456") || !strings.Contains(cookie, "stoken={{$secret:stoken}}") || !strings.Contains(cookie, "mid=abc-mid") {
		t.Fatalf("composite cookie shape not preserved: %q", cookie)
	}
	if strings.Contains(cookie, "risk-value") {
		t.Fatalf("unknown cookie value not redacted: %q", cookie)
	}
	input = map[string]any{"headers": map[string]any{"cookie": "stuid=123456;stoken=actual-secret;mid=abc-mid;"}}
	out = redactDebugTranscriptSecrets(input).(map[string]any)["headers"].(map[string]any)
	cookie = out["cookie"].(string)
	if strings.Contains(cookie, "actual-secret") || !strings.Contains(cookie, "stoken=[redacted]") || !strings.Contains(cookie, "stuid=123456") {
		t.Fatalf("actual composite credential redaction wrong: %q", cookie)
	}
}

func TestDebugTranscriptGenericTokenKeysRedacted(t *testing.T) {
	input := map[string]any{
		"request":  map[string]any{"headers": map[string]any{"access_token": "actual-access-token", "x-custom-token": "actual-custom-token"}},
		"response": map[string]any{"body_text": `{"retcode":0,"data":{"refresh_token":"actual-refresh-token","token":"actual-token","access_token":"{{$secret:access_token}}"}}`},
	}
	out := redactDebugTranscriptSecrets(input)
	encoded, _ := json.Marshal(out)
	text := string(encoded)
	for _, forbidden := range []string{"actual-access-token", "actual-custom-token", "actual-refresh-token", "actual-token"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("generic token credential %q leaked: %s", forbidden, text)
		}
	}
	if !strings.Contains(text, `{{$secret:access_token}}`) {
		t.Fatalf("token secret placeholder not preserved: %s", text)
	}
}
