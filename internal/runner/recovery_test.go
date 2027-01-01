package runner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stride-ground/mhy-signin/internal/recovery"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/signin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

// recoveryE2ETransport 是端到端恢复链路的 fake 上游，行为受旗帜控制。
type recoveryE2ETransport struct {
	t                 *testing.T
	signInRetcode     int
	verifyRetcode     int
	signed            bool
	sawChallengeInReq bool
	neverChallenge    bool
}

func (tr *recoveryE2ETransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	switch req.URL.Path {
	case "/apihub/wapi/getUserMissionsState":
		if tr.signed {
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":0,"already_received_points":20,"total_points":100,"states":[{"mission_id":58,"is_get_award":true},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
		} else {
			body = `{"retcode":0,"message":"OK","data":{"can_get_points":10,"already_received_points":0,"total_points":100,"states":[{"mission_id":58,"is_get_award":false},{"mission_id":59,"is_get_award":true},{"mission_id":60,"is_get_award":true},{"mission_id":61,"is_get_award":true}]}}`
		}
	case "/apihub/app/api/signIn":
		if !tr.neverChallenge && req.Header.Get("x-rpc-challenge") != "" {
			tr.sawChallengeInReq = true
			tr.signed = true
			body = `{"retcode":0,"message":"OK","data":{}}`
		} else if tr.signInRetcode == 0 {
			tr.signed = true
			body = `{"retcode":0,"message":"OK","data":{}}`
		} else {
			body = fmt.Sprintf(`{"retcode":%d,"message":"m","data":{}}`, tr.signInRetcode)
		}
	case "/misc/api/createVerification":
		body = `{"retcode":0,"message":"OK","data":{"gt":"gt-e2e","challenge":"challenge-e2e","new_captcha":true}}`
	case "/misc/api/verifyVerification":
		if tr.verifyRetcode == 0 {
			body = `{"retcode":0,"message":"OK","data":{"challenge":"business-challenge-e2e"}}`
		} else {
			body = fmt.Sprintf(`{"retcode":%d,"message":"m","data":{}}`, tr.verifyRetcode)
		}
	case "/post/api/getForumPostList":
		body = `{"retcode":0,"message":"OK","data":{"list":[]}}`
	default:
		tr.t.Errorf("unexpected request: %s", req.URL.String())
		body = `{"retcode":999,"message":"unexpected","data":{}}`
	}
	return fakeJSONResponse(body), nil
}

