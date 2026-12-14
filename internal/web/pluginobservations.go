package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/stride-ground/mhy-signin/internal/store"
)

const pluginObservationProjectorVersion = 1

const (
	bbsSignInPath        = "/apihub/app/api/signIn"
	bbsSignStatusPath    = "/apihub/api/querySignInStatus"
	bbsMissionsPath      = "/apihub/wapi/getUserMissionsState"
	bbsCreateCaptchaPath = "/misc/api/createVerification"
	mhyGetFpPath         = "/device-fp/api/getFp"
)

type pluginTranscriptPayload struct {
	Entries          []pluginTranscriptEntry `json:"entries"`
	TruncatedEntries bool                    `json:"truncated_entries"`
}

type pluginTranscriptEntry struct {
	Type                   string                    `json:"type"`
	ID                     int                       `json:"id"`
	Level                  string                    `json:"level"`
	Message                string                    `json:"message"`
	Request                *pluginTranscriptRequest  `json:"request"`
	Response               *pluginTranscriptResponse `json:"response"`
	Error                  any                       `json:"error"`
	ResponseTransportError string                    `json:"response_transport_error"`
}

type pluginTranscriptRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

type pluginTranscriptResponse struct {
	Status    int                 `json:"status"`
	Headers   map[string][]string `json:"headers"`
	BodyText  string              `json:"body_text"`
	Truncated bool                `json:"truncated"`
}

type observedCall struct {
	Order           int
	Seq             int
	Method          string
	Host            string
	Path            string
	Query           map[string]string
	Gids            string
	HTTPStatus      int
	HasResponse     bool
	Retcode         int
	HasRetcode      bool
	Message         string
	Truncated       bool
	Aigis           bool
	ErrorKind       string
	ErrorMessage    string
	TransportError  string
	DeviceIDPresent bool
	DeviceIDShape   string
	DeviceFPPresent bool
	Body            map[string]any
	BodyJSON        bool
	IsSigned        bool
	IsSignedSet     bool
}

var credentialAssignmentSecretPattern = regexp.MustCompile(`(?i)\b(cookie_token_v2|cookie_token|cookie|stoken_v2|stoken|ltoken_v2|ltoken|login_ticket|ticket|combo_token|x-rpc-combo_token|x-rpc-combo-token|authorization|proxy_authorization|smtp_password|password|secret_key)(\s*=\s*)([^\s;,&]+)`)
var credentialJSONSecretPattern = regexp.MustCompile(`(?i)("(cookie_token_v2|cookie_token|cookie|stoken_v2|stoken|ltoken_v2|ltoken|login_ticket|ticket|combo_token|x-rpc-combo_token|x-rpc-combo-token|authorization|proxy_authorization|smtp_password|password|secret_key)"\s*:\s*")([^"]*)(")`)
var directSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`mhyla_[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`enc:v1:[A-Za-z0-9+/=._-]+`),
	regexp.MustCompile(`(?:github_pat_|gh[pousr]_)[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
}
var credentialAssignmentTokenPattern = regexp.MustCompile(`(?i)\b([a-z0-9_-]*token)(\s*=\s*)([^\s;,&]+)`)
var credentialJSONTokenPattern = regexp.MustCompile(`(?i)("([a-z0-9_-]*token)"\s*:\s*")([^"]*)(")`)
var identifierAssignmentPattern = regexp.MustCompile(`(?i)\b(ltuid_v2|ltuid|account_mid_v2|account_mid|stuid|mid)(\s*=\s*)[^\s;,&]+`)
var identifierJSONPattern = regexp.MustCompile(`(?i)("(ltuid_v2|ltuid|account_mid_v2|account_mid|stuid|mid)"\s*:\s*")[^"]*(")`)
var secretPlaceholderPattern = regexp.MustCompile(`^\{\{\$secret:[a-z0-9_]+\}\}$`)
var deviceUUIDShapePattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
var hex32ShapePattern = regexp.MustCompile(`(?i)\b[0-9a-f]{32}\b`)
var fp13ShapePattern = regexp.MustCompile(`(?i)\b[0-9a-f]{13}\b`)

