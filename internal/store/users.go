package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("not found")

func scanWebUser(row interface{ Scan(...any) error }) (WebUser, error) {
	var u WebUser
	var enabled int
	var last sql.NullString
	var archived sql.NullString
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &enabled, &u.CreatedAt, &u.UpdatedAt, &last, &archived)
	u.Enabled = enabled != 0
	u.LastLoginAt = ns(last)
	u.ArchivedAt = ns(archived)
	return u, err
}

const webUserCols = "id, username, password_hash, role, enabled, created_at, updated_at, last_login_at, archived_at"

func (db *DB) CreateUser(username, passwordHash, role string) (WebUser, error) {
	now := Now()
	res, err := db.Exec("INSERT INTO web_users(username,password_hash,role,enabled,created_at,updated_at) VALUES(?,?,?,1,?,?)", username, passwordHash, role, now, now)
	if err != nil {
		return WebUser{}, err
	}
	id, _ := res.LastInsertId()
	return db.GetUser(id)
}

func (db *DB) GetUser(id int64) (WebUser, error) {
	u, err := scanWebUser(db.QueryRow("SELECT "+webUserCols+" FROM web_users WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (db *DB) GetUserByUsername(username string) (WebUser, error) {
	u, err := scanWebUser(db.QueryRow("SELECT "+webUserCols+" FROM web_users WHERE username=?", username))
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (db *DB) ListUsers() ([]WebUser, error) {
	rows, err := db.Query("SELECT " + webUserCols + " FROM web_users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebUser{}
	for rows.Next() {
		u, err := scanWebUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (db *DB) PatchUser(id int64, passwordHash, role string, enabled *bool) (WebUser, error) {
	u, err := db.GetUser(id)
	if err != nil {
		return u, err
	}
	if passwordHash != "" {
		u.PasswordHash = passwordHash
	}
	if role != "" {
		u.Role = role
	}
	if enabled != nil {
		u.Enabled = *enabled
	}
	enabledInt := 0
	if u.Enabled {
		enabledInt = 1
	}
	_, err = db.Exec("UPDATE web_users SET password_hash=?, role=?, enabled=?, updated_at=? WHERE id=?", u.PasswordHash, u.Role, enabledInt, Now(), id)
	if err != nil {
		return u, err
	}
	return db.GetUser(id)
}

func (db *DB) TouchUserLogin(id int64) error {
	_, err := db.Exec("UPDATE web_users SET last_login_at=? WHERE id=?", Now(), id)
	return err
}

func (db *DB) ArchiveUser(id int64) (WebUser, error) {
	u, err := db.GetUser(id)
	if err != nil {
		return u, err
	}
	if u.ArchivedAt != "" {
		return u, nil
	}
	archivedName := fmt.Sprintf("%s#archived-%d-%d", u.Username, u.ID, time.Now().UnixNano())
	if _, err := db.Exec("UPDATE web_users SET username=?, archived_at=?, updated_at=? WHERE id=?", archivedName, Now(), Now(), id); err != nil {
		return WebUser{}, err
	}
	return db.GetUser(id)
}

func (db *DB) CountActiveAdmins() (int, error) {
	var n int
	err := db.QueryRow("SELECT COUNT(*) FROM web_users WHERE role='admin' AND enabled=1 AND archived_at IS NULL").Scan(&n)
	return n, err
}
