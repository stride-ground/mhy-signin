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

func createProxy(exec SQLExecutor, p Proxy) (Proxy, error) {
	now := Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	res, err := exec.Exec(`INSERT INTO proxies(name,scheme,host,port,username,password_enc,egress_group_label,enabled,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		p.Name, p.Scheme, p.Host, p.Port, p.Username, p.PasswordEnc, p.EgressGroupLabel, boolint(p.Enabled), p.CreatedBy, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return p, err
	}
	id, _ := res.LastInsertId()
	return getProxy(exec, id)
}

func (db *DB) CreateProxy(p Proxy) (Proxy, error) {
	return createProxy(db, p)
}

func CreateProxyTx(tx *sql.Tx, p Proxy) (Proxy, error) {
	return createProxy(tx, p)
}

func getProxy(exec SQLExecutor, id int64) (Proxy, error) {
	p, err := scanProxy(exec.QueryRow("SELECT "+proxyCols+" FROM proxies WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (db *DB) GetProxy(id int64) (Proxy, error) {
	return getProxy(db, id)
}

func GetProxyTx(tx *sql.Tx, id int64) (Proxy, error) {
	return getProxy(tx, id)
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

func updateProxy(exec SQLExecutor, p Proxy) error {
	p.UpdatedAt = Now()
	res, err := exec.Exec(`UPDATE proxies SET name=?,scheme=?,host=?,port=?,username=?,password_enc=?,egress_group_label=?,enabled=?,last_test_at=?,last_test_ok=?,last_test_error_safe=?,created_by=?,updated_at=? WHERE id=?`,
		p.Name, p.Scheme, p.Host, p.Port, p.Username, p.PasswordEnc, p.EgressGroupLabel, boolint(p.Enabled), nullString(p.LastTestAt), proxyTestOKValue(p), p.LastTestErrorSafe, p.CreatedBy, p.UpdatedAt, p.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) UpdateProxy(p Proxy) (Proxy, error) {
	if err := updateProxy(db, p); err != nil {
		return p, err
	}
	return db.GetProxy(p.ID)
}

func UpdateProxyTx(tx *sql.Tx, p Proxy) error {
	return updateProxy(tx, p)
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

type ProxyBindingCounts struct {
	BBS                 int `json:"bbs"`
	GameCN              int `json:"game_cn"`
	SessionPrep         int `json:"session_prep"`
	SessionPrepNonProxy int `json:"session_prep_non_proxy"`
	ProtectiveTotal     int `json:"protective_total"`
}

func countProxyAssignments(exec SQLExecutor, proxyID int64) (int, error) {
	var n int
	err := exec.QueryRow(`SELECT COUNT(*) FROM account_proxy_assignments WHERE proxy_id=? AND mode='proxy'`, proxyID).Scan(&n)
	return n, err
}

func (db *DB) CountProxyAssignments(proxyID int64) (int, error) {
	return countProxyAssignments(db, proxyID)
}

func CountProxyAssignmentsTx(tx *sql.Tx, proxyID int64) (int, error) {
	return countProxyAssignments(tx, proxyID)
}

func proxyBindingCounts(exec SQLExecutor, proxyID int64) (ProxyBindingCounts, error) {
	out := ProxyBindingCounts{}
	rows, err := exec.Query(`SELECT kind,mode,COUNT(*) FROM account_proxy_assignments WHERE proxy_id=? GROUP BY kind,mode`, proxyID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, mode string
		var count int
		if err := rows.Scan(&kind, &mode, &count); err != nil {
			return out, err
		}
		if mode == "proxy" {
			out.ProtectiveTotal += count
		}
		switch kind {
		case "bbs":
			out.BBS += count
		case "game.cn":
			out.GameCN += count
		case "session_prep":
			out.SessionPrep += count
			if mode != "proxy" {
				out.SessionPrepNonProxy += count
			}
		}
	}
	return out, rows.Err()
}

func (db *DB) ProxyBindingCounts(proxyID int64) (ProxyBindingCounts, error) {
	return proxyBindingCounts(db, proxyID)
}

func ProxyBindingCountsTx(tx *sql.Tx, proxyID int64) (ProxyBindingCounts, error) {
	return proxyBindingCounts(tx, proxyID)
}

func deleteProxy(exec SQLExecutor, id int64) error {
	used, err := countProxyAssignments(exec, id)
	if err != nil {
		return err
	}
	if used > 0 {
		return ErrProxyInUse
	}
	res, err := exec.Exec(`DELETE FROM proxies WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteProxy(id int64) error {
	return deleteProxy(db, id)
}

func DeleteProxyTx(tx *sql.Tx, id int64) error {
	return deleteProxy(tx, id)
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

func SaveAccountProxyAssignmentsTx(tx *sql.Tx, accountID int64, assignments []AccountProxyAssignment) error {
	return saveAccountProxyAssignments(tx, accountID, assignments)
}

func (db *DB) GetAccountProxyAssignment(accountID int64, kind string) (AccountProxyAssignment, error) {
	a, err := scanAccountProxyAssignment(db.QueryRow("SELECT "+accountProxyAssignmentCols+" FROM account_proxy_assignments WHERE account_id=? AND kind=?", accountID, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func listAccountProxyAssignments(exec sqlExecutor, accountID int64) ([]AccountProxyAssignment, error) {
	rows, err := exec.Query("SELECT "+accountProxyAssignmentCols+" FROM account_proxy_assignments WHERE account_id=? ORDER BY kind", accountID)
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

func (db *DB) ListAccountProxyAssignments(accountID int64) ([]AccountProxyAssignment, error) {
	return listAccountProxyAssignments(db, accountID)
}

func ListAccountProxyAssignmentsTx(tx *sql.Tx, accountID int64) ([]AccountProxyAssignment, error) {
	return listAccountProxyAssignments(tx, accountID)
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
