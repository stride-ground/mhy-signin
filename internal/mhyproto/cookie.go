package mhyproto

import (
	"sort"
	"strings"
)

var CookieOrder = []string{
	"ltoken", "ltuid", "account_id", "cookie_token", "login_ticket",
	"ltoken_v2", "ltuid_v2", "ltmid_v2", "cookie_token_v2", "account_id_v2", "account_mid_v2",
}

var v2ToV1 = [][2]string{
	{"ltoken_v2", "ltoken"},
	{"ltuid_v2", "ltuid"},
	{"account_id_v2", "account_id"},
	{"cookie_token_v2", "cookie_token"},
}

func SyncCookieAliases(fields map[string]string) bool {
	changed := false
	for _, pair := range v2ToV1 {
		if value := fields[pair[0]]; value != "" && fields[pair[1]] != value {
			fields[pair[1]] = value
			changed = true
		}
	}
	return changed
}

func ParseCookie(cookie string) map[string]string {
	result := map[string]string{}
	for _, segment := range strings.FieldsFunc(cookie, func(r rune) bool { return r == ';' || r == '\r' || r == '\n' }) {
		segment = strings.TrimSpace(segment)
		if segment == "" || !strings.Contains(segment, "=") {
			continue
		}
		parts := strings.SplitN(segment, "=", 2)
		key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if key != "" && value != "" {
			result[key] = value
		}
	}
	return result
}

func FormatCookie(fields map[string]string) string {
	inOrder := map[string]bool{}
	for _, key := range CookieOrder {
		inOrder[key] = true
	}
	ordered := make([]string, 0, len(fields))
	for _, key := range CookieOrder {
		if fields[key] != "" {
			ordered = append(ordered, key)
		}
	}
	// Python dict insertion order is not semantically important for unknown keys in
	// normal operation; sorting keeps Go output deterministic.
	extra := make([]string, 0)
	for key, value := range fields {
		if !inOrder[key] && value != "" {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	ordered = append(ordered, extra...)
	parts := make([]string, 0, len(ordered))
	for _, key := range ordered {
		parts = append(parts, key+"="+fields[key])
	}
	return strings.Join(parts, ";") + ";"
}
