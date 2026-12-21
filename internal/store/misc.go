package store

import (
	"database/sql"
	"errors"
)

func (db *DB) Audit(actor, action, targetType, targetID, ip, detailJSON string) error {
	return db.AuditWithPrivilegedDetail(actor, action, targetType, targetID, ip, detailJSON, "{}")
}

func (db *DB) AuditWithPrivilegedDetail(actor, action, targetType, targetID, ip, detailJSON, privilegedDetailJSON string) error {
	if detailJSON == "" {
		detailJSON = "{}"
	}
	if privilegedDetailJSON == "" {
		privilegedDetailJSON = "{}"
	}
	_, err := db.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe,detail_json_privileged) VALUES(?,?,?,?,?,?,?,?)", actor, action, targetType, targetID, ip, Now(), detailJSON, privilegedDetailJSON)
	return err
}

const auditCols = "id,actor,action,target_type,target_id,ip,created_at,detail_json_safe,detail_json_privileged"

func scanAuditLog(row interface{ Scan(...any) error }) (AuditLog, error) {
	var a AuditLog
	err := row.Scan(&a.ID, &a.Actor, &a.Action, &a.TargetType, &a.TargetID, &a.IP, &a.CreatedAt, &a.DetailJSONSafe, &a.DetailJSONPrivileged)
	return a, err
}

func (db *DB) ListAuditLogs(limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT "+auditCols+" FROM audit_logs ORDER BY id DESC LIMIT ?", limit)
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

const loginCols = "id,flow,ticket,status,qr_url,device_id,credentials_enc_json,display_name,created_by,bind_account_id,result_account_id,error_message_safe,created_at,expires_at"

func scanLogin(row interface{ Scan(...any) error }) (LoginSession, error) {
	var s LoginSession
	var bid, rid sql.NullInt64
	var em, exp sql.NullString
	err := row.Scan(&s.ID, &s.Flow, &s.Ticket, &s.Status, &s.QRURL, &s.DeviceID, &s.CredentialsEncJSON, &s.DisplayName, &s.CreatedBy, &bid, &rid, &em, &s.CreatedAt, &exp)
	s.BindAccountID = 0
	if bid.Valid {
		s.BindAccountID = bid.Int64
	}
	s.ResultAccountID = 0
	if rid.Valid {
		s.ResultAccountID = rid.Int64
	}
	s.ErrorMessageSafe = ns(em)
	s.ExpiresAt = ns(exp)
	return s, err
}

func (db *DB) CreateLoginSession(s LoginSession) (LoginSession, error) {
	res, err := db.Exec("INSERT INTO login_sessions(flow,ticket,status,qr_url,device_id,credentials_enc_json,display_name,created_by,bind_account_id,created_at,expires_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)", s.Flow, s.Ticket, s.Status, s.QRURL, s.DeviceID, s.CredentialsEncJSON, s.DisplayName, s.CreatedBy, nullInt(int(s.BindAccountID)), Now(), nullString(s.ExpiresAt))
	if err != nil {
		return s, err
	}
	id, _ := res.LastInsertId()
	return db.GetLoginSession(id)
}
func (db *DB) GetLoginSession(id int64) (LoginSession, error) {
	s, err := scanLogin(db.QueryRow("SELECT "+loginCols+" FROM login_sessions WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}
func (db *DB) UpdateLoginSession(s LoginSession) error {
	_, err := db.Exec("UPDATE login_sessions SET ticket=?,status=?,qr_url=?,device_id=?,credentials_enc_json=?,display_name=?,created_by=?,bind_account_id=?,result_account_id=?,error_message_safe=?,expires_at=? WHERE id=?", s.Ticket, s.Status, s.QRURL, s.DeviceID, s.CredentialsEncJSON, s.DisplayName, s.CreatedBy, nullInt(int(s.BindAccountID)), nullInt(int(s.ResultAccountID)), nullString(s.ErrorMessageSafe), nullString(s.ExpiresAt), s.ID)
	return err
}
