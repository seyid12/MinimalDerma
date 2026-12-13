package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"salon-saas/internal/auth"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

const (
	adminCookieName = "salon_admin_session"
	adminCookiePath = "/api/v1/admin"
	adminJWTIssuer  = "salon-saas-platform-admin"
	adminSessionTTL = 4 * time.Hour
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Handler exposes platform-level Super Admin endpoints for provisioning and
// suspending salon tenants safely via narrow SECURITY DEFINER DB functions.
type Handler struct {
	db            *database.DB
	adminKey      string
	signingKey    []byte
	secureCookies bool
	logger        *slog.Logger
}

// NewHandler creates a Super Admin HTTP handler. If adminKey is empty, all admin
// endpoints fail closed with HTTP 403.
func NewHandler(db *database.DB, adminKey, jwtSecret string, secureCookies bool, logger *slog.Logger) *Handler {
	trimmedKey := strings.TrimSpace(adminKey)
	var derived []byte
	if trimmedKey != "" {
		// Derive an isolated signing key bound to both JWT_SECRET and SUPER_ADMIN_KEY
		// so tenant tokens can never validate as admin tokens, and rotating
		// SUPER_ADMIN_KEY instantly invalidates all existing admin cookies.
		sum := sha256.Sum256([]byte(jwtSecret + ":platform-admin:" + trimmedKey))
		derived = sum[:]
	}
	return &Handler{
		db:            db,
		adminKey:      trimmedKey,
		signingKey:    derived,
		secureCookies: secureCookies,
		logger:        logger,
	}
}

func (h *Handler) issueSessionToken() (string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(adminSessionTTL)
	claims := jwt.RegisteredClaims{
		Issuer:    adminJWTIssuer,
		Subject:   "platform_admin",
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(h.signingKey)
	return signed, exp, err
}

func (h *Handler) verifySessionToken(raw string) bool {
	if len(h.signingKey) == 0 || raw == "" {
		return false
	}
	var claims jwt.RegisteredClaims
	parsed, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		return h.signingKey, nil
	}, jwt.WithIssuer(adminJWTIssuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	return err == nil && parsed.Valid && claims.Subject == "platform_admin"
}

func (h *Handler) isHTTPS(r *http.Request) bool {
	if h.secureCookies || r == nil {
		return h.secureCookies
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (h *Handler) setAdminCookie(w http.ResponseWriter, r *http.Request, token string, exp time.Time) {
	maxAge := int(time.Until(exp).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookieName,
		Value:    token,
		Path:     adminCookiePath,
		Expires:  exp,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearAdminCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminCookieName,
		Value:    "",
		Path:     adminCookiePath,
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// RequireAdmin authenticates platform admin requests via either `X-Admin-Key`
// (CLI/automation) or the `salon_admin_session` HttpOnly cookie (browser panel,
// protected with X-Requested-With: fetch on state-changing requests).
func (h *Handler) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.adminKey == "" {
			httpx.WriteError(w, http.StatusForbidden, "admin_disabled", "platform admin is disabled (SUPER_ADMIN_KEY not configured)")
			return
		}

		if hdr := strings.TrimSpace(r.Header.Get("X-Admin-Key")); hdr != "" {
			if subtle.ConstantTimeCompare([]byte(hdr), []byte(h.adminKey)) == 1 {
				next.ServeHTTP(w, r)
				return
			}
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_admin_key", "invalid platform admin credentials")
			return
		}

		cookie, err := r.Cookie(adminCookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "platform admin authentication required")
			return
		}

		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Requested-With")), "fetch") {
				httpx.WriteError(w, http.StatusForbidden, "csrf_header_required", "missing X-Requested-With header")
				return
			}
		}

		if !h.verifySessionToken(strings.TrimSpace(cookie.Value)) {
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_session", "expired or invalid platform admin session")
			return
		}

		next.ServeHTTP(w, r)
	})
}

type adminLoginRequest struct {
	AdminKey string `json:"admin_key"`
}

// Login handles POST /api/v1/admin/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if h.adminKey == "" {
		httpx.WriteError(w, http.StatusForbidden, "admin_disabled", "platform admin is disabled (SUPER_ADMIN_KEY not configured)")
		return
	}

	var req adminLoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	provided := strings.TrimSpace(req.AdminKey)
	if subtle.ConstantTimeCompare([]byte(provided), []byte(h.adminKey)) != 1 {
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", "geçersiz süper admin anahtarı")
		return
	}

	tok, exp, err := h.issueSessionToken()
	if err != nil {
		if h.logger != nil {
			h.logger.Error("issue platform admin token failed", "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create admin session")
		return
	}

	h.setAdminCookie(w, r, tok, exp)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"expires_at":    exp,
	})
}

