package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/stride-ground/mhy-signin/internal/store"
)

func getAdminLogRaw(t *testing.T, base, path, cookie string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}

func decodeAdminLogRows(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatalf("decode rows: %v body=%s", err, body)
	}
	return rows
}

func insertWebAdminAuditLog(t *testing.T, db *store.DB, actor, action, at string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO audit_logs(actor,action,target_type,target_id,ip,created_at,detail_json_safe) VALUES(?,?,?,?,?,?,?)", actor, action, "user", "1", "127.0.0.1", at, "{}"); err != nil {
		t.Fatal(err)
	}
}

func TestAdminAuditLogsFilterPaginationHeaders(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)
	insertWebAdminAuditLog(t, db, "admin", "user.create", "2020-01-02T01:00:00+00:00")
	insertWebAdminAuditLog(t, db, "admin", "user.update", "2020-01-02T02:00:00+00:00")
	insertWebAdminAuditLog(t, db, "admin", "auth.login", "2020-01-02T03:00:00+00:00")
	insertWebAdminAuditLog(t, db, "alice", "user.create", "2020-01-03T01:00:00+00:00")

	path := "/api/admin/audit-logs?date_from=2020-01-02&date_to=2020-01-02&actor=adm&action=user.&include_read=false&limit=1"
	status, headers, body := getAdminLogRaw(t, ts.URL, path, cookie)
	if status != 200 {
		t.Fatalf("audit status=%d body=%s", status, body)
	}
	rows := decodeAdminLogRows(t, body)
	if headers.Get("X-Total-Count") != "2" || headers.Get("X-Limit") != "1" || headers.Get("X-Offset") != "0" {
		t.Fatalf("pagination headers=%v", headers)
	}
	if len(rows) != 1 || rows[0]["action"] != "user.update" {
		t.Fatalf("first page rows=%#v", rows)
	}

	status, headers, body = getAdminLogRaw(t, ts.URL, path+"&offset=1", cookie)
	if status != 200 {
		t.Fatalf("audit second page status=%d body=%s", status, body)
	}
	rows = decodeAdminLogRows(t, body)
	if headers.Get("X-Total-Count") != "2" || headers.Get("X-Offset") != "1" || len(rows) != 1 || rows[0]["action"] != "user.create" {
		t.Fatalf("second page headers=%v rows=%#v", headers, rows)
	}

	for _, badPath := range []string{
		"/api/admin/audit-logs?date_from=2020-01-02",
		"/api/admin/audit-logs?limit=501",
		"/api/admin/audit-logs?include_read=maybe",
	} {
		status, _, body = getAdminLogRaw(t, ts.URL, badPath, cookie)
		if status != 422 {
			t.Fatalf("%s status=%d body=%s", badPath, status, body)
		}
	}

	status, headers, body = getAdminLogRaw(t, ts.URL, "/api/admin/audit-logs", cookie)
	if status != 200 {
		t.Fatalf("compat audit status=%d body=%s", status, body)
	}
	rows = decodeAdminLogRows(t, body)
	if headers.Get("X-Limit") != "100" || headers.Get("X-Total-Count") == "" || len(rows) == 0 {
		t.Fatalf("compat audit headers=%v rows=%#v", headers, rows)
	}
}

func TestAdminNotificationEventsFilterPaginationAndDisplayName(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, _ := loginCookieCSRF(t, ts.URL)
	account, err := db.CreateAccount(store.Account{DisplayName: "通知账号", CreatedBy: "admin", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateNotificationEvent(store.NotificationEvent{AccountID: account.ID, EventType: "failure", Recipient: "user@example.com", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateNotificationEvent(store.NotificationEvent{AccountID: account.ID, EventType: "captcha", Recipient: "user@example.com", Status: "sent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateNotificationEvent(store.NotificationEvent{EventType: "test", Recipient: "admin@example.com", Status: "failed"}); err != nil {
		t.Fatal(err)
	}

	accountID := strconv.FormatInt(account.ID, 10)
	path := "/api/admin/notification-events?account_id=" + accountID + "&event_type=failure&status=failed&limit=10&offset=0"
	status, headers, body := getAdminLogRaw(t, ts.URL, path, cookie)
	if status != 200 {
		t.Fatalf("notification status=%d body=%s", status, body)
	}
	rows := decodeAdminLogRows(t, body)
	if headers.Get("X-Total-Count") != "1" || len(rows) != 1 || rows[0]["account_display_name"] != "通知账号" {
		t.Fatalf("filtered rows headers=%v rows=%#v", headers, rows)
	}

	status, headers, body = getAdminLogRaw(t, ts.URL, "/api/admin/notification-events?account_id=0&limit=10", cookie)
	if status != 200 {
		t.Fatalf("system notification status=%d body=%s", status, body)
	}
	rows = decodeAdminLogRows(t, body)
	if headers.Get("X-Total-Count") != "1" || len(rows) != 1 || rows[0]["event_type"] != "test" || rows[0]["account_id"].(float64) != 0 {
		t.Fatalf("system rows headers=%v rows=%#v", headers, rows)
	}

	status, _, body = getAdminLogRaw(t, ts.URL, "/api/admin/notification-events?account_id=-1", cookie)
	if status != 422 {
		t.Fatalf("bad account_id status=%d body=%s", status, body)
	}

	status, headers, body = getAdminLogRaw(t, ts.URL, "/api/admin/notification-events", cookie)
	if status != 200 {
		t.Fatalf("compat notification status=%d body=%s", status, body)
	}
	rows = decodeAdminLogRows(t, body)
	if headers.Get("X-Limit") != "100" || headers.Get("X-Total-Count") != "3" || len(rows) != 3 {
		t.Fatalf("compat notification headers=%v rows=%#v", headers, rows)
	}
}

func TestDirectTestAndDigestNotificationsAreRecorded(t *testing.T) {
	ts, db := testServer(t)
	defer ts.Close()
	defer db.Close()
	cookie, csrf := loginCookieCSRF(t, ts.URL)

	for _, item := range []struct {
		path      string
		eventType string
	}{
		{"/api/settings/notifications/test", "test"},
		{"/api/settings/notifications/digest", "digest"},
	} {
		status, out := post(t, ts.URL, item.path, cookie, csrf, map[string]any{"recipient": "ops@example.com"})
		if status != 502 {
			t.Fatalf("%s status=%d out=%#v", item.path, status, out)
		}
		rows, total, err := db.ListNotificationEventsFiltered(store.NotificationEventFilter{EventType: item.eventType, Status: "failed", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(rows) != 1 {
			t.Fatalf("%s records total=%d rows=%#v", item.eventType, total, rows)
		}
		row := rows[0]
		if row.Recipient != "ops@example.com" || row.ErrorMessageSafe == "" || row.ProcessedAt == "" {
			t.Fatalf("%s record=%#v", item.eventType, row)
		}
	}
}
