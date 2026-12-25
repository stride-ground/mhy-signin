// bbs-exp-b：BetterGI 式极简方案实验插件（天花板测试 B 组，重点账号组）。
// 自包含实现：逐板块预查布尔 → 条件提交 → 回读确认 → 挑战即停；只打卡不做任务，写足迹最小。
// 设计依据见 VARIANT_DESIGN.md §3；纯工具函数来自 bbsutil（选用而非强制），流程实现归本插件所有。
package main

import (
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"net/url"
	"time"

	"github.com/stride-ground/mhy-signin/pluginapi"
	"github.com/stride-ground/mhy-signin/plugins/bbsutil"
)

type forum struct {
	ID      string `json:"id"`
	ForumID string `json:"forum_id"`
	Name    string `json:"name"`
}

type profile struct {
	WebviewChromeVer         string           `json:"webview_chrome_version"`
	SaltX6                   string           `json:"salt_x6"`
	AppVersion               string           `json:"app_version"`
	AppID                    string           `json:"app_id"`
	CsmSource                string           `json:"csm_source"`
	BBSSignURL               string           `json:"bbs_sign_url"`
	BBSStatusURL             string           `json:"bbs_status_url"`
	BBSCreateVerificationURL string           `json:"bbs_create_verification_url"`
	BBSVerifyVerificationURL string           `json:"bbs_verify_verification_url"`
	Forums                   map[string]forum `json:"forums"`
}

type jsonAPI interface {
	DoJSON(pluginapi.HTTPJSONParams) (*pluginapi.HTTPJSONResult, *pluginapi.CapabilityError, error)
}

type moduleResult struct {
	Failed, Partial, Captcha, CredentialExpired, Reauth bool
	Tasks                                               []pluginapi.TaskResult
}

var sleep = func() { time.Sleep(time.Duration(2+mrand.Intn(7)) * time.Second) }

func markWithCode(t *pluginapi.TaskResult, status, reason, reasonCode string) {
	if bbsutil.TaskStatusRank(status) >= bbsutil.TaskStatusRank(t.Status) {
		t.Status = status
		if reasonCode != "" {
			t.ReasonCode = reasonCode
		}
	}
	t.Reason = bbsutil.AddReason(reason, t.Reason)
}

type runner struct {
	run     pluginapi.RunMessage
	host    jsonAPI
	p       profile
	logs    []string
	stop    bool
	device  map[string]any
	updates map[string]any
}

func (r *runner) push(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}

// bootstrap 只补空 device id（底座残缺修复，非设备建设）；不做机型对齐、不申请 fp。
func (r *runner) bootstrap() {
	r.device = bbsutil.CopyDevice(r.run.Device)
	r.updates = map[string]any{}
	if bbsutil.DeviceString(r.device, "id") == "" {
		id := bbsutil.UUID4()
		r.device["id"] = id
		r.updates["id"] = id
		r.push("设备 id 缺失，已生成并回写")
	}
	if len(r.updates) == 0 {
		r.updates = nil
	}
}

// ---------------- 请求构造（最小头） ----------------

func (r *runner) webviewUA() string {
	chrome := bbsutil.FirstNonEmpty(r.p.WebviewChromeVer, "103.0.5060.129")
	return "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/" + chrome + " Mobile Safari/537.36 miHoYoBBS/" + r.p.AppVersion
}

func (r *runner) statusHeaders() map[string]string {
	return map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"Origin":     "https://webstatic.mihoyo.com",
		"Referer":    "https://webstatic.mihoyo.com",
		"User-Agent": r.webviewUA(),
		"Cookie":     bbsutil.SecretRef(r.run.SecretRefs, "cn_cookie"),
	}
}

func (r *runner) signHeaders() map[string]string {
	return map[string]string{
		"cookie":            fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", r.run.Account.STUID, bbsutil.SecretRef(r.run.SecretRefs, "stoken"), r.run.Account.MID),
		"x-rpc-client_type": "2",
		"x-rpc-app_version": r.p.AppVersion,
		"x-rpc-device_id":   bbsutil.DeviceString(r.device, "id"),
		"x-rpc-channel":     "miyousheluodi",
		"x-rpc-verify_key":  r.p.AppID,
		"x-rpc-csm_source":  bbsutil.FirstNonEmpty(r.p.CsmSource, "home"),
		"Referer":           "https://app.mihoyo.com",
		"Content-Type":      "application/json",
		"User-Agent":        "okhttp/4.9.3",
	}
}

