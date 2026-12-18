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

type forum struct {
	ID      string `json:"id"`
	ForumID string `json:"forum_id"`
	Name    string `json:"name"`
}

type profile struct {
	SaltApp                  string           `json:"salt_app"`
	SaltWeb                  string           `json:"salt_web"`
	SaltX6                   string           `json:"salt_x6"`
	AppVersion               string           `json:"app_version"`
	AppID                    string           `json:"app_id"`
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

var sleep = func() { time.Sleep(time.Duration(2+rand.Intn(7)) * time.Second) }

func md5hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}
func dsApp(timestamp, nonce, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s", salt, timestamp, nonce))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}
func dsX6(timestamp, nonce, query, body, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=%s", salt, timestamp, nonce, body, query))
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

func parseMissions(j map[string]any) missionState {
	var out missionState
	d := dataMap(j)
	out.Already = int(num(d["already_received_points"]))
	out.Total = int(num(d["total_points"]))
	if int(num(d["can_get_points"])) == 0 {
		out.Sign, out.Read, out.Like, out.Share = true, true, true, true
		return out
	}
	arr, _ := d["states"].([]any)
	for _, item := range arr {
		m, _ := item.(map[string]any)
		id := int(num(m["mission_id"]))
		done := boolval(m["is_get_award"])
		switch id {
		case 58:
			out.Sign = done
		case 59:
			out.Read = done
			out.ReadNum = int(num(m["total_num"]))
		case 60:
			out.Like = done
			out.LikeNum = int(num(m["total_num"]))
		case 61:
			out.Share = done
		}
	}
	return out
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

func (r *runner) bbsHeaders(task bool) map[string]string {
	if task {
		return map[string]string{"Accept": "application/json, text/plain, */*", "Origin": "https://webstatic.mihoyo.com", "User-Agent": "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/103.0.5060.129 Mobile Safari/537.36 miHoYoBBS/" + r.p.AppVersion, "Referer": "https://webstatic.mihoyo.com", "Accept-Language": "zh-CN,en-US;q=0.8", "X-Requested-With": "com.mihoyo.hyperion", "Cookie": secretRef(r.run, "cn_cookie")}
	}
	ts, nonce := nowNonce()
	h := map[string]string{"DS": dsApp(ts, nonce, r.p.SaltApp), "cookie": fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", r.run.Account.STUID, secretRef(r.run, "stoken"), r.run.Account.MID), "x-rpc-client_type": "2", "x-rpc-app_version": r.p.AppVersion, "x-rpc-sys_version": "12", "x-rpc-channel": "miyousheluodi", "x-rpc-device_id": deviceString(r.run.Device, "id"), "x-rpc-device_name": deviceString(r.run.Device, "name"), "x-rpc-device_model": deviceString(r.run.Device, "model"), "x-rpc-h265_supported": "1", "Referer": "https://app.mihoyo.com", "x-rpc-verify_key": r.p.AppID, "x-rpc-csm_source": "discussion", "Content-Type": "application/json; charset=UTF-8", "User-Agent": "okhttp/4.9.3"}
	if fp := deviceString(r.run.Device, "fp"); fp != "" {
		h["x-rpc-device_fp"] = fp
	}
	return h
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

func (r *runner) runBBS() (res moduleResult) {
	cfg := r.run.TaskConfig
	if !boolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	task := pluginapi.TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
	defer func() { res.Tasks = append(res.Tasks, task) }()
	r.push("米游社：")
	if !hasSecret(r.run, "cn_cookie") {
		res.Reauth = true
		markWithCode(&task, "reauth_required", "缺少国服 Cookie，请重新授权", "missing_credential")
		return res
	}
	taskHeader := r.bbsHeaders(true)
	j, _, capErr, err := r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", taskHeader, "")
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
	if retcode(j) == -100 {
		res.CredentialExpired = true
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("米游社：Cookie 已失效")
		return res
	}
	if retcode(j) != 0 {
		res.Failed = true
		markWithCode(&task, "failed", fmt.Sprintf("获取任务列表失败 retcode=%d", retcode(j)), fmt.Sprintf("retcode:%d", retcode(j)))
		r.push("米游社：获取任务列表失败 retcode=%d", retcode(j))
		return res
	}
	state := parseMissions(j)
	if state.Sign && state.Read && state.Like && state.Share {
		r.push("今天已经全部完成了")
		r.push("一共有 %d 米游币", state.Total)
		return res
	}
	forums := []forum{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := r.p.Forums[fmt.Sprint(id)]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []forum{r.p.Forums["5"]}
	}
	if boolValue(cfg, "checkin", true) && !state.Sign {
		for _, forum := range forums {
			body := fmt.Sprintf(`{"gids":%s}`, forum.ID)
			ts, nonce := nowNonce()
			h := r.bbsHeaders(false)
			h["DS"] = dsX6(ts, nonce, "", body, r.p.SaltX6)
			out, _, _, err := r.doJSON("POST", r.p.BBSSignURL, h, body)
			if err != nil {
				res.Partial = true
				markWithCode(&task, "partial", forum.Name+"签到网络失败", "net_failure")
				r.push("%s：签到网络失败", forum.Name)
				continue
			}
			if retcode(out) == 1034 {
				res.Captcha = true
				markWithCode(&task, "captcha", "触发验证码，社区签到未完成", "captcha")
				r.push("社区签到触发验证码")
				continue
			}
			if retcode(out) == -100 {
				res.CredentialExpired = true
				markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
				r.push("社区签到 Cookie 已失效")
				return res
			}
			if retcode(out) == 0 {
				msg := message(out)
				if msg == "OK" {
					msg = "签到成功"
				}
				r.push("%s%s", forum.Name, msg)
			} else {
				res.Partial = true
				markWithCode(&task, "partial", fmt.Sprintf("%s签到失败 retcode=%d", forum.Name, retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
				r.push("%s签到失败 retcode=%d", forum.Name, retcode(out))
			}
			r.wait()
		}
	}
	posts := r.getPosts(forums[0].ForumID, 5)
	readEnabled := boolValue(cfg, "read", true)
	likeEnabled := boolValue(cfg, "like", true)
	shareEnabled := boolValue(cfg, "share", true)
	readNeed, likeNeed := 3, 5
	for _, post := range posts {
		if readEnabled && !state.Read && readNeed > 0 {
			r.readPost(post[0])
			readNeed--
			r.wait()
		}
		if likeEnabled && !state.Like && likeNeed > 0 {
			if !r.likePost(post[0]) {
				res.Partial = true
				markWithCode(&task, "partial", "点赞任务失败", "api_error")
			}
			likeNeed--
			r.wait()
		}
		if shareEnabled && !state.Share {
			r.sharePost(post[0])
			state.Share = true
			r.wait()
		}
		if (state.Read || readNeed == 0) && (state.Like || likeNeed == 0) && state.Share {
			break
		}
	}
	j, _, _, err = r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", taskHeader, "")
	if err == nil && retcode(j) == 0 {
		state = parseMissions(j)
		r.push("今天已经获得 %d 个米游币", state.Already)
		r.push("一共有 %d 米游币", state.Total)
	}
	return res
}

func (r *runner) getPosts(forumID string, count int) [][2]string {
	q := url.Values{"forum_id": {forumID}, "is_good": {"false"}, "is_hot": {"false"}, "page_size": {fmt.Sprint(count)}, "sort_type": {"1"}}
	j, _, _, err := r.doJSON("GET", r.p.BBSPostListURL+"?"+q.Encode(), r.bbsHeaders(false), "")
	if err != nil {
		return nil
	}
	arr, _ := dataMap(j)["list"].([]any)
	out := [][2]string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		post, _ := m["post"].(map[string]any)
		subject, _ := post["subject"].(string)
		postID, _ := post["post_id"].(string)
		if postID == "" {
			continue
		}
		if strings.Contains(subject, "冒险") || strings.Contains(subject, "招募") {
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
	_, _, _, _ = r.doJSON("GET", r.p.BBSDetailURL+"?post_id="+url.QueryEscape(postID), r.bbsHeaders(false), "")
}
func (r *runner) likePost(postID string) bool {
	j, _, _, err := r.doJSON("POST", r.p.BBSLikeURL, r.bbsHeaders(false), jsonBody(map[string]any{"post_id": postID, "is_cancel": false}))
	if err != nil {
		return false
	}
	if retcode(j) == 7102 {
		return true
	}
	return message(j) == "OK" || retcode(j) == 0
}
func (r *runner) sharePost(postID string) {
	q := url.Values{"entity_id": {postID}, "entity_type": {"1"}}
	_, _, _, _ = r.doJSON("GET", r.p.BBSShareURL+"?"+q.Encode(), r.bbsHeaders(false), "")
}

// ---- CR-0003 geetest_recovery 两阶段人机协作恢复 ----

func recoveryTaskResult() pluginapi.TaskResult {
	return pluginapi.TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
}

func recoveryResult(task pluginapi.TaskResult, logs []string) moduleResult {
	return moduleResult{
		Failed:            task.Status == "failed",
		Partial:           task.Status == "partial",
		Captcha:           task.Status == "captcha",
		CredentialExpired: task.Status == "credential_expired",
		Tasks:             []pluginapi.TaskResult{task},
	}
}

func (r *runner) signOnce(f forum, extraHeaders map[string]string) (map[string]any, error) {
	body := fmt.Sprintf(`{"gids":%s}`, f.ID)
	ts, nonce := nowNonce()
	h := r.bbsHeaders(false)
	h["DS"] = dsX6(ts, nonce, "", body, r.p.SaltX6)
	for key, value := range extraHeaders {
		h[key] = value
	}
	out, _, _, err := r.doJSON("POST", r.p.BBSSignURL, h, body)
	return out, err
}

func (r *runner) readbackSignEvidence() bool {
	j, _, _, err := r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", r.bbsHeaders(true), "")
	return err == nil && retcode(j) == 0 && parseMissions(j).Sign
}

func (r *runner) recoveryForum() forum {
	cfg := r.run.TaskConfig
	forums := []forum{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := r.p.Forums[fmt.Sprint(id)]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		return r.p.Forums["5"]
	}
	return forums[0]
}

func interactionString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func (r *runner) runRecovery() pluginapi.ResultMessage {
	if !hasSecret(r.run, "stoken") {
		task := recoveryTaskResult()
		markWithCode(&task, "credential_expired", "凭据不完整，需要重新授权", "credential_expired")
		res := recoveryResult(task, []string{"凭据不完整，无法执行恢复"})
		return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: []string{"凭据不完整，无法执行恢复"}}
	}
	if r.run.Interaction.Phase == 2 {
		return r.recoveryPhase2()
	}
	return r.recoveryPhase1()
}

func (r *runner) recoveryPhase1() pluginapi.ResultMessage {
	task := recoveryTaskResult()
	logs := []string{}
	finish := func() pluginapi.ResultMessage {
		res := recoveryResult(task, logs)
		return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: logs}
	}
	f := r.recoveryForum()
	out, err := r.signOnce(f, nil)
	if err != nil {
		markWithCode(&task, "failed", "签到请求网络失败", "net_failure")
		logs = append(logs, "签到请求网络失败，请稍后重试")
		return finish()
	}
	switch retcode(out) {
	case 0:
		evidence := "write_accepted"
		if r.readbackSignEvidence() {
			evidence = "write_confirmed"
			logs = append(logs, f.Name+"签到成功（已确认）")
		} else {
			logs = append(logs, f.Name+"签到成功")
		}
		res := recoveryResult(task, logs)
		return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: logs, WriteEvidence: evidence}
	case -100:
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		logs = append(logs, "登录状态已失效，需要重新扫码授权")
		return finish()
	case 1034:
		logs = append(logs, "社区签到触发验证码")
	default:
		markWithCode(&task, "failed", fmt.Sprintf("签到失败 retcode=%d", retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		return finish()
	}
	j, _, _, err := r.doJSON("GET", r.p.BBSCreateVerificationURL+"?is_high=true", r.bbsHeaders(false), "")
	if err != nil {
		markWithCode(&task, "failed", "获取验证码挑战网络失败", "net_failure")
		return finish()
	}
	if retcode(j) == -100 {
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		logs = append(logs, "登录状态已失效，需要重新扫码授权")
		return finish()
	}
	if retcode(j) != 0 {
		markWithCode(&task, "failed", fmt.Sprintf("获取验证码挑战失败 retcode=%d", retcode(j)), fmt.Sprintf("retcode:%d", retcode(j)))
		return finish()
	}
	data := dataMap(j)
	gt, _ := data["gt"].(string)
	challenge, _ := data["challenge"].(string)
	if gt != "" && challenge != "" {
		newCaptcha := "1"
		if nc, ok := data["new_captcha"].(bool); ok && !nc {
			newCaptcha = "0"
		}
		markWithCode(&task, "captcha", "需要完成人机验证", "captcha")
		res := recoveryResult(task, logs)
		return pluginapi.ResultMessage{
			Status: resultStatus(res),
			Tasks:  res.Tasks,
			Logs:   logs,
			Interaction: &pluginapi.InteractionOutput{
				Kind:    "geetest",
				Version: "v3",
				Challenge: map[string]any{
					"gt":          gt,
					"challenge":   challenge,
					"new_captcha": newCaptcha,
				},
			},
		}
	}
	if captchaID, _ := data["captcha_id"].(string); captchaID != "" {
		markWithCode(&task, "failed", "当前验证码为极验 v4 形态，本版本暂不支持，请使用官方 App 手动验证", "captcha_v4_unsupported")
		return finish()
	}
	markWithCode(&task, "failed", "验证码挑战形态无法识别，请使用官方 App 手动验证", "captcha_shape_unknown")
	return finish()
}

func (r *runner) recoveryPhase2() pluginapi.ResultMessage {
	task := recoveryTaskResult()
	logs := []string{}
	finish := func() pluginapi.ResultMessage {
		res := recoveryResult(task, logs)
		return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: logs}
	}
	challengeEcho := r.run.Interaction.Challenge
	resolution := r.run.Interaction.Resolution
	version := interactionString(challengeEcho, "version")
	if version == "" {
		version = "v3"
	}
	if version != "v3" {
		markWithCode(&task, "failed", "当前验证码形态本版本暂不支持", "captcha_v4_unsupported")
		return finish()
	}
	storedChallenge := interactionString(challengeEcho, "challenge")
	validate := interactionString(resolution, "geetest_validate")
	seccode := interactionString(resolution, "geetest_seccode")
	userChallenge := interactionString(resolution, "geetest_challenge")
	if validate == "" || userChallenge == "" {
		markWithCode(&task, "failed", "验证结果不完整", "resolution_invalid")
		return finish()
	}
	if userChallenge != storedChallenge {
		markWithCode(&task, "captcha", "验证结果与挑战不匹配，请刷新验证码重试", "challenge_mismatch")
		return finish()
	}
	if seccode == "" {
		seccode = validate + "|jordan"
	}
	verifyBody := jsonBody(map[string]any{
		"geetest_challenge": userChallenge,
		"geetest_validate":  validate,
		"geetest_seccode":   seccode,
	})
	verify, _, _, err := r.doJSON("POST", r.p.BBSVerifyVerificationURL, r.bbsHeaders(false), verifyBody)
	if err != nil {
		markWithCode(&task, "failed", "提交验证结果网络失败", "net_failure")
		return finish()
	}
	if retcode(verify) == -100 {
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return finish()
	}
	if retcode(verify) != 0 {
		markWithCode(&task, "captcha", "验证未通过，请刷新验证码重新完成", "verify_rejected")
		logs = append(logs, fmt.Sprintf("米游社未确认验证结果 retcode=%d", retcode(verify)))
		return finish()
	}
	businessChallenge, _ := dataMap(verify)["challenge"].(string)
	if businessChallenge == "" {
		markWithCode(&task, "captcha", "米游社未返回业务 challenge，请刷新验证码重试", "verify_incomplete")
		return finish()
	}
	f := r.recoveryForum()
	out, err := r.signOnce(f, map[string]string{"x-rpc-challenge": businessChallenge})
	if err != nil {
		markWithCode(&task, "failed", "重试签到请求网络失败", "net_failure")
		return finish()
	}
	switch retcode(out) {
	case 0:
		evidence := "write_accepted"
		if r.readbackSignEvidence() {
			evidence = "write_confirmed"
			logs = append(logs, f.Name+"签到成功（已确认）")
		} else {
			logs = append(logs, f.Name+"签到成功")
		}
		res := recoveryResult(task, logs)
		return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: logs, WriteEvidence: evidence}
	case -100:
		markWithCode(&task, "credential_expired", "Cookie 已失效", "credential_expired")
		return finish()
	case 1034:
		markWithCode(&task, "captcha", "验证后签到仍触发验证码，请刷新验证码重试", "still_captcha")
		return finish()
	default:
		markWithCode(&task, "failed", fmt.Sprintf("重试签到失败 retcode=%d", retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		return finish()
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

func runJob(run pluginapi.RunMessage, host jsonAPI) pluginapi.ResultMessage {
	var p profile
	if err := json.Unmarshal(run.Profile, &p); err != nil {
		return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "failed", Reason: "插件 profile 无效", ReasonCode: "plugin_internal"}}, Logs: []string{"插件 profile 无效"}}
	}
	r := &runner{run: run, host: host, p: p}
	if run.Interaction != nil {
		if run.Interaction.Kind != "geetest_recovery" {
			task := recoveryTaskResult()
			markWithCode(&task, "failed", "恢复指令不受支持", "interaction_unsupported")
			return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{task}, Logs: []string{"恢复指令不受支持"}}
		}
		return r.runRecovery()
	}
	res := r.runBBS()
	return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: r.logs, DeviceUpdates: nil}
}

func main() {
	pluginapi.Main(func(run pluginapi.RunMessage, client *pluginapi.Client) pluginapi.ResultMessage {
		return runJob(run, client)
	})
}
