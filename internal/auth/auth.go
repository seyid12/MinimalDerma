package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// SessionCookieName is the HttpOnly cookie carrying the signed session JWT for browser clients.
const SessionCookieName = "salon_session"

// SetSessionCookie writes an HttpOnly, SameSite=Lax session cookie for browser SPA clients.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, token string, exp time.Time, forceSecure bool) {
	maxAge := int(time.Until(exp).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   forceSecure || isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie expires the browser HttpOnly session cookie immediately.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request, forceSecure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   forceSecure || isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func isHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// Role defines RBAC roles within a salon tenant.
type Role string

const (
	RoleSalonOwner Role = "salon_owner"
	RoleReception  Role = "reception"
	RoleSpecialist Role = "specialist"
)

// IsValid checks if a role is one of the supported tenant roles.
func (r Role) IsValid() bool {
	switch r {
	case RoleSalonOwner, RoleReception, RoleSpecialist:
		return true
	default:
		return false
	}
}

// Claims holds authenticated identity information extracted from JWT.
type Claims struct {
	UserID       uuid.UUID `json:"user_id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	Role         Role      `json:"role"`
	Email        string    `json:"email"`
	TokenVersion int       `json:"tv,omitempty"`
}

type jwtPayload struct {
	TenantID     string `json:"tenant_id"`
	Role         string `json:"role"`
	Email        string `json:"email"`
	TokenVersion int    `json:"tv,omitempty"`
	jwt.RegisteredClaims
}

type contextKey struct{}
type auditSlotKey struct{}

// AuditSlot holds mutable per-request identity populated by authentication middleware
// so outer logging middlewares can emit tenant_id, user_id, and role reliably.
type AuditSlot struct {
	Claims Claims
	Set    bool
}

// WithAuditSlot attaches a mutable AuditSlot to ctx for outer logging middlewares.
func WithAuditSlot(ctx context.Context, slot *AuditSlot) context.Context {
	return context.WithValue(ctx, auditSlotKey{}, slot)
}

// AuditSlotFromContext retrieves the per-request AuditSlot, if present.
func AuditSlotFromContext(ctx context.Context) *AuditSlot {
	slot, _ := ctx.Value(auditSlotKey{}).(*AuditSlot)
	return slot
}

// WithClaims stores Claims in context.Context.
func WithClaims(ctx context.Context, c Claims) context.Context {
	return context.WithValue(ctx, contextKey{}, c)
}

// FromContext retrieves Claims from context.Context.
func FromContext(ctx context.Context) (Claims, bool) {
	c, ok := ctx.Value(contextKey{}).(Claims)
	return c, ok
}

// TokenManager signs and validates HS256 JWT tokens.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
	issuer string
}

// NewTokenManager creates a new JWT manager.
func NewTokenManager(secret string, ttl time.Duration) *TokenManager {
	return &TokenManager{
		secret: []byte(secret),
		ttl:    ttl,
		issuer: "salon-saas-api",
	}
}

// Generate creates a signed JWT containing user_id (sub), tenant_id, role, and email.
func (tm *TokenManager) Generate(c Claims) (string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(tm.ttl)

	tv := c.TokenVersion
	if tv <= 0 {
		tv = 1
	}

	payload := jwtPayload{
		TenantID:     c.TenantID.String(),
		Role:         string(c.Role),
		Email:        c.Email,
		TokenVersion: tv,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    tm.issuer,
			Subject:   c.UserID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        uuid.NewString(),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, payload)
	signed, err := token.SignedString(tm.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign jwt: %w", err)
	}
	return signed, exp, nil
}

// Verify parses and validates a JWT string and returns typed Claims.
func (tm *TokenManager) Verify(tokenString string) (Claims, error) {
	var payload jwtPayload
	parsed, err := jwt.ParseWithClaims(tokenString, &payload, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return tm.secret, nil
	}, jwt.WithIssuer(tm.issuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !parsed.Valid {
		return Claims{}, errors.New("invalid or expired token")
	}

	userID, err := uuid.Parse(payload.Subject)
	if err != nil {
		return Claims{}, errors.New("invalid user_id claim")
	}
	tenantID, err := uuid.Parse(payload.TenantID)
	if err != nil {
		return Claims{}, errors.New("invalid tenant_id claim")
	}
	role := Role(payload.Role)
	if !role.IsValid() {
		return Claims{}, errors.New("invalid role claim")
	}

	tv := payload.TokenVersion
	if tv <= 0 {
		tv = 1
	}

	return Claims{
		UserID:       userID,
		TenantID:     tenantID,
		Role:         role,
		Email:        payload.Email,
		TokenVersion: tv,
	}, nil
}

// HashPassword computes a bcrypt hash for storage.
func HashPassword(plain string) (string, error) {
	if len([]rune(plain)) < 6 {
		return "", errors.New("şifre en az 6 karakter olmalıdır")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// VerifyPassword compares a bcrypt hash against a plaintext password.
func VerifyPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}
