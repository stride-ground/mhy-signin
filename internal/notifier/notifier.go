package notifier

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"html"
	"mime/multipart"
	"mime/quotedprintable"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/guidance"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type Event struct {
	AccountID       int64
	TriggerType     string
	DisplayName     string
	MaskedUID       string
	EventType       string
	Module          string
	Message         string
	SuggestedAction string
	DetailLines     []string
	DetailFocus     string
	IssueKeys       []string
}

var userCopy = map[string][2]string{
	"failure":            {"自动签到失败：需要手动处理", "请打开签到平台查看失败原因和详细处理指引。"},
	"captcha":            {"自动签到未完成：需要完成验证码", "请打开签到平台查看验证码处理指引。"},
	"credential_expired": {"自动签到失败：登录状态已失效", "请打开签到平台查看登录状态处理指引。"},
	"success":            {"自动签到成功", "本次自动签到已完成，无需额外操作。"},
}

func detailBlock(lines []string) string {
	clean := []string{}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			clean = append(clean, line)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	return "- " + strings.Join(clean, "\n- ")
}

func stateForTrigger(triggerType string) string {
	switch triggerType {
	case "manual":
		return "manual"
	case "retry":
		return "retry_final"
	case "schedule":
		return "schedule_terminal"
	default:
		return "terminal"
	}
}

func eventIssueKeys(e Event) []string {
	if len(e.IssueKeys) > 0 {
		return e.IssueKeys
	}
	switch e.EventType {
	case "captcha":
		joined := strings.Join(e.DetailLines, "\n") + "\n" + e.DetailFocus
		if strings.Contains(joined, "米游社社区签到") {
			return []string{"captcha_community"}
		}
		return []string{"captcha_generic"}
	case "credential_expired":
		return []string{"credential_expired"}
	case "failure":
		return []string{"generic_failure"}
	default:
		return nil
	}
}

func actionForEvent(e Event, fallback string) string {
	keys := eventIssueKeys(e)
	if len(keys) == 0 {
		return fallback
	}
	state := stateForTrigger(e.TriggerType)
	items := []guidance.Rendered{}
	seenKeys := map[string]bool{}
	for _, key := range keys {
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		rendered := guidance.Render(key, state, nil)
		if rendered.Text != "" {
			items = append(items, rendered)
		}
	}
	if len(items) == 0 {
		return fallback
	}
	texts := []string{}
	seenTexts := map[string]bool{}
	emittedStates := map[string]bool{}
	for _, item := range items {
		text := item.Text
		if item.StateText != "" && emittedStates[item.StateText] {
			text = item.ActionText
		} else if item.StateText != "" {
			emittedStates[item.StateText] = true
		}
		if len(items) > 1 && item.Title != "" {
			text = item.Title + "：" + text
		}
		if text != "" && !seenTexts[text] {
			seenTexts[text] = true
			texts = append(texts, text)
		}
	}
	if len(texts) == 0 {
		return fallback
	}
	return strings.Join(texts, "\n")
}

func BuildEventMessage(e Event, forAdmin bool) (string, string) {
	copy, ok := userCopy[e.EventType]
	if !ok {
		copy = [2]string{"签到状态需要关注", e.SuggestedAction}
	}
	title, userAction := copy[0], actionForEvent(e, copy[1])
	nl := "\n"
	details := detailBlock(e.DetailLines)
	focus := strings.TrimSpace(e.DetailFocus)
	if !forAdmin {
		subjectTitle := title
		if focus != "" {
			subjectTitle += "（" + focus + "）"
		}
		subject := fmt.Sprintf("签到提醒：%s %s", e.DisplayName, subjectTitle)
		if details == "" {
			body := fmt.Sprintf("%s 的自动签到结果如下。"+nl+nl+"账号：%s（%s）"+nl+"结果：%s"+nl+nl+"建议你：%s"+nl+nl+"如果你已经手动处理，可以忽略本邮件。"+nl+"本邮件不包含 Cookie、SToken、Token、完整请求头或内部错误细节。", e.DisplayName, e.DisplayName, or(e.MaskedUID, "未绑定 UID"), title, userAction)
			return subject, body
		}
		body := fmt.Sprintf("%s 的自动签到结果如下。"+nl+nl+"账号：%s（%s）"+nl+"结果：%s"+nl+"结果明细："+nl+"%s"+nl+nl+"建议你：%s"+nl+nl+"如果你已经手动处理，可以忽略本邮件。"+nl+"本邮件不包含 Cookie、SToken、Token、完整请求头或内部错误细节。", e.DisplayName, e.DisplayName, or(e.MaskedUID, "未绑定 UID"), title, details, userAction)
		return subject, body
	}
	adminAction := e.SuggestedAction
	if e.EventType == "captcha" || strings.TrimSpace(adminAction) == "" {
		adminAction = userAction
	}
	adminEventType := e.EventType
	if focus != "" {
		adminEventType += "（" + focus + "）"
	}
	subject := fmt.Sprintf("管理员同步提醒：%s %s", e.DisplayName, adminEventType)
	if details == "" {
		body := fmt.Sprintf("%s 的自动签到状态需要关注。"+nl+nl+"账号：%s（%s）"+nl+"用户可见结果：%s"+nl+"事件类型：%s"+nl+"模块：%s"+nl+"内部说明（已脱敏）：%s"+nl+nl+"建议操作：%s"+nl+nl+"本邮件不包含 Cookie、SToken、Token 或完整请求头。", e.DisplayName, e.DisplayName, or(e.MaskedUID, "未绑定 UID"), title, e.EventType, e.Module, e.Message, adminAction)
		return subject, body
	}
	body := fmt.Sprintf("%s 的自动签到状态需要关注。"+nl+nl+"账号：%s（%s）"+nl+"用户可见结果：%s"+nl+"用户可见明细："+nl+"%s"+nl+"事件类型：%s"+nl+"模块：%s"+nl+"内部说明（已脱敏）：%s"+nl+nl+"建议操作：%s"+nl+nl+"本邮件不包含 Cookie、SToken、Token 或完整请求头。", e.DisplayName, e.DisplayName, or(e.MaskedUID, "未绑定 UID"), title, details, e.EventType, e.Module, e.Message, adminAction)
	return subject, body
}

