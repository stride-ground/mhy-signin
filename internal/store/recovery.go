package store

import (
	"database/sql"
	"errors"
)

const recoveryCols = "id,account_id,origin_run_id,kind,state,exec_state,bootstrap_token_hash,bootstrap_expires_at,bootstrap_exchanged_at,bootstrap_attempts,resend_count,notification_event_id,session_token_hash,session_expires_at,session_csrf_hash,challenge_version,challenge_payload,challenge_created_at,challenge_refreshes,resolution_payload,phase1_run_id,phase2_run_id,result_status,result_detail_safe,created_at,updated_at"

func scanRecovery(row interface{ Scan(...any) error }) (CaptchaRecovery, error) {
	var r CaptchaRecovery
	var originRun, eventID, phase1, phase2 sql.NullInt64
	var bootExp, bootExch, sessExp, chalAt sql.NullString
	err := row.Scan(&r.ID, &r.AccountID, &originRun, &r.Kind, &r.State, &r.ExecState,
		&r.BootstrapTokenHash, &bootExp, &bootExch, &r.BootstrapAttempts, &r.ResendCount, &eventID,
		&r.SessionTokenHash, &sessExp, &r.SessionCSRFHash,
		&r.ChallengeVersion, &r.ChallengePayload, &chalAt, &r.ChallengeRefreshes,
		&r.ResolutionPayload, &phase1, &phase2, &r.ResultStatus, &r.ResultDetailSafe,
		&r.CreatedAt, &r.UpdatedAt)
	r.OriginRunID = nullInt64v(originRun)
	r.NotificationEventID = nullInt64v(eventID)
	r.Phase1RunID = nullInt64v(phase1)
	r.Phase2RunID = nullInt64v(phase2)
	r.BootstrapExpiresAt = ns(bootExp)
	r.BootstrapExchangedAt = ns(bootExch)
	r.SessionExpiresAt = ns(sessExp)
	r.ChallengeCreatedAt = ns(chalAt)
	return r, err
}

func nullInt64v(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}

func nullInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func (db *DB) CreateCaptchaRecovery(r CaptchaRecovery) (CaptchaRecovery, error) {
	now := Now()
	res, err := db.Exec(`INSERT INTO captcha_recoveries(account_id,origin_run_id,kind,state,exec_state,bootstrap_token_hash,bootstrap_expires_at,bootstrap_exchanged_at,bootstrap_attempts,resend_count,notification_event_id,session_token_hash,session_expires_at,session_csrf_hash,challenge_version,challenge_payload,challenge_created_at,challenge_refreshes,resolution_payload,phase1_run_id,phase2_run_id,result_status,result_detail_safe,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.AccountID, nullInt64(r.OriginRunID), r.Kind, r.State, r.ExecState,
		r.BootstrapTokenHash, nullString(r.BootstrapExpiresAt), nullString(r.BootstrapExchangedAt), r.BootstrapAttempts, r.ResendCount, nullInt64(r.NotificationEventID),
		r.SessionTokenHash, nullString(r.SessionExpiresAt), r.SessionCSRFHash,
		r.ChallengeVersion, r.ChallengePayload, nullString(r.ChallengeCreatedAt), r.ChallengeRefreshes,
		r.ResolutionPayload, nullInt64(r.Phase1RunID), nullInt64(r.Phase2RunID), r.ResultStatus, r.ResultDetailSafe, now, now)
	if err != nil {
		return CaptchaRecovery{}, err
	}
	id, _ := res.LastInsertId()
	return db.GetCaptchaRecovery(id)
}

func (db *DB) GetCaptchaRecovery(id int64) (CaptchaRecovery, error) {
	r, err := scanRecovery(db.QueryRow("SELECT "+recoveryCols+" FROM captcha_recoveries WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (db *DB) UpdateCaptchaRecovery(r CaptchaRecovery) error {
	_, err := db.Exec(`UPDATE captcha_recoveries SET state=?,exec_state=?,bootstrap_token_hash=?,bootstrap_expires_at=?,bootstrap_exchanged_at=?,bootstrap_attempts=?,resend_count=?,notification_event_id=?,session_token_hash=?,session_expires_at=?,session_csrf_hash=?,challenge_version=?,challenge_payload=?,challenge_created_at=?,challenge_refreshes=?,resolution_payload=?,phase1_run_id=?,phase2_run_id=?,result_status=?,result_detail_safe=?,updated_at=? WHERE id=?`,
		r.State, r.ExecState, r.BootstrapTokenHash, nullString(r.BootstrapExpiresAt), nullString(r.BootstrapExchangedAt), r.BootstrapAttempts, r.ResendCount, nullInt64(r.NotificationEventID),
		r.SessionTokenHash, nullString(r.SessionExpiresAt), r.SessionCSRFHash,
		r.ChallengeVersion, r.ChallengePayload, nullString(r.ChallengeCreatedAt), r.ChallengeRefreshes,
		r.ResolutionPayload, nullInt64(r.Phase1RunID), nullInt64(r.Phase2RunID), r.ResultStatus, r.ResultDetailSafe,
		Now(), r.ID)
	return err
}

func (db *DB) GetCaptchaRecoveryByEvent(eventID int64) (CaptchaRecovery, error) {
	r, err := scanRecovery(db.QueryRow("SELECT "+recoveryCols+" FROM captcha_recoveries WHERE notification_event_id=? ORDER BY id DESC LIMIT 1", eventID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (db *DB) GetCaptchaRecoveryByPhaseRun(runID int64) (CaptchaRecovery, error) {
	r, err := scanRecovery(db.QueryRow("SELECT "+recoveryCols+" FROM captcha_recoveries WHERE phase1_run_id=? OR phase2_run_id=? ORDER BY id DESC LIMIT 1", runID, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (db *DB) LatestCaptchaRecoveryForAccount(accountID int64) (CaptchaRecovery, error) {
	r, err := scanRecovery(db.QueryRow("SELECT "+recoveryCols+" FROM captcha_recoveries WHERE account_id=? ORDER BY id DESC LIMIT 1", accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (db *DB) SupersedeActiveCaptchaRecoveries(accountID int64, exceptID int64) error {
	_, err := db.Exec(`UPDATE captcha_recoveries SET state='superseded',updated_at=? WHERE account_id=? AND id<>? AND state IN ('issued','active')`, Now(), accountID, exceptID)
	return err
}
