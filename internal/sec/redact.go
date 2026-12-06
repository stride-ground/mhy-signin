package sec

import "strings"

const Redacted = "[redacted]"

func RedactText(text string, secrets ...string) string {
	if text == "" {
		return ""
	}
	vals := append([]string(nil), secrets...)
	for i := 0; i < len(vals); i++ {
		for j := i + 1; j < len(vals); j++ {
			if len(vals[j]) > len(vals[i]) {
				vals[i], vals[j] = vals[j], vals[i]
			}
		}
	}
	out := text
	for _, v := range vals {
		if v != "" {
			out = strings.ReplaceAll(out, v, Redacted)
		}
	}
	return out
}

func MaskIdentifier(value string, visible int) string {
	if value == "" {
		return ""
	}
	if visible <= 0 {
		visible = 4
	}
	r := []rune(value)
	if len(r) <= visible {
		return strings.Repeat("*", len(r))
	}
	return strings.Repeat("*", len(r)-visible) + string(r[len(r)-visible:])
}
