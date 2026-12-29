package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func openProxyTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func createProxyTestAccount(t *testing.T, db *DB) Account {
	t.Helper()
	account, err := db.CreateAccount(Account{DisplayName: "代理测试账号", CreatedBy: "tester", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestProxyCRUDAndTestState(t *testing.T) {
	db := openProxyTestDB(t)
	proxy, err := db.CreateProxy(Proxy{Name: "office", Scheme: "http", Host: "proxy.example.com", Port: 8080, Username: "user", PasswordEnc: "enc-password", Enabled: true, CreatedBy: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if proxy.ID == 0 || proxy.CreatedAt == "" || proxy.UpdatedAt == "" {
		t.Fatalf("created proxy missing persistence metadata: %+v", proxy)
	}
	if proxy.LastTestAt != "" || proxy.LastTestOK {
		t.Fatalf("new proxy unexpectedly has test state: %+v", proxy)
	}

	proxy.Enabled = false
	updated, err := db.UpdateProxy(proxy)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.LastTestAt != "" {
		t.Fatalf("proxy update corrupted fields: %+v", updated)
	}
	if err := db.MarkProxyTest(proxy.ID, false, "proxy unavailable"); err != nil {
		t.Fatal(err)
	}
	tested, err := db.GetProxy(proxy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tested.LastTestAt == "" || tested.LastTestOK || tested.LastTestErrorSafe != "proxy unavailable" {
		t.Fatalf("failed test state not persisted exactly: %+v", tested)
	}

	proxies, err := db.ListProxies()
	if err != nil {
		t.Fatal(err)
	}
	if len(proxies) != 1 || proxies[0].PasswordEnc != "enc-password" {
		t.Fatalf("list proxies mismatch: %+v", proxies)
	}
}

func TestAccountProxyAssignmentsAndDeleteProtection(t *testing.T) {
	db := openProxyTestDB(t)
	account := createProxyTestAccount(t, db)
	proxy, err := db.CreateProxy(Proxy{Name: "a", Scheme: "socks5h", Host: "127.0.0.1", Port: 1080, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	assignment, err := db.UpsertAccountProxyAssignment(AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "proxy", ProxyID: proxy.ID, FailurePolicy: "fail_closed"})
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Mode != "proxy" || assignment.ProxyID != proxy.ID || assignment.FailurePolicy != "fail_closed" {
		t.Fatalf("assignment mismatch: %+v", assignment)
	}

	assignment, err = db.UpsertAccountProxyAssignment(AccountProxyAssignment{AccountID: account.ID, Kind: "bbs", Mode: "system", ProxyID: proxy.ID, FailurePolicy: "fail_closed"})
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Mode != "system" || assignment.ProxyID != 0 {
		t.Fatalf("system assignment did not clear proxy reference: %+v", assignment)
	}

	if _, err := db.UpsertAccountProxyAssignment(AccountProxyAssignment{AccountID: account.ID, Kind: "game.cn", Mode: "proxy", ProxyID: proxy.ID}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteProxy(proxy.ID); !errors.Is(err, ErrProxyInUse) {
		t.Fatalf("delete in-use proxy error=%v", err)
	}
	if err := db.DeleteAccountProxyAssignment(account.ID, "game.cn"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteProxy(proxy.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetProxy(proxy.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted proxy lookup error=%v", err)
	}
}

func TestAccountProxyAssignmentsCascadeWithAccount(t *testing.T) {
	db := openProxyTestDB(t)
	account := createProxyTestAccount(t, db)
	proxy, err := db.CreateProxy(Proxy{Name: "cascade", Scheme: "http", Host: "localhost", Port: 8080, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAccountProxyAssignment(AccountProxyAssignment{AccountID: account.ID, Kind: "session_prep", Mode: "proxy", ProxyID: proxy.ID}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAccount(account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetAccountProxyAssignment(account.ID, "session_prep"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("assignment did not cascade: %v", err)
	}
	if count, err := db.CountProxyAssignments(proxy.ID); err != nil || count != 0 {
		t.Fatalf("proxy assignment count=%d err=%v", count, err)
	}
}

func TestCreateAccountWithProxyAssignmentsRollsBackOnInvalidProxy(t *testing.T) {
	db := openProxyTestDB(t)
	_, err := db.CreateAccountWithProxyAssignments(Account{DisplayName: "atomic-create", Enabled: true}, []AccountProxyAssignment{{Kind: "bbs", Mode: "proxy", ProxyID: 999999}})
	if err == nil {
		t.Fatal("expected invalid proxy reference to fail account creation")
	}
	if _, getErr := db.GetAccountByDisplayName("atomic-create"); !errors.Is(getErr, ErrNotFound) {
		t.Fatalf("account creation was not rolled back: %v", getErr)
	}
}

func TestUpdateAccountWithProxyAssignmentsRollsBackOnInvalidProxy(t *testing.T) {
	db := openProxyTestDB(t)
	account := createProxyTestAccount(t, db)
	originalName := account.DisplayName
	account.DisplayName = "changed-after-failed-proxy-save"
	_, err := db.UpdateAccountWithProxyAssignments(account, []AccountProxyAssignment{{Kind: "bbs", Mode: "proxy", ProxyID: 999999}})
	if err == nil {
		t.Fatal("expected invalid proxy reference to fail account update")
	}
	stored, getErr := db.GetAccount(account.ID)
	if getErr != nil {
		t.Fatal(getErr)
	}
	if stored.DisplayName != originalName {
		t.Fatalf("account update was not rolled back: got %q want %q", stored.DisplayName, originalName)
	}
}
