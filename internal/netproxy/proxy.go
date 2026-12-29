package netproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	KindBBS         = "bbs"
	KindGameCN      = "game.cn"
	KindSessionPrep = "session_prep"

	ModeSystem = "system"
	ModeDirect = "direct"
	ModeProxy  = "proxy"

	PolicyFallbackDirect = "fallback_direct"
	PolicyFailClosed     = "fail_closed"
)

type Endpoint struct {
	ID       int64
	Name     string
	Scheme   string
	Host     string
	Port     int
	Username string
	Password string
	Enabled  bool
}

type Runtime struct {
	Kind          string
	Mode          string
	ProxyID       int64
	ProxyName     string
	FailurePolicy string
	Client        *http.Client
	Cleanup       func()
	Redaction     []string
	FallbackUsed  func() bool
}

func ValidKind(kind string) bool {
	switch kind {
	case KindBBS, KindGameCN, KindSessionPrep:
		return true
	}
	return false
}

func ValidMode(mode string) bool {
	switch mode {
	case ModeSystem, ModeDirect, ModeProxy:
		return true
	}
	return false
}

func ValidFailurePolicy(policy string) bool {
	switch policy {
	case PolicyFallbackDirect, PolicyFailClosed:
		return true
	}
	return false
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if len(host) >= 2 && strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		if addr, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")); err == nil && addr.Is6() {
			return addr.String()
		}
	}
	return host
}

func ValidateEndpoint(scheme, host string, port int, username, password string) error {
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return fmt.Errorf("代理协议只支持 http、https、socks5、socks5h")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("代理主机不能为空")
	}
	if len(host) > 255 {
		return fmt.Errorf("代理主机过长")
	}
	if strings.ContainsAny(host, " \t\r\n/@\\?#") {
		return fmt.Errorf("代理主机包含非法字符")
	}
	if strings.Contains(host, ":") {
		if _, err := netip.ParseAddr(normalizeHost(host)); err != nil {
			return fmt.Errorf("代理主机不是有效 IP 或主机名")
		}
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("代理端口必须在 1-65535 之间")
	}
	if strings.ContainsAny(username, "\r\n\x00") || strings.ContainsAny(password, "\r\n\x00") {
		return fmt.Errorf("代理用户名或密码包含非法控制字符")
	}
	if password != "" && username == "" {
		return fmt.Errorf("设置代理密码时必须同时设置用户名")
	}
	return nil
}

func endpointURL(endpoint Endpoint) (*url.URL, error) {
	if err := ValidateEndpoint(endpoint.Scheme, endpoint.Host, endpoint.Port, endpoint.Username, endpoint.Password); err != nil {
		return nil, err
	}
	host := net.JoinHostPort(normalizeHost(endpoint.Host), strconv.Itoa(endpoint.Port))
	u := &url.URL{Scheme: endpoint.Scheme, Host: host}
	if endpoint.Username != "" {
		if endpoint.Password != "" {
			u.User = url.UserPassword(endpoint.Username, endpoint.Password)
		} else {
			u.User = url.User(endpoint.Username)
		}
	}
	return u, nil
}

func cloneDefaultTransport() *http.Transport {
	base, _ := http.DefaultTransport.(*http.Transport)
	return base.Clone()
}

func directTransport() *http.Transport {
	transport := cloneDefaultTransport()
	transport.Proxy = nil
	return transport
}

type ConnectStatusError struct {
	StatusCode int
	Status     string
}

func (e *ConnectStatusError) Error() string {
	if e.Status != "" {
		return "代理 CONNECT 建立失败：" + e.Status
	}
	return fmt.Sprintf("代理 CONNECT 建立失败：HTTP %d", e.StatusCode)
}

func proxyTransport(endpoint Endpoint) (*http.Transport, error) {
	proxyURL, err := endpointURL(endpoint)
	if err != nil {
		return nil, err
	}
	transport := cloneDefaultTransport()
	transport.Proxy = http.ProxyURL(proxyURL)
	transport.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, connectRes *http.Response) error {
		if connectRes != nil && connectRes.StatusCode != http.StatusOK {
			return &ConnectStatusError{StatusCode: connectRes.StatusCode, Status: connectRes.Status}
		}
		return nil
	}
	return transport, nil
}

func preDispatchProxyError(err error) bool {
	var connectStatus *ConnectStatusError
	if errors.As(err, &connectStatus) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "proxyconnect"
}

type fallbackRoundTripper struct {
	proxy  http.RoundTripper
	direct http.RoundTripper
	used   atomic.Bool
}

