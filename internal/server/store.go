package server

import (
	"sync"
	"time"

	"server-monitor/internal/model"
)

type Store struct {
	mu        sync.RWMutex
	latest    map[string]model.Report
	history   map[string][]model.Report
	retention time.Duration
}

func NewStore(retention time.Duration) *Store {
	return &Store{
		latest:    map[string]model.Report{},
		history:   map[string][]model.Report{},
		retention: retention,
	}
}

func (s *Store) Add(report model.Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := report.ClientName
	s.latest[name] = report
	s.history[name] = append(s.history[name], report)
	cut := time.Now().Add(-s.retention)
	items := s.history[name]
	idx := 0
	for idx < len(items) && items[idx].Timestamp.Before(cut) {
		idx++
	}
	if idx > 0 {
		s.history[name] = items[idx:]
	}
}

func (s *Store) Latest() map[string]model.Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]model.Report, len(s.latest))
	for k, v := range s.latest {
		out[k] = v
	}
	return out
}

func (s *Store) History(client string, metric string) []model.TimePoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	reports := s.history[client]
	out := make([]model.TimePoint, 0, len(reports))
	for _, r := range reports {
		out = append(out, model.TimePoint{Timestamp: r.Timestamp, Value: pickMetric(r, metric)})
	}
	return out
}

func (s *Store) HistoryReports(client string) []model.Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	reports := s.history[client]
	out := make([]model.Report, len(reports))
	copy(out, reports)
	return out
}

func pickMetric(r model.Report, metric string) float64 {
	switch metric {
	case "memory":
		return r.Host.MemoryPercent
	case "disk":
		return r.Host.DiskPercent
	case "load1":
		return r.Host.Load1
	default:
		return r.Host.CPUPercent
	}
}
