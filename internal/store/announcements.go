package store

const MaxAgentAnnouncements = 20

func scanAgentAnnouncement(row interface{ Scan(...any) error }) (AgentAnnouncement, error) {
	var a AgentAnnouncement
	err := row.Scan(&a.ID, &a.Title, &a.Body, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

const agentAnnouncementCols = "id,title,body,created_by,created_at,updated_at"

func (db *DB) CreateAgentAnnouncement(a AgentAnnouncement) (AgentAnnouncement, error) {
	now := Now()
	res, err := db.Exec("INSERT INTO agent_announcements(title,body,created_by,created_at,updated_at) VALUES(?,?,?,?,?)", a.Title, a.Body, a.CreatedBy, now, now)
	if err != nil {
		return AgentAnnouncement{}, err
	}
	a.ID, _ = res.LastInsertId()
	a.CreatedAt = now
	a.UpdatedAt = now
	return a, nil
}

func (db *DB) ListAgentAnnouncements() ([]AgentAnnouncement, error) {
	rows, err := db.Query("SELECT " + agentAnnouncementCols + " FROM agent_announcements ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentAnnouncement{}
	for rows.Next() {
		a, err := scanAgentAnnouncement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (db *DB) CountAgentAnnouncements() (int, error) {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM agent_announcements").Scan(&count)
	return count, err
}

func (db *DB) UpdateAgentAnnouncement(id int64, title, body string) (AgentAnnouncement, error) {
	res, err := db.Exec("UPDATE agent_announcements SET title=?, body=?, updated_at=? WHERE id=?", title, body, Now(), id)
	if err != nil {
		return AgentAnnouncement{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return AgentAnnouncement{}, ErrNotFound
	}
	row := db.QueryRow("SELECT "+agentAnnouncementCols+" FROM agent_announcements WHERE id=?", id)
	return scanAgentAnnouncement(row)
}

func (db *DB) DeleteAgentAnnouncement(id int64) error {
	res, err := db.Exec("DELETE FROM agent_announcements WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
