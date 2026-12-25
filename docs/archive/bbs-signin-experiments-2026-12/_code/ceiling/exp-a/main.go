// bbs-exp-a：MiyoQian 式完整方案实验插件（天花板测试 A 组）。
// 自包含实现：设备档案自举 + device_fp 供应 + 任务推断 + 全任务（签到/读/赞/分享）+ 挑战即停。
// 设计依据见 VARIANT_DESIGN.md §2；纯工具函数来自 bbsutil（选用而非强制），流程实现归本插件所有。
package main

import (
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"net/url"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/pluginapi"
	"github.com/stride-ground/mhy-signin/plugins/bbsutil"
)

type forum struct {
	ID      string `json:"id"`
	ForumID string `json:"forum_id"`
	Name    string `json:"name"`
}

// profile 全部指纹与协议参数外置，调整不需要重编译流程代码。
type profile struct {
	DeviceSource             string           `json:"device_source"`
	FPEndpoint               string           `json:"fp_endpoint"`
	FPPlatform               string           `json:"fp_platform"`
	FPAppName                string           `json:"fp_app_name"`
	FPPackageName            string           `json:"fp_package_name"`
	FPPackageVersion         string           `json:"fp_package_version"`
	WebviewChromeVer         string           `json:"webview_chrome_version"`
	SaltApp                  string           `json:"salt_app"`
	SaltWeb                  string           `json:"salt_web"`
	SaltX6                   string           `json:"salt_x6"`
	AppVersion               string           `json:"app_version"`
	AppID                    string           `json:"app_id"`
	CsmSource                string           `json:"csm_source"`
	BBSTasksURL              string           `json:"bbs_tasks_url"`
	BBSSignURL               string           `json:"bbs_sign_url"`
	BBSPostListURL           string           `json:"bbs_post_list_url"`
	BBSDetailURL             string           `json:"bbs_detail_url"`
	BBSShareURL              string           `json:"bbs_share_url"`
	BBSLikeURL               string           `json:"bbs_like_url"`
	BBSCreateVerificationURL string           `json:"bbs_create_verification_url"`
	BBSVerifyVerificationURL string           `json:"bbs_verify_verification_url"`
	Forums                   map[string]forum `json:"forums"`
}

type jsonAPI interface {
	DoJSON(pluginapi.HTTPJSONParams) (*pluginapi.HTTPJSONResult, *pluginapi.CapabilityError, error)
}

