package main

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

// ---- 状态化脚本宿主：预查与回读命中同一端点但响应随时间演化，FakeHost 的静态映射无法表达 ----

type fakeReply struct {
	status  int
	headers map[string][]string
	body    string
	capErr  *pluginapi.CapabilityError
}

type scriptHost struct {
	requests []pluginapi.HTTPJSONParams
	handler  func(pluginapi.HTTPJSONParams) fakeReply
}

func (h *scriptHost) DoJSON(params pluginapi.HTTPJSONParams) (*pluginapi.HTTPJSONResult, *pluginapi.CapabilityError, error) {
	h.requests = append(h.requests, params)
	rep := h.handler(params)
	if rep.capErr != nil {
		return nil, rep.capErr, nil
	}
	status := rep.status
	if status == 0 {
		status = 200
	}
	headers := rep.headers
	if headers == nil {
		headers = map[string][]string{}
	}
	return &pluginapi.HTTPJSONResult{Status: status, Headers: headers, BodyText: rep.body}, nil, nil
}

func (h *scriptHost) count(part string) int {
	n := 0
	for _, r := range h.requests {
		if strings.Contains(r.URL, part) {
			n++
		}
	}
	return n
}

func (h *scriptHost) find(part string) *pluginapi.HTTPJSONParams {
	for i := range h.requests {
		if strings.Contains(h.requests[i].URL, part) {
			return &h.requests[i]
		}
	}
	return nil
}

func okJSON(body string) fakeReply { return fakeReply{body: body} }

func netErr() fakeReply {
	return fakeReply{capErr: &pluginapi.CapabilityError{Kind: "network", Message: "connection reset"}}
}

// route 按端点子串分发，每个端点的响应序列按调用次序弹出，耗尽后重复最后一个。
func route(routes map[string][]fakeReply) func(pluginapi.HTTPJSONParams) fakeReply {
	counters := map[string]int{}
	return func(req pluginapi.HTTPJSONParams) fakeReply {
		for key, seq := range routes {
			if strings.Contains(req.URL, key) {
				i := counters[key]
				counters[key]++
				if i >= len(seq) {
					return seq[len(seq)-1]
				}
				return seq[i]
			}
		}
		return fakeReply{capErr: &pluginapi.CapabilityError{Kind: "internal", Message: "unmocked url: " + req.URL}}
	}
}

// ---- 夹具 ----

const precheckSigned = `{"retcode":0,"message":"OK","data":{"is_signed":true}}`
const precheckUnsigned = `{"retcode":0,"message":"OK","data":{"is_signed":false}}`
const signOK = `{"retcode":0,"message":"OK","data":{}}`

const unsignedMissions = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
const postTasksMissions = `{"retcode":0,"message":"OK","data":{"can_get_points":40,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":true},{"mission_id":59,"is_get_award":false,"total_num":3},{"mission_id":60,"is_get_award":false,"total_num":5},{"mission_id":61,"is_get_award":false}]}}`
const allDoneMissions = `{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":40,"total_points":100,"states":[{"mission_id":58,"is_get_award":true},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`

const postListFixture = `{"retcode":0,"message":"OK","data":{"list":[
{"post":{"post_id":"101","subject":"日常交流"}},
{"post":{"post_id":"102","subject":"攻略分享"}},
{"post":{"post_id":"103","subject":"心得"}},
{"post":{"post_id":"104","subject":"讨论"}},
{"post":{"post_id":"105","subject":"水楼"}}]}}`

const statusPath = "/apihub/api/querySignInStatus"
const signPath = "/apihub/app/api/signIn"
const missionsPath = "/apihub/wapi/getUserMissionsState"

func disableSleep(t *testing.T) {
	t.Helper()
	old := sleep
	sleep = func() {}
	t.Cleanup(func() { sleep = old })
}

func runMessageWith(t *testing.T, cfg map[string]any) pluginapi.RunMessage {
	t.Helper()
	profile, err := os.ReadFile("profile.json")
	if err != nil {
		t.Fatal(err)
	}
	return pluginapi.RunMessage{
		Job:        pluginapi.Job{Kind: "bbs", Scope: "all"},
		Account:    pluginapi.Account{ID: 1, DisplayName: "测试", STUID: "100", MID: "mid"},
		SecretRefs: []string{"cn_cookie", "stoken"},
		Device:     map[string]any{"id": "device-id"},
		TaskConfig: cfg,
		Profile:    json.RawMessage(profile),
	}
}

