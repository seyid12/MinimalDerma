package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"salon-saas/internal/auth"
)

func TestRecoverer_ReturnsJSON500(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	h := Recoverer(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("simulated panic")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "internal_error") {
		t.Fatalf("expected JSON error body, got %s", rec.Body.String())
	}
	if !strings.Contains(logBuf.String(), "http_panic_recovered") {
		t.Fatalf("expected structured panic log, got %s", logBuf.String())
	}
}

func TestRateLimiter_EnforcesBurst(t *testing.T) {
	rl := NewRateLimiter(1, 2)
	defer rl.Close()

	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
		req.RemoteAddr = "198.51.100.10:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd immediate request expected 429, got %d", rec.Code)
	}
}

func TestRateLimiter_IgnoresSpoofedForwardedHeadersFromUntrustedPeer(t *testing.T) {
	rl := NewRateLimiter(1, 2)
	defer rl.Close()

	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Attacker rotates X-Forwarded-For and X-Real-IP from an untrusted peer.
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "203.0.113.55:44444"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i+1))
		req.Header.Set("X-Real-IP", fmt.Sprintf("10.0.1.%d", i+1))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 despite spoofed XFF headers, got %d", rec.Code)
		}
	}
}

func TestClientIP_TrustedProxyReadsRightmostUntrustedAndXRealIP(t *testing.T) {
	proxies, err := ParseTrustedProxies([]string{"172.16.0.0/12", "127.0.0.1"})
	if err != nil {
		t.Fatalf("parse proxies: %v", err)
	}

	// Trusted proxy sets X-Real-IP (Caddy behavior) -> always preferred over spoofed XFF.
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	req1.RemoteAddr = "172.18.0.5:51234"
	req1.Header.Set("X-Forwarded-For", "1.1.1.1, 198.51.100.77")
	req1.Header.Set("X-Real-IP", "198.51.100.77")
	if got := ClientIP(req1, proxies); got != "198.51.100.77" {
		t.Fatalf("expected X-Real-IP 198.51.100.77, got %s", got)
	}

	// Trusted proxy with only X-Forwarded-For -> picks rightmost non-proxy IP (ignores spoofed leftmost 1.2.3.4).
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.RemoteAddr = "172.18.0.5:51234"
	req2.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.88, 172.18.0.2")
	if got := ClientIP(req2, proxies); got != "198.51.100.88" {
		t.Fatalf("expected rightmost untrusted IP 198.51.100.88, got %s", got)
	}

	// Untrusted peer -> ignores both X-Real-IP and X-Forwarded-For.
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.RemoteAddr = "198.51.100.99:51234"
	req3.Header.Set("X-Real-IP", "9.9.9.9")
	req3.Header.Set("X-Forwarded-For", "8.8.8.8")
	if got := ClientIP(req3, proxies); got != "198.51.100.99" {
		t.Fatalf("expected peer IP 198.51.100.99, got %s", got)
	}
}

func TestRateLimiter_MaxVisitorsCapsMemory(t *testing.T) {
	rl := NewRateLimiter(10, 10).WithMaxVisitors(3)
	defer rl.Close()

	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 20; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", i+1)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}

	rl.mu.Lock()
	count := len(rl.visitors)
	rl.mu.Unlock()
	if count > 3 {
		t.Fatalf("expected visitors map capped at 3, got %d", count)
	}
}

func TestStructuredLogger_LogsAuthenticatedIdentityViaAuditSlot(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	tm := auth.NewTokenManager("super-secret-jwt-key-with-at-least-32-chars", time.Hour)
	tenantID := uuid.New()
	userID := uuid.New()
	token, _, err := tm.Generate(auth.Claims{
		UserID:       userID,
		TenantID:     tenantID,
		Role:         auth.RoleReception,
		Email:        "desk@salon.test",
		TokenVersion: 1,
	})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	handler := StructuredLogger(logger)(
		auth.Authenticate(tm)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
	req.RemoteAddr = "198.51.100.20:5555"
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &entry); err != nil {
		t.Fatalf("unmarshal log json: %v (raw=%s)", err, logBuf.String())
	}
	if entry["tenant_id"] != tenantID.String() {
		t.Fatalf("expected tenant_id=%s in log, got %v", tenantID, entry["tenant_id"])
	}
	if entry["user_id"] != userID.String() {
		t.Fatalf("expected user_id=%s in log, got %v", userID, entry["user_id"])
	}
	if entry["role"] != string(auth.RoleReception) {
		t.Fatalf("expected role=%s in log, got %v", auth.RoleReception, entry["role"])
	}
}
