package store

import (
	"database/sql"
	"errors"
)

const pluginSelectionCols = "id,scope,kind,account_id,plugin_id,version,sha256,operator,created_at,updated_at"

func scanPluginSelection(row interface{ Scan(...any) error }) (PluginSelection, error) {
	var out PluginSelection
	var accountID sql.NullInt64
	err := row.Scan(&out.ID, &out.Scope, &out.Kind, &accountID, &out.PluginID, &out.Version, &out.SHA256, &out.Operator, &out.CreatedAt, &out.UpdatedAt)
	if accountID.Valid {
		out.AccountID = accountID.Int64
	}
	return out, err
}

func upsertPluginSelection(db *DB, scope, kind string, accountID int64, pluginID, version, sha256, operator string) error {
	now := Now()
	var res sql.Result
	var err error
	if scope == "global" {
		res, err = db.Exec("UPDATE plugin_selections SET plugin_id=?,version=?,sha256=?,operator=?,updated_at=? WHERE scope='global' AND kind=?", pluginID, version, sha256, operator, now, kind)
	} else {
		res, err = db.Exec("UPDATE plugin_selections SET plugin_id=?,version=?,sha256=?,operator=?,updated_at=? WHERE scope='account' AND kind=? AND account_id=?", pluginID, version, sha256, operator, now, kind, accountID)
	}
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected > 0 {
		return nil
	}
	var account any
	if scope == "account" {
		account = accountID
	}
	_, err = db.Exec(`INSERT INTO plugin_selections(scope,kind,account_id,plugin_id,version,sha256,operator,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?)`, scope, kind, account, pluginID, version, sha256, operator, now, now)
	return err
}

func (db *DB) UpsertGlobalPluginSelection(kind, pluginID, version, sha256, operator string) error {
	return upsertPluginSelection(db, "global", kind, 0, pluginID, version, sha256, operator)
}

func (db *DB) UpsertAccountPluginSelection(accountID int64, kind, pluginID, version, sha256, operator string) error {
	return upsertPluginSelection(db, "account", kind, accountID, pluginID, version, sha256, operator)
}

func (db *DB) GetGlobalPluginSelection(kind string) (PluginSelection, error) {
	out, err := scanPluginSelection(db.QueryRow("SELECT "+pluginSelectionCols+" FROM plugin_selections WHERE scope='global' AND kind=?", kind))
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (db *DB) GetAccountPluginSelection(accountID int64, kind string) (PluginSelection, error) {
	out, err := scanPluginSelection(db.QueryRow("SELECT "+pluginSelectionCols+" FROM plugin_selections WHERE scope='account' AND account_id=? AND kind=?", accountID, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (db *DB) ListPluginSelections(kind string) ([]PluginSelection, error) {
	q := "SELECT " + pluginSelectionCols + " FROM plugin_selections"
	args := []any{}
	if kind != "" {
		q += " WHERE kind=?"
		args = append(args, kind)
	}
	q += " ORDER BY scope,kind,account_id"
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PluginSelection{}
	for rows.Next() {
		item, err := scanPluginSelection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func deleteSelection(db *DB, where string, args ...any) error {
	res, err := db.Exec("DELETE FROM plugin_selections WHERE "+where, args...)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteGlobalPluginSelection(kind string) error {
	return deleteSelection(db, "scope='global' AND kind=?", kind)
}

func (db *DB) DeleteAccountPluginSelection(accountID int64, kind string) error {
	return deleteSelection(db, "scope='account' AND account_id=? AND kind=?", accountID, kind)
}

func (db *DB) InsertRunPluginDebug(row RunPluginDebug) error {
	if row.TranscriptJSON == "" {
		row.TranscriptJSON = "{}"
	}
	_, err := db.Exec(`INSERT INTO run_plugin_debug(run_id,kind,plugin_id,version,sha256,status,runtime_error,transcript_json,stderr_safe,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(run_id,kind) DO UPDATE SET plugin_id=excluded.plugin_id,version=excluded.version,sha256=excluded.sha256,status=excluded.status,runtime_error=excluded.runtime_error,transcript_json=excluded.transcript_json,stderr_safe=excluded.stderr_safe`, row.RunID, row.Kind, row.PluginID, row.Version, row.SHA256, row.Status, row.RuntimeError, row.TranscriptJSON, row.StderrSafe, Now())
	return err
}

func (db *DB) GetRunPluginDebug(runID int64, kind string) (RunPluginDebug, error) {
	var out RunPluginDebug
	err := db.QueryRow("SELECT id,run_id,kind,plugin_id,version,sha256,status,runtime_error,transcript_json,stderr_safe,created_at FROM run_plugin_debug WHERE run_id=? AND kind=?", runID, kind).Scan(&out.ID, &out.RunID, &out.Kind, &out.PluginID, &out.Version, &out.SHA256, &out.Status, &out.RuntimeError, &out.TranscriptJSON, &out.StderrSafe, &out.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (db *DB) ListRunPluginDebug(runID int64) ([]RunPluginDebug, error) {
	rows, err := db.Query("SELECT id,run_id,kind,plugin_id,version,sha256,status,runtime_error,transcript_json,stderr_safe,created_at FROM run_plugin_debug WHERE run_id=? ORDER BY kind", runID)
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

func (db *DB) SetRuntimeState(key, value string) error {
	_, err := db.Exec("INSERT INTO runtime_state(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at", key, value, Now())
	return err
}

func (db *DB) GetRuntimeState(key string) (string, error) {
	var value string
	err := db.QueryRow("SELECT value FROM runtime_state WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return value, err
}
