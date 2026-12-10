package mhyproto

import (
	"encoding/json"
	"os"
	"testing"
)

func readJSON(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func TestDSVectors(t *testing.T) {
	var v struct {
		Timestamp string                           `json:"timestamp"`
		Nonce     string                           `json:"nonce"`
		Salts     map[string]string                `json:"salts"`
		WebOrApp  map[string]string                `json:"web_or_app"`
		X6        struct{ Query, Body, DS string } `json:"x6"`
		Passport  struct{ Body, Query, DS string } `json:"passport"`
	}
	readJSON(t, "../../testvectors/ds.json", &v)
	profile := DefaultProfile()
	if profile.SaltApp != v.Salts["app"] || profile.SaltWeb != v.Salts["web"] || profile.SaltX6 != v.Salts["x6"] || profile.SaltPassport != v.Salts["passport"] {
		t.Fatalf("default profile salts drifted from protocol vectors")
	}
	if got := DSAppOrWeb(v.Timestamp, v.Nonce, v.Salts["app"]); got != v.WebOrApp["app"] {
		t.Fatalf("app ds %s", got)
	}
	if got := DSAppOrWeb(v.Timestamp, v.Nonce, v.Salts["web"]); got != v.WebOrApp["web"] {
		t.Fatalf("web ds %s", got)
	}
	if got := DSX6(v.Timestamp, v.Nonce, v.X6.Query, v.X6.Body, v.Salts["x6"]); got != v.X6.DS {
		t.Fatalf("x6 ds %s", got)
	}
	if got := DSPassport(v.Timestamp, v.Nonce, v.Passport.Body, v.Salts["passport"]); got != v.Passport.DS {
		t.Fatalf("passport ds %s", got)
	}
}

func TestCookieVector(t *testing.T) {
	var v struct {
		Input     map[string]string `json:"input_fields"`
		Formatted string            `json:"formatted"`
	}
	readJSON(t, "../../testvectors/cookie.json", &v)
	fields := map[string]string{}
	for k, val := range v.Input {
		fields[k] = val
	}
	SyncCookieAliases(fields)
	if got := FormatCookie(fields); got != v.Formatted {
		t.Fatalf("got  %s\nwant %s", got, v.Formatted)
	}
}
