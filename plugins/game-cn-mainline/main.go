package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

type gameDef struct {
	ID         string `json:"id"`
	ConfigKey  string `json:"config_key"`
	Name       string `json:"name"`
	ActID      string `json:"act_id"`
	Player     string `json:"player"`
	RewardsURL string `json:"rewards_url"`
	InfoURL    string `json:"info_url"`
	SignURL    string `json:"sign_url"`
	Referer    string `json:"referer"`
	Signgame   string `json:"signgame"`
}

type profile struct {
	SaltWeb        string    `json:"salt_web"`
	AppVersion     string    `json:"app_version"`
	AccountInfoURL string    `json:"account_info_url"`
	Games          []gameDef `json:"games"`
}

type jsonAPI interface {
	DoJSON(pluginapi.HTTPJSONParams) (*pluginapi.HTTPJSONResult, *pluginapi.CapabilityError, error)
}

type moduleResult struct {
	Failed, Partial, Captcha, CredentialExpired, Reauth bool
	Tasks                                               []pluginapi.TaskResult
}

func (r *moduleResult) merge(other moduleResult) {
	r.Failed = r.Failed || other.Failed
	r.Partial = r.Partial || other.Partial
	r.Captcha = r.Captcha || other.Captcha
	r.CredentialExpired = r.CredentialExpired || other.CredentialExpired
	r.Reauth = r.Reauth || other.Reauth
	r.Tasks = append(r.Tasks, other.Tasks...)
}

var sleep = func() { time.Sleep(time.Duration(2+rand.Intn(7)) * time.Second) }

func md5hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}
func dsAppOrWeb(timestamp, nonce, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s", salt, timestamp, nonce))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}
func nowNonce() (string, string) {
	return fmt.Sprint(time.Now().Unix()), fmt.Sprintf("%06x", rand.Intn(0xffffff))
}
func retcode(j map[string]any) int            { f, _ := j["retcode"].(float64); return int(f) }
func message(j map[string]any) string         { s, _ := j["message"].(string); return s }
func dataMap(j map[string]any) map[string]any { d, _ := j["data"].(map[string]any); return d }
func num(v any) float64                       { f, _ := v.(float64); return f }
func boolval(v any) bool                      { b, _ := v.(bool); return b }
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
func hasSecret(run pluginapi.RunMessage, name string) bool {
	for _, ref := range run.SecretRefs {
		if ref == name {
			return true
		}
	}
	return false
}
func secretRef(run pluginapi.RunMessage, name string) string {
	if hasSecret(run, name) {
		return "{{$secret:" + name + "}}"
	}
	return ""
}
func deviceString(device map[string]any, key string) string { s, _ := device[key].(string); return s }
func jsonBody(v any) string                                 { b, _ := json.Marshal(v); return string(b) }
func separator(rawurl string) string {
	if strings.Contains(rawurl, "?") {
		return "&"
	}
	return "?"
}

func taskStatusRank(status string) int {
	switch status {
	case "reauth_required", "credential_expired":
		return 4
	case "captcha":
		return 3
	case "failed":
		return 2
	case "partial":
		return 1
	default:
		return 0
	}
}
func markWithCode(t *pluginapi.TaskResult, status, reason, reasonCode string) {
	if taskStatusRank(status) >= taskStatusRank(t.Status) {
		t.Status = status
		if reasonCode != "" {
			t.ReasonCode = reasonCode
		}
	}
	addReason(t, reason)
}
func addReason(t *pluginapi.TaskResult, reason string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	for _, existing := range strings.Split(t.Reason, "；") {
		if existing == reason {
			return
		}
	}
	if t.Reason != "" {
		t.Reason += "；"
	}
	t.Reason += reason
}

type runner struct {
	run  pluginapi.RunMessage
	host jsonAPI
	p    profile
	logs []string
}

func (r *runner) push(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}
func (r *runner) wait() { sleep() }

func (r *runner) gameHeaders() map[string]string {
	ts, nonce := nowNonce()
	return map[string]string{
		"Accept":            "application/json, text/plain, */*",
		"DS":                dsAppOrWeb(ts, nonce, r.p.SaltWeb),
		"x-rpc-channel":     "miyousheluodi",
		"Origin":            "https://webstatic.mihoyo.com",
		"x-rpc-app_version": r.p.AppVersion,
		"User-Agent":        "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/103.0.5060.129 Mobile Safari/537.36 miHoYoBBS/" + r.p.AppVersion,
		"x-rpc-client_type": "5",
		"Referer":           "https://act.mihoyo.com/",
		"Accept-Language":   "zh-CN,en-US;q=0.8",
		"X-Requested-With":  "com.mihoyo.hyperion",
		"Cookie":            secretRef(r.run, "cn_cookie"),
		"x-rpc-device_id":   deviceString(r.run.Device, "id"),
	}
}

func (r *runner) doJSON(method, rawurl string, headers map[string]string, body string) (map[string]any, int, *pluginapi.CapabilityError, error) {
	res, capErr, err := r.host.DoJSON(pluginapi.HTTPJSONParams{Method: method, URL: rawurl, Headers: headers, Body: body, TimeoutMS: 20000})
	if err != nil || capErr != nil {
		return nil, 0, capErr, err
	}
	out, err := pluginapi.DecodeBody(res)
	if err != nil {
		return nil, res.Status, nil, err
	}
	return out, res.Status, nil, nil
}

func (r *runner) getGameRolesDetailed(h map[string]string, gameID string) ([][3]string, int, error) {
	q := url.Values{"game_biz": {gameID}}
	j, _, _, err := r.doJSON("GET", r.p.AccountInfoURL+"?"+q.Encode(), h, "")
	if err != nil {
		return nil, 0, err
	}
	code := retcode(j)
	if code != 0 {
		return nil, code, nil
	}
	arr, _ := dataMap(j)["list"].([]any)
	out := [][3]string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		out = append(out, [3]string{fmt.Sprint(m["nickname"]), fmt.Sprint(m["game_uid"]), fmt.Sprint(m["region"])})
	}
	return out, 0, nil
}