type missionState struct {
	Sign, Read, Like, Share bool
	ReadNum, LikeNum        int
	Already, Total          int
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
func (r *runner) wait() { sleep() }

// ---------------- 设备自举与 fp 供应（本插件的实现） ----------------

func (r *runner) writeDevice(key string, value any) {
	r.device[key] = value
	r.updates[key] = value
}

func (r *runner) bootstrap() {
	r.device = bbsutil.CopyDevice(r.run.Device)
	r.updates = map[string]any{}

	if bbsutil.DeviceString(r.device, "id") == "" {
		r.writeDevice("id", bbsutil.UUID4())
		r.push("设备 id 缺失，已生成并回写")
	}
	// 机型对齐只在设备未初始化（os_version 为空）时执行一次：
	// 已初始化的设备档案永久冻结——真实设备不会换机型，中途换档案会让已注册 fp 与设备字段失去一致性。
	preset, ok := bbsutil.PresetForAccount(bbsutil.DevicePresets(r.p.DeviceSource), r.run.Account.ID)
	initialized := bbsutil.DeviceString(r.device, "os_version") != ""
	switch {
	case !ok:
		r.push("机型库为空（source=%q），跳过设备档案对齐", r.p.DeviceSource)
	case initialized:
		// 设备已初始化，档案冻结不动
	default:
		if bbsutil.DeviceString(r.device, "brand") != preset.Brand {
			r.writeDevice("brand", preset.Brand)
		}
		if bbsutil.DeviceString(r.device, "model") != preset.Model {
			r.writeDevice("model", preset.Model)
		}
		if name := preset.Brand + " " + preset.Model; bbsutil.DeviceString(r.device, "name") != name {
			r.writeDevice("name", name)
		}
		if bbsutil.DeviceString(r.device, "os_version") != preset.OSVersion {
			r.writeDevice("os_version", preset.OSVersion)
		}
		if sdk := fmt.Sprint(bbsutil.SDKFor(preset.OSVersion)); bbsutil.DeviceString(r.device, "sdk") != sdk {
			r.writeDevice("sdk", sdk)
		}
		if bbsutil.DeviceString(r.device, "board") != preset.Board {
			r.writeDevice("board", preset.Board)
		}
		if len(r.updates) > 0 {
			r.push("设备档案已对齐机型预设：%s（%s，source=%s）", preset.Label, preset.Model, preset.Source)
		}
	}
	fp := bbsutil.DeviceString(r.device, "fp")
	if fp == "" || !bbsutil.TrustedFPSource(bbsutil.DeviceString(r.device, "fp_source")) {
		if newFP, ok := r.provisionFP(); ok {
			r.writeDevice("fp", newFP)
			r.writeDevice("fp_source", "server")
			r.writeDevice("fp_time", float64(time.Now().Unix()))
		}
	}
	if len(r.updates) == 0 {
		r.updates = nil
	}
}

func (r *runner) buildFPBody() ([]byte, error) {
	deviceID := bbsutil.DeviceString(r.device, "id")
	ext := map[string]any{
		"oaid":           bbsutil.DeviceOAID(deviceID),
		"board":          bbsutil.DeviceString(r.device, "board"),
		"brand":          bbsutil.DeviceString(r.device, "brand"),
		"manufacturer":   bbsutil.ManufacturerFor(bbsutil.DeviceString(r.device, "brand")),
		"model":          bbsutil.DeviceString(r.device, "model"),
		"osVersion":      bbsutil.DeviceString(r.device, "os_version"),
		"sdkVersion":     fmt.Sprint(bbsutil.SDKFor(bbsutil.DeviceString(r.device, "os_version"))),
		"packageName":    r.p.FPPackageName,
		"packageVersion": r.p.FPPackageVersion,
	}
	extJSON, err := json.Marshal(ext)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"device_id":     bbsutil.SeedDeviceID(deviceID),
		"seed_id":       bbsutil.UUID4(),
		"seed_time":     fmt.Sprint(time.Now().UnixMilli()),
		"platform":      r.p.FPPlatform,
		"device_fp":     bbsutil.RandomHex(13),
		"app_name":      r.p.FPAppName,
		"ext_fields":    string(extJSON),
		"bbs_device_id": deviceID,
	})
}

func (r *runner) provisionFP() (string, bool) {
	if r.p.FPEndpoint == "" {
		r.push("profile 未配置 fp 端点，跳过设备指纹申请")
		return "", false
	}
	body, err := r.buildFPBody()
	if err != nil {
		r.push("设备指纹请求构造失败：%v", err)
		return "", false
	}
	j, status, _, capErr, err := r.doJSON("POST", r.p.FPEndpoint, map[string]string{
		"Content-Type": "application/json; charset=UTF-8",
		"User-Agent":   "okhttp/4.9.3",
	}, string(body))
	if err != nil || capErr != nil {
		r.push("设备指纹申请网络失败，本次不带 x-rpc-device_fp")
		return "", false
	}
	if status != 200 {
		r.push("设备指纹申请 HTTP %d，本次不带 x-rpc-device_fp", status)
		return "", false
	}
	fp, ok := bbsutil.ValidateFPResponse(j)
	if !ok {
		r.push("设备指纹响应校验未通过（拒绝种子回显），本次不带 x-rpc-device_fp")
		return "", false
	}
	r.push("设备指纹申请成功（服务器签发）")
	return fp, true
}

// ---------------- 请求构造（MiyoQian 式全量头，按设备档案） ----------------

