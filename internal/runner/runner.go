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
	"github.com/stride-ground/mhy-signin/internal/recovery"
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
	if rec, recErr := m.db.GetCaptchaRecoveryByPhaseRun(runID); recErr == nil {
		m.executeRecovery(runID, rec)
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
	networkPlan := m.buildAccountNetworkPlan(account.ID, task)
	defer networkPlan.cleanup()
	secrets = append(secrets, networkPlan.redactionValues()...)
	prepClient, sessionPrepOK := networkPlan.sessionPrepClient(client)
	prepared := signin.PreparedSession{Context: execCtx}
	if sessionPrepOK {
		prepared = prepClient.PrepareSession(execCtx)
	} else {
		prepared.Logs = append(prepared.Logs, "会话补齐代理配置无效，已跳过凭据补齐")
	}
	prepared.ModuleHTTP = networkPlan.moduleHTTP()
	prepared.Redaction = networkPlan.redactionValues()
	credentialFacts := pluginhost.CredentialFacts{Schema: account.CredentialSchema, HasCNCookie: cookie != "", HasSToken: stoken != "", HasOSCookie: osCookie != "", HasMID: account.MID != "", DeviceJSON: account.DeviceJSON}
	var bbsModule signin.Module
	if m.accountNeedsReauth(account, signin.ModuleKindBBS, credentialFacts) {
		bbsModule = reauthModule{kind: signin.ModuleKindBBS}
	} else if selected := m.pluginModule(account.ID, signin.ModuleKindBBS, runID, run.TriggerType); selected != nil {
		bbsModule = selected
	} else {
		bbsModule = signin.NewBuiltinBBSModule(client)
	}
	var gameModule signin.Module
	if m.accountNeedsReauth(account, signin.ModuleKindGameCN, credentialFacts) {
		gameModule = reauthModule{kind: signin.ModuleKindGameCN}
	} else if selected := m.pluginModule(account.ID, signin.ModuleKindGameCN, runID, run.TriggerType); selected != nil {
		gameModule = selected
	} else {
		gameModule = signin.NewBuiltinGameCNModule(client)
	}
	bbsModule = networkPlan.wrapModule(signin.ModuleKindBBS, bbsModule)
	gameModule = networkPlan.wrapModule(signin.ModuleKindGameCN, gameModule)
	result := client.ExecutePreparedWithModules(prepared, bbsModule, gameModule)
	if result.UpdatedCookie != "" && result.UpdatedCookie != cookie {
		if enc, err := m.box.EncryptSecret(result.UpdatedCookie); err == nil {
			_ = m.db.UpdateAccountCookieEnc(account.ID, enc)
		}
	}
	if len(result.DeviceUpdates) > 0 {
		for key, value := range result.DeviceUpdates {
			device[key] = value
		}
		if encoded, err := json.Marshal(device); err == nil {
			_ = m.db.UpdateAccountDeviceJSON(account.ID, string(encoded))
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
	if networkSummary := networkPlan.summary(standardNetworkSnapshotScopes(account, task, cookie, stoken)); len(networkSummary) > 0 {
		summary["network"] = networkSummary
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
		m.queueRunNotification(account, run.ID, run.TriggerType, status, errorType, message, detailLines, detailFocus, issueKeys, result.Tasks)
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

func (m *Manager) QueueRunNotification(account store.Account, runID int64, trigger, status, errorType, message string, detailLines []string, detailFocus string, issueKeys []string, tasks []signin.TaskResult) {
	m.queueRunNotification(account, runID, trigger, status, errorType, message, detailLines, detailFocus, issueKeys, tasks)
}

// captchaRecoveryEligible 判断本次 captcha 事件是否符合 CR-0003 的
// BBS 社区签到硬 1034 恢复条件：仅社区签到任务触发、已配置公开访问地址。
func captchaRecoveryEligible(eventType string, settings store.NotificationSettings, tasks []signin.TaskResult) bool {
	if eventType != "captcha" || settings.PublicBaseURL == "" {
		return false
	}
	for _, task := range tasks {
		if task.Key == "mihoyobbs" && task.Status == "captcha" {
			return true
		}
	}
	return false
}

func (m *Manager) queueRunNotification(account store.Account, runID int64, trigger, status, errorType, message string, detailLines []string, detailFocus string, issueKeys []string, tasks []signin.TaskResult) {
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
		withRecovery := captchaRecoveryEligible(eventType, settings, tasks)
		if withRecovery {
			body += "\n\n验证码恢复链接（24 小时内有效，只能用于本次米游社社区签到验证码恢复，不能查看或修改你的账号信息）：\n" + recovery.LinkPlaceholder + "\n点击链接按页面提示完成验证即可，无需输入密码。"
		}
		eventID, err := m.db.CreateNotificationEvent(store.NotificationEvent{AccountID: account.ID, EventType: eventType, Recipient: account.NotifyEmail, Status: "pending", Subject: notifier.SanitizeEmailHeader(subject), Body: body, NotBefore: notBefore})
		if withRecovery && err == nil && eventID != 0 {
			_ = m.db.SupersedeActiveCaptchaRecoveries(account.ID, 0)
			_, _ = m.db.CreateCaptchaRecovery(store.CaptchaRecovery{
				AccountID:           account.ID,
				OriginRunID:         runID,
				Kind:                "bbs",
				State:               recovery.StateIssued,
				ExecState:           recovery.ExecIdle,
				NotificationEventID: eventID,
			})
		}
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
		body := event.Body
		if strings.Contains(body, recovery.LinkPlaceholder) {
			body = m.substituteRecoveryLink(event, settings)
		}
		err := notifier.SendEmail(settings, password, event.Recipient, event.Subject, body)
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