func (r *runner) doJSON(method, rawurl string, headers map[string]string, body string) (map[string]any, int, map[string][]string, *pluginapi.CapabilityError, error) {
	res, capErr, err := r.host.DoJSON(pluginapi.HTTPJSONParams{Method: method, URL: rawurl, Headers: headers, Body: body, TimeoutMS: 20000})
	if err != nil || capErr != nil {
		return nil, 0, nil, capErr, err
	}
	out, err := pluginapi.DecodeBody(res)
	if err != nil {
		return nil, res.Status, res.Headers, nil, err
	}
	return out, res.Status, res.Headers, nil, nil
}

// ---------------- 预查/条件提交/回读流程 ----------------

type signStatus int

const (
	statusUnknown signStatus = iota
	statusUnsigned
	statusSigned
	statusChallenge
	statusCredential
	statusNetwork
)

func (r *runner) querySignStatus(f forum) signStatus {
	j, status, headers, capErr, err := r.doJSON("GET", r.p.BBSStatusURL+"?gids="+url.QueryEscape(f.ID), r.statusHeaders(), "")
	if err != nil || capErr != nil {
		r.push("%s：签到状态查询网络失败，未提交签到", f.Name)
		return statusNetwork
	}
	if bbsutil.Retcode(j) == -100 {
		return statusCredential
	}
	if bbsutil.LimitedOrChallenged(status, headers, j) {
		return statusChallenge
	}
	if bbsutil.Retcode(j) != 0 {
		r.push("%s：签到状态接口拒绝 retcode=%d，未提交签到", f.Name, bbsutil.Retcode(j))
		return statusUnknown
	}
	signed, ok := bbsutil.DataMap(j)["is_signed"].(bool)
	if !ok {
		r.push("%s：签到状态结构无法确认，未提交签到", f.Name)
		return statusUnknown
	}
	if signed {
		return statusSigned
	}
	return statusUnsigned
}

func (r *runner) markChallenge(task *pluginapi.TaskResult, res *moduleResult, context string) {
	res.Captcha = true
	r.stop = true
	markWithCode(task, "captcha", "触发验证码，社区签到未完成", "captcha")
	r.push("%s触发验证码/风控挑战，停止后续社区写请求", context)
}

func (r *runner) submitSign(f forum, extraHeaders map[string]string) (map[string]any, int, map[string][]string, *pluginapi.CapabilityError, error) {
	body := fmt.Sprintf(`{"gids":"%s"}`, f.ID)
	ts, nonce := bbsutil.NowNonce()
	h := r.signHeaders()
	h["DS"] = bbsutil.DSX6(ts, nonce, "", body, r.p.SaltX6)
	for key, value := range extraHeaders {
		h[key] = value
	}
	return r.doJSON("POST", r.p.BBSSignURL, h, body)
}

