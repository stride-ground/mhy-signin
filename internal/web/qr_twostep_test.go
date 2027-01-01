package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func installConfirmedQRTransport(t *testing.T, srv *Server, delay time.Duration, queryCount *atomic.Int32) {
	t.Helper()
	profile := mhyproto.DefaultProfile()
	srv.qr = &qrlogin.Client{HTTP: &http.Client{Transport: qrTestRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "queryQRLoginStatus") {
			return qrTestJSONResponse(`{"retcode":999,"message":"unexpected","data":{}}`), nil
		}
		if queryCount != nil {
			queryCount.Add(1)
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		payload, _ := json.Marshal(map[string]any{
			"retcode": 0,
			"message": "OK",
			"data": map[string]any{
				"status": "confirmed",
				"tokens": []map[string]any{
					{"token_type": 1, "token": "v2_test_stoken"},
					{"token_type": 2, "token": "v2_test_ltoken"},
					{"token_type": 4, "token": "v2_test_cookie_token"},
				},
				"user_info": map[string]any{"aid": "123456", "mid": "mid-1"},
			},
		})
		return qrTestJSONResponse(string(payload), "ltuid_v2=123456; Path=/", "account_mid_v2=mid-1; Path=/"), nil
	})}, Profile: &profile}
}

func createQRLoginSession(t *testing.T, db *store.DB, displayName string) store.LoginSession {
	t.Helper()
	ls, err := db.CreateLoginSession(store.LoginSession{Flow: "app_bbs", Ticket: "ticket-" + displayName, Status: "created", DeviceID: "device-" + displayName, DisplayName: displayName, CreatedBy: "admin", ExpiresAt: time.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.999999+00:00")})
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func getQRStatusResult(base, cookie string, sessionID int64) (int, map[string]any, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/api/auth/mihoyo/qr/%d/status", base, sessionID), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, out, nil
}

func getQRStatus(t *testing.T, base, cookie string, sessionID int64) (int, map[string]any) {
	t.Helper()
	status, out, err := getQRStatusResult(base, cookie, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return status, out
}

func TestQRConfirmedCreatesDisabledPlaceholderAndCacheReportsRealtimeEnabled(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	var queryCount atomic.Int32
	installConfirmedQRTransport(t, srv, 0, &queryCount)
	ls := createQRLoginSession(t, db, "扫码新账号")
	ts := httptest.NewServer(srv)
	defer ts.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)

	status, out := getQRStatus(t, ts.URL, cookie, ls.ID)
	if status != 200 || out["status"] != "confirmed" {
		t.Fatalf("first qr status=%d out=%#v", status, out)
	}
	accountID := int64(out["account_id"].(float64))
	if accountID == 0 || out["created"] != true || out["account_enabled"] != false {
		t.Fatalf("first response should be created disabled placeholder: %#v", out)
	}
	account, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if account.Enabled || account.DisplayName != "扫码新账号" {
		t.Fatalf("placeholder account=%#v", account)
	}
	if account.CNCookieEnc == "" || account.STokenEnc == "" {
		t.Fatal("placeholder credentials not stored")
	}

	account.Enabled = true
	if _, err := db.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}
	status, cached := getQRStatus(t, ts.URL, cookie, ls.ID)
	if status != 200 || cached["status"] != "confirmed" {
		t.Fatalf("cached qr status=%d out=%#v", status, cached)
	}
	if cached["created"] != false || cached["account_enabled"] != true {
		t.Fatalf("cached response should have created=false and realtime enabled=true: %#v", cached)
	}
	if got := queryCount.Load(); got != 1 {
		t.Fatalf("cached response should not query upstream again, count=%d", got)
	}
}

func TestQRConcurrentDuplicateConfirmationCreatesSinglePlaceholder(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	var queryCount atomic.Int32
	installConfirmedQRTransport(t, srv, 30*time.Millisecond, &queryCount)
	ls := createQRLoginSession(t, db, "并发扫码账号")
	ts := httptest.NewServer(srv)
	defer ts.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)

	const workers = 6
	var wg sync.WaitGroup
	results := make([]map[string]any, workers)
	statuses := make([]int, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			statuses[i], results[i], errs[i] = getQRStatusResult(ts.URL, cookie, ls.ID)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d request error: %v", i, err)
		}
	}

	createdCount := 0
	for i, out := range results {
		if statuses[i] != 200 || out["status"] != "confirmed" {
			t.Fatalf("worker %d status=%d out=%#v", i, statuses[i], out)
		}
		if out["created"] == true {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("exactly one response should be created=true, got %d: %#v", createdCount, results)
	}
	accounts, err := db.ListAccounts(false)
	if err != nil {
		t.Fatal(err)
	}
	matching := 0
	for _, account := range accounts {
		if normalizedDisplayNameKey(account.DisplayName) == normalizedDisplayNameKey("并发扫码账号") {
			matching++
			if account.Enabled {
				t.Fatalf("duplicate confirmation placeholder should remain disabled: %#v", account)
			}
		}
	}
	if matching != 1 {
		t.Fatalf("expected exactly one placeholder account, got %d", matching)
	}
	if got := queryCount.Load(); got != 1 {
		t.Fatalf("per-session serialization should make later polls hit cache, upstream count=%d", got)
	}
}

func TestQRNormalizedOverwritePreservesExistingConfiguration(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	installConfirmedQRTransport(t, srv, 0, nil)
	existing, err := db.CreateAccount(store.Account{DisplayName: "Alice", CreatedBy: "admin", Enabled: true, DeviceJSON: `{"marker":"device"}`, TaskConfigJSON: `{"marker":"task"}`})
	if err != nil {
		t.Fatal(err)
	}
	ls := createQRLoginSession(t, db, " alice ")
	ts := httptest.NewServer(srv)
	defer ts.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)

	status, out := getQRStatus(t, ts.URL, cookie, ls.ID)
	if status != 200 || out["status"] != "confirmed" {
		t.Fatalf("overwrite qr status=%d out=%#v", status, out)
	}
	if out["created"] != false || int64(out["account_id"].(float64)) != existing.ID || out["account_enabled"] != true {
		t.Fatalf("normalized overwrite response=%#v want account %d", out, existing.ID)
	}
	back, err := db.GetAccount(existing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Enabled || back.DeviceJSON != `{"marker":"device"}` || back.TaskConfigJSON != `{"marker":"task"}` {
		t.Fatalf("overwrite changed non-credential configuration: %#v", back)
	}
	if back.CNCookieEnc == "" || back.STokenEnc == "" || back.UID != "123456" {
		t.Fatalf("overwrite did not update credential columns: %#v", back)
	}

	disabled, err := db.CreateAccount(store.Account{DisplayName: "Disabled", CreatedBy: "admin", Enabled: false, DeviceJSON: `{}`, TaskConfigJSON: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	ls2 := createQRLoginSession(t, db, " disabled ")
	status, out = getQRStatus(t, ts.URL, cookie, ls2.ID)
	if status != 200 || out["created"] != false || int64(out["account_id"].(float64)) != disabled.ID || out["account_enabled"] != false {
		t.Fatalf("disabled overwrite response status=%d out=%#v", status, out)
	}
	back, err = db.GetAccount(disabled.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Enabled {
		t.Fatalf("overwrite must not force-enable disabled account: %#v", back)
	}
}

func TestQRPlaceholderDoesNotConsumeCapacityAndPatchEnableValidatesGroup(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()
	installConfirmedQRTransport(t, srv, 0, nil)
	fillers := make([]store.Account, 0, 9)
	for i := 0; i < 9; i++ {
		fillers = append(fillers, createSchedulerTestAccount(t, db, fmt.Sprintf("扫码容量填充%02d", i)))
	}
	if err := db.SetEgressGapExperimentEnabled(true); err != nil {
		t.Fatal(err)
	}
	ls := createQRLoginSession(t, db, "扫码容量候选")
	ts := httptest.NewServer(srv)
	defer ts.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	status, out := getQRStatus(t, ts.URL, cookie, ls.ID)
	if status != 200 || out["created"] != true {
		t.Fatalf("qr placeholder status=%d out=%#v", status, out)
	}
	accountID := int64(out["account_id"].(float64))
	placeholder, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if placeholder.Enabled {
		t.Fatalf("QR placeholder unexpectedly enabled in full group: %#v", placeholder)
	}

	status, patchOut := patch(t, ts.URL, "/api/accounts/"+fmtInt(accountID), cookie, csrf, map[string]any{"enabled": true})
	if status != 409 {
		t.Fatalf("full-group PATCH enable status=%d out=%#v", status, patchOut)
	}
	afterReject, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if afterReject.Enabled || afterReject.CNCookieEnc == "" || afterReject.STokenEnc == "" {
		t.Fatalf("rejected PATCH must keep disabled placeholder with credentials: %#v", afterReject)
	}

	fillers[0].Enabled = false
	if _, err := db.UpdateAccount(fillers[0]); err != nil {
		t.Fatal(err)
	}
	status, patchOut = patch(t, ts.URL, "/api/accounts/"+fmtInt(accountID), cookie, csrf, map[string]any{"enabled": true})
	if status != 200 {
		t.Fatalf("PATCH enable after freeing capacity status=%d out=%#v", status, patchOut)
	}
	afterEnable, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if !afterEnable.Enabled || afterEnable.CNCookieEnc != afterReject.CNCookieEnc || afterEnable.STokenEnc != afterReject.STokenEnc {
		t.Fatalf("successful PATCH must enable without rewriting credentials: before=%#v after=%#v", afterReject, afterEnable)
	}
}
