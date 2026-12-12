package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"salon-saas/internal/auth"
)

func TestAdminAuth_DisabledWhenKeyEmpty(t *testing.T) {
	h := NewHandler(nil, "", "jwt-secret-with-at-least-32-characters-here", true, nil)

	rec := httptest.NewRecorder()
	h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/login", strings.NewReader(`{"admin_key":"anything"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when SUPER_ADMIN_KEY empty, got %d", rec.Code)
	}
}

func TestAdminAuth_CookieLoginCSRFAndTenantTokenRejection(t *testing.T) {
	jwtSecret := "jwt-secret-with-at-least-32-characters-here"
	adminKey := "super-secret-platform-admin-key-2026"
	h := NewHandler(nil, adminKey, jwtSecret, true, nil)

	// Wrong key -> 401
	rec := httptest.NewRecorder()
	h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/login", strings.NewReader(`{"admin_key":"wrong"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong admin_key, got %d", rec.Code)
	}

	// Correct key -> 200 + HttpOnly SameSite=Strict cookie scoped to /api/v1/admin
	rec = httptest.NewRecorder()
	h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/login", strings.NewReader(`{"admin_key":"`+adminKey+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid admin login, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != adminCookieName || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Path != adminCookiePath || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected admin cookie: %+v", cookies)
	}
	adminCookie := cookies[0]

	protected := h.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Cookie GET -> 200
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tenants", nil)
	reqGet.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, reqGet)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin cookie GET, got %d", rec.Code)
	}

	// Cookie POST without X-Requested-With -> 403 CSRF
	reqPostNoCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tenants", nil)
	reqPostNoCSRF.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, reqPostNoCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", rec.Code)
	}

	// Cookie POST with X-Requested-With: fetch -> 200
	reqPostCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tenants", nil)
	reqPostCSRF.AddCookie(adminCookie)
	reqPostCSRF.Header.Set("X-Requested-With", "fetch")
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, reqPostCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with CSRF header, got %d", rec.Code)
	}

	// Normal tenant JWT placed inside salon_admin_session cookie MUST be rejected (401)
	tm := auth.NewTokenManager(jwtSecret, time.Hour)
	tenantJWT, _, _ := tm.Generate(auth.Claims{
		UserID:       uuid.New(),
		TenantID:     uuid.New(),
		Role:         auth.RoleSalonOwner,
		Email:        "owner@salon.test",
		TokenVersion: 1,
	})
	reqTenant := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tenants", nil)
	reqTenant.AddCookie(&http.Cookie{Name: adminCookieName, Value: tenantJWT})
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, reqTenant)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when tenant JWT is presented to admin endpoint, got %d", rec.Code)
	}
}
