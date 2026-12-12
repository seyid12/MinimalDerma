package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"salon-saas/internal/admin"
	"salon-saas/internal/auth"
	"salon-saas/internal/middleware"
	"salon-saas/internal/observability"
)

func TestBuildRouter_SpecialistForbiddenOnCustomerReportAndAuditLogged(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	tm := auth.NewTokenManager("super-secret-jwt-key-with-at-least-32-chars", time.Hour)

	ipRL := middleware.NewRateLimiter(100, 100)
	defer ipRL.Close()
	authRL := middleware.NewRateLimiter(100, 100)
	defer authRL.Close()
	tenantRL := middleware.NewRateLimiter(100, 100)
	defer tenantRL.Close()

	allowSession := func(_ context.Context, _ auth.Claims) bool { return true }
	authH := auth.NewHandler(nil, tm, logger).WithRegistrationPolicy(false, "")
	adminH := admin.NewHandler(nil, "super-admin-secret-key-for-tests-2026", "super-secret-jwt-key-with-at-least-32-chars", true, logger)
	router := buildRouter(
		nil, tm,
		authH,
		allowSession,
		adminH,
		nil, nil, nil, nil, nil, nil,
		ipRL, authRL, tenantRL, nil,
		observability.NewMetrics(nil, "secret-metrics-token"),
		false,
		logger,
	)

	tenantID := uuid.New()
	userID := uuid.New()
	specialistToken, _, err := tm.Generate(auth.Claims{
		UserID:       userID,
		TenantID:     tenantID,
		Role:         auth.RoleSpecialist,
		Email:        "uzman@salon.test",
		TokenVersion: 1,
	})
	if err != nil {
		t.Fatalf("generate specialist token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/customers/"+uuid.NewString()+"/report", nil)
	req.RemoteAddr = "198.51.100.42:5000"
	req.Header.Set("Authorization", "Bearer "+specialistToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for specialist on /customers/{id}/report, got %d (body=%s)", rec.Code, rec.Body.String())
	}

	// Verify StructuredLogger recorded tenant_id, user_id, and role via AuditSlot.
	var logEntry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &logEntry); err != nil {
		t.Fatalf("parse structured log: %v (raw=%s)", err, logBuf.String())
	}
	if logEntry["tenant_id"] != tenantID.String() || logEntry["user_id"] != userID.String() || logEntry["role"] != string(auth.RoleSpecialist) {
		t.Fatalf("expected audit log to include tenant_id/user_id/role, got %v", logEntry)
	}

	// Verify SecurityHeaders middleware sets defensive headers + no-store on /api/.
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on /api/ route, got %q", rec.Header().Get("Cache-Control"))
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("expected strict script-src 'self' CSP without unsafe-inline, got %q", csp)
	}

	// Verify /docs and /openapi.yaml return 404 when enableDocs=false (production default).
	for _, p := range []string{"/docs", "/openapi.yaml"} {
		dReq := httptest.NewRequest(http.MethodGet, p, nil)
		dRec := httptest.NewRecorder()
		router.ServeHTTP(dRec, dReq)
		if dRec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on %s when enableDocs=false, got %d", p, dRec.Code)
		}
	}

	// Verify /api/v1/auth/config reports allow_public_registration=false.
	cfgRec := httptest.NewRecorder()
	router.ServeHTTP(cfgRec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil))
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"allow_public_registration":false`) {
		t.Fatalf("expected allow_public_registration=false, got %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// Verify /admin UI serves 200 with strict CSP and /api/v1/admin/tenants requires admin auth (401).
	admPageRec := httptest.NewRecorder()
	router.ServeHTTP(admPageRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if admPageRec.Code != http.StatusOK || !strings.Contains(admPageRec.Body.String(), "Platform Süper Admin") {
		t.Fatalf("expected /admin page 200, got %d", admPageRec.Code)
	}
	admAPIRec := httptest.NewRecorder()
	router.ServeHTTP(admAPIRec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/tenants", nil))
	if admAPIRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/v1/admin/tenants, got %d", admAPIRec.Code)
	}
}

func TestPerTenantRateLimiterActivatesAfterAuthentication(t *testing.T) {
	tm := auth.NewTokenManager("super-secret-jwt-key-with-at-least-32-chars", time.Hour)
	tenantRL := middleware.NewRateLimiter(1, 2)
	defer tenantRL.Close()

	tenantA := uuid.New()
	tenantB := uuid.New()
	tokenA, _, _ := tm.Generate(auth.Claims{UserID: uuid.New(), TenantID: tenantA, Role: auth.RoleSalonOwner, Email: "a@salon.test", TokenVersion: 1})
	tokenB, _, _ := tm.Generate(auth.Claims{UserID: uuid.New(), TenantID: tenantB, Role: auth.RoleSalonOwner, Email: "b@salon.test", TokenVersion: 1})

	h := auth.Authenticate(tm)(
		tenantRL.TenantMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})),
	)

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
		req.RemoteAddr = "198.51.100.1:1000"
		req.Header.Set("Authorization", "Bearer "+tokenA)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("tenant A req %d expected 200, got %d", i+1, rec.Code)
		}
	}

	reqA3 := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
	reqA3.RemoteAddr = "198.51.100.2:1000"
	reqA3.Header.Set("Authorization", "Bearer "+tokenA)
	recA3 := httptest.NewRecorder()
	h.ServeHTTP(recA3, reqA3)
	if recA3.Code != http.StatusTooManyRequests {
		t.Fatalf("tenant A 3rd req expected 429, got %d", recA3.Code)
	}

	reqB := httptest.NewRequest(http.MethodGet, "/api/v1/customers", nil)
	reqB.RemoteAddr = "198.51.100.1:1000"
	reqB.Header.Set("Authorization", "Bearer "+tokenB)
	recB := httptest.NewRecorder()
	h.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("tenant B on shared IP expected 200, got %d", recB.Code)
	}
}
