package signin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeJSONResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func bbsCaptchaGameSuccessTransport(t *testing.T) http.RoundTripper {
	t.Helper()
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/apihub/wapi/getUserMissionsState":
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
		case "/apihub/app/api/signIn":
			body = `{"retcode":1034,"message":"captcha","data":{}}`
		case "/post/api/getForumPostList":
			body = `{"retcode":0,"message":"OK","data":{"list":[]}}`
		case "/binding/api/getUserGameRolesByCookie":
			body = `{"retcode":0,"message":"OK","data":{"list":[{"nickname":"测试角色","game_uid":"100000001","region":"cn_gf01"}]}}`
		case "/event/luna/home":
			body = `{"retcode":0,"message":"OK","data":{"awards":[]}}`
		case "/event/luna/info":
			body = `{"retcode":0,"message":"OK","data":{"first_bind":false,"is_sign":false,"total_sign_day":1}}`
		case "/event/luna/sign":
			body = `{"retcode":0,"message":"OK","data":{"success":0}}`
		default:
			t.Errorf("unexpected request: %s", req.URL.String())
			body = `{"retcode":999,"message":"unexpected","data":{}}`
		}
		return fakeJSONResponse(body), nil
	})
}

func captchaVsGameSuccessTaskConfig() map[string]any {
	return map[string]any{
		"mihoyobbs": map[string]any{"enable": true, "checkin": true, "checkin_list": []any{2.0}},
		"games": map[string]any{"cn": map[string]any{
			"enable":  true,
			"genshin": map[string]any{"checkin": true},
		}},
	}
}

func TestRunGameRoleListFailureIsStructured(t *testing.T) {
	client := &Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/binding/api/getUserGameRolesByCookie" {
			t.Errorf("unexpected request: %s", req.URL.String())
		}
		return fakeJSONResponse(`{"retcode":500,"message":"server error","data":{}}`), nil
	})}, RandSleep: false}
	profile := mhyproto.DefaultProfile()
	res := client.runGame(Context{Enabled: true, CNCookie: "ltuid=1; cookie_token=fake;"}, profile, profile.CNGames[3])
	if !res.Partial || res.Captcha || res.CredentialExpired {
		t.Fatalf("unexpected module result %#v", res)
	}
	if len(res.Tasks) != 1 {
		t.Fatalf("task result count=%d", len(res.Tasks))
	}
	task := res.Tasks[0]
	if task.Status != "partial" || !strings.Contains(task.Reason, "获取游戏角色列表失败 retcode=500") {
		t.Fatalf("unexpected role list failure detail %#v", task)
	}
}

func TestUserSafeDetailFocusUsesStructuredTaskNames(t *testing.T) {
	tasks := []TaskResult{
		{Key: "games.cn.genshin", Name: "原神游戏签到", Status: "success"},
		{Key: "games.cn.honkai_sr", Name: "崩坏：星穹铁道游戏签到", Status: "captcha", Reason: "触发验证码，游戏签到未完成"},
	}
	if got := UserSafeDetailFocus(tasks); got != "崩坏：星穹铁道游戏签到" {
		t.Fatalf("detail focus %q", got)
	}
	partialFirst := []TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "partial", Reason: "网络失败"}}
	tasks = append(partialFirst, tasks...)
	if got := UserSafeDetailFocus(tasks); got != "崩坏：星穹铁道游戏签到 等 2 项" {
		t.Fatalf("multi detail focus %q", got)
	}
}

func TestExecuteBbsCaptchaGameSuccessProducesTaskDetails(t *testing.T) {
	client := &Client{HTTP: &http.Client{Transport: bbsCaptchaGameSuccessTransport(t)}, RandSleep: false}
	res := client.Execute(Context{
		Enabled:    true,
		CNCookie:   "ltuid=1; cookie_token=fake;",
		TaskConfig: captchaVsGameSuccessTaskConfig(),
	})
	if res.Status != "captcha" || res.ErrorType != "captcha" {
		t.Fatalf("overall result status=%q error_type=%q", res.Status, res.ErrorType)
	}
	if len(res.Tasks) != 2 {
		t.Fatalf("task result count=%d tasks=%#v", len(res.Tasks), res.Tasks)
	}
	tasks := map[string]TaskResult{}
	for _, task := range res.Tasks {
		tasks[task.Key] = task
	}
	bbs := tasks["mihoyobbs"]
	if bbs.Status != "captcha" || !strings.Contains(bbs.Reason, "验证码") {
		t.Fatalf("bbs task detail %#v", bbs)
	}
	genshin := tasks["games.cn.genshin"]
	if genshin.Status != "success" {
		t.Fatalf("genshin task detail %#v", genshin)
	}

	summaryBytes, err := json.Marshal(res.Summary)
	if err != nil {
		t.Fatal(err)
	}
	var summary struct {
		TaskResults []TaskResult `json:"task_results"`
	}
	if err := json.Unmarshal(summaryBytes, &summary); err != nil {
		t.Fatal(err)
	}
	if len(summary.TaskResults) != 2 {
		t.Fatalf("summary task results missing: %s", summaryBytes)
	}

	lines := UserSafeDetailLines(res.Tasks)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"米游社社区签到：需要验证码（触发验证码，社区签到未完成）",
		"原神游戏签到：成功",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("user detail lines missing %q:\n%s", want, joined)
		}
	}
}

