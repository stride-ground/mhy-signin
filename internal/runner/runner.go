package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/internal/guidance"
	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/notifier"
	"github.com/stride-ground/mhy-signin/internal/pluginhost"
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
	pluginRoot   string
	pluginHost   *pluginhost.Host
	queue        chan int64
	once         sync.Once
	wg           sync.WaitGroup
}

func NewManager(db *store.DB, box *sec.SecretBox, timezone, smtpPassword string) *Manager {
	m := &Manager{db: db, box: box, timezone: timezone, smtpPassword: smtpPassword, pluginRoot: "plus", queue: make(chan int64, 100)}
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

func appendCookieTokenSecrets(values []string, seen map[string]bool, cookie string) []string {
	if cookie == "" {
		return values
	}
	fields := mhyproto.ParseCookie(cookie)
	for _, key := range []string{"stoken", "stoken_v2", "ltoken", "ltoken_v2", "cookie_token", "cookie_token_v2", "login_ticket"} {
		value := fields[key]
		if len(value) >= 8 && !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	return values
}

func redactionMaterial(device map[string]any, secrets ...string) []string {
	values := []string{}
	seen := map[string]bool{}
	for _, secret := range secrets {
		if secret != "" && !seen[secret] {
			seen[secret] = true
			values = append(values, secret)
		}
		values = appendCookieTokenSecrets(values, seen, secret)
	}
	for _, key := range []string{"id", "fp"} {
		if value, _ := device[key].(string); value != "" && !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	return values
}

func redactLines(lines []string, secrets ...string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, sec.RedactText(line, secrets...))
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
	execCtx := signin.Context{AccountID: account.ID, DisplayName: account.DisplayName, Enabled: account.Enabled, CNCookie: cookie, SToken: stoken, OSCookie: osCookie, UID: account.UID, STUID: account.STUID, MID: account.MID, Device: device, TaskConfig: task}
	prepared := client.PrepareSession(execCtx)
	credentialFacts := pluginhost.CredentialFacts{Schema: account.CredentialSchema, HasCNCookie: cookie != "", HasSToken: stoken != "", HasOSCookie: osCookie != "", HasMID: account.MID != "", DeviceJSON: account.DeviceJSON}
	var bbsModule signin.Module
	if m.accountNeedsReauth(account, signin.ModuleKindBBS, credentialFacts) {
		bbsModule = reauthModule{kind: signin.ModuleKindBBS}
	} else {
		bbsModule = m.pluginModule(account.ID, signin.ModuleKindBBS, runID, run.TriggerType)
	}
	var gameModule signin.Module
	if m.accountNeedsReauth(account, signin.ModuleKindGameCN, credentialFacts) {
		gameModule = reauthModule{kind: signin.ModuleKindGameCN}
	} else {
		gameModule = m.pluginModule(account.ID, signin.ModuleKindGameCN, runID, run.TriggerType)
	}
	result := client.ExecutePreparedWithModules(prepared, bbsModule, gameModule)
	if result.UpdatedCookie != "" && result.UpdatedCookie != cookie {
		if enc, err := m.box.EncryptSecret(result.UpdatedCookie); err == nil {
			account.CNCookieEnc = enc
			_, _ = m.db.UpdateAccount(account)
		}
	}
	if len(result.DeviceUpdates) > 0 {
		for key, value := range result.DeviceUpdates {
			device[key] = value
		}
		if encoded, err := json.Marshal(device); err == nil {
			account.DeviceJSON = string(encoded)
			_, _ = m.db.UpdateAccount(account)
		}
	}
	if result.DeviceUpdateError != "" {
		_ = m.db.Audit("system:runner", "plugin.device_updates.rejected", "run", fmtInt64(runID), "", fmt.Sprintf(`{"error":%q}`, result.DeviceUpdateError))
	}
	secrets = append(secrets, result.UpdatedCookie)
	redactValues := redactionMaterial(device, secrets...)
	status := result.Status
	if status == "" {
		status = map[int]string{0: "success", 1: "failed", 2: "partial", 3: "captcha"}[result.StatusCode]
	}
	errorType := result.ErrorType
	summary := result.Summary
	if summary == nil {
		summary = map[string]any{}
	}
	if _, ok := summary["impl"]; !ok {
		summary["impl"] = signin.ImplBuiltin
	}
	issueKeys := IssueKeysForTasks(result.Tasks)
	summary["task_issue_keys"] = taskIssueKeys(result.Tasks)
	summaryBytes, _ := json.Marshal(summary)
	summaryJSON := sec.RedactText(string(summaryBytes), redactValues...)
	message := sec.RedactText(result.Message, redactValues...)
	if len(message) > 4000 {
		message = message[len(message)-4000:]
	}
	duration := int(time.Since(started) / time.Millisecond)
	_ = m.db.FinishRun(runID, status, summaryJSON, errorType, message, message, duration)
	_ = m.db.MarkAccountRun(account.ID, status, errorType)
	if run.TriggerType == "manual" {
		detailLines := redactLines(signin.UserSafeDetailLines(result.Tasks), redactValues...)
		detailFocus := sec.RedactText(signin.UserSafeDetailFocus(result.Tasks), redactValues...)
		m.queueRunNotification(account, run.TriggerType, status, errorType, message, detailLines, detailFocus, issueKeys)
	}
}

func actionableTaskStatus(status string) bool {
	return status == "failed" || status == "partial" || status == "captcha" || status == "credential_expired" || status == "reauth_required"
}

func taskIssueKeys(tasks []signin.TaskResult) map[string]string {
	out := map[string]string{}
	for _, task := range tasks {
		if actionableTaskStatus(task.Status) && task.Key != "" {
			out[task.Key] = guidance.ClassifyTaskWithCode(task.Key, task.Status, task.Reason, task.ReasonCode)
		}
	}
	return out
}

func orderedIssueKeys(tasks []signin.TaskResult, byTask map[string]string) []string {
	keys := []string{}
	seen := map[string]bool{}
	for _, task := range tasks {
		key := byTask[task.Key]
		if key != "" && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

func IssueKeysForTasks(tasks []signin.TaskResult) []string {
	return orderedIssueKeys(tasks, taskIssueKeys(tasks))
}

func TaskIssueKeysFromSummaryJSON(summaryJSON string, tasks []signin.TaskResult) map[string]string {
	var summary struct {
		TaskIssueKeys map[string]string `json:"task_issue_keys"`
	}
	if json.Unmarshal([]byte(summaryJSON), &summary) == nil && summary.TaskIssueKeys != nil {
		out := make(map[string]string, len(summary.TaskIssueKeys))
		for key, value := range summary.TaskIssueKeys {
			out[key] = value
		}
		return out
	}
	return taskIssueKeys(tasks)
}

func IssueKeysFromSummaryJSON(summaryJSON string, tasks []signin.TaskResult) []string {
	return orderedIssueKeys(tasks, TaskIssueKeysFromSummaryJSON(summaryJSON, tasks))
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