func setupRecoveryFixture(t *testing.T, tr http.RoundTripper) (*store.DB, *Manager, store.Account) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	box, err := sec.NewSecretBox([]string{"Ig8SG6i3U4iTSFS5_UQ3Gk53eibMvFftqa_Fk1enNME="})
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(db, box, "Asia/Shanghai", "")
	manager.newClient = func() *signin.Client {
		return &signin.Client{HTTP: &http.Client{Transport: tr}, RandSleep: false}
	}
	secret := "ltuid=1; cookie_token=runner-secret;"
	enc, err := box.EncryptSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	stokenEnc, err := box.EncryptSecret("stuid=1; stoken=stoken-value; mid=mid-value;")
	if err != nil {
		t.Fatal(err)
	}
	taskConfig, _ := json.Marshal(map[string]any{
		"mihoyobbs": map[string]any{"enable": true, "checkin": true, "checkin_list": []any{2}},
		"games":     map[string]any{"cn": map[string]any{"enable": false}},
	})
	account, err := db.CreateAccount(store.Account{
		DisplayName: "测试账号", Enabled: true, CNCookieEnc: enc, STokenEnc: stokenEnc, DeviceJSON: "{}", TaskConfigJSON: string(taskConfig),
		NotifyEmailEnabled: true, NotifyEmail: "user@example.com", NotifyOnCaptcha: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateNotificationSettings(store.NotificationSettings{
		PublicBaseURL: "https://signin.example.com",
	}); err != nil {
		t.Fatal(err)
	}
	return db, manager, account
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func waitForRecovery(t *testing.T, db *store.DB, recoveryID int64, cond func(store.CaptchaRecovery) bool, what string) store.CaptchaRecovery {
	t.Helper()
	var current store.CaptchaRecovery
	waitFor(t, 3*time.Second, func() bool {
		var err error
		current, err = db.GetCaptchaRecovery(recoveryID)
		return err == nil && cond(current)
	}, what)
	return current
}

// TestRecoveryEndToEnd 是 CR-0003 的王冠集成测试：
// captcha 通知事件 → 恢复创建 → 发送时链接替换 → 兑换 → 阶段一执行 →
// 挑战下发 → 用户提交 → 阶段二执行 → write_confirmed 成功。
func TestRecoveryEndToEnd(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 1034, verifyRetcode: 0}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	// 1. 触发 captcha 签到执行：通知事件 + 恢复记录应被创建。
	runID, err := manager.Start(account.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	var eventID, recoveryID int64
	var body string
	waitFor(t, 3*time.Second, func() bool {
		if err := db.QueryRow("SELECT id, body FROM notification_events ORDER BY id DESC LIMIT 1").Scan(&eventID, &body); err != nil {
			return false
		}
		return db.QueryRow("SELECT id FROM captcha_recoveries WHERE account_id=?", account.ID).Scan(&recoveryID) == nil
	}, "captcha notification and recovery row")

	err = db.QueryRow("SELECT id, body FROM notification_events ORDER BY id DESC LIMIT 1").Scan(&eventID, &body)
	if err != nil {
		t.Fatalf("notification event missing: %v", err)
	}
	if !strings.Contains(body, recovery.LinkPlaceholder) {
		t.Fatalf("event body should contain placeholder before send: %s", body)
	}
	err = db.QueryRow("SELECT id FROM captcha_recoveries WHERE account_id=?", account.ID).Scan(&recoveryID)
	if err != nil {
		t.Fatalf("recovery not created: %v", err)
	}
	rec, err := db.GetCaptchaRecovery(recoveryID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.State != recovery.StateIssued || rec.NotificationEventID != eventID || rec.OriginRunID != runID {
		t.Fatalf("unexpected recovery state: %#v", rec)
	}
	if rec.BootstrapTokenHash != "" {
		t.Fatal("token hash must be empty before actual send")
	}

	// 2. 发送时替换链接：明文 token 只出现在邮件正文。
	settings, _ := db.GetNotificationSettings()
	events, _ := db.ListNotificationEvents(10)
	var event store.NotificationEvent
	for _, e := range events {
		if e.ID == eventID {
			event = e
		}
	}
	sentBody := manager.substituteRecoveryLink(event, settings)
	if strings.Contains(sentBody, recovery.LinkPlaceholder) {
		t.Fatal("placeholder must be replaced at send time")
	}
	prefix := fmt.Sprintf("https://signin.example.com/recover/%d#k=", recoveryID)
	idx := strings.Index(sentBody, prefix)
	if idx < 0 {
		t.Fatalf("link missing in sent body: %s", sentBody)
	}
	tokenStart := idx + len(prefix)
	tokenEnd := strings.IndexAny(sentBody[tokenStart:], "\r\n ")
	if tokenEnd < 0 {
		tokenEnd = len(sentBody) - tokenStart
	}
	token := sentBody[tokenStart : tokenStart+tokenEnd]
	if len(token) < 40 {
		t.Fatalf("token too short: %q", token)
	}
	rec, _ = db.GetCaptchaRecovery(recoveryID)
	if rec.BootstrapTokenHash != recovery.HashToken(token) {
		t.Fatal("stored hash must match sent token")
	}
	if rec.BootstrapExpiresAt == "" {
		t.Fatal("bootstrap expiry must be stamped at send time")
	}
	// 邮件事件正文落库后不得含明文 token。
	var storedBody string
	if err := db.QueryRow("SELECT body FROM notification_events WHERE id=?", eventID).Scan(&storedBody); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedBody, token) {
		t.Fatal("plaintext token must not persist in notification event")
	}

	// 3. 模拟 web 层兑换：发行 session。
	if !recovery.Exchangeable(&rec, time.Now().UTC()) {
		t.Fatal("recovery should be exchangeable after send")
	}
	sessionToken := recovery.NewToken()
	rec.State = recovery.StateActive
	rec.SessionTokenHash = recovery.HashToken(sessionToken)
	rec.SessionExpiresAt = store.FormatTime(time.Now().UTC().Add(recovery.SessionTTL))
	rec.BootstrapExchangedAt = store.FormatTime(time.Now().UTC())
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}

	// 4. 阶段一执行：1034 → 创建挑战 → awaiting_user。
	phase1Run, err := manager.StartRecovery(recoveryID, 1)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, recoveryID, func(current store.CaptchaRecovery) bool {
		return current.ExecState == recovery.ExecAwaitingUser
	}, "phase1 recovery state")
	if rec.ExecState != recovery.ExecAwaitingUser {
		t.Fatalf("exec_state=%q after phase1", rec.ExecState)
	}
	if rec.Phase1RunID != phase1Run {
		t.Fatalf("phase1 run link=%d, want %d", rec.Phase1RunID, phase1Run)
	}
	challenge, err := recovery.ParseChallenge(rec.ChallengePayload)
	if err != nil || challenge.Challenge != "challenge-e2e" || challenge.GT != "gt-e2e" {
		t.Fatalf("challenge payload=%#v err=%v", challenge, err)
	}
	if challenge.Version != "v3" || !challenge.NewCaptcha {
		t.Fatalf("challenge version/captcha mismatch: %#v", challenge)
	}

	// 5. 用户提交验证结果 → 阶段二执行 → write_confirmed。
	resolution := recovery.ResolutionPayload{
		Version:          "v3",
		GeetestChallenge: "challenge-e2e",
		GeetestValidate:  "validate-e2e-plaintext-should-redact",
		GeetestSeccode:   "validate-e2e-plaintext-should-redact|jordan",
	}
	rec.ResolutionPayload = resolution.MarshalText()
	rec.ExecState = recovery.ExecAwaitingUser
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}
	phase2Run, err := manager.StartRecovery(recoveryID, 2)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, recoveryID, func(current store.CaptchaRecovery) bool {
		return current.State == recovery.StateSuccess
	}, "phase2 recovery success")
	if rec.State != recovery.StateSuccess {
		t.Fatalf("state=%q detail=%q", rec.State, rec.ResultDetailSafe)
	}
	if rec.ResultStatus != recovery.ResultWriteConfirmed {
		t.Fatalf("result_status=%q", rec.ResultStatus)
	}
	if rec.ResolutionPayload != "" {
		t.Fatal("resolution must be cleared after terminal success")
	}
	if !tr.sawChallengeInReq {
		t.Fatal("signIn retry must carry x-rpc-challenge")
	}

	// 6. 阶段二 run 的日志与摘要不得含 validate 明文。
	run, _ := db.GetRun(phase2Run)
	if strings.Contains(run.OutputTailSafe, "validate-e2e-plaintext-should-redact") {
		t.Fatalf("validate leaked into run log: %s", run.OutputTailSafe)
	}
	if strings.Contains(run.SummaryJSON, "validate-e2e-plaintext-should-redact") {
		t.Fatalf("validate leaked into run summary: %s", run.SummaryJSON)
	}
	if strings.Contains(run.OutputTailSafe, "runner-secret") || strings.Contains(run.SummaryJSON, "runner-secret") {
		t.Fatal("credential leaked into run artifacts")
	}
}

