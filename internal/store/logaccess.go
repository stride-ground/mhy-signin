package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrLogAccessTokenExpired = errors.New("log access token expired")
var ErrLogAccessTokenRevoked = errors.New("log access token revoked")
var ErrLogAccessTokenExhausted = errors.New("log access token exhausted")
var ErrLogAccessTokenInvalid = errors.New("log access token invalid")

var LogAccessTypes = []string{"run_records", "audit_logs", "audit_logs_privileged", "notification_events", "schedule_jobs", "login_sessions", "plugin_diagnostics", "plugin_observations", "plugin_debug_transcripts"}

func ValidLogAccessType(value string) bool {
	for _, item := range LogAccessTypes {
		if value == item {
			return true
		}
	}
	return false
}

func NormalizeLogAccessTypes(input []string) ([]string, []string) {
	seen := map[string]bool{}
	for _, value := range input {
		seen[strings.TrimSpace(value)] = true
	}
	valid := []string{}
	invalid := []string{}
	for _, item := range LogAccessTypes {
		if seen[item] {
			valid = append(valid, item)
		}
	}
	for value := range seen {
		if value != "" && !ValidLogAccessType(value) {
			invalid = append(invalid, value)
		}
	}
	return valid, invalid
}

const logAccessTokenCols = "id,name,token_hash,token_prefix,created_by,created_at,expires_at,usage_limit,use_count,last_used_at,last_used_ip,revoked_at,log_types_json,date_from,date_to"

func scanLogAccessToken(row interface{ Scan(...any) error }) (LogAccessToken, error) {
	var t LogAccessToken
	var lastUsedAt, revokedAt, dateFrom, dateTo sql.NullString
	err := row.Scan(&t.ID, &t.Name, &t.TokenHash, &t.TokenPrefix, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &t.UsageLimit, &t.UseCount, &lastUsedAt, &t.LastUsedIP, &revokedAt, &t.LogTypesJSON, &dateFrom, &dateTo)
	t.LastUsedAt = ns(lastUsedAt)
	t.RevokedAt = ns(revokedAt)
	t.DateFrom = ns(dateFrom)
	t.DateTo = ns(dateTo)
	t.LogTypes = []string{}
	if t.LogTypesJSON != "" {
		_ = json.Unmarshal([]byte(t.LogTypesJSON), &t.LogTypes)
	}
	return t, err
}

