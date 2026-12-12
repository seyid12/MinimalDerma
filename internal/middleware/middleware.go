package middleware

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"golang.org/x/time/rate"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

const defaultMaxVisitors = 50000

// TrustedProxyMatcher matches peer IP addresses allowed to supply forwarding headers
// (X-Real-IP / X-Forwarded-For). When empty or nil, forwarding headers are never trusted.
type TrustedProxyMatcher struct {
	nets []*net.IPNet
}

// ParseTrustedProxies parses a list of IP addresses or CIDR ranges into a matcher.
func ParseTrustedProxies(entries []string) (*TrustedProxyMatcher, error) {
	m := &TrustedProxyMatcher{}
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			_, ipNet, err := net.ParseCIDR(s)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", s, err)
			}
			m.nets = append(m.nets, ipNet)
			continue
		}
		ip := net.ParseIP(s)
		if ip == nil {
			return nil, fmt.Errorf("invalid trusted proxy IP %q", s)
		}
		bits := 128
		if v4 := ip.To4(); v4 != nil {
			ip = v4
			bits = 32
		}
		m.nets = append(m.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return m, nil
}

// IsTrusted reports whether ipStr belongs to a configured trusted proxy CIDR.
func (m *TrustedProxyMatcher) IsTrusted(ipStr string) bool {
	if m == nil || len(m.nets) == 0 {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	for _, n := range m.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// StructuredLogger logs every HTTP request as structured JSON using log/slog,
// capturing authenticated tenant_id/user_id/role via an AuditSlot.
func StructuredLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return StructuredLoggerWithProxies(logger, nil)
}

// StructuredLoggerWithProxies logs every HTTP request as structured JSON using
// trusted-proxy-aware client IP extraction and request AuditSlot identity.
func StructuredLoggerWithProxies(logger *slog.Logger, proxies *TrustedProxyMatcher) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chiMiddleware.NewWrapResponseWriter(w, r.ProtoMajor)

			slot := &auth.AuditSlot{}
			reqWithSlot := r.WithContext(auth.WithAuditSlot(r.Context(), slot))
			next.ServeHTTP(ww, reqWithSlot)

			attrs := []any{
				"request_id", chiMiddleware.GetReqID(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_ip", ClientIP(r, proxies),
			}
			if slot.Set {
				attrs = append(attrs,
					"tenant_id", slot.Claims.TenantID.String(),
					"user_id", slot.Claims.UserID.String(),
					"role", string(slot.Claims.Role),
				)
			} else if claims, ok := auth.FromContext(reqWithSlot.Context()); ok {
				attrs = append(attrs,
					"tenant_id", claims.TenantID.String(),
					"user_id", claims.UserID.String(),
					"role", string(claims.Role),
				)
			}

			level := slog.LevelInfo
			if ww.Status() >= 500 {
				level = slog.LevelError
			} else if ww.Status() >= 400 {
				level = slog.LevelWarn
			}
			logger.Log(r.Context(), level, "http_request", attrs...)
		})
	}
}

// SecurityHeaders sets defensive HTTP security headers (including a strict CSP
// with `script-src 'self'` and zero `'unsafe-inline'`) on every response so the
// API and SPA remain hardened even when accessed without a reverse proxy.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.URL.Path != "/docs" {
			h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Pragma", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

// Recoverer catches panics, logs stack traces via slog, and responds with HTTP 500 JSON.
func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec)
					}
					logger.Error("http_panic_recovered",
						"request_id", chiMiddleware.GetReqID(r.Context()),
						"method", r.Method,
						"path", r.URL.Path,
						"panic", rec,
						"stack", string(debug.Stack()),
					)
					httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "unexpected server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter implements a bounded-memory token bucket rate limiter supporting
// trusted-proxy-aware per-IP limiting and authenticated per-tenant limiting.
type RateLimiter struct {
	mu          sync.Mutex
	visitors    map[string]*visitor
	rps         rate.Limit
	burst       int
	maxVisitors int
	overflow    *rate.Limiter
	proxies     *TrustedProxyMatcher
	stopCh      chan struct{}
}

