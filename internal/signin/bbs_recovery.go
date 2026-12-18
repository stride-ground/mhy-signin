package signin

import (
	"fmt"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

// bbs_recovery.go 实现 CR-0003 的 BBS 社区签到硬 1034 两阶段人机协作恢复。
// 阶段一：重试 signIn；遇到 1034 才 createVerification 并交回挑战材料。
// 阶段二：用用户浏览器提交的 validate 调 verifyVerification，成功后带
// x-rpc-challenge 重试 signIn，并做任务状态 readback 以归因写入证据。

func recoveryTask() TaskResult {
	return TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
}

func recoveryOutput(task TaskResult, logs []string) ModuleOutput {
	out := standardModuleOutput(moduleResult{
		Failed:            task.Status == "failed",
		Partial:           task.Status == "partial",
		Captcha:           task.Status == "captcha",
		CredentialExpired: task.Status == "credential_expired",
		Tasks:             []TaskResult{task},
	}, logs)
	return out
}

func recoveryForums(cfg map[string]any, profile mhyproto.Profile) []mhyproto.BBSForum {
	forums := []mhyproto.BBSForum{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := profile.BBSForums[id]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []mhyproto.BBSForum{profile.BBSForums[5]}
	}
	return forums
}

// signBBSOnce 执行一次社区签到写请求；extraHeaders 会合并进请求头。
func signBBSOnce(c *Client, ctx Context, profile mhyproto.Profile, forum mhyproto.BBSForum, extraHeaders map[string]string) (map[string]any, error) {
	body := []byte(fmt.Sprintf(`{"gids":%s}`, forum.ID))
	ts, nonce := nowNonce()
	h := bbsHeaders(ctx, profile, false)
	h["DS"] = mhyproto.DSX6(ts, nonce, "", string(body), profile.SaltX6)
	for key, value := range extraHeaders {
		h[key] = value
	}
	out, _, err := doJSON(c.http(), "POST", profile.BBSSignURL, h, body)
	return out, err
}

// readbackSignEvidence 通过任务列表 readback 判断签到写入是否确认。
func readbackSignEvidence(c *Client, ctx Context, profile mhyproto.Profile) string {
	j, _, err := doJSON(c.http(), "GET", profile.BBSTasksURL+"?point_sn=myb", bbsHeaders(ctx, profile, true), nil)
	if err != nil || retcode(j) != 0 {
		return "write_accepted"
	}
	if parseMissions(j).Sign {
		return "write_confirmed"
	}
	return "write_accepted"
}

func (c *Client) runBBSRecovery(input ModuleInput) ModuleOutput {
	ctx := input.legacyContext()
	if input.Interaction == nil || input.Interaction.Kind != "geetest_recovery" {
		task := recoveryTask()
		task.markWithCode("failed", "恢复指令不受支持", "interaction_unsupported")
		return recoveryOutput(task, []string{"恢复指令不受支持"})
	}
	if input.Interaction.Phase == 2 {
		return c.bbsRecoveryPhase2(ctx, input)
	}
	return c.bbsRecoveryPhase1(ctx, input)
}

func (c *Client) bbsRecoveryPhase1(ctx Context, input ModuleInput) ModuleOutput {
	profile := input.Profile
	logs := []string{}
	task := recoveryTask()
	if !ctx.Enabled || ctx.CNCookie == "" || ctx.SToken == "" {
		task.markWithCode("credential_expired", "凭据不完整，需要重新授权", "credential_expired")
		return recoveryOutput(task, []string{"凭据不完整，无法执行恢复"})
	}
	forum := recoveryForums(ctx.TaskConfig, profile)[0]
	out, err := signBBSOnce(c, ctx, profile, forum, nil)
	if err != nil {
		task.markWithCode("failed", "签到请求网络失败", "net_failure")
		return recoveryOutput(task, []string{"签到请求网络失败，请稍后重试"})
	}
	switch retcode(out) {
	case 0:
		evidence := readbackSignEvidence(c, ctx, profile)
		logs = append(logs, forum.Name+"签到成功")
		result := recoveryOutput(task, logs)
		result.WriteEvidence = evidence
		return result
	case -100:
		task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
		return recoveryOutput(task, []string{"登录状态已失效，需要重新扫码授权"})
	case 1034:
		logs = append(logs, "社区签到触发验证码")
	default:
		task.markWithCode("failed", fmt.Sprintf("签到失败 retcode=%d", retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		return recoveryOutput(task, logs)
	}
	// 1034：创建挑战
	createURL := profile.BBSCreateVerificationURL + "?is_high=true"
	j, _, err := doJSON(c.http(), "GET", createURL, bbsHeaders(ctx, profile, false), nil)
	if err != nil {
		task.markWithCode("failed", "获取验证码挑战网络失败", "net_failure")
		return recoveryOutput(task, logs)
	}
	if retcode(j) == -100 {
		task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
		return recoveryOutput(task, []string{"登录状态已失效，需要重新扫码授权"})
	}
	if retcode(j) != 0 {
		task.markWithCode("failed", fmt.Sprintf("获取验证码挑战失败 retcode=%d", retcode(j)), fmt.Sprintf("retcode:%d", retcode(j)))
		return recoveryOutput(task, logs)
	}
	data := dataMap(j)
	gt, _ := data["gt"].(string)
	challenge, _ := data["challenge"].(string)
	if gt != "" && challenge != "" {
		newCaptcha := "1"
		if nc, ok := data["new_captcha"].(bool); ok && !nc {
			newCaptcha = "0"
		}
		task.markWithCode("captcha", "需要完成人机验证", "captcha")
		result := recoveryOutput(task, logs)
		result.Interaction = &pluginapi.InteractionOutput{
			Kind:    "geetest",
			Version: "v3",
			Challenge: map[string]any{
				"gt":          gt,
				"challenge":   challenge,
				"new_captcha": newCaptcha,
			},
		}
		return result
	}
	// v4 或未知形态：按调研纪律保守失败，不猜测未验证的线上格式。
	if captchaID, _ := data["captcha_id"].(string); captchaID != "" {
		task.markWithCode("failed", "当前验证码为极验 v4 形态，本版本暂不支持，请使用官方 App 手动验证", "captcha_v4_unsupported")
		return recoveryOutput(task, logs)
	}
	task.markWithCode("failed", "验证码挑战形态无法识别，请使用官方 App 手动验证", "captcha_shape_unknown")
	return recoveryOutput(task, logs)
}

func interactionString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func (c *Client) bbsRecoveryPhase2(ctx Context, input ModuleInput) ModuleOutput {
	profile := input.Profile
	logs := []string{}
	task := recoveryTask()
	challengeEcho := input.Interaction.Challenge
	resolution := input.Interaction.Resolution
	version := interactionString(challengeEcho, "version")
	if version == "" {
		version = "v3"
	}
	if version != "v3" {
		task.markWithCode("failed", "当前验证码形态本版本暂不支持", "captcha_v4_unsupported")
		return recoveryOutput(task, logs)
	}
	storedChallenge := interactionString(challengeEcho, "challenge")
	validate := interactionString(resolution, "geetest_validate")
	seccode := interactionString(resolution, "geetest_seccode")
	userChallenge := interactionString(resolution, "geetest_challenge")
	if validate == "" || userChallenge == "" {
		task.markWithCode("failed", "验证结果不完整", "resolution_invalid")
		return recoveryOutput(task, logs)
	}
	if userChallenge != storedChallenge {
		task.markWithCode("captcha", "验证结果与挑战不匹配，请刷新验证码重试", "challenge_mismatch")
		return recoveryOutput(task, logs)
	}
	if seccode == "" {
		seccode = validate + "|jordan"
	}
	verifyBody := jsonBody(map[string]any{
		"geetest_challenge": userChallenge,
		"geetest_validate":  validate,
		"geetest_seccode":   seccode,
	})
	verify, _, err := doJSON(c.http(), "POST", profile.BBSVerifyVerificationURL, bbsHeaders(ctx, profile, false), verifyBody)
	if err != nil {
		task.markWithCode("failed", "提交验证结果网络失败", "net_failure")
		return recoveryOutput(task, logs)
	}
	if retcode(verify) == -100 {
		task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
		return recoveryOutput(task, []string{"登录状态已失效，需要重新扫码授权"})
	}
	if retcode(verify) != 0 {
		task.markWithCode("captcha", "验证未通过，请刷新验证码重新完成", "verify_rejected")
		logs = append(logs, fmt.Sprintf("米游社未确认验证结果 retcode=%d", retcode(verify)))
		return recoveryOutput(task, logs)
	}
	businessChallenge, _ := dataMap(verify)["challenge"].(string)
	if businessChallenge == "" {
		task.markWithCode("captcha", "米游社未返回业务 challenge，请刷新验证码重试", "verify_incomplete")
		return recoveryOutput(task, logs)
	}
	forum := recoveryForums(ctx.TaskConfig, profile)[0]
	out, err := signBBSOnce(c, ctx, profile, forum, map[string]string{"x-rpc-challenge": businessChallenge})
	if err != nil {
		task.markWithCode("failed", "重试签到请求网络失败", "net_failure")
		return recoveryOutput(task, logs)
	}
	switch retcode(out) {
	case 0:
		evidence := readbackSignEvidence(c, ctx, profile)
		logs = append(logs, forum.Name+"签到成功")
		result := recoveryOutput(task, logs)
		result.WriteEvidence = evidence
		return result
	case -100:
		task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
		return recoveryOutput(task, []string{"登录状态已失效，需要重新扫码授权"})
	case 1034:
		task.markWithCode("captcha", "验证后签到仍触发验证码，请刷新验证码重试", "still_captcha")
		return recoveryOutput(task, logs)
	default:
		task.markWithCode("failed", fmt.Sprintf("重试签到失败 retcode=%d", retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
		return recoveryOutput(task, logs)
	}
}
