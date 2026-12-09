package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/internal/guidance"
	"github.com/stride-ground/mhy-signin/internal/notifier"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type Manager struct {
	db           *store.DB
	box          *sec.SecretBox
	timezone     string
	smtpPassword string
	newClient    func() *signin.Client
	queue        chan int64
	once         sync.Once
	wg           sync.WaitGroup
}

func NewManager(db *store.DB, box *sec.SecretBox, timezone, smtpPassword string) *Manager {
	m := &Manager{db: db, box: box, timezone: timezone, smtpPassword: smtpPassword, queue: make(chan int64, 100)}
	m.newClient = signin.NewClient
	m.once.Do(func() { m.wg.Add(1); go m.worker() })
	return m
}

func (m *Manager) Close() { close(m.queue); m.wg.Wait() }
func (m *Manager) worker() {
	defer m.wg.Done()
	for id := range m.queue {
		m.execute(id)
	}
}

func (m *Manager) Start(accountID int64, trigger string) (int64, error) {
	if _, err := m.db.GetAccount(accountID); err != nil {
		return 0, err
	}
	run, err := m.db.CreateRun(accountID, trigger)
	if err != nil {
		return 0, err
	}
	select {
	case m.queue <- run.ID:
	default:
		return 0, fmt.Errorf("runner queue full")
	}
	return run.ID, nil
}

func decrypt(box *sec.SecretBox, v string) string {
	if v == "" {
		return ""
	}
	out, err := box.DecryptSecret(v)
	if err != nil {
		return ""
	}
	return out
}

func (m *Manager) execute(runID int64) {
	started := time.Now()
	run, err := m.db.GetRun(runID)
	if err != nil {
		return
	}
	account, err := m.db.GetAccount(run.AccountID)
	if err != nil {
		_ = m.db.FinishRun(runID, "failed", "{}", "failure", "账号不存在", "", 0)
		return
	}
	secrets := []string{}
	cookie := decrypt(m.box, account.CNCookieEnc)
	stoken := decrypt(m.box, account.STokenEnc)
	osCookie := decrypt(m.box, account.OSCookieEnc)
	secrets = append(secrets, cookie, stoken, osCookie)
	device := map[string]any{}
	_ = json.Unmarshal([]byte(account.DeviceJSON), &device)
	task := map[string]any{}
	_ = json.Unmarshal([]byte(account.TaskConfigJSON), &task)
	client := m.newClient()
	result := client.Execute(signin.Context{AccountID: account.ID, DisplayName: account.DisplayName, Enabled: account.Enabled, CNCookie: cookie, SToken: stoken, OSCookie: osCookie, UID: account.UID, STUID: account.STUID, MID: account.MID, Device: device, TaskConfig: task})
	if result.UpdatedCookie != "" && result.UpdatedCookie != cookie {
		if enc, err := m.box.EncryptSecret(result.UpdatedCookie); err == nil {
			account.CNCookieEnc = enc
			_, _ = m.db.UpdateAccount(account)
		}
	}
	secrets = append(secrets, result.UpdatedCookie)
	status := result.Status
	if status == "" {
		status = map[int]string{0: "success", 1: "failed", 2: "partial", 3: "captcha"}[result.StatusCode]
	}
	errorType := result.ErrorType
	summary := result.Summary
	if summary == nil {
		summary = map[string]any{}
	}
	summaryBytes, _ := json.Marshal(summary)
	message := sec.RedactText(result.Message, secrets...)
	if len(message) > 4000 {
		message = message[len(message)-4000:]
	}
	duration := int(time.Since(started) / time.Millisecond)
	_ = m.db.FinishRun(runID, status, string(summaryBytes), errorType, message, message, duration)
	_ = m.db.MarkAccountRun(account.ID, status, errorType)
	if run.TriggerType == "manual" {
		m.queueRunNotification(account, run.TriggerType, status, errorType, message, signin.UserSafeDetailLines(result.Tasks), signin.UserSafeDetailFocus(result.Tasks), IssueKeysForTasks(result.Tasks))
	}
}

