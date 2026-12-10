package qrlogin

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/stride-ground/mhy-signin/internal/mhyproto"
)

type Client struct {
	HTTP    *http.Client
	Profile *mhyproto.Profile
}

func NewClient() *Client {
	profile := mhyproto.DefaultProfile()
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, Profile: &profile}
}
func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}
func (c *Client) profile() mhyproto.Profile {
	if c != nil && c.Profile != nil {
		return *c.Profile
	}
	return mhyproto.DefaultProfile()
}

func NewDeviceID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func (c *Client) headers(deviceID, flow string) map[string]string {
	profile := c.profile()
	h := map[string]string{"Accept": "application/json, text/plain, */*", "Content-Type": "application/json", "x-rpc-app_version": profile.AppQRVersion, "x-rpc-device_id": deviceID, "x-rpc-channel": "miyousheluodi", "x-rpc-sys_version": "12"}
	if flow == "app_bbs" {
		h["User-Agent"] = "okhttp/4.9.3"
		h["x-rpc-app_id"] = profile.AppID
		h["x-rpc-client_type"] = "2"
		h["x-rpc-game_biz"] = "bbs_cn"
	} else if flow == "app" {
		h["User-Agent"] = "HYPContainer/1.3.3.182"
		h["x-rpc-app_id"] = profile.HYPAppID
		h["x-rpc-client_type"] = "3"
	} else {
		h["User-Agent"] = "okhttp/4.9.3"
		h["x-rpc-app_id"] = profile.AppID
		h["x-rpc-client_type"] = "4"
	}
	return h
}
func endpointFlow(flow string) string {
	if flow == "app" || flow == "app_bbs" {
		return "app"
	}
	return flow
}
func (c *Client) base(flow string) string {
	profile := c.profile()
	if endpointFlow(flow) == "app" {
		return profile.PassportCN
	}
	return profile.PassportWeb
}

func doJSON(c *http.Client, method, rawurl string, hdr map[string]string, body []byte) (map[string]any, http.Header, error) {
	req, err := http.NewRequest(method, rawurl, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, resp.Header, err
	}
	return out, resp.Header, nil
}

func getRetcode(j map[string]any) int         { f, _ := j["retcode"].(float64); return int(f) }
func getData(j map[string]any) map[string]any { d, _ := j["data"].(map[string]any); return d }
func str(v any) string                        { s, _ := v.(string); return s }

func (c *Client) CreateQR(flow, deviceID string) (ticket, qrURL, message string, err error) {
	j, _, err := doJSON(c.http(), "POST", fmt.Sprintf("%s/account/ma-cn-passport/%s/createQRLogin", c.base(flow), endpointFlow(flow)), c.headers(deviceID, flow), []byte(`{}`))
	if err != nil {
		return "", "", err.Error(), err
	}
	if getRetcode(j) != 0 {
		return "", "", str(j["message"]), fmt.Errorf("create qr retcode=%d", getRetcode(j))
	}
	d := getData(j)
	return str(d["ticket"]), str(d["url"]), "", nil
}

type QueryResult struct {
	Status   string
	Retcode  int
	Message  string
	Cookies  map[string]string
	UserInfo map[string]any
}

func (c *Client) QueryQR(flow, deviceID, ticket string) QueryResult {
	path := fmt.Sprintf("%s/account/ma-cn-passport/%s/queryQRLoginStatus?ticket=%s", c.base(flow), endpointFlow(flow), url.QueryEscape(ticket))
	body, _ := json.Marshal(map[string]string{"ticket": ticket})
	j, hdr, err := doJSON(c.http(), "POST", path, c.headers(deviceID, flow), body)
	if err != nil {
		return QueryResult{Status: "error", Message: err.Error(), Cookies: map[string]string{}}
	}
	d := getData(j)
	raw := strings.ToLower(str(d["status"]))
	status := "pending"
	rc := getRetcode(j)
	if rc == -3501 || rc == -3505 || raw == "expired" {
		status = "expired"
	} else if strings.Contains(raw, "scanned") {
		status = "scanned"
	} else if raw == "confirmed" {
		status = "confirmed"
	} else if rc != 0 {
		status = "error"
	}
	cookies := map[string]string{}
	for _, line := range hdr.Values("Set-Cookie") {
		first := strings.SplitN(line, ";", 2)[0]
		parts := strings.SplitN(first, "=", 2)
		if len(parts) == 2 {
			cookies[parts[0]] = parts[1]
		}
	}
	if arr, ok := d["tokens"].([]any); ok {
		for _, item := range arr {
			m, _ := item.(map[string]any)
			token := str(m["token"])
			if token == "" {
				continue
			}
			typ := int64(0)
			if f, ok := m["token_type"].(float64); ok {
				typ = int64(f)
			}
			name := map[int64]string{1: "stoken", 2: "ltoken", 4: "cookie_token"}[typ]
			if name != "" {
				if strings.HasPrefix(token, "v2_") {
					name += "_v2"
				}
				cookies[name] = token
			}
		}
	}
	ui, _ := d["user_info"].(map[string]any)
	return QueryResult{Status: status, Retcode: rc, Message: str(j["message"]), Cookies: cookies, UserInfo: ui}
}