func testRunMessage(t *testing.T) pluginapi.RunMessage {
	return runMessageWith(t, map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": false, "like": false, "share": false})
}

func signinOnlyRoutes(precheckSeq []string, signReplies []fakeReply) map[string][]fakeReply {
	pre := []fakeReply{}
	for _, body := range precheckSeq {
		pre = append(pre, okJSON(body))
	}
	return map[string][]fakeReply{
		statusPath:   pre,
		signPath:     signReplies,
		missionsPath: {okJSON(unsignedMissions)},
	}
}

func logsContain(logs []string, part string) bool {
	for _, line := range logs {
		if strings.Contains(line, part) {
			return true
		}
	}
	return false
}

// ---- 预查/条件写/回读核心行为 ----

func TestAlreadySignedSkipsSubmit(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{precheckSigned}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if host.count(signPath) != 0 {
		t.Fatalf("signed forum must not be written, signIn calls=%d", host.count(signPath))
	}
	if !logsContain(out.Logs, "今日已打卡") {
		t.Fatalf("logs=%v", out.Logs)
	}
}

func TestUnsignedSubmitsAndReadbackConfirms(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{precheckUnsigned, precheckSigned}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if host.count(statusPath) != 2 || host.count(signPath) != 1 {
		t.Fatalf("precheck+readback=%d sign=%d, want 2/1", host.count(statusPath), host.count(signPath))
	}
	sign := host.find(signPath)
	if sign == nil {
		t.Fatal("no sign request")
	}
	if sign.Body != `{"gids":"5"}` {
		t.Fatalf("string gids body expected, got %q", sign.Body)
	}
	if !logsContain(out.Logs, "签到成功并回读确认") {
		t.Fatalf("logs=%v", out.Logs)
	}
}

func TestPrecheckRejectsSkipsWrite(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{`{"retcode":-1,"message":"err","data":{}}`}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 0 {
		t.Fatalf("uncertain status must not write, signIn=%d", host.count(signPath))
	}
}

func TestPrecheckShapeUnknownSkipsWrite(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{`{"retcode":0,"message":"OK","data":{"other":1}}`}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 0 {
		t.Fatalf("unreadable status must not write, signIn=%d", host.count(signPath))
	}
}

func TestPrecheckNetworkFailureSkipsWrite(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {netErr()},
		signPath:     {okJSON(signOK)},
		missionsPath: {okJSON(unsignedMissions)},
	})}
	out := runJob(testRunMessage(t), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 0 {
		t.Fatalf("precheck network failure must not write, signIn=%d", host.count(signPath))
	}
}

func TestPrecheckCredentialExpired(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{`{"retcode":-100,"message":"login expired","data":{}}`}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "credential_expired" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 0 {
		t.Fatalf("expired credential must not write, signIn=%d", host.count(signPath))
	}
}

// ---- 挑战即停 ----

func TestSubmitCaptchaStopsAllWrites(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5), float64(8)}, "read": true, "like": true, "share": true}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckUnsigned)},
		signPath:     {okJSON(`{"retcode":1034,"message":"captcha","data":{}}`)},
		missionsPath: {okJSON(postTasksMissions)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
	// 第一板块挑战后：第二板块的预查都不应发生，帖子任务写全部跳过
	if host.count(statusPath) != 1 {
		t.Fatalf("second forum precheck must not happen, status calls=%d", host.count(statusPath))
	}
	for _, part := range []string{"getPostFull", "upvotePost", "getShareConf"} {
		if host.count(part) != 0 {
			t.Fatalf("post task write %s must be skipped on captcha, calls=%d", part, host.count(part))
		}
	}
	if !logsContain(out.Logs, "停止后续社区写请求") {
		t.Fatalf("logs=%v", out.Logs)
	}
}

func TestSubmitHttp403TreatedAsChallenge(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckUnsigned)},
		signPath:     {{status: 403, body: `{"retcode":1034,"data":{}}`}},
		missionsPath: {okJSON(unsignedMissions)},
	})}
	out := runJob(testRunMessage(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
}

func TestSubmitAigisHeaderTreatedAsChallenge(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckUnsigned)},
		signPath:     {{headers: map[string][]string{"x-rpc-aigis": {"blob"}}, body: signOK}},
		missionsPath: {okJSON(unsignedMissions)},
	})}
	out := runJob(testRunMessage(t), host)
	if out.Status != "captcha" {
		t.Fatalf("status=%s", out.Status)
	}
}

// ---- 不确定不重发纪律 ----

func TestSubmitNetworkFailureNoResubmit(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5), float64(8)}, "read": false, "like": false, "share": false}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckUnsigned)},
		signPath:     {netErr()},
		missionsPath: {okJSON(unsignedMissions)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 1 {
		t.Fatalf("uncertain write must not be resubmitted, signIn=%d", host.count(signPath))
	}
	// 状态不确定后停止后续板块，避免在未知状态下继续叠加写
	if host.count(statusPath) != 1 {
		t.Fatalf("loop must stop after uncertain write, status calls=%d", host.count(statusPath))
	}
}

