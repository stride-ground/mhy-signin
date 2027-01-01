package store

import (
	"database/sql"
	"errors"
)

var ErrProxyInUse = errors.New("proxy is referenced by account assignments")

const proxyCols = `id, name, scheme, host, port, username, password_enc, egress_group_label, enabled, last_test_at, last_test_ok, last_test_error_safe, created_by, created_at, updated_at`

func scanProxy(row interface{ Scan(...any) error }) (Proxy, error) {
	var p Proxy
	var enabled int
	var lastTestAt sql.NullString
	var lastTestOK sql.NullInt64
	err := row.Scan(&p.ID, &p.Name, &p.Scheme, &p.Host, &p.Port, &p.Username, &p.PasswordEnc, &p.EgressGroupLabel, &enabled, &lastTestAt, &lastTestOK, &p.LastTestErrorSafe, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	p.Enabled = enabled != 0
	p.LastTestAt = ns(lastTestAt)
	p.LastTestOK = lastTestOK.Valid && lastTestOK.Int64 != 0
	return p, err
}

func (db *DB) CreateProxy(p Proxy) (Proxy, error) {
	now := Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	res, err := db.Exec(`INSERT INTO proxies(name,scheme,host,port,username,password_enc,egress_group_label,enabled,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		p.Name, p.Scheme, p.Host, p.Port, p.Username, p.PasswordEnc, p.EgressGroupLabel, boolint(p.Enabled), p.CreatedBy, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return p, err
	}
	id, _ := res.LastInsertId()
	return db.GetProxy(id)
}

func (db *DB) GetProxy(id int64) (Proxy, error) {
	p, err := scanProxy(db.QueryRow("SELECT "+proxyCols+" FROM proxies WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (db *DB) ListProxies() ([]Proxy, error) {
	rows, err := db.Query("SELECT " + proxyCols + " FROM proxies ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proxy{}
	for rows.Next() {
		p, err := scanProxy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func proxyTestOKValue(p Proxy) any {
	if p.LastTestAt == "" {
		return nil
	}
	return boolint(p.LastTestOK)
}

func (db *DB) UpdateProxy(p Proxy) (Proxy, error) {
	p.UpdatedAt = Now()
	res, err := db.Exec(`UPDATE proxies SET name=?,scheme=?,host=?,port=?,username=?,password_enc=?,egress_group_label=?,enabled=?,last_test_at=?,last_test_ok=?,last_test_error_safe=?,created_by=?,updated_at=? WHERE id=?`,
		p.Name, p.Scheme, p.Host, p.Port, p.Username, p.PasswordEnc, p.EgressGroupLabel, boolint(p.Enabled), nullString(p.LastTestAt), proxyTestOKValue(p), p.LastTestErrorSafe, p.CreatedBy, p.UpdatedAt, p.ID)
	if err != nil {
		return p, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return p, ErrNotFound
	}
	return db.GetProxy(p.ID)
}

func (db *DB) MarkProxyTest(id int64, ok bool, errorSafe string) error {
	res, err := db.Exec(`UPDATE proxies SET last_test_at=?,last_test_ok=?,last_test_error_safe=?,updated_at=? WHERE id=?`, Now(), boolint(ok), errorSafe, Now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) CountProxyAssignments(proxyID int64) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM account_proxy_assignments WHERE proxy_id=?`, proxyID).Scan(&n)
	return n, err
}

func (db *DB) DeleteProxy(id int64) error {
	used, err := db.CountProxyAssignments(id)
	if err != nil {
		return err
	}
	if used > 0 {
		return ErrProxyInUse
	}
	res, err := db.Exec(`DELETE FROM proxies WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

const accountProxyAssignmentCols = `id, account_id, kind, mode, proxy_id, failure_policy, created_at, updated_at`

func scanAccountProxyAssignment(row interface{ Scan(...any) error }) (AccountProxyAssignment, error) {
	var a AccountProxyAssignment
	var proxyID sql.NullInt64
	err := row.Scan(&a.ID, &a.AccountID, &a.Kind, &a.Mode, &proxyID, &a.FailurePolicy, &a.CreatedAt, &a.UpdatedAt)
	if proxyID.Valid {
		a.ProxyID = proxyID.Int64
	}
	return a, err
}

func normalizeAccountProxyAssignment(a *AccountProxyAssignment) {
	if a.Mode == "" {
		a.Mode = "system"
	}
	if a.FailurePolicy == "" {
		a.FailurePolicy = "fallback_direct"
	}
	if a.Mode != "proxy" {
		a.ProxyID = 0
	}
}

func upsertAccountProxyAssignment(exec sqlExecutor, a AccountProxyAssignment) error {
	normalizeAccountProxyAssignment(&a)
	now := Now()
	if a.CreatedAt == "" {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	_, err := exec.Exec(`INSERT INTO account_proxy_assignments(account_id,kind,mode,proxy_id,failure_policy,created_at,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(account_id,kind) DO UPDATE SET mode=excluded.mode,proxy_id=excluded.proxy_id,failure_policy=excluded.failure_policy,updated_at=excluded.updated_at`,
		a.AccountID, a.Kind, a.Mode, nullInt(int(a.ProxyID)), a.FailurePolicy, a.CreatedAt, a.UpdatedAt)
	return err
}

func saveAccountProxyAssignments(exec sqlExecutor, accountID int64, assignments []AccountProxyAssignment) error {
	for _, assignment := range assignments {
		assignment.AccountID = accountID
		if err := upsertAccountProxyAssignment(exec, assignment); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) UpsertAccountProxyAssignment(a AccountProxyAssignment) (AccountProxyAssignment, error) {
	if err := upsertAccountProxyAssignment(db, a); err != nil {
		return a, err
	}
	return db.GetAccountProxyAssignment(a.AccountID, a.Kind)
}

func (db *DB) SaveAccountProxyAssignments(accountID int64, assignments []AccountProxyAssignment) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := saveAccountProxyAssignments(tx, accountID, assignments); err != nil {
		return err
	}
	return tx.Commit()
}

func (db *DB) GetAccountProxyAssignment(accountID int64, kind string) (AccountProxyAssignment, error) {
	a, err := scanAccountProxyAssignment(db.QueryRow("SELECT "+accountProxyAssignmentCols+" FROM account_proxy_assignments WHERE account_id=? AND kind=?", accountID, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (db *DB) ListAccountProxyAssignments(accountID int64) ([]AccountProxyAssignment, error) {
	rows, err := db.Query("SELECT "+accountProxyAssignmentCols+" FROM account_proxy_assignments WHERE account_id=? ORDER BY kind", accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountProxyAssignment{}
	for rows.Next() {
		a, err := scanAccountProxyAssignment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (db *DB) DeleteAccountProxyAssignment(accountID int64, kind string) error {
	res, err := db.Exec(`DELETE FROM account_proxy_assignments WHERE account_id=? AND kind=?`, accountID, kind)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
