package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/stride-ground/mhy-signin/internal/auth"

	"github.com/stride-ground/mhy-signin/internal/qrlogin"
	"github.com/stride-ground/mhy-signin/internal/store"
)

func (s *Server) qrCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	sess, ok := s.requireAuth(w, r)
	if !ok || !s.requireCSRF(w, r, sess) {
		return
	}
	var in qrCreateIn
	if decodeJSON(r, &in) != nil {
		writeError(w, 422, "请求格式不正确")
		return
	}
	if in.Flow == "" {
		in.Flow = "app_bbs"
	}
	if in.Flow != "app_bbs" {
		writeError(w, 422, "当前版本只支持 app_bbs 扫码通道")
		return
	}
	var bindAccountID int64
	if in.AccountID != 0 {
		if _, err := s.db.GetAccount(in.AccountID); err != nil {
			writeError(w, 404, "要绑定的账号不存在")
			return
		}
		bindAccountID = in.AccountID
	}
	if bindAccountID == 0 && strings.TrimSpace(in.DisplayName) == "" {
		writeError(w, 422, "缺少展示名或绑定账号")
		return
	}
	deviceID := qrlogin.NewDeviceID()
	ticket, qrURL, msg, err := s.qr.CreateQR(in.Flow, deviceID)
	if err != nil {
		writeError(w, 502, "二维码创建失败："+msg)
		return
	}
	ls, err := s.db.CreateLoginSession(store.LoginSession{Flow: in.Flow, Ticket: ticket, Status: "created", QRURL: qrURL, DeviceID: deviceID, DisplayName: strings.TrimSpace(in.DisplayName), CreatedBy: sess.Username, BindAccountID: bindAccountID, ExpiresAt: time.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.999999+00:00")})
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "qr.create", "login_session", fmtInt(ls.ID), map[string]any{"flow": in.Flow, "bind_account_id": bindAccountID})
	writeJSON(w, 201, map[string]any{"session_id": ls.ID, "flow": ls.Flow, "qr_url": ls.QRURL, "status": ls.Status})
}

func (s *Server) qrSubroutes(w http.ResponseWriter, r *http.Request) {
	id := idAt(r.URL.Path, "/api/auth/mihoyo/qr/")
	if id == 0 {
		writeError(w, 404, "not found")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/image") {
		s.qrImage(w, r, id)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/status") {
		s.qrStatus(w, r, id)
		return
	}
	writeError(w, 404, "not found")
}

func (s *Server) qrStatusOut(sess store.LoginSession, message string, keys []string, uid string, created bool) map[string]any {
	accountEnabled := false
	if sess.ResultAccountID != 0 {
		if account, err := s.db.GetAccount(sess.ResultAccountID); err == nil {
			accountEnabled = account.Enabled
		}
	}
	return map[string]any{"session_id": sess.ID, "status": sess.Status, "message": message, "credential_keys": keys, "uid": uid, "account_id": sess.ResultAccountID, "bind_account_id": sess.BindAccountID, "created": created, "account_enabled": accountEnabled}
}

func (s *Server) qrStatus(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	lock := &s.qrStatusLocks[uint64(id)%uint64(len(s.qrStatusLocks))]
	lock.Lock()
	defer lock.Unlock()
	ls, err := s.db.GetLoginSession(id)
	if err != nil {
		writeError(w, 404, "扫码会话不存在")
		return
	}
	if ls.Status == "confirmed" {
		payload := map[string]any{}
		plain := decryptBox(s.box, ls.CredentialsEncJSON)
		_ = json.Unmarshal([]byte(plain), &payload)
		cookies, _ := payload["cookies"].(map[string]any)
		keys := []string{}
		for k := range cookies {
			keys = append(keys, k)
		}
		uid := ""
		ui, _ := payload["user_info"].(map[string]any)
		if v, ok := ui["aid"].(string); ok {
			uid = v
		}
		writeJSON(w, 200, s.qrStatusOut(ls, ls.ErrorMessageSafe, keys, uid, false))
		return
	}
	created := false
	result := s.qr.QueryQR(ls.Flow, ls.DeviceID, ls.Ticket)
	ls.Status = result.Status
	ls.ErrorMessageSafe = result.Message
	keys := []string{}
	uid := ""
	if result.Status == "confirmed" {
		cookies, errs := qrlogin.CompleteCookies(s.qr, result.Cookies, result.UserInfo, ls.DeviceID)
		if len(errs) > 0 {
			ls.ErrorMessageSafe = strings.Join(errs, ";")
		}
		payload := map[string]any{"cookies": cookies, "user_info": result.UserInfo}
		raw, _ := json.Marshal(payload)
		enc, err := s.box.EncryptSecret(string(raw))
		if err == nil {
			ls.CredentialsEncJSON = enc
		}
		for k := range cookies {
			keys = append(keys, k)
		}
		if v, ok := result.UserInfo["aid"].(string); ok {
			uid = v
		}
		if ls.BindAccountID != 0 {
			accountID, bindErr := s.bindQRAccount(ls, cookies, result.UserInfo)
			if accountID != 0 {
				ls.ResultAccountID = accountID
				s.auditQRCredentialWrite(r, ls, accountID, "qr.rebind")
			}
			if bindErr != "" {
				ls.ErrorMessageSafe = bindErr
			}
		} else if ls.DisplayName != "" {
			accountID, createdNew, upsertErr := s.upsertQRAccount(ls, cookies, result.UserInfo)
			if upsertErr != nil {
				ls.ErrorMessageSafe = "扫码确认成功，但账号凭据保存失败，请重新发起扫码或联系管理员"
			} else if accountID != 0 {
				ls.ResultAccountID = accountID
				created = createdNew
				s.auditQRCredentialWrite(r, ls, accountID, "qr.upsert")
			}
		}
	}
	_ = s.db.UpdateLoginSession(ls)
	writeJSON(w, 200, s.qrStatusOut(ls, ls.ErrorMessageSafe, keys, uid, created))
}