// Logout handles POST /api/v1/admin/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	h.clearAdminCookie(w, r)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

// Me handles GET /api/v1/admin/me.
func (h *Handler) Me(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

type tenantSummaryDTO struct {
	ID                uuid.UUID  `json:"id"`
	Name              string     `json:"name"`
	Slug              string     `json:"slug"`
	Timezone          string     `json:"timezone"`
	IsActive          bool       `json:"is_active"`
	CreatedAt         time.Time  `json:"created_at"`
	OwnerUserID       *uuid.UUID `json:"owner_user_id,omitempty"`
	OwnerFullName     string     `json:"owner_full_name"`
	OwnerEmail        string     `json:"owner_email"`
	SalonPhone        string     `json:"salon_phone,omitempty"`
	UsersCount        int64      `json:"users_count"`
	CustomersCount    int64      `json:"customers_count"`
	PackagesCount     int64      `json:"packages_count"`
	AppointmentsCount int64      `json:"appointments_count"`
}

// ListTenants handles GET /api/v1/admin/tenants.
func (h *Handler) ListTenants(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.Pool.Query(r.Context(), `
		SELECT id, name, slug, timezone, is_active, created_at,
		       owner_user_id, owner_full_name, owner_email, salon_phone,
		       users_count, customers_count, packages_count, appointments_count
		FROM sys_admin_list_tenants_v2()
	`)
	if err != nil {
		if h.logger != nil {
			h.logger.Error("admin list tenants failed", "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon listesi alınamadı")
		return
	}
	defer rows.Close()

	items := make([]tenantSummaryDTO, 0)
	for rows.Next() {
		var t tenantSummaryDTO
		if err := rows.Scan(
			&t.ID, &t.Name, &t.Slug, &t.Timezone, &t.IsActive, &t.CreatedAt,
			&t.OwnerUserID, &t.OwnerFullName, &t.OwnerEmail, &t.SalonPhone,
			&t.UsersCount, &t.CustomersCount, &t.PackagesCount, &t.AppointmentsCount,
		); err != nil {
			if h.logger != nil {
				h.logger.Error("admin scan tenant failed", "error", err)
			}
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon verisi okunamadı")
			return
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon listesi tamamlanamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createTenantRequest struct {
	SalonName     string `json:"salon_name"`
	Slug          string `json:"slug"`
	Timezone      string `json:"timezone"`
	OwnerFullName string `json:"owner_full_name"`
	OwnerEmail    string `json:"owner_email"`
	Password      string `json:"password"`
}

// CreateTenant handles POST /api/v1/admin/tenants to provision a new salon and its owner account.
func (h *Handler) CreateTenant(w http.ResponseWriter, r *http.Request) {
	var req createTenantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.SalonName = strings.TrimSpace(req.SalonName)
	if strings.TrimSpace(req.Slug) == "" {
		req.Slug = auth.NormalizeSlug(req.SalonName)
	} else {
		req.Slug = auth.NormalizeSlug(req.Slug)
	}
	req.OwnerFullName = strings.TrimSpace(req.OwnerFullName)
	req.OwnerEmail = strings.ToLower(strings.TrimSpace(req.OwnerEmail))
	if req.Timezone == "" {
		req.Timezone = "Europe/Istanbul"
	}

	if req.SalonName == "" || !slugPattern.MatchString(req.Slug) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "salon_name ve geçerli salon kodu (slug) gereklidir")
		return
	}
	if req.OwnerFullName == "" || !isStrictEmail(req.OwnerEmail) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "yetkili ad soyad ve geçerli e-posta gereklidir")
		return
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçersiz saat dilimi (IANA timezone)")
		return
	}

	pwHash, err := auth.HashPassword(req.Password)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var tenantID, userID uuid.UUID
	err = h.db.Pool.QueryRow(r.Context(), `
		SELECT tenant_id, user_id
		FROM sys_register_tenant($1, $2, $3, $4, $5, $6)
	`, req.SalonName, req.Slug, req.Timezone, req.OwnerFullName, req.OwnerEmail, pwHash).Scan(&tenantID, &userID)
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu salon kodu veya e-posta zaten kayıtlı")
			return
		}
		if h.logger != nil {
			h.logger.Error("admin create tenant failed", "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon oluşturulamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"tenant_id":       tenantID,
		"owner_user_id":   userID,
		"salon_name":      req.SalonName,
		"slug":            req.Slug,
		"owner_full_name": req.OwnerFullName,
		"owner_email":     req.OwnerEmail,
		"is_active":       true,
	})
}

