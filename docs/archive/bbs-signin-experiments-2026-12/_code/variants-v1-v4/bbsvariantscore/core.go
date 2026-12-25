package bbsvariantscore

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

type Options struct {
	Precheck         bool
	ChallengeObserve bool
}

type Forum struct {
	ID      string `json:"id"`
	ForumID string `json:"forum_id"`
	Name    string `json:"name"`
}

type Profile struct {
	SaltApp                  string           `json:"salt_app"`
	SaltWeb                  string           `json:"salt_web"`
	SaltX6                   string           `json:"salt_x6"`
	AppVersion               string           `json:"app_version"`
	CommunityAppVersion      string           `json:"community_app_version"`
	AppID                    string           `json:"app_id"`
	CsmSource                string           `json:"csm_source"`
	MinimalSignHeaders       bool             `json:"minimal_sign_headers"`
	SignGIDSString           bool             `json:"sign_gids_string"`
	BBSTasksURL              string           `json:"bbs_tasks_url"`
	BBSSignURL               string           `json:"bbs_sign_url"`
	BBSStatusURL             string           `json:"bbs_status_url"`
	BBSPostListURL           string           `json:"bbs_post_list_url"`
	BBSDetailURL             string           `json:"bbs_detail_url"`
	BBSShareURL              string           `json:"bbs_share_url"`
	BBSLikeURL               string           `json:"bbs_like_url"`
	BBSCreateVerificationURL string           `json:"bbs_create_verification_url"`
	Forums                   map[string]Forum `json:"forums"`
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
	run        pluginapi.RunMessage
	host       jsonAPI
	p          Profile
	opts       Options
	logs       []string
	stopWrites bool
	observed   bool
}

func (r *runner) push(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}
func (r *runner) wait() { sleep() }

func (r *runner) webviewUA() string {
	return "Mozilla/5.0 (Linux; Android 12; Unspecified Device) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/103.0.5060.129 Mobile Safari/537.36 miHoYoBBS/" + r.p.AppVersion
}