func (r *runner) webviewUA() string {
	osVersion := bbsutil.FirstNonEmpty(bbsutil.DeviceString(r.device, "os_version"), "12")
	model := bbsutil.FirstNonEmpty(bbsutil.DeviceString(r.device, "model"), "Unspecified Device")
	chrome := bbsutil.FirstNonEmpty(r.p.WebviewChromeVer, "103.0.5060.129")
	return "Mozilla/5.0 (Linux; Android " + osVersion + "; " + model + ") AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/" + chrome + " Mobile Safari/537.36 miHoYoBBS/" + r.p.AppVersion
}

func (r *runner) apiHeaders() map[string]string {
	ts, nonce := bbsutil.NowNonce()
	h := map[string]string{
		"DS":                   bbsutil.DSApp(ts, nonce, r.p.SaltApp),
		"cookie":               fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", r.run.Account.STUID, bbsutil.SecretRef(r.run.SecretRefs, "stoken"), r.run.Account.MID),
		"x-rpc-client_type":    "2",
		"x-rpc-app_version":    r.p.AppVersion,
		"x-rpc-sys_version":    bbsutil.FirstNonEmpty(bbsutil.DeviceString(r.device, "os_version"), "12"),
		"x-rpc-channel":        "miyousheluodi",
		"x-rpc-device_id":      bbsutil.DeviceString(r.device, "id"),
		"x-rpc-device_name":    bbsutil.DeviceString(r.device, "name"),
		"x-rpc-device_model":   bbsutil.DeviceString(r.device, "model"),
		"x-rpc-h265_supported": "1",
		"Referer":              "https://app.mihoyo.com",
		"x-rpc-verify_key":     r.p.AppID,
		"x-rpc-csm_source":     bbsutil.FirstNonEmpty(r.p.CsmSource, "home"),
		"Content-Type":         "application/json; charset=UTF-8",
		"User-Agent":           "okhttp/4.9.3",
	}
	if fp := bbsutil.DeviceString(r.device, "fp"); fp != "" {
		h["x-rpc-device_fp"] = fp
	}
	return h
}

