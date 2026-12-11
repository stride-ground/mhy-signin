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

func TestCapabilityResponseFitsConfiguredFrameWithoutDuplication(t *testing.T) {
	body := `{"retcode":0,"data":{"pad":"` + strings.Repeat("x", 900*1024) + `"}}`
	result := &pluginapi.HTTPJSONResult{Status: 200, Headers: map[string][]string{"content-type": {"application/json"}}, BodyText: body}
	limits := pluginapi.DefaultRuntimeLimits()
	if err := pluginapi.ValidateRuntimeLimits(limits); err != nil {
		t.Fatal(err)
	}
	if capabilityResponseFrameSize(1, result) > limits.MaxMessageBytes {
		t.Fatal("900KiB in-policy response should fit configured frame")
	}
	if len(result.BodyText) != len(body) {
		t.Fatalf("response body was changed: got %d want %d", len(result.BodyText), len(body))
	}
}

func TestValidateRuntimeLimitsRejectsInconsistentConfig(t *testing.T) {
	limits := pluginapi.RuntimeLimits{MaxMessageBytes: 1024 * 1024, MaxStdoutBytes: 1024 * 1024, MaxHTTPResponseBytes: 1024 * 1024}
	if err := pluginapi.ValidateRuntimeLimits(limits); err == nil {
		t.Fatal("inconsistent transport limits should be rejected")
	}
}

func TestExecuteHTTPUsesConfiguredResponseLimit(t *testing.T) {
	body := strings.Repeat("x", 2048)
	host := &Host{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return jsonResponse(body), nil
	})}, Limits: pluginapi.RuntimeLimits{MaxMessageBytes: 1024 * 1024, MaxStdoutBytes: 1024 * 1024, MaxHTTPResponseBytes: 1024}}
	input := ExecInput{}
	req := pluginapi.CapabilityRequest{ID: 1, Capability: "http_json", Params: pluginapi.HTTPJSONParams{Method: "GET", URL: "https://example.com/api"}}
	resp, _ := host.executeHTTP(testPackage(), input, req, testDeadline())
	if !resp.OK || resp.Result == nil {
		t.Fatalf("response=%+v", resp)
	}
	if !resp.Result.Truncated || len(resp.Result.BodyText) != 1024 {
		t.Fatalf("configured response limit not applied: truncated=%v len=%d", resp.Result.Truncated, len(resp.Result.BodyText))
	}
}

func TestPluginEnvironmentCarriesOnlyNonSecretRuntimeLimits(t *testing.T) {
	limits := pluginapi.RuntimeLimits{MaxMessageBytes: 4096, MaxStdoutBytes: 8192, MaxHTTPResponseBytes: 1024, MaxCapabilityCalls: 7, MaxLogBytes: 2048, RunSecondsCap: 600}
	env := pluginEnvironment(limits)
	joined := strings.Join(env, " ")
	for _, want := range []string{"MHY_PLUGIN_MAX_MESSAGE_BYTES=4096", "MHY_PLUGIN_STDOUT_BYTES=8192", "MHY_PLUGIN_HTTP_RESPONSE_BYTES=1024", "MHY_PLUGIN_MAX_CAPABILITY_CALLS=7", "MHY_PLUGIN_MAX_LOG_BYTES=2048", "MHY_PLUGIN_RUN_SECONDS_CAP=600"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("plugin env missing %q: %v", want, env)
		}
	}
	if strings.Contains(joined, "SECRET") || strings.Contains(joined, "PASSWORD") || strings.Contains(joined, "TOKEN") {
		t.Fatalf("plugin env contains sensitive key names: %v", env)
	}
}