type setTenantStatusRequest struct {
	IsActive bool `json:"is_active"`
}

// SetTenantStatus handles PATCH /api/v1/admin/tenants/{id}/status to suspend or reactivate a salon.
func (h *Handler) SetTenantStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}

	var req setTenantStatusRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_set_tenant_active($1, $2)
	`, tenantID, req.IsActive).Scan(&updated); err != nil {
		if h.logger != nil {
			h.logger.Error("admin set tenant status failed", "tenant_id", tenantID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon durumu güncellenemedi")
		return
	}
	if !updated {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "salon bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"tenant_id": tenantID,
		"is_active": req.IsActive,
	})
}

type updateTenantRequest struct {
	SalonName     string `json:"salon_name"`
	Slug          string `json:"slug"`
	Timezone      string `json:"timezone"`
	OwnerFullName string `json:"owner_full_name"`
	OwnerEmail    string `json:"owner_email"`
}

// UpdateTenant handles PATCH /api/v1/admin/tenants/{id}.
func (h *Handler) UpdateTenant(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}

	var req updateTenantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.SalonName = strings.TrimSpace(req.SalonName)
	req.Slug = auth.NormalizeSlug(req.Slug)
	if req.Slug == "" {
		req.Slug = auth.NormalizeSlug(req.SalonName)
	}
	req.Timezone = strings.TrimSpace(req.Timezone)
	if req.Timezone == "" {
		req.Timezone = "Europe/Istanbul"
	}
	req.OwnerFullName = strings.TrimSpace(req.OwnerFullName)
	req.OwnerEmail = strings.ToLower(strings.TrimSpace(req.OwnerEmail))

	if req.SalonName == "" || !slugPattern.MatchString(req.Slug) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "salon adı ve geçerli salon kodu (slug) gereklidir")
		return
	}
	if req.OwnerEmail != "" && !isStrictEmail(req.OwnerEmail) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçerli bir yetkili e-posta adresi giriniz")
		return
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçersiz saat dilimi (IANA timezone)")
		return
	}

	var updated bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_update_tenant($1, $2, $3, $4, $5, $6)
	`, tenantID, req.SalonName, req.Slug, req.Timezone, req.OwnerFullName, req.OwnerEmail).Scan(&updated); err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu salon kodu veya e-posta başka bir kayıtta kullanılıyor")
			return
		}
		if h.logger != nil {
			h.logger.Error("admin update tenant failed", "tenant_id", tenantID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon bilgileri güncellenemedi")
		return
	}
	if !updated {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "salon bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"tenant_id":       tenantID,
		"salon_name":      req.SalonName,
		"slug":            req.Slug,
		"owner_full_name": req.OwnerFullName,
		"owner_email":     req.OwnerEmail,
	})
}

// DeleteTenant handles DELETE /api/v1/admin/tenants/{id} to permanently remove a salon and all its data.
func (h *Handler) DeleteTenant(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}

	var deleted bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_delete_tenant($1)
	`, tenantID).Scan(&deleted); err != nil {
		if h.logger != nil {
			h.logger.Error("admin delete tenant failed", "tenant_id", tenantID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon silinemedi")
		return
	}
	if !deleted {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "salon bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "tenant_id": tenantID})
}

type tenantUserDTO struct {
	ID        uuid.UUID `json:"id"`
	TenantID  uuid.UUID `json:"tenant_id"`
	FullName  string    `json:"full_name"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// ListTenantUsers handles GET /api/v1/admin/tenants/{id}/users.
