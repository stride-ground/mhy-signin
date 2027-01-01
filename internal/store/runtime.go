package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

const (
	RuntimeStateEgressGroupSalt = "egress_group_salt"
	RuntimeStateEgressOrderSeed = "egress_order_seed"
	RuntimeStateEgressOrder     = "egress_order_state"
	RuntimeStateSchedulerChange = "scheduler_settings_last_change"
)

func setRuntimeState(exec SQLExecutor, key, value string) error {
	_, err := exec.Exec("INSERT INTO runtime_state(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at", key, value, Now())
	return err
}

func getRuntimeState(exec SQLExecutor, key string) (string, error) {
	var value string
	err := exec.QueryRow("SELECT value FROM runtime_state WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return value, err
}

func SetRuntimeStateTx(tx *sql.Tx, key, value string) error {
	return setRuntimeState(tx, key, value)
}

func GetRuntimeStateTx(tx *sql.Tx, key string) (string, error) {
	return getRuntimeState(tx, key)
}

func ensureRuntimeRandomKey(exec SQLExecutor, key string) error {
	value, err := getRuntimeState(exec, key)
	if err == nil && value != "" {
		return nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	return setRuntimeState(exec, key, hex.EncodeToString(buf))
}

func ensureEgressRandomMaterial(exec SQLExecutor) error {
	if err := ensureRuntimeRandomKey(exec, RuntimeStateEgressGroupSalt); err != nil {
		return err
	}
	return ensureRuntimeRandomKey(exec, RuntimeStateEgressOrderSeed)
}
