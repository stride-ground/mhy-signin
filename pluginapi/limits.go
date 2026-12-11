package pluginapi

import (
	"fmt"
	"os"
	"strconv"
)

const (
	EnvMaxMessageBytes      = "MHY_PLUGIN_MAX_MESSAGE_BYTES"
	EnvMaxStdoutBytes       = "MHY_PLUGIN_STDOUT_BYTES"
	EnvMaxHTTPResponseBytes = "MHY_PLUGIN_HTTP_RESPONSE_BYTES"
	EnvMaxCapabilityCalls   = "MHY_PLUGIN_MAX_CAPABILITY_CALLS"
	EnvMaxLogBytes          = "MHY_PLUGIN_MAX_LOG_BYTES"
	EnvRunSecondsCap        = "MHY_PLUGIN_RUN_SECONDS_CAP"
)

// RuntimeLimits are the effective resource limits for one host/plugin pair.
// They are deployment configuration, not protocol-version constants.
type RuntimeLimits struct {
	MaxMessageBytes      int `json:"max_message_bytes"`
	MaxStdoutBytes       int `json:"max_stdout_bytes"`
	MaxHTTPResponseBytes int `json:"max_http_response_bytes"`
	MaxCapabilityCalls   int `json:"max_capability_calls"`
	MaxLogBytes          int `json:"max_log_bytes"`
	RunSecondsCap        int `json:"run_seconds_cap"`
}

func DefaultRuntimeLimits() RuntimeLimits {
	return RuntimeLimits{MaxMessageBytes: DefaultMaxMessageBytes, MaxStdoutBytes: DefaultMaxStdoutBytes, MaxHTTPResponseBytes: DefaultMaxHTTPResponseBytes, MaxCapabilityCalls: DefaultMaxCapabilityCalls, MaxLogBytes: DefaultMaxLogBytes, RunSecondsCap: DefaultRunSecondsCap}
}

func NormalizeRuntimeLimits(l RuntimeLimits) RuntimeLimits {
	defaults := DefaultRuntimeLimits()
	if l.MaxMessageBytes <= 0 {
		l.MaxMessageBytes = defaults.MaxMessageBytes
	}
	if l.MaxStdoutBytes <= 0 {
		l.MaxStdoutBytes = defaults.MaxStdoutBytes
	}
	if l.MaxHTTPResponseBytes <= 0 {
		l.MaxHTTPResponseBytes = defaults.MaxHTTPResponseBytes
	}
	if l.MaxCapabilityCalls <= 0 {
		l.MaxCapabilityCalls = defaults.MaxCapabilityCalls
	}
	if l.MaxLogBytes <= 0 {
		l.MaxLogBytes = defaults.MaxLogBytes
	}
	if l.RunSecondsCap <= 0 {
		l.RunSecondsCap = defaults.RunSecondsCap
	}
	return l
}

func ValidateRuntimeLimits(l RuntimeLimits) error {
	if l.MaxMessageBytes <= 0 {
		return fmt.Errorf("max message bytes must be positive")
	}
	if l.MaxStdoutBytes <= 0 {
		return fmt.Errorf("max stdout bytes must be positive")
	}
	if l.MaxHTTPResponseBytes <= 0 {
		return fmt.Errorf("max HTTP response bytes must be positive")
	}
	if l.MaxCapabilityCalls <= 0 || l.MaxCapabilityCalls > DefaultMaxCapabilityCalls {
		return fmt.Errorf("max capability calls must be between 1 and %d", DefaultMaxCapabilityCalls)
	}
	if l.MaxLogBytes <= 0 {
		return fmt.Errorf("max log bytes must be positive")
	}
	if l.RunSecondsCap <= 0 || l.RunSecondsCap > HostRunSecondsHardCap {
		return fmt.Errorf("run seconds cap must be between 1 and %d", HostRunSecondsHardCap)
	}
	// body_text is embedded into an outer JSON string. For valid JSON upstream
	// payloads, quotes/backslashes can at most double the byte count; reserve a
	// further 256 KiB for headers and envelope overhead. Within this validated
	// configuration the transport must carry the full response, not truncate it.
	required := int64(l.MaxHTTPResponseBytes)*2 + 256*1024
	if int64(l.MaxMessageBytes) < required {
		return fmt.Errorf("max message bytes (%d) must be at least 2*max HTTP response bytes + 256KiB (%d)", l.MaxMessageBytes, required)
	}
	return nil
}

func positiveIntEnv(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func RuntimeLimitsFromEnv() RuntimeLimits {
	defaults := DefaultRuntimeLimits()
	return NormalizeRuntimeLimits(RuntimeLimits{
		MaxMessageBytes:      positiveIntEnv(EnvMaxMessageBytes, defaults.MaxMessageBytes),
		MaxStdoutBytes:       positiveIntEnv(EnvMaxStdoutBytes, defaults.MaxStdoutBytes),
		MaxHTTPResponseBytes: positiveIntEnv(EnvMaxHTTPResponseBytes, defaults.MaxHTTPResponseBytes),
		MaxCapabilityCalls:   positiveIntEnv(EnvMaxCapabilityCalls, defaults.MaxCapabilityCalls),
		MaxLogBytes:          positiveIntEnv(EnvMaxLogBytes, defaults.MaxLogBytes),
		RunSecondsCap:        positiveIntEnv(EnvRunSecondsCap, defaults.RunSecondsCap),
	})
}
