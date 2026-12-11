package pluginapi

import "testing"

func TestRuntimeLimitsFromEnv(t *testing.T) {
	t.Setenv(EnvMaxMessageBytes, "8388608")
	t.Setenv(EnvMaxStdoutBytes, "2097152")
	t.Setenv(EnvMaxHTTPResponseBytes, "1048576")
	t.Setenv(EnvMaxCapabilityCalls, "123")
	t.Setenv(EnvMaxLogBytes, "32768")
	t.Setenv(EnvRunSecondsCap, "600")
	limits := RuntimeLimitsFromEnv()
	if limits.MaxMessageBytes != 8388608 || limits.MaxStdoutBytes != 2097152 || limits.MaxHTTPResponseBytes != 1048576 || limits.MaxCapabilityCalls != 123 || limits.MaxLogBytes != 32768 || limits.RunSecondsCap != 600 {
		t.Fatalf("unexpected limits: %+v", limits)
	}
	if err := ValidateRuntimeLimits(limits); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRuntimeLimitsRejectsCapabilityCallsAboveHardCap(t *testing.T) {
	limits := DefaultRuntimeLimits()
	limits.MaxCapabilityCalls = DefaultMaxCapabilityCalls + 1
	if err := ValidateRuntimeLimits(limits); err == nil {
		t.Fatal("capability calls above hard cap should be rejected")
	}
}

func TestValidateRuntimeLimitsRejectsRunCapAboveHardCap(t *testing.T) {
	limits := DefaultRuntimeLimits()
	limits.RunSecondsCap = HostRunSecondsHardCap + 1
	if err := ValidateRuntimeLimits(limits); err == nil {
		t.Fatal("run cap above hard cap should be rejected")
	}
}

func TestValidateRuntimeLimitsRequiresResponseToFitFrame(t *testing.T) {
	limits := DefaultRuntimeLimits()
	limits.MaxMessageBytes = 2*1024*1024 + 256*1024 - 1
	limits.MaxStdoutBytes = 1024
	limits.MaxHTTPResponseBytes = 1024 * 1024
	if err := ValidateRuntimeLimits(limits); err == nil {
		t.Fatal("response/frame mismatch should be rejected")
	}
	limits.MaxMessageBytes++
	if err := ValidateRuntimeLimits(limits); err != nil {
		t.Fatalf("boundary limits should pass: %v", err)
	}
}
