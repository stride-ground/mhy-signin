package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/config"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func testServer(t *testing.T) (*httptest.Server, *store.DB) {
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
	return httptest.NewServer(NewServer(cfg, db, box, auth.NewManager(), rm, sc)), db
}
func post(t *testing.T, base, path, cookie, csrf string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(b))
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
