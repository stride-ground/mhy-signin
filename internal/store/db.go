package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

const SchemaVersion = 11

const timeLayout = "2006-01-02T15:04:05.999999+00:00"

type DB struct{ *sql.DB }

var memoryDSNSequence atomic.Uint64

func FormatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func Now() string {
	return FormatTime(time.Now())
}

func Open(path string) (*DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	dsn := path
	if path == ":memory:" {
		dsn = fmt.Sprintf("file:mhy-signin-memory-%d?mode=memory&cache=shared", memoryDSNSequence.Add(1))
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA foreign_keys = ON", "PRAGMA busy_timeout = 10000"} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := Init(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db}, nil
}

func Init(db *sql.DB) error {
	if err := migrateExisting(db); err != nil {
		return err
	}
	_, err := db.Exec(schemaSQL)
	if err != nil {
		return fmt.Errorf("init schema: %w", err)
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO notification_settings(id, updated_at) VALUES(1, ?)", Now()); err != nil {
		return err
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO scheduler_settings(id, updated_at) VALUES(1, ?)", Now()); err != nil {
		return err
	}
	if err := ensureEgressRandomMaterial(db); err != nil {
		return err
	}
	_, err = db.Exec("INSERT OR REPLACE INTO schema_meta(key, value) VALUES('schema_version', ?)", fmt.Sprint(SchemaVersion))
	return err
}

func ns(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}
func ni(v sql.NullInt64) int {
	if v.Valid {
		return int(v.Int64)
	}
	return 0
}
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func nullInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func migrateExisting(db *sql.DB) error {
	if err := migratePluginSelections(db); err != nil {
		return err
	}
	for _, table := range []struct {
		name    string
		columns []struct{ column, ddl string }
	}{
		{"audit_logs", []struct{ column, ddl string }{
			{"detail_json_privileged", "ALTER TABLE audit_logs ADD COLUMN detail_json_privileged TEXT NOT NULL DEFAULT '{}'"},
		}},
		{"notification_events", []struct{ column, ddl string }{
			{"subject", "ALTER TABLE notification_events ADD COLUMN subject TEXT NOT NULL DEFAULT ''"},
			{"body", "ALTER TABLE notification_events ADD COLUMN body TEXT NOT NULL DEFAULT ''"},
			{"not_before", "ALTER TABLE notification_events ADD COLUMN not_before TEXT"},
			{"processed_at", "ALTER TABLE notification_events ADD COLUMN processed_at TEXT"},
		}},
		{"login_sessions", []struct{ column, ddl string }{
			{"bind_account_id", "ALTER TABLE login_sessions ADD COLUMN bind_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL"},
		}},
		{"accounts", []struct{ column, ddl string }{
			{"credential_schema", "ALTER TABLE accounts ADD COLUMN credential_schema TEXT NOT NULL DEFAULT 'mhy.appbbs.v2'"},
			{"reauth_required", "ALTER TABLE accounts ADD COLUMN reauth_required INTEGER NOT NULL DEFAULT 0"},
		}},
		{"web_users", []struct{ column, ddl string }{
			{"archived_at", "ALTER TABLE web_users ADD COLUMN archived_at TEXT"},
		}},
		{"run_plugin_debug", []struct{ column, ddl string }{
			{"runtime_error", "ALTER TABLE run_plugin_debug ADD COLUMN runtime_error TEXT NOT NULL DEFAULT ''"},
		}},
		{"notification_settings", []struct{ column, ddl string }{
			{"public_base_url", "ALTER TABLE notification_settings ADD COLUMN public_base_url TEXT NOT NULL DEFAULT ''"},
		}},
		{"proxies", []struct{ column, ddl string }{
			{"egress_group_label", "ALTER TABLE proxies ADD COLUMN egress_group_label TEXT NOT NULL DEFAULT ''"},
		}},
		{"schedule_jobs", []struct{ column, ddl string }{
			{"schedule_mode", "ALTER TABLE schedule_jobs ADD COLUMN schedule_mode TEXT NOT NULL DEFAULT 'legacy'"},
			{"egress_group_type", "ALTER TABLE schedule_jobs ADD COLUMN egress_group_type TEXT NOT NULL DEFAULT ''"},
			{"egress_group_key", "ALTER TABLE schedule_jobs ADD COLUMN egress_group_key TEXT NOT NULL DEFAULT ''"},
			{"egress_scope", "ALTER TABLE schedule_jobs ADD COLUMN egress_scope TEXT NOT NULL DEFAULT ''"},
			{"egress_group_position", "ALTER TABLE schedule_jobs ADD COLUMN egress_group_position INTEGER NOT NULL DEFAULT 0"},
			{"egress_gap_minutes", "ALTER TABLE schedule_jobs ADD COLUMN egress_gap_minutes INTEGER NOT NULL DEFAULT 0"},
			{"egress_jitter_seconds", "ALTER TABLE schedule_jobs ADD COLUMN egress_jitter_seconds INTEGER NOT NULL DEFAULT 0"},
			{"egress_censored_reason", "ALTER TABLE schedule_jobs ADD COLUMN egress_censored_reason TEXT NOT NULL DEFAULT ''"},
		}},
	} {
		if err := ensureColumns(db, table.name, table.columns); err != nil {
			return err
		}
	}
	return nil
}

func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	cols := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return cols, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return cols, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func migratePluginSelections(db *sql.DB) error {
	var tableName string
	err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='plugin_selections'").Scan(&tableName)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	cols, err := tableColumns(db, "plugin_selections")
	if err != nil {
		return err
	}
	if cols["account_id"] {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		"ALTER TABLE plugin_selections RENAME TO plugin_selections_v4",
		`CREATE TABLE plugin_selections (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 scope TEXT NOT NULL CHECK(scope IN ('global','account')),
 kind TEXT NOT NULL,
 account_id INTEGER REFERENCES accounts(id) ON DELETE CASCADE,
 plugin_id TEXT NOT NULL,
 version TEXT NOT NULL,
 sha256 TEXT NOT NULL,
 operator TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
)`,
		`INSERT INTO plugin_selections(id,scope,kind,account_id,plugin_id,version,sha256,operator,created_at,updated_at)
SELECT id,scope,kind,NULL,plugin_id,version,sha256,operator,created_at,updated_at FROM plugin_selections_v4`,
		"DROP TABLE plugin_selections_v4",
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func ensureColumns(db *sql.DB, table string, migrations []struct{ column, ddl string }) error {
	var tableName string
	err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&tableName)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	cols := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		cols[name] = true
	}
	rows.Close()
	for _, migration := range migrations {
		if !cols[migration.column] {
			if _, err := db.Exec(migration.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS schema_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS web_users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('admin', 'user')),
 enabled INTEGER NOT NULL DEFAULT 1,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 last_login_at TEXT,
 archived_at TEXT
);
CREATE TABLE IF NOT EXISTS accounts (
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
 credential_schema TEXT NOT NULL DEFAULT 'mhy.appbbs.v2',
 reauth_required INTEGER NOT NULL DEFAULT 0,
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
);
CREATE TABLE IF NOT EXISTS run_records (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 status TEXT NOT NULL,
 summary_json TEXT NOT NULL DEFAULT '{}',
 error_type TEXT,
 error_message_safe TEXT,
 output_tail_safe TEXT NOT NULL DEFAULT '',
 started_at TEXT NOT NULL,
 finished_at TEXT,
 duration_ms INTEGER,
 trigger_type TEXT NOT NULL DEFAULT 'manual'
);
CREATE TABLE IF NOT EXISTS notification_settings (
 id INTEGER PRIMARY KEY CHECK (id = 1),
 smtp_host TEXT NOT NULL DEFAULT '',
 smtp_port INTEGER NOT NULL DEFAULT 465,
 smtp_username TEXT NOT NULL DEFAULT '',
 smtp_password_enc TEXT NOT NULL DEFAULT '',
 smtp_use_tls INTEGER NOT NULL DEFAULT 1,
 smtp_from TEXT NOT NULL DEFAULT '',
 admin_notify_enabled INTEGER NOT NULL DEFAULT 0,
 admin_notify_email TEXT NOT NULL DEFAULT '',
 admin_notify_on_failure INTEGER NOT NULL DEFAULT 1,
 admin_notify_on_captcha INTEGER NOT NULL DEFAULT 1,
 admin_notify_on_credential_expired INTEGER NOT NULL DEFAULT 1,
 admin_notify_digest INTEGER NOT NULL DEFAULT 0,
 rate_limit_minutes INTEGER NOT NULL DEFAULT 360,
 public_base_url TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS login_sessions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 flow TEXT NOT NULL,
 ticket TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL,
 qr_url TEXT NOT NULL DEFAULT '',
 device_id TEXT NOT NULL DEFAULT '',
 credentials_enc_json TEXT NOT NULL DEFAULT '',
 display_name TEXT NOT NULL DEFAULT '',
 created_by TEXT NOT NULL DEFAULT '',
 bind_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
 result_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
 error_message_safe TEXT,
 created_at TEXT NOT NULL,
 expires_at TEXT
);
CREATE TABLE IF NOT EXISTS audit_logs (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 actor TEXT NOT NULL,
 action TEXT NOT NULL,
 target_type TEXT NOT NULL DEFAULT '',
 target_id TEXT NOT NULL DEFAULT '',
 ip TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 detail_json_safe TEXT NOT NULL DEFAULT '{}',
 detail_json_privileged TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS notification_events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 account_id INTEGER REFERENCES accounts(id) ON DELETE CASCADE,
 event_type TEXT NOT NULL,
 recipient TEXT NOT NULL,
 status TEXT NOT NULL,
 error_message_safe TEXT,
 subject TEXT NOT NULL DEFAULT '',
 body TEXT NOT NULL DEFAULT '',
 not_before TEXT,
 processed_at TEXT,
 created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS schedule_jobs (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 job_date TEXT NOT NULL,
 wave TEXT NOT NULL CHECK(wave IN ('first', 'retry')),
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 slot_index INTEGER,
 scheduled_at TEXT NOT NULL,
 status TEXT NOT NULL,
 run_id INTEGER REFERENCES run_records(id) ON DELETE SET NULL,
 parent_job_id INTEGER REFERENCES schedule_jobs(id) ON DELETE SET NULL,
 result_status TEXT,
 result_error_type TEXT,
 schedule_mode TEXT NOT NULL DEFAULT 'legacy',
 egress_group_type TEXT NOT NULL DEFAULT '',
 egress_group_key TEXT NOT NULL DEFAULT '',
 egress_scope TEXT NOT NULL DEFAULT '',
 egress_group_position INTEGER NOT NULL DEFAULT 0,
 egress_gap_minutes INTEGER NOT NULL DEFAULT 0,
 egress_jitter_seconds INTEGER NOT NULL DEFAULT 0,
 egress_censored_reason TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(job_date, wave, account_id)
);
CREATE TABLE IF NOT EXISTS scheduler_settings (
 id INTEGER PRIMARY KEY CHECK(id = 1),
 egress_gap_experiment_enabled INTEGER NOT NULL DEFAULT 0,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS log_access_tokens (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL,
 token_hash TEXT NOT NULL UNIQUE,
 token_prefix TEXT NOT NULL,
 created_by TEXT NOT NULL,
 created_at TEXT NOT NULL,
 expires_at TEXT NOT NULL,
 usage_limit INTEGER NOT NULL DEFAULT 0 CHECK(usage_limit >= 0),
 use_count INTEGER NOT NULL DEFAULT 0 CHECK(use_count >= 0),
 last_used_at TEXT,
 last_used_ip TEXT NOT NULL DEFAULT '',
 revoked_at TEXT,
 log_types_json TEXT NOT NULL,
 date_from TEXT,
 date_to TEXT
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_schedule_jobs_unique_slot ON schedule_jobs(job_date, wave, slot_index) WHERE slot_index IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_schedule_jobs_due ON schedule_jobs(status, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_run_records_account ON run_records(account_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_notification_events_rate ON notification_events(account_id, event_type, recipient, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_notification_events_due ON notification_events(status, not_before);
CREATE INDEX IF NOT EXISTS idx_log_access_tokens_expiry ON log_access_tokens(expires_at);
CREATE TABLE IF NOT EXISTS agent_announcements (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 title TEXT NOT NULL,
 body TEXT NOT NULL,
 created_by TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_announcements_id ON agent_announcements(id DESC);

CREATE TABLE IF NOT EXISTS plugin_selections (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 scope TEXT NOT NULL CHECK(scope IN ('global','account')),
 kind TEXT NOT NULL,
 account_id INTEGER REFERENCES accounts(id) ON DELETE CASCADE,
 plugin_id TEXT NOT NULL,
 version TEXT NOT NULL,
 sha256 TEXT NOT NULL,
 operator TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_plugin_selections_global ON plugin_selections(scope,kind) WHERE scope='global';
CREATE UNIQUE INDEX IF NOT EXISTS idx_plugin_selections_account ON plugin_selections(scope,kind,account_id) WHERE scope='account';
CREATE TABLE IF NOT EXISTS run_plugin_debug (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 run_id INTEGER NOT NULL REFERENCES run_records(id) ON DELETE CASCADE,
 kind TEXT NOT NULL,
 plugin_id TEXT NOT NULL DEFAULT '',
 version TEXT NOT NULL DEFAULT '',
 sha256 TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL,
 runtime_error TEXT NOT NULL DEFAULT '',
 transcript_json TEXT NOT NULL DEFAULT '{}',
 stderr_safe TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 UNIQUE(run_id, kind)
);
CREATE TABLE IF NOT EXISTS runtime_state (
 key TEXT PRIMARY KEY,
 value TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_run_plugin_debug_run ON run_plugin_debug(run_id, kind);

CREATE TABLE IF NOT EXISTS proxies (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL UNIQUE,
 scheme TEXT NOT NULL CHECK(scheme IN ('http','https','socks5','socks5h')),
 host TEXT NOT NULL,
 port INTEGER NOT NULL CHECK(port >= 1 AND port <= 65535),
 username TEXT NOT NULL DEFAULT '',
 password_enc TEXT NOT NULL DEFAULT '',
 egress_group_label TEXT NOT NULL DEFAULT '',
 enabled INTEGER NOT NULL DEFAULT 1,
 last_test_at TEXT,
 last_test_ok INTEGER,
 last_test_error_safe TEXT NOT NULL DEFAULT '',
 created_by TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_proxies_enabled ON proxies(enabled, id);

CREATE TABLE IF NOT EXISTS account_proxy_assignments (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('bbs','game.cn','session_prep')),
 mode TEXT NOT NULL DEFAULT 'system' CHECK(mode IN ('system','direct','proxy')),
 proxy_id INTEGER REFERENCES proxies(id) ON DELETE SET NULL,
 failure_policy TEXT NOT NULL DEFAULT 'fallback_direct' CHECK(failure_policy IN ('fallback_direct','fail_closed')),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(account_id, kind)
);
CREATE INDEX IF NOT EXISTS idx_account_proxy_assignments_proxy ON account_proxy_assignments(proxy_id);

CREATE TABLE IF NOT EXISTS captcha_recoveries (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 origin_run_id INTEGER,
 kind TEXT NOT NULL DEFAULT 'bbs',
 state TEXT NOT NULL DEFAULT 'issued',
 exec_state TEXT NOT NULL DEFAULT 'idle',
 bootstrap_token_hash TEXT NOT NULL DEFAULT '',
 bootstrap_expires_at TEXT,
 bootstrap_exchanged_at TEXT,
 bootstrap_attempts INTEGER NOT NULL DEFAULT 0,
 resend_count INTEGER NOT NULL DEFAULT 0,
 notification_event_id INTEGER,
 session_token_hash TEXT NOT NULL DEFAULT '',
 session_expires_at TEXT,
 session_csrf_hash TEXT NOT NULL DEFAULT '',
 challenge_version TEXT NOT NULL DEFAULT '',
 challenge_payload TEXT NOT NULL DEFAULT '',
 challenge_created_at TEXT,
 challenge_refreshes INTEGER NOT NULL DEFAULT 0,
 resolution_payload TEXT NOT NULL DEFAULT '',
 phase1_run_id INTEGER,
 phase2_run_id INTEGER,
 result_status TEXT NOT NULL DEFAULT '',
 result_detail_safe TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_captcha_recoveries_account ON captcha_recoveries(account_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_captcha_recoveries_event ON captcha_recoveries(notification_event_id);
CREATE INDEX IF NOT EXISTS idx_captcha_recoveries_phase1 ON captcha_recoveries(phase1_run_id);
CREATE INDEX IF NOT EXISTS idx_captcha_recoveries_phase2 ON captcha_recoveries(phase2_run_id);

`
