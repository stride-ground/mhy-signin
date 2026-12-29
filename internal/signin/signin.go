package signin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"time"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
)

type Context struct {
	AccountID   int64
	DisplayName string
	Enabled     bool
	CNCookie    string
	SToken      string
	OSCookie    string
	UID         string
	STUID       string
	MID         string
	Device      map[string]any
	TaskConfig  map[string]any
}

type TaskResult struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	ReasonCode string `json:"reason_code,omitempty"`
}

type Result struct {
	StatusCode        int
	Status            string
	Message           string
	ErrorType         string
	Summary           map[string]any
	Tasks             []TaskResult
	UpdatedCookie     string
	UpdatedSToken     string
	DeviceUpdates     map[string]any
	DeviceUpdateError string
}

type clientLogSink struct {
	lines []string
}

type Client struct {
	HTTP      *http.Client
	QR        *qrlogin.Client
	RandSleep bool
	Profile   *mhyproto.Profile
	logs      *clientLogSink
}

func NewClient() *Client {
	hc := &http.Client{Timeout: 20 * time.Second}
	profile := mhyproto.DefaultProfile()
	return &Client{HTTP: hc, QR: &qrlogin.Client{HTTP: hc, Profile: &profile}, RandSleep: true, Profile: &profile}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}
func (c *Client) qr() *qrlogin.Client {
	if c.QR != nil {
		return c.QR
	}
	profile := c.profile()
	return &qrlogin.Client{HTTP: c.http(), Profile: &profile}
}
func (c *Client) profile() mhyproto.Profile {
	if c != nil && c.Profile != nil {
		return *c.Profile
	}
	return mhyproto.DefaultProfile()
}
func (c *Client) wait() {
	if !c.RandSleep {
		return
	}
	time.Sleep(time.Duration(2+rand.Intn(7)) * time.Second)
}
func (c *Client) logSink() *clientLogSink {
	if c.logs == nil {
		c.logs = &clientLogSink{}
	}
	return c.logs
}

func (c *Client) push(format string, args ...any) {
	sink := c.logSink()
	sink.lines = append(sink.lines, fmt.Sprintf(format, args...))
}

func (c *Client) resetLogs(lines []string) {
	c.logs = &clientLogSink{lines: append([]string(nil), lines...)}
}

func (c *Client) WithHTTP(client *http.Client) *Client {
	if client == nil || client == c.HTTP {
		return c
	}
	c.logSink()
	clone := *c
	clone.HTTP = client
	profile := c.profile()
	clone.QR = &qrlogin.Client{HTTP: client, Profile: &profile}
	return &clone
}

func nested(m map[string]any, keys ...string) map[string]any {
	cur := m
	for _, k := range keys {
		next, _ := cur[k].(map[string]any)
		if next == nil {
			return map[string]any{}
		}
		cur = next
	}
	return cur
}
func boolValue(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}
func intList(m map[string]any, key string) []int {
	arr, _ := m[key].([]any)
	out := []int{}
	for _, v := range arr {
		if f, ok := v.(float64); ok {
			out = append(out, int(f))
		}
	}
	return out
}

func doJSON(c *http.Client, method, rawurl string, headers map[string]string, body []byte) (map[string]any, int, error) {
	req, err := http.NewRequest(method, rawurl, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	var out map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, resp.StatusCode, err
		}
	}
	return out, resp.StatusCode, nil
}
func retcode(j map[string]any) int            { f, _ := j["retcode"].(float64); return int(f) }
func message(j map[string]any) string         { s, _ := j["message"].(string); return s }
func dataMap(j map[string]any) map[string]any { d, _ := j["data"].(map[string]any); return d }
func jsonBody(v any) []byte                   { b, _ := json.Marshal(v); return b }
func nowNonce() (string, string) {
	return fmt.Sprint(time.Now().Unix()), fmt.Sprintf("%06x", rand.Intn(0xffffff))
}

func deviceString(device map[string]any, key string) string { s, _ := device[key].(string); return s }

func bbsHeaders(ctx Context, profile mhyproto.Profile, task bool) map[string]string {
	if task {
		return map[string]string{"Accept": "application/json, text/plain, */*", "Origin": "https://webstatic.mihoyo.com", "User-Agent": "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/103.0.5060.129 Mobile Safari/537.36 miHoYoBBS/" + profile.AppVersion, "Referer": "https://webstatic.mihoyo.com", "Accept-Language": "zh-CN,en-US;q=0.8", "X-Requested-With": "com.mihoyo.hyperion", "Cookie": ctx.CNCookie}
	}
	ts, nonce := nowNonce()
	h := map[string]string{"DS": mhyproto.DSAppOrWeb(ts, nonce, profile.SaltApp), "cookie": fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", ctx.STUID, ctx.SToken, ctx.MID), "x-rpc-client_type": "2", "x-rpc-app_version": profile.AppVersion, "x-rpc-sys_version": "12", "x-rpc-channel": "miyousheluodi", "x-rpc-device_id": deviceString(ctx.Device, "id"), "x-rpc-device_name": deviceString(ctx.Device, "name"), "x-rpc-device_model": deviceString(ctx.Device, "model"), "x-rpc-h265_supported": "1", "Referer": "https://app.mihoyo.com", "x-rpc-verify_key": profile.AppID, "x-rpc-csm_source": "discussion", "Content-Type": "application/json; charset=UTF-8", "User-Agent": "okhttp/4.9.3"}
	if fp := deviceString(ctx.Device, "fp"); fp != "" {
		h["x-rpc-device_fp"] = fp
	}
	return h
}

func gameHeaders(ctx Context, profile mhyproto.Profile) map[string]string {
	ts, nonce := nowNonce()
	return map[string]string{"Accept": "application/json, text/plain, */*", "DS": mhyproto.DSAppOrWeb(ts, nonce, profile.SaltWeb), "x-rpc-channel": "miyousheluodi", "Origin": "https://webstatic.mihoyo.com", "x-rpc-app_version": profile.AppVersion, "User-Agent": "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/103.0.5060.129 Mobile Safari/537.36 miHoYoBBS/" + profile.AppVersion, "x-rpc-client_type": "5", "Referer": "https://act.mihoyo.com/", "Accept-Language": "zh-CN,en-US;q=0.8", "X-Requested-With": "com.mihoyo.hyperion", "Cookie": ctx.CNCookie, "x-rpc-device_id": deviceString(ctx.Device, "id")}
}
