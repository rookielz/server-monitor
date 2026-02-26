package server

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
)

type Auth struct {
	username string
	password string
	sessions map[string]string
	mu       sync.RWMutex
}

func NewAuth(username, password string) *Auth {
	return &Auth{username: username, password: password, sessions: map[string]string{}}
}

func (a *Auth) Login(username, password string) (string, bool) {
	if username != a.username || password != a.password {
		return "", false
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	a.mu.Lock()
	a.sessions[tok] = username
	a.mu.Unlock()
	return tok, true
}

func (a *Auth) Check(r *http.Request) bool {
	token := extractToken(r)
	if token == "" {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	_, ok := a.sessions[token]
	return ok
}

func extractToken(r *http.Request) string {
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		if strings.HasPrefix(strings.ToLower(h), "bearer ") {
			return strings.TrimSpace(h[7:])
		}
	}
	if h := strings.TrimSpace(r.Header.Get("X-Auth-Token")); h != "" {
		return h
	}
	c, err := r.Cookie("sm_session")
	if err == nil && strings.TrimSpace(c.Value) != "" {
		return c.Value
	}
	return ""
}