// TestRecoveryVerifyRejectedReturnsToAwaitingUser 验证验证被拒后可刷新重试。
func TestRecoveryVerifyRejectedReturnsToAwaitingUser(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 1034, verifyRetcode: 1034}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, OriginRunID: 0, Kind: "bbs",
		State: recovery.StateActive, ExecState: recovery.ExecIdle,
		SessionTokenHash: recovery.HashToken(recovery.NewToken()),
		SessionExpiresAt: store.FormatTime(time.Now().UTC().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	phase1Run, err := manager.StartRecovery(rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, rec.ID, func(current store.CaptchaRecovery) bool {
		return current.ExecState == recovery.ExecAwaitingUser
	}, "phase1 challenge state")
	if rec.ExecState != recovery.ExecAwaitingUser {
		t.Fatalf("exec_state=%q", rec.ExecState)
	}
	if rec.Phase1RunID != phase1Run {
		t.Fatalf("phase1 run link=%d, want %d", rec.Phase1RunID, phase1Run)
	}

	resolution := recovery.ResolutionPayload{
		Version: "v3", GeetestChallenge: "challenge-e2e",
		GeetestValidate: "bad-validate", GeetestSeccode: "bad-validate|jordan",
	}
	rec.ResolutionPayload = resolution.MarshalText()
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}
	phase2Run, err := manager.StartRecovery(rec.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, rec.ID, func(current store.CaptchaRecovery) bool {
		return !recovery.Terminal(current.State) && current.ExecState == recovery.ExecAwaitingUser
	}, "phase2 rejection recovery state")
	if recovery.Terminal(rec.State) {
		t.Fatalf("verify rejection must not be terminal: state=%q", rec.State)
	}
	if rec.ExecState != recovery.ExecAwaitingUser {
		t.Fatalf("exec_state=%q after rejection", rec.ExecState)
	}
	if rec.Phase2RunID != phase2Run {
		t.Fatalf("phase2 run link=%d, want %d", rec.Phase2RunID, phase2Run)
	}
	if rec.ChallengePayload != "" {
		t.Fatal("consumed challenge must be cleared after rejection")
	}
	if rec.ResolutionPayload != "" {
		t.Fatal("resolution must be cleared after rejection")
	}
	if rec.ResultDetailSafe == "" {
		t.Fatal("user-facing detail should explain retry path")
	}
}