func (rt *fallbackRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.used.Load() {
		return rt.direct.RoundTrip(req)
	}
	resp, err := rt.proxy.RoundTrip(req)
	if err == nil {
		return resp, nil
	}
	if !preDispatchProxyError(err) {
		return nil, err
	}
	rt.used.Store(true)
	replay := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, err
		}
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return nil, err
		}
		replay.Body = body
	}
	return rt.direct.RoundTrip(replay)
}

func closeIdleConnections(transport http.RoundTripper) {
	if transport == nil {
		return
	}
	if closer, ok := transport.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func endpointRedaction(endpoint Endpoint, proxyURL *url.URL) []string {
	values := []string{}
	if endpoint.Password != "" {
		values = append(values, endpoint.Password)
		encodedPassword := strings.TrimPrefix(url.UserPassword("x", endpoint.Password).String(), "x:")
		if encodedPassword != endpoint.Password {
			values = append(values, encodedPassword)
		}
	}
	if endpoint.Username != "" {
		values = append(values, endpoint.Username)
		encodedUsername := url.User(endpoint.Username).String()
		if encodedUsername != endpoint.Username {
			values = append(values, encodedUsername)
		}
	}
	if proxyURL != nil && proxyURL.User != nil {
		values = append(values, proxyURL.String())
	}
	return values
}

func NewRuntime(kind, mode, failurePolicy string, endpoint Endpoint) (Runtime, error) {
	if !ValidKind(kind) {
		return Runtime{}, fmt.Errorf("未知代理作用域 %q", kind)
	}
	if mode == "" {
		mode = ModeSystem
	}
	if failurePolicy == "" {
		failurePolicy = PolicyFallbackDirect
	}
	if !ValidMode(mode) {
		return Runtime{}, fmt.Errorf("未知出口模式 %q", mode)
	}
	if !ValidFailurePolicy(failurePolicy) {
		return Runtime{}, fmt.Errorf("未知代理失败策略 %q", failurePolicy)
	}
	out := Runtime{
		Kind:          kind,
		Mode:          mode,
		FailurePolicy: failurePolicy,
		Cleanup:       func() {},
		FallbackUsed:  func() bool { return false },
	}
	switch mode {
	case ModeSystem:
		out.Client = &http.Client{Timeout: 20 * time.Second}
		return out, nil
	case ModeDirect:
		transport := directTransport()
		out.Client = &http.Client{Transport: transport, Timeout: 20 * time.Second}
		out.Cleanup = func() { closeIdleConnections(transport) }
		return out, nil
	}
	if endpoint.ID == 0 {
		return Runtime{}, fmt.Errorf("显式代理模式缺少代理配置")
	}
	if !endpoint.Enabled {
		return Runtime{}, fmt.Errorf("代理 %q 已停用", endpoint.Name)
	}
	proxyURL, err := endpointURL(endpoint)
	if err != nil {
		return Runtime{}, err
	}
	proxied, err := proxyTransport(endpoint)
	if err != nil {
		return Runtime{}, err
	}
	out.ProxyID = endpoint.ID
	out.ProxyName = endpoint.Name
	out.Redaction = endpointRedaction(endpoint, proxyURL)
	if failurePolicy == PolicyFailClosed {
		out.Client = &http.Client{Transport: proxied, Timeout: 20 * time.Second}
		out.Cleanup = func() { closeIdleConnections(proxied) }
		return out, nil
	}
	direct := directTransport()
	fallback := &fallbackRoundTripper{proxy: proxied, direct: direct}
	out.Client = &http.Client{Transport: fallback, Timeout: 20 * time.Second}
	out.Cleanup = func() {
		closeIdleConnections(proxied)
		closeIdleConnections(direct)
	}
	out.FallbackUsed = fallback.used.Load
	return out, nil
}

func NewProbeClient(endpoint Endpoint) (*http.Client, func(), []string, error) {
	if endpoint.ID == 0 {
		return nil, nil, nil, fmt.Errorf("代理配置不存在")
	}
	proxyURL, err := endpointURL(endpoint)
	if err != nil {
		return nil, nil, nil, err
	}
	proxied, err := proxyTransport(endpoint)
	if err != nil {
		return nil, nil, nil, err
	}
	client := &http.Client{Transport: proxied, Timeout: 8 * time.Second}
	cleanup := func() { closeIdleConnections(proxied) }
	return client, cleanup, endpointRedaction(endpoint, proxyURL), nil
}
