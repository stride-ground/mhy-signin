package qrlogin

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProfileDrivesQRLoginProtocolMaterial(t *testing.T) {
	profile := mhyproto.DefaultProfile()
	profile.PassportCN = "https://passport-profile.invalid"
	profile.AppQRVersion = "9.9.9-qr-test"
	profile.AppID = "profile-app-id"
	var gotURL, gotVersion, gotAppID string
	client := &Client{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotURL = req.URL.String()
		gotVersion = req.Header.Get("x-rpc-app_version")
		gotAppID = req.Header.Get("x-rpc-app_id")
		return &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"retcode":0,"message":"OK","data":{"ticket":"ticket","url":"https://qr.invalid/"}}`)),
		}, nil
	})}, Profile: &profile}
	if _, _, message, err := client.CreateQR("app_bbs", "device-id"); err != nil {
		t.Fatalf("CreateQR message=%q err=%v", message, err)
	}
	if gotURL != "https://passport-profile.invalid/account/ma-cn-passport/app/createQRLogin" {
		t.Fatalf("profile-driven qr url %q", gotURL)
	}
	if gotVersion != "9.9.9-qr-test" || gotAppID != "profile-app-id" {
		t.Fatalf("profile-driven headers version=%q app_id=%q", gotVersion, gotAppID)
	}
}
