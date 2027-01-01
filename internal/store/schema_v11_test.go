package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestSchemaV11SchedulerSettingsAndRuntimeMaterialPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := db.GetSchedulerSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.EgressGapExperimentEnabled || settings.UpdatedAt == "" {
		t.Fatalf("default scheduler settings=%#v", settings)
	}
	if err := db.SetEgressGapExperimentEnabled(true); err != nil {
		t.Fatal(err)
	}
	settings, err = db.GetSchedulerSettings()
	if err != nil || !settings.EgressGapExperimentEnabled {
		t.Fatalf("roundtrip scheduler settings=%#v err=%v", settings, err)
	}
	salt, err := db.GetRuntimeState(RuntimeStateEgressGroupSalt)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := db.GetRuntimeState(RuntimeStateEgressOrderSeed)
	if err != nil {
		t.Fatal(err)
	}
	if len(salt) != 64 || len(seed) != 64 || salt == seed {
		t.Fatalf("unexpected random material salt=%d seed=%d", len(salt), len(seed))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	salt2, _ := reopened.GetRuntimeState(RuntimeStateEgressGroupSalt)
	seed2, _ := reopened.GetRuntimeState(RuntimeStateEgressOrderSeed)
	if salt2 != salt || seed2 != seed {
		t.Fatal("egress random material changed across reopen")
	}
	settings, err = reopened.GetSchedulerSettings()
	if err != nil || !settings.EgressGapExperimentEnabled {
		t.Fatalf("reopened scheduler settings=%#v err=%v", settings, err)
	}
}

func TestSchemaV11ProxyAndScheduleJobColumnsRoundtrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	proxy, err := db.CreateProxy(Proxy{Name: "出口代理", Scheme: "socks5h", Host: "EXAMPLE.COM.", Port: 1080, Username: "User", EgressGroupLabel: "  上海　电信  ", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if proxy.EgressGroupLabel != "  上海　电信  " {
		t.Fatalf("egress label roundtrip=%q", proxy.EgressGroupLabel)
	}
	proxy.EgressGroupLabel = "更新标签"
	updated, err := db.UpdateProxy(proxy)
	if err != nil {
		t.Fatal(err)
	}
	if updated.EgressGroupLabel != "更新标签" {
		t.Fatalf("updated egress label=%q", updated.EgressGroupLabel)
	}

	account, err := db.CreateAccount(Account{DisplayName: "job 账号", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	job := ScheduleJob{JobDate: "2026-12-31", Wave: "first", AccountID: account.ID, ScheduledAt: FormatTime(time.Date(2026, 12, 31, 4, 15, 20, 0, time.UTC)), Status: "pending", ScheduleMode: "egress_gap_v1", EgressGroupType: "proxy", EgressGroupKey: "label:0123456789abcdef", EgressScope: "bbs", EgressGroupPosition: 2, EgressGapMinutes: 61, EgressJitterSeconds: 22, EgressCensoredReason: ""}
	id, inserted, err := db.InsertScheduleJob(job)
	if err != nil || !inserted {
		t.Fatalf("insert id=%d inserted=%v err=%v", id, inserted, err)
	}
	back, err := db.GetScheduleJob(id)
	if err != nil {
		t.Fatal(err)
	}
	if back.ScheduleMode != "egress_gap_v1" || back.EgressGroupType != "proxy" || back.EgressGroupKey != "label:0123456789abcdef" || back.EgressScope != "bbs" || back.EgressGroupPosition != 2 || back.EgressGapMinutes != 61 || back.EgressJitterSeconds != 22 {
		t.Fatalf("schedule metadata roundtrip=%#v", back)
	}
	if back.SlotValid {
		t.Fatal("experiment job should allow null slot_index")
	}
}

func TestRuntimeStateAndInsertScheduleJobTx(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.CreateAccount(Account{DisplayName: "tx 账号", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		tx, err := db.Begin()
		if err != nil {
			done <- err
			return
		}
		defer tx.Rollback()
		if err := SetRuntimeStateTx(tx, RuntimeStateEgressOrder, `{"groups":{}}`); err != nil {
			done <- err
			return
		}
		if _, err := GetRuntimeStateTx(tx, RuntimeStateEgressOrder); err != nil {
			done <- err
			return
		}
		_, _, err = InsertScheduleJobTx(tx, ScheduleJob{JobDate: "2027-01-01", Wave: "first", AccountID: account.ID, ScheduledAt: Now(), Status: "pending"})
		if err != nil {
			done <- err
			return
		}
		done <- tx.Commit()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("tx-aware runtime_state/job operations deadlocked")
	}
}

func TestMigrateV10ScheduleAndProxyColumns(t *testing.T) {
	raw, err := sql.Open("sqlite", "file:schema-v11-migrate?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`CREATE TABLE proxies(id INTEGER PRIMARY KEY, name TEXT NOT NULL, scheme TEXT NOT NULL, host TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL DEFAULT '', password_enc TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1, last_test_at TEXT, last_test_ok INTEGER, last_test_error_safe TEXT NOT NULL DEFAULT '', created_by TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE schedule_jobs(id INTEGER PRIMARY KEY, job_date TEXT NOT NULL, wave TEXT NOT NULL, account_id INTEGER NOT NULL, slot_index INTEGER, scheduled_at TEXT NOT NULL, status TEXT NOT NULL, run_id INTEGER, parent_job_id INTEGER, result_status TEXT, result_error_type TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := migrateExisting(raw); err != nil {
		t.Fatal(err)
	}
	proxyCols, err := tableColumns(raw, "proxies")
	if err != nil {
		t.Fatal(err)
	}
	if !proxyCols["egress_group_label"] {
		t.Fatal("proxies.egress_group_label missing after migration")
	}
	jobCols, err := tableColumns(raw, "schedule_jobs")
	if err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"schedule_mode", "egress_group_type", "egress_group_key", "egress_scope", "egress_group_position", "egress_gap_minutes", "egress_jitter_seconds", "egress_censored_reason"} {
		if !jobCols[col] {
			t.Fatalf("schedule_jobs.%s missing after migration", col)
		}
	}
}
