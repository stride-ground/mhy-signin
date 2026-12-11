package store

import "testing"

func insertAdminAuditLog(t *testing.T, db *DB, actor, action, at string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe) VALUES(?,?,?,?,?,?,?)", actor, action, "user", "1", "127.0.0.1", at, "{}"); err != nil {
		t.Fatal(err)
	}
}

func TestListAuditLogsFiltered(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	insertAdminAuditLog(t, db, "admin", "user.create", "2020-01-02T01:00:00+00:00")
	insertAdminAuditLog(t, db, "admin", "user.update", "2020-01-02T02:00:00+00:00")
	insertAdminAuditLog(t, db, "admin", "auth.login", "2020-01-02T03:00:00+00:00")
	insertAdminAuditLog(t, db, "alice", "user.create", "2020-01-03T01:00:00+00:00")

	rows, total, err := db.ListAuditLogsFiltered(AuditLogFilter{
		Actor:       "adm",
		Action:      "user.",
		ExcludeRead: true,
		FromUTC:     "2020-01-02 00:00:00",
		ToUTC:       "2020-01-03 00:00:00",
		Limit:       1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rows) != 1 || rows[0].Action != "user.update" {
		t.Fatalf("first page total=%d rows=%#v", total, rows)
	}
	rows, total, err = db.ListAuditLogsFiltered(AuditLogFilter{
		Actor:       "adm",
		Action:      "user.",
		ExcludeRead: true,
		FromUTC:     "2020-01-02 00:00:00",
		ToUTC:       "2020-01-03 00:00:00",
		Limit:       1,
		Offset:      1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rows) != 1 || rows[0].Action != "user.create" {
		t.Fatalf("second page total=%d rows=%#v", total, rows)
	}

	rows, total, err = db.ListAuditLogsFiltered(AuditLogFilter{Actor: "admin", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("read-inclusive filter total=%d len=%d rows=%#v", total, len(rows), rows)
	}
}

func TestListNotificationEventsFiltered(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.CreateAccount(Account{DisplayName: "通知账号", CreatedBy: "admin", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := db.CreateNotificationEvent(NotificationEvent{AccountID: account.ID, EventType: "failure", Recipient: "user@example.com", Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateNotificationEvent(NotificationEvent{AccountID: account.ID, EventType: "captcha", Recipient: "user@example.com", Status: "sent"}); err != nil {
		t.Fatal(err)
	}
	systemID, err := db.CreateNotificationEvent(NotificationEvent{EventType: "test", Recipient: "admin@example.com", Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}

	rows, total, err := db.ListNotificationEventsFiltered(NotificationEventFilter{AccountSet: true, AccountID: account.ID, EventType: "failure", Status: "failed", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != first {
		t.Fatalf("account/event/status filter total=%d rows=%#v", total, rows)
	}
	rows, total, err = db.ListNotificationEventsFiltered(NotificationEventFilter{AccountSet: true, AccountID: 0, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != systemID {
		t.Fatalf("system filter total=%d rows=%#v", total, rows)
	}
}
