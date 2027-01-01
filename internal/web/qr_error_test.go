package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/internal/qrlogin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

type qrTestRoundTripFunc func(*http.Request) (*http.Response, error)

func (f qrTestRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func qrTestJSONResponse(body string, cookies ...string) *http.Response {
	header := http.Header{"Content-Type": []string{"application/json"}}
	for _, cookie := range cookies {
		header.Add("Set-Cookie", cookie)
	}
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func TestQRStatusShowsAccountWriteFailure(t *testing.T) {
	srv, db := newTestParts(t)
	defer db.Close()

	profile := mhyproto.DefaultProfile()
	srv.qr = &qrlogin.Client{HTTP: &http.Client{Transport: qrTestRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "queryQRLoginStatus") {
			t.Errorf("unexpected qr request: %s", req.URL.String())
			return qrTestJSONResponse(`{"retcode":999,"message":"unexpected","data":{}}`), nil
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

	ls, err := db.CreateLoginSession(store.LoginSession{Flow: "app_bbs", Ticket: "ticket-1", Status: "created", DeviceID: "device-1", DisplayName: "扫码失败账号", CreatedBy: "admin", ExpiresAt: time.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.999999+00:00")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE accounts"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)

	req, err := http.NewRequest("GET", ts.URL+"/api/auth/mihoyo/qr/"+strconv.FormatInt(ls.ID, 10)+"/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || out["status"] != "confirmed" {
		t.Fatalf("qr status response status=%d body=%#v", resp.StatusCode, out)
	}
	message, _ := out["message"].(string)
	if !strings.Contains(message, "凭据保存失败") {
		t.Fatalf("account write failure not visible in qr status message: %#v", out)
	}
	if accountID, _ := out["account_id"].(float64); accountID != 0 {
		t.Fatalf("failed account write should not expose account_id: %#v", out)
	}
}