func (r *runner) getRewards(h map[string]string, g gameDef) []string {
	q := url.Values{"act_id": {g.ActID}}
	j, _, _, err := r.doJSON("GET", g.RewardsURL+separator(g.RewardsURL)+q.Encode(), h, "")
	if err != nil || retcode(j) != 0 {
		return nil
	}
	arr, _ := dataMap(j)["awards"].([]any)
	out := []string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		name := fmt.Sprint(m["name"])
		cnt := fmt.Sprint(m["cnt"])
		if cnt != "1" && cnt != "<nil>" {
			name += "×" + cnt
		}
		out = append(out, name)
	}
	return out
}

func (r *runner) runGame(g gameDef) (res moduleResult) {
	task := pluginapi.TaskResult{Key: "games.cn." + g.ConfigKey, Name: g.Name + "游戏签到", Status: "success"}
	defer func() { res.Tasks = append(res.Tasks, task) }()
	r.push("%s：", g.Name)
	h := r.gameHeaders()
	h["Referer"] = g.Referer
	if strings.HasPrefix(g.Referer, "https://act.mihoyo.com") {
		h["Origin"] = "https://act.mihoyo.com"
	}
	if g.Signgame != "" {
		h["x-rpc-signgame"] = g.Signgame
	}
	roles, rolesRetcode, rolesErr := r.getGameRolesDetailed(h, g.ID)
	if rolesErr != nil {
		res.Partial = true
		markWithCode(&task, "partial", "获取游戏角色列表网络失败", "net_failure")
		r.push("%s：获取游戏角色列表网络失败", g.Name)
		return res
	}
	if rolesRetcode == -100 {
		res.CredentialExpired = true
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("%s：Cookie 已失效", g.Name)
		return res
	}
	if rolesRetcode != 0 {
		res.Partial = true
		markWithCode(&task, "partial", fmt.Sprintf("获取游戏角色列表失败 retcode=%d", rolesRetcode), fmt.Sprintf("retcode:%d", rolesRetcode))
		r.push("%s：获取游戏角色列表失败 retcode=%d", g.Name, rolesRetcode)
		return res
	}
	if len(roles) == 0 {
		task.Status = "skipped"
		task.ReasonCode = "no_bound_role"
		addReason(&task, "未绑定游戏角色")
		r.push("%s：并没有绑定任何%s账号", g.Name, g.Name)
		return res
	}
	rewards := r.getRewards(h, g)
	for _, role := range roles {
		r.wait()
		infoURL := g.InfoURL + separator(g.InfoURL) + "act_id=" + url.QueryEscape(g.ActID) + "&region=" + url.QueryEscape(role[2]) + "&uid=" + url.QueryEscape(role[1])
		info, _, _, err := r.doJSON("GET", infoURL, h, "")
		if err != nil {
			res.Partial = true
			markWithCode(&task, "partial", "获取签到信息网络失败", "net_failure")
			r.push("%s「%s」：签到信息网络失败", g.Player, role[0])
			continue
		}
		if retcode(info) == -100 {
			res.CredentialExpired = true
			markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
			r.push("%s：Cookie 已失效", g.Name)
			return res
		}
		if retcode(info) != 0 {
			res.Partial = true
			markWithCode(&task, "partial", fmt.Sprintf("获取签到信息失败 retcode=%d", retcode(info)), fmt.Sprintf("retcode:%d", retcode(info)))
			r.push("%s「%s」：获取签到信息失败 retcode=%d", g.Player, role[0], retcode(info))
			continue
		}
		d := dataMap(info)
		if boolval(d["first_bind"]) {
			r.push("%s「%s」是第一次绑定米游社，请先手动签到一次", g.Player, role[0])
			continue
		}
		signDays := int(num(d["total_sign_day"])) - 1
		if boolval(d["is_sign"]) {
			signDays++
			r.push("%s「%s」今天已经签到过了~", g.Player, role[0])
		} else {
			r.wait()
			body := jsonBody(map[string]string{"act_id": g.ActID, "region": role[2], "uid": role[1]})
			out, code, _, err := r.doJSON("POST", g.SignURL, h, body)
			if err != nil || code == 429 {
				res.Partial = true
				markWithCode(&task, "partial", "签到请求失败或触发频率限制", "api_error")
				r.push("%s：本次签到失败", role[0])
				continue
			}
			if retcode(out) == 0 {
				success := int(num(dataMap(out)["success"]))
				if success == 0 {
					signDays += 2
					r.push("%s「%s」签到成功~", g.Player, role[0])
				} else {
					res.Captcha = true
					markWithCode(&task, "captcha", "触发验证码，游戏签到未完成", "captcha")
					r.push("%s：触发验证码，本次签到失败", role[0])
					continue
				}
			} else if retcode(out) == -5003 {
				r.push("%s%s今天已经签到过了~", g.Player, role[0])
			} else if retcode(out) == -100 {
				res.CredentialExpired = true
				markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
				r.push("%s：Cookie 已失效", g.Name)
				return res
			} else {
				res.Partial = true
				markWithCode(&task, "partial", fmt.Sprintf("签到失败 retcode=%d", retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
				r.push("%s：签到失败 retcode=%d", role[0], retcode(out))
				continue
			}
		}
		r.push("%s已连续签到%d天", role[0], signDays)
		if signDays-1 >= 0 && signDays-1 < len(rewards) {
			r.push("今天获得的奖励是%s", rewards[signDays-1])
		}
	}
	return res
}

func (r *runner) runGames() moduleResult {
	cfg := r.run.TaskConfig
	if !boolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	if !hasSecret(r.run, "cn_cookie") {
		task := pluginapi.TaskResult{Key: "games.cn", Name: "国服游戏签到", Status: "reauth_required", Reason: "缺少国服 Cookie，请重新授权", ReasonCode: "missing_credential"}
		return moduleResult{Reauth: true, Tasks: []pluginapi.TaskResult{task}}
	}
	res := moduleResult{}
	for _, g := range r.p.Games {
		gameCfg := nested(cfg, g.ConfigKey)
		if !boolValue(gameCfg, "checkin", g.ConfigKey == "genshin") {
			continue
		}
		gameRes := r.runGame(g)
		res.merge(gameRes)
		if res.CredentialExpired {
			return res
		}
	}
	return res
}

func resultStatus(res moduleResult) string {
	switch {
	case res.Reauth:
		return "reauth_required"
	case res.CredentialExpired:
		return "credential_expired"
	case res.Captcha:
		return "captcha"
	case res.Failed:
		return "failed"
	case res.Partial:
		return "partial"
	default:
		return "success"
	}
}

func runJob(run pluginapi.RunMessage, host jsonAPI) pluginapi.ResultMessage {
	var p profile
	if err := json.Unmarshal(run.Profile, &p); err != nil {
		return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{{Key: "games.cn", Name: "国服游戏签到", Status: "failed", Reason: "插件 profile 无效", ReasonCode: "plugin_internal"}}, Logs: []string{"插件 profile 无效"}}
	}
	r := &runner{run: run, host: host, p: p}
	res := r.runGames()
	return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: r.logs, DeviceUpdates: nil}
}

func main() {
	pluginapi.Main(func(run pluginapi.RunMessage, client *pluginapi.Client) pluginapi.ResultMessage {
		return runJob(run, client)
	})
}
