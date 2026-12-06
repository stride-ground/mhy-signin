package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrateExistingLoginSessionsAddsBindColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE login_sessions (
	 id INTEGER PRIMARY KEY AUTOINCREMENT,
	 flow TEXT NOT NULL,
	 ticket TEXT NOT NULL DEFAULT '',
	 status TEXT NOT NULL,
	 qr_url TEXT NOT NULL DEFAULT '',
	 device_id TEXT NOT NULL DEFAULT '',
	 credentials_enc_json TEXT NOT NULL DEFAULT '',
	 display_name TEXT NOT NULL DEFAULT '',
	 created_by TEXT NOT NULL DEFAULT '',
	 result_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
	 error_message_safe TEXT,
	 created_at TEXT NOT NULL,
	 expires_at TEXT
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO login_sessions(flow,ticket,status,created_at) VALUES('app_bbs','t1','created','2026-01-01')"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cols := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(login_sessions)")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		cols[name] = true
	}
	rows.Close()
	if !cols["bind_account_id"] {
		t.Fatal("migration did not add bind_account_id to existing login_sessions")
	}
	// pre-existing rows survive migration and remain readable
	ls, err := db.GetLoginSession(1)
	if err != nil {
		t.Fatal(err)
	}
	if ls.Ticket != "t1" || ls.BindAccountID != 0 {
		t.Fatalf("pre-existing row corrupted: ticket=%q bind=%d", ls.Ticket, ls.BindAccountID)
	}
}
