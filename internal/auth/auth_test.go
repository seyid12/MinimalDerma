package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTokenManager_GenerateAndVerify(t *testing.T) {
	tm := NewTokenManager("super-secret-jwt-signing-key-at-least-32-bytes", time.Hour)

	want := Claims{
		UserID:       uuid.New(),
		TenantID:     uuid.New(),
		Role:         RoleReception,
		Email:        "resepsiyon@salon.com",
		TokenVersion: 2,
	}

	token, exp, err := tm.Generate(want)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if exp.Before(time.Now()) {
		t.Fatalf("expected future expiration")
	}

	got, err := tm.Verify(token)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got != want {
		t.Fatalf("claims mismatch: got %+v, want %+v", got, want)
	}

	// Different signing secret must fail.
	otherTM := NewTokenManager("different-secret-key-at-least-32-bytes-long", time.Hour)
	if _, err := otherTM.Verify(token); err == nil {
		t.Fatalf("expected verification failure with wrong secret")
	}
}

func TestTokenManager_ExpiredToken(t *testing.T) {
	tm := NewTokenManager("super-secret-jwt-signing-key-at-least-32-bytes", -time.Minute)
	token, _, err := tm.Generate(Claims{
		UserID:   uuid.New(),
		TenantID: uuid.New(),
		Role:     RoleSalonOwner,
		Email:    "owner@salon.com",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := tm.Verify(token); err == nil {
		t.Fatalf("expected expired token to fail verification")
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "StrongPass123!") {
		t.Fatalf("expected password verification to succeed")
	}
	if VerifyPassword(hash, "WrongPass123!") {
		t.Fatalf("expected password verification to fail for wrong password")
	}
	if _, err := HashPassword("123456"); err != nil {
		t.Fatalf("expected 6-char password to be accepted, got: %v", err)
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatalf("expected error for password shorter than 6 chars")
	}
}

func TestNormalizeSlug(t *testing.T) {
	cases := map[string]string{
		"Aura Lazer & Güzellik": "aura-lazer-guzellik",
		"IŞIK_EPİLASYON 1":      "isik-epilasyon-1",
		"  Çiçek--Şube! ":       "cicek-sube",
		"lumina-estetik":        "lumina-estetik",
	}
	for in, want := range cases {
		if got := NormalizeSlug(in); got != want {
			t.Errorf("NormalizeSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMiddleware_AuthenticateAndRequireRoles(t *testing.T) {
	tm := NewTokenManager("super-secret-jwt-signing-key-at-least-32-bytes", time.Hour)
	claims := Claims{
		UserID:   uuid.New(),
		TenantID: uuid.New(),
		Role:     RoleSpecialist,
		Email:    "uzman@salon.com",
	}
	token, _, err := tm.Generate(claims)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	ownerOnly := Authenticate(tm)(RequireRoles(RoleSalonOwner)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// Missing Authorization header -> 401
	rec := httptest.NewRecorder()
	ownerOnly.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Specialist token on owner-only route -> 403
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	ownerOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for specialist on owner route, got %d", rec.Code)
	}

	// Specialist token on allowed route -> 200 and claims present in context
	var gotTenant uuid.UUID
	specialistAllowed := Authenticate(tm)(RequireRoles(RoleSalonOwner, RoleSpecialist)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromContext(r.Context())
		if !ok {
			t.Errorf("expected claims in context")
		}
		gotTenant = c.TenantID
		w.WriteHeader(http.StatusOK)
	})))
	req = httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	specialistAllowed.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if gotTenant != claims.TenantID {
		t.Fatalf("tenant mismatch: got %s, want %s", gotTenant, claims.TenantID)
	}

	// Revoked session validator must reject token with 401.
	revokedHandler := AuthenticateWithValidator(tm, func(_ context.Context, _ Claims) bool {
		return false
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req = httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	revokedHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked token_version, got %d", rec.Code)
	}
}

func TestRegisterTenant_PolicyAndInviteCode(t *testing.T) {
	tm := NewTokenManager("super-secret-jwt-key-with-at-least-32-chars", time.Hour)
	body := `{"salon_name":"Test Salon","slug":"test-salon","owner_full_name":"Admin","owner_email":"admin@test.com","password":"Password123!"}`

	// 1) Public registration disabled & no invite code -> 403
	hDisabled := NewHandler(nil, tm, nil).WithRegistrationPolicy(false, "")
	rec := httptest.NewRecorder()
	hDisabled.RegisterTenant(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register-tenant", strings.NewReader(body)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when public registration disabled, got %d", rec.Code)
	}

	// 2) Invite code required, wrong code -> 403
	hInvite := NewHandler(nil, tm, nil).WithRegistrationPolicy(false, "VIP-2026-SECRET")
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register-tenant", strings.NewReader(body))
	req.Header.Set("X-Registration-Code", "WRONG")
	hInvite.RegisterTenant(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong invite code, got %d", rec.Code)
	}

	// 3) Strict email validation rejects CRLF/header-smuggling addresses
	if _, ok := validateStrictEmail("victim@example.com\r\nBcc: attacker@evil.test"); ok {
		t.Fatalf("expected CRLF email to be rejected")
	}
	if _, ok := validateStrictEmail("Admin <admin@example.com>"); ok {
		t.Fatalf("expected display-name email to be rejected")
	}
	if got, ok := validateStrictEmail("  Selin@Aura.COM "); !ok || got != "selin@aura.com" {
		t.Fatalf("expected valid normalized email, got %q (ok=%v)", got, ok)
	}
}

func TestMiddleware_HttpOnlyCookieAuthAndCSRFGuard(t *testing.T) {
	tm := NewTokenManager("super-secret-jwt-key-with-at-least-32-chars", time.Hour)
	token, exp, err := tm.Generate(Claims{
		UserID:       uuid.New(),
		TenantID:     uuid.New(),
		Role:         RoleSalonOwner,
		Email:        "owner@salon.test",
		TokenVersion: 1,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	// Verify SetSessionCookie / ClearSessionCookie flags.
	recCookie := httptest.NewRecorder()
	SetSessionCookie(recCookie, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil), token, exp, true)
	cookies := recCookie.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != SessionCookieName || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected session cookie attributes: %+v", cookies)
	}

	h := Authenticate(tm)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1) Cookie-authenticated GET succeeds without X-Requested-With.
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	reqGet.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, reqGet)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for cookie GET, got %d", rec.Code)
	}

	// 2) Cookie-authenticated POST WITHOUT X-Requested-With is rejected (CSRF protection -> 403).
	reqPostNoCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/appointments", nil)
	reqPostNoCSRF.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, reqPostNoCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cookie POST without CSRF header, got %d", rec.Code)
	}

	// 3) Cookie-authenticated POST WITH X-Requested-With: fetch succeeds (200).
	reqPostCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/appointments", nil)
	reqPostCSRF.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	reqPostCSRF.Header.Set("X-Requested-With", "fetch")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, reqPostCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for cookie POST with X-Requested-With: fetch, got %d", rec.Code)
	}
}
