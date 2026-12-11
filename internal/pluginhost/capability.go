package pluginhost

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

var secretMarkerPattern = regexp.MustCompile(`\{\{\$secret:([a-z0-9_]+)\}\}`)

func hasSecretRef(refs []string, name string) bool {
	for _, ref := range refs {
		if ref == name {
			return true
		}
	}
	return false
}

func capError(id int, kind, message string) pluginapi.CapabilityResponse {
	return pluginapi.CapabilityResponse{Type: "capability_response", ID: id, OK: false, Error: &pluginapi.CapabilityError{Kind: kind, Message: message}}
}

func substituteHeaders(headers map[string]string, refs []string, secrets map[string]string) (map[string]string, string) {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.Contains(value, "{{$secret:") {
			matches := secretMarkerPattern.FindAllStringSubmatchIndex(value, -1)
			if len(matches) == 0 {
				return nil, "malformed secret reference"
			}
			value = secretMarkerPattern.ReplaceAllStringFunc(value, func(marker string) string {
				parts := secretMarkerPattern.FindStringSubmatch(marker)
				name := parts[1]
				if !hasSecretRef(refs, name) {
					return "\x00policy\x00"
				}
				return secrets[name]
			})
			if strings.Contains(value, "\x00policy\x00") || strings.Contains(value, "{{$secret:") {
				return nil, "secret reference not allowed"
			}
		}
		out[key] = value
	}
	return out, ""
}

func validateHTTPRequest(pkg *Package, input ExecInput, req pluginapi.CapabilityRequest) *pluginapi.CapabilityError {
	method := strings.ToUpper(req.Params.Method)
	if method != "GET" && method != "POST" {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "method not allowed"}
	}
	if len(req.Params.Body) > pluginapi.MaxMessageBytes {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "body too large"}
	}
	u, err := url.Parse(req.Params.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "invalid https url"}
	}
	if u.User != nil || u.Fragment != "" || u.Port() != "" {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "url userinfo/port/fragment not allowed"}
	}
	host := strings.ToLower(u.Hostname())
	allowed := false
	for _, item := range pkg.Manifest.NetworkHosts {
		if host == item {
			allowed = true
			break
		}
	}
	if !allowed {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "host not allowed"}
	}
	if strings.Contains(req.Params.URL, "{{$secret:") || strings.Contains(req.Params.Body, "{{$secret:") {
		return &pluginapi.CapabilityError{Kind: "policy", Message: "secret references are only allowed in headers"}
	}
	return nil
}

func responseHeaders(src http.Header) map[string][]string {
	out := map[string][]string{}
	for key, values := range src {
		lower := strings.ToLower(key)
		copyValues := append([]string(nil), values...)
		if lower == "set-cookie" {
			for i := range copyValues {
				copyValues[i] = "[redacted]"
			}
		}
		out[lower] = copyValues
	}
	return out
}

func capabilityResponseFrameSize(id int, result *pluginapi.HTTPJSONResult) int {
	payload, err := json.Marshal(pluginapi.CapabilityResponse{Type: "capability_response", ID: id, OK: true, Result: result})
	if err != nil {
		return pluginapi.MaxMessageBytes + 1
	}
	return len(payload)
}

