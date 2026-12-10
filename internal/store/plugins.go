package store

import (
	"database/sql"
	"errors"
)

func (db *DB) UpsertGlobalPluginSelection(kind, pluginID, version, sha256, operator string) error {
	now := Now()
	_, err := db.Exec(`INSERT INTO plugin_selections(scope,kind,plugin_id,version,sha256,operator,created_at,updated_at)
VALUES('global',?,?,?,?,?,?,?)
ON CONFLICT(scope,kind) DO UPDATE SET plugin_id=excluded.plugin_id,version=excluded.version,sha256=excluded.sha256,operator=excluded.operator,updated_at=excluded.updated_at`, kind, pluginID, version, sha256, operator, now, now)
	return err
}

func (db *DB) GetGlobalPluginSelection(kind string) (PluginSelection, error) {
	var out PluginSelection
	err := db.QueryRow("SELECT id,scope,kind,plugin_id,version,sha256,operator,created_at,updated_at FROM plugin_selections WHERE scope='global' AND kind=?", kind).Scan(&out.ID, &out.Scope, &out.Kind, &out.PluginID, &out.Version, &out.SHA256, &out.Operator, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (db *DB) InsertRunPluginDebug(row RunPluginDebug) error {
	if row.TranscriptJSON == "" {
		row.TranscriptJSON = "{}"
	}
	_, err := db.Exec(`INSERT INTO run_plugin_debug(run_id,kind,plugin_id,version,sha256,status,transcript_json,stderr_safe,created_at)
VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(run_id,kind) DO UPDATE SET plugin_id=excluded.plugin_id,version=excluded.version,sha256=excluded.sha256,status=excluded.status,transcript_json=excluded.transcript_json,stderr_safe=excluded.stderr_safe`, row.RunID, row.Kind, row.PluginID, row.Version, row.SHA256, row.Status, row.TranscriptJSON, row.StderrSafe, Now())
	return err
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
