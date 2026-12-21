package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestAgentDiscoveryJSONPublicAndComplete(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()

	req, err := http.NewRequest("GET", ts.URL+"/api/agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("discovery status=%d body=%s", resp.StatusCode, body)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("discovery Cache-Control=%q", cc)
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("discovery decode: %v", err)
	}
	if doc["service"] != "mhy-signin" {
		t.Fatalf("unexpected service %#v", doc["service"])
	}
	if version, _ := doc["version"].(string); version == "" {
		t.Fatal("version missing in discovery doc")
	}
	auth, _ := doc["authentication"].(map[string]any)
	if auth["type"] != "bearer_token" || auth["header"] != "Authorization: Bearer <token>" {
		t.Fatalf("unexpected authentication block %#v", auth)
	}
	rules, _ := auth["rules"].([]any)
	if len(rules) == 0 {
		t.Fatal("authentication rules missing")
	}
	conventions, _ := doc["conventions"].(map[string]any)
	if conventions["timezone"] != "Asia/Shanghai" {
		t.Fatalf("unexpected conventions timezone %#v", conventions["timezone"])
	}

	caps, _ := doc["capabilities"].([]any)
	byID := map[string]map[string]any{}
	for _, item := range caps {
		capability, _ := item.(map[string]any)
		byID[capability["id"].(string)] = capability
	}
	for _, id := range []string{"discovery.docs", "discovery.docs_markdown", "logs.query"} {
		if byID[id] == nil {
			t.Fatalf("capability %s missing in discovery doc", id)
		}
	}
	logs := byID["logs.query"]
	if logs["method"] != "GET" || logs["path"] != "/api/agent/logs" || logs["auth"] != "bearer_token" {
		t.Fatalf("unexpected logs capability %#v", logs)
	}
	params, _ := logs["query_params"].([]any)
	if len(params) < 4 {
		t.Fatalf("logs capability params incomplete %#v", params)
	}
	foundTypes := false
	foundRunID := false
	for _, item := range params {
		param, _ := item.(map[string]any)
		name := param["name"].(string)
		if strings.HasPrefix(name, "types") {
			foundTypes = true
			if param["required"].(bool) {
				t.Fatal("types param must be documented as optional")
			}
			if def, _ := param["default"].(string); !strings.Contains(def, "全部类型") {
				t.Fatalf("types default doc mismatch %#v", param)
			}
			description, _ := param["description"].(string)
			for _, logType := range []string{"audit_logs_privileged", "plugin_observations", "plugin_debug_transcripts"} {
				if !strings.Contains(description, logType) {
					t.Fatalf("types doc missing %s: %#v", logType, param)
				}
			}
		}
		if name == "run_id" {
			foundRunID = true
		}
	}
	if !foundTypes {
		t.Fatal("types param not documented")
	}
	if !foundRunID {
		t.Fatal("run_id param not documented")
	}
	errorsList, _ := logs["errors"].([]any)
	if len(errorsList) == 0 {
		t.Fatal("logs capability errors missing")
	}
	examples, _ := logs["examples"].([]any)
	if len(examples) == 0 {
		t.Fatal("logs capability examples missing")
	}
	notes, _ := logs["notes"].([]any)
	if len(notes) == 0 {
		t.Fatal("logs capability notes missing")
	}
	notesText := ""
	for _, item := range notes {
		notesText += item.(string) + "\n"
	}
	for _, want := range []string{"audit_logs_privileged", "plugin_observations", "plugin_debug_transcripts", "write_confirmed", "write_accepted", "already_signed", "unknown"} {
		if !strings.Contains(notesText, want) {
			t.Fatalf("logs notes missing %q: %s", want, notesText)
		}
	}

	if matched, _ := regexp.MatchString(`mhyla_[A-Za-z0-9_-]{10,}`, string(body)); matched {
		t.Fatal("discovery doc must use <token> placeholder, not a real-looking token")
	}
	status, _ := post(t, ts.URL, "/api/agent", "", "", map[string]any{})
	if status != 405 {
		t.Fatalf("POST /api/agent got %d", status)
	}

	resp2, err := http.Get(ts.URL + "/api/agent/nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != 404 {
		t.Fatalf("unknown agent path got %d", resp2.StatusCode)
	}
}

func TestAgentDiscoveryMarkdownConsistent(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/agent/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("markdown status=%d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Fatalf("markdown Content-Type=%q", ct)
	}
	text := string(body)
	for _, capability := range srv.agentCaps {
		if !strings.Contains(text, capability.Path) {
			t.Fatalf("markdown missing capability path %s", capability.Path)
		}
		if !strings.Contains(text, capability.ID) {
			t.Fatalf("markdown missing capability id %s", capability.ID)
		}
	}
	for _, want := range []string{"Authorization: Bearer <token>", "认证方式", "通用约定", "只读日志查询", "curl"} {
		if !strings.Contains(text, want) {
			t.Fatalf("markdown missing %q", want)
		}
	}
}

func TestAgentCapabilityRegistrationQuality(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()
	if len(srv.agentCaps) == 0 {
		t.Fatal("no agent capabilities registered")
	}
	seen := map[string]bool{}
	tokenLike := regexp.MustCompile(`mhyla_[A-Za-z0-9_-]{10,}`)
	for _, capability := range srv.agentCaps {
		if capability.ID == "" || capability.Name == "" || capability.Summary == "" {
			t.Fatalf("capability %#v missing id/name/summary", capability.ID)
		}
		if seen[capability.Path] {
			t.Fatalf("duplicate capability path %s", capability.Path)
		}
		seen[capability.Path] = true
		if !strings.HasPrefix(capability.Path, "/api/agent") {
			t.Fatalf("capability %s path %s outside /api/agent namespace", capability.ID, capability.Path)
		}
		if capability.Method == "" || capability.handler == nil {
			t.Fatalf("capability %s missing method or handler", capability.ID)
		}
		if capability.Auth != "none" && capability.Auth != "bearer_token" {
			t.Fatalf("capability %s unknown auth %q", capability.ID, capability.Auth)
		}
		if capability.Success.Shape == "" {
			t.Fatalf("capability %s missing success shape doc", capability.ID)
		}
		for _, example := range capability.Examples {
			if tokenLike.MatchString(example.Command) {
				t.Fatalf("capability %s example leaks a real-looking token", capability.ID)
			}
		}
	}

	for _, capability := range srv.agentCaps {
		resp, err := http.Get(ts.URL + capability.Path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == 404 {
			t.Fatalf("capability %s path %s not routed (404)", capability.ID, capability.Path)
		}
	}
}
