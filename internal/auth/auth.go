package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Session struct {
	Token, Username, Role, CSRF string
	UserID                      int64
	ExpiresAt                   time.Time
}

type Manager struct {
	mu       sync.RWMutex
	sessions map[string]Session
}

func NewManager() *Manager { return &Manager{sessions: map[string]Session{}} }

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (m *Manager) Create(username, role string, userID int64) Session {
	s := Session{Token: randomToken(), Username: username, Role: role, CSRF: randomToken(), UserID: userID, ExpiresAt: time.Now().Add(14 * 24 * time.Hour)}
	m.mu.Lock()
	m.sessions[s.Token] = s
	m.mu.Unlock()
	return s
}

func (m *Manager) Get(token string) (Session, bool) {
	m.mu.RLock()
	s, ok := m.sessions[token]
	m.mu.RUnlock()
	if !ok {
		return s, false
	}
	if time.Now().After(s.ExpiresAt) {
		m.Delete(token)
		return s, false
	}
	return s, true
}

func (m *Manager) Delete(token string) { m.mu.Lock(); delete(m.sessions, token); m.mu.Unlock() }

func CookieName() string { return "session" }

func SetCookie(w http.ResponseWriter, s Session, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: CookieName(), Value: s.Token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: s.ExpiresAt})
}
func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName(), Value: "", Path: "/", HttpOnly: true, MaxAge: -1, SameSite: http.SameSiteLaxMode})
}

func FromRequest(m *Manager, r *http.Request) (Session, bool) {
	c, err := r.Cookie(CookieName())
	if err != nil {
		return Session{}, false
	}
	return m.Get(c.Value)
}

func CheckCSRF(s Session, r *http.Request) bool {
	h := r.Header.Get("X-CSRF-Token")
	if h == "" || s.CSRF == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(h), []byte(s.CSRF)) == 1
}

func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}