func or(v, f string) string {
	if v != "" {
		return v
	}
	return f
}

var emailURLPattern = regexp.MustCompile(`https?://[^\s<>"']+`)

func escapeEmailHTMLText(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>\n")
}

func splitEmailURLTrailing(raw string) (string, string) {
	trimmed := strings.TrimRight(raw, ".,;:!?)}]，。；：！？）】")
	return trimmed, raw[len(trimmed):]
}

func plainTextToHTML(body string) string {
	var out strings.Builder
	out.WriteString(`<!doctype html><html><body><div style="font-family:Arial,'Microsoft YaHei',sans-serif;font-size:14px;line-height:1.65;color:#111827">`)
	last := 0
	for _, loc := range emailURLPattern.FindAllStringIndex(body, -1) {
		out.WriteString(escapeEmailHTMLText(body[last:loc[0]]))
		link, trailing := splitEmailURLTrailing(body[loc[0]:loc[1]])
		escapedLink := html.EscapeString(link)
		out.WriteString(`<a href="` + escapedLink + `">` + escapedLink + `</a>`)
		out.WriteString(escapeEmailHTMLText(trailing))
		last = loc[1]
	}
	out.WriteString(escapeEmailHTMLText(body[last:]))
	out.WriteString(`</div></body></html>`)
	return out.String()
}

func writeEmailPart(writer *multipart.Writer, contentType, content string) error {
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {contentType},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	var encoded bytes.Buffer
	qw := quotedprintable.NewWriter(&encoded)
	if _, err := qw.Write([]byte(content)); err != nil {
		return err
	}
	if err := qw.Close(); err != nil {
		return err
	}
	_, err = part.Write(encoded.Bytes())
	return err
}

func buildEmailMessage(sender, recipient, subject, body string) ([]byte, error) {
	var payload bytes.Buffer
	writer := multipart.NewWriter(&payload)
	boundary := writer.Boundary()
	if err := writeEmailPart(writer, "text/plain; charset=utf-8", body); err != nil {
		return nil, err
	}
	if err := writeEmailPart(writer, "text/html; charset=utf-8", plainTextToHTML(body)); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", sender, recipient, subject, boundary)
	msg.Write(payload.Bytes())
	return msg.Bytes(), nil
}

func SendEmail(settings store.NotificationSettings, password, recipient, subject, body string) error {
	if settings.SMTPHost == "" || settings.SMTPFrom == "" || recipient == "" {
		return fmt.Errorf("smtp 配置不完整")
	}
	addr := fmt.Sprintf("%s:%d", settings.SMTPHost, settings.SMTPPort)
	auth := smtp.PlainAuth("", settings.SMTPUsername, password, settings.SMTPHost)
	msg, err := buildEmailMessage(settings.SMTPFrom, recipient, subject, body)
	if err != nil {
		return err
	}
	if settings.SMTPUseTLS {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: settings.SMTPHost, MinVersion: tls.VersionTLS12})
		if err != nil {
			return err
		}
		client, err := smtp.NewClient(conn, settings.SMTPHost)
		if err != nil {
			return err
		}
		defer client.Close()
		if settings.SMTPUsername != "" {
			if err = client.Auth(auth); err != nil {
				return err
			}
		}
		if err = client.Mail(settings.SMTPFrom); err != nil {
			return err
		}
		if err = client.Rcpt(recipient); err != nil {
			return err
		}
		w, err := client.Data()
		if err != nil {
			return err
		}
		if _, err = w.Write(msg); err != nil {
			return err
		}
		if err = w.Close(); err != nil {
			return err
		}
		return client.Quit()
	}
	return smtp.SendMail(addr, auth, settings.SMTPFrom, []string{recipient}, msg)
}

func EventTypeFor(status, errorType string) string {
	if status == "success" {
		return "success"
	}
	if status == "captcha" || errorType == "captcha" {
		return "captcha"
	}
	if errorType == "credential_expired" || errorType == "reauth_required" {
		return "credential_expired"
	}
	return "failure"
}

func NotificationNotBefore(tzName string) string {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 8, 45, 0, 0, loc)
	return start.UTC().Format("2006-01-02T15:04:05.999999+00:00")
}

func SanitizeEmailHeader(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, s)
}
