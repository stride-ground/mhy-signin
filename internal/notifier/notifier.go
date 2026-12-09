package notifier

import (
	"crypto/tls"
	"fmt"
	"net/smtp"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/store"
)

type Event struct {
	AccountID       int64
	DisplayName     string
	MaskedUID       string
	EventType       string
	Module          string
	Message         string
	SuggestedAction string
	DetailLines     []string
	DetailFocus     string
}

var userCopy = map[string][2]string{
	"failure":            {"自动签到失败：需要手动处理", "请打开签到平台查看失败原因，或登录米游社 App 手动完成签到。"},
	"captcha":            {"自动签到未完成：需要完成验证码", "签到过程中需要验证码确认。请登录签到平台或米游社 App 完成验证后重试。"},
	"credential_expired": {"自动签到失败：登录状态已失效", "该账号的登录状态已失效，自动签到无法继续。请重新扫码授权，或确认后再更新凭据。"},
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

const communityCaptchaAction = "请打开官方米游社 App，手动完成一次社区打卡/签到；如果出现滑块、点选等弹窗，请按提示完成人机验证。完成后不要连续重试，等待下一次自动签到观察。重新扫码通常不能解除这种风控状态。"
const genericCaptchaAction = "请打开官方米游社 App 或对应游戏社区页面，手动完成一次签到并按提示完成人机验证。完成后不要连续重试，等待下一次自动签到观察。"

func actionForEvent(e Event, fallback string) string {
	if e.EventType == "captcha" {
		joined := strings.Join(e.DetailLines, "\n") + "\n" + e.DetailFocus
		if strings.Contains(joined, "米游社社区签到") {
			return communityCaptchaAction
		}
		return genericCaptchaAction
	}
	return fallback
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

func SendEmail(settings store.NotificationSettings, password, recipient, subject, body string) error {
	if settings.SMTPHost == "" || settings.SMTPFrom == "" || recipient == "" {
		return fmt.Errorf("smtp 配置不完整")
	}
	addr := fmt.Sprintf("%s:%d", settings.SMTPHost, settings.SMTPPort)
	auth := smtp.PlainAuth("", settings.SMTPUsername, password, settings.SMTPHost)
	msg := []byte("From: " + settings.SMTPFrom + "\r\nTo: " + recipient + "\r\nSubject: " + subject + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body)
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
	if errorType == "credential_expired" {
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
