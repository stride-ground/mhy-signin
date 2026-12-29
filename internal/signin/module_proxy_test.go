package signin

import (
	"net/http"
	"testing"
)

type capturedInputModule struct {
	kind  string
	input ModuleInput
}

func (m *capturedInputModule) Kind() string { return m.kind }
func (m *capturedInputModule) Run(input ModuleInput) ModuleOutput {
	m.input = input
	return ModuleOutput{Status: "success", Tasks: []TaskResult{{Key: m.kind, Name: m.kind, Status: "success"}}}
}

func TestPreparedModuleHTTPReachesModuleInput(t *testing.T) {
	bbsHTTP := &http.Client{}
	gameHTTP := &http.Client{}
	bbs := &capturedInputModule{kind: ModuleKindBBS}
	game := &capturedInputModule{kind: ModuleKindGameCN}
	client := &Client{RandSleep: false}
	prepared := PreparedSession{
		Context: Context{Enabled: true, CNCookie: "ltuid=1;", TaskConfig: map[string]any{}},
		ModuleHTTP: map[string]*http.Client{
			ModuleKindBBS:    bbsHTTP,
			ModuleKindGameCN: gameHTTP,
		},
		Redaction: []string{"proxy-user", "proxy-secret"},
	}
	result := client.ExecutePreparedWithModules(prepared, bbs, game)
	if result.Status != "success" {
		t.Fatalf("result status=%q message=%q", result.Status, result.Message)
	}
	if bbs.input.HTTP != bbsHTTP {
		t.Fatalf("bbs input HTTP=%p want %p", bbs.input.HTTP, bbsHTTP)
	}
	if game.input.HTTP != gameHTTP {
		t.Fatalf("game input HTTP=%p want %p", game.input.HTTP, gameHTTP)
	}
	if len(bbs.input.Redaction) != 2 || bbs.input.Redaction[1] != "proxy-secret" {
		t.Fatalf("bbs input redaction=%v", bbs.input.Redaction)
	}
	if len(game.input.Redaction) != 2 || game.input.Redaction[0] != "proxy-user" {
		t.Fatalf("game input redaction=%v", game.input.Redaction)
	}
}

func TestWithHTTPCloneSharesLogSink(t *testing.T) {
	base := &Client{HTTP: &http.Client{}, RandSleep: false}
	override := &http.Client{}
	clone := base.WithHTTP(override)
	if clone == base {
		t.Fatal("WithHTTP did not clone client for override transport")
	}
	if clone.HTTP != override {
		t.Fatalf("clone HTTP=%p want %p", clone.HTTP, override)
	}
	clone.push("shared-log")
	if len(base.logSink().lines) != 1 || base.logSink().lines[0] != "shared-log" {
		t.Fatalf("base log sink did not observe clone log: %+v", base.logSink().lines)
	}
}
