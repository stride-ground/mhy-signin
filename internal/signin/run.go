package signin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
)

type PreparedSession struct {
	Context       Context
	UpdatedCookie string
	Logs          []string
	ModuleHTTP    map[string]*http.Client
	Redaction     []string
}

func initialSummary() map[string]any {
	return map[string]any{"impl": ImplBuiltin}
}

func (c *Client) PrepareSession(ctx Context) PreparedSession {
	prepared := PreparedSession{Context: ctx}
	if !ctx.Enabled || ctx.CNCookie == "" {
		return prepared
	}
	if ctx.SToken != "" && ctx.MID != "" {
		cookies := mhyproto.ParseCookie(ctx.CNCookie)
		// 保留二维码/导入已拥有的 stoken 字段，用 V2 exchange 补齐 ltoken/cookie_token。
		if cookies["stoken_v2"] == "" {
			cookies["stoken_v2"] = ctx.SToken
		}
		if cookies["stoken"] == "" {
			cookies["stoken"] = ctx.SToken
		}
		userInfo := map[string]any{"mid": ctx.MID, "aid": ctx.STUID}
		completed, errs := qrlogin.CompleteCookies(c.qr(), cookies, userInfo, deviceString(ctx.Device, "id"))
		if len(errs) > 0 {
			prepared.Logs = append(prepared.Logs, fmt.Sprintf("凭据补齐失败：%s", strings.Join(errs, ";")))
		}
		if len(completed) > 0 {
			prepared.Context.CNCookie = qrlogin.FormatAccountCookie(completed)
			prepared.UpdatedCookie = prepared.Context.CNCookie
		}
	}
	return prepared
}

func (c *Client) Execute(ctx Context) Result {
	return c.ExecutePrepared(c.PrepareSession(ctx))
}

func (c *Client) ExecutePrepared(prepared PreparedSession) Result {
	return c.ExecutePreparedWithModules(prepared, nil, nil)
}

func (c *Client) ExecutePreparedWithModules(prepared PreparedSession, bbsOverride, gameOverride Module) Result {
	ctx := prepared.Context
	c.resetLogs(prepared.Logs)
	res := Result{StatusCode: 0, Status: "success", Summary: initialSummary(), UpdatedCookie: prepared.UpdatedCookie}
	if !ctx.Enabled {
		return Result{StatusCode: 1, Status: "failed", ErrorType: "failure", Message: "Config 未启用！", Summary: initialSummary()}
	}
	if ctx.CNCookie == "" {
		return Result{StatusCode: 1, Status: "failed", ErrorType: "credential_expired", Message: "缺少国服 Cookie", Summary: initialSummary()}
	}

	profile := c.profile()
	secrets := SecretValues{CNCookie: ctx.CNCookie, SToken: ctx.SToken, OSCookie: ctx.OSCookie}
	account := AccountMeta{ID: ctx.AccountID, DisplayName: ctx.DisplayName, Enabled: ctx.Enabled, UID: ctx.UID, STUID: ctx.STUID, MID: ctx.MID}
	bbsInput := ModuleInput{Account: account, Secrets: secrets, Device: ctx.Device, TaskConfig: nested(ctx.TaskConfig, "mihoyobbs"), Profile: profile, HTTP: prepared.ModuleHTTP[ModuleKindBBS], Redaction: prepared.Redaction}
	gameInput := ModuleInput{Account: account, Secrets: secrets, Device: ctx.Device, TaskConfig: nested(ctx.TaskConfig, "games", "cn"), Profile: profile, HTTP: prepared.ModuleHTTP[ModuleKindGameCN], Redaction: prepared.Redaction}

	var bbsModule Module = builtinBBSModule{client: c}
	var gameModule Module = builtinGameCNModule{client: c}
	if bbsOverride != nil {
		bbsModule = bbsOverride
	}
	if gameOverride != nil {
		gameModule = gameOverride
	}
	bbsOut := bbsModule.Run(bbsInput)
	gameOut := gameModule.Run(gameInput)

	deferred := deferredModules(ctx.TaskConfig)
	if len(deferred) > 0 {
		c.push("以下任务配置已保存，但当前版本不支持执行：%s", strings.Join(deferred, "、"))
	}
	res.Message = strings.Join(c.logSink().lines, "\n")
	reauth := bbsOut.Status == "reauth_required" || gameOut.Status == "reauth_required"
	credential := bbsOut.Status == "credential_expired" || gameOut.Status == "credential_expired"
	captcha := bbsOut.Status == "captcha" || gameOut.Status == "captcha"
	partial := bbsOut.Status == "failed" || bbsOut.Status == "partial" || gameOut.Status == "failed" || gameOut.Status == "partial"
	switch {
	case reauth:
		res.StatusCode = 1
		res.Status = "failed"
		res.ErrorType = "reauth_required"
	case credential:
		res.StatusCode = 1
		res.Status = "failed"
		res.ErrorType = "credential_expired"
	case captcha:
		res.StatusCode = 3
		res.Status = "captcha"
		res.ErrorType = "captcha"
	case partial:
		res.StatusCode = 2
		res.Status = "partial"
		res.ErrorType = "failure"
	default:
		res.StatusCode = 0
		res.Status = "success"
	}
	tasks := append([]TaskResult{}, bbsOut.Tasks...)
	tasks = append(tasks, gameOut.Tasks...)
	res.Tasks = tasks
	bbsImpl := any(ImplBuiltin)
	gameImpl := any(ImplBuiltin)
	if bbsOut.Implementation != nil {
		bbsImpl = bbsOut.Implementation
	}
	if gameOut.Implementation != nil {
		gameImpl = gameOut.Implementation
	}
	if bbsImpl == ImplBuiltin && gameImpl == ImplBuiltin {
		res.Summary["impl"] = ImplBuiltin
	} else {
		res.Summary["impl"] = map[string]any{"bbs": bbsImpl, "game.cn": gameImpl}
	}
	res.Summary["status_code"] = res.StatusCode
	res.Summary["deferred_modules"] = deferred
	res.Summary["task_results"] = tasks
	res.DeviceUpdates = map[string]any{}
	for key, value := range bbsOut.DeviceUpdates {
		res.DeviceUpdates[key] = value
	}
	for key, value := range gameOut.DeviceUpdates {
		res.DeviceUpdates[key] = value
	}
	if bbsOut.DeviceUpdateError != "" {
		res.DeviceUpdateError = bbsOut.DeviceUpdateError
	} else {
		res.DeviceUpdateError = gameOut.DeviceUpdateError
	}
	if res.ErrorType == "" || res.ErrorType == "failure" {
		for _, out := range []ModuleOutput{bbsOut, gameOut} {
			if out.ErrorType != "" {
				res.ErrorType = out.ErrorType
				break
			}
		}
	}
	return res
}

