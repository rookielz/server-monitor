package client

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"server-monitor/internal/model"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/process"
)

func Collect(ctx context.Context, cfg Config) model.Report {
	r := model.Report{ClientName: cfg.ClientName, Timestamp: time.Now()}
	r.Host = collectHostMetrics()
	r.Processes = collectProcessMetrics(cfg.Processes)
	r.Redis = collectRedis(ctx, cfg.Redis)
	r.MySQL = collectMySQL(ctx, cfg.MySQL)
	r.Docker = collectDocker(ctx, cfg.Docker)
	return r
}

func collectHostMetrics() model.HostMetrics {
	h := model.HostMetrics{}
	if p, err := cpu.Percent(time.Second, false); err == nil && len(p) > 0 {
		h.CPUPercent = round2(p[0])
	}
	if v, err := mem.VirtualMemory(); err == nil {
		h.MemoryUsedMB = round2(float64(v.Used) / 1024 / 1024)
		h.MemoryTotalMB = round2(float64(v.Total) / 1024 / 1024)
		h.MemoryPercent = round2(v.UsedPercent)
	}
	if d, err := disk.Usage(systemDiskPath()); err == nil {
		h.DiskUsedGB = round2(float64(d.Used) / 1024 / 1024 / 1024)
		h.DiskTotalGB = round2(float64(d.Total) / 1024 / 1024 / 1024)
		h.DiskPercent = round2(d.UsedPercent)
	}
	h.Load1, h.Load5, h.Load15 = collectLoadMetrics(h.CPUPercent)
	return h
}

func collectProcessMetrics(names []string) []model.ProcessStatus {
	if len(names) == 0 {
		return nil
	}
	result := make([]model.ProcessStatus, 0, len(names))
	plist, err := process.Processes()
	if err != nil {
		for _, n := range names {
			result = append(result, model.ProcessStatus{Name: n, Running: false})
		}
		return result
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[normalizeProcessName(n)] = false
	}
	for _, p := range plist {
		n, err := p.Name()
		if err != nil {
			continue
		}
		ln := normalizeProcessName(n)
		if _, ok := set[ln]; ok {
			set[ln] = true
		}
	}
	for _, n := range names {
		result = append(result, model.ProcessStatus{Name: n, Running: set[normalizeProcessName(n)]})
	}
	return result
}

func collectRedis(ctx context.Context, cfg RedisConfig) model.RedisMetrics {
	m := model.RedisMetrics{Enabled: cfg.Enabled}
	if !cfg.Enabled {
		return m
	}
	c := redis.NewClient(&redis.Options{Addr: cfg.Address, Password: cfg.Password, DB: cfg.DB})
	defer c.Close()
	start := time.Now()
	if err := c.Ping(ctx).Err(); err != nil {
		m.Error = err.Error()
		return m
	}
	m.Healthy = true
	m.LatencyMS = round2(float64(time.Since(start).Milliseconds()))

	info, err := c.Info(ctx, "memory", "stats", "clients").Result()
	if err != nil {
		m.Error = err.Error()
		return m
	}
	kv := parseInfo(info)
	m.UsedMemoryMB = round2(float64(parseInt(kv["used_memory"])) / 1024 / 1024)
	m.ConnectedClients = parseInt(kv["connected_clients"])
	hits := parseInt(kv["keyspace_hits"])
	misses := parseInt(kv["keyspace_misses"])
	if hits+misses > 0 {
		m.HitRate = round2(float64(hits) * 100 / float64(hits+misses))
	}
	return m
}

func collectMySQL(ctx context.Context, cfg MySQLConfig) model.MySQLMetrics {
	m := model.MySQLMetrics{Enabled: cfg.Enabled}
	if !cfg.Enabled {
		return m
	}
	db, err := sql.Open("mysql", cfg.DSN)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	defer db.Close()
	db.SetConnMaxLifetime(time.Minute)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	start := time.Now()
	if err := db.PingContext(ctx); err != nil {
		m.Error = err.Error()
		return m
	}
	m.Healthy = true
	m.LatencyMS = round2(float64(time.Since(start).Milliseconds()))
	m.ThreadsConnected = queryStatusInt(ctx, db, "Threads_connected")
	m.ThreadsRunning = queryStatusInt(ctx, db, "Threads_running")
	m.MaxConnections = queryVarInt(ctx, db, "max_connections")
	m.UptimeSeconds = queryStatusInt(ctx, db, "Uptime")
	return m
}