func redactCredentialMaterial(text string) string {
	text = credentialAssignmentSecretPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := credentialAssignmentSecretPattern.FindStringSubmatch(match)
		if len(parts) != 4 {
			return "[redacted]"
		}
		if secretPlaceholderPattern.MatchString(parts[3]) {
			return match
		}
		return parts[1] + parts[2] + "[redacted]"
	})
	text = credentialJSONSecretPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := credentialJSONSecretPattern.FindStringSubmatch(match)
		if len(parts) != 5 {
			return "[redacted]"
		}
		if secretPlaceholderPattern.MatchString(parts[3]) {
			return match
		}
		return parts[1] + "[redacted]" + parts[4]
	})
	text = credentialAssignmentTokenPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := credentialAssignmentTokenPattern.FindStringSubmatch(match)
		if len(parts) != 4 {
			return "[redacted]"
		}
		if secretPlaceholderPattern.MatchString(parts[3]) {
			return match
		}
		return parts[1] + parts[2] + "[redacted]"
	})
	text = credentialJSONTokenPattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := credentialJSONTokenPattern.FindStringSubmatch(match)
		if len(parts) != 5 {
			return "[redacted]"
		}
		if secretPlaceholderPattern.MatchString(parts[3]) {
			return match
		}
		return parts[1] + "[redacted]" + parts[4]
	})
	for _, pattern := range directSecretPatterns {
		text = pattern.ReplaceAllString(text, "[redacted]")
	}
	return text
}

func sanitizeObservationText(text string, maxRunes int) string {
	text = redactCredentialMaterial(text)
	text = identifierAssignmentPattern.ReplaceAllString(text, `${1}${2}[redacted]`)
	text = identifierJSONPattern.ReplaceAllString(text, `${1}[redacted]${3}`)
	text = deviceUUIDShapePattern.ReplaceAllString(text, "[device-id-redacted]")
	text = hex32ShapePattern.ReplaceAllString(text, "[hex32-redacted]")
	text = fp13ShapePattern.ReplaceAllString(text, "[fp-redacted]")
	out, _ := truncateRunes(text, maxRunes)
	return out
}

func truncateRunes(text string, maxRunes int) (string, bool) {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text, false
	}
	return string(runes[:maxRunes]) + "…", true
}

func obsMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func obsArray(v any) []any {
	arr, _ := v.([]any)
	return arr
}

func obsNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func obsBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		if b == "true" {
			return true, true
		}
		if b == "false" {
			return false, true
		}
	}
	return false, false
}

func obsScalarString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func decodeBodyMap(text string) (map[string]any, bool) {
	if strings.TrimSpace(text) == "" {
		return nil, false
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, false
	}
	return out, true
}

func hash12(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:12]
}

func lowerRequestHeaders(headers map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range headers {
		out[strings.ToLower(key)] = value
	}
	return out
}

func lowerResponseHeaders(headers map[string][]string) map[string][]string {
	out := map[string][]string{}
	for key, value := range headers {
		out[strings.ToLower(key)] = value
	}
	return out
}

