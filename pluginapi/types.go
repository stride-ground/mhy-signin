package pluginapi

import "encoding/json"

const APIVersion = 2

const (
	DefaultMaxMessageBytes      = 4 * 1024 * 1024
	DefaultMaxStdoutBytes       = 4 * 1024 * 1024
	DefaultMaxHTTPResponseBytes = 1024 * 1024
	DefaultMaxCapabilityCalls   = 200
	DefaultMaxLogBytes          = 64 * 1024
	MaxTasks                    = 64
	MaxDeviceUpdateBytes        = 4 * 1024
	MaxInteractionBytes         = 8 * 1024
	DefaultRunSeconds           = 300
	DefaultRunSecondsCap        = 600
	HostRunSecondsHardCap       = 900
)

type ManifestTasks struct {
	Groups []ManifestTaskGroup `json:"groups"`
}

type ManifestTaskGroup struct {
	Key            string             `json:"key"`
	Name           string             `json:"name"`
	Path           []string           `json:"path"`
	Type           string             `json:"type"`
	EnableKey      string             `json:"enable_key"`
	DefaultEnabled bool               `json:"default_enabled"`
	ItemField      string             `json:"item_field,omitempty"`
	ListKey        string             `json:"list_key,omitempty"`
	Items          []ManifestTaskItem `json:"items"`
}

type ManifestTaskItem struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type Manifest struct {
	ManifestVersion    int               `json:"manifest_version"`
	ID                 string            `json:"id"`
	Kind               string            `json:"kind"`
	Name               string            `json:"name"`
	Version            string            `json:"version"`
	PluginAPI          int               `json:"plugin_api"`
	Entry              map[string]string `json:"entry"`
	SHA256             map[string]string `json:"sha256"`
	CredentialSchema   string            `json:"credential_schema"`
	CredentialRequires []string          `json:"credential_requires"`
	CredentialOptional []string          `json:"credential_optional"`
	Reauth             *ManifestReauth   `json:"reauth,omitempty"`
	NetworkHosts       []string          `json:"network_hosts"`
	Capabilities       []string          `json:"capabilities"`
	Timeouts           struct {
		RunSeconds int `json:"run_seconds"`
	} `json:"timeouts"`
	Description string         `json:"description"`
	Tasks       *ManifestTasks `json:"tasks,omitempty"`
}

type ManifestReauth struct {
	CompatibleFrom []string              `json:"compatible_from,omitempty"`
	AutoMigrate    []ManifestAutoMigrate `json:"auto_migrate,omitempty"`
}

type ManifestAutoMigrate struct {
	From   string `json:"from"`
	Reason string `json:"reason"`
}

type Job struct {
	Kind  string `json:"kind"`
	Scope string `json:"scope"`
}

type Account struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"display_name"`
	UID         string `json:"uid"`
	STUID       string `json:"stuid"`
	MID         string `json:"mid"`
}

type Limits struct {
	DeadlineUnix         int64 `json:"deadline_unix"`
	MaxCapabilityCalls   int   `json:"max_capability_calls"`
	MaxLogBytes          int   `json:"max_log_bytes"`
	MaxMessageBytes      int   `json:"max_message_bytes"`
	MaxStdoutBytes       int   `json:"max_stdout_bytes"`
	MaxHTTPResponseBytes int   `json:"max_http_response_bytes"`
}

type Meta struct {
	RunID   int64  `json:"run_id"`
	Trigger string `json:"trigger"`
	Host    struct {
		Version string `json:"version"`
		API     int    `json:"api"`
	} `json:"host"`
	Plugin struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
	} `json:"plugin"`
}

// InteractionInput 是宿主下发给插件的人机协作恢复指令。
// kind 目前仅定义 "geetest_recovery"；phase=1 表示重试签到并按需创建挑战，
// phase=2 表示使用用户提交的验证结果完成服务端校验并重试签到。
type InteractionInput struct {
	Kind       string         `json:"kind"`
	Phase      int            `json:"phase"`
	Challenge  map[string]any `json:"challenge,omitempty"`
	Resolution map[string]any `json:"resolution,omitempty"`
}

// InteractionOutput 是插件在 phase=1 探测到验证码后交回的新鲜挑战材料。
// kind 目前仅定义 "geetest"；challenge 为 v3 {gt,challenge,new_captcha}
// 或 v4 {captcha_id,risk_type} 的原始键值，宿主不解释其语义。
type InteractionOutput struct {
	Kind      string         `json:"kind"`
	Version   string         `json:"version"`
	Challenge map[string]any `json:"challenge"`
}

type RunMessage struct {
	Type        string            `json:"type"`
	PluginAPI   int               `json:"plugin_api"`
	Job         Job               `json:"job"`
	Account     Account           `json:"account"`
	SecretRefs  []string          `json:"secret_refs"`
	Device      map[string]any    `json:"device"`
	TaskConfig  map[string]any    `json:"task_config"`
	Profile     json.RawMessage   `json:"profile"`
	Limits      Limits            `json:"limits"`
	Meta        Meta              `json:"meta"`
	Interaction *InteractionInput `json:"interaction,omitempty"`
}

type HTTPJSONParams struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	TimeoutMS int               `json:"timeout_ms,omitempty"`
}

type CapabilityRequest struct {
	Type       string         `json:"type"`
	ID         int            `json:"id"`
	Capability string         `json:"capability"`
	Params     HTTPJSONParams `json:"params"`
}

type CapabilityError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type HTTPJSONResult struct {
	Status    int                 `json:"status"`
	Headers   map[string][]string `json:"headers"`
	BodyText  string              `json:"body_text"`
	Truncated bool                `json:"truncated"`
}

type CapabilityResponse struct {
	Type   string           `json:"type"`
	ID     int              `json:"id"`
	OK     bool             `json:"ok"`
	Result *HTTPJSONResult  `json:"result,omitempty"`
	Error  *CapabilityError `json:"error,omitempty"`
}

type LogMessage struct {
	Type    string `json:"type"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type TaskResult struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	ReasonCode string `json:"reason_code,omitempty"`
}

type ResultMessage struct {
	Type          string             `json:"type"`
	Status        string             `json:"status"`
	Tasks         []TaskResult       `json:"tasks"`
	Logs          []string           `json:"logs,omitempty"`
	DeviceUpdates map[string]any     `json:"device_updates"`
	Interaction   *InteractionOutput `json:"interaction,omitempty"`
	// WriteEvidence 只在人机协作恢复成功时有意义：
	// write_accepted（写请求被接受）或 write_confirmed（readback 确认）。
	WriteEvidence string `json:"write_evidence,omitempty"`
}
