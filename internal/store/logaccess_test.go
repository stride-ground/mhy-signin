package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestLogAccessTokenLifecycle(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	token, err := db.CreateLogAccessToken(LogAccessToken{Name: "一次性排障", TokenHash: "hash-one", TokenPrefix: "mhyla_test", CreatedBy: "admin", ExpiresAt: FormatTime(time.Now().Add(time.Hour)), UsageLimit: 1, LogTypes: []string{"audit_logs"}, DateFrom: "2026-12-01", DateTo: "2026-12-31"})
	if err != nil {
		t.Fatal(err)
	}
	if token.ID == 0 || len(token.LogTypes) != 1 || token.LogTypes[0] != "audit_logs" {
		t.Fatalf("unexpected token roundtrip: %#v", token)
	}
	used, err := db.ConsumeLogAccessToken("hash-one", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if used.UseCount != 1 || used.LastUsedAt == "" || used.LastUsedIP != "127.0.0.1" {
		t.Fatalf("consume metadata not updated: %#v", used)
	}
	if _, err := db.ConsumeLogAccessToken("hash-one", "127.0.0.1"); !errors.Is(err, ErrLogAccessTokenExhausted) {
		t.Fatalf("second use error=%v", err)
	}

	revoked, err := db.CreateLogAccessToken(LogAccessToken{Name: "待撤销", TokenHash: "hash-revoked", TokenPrefix: "mhyla_rev", CreatedBy: "admin", ExpiresAt: FormatTime(time.Now().Add(time.Hour)), UsageLimit: 0, LogTypes: []string{"run_records"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.RevokeLogAccessToken(revoked.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeLogAccessToken("hash-revoked", "127.0.0.1"); !errors.Is(err, ErrLogAccessTokenRevoked) {
		t.Fatalf("revoked use error=%v", err)
	}

	if _, err := db.CreateLogAccessToken(LogAccessToken{Name: "已过期", TokenHash: "hash-expired", TokenPrefix: "mhyla_exp", CreatedBy: "admin", ExpiresAt: FormatTime(time.Now().Add(-time.Minute)), UsageLimit: 0, LogTypes: []string{"run_records"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeLogAccessToken("hash-expired", "127.0.0.1"); !errors.Is(err, ErrLogAccessTokenExpired) {
		t.Fatalf("expired use error=%v", err)
	}
}

func TestLogTimeRangeFilters(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	values := []struct {
		actor string
		at    string
	}{
		{"before", "2026-12-08T15:59:59.999999+00:00"},
		{"start", "2026-12-08T16:00:00+00:00"},
		{"inside", "2026-12-09T15:59:59.123456+00:00"},
		{"end", "2026-12-09T16:00:00+00:00"},
	}
	for _, value := range values {
		if _, err := db.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe) VALUES(?,?,?,?,?,?,?)", value.actor, "test", "", "", "", value.at, "{}"); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.ListAuditLogsRange(10, "2026-12-08 16:00:00", "2026-12-09 16:00:00")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("range row count=%d rows=%#v", len(rows), rows)
	}
	got := map[string]bool{}
	for _, row := range rows {
		got[row.Actor] = true
	}
	if !got["start"] || !got["inside"] || got["before"] || got["end"] {
		t.Fatalf("wrong range rows: %#v", got)
	}
}

func TestLogAccessSchemaCreated(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='log_access_tokens'").Scan(&name); err != nil {
		t.Fatal(err)
	}
	var version string
	if err := db.QueryRow("SELECT value FROM schema_meta WHERE key='schema_version'").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != fmt.Sprint(SchemaVersion) {
		t.Fatalf("schema_version=%q", version)
	}
}

func TestRunScopedLogQueries(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.CreateAccount(Account{DisplayName: "run-filter", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	run1, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	run2, err := db.CreateRun(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []RunRecord{run1, run2} {
		if err := db.InsertRunPluginDebug(RunPluginDebug{RunID: run.ID, Kind: "bbs", PluginID: "bbs-mainline", Status: "success", TranscriptJSON: `{"entries":[]}`}); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := db.ListRunRecordsRangeForRun(10, "", "", run1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != run1.ID {
		t.Fatalf("run records filter=%#v", runs)
	}
	debugRows, err := db.ListRunPluginDebugRangeForRun(10, "", "", run2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(debugRows) != 1 || debugRows[0].RunID != run2.ID {
		t.Fatalf("plugin debug filter=%#v", debugRows)
	}
}

func TestAuditPrivilegedDetailRoundtrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.AuditWithPrivilegedDetail("admin", "settings.notifications.update", "notification_settings", "1", "127.0.0.1", `{"configured":true}`, `{"public_base_url":{"after":"https://audit.example.com"}}`); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListAuditLogs(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].DetailJSONSafe != `{"configured":true}` || rows[0].DetailJSONPrivileged != `{"public_base_url":{"after":"https://audit.example.com"}}` {
		t.Fatalf("audit detail roundtrip=%#v", rows)
	}
}

func TestAuditPrivilegedDetailMigrationFromV8Shape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-v8.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE audit_logs (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 actor TEXT NOT NULL,
 action TEXT NOT NULL,
 target_type TEXT NOT NULL DEFAULT '',
 target_id TEXT NOT NULL DEFAULT '',
 ip TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 detail_json_safe TEXT NOT NULL DEFAULT '{}'
)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe) VALUES('admin','legacy','','','','2026-12-21T00:00:00+00:00','{}')"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListAuditLogs(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].DetailJSONPrivileged != "{}" {
		t.Fatalf("legacy audit privileged default rows=%#v", rows)
	}
	if err := db.AuditWithPrivilegedDetail("admin", "new", "", "", "", "{}", `{"after":"x"}`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
}
