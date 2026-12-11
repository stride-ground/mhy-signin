package runner

import (
	"strings"
	"testing"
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