func (h *Handler) ListTenantUsers(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}

	rows, err := h.db.Pool.Query(r.Context(), `
		SELECT id, tenant_id, full_name, email, role, is_active, created_at
		FROM sys_admin_list_tenant_users($1)
	`, tenantID)
	if err != nil {
		if h.logger != nil {
			h.logger.Error("admin list tenant users failed", "tenant_id", tenantID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı listesi alınamadı")
		return
	}
	defer rows.Close()

	items := make([]tenantUserDTO, 0)
	for rows.Next() {
		var u tenantUserDTO
		if err := rows.Scan(&u.ID, &u.TenantID, &u.FullName, &u.Email, &u.Role, &u.IsActive, &u.CreatedAt); err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı verisi okunamadı")
			return
		}
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı listesi tamamlanamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createTenantUserRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// CreateTenantUser handles POST /api/v1/admin/tenants/{id}/users.
func (h *Handler) CreateTenantUser(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}

	var req createTenantUserRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.FullName = strings.TrimSpace(req.FullName)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Role = strings.TrimSpace(req.Role)
	if req.Role == "" {
		req.Role = "reception"
	}
	if req.Role != "salon_owner" && req.Role != "reception" && req.Role != "specialist" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçersiz rol (salon_owner, reception, specialist)")
		return
	}
	if req.FullName == "" || !isStrictEmail(req.Email) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "ad soyad ve geçerli e-posta gereklidir")
		return
	}
	pwHash, err := auth.HashPassword(req.Password)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var newID *uuid.UUID
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_create_tenant_user($1, $2, $3, $4, $5)
	`, tenantID, req.FullName, req.Email, pwHash, req.Role).Scan(&newID); err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu e-posta bu salonda zaten kayıtlı")
			return
		}
		if h.logger != nil {
			h.logger.Error("admin create tenant user failed", "tenant_id", tenantID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı eklenemedi")
		return
	}
	if newID == nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "salon bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":        *newID,
		"tenant_id": tenantID,
		"full_name": req.FullName,
		"email":     req.Email,
		"role":      req.Role,
		"is_active": true,
	})
}

type resetUserPasswordRequest struct {
	Password string `json:"password"`
}

// ResetUserPassword handles POST /api/v1/admin/tenants/{id}/users/{userId}/reset-password.
func (h *Handler) ResetUserPassword(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz kullanıcı ID")
		return
	}

	var req resetUserPasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	pwHash, err := auth.HashPassword(req.Password)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var updated bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_reset_user_password($1, $2, $3)
	`, tenantID, userID, pwHash).Scan(&updated); err != nil {
		if h.logger != nil {
			h.logger.Error("admin reset user password failed", "tenant_id", tenantID, "user_id", userID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "şifre sıfırlanamadı")
		return
	}
	if !updated {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "kullanıcı bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"reset":     true,
		"tenant_id": tenantID,
		"user_id":   userID,
	})
}

type setUserStatusRequest struct {
	IsActive bool `json:"is_active"`
}

// SetUserStatus handles PATCH /api/v1/admin/tenants/{id}/users/{userId}/status.
func (h *Handler) SetUserStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz kullanıcı ID")
		return
	}

	var req setUserStatusRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_set_user_active($1, $2, $3)
	`, tenantID, userID, req.IsActive).Scan(&updated); err != nil {
		if h.logger != nil {
			h.logger.Error("admin set user status failed", "tenant_id", tenantID, "user_id", userID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı durumu güncellenemedi")
		return
	}
	if !updated {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "kullanıcı bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"tenant_id": tenantID,
		"user_id":   userID,
		"is_active": req.IsActive,
	})
}

// DeleteTenantUser handles DELETE /api/v1/admin/tenants/{id}/users/{userId}.
func (h *Handler) DeleteTenantUser(w http.ResponseWriter, r *http.Request) {
	tenantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz salon ID")
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz kullanıcı ID")
		return
	}

	var deleted bool
	if err := h.db.Pool.QueryRow(r.Context(), `
		SELECT sys_admin_delete_tenant_user($1, $2)
	`, tenantID, userID).Scan(&deleted); err != nil {
		if strings.Contains(err.Error(), "cannot_delete_last_owner") {
			httpx.WriteError(w, http.StatusConflict, "last_owner", "salonun son yöneticisi silinemez")
			return
		}
		if h.logger != nil {
			h.logger.Error("admin delete tenant user failed", "tenant_id", tenantID, "user_id", userID, "error", err)
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı silinemedi")
		return
	}
	if !deleted {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "kullanıcı bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted":   true,
		"tenant_id": tenantID,
		"user_id":   userID,
	})
}

func isStrictEmail(cleaned string) bool {
	if cleaned == "" || strings.ContainsAny(cleaned, "\r\n<>") {
		return false
	}
	parsed, err := mail.ParseAddress(cleaned)
	return err == nil && parsed.Address == cleaned && strings.Contains(cleaned, "@")
}
