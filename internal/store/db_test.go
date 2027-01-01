package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMemoryOpenInstancesAreIsolated(t *testing.T) {
	db1, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	db2, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if err := db1.SetRuntimeState("memory_isolation_probe", "one"); err != nil {
		t.Fatal(err)
	}
	_, err = db2.GetRuntimeState("memory_isolation_probe")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("second memory database must not see first database state, err=%v", err)
	}
}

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

func TestMigratePluginSelectionsV4AndAccountColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE accounts (
		 id INTEGER PRIMARY KEY AUTOINCREMENT,
		 display_name TEXT NOT NULL,
		 created_by TEXT NOT NULL DEFAULT '',
		 enabled INTEGER NOT NULL DEFAULT 1,
		 uid TEXT NOT NULL DEFAULT '',
		 stuid TEXT NOT NULL DEFAULT '',
		 mid TEXT NOT NULL DEFAULT '',
		 cn_cookie_enc TEXT NOT NULL DEFAULT '',
		 stoken_enc TEXT NOT NULL DEFAULT '',
		 os_cookie_enc TEXT NOT NULL DEFAULT '',
		 cloud_tokens_enc_json TEXT NOT NULL DEFAULT '',
		 cloud_token_keys TEXT NOT NULL DEFAULT '',
		 device_json TEXT NOT NULL DEFAULT '{}',
		 task_config_json TEXT NOT NULL DEFAULT '{}',
		 notify_email_enabled INTEGER NOT NULL DEFAULT 0,
		 notify_email TEXT NOT NULL DEFAULT '',
		 notify_on_failure INTEGER NOT NULL DEFAULT 1,
		 notify_on_captcha INTEGER NOT NULL DEFAULT 1,
		 notify_on_credential_expired INTEGER NOT NULL DEFAULT 1,
		 notify_on_success INTEGER NOT NULL DEFAULT 0,
			 created_at TEXT NOT NULL,
			 updated_at TEXT NOT NULL,
			 last_login_at TEXT,
			 last_run_at TEXT,
			 last_status TEXT,
			 last_error_type TEXT
		)`,
		`INSERT INTO accounts(display_name,created_at,updated_at) VALUES('旧账号','2026-01-01','2026-01-01')`,
		`CREATE TABLE plugin_selections (
		 id INTEGER PRIMARY KEY AUTOINCREMENT,
		 scope TEXT NOT NULL CHECK(scope IN ('global')),
		 kind TEXT NOT NULL,
		 plugin_id TEXT NOT NULL,
		 version TEXT NOT NULL,
		 sha256 TEXT NOT NULL,
		 operator TEXT NOT NULL,
		 created_at TEXT NOT NULL,
		 updated_at TEXT NOT NULL,
		 UNIQUE(scope, kind)
		)`,
		`INSERT INTO plugin_selections(scope,kind,plugin_id,version,sha256,operator,created_at,updated_at) VALUES('global','bbs','bbs-mainline','1.0.0','abc','system:bootstrap','2026-01-01','2026-01-01')`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			raw.Close()
			t.Fatal(err)
		}
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	selection, err := db.GetGlobalPluginSelection("bbs")
	if err != nil {
		t.Fatal(err)
	}
	if selection.PluginID != "bbs-mainline" || selection.AccountID != 0 {
		t.Fatalf("selection migration corrupted: %+v", selection)
	}
	account, err := db.GetAccount(1)
	if err != nil {
		t.Fatal(err)
	}
	if account.CredentialSchema != "mhy.appbbs.v2" || account.ReauthRequired {
		t.Fatalf("account migration defaults wrong: schema=%q reauth=%v", account.CredentialSchema, account.ReauthRequired)
	}
	if err := db.UpsertAccountPluginSelection(1, "bbs", "bbs-mainline", "1.0.1", "def", "test"); err != nil {
		t.Fatal(err)
	}
	override, err := db.GetAccountPluginSelection(1, "bbs")
	if err != nil || override.AccountID != 1 || override.Version != "1.0.1" {
		t.Fatalf("override=%+v err=%v", override, err)
	}
	db.Close()
	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if _, err := db2.GetGlobalPluginSelection("bbs"); err != nil {
		t.Fatalf("migration not repeatable: %v", err)
	}
}

func TestMigrateRunPluginDebugAddsRuntimeError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE run_plugin_debug (
	 id INTEGER PRIMARY KEY AUTOINCREMENT,
	 run_id INTEGER NOT NULL,
	 kind TEXT NOT NULL,
	 plugin_id TEXT NOT NULL DEFAULT '',
	 version TEXT NOT NULL DEFAULT '',
	 sha256 TEXT NOT NULL DEFAULT '',
	 status TEXT NOT NULL,
	 transcript_json TEXT NOT NULL DEFAULT '{}',
	 stderr_safe TEXT NOT NULL DEFAULT '',
	 created_at TEXT NOT NULL,
	 UNIQUE(run_id, kind)
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO run_plugin_debug(run_id,kind,status,created_at) VALUES(1,'bbs','plugin_runtime','2026-01-01')"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cols := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(run_plugin_debug)")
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
	if !cols["runtime_error"] {
		t.Fatal("migration did not add runtime_error to existing run_plugin_debug")
	}
	// 迁移前已存在的行可读，runtime_error 为空
	row, err := db.GetRunPluginDebug(1, "bbs")
	if err != nil {
		t.Fatal(err)
	}
	if row.RuntimeError != "" {
		t.Fatalf("pre-existing row runtime_error=%q, want empty", row.RuntimeError)
	}
	// 写入-读取 roundtrip
	if err := db.InsertRunPluginDebug(RunPluginDebug{RunID: 2, Kind: "bbs", PluginID: "p", Version: "1.0.0", Status: "plugin_runtime", RuntimeError: "start plugin: fork/exec: no such file"}); err != nil {
		t.Fatal(err)
	}
	row, err = db.GetRunPluginDebug(2, "bbs")
	if err != nil {
		t.Fatal(err)
	}
	if row.RuntimeError != "start plugin: fork/exec: no such file" {
		t.Fatalf("roundtrip runtime_error=%q", row.RuntimeError)
	}
	rows2, err := db.ListRunPluginDebugRange(10, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows2) != 2 {
		t.Fatalf("range query count=%d, want 2", len(rows2))
	}
	if rows2[0].RunID != 2 {
		t.Fatalf("range order wrong, first run_id=%d", rows2[0].RunID)
	}
}

func TestScheduleJobConditionalStatusUpdateLosesAfterReplan(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.CreateAccount(Account{DisplayName: "conditional job account", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	jobID, created, err := db.InsertScheduleJob(ScheduleJob{JobDate: "2026-12-07", Wave: "first", AccountID: account.ID, ScheduledAt: Now(), Status: "pending"})
	if err != nil || !created {
		t.Fatalf("insert job id=%d created=%v err=%v", jobID, created, err)
	}
	rows, err := db.UpdateScheduleJobStatusWhere(jobID, "queued", 0, "", "", "status='pending'")
	if err != nil || rows != 1 {
		t.Fatalf("first conditional claim rows=%d err=%v", rows, err)
	}
	rows, err = db.UpdateScheduleJobStatusWhere(jobID, "queued", 0, "", "", "status='pending'")
	if err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("second conditional claim must lose after status changed, rows=%d", rows)
	}
	job, err := db.GetScheduleJob(jobID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "queued" {
		t.Fatalf("losing conditional update rewrote job status: %#v", job)
	}
}
