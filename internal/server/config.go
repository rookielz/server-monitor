package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

type Config struct {
	Addr             string         `json:"addr"`
	Username         string         `json:"username"`
	Password         string         `json:"password"`
	StaticDir        string         `json:"static_dir"`
	RetentionSeconds int            `json:"retention_seconds"`
	DBPath           string         `json:"db_path"`
	Proxy            ProxyConfig    `json:"proxy"`
	Notify           NotifyChannels `json:"notify"`
}

type ProxyConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Scheme   string `json:"scheme"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	if cfg.Username == "" {
		cfg.Username = "admin"
	}
	if cfg.Password == "" {
		cfg.Password = "admin123"
	}
	if cfg.StaticDir == "" {
		cfg.StaticDir = "web"
	}
	if cfg.RetentionSeconds <= 0 {
		cfg.RetentionSeconds = 300
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "data/server.db"
	}
	if cfg.Notify.SMTPPort <= 0 {
		cfg.Notify.SMTPPort = 587
	}
	if cfg.Proxy.Scheme == "" {
		cfg.Proxy.Scheme = "http"
	}
	return cfg, nil
}
