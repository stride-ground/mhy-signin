package main

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

const unsignedMissions = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`

func testRunMessage(t *testing.T) pluginapi.RunMessage {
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
		TaskConfig: map[string]any{"enable": true, "checkin": true, "checkin_list": []any{float64(5)}, "read": false, "like": false, "share": false},
		Profile:    json.RawMessage(profile),
	}
}

func TestPostListUsesOnlyNeededPageSize(t *testing.T) {
	oldSleep := sleep
	sleep = func() {}
	defer func() { sleep = oldSleep }()
	host := &pluginapi.FakeHost{Responses: map[string]string{
		"/apihub/wapi/getUserMissionsState": unsignedMissions,
		"/apihub/app/api/signIn":            `{"retcode":0,"message":"OK","data":{}}`,
		"/post/api/getForumPostList":        `{"retcode":0,"message":"OK","data":{"list":[]}}`,
	}}
	out := runJob(testRunMessage(t), host)
	if out.Status != "success" {
		t.Fatalf("status=%s tasks=%#v logs=%v", out.Status, out.Tasks, out.Logs)
	}
	var postListURL string
	for _, req := range host.Requests {
		if strings.Contains(req.URL, "/post/api/getForumPostList") {
			postListURL = req.URL
		}
	}
	if postListURL == "" {
		t.Fatal("post list was not requested")
	}
	parsed, err := url.Parse(postListURL)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Query().Get("page_size"); got != "5" {
		t.Fatalf("page_size=%q url=%s", got, postListURL)
	}
}
