package observability

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	chiMiddleware "github.com/go-chi/chi/v5/middleware"

	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

// Metrics collects lightweight, lock-free HTTP counters and renders Prometheus
// text exposition format (0.0.4) at GET /metrics with zero external dependencies.
type Metrics struct {
	startedAt    time.Time
	token        string
	requireToken bool
	db           *database.DB

	mu              sync.RWMutex
	httpCount       map[string]*atomic.Int64
	httpDurationSum atomic.Int64
	httpDurationCnt atomic.Int64
}

// NewMetrics initializes an application metrics collector.
func NewMetrics(db *database.DB, metricsToken string) *Metrics {
	return &Metrics{
		startedAt: time.Now().UTC(),
		token:     strings.TrimSpace(metricsToken),
		db:        db,
		httpCount: make(map[string]*atomic.Int64),
	}
}

// WithRequireToken enforces fail-closed behavior (HTTP 403) when METRICS_TOKEN is
// empty, preventing unauthenticated metrics exposure in production environments.
func (m *Metrics) WithRequireToken(required bool) *Metrics {
	m.requireToken = required
	return m
}

func normalizeHTTPMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

// Middleware records HTTP request counts (by method & status class) and latency.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		ww := chiMiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)

		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		statusClass := fmt.Sprintf("%dxx", status/100)
		key := normalizeHTTPMethod(r.Method) + "|" + statusClass

		m.getCounter(key).Add(1)
		m.httpDurationSum.Add(time.Since(start).Milliseconds())
		m.httpDurationCnt.Add(1)
	})
}

func (m *Metrics) getCounter(key string) *atomic.Int64 {
	m.mu.RLock()
	c, ok := m.httpCount[key]
	m.mu.RUnlock()
	if ok {
		return c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok = m.httpCount[key]; ok {
		return c
	}
	c = &atomic.Int64{}
	m.httpCount[key] = c
	return c
}

// Handler serves GET /metrics in Prometheus text exposition format.
// If requireToken is true and METRICS_TOKEN is empty, fails closed with 403.
// If METRICS_TOKEN is configured, requires `Authorization: Bearer <token>`.
func (m *Metrics) Handler(w http.ResponseWriter, r *http.Request) {
	if m.requireToken && m.token == "" {
		httpx.WriteError(w, http.StatusForbidden, "metrics_disabled", "metrics endpoint requires METRICS_TOKEN in production")
		return
	}
	if m.token != "" {
		raw := strings.TrimSpace(r.Header.Get("Authorization"))
		provided := strings.TrimPrefix(raw, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(provided), []byte(m.token)) != 1 {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid metrics bearer token")
			return
		}
	}

	var b strings.Builder

	// Process & runtime metrics
	uptime := time.Since(m.startedAt).Seconds()
	fmt.Fprintf(&b, "# HELP salon_process_uptime_seconds Process uptime in seconds.\n")
	fmt.Fprintf(&b, "# TYPE salon_process_uptime_seconds gauge\n")
	fmt.Fprintf(&b, "salon_process_uptime_seconds %.2f\n", uptime)

	fmt.Fprintf(&b, "# HELP salon_goroutines Current number of goroutines.\n")
	fmt.Fprintf(&b, "# TYPE salon_goroutines gauge\n")
	fmt.Fprintf(&b, "salon_goroutines %d\n", runtime.NumGoroutine())

	// HTTP metrics
	fmt.Fprintf(&b, "# HELP salon_http_requests_total Total HTTP requests by method and status class.\n")
	fmt.Fprintf(&b, "# TYPE salon_http_requests_total counter\n")
	m.mu.RLock()
	for key, ctr := range m.httpCount {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) == 2 {
			fmt.Fprintf(&b, "salon_http_requests_total{method=%q,status_class=%q} %d\n", parts[0], parts[1], ctr.Load())
		}
	}
	m.mu.RUnlock()

	fmt.Fprintf(&b, "# HELP salon_http_request_duration_ms_sum Sum of HTTP request durations in milliseconds.\n")
	fmt.Fprintf(&b, "# TYPE salon_http_request_duration_ms_sum counter\n")
	fmt.Fprintf(&b, "salon_http_request_duration_ms_sum %d\n", m.httpDurationSum.Load())
	fmt.Fprintf(&b, "# HELP salon_http_request_duration_ms_count Total measured HTTP requests.\n")
	fmt.Fprintf(&b, "# TYPE salon_http_request_duration_ms_count counter\n")
	fmt.Fprintf(&b, "salon_http_request_duration_ms_count %d\n", m.httpDurationCnt.Load())

	// DB Pool & Job Queue metrics (if DB is connected)
	if m.db != nil && m.db.Pool != nil {
		st := m.db.Pool.Stat()
		fmt.Fprintf(&b, "# HELP salon_db_pool_conns PostgreSQL pgxpool connection statistics.\n")
		fmt.Fprintf(&b, "# TYPE salon_db_pool_conns gauge\n")
		fmt.Fprintf(&b, "salon_db_pool_conns{state=\"total\"} %d\n", st.TotalConns())
		fmt.Fprintf(&b, "salon_db_pool_conns{state=\"acquired\"} %d\n", st.AcquiredConns())
		fmt.Fprintf(&b, "salon_db_pool_conns{state=\"idle\"} %d\n", st.IdleConns())

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		jobCounts := map[string]int64{
			"pending":    0,
			"processing": 0,
			"completed":  0,
			"failed":     0,
			"dead":       0,
		}
		if rows, err := m.db.Pool.Query(ctx, `SELECT status, cnt FROM sys_job_queue_status_counts()`); err == nil {
			for rows.Next() {
				var status string
				var cnt int64
				if err := rows.Scan(&status, &cnt); err == nil {
					jobCounts[status] = cnt
				}
			}
			rows.Close()
		}

		fmt.Fprintf(&b, "# HELP salon_job_queue_jobs Number of jobs in PostgreSQL job_queue by status.\n")
		fmt.Fprintf(&b, "# TYPE salon_job_queue_jobs gauge\n")
		for _, stName := range []string{"pending", "processing", "completed", "failed", "dead"} {
			fmt.Fprintf(&b, "salon_job_queue_jobs{status=%q} %d\n", stName, jobCounts[stName])
		}
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
