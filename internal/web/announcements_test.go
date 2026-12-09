package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func methodWithHeaders(t *testing.T, method, base, path, cookie, csrf string, body any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(method, base+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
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

func discoveryJSON(t *testing.T, base string) (int, map[string]any, []byte) {
	t.Helper()
	resp, err := http.Get(base + "/api/agent")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return resp.StatusCode, out, body
}

func TestAgentAnnouncementLifecycleAndDiscovery(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	_, doc, _ := discoveryJSON(t, ts.URL)
	if items, _ := doc["announcements"].([]any); len(items) != 0 {
		t.Fatalf("announcements should start empty %#v", items)
	}

	status, created := methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, map[string]any{
		"title": "米哈游接口临时维护",
		"body":  "12 月 10 日凌晨米哈游签到接口维护，失败可忽略，次日自动重试。",
	})
	if status != 201 {
		t.Fatalf("create announcement got %d %#v", status, created)
	}
	id := int64(created["id"].(float64))
	if created["created_by"] != "admin" {
		t.Fatalf("admin list shape missing created_by %#v", created)
	}

	_, doc, raw := discoveryJSON(t, ts.URL)
	items, _ := doc["announcements"].([]any)
	if len(items) != 1 {
		t.Fatalf("discovery announcements len %#v", items)
	}
	first, _ := items[0].(map[string]any)
	if first["title"] != "米哈游接口临时维护" || first["body"] == "" {
		t.Fatalf("discovery announcement content wrong %#v", first)
	}
	if first["created_by"] != nil {
		t.Fatalf("public announcement must not expose publisher username %#v", first)
	}
	if bytes.Contains(raw, []byte("admin")) && strings.Contains(string(raw), `"created_by"`) {
		t.Fatal("public discovery doc leaks created_by field")
	}

	resp, err := http.Get(ts.URL + "/api/agent/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	mdBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(mdBody), "## 公告") || !strings.Contains(string(mdBody), "米哈游接口临时维护") {
		t.Fatal("markdown missing announcements section")
	}

	status, updated := methodWithHeaders(t, "PATCH", ts.URL, "/api/admin/agent-announcements/"+jsonNumber(id), cookie, csrf, map[string]any{
		"title": "米哈游接口维护已结束",
		"body":  "维护结束，签到恢复正常。",
	})
	if status != 200 || updated["title"] != "米哈游接口维护已结束" {
		t.Fatalf("patch announcement got %d %#v", status, updated)
	}
	_, doc, _ = discoveryJSON(t, ts.URL)
	items, _ = doc["announcements"].([]any)
	first, _ = items[0].(map[string]any)
	if first["title"] != "米哈游接口维护已结束" {
		t.Fatalf("discovery did not reflect update %#v", first)
	}

	status, out := methodWithHeaders(t, "DELETE", ts.URL, "/api/admin/agent-announcements/"+jsonNumber(id), cookie, csrf, map[string]any{})
	if status != 200 || out["ok"] != true {
		t.Fatalf("delete announcement got %d %#v", status, out)
	}
	_, doc, _ = discoveryJSON(t, ts.URL)
	if items, _ := doc["announcements"].([]any); len(items) != 0 {
		t.Fatalf("announcements should be empty after delete %#v", items)
	}
	resp, err = http.Get(ts.URL + "/api/agent/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	mdBody, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(mdBody), "## 公告") {
		t.Fatal("markdown should omit announcements section when empty")
	}
}

func TestAgentAnnouncementAuthCSRFAndValidation(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)
	valid := map[string]any{"title": "标题", "body": "正文"}

	status, out := methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", "", "", valid)
	if status != 401 {
		t.Fatalf("unauthenticated create got %d %#v", status, out)
	}
	status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, "", valid)
	if status != 403 {
		t.Fatalf("missing csrf got %d %#v", status, out)
	}

	bad := map[string]any{"title": "", "body": "正文"}
	if status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, bad); status != 422 {
		t.Fatalf("empty title got %d %#v", status, out)
	}
	bad = map[string]any{"title": "标题", "body": ""}
	if status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, bad); status != 422 {
		t.Fatalf("empty body got %d %#v", status, out)
	}
	bad = map[string]any{"title": strings.Repeat("长", 81), "body": "正文"}
	if status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, bad); status != 422 {
		t.Fatalf("overlong title got %d %#v", status, out)
	}

	secretBodies := []string{
		"排障用 token：mhyla_abcdefgh12345678abcd",
		"数据库里是 enc:v1:gAAAAA 开头的密文",
		"请设置 cookie_token_v2=abcdef123456 再试",
		"stoken=v2secretvalue 需要更新",
	}
	for _, body := range secretBodies {
		status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, map[string]any{"title": "秘密测试", "body": body})
		if status != 422 {
			t.Fatalf("secret-shaped body %q got %d %#v", body, status, out)
		}
		if !strings.Contains(out["detail"].(string), "公开") {
			t.Fatalf("secret rejection message should explain publicity %#v", out)
		}
	}

	for i := 0; i < 20; i++ {
		status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, valid)
		if status != 201 {
			t.Fatalf("create %d got %d %#v", i, status, out)
		}
	}
	status, out = methodWithHeaders(t, "POST", ts.URL, "/api/admin/agent-announcements", cookie, csrf, valid)
	if status != 422 {
		t.Fatalf("over-limit create got %d %#v", status, out)
	}

	status, out = methodWithHeaders(t, "DELETE", ts.URL, "/api/admin/agent-announcements/99999", cookie, csrf, map[string]any{})
	if status != 404 {
		t.Fatalf("delete missing got %d %#v", status, out)
	}
}