func (r *runner) bbsHeaders(task bool) map[string]string {
	if task {
		return map[string]string{"Accept": "application/json, text/plain, */*", "Origin": "https://webstatic.mihoyo.com", "User-Agent": r.webviewUA(), "Referer": "https://webstatic.mihoyo.com", "Accept-Language": "zh-CN,en-US;q=0.8", "X-Requested-With": "com.mihoyo.hyperion", "Cookie": secretRef(r.run, "cn_cookie")}
	}
	ts, nonce := nowNonce()
	h := map[string]string{"DS": dsApp(ts, nonce, r.p.SaltApp), "cookie": fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", r.run.Account.STUID, secretRef(r.run, "stoken"), r.run.Account.MID), "x-rpc-client_type": "2", "x-rpc-app_version": r.p.AppVersion, "x-rpc-sys_version": "12", "x-rpc-channel": "miyousheluodi", "x-rpc-device_id": deviceString(r.run.Device, "id"), "x-rpc-device_name": deviceString(r.run.Device, "name"), "x-rpc-device_model": deviceString(r.run.Device, "model"), "x-rpc-h265_supported": "1", "Referer": "https://app.mihoyo.com", "x-rpc-verify_key": r.p.AppID, "x-rpc-csm_source": firstNonEmpty(r.p.CsmSource, "discussion"), "Content-Type": "application/json; charset=UTF-8", "User-Agent": "okhttp/4.9.3"}
	if fp := deviceString(r.run.Device, "fp"); fp != "" {
		h["x-rpc-device_fp"] = fp
	}
	return h
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (r *runner) signHeaders() map[string]string {
	version := firstNonEmpty(r.p.CommunityAppVersion, r.p.AppVersion)
	if !r.p.MinimalSignHeaders {
		h := r.bbsHeaders(false)
		h["x-rpc-app_version"] = version
		return h
	}
	h := map[string]string{
		"cookie":            fmt.Sprintf("stuid=%s;stoken=%s;mid=%s;", r.run.Account.STUID, secretRef(r.run, "stoken"), r.run.Account.MID),
		"x-rpc-client_type": "2",
		"x-rpc-app_version": version,
		"x-rpc-device_id":   deviceString(r.run.Device, "id"),
		"x-rpc-channel":     "miyousheluodi",
		"x-rpc-verify_key":  r.p.AppID,
		"x-rpc-csm_source":  firstNonEmpty(r.p.CsmSource, "home"),
		"Referer":           "https://app.mihoyo.com",
		"Content-Type":      "application/json",
		"User-Agent":        "okhttp/4.9.3",
	}
	if fp := deviceString(r.run.Device, "fp"); fp != "" {
		h["x-rpc-device_fp"] = fp
	}
	return h
}

func (r *runner) statusHeaders() map[string]string {
	return map[string]string{
		"Accept":     "application/json, text/plain, */*",
		"Origin":     "https://webstatic.mihoyo.com",
		"Referer":    "https://webstatic.mihoyo.com",
		"User-Agent": r.webviewUA(),
		"Cookie":     secretRef(r.run, "cn_cookie"),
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

func hasAigis(headers map[string][]string) bool {
	for key, values := range headers {
		if strings.EqualFold(key, "x-rpc-aigis") && len(values) > 0 {
			return true
		}
	}
	return false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0" && strings.ToLower(x) != "false"
	default:
		return false
	}
}

func challengeJSON(j map[string]any) bool {
	if retcode(j) == 1034 {
		return true
	}
	for _, obj := range []map[string]any{j, dataMap(j)} {
		for _, key := range []string{"gt", "challenge", "captcha", "aigis", "is_risk", "gt_result"} {
			if truthy(obj[key]) {
				return true
			}
		}
		if truthy(obj["risk_code"]) {
			return true
		}
		if success, ok := obj["success"].(float64); ok && success == 1 {
			return true
		}
	}
	return false
}

func limitedOrChallenged(status int, headers map[string][]string, j map[string]any) bool {
	return status == 403 || status == 429 || hasAigis(headers) || challengeJSON(j)
}

type signStatus int

const (
	statusUnknown signStatus = iota
	statusUnsigned
	statusSigned
	statusChallenge
	statusCredential
	statusNetwork
)

func parseSignedFlag(j map[string]any) (bool, bool) {
	v, ok := dataMap(j)["is_signed"].(bool)
	return v, ok
}

func (r *runner) querySignStatus(f Forum) (signStatus, bool) {
	j, status, headers, capErr, err := r.doJSON("GET", r.p.BBSStatusURL+"?gids="+url.QueryEscape(f.ID), r.statusHeaders(), "")
	if err != nil || capErr != nil {
		r.push("%s：签到状态查询网络失败，未提交签到", f.Name)
		return statusNetwork, false
	}
	if retcode(j) == -100 {
		return statusCredential, false
	}
	if limitedOrChallenged(status, headers, j) {
		return statusChallenge, false
	}
	if retcode(j) != 0 {
		r.push("%s：签到状态接口拒绝 retcode=%d，未提交签到", f.Name, retcode(j))
		return statusUnknown, false
	}
	signed, ok := parseSignedFlag(j)
	if !ok {
		r.push("%s：签到状态结构无法确认，未提交签到", f.Name)
		return statusUnknown, false
	}
	if signed {
		return statusSigned, true
	}
	return statusUnsigned, false
}

func (r *runner) observeChallenge() {
	if !r.opts.ChallengeObserve || r.observed || r.p.BBSCreateVerificationURL == "" {
		return
	}
	r.observed = true
	j, status, headers, capErr, err := r.doJSON("GET", r.p.BBSCreateVerificationURL, r.signHeaders(), "")
	if err != nil || capErr != nil {
		r.push("验证码初始化观测：网络失败")
		return
	}
	d := dataMap(j)
	parts := []string{fmt.Sprintf("retcode=%d", retcode(j)), fmt.Sprintf("http=%d", status)}
	if hasAigis(headers) {
		parts = append(parts, "aigis_header=true")
	}
	for _, key := range []string{"gt", "challenge", "captcha", "aigis", "is_risk", "gt_result"} {
		if truthy(d[key]) || truthy(j[key]) {
			parts = append(parts, key+"=present")
		}
	}
	r.push("验证码初始化观测：%s", strings.Join(parts, " "))
}

func (r *runner) markChallenge(task *pluginapi.TaskResult, res *moduleResult, context string) {
	res.Captcha = true
	r.stopWrites = true
	markWithCode(task, "captcha", "触发验证码，社区签到未完成", "captcha")
	r.push("%s触发验证码/风控挑战，停止后续社区写请求", context)
	r.observeChallenge()
}

func (r *runner) signBody(f Forum) string {
	if r.p.SignGIDSString {
		return fmt.Sprintf(`{"gids":"%s"}`, f.ID)
	}
	return fmt.Sprintf(`{"gids":%s}`, f.ID)
}

func (r *runner) submitSign(f Forum) (map[string]any, int, map[string][]string, *pluginapi.CapabilityError, error) {
	body := r.signBody(f)
	ts, nonce := nowNonce()
	h := r.signHeaders()
	h["DS"] = dsX6(ts, nonce, "", body, r.p.SaltX6)
	return r.doJSON("POST", r.p.BBSSignURL, h, body)
}

func (r *runner) signLegacy(f Forum, task *pluginapi.TaskResult, res *moduleResult) bool {
	out, status, headers, capErr, err := r.submitSign(f)
	if err != nil || capErr != nil {
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到网络失败", "net_failure")
		r.push("%s：签到网络失败", f.Name)
		return true
	}
	if limitedOrChallenged(status, headers, out) {
		r.markChallenge(task, res, "社区签到")
		return false
	}
	if retcode(out) == -100 {
		res.CredentialExpired = true
		markWithCode(task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("社区签到 Cookie 已失效")
		return false
	}
	if retcode(out) == 0 || retcode(out) == 1008 {
		msg := message(out)
		if msg == "OK" || msg == "" {
			msg = "签到成功"
		}
		r.push("%s%s", f.Name, msg)
	} else {
		res.Partial = true
		markWithCode(task, "partial", fmt.Sprintf("%s签到失败 retcode=%d", f.Name, retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		r.push("%s签到失败 retcode=%d", f.Name, retcode(out))
	}
	r.wait()
	return true
}

func (r *runner) signPrecheck(f Forum, task *pluginapi.TaskResult, res *moduleResult) bool {
	state, _ := r.querySignStatus(f)
	switch state {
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
	out, status, headers, capErr, err := r.submitSign(f)
	if err != nil || capErr != nil {
		res.Partial = true
		markWithCode(task, "partial", f.Name+"签到提交结果不确定，未重发", "net_failure")
		r.push("%s：签到提交网络失败，按可能已提交处理，未重发", f.Name)
		return false
	}
	if limitedOrChallenged(status, headers, out) {
		r.markChallenge(task, res, f.Name+"签到")
		return false
	}
	if retcode(out) == -100 {
		res.CredentialExpired = true
		markWithCode(task, "credential_expired", "Cookie 已失效", "credential_expired")
		r.push("社区签到 Cookie 已失效")
		return false
	}
	if retcode(out) != 0 && retcode(out) != 1008 {
		res.Partial = true
		markWithCode(task, "partial", fmt.Sprintf("%s签到失败 retcode=%d", f.Name, retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		r.push("%s签到失败 retcode=%d", f.Name, retcode(out))
		return true
	}
	after, _ := r.querySignStatus(f)
	if after == statusSigned {
		if retcode(out) == 1008 {
			r.push("%s今日已打卡", f.Name)
		} else {
			r.push("%s签到成功并回读确认", f.Name)
		}
		r.wait()
		return true
	}
	if after == statusChallenge {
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
	j, status, headers, capErr, err := r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", taskHeader, "")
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
	if limitedOrChallenged(status, headers, j) {
		r.markChallenge(&task, &res, "米游社任务列表")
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
	forums := []Forum{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := r.p.Forums[fmt.Sprint(id)]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []Forum{r.p.Forums["5"]}
	}
	if boolValue(cfg, "checkin", true) && !state.Sign {
		for _, forum := range forums {
			cont := true
			if r.opts.Precheck {
				cont = r.signPrecheck(forum, &task, &res)
			} else {
				cont = r.signLegacy(forum, &task, &res)
			}
			if !cont || r.stopWrites || res.CredentialExpired {
				break
			}
		}
	}
	if r.stopWrites || res.CredentialExpired {
		return res
	}
	posts := r.getPosts(forums[0].ForumID, 5)
	readEnabled := boolValue(cfg, "read", true)
	likeEnabled := boolValue(cfg, "like", true)
	shareEnabled := boolValue(cfg, "share", true)
	readNeed, likeNeed := 3, 5
	for _, post := range posts {
		if r.stopWrites {
			break
		}
		if readEnabled && !state.Read && readNeed > 0 {
			r.readPost(post[0])
			readNeed--
			r.wait()
		}
		if likeEnabled && !state.Like && likeNeed > 0 {
			likeState := r.likePost(post[0])
			if likeState == statusChallenge {
				r.markChallenge(&task, &res, "点赞任务")
				break
			}
			if likeState != statusSigned {
				res.Partial = true
				markWithCode(&task, "partial", "点赞任务失败", "api_error")
			}
			likeNeed--
			r.wait()
		}
		if shareEnabled && !state.Share {
			shareState := r.sharePost(post[0])
			if shareState == statusChallenge {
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
	if r.stopWrites || res.CredentialExpired {
		return res
	}
	j, _, _, _, err = r.doJSON("GET", r.p.BBSTasksURL+"?point_sn=myb", taskHeader, "")
	if err == nil && retcode(j) == 0 {
		state = parseMissions(j)
		r.push("今天已经获得 %d 个米游币", state.Already)
		r.push("一共有 %d 米游币", state.Total)
	}
	return res
}

func (r *runner) getPosts(forumID string, count int) [][2]string {
	q := url.Values{"forum_id": {forumID}, "is_good": {"false"}, "is_hot": {"false"}, "page_size": {"20"}, "sort_type": {"1"}}
	j, _, _, _, err := r.doJSON("GET", r.p.BBSPostListURL+"?"+q.Encode(), r.bbsHeaders(false), "")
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
	_, _, _, _, _ = r.doJSON("GET", r.p.BBSDetailURL+"?post_id="+url.QueryEscape(postID), r.bbsHeaders(false), "")
}
func (r *runner) likePost(postID string) signStatus {
	j, status, headers, _, err := r.doJSON("POST", r.p.BBSLikeURL, r.bbsHeaders(false), jsonBody(map[string]any{"post_id": postID, "is_cancel": false}))
	if err != nil {
		return statusNetwork
	}
	if limitedOrChallenged(status, headers, j) {
		return statusChallenge
	}
	if retcode(j) == 7102 || message(j) == "OK" || retcode(j) == 0 {
		return statusSigned
	}
	return statusUnknown
}
func (r *runner) sharePost(postID string) signStatus {
	q := url.Values{"entity_id": {postID}, "entity_type": {"1"}}
	j, status, headers, _, _ := r.doJSON("GET", r.p.BBSShareURL+"?"+q.Encode(), r.bbsHeaders(false), "")
	if limitedOrChallenged(status, headers, j) {
		return statusChallenge
	}
	return statusSigned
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

func Run(run pluginapi.RunMessage, host jsonAPI, opts Options) pluginapi.ResultMessage {
	var p Profile
	if err := json.Unmarshal(run.Profile, &p); err != nil {
		return pluginapi.ResultMessage{Status: "failed", Tasks: []pluginapi.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "failed", Reason: "插件 profile 无效", ReasonCode: "plugin_internal"}}, Logs: []string{"插件 profile 无效"}}
	}
	r := &runner{run: run, host: host, p: p, opts: opts}
	res := r.runBBS()
	return pluginapi.ResultMessage{Status: resultStatus(res), Tasks: res.Tasks, Logs: r.logs, DeviceUpdates: nil}
}
