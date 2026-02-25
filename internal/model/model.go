package model

import "time"

type HostMetrics struct {
	CPUPercent    float64 `json:"cpu_percent"`
	MemoryUsedMB  float64 `json:"memory_used_mb"`
	MemoryTotalMB float64 `json:"memory_total_mb"`
	MemoryPercent float64 `json:"memory_percent"`
	DiskUsedGB    float64 `json:"disk_used_gb"`
	DiskTotalGB   float64 `json:"disk_total_gb"`
	DiskPercent   float64 `json:"disk_percent"`
	Load1         float64 `json:"load_1"`
	Load5         float64 `json:"load_5"`
	Load15        float64 `json:"load_15"`
}

type ProcessStatus struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

type RedisMetrics struct {
	Enabled          bool    `json:"enabled"`
	Healthy          bool    `json:"healthy"`
	LatencyMS        float64 `json:"latency_ms"`
	UsedMemoryMB     float64 `json:"used_memory_mb"`
	ConnectedClients int64   `json:"connected_clients"`
	HitRate          float64 `json:"hit_rate"`
	Error            string  `json:"error,omitempty"`
}

type MySQLMetrics struct {
	Enabled          bool    `json:"enabled"`
	Healthy          bool    `json:"healthy"`
	LatencyMS        float64 `json:"latency_ms"`
	ThreadsConnected int64   `json:"threads_connected"`
	ThreadsRunning   int64   `json:"threads_running"`
	MaxConnections   int64   `json:"max_connections"`
	UptimeSeconds    int64   `json:"uptime_seconds"`
	Error            string  `json:"error,omitempty"`
}

type DockerContainerMetrics struct {
	Name       string  `json:"name"`
	ID         string  `json:"id"`
	State      string  `json:"state"`
	CPUPercent float64 `json:"cpu_percent"`
	MemoryMB   float64 `json:"memory_mb"`
	MemLimitMB float64 `json:"mem_limit_mb"`
}

type DockerMetrics struct {
	Enabled    bool                     `json:"enabled"`
	Healthy    bool                     `json:"healthy"`
	Containers []DockerContainerMetrics `json:"containers"`
	Error      string                   `json:"error,omitempty"`
}

type Report struct {
	ClientName string          `json:"client_name"`
	Host       HostMetrics     `json:"host"`
	Processes  []ProcessStatus `json:"processes"`
	Redis      RedisMetrics    `json:"redis"`
	MySQL      MySQLMetrics    `json:"mysql"`
	Docker     DockerMetrics   `json:"docker"`
	Timestamp  time.Time       `json:"timestamp"`
}

type TimePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}