func (s *Server) auditQRCredentialWrite(r *http.Request, ls store.LoginSession, accountID int64, action string) {
	a, err := s.db.GetAccount(accountID)
	detail := map[string]any{"login_session_id": ls.ID, "via": "scan_confirm"}
	if err == nil {
		detail["display_name"] = a.DisplayName
	}
	b, _ := json.Marshal(detail)
	_ = s.db.Audit(ls.CreatedBy, action, "account", fmtInt(accountID), auth.ClientIP(r), string(b))
}

func qrCredentials(cookies map[string]string, userInfo map[string]any) credentialsIn {
	cookie := qrlogin.FormatAccountCookie(cookies)
	stoken := cookies["stoken_v2"]
	if stoken == "" {
		stoken = cookies["stoken"]
	}
	uid := stringValue(userInfo["aid"])
	if uid == "" {
		uid = stringValue(userInfo["uid"])
	}
	mid := stringValue(userInfo["mid"])
	if mid == "" {
		mid = cookies["ltmid_v2"]
	}
	if mid == "" {
		mid = cookies["account_mid_v2"]
	}
	return credentialsIn{CNCookie: &cookie, SToken: &stoken, UID: &uid, STUID: &uid, MID: &mid}
}

func (s *Server) upsertQRAccount(ls store.LoginSession, cookies map[string]string, userInfo map[string]any) (int64, bool, error) {
	accounts, err := s.db.ListAccounts(false)
	if err != nil {
		return 0, false, err
	}
	a, found := matchAccountByNormalizedDisplayName(accounts, ls.DisplayName)
	if !found {
		a = store.Account{DisplayName: ls.DisplayName, CreatedBy: ls.CreatedBy, Enabled: false, DeviceJSON: jsonMarshal(DefaultDevice()), TaskConfigJSON: jsonMarshal(DefaultTaskConfig()), NotifyOnFailure: true, NotifyOnCaptcha: true, NotifyOnCredentialExpired: true}
	}
	creds := qrCredentials(cookies, userInfo)
	if err := applyCredentials(s.box, &a, &creds); err != nil {
		return 0, false, err
	}
	if a.ID != 0 {
		if err := s.db.UpdateAccountQRCredentials(a.ID, a.CNCookieEnc, a.STokenEnc, a.UID, a.STUID, a.MID); err != nil {
			return 0, false, err
		}
		updated, err := s.db.GetAccount(a.ID)
		if err != nil {
			return 0, false, err
		}
		s.clearReauthIfSatisfied(updated)
		return updated.ID, false, nil
	}
	created, err := s.db.CreateAccount(a)
	if err != nil {
		return 0, false, err
	}
	return created.ID, true, nil
}

func (s *Server) bindQRAccount(ls store.LoginSession, cookies map[string]string, userInfo map[string]any) (int64, string) {
	a, err := s.db.GetAccount(ls.BindAccountID)
	if err != nil {
		return 0, "扫码确认成功，但目标账号已被删除，凭据未写入"
	}
	creds := qrCredentials(cookies, userInfo)
	if err := applyCredentials(s.box, &a, &creds); err != nil {
		return 0, "凭据加密失败"
	}
	if err := s.db.UpdateAccountQRCredentials(a.ID, a.CNCookieEnc, a.STokenEnc, a.UID, a.STUID, a.MID); err != nil {
		return 0, "凭据保存失败"
	}
	updated, err := s.db.GetAccount(a.ID)
	if err != nil {
		return 0, "凭据保存失败"
	}
	s.clearReauthIfSatisfied(updated)
	return updated.ID, ""
}
func stringValue(v any) string { s, _ := v.(string); return s }

func (s *Server) qrImage(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	ls, err := s.db.GetLoginSession(id)
	if err != nil || ls.QRURL == "" {
		writeError(w, 404, "二维码不存在")
		return
	}
	png, err := qrlogin.PNG(ls.QRURL, 256)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}