func packHTTPResult(id int, result *pluginapi.HTTPJSONResult) *pluginapi.HTTPJSONResult {
	full := *result
	if capabilityResponseFrameSize(id, &full) <= pluginapi.MaxMessageBytes {
		return &full
	}
	packed := full
	packed.BodyJSON = nil
	if capabilityResponseFrameSize(id, &packed) <= pluginapi.MaxMessageBytes {
		return &packed
	}
	packed.Truncated = true
	lo, hi := 0, len(packed.BodyText)
	best := 0
	for lo <= hi {
		mid := (lo + hi) / 2
		candidate := packed
		candidate.BodyText = packed.BodyText[:mid]
		if capabilityResponseFrameSize(id, &candidate) <= pluginapi.MaxMessageBytes {
			best = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	packed.BodyText = packed.BodyText[:best]
	if capabilityResponseFrameSize(id, &packed) <= pluginapi.MaxMessageBytes {
		return &packed
	}
	packed.Headers = map[string][]string{}
	packed.BodyText = ""
	return &packed
}

func (h *Host) executeHTTP(pkg *Package, input ExecInput, req pluginapi.CapabilityRequest, deadline time.Time) (pluginapi.CapabilityResponse, map[string]any) {
	entry := map[string]any{"type": "capability", "id": req.ID, "request": map[string]any{"method": req.Params.Method, "url": req.Params.URL, "headers": req.Params.Headers, "body": req.Params.Body}}
	if err := validateHTTPRequest(pkg, input, req); err != nil {
		entry["error"] = err
		return capError(req.ID, err.Kind, err.Message), entry
	}
	headers, errText := substituteHeaders(req.Params.Headers, input.SecretRefs, input.Secrets)
	if errText != "" {
		entry["error"] = errText
		return capError(req.ID, "policy", errText), entry
	}
	timeoutMS := req.Params.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = 20000
	}
	if timeoutMS > 30000 {
		timeoutMS = 30000
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		entry["error"] = "deadline exceeded"
		return capError(req.ID, "timeout", "job deadline exceeded"), entry
	}
	timeout := time.Duration(timeoutMS) * time.Millisecond
	if timeout > remaining {
		timeout = remaining
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, strings.ToUpper(req.Params.Method), req.Params.URL, strings.NewReader(req.Params.Body))
	if err != nil {
		entry["error"] = err.Error()
		return capError(req.ID, "policy", err.Error()), entry
	}
	for key, value := range headers {
		httpReq.Header.Set(key, value)
	}
	client := h.httpClient()
	resp, err := client.Do(httpReq)
	if err != nil {
		kind := "network"
		if ctx.Err() == context.DeadlineExceeded {
			kind = "timeout"
		}
		entry["error"] = map[string]any{"kind": kind, "message": err.Error()}
		return capError(req.ID, kind, err.Error()), entry
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, pluginapi.MaxHTTPResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		entry["error"] = map[string]any{"kind": "network", "message": err.Error()}
		return capError(req.ID, "network", err.Error()), entry
	}
	truncated := len(data) > pluginapi.MaxHTTPResponseBytes
	if truncated {
		data = data[:pluginapi.MaxHTTPResponseBytes]
	}
	bodyText := string(data)
	var bodyJSON json.RawMessage
	if json.Valid(data) {
		bodyJSON = json.RawMessage(data)
	}
	hdr := responseHeaders(resp.Header)
	result := &pluginapi.HTTPJSONResult{Status: resp.StatusCode, Headers: hdr, BodyText: bodyText, BodyJSON: bodyJSON, Truncated: truncated}
	packedResult := packHTTPResult(req.ID, result)
	entry["response"] = map[string]any{"status": resp.StatusCode, "headers": hdr, "body_text": bodyText, "truncated": truncated}
	if packedResult.BodyJSON == nil && bodyJSON != nil {
		entry["response_json_omitted_for_frame_limit"] = true
	}
	if len(packedResult.BodyText) != len(bodyText) {
		entry["response_body_truncated_for_frame_limit"] = true
	}
	return pluginapi.CapabilityResponse{Type: "capability_response", ID: req.ID, OK: true, Result: packedResult}, entry
}

func secretRefsFromValues(values map[string]string) []string {
	refs := []string{}
	for _, name := range []string{"cn_cookie", "stoken", "os_cookie"} {
		if values[name] != "" {
			refs = append(refs, name)
		}
	}
	return refs
}

func redactTranscriptValues(value any, secrets map[string]string) any {
	switch v := value.(type) {
	case string:
		for _, secret := range secrets {
			if secret != "" {
				v = strings.ReplaceAll(v, secret, "[redacted]")
			}
		}
		return v
	case []any:
		for i := range v {
			v[i] = redactTranscriptValues(v[i], secrets)
		}
		return v
	case map[string]any:
		for key := range v {
			v[key] = redactTranscriptValues(v[key], secrets)
		}
		return v
	default:
		return v
	}
}

func DebugTranscript(entries []map[string]any, secrets map[string]string) string {
	copyEntries := make([]any, len(entries))
	for i := range entries {
		copyEntries[i] = redactTranscriptValues(entries[i], secrets)
	}
	payload := map[string]any{"entries": copyEntries}
	data, _ := json.Marshal(payload)
	const maxBytes = 256 * 1024
	for len(data) > maxBytes && len(copyEntries) > 0 {
		copyEntries = copyEntries[:len(copyEntries)-1]
		payload["entries"] = copyEntries
		payload["truncated_entries"] = true
		data, _ = json.Marshal(payload)
	}
	return string(data)
}
