package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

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
	deviceID := qrlogin.NewDeviceID()
	ticket, qrURL, msg, err := s.qr.CreateQR(in.Flow, deviceID)
	if err != nil {
		writeError(w, 502, "二维码创建失败："+msg)
		return
	}
	ls, err := s.db.CreateLoginSession(store.LoginSession{Flow: in.Flow, Ticket: ticket, Status: "created", QRURL: qrURL, DeviceID: deviceID, DisplayName: strings.TrimSpace(in.DisplayName), CreatedBy: sess.Username, ExpiresAt: time.Now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05.999999+00:00")})
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.audit(sess, r, "qr.create", "login_session", fmtInt(ls.ID), map[string]any{"flow": in.Flow})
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

func qrStatusOut(sess store.LoginSession, message string, keys []string, uid string) map[string]any {
	return map[string]any{"session_id": sess.ID, "status": sess.Status, "message": message, "credential_keys": keys, "uid": uid}
}

func (s *Server) qrStatus(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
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
		writeJSON(w, 200, qrStatusOut(ls, ls.ErrorMessageSafe, keys, uid))
		return
	}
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
		if ls.DisplayName != "" {
			accountID := s.upsertQRAccount(ls, cookies, result.UserInfo)
			if accountID != 0 {
				ls.ResultAccountID = accountID
			}
		}
	}
	_ = s.db.UpdateLoginSession(ls)
	writeJSON(w, 200, qrStatusOut(ls, ls.ErrorMessageSafe, keys, uid))
}

func (s *Server) upsertQRAccount(ls store.LoginSession, cookies map[string]string, userInfo map[string]any) int64 {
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
	a, err := s.db.GetAccountByDisplayName(ls.DisplayName)
	if err != nil {
		a = store.Account{DisplayName: ls.DisplayName, CreatedBy: ls.CreatedBy, Enabled: true, DeviceJSON: jsonMarshal(DefaultDevice()), TaskConfigJSON: jsonMarshal(DefaultTaskConfig()), NotifyOnFailure: true, NotifyOnCaptcha: true, NotifyOnCredentialExpired: true}
	}
	creds := credentialsIn{CNCookie: &cookie, SToken: &stoken, UID: &uid, STUID: &uid, MID: &mid}
	if err := applyCredentials(s.box, &a, &creds); err != nil {
		return 0
	}
	if a.ID != 0 {
		updated, err := s.db.UpdateAccount(a)
		if err == nil {
			return updated.ID
		}
		return 0
	}
	created, err := s.db.CreateAccount(a)
	if err == nil {
		return created.ID
	}
	return 0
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
