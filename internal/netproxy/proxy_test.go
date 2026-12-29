package netproxy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateEndpoint(t *testing.T) {
	valid := []struct {
		scheme string
		host   string
	}{
		{"http", "proxy.example.com"},
		{"https", "localhost"},
		{"socks5", "127.0.0.1"},
		{"socks5h", "[::1]"},
	}
	for _, item := range valid {
		if err := ValidateEndpoint(item.scheme, item.host, 8080, "user", "pass"); err != nil {
			t.Fatalf("expected valid endpoint %s://%s: %v", item.scheme, item.host, err)
		}
	}
	invalid := []struct {
		name     string
		scheme   string
		host     string
		port     int
		username string
		password string
	}{
		{"scheme", "ftp", "proxy.example.com", 8080, "", ""},
		{"empty host", "http", "", 8080, "", ""},
		{"host with slash", "http", "proxy/example.com", 8080, "", ""},
		{"host with userinfo", "http", "user@example.com", 8080, "", ""},
		{"bad port", "http", "proxy.example.com", 0, "", ""},
		{"password without username", "http", "proxy.example.com", 8080, "", "pass"},
		{"host with port", "http", "example.com:8080", 8080, "", ""},
	}
	for _, item := range invalid {
		t.Run(item.name, func(t *testing.T) {
			if err := ValidateEndpoint(item.scheme, item.host, item.port, item.username, item.password); err == nil {
				t.Fatal("expected endpoint validation error")
			}
		})
	}
}

func unusedTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestDirectModeIgnoresEnvironmentProxy(t *testing.T) {
	var proxyHits atomic.Int32
	envProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		http.Error(w, "proxy should not be used", http.StatusBadGateway)
	}))
	defer envProxy.Close()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "direct-ok")
	}))
	defer target.Close()
	t.Setenv("HTTP_PROXY", envProxy.URL)
	t.Setenv("http_proxy", envProxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	runtime, err := NewRuntime(KindBBS, ModeDirect, PolicyFallbackDirect, Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Cleanup()
	resp, err := runtime.Client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("direct response status=%d", resp.StatusCode)
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("strict direct used environment proxy %d times", proxyHits.Load())
	}
}

func TestFallbackDirectOnlyAfterProxyConnectFailure(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		fmt.Fprint(w, "target-ok")
	}))
	defer target.Close()
	endpoint := Endpoint{ID: 7, Name: "dead", Scheme: "http", Host: "127.0.0.1", Port: unusedTCPPort(t), Enabled: true}

	runtime, err := NewRuntime(KindBBS, ModeProxy, PolicyFallbackDirect, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Cleanup()
	resp, err := runtime.Client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || targetHits != 1 {
		t.Fatalf("fallback response status=%d targetHits=%d", resp.StatusCode, targetHits)
	}
	if !runtime.FallbackUsed() {
		t.Fatal("fallback flag was not recorded")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFallbackDirectReplaysFromGetBodyWhenProxyRoundTripperClosedBody(t *testing.T) {
	proxy := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		_ = req.Body.Close()
		return nil, &net.OpError{Op: "proxyconnect", Net: "tcp", Err: errors.New("connection refused")}
	})
	received := ""
	direct := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		received = string(body)
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
	})
	rt := &fallbackRoundTripper{proxy: proxy, direct: direct}
	req, err := http.NewRequest(http.MethodPost, "http://example.invalid/write", bytes.NewBufferString(`{"write":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if received != `{"write":true}` {
		t.Fatalf("direct replay body=%q", received)
	}
	if !rt.used.Load() {
		t.Fatal("fallback flag was not recorded")
	}
}

func TestFallbackDirectPreservesPostBodyAfterPreDispatchFailure(t *testing.T) {
	received := make(chan string, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
		fmt.Fprint(w, "target-ok")
	}))
	defer target.Close()
	endpoint := Endpoint{ID: 9, Name: "dead", Scheme: "http", Host: "127.0.0.1", Port: unusedTCPPort(t), Enabled: true}
	runtime, err := NewRuntime(KindBBS, ModeProxy, PolicyFallbackDirect, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Cleanup()
	resp, err := runtime.Client.Post(target.URL, "application/json", bytes.NewBufferString(`{"write":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := <-received; got != `{"write":true}` {
		t.Fatalf("fallback direct replay body=%q", got)
	}
}

func TestFailClosedDoesNotFallback(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
	}))
	defer target.Close()
	endpoint := Endpoint{ID: 8, Name: "dead", Scheme: "http", Host: "127.0.0.1", Port: unusedTCPPort(t), Enabled: true}

	runtime, err := NewRuntime(KindGameCN, ModeProxy, PolicyFailClosed, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Cleanup()
	if _, err := runtime.Client.Get(target.URL); err == nil {
		t.Fatal("expected fail-closed proxy error")
	}
	if targetHits != 0 {
		t.Fatalf("target received %d requests despite fail-closed proxy failure", targetHits)
	}
	if runtime.FallbackUsed() {
		t.Fatal("fail-closed runtime unexpectedly reports fallback")
	}
}

func TestPreDispatchProxyErrorClassification(t *testing.T) {
	if !preDispatchProxyError(&ConnectStatusError{StatusCode: 407, Status: "407 Proxy Authentication Required"}) {
		t.Fatal("CONNECT status failure must be classified as pre-dispatch")
	}
	if !preDispatchProxyError(&net.OpError{Op: "proxyconnect", Net: "tcp", Err: errors.New("connection refused")}) {
		t.Fatal("proxyconnect net.OpError must be classified as pre-dispatch")
	}
	if preDispatchProxyError(errors.New("EOF")) {
		t.Fatal("generic EOF must not be classified as pre-dispatch; it may happen after upstream write")
	}
	if preDispatchProxyError(&net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}) {
		t.Fatal("post-connect read failure must not be classified as pre-dispatch")
	}
}

func TestRuntimeValidationAndRedaction(t *testing.T) {
	if _, err := NewRuntime("bad", ModeSystem, PolicyFallbackDirect, Endpoint{}); err == nil {
		t.Fatal("expected invalid kind error")
	}
	if _, err := NewRuntime(KindBBS, ModeProxy, PolicyFallbackDirect, Endpoint{}); err == nil {
		t.Fatal("expected missing endpoint error")
	}
	endpoint := Endpoint{ID: 1, Name: "secret", Scheme: "http", Host: "localhost", Port: 8080, Username: "proxy user", Password: "proxy@pass word", Enabled: true}
	runtime, err := NewRuntime(KindSessionPrep, ModeProxy, PolicyFailClosed, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Cleanup()
	joined := fmt.Sprint(runtime.Redaction)
	for _, want := range []string{"proxy user", "proxy%20user", "proxy@pass word", "proxy%40pass%20word"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("redaction values %v do not contain %q", runtime.Redaction, want)
		}
	}
}