func (db *DB) CreateLogAccessToken(t LogAccessToken) (LogAccessToken, error) {
	if t.LogTypesJSON == "" {
		encoded, _ := json.Marshal(t.LogTypes)
		t.LogTypesJSON = string(encoded)
	}
	res, err := db.Exec(`INSERT INTO log_access_tokens(name,token_hash,token_prefix,created_by,created_at,expires_at,usage_limit,use_count,log_types_json,date_from,date_to) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, t.Name, t.TokenHash, t.TokenPrefix, t.CreatedBy, Now(), t.ExpiresAt, t.UsageLimit, 0, t.LogTypesJSON, nullString(t.DateFrom), nullString(t.DateTo))
	if err != nil {
		return t, err
	}
	id, _ := res.LastInsertId()
	return db.GetLogAccessToken(id)
}

func (db *DB) GetLogAccessToken(id int64) (LogAccessToken, error) {
	t, err := scanLogAccessToken(db.QueryRow("SELECT "+logAccessTokenCols+" FROM log_access_tokens WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (db *DB) GetLogAccessTokenByHash(hash string) (LogAccessToken, error) {
	t, err := scanLogAccessToken(db.QueryRow("SELECT "+logAccessTokenCols+" FROM log_access_tokens WHERE token_hash=?", hash))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (db *DB) ListLogAccessTokens() ([]LogAccessToken, error) {
	rows, err := db.Query("SELECT " + logAccessTokenCols + " FROM log_access_tokens ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogAccessToken{}
	for rows.Next() {
		t, err := scanLogAccessToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (db *DB) ConsumeLogAccessToken(hash, ip string) (LogAccessToken, error) {
	t, err := db.GetLogAccessTokenByHash(hash)
	if err != nil {
		return t, err
	}
	if t.RevokedAt != "" {
		return t, ErrLogAccessTokenRevoked
	}
	expiresAt, parseErr := time.Parse(time.RFC3339Nano, t.ExpiresAt)
	if parseErr != nil {
		return t, ErrLogAccessTokenInvalid
	}
	if !time.Now().UTC().Before(expiresAt) {
		return t, ErrLogAccessTokenExpired
	}
	if t.UsageLimit > 0 && t.UseCount >= t.UsageLimit {
		return t, ErrLogAccessTokenExhausted
	}
	usedAt := Now()
	res, err := db.Exec(`UPDATE log_access_tokens SET use_count=use_count+1,last_used_at=?,last_used_ip=? WHERE id=? AND revoked_at IS NULL AND (usage_limit=0 OR use_count<usage_limit)`, usedAt, ip, t.ID)
	if err != nil {
		return t, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return t, ErrLogAccessTokenExhausted
	}
	t.UseCount++
	t.LastUsedAt = usedAt
	t.LastUsedIP = ip
	return t, nil
}

func (db *DB) RevokeLogAccessToken(id int64) (LogAccessToken, error) {
	t, err := db.GetLogAccessToken(id)
	if err != nil {
		return t, err
	}
	if t.RevokedAt == "" {
		if _, err := db.Exec("UPDATE log_access_tokens SET revoked_at=? WHERE id=?", Now(), id); err != nil {
			return t, err
		}
	}
	return db.GetLogAccessToken(id)
}

func logLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	if limit > 500 {
		return 500
	}
	return limit
}

func logAccessRangeLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	if limit > 501 {
		return 501
	}
	return limit
}

func optionalBeforeID(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	return values[0]
}

func addBeforeIDFilter(where string, args []any, beforeID int64) (string, []any) {
	if beforeID > 0 {
		where += " AND id<?"
		args = append(args, beforeID)
	}
	return where, args
}

func timeRangeFilter(column, fromUTC, toUTC string) (string, []any) {
	clause := strings.Builder{}
	args := []any{}
	if fromUTC != "" {
		clause.WriteString(" AND datetime(" + column + ") >= datetime(?)")
		args = append(args, fromUTC)
	}
	if toUTC != "" {
		clause.WriteString(" AND datetime(" + column + ") < datetime(?)")
		args = append(args, toUTC)
	}
	return clause.String(), args
}

func (db *DB) ListAuditLogsRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]AuditLog, error) {
	where, args := timeRangeFilter("created_at", fromUTC, toUTC)
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT "+auditCols+" FROM audit_logs WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditLog{}
	for rows.Next() {
		a, err := scanAuditLog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (db *DB) ListRunRecordsRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]RunRecord, error) {
	return db.ListRunRecordsRangeForRun(limit, fromUTC, toUTC, 0, beforeIDs...)
}

func (db *DB) ListRunRecordsRangeForRun(limit int, fromUTC, toUTC string, runID int64, beforeIDs ...int64) ([]RunRecord, error) {
	where, args := timeRangeFilter("started_at", fromUTC, toUTC)
	if runID > 0 {
		where += " AND id=?"
		args = append(args, runID)
	}
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT "+runCols+" FROM run_records WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunRecord{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (db *DB) ListNotificationEventsRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]NotificationEvent, error) {
	where, args := timeRangeFilter("created_at", fromUTC, toUTC)
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT id,account_id,event_type,recipient,status,error_message_safe,subject,body,not_before,processed_at,created_at FROM notification_events WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationEvent{}
	for rows.Next() {
		var e NotificationEvent
		var aid sql.NullInt64
		var em, nb, pa sql.NullString
		if err := rows.Scan(&e.ID, &aid, &e.EventType, &e.Recipient, &e.Status, &em, &e.Subject, &e.Body, &nb, &pa, &e.CreatedAt); err != nil {
			return nil, err
		}
		if aid.Valid {
			e.AccountID = aid.Int64
		}
		e.ErrorMessageSafe = ns(em)
		e.NotBefore = ns(nb)
		e.ProcessedAt = ns(pa)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (db *DB) ListScheduleJobsRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]ScheduleJob, error) {
	where, args := timeRangeFilter("scheduled_at", fromUTC, toUTC)
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) ListLoginSessionsRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]LoginSession, error) {
	where, args := timeRangeFilter("created_at", fromUTC, toUTC)
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT "+loginCols+" FROM login_sessions WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LoginSession{}
	for rows.Next() {
		s, err := scanLogin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (db *DB) ListRunPluginDebugRange(limit int, fromUTC, toUTC string, beforeIDs ...int64) ([]RunPluginDebug, error) {
	return db.ListRunPluginDebugRangeForRun(limit, fromUTC, toUTC, 0, beforeIDs...)
}

func (db *DB) ListRunPluginDebugRangeForRun(limit int, fromUTC, toUTC string, runID int64, beforeIDs ...int64) ([]RunPluginDebug, error) {
	where, args := timeRangeFilter("created_at", fromUTC, toUTC)
	if runID > 0 {
		where += " AND run_id=?"
		args = append(args, runID)
	}
	where, args = addBeforeIDFilter(where, args, optionalBeforeID(beforeIDs))
	args = append(args, logAccessRangeLimit(limit))
	rows, err := db.Query("SELECT id,run_id,kind,plugin_id,version,sha256,status,runtime_error,transcript_json,stderr_safe,created_at FROM run_plugin_debug WHERE 1=1"+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunPluginDebug{}
	for rows.Next() {
		var row RunPluginDebug
		if err := rows.Scan(&row.ID, &row.RunID, &row.Kind, &row.PluginID, &row.Version, &row.SHA256, &row.Status, &row.RuntimeError, &row.TranscriptJSON, &row.StderrSafe, &row.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
