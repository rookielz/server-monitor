package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"server-monitor/internal/model"

	_ "modernc.org/sqlite"
)

const (
	MetricCPU    = "cpu"
	MetricMemory = "memory"
	MetricDisk   = "disk"
	MetricLoad1  = "load1"
)

var AllowedMetrics = map[string]struct{}{
	MetricCPU:    {},
	MetricMemory: {},
	MetricDisk:   {},
	MetricLoad1:  {},
}

const (
	minTelegramNotifyInterval = 2 * time.Minute
	minEmailNotifyInterval    = 10 * time.Minute
)

type NotifyRule struct {
	ID               int64   `json:"id"`
	ClientName       string  `json:"client_name"`
	Metric           string  `json:"metric"`
	Enabled          bool    `json:"enabled"`
	Threshold        float64 `json:"threshold"`
	IntervalSeconds  int     `json:"interval_seconds"`
	ConsecutiveTimes int     `json:"consecutive_times"`
	ChannelEmail     bool    `json:"channel_email"`
	ChannelTelegram  bool    `json:"channel_telegram"`
}

type NotifyChannels struct {
	EmailEnabled bool   `json:"email_enabled"`
	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPUser     string `json:"smtp_user"`
	SMTPPass     string `json:"smtp_pass"`
	EmailFrom    string `json:"email_from"`
	EmailTo      string `json:"email_to"`

	TelegramEnabled  bool   `json:"telegram_enabled"`
	TelegramBotToken string `json:"telegram_bot_token"`
	TelegramChatID   string `json:"telegram_chat_id"`
}

type NotifyService struct {
	db           *sql.DB
	channels     NotifyChannels
	tgHTTPClient *http.Client

	mu       sync.Mutex
	hitCount map[string]int
	lastSent map[string]time.Time
}

func NewNotifyService(dbPath string, channels NotifyChannels, proxy ProxyConfig) (*NotifyService, error) {
	if dbPath == "" {
		dbPath = "data/server.db"
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s := &NotifyService{
		db:       db,
		hitCount: map[string]int{},
		lastSent: map[string]time.Time{},
		channels: channels,
	}
	if s.channels.SMTPPort <= 0 {
		s.channels.SMTPPort = 587
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.tgHTTPClient = buildTelegramHTTPClient(proxy)
	return s, nil
}

func (s *NotifyService) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *NotifyService) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS notification_rules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			client_name TEXT NOT NULL,
			metric TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 0,
			threshold REAL NOT NULL DEFAULT 80,
			interval_seconds INTEGER NOT NULL DEFAULT 300,
			consecutive_times INTEGER NOT NULL DEFAULT 3,
			channel_email INTEGER NOT NULL DEFAULT 0,
			channel_telegram INTEGER NOT NULL DEFAULT 0,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(client_name, metric)
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate failed: %w", err)
		}
	}
	return nil
}

func (s *NotifyService) GetRules(client string) ([]NotifyRule, error) {
	rows, err := s.db.Query(`
SELECT id, client_name, metric, enabled, threshold, interval_seconds, consecutive_times, channel_email, channel_telegram
FROM notification_rules WHERE client_name = ? ORDER BY metric`, client)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []NotifyRule
	for rows.Next() {
		var r NotifyRule
		var enabled, email, tg int
		if err := rows.Scan(&r.ID, &r.ClientName, &r.Metric, &enabled, &r.Threshold, &r.IntervalSeconds, &r.ConsecutiveTimes, &email, &tg); err != nil {
			return nil, err
		}
		r.Enabled = enabled == 1
		r.ChannelEmail = email == 1
		r.ChannelTelegram = tg == 1
		list = append(list, r)
	}
	return list, nil
}