func nonEmptyHeader(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func deviceIDShape(value string) string {
	if value == "" {
		return ""
	}
	if deviceUUIDShapePattern.MatchString(value) {
		return "uuid"
	}
	if hex32ShapePattern.MatchString(value) {
		return "hex32"
	}
	return "other"
}

func parseObservedError(value any) (string, string) {
	switch errValue := value.(type) {
	case nil:
		return "", ""
	case string:
		return "", sanitizeObservationText(errValue, 160)
	case map[string]any:
		kind := stringValue(errValue["kind"])
		message := stringValue(errValue["message"])
		return kind, sanitizeObservationText(message, 160)
	default:
		return "", sanitizeObservationText(fmt.Sprint(errValue), 160)
	}
}

func observeCapabilityCall(order int, entry pluginTranscriptEntry) observedCall {
	out := observedCall{Order: order, Seq: entry.ID, Query: map[string]string{}}
	if entry.Request != nil {
		out.Method = strings.ToUpper(entry.Request.Method)
		if parsed, err := url.Parse(entry.Request.URL); err == nil {
			out.Host = parsed.Host
			out.Path = parsed.Path
			query := parsed.Query()
			for _, key := range []string{"gids", "forum_id"} {
				if value := query.Get(key); value != "" {
					out.Query[key] = value
				}
			}
			out.Gids = query.Get("gids")
		}
		if out.Gids == "" {
			if requestBody, ok := decodeBodyMap(entry.Request.Body); ok {
				out.Gids = obsScalarString(requestBody["gids"])
			}
		}
		headers := lowerRequestHeaders(entry.Request.Headers)
		deviceID := headers["x-rpc-device_id"]
		out.DeviceIDPresent = deviceID != ""
		out.DeviceIDShape = deviceIDShape(deviceID)
		out.DeviceFPPresent = headers["x-rpc-device_fp"] != ""
	}
	if entry.Response != nil {
		out.HasResponse = true
		out.HTTPStatus = entry.Response.Status
		out.Truncated = entry.Response.Truncated
		headers := lowerResponseHeaders(entry.Response.Headers)
		out.Aigis = nonEmptyHeader(headers["x-rpc-aigis"])
		if body, ok := decodeBodyMap(entry.Response.BodyText); ok {
			out.Body = body
			out.BodyJSON = true
			if retcode, ok := obsNumber(body["retcode"]); ok {
				out.Retcode = int(retcode)
				out.HasRetcode = true
			}
			out.Message = sanitizeObservationText(stringValue(body["message"]), 160)
			data := obsMap(body["data"])
			if signed, ok := obsBool(data["is_signed"]); ok {
				out.IsSigned = signed
				out.IsSignedSet = true
			}
		}
	}
	out.ErrorKind, out.ErrorMessage = parseObservedError(entry.Error)
	if entry.ResponseTransportError != "" {
		out.TransportError = sanitizeObservationText(entry.ResponseTransportError, 160)
	}
	return out
}

func challengeFacts(body map[string]any) map[string]any {
	data := obsMap(body["data"])
	container := body
	if len(data) > 0 {
		container = data
	}
	facts := map[string]any{}
	seen := false
	for _, key := range []string{"success", "new_captcha", "offline"} {
		if value, ok := obsNumber(container[key]); ok {
			facts[key] = value
			seen = true
		}
	}
	if riskType := stringValue(container["risk_type"]); riskType != "" {
		facts["risk_type"] = riskType
		seen = true
	} else if _, exists := container["risk_type"]; exists {
		facts["risk_type"] = ""
		seen = true
	}
	for _, key := range []string{"gt", "challenge", "captcha_id"} {
		rawValue, exists := container[key]
		if !exists {
			continue
		}
		value := stringValue(rawValue)
		facts[key+"_present"] = value != ""
		if value != "" {
			facts[key+"_len"] = len(value)
			facts[key+"_sha256_12"] = hash12(value)
		}
		seen = true
	}
	if !seen {
		return nil
	}
	return facts
}

func fpFacts(body map[string]any) map[string]any {
	data := obsMap(body["data"])
	if len(data) == 0 {
		return nil
	}
	facts := map[string]any{}
	if code := obsScalarString(data["code"]); code != "" {
		facts["code"] = code
	}
	if fp := stringValue(data["device_fp"]); fp != "" {
		facts["fp_issued"] = fp13ShapePattern.MatchString(fp)
	} else {
		facts["fp_issued"] = false
	}
	return facts
}

func missionFacts(body map[string]any) map[string]any {
	data := obsMap(body["data"])
	if len(data) == 0 {
		return nil
	}
	facts := map[string]any{}
	if value, ok := obsNumber(data["can_get_points"]); ok {
		facts["can_get_points"] = value
	}
	states := []map[string]any{}
	for _, item := range obsArray(data["states"]) {
		state := obsMap(item)
		entry := map[string]any{}
		if id, ok := obsNumber(state["mission_id"]); ok {
			entry["mission_id"] = int(id)
		}
		if done, ok := obsBool(state["is_get_award"]); ok {
			entry["is_get_award"] = done
		}
		if total, ok := obsNumber(state["total_num"]); ok {
			entry["total_num"] = total
		}
		if len(entry) > 0 {
			states = append(states, entry)
		}
	}
	facts["states"] = states
	return facts
}

func observedCallOut(call observedCall) map[string]any {
	out := map[string]any{
		"seq":                  call.Seq,
		"method":               call.Method,
		"host":                 call.Host,
		"path":                 call.Path,
		"truncated":            call.Truncated,
		"aigis_header_present": call.Aigis,
		"device_id_present":    call.DeviceIDPresent,
		"device_fp_present":    call.DeviceFPPresent,
	}
	if len(call.Query) > 0 {
		out["query"] = call.Query
	}
	if call.HasResponse {
		out["http_status"] = call.HTTPStatus
		out["body_json_valid"] = call.BodyJSON
	}
	if call.HasRetcode {
		out["retcode"] = call.Retcode
	}
	if call.Message != "" {
		out["message"] = call.Message
	}
	if call.DeviceIDShape != "" {
		out["device_id_shape"] = call.DeviceIDShape
	}
	if call.TransportError != "" {
		out["response_transport_error"] = call.TransportError
	}
	if call.ErrorKind != "" || call.ErrorMessage != "" {
		errorOut := map[string]any{}
		if call.ErrorKind != "" {
			errorOut["kind"] = call.ErrorKind
		}
		if call.ErrorMessage != "" {
			errorOut["message"] = call.ErrorMessage
		}
		out["error"] = errorOut
	}
	facts := map[string]any{}
	if call.IsSignedSet {
		facts["is_signed"] = call.IsSigned
	}
	if call.BodyJSON {
		switch call.Path {
		case bbsCreateCaptchaPath:
			if challenge := challengeFacts(call.Body); challenge != nil {
				facts["challenge"] = challenge
			}
		case mhyGetFpPath:
			if fp := fpFacts(call.Body); fp != nil {
				facts["fp"] = fp
			}
		case bbsMissionsPath:
			if missions := missionFacts(call.Body); missions != nil {
				facts["missions"] = missions
			}
		}
	}
	if len(facts) > 0 {
		out["facts"] = facts
	}
	return out
}

func isCaptchaEvidence(call observedCall) bool {
	if call.Path == bbsCreateCaptchaPath {
		return false
	}
	return call.HTTPStatus == 403 || call.HTTPStatus == 429 || call.Aigis || (call.HasRetcode && call.Retcode == 1034)
}

func missionSuggestsSigned(calls []observedCall) bool {
	suggests := false
	for _, call := range calls {
		if call.Path != bbsMissionsPath || !call.BodyJSON || (call.HasRetcode && call.Retcode != 0) {
			continue
		}
		data := obsMap(call.Body["data"])
		if value, ok := obsNumber(data["can_get_points"]); ok && value == 0 {
			suggests = true
		}
		for _, item := range obsArray(data["states"]) {
			state := obsMap(item)
			id, idOK := obsNumber(state["mission_id"])
			done, doneOK := obsBool(state["is_get_award"])
			if idOK && int(id) == 58 && doneOK && done {
				suggests = true
			}
		}
	}
	return suggests
}

type forumEvidence struct {
	Gids              string
	Classification    string
	Confidence        string
	PrecheckSigned    *bool
	ReadbackSigned    *bool
	SigninRetcode     *int
	SigninSeq         int
	WriteAttemptCount int
	Note              string
}

func boolPtr(value bool) *bool { return &value }
func intPtr(value int) *int    { return &value }

func classifyForumEvidence(gids string, signins, queries []observedCall, captchaGlobal, missionSigned bool) forumEvidence {
	out := forumEvidence{Gids: gids, Classification: "unknown", Confidence: "low"}
	if len(signins) == 0 {
		var latestSigned *bool
		for _, query := range queries {
			if query.IsSignedSet {
				latestSigned = boolPtr(query.IsSigned)
			}
		}
		if latestSigned != nil && *latestSigned {
			out.Classification = "already_signed"
			out.Confidence = "high"
			out.PrecheckSigned = latestSigned
			return out
		}
		if captchaGlobal {
			out.Classification = "captcha"
			out.Confidence = "high"
			return out
		}
		if latestSigned != nil && !*latestSigned {
			out.Classification = "no_write_attempt"
			out.Confidence = "medium"
			out.PrecheckSigned = latestSigned
			return out
		}
		if missionSigned {
			out.Classification = "already_signed_inferred"
			out.Confidence = "medium"
			return out
		}
		return out
	}

	firstSign := signins[0]
	lastSign := signins[len(signins)-1]
	out.WriteAttemptCount = len(signins)
	out.SigninSeq = lastSign.Seq
	for _, query := range queries {
		if query.Order < firstSign.Order && query.IsSignedSet {
			out.PrecheckSigned = boolPtr(query.IsSigned)
		}
		if query.Order > lastSign.Order && query.IsSignedSet && out.ReadbackSigned == nil {
			out.ReadbackSigned = boolPtr(query.IsSigned)
		}
	}
	if isCaptchaEvidence(lastSign) {
		out.Classification = "captcha"
		out.Confidence = "high"
		return out
	}
	if !lastSign.HasRetcode {
		out.Classification = "unknown"
		out.Confidence = "low"
		out.Note = "signin response retcode unavailable"
		return out
	}
	out.SigninRetcode = intPtr(lastSign.Retcode)
	switch lastSign.Retcode {
	case 0:
		if out.PrecheckSigned != nil && !*out.PrecheckSigned && out.ReadbackSigned != nil && *out.ReadbackSigned {
			out.Classification = "write_confirmed"
			out.Confidence = "high"
		} else if out.ReadbackSigned != nil && !*out.ReadbackSigned {
			out.Classification = "unknown"
			out.Confidence = "low"
			out.Note = "signIn retcode=0 but readback remained unsigned"
		} else {
			out.Classification = "write_accepted"
			out.Confidence = "medium"
		}
	case 1008:
		out.Classification = "already_signed"
		out.Confidence = "high"
	case -100:
		out.Classification = "credential_expired"
		out.Confidence = "high"
	case 1034:
		out.Classification = "captcha"
		out.Confidence = "high"
	default:
		out.Classification = "write_rejected"
		out.Confidence = "medium"
	}
	return out
}

func forumEvidenceOut(item forumEvidence) map[string]any {
	out := map[string]any{
		"gids":                item.Gids,
		"classification":      item.Classification,
		"confidence":          item.Confidence,
		"write_attempt_count": item.WriteAttemptCount,
	}
	evidence := map[string]any{}
	if item.PrecheckSigned != nil {
		evidence["precheck_is_signed"] = *item.PrecheckSigned
	}
	if item.SigninRetcode != nil {
		evidence["signin_retcode"] = *item.SigninRetcode
	}
	if item.ReadbackSigned != nil {
		evidence["readback_is_signed"] = *item.ReadbackSigned
	}
	if item.SigninSeq != 0 {
		evidence["signin_call_seq"] = item.SigninSeq
	}
	if len(evidence) > 0 {
		out["evidence"] = evidence
	}
	if item.Note != "" {
		out["note"] = item.Note
	}
	return out
}

func confidenceRank(value string) int {
	switch value {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

func confidenceForRank(value int) string {
	if value >= 3 {
		return "high"
	}
	if value == 2 {
		return "medium"
	}
	if value == 1 {
		return "low"
	}
	return "none"
}

func classifySigninEvidence(calls []observedCall, kind string) map[string]any {
	out := map[string]any{"overall": "not_applicable", "confidence": "none", "forums": []map[string]any{}, "write_attempted": false, "captcha_evidence": false}
	if kind != "bbs" {
		return out
	}
	captchaGlobal := false
	writeAttempted := false
	for _, call := range calls {
		if isCaptchaEvidence(call) {
			captchaGlobal = true
		}
		if call.Path == bbsSignInPath {
			writeAttempted = true
		}
	}
	missionSigned := missionSuggestsSigned(calls)
	byGids := map[string]bool{}
	for _, call := range calls {
		if call.Path != bbsSignInPath && call.Path != bbsSignStatusPath {
			continue
		}
		gids := call.Gids
		if gids == "" {
			gids = "unknown"
		}
		byGids[gids] = true
	}
	gidsList := make([]string, 0, len(byGids))
	for gids := range byGids {
		gidsList = append(gidsList, gids)
	}
	sort.Strings(gidsList)
	forums := []forumEvidence{}
	for _, gids := range gidsList {
		signins := []observedCall{}
		queries := []observedCall{}
		for _, call := range calls {
			callGids := call.Gids
			if callGids == "" {
				callGids = "unknown"
			}
			if callGids != gids {
				continue
			}
			if call.Path == bbsSignInPath {
				signins = append(signins, call)
			}
			if call.Path == bbsSignStatusPath {
				queries = append(queries, call)
			}
		}
		forums = append(forums, classifyForumEvidence(gids, signins, queries, captchaGlobal, missionSigned))
	}
	forumOut := []map[string]any{}
	overall := "unknown"
	minConfidence := 1
	if len(forums) == 0 {
		if captchaGlobal {
			overall = "captcha"
			minConfidence = 3
		} else if missionSigned {
			overall = "already_signed_inferred"
			minConfidence = 2
		}
	} else {
		overall = forums[0].Classification
		mixed := false
		minConfidence = confidenceRank(forums[0].Confidence)
		for _, item := range forums {
			if item.Classification != overall {
				mixed = true
			}
			if rank := confidenceRank(item.Confidence); rank < minConfidence {
				minConfidence = rank
			}
			forumOut = append(forumOut, forumEvidenceOut(item))
		}
		if mixed {
			overall = "mixed"
			if minConfidence > 2 {
				minConfidence = 2
			}
		}
	}
	out["overall"] = overall
	out["confidence"] = confidenceForRank(minConfidence)
	out["forums"] = forumOut
	out["write_attempted"] = writeAttempted
	out["captcha_evidence"] = captchaGlobal
	return out
}

func observationLogs(entries []pluginTranscriptEntry) ([]map[string]any, bool) {
	out := []map[string]any{}
	truncated := false
	totalRunes := 0
	for _, entry := range entries {
		if entry.Type != "log" || strings.TrimSpace(entry.Message) == "" {
			continue
		}
		message := sanitizeObservationText(entry.Message, 300)
		messageRunes := len([]rune(message))
		if len(out) >= 80 || totalRunes+messageRunes > 8000 {
			truncated = true
			break
		}
		level := entry.Level
		if level == "" {
			level = "info"
		}
		out = append(out, map[string]any{"level": level, "message": message})
		totalRunes += messageRunes
	}
	return out, truncated
}

func parsePluginTranscript(raw string) (pluginTranscriptPayload, error) {
	var payload pluginTranscriptPayload
	if strings.TrimSpace(raw) == "" {
		return payload, nil
	}
	err := json.Unmarshal([]byte(raw), &payload)
	return payload, err
}

func pluginObservationLogOut(row store.RunPluginDebug) map[string]any {
	out := map[string]any{
		"id":                row.ID,
		"run_id":            row.RunID,
		"kind":              row.Kind,
		"plugin_id":         row.PluginID,
		"version":           row.Version,
		"sha256":            row.SHA256,
		"status":            row.Status,
		"created_at":        row.CreatedAt,
		"projector_version": pluginObservationProjectorVersion,
		"logs":              []map[string]any{},
		"capability_calls":  []map[string]any{},
	}
	payload, err := parsePluginTranscript(row.TranscriptJSON)
	out["transcript"] = map[string]any{
		"present":           strings.TrimSpace(row.TranscriptJSON) != "",
		"parse_error":       err != nil,
		"truncated_entries": payload.TruncatedEntries,
		"entry_count":       len(payload.Entries),
	}
	if err != nil {
		out["signin_evidence"] = map[string]any{"overall": "unknown", "confidence": "none", "forums": []map[string]any{}, "write_attempted": false, "captcha_evidence": false}
		return out
	}
	logs, logsTruncated := observationLogs(payload.Entries)
	out["logs"] = logs
	out["logs_truncated"] = logsTruncated
	calls := []observedCall{}
	callOut := []map[string]any{}
	challengeObservations := []map[string]any{}
	var latestMissions map[string]any
	deviceShapes := map[string]bool{}
	anyDeviceID := false
	anyDeviceFP := false
	for index, entry := range payload.Entries {
		if entry.Type != "capability" {
			continue
		}
		call := observeCapabilityCall(index, entry)
		calls = append(calls, call)
		callOut = append(callOut, observedCallOut(call))
		if call.DeviceIDPresent {
			anyDeviceID = true
		}
		if call.DeviceFPPresent {
			anyDeviceFP = true
		}
		if call.DeviceIDShape != "" {
			deviceShapes[call.DeviceIDShape] = true
		}
		if call.BodyJSON && call.Path == bbsCreateCaptchaPath {
			if facts := challengeFacts(call.Body); facts != nil {
				facts["call_seq"] = call.Seq
				challengeObservations = append(challengeObservations, facts)
			}
		}
		if call.BodyJSON && call.Path == bbsMissionsPath {
			if facts := missionFacts(call.Body); facts != nil {
				facts["call_seq"] = call.Seq
				latestMissions = facts
			}
		}
	}
	out["capability_calls"] = callOut
	out["signin_evidence"] = classifySigninEvidence(calls, row.Kind)
	if len(challengeObservations) > 0 {
		out["challenge_observations"] = challengeObservations
	}
	if latestMissions != nil {
		out["mission_observations"] = latestMissions
	}
	shapes := []string{}
	for shape := range deviceShapes {
		shapes = append(shapes, shape)
	}
	sort.Strings(shapes)
	out["device_observations"] = map[string]any{"device_id_present": anyDeviceID, "device_fp_present": anyDeviceFP, "device_id_shapes": shapes}
	return out
}

func isCredentialTranscriptKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	switch normalized {
	case "cookie", "set_cookie", "authorization", "proxy_authorization", "password", "cookie_token", "cookie_token_v2", "stoken", "stoken_v2", "ltoken", "ltoken_v2", "login_ticket", "ticket", "combo_token", "x_rpc_combo_token", "smtp_password", "secret_key":
		return true
	}
	return normalized == "token" || strings.HasSuffix(normalized, "token")
}

func isCookieCredentialName(name string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	switch normalized {
	case "stoken", "stoken_v2", "ltoken", "ltoken_v2", "cookie_token", "cookie_token_v2", "login_ticket", "ticket", "combo_token", "password":
		return true
	}
	return normalized == "token" || strings.HasSuffix(normalized, "token")
}

func isCookieIdentifierName(name string) bool {
	switch strings.ToLower(name) {
	case "stuid", "mid", "ltuid", "ltuid_v2", "account_mid", "account_mid_v2", "account_id", "device_fp":
		return true
	}
	return false
}

func redactCookieHeaderValue(text string) string {
	if secretPlaceholderPattern.MatchString(text) {
		return text
	}
	parts := strings.Split(text, ";")
	for index, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		pieces := strings.SplitN(trimmed, "=", 2)
		if len(pieces) != 2 {
			parts[index] = "[redacted]"
			continue
		}
		name := strings.TrimSpace(pieces[0])
		value := strings.TrimSpace(pieces[1])
		switch {
		case isCookieCredentialName(name):
			if !secretPlaceholderPattern.MatchString(value) {
				value = "[redacted]"
			}
		case isCookieIdentifierName(name):
		default:
			value = "[redacted]"
		}
		parts[index] = name + "=" + value
	}
	return strings.Join(parts, ";")
}

func redactCredentialTranscriptValue(key string, value any) any {
	normalized := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	switch typed := value.(type) {
	case string:
		if secretPlaceholderPattern.MatchString(typed) {
			return typed
		}
		if normalized == "cookie" {
			return redactCookieHeaderValue(typed)
		}
		return "[redacted]"
	case []any:
		for index := range typed {
			typed[index] = redactCredentialTranscriptValue(key, typed[index])
		}
		return typed
	case map[string]any:
		for nestedKey := range typed {
			typed[nestedKey] = redactCredentialTranscriptValue(key, typed[nestedKey])
		}
		return typed
	default:
		return "[redacted]"
	}
}

func redactDebugTranscriptSecrets(value any) any {
	switch typed := value.(type) {
	case string:
		return redactCredentialMaterial(typed)
	case []any:
		for index := range typed {
			typed[index] = redactDebugTranscriptSecrets(typed[index])
		}
		return typed
	case map[string]any:
		for key := range typed {
			if isCredentialTranscriptKey(key) {
				typed[key] = redactCredentialTranscriptValue(key, typed[key])
				continue
			}
			typed[key] = redactDebugTranscriptSecrets(typed[key])
		}
		return typed
	default:
		return typed
	}
}

func pluginDebugTranscriptLogOut(row store.RunPluginDebug) map[string]any {
	out := map[string]any{
		"id":               row.ID,
		"run_id":           row.RunID,
		"kind":             row.Kind,
		"plugin_id":        row.PluginID,
		"version":          row.Version,
		"sha256":           row.SHA256,
		"status":           row.Status,
		"runtime_error":    nullable(row.RuntimeError),
		"stderr_safe":      nullable(row.StderrSafe),
		"created_at":       row.CreatedAt,
		"transcript_bytes": len(row.TranscriptJSON),
	}
	var transcript any
	if err := json.Unmarshal([]byte(row.TranscriptJSON), &transcript); err == nil {
		out["transcript"] = redactDebugTranscriptSecrets(transcript)
	} else {
		out["transcript_parse_error"] = "stored transcript is not valid JSON"
	}
	return out
}