func (r *runner) taskHeaders() map[string]string {
	return map[string]string{
		"Accept":           "application/json, text/plain, */*",
		"Origin":           "https://webstatic.mihoyo.com",
		"User-Agent":       r.webviewUA(),
		"Referer":          "https://webstatic.mihoyo.com",
		"Accept-Language":  "zh-CN,en-US;q=0.8",
		"X-Requested-With": "com.mihoyo.hyperion",
		"Cookie":           bbsutil.SecretRef(r.run.SecretRefs, "cn_cookie"),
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

// ---------------- 签到流程（MiyoQian 式：任务推断 + 全任务 + 挑战即停） ----------------

func parseMissions(j map[string]any) missionState {
	var out missionState
	d := bbsutil.DataMap(j)
	out.Already = int(bbsutil.Num(d["already_received_points"]))
	out.Total = int(bbsutil.Num(d["total_points"]))
	if int(bbsutil.Num(d["can_get_points"])) == 0 {
		out.Sign, out.Read, out.Like, out.Share = true, true, true, true
		return out
	}
	arr, _ := d["states"].([]any)
	for _, item := range arr {
		m, _ := item.(map[string]any)
		id := int(bbsutil.Num(m["mission_id"]))
		done := bbsutil.Boolval(m["is_get_award"])
		switch id {
		case 58:
			out.Sign = done
		case 59:
			out.Read = done
			out.ReadNum = int(bbsutil.Num(m["total_num"]))
		case 60:
			out.Like = done
			out.LikeNum = int(bbsutil.Num(m["total_num"]))
		case 61:
			out.Share = done
		}
	}
	return out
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
	h := r.apiHeaders()
	h["DS"] = bbsutil.DSX6(ts, nonce, "", body, r.p.SaltX6)
	for key, value := range extraHeaders {
		h[key] = value
	}
	return r.doJSON("POST", r.p.BBSSignURL, h, body)
}

func (r *runner) signOne(f forum, task *pluginapi.TaskResult, res *moduleResult) bool {
	out, status, headers, capErr, err := r.submitSign(f, nil)
	if err != nil || capErr != nil {
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到网络失败", "net_failure")
		r.push("%s：签到网络失败", f.Name)
		return true
	}
	if bbsutil.LimitedOrChallenged(status, headers, out) {
		r.markChallenge(task, res, "社区签到")
		return false
	}
	if bbsutil.Retcode(out) == -100 {
		res.CredentialExpired = true
		markWithCode(task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("社区签到 Cookie 已失效")
		return false
	}
	if bbsutil.Retcode(out) == 0 || bbsutil.Retcode(out) == 1008 {
		msg := bbsutil.Message(out)
		if msg == "OK" || msg == "" {
			msg = "签到成功"
		}
		r.push("%s%s", f.Name, msg)
	} else {
		res.Partial = true
		markWithCode(task, "partial", fmt.Sprintf("%s签到失败 retcode=%d", f.Name, bbsutil.Retcode(out)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(out)))
		r.push("%s签到失败 retcode=%d", f.Name, bbsutil.Retcode(out))
	}
	r.wait()
	return true
}

func (r *runner) getPosts(forumID string, count int) [][2]string {
	q := url.Values{"forum_id": {forumID}, "is_good": {"false"}, "is_hot": {"false"}, "page_size": {"20"}, "sort_type": {"1"}}
	j, _, _, _, err := r.doJSON("GET", r.p.BBSPostListURL+"?"+q.Encode(), r.apiHeaders(), "")
	if err != nil {
		return nil
	}
	arr, _ := bbsutil.DataMap(j)["list"].([]any)
	out := [][2]string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		post, _ := m["post"].(map[string]any)
		subject, _ := post["subject"].(string)
		postID, _ := post["post_id"].(string)
		if postID == "" || strings.Contains(subject, "冒险") || strings.Contains(subject, "招募") {
			continue
		}
		out = append(out, [2]string{postID, subject})
		if len(out) >= count {
			break
		}
	}
	return out
}

func (r *runner) readPost(postID string) {
	_, _, _, _, _ = r.doJSON("GET", r.p.BBSDetailURL+"?post_id="+url.QueryEscape(postID), r.apiHeaders(), "")
}

func (r *runner) likePost(postID string) string {
	j, status, headers, _, err := r.doJSON("POST", r.p.BBSLikeURL, r.apiHeaders(), bbsutil.JSONBody(map[string]any{"post_id": postID, "is_cancel": false}))
	if err != nil {
		return "network"
	}
	if bbsutil.LimitedOrChallenged(status, headers, j) {
		return "challenge"
	}
	if bbsutil.Retcode(j) == 7102 || bbsutil.Message(j) == "OK" || bbsutil.Retcode(j) == 0 {
		return "ok"
	}
	return "unknown"
}

func (r *runner) sharePost(postID string) string {
	q := url.Values{"entity_id": {postID}, "entity_type": {"1"}}
	j, status, headers, _, _ := r.doJSON("GET", r.p.BBSShareURL+"?"+q.Encode(), r.apiHeaders(), "")
	if bbsutil.LimitedOrChallenged(status, headers, j) {
		return "challenge"
	}
	return "ok"
}

func (r *runner) runBBS() (res moduleResult) {
	cfg := r.run.TaskConfig
	if !bbsutil.BoolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	task := pluginapi.TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
	defer func() { res.Tasks = append(res.Tasks, task) }()
	r.push("米游社：")
	if !bbsutil.HasSecret(r.run.SecretRefs, "cn_cookie") {
		res.Reauth = true
		markWithCode(&task, "reauth_required", "缺少国服 Cookie，请重新授权", "missing_credential")
		return res
	}
	j, status, headers, capErr, err := r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", r.taskHeaders(), "")
	if err != nil || capErr != nil {
		res.Failed = true
		code := "net_failure"
		if capErr != nil && capErr.Kind != "network" && capErr.Kind != "timeout" {
			code = "api_error"
		}
		markWithCode(&task, "failed", "获取任务列表网络失败", code)
		r.push("米游社：获取任务列表网络失败")
		return res
	}
	if bbsutil.Retcode(j) == -100 {
		res.CredentialExpired = true
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("米游社：Cookie 已失效")
		return res
	}
	if bbsutil.LimitedOrChallenged(status, headers, j) {
		r.markChallenge(&task, &res, "米游社任务列表")
		return res
	}
	if bbsutil.Retcode(j) != 0 {
		res.Failed = true
		markWithCode(&task, "failed", fmt.Sprintf("获取任务列表失败 retcode=%d", bbsutil.Retcode(j)), fmt.Sprintf("retcode:%d", bbsutil.Retcode(j)))
		r.push("米游社：获取任务列表失败 retcode=%d", bbsutil.Retcode(j))
		return res
	}
	state := parseMissions(j)
	if state.Sign && state.Read && state.Like && state.Share {
		r.push("今天已经全部完成了")
		r.push("一共有 %d 米游币", state.Total)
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
	if bbsutil.BoolValue(cfg, "checkin", true) && !state.Sign {
		for _, f := range forums {
			cont := r.signOne(f, &task, &res)
			if !cont || r.stop || res.CredentialExpired {
				break
			}
		}
	}
	if r.stop || res.CredentialExpired {
		return res
	}
	posts := r.getPosts(forums[0].ForumID, 5)
	readEnabled := bbsutil.BoolValue(cfg, "read", true)
	likeEnabled := bbsutil.BoolValue(cfg, "like", true)
	shareEnabled := bbsutil.BoolValue(cfg, "share", true)
	readNeed, likeNeed := 3, 5
	for _, post := range posts {
		if r.stop {
			break
		}
		if readEnabled && !state.Read && readNeed > 0 {
			r.readPost(post[0])
			readNeed--
			r.wait()
		}
		if likeEnabled && !state.Like && likeNeed > 0 {
			if st := r.likePost(post[0]); st == "challenge" {
				r.markChallenge(&task, &res, "点赞任务")
				break
			} else if st != "ok" {
				res.Partial = true
				markWithCode(&task, "partial", "点赞任务失败", "api_error")
			}
			likeNeed--
			r.wait()
		}
		if shareEnabled && !state.Share {
			if st := r.sharePost(post[0]); st == "challenge" {
				r.markChallenge(&task, &res, "分享任务")
				break
			}
			state.Share = true
			r.wait()
		}
		if (state.Read || readNeed == 0) && (state.Like || likeNeed == 0) && state.Share {
			break
		}
	}
	if r.stop || res.CredentialExpired {
		return res
	}
	j, _, _, _, err = r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", r.taskHeaders(), "")
	if err == nil && bbsutil.Retcode(j) == 0 {
		state = parseMissions(j)
		r.push("今天已经获得 %d 个米游币", state.Already)
		r.push("一共有 %d 米游币", state.Total)
	}
	return res
}

// ---------------- 人机协作验证码恢复（契约两阶段交互，与 mainline 同语义） ----------------
// 恢复通道是用户显式发起的单次交互执行，不属于自动流量实验变量；
// 但头部形态/gids 转录/回读机制保持本插件自身一致性。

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

func (r *runner) readbackSignEvidence() bool {
	j, _, _, _, err := r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", r.taskHeaders(), "")
	return err == nil && bbsutil.Retcode(j) == 0 && parseMissions(j).Sign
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
		if r.readbackSignEvidence() {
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
	j, _, _, capErr, err := r.doJSON("GET", r.p.BBSCreateVerificationURL+"?is_high=true", r.apiHeaders(), "")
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
	verify, _, _, capErr, err := r.doJSON("POST", r.p.BBSVerifyVerificationURL, r.apiHeaders(), verifyBody)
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
		if r.readbackSignEvidence() {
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