func IssueKeysForTasks(tasks []signin.TaskResult) []string {
	keys := []string{}
	seen := map[string]bool{}
	for _, task := range tasks {
		if task.Status != "failed" && task.Status != "partial" && task.Status != "captcha" && task.Status != "credential_expired" {
			continue
		}
		key := guidance.ClassifyTask(task.Key, task.Status, task.Reason)
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

func (m *Manager) QueueRunNotification(account store.Account, trigger, status, errorType, message string, detailLines []string, detailFocus string, issueKeys []string) {
	m.queueRunNotification(account, trigger, status, errorType, message, detailLines, detailFocus, issueKeys)
}

func (m *Manager) queueRunNotification(account store.Account, trigger, status, errorType, message string, detailLines []string, detailFocus string, issueKeys []string) {
	settings, err := m.db.GetNotificationSettings()
	if err != nil {
		return
	}
	eventType := notifier.EventTypeFor(status, errorType)
	enabledForAccount := map[string]bool{"failure": account.NotifyOnFailure, "captcha": account.NotifyOnCaptcha, "credential_expired": account.NotifyOnCredentialExpired, "success": account.NotifyOnSuccess}[eventType]
	enabledForAdmin := map[string]bool{"failure": settings.AdminNotifyOnFailure, "captcha": settings.AdminNotifyOnCaptcha, "credential_expired": settings.AdminNotifyOnCredentialExpired, "success": false}[eventType]
	maskedUID := sec.MaskIdentifier(account.UID, 4)
	notBefore := notifier.NotificationNotBefore(m.timezone)
	if account.NotifyEmailEnabled && account.NotifyEmail != "" && enabledForAccount {
		ev := notifier.Event{AccountID: account.ID, DisplayName: account.DisplayName, MaskedUID: maskedUID, EventType: eventType, TriggerType: trigger, Module: "signin", Message: message, SuggestedAction: "", DetailLines: detailLines, DetailFocus: detailFocus, IssueKeys: issueKeys}
		subject, body := notifier.BuildEventMessage(ev, false)
		_, _ = m.db.CreateNotificationEvent(store.NotificationEvent{AccountID: account.ID, EventType: eventType, Recipient: account.NotifyEmail, Status: "pending", Subject: notifier.SanitizeEmailHeader(subject), Body: body, NotBefore: notBefore})
	}
	if settings.AdminNotifyEnabled && settings.AdminNotifyEmail != "" && enabledForAdmin {
		ev := notifier.Event{AccountID: account.ID, DisplayName: account.DisplayName, MaskedUID: maskedUID, EventType: eventType, TriggerType: trigger, Module: "signin", Message: message, SuggestedAction: "", DetailLines: detailLines, DetailFocus: detailFocus, IssueKeys: issueKeys}
		subject, body := notifier.BuildEventMessage(ev, true)
		_, _ = m.db.CreateNotificationEvent(store.NotificationEvent{AccountID: account.ID, EventType: eventType, Recipient: settings.AdminNotifyEmail, Status: "pending", Subject: notifier.SanitizeEmailHeader(subject), Body: body, NotBefore: notBefore})
	}
}

func (m *Manager) ProcessDueNotifications(limit int) int {
	settings, err := m.db.GetNotificationSettings()
	if err != nil {
		return 0
	}
	password := m.smtpPassword
	if password == "" {
		password = decrypt(m.box, settings.SMTPPasswordEnc)
	}
	events, err := m.db.DueNotificationEvents(store.Now(), limit)
	if err != nil {
		return 0
	}
	processed := 0
	for _, event := range events {
		err := notifier.SendEmail(settings, password, event.Recipient, event.Subject, event.Body)
		if err != nil {
			_ = m.db.MarkNotificationEvent(event.ID, "failed", strings.TrimSpace(err.Error()))
		} else {
			_ = m.db.MarkNotificationEvent(event.ID, "sent", "")
		}
		processed++
		if processed < len(events) {
			time.Sleep(time.Minute)
		}
	}
	return processed
}
