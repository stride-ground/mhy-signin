package store

type WebUser struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	Enabled      bool   `json:"enabled"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	LastLoginAt  string `json:"last_login_at"`
	ArchivedAt   string `json:"archived_at"`
}

type Account struct {
	ID                        int64
	DisplayName               string
	CreatedBy                 string
	Enabled                   bool
	UID                       string
	STUID                     string
	MID                       string
	CNCookieEnc               string
	STokenEnc                 string
	OSCookieEnc               string
	CloudTokensEncJSON        string
	CloudTokenKeys            string
	DeviceJSON                string
	TaskConfigJSON            string
	CredentialSchema          string
	ReauthRequired            bool
	NotifyEmailEnabled        bool
	NotifyEmail               string
	NotifyOnFailure           bool
	NotifyOnCaptcha           bool
	NotifyOnCredentialExpired bool
	NotifyOnSuccess           bool
	CreatedAt                 string
	UpdatedAt                 string
	LastLoginAt               string
	LastRunAt                 string
	LastStatus                string
	LastErrorType             string
}

type RunRecord struct {
	ID               int64
	AccountID        int64
	Status           string
	SummaryJSON      string
	ErrorType        string
	ErrorMessageSafe string
	OutputTailSafe   string
	StartedAt        string
	FinishedAt       string
	DurationMS       int
	TriggerType      string
}

type NotificationSettings struct {
	SMTPHost                       string
	SMTPPort                       int
	SMTPUsername                   string
	SMTPPasswordEnc                string
	SMTPUseTLS                     bool
	SMTPFrom                       string
	AdminNotifyEnabled             bool
	AdminNotifyEmail               string
	AdminNotifyOnFailure           bool
	AdminNotifyOnCaptcha           bool
	AdminNotifyOnCredentialExpired bool
	AdminNotifyDigest              bool
	RateLimitMinutes               int
	PublicBaseURL                  string
	UpdatedAt                      string
}

type SchedulerSettings struct {
	EgressGapExperimentEnabled bool
	UpdatedAt                  string
}

type LoginSession struct {
	ID                 int64
	Flow               string
	Ticket             string
	Status             string
	QRURL              string
	DeviceID           string
	CredentialsEncJSON string
	DisplayName        string
	CreatedBy          string
	BindAccountID      int64
	ResultAccountID    int64
	ErrorMessageSafe   string
	CreatedAt          string
	ExpiresAt          string
}

type AuditLog struct {
	ID                   int64  `json:"id"`
	Actor                string `json:"actor"`
	Action               string `json:"action"`
	TargetType           string `json:"target_type"`
	TargetID             string `json:"target_id"`
	IP                   string `json:"ip"`
	CreatedAt            string `json:"created_at"`
	DetailJSONSafe       string `json:"detail"`
	DetailJSONPrivileged string `json:"detail_privileged"`
}

type NotificationEvent struct {
	ID                 int64  `json:"id"`
	AccountID          int64  `json:"account_id"`
	AccountDisplayName string `json:"account_display_name,omitempty"`
	EventType          string `json:"event_type"`
	Recipient          string `json:"recipient"`
	Status             string `json:"status"`
	ErrorMessageSafe   string `json:"error_message_safe"`
	Subject            string `json:"-"`
	Body               string `json:"-"`
	NotBefore          string `json:"not_before"`
	ProcessedAt        string `json:"processed_at"`
	CreatedAt          string `json:"created_at"`
}

type ScheduleJob struct {
	ID                   int64  `json:"id"`
	JobDate              string `json:"job_date"`
	Wave                 string `json:"wave"`
	AccountID            int64  `json:"account_id"`
	DisplayName          string `json:"display_name,omitempty"`
	SlotIndex            int    `json:"slot_index"`
	SlotValid            bool   `json:"-"`
	ScheduledAt          string `json:"scheduled_at"`
	Status               string `json:"status"`
	RunID                int64  `json:"run_id"`
	ParentJobID          int64  `json:"parent_job_id"`
	ResultStatus         string `json:"result_status"`
	ResultErrorType      string `json:"result_error_type"`
	ScheduleMode         string `json:"schedule_mode"`
	EgressGroupType      string `json:"egress_group_type"`
	EgressGroupKey       string `json:"egress_group_key"`
	EgressScope          string `json:"egress_scope"`
	EgressGroupPosition  int    `json:"egress_group_position"`
	EgressGapMinutes     int    `json:"egress_gap_minutes"`
	EgressJitterSeconds  int    `json:"egress_jitter_seconds"`
	EgressCensoredReason string `json:"egress_censored_reason"`
	CreatedAt            string `json:"created_at"`
	UpdatedAt            string `json:"updated_at"`
}

type LogAccessToken struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	TokenHash    string   `json:"-"`
	TokenPrefix  string   `json:"token_prefix"`
	CreatedBy    string   `json:"created_by"`
	CreatedAt    string   `json:"created_at"`
	ExpiresAt    string   `json:"expires_at"`
	UsageLimit   int      `json:"usage_limit"`
	UseCount     int      `json:"use_count"`
	LastUsedAt   string   `json:"last_used_at"`
	LastUsedIP   string   `json:"last_used_ip"`
	RevokedAt    string   `json:"revoked_at"`
	LogTypes     []string `json:"log_types"`
	LogTypesJSON string   `json:"-"`
	DateFrom     string   `json:"date_from"`
	DateTo       string   `json:"date_to"`
}

type AgentAnnouncement struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type PluginSelection struct {
	ID        int64
	Scope     string
	Kind      string
	AccountID int64
	PluginID  string
	Version   string
	SHA256    string
	Operator  string
	CreatedAt string
	UpdatedAt string
}

type RunPluginDebug struct {
	ID             int64
	RunID          int64
	Kind           string
	PluginID       string
	Version        string
	SHA256         string
	Status         string
	RuntimeError   string
	TranscriptJSON string
	StderrSafe     string
	CreatedAt      string
}

type Proxy struct {
	ID                int64
	Name              string
	Scheme            string
	Host              string
	Port              int
	Username          string
	PasswordEnc       string
	EgressGroupLabel  string
	Enabled           bool
	LastTestAt        string
	LastTestOK        bool
	LastTestErrorSafe string
	CreatedBy         string
	CreatedAt         string
	UpdatedAt         string
}

type AccountProxyAssignment struct {
	ID            int64
	AccountID     int64
	Kind          string
	Mode          string
	ProxyID       int64
	FailurePolicy string
	CreatedAt     string
	UpdatedAt     string
}

type CaptchaRecovery struct {
	ID                   int64
	AccountID            int64
	OriginRunID          int64
	Kind                 string
	State                string
	ExecState            string
	BootstrapTokenHash   string
	BootstrapExpiresAt   string
	BootstrapExchangedAt string
	BootstrapAttempts    int
	ResendCount          int
	NotificationEventID  int64
	SessionTokenHash     string
	SessionExpiresAt     string
	SessionCSRFHash      string
	ChallengeVersion     string
	ChallengePayload     string
	ChallengeCreatedAt   string
	ChallengeRefreshes   int
	ResolutionPayload    string
	Phase1RunID          int64
	Phase2RunID          int64
	ResultStatus         string
	ResultDetailSafe     string
	CreatedAt            string
	UpdatedAt            string
}
