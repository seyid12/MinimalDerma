package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetrics_MiddlewareAndExposition(t *testing.T) {
	m := NewMetrics(nil, "secret-metrics-token")

	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))

	// Record one 2xx request.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/appointments", nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}

	// Missing Bearer token -> 401.
	rec = httptest.NewRecorder()
	m.Handler(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without metrics token, got %d", rec.Code)
	}

	// Valid Bearer token -> 200 Prometheus text output.
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer secret-metrics-token")
	rec = httptest.NewRecorder()
	m.Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"salon_process_uptime_seconds",
		"salon_goroutines",
		`salon_http_requests_total{method="POST",status_class="2xx"} 1`,
		"salon_http_request_duration_ms_count 1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("expected metrics output to contain %q\nGot:\n%s", want, body)
		}
	}
}

func TestMetrics_ProductionRequiresTokenAndNormalizesMethods(t *testing.T) {
	m := NewMetrics(nil, "").WithRequireToken(true)

	// Empty METRICS_TOKEN in production must fail closed with 403.
	rec := httptest.NewRecorder()
	m.Handler(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when requireToken=true and token empty, got %d", rec.Code)
	}

	// Custom HTTP verbs must collapse into "OTHER" to bound map cardinality.
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, verb := range []string{"CUSTOM1", "CUSTOM2", "PROPFIND"} {
		r := httptest.NewRequest(verb, "/probe", nil)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	m.mu.RLock()
	cnt := len(m.httpCount)
	otherVal := m.httpCount["OTHER|2xx"].Load()
	m.mu.RUnlock()
	if cnt != 1 || otherVal != 3 {
		t.Fatalf("expected single OTHER|2xx bucket with count 3, got mapLen=%d otherVal=%d", cnt, otherVal)
	}
}
