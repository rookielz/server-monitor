package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

type RedisConfig struct {
	Enabled  bool   `json:"enabled"`
	Address  string `json:"address"`
	Password string `json:"password"`
	DB       int    `json:"db"`
}

type MySQLConfig struct {
	Enabled bool   `json:"enabled"`
	DSN     string `json:"dsn"`
}

type DockerConfig struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
}

type Config struct {
	ClientName      string       `json:"client_name"`
	ServerURL       string       `json:"server_url"`
	IntervalSeconds int          `json:"interval_seconds"`
	Processes       []string     `json:"processes"`
	Redis           RedisConfig  `json:"redis"`
	MySQL           MySQLConfig  `json:"mysql"`
	Docker          DockerConfig `json:"docker"`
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
	if cfg.ClientName == "" {
		return Config{}, fmt.Errorf("client_name is required")
	}
	if cfg.ServerURL == "" {
		return Config{}, fmt.Errorf("server_url is required")
	}
	if cfg.IntervalSeconds <= 0 {
		cfg.IntervalSeconds = 5
	}
	return cfg, nil
}
