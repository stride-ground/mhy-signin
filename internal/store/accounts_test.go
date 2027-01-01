package store

import "testing"

func TestTargetedAccountUpdatesPreserveUnrelatedColumns(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	account, err := db.CreateAccount(Account{DisplayName: "原始名字", Enabled: true, DeviceJSON: `{"id":"old"}`, TaskConfigJSON: `{"old":true}`})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE accounts SET display_name=?,enabled=?,task_config_json=? WHERE id=?", "并发修改后名字", 0, `{"changed":true}`, account.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.UpdateAccountCookieEnc(account.ID, "enc-cookie"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAccountDeviceJSON(account.ID, `{"id":"new"}`); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAccountReauthRequired(account.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAccountQRCredentials(account.ID, "enc-qr-cookie", "enc-qr-stoken", "uid-1", "stuid-1", "mid-1"); err != nil {
		t.Fatal(err)
	}

	back, err := db.GetAccount(account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.DisplayName != "并发修改后名字" || back.Enabled || back.TaskConfigJSON != `{"changed":true}` {
		t.Fatalf("unrelated columns overwritten: %#v", back)
	}
	if back.CNCookieEnc != "enc-qr-cookie" || back.STokenEnc != "enc-qr-stoken" || back.UID != "uid-1" || back.STUID != "stuid-1" || back.MID != "mid-1" {
		t.Fatalf("qr credential columns not updated: %#v", back)
	}
	if back.DeviceJSON != `{"id":"new"}` || !back.ReauthRequired {
		t.Fatalf("targeted columns not updated: %#v", back)
	}
}
