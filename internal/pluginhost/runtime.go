package pluginhost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

type Host struct {
	HTTP        *http.Client
	HostVersion string
	Now         func() time.Time
	Limits      pluginapi.RuntimeLimits
}

type ExecInput struct {
	RunID       int64
	Kind        string
	Trigger     string
	Account     pluginapi.Account
	SecretRefs  []string
	Secrets     map[string]string
	Device      map[string]any
	TaskConfig  map[string]any
	Interaction *pluginapi.InteractionInput
}

type ExecOutput struct {
	Status          string
	Tasks           []pluginapi.TaskResult
	Logs            []string
	DeviceUpdates   map[string]any
	StatusMismatch  bool
	PluginID        string
	PluginVersion   string
	PluginSHA256    string
	Transcript      []map[string]any
	Stderr          string
	RuntimeError    string
	DeviceUpdateErr string
	Interaction     *pluginapi.InteractionOutput
	WriteEvidence   string
}

type cappedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	remaining := w.max - w.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			w.buf.Write(p[:remaining])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func writeFrame(mu *sync.Mutex, w io.Writer, v any, maxMessageBytes int) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > maxMessageBytes {
		return fmt.Errorf("message too large")
	}
	mu.Lock()
	defer mu.Unlock()
	_, err = w.Write(append(b, '\n'))
	return err
}

func runtimeFailure(pkg *Package, message string, transcript []map[string]any, stderr string) ExecOutput {
	out := ExecOutput{Status: "failed", RuntimeError: message, Transcript: transcript, Stderr: stderr}
	if pkg != nil {
		out.PluginID = pkg.ID
		out.PluginVersion = pkg.Version
		out.PluginSHA256 = pkg.EntrySHA256
	}
	return out
}

