package signin

import (
	"net/http"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

const (
	ModuleKindBBS    = "bbs"
	ModuleKindGameCN = "game.cn"
	ImplBuiltin      = "builtin"

	SecretCNCookie = "cn_cookie"
	SecretSToken   = "stoken"
	SecretOSCookie = "os_cookie"
)

type AccountMeta struct {
	ID          int64
	DisplayName string
	Enabled     bool
	UID         string
	STUID       string
	MID         string
}

type SecretSource interface {
	Refs() []string
	Resolve(name string) string
}

type SecretValues struct {
	CNCookie string
	SToken   string
	OSCookie string
}

func (v SecretValues) Refs() []string {
	refs := []string{}
	if v.CNCookie != "" {
		refs = append(refs, SecretCNCookie)
	}
	if v.SToken != "" {
		refs = append(refs, SecretSToken)
	}
	if v.OSCookie != "" {
		refs = append(refs, SecretOSCookie)
	}
	return refs
}

func (v SecretValues) Resolve(name string) string {
	switch name {
	case SecretCNCookie:
		return v.CNCookie
	case SecretSToken:
		return v.SToken
	case SecretOSCookie:
		return v.OSCookie
	default:
		return ""
	}
}

type ModuleInput struct {
	Account     AccountMeta
	Secrets     SecretSource
	Device      map[string]any
	TaskConfig  map[string]any
	Profile     mhyproto.Profile
	Interaction *pluginapi.InteractionInput
	HTTP        *http.Client
	Redaction   []string
}

type ModuleOutput struct {
	Status            string
	ErrorType         string
	Tasks             []TaskResult
	Logs              []string
	Implementation    any
	DeviceUpdates     map[string]any
	DeviceUpdateError string
	Interaction       *pluginapi.InteractionOutput
	WriteEvidence     string
}

type Module interface {
	Kind() string
	Run(input ModuleInput) ModuleOutput
}

func secretFromSource(source SecretSource, name string) string {
	if source == nil {
		return ""
	}
	return source.Resolve(name)
}

func (input ModuleInput) legacyContext() Context {
	return Context{
		AccountID:   input.Account.ID,
		DisplayName: input.Account.DisplayName,
		Enabled:     input.Account.Enabled,
		CNCookie:    secretFromSource(input.Secrets, SecretCNCookie),
		SToken:      secretFromSource(input.Secrets, SecretSToken),
		OSCookie:    secretFromSource(input.Secrets, SecretOSCookie),
		UID:         input.Account.UID,
		STUID:       input.Account.STUID,
		MID:         input.Account.MID,
		Device:      input.Device,
		TaskConfig:  input.TaskConfig,
	}
}

func (c *Client) captureModuleRun(run func() moduleResult) (moduleResult, []string) {
	sink := c.logSink()
	start := len(sink.lines)
	res := run()
	logs := append([]string(nil), sink.lines[start:]...)
	return res, logs
}

func standardModuleOutput(res moduleResult, logs []string) ModuleOutput {
	out := ModuleOutput{Status: "success", Tasks: res.Tasks, Logs: logs}
	switch {
	case res.CredentialExpired:
		out.Status = "credential_expired"
	case res.Captcha:
		out.Status = "captcha"
	case res.Failed:
		out.Status = "failed"
	case res.Partial:
		out.Status = "partial"
	}
	return out
}

// NewBuiltinBBSModule 返回内置 BBS 模块，供恢复编排等需要绕过
// 标准双模块流程的调用方显式使用。
func NewBuiltinBBSModule(client *Client) Module {
	return builtinBBSModule{client: client}
}

type builtinBBSModule struct{ client *Client }

func (m builtinBBSModule) Kind() string { return ModuleKindBBS }
func (m builtinBBSModule) Run(input ModuleInput) ModuleOutput {
	client := m.client.WithHTTP(input.HTTP)
	if input.Interaction != nil {
		return client.runBBSRecovery(input)
	}
	res, logs := client.captureModuleRun(func() moduleResult {
		return client.runBBS(input.legacyContext(), input.Profile)
	})
	return standardModuleOutput(res, logs)
}

// NewBuiltinGameCNModule 返回内置国服游戏签到模块。
func NewBuiltinGameCNModule(client *Client) Module {
	return builtinGameCNModule{client: client}
}

type builtinGameCNModule struct{ client *Client }

func (m builtinGameCNModule) Kind() string { return ModuleKindGameCN }
func (m builtinGameCNModule) Run(input ModuleInput) ModuleOutput {
	client := m.client.WithHTTP(input.HTTP)
	res, logs := client.captureModuleRun(func() moduleResult {
		return client.runGames(input.legacyContext(), input.Profile)
	})
	return standardModuleOutput(res, logs)
}