func TestReadbackUnconfirmedNoResubmit(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{precheckUnsigned, precheckUnsigned}, []fakeReply{okJSON(signOK)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count(signPath) != 1 {
		t.Fatalf("unconfirmed write must not be resubmitted, signIn=%d", host.count(signPath))
	}
	if !logsContain(out.Logs, "回读未确认") {
		t.Fatalf("logs=%v", out.Logs)
	}
}

func TestRetcode1008ConfirmedAsSigned(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(signinOnlyRoutes([]string{precheckUnsigned, precheckSigned}, []fakeReply{okJSON(`{"retcode":1008,"message":"already signed","data":{}}`)}))}
	out := runJob(testRunMessage(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	if !logsContain(out.Logs, "今日已打卡") {
		t.Fatalf("logs=%v", out.Logs)
	}
}

func TestMultiForumBothSignIn(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5), float64(8)}, "read": false, "like": false, "share": false}
	host := &scriptHost{handler: route(signinOnlyRoutes(
		[]string{precheckUnsigned, precheckSigned, precheckUnsigned, precheckSigned},
		[]fakeReply{okJSON(signOK)},
	))}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	if host.count(signPath) != 2 {
		t.Fatalf("both forums should be written, signIn=%d", host.count(signPath))
	}
}

// ---- 任务列表退化解耦 ----

func TestMissionFailureDoesNotBlockSignin(t *testing.T) {
	disableSleep(t)
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckSigned)},
		signPath:     {okJSON(signOK)},
		missionsPath: {netErr()},
	})}
	out := runJob(testRunMessage(t), host)
	// 签到按预查正常执行（已签跳过），任务列表失败只降级帖子任务
	if host.count(statusPath) == 0 {
		t.Fatal("precheck must still run when mission endpoint fails")
	}
	if out.Status != "success" {
		// 本用例帖子任务全部关闭，任务列表失败不应产生 partial
		t.Fatalf("status=%s tasks=%#v", out.Status, out.Tasks)
	}
}

func TestMissionFailurePartialWhenPostTasksEnabled(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": true, "like": true, "share": true}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckSigned)},
		signPath:     {okJSON(signOK)},
		missionsPath: {netErr()},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "partial" {
		t.Fatalf("status=%s", out.Status)
	}
	if host.count("getPostFull") != 0 {
		t.Fatal("post tasks must be skipped when mission state unavailable")
	}
	found := false
	for _, task := range out.Tasks {
		if strings.Contains(task.Reason, "获取任务列表网络失败") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected mission failure reason: %#v", out.Tasks)
	}
}

// ---- 帖子任务（保留能力，任务列表驱动） ----

func TestPostTasksExecuteWhenClean(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": true, "like": true, "share": true}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:                   {okJSON(precheckSigned)},
		missionsPath:                 {okJSON(postTasksMissions)},
		"/post/api/getForumPostList": {okJSON(postListFixture)},
		"/post/api/getPostFull":      {okJSON(`{"retcode":0,"data":{}}`)},
		"/apihub/sapi/upvotePost":    {okJSON(`{"retcode":0,"message":"OK","data":{}}`)},
		"/apihub/api/getShareConf":   {okJSON(`{"retcode":0,"data":{}}`)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	if host.count("getPostFull") != 3 {
		t.Fatalf("read 3 posts expected, got %d", host.count("getPostFull"))
	}
	if host.count("upvotePost") != 5 {
		t.Fatalf("like 5 posts expected, got %d", host.count("upvotePost"))
	}
	if host.count("getShareConf") != 1 {
		t.Fatalf("share once expected, got %d", host.count("getShareConf"))
	}
}

func TestPostListUsesOnlyNeededPageSize(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": true, "like": false, "share": false}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:                   {okJSON(precheckSigned)},
		missionsPath:                 {okJSON(postTasksMissions)},
		"/post/api/getForumPostList": {okJSON(postListFixture)},
		"/post/api/getPostFull":      {okJSON(`{"retcode":0,"data":{}}`)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	req := host.find("/post/api/getForumPostList")
	if req == nil {
		t.Fatal("post list was not requested")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Query().Get("page_size"); got != "5" {
		t.Fatalf("page_size=%q url=%s", got, req.URL)
	}
}

func TestPostTasksSkippedWhenMissionsDone(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": true, "like": true, "share": true}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		statusPath:   {okJSON(precheckSigned)},
		missionsPath: {okJSON(allDoneMissions)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	for _, part := range []string{"getPostFull", "upvotePost", "getShareConf", "getForumPostList"} {
		if host.count(part) != 0 {
			t.Fatalf("%s must not be requested when missions done", part)
		}
	}
}

func TestCheckinDisabledSkipsPrecheck(t *testing.T) {
	disableSleep(t)
	cfg := map[string]any{"enable": true, "checkin": false, "checkin_list": []any{float64(5)}, "read": false, "like": false, "share": false}
	host := &scriptHost{handler: route(map[string][]fakeReply{
		missionsPath: {okJSON(allDoneMissions)},
	})}
	out := runJob(runMessageWith(t, cfg), host)
	if out.Status != "success" {
		t.Fatalf("status=%s logs=%v", out.Status, out.Logs)
	}
	if host.count(statusPath) != 0 || host.count(signPath) != 0 {
		t.Fatalf("checkin disabled must not touch signin endpoints: status=%d sign=%d", host.count(statusPath), host.count(signPath))
	}
}
