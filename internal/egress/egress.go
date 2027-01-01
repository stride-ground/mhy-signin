package egress

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ScopeNone = "none"

	GroupTypeSystem = "system"
	GroupTypeDirect = "direct"
	GroupTypeProxy  = "proxy"

	ModeLegacy      = "legacy"
	ModeEgressGapV1 = "egress_gap_v1"

	MaxGroupSize = 9
)

func NormalizeGroupLabel(raw string) (string, error) {
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("出口组标签不能包含控制字符")
		}
	}
	normalized := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(normalized) > 80 {
		return "", fmt.Errorf("出口组标签不能超过 80 个字符")
	}
	return normalized, nil
}

func NormalizeHostForFingerprint(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	bracketed := strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]")
	if bracketed {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}
	host = strings.TrimSuffix(host, ".")
	return host
}

func EndpointFingerprint(scheme, host string, port int, username string) string {
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "socks5h" {
		scheme = "socks5"
	}
	host = NormalizeHostForFingerprint(host)
	username = strings.ToLower(username)
	if username != "" {
		return fmt.Sprintf("%s://%s@%s:%d", scheme, username, host, port)
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func hmacHex(salt, input string) string {
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte(input))
	return hex.EncodeToString(mac.Sum(nil))
}

func OpaqueGroupKey(prefix, input, salt string) string {
	return prefix + ":" + hmacHex(salt, input)[:16]
}

func FixedGroupKey(groupType string) string {
	return groupType
}

func ProxyGroupKey(label, scheme, host string, port int, username, salt string) (string, string, error) {
	normalizedLabel, err := NormalizeGroupLabel(label)
	if err != nil {
		return "", "", err
	}
	if normalizedLabel != "" {
		return OpaqueGroupKey("label", strings.ToLower(normalizedLabel), salt), normalizedLabel, nil
	}
	return OpaqueGroupKey("endpoint", EndpointFingerprint(scheme, host, port, username), salt), "", nil
}

func DeterministicInt(seed, input string, min, max int) int {
	if max <= min {
		return min
	}
	mac := hmac.New(sha256.New, []byte(seed))
	_, _ = mac.Write([]byte(input))
	digest := mac.Sum(nil)
	var v uint64
	for _, b := range digest[:8] {
		v = v<<8 | uint64(b)
	}
	return min + int(v%uint64(max-min+1))
}

func DeterministicOrderKey(seed, input string) string {
	return hmacHex(seed, input)
}
