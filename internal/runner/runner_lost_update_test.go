package runner

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func TestExecuteCookieWritebackPreservesConcurrentAccountEdits(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(db, box, "Asia/Shanghai", "")
	defer manager.Close()

	var accountID int64
	concurrentTaskConfig := `{"changed":true}`
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/account/ma-cn-session/app/exchange" {
			t.Errorf("unexpected request: %s", req.URL.String())
			return fakeJSONResponse(`{"retcode":999,"message":"unexpected","data":{}}`), nil
		}
		if accountID != 0 {
			if _, err := db.Exec("UPDATE accounts SET enabled=?,task_config_json=? WHERE id=?", 0, concurrentTaskConfig, accountID); err != nil {
				t.Errorf("concurrent account edit failed: %v", err)
			}
		}
		var payload struct {
			DstTokenType int `json:"dst_token_type"`
		}
		_ = json.NewDecoder(req.Body).Decode(&payload)
		token := "cookie-token-value"
		if payload.DstTokenType == 2 {
			token = "ltoken-value"
		}
		body, _ := json.Marshal(map[string]any{"retcode": 0, "message": "OK", "data": map[string]any{"token": map[string]any{"token": token}}})
		return fakeJSONResponse(string(body)), nil
	})
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: transport}, RandSleep: false}
	}

	cookieEnc, err := box.EncryptSecret("ltuid=111; account_id=111;")
	if err != nil {
		t.Fatal(err)
	}
	stokenEnc, err := box.EncryptSecret("stoken-value")
	if err != nil {
		t.Fatal(err)
	}
	initialTaskConfig := `{"mihoyobbs":{"enable":false},"games":{"cn":{"enable":false}}}`
	account, err := db.CreateAccount(store.Account{DisplayName: "并发写回账号", Enabled: true, CNCookieEnc: cookieEnc, STokenEnc: stokenEnc, STUID: "111", MID: "mid-1", DeviceJSON: `{}`, TaskConfigJSON: initialTaskConfig})
	if err != nil {
		t.Fatal(err)
	}
	accountID = account.ID
	run, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	manager.execute(run.ID)

	finished, err := db.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != "success" {
		t.Fatalf("run status=%q error=%q message=%q", finished.Status, finished.ErrorType, finished.ErrorMessageSafe)
	}
	back, err := db.GetAccount(account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Enabled || back.TaskConfigJSON != concurrentTaskConfig {
		t.Fatalf("concurrent account edits overwritten: enabled=%v task_config=%s", back.Enabled, back.TaskConfigJSON)
	}
	if back.CNCookieEnc == "" || back.CNCookieEnc == cookieEnc {
		t.Fatal("updated cookie was not written back")
	}
	plain := decrypt(box, back.CNCookieEnc)
	if !strings.Contains(plain, "cookie-token-value") || !strings.Contains(plain, "ltoken-value") {
		t.Fatalf("updated cookie missing exchanged tokens: %q", plain)
	}
}
