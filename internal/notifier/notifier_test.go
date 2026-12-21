package notifier

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"strings"
	"testing"
)

func TestBuildEventMessageIncludesUserSafeTaskDetails(t *testing.T) {
	event := Event{
		DisplayName: "测试账号",
		MaskedUID:   "****1234",
		EventType:   "captcha",
		Module:      "signin",
		Message:     "内部日志：cookie_token=internal-only",
		DetailLines: []string{
			"米游社社区签到：需要验证码（触发验证码，社区签到未完成）",
			"原神游戏签到：成功",
		},
		DetailFocus: "米游社社区签到",
	}
	subject, body := BuildEventMessage(event, false)
	if !strings.Contains(subject, "需要完成验证码（米游社社区签到）") {
		t.Fatalf("user subject missing task focus: %q", subject)
	}
	for _, want := range []string{
		"结果明细：\n- 米游社社区签到：需要验证码（触发验证码，社区签到未完成）\n- 原神游戏签到：成功",
		"建议你：",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("user body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "内部日志") || strings.Contains(body, "cookie_token") {
		t.Fatalf("user body leaked internal message:\n%s", body)
	}
}

func TestFailureGuidanceDistinguishesManualAndRetryFinal(t *testing.T) {
	base := Event{DisplayName: "测试账号", MaskedUID: "****1234", EventType: "failure", Module: "signin"}
	base.TriggerType = "manual"
	_, manualBody := BuildEventMessage(base, false)
	if !strings.Contains(manualBody, "手动执行未成功，不会进入自动重试") {
		t.Fatalf("manual failure guidance missing:\n%s", manualBody)
	}
	base.TriggerType = "retry"
	_, retryBody := BuildEventMessage(base, false)
	if !strings.Contains(retryBody, "自动重试后仍未成功") || !strings.Contains(retryBody, "不会再自动重试") {
		t.Fatalf("retry final guidance missing:\n%s", retryBody)
	}
}

func TestFailureGuidanceCombinesIssueKeysWithoutRepeatingRetryState(t *testing.T) {
	event := Event{
		DisplayName: "测试账号",
		MaskedUID:   "****1234",
		EventType:   "failure",
		TriggerType: "retry",
		Module:      "signin",
		IssueKeys:   []string{"network", "tasklist_api"},
	}
	_, body := BuildEventMessage(event, false)
	if strings.Count(body, "自动重试后仍未成功") != 1 {
		t.Fatalf("retry state should be emitted once:\n%s", body)
	}
	for _, want := range []string{"网络异常：", "米游社任务列表接口异常：", "请管理员检查服务器网络", "米游社任务列表接口是否维护或变更"} {
		if !strings.Contains(body, want) {
			t.Fatalf("combined guidance missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "过程态") || strings.Contains(body, "终态") {
		t.Fatalf("guidance exposes internal workflow jargon:\n%s", body)
	}
}

func TestBuildEmailMessageMultipartAlternativeLinkifiesURLs(t *testing.T) {
	body := "第一行 <>&\n验证码恢复链接：\nhttps://example.test/recover/12#k=abc_DEF-123。\n点击链接按页面提示完成验证。"
	msg, err := buildEmailMessage("signin@example.test", "user@example.test", "签到提醒", body)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		t.Fatalf("message is not parseable RFC5322: %v\n%s", err, msg)
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("unexpected root content type %q params=%v err=%v", mediaType, params, err)
	}
	if strings.Count(string(msg), "Content-Transfer-Encoding: quoted-printable") != 2 {
		t.Fatalf("expected quoted-printable encoding on both alternatives:\n%s", msg)
	}
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	parts := map[string]string{}
	order := []string{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		partType, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		order = append(order, partType)
		parts[partType] = string(content)
	}
	if len(order) != 2 || order[0] != "text/plain" || order[1] != "text/html" {
		t.Fatalf("unexpected multipart order: %v", order)
	}
	plainPart := parts["text/plain"]
	if !strings.Contains(plainPart, "https://example.test/recover/12#k=abc_DEF-123。") {
		t.Fatalf("plain part must retain original text link:\n%s", plainPart)
	}
	if strings.Contains(plainPart, "<a href=") {
		t.Fatalf("plain part must not contain HTML markup:\n%s", plainPart)
	}

	htmlPart := parts["text/html"]
	anchor := `<a href="https://example.test/recover/12#k=abc_DEF-123">https://example.test/recover/12#k=abc_DEF-123</a>`
	if !strings.Contains(htmlPart, anchor) {
		t.Fatalf("html part missing clickable link %q:\n%s", anchor, htmlPart)
	}
	if !strings.Contains(htmlPart, "第一行 &lt;&gt;&amp;<br>") {
		t.Fatalf("html part must escape plaintext HTML metacharacters:\n%s", htmlPart)
	}
	if strings.Contains(htmlPart, "第一行 <>&") {
		t.Fatalf("html part contains unescaped plaintext:\n%s", htmlPart)
	}
	if !strings.Contains(htmlPart, "</a>。<br>") {
		t.Fatalf("html link should exclude trailing Chinese punctuation:\n%s", htmlPart)
	}
}

func TestNotificationVector(t *testing.T) {
	data, err := os.ReadFile("../../testvectors/notification.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Event struct {
			DisplayName     string `json:"display_name"`
			MaskedUID       string `json:"masked_uid"`
			EventType       string `json:"event_type"`
			Module          string `json:"module"`
			Message         string `json:"message"`
			SuggestedAction string `json:"suggested_action"`
		} `json:"event"`
		User struct {
			Subject string `json:"subject"`
			Body    string `json:"body"`
		} `json:"user"`
		Admin struct {
			Subject string `json:"subject"`
			Body    string `json:"body"`
		} `json:"admin"`
		DetailEvent struct {
			DisplayName     string   `json:"display_name"`
			MaskedUID       string   `json:"masked_uid"`
			EventType       string   `json:"event_type"`
			Module          string   `json:"module"`
			Message         string   `json:"message"`
			SuggestedAction string   `json:"suggested_action"`
			DetailLines     []string `json:"detail_lines"`
			DetailFocus     string   `json:"detail_focus"`
		} `json:"detail_event"`
		DetailUser struct {
			Subject string `json:"subject"`
			Body    string `json:"body"`
		} `json:"detail_user"`
		DetailAdmin struct {
			Subject string `json:"subject"`
			Body    string `json:"body"`
		} `json:"detail_admin"`
	}
	if err := json.Unmarshal(data, &vector); err != nil {
		t.Fatal(err)
	}
	event := Event{
		DisplayName:     vector.Event.DisplayName,
		MaskedUID:       vector.Event.MaskedUID,
		EventType:       vector.Event.EventType,
		Module:          vector.Event.Module,
		Message:         vector.Event.Message,
		SuggestedAction: vector.Event.SuggestedAction,
	}
	subject, body := BuildEventMessage(event, false)
	if subject != vector.User.Subject || body != vector.User.Body {
		t.Fatalf("user vector mismatch\nsubject got: %q\nbody got:\n%s", subject, body)
	}
	subject, body = BuildEventMessage(event, true)
	if subject != vector.Admin.Subject || body != vector.Admin.Body {
		t.Fatalf("admin vector mismatch\nsubject got: %q\nbody got:\n%s", subject, body)
	}

	detailEvent := Event{
		DisplayName:     vector.DetailEvent.DisplayName,
		MaskedUID:       vector.DetailEvent.MaskedUID,
		EventType:       vector.DetailEvent.EventType,
		Module:          vector.DetailEvent.Module,
		Message:         vector.DetailEvent.Message,
		SuggestedAction: vector.DetailEvent.SuggestedAction,
		DetailLines:     vector.DetailEvent.DetailLines,
		DetailFocus:     vector.DetailEvent.DetailFocus,
	}
	subject, body = BuildEventMessage(detailEvent, false)
	if subject != vector.DetailUser.Subject || body != vector.DetailUser.Body {
		t.Fatalf("detail user vector mismatch\nsubject got: %q\nbody got:\n%s", subject, body)
	}
	subject, body = BuildEventMessage(detailEvent, true)
	if subject != vector.DetailAdmin.Subject || body != vector.DetailAdmin.Body {
		t.Fatalf("detail admin vector mismatch\nsubject got: %q\nbody got:\n%s", subject, body)
	}
}
