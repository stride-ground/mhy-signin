package pluginhost

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Set-Cookie": {"secret=value"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func testPackage() *Package {
	var manifest pluginapi.Manifest
	manifest.NetworkHosts = []string{"example.com"}
	return &Package{Manifest: manifest}
}

func TestExecuteHTTPSubstitutesSecretsOnlyAfterPolicyValidation(t *testing.T) {
	called := false
	host := &Host{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		called = true
		if got := req.Header.Get("Cookie"); got != "ltuid=1; token=actual-secret" {
			t.Errorf("substituted cookie=%q", got)
		}
		return jsonResponse(`{"retcode":0}`), nil
	})}}
	input := ExecInput{SecretRefs: []string{"cn_cookie"}, Secrets: map[string]string{"cn_cookie": "ltuid=1; token=actual-secret"}}
	req := pluginapi.CapabilityRequest{ID: 1, Capability: "http_json", Params: pluginapi.HTTPJSONParams{Method: "GET", URL: "https://example.com/api", Headers: map[string]string{"Cookie": "{{$secret:cn_cookie}}"}}}
	resp, entry := host.executeHTTP(testPackage(), input, req, testDeadline())
	if !resp.OK || resp.Result.Status != 200 {
		t.Fatalf("response=%+v entry=%v", resp, entry)
	}
	if !called {
		t.Fatal("transport was not called")
	}
	recorded := entry["request"].(map[string]any)["headers"].(map[string]string)["Cookie"]
	if recorded != "{{$secret:cn_cookie}}" {
		t.Fatalf("transcript stored substituted header: %q", recorded)
	}
	if got := resp.Result.Headers["set-cookie"][0]; got != "[redacted]" {
		t.Fatalf("set-cookie not redacted: %q", got)
	}
}

func TestExecuteHTTPPolicyErrorsDoNotTouchNetwork(t *testing.T) {
	called := false
	host := &Host{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		called = true
		return jsonResponse(`{}`), nil
	})}}
	input := ExecInput{SecretRefs: []string{"cn_cookie"}, Secrets: map[string]string{"cn_cookie": "secret"}}
	for _, params := range []pluginapi.HTTPJSONParams{
		{Method: "GET", URL: "https://evil.example.net/"},
		{Method: "GET", URL: "https://example.com:8443/"},
		{Method: "GET", URL: "http://example.com/"},
		{Method: "GET", URL: "https://example.com/{{$secret:cn_cookie}}"},
	} {
		resp, _ := host.executeHTTP(testPackage(), input, pluginapi.CapabilityRequest{ID: 1, Capability: "http_json", Params: params}, testDeadline())
		if resp.OK || resp.Error == nil || resp.Error.Kind != "policy" {
			t.Fatalf("url %s response=%+v", params.URL, resp)
		}
	}
	if called {
		t.Fatal("policy-violating request reached transport")
	}
}

func TestPackHTTPResultFitsCapabilityFrame(t *testing.T) {
	body := `{"retcode":0,"data":{"pad":"` + strings.Repeat("x", 180*1024) + `"}}`
	result := &pluginapi.HTTPJSONResult{Status: 200, Headers: map[string][]string{"content-type": {"application/json"}}, BodyText: body, BodyJSON: []byte(body)}
	packed := packHTTPResult(1, result)
	if len(packed.BodyText) != len(body) {
		t.Fatalf("180KiB body should survive after omitting duplicate body_json, got %d want %d", len(packed.BodyText), len(body))
	}
	if packed.BodyJSON != nil {
		t.Fatal("duplicate body_json should be omitted first when frame is too large")
	}
	if capabilityResponseFrameSize(1, packed) > pluginapi.MaxMessageBytes {
		t.Fatal("packed response still exceeds frame")
	}

	huge := strings.Repeat("y", 700*1024)
	hugeResult := &pluginapi.HTTPJSONResult{Status: 200, Headers: map[string][]string{"content-type": {"application/json"}}, BodyText: huge, BodyJSON: nil}
	hugePacked := packHTTPResult(1, hugeResult)
	if !hugePacked.Truncated || len(hugePacked.BodyText) >= len(huge) {
		t.Fatalf("huge body was not truncated: truncated=%v len=%d", hugePacked.Truncated, len(hugePacked.BodyText))
	}
	if capabilityResponseFrameSize(1, hugePacked) > pluginapi.MaxMessageBytes {
		t.Fatal("huge packed response still exceeds frame")
	}
}