func TestExecuteSummaryContainsBuiltinImplAndReasonCode(t *testing.T) {
	client := &Client{HTTP: &http.Client{Transport: bbsCaptchaGameSuccessTransport(t)}, RandSleep: false}
	res := client.Execute(Context{
		Enabled:    true,
		CNCookie:   "ltuid=1; cookie_token=fake;",
		TaskConfig: captchaVsGameSuccessTaskConfig(),
	})
	if got := res.Summary["impl"]; got != ImplBuiltin {
		t.Fatalf("summary impl=%#v", got)
	}
	var bbs TaskResult
	for _, task := range res.Tasks {
		if task.Key == "mihoyobbs" {
			bbs = task
		}
	}
	if bbs.ReasonCode != "captcha" {
		t.Fatalf("bbs reason_code=%q", bbs.ReasonCode)
	}
}

func TestCustomProfileDrivesBuiltinBBSExecution(t *testing.T) {
	profile := mhyproto.DefaultProfile()
	profile.BBSTasksURL = "https://profile.invalid/custom-missions"
	profile.AppVersion = "9.9.9-test"
	var gotURL, gotUA string
	client := &Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotURL = req.URL.String()
		gotUA = req.Header.Get("User-Agent")
		if req.URL.Path != "/custom-missions" {
			t.Errorf("unexpected request path: %s", req.URL.String())
		}
		return fakeJSONResponse(`{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":20,"total_points":100,"states":[]}}`), nil
	})}, RandSleep: false, Profile: &profile}
	res := client.runBBS(Context{Enabled: true, CNCookie: "ltuid=1; cookie_token=fake;", TaskConfig: map[string]any{"enable": true, "checkin": false}}, profile)
	if res.Failed || res.Partial || res.Captcha || res.CredentialExpired {
		t.Fatalf("unexpected module result %#v", res)
	}
	if gotURL != "https://profile.invalid/custom-missions?point_sn=myb" {
		t.Fatalf("profile-driven url %q", gotURL)
	}
	if gotUA == "" || !strings.HasSuffix(gotUA, "miHoYoBBS/9.9.9-test") {
		t.Fatalf("profile-driven user agent %q", gotUA)
	}
}

func TestPrepareSessionIsExplicitBeforeExecutePrepared(t *testing.T) {
	exchangeCalls := 0
	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/account/ma-cn-session/app/exchange" {
			t.Errorf("unexpected request: %s", req.URL.String())
			return fakeJSONResponse(`{"retcode":999,"message":"unexpected","data":{}}`), nil
		}
		exchangeCalls++
		var payload struct {
			DstTokenType int `json:"dst_token_type"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode exchange body: %v", err)
		}
		token := fmt.Sprintf("exchange-token-%d", payload.DstTokenType)
		return fakeJSONResponse(fmt.Sprintf(`{"retcode":0,"message":"OK","data":{"token":{"token":%q}}}`, token)), nil
	})}
	profile := mhyproto.DefaultProfile()
	client := &Client{HTTP: httpClient, QR: &qrlogin.Client{HTTP: httpClient, Profile: &profile}, RandSleep: false, Profile: &profile}
	ctx := Context{
		Enabled:  true,
		CNCookie: "ltuid=1;",
		SToken:   "stoken-test-123456",
		STUID:    "1",
		MID:      "mid-test",
		Device:   map[string]any{"id": "device-test"},
		TaskConfig: map[string]any{
			"mihoyobbs": map[string]any{"enable": false},
			"games":     map[string]any{"cn": map[string]any{"enable": false}},
		},
	}
	prepared := client.PrepareSession(ctx)
	if exchangeCalls != 2 {
		t.Fatalf("exchange calls after prepare=%d", exchangeCalls)
	}
	for _, want := range []string{"ltoken_v2=exchange-token-2", "cookie_token_v2=exchange-token-4"} {
		if !strings.Contains(prepared.UpdatedCookie, want) {
			t.Fatalf("updated cookie missing %q: %q", want, prepared.UpdatedCookie)
		}
	}
	exchangeCalls = 0
	_ = client.ExecutePrepared(PreparedSession{Context: ctx})
	if exchangeCalls != 0 {
		t.Fatalf("ExecutePrepared unexpectedly prepared session, exchange calls=%d", exchangeCalls)
	}
}

func TestExecuteScopesTaskConfigToModuleSubtrees(t *testing.T) {
	taskConfig := captchaVsGameSuccessTaskConfig()
	taskConfig["enable"] = false
	client := &Client{HTTP: &http.Client{Transport: bbsCaptchaGameSuccessTransport(t)}, RandSleep: false}
	res := client.Execute(Context{
		Enabled:    true,
		CNCookie:   "ltuid=1; cookie_token=fake;",
		TaskConfig: taskConfig,
	})
	if len(res.Tasks) != 2 {
		t.Fatalf("module subtree scoping produced %d tasks: %#v", len(res.Tasks), res.Tasks)
	}
}

func TestExecutePreservesBuiltinRequestOrder(t *testing.T) {
	base := bbsCaptchaGameSuccessTransport(t)
	paths := []string{}
	client := &Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		return base.RoundTrip(req)
	})}, RandSleep: false}
	_ = client.Execute(Context{
		Enabled:    true,
		CNCookie:   "ltuid=1; cookie_token=fake;",
		TaskConfig: captchaVsGameSuccessTaskConfig(),
	})
	want := []string{
		"/apihub/wapi/getUserMissionsState",
		"/apihub/app/api/signIn",
		"/post/api/getForumPostList",
		"/apihub/wapi/getUserMissionsState",
		"/binding/api/getUserGameRolesByCookie",
		"/event/luna/home",
		"/event/luna/info",
		"/event/luna/sign",
	}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("request order\n got: %v\nwant: %v", paths, want)
	}
}
