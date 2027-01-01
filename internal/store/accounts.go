package store

import (
	"database/sql"
	"errors"
)

const accountCols = `id, display_name, created_by, enabled, uid, stuid, mid, cn_cookie_enc, stoken_enc, os_cookie_enc, cloud_tokens_enc_json, cloud_token_keys, device_json, task_config_json, credential_schema, reauth_required, notify_email_enabled, notify_email, notify_on_failure, notify_on_captcha, notify_on_credential_expired, notify_on_success, created_at, updated_at, last_login_at, last_run_at, last_status, last_error_type`

func scanAccount(row interface{ Scan(...any) error }) (Account, error) {
	var a Account
	var enabled, reauth, ne, nf, nc, nce, nsuccess int
	var lastLogin, lastRun, lastStatus, lastErr sql.NullString
	err := row.Scan(&a.ID, &a.DisplayName, &a.CreatedBy, &enabled, &a.UID, &a.STUID, &a.MID, &a.CNCookieEnc, &a.STokenEnc, &a.OSCookieEnc, &a.CloudTokensEncJSON, &a.CloudTokenKeys, &a.DeviceJSON, &a.TaskConfigJSON, &a.CredentialSchema, &reauth, &ne, &a.NotifyEmail, &nf, &nc, &nce, &nsuccess, &a.CreatedAt, &a.UpdatedAt, &lastLogin, &lastRun, &lastStatus, &lastErr)
	a.Enabled = enabled != 0
	a.ReauthRequired = reauth != 0
	a.NotifyEmailEnabled = ne != 0
	a.NotifyOnFailure = nf != 0
	a.NotifyOnCaptcha = nc != 0
	a.NotifyOnCredentialExpired = nce != 0
	a.NotifyOnSuccess = nsuccess != 0
	a.LastLoginAt = ns(lastLogin)
	a.LastRunAt = ns(lastRun)
	a.LastStatus = ns(lastStatus)
	a.LastErrorType = ns(lastErr)
	return a, err
}

func boolint(v bool) int {
	if v {
		return 1
	}
	return 0
}

func normalizeAccountSchema(a *Account) {
	if a.CredentialSchema == "" {
		a.CredentialSchema = "mhy.appbbs.v2"
	}
}

type SQLExecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

type sqlExecutor = SQLExecutor

