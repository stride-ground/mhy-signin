package store

import (
	"database/sql"
	"errors"
)

const runCols = "id,account_id,status,summary_json,error_type,error_message_safe,output_tail_safe,started_at,finished_at,duration_ms,trigger_type"

func scanRun(row interface{ Scan(...any) error }) (RunRecord, error) {
	var r RunRecord
	var et, em, fin sql.NullString
	var dur sql.NullInt64
	err := row.Scan(&r.ID, &r.AccountID, &r.Status, &r.SummaryJSON, &et, &em, &r.OutputTailSafe, &r.StartedAt, &fin, &dur, &r.TriggerType)
	r.ErrorType = ns(et)
	r.ErrorMessageSafe = ns(em)
	r.FinishedAt = ns(fin)
	r.DurationMS = ni(dur)
	return r, err
}

func (db *DB) CreateRun(accountID int64, triggerType string) (RunRecord, error) {
	now := Now()
	res, err := db.Exec("INSERT INTO run_records(account_id,status,summary_json,started_at,trigger_type) VALUES(?,'running','{}',?,?)", accountID, now, triggerType)
	if err != nil {
		return RunRecord{}, err
	}
	id, _ := res.LastInsertId()
	return db.GetRun(id)
}

func (db *DB) FinishRun(id int64, status, summaryJSON, errorType, errorMessage, outputTail string, durationMS int) error {
	_, err := db.Exec("UPDATE run_records SET status=?,summary_json=?,error_type=?,error_message_safe=?,output_tail_safe=?,finished_at=?,duration_ms=? WHERE id=?", status, summaryJSON, nullString(errorType), nullString(errorMessage), outputTail, Now(), durationMS, id)
	return err
}

func getRun(exec SQLExecutor, id int64) (RunRecord, error) {
	r, err := scanRun(exec.QueryRow("SELECT "+runCols+" FROM run_records WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (db *DB) GetRun(id int64) (RunRecord, error) {
	return getRun(db, id)
}

func GetRunTx(tx *sql.Tx, id int64) (RunRecord, error) {
	return getRun(tx, id)
}

func (db *DB) ListRunningRuns() ([]RunRecord, error) {
	rows, err := db.Query("SELECT " + runCols + " FROM run_records WHERE status='running' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunRecord{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func FinishRunIfRunningTx(tx *sql.Tx, id int64, status, summaryJSON, errorType, errorMessage, outputTail, finishedAt string, durationMS int) (int64, error) {
	res, err := tx.Exec("UPDATE run_records SET status=?,summary_json=?,error_type=?,error_message_safe=?,output_tail_safe=?,finished_at=?,duration_ms=? WHERE id=? AND status='running'", status, summaryJSON, nullString(errorType), nullString(errorMessage), outputTail, finishedAt, durationMS, id)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (db *DB) ListRunsForAccount(accountID int64, limit int) ([]RunRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := db.Query("SELECT "+runCols+" FROM run_records WHERE account_id=? ORDER BY started_at DESC LIMIT ?", accountID, limit)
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

func (db *DB) LatestRunForAccount(accountID int64) (RunRecord, error) {
	r, err := scanRun(db.QueryRow("SELECT "+runCols+" FROM run_records WHERE account_id=? ORDER BY id DESC LIMIT 1", accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}
