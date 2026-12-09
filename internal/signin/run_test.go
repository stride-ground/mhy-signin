package signin

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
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
	res := client.runGame(Context{Enabled: true, CNCookie: "ltuid=1; cookie_token=fake;"}, cnGames[3])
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