func (s *NotifyService) SaveRules(client string, rules []NotifyRule) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	for _, r := range rules {
		metric := strings.ToLower(strings.TrimSpace(r.Metric))
		if _, ok := AllowedMetrics[metric]; !ok {
			continue
		}
		if r.IntervalSeconds <= 0 {
			r.IntervalSeconds = 300
		}
		if r.ConsecutiveTimes <= 0 {
			r.ConsecutiveTimes = 1
		}
		_, err = tx.Exec(`
INSERT INTO notification_rules(client_name, metric, enabled, threshold, interval_seconds, consecutive_times, channel_email, channel_telegram, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(client_name, metric) DO UPDATE SET
enabled=excluded.enabled,
threshold=excluded.threshold,
interval_seconds=excluded.interval_seconds,
consecutive_times=excluded.consecutive_times,
channel_email=excluded.channel_email,
channel_telegram=excluded.channel_telegram,
updated_at=CURRENT_TIMESTAMP`,
			client,
			metric,
			boolToInt(r.Enabled),
			r.Threshold,
			r.IntervalSeconds,
			r.ConsecutiveTimes,
			boolToInt(r.ChannelEmail),
			boolToInt(r.ChannelTelegram),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *NotifyService) Evaluate(report model.Report) {
	rules, err := s.GetRules(report.ClientName)
	if err != nil || len(rules) == 0 {
		return
	}

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		val := metricValue(report, rule.Metric)
		key := report.ClientName + "|" + rule.Metric
		triggered := val >= rule.Threshold

		s.mu.Lock()
		if triggered {
			s.hitCount[key]++
		} else {
			s.hitCount[key] = 0
		}
		count := s.hitCount[key]
		s.mu.Unlock()

		if count < rule.ConsecutiveTimes {
			continue
		}

		message := fmt.Sprintf(
			"[Server Monitor] \nnode=%s \nmetric=%s \nvalue=%.2f \nthreshold=%.2f \nconsecutive=%d",
			report.ClientName,
			rule.Metric,
			val,
			rule.Threshold,
			count,
		)
		baseInterval := time.Duration(rule.IntervalSeconds) * time.Second
		if baseInterval < 0 {
			baseInterval = 0
		}
		if rule.ChannelEmail && s.channels.EmailEnabled {
			cooldown := maxDuration(baseInterval, minEmailNotifyInterval)
			if s.allowChannelSend("email|"+key, cooldown) {
				_ = sendEmail(s.channels, "Server Monitor Alert", message)
			}
		}
		if rule.ChannelTelegram && s.channels.TelegramEnabled {
			cooldown := maxDuration(baseInterval, minTelegramNotifyInterval)
			if s.allowChannelSend("tg|"+key, cooldown) {
				_ = s.sendTelegram(message)
			}
		}
	}
}

func metricValue(report model.Report, metric string) float64 {
	switch strings.ToLower(metric) {
	case MetricMemory:
		return report.Host.MemoryPercent
	case MetricDisk:
		return report.Host.DiskPercent
	case MetricLoad1:
		return report.Host.Load1
	default:
		return report.Host.CPUPercent
	}
}

func sendEmail(ch NotifyChannels, subject, body string) error {
	if ch.SMTPHost == "" || ch.EmailTo == "" || ch.EmailFrom == "" {
		return fmt.Errorf("email channel not fully configured")
	}
	addr := ch.SMTPHost + ":" + strconv.Itoa(ch.SMTPPort)
	msg := "From: " + ch.EmailFrom + "\r\n" +
		"To: " + ch.EmailTo + "\r\n" +
		"Subject: " + subject + "\r\n\r\n" +
		body
	var auth smtp.Auth
	if ch.SMTPUser != "" {
		auth = smtp.PlainAuth("", ch.SMTPUser, ch.SMTPPass, ch.SMTPHost)
	}
	toList := splitCSV(ch.EmailTo)
	return smtp.SendMail(addr, auth, ch.EmailFrom, toList, []byte(msg))
}

func (s *NotifyService) sendTelegram(text string) error {
	ch := s.channels
	if ch.TelegramBotToken == "" || ch.TelegramChatID == "" {
		return fmt.Errorf("telegram channel not fully configured")
	}
	form := url.Values{}
	form.Set("chat_id", ch.TelegramChatID)
	form.Set("text", text)
	form.Set("parse_mode", "HTML")
	api := "https://api.telegram.org/bot" + ch.TelegramBotToken + "/sendMessage"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, api, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := s.tgHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram status: %s", resp.Status)
	}
	return nil
}

func buildTelegramHTTPClient(proxy ProxyConfig) *http.Client {
	transport := &http.Transport{}
	if strings.TrimSpace(proxy.Host) != "" && proxy.Port > 0 {
		u := &url.URL{
			Scheme: proxy.Scheme,
			Host:   proxy.Host + ":" + strconv.Itoa(proxy.Port),
		}
		if u.Scheme == "" {
			u.Scheme = "http"
		}
		if proxy.Username != "" {
			u.User = url.UserPassword(proxy.Username, proxy.Password)
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
	}
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *NotifyService) allowChannelSend(sendKey string, cooldown time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.lastSent[sendKey]
	if time.Since(last) < cooldown {
		return false
	}
	s.lastSent[sendKey] = time.Now()
	return true
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

type notifyRulesPayload struct {
	Rules []NotifyRule `json:"rules"`
}

func decodeJSONBody(r *http.Request, target any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	return dec.Decode(target)
}
