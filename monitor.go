package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type ghQuota struct {
	mu        sync.Mutex
	remaining int
	limit     int
	reset     time.Time
	seen      bool
}

var quota = &ghQuota{}

func setQuota(remaining, reset, limit string) {
	var r int
	var ts int64
	var lim int
	fmt.Sscanf(remaining, "%d", &r)
	fmt.Sscanf(reset, "%d", &ts)
	fmt.Sscanf(limit, "%d", &lim)
	quota.mu.Lock()
	quota.remaining = r
	quota.limit = lim
	quota.seen = true
	if ts > 0 {
		quota.reset = time.Unix(ts, 0)
	}
	quota.mu.Unlock()
}

func quotaState() (int, time.Time, bool) {
	quota.mu.Lock()
	defer quota.mu.Unlock()
	return quota.remaining, quota.reset, quota.seen
}

func quotaLimit() int {
	quota.mu.Lock()
	defer quota.mu.Unlock()
	return quota.limit
}

type monitor struct {
	mu        sync.Mutex
	started   time.Time
	scans     int
	ok        int
	errs      int
	lastErr   string
	lastErrAt time.Time
	lastOKAt  time.Time
	durations []int64
}

func newMonitor() *monitor {
	return &monitor{started: time.Now(), durations: make([]int64, 0, 32)}
}

func (m *monitor) scanDone(d time.Duration) {
	m.mu.Lock()
	m.scans++
	m.ok++
	m.lastOKAt = time.Now()
	m.durations = append(m.durations, int64(d/time.Millisecond))
	if len(m.durations) > 32 {
		m.durations = m.durations[1:]
	}
	m.mu.Unlock()
}

func (m *monitor) scanFailed(reason string) {
	m.mu.Lock()
	m.scans++
	m.errs++
	m.lastErr = reason
	m.lastErrAt = time.Now()
	m.mu.Unlock()
}

func (m *monitor) percentile(p float64) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.durations) == 0 {
		return 0
	}
	cp := append([]int64(nil), m.durations...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float64(len(cp)-1) * p)
	return cp[idx]
}

func (m *monitor) snapshot() map[string]any {
	m.mu.Lock()
	scans, ok, errs := m.scans, m.ok, m.errs
	lastErr, lastErrAt, lastOKAt := m.lastErr, m.lastErrAt, m.lastOKAt
	m.mu.Unlock()
	rem, reset, seen := quotaState()
	out := map[string]any{
		"ok":        true,
		"uptime":    time.Since(m.started).Round(time.Second).String(),
		"scans":     scans,
		"scans_ok":  ok,
		"scans_err": errs,
		"github":    map[string]any{"known": seen, "remaining": rem, "limit": quotaLimit(), "reset": reset},
		"scan_ms":   map[string]int64{"p50": m.percentile(0.5), "p90": m.percentile(0.9)},
	}
	if !lastErrAt.IsZero() {
		out["last_error"] = map[string]any{"text": lastErr, "at": lastErrAt}
	}
	if !lastOKAt.IsZero() {
		out["last_ok"] = lastOKAt
	}
	return out
}

func (m *monitor) prometheus(w http.ResponseWriter, cacheRepos, jobs, queued int, baseline time.Time) {
	rem, reset, seen := quotaState()
	m.mu.Lock()
	scans, ok, errs := m.scans, m.ok, m.errs
	lastErrAt := m.lastErrAt
	m.mu.Unlock()

	var b strings.Builder
	line := func(name, help, typ string) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
	}
	line("radar_up", "service is running", "gauge")
	b.WriteString("radar_up 1\n")
	line("radar_uptime_seconds", "seconds since start", "gauge")
	fmt.Fprintf(&b, "radar_uptime_seconds %d\n", int(time.Since(m.started).Seconds()))
	line("radar_scans_total", "scans started", "counter")
	fmt.Fprintf(&b, "radar_scans_total %d\n", scans)
	line("radar_scans_ok_total", "scans finished with a result", "counter")
	fmt.Fprintf(&b, "radar_scans_ok_total %d\n", ok)
	line("radar_scans_errors_total", "scans finished with an error", "counter")
	fmt.Fprintf(&b, "radar_scans_errors_total %d\n", errs)
	if !lastErrAt.IsZero() {
		line("radar_last_error_timestamp", "unix time of the last failed scan", "gauge")
		fmt.Fprintf(&b, "radar_last_error_timestamp %d\n", lastErrAt.Unix())
	}
	line("radar_scan_duration_ms", "recent scan duration", "gauge")
	fmt.Fprintf(&b, "radar_scan_duration_ms{quantile=\"0.5\"} %d\n", m.percentile(0.5))
	fmt.Fprintf(&b, "radar_scan_duration_ms{quantile=\"0.9\"} %d\n", m.percentile(0.9))
	line("radar_github_remaining", "GitHub core quota left", "gauge")
	if seen {
		fmt.Fprintf(&b, "radar_github_remaining %d\n", rem)
		fmt.Fprintf(&b, "radar_github_reset_timestamp %d\n", reset.Unix())
	} else {
		b.WriteString("radar_github_remaining -1\n")
	}
	line("radar_jobs_queued", "scans waiting in the queue", "gauge")
	fmt.Fprintf(&b, "radar_jobs_queued %d\n", queued)
	line("radar_jobs_cached", "finished scans kept in memory", "gauge")
	fmt.Fprintf(&b, "radar_jobs_cached %d\n", jobs)
	line("radar_cache_repos", "repositories in the local scan cache", "gauge")
	fmt.Fprintf(&b, "radar_cache_repos %d\n", cacheRepos)
	line("radar_baseline_timestamp", "unix time of the sphere baseline", "gauge")
	fmt.Fprintf(&b, "radar_baseline_timestamp %d\n", baseline.Unix())

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Write([]byte(b.String()))
}
