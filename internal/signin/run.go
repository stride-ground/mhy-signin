package signin

import (
	"strings"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
)

func (c *Client) Execute(ctx Context) Result {
	c.logs = nil
	res := Result{StatusCode: 0, Status: "success", Summary: map[string]any{}}
	if !ctx.Enabled {
		return Result{StatusCode: 1, Status: "failed", ErrorType: "failure", Message: "Config 未启用！", Summary: map[string]any{}}
	}
	if ctx.CNCookie == "" {
		return Result{StatusCode: 1, Status: "failed", ErrorType: "credential_expired", Message: "缺少国服 Cookie", Summary: map[string]any{}}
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
			c.push("凭据补齐失败：%s", strings.Join(errs, ";"))
		}
		if len(completed) > 0 {
			ctx.CNCookie = qrlogin.FormatAccountCookie(completed)
			res.UpdatedCookie = ctx.CNCookie
		}
	}
	var bbsRes, gameRes moduleResult
	bbsRes = c.runBBS(ctx)
	gameRes = c.runGames(ctx)
	deferred := deferredModules(ctx.TaskConfig)
	if len(deferred) > 0 {
		c.push("以下任务配置已保存，但当前版本不支持执行：%s", strings.Join(deferred, "、"))
	}
	res.Message = strings.Join(c.logs, "\n")
	credential := bbsRes.CredentialExpired || gameRes.CredentialExpired
	captcha := bbsRes.Captcha || gameRes.Captcha
	partial := bbsRes.Partial || gameRes.Partial || bbsRes.Failed || gameRes.Failed
	switch {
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
	res.Summary["status_code"] = res.StatusCode
	res.Summary["deferred_modules"] = deferred
	return res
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
	checks := map[string]string{"cn_cookie": "missing", "stoken": "missing"}
	if ctx.CNCookie != "" {
		checks["cn_cookie"] = "present"
	}
	if ctx.SToken != "" {
		checks["stoken"] = "present"
	}
	if ctx.CNCookie != "" {
		roles := c.getGameRoles(gameHeaders(ctx), "hk4e_cn")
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
