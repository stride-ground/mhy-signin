package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/config"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func newTestParts(t *testing.T) (*Server, *store.DB) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	if err := BootstrapAdmin(db, "admin", "pass123"); err != nil {
		t.Fatal(err)
	}
	rm := runner.NewManager(db, box, "Asia/Shanghai", "")
	sc := sched.New(db, rm, "Asia/Shanghai")
	cfg := config.Config{StaticDir: "../../static", ScheduleTimezone: "Asia/Shanghai"}
	return NewServer(cfg, db, box, auth.NewManager(), rm, sc), db
}

func testServer(t *testing.T) (*httptest.Server, *store.DB) {
	t.Helper()
	srv, db := newTestParts(t)
	return httptest.NewServer(srv), db
}
func post(t *testing.T, base, path, cookie, csrf string, body any) (int, map[string]any) {
	return requestJSON(t, http.MethodPost, base, path, cookie, csrf, body)
}

func patch(t *testing.T, base, path, cookie, csrf string, body any) (int, map[string]any) {
	return requestJSON(t, http.MethodPatch, base, path, cookie, csrf, body)
}

func requestJSON(t *testing.T, method, base, path, cookie, csrf string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
func TestAuthCSRFAndAccountLifecycle(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	status, out := post(t, ts.URL, "/api/auth/login", "", "", map[string]any{"username": "admin", "password": "pass123"})
	if status != 200 || out["csrf_token"] == "" {
		t.Fatalf("login %d %#v", status, out)
	}
	var cookie string
	resp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader([]byte(`{"username":"admin","password":"pass123"}`)))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "session" {
			cookie = c.String()
		}
	}
	var loginBody map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&loginBody)
	resp.Body.Close()
	csrf, _ := loginBody["csrf_token"].(string)
	status, out = post(t, ts.URL, "/api/accounts/manual", cookie, "", map[string]any{"display_name": "no-csrf"})
	if status != 403 {
		t.Fatalf("missing csrf got %d", status)
	}
	status, out = post(t, ts.URL, "/api/accounts/manual", cookie, csrf, map[string]any{"display_name": "测试账号", "credentials": map[string]any{"cn_cookie": "ltuid=1; cookie_token=x;", "stoken": "s", "uid": "123456", "stuid": "123456", "mid": "m"}})
	if status != 201 {
		t.Fatalf("create got %d %#v", status, out)
	}
	if out["has_cn_cookie"] != true || out["has_stoken"] != true {
		t.Fatalf("secret flags %#v", out)
	}
	if text, _ := json.Marshal(out); bytes.Contains(text, []byte("cookie_token=x")) {
		t.Fatal("secret echoed")
	}
	id := int64(out["id"].(float64))
	status, out = post(t, ts.URL, "/api/accounts/"+jsonNumber(id)+"/validate-credentials", cookie, csrf, map[string]any{})
	if status != 200 || out["ok"] != true {
		t.Fatalf("validate got %d %#v", status, out)
	}
}

func loginCookieCSRF(t *testing.T, base string) (string, string) {
	t.Helper()
	resp, err := http.Post(base+"/api/auth/login", "application/json", bytes.NewReader([]byte(`{"username":"admin","password":"pass123"}`)))
	if err != nil {
		t.Fatal(err)
	}
	var cookie string
	for _, c := range resp.Cookies() {
		if c.Name == "session" {
			cookie = c.String()
		}
	}
	var loginBody map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&loginBody)
	resp.Body.Close()
	csrf, _ := loginBody["csrf_token"].(string)
	if cookie == "" || csrf == "" {
		t.Fatalf("login cookie/csrf missing: %#v", loginBody)
	}
	return cookie, csrf
}

func TestQRCreateBindValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, out := post(t, ts.URL, "/api/auth/mihoyo/qr", cookie, csrf, map[string]any{"flow": "app_bbs", "account_id": 424242})
	if status != 404 {
		t.Fatalf("bind to missing account got %d %#v", status, out)
	}

	status, out = post(t, ts.URL, "/api/auth/mihoyo/qr", cookie, csrf, map[string]any{"flow": "app_bbs"})
	if status != 422 {
		t.Fatalf("missing display name and account id got %d %#v", status, out)
	}
}

