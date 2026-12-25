// Package bbsutil 提供 BBS 实验插件共用的纯无状态工具：DS 签名、uuid 派生、
// JSON 解析、挑战检测、任务结果辅助、账号→机型映射、fp 响应校验。
// 本包不包含任何流程编排或请求构造逻辑——那些是各插件自己的实现。
package bbsutil

import (
	"crypto/md5"
	crand "crypto/rand"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------------- DS 签名 ----------------

func Md5hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func DSApp(timestamp, nonce, salt string) string {
	c := Md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s", salt, timestamp, nonce))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func DSX6(timestamp, nonce, query, body, salt string) string {
	c := Md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=%s", salt, timestamp, nonce, body, query))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func NowNonce() (string, string) {
	return fmt.Sprint(time.Now().Unix()), fmt.Sprintf("%06x", mrand.Intn(0xffffff))
}

// ---------------- uuid 派生（复刻 Python uuid 语义） ----------------

// UUIDNamespaceURL 是 RFC 4122 的 URL 命名空间。
var UUIDNamespaceURL = [16]byte{0x6b, 0xa7, 0xb8, 0x11, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}

func formatUUID(b []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func UUID4() string {
	b := make([]byte, 16)
	if _, err := crand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUID(b)
}

// UUID5 复刻 Python uuid.uuid5：SHA-1(namespace + name)，version/variant 置位，连字符形态。
func UUID5(namespace [16]byte, name string) string {
	h := sha1.New()
	h.Write(namespace[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)[:16]
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return formatUUID(sum)
}

// UUID5Hex 等价 Python uuid.uuid5(...).hex（无连字符小写）。
func UUID5Hex(namespace [16]byte, name string) string {
	h := sha1.New()
	h.Write(namespace[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)[:16]
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return hex.EncodeToString(sum)
}

func RandomHex(n int) string {
	b := make([]byte, (n+1)/2)
	if _, err := crand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)[:n]
}

// ---------------- JSON 解析 ----------------

func Retcode(j map[string]any) int            { f, _ := j["retcode"].(float64); return int(f) }
func Message(j map[string]any) string         { s, _ := j["message"].(string); return s }
func DataMap(j map[string]any) map[string]any { d, _ := j["data"].(map[string]any); return d }
func Num(v any) float64                       { f, _ := v.(float64); return f }
func Boolval(v any) bool                      { b, _ := v.(bool); return b }

func Nested(m map[string]any, keys ...string) map[string]any {
	cur := m
	for _, k := range keys {
		next, _ := cur[k].(map[string]any)
		if next == nil {
			return map[string]any{}
		}
		cur = next
	}
	return cur
}

func BoolValue(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}

func IntList(m map[string]any, key string) []int {
	arr, _ := m[key].([]any)
	out := []int{}
	for _, v := range arr {
		if f, ok := v.(float64); ok {
			out = append(out, int(f))
		}
	}
	return out
}

func JSONBody(v any) string { b, _ := json.Marshal(v); return string(b) }

func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// ---------------- 秘密引用与设备辅助 ----------------

func HasSecret(refs []string, name string) bool {
	for _, ref := range refs {
		if ref == name {
			return true
		}
	}
	return false
}

func SecretRef(refs []string, name string) string {
	if HasSecret(refs, name) {
		return "{{$secret:" + name + "}}"
	}
	return ""
}

func DeviceString(device map[string]any, key string) string { s, _ := device[key].(string); return s }

func CopyDevice(device map[string]any) map[string]any {
	out := make(map[string]any, len(device)+4)
	for k, v := range device {
		out[k] = v
	}
	return out
}

// ---------------- 挑战/风控检测（协议谓词） ----------------

func HasAigis(headers map[string][]string) bool {
	for key, values := range headers {
		if strings.EqualFold(key, "x-rpc-aigis") && len(values) > 0 {
			return true
		}
	}
	return false
}

func Truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0" && strings.ToLower(x) != "false"
	default:
		return false
	}
}

func ChallengeJSON(j map[string]any) bool {
	if Retcode(j) == 1034 {
		return true
	}
	for _, obj := range []map[string]any{j, DataMap(j)} {
		for _, key := range []string{"gt", "challenge", "captcha", "aigis", "is_risk", "gt_result"} {
			if Truthy(obj[key]) {
				return true
			}
		}
		if Truthy(obj["risk_code"]) {
			return true
		}
		if success, ok := obj["success"].(float64); ok && success == 1 {
			return true
		}
	}
	return false
}

func LimitedOrChallenged(status int, headers map[string][]string, j map[string]any) bool {
	return status == 403 || status == 429 || HasAigis(headers) || ChallengeJSON(j)
}

// ---------------- 任务结果辅助 ----------------

func TaskStatusRank(status string) int {
	switch status {
	case "reauth_required", "credential_expired":
		return 4
	case "captcha":
		return 3
	case "failed":
		return 2
	case "partial":
		return 1
	default:
		return 0
	}
}

func AddReason(reason string, existing string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return existing
	}
	for _, part := range strings.Split(existing, "；") {
		if part == reason {
			return existing
		}
	}
	if existing != "" {
		return existing + "；" + reason
	}
	return reason
}