func collectDocker(ctx context.Context, cfg DockerConfig) model.DockerMetrics {
	m := model.DockerMetrics{Enabled: cfg.Enabled}
	if !cfg.Enabled {
		return m
	}
	opts := []client.Opt{client.FromEnv, client.WithAPIVersionNegotiation()}
	if cfg.Host != "" {
		opts = append(opts, client.WithHost(cfg.Host))
	}
	cli, err := client.NewClientWithOpts(opts...)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	defer cli.Close()

	list, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		m.Error = err.Error()
		return m
	}
	m.Healthy = true
	for _, c := range list {
		name := strings.TrimPrefix(first(c.Names), "/")
		item := model.DockerContainerMetrics{
			Name:  name,
			ID:    shortID(c.ID),
			State: c.State,
		}
		stats, err := cli.ContainerStatsOneShot(ctx, c.ID)
		if err == nil {
			var s container.StatsResponse
			if err := json.NewDecoder(stats.Body).Decode(&s); err == nil {
				cpuDelta := float64(s.CPUStats.CPUUsage.TotalUsage - s.PreCPUStats.CPUUsage.TotalUsage)
				sysDelta := float64(s.CPUStats.SystemUsage - s.PreCPUStats.SystemUsage)
				if cpuDelta > 0 && sysDelta > 0 {
					cpus := float64(len(s.CPUStats.CPUUsage.PercpuUsage))
					if cpus == 0 {
						cpus = 1
					}
					item.CPUPercent = round2((cpuDelta / sysDelta) * cpus * 100)
				}
				item.MemoryMB = round2(float64(s.MemoryStats.Usage) / 1024 / 1024)
				item.MemLimitMB = round2(float64(s.MemoryStats.Limit) / 1024 / 1024)
			}
			stats.Body.Close()
		}
		m.Containers = append(m.Containers, item)
	}
	return m
}

func parseInfo(in string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(in, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			out[parts[0]] = parts[1]
		}
	}
	return out
}

func parseInt(v string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n
}

func queryStatusInt(ctx context.Context, db *sql.DB, key string) int64 {
	var name string
	var value string
	if err := db.QueryRowContext(ctx, "SHOW GLOBAL STATUS LIKE ?", key).Scan(&name, &value); err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(value, 10, 64)
	return n
}

func queryVarInt(ctx context.Context, db *sql.DB, key string) int64 {
	var name string
	var value string
	if err := db.QueryRowContext(ctx, "SHOW VARIABLES LIKE ?", key).Scan(&name, &value); err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(value, 10, 64)
	return n
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func collectLoadMetrics(cpuPercent float64) (float64, float64, float64) {
	if runtime.GOOS != "windows" {
		if l, err := load.Avg(); err == nil {
			return round2(l.Load1), round2(l.Load5), round2(l.Load15)
		}
		return 0, 0, 0
	}
	// Windows 没有与 Linux 完全等价的 load average，使用 CPU 占用近似展示趋势。
	approx := round2(cpuPercent / 100)
	return approx, approx, approx
}

func systemDiskPath() string {
	if runtime.GOOS != "windows" {
		return "/"
	}
	sysDrive := filepath.VolumeName(os.Getenv("SystemDrive") + "\\")
	if sysDrive != "" {
		return sysDrive + "\\"
	}
	parts, err := disk.Partitions(false)
	if err == nil {
		for _, p := range parts {
			mp := p.Mountpoint
			if len(mp) >= 3 && mp[1:3] == ":\\" {
				return mp
			}
		}
	}
	return "C:\\"
}

func normalizeProcessName(name string) string {
	n := strings.TrimSpace(strings.ToLower(name))
	if runtime.GOOS == "windows" {
		n = strings.TrimSuffix(n, ".exe")
	}
	return n
}

func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12]
}
