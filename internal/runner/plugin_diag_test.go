package runner

import (
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func TestRedactSecretsTextMasksSecretValues(t *testing.T) {
	secret := "ltuid=123; cookie_token=secretvalue"
	secrets := map[string]string{"cn_cookie": secret}
	text := redactSecretsText("plugin stderr: "+secret+" leaked here", secrets)
	if strings.Contains(text, "secretvalue") {
		t.Fatalf("secret not redacted: %q", text)
	}
	if !strings.Contains(text, "plugin stderr:") {
		t.Fatalf("non-secret content lost: %q", text)
	}
}

func TestPluginRedactionIncludesNetworkAndResolutionValues(t *testing.T) {
	input := signin.ModuleInput{
		Redaction: []string{"proxy-user", "proxy%40secret", ""},
		Interaction: &pluginapi.InteractionInput{Resolution: map[string]any{
			"geetest_validate": "validate-secret",
		}},
	}
	redaction := pluginRedaction(input, map[string]string{"stoken": "stoken-secret"})
	joined := redaction["network_0"] + "\n" + redaction["network_1"] + "\n" + redaction["resolution_geetest_validate"] + "\n" + redaction["stoken"]
	for _, want := range []string{"proxy-user", "proxy%40secret", "validate-secret", "stoken-secret"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("plugin redaction missing %q: %#v", want, redaction)
		}
	}
	if _, exists := redaction["network_2"]; exists {
		t.Fatalf("empty network redaction entries should not be materialized: %#v", redaction)
	}
	transcript := pluginhost.DebugTranscript([]map[string]any{{"error": "proxy-user proxy%40secret validate-secret stoken-secret"}}, redaction)
	for _, forbidden := range []string{"proxy-user", "proxy%40secret", "validate-secret", "stoken-secret"} {
		if strings.Contains(transcript, forbidden) {
			t.Fatalf("debug transcript leaked %q: %s", forbidden, transcript)
		}
	}
}