func randomNonce() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

func (c *Client) ExchangeToken(stoken, mid string, target int, deviceID string) (string, int, string) {
	profile := c.profile()
	body := fmt.Sprintf(`{"dst_token_type":%d,"src_token":{"token":%q,"token_type":1},"mid":%q}`, target, stoken, mid)
	timestamp := fmt.Sprint(time.Now().Unix())
	nonce := randomNonce()
	h := map[string]string{"accept": "application/json", "content-type": "application/json", "DS": mhyproto.DSPassport(timestamp, nonce, body, profile.SaltPassport), "x-rpc-app_id": profile.AppID, "x-rpc-client_type": "2", "x-rpc-app_version": profile.AppVersion, "x-rpc-game_biz": "bbs_cn", "x-rpc-sys_version": "12", "x-rpc-sdk_version": profile.PassportVersion, "x-rpc-account_version": profile.PassportVersion, "x-rpc-lifecycle_id": NewDeviceID(), "x-rpc-device_id": deviceID, "x-rpc-device_name": "Xiaomi MI 6", "x-rpc-device_model": "Mi 6", "User-Agent": "okhttp/4.9.3"}
	j, _, err := doJSON(c.http(), "POST", profile.PassportExchangeURL, h, []byte(body))
	if err != nil {
		return "", -1, err.Error()
	}
	if getRetcode(j) != 0 {
		return "", getRetcode(j), str(j["message"])
	}
	d := getData(j)
	tok, _ := d["token"].(map[string]any)
	value := str(tok["token"])
	if value == "" {
		return "", -1, "exchange response missing token"
	}
	return value, 0, ""
}

func CompleteCookies(c *Client, cookies map[string]string, userInfo map[string]any, deviceID string) (map[string]string, []string) {
	result := map[string]string{}
	for k, v := range cookies {
		result[k] = v
	}
	errors := []string{}
	stoken := result["stoken_v2"]
	if stoken == "" {
		stoken = result["stoken"]
	}
	mid := str(userInfo["mid"])
	if mid == "" {
		mid = result["ltmid_v2"]
	}
	if mid == "" {
		mid = result["account_mid_v2"]
	}
	if mid == "" {
		mid = result["mid"]
	}
	uid := str(userInfo["aid"])
	if uid == "" {
		uid = str(userInfo["uid"])
	}
	if uid == "" {
		uid = result["ltuid_v2"]
	}
	if uid == "" {
		uid = result["account_id_v2"]
	}
	if stoken == "" || mid == "" {
		return result, []string{"missing stoken or mid"}
	}
	if result["ltoken_v2"] == "" && result["ltoken"] == "" {
		tok, rc, msg := c.ExchangeToken(stoken, mid, 2, deviceID)
		if tok != "" {
			result["ltoken_v2"] = tok
			result["ltuid_v2"] = uid
			result["ltmid_v2"] = mid
		} else {
			errors = append(errors, fmt.Sprintf("ltoken exchange failed retcode=%d", rc))
			_ = msg
		}
	}
	if result["cookie_token_v2"] == "" && result["cookie_token"] == "" {
		tok, rc, msg := c.ExchangeToken(stoken, mid, 4, deviceID)
		if tok != "" {
			result["cookie_token_v2"] = tok
			result["account_id_v2"] = uid
			result["account_mid_v2"] = mid
		} else {
			errors = append(errors, fmt.Sprintf("cookie_token exchange failed retcode=%d", rc))
			_ = msg
		}
	}
	mhyproto.SyncCookieAliases(result)
	return result, errors
}

func FormatAccountCookie(cookies map[string]string) string {
	filtered := map[string]string{}
	for k, v := range cookies {
		if k != "stoken" && k != "stoken_v2" {
			filtered[k] = v
		}
	}
	return mhyproto.FormatCookie(filtered)
}

func PNG(content string, size int) ([]byte, error) {
	if size <= 0 {
		size = 256
	}
	code, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return nil, err
	}
	scaled, err := barcode.Scale(code, size, size)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, scaled); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
