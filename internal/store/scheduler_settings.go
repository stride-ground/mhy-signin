package store

func (db *DB) GetSchedulerSettings() (SchedulerSettings, error) {
	var out SchedulerSettings
	var enabled int
	err := db.QueryRow("SELECT egress_gap_experiment_enabled,updated_at FROM scheduler_settings WHERE id=1").Scan(&enabled, &out.UpdatedAt)
	out.EgressGapExperimentEnabled = enabled != 0
	return out, err
}

func (db *DB) SetEgressGapExperimentEnabled(enabled bool) error {
	res, err := db.Exec("UPDATE scheduler_settings SET egress_gap_experiment_enabled=?,updated_at=? WHERE id=1", boolint(enabled), Now())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
