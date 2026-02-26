package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"server-monitor/internal/model"
)

type HTTPServer struct {
	store     *Store
	auth      *Auth
	notifier  *NotifyService
	staticDir string
}

func NewHTTPServer(store *Store, auth *Auth, notifier *NotifyService, staticDir string) *HTTPServer {
	if staticDir == "" {
		staticDir = "web"
	}
	return &HTTPServer{store: store, auth: auth, notifier: notifier, staticDir: staticDir}
}

func (s *HTTPServer) Register(mux *http.ServeMux) {
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/login", s.handleLogin)
	mux.HandleFunc("/api/report", s.handleReport)
	mux.HandleFunc("/api/clients", s.requireAuth(s.handleClients))
	mux.HandleFunc("/api/history", s.requireAuth(s.handleHistory))
	mux.HandleFunc("/api/history_full", s.requireAuth(s.handleHistoryFull))
	mux.HandleFunc("/api/notify/rules", s.requireAuth(s.handleNotifyRules))
}

func (s *HTTPServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if s.auth.Check(r) {
		s.servePage(w, "dashboard.html")
		return
	}
	q := r.URL.Query()
	user, pass := q.Get("u"), q.Get("p")
	if user != "" || pass != "" {
		if token, ok := s.auth.Login(user, pass); ok {
			s.setAuthCookie(w, r, token)
			http.Redirect(w, r, "/?token="+url.QueryEscape(token), http.StatusFound)
			return
		}
	}
	s.servePage(w, "login.html")
}

func (s *HTTPServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	_ = r.ParseForm()
	user := r.Form.Get("username")
	pass := r.Form.Get("password")
	if token, ok := s.auth.Login(user, pass); ok {
		s.setAuthCookie(w, r, token)
		http.Redirect(w, r, "/?token="+url.QueryEscape(token), http.StatusFound)
		return
	}
	http.Error(w, "invalid username or password", http.StatusUnauthorized)
}

func (s *HTTPServer) handleReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var report model.Report
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(report.ClientName) == "" {
		http.Error(w, "client_name is required", http.StatusBadRequest)
		return
	}
	if report.Timestamp.IsZero() {
		report.Timestamp = time.Now()
	}
	s.store.Add(report)
	if s.notifier != nil {
		s.notifier.Evaluate(report)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *HTTPServer) handleClients(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.store.Latest())
}

func (s *HTTPServer) handleHistory(w http.ResponseWriter, r *http.Request) {
	client := r.URL.Query().Get("client")
	metric := r.URL.Query().Get("metric")
	if client == "" {
		http.Error(w, "client query is required", http.StatusBadRequest)
		return
	}
	if metric == "" {
		metric = "cpu"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.store.History(client, metric))
}

func (s *HTTPServer) handleHistoryFull(w http.ResponseWriter, r *http.Request) {
	client := r.URL.Query().Get("client")
	if client == "" {
		http.Error(w, "client query is required", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.store.HistoryReports(client))
}

func (s *HTTPServer) handleNotifyRules(w http.ResponseWriter, r *http.Request) {
	if s.notifier == nil {
		http.Error(w, "notification service unavailable", http.StatusServiceUnavailable)
		return
	}
	client := strings.TrimSpace(r.URL.Query().Get("client"))
	if client == "" {
		http.Error(w, "client query is required", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		rules, err := s.notifier.GetRules(client)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(notifyRulesPayload{Rules: rules})
	case http.MethodPut:
		var payload notifyRulesPayload
		if err := decodeJSONBody(r, &payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.notifier.SaveRules(client, payload.Rules); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *HTTPServer) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.Check(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *HTTPServer) servePage(w http.ResponseWriter, name string) {
	content, err := s.loadStaticFile(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "page not found: "+name, http.StatusNotFound)
			return
		}
		http.Error(w, "load page failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(content)
}

func (s *HTTPServer) loadStaticFile(name string) ([]byte, error) {
	p := filepath.Join(s.staticDir, filepath.Clean(name))
	return os.ReadFile(p)
}

func (s *HTTPServer) setAuthCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	c := &http.Cookie{
		Name:     "sm_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
	}
	if secure {
		c.SameSite = http.SameSiteNoneMode
	} else {
		c.SameSite = http.SameSiteLaxMode
	}
	http.SetCookie(w, c)
}

func EnvDurationSeconds(key string, defaultSeconds int) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return time.Duration(defaultSeconds) * time.Second
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return time.Duration(defaultSeconds) * time.Second
	}
	return time.Duration(n) * time.Second
}
