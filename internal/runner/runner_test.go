package runner

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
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

func runnerCaptchaTransport(t *testing.T) http.RoundTripper {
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

func TestManualCaptchaRunStoresAndEmailsTaskDetails(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: runnerCaptchaTransport(t)}, RandSleep: false}
	}

	secret := "ltuid=1; cookie_token=runner-secret;"
	enc, err := box.EncryptSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": true, "checkin": true, "checkin_list": []any{2}},
		"games": map[string]any{"cn": map[string]any{
			"enable":  true,
			"genshin": map[string]any{"checkin": true},
		}},
	})
	account, err := db.CreateAccount(store.Account{
		DisplayName:        "测试账号",
		Enabled:            true,
		CNCookieEnc:        enc,
		DeviceJSON:         "{}",
		TaskConfigJSON:     string(taskConfig),
		NotifyEmailEnabled: true,
		NotifyEmail:        "user@example.com",
		NotifyOnCaptcha:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)

	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != "captcha" || finished.ErrorType != "captcha" {
		t.Fatalf("run status=%q error_type=%q", finished.Status, finished.ErrorType)
	}
	var summary struct {
		TaskResults []map[string]string `json:"task_results"`
	}
	if err := json.Unmarshal([]byte(finished.SummaryJSON), &summary); err != nil {
		t.Fatal(err)
	}
	if len(summary.TaskResults) != 2 {
		t.Fatalf("summary task results missing: %s", finished.SummaryJSON)
	}

	events, err := db.ListNotificationEvents(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("notification events len=%d", len(events))
	}
	if !strings.Contains(events[0].Subject, "需要完成验证码（米游社社区签到）") {
		t.Fatalf("notification subject missing task focus: %q", events[0].Subject)
	}
	body := events[0].Body
	for _, want := range []string{
		"结果明细：",
		"米游社社区签到：需要验证码（触发验证码，社区签到未完成）",
		"原神游戏签到：成功",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("notification body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "runner-secret") || strings.Contains(body, "cookie_token=") {
		t.Fatalf("notification body leaked secret material:\n%s", body)
	}
}

func TestManualRunRedactsSummaryDetailsAndDeviceIdentifiers(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	deviceID := "device-id-abc12345"
	deviceFP := "device-fp-xyz98765"
	cookieToken := "签到失败 retcode"
	forumName := "板块-" + deviceID + "-" + deviceFP + "-" + cookieToken
	profile := mhyproto.DefaultProfile()
	forum := profile.BBSForums[2]
	forum.Name = forumName
	profile.BBSForums[2] = forum
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/apihub/wapi/getUserMissionsState":
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
		case "/apihub/app/api/signIn":
			body = `{"retcode":500,"message":"server error","data":{}}`
		case "/post/api/getForumPostList":
			body = `{"retcode":0,"message":"OK","data":{"list":[]}}`
		default:
			t.Errorf("unexpected request: %s", req.URL.String())
			body = `{"retcode":999,"message":"unexpected","data":{}}`
		}
		return fakeJSONResponse(body), nil
	})
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: transport}, RandSleep: false, Profile: &profile}
	}

	cookie := "ltuid=1; cookie_token=" + cookieToken + ";"
	enc, err := box.EncryptSecret(cookie)
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": true, "checkin": true, "checkin_list": []any{2}},
		"games":     map[string]any{"cn": map[string]any{"enable": false}},
	})
	deviceJSON, _ := json.Marshal(map[string]any{"id": deviceID, "fp": deviceFP})
	account, err := db.CreateAccount(store.Account{
		DisplayName:        "脱敏测试账号",
		Enabled:            true,
		CNCookieEnc:        enc,
		DeviceJSON:         string(deviceJSON),
		TaskConfigJSON:     string(taskConfig),
		NotifyEmailEnabled: true,
		NotifyEmail:        "user@example.com",
		NotifyOnFailure:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)

	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{deviceID, deviceFP, cookieToken, cookie} {
		if strings.Contains(finished.SummaryJSON, sensitive) || strings.Contains(finished.ErrorMessageSafe, sensitive) || strings.Contains(finished.OutputTailSafe, sensitive) {
			t.Fatalf("persisted run leaked %q\nsummary=%s\nmessage=%s", sensitive, finished.SummaryJSON, finished.ErrorMessageSafe)
		}
	}
	for _, want := range []string{`"impl":"builtin"`, `"reason_code":"retcode:500"`, sec.Redacted} {
		if !strings.Contains(finished.SummaryJSON, want) {
			t.Fatalf("summary missing %q: %s", want, finished.SummaryJSON)
		}
	}
	events, err := db.ListNotificationEvents(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("notification events len=%d", len(events))
	}
	for _, sensitive := range []string{deviceID, deviceFP, cookieToken, cookie} {
		if strings.Contains(events[0].Subject, sensitive) || strings.Contains(events[0].Body, sensitive) {
			t.Fatalf("notification leaked %q\nsubject=%s\nbody=%s", sensitive, events[0].Subject, events[0].Body)
		}
	}
	if !strings.Contains(events[0].Body, sec.Redacted) {
		t.Fatalf("notification body missing redaction marker:\n%s", events[0].Body)
	}
	persistedTasks := signin.TaskResultsFromSummaryJSON(finished.SummaryJSON)
	keys := IssueKeysFromSummaryJSON(finished.SummaryJSON, persistedTasks)
	if len(keys) != 1 || keys[0] != "sign_api" {
		t.Fatalf("persisted issue keys=%v summary=%s", keys, finished.SummaryJSON)
	}
	for _, task := range persistedTasks {
		if task.Key == "mihoyobbs" && strings.Contains(task.Reason, "签到失败 retcode") {
			t.Fatalf("test precondition failed: redacted reason still matches guidance text: %q", task.Reason)
		}
	}

}

func TestRedactionMaterialIncludesTokenPartsAndDeviceIDs(t *testing.T) {
	device := map[string]any{"id": "device-id-123", "fp": "device-fp-456"}
	values := redactionMaterial(device, "ltuid=1; cookie_token=cookie-token-123456; ltoken=ltoken-123456;", "stoken-value-123456")
	joined := strings.Join(values, "\n")
	for _, want := range []string{"cookie-token-123456", "ltoken-123456", "stoken-value-123456", "device-id-123", "device-fp-456"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("redaction material missing %q in %q", want, joined)
		}
	}
}
