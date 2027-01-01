package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/recovery"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

// recovery.go 实现 CR-0003 的两阶段非阻塞恢复编排：阶段一/阶段二都是
// 独立的 runner 队列执行，等待用户期间不占用串行签到队列。

// StartRecovery 为恢复会话排队一个阶段执行。调用方（web 层）负责
// 状态机前置校验；本函数做防御性复查并落库执行关联。
func (m *Manager) StartRecovery(recoveryID int64, phase int) (int64, error) {
	rec, err := m.db.GetCaptchaRecovery(recoveryID)
	if err != nil {
		return 0, err
	}
	if recovery.Terminal(rec.State) {
		return 0, fmt.Errorf("recovery is terminal")
	}
	run, err := m.db.CreateRun(rec.AccountID, "captcha_recovery")
	if err != nil {
		return 0, err
	}
	if phase == 2 {
		rec.Phase2RunID = run.ID
		rec.ExecState = recovery.ExecPhase2Running
	} else {
		rec.Phase1RunID = run.ID
		rec.ExecState = recovery.ExecPhase1Running
	}
	if err := m.db.UpdateCaptchaRecovery(rec); err != nil {
		return 0, err
	}
	select {
	case m.queue <- run.ID:
	default:
		return 0, fmt.Errorf("runner queue full")
	}
	return run.ID, nil
}

func challengeContractMap(rec store.CaptchaRecovery) map[string]any {
	payload, err := recovery.ParseChallenge(rec.ChallengePayload)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{"version": payload.Version}
	for key, value := range map[string]string{
		"gt": payload.GT, "challenge": payload.Challenge, "new_captcha": map[bool]string{true: "1", false: "0"}[payload.NewCaptcha],
		"captcha_id": payload.CaptchaID, "risk_type": payload.RiskType, "user_info": payload.UserInfo,
	} {
		if value != "" {
			out[key] = value
		}
	}
	return out
}

func resolutionContractMap(rec store.CaptchaRecovery) map[string]any {
	payload, err := recovery.ParseResolution(rec.ResolutionPayload)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{"version": payload.Version}
	for key, value := range map[string]string{
		"geetest_challenge": payload.GeetestChallenge, "geetest_validate": payload.GeetestValidate, "geetest_seccode": payload.GeetestSeccode,
		"lot_number": payload.LotNumber, "captcha_output": payload.CaptchaOutput, "pass_token": payload.PassToken, "gen_time": payload.GenTime,
	} {
		if value != "" {
			out[key] = value
		}
	}
	return out
}

// executeRecovery 执行恢复阶段 run。与标准签到不同：只运行 BBS 模块、
// 携带 interaction 输入、不写通知事件，结果写回恢复状态机。
func (m *Manager) executeRecovery(runID int64, rec store.CaptchaRecovery) {
	started := time.Now()
	run, err := m.db.GetRun(runID)
	if err != nil {
		return
	}
	account, err := m.db.GetAccount(rec.AccountID)
	if err != nil {
		_ = m.db.FinishRun(runID, "failed", "{}", "failure", "账号不存在", "", 0)
		m.finishRecoveryTerminal(rec, recovery.StateFailed, "账号不存在或已删除。")
		return
	}
	phase := 1
	if rec.Phase2RunID == runID {
		phase = 2
	}
	cookie := decrypt(m.box, account.CNCookieEnc)
	stoken := decrypt(m.box, account.STokenEnc)
	osCookie := decrypt(m.box, account.OSCookieEnc)
	secrets := []string{cookie, stoken, osCookie}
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
	if prepared.UpdatedCookie != "" && prepared.UpdatedCookie != cookie {
		if enc, err := m.box.EncryptSecret(prepared.UpdatedCookie); err == nil {
			_ = m.db.UpdateAccountCookieEnc(account.ID, enc)
		}
	}

	interaction := &pluginapi.InteractionInput{Kind: "geetest_recovery", Phase: phase}
	if phase == 2 {
		interaction.Challenge = challengeContractMap(rec)
		interaction.Resolution = resolutionContractMap(rec)
	}

	credentialFacts := pluginhost.CredentialFacts{Schema: account.CredentialSchema, HasCNCookie: cookie != "", HasSToken: stoken != "", HasOSCookie: osCookie != "", HasMID: account.MID != "", DeviceJSON: account.DeviceJSON}
	var bbsModule signin.Module
	if m.accountNeedsReauth(account, signin.ModuleKindBBS, credentialFacts) {
		bbsModule = reauthModule{kind: signin.ModuleKindBBS}
	} else if selected := m.pluginModule(account.ID, signin.ModuleKindBBS, runID, run.TriggerType); selected != nil {
		bbsModule = selected
	} else {
		bbsModule = signin.NewBuiltinBBSModule(client)
	}

	ctx := prepared.Context
	input := signin.ModuleInput{
		Account:     signin.AccountMeta{ID: ctx.AccountID, DisplayName: ctx.DisplayName, Enabled: ctx.Enabled, UID: ctx.UID, STUID: ctx.STUID, MID: ctx.MID},
		Secrets:     signin.SecretValues{CNCookie: ctx.CNCookie, SToken: ctx.SToken, OSCookie: ctx.OSCookie},
		Device:      ctx.Device,
		TaskConfig:  nestedTaskConfig(ctx.TaskConfig),
		Profile:     signinProfile(client),
		Interaction: interaction,
		Redaction:   networkPlan.redactionValues(),
	}
	bbsModule = networkPlan.wrapModule(signin.ModuleKindBBS, bbsModule)
	input.HTTP = networkPlan.moduleHTTP()[signin.ModuleKindBBS]
	out := bbsModule.Run(input)

	secrets = append(secrets, prepared.UpdatedCookie)
	redactValues := redactionMaterial(device, secrets...)
	if phase == 2 {
		if payload, err := recovery.ParseResolution(rec.ResolutionPayload); err == nil {
			redactValues = append(redactValues, payload.RedactionValues()...)
		}
	}

	tasks := out.Tasks
	if len(tasks) == 0 {
		tasks = []signin.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: out.Status}}
	}
	summary := map[string]any{"impl": signin.ImplBuiltin, "recovery": map[string]any{"id": rec.ID, "phase": phase}, "task_results": tasks, "network": networkPlan.summary(recoveryNetworkSnapshotScopes(account, cookie, stoken))}
	if out.Implementation != nil {
		summary["impl"] = out.Implementation
	}
	summaryBytes, _ := json.Marshal(summary)
	summaryJSON := sec.RedactText(string(summaryBytes), redactValues...)
	message := sec.RedactText(joinLines(out.Logs), redactValues...)
	if len(message) > 4000 {
		message = message[len(message)-4000:]
	}
	runStatus := out.Status
	if runStatus == "" || runStatus == "partial" {
		runStatus = "failed"
	}
	errorType := out.ErrorType
	if errorType == "" && runStatus != "success" {
		errorType = errorTypeForRecoveryStatus(out, runStatus)
	}
	duration := int(time.Since(started) / time.Millisecond)
	_ = m.db.FinishRun(runID, runStatus, summaryJSON, errorType, message, message, duration)
	_ = m.db.MarkAccountRun(account.ID, runStatus, errorType)
	m.applyRecoveryResult(runID, rec, phase, out, tasks, redactValues)
}

