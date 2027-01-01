package store

import "database/sql"

func getSchedulerSettings(exec SQLExecutor) (SchedulerSettings, error) {
	var out SchedulerSettings
	var enabled int
	err := exec.QueryRow("SELECT egress_gap_experiment_enabled,updated_at FROM scheduler_settings WHERE id=1").Scan(&enabled, &out.UpdatedAt)
	out.EgressGapExperimentEnabled = enabled != 0
	return out, err
}

func (db *DB) GetSchedulerSettings() (SchedulerSettings, error) {
	return getSchedulerSettings(db)
}

func GetSchedulerSettingsTx(tx *sql.Tx) (SchedulerSettings, error) {
	return getSchedulerSettings(tx)
}

func setEgressGapExperimentEnabled(exec SQLExecutor, enabled bool) error {
	res, err := exec.Exec("UPDATE scheduler_settings SET egress_gap_experiment_enabled=?,updated_at=? WHERE id=1", boolint(enabled), Now())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) SetEgressGapExperimentEnabled(enabled bool) error {
	return setEgressGapExperimentEnabled(db, enabled)
}

func SetEgressGapExperimentEnabledTx(tx *sql.Tx, enabled bool) error {
	return setEgressGapExperimentEnabled(tx, enabled)
}