// signOne 单板块流程：预查→条件提交→回读。返回是否继续下一板块。
func (r *runner) signOne(f forum, task *pluginapi.TaskResult, res *moduleResult) bool {
	switch r.querySignStatus(f) {
	case statusCredential:
		res.CredentialExpired = true
		markWithCode(task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("社区签到状态查询显示 Cookie 已失效")
		return false
	case statusChallenge:
		r.markChallenge(task, res, f.Name+"签到状态查询")
		return false
	case statusNetwork:
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到状态查询网络失败，未提交签到", "net_failure")
		return true
	case statusUnknown:
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到状态无法确认，未提交签到", "api_error")
		return true
	case statusSigned:
		r.push("%s今日已打卡", f.Name)
		return true
	}
	out, status, headers, capErr, err := r.submitSign(f, nil)
	if err != nil || capErr != nil {
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到提交结果不确定，未重发", "net_failure")
		r.push("%s：签到提交网络失败，按可能已提交处理，未重发", f.Name)
		return false
	}
	if bbsutil.LimitedOrChallenged(status, headers, out) {
		r.markChallenge(task, res, f.Name+"签到")
		return false
	}
	if bbsutil.Retcode(out) == -100 {
		res.CredentialExpired = true
		markWithCode(task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("社区签到 Cookie 已失效")
		return false
	}
	if bbsutil.Retcode(out) != 0 && bbsutil.Retcode(out) != 1008 {
		res.Partial = true
		markWithCode(task, "partial", fmt.Sprintf("%s签到失败 retcode=%d", f.Name, bbsutil.Retcode(out)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(out)))
		r.push("%s签到失败 retcode=%d", f.Name, bbsutil.Retcode(out))
		return true
	}
	switch r.querySignStatus(f) {
	case statusSigned:
		if bbsutil.Retcode(out) == 1008 {
			r.push("%s今日已打卡", f.Name)
		} else {
			r.push("%s签到成功并回读确认", f.Name)
		}
		sleep()
		return true
	case statusChallenge:
		r.markChallenge(task, res, f.Name+"签到回读")
		return false
	}
	res.Partial = true
	markWithCode(task, "partial", f.Name+"签到回读未确认", "api_error")
	r.push("%s签到回读未确认，不重发", f.Name)
	return false
}

func (r *runner) runBBS() (res moduleResult) {
	cfg := r.run.TaskConfig
	if !bbsutil.BoolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	task := pluginapi.TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
	defer func() { res.Tasks = append(res.Tasks, task) }()
	r.push("米游社（极简模式）：")
	if !bbsutil.HasSecret(r.run.SecretRefs, "cn_cookie") {
		res.Reauth = true
		markWithCode(&task, "reauth_required", "缺少国服 Cookie，请重新授权", "missing_credential")
		return res
	}
	if !bbsutil.BoolValue(cfg, "checkin", true) {
		return res
	}
	forums := []forum{}
	for _, id := range bbsutil.IntList(cfg, "checkin_list") {
		if f, ok := r.p.Forums[fmt.Sprint(id)]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []forum{r.p.Forums["5"]}
	}
	for _, f := range forums {
		cont := r.signOne(f, &task, &res)
		if !cont || r.stop || res.CredentialExpired {
			break
		}
	}
	return res
}

// ---------------- 人机协作验证码恢复（契约两阶段交互，与 mainline 同语义） ----------------
// 恢复通道是用户显式发起的单次交互执行：phase1 直接提交一次签到写（不做预查——写本身就是目的），
// 回读确认沿用本插件原生的 querySignStatus 机制；头部形态保持本插件最小头一致性。

func recoveryTaskResult() pluginapi.TaskResult {
	return pluginapi.TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
}

func interactionString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func (r *runner) finishRecovery(task pluginapi.TaskResult, logs []string) pluginapi.ResultMessage {
	res := moduleResult{
		Failed:            task.Status == "failed",
		Partial:           task.Status == "partial",
		Captcha:           task.Status == "captcha",
		CredentialExpired: task.Status == "credential_expired",
	}
	return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: []pluginapi.TaskResult{task}, Logs: logs}
}

func (r *runner) recoveryForum() forum {
	for _, id := range bbsutil.IntList(r.run.TaskConfig, "checkin_list") {
		if f, ok := r.p.Forums[fmt.Sprint(id)]; ok {
			return f
		}
	}
	return r.p.Forums["5"]
}

func (r *runner) readbackSignEvidence(f forum) bool {
	return r.querySignStatus(f) == statusSigned
}

func (r *runner) runRecovery() pluginapi.ResultMessage {
	if !bbsutil.HasSecret(r.run.SecretRefs, "stoken") {
		task := recoveryTaskResult()
		markWithCode(&task, "credential_expired", "凭据不完整，需要重新授权", "credential_expired")
		return r.finishRecovery(task, []string{"凭据不完整，无法执行恢复"})
	}
	if r.run.Interaction.Phase == 2 {
		return r.recoveryPhase2()
	}
	return r.recoveryPhase1()
}

func (r *runner) recoveryPhase1() pluginapi.ResultMessage {
	task := recoveryTaskResult()
	logs := []string{}
	f := r.recoveryForum()
	out, _, _, capErr, err := r.submitSign(f, nil)
	if err != nil || capErr != nil {
		markWithCode(&task, "failed", "签到请求网络失败", "net_failure")
		return r.finishRecovery(task, append(logs, "签到请求网络失败，请稍后重试"))
	}
	switch bbsutil.Retcode(out) {
	case 0:
		evidence := "write_accepted"
		if r.readbackSignEvidence(f) {
			evidence = "write_confirmed"
			logs = append(logs, f.Name+"签到成功（已确认）")
		} else {
			logs = append(logs, f.Name+"签到成功")
		}
		res := r.finishRecovery(task, logs)
		res.WriteEvidence = evidence
		return res
	case -100:
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return r.finishRecovery(task, append(logs, "登录状态已失效，需要重新扫码授权"))
	case 1034:
		logs = append(logs, "社区签到触发验证码")
	default:
		markWithCode(&task, "failed", fmt.Sprintf("签到失败 retcode=%d", bbsutil.Retcode(out)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(out)))
		return r.finishRecovery(task, logs)
	}
	if r.p.BBSCreateVerificationURL == "" || r.p.BBSVerifyVerificationURL == "" {
		markWithCode(&task, "failed", "插件 profile 缺少验证端点配置", "plugin_internal")
		return r.finishRecovery(task, logs)
	}
	j, _, _, capErr, err := r.doJSON("GET", r.p.BBSCreateVerificationURL+"?is_high=true", r.signHeaders(), "")
	if err != nil || capErr != nil {
		markWithCode(&task, "failed", "获取验证码挑战网络失败", "net_failure")
		return r.finishRecovery(task, logs)
	}
	if bbsutil.Retcode(j) == -100 {
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return r.finishRecovery(task, append(logs, "登录状态已失效，需要重新扫码授权"))
	}
	if bbsutil.Retcode(j) != 0 {
		markWithCode(&task, "failed", fmt.Sprintf("获取验证码挑战失败 retcode=%d", bbsutil.Retcode(j)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(j)))
		return r.finishRecovery(task, logs)
	}
	data := bbsutil.DataMap(j)
	gt, _ := data["gt"].(string)
	challenge, _ := data["challenge"].(string)
	if gt != "" && challenge != "" {
		newCaptcha := "1"
		if nc, ok := data["new_captcha"].(bool); ok && !nc {
			newCaptcha = "0"
		}
		markWithCode(&task, "captcha", "需要完成人机验证", "captcha")
		res := r.finishRecovery(task, logs)
		res.Interaction = &pluginapi.InteractionOutput{
			Kind:    "geetest",
			Version: "v3",
			Challenge: map[string]any{
				"gt":          gt,
				"challenge":   challenge,
				"new_captcha": newCaptcha,
			},
		}
		return res
	}
	if captchaID, _ := data["captcha_id"].(string); captchaID != "" {
		markWithCode(&task, "failed", "当前验证码为极验 v4 形态，本版本暂不支持，请使用官方 App 手动验证", "captcha_v4_unsupported")
		return r.finishRecovery(task, logs)
	}
	markWithCode(&task, "failed", "验证码挑战形态无法识别，请使用官方 App 手动验证", "captcha_shape_unknown")
	return r.finishRecovery(task, logs)
}

func (r *runner) recoveryPhase2() pluginapi.ResultMessage {
	task := recoveryTaskResult()
	logs := []string{}
	challengeEcho := r.run.Interaction.Challenge
	resolution := r.run.Interaction.Resolution
	version := interactionString(challengeEcho, "version")
	if version == "" {
		version = "v3"
	}
	if version != "v3" {
		markWithCode(&task, "failed", "当前验证码形态本版本暂不支持", "captcha_v4_unsupported")
		return r.finishRecovery(task, logs)
	}
	storedChallenge := interactionString(challengeEcho, "challenge")
	validate := interactionString(resolution, "geetest_validate")
	seccode := interactionString(resolution, "geetest_seccode")
	userChallenge := interactionString(resolution, "geetest_challenge")
	if validate == "" || userChallenge == "" {
		markWithCode(&task, "failed", "验证结果不完整", "resolution_invalid")
		return r.finishRecovery(task, logs)
	}
	if userChallenge != storedChallenge {
		markWithCode(&task, "captcha", "验证结果与挑战不匹配，请刷新验证码重试", "challenge_mismatch")
		return r.finishRecovery(task, logs)
	}
	if seccode == "" {
		seccode = validate + "|jordan"
	}
	if r.p.BBSVerifyVerificationURL == "" {
		markWithCode(&task, "failed", "插件 profile 缺少验证端点配置", "plugin_internal")
		return r.finishRecovery(task, logs)
	}
	verifyBody := bbsutil.JSONBody(map[string]any{
		"geetest_challenge": userChallenge,
		"geetest_validate":  validate,
		"geetest_seccode":   seccode,
	})
	verify, _, _, capErr, err := r.doJSON("POST", r.p.BBSVerifyVerificationURL, r.signHeaders(), verifyBody)
	if err != nil || capErr != nil {
		markWithCode(&task, "failed", "提交验证结果网络失败", "net_failure")
		return r.finishRecovery(task, logs)
	}
	if bbsutil.Retcode(verify) == -100 {
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return r.finishRecovery(task, logs)
	}
	if bbsutil.Retcode(verify) != 0 {
		markWithCode(&task, "captcha", "验证未通过，请刷新验证码重新完成", "verify_rejected")
		return r.finishRecovery(task, append(logs, fmt.Sprintf("米游社未确认验证结果 retcode=%d", bbsutil.Retcode(verify))))
	}
	businessChallenge, _ := bbsutil.DataMap(verify)["challenge"].(string)
	if businessChallenge == "" {
		markWithCode(&task, "captcha", "米游社未返回业务 challenge，请刷新验证码重试", "verify_incomplete")
		return r.finishRecovery(task, logs)
	}
	f := r.recoveryForum()
	out, _, _, capErr, err := r.submitSign(f, map[string]string{"x-rpc-challenge": businessChallenge})
	if err != nil || capErr != nil {
		markWithCode(&task, "failed", "重试签到请求网络失败", "net_failure")
		return r.finishRecovery(task, logs)
	}
	switch bbsutil.Retcode(out) {
	case 0:
		evidence := "write_accepted"
		if r.readbackSignEvidence(f) {
			evidence = "write_confirmed"
			logs = append(logs, f.Name+"签到成功（已确认）")
		} else {
			logs = append(logs, f.Name+"签到成功")
		}
		res := r.finishRecovery(task, logs)
		res.WriteEvidence = evidence
		return res
	case -100:
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return r.finishRecovery(task, logs)
	case 1034:
		markWithCode(&task, "captcha", "验证后签到仍触发验证码，请刷新验证码重试", "still_captcha")
		return r.finishRecovery(task, logs)
	default:
		markWithCode(&task, "failed", fmt.Sprintf("重试签到失败 retcode=%d", bbsutil.Retcode(out)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(out)))
		return r.finishRecovery(task, logs)
	}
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

func execute(run pluginapi.RunMessage, host jsonAPI) pluginapi.ResultMessage {
	var p profile
	if err := json.Unmarshal(run.Profile, &p); err != nil {
		return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "failed", Reason: "插件 profile 无效", ReasonCode: "plugin_internal"}}, Logs: []string{"插件 profile 无效"}}
	}
	r := &runner{run: run, host: host, p: p}
	r.bootstrap()
	if run.Interaction != nil {
		if run.Interaction.Kind != "geetest_recovery" {
			task := recoveryTaskResult()
			markWithCode(&task, "failed", "恢复指令不受支持", "interaction_unsupported")
			return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{task}, Logs: []string{"恢复指令不受支持"}}
		}
		out := r.runRecovery()
		out.DeviceUpdates = r.updates
		return out
	}
	res := r.runBBS()
	return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: r.logs, DeviceUpdates: r.updates}
}

func main() {
	pluginapi.Main(func(run pluginapi.RunMessage, client *pluginapi.Client) pluginapi.ResultMessage {
		return execute(run, client)
	})
}
