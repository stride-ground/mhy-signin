package pluginapi

import (
	"encoding/json"
	"fmt"
	"strings"
)

type FakeHost struct {
	Responses map[string]string
	Statuses  map[string]int
	Requests  []HTTPJSONParams
	calls     int
}

func (h *FakeHost) DoJSON(params HTTPJSONParams) (*HTTPJSONResult, *CapabilityError, error) {
	h.calls++
	h.Requests = append(h.Requests, params)
	key := params.Method + " " + params.URL
	body := h.Responses[key]
	if body == "" {
		for suffix, value := range h.Responses {
			if strings.Contains(params.URL, suffix) {
				body = value
				break
			}
		}
	}
	if body == "" {
		return nil, &CapabilityError{Kind: "internal", Message: "fake host has no response for " + key}, nil
	}
	status := h.Statuses[key]
	if status == 0 {
		for suffix, value := range h.Statuses {
			if strings.Contains(params.URL, suffix) {
				status = value
				break
			}
		}
	}
	if status == 0 {
		status = 200
	}
	raw := json.RawMessage(body)
	return &HTTPJSONResult{Status: status, Headers: map[string][]string{}, BodyText: body, BodyJSON: raw}, nil, nil
}

func (h *FakeHost) CallCount() int { return h.calls }

func DecodeBody(result *HTTPJSONResult) (map[string]any, error) {
	if result == nil {
		return nil, fmt.Errorf("missing result")
	}
	out := map[string]any{}
	if len(result.BodyJSON) > 0 {
		if err := json.Unmarshal(result.BodyJSON, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	if err := json.Unmarshal([]byte(result.BodyText), &out); err != nil {
		return nil, err
	}
	return out, nil
}
