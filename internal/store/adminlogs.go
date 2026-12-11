package store

type AuditLogFilter struct {
	Actor       string
	Action      string
	ExcludeRead bool
	FromUTC     string
	ToUTC       string
	Limit       int
	Offset      int
}

type NotificationEventFilter struct {
	AccountSet bool
	AccountID  int64
	EventType  string
	Status     string
	FromUTC    string
	ToUTC      string
	Limit      int
	Offset     int
}

func adminLogPage(limit, offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	return logLimit(limit), offset
}

func (db *DB) ListAuditLogsFiltered(filter AuditLogFilter) ([]AuditLog, int, error) {
	where, args := timeRangeFilter("created_at", filter.FromUTC, filter.ToUTC)
	if filter.ExcludeRead {
		where += " AND action NOT IN ('auth.login','auth.login_failed','account.list','account.view')"
	}
	if filter.Actor != "" {
		where += " AND instr(lower(actor), lower(?)) > 0"
		args = append(args, filter.Actor)
	}
	if filter.Action != "" {
		where += " AND instr(lower(action), lower(?)) > 0"
		args = append(args, filter.Action)
	}
	var total int
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE 1=1"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := adminLogPage(filter.Limit, filter.Offset)
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := db.Query("SELECT id,actor,action,target_type,target_id,ip,created_at,detail_json_safe FROM audit_logs WHERE 1=1"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditLog{}
	for rows.Next() {
		row, err := scanAuditLog(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

func (db *DB) ListNotificationEventsFiltered(filter NotificationEventFilter) ([]NotificationEvent, int, error) {
	where, args := timeRangeFilter("created_at", filter.FromUTC, filter.ToUTC)
	if filter.AccountSet {
		if filter.AccountID == 0 {
			where += " AND account_id IS NULL"
		} else {
			where += " AND account_id=?"
			args = append(args, filter.AccountID)
		}
	}
	if filter.EventType != "" {
		where += " AND event_type=?"
		args = append(args, filter.EventType)
	}
	if filter.Status != "" {
		where += " AND status=?"
		args = append(args, filter.Status)
	}
	var total int
	if err := db.QueryRow("SELECT COUNT(*) FROM notification_events WHERE 1=1"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := adminLogPage(filter.Limit, filter.Offset)
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := db.Query("SELECT id,account_id,event_type,recipient,status,error_message_safe,subject,body,not_before,processed_at,created_at FROM notification_events WHERE 1=1"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []NotificationEvent{}
	for rows.Next() {
		row, err := scanNotificationEvent(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}