func (h *Host) httpClient() *http.Client {
	base := h.HTTP
	if base == nil {
		base = &http.Client{Timeout: 20 * time.Second}
	}
	client := *base
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func pluginEnvironment(limits pluginapi.RuntimeLimits) []string {
	return []string{
		fmt.Sprintf("%s=%d", pluginapi.EnvMaxMessageBytes, limits.MaxMessageBytes),
		fmt.Sprintf("%s=%d", pluginapi.EnvMaxStdoutBytes, limits.MaxStdoutBytes),
		fmt.Sprintf("%s=%d", pluginapi.EnvMaxHTTPResponseBytes, limits.MaxHTTPResponseBytes),
		fmt.Sprintf("%s=%d", pluginapi.EnvMaxCapabilityCalls, limits.MaxCapabilityCalls),
		fmt.Sprintf("%s=%d", pluginapi.EnvMaxLogBytes, limits.MaxLogBytes),
		fmt.Sprintf("%s=%d", pluginapi.EnvRunSecondsCap, limits.RunSecondsCap),
	}
}

func (h *Host) runtimeLimits() pluginapi.RuntimeLimits {
	return pluginapi.NormalizeRuntimeLimits(h.Limits)
}

func (h *Host) Execute(pkg *Package, input ExecInput) ExecOutput {
	if pkg == nil {
		return runtimeFailure(nil, "plugin package missing", nil, "")
	}
	if input.Kind != pkg.Kind {
		return runtimeFailure(pkg, "plugin kind mismatch", nil, "")
	}
	if actual, err := sha256File(pkg.EntryPath); err != nil {
		return runtimeFailure(pkg, "plugin artifact unreadable: "+err.Error(), nil, "")
	} else if actual != pkg.EntrySHA256 {
		return runtimeFailure(pkg, "plugin artifact changed before execution", nil, "")
	}

	limits := h.runtimeLimits()
	runSeconds := pkg.Manifest.Timeouts.RunSeconds
	if runSeconds <= 0 {
		runSeconds = pluginapi.DefaultRunSeconds
	}
	if runSeconds > limits.RunSecondsCap {
		runSeconds = limits.RunSecondsCap
	}
	if runSeconds > pluginapi.HostRunSecondsHardCap {
		runSeconds = pluginapi.HostRunSecondsHardCap
	}
	started := time.Now()
	if h.Now != nil {
		started = h.Now()
	}
	deadline := started.Add(time.Duration(runSeconds) * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	workdir, err := os.MkdirTemp("", "mhy-plugin-job-")
	if err != nil {
		return runtimeFailure(pkg, "create plugin workdir: "+err.Error(), nil, "")
	}
	defer os.RemoveAll(workdir)

	cmd := exec.CommandContext(ctx, pkg.EntryPath)
	cmd.Dir = workdir
	cmd.Env = pluginEnvironment(limits)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return runtimeFailure(pkg, "open plugin stdin: "+err.Error(), nil, "")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return runtimeFailure(pkg, "open plugin stdout: "+err.Error(), nil, "")
	}
	stderrWriter := &cappedWriter{max: 8192}
	cmd.Stderr = stderrWriter
	if err := cmd.Start(); err != nil {
		return runtimeFailure(pkg, "start plugin: "+err.Error(), nil, "")
	}

	var writeMu sync.Mutex
	run := pluginapi.RunMessage{Type: "run", PluginAPI: pluginapi.APIVersion, Job: pluginapi.Job{Kind: input.Kind, Scope: "all"}, Account: input.Account, SecretRefs: append([]string(nil), input.SecretRefs...), Device: input.Device, TaskConfig: input.TaskConfig, Profile: pkg.Profile, Limits: pluginapi.Limits{DeadlineUnix: deadline.Unix(), MaxCapabilityCalls: limits.MaxCapabilityCalls, MaxLogBytes: limits.MaxLogBytes, MaxMessageBytes: limits.MaxMessageBytes, MaxStdoutBytes: limits.MaxStdoutBytes, MaxHTTPResponseBytes: limits.MaxHTTPResponseBytes}, Meta: pluginapi.Meta{RunID: input.RunID, Trigger: input.Trigger}, Interaction: input.Interaction}
	run.Meta.Host.Version = h.HostVersion
	run.Meta.Host.API = pluginapi.APIVersion
	run.Meta.Plugin.ID = pkg.ID
	run.Meta.Plugin.Version = pkg.Version
	run.Meta.Plugin.SHA256 = pkg.EntrySHA256
	writeDone := make(chan error, 1)
	go func() { writeDone <- writeFrame(&writeMu, stdin, run, limits.MaxMessageBytes) }()

	reader := bufio.NewReaderSize(stdout, 64*1024)
	transcript := []map[string]any{}
	logs := []string{}
	logBytes := 0
	stdoutBytes := 0
	calls := 0
	lastID := 0
	pending := false
	var result *pluginapi.ResultMessage
	var protocolErr string

	for protocolErr == "" && result == nil {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			stdoutBytes += len(line)
			if len(line) > limits.MaxMessageBytes || stdoutBytes > limits.MaxStdoutBytes {
				protocolErr = "plugin output size limit exceeded"
				break
			}
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) == 0 {
				continue
			}
			var head struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(trimmed, &head); err != nil {
				protocolErr = "plugin emitted invalid json"
				break
			}
			switch head.Type {
			case "log":
				var msg pluginapi.LogMessage
				if err := json.Unmarshal(trimmed, &msg); err != nil || msg.Message == "" {
					protocolErr = "invalid log message"
					break
				}
				if logBytes < limits.MaxLogBytes {
					logBytes += len(msg.Message)
					if logBytes <= limits.MaxLogBytes {
						logs = append(logs, msg.Message)
					}
				}
				transcript = append(transcript, map[string]any{"type": "log", "level": msg.Level, "message": msg.Message})
			case "capability_request":
				var req pluginapi.CapabilityRequest
				if err := json.Unmarshal(trimmed, &req); err != nil {
					protocolErr = "invalid capability request"
					break
				}
				if req.ID != lastID+1 || pending || req.Capability != "http_json" {
					protocolErr = "capability protocol violation"
					break
				}
				calls++
				lastID = req.ID
				pending = true
				if calls > limits.MaxCapabilityCalls {
					_ = writeFrame(&writeMu, stdin, pluginapi.CapabilityResponse{Type: "capability_response", ID: req.ID, OK: false, Error: &pluginapi.CapabilityError{Kind: "limit", Message: "capability call limit exceeded"}}, limits.MaxMessageBytes)
				} else {
					resp, entry := h.executeHTTP(pkg, input, req, deadline)
					transcript = append(transcript, entry)
					if err := writeFrame(&writeMu, stdin, resp, limits.MaxMessageBytes); err != nil {
						protocolErr = "write capability response: " + err.Error()
						break
					}
				}
				pending = false
			case "result":
				var raw map[string]json.RawMessage
				if err := json.Unmarshal(trimmed, &raw); err != nil {
					protocolErr = "invalid result message"
					break
				}
				var msg pluginapi.ResultMessage
				if err := json.Unmarshal(trimmed, &msg); err != nil {
					protocolErr = "invalid result message"
					break
				}
				if errText := validateResult(raw, &msg); errText != "" {
					protocolErr = errText
					break
				}
				result = &msg
				transcript = append(transcript, map[string]any{"type": "result", "status": msg.Status})
				_ = stdin.Close()
			default:
				protocolErr = "unknown plugin message type"
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				protocolErr = "read plugin stdout: " + readErr.Error()
			} else if result == nil {
				protocolErr = "plugin exited without result"
			}
			break
		}
	}
	if err := <-writeDone; err != nil && protocolErr == "" {
		protocolErr = "write run message: " + err.Error()
	}
	_ = stdin.Close()
	if protocolErr != "" && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-time.After(5 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		waitErr = <-waitCh
	}
	stderr := stderrWriter.buf.String()
	if ctx.Err() == context.DeadlineExceeded {
		return runtimeFailure(pkg, "plugin execution timeout", transcript, stderr)
	}
	if protocolErr != "" {
		return runtimeFailure(pkg, protocolErr, transcript, stderr)
	}
	if waitErr != nil {
		return runtimeFailure(pkg, "plugin exited unsuccessfully: "+waitErr.Error(), transcript, stderr)
	}
	if result == nil {
		return runtimeFailure(pkg, "plugin exited without result", transcript, stderr)
	}
	status, mismatch := recheckStatus(*result)
	deviceUpdates, deviceErr := validateDeviceUpdates(result.DeviceUpdates)
	out := ExecOutput{Status: status, Tasks: result.Tasks, Logs: append(logs, result.Logs...), DeviceUpdates: deviceUpdates, StatusMismatch: mismatch, PluginID: pkg.ID, PluginVersion: pkg.Version, PluginSHA256: pkg.EntrySHA256, Transcript: transcript, Stderr: stderr, DeviceUpdateErr: deviceErr, Interaction: result.Interaction, WriteEvidence: result.WriteEvidence}
	return out
}