// ---------------- 设备档案纯函数 ----------------

// DevicePreset 是机型库条目。Source 记录数据出处（当前全部为 miyoqian，
// 以后可并入其他来源），插件决定从全局池还是指定来源抽取。
type DevicePreset struct {
	Source    string `json:"source"`
	Label     string `json:"label"`
	Brand     string `json:"brand"`
	Model     string `json:"model"`
	OSVersion string `json:"os_version"`
	Board     string `json:"board"`
}

//go:embed devicepresets.json
var devicePresetsJSON []byte

// DevicePresets 返回机型库条目。source 为空串时返回全局池（全部来源），
// 否则只返回该来源的条目。返回副本，调用方修改不影响库。
func DevicePresets(source string) []DevicePreset {
	var lib struct {
		Presets []DevicePreset `json:"presets"`
	}
	if err := json.Unmarshal(devicePresetsJSON, &lib); err != nil {
		return nil
	}
	out := make([]DevicePreset, 0, len(lib.Presets))
	for _, p := range lib.Presets {
		if source == "" || p.Source == source {
			out = append(out, p)
		}
	}
	return out
}

// PresetForAccount 账号→机型稳定映射：account id 取模，同账号永远同机型。
func PresetForAccount(presets []DevicePreset, accountID int64) (DevicePreset, bool) {
	if len(presets) == 0 {
		return DevicePreset{}, false
	}
	idx := accountID % int64(len(presets))
	if idx < 0 {
		idx = -idx
	}
	return presets[idx], true
}

// SDKFor：Android 主版本 ≤12 则 +19，≥13 则 +20。平台版本与 API Level 的稳定映射，属协议知识。
func SDKFor(osVersion string) int {
	major, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(osVersion, ".", 2)[0]))
	if err != nil || major <= 0 {
		return 0
	}
	if major <= 12 {
		return major + 19
	}
	return major + 20
}

func ManufacturerFor(brand string) string {
	if brand == "Redmi" || brand == "POCO" {
		return "Xiaomi"
	}
	return brand
}

// SeedDeviceID：uuid5(NAMESPACE_URL, "android_id:"+deviceID).hex[:16]（Android ID 形态）。
func SeedDeviceID(deviceID string) string {
	return UUID5Hex(UUIDNamespaceURL, "android_id:"+deviceID)[:16]
}

// DeviceOAID：uuid5(NAMESPACE_URL, "oaid:"+deviceID) 全串。
func DeviceOAID(deviceID string) string {
	return UUID5(UUIDNamespaceURL, "oaid:"+deviceID)
}

func TrustedFPSource(source string) bool {
	return source == "server" || source == "imported"
}

var fpPattern = regexp.MustCompile(`^[0-9a-f]{13}$`)

// ValidateFPResponse fp 三重校验谓词：retcode==0 且 data.code=="200" 且 fp 匹配 ^[0-9a-f]{13}$。
// 纯函数、安全边界（防种子回显冒充），不含请求逻辑。
func ValidateFPResponse(j map[string]any) (string, bool) {
	if Retcode(j) != 0 {
		return "", false
	}
	d := DataMap(j)
	code, _ := d["code"].(string)
	if code != "200" {
		if f, ok := d["code"].(float64); !ok || int(f) != 200 {
			return "", false
		}
	}
	fp, _ := d["device_fp"].(string)
	if !fpPattern.MatchString(fp) {
		return "", false
	}
	return fp, true
}