func signinProfile(c *signin.Client) mhyproto.Profile {
	if c != nil && c.Profile != nil {
		return *c.Profile
	}
	return mhyproto.DefaultProfile()
}

func nestedTaskConfig(task map[string]any) map[string]any {
	nested, _ := task["mihoyobbs"].(map[string]any)
	if nested == nil {
		return map[string]any{}
	}
	return nested
}

func joinLines(lines []string) string {
	out := ""
	for i, line := range lines {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}

func errorTypeForRecoveryStatus(out signin.ModuleOutput, runStatus string) string {
	switch runStatus {
	case "captcha":
		return "captcha"
	case "credential_expired":
		return "credential_expired"
	case "reauth_required":
		return "reauth_required"
	}
	return "failure"
}

// terminalReasonCodes 是恢复语义下不可重试的失败原因。
var terminalReasonCodes = map[string]bool{
	"credential_expired":      true,
	"captcha_v4_unsupported":  true,
	"captcha_shape_unknown":   true,
	"interaction_unsupported": true,
	"reauth_required":         true,
	"missing_credential":      true,
}

func taskReasonCode(tasks []signin.TaskResult) string {
	for _, task := range tasks {
		if task.ReasonCode != "" {
			return task.ReasonCode
		}
	}
	return ""
}

func taskReasonText(tasks []signin.TaskResult) string {
	for _, task := range tasks {
		if task.Reason != "" {
			return task.Reason
		}
	}
	return ""
}

// applyRecoveryResult 把阶段执行结果写回恢复状态机。
func (m *Manager) applyRecoveryResult(runID int64, rec store.CaptchaRecovery, phase int, out signin.ModuleOutput, tasks []signin.TaskResult, redactValues []string) {
	current, err := m.db.GetCaptchaRecovery(rec.ID)
	if err != nil {
		return
	}
	if recovery.Terminal(current.State) {
		return
	}
	// 重发邮件会重置恢复状态；此后到达的旧阶段执行结果直接丢弃，
	// 避免过期写入污染新一轮恢复。
	expectedRun := current.Phase1RunID
	if phase == 2 {
		expectedRun = current.Phase2RunID
	}
	if expectedRun != runID {
		return
	}
	reasonCode := taskReasonCode(tasks)
	reasonText := sec.RedactText(taskReasonText(tasks), redactValues...)
	now := time.Now().UTC()

	if out.Status == "success" {
		current.State = recovery.StateSuccess
		current.ExecState = recovery.ExecIdle
		current.ResultStatus = out.WriteEvidence
		if current.ResultStatus == "" {
			current.ResultStatus = recovery.ResultWriteAccepted
		}
		current.ResultDetailSafe = "签到恢复成功。"
		current.ResolutionPayload = ""
		_ = m.db.UpdateCaptchaRecovery(current)
		_ = m.db.Audit("system:recovery", "captcha_recovery.success", "captcha_recovery", fmtInt64(current.ID), "", fmt.Sprintf(`{"phase":%d,"evidence":%q}`, phase, current.ResultStatus))
		return
	}

	// 阶段一交回新鲜挑战：进入等待用户。
	if phase == 1 && out.Interaction != nil && out.Interaction.Kind == "geetest" {
		payload := recovery.ChallengePayload{Version: out.Interaction.Version}
		for key, value := range out.Interaction.Challenge {
			text, _ := value.(string)
			switch key {
			case "gt":
				payload.GT = text
			case "challenge":
				payload.Challenge = text
			case "new_captcha":
				payload.NewCaptcha = text != "0" && text != ""
			case "captcha_id":
				payload.CaptchaID = text
			case "risk_type":
				payload.RiskType = text
			case "user_info":
				payload.UserInfo = text
			}
		}
		current.ChallengeVersion = out.Interaction.Version
		current.ChallengePayload = payload.MarshalText()
		current.ChallengeCreatedAt = store.FormatTime(now)
		current.ExecState = recovery.ExecAwaitingUser
		current.ResultDetailSafe = ""
		_ = m.db.UpdateCaptchaRecovery(current)
		_ = m.db.Audit("system:recovery", "captcha_recovery.challenge_created", "captcha_recovery", fmtInt64(current.ID), "", fmt.Sprintf(`{"version":%q}`, out.Interaction.Version))
		return
	}

	// 终态失败原因。
	if terminalReasonCodes[reasonCode] || out.Status == "credential_expired" || out.Status == "reauth_required" {
		detail := "恢复失败：" + reasonText
		if reasonText == "" {
			detail = "恢复失败，请使用官方 App 手动完成一次社区签到验证。"
		}
		m.finishRecoveryTerminal(current, recovery.StateFailed, detail)
		return
	}

	// 可重试结果：回到用户可操作的稳定态。
	current.ResolutionPayload = ""
	if phase == 2 {
		// 阶段二的非终态失败（验证被拒/网络/仍验证码）：挑战已消耗，
		// 清空挑战材料，回到等待用户并提示刷新。
		current.ChallengePayload = ""
		current.ChallengeVersion = ""
		current.ChallengeCreatedAt = ""
		current.ExecState = recovery.ExecAwaitingUser
		if reasonText == "" {
			reasonText = "验证未完成，请刷新验证码重试。"
		}
		current.ResultDetailSafe = reasonText
	} else {
		current.ExecState = recovery.ExecIdle
		if reasonText == "" {
			reasonText = "签到恢复尝试失败，请重试。"
		}
		current.ResultDetailSafe = reasonText
	}
	_ = m.db.UpdateCaptchaRecovery(current)
}

// substituteRecoveryLink 在邮件实际发送时生成一次性 bootstrap token，
// 落库哈希并返回替换占位符后的正文。发送时生成保证明文不出现在
// 服务端持久化记录中，且 24 小时有效期从用户实际收到邮件起算。
func (m *Manager) substituteRecoveryLink(event store.NotificationEvent, settings store.NotificationSettings) string {
	fallback := strings.Replace(event.Body, recovery.LinkPlaceholder, "（恢复链接生成失败或已失效，请打开签到平台查看处理指引）", 1)
	rec, err := m.db.GetCaptchaRecoveryByEvent(event.ID)
	if err != nil || recovery.Terminal(rec.State) {
		return fallback
	}
	token := recovery.NewToken()
	rec.BootstrapTokenHash = recovery.HashToken(token)
	rec.BootstrapExpiresAt = store.FormatTime(time.Now().UTC().Add(recovery.BootstrapTTL))
	rec.BootstrapExchangedAt = ""
	rec.BootstrapAttempts = 0
	if err := m.db.UpdateCaptchaRecovery(rec); err != nil {
		return fallback
	}
	base := strings.TrimRight(settings.PublicBaseURL, "/")
	link := fmt.Sprintf("%s/recover/%d#k=%s", base, rec.ID, token)
	return strings.Replace(event.Body, recovery.LinkPlaceholder, link, 1)
}

func (m *Manager) finishRecoveryTerminal(rec store.CaptchaRecovery, state, detail string) {
	current, err := m.db.GetCaptchaRecovery(rec.ID)
	if err != nil {
		return
	}
	if recovery.Terminal(current.State) {
		return
	}
	current.State = state
	current.ExecState = recovery.ExecIdle
	current.ResultDetailSafe = detail
	current.ResolutionPayload = ""
	_ = m.db.UpdateCaptchaRecovery(current)
	_ = m.db.Audit("system:recovery", "captcha_recovery."+state, "captcha_recovery", fmtInt64(current.ID), "", "{}")
}