// NewRateLimiter creates and starts the rate limiter cleanup loop.
func NewRateLimiter(rps float64, burst int) *RateLimiter {
	if rps <= 0 {
		rps = 20
	}
	if burst <= 0 {
		burst = 40
	}
	rl := &RateLimiter{
		visitors:    make(map[string]*visitor),
		rps:         rate.Limit(rps),
		burst:       burst,
		maxVisitors: defaultMaxVisitors,
		overflow:    rate.NewLimiter(rate.Limit(1), 1),
		stopCh:      make(chan struct{}),
	}
	go rl.cleanupLoop()
	return rl
}

// WithTrustedProxies configures which proxy peers may supply client IP headers.
func (rl *RateLimiter) WithTrustedProxies(proxies *TrustedProxyMatcher) *RateLimiter {
	rl.mu.Lock()
	rl.proxies = proxies
	rl.mu.Unlock()
	return rl
}

// WithMaxVisitors caps the in-memory visitor table to prevent OOM DoS under IP floods.
func (rl *RateLimiter) WithMaxVisitors(max int) *RateLimiter {
	if max < 1 {
		max = 1
	}
	rl.mu.Lock()
	rl.maxVisitors = max
	rl.mu.Unlock()
	return rl
}

// Close stops the background cleanup goroutine.
func (rl *RateLimiter) Close() {
	select {
	case <-rl.stopCh:
	default:
		close(rl.stopCh)
	}
}

// Middleware enforces the token bucket limit per authenticated tenant_id (when
// mounted after auth middleware) or per verified client IP (when mounted before auth).
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := "ip:" + ClientIP(r, rl.proxies)
		if claims, ok := auth.FromContext(r.Context()); ok {
			key = "tenant:" + claims.TenantID.String()
		}
		limiter := rl.getLimiter(key)
		if !limiter.Allow() {
			w.Header().Set("Retry-After", "1")
			httpx.WriteError(w, http.StatusTooManyRequests, "rate_limit_exceeded", "too many requests, please retry shortly")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// TenantMiddleware enforces per-tenant rate limiting exclusively on authenticated routes.
func (rl *RateLimiter) TenantMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.FromContext(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		key := "tenant:" + claims.TenantID.String()
		limiter := rl.getLimiter(key)
		if !limiter.Allow() {
			w.Header().Set("Retry-After", "1")
			httpx.WriteError(w, http.StatusTooManyRequests, "rate_limit_exceeded", "tenant rate limit exceeded, please retry shortly")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rl *RateLimiter) getLimiter(key string) *rate.Limiter {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if v, exists := rl.visitors[key]; exists {
		v.lastSeen = now
		return v.limiter
	}

	if len(rl.visitors) >= rl.maxVisitors {
		cutoff := now.Add(-2 * time.Minute)
		for k, v := range rl.visitors {
			if v.lastSeen.Before(cutoff) {
				delete(rl.visitors, k)
			}
		}
	}
	if len(rl.visitors) >= rl.maxVisitors {
		return rl.overflow
	}

	v := &visitor{
		limiter:  rate.NewLimiter(rl.rps, rl.burst),
		lastSeen: now,
	}
	rl.visitors[key] = v
	return v.limiter
}

func (rl *RateLimiter) cleanupLoop() {
	ticker := time.NewTicker(3 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-rl.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-5 * time.Minute)
			rl.mu.Lock()
			for k, v := range rl.visitors {
				if v.lastSeen.Before(cutoff) {
					delete(rl.visitors, k)
				}
			}
			rl.mu.Unlock()
		}
	}
}

// ClientIP returns the verified client IP address. Forwarding headers (X-Real-IP,
// X-Forwarded-For) are ONLY honored when the direct TCP peer (r.RemoteAddr) matches
// a configured trusted proxy CIDR.
func ClientIP(r *http.Request, proxies *TrustedProxyMatcher) string {
	peerIP := extractHost(r.RemoteAddr)
	if proxies == nil || !proxies.IsTrusted(peerIP) {
		return peerIP
	}

	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if parsed := net.ParseIP(xri); parsed != nil {
			return parsed.String()
		}
	}

	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk right-to-left to find the closest hop added by a trusted proxy
		// (immune to client-prepended spoofed leftmost values).
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			parsed := net.ParseIP(candidate)
			if parsed == nil {
				continue
			}
			if !proxies.IsTrusted(parsed.String()) {
				return parsed.String()
			}
		}
	}

	return peerIP
}

func extractHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		return strings.TrimSpace(remoteAddr)
	}
	return host
}
