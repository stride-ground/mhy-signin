package pluginhost

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func interactionResultMessage(mutate func(*pluginapi.ResultMessage)) (map[string]json.RawMessage, *pluginapi.ResultMessage) {
	msg := &pluginapi.ResultMessage{
		Status: "captcha",
		Tasks:  []pluginapi.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "captcha"}},
		Interaction: &pluginapi.InteractionOutput{
			Kind:    "geetest",
			Version: "v3",
			Challenge: map[string]any{
				"gt":          "gt-value",
				"challenge":   "challenge-value",
				"new_captcha": "1",
			},
		},
	}
	if mutate != nil {
		mutate(msg)
	}
	raw := map[string]json.RawMessage{"tasks": json.RawMessage(`[]`)}
	return raw, msg
}

func TestValidateInteractionAcceptsWellFormed(t *testing.T) {
	raw, msg := interactionResultMessage(nil)
	if got := validateResult(raw, msg); got != "" {
		t.Fatalf("well-formed interaction rejected: %s", got)
	}
}

func TestValidateInteractionRejectsBadKind(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Kind = "recaptcha"
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "kind") {
		t.Fatalf("expected kind rejection, got %q", got)
	}
}

func TestValidateInteractionRejectsBadVersion(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Version = "v5"
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "version") {
		t.Fatalf("expected version rejection, got %q", got)
	}
}

func TestValidateInteractionRejectsEmptyChallenge(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Challenge = map[string]any{}
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "challenge") {
		t.Fatalf("expected challenge rejection, got %q", got)
	}
}

func TestValidateInteractionRejectsOversize(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Challenge["padding"] = strings.Repeat("x", pluginapi.MaxInteractionBytes)
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "large") {
		t.Fatalf("expected size rejection, got %q", got)
	}
}

func TestValidateInteractionRejectsNonStringValues(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Challenge["gt"] = 123.0
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "string") {
		t.Fatalf("expected string rejection, got %q", got)
	}
}

func TestValidateInteractionRejectsBadKeys(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction.Challenge["GT-UPPER"] = "x"
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "key") {
		t.Fatalf("expected key rejection, got %q", got)
	}
}

func TestValidateInteractionRequiresCaptchaStatus(t *testing.T) {
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Status = "failed"
		m.Tasks[0].Status = "failed"
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "captcha") {
		t.Fatalf("expected captcha-status rejection, got %q", got)
	}
}

func TestValidateWriteEvidenceValues(t *testing.T) {
	for _, evidence := range []string{"write_accepted", "write_confirmed", ""} {
		raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
			m.Interaction = nil
			m.Status = "success"
			m.Tasks[0].Status = "success"
			m.WriteEvidence = evidence
		})
		if got := validateResult(raw, msg); got != "" {
			t.Fatalf("evidence %q rejected: %s", evidence, got)
		}
	}
	raw, msg := interactionResultMessage(func(m *pluginapi.ResultMessage) {
		m.Interaction = nil
		m.WriteEvidence = "write_maybe"
	})
	if got := validateResult(raw, msg); !strings.Contains(got, "write_evidence") {
		t.Fatalf("expected write_evidence rejection, got %q", got)
	}
}