func insertAccount(exec sqlExecutor, a Account) (int64, error) {
	res, err := exec.Exec(`INSERT INTO accounts(display_name,created_by,enabled,uid,stuid,mid,cn_cookie_enc,stoken_enc,os_cookie_enc,cloud_tokens_enc_json,cloud_token_keys,device_json,task_config_json,credential_schema,reauth_required,notify_email_enabled,notify_email,notify_on_failure,notify_on_captcha,notify_on_credential_expired,notify_on_success,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.DisplayName, a.CreatedBy, boolint(a.Enabled), a.UID, a.STUID, a.MID, a.CNCookieEnc, a.STokenEnc, a.OSCookieEnc, a.CloudTokensEncJSON, a.CloudTokenKeys, a.DeviceJSON, a.TaskConfigJSON, a.CredentialSchema, boolint(a.ReauthRequired), boolint(a.NotifyEmailEnabled), a.NotifyEmail, boolint(a.NotifyOnFailure), boolint(a.NotifyOnCaptcha), boolint(a.NotifyOnCredentialExpired), boolint(a.NotifyOnSuccess), a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func prepareAccountForInsert(a Account) Account {
	normalizeAccountSchema(&a)
	now := Now()
	a.CreatedAt = now
	a.UpdatedAt = now
	return a
}

func (db *DB) CreateAccount(a Account) (Account, error) {
	a = prepareAccountForInsert(a)
	id, err := insertAccount(db, a)
	if err != nil {
		return a, err
	}
	return db.GetAccount(id)
}

func InsertAccountTx(tx *sql.Tx, a Account) (int64, error) {
	a = prepareAccountForInsert(a)
	return insertAccount(tx, a)
}

func (db *DB) CreateAccountWithProxyAssignments(a Account, assignments []AccountProxyAssignment) (Account, error) {
	a = prepareAccountForInsert(a)
	tx, err := db.Begin()
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	id, err := insertAccount(tx, a)
	if err != nil {
		return a, err
	}
	if err := saveAccountProxyAssignments(tx, id, assignments); err != nil {
		return a, err
	}
	if err := tx.Commit(); err != nil {
		return a, err
	}
	return db.GetAccount(id)
}

func getAccount(exec sqlExecutor, id int64) (Account, error) {
	a, err := scanAccount(exec.QueryRow("SELECT "+accountCols+" FROM accounts WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (db *DB) GetAccount(id int64) (Account, error) {
	return getAccount(db, id)
}

func GetAccountTx(tx *sql.Tx, id int64) (Account, error) {
	return getAccount(tx, id)
}

func (db *DB) GetAccountByDisplayName(name string) (Account, error) {
	a, err := scanAccount(db.QueryRow("SELECT "+accountCols+" FROM accounts WHERE display_name=?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func listAccounts(exec sqlExecutor, enabledOnly bool) ([]Account, error) {
	q := "SELECT " + accountCols + " FROM accounts"
	if enabledOnly {
		q += " WHERE enabled=1"
	}
	q += " ORDER BY id"
	rows, err := exec.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (db *DB) ListAccounts(enabledOnly bool) ([]Account, error) {
	return listAccounts(db, enabledOnly)
}

func ListAccountsTx(tx *sql.Tx, enabledOnly bool) ([]Account, error) {
	return listAccounts(tx, enabledOnly)
}

func updateAccount(exec sqlExecutor, a Account) error {
	_, err := exec.Exec(`UPDATE accounts SET display_name=?,created_by=?,enabled=?,uid=?,stuid=?,mid=?,cn_cookie_enc=?,stoken_enc=?,os_cookie_enc=?,cloud_tokens_enc_json=?,cloud_token_keys=?,device_json=?,task_config_json=?,credential_schema=?,reauth_required=?,notify_email_enabled=?,notify_email=?,notify_on_failure=?,notify_on_captcha=?,notify_on_credential_expired=?,notify_on_success=?,updated_at=?,last_login_at=?,last_run_at=?,last_status=?,last_error_type=? WHERE id=?`,
		a.DisplayName, a.CreatedBy, boolint(a.Enabled), a.UID, a.STUID, a.MID, a.CNCookieEnc, a.STokenEnc, a.OSCookieEnc, a.CloudTokensEncJSON, a.CloudTokenKeys, a.DeviceJSON, a.TaskConfigJSON, a.CredentialSchema, boolint(a.ReauthRequired), boolint(a.NotifyEmailEnabled), a.NotifyEmail, boolint(a.NotifyOnFailure), boolint(a.NotifyOnCaptcha), boolint(a.NotifyOnCredentialExpired), boolint(a.NotifyOnSuccess), a.UpdatedAt, nullString(a.LastLoginAt), nullString(a.LastRunAt), nullString(a.LastStatus), nullString(a.LastErrorType), a.ID)
	return err
}

func prepareAccountForUpdate(a Account) Account {
	normalizeAccountSchema(&a)
	a.UpdatedAt = Now()
	return a
}

func (db *DB) UpdateAccount(a Account) (Account, error) {
	a = prepareAccountForUpdate(a)
	if err := updateAccount(db, a); err != nil {
		return a, err
	}
	return db.GetAccount(a.ID)
}

func UpdateAccountTx(tx *sql.Tx, a Account) error {
	a = prepareAccountForUpdate(a)
	return updateAccount(tx, a)
}

func (db *DB) updateAccountColumns(id int64, assignments string, args ...any) error {
	args = append(args, Now(), id)
	res, err := db.Exec("UPDATE accounts SET "+assignments+",updated_at=? WHERE id=?", args...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) UpdateAccountCookieEnc(id int64, cookieEnc string) error {
	return db.updateAccountColumns(id, "cn_cookie_enc=?", cookieEnc)
}

func (db *DB) UpdateAccountDeviceJSON(id int64, deviceJSON string) error {
	return db.updateAccountColumns(id, "device_json=?", deviceJSON)
}

func (db *DB) SetAccountReauthRequired(id int64, required bool) error {
	return db.updateAccountColumns(id, "reauth_required=?", boolint(required))
}

func (db *DB) UpdateAccountQRCredentials(id int64, cnCookieEnc, stokenEnc, uid, stuid, mid string) error {
	return db.updateAccountColumns(id, "cn_cookie_enc=?,stoken_enc=?,uid=?,stuid=?,mid=?", cnCookieEnc, stokenEnc, uid, stuid, mid)
}

func (db *DB) UpdateAccountWithProxyAssignments(a Account, assignments []AccountProxyAssignment) (Account, error) {
	a = prepareAccountForUpdate(a)
	tx, err := db.Begin()
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	if err := updateAccount(tx, a); err != nil {
		return a, err
	}
	if err := saveAccountProxyAssignments(tx, a.ID, assignments); err != nil {
		return a, err
	}
	if err := tx.Commit(); err != nil {
		return a, err
	}
	return db.GetAccount(a.ID)
}

func deleteAccount(exec sqlExecutor, id int64) error {
	res, err := exec.Exec("DELETE FROM accounts WHERE id=?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteAccount(id int64) error {
	return deleteAccount(db, id)
}

func DeleteAccountTx(tx *sql.Tx, id int64) error {
	return deleteAccount(tx, id)
}

func (db *DB) MarkAccountRun(id int64, status, errorType string) error {
	_, err := db.Exec("UPDATE accounts SET last_run_at=?,last_status=?,last_error_type=?,updated_at=? WHERE id=?", Now(), status, nullString(errorType), Now(), id)
	return err
}
