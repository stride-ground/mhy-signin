package pluginhost

import (
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func TestEvaluateCredentialCompatibilityTiers(t *testing.T) {
	manifest := pluginapi.Manifest{CredentialSchema: "mhy.appbbs.v3", CredentialRequires: []string{"cn_cookie", "device"}}
	manifest.Reauth = &pluginapi.ManifestReauth{
		CompatibleFrom: []string{"mhy.appbbs.v2"},
		AutoMigrate:    []pluginapi.ManifestAutoMigrate{{From: "mhy.appbbs.v1", Reason: "test"}},
	}
	facts := CredentialFacts{Schema: "mhy.appbbs.v2", HasCNCookie: true, DeviceJSON: `{"id":""}`}
	if tier, missing := EvaluateCredentialCompatibility(manifest, facts); tier != PreflightSeamless || len(missing) != 0 {
		t.Fatalf("seamless tier=%s missing=%v", tier, missing)
	}
	facts.Schema = "mhy.appbbs.v1"
	if tier, _ := EvaluateCredentialCompatibility(manifest, facts); tier != PreflightAutoMigrate {
		t.Fatalf("auto tier=%s", tier)
	}
	facts.Schema = "unknown"
	if tier, _ := EvaluateCredentialCompatibility(manifest, facts); tier != PreflightReauthRequired {
		t.Fatalf("reauth tier=%s", tier)
	}
	facts.Schema = "mhy.appbbs.v2"
	facts.HasCNCookie = false
	tier, missing := EvaluateCredentialCompatibility(manifest, facts)
	if tier != PreflightReauthRequired || len(missing) != 1 || missing[0] != "cn_cookie" {
		t.Fatalf("missing tier=%s missing=%v", tier, missing)
	}
}

func TestEvaluateDeviceIDMayBeEmpty(t *testing.T) {
	tier, missing := EvaluateCredentialCompatibility(BuiltinBBSManifest(), CredentialFacts{Schema: "mhy.appbbs.v2", HasCNCookie: true, DeviceJSON: `{"id":"","fp":""}`})
	if tier != PreflightSeamless || len(missing) != 0 {
		t.Fatalf("tier=%s missing=%v", tier, missing)
	}
}
