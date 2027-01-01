package store

import (
	"database/sql"
	"errors"
)

func (db *DB) CreateNotificationEvent(e NotificationEvent) (int64, error) {
	res, err := db.Exec("INSERT INTO notification_events(account_id,event_type,recipient,status,subject,body,not_before,created_at) VALUES(?,?,?,?,?,?,?,?)", nullInt(int(e.AccountID)), e.EventType, e.Recipient, e.Status, e.Subject, e.Body, nullString(e.NotBefore), Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func scanNotificationEvent(row interface{ Scan(...any) error }) (NotificationEvent, error) {
	var e NotificationEvent
	var aid sql.NullInt64
	var em, nb, pa sql.NullString
	err := row.Scan(&e.ID, &aid, &e.EventType, &e.Recipient, &e.Status, &em, &e.Subject, &e.Body, &nb, &pa, &e.CreatedAt)
	if aid.Valid {
		e.AccountID = aid.Int64
	}
	e.ErrorMessageSafe = ns(em)
	e.NotBefore = ns(nb)
	e.ProcessedAt = ns(pa)
	return e, err
}

func (db *DB) ListNotificationEvents(limit int) ([]NotificationEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT id,account_id,event_type,recipient,status,error_message_safe,subject,body,not_before,processed_at,created_at FROM notification_events ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationEvent{}
	for rows.Next() {
		e, err := scanNotificationEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (db *DB) DueNotificationEvents(now string, limit int) ([]NotificationEvent, error) {
	rows, err := db.Query("SELECT id,account_id,event_type,recipient,status,error_message_safe,subject,body,not_before,processed_at,created_at FROM notification_events WHERE status='pending' AND (not_before IS NULL OR not_before<=?) ORDER BY id LIMIT ?", now, limit)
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
func (db *DB) MarkNotificationEvent(id int64, status, errorMessage string) error {
	_, err := db.Exec("UPDATE notification_events SET status=?,error_message_safe=?,processed_at=? WHERE id=?", status, nullString(errorMessage), Now(), id)
	return err
}
func (db *DB) CountPendingNotifications() (int, error) {
	var n int
	err := db.QueryRow("SELECT COUNT(*) FROM notification_events WHERE status='pending'").Scan(&n)
	return n, err
}

const jobCols = "id,job_date,wave,account_id,slot_index,scheduled_at,status,run_id,parent_job_id,result_status,result_error_type,schedule_mode,egress_group_type,egress_group_key,egress_scope,egress_group_position,egress_gap_minutes,egress_jitter_seconds,egress_censored_reason,created_at,updated_at"

func scanJob(row interface{ Scan(...any) error }) (ScheduleJob, error) {
	var j ScheduleJob
	var slot, run, parent sql.NullInt64
	var rs, re sql.NullString
	err := row.Scan(&j.ID, &j.JobDate, &j.Wave, &j.AccountID, &slot, &j.ScheduledAt, &j.Status, &run, &parent, &rs, &re, &j.ScheduleMode, &j.EgressGroupType, &j.EgressGroupKey, &j.EgressScope, &j.EgressGroupPosition, &j.EgressGapMinutes, &j.EgressJitterSeconds, &j.EgressCensoredReason, &j.CreatedAt, &j.UpdatedAt)
	j.SlotIndex = ni(slot)
	j.SlotValid = slot.Valid
	j.RunID = 0
	if run.Valid {
		j.RunID = run.Int64
	}
	if parent.Valid {
		j.ParentJobID = parent.Int64
	}
	j.ResultStatus = ns(rs)
	j.ResultErrorType = ns(re)
	return j, err
}

func slotValue(j ScheduleJob) any {
	if !j.SlotValid {
		return nil
	}
	return j.SlotIndex
}

func insertScheduleJob(exec SQLExecutor, j ScheduleJob) (int64, bool, error) {
	now := Now()
	if j.ScheduleMode == "" {
		j.ScheduleMode = "legacy"
	}
	res, err := exec.Exec(`INSERT OR IGNORE INTO schedule_jobs(job_date,wave,account_id,slot_index,scheduled_at,status,run_id,parent_job_id,result_error_type,schedule_mode,egress_group_type,egress_group_key,egress_scope,egress_group_position,egress_gap_minutes,egress_jitter_seconds,egress_censored_reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, j.JobDate, j.Wave, j.AccountID, slotValue(j), j.ScheduledAt, j.Status, nullInt(int(j.RunID)), nullInt(int(j.ParentJobID)), nullString(j.ResultErrorType), j.ScheduleMode, j.EgressGroupType, j.EgressGroupKey, j.EgressScope, j.EgressGroupPosition, j.EgressGapMinutes, j.EgressJitterSeconds, j.EgressCensoredReason, now, now)
	if err != nil {
		return 0, false, err
	}
	var id int64
	err = exec.QueryRow("SELECT id FROM schedule_jobs WHERE job_date=? AND wave=? AND account_id=?", j.JobDate, j.Wave, j.AccountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	affected, _ := res.RowsAffected()
	return id, affected == 1, nil
}

func (db *DB) InsertScheduleJob(j ScheduleJob) (int64, bool, error) {
	return insertScheduleJob(db, j)
}

func InsertScheduleJobTx(tx *sql.Tx, j ScheduleJob) (int64, bool, error) {
	return insertScheduleJob(tx, j)
}

func (db *DB) DueScheduleJobs(now string, limit int) ([]ScheduleJob, error) {
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE status='pending' AND scheduled_at<=? ORDER BY scheduled_at LIMIT ?", now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
func (db *DB) DueScheduleJobsExcluding(now string, limit int, excludeIDs []int64) ([]ScheduleJob, error) {
	if len(excludeIDs) == 0 {
		return db.DueScheduleJobs(now, limit)
	}
	placeholders := ""
	args := []any{now}
	for i, id := range excludeIDs {
		if i > 0 {
			placeholders += ","
		}
		placeholders += "?"
		args = append(args, id)
	}
	args = append(args, limit)
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE status='pending' AND scheduled_at<=? AND id NOT IN ("+placeholders+") ORDER BY scheduled_at LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) ListScheduleJobs(day string, limit int) ([]ScheduleJob, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE job_date=? ORDER BY scheduled_at LIMIT ?", day, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func listScheduleJobsAll(exec SQLExecutor, day string) ([]ScheduleJob, error) {
	rows, err := exec.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE job_date=? ORDER BY scheduled_at,id", day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) ListScheduleJobsAll(day string) ([]ScheduleJob, error) {
	return listScheduleJobsAll(db, day)
}

func ListScheduleJobsAllTx(tx *sql.Tx, day string) ([]ScheduleJob, error) {
	return listScheduleJobsAll(tx, day)
}

func (db *DB) ListScheduleJobsByStatus(status string, limit int) ([]ScheduleJob, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE status=? ORDER BY scheduled_at LIMIT ?", status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) ListScheduleJobsByStatusAll(status string) ([]ScheduleJob, error) {
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE status=? ORDER BY scheduled_at,id", status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) ListUpcomingScheduleJobs(day string, limit int) ([]ScheduleJob, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT "+jobCols+" FROM schedule_jobs WHERE job_date>=? ORDER BY scheduled_at LIMIT ?", day, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (db *DB) GetScheduleJob(id int64) (ScheduleJob, error) {
	j, e := scanJob(db.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE id=?", id))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}
func (db *DB) UpdateScheduleJobStatus(id int64, status string, runID int64, resultStatus, resultError string) error {
	_, err := db.Exec("UPDATE schedule_jobs SET status=?,run_id=?,result_status=?,result_error_type=?,updated_at=? WHERE id=?", status, nullInt(int(runID)), nullString(resultStatus), nullString(resultError), Now(), id)
	return err
}

func updateScheduleJobStatusWhere(exec SQLExecutor, id int64, status string, runID int64, resultStatus, resultError, where string, args ...any) (int64, error) {
	args = append([]any{status, nullInt(int(runID)), nullString(resultStatus), nullString(resultError), Now(), id}, args...)
	res, err := exec.Exec("UPDATE schedule_jobs SET status=?,run_id=?,result_status=?,result_error_type=?,updated_at=? WHERE id=? AND "+where, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (db *DB) UpdateScheduleJobStatusWhere(id int64, status string, runID int64, resultStatus, resultError, where string, args ...any) (int64, error) {
	return updateScheduleJobStatusWhere(db, id, status, runID, resultStatus, resultError, where, args...)
}

func UpdateScheduleJobStatusWhereTx(tx *sql.Tx, id int64, status string, runID int64, resultStatus, resultError, where string, args ...any) (int64, error) {
	return updateScheduleJobStatusWhere(tx, id, status, runID, resultStatus, resultError, where, args...)
}

func deleteScheduleJob(exec SQLExecutor, id int64) error {
	_, err := exec.Exec("DELETE FROM schedule_jobs WHERE id=?", id)
	return err
}

func (db *DB) DeleteScheduleJob(id int64) error {
	return deleteScheduleJob(db, id)
}

func DeleteScheduleJobTx(tx *sql.Tx, id int64) error {
	return deleteScheduleJob(tx, id)
}

func firstWaveJob(exec SQLExecutor, day string, accountID int64) (ScheduleJob, error) {
	j, e := scanJob(exec.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE job_date=? AND wave='first' AND account_id=?", day, accountID))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}

func FirstWaveJobTx(tx *sql.Tx, day string, accountID int64) (ScheduleJob, error) {
	return firstWaveJob(tx, day, accountID)
}

func getScheduleJobByRunID(exec SQLExecutor, runID int64) (ScheduleJob, error) {
	j, e := scanJob(exec.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE run_id=? ORDER BY id DESC LIMIT 1", runID))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}

func GetScheduleJobByRunIDTx(tx *sql.Tx, runID int64) (ScheduleJob, error) {
	return getScheduleJobByRunID(tx, runID)
}
func (db *DB) GetScheduleJobByRunID(runID int64) (ScheduleJob, error) {
	j, e := scanJob(db.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE run_id=? ORDER BY id DESC LIMIT 1", runID))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}

func (db *DB) LatestRetryJobForParent(parentJobID int64) (ScheduleJob, error) {
	j, e := scanJob(db.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE parent_job_id=? AND wave='retry' ORDER BY id DESC LIMIT 1", parentJobID))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}

func (db *DB) FirstWaveJob(day string, accountID int64) (ScheduleJob, error) {
	j, e := scanJob(db.QueryRow("SELECT "+jobCols+" FROM schedule_jobs WHERE job_date=? AND wave='first' AND account_id=?", day, accountID))
	if errors.Is(e, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, e
}

func (db *DB) NextPendingScheduleAt(accountID int64, now string) string {
	var out string
	if err := db.QueryRow("SELECT scheduled_at FROM schedule_jobs WHERE account_id=? AND status='pending' AND scheduled_at>=? ORDER BY scheduled_at LIMIT 1", accountID, now).Scan(&out); err != nil {
		return ""
	}
	return out
}
