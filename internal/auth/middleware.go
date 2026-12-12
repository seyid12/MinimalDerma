package auth

import (
	"context"
	"net/http"
	"strings"

	"salon-saas/internal/httpx"
)

// SessionValidator verifies whether a JWT's claims are still active (not revoked via token_version).
type SessionValidator func(ctx context.Context, c Claims) bool

// Authenticate is a chi-compatible middleware that validates the Bearer JWT
// and injects tenant_id, user_id, and role into the request context.
func Authenticate(tm *TokenManager) func(http.Handler) http.Handler {
	return AuthenticateWithValidator(tm, nil)
}

// AuthenticateWithValidator validates either an `Authorization: Bearer <jwt>`
// header (for API/mobile clients) or the `salon_session` HttpOnly cookie (for
// browser SPA clients, with CSRF header verification on state-changing requests)
// and verifies token_version / active status for instant session revocation.
func AuthenticateWithValidator(tm *TokenManager, validator SessionValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var (
				tokenStr   string
				fromCookie bool
			)

			rawHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if rawHeader != "" {
				if !strings.HasPrefix(strings.ToLower(rawHeader), "bearer ") {
					httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid Authorization header")
					return
				}
				tokenStr = strings.TrimSpace(rawHeader[len("Bearer "):])
			} else if cookie, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
				tokenStr = strings.TrimSpace(cookie.Value)
				fromCookie = true
			}

			if tokenStr == "" {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing authentication credentials")
				return
			}

			// Defense-in-depth CSRF protection for cookie-authenticated mutations:
			// browsers block cross-origin HTML forms from sending custom headers.
			if fromCookie && isStateChangingMethod(r.Method) {
				if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Requested-With")), "fetch") {
					httpx.WriteError(w, http.StatusForbidden, "csrf_header_required", "missing X-Requested-With header for cookie-authenticated request")
					return
				}
			}

			claims, err := tm.Verify(tokenStr)
			if err != nil {
				httpx.WriteError(w, http.StatusUnauthorized, "invalid_token", "invalid or expired token")
				return
			}
			if validator != nil && !validator(r.Context(), claims) {
				httpx.WriteError(w, http.StatusUnauthorized, "session_revoked", "session has been revoked; please sign in again")
				return
			}
			if slot := AuditSlotFromContext(r.Context()); slot != nil {
				slot.Claims = claims
				slot.Set = true
			}
			next.ServeHTTP(w, r.WithContext(WithClaims(r.Context(), claims)))
		})
	}
}

func isStateChangingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// RequireRoles restricts route access to users with one of the specified roles.
func RequireRoles(allowed ...Role) func(http.Handler) http.Handler {
	allowedSet := make(map[Role]struct{}, len(allowed))
	for _, r := range allowed {
		allowedSet[r] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := FromContext(r.Context())
			if !ok {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			if _, ok := allowedSet[claims.Role]; !ok {
				httpx.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions for this operation")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