func taskStatusRank(status string) int {
	switch status {
	case "reauth_required", "credential_expired":
		return 4
	case "captcha":
		return 3
	case "failed":
		return 2
	case "partial":
		return 1
	default:
		return 0
	}
}

func (t *TaskResult) mark(status, reason string) {
	t.markWithCode(status, reason, "")
}

func (t *TaskResult) markWithCode(status, reason, reasonCode string) {
	if taskStatusRank(status) >= taskStatusRank(t.Status) {
		t.Status = status
		if reasonCode != "" {
			t.ReasonCode = reasonCode
		}
	}
	t.addReason(reason)
}

func (t *TaskResult) addReason(reason string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	for _, existing := range strings.Split(t.Reason, "；") {
		if existing == reason {
			return
		}
	}
	if t.Reason != "" {
		t.Reason += "；"
	}
	t.Reason += reason
}

func userSafeStatusText(status string) string {
	switch status {
	case "success":
		return "成功"
	case "partial":
		return "部分失败"
	case "failed":
		return "失败"
	case "captcha":
		return "需要验证码"
	case "credential_expired":
		return "登录状态失效"
	case "reauth_required":
		return "需要重新授权"
	case "skipped":
		return "未执行"
	default:
		return "状态未知"
	}
}

func taskDisplayName(task TaskResult) string {
	name := strings.TrimSpace(task.Name)
	if name == "" {
		name = strings.TrimSpace(task.Key)
	}
	return name
}

func UserSafeDetailLines(tasks []TaskResult) []string {
	lines := []string{}
	for _, task := range tasks {
		name := taskDisplayName(task)
		if name == "" {
			continue
		}
		line := name + "：" + userSafeStatusText(task.Status)
		if task.Reason != "" {
			line += "（" + task.Reason + "）"
		}
		lines = append(lines, line)
	}
	return lines
}

func UserSafeDetailFocus(tasks []TaskResult) string {
	first := ""
	bestRank := 0
	count := 0
	for _, task := range tasks {
		rank := taskStatusRank(task.Status)
		if rank == 0 {
			continue
		}
		name := taskDisplayName(task)
		if name == "" {
			continue
		}
		if rank > bestRank {
			bestRank = rank
			first = name
		}
		count++
	}
	if count == 0 {
		return ""
	}
	if count == 1 {
		return first
	}
	return fmt.Sprintf("%s 等 %d 项", first, count)
}

func taskResultsFromSummaryJSON(summaryJSON string) []TaskResult {
	var summary struct {
		TaskResults []TaskResult `json:"task_results"`
	}
	if json.Unmarshal([]byte(summaryJSON), &summary) != nil {
		return nil
	}
	return summary.TaskResults
}

func TaskResultsFromSummaryJSON(summaryJSON string) []TaskResult {
	return taskResultsFromSummaryJSON(summaryJSON)
}

func UserSafeDetailLinesFromSummaryJSON(summaryJSON string) []string {
	return UserSafeDetailLines(taskResultsFromSummaryJSON(summaryJSON))
}

func UserSafeDetailFocusFromSummaryJSON(summaryJSON string) string {
	return UserSafeDetailFocus(taskResultsFromSummaryJSON(summaryJSON))
}

func deferredModules(task map[string]any) []string {
	out := []string{}
	os := nested(task, "games", "os")
	if boolValue(os, "enable", false) {
		out = append(out, "国际服游戏签到")
	}
	cloudCN := nested(task, "cloud_games", "cn")
	cloudOS := nested(task, "cloud_games", "os")
	if boolValue(cloudCN, "enable", false) || boolValue(cloudOS, "enable", false) {
		out = append(out, "云游戏签到")
	}
	web := nested(task, "web_activity")
	if boolValue(web, "enable", false) {
		out = append(out, "米游社网页活动")
	}
	return out
}

func (c *Client) Validate(ctx Context) map[string]string {
	profile := c.profile()
	checks := map[string]string{"cn_cookie": "missing", "stoken": "missing"}
	if ctx.CNCookie != "" {
		checks["cn_cookie"] = "present"
	}
	if ctx.SToken != "" {
		checks["stoken"] = "present"
	}
	if ctx.CNCookie != "" {
		roles := c.getGameRoles(gameHeaders(ctx, profile), "hk4e_cn", profile)
		if len(roles) > 0 {
			checks["cn_cookie"] = "ok"
		} else {
			checks["cn_cookie"] = "unknown"
		}
	}
	if ctx.SToken != "" {
		if ctx.MID != "" {
			checks["stoken"] = "ok"
		} else {
			checks["stoken"] = "unknown"
		}
	}
	return checks
}