// TestRecoveryCredentialExpiredIsTerminal 验证凭据失效立即终态。
func TestRecoveryCredentialExpiredIsTerminal(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: -100}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, Kind: "bbs",
		State: recovery.StateActive, ExecState: recovery.ExecIdle,
		SessionTokenHash: recovery.HashToken(recovery.NewToken()),
		SessionExpiresAt: store.FormatTime(time.Now().UTC().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	phase1Run, err := manager.StartRecovery(rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, rec.ID, func(current store.CaptchaRecovery) bool {
		return current.State == recovery.StateFailed
	}, "credential-expired recovery terminal state")
	if rec.State != recovery.StateFailed {
		t.Fatalf("state=%q", rec.State)
	}
	if rec.Phase1RunID != phase1Run {
		t.Fatalf("phase1 run link=%d, want %d", rec.Phase1RunID, phase1Run)
	}
	if rec.ResultDetailSafe == "" {
		t.Fatal("terminal failure should carry user-facing detail")
	}
}

// TestRecoveryStaleRunResultDiscarded 验证 resend 后旧执行结果不落库。
func TestRecoveryStaleRunResultDiscarded(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 1034}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, Kind: "bbs",
		State: recovery.StateActive, ExecState: recovery.ExecIdle,
		SessionTokenHash: recovery.HashToken(recovery.NewToken()),
		SessionExpiresAt: store.FormatTime(time.Now().UTC().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	// 手动构造一次 run 并关联，然后模拟 resend 重置（清空 run 关联），
	// 再执行旧 run：结果必须被丢弃。
	run, err := db.CreateRun(account.ID, "captcha_recovery")
	if err != nil {
		t.Fatal(err)
	}
	rec.Phase1RunID = run.ID
	rec.ExecState = recovery.ExecPhase1Running
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}
	// 模拟重发：重置状态机，清空关联。
	rec.Phase1RunID = 0
	rec.ExecState = recovery.ExecIdle
	if err := db.UpdateCaptchaRecovery(rec); err != nil {
		t.Fatal(err)
	}
	manager.executeRecovery(run.ID, rec)
	after, _ := db.GetCaptchaRecovery(rec.ID)
	if after.ChallengePayload != "" || after.ExecState == recovery.ExecAwaitingUser {
		t.Fatalf("stale run result must be discarded: %#v", after)
	}
}

// TestSupersedeOnNewCaptchaNotification 验证新 captcha 通知取代旧恢复。
func TestSupersedeOnNewCaptchaNotification(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 1034}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	old, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, Kind: "bbs",
		State: recovery.StateActive, ExecState: recovery.ExecAwaitingUser,
		SessionTokenHash: recovery.HashToken(recovery.NewToken()),
		SessionExpiresAt: store.FormatTime(time.Now().UTC().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks := []signin.TaskResult{{Key: "mihoyobbs", Name: "米游社社区签到", Status: "captcha"}}
	manager.queueRunNotification(account, 1, "manual", "captcha", "captcha", "触发验证码", nil, "", nil, tasks)

	after, err := db.GetCaptchaRecovery(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != recovery.StateSuperseded {
		t.Fatalf("old recovery state=%q", after.State)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM captcha_recoveries WHERE account_id=? AND state='issued'", account.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 new issued recovery, got %d", count)
	}
}

// TestTerminalRecoveryCannotRestart 验证终态恢复拒绝再启动。
func TestTerminalRecoveryCannotRestart(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 1034}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, Kind: "bbs",
		State: recovery.StateSuccess, ExecState: recovery.ExecIdle,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.StartRecovery(rec.ID, 1); err == nil {
		t.Fatal("terminal recovery must reject new phase execution")
	}
}

// TestDirectSuccessSkipsChallengeCreation 验证阶段一直接成功不创建挑战。
func TestDirectSuccessSkipsChallengeCreation(t *testing.T) {
	tr := &recoveryE2ETransport{t: t, signInRetcode: 0}
	db, manager, account := setupRecoveryFixture(t, tr)
	defer func() { manager.Close(); db.Close() }()

	rec, err := db.CreateCaptchaRecovery(store.CaptchaRecovery{
		AccountID: account.ID, Kind: "bbs",
		State: recovery.StateActive, ExecState: recovery.ExecIdle,
		SessionTokenHash: recovery.HashToken(recovery.NewToken()),
		SessionExpiresAt: store.FormatTime(time.Now().UTC().Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	phase1Run, err := manager.StartRecovery(rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	rec = waitForRecovery(t, db, rec.ID, func(current store.CaptchaRecovery) bool {
		return current.State == recovery.StateSuccess
	}, "direct-success recovery terminal state")
	if rec.State != recovery.StateSuccess {
		t.Fatalf("state=%q", rec.State)
	}
	if rec.Phase1RunID != phase1Run {
		t.Fatalf("phase1 run link=%d, want %d", rec.Phase1RunID, phase1Run)
	}
	if rec.ResultStatus != recovery.ResultWriteConfirmed {
		t.Fatalf("result_status=%q", rec.ResultStatus)
	}
	if rec.ChallengePayload != "" {
		t.Fatal("direct success must not create challenge")
	}
}