func TestLoginSessionBindAccountIDRoundtrip(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a, err := db.CreateAccount(store.Account{DisplayName: "占位账号", CreatedBy: "admin", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ls, err := db.CreateLoginSession(store.LoginSession{Flow: "app_bbs", Ticket: "t", Status: "created", BindAccountID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if ls.BindAccountID != a.ID {
		t.Fatalf("create roundtrip bind_account_id=%d", ls.BindAccountID)
	}
	ls.ResultAccountID = a.ID
	if err := db.UpdateLoginSession(ls); err != nil {
		t.Fatal(err)
	}
	back, err := db.GetLoginSession(ls.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.BindAccountID != a.ID || back.ResultAccountID != a.ID {
		t.Fatalf("update roundtrip bind=%d result=%d", back.BindAccountID, back.ResultAccountID)
	}
}

func TestBindQRAccount(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()

	a := store.Account{DisplayName: "重授权账号", CreatedBy: "admin", Enabled: true, DeviceJSON: "{}", TaskConfigJSON: "{}", UID: "111", STUID: "111", MID: "oldmid"}
	oldCreds := credentialsIn{CNCookie: strptr("ltuid=111; cookie_token=old;"), SToken: strptr("oldstoken")}
	if err := applyCredentials(srv.box, &a, &oldCreds); err != nil {
		t.Fatal(err)
	}
	created, err := db.CreateAccount(a)
	if err != nil {
		t.Fatal(err)
	}
	oldCookieEnc := created.CNCookieEnc

	rawCookies := map[string]string{"ltuid_v2": "222", "ltoken_v2": "newltoken", "cookie_token_v2": "newct", "account_mid_v2": "newmid", "stoken_v2": "newstoken"}
	userInfo := map[string]any{"aid": "222", "mid": "newmid"}
	cookies, completeErrs := qrlogin.CompleteCookies(srv.qr, rawCookies, userInfo, "test-device")
	if len(completeErrs) > 0 {
		t.Fatalf("CompleteCookies errors: %v", completeErrs)
	}
	ls := store.LoginSession{BindAccountID: created.ID}
	accountID, bindErr := srv.bindQRAccount(ls, cookies, userInfo)
	if bindErr != "" || accountID != created.ID {
		t.Fatalf("bindQRAccount id=%d err=%q", accountID, bindErr)
	}

	back, err := db.GetAccount(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.UID != "222" || back.STUID != "222" || back.MID != "newmid" {
		t.Fatalf("ids not updated: uid=%q stuid=%q mid=%q", back.UID, back.STUID, back.MID)
	}
	if back.CNCookieEnc == "" || back.CNCookieEnc == oldCookieEnc {
		t.Fatal("cn cookie not rotated")
	}
	plain := decryptBox(srv.box, back.CNCookieEnc)
	if !strings.Contains(plain, "cookie_token") || !strings.Contains(plain, "newct") || !strings.Contains(plain, "ltoken") {
		t.Fatalf("decrypted cookie missing new secrets: %q", plain)
	}
	if strings.Contains(plain, "newstoken") {
		t.Fatalf("stoken leaked into account cookie: %q", plain)
	}
	if strings.Contains(back.CNCookieEnc, "newct") {
		t.Fatal("plaintext secret stored in db")
	}
	if decryptBox(srv.box, back.STokenEnc) != "newstoken" {
		t.Fatal("stoken not updated")
	}
	if back.DisplayName != "重授权账号" || !back.Enabled {
		t.Fatalf("unrelated fields changed: %#v", back)
	}
	list, err := db.ListAccounts(false)
	if err != nil || len(list) != 1 {
		t.Fatalf("account count changed: %d", len(list))
	}

	missingID, missingErr := srv.bindQRAccount(store.LoginSession{BindAccountID: 99999}, cookies, userInfo)
	if missingID != 0 || missingErr == "" {
		t.Fatalf("bind to missing account id=%d err=%q", missingID, missingErr)
	}
}

func strptr(v string) *string { return &v }

func TestDefaultTaskConfigAndLatestRunDetails(t *testing.T) {
	cfg := DefaultTaskConfig()
	bbs, _ := cfg["mihoyobbs"].(map[string]any)
	list, _ := bbs["checkin_list"].([]any)
	if len(list) != 1 || list[0] != 5.0 {
		t.Fatalf("default bbs checkin_list=%#v", list)
	}

	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	status, out := post(t, ts.URL, "/api/accounts/manual", cookie, csrf, map[string]any{"display_name": "明细账号"})
	if status != 201 {
		t.Fatalf("create got %d %#v", status, out)
	}
	id := int64(out["id"].(float64))
	run, err := db.CreateRun(id, "manual")
	if err != nil {
		t.Fatal(err)
	}
	summary := `{"task_results":[{"key":"mihoyobbs","name":"米游社社区签到","status":"captcha","reason":"触发验证码，社区签到未完成"},{"key":"games.cn.genshin","name":"原神游戏签到","status":"success"}]}`
	if err := db.FinishRun(run.ID, "captcha", summary, "captcha", "社区签到触发验证码", "", 100); err != nil {
		t.Fatal(err)
	}
	firstID, _, err := db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-09", Wave: "first", AccountID: id, SlotIndex: 1, SlotValid: true, ScheduledAt: "2026-12-08T20:30:00.000000+00:00", Status: "retry_scheduled", RunID: run.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = db.InsertScheduleJob(store.ScheduleJob{JobDate: "2026-12-09", Wave: "retry", AccountID: id, SlotIndex: 2, SlotValid: true, ScheduledAt: "2026-12-08T22:30:00.000000+00:00", Status: "pending", ParentJobID: firstID})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/api/accounts", nil)
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var accounts []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&accounts); err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 {
		t.Fatalf("accounts len=%d", len(accounts))
	}
	latest, _ := accounts[0]["latest_run"].(map[string]any)
	tasks, _ := latest["task_results"].([]any)
	if len(tasks) != 2 {
		t.Fatalf("latest_run task_results=%#v", latest)
	}
	first, _ := tasks[0].(map[string]any)
	if first["key"] != "mihoyobbs" || first["status"] != "captcha" || first["issue_key"] != "captcha_community" {
		t.Fatalf("first task=%#v", first)
	}
	second, _ := tasks[1].(map[string]any)
	if second["issue_key"] != nil {
		t.Fatalf("success task should not have issue_key: %#v", second)
	}
	if latest["schedule_wave"] != "first" || latest["schedule_status"] != "retry_scheduled" || latest["retry_status"] != "pending" || latest["retry_scheduled_at"] == "" {
		t.Fatalf("retry metadata missing: %#v", latest)
	}
	guidanceItems, _ := latest["guidance"].([]any)
	if len(guidanceItems) != 1 {
		t.Fatalf("latest_run guidance=%#v", latest["guidance"])
	}
	guidanceItem, _ := guidanceItems[0].(map[string]any)
	if guidanceItem["key"] != "captcha_community" || guidanceItem["title"] == "" || guidanceItem["text"] == "" {
		t.Fatalf("guidance item=%#v", guidanceItem)
	}
}

func TestWebUserArchiveReleasesUsernameAndInvalidatesSession(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	adminCookie, adminCSRF := loginCookieCSRF(t, ts.URL)
	status, created := methodWithHeaders(t, "POST", ts.URL, "/api/admin/users", adminCookie, adminCSRF, map[string]any{"username": "archiveme", "password": "pass12345", "role": "user"})
	if status != 201 {
		t.Fatalf("create user status=%d out=%#v", status, created)
	}
	userID := int64(created["id"].(float64))
	userLogin, err := http.Post(ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"archiveme","password":"pass12345"}`))
	if err != nil {
		t.Fatal(err)
	}
	var userCookie string
	for _, c := range userLogin.Cookies() {
		if c.Name == "session" {
			userCookie = c.String()
		}
	}
	userLogin.Body.Close()
	if userCookie == "" {
		t.Fatal("ordinary user login missing session")
	}
	status, archived := methodWithHeaders(t, "PATCH", ts.URL, "/api/admin/users/"+fmtInt(userID), adminCookie, adminCSRF, map[string]any{"archived": true})
	if status != 200 || archived["archived"] != true {
		t.Fatalf("archive status=%d out=%#v", status, archived)
	}
	archivedName, _ := archived["username"].(string)
	if archivedName == "archiveme" || !strings.Contains(archivedName, "#archived-") {
		t.Fatalf("archived username did not release original name: %#v", archived)
	}
	status, replacement := methodWithHeaders(t, "POST", ts.URL, "/api/admin/users", adminCookie, adminCSRF, map[string]any{"username": "archiveme", "password": "newpass123", "role": "user"})
	if status != 201 {
		t.Fatalf("released username was not reusable: status=%d out=%#v", status, replacement)
	}
	status, selfArchive := methodWithHeaders(t, "PATCH", ts.URL, "/api/admin/users/1", adminCookie, adminCSRF, map[string]any{"archived": true})
	if status != 409 {
		t.Fatalf("self archive status=%d out=%#v", status, selfArchive)
	}
	status, restore := methodWithHeaders(t, "PATCH", ts.URL, "/api/admin/users/"+fmtInt(userID), adminCookie, adminCSRF, map[string]any{"archived": false})
	if status != 409 {
		t.Fatalf("web restore status=%d out=%#v", status, restore)
	}
	status, _ = methodWithHeaders(t, "GET", ts.URL, "/api/accounts", userCookie, "", nil)
	if status != 401 {
		t.Fatalf("archived user session status=%d, want 401", status)
	}
	stored, err := db.GetUser(userID)
	if err != nil || stored.ArchivedAt == "" || stored.Username != archivedName {
		t.Fatalf("archived user not retained as audit row: %#v err=%v", stored, err)
	}
}
