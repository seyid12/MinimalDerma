package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

var (
	dummyHashOnce sync.Once
	dummyHashVal  string
)

func getDummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("salon-saas-constant-time-dummy-password"), bcrypt.DefaultCost)
		if err == nil {
			dummyHashVal = string(h)
		}
	})
	return dummyHashVal
}

func validateStrictEmail(raw string) (string, bool) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" || strings.ContainsAny(cleaned, "\r\n<>") {
		return "", false
	}
	parsed, err := mail.ParseAddress(cleaned)
	if err != nil || parsed.Address != cleaned || !strings.Contains(cleaned, "@") {
		return "", false
	}
	return cleaned, true
}

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	nonSlugChars  = regexp.MustCompile(`[^a-z0-9]+`)
	turkishToSlug = strings.NewReplacer(
		"Ç", "c", "ç", "c",
		"Ğ", "g", "ğ", "g",
		"İ", "i", "I", "i", "ı", "i",
		"Ö", "o", "ö", "o",
		"Ş", "s", "ş", "s",
		"Ü", "u", "ü", "u",
	)
)

// NormalizeSlug converts user-provided salon names or slugs (including Turkish
// characters, spaces, and underscores) into a valid lowercase kebab-case slug.
func NormalizeSlug(raw string) string {
	s := turkishToSlug.Replace(strings.TrimSpace(raw))
	s = strings.ToLower(s)
	s = nonSlugChars.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// Handler exposes tenant registration, login, and user management HTTP endpoints.
type Handler struct {
	db                      *database.DB
	tokens                  *TokenManager
	logger                  *slog.Logger
	allowPublicRegistration bool
	registrationInviteCode  string
	secureCookies           bool
}

// NewHandler creates an auth HTTP handler.
func NewHandler(db *database.DB, tokens *TokenManager, logger *slog.Logger) *Handler {
	return &Handler{
		db:                      db,
		tokens:                  tokens,
		logger:                  logger,
		allowPublicRegistration: true,
	}
}

// WithSecureCookies forces the Secure attribute on HttpOnly session cookies (recommended in production).
func (h *Handler) WithSecureCookies(secure bool) *Handler {
	h.secureCookies = secure
	return h
}

// WithRegistrationPolicy restricts POST /api/v1/auth/register-tenant using either
// an invite code (X-Registration-Code header or invite_code body field) or a kill switch.
func (h *Handler) WithRegistrationPolicy(allowPublic bool, inviteCode string) *Handler {
	h.allowPublicRegistration = allowPublic
	h.registrationInviteCode = strings.TrimSpace(inviteCode)
	return h
}

type registerTenantRequest struct {
	SalonName     string `json:"salon_name"`
	Slug          string `json:"slug"`
	Timezone      string `json:"timezone"`
	OwnerFullName string `json:"owner_full_name"`
	OwnerEmail    string `json:"owner_email"`
	Password      string `json:"password"`
	InviteCode    string `json:"invite_code,omitempty"`
}

type authResponse struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        userDTO   `json:"user"`
}

type userDTO struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"tenant_id"`
	FullName string    `json:"full_name"`
	Email    string    `json:"email"`
	Role     Role      `json:"role"`
	IsActive bool      `json:"is_active"`
}

// PublicConfig handles GET /api/v1/auth/config so the frontend hides public
// self-registration tabs when public registration is disabled in production.
func (h *Handler) PublicConfig(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"allow_public_registration": h.allowPublicRegistration,
	})
}

// RegisterTenant creates a new salon tenant and its initial salon_owner account.
func (h *Handler) RegisterTenant(w http.ResponseWriter, r *http.Request) {
	var req registerTenantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	if h.registrationInviteCode != "" {
		provided := strings.TrimSpace(req.InviteCode)
		if provided == "" {
			provided = strings.TrimSpace(r.Header.Get("X-Registration-Code"))
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(h.registrationInviteCode)) != 1 {
			httpx.WriteError(w, http.StatusForbidden, "registration_forbidden", "valid registration invite code is required")
			return
		}
	} else if !h.allowPublicRegistration {
		httpx.WriteError(w, http.StatusForbidden, "registration_disabled", "public tenant registration is disabled")
		return
	}

	req.SalonName = strings.TrimSpace(req.SalonName)
	if strings.TrimSpace(req.Slug) == "" {
		req.Slug = NormalizeSlug(req.SalonName)
	} else {
		req.Slug = NormalizeSlug(req.Slug)
	}
	req.OwnerFullName = strings.TrimSpace(req.OwnerFullName)
	validEmail, emailOK := validateStrictEmail(req.OwnerEmail)
	req.OwnerEmail = validEmail
	if req.Timezone == "" {
		req.Timezone = "Europe/Istanbul"
	}

	if req.SalonName == "" || !slugPattern.MatchString(req.Slug) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "salon_name and valid kebab-case slug (e.g. aura-lazer) are required")
		return
	}
	if req.OwnerFullName == "" || !emailOK {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "owner_full_name and valid owner_email are required")
		return
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "invalid IANA timezone")
		return
	}

	pwHash, err := HashPassword(req.Password)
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
			httpx.WriteError(w, http.StatusConflict, "already_exists", "salon slug or owner email already exists")
			return
		}
		h.logger.Error("register tenant failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to register salon")
		return
	}

	token, exp, err := h.tokens.Generate(Claims{
		UserID:       userID,
		TenantID:     tenantID,
		Role:         RoleSalonOwner,
		Email:        req.OwnerEmail,
		TokenVersion: 1,
	})
	if err != nil {
		h.logger.Error("generate token failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to generate token")
		return
	}

	SetSessionCookie(w, r, token, exp, h.secureCookies)
	httpx.WriteJSON(w, http.StatusCreated, authResponse{
		AccessToken: token,
		ExpiresAt:   exp,
		User: userDTO{
			ID:       userID,
			TenantID: tenantID,
			FullName: req.OwnerFullName,
			Email:    req.OwnerEmail,
			Role:     RoleSalonOwner,
			IsActive: true,
		},
	})
}

type loginRequest struct {
	TenantSlug string `json:"tenant_slug"`
	Email      string `json:"email"`
	Password   string `json:"password"`
}

// Login authenticates a user within a salon tenant and returns a signed JWT.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.TenantSlug = NormalizeSlug(req.TenantSlug)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.TenantSlug == "" || req.Email == "" || req.Password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "tenant_slug, email, and password are required")
		return
	}

	var (
		user         userDTO
		passwordHash string
		roleStr      string
		tenantActive bool
		tokenVersion int
	)

	err := h.db.Pool.QueryRow(r.Context(), `
		SELECT user_id, tenant_id, full_name, email, password_hash, role, is_active, token_version, tenant_active
		FROM sys_lookup_login($1, $2)
	`, req.TenantSlug, req.Email).Scan(
		&user.ID, &user.TenantID, &user.FullName, &user.Email,
		&passwordHash, &roleStr, &user.IsActive, &tokenVersion, &tenantActive,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Run constant-time bcrypt comparison against a dummy hash to prevent
			// timing-based account/tenant enumeration.
			_ = VerifyPassword(getDummyPasswordHash(), req.Password)
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
			return
		}
		h.logger.Error("login query failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "authentication failed")
		return
	}

	// Always verify bcrypt before checking active flags so inactive accounts do not
	// leak their existence via fast-path response timing.
	pwValid := VerifyPassword(passwordHash, req.Password)
	if !tenantActive || !user.IsActive || !pwValid {
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}

	user.Role = Role(roleStr)
	token, exp, err := h.tokens.Generate(Claims{
		UserID:       user.ID,
		TenantID:     user.TenantID,
		Role:         user.Role,
		Email:        user.Email,
		TokenVersion: tokenVersion,
	})
	if err != nil {
		h.logger.Error("sign token failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to issue token")
		return
	}

	SetSessionCookie(w, r, token, exp, h.secureCookies)
	httpx.WriteJSON(w, http.StatusOK, authResponse{
		AccessToken: token,
		ExpiresAt:   exp,
		User:        user,
	})
}

type createUserRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     Role   `json:"role"`
}

// CreateUser allows a salon_owner to add staff accounts inside their own tenant.
func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createUserRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.FullName = strings.TrimSpace(req.FullName)
	validEmail, emailOK := validateStrictEmail(req.Email)
	req.Email = validEmail

	if req.FullName == "" || !emailOK || !req.Role.IsValid() {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "full_name, valid email, and valid role (salon_owner, reception, specialist) are required")
		return
	}
	pwHash, err := HashPassword(req.Password)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var created userDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var roleStr string
		err := tx.QueryRow(r.Context(), `
			INSERT INTO users (tenant_id, full_name, email, password_hash, role)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, tenant_id, full_name, email, role, is_active
		`, claims.TenantID, req.FullName, req.Email, pwHash, string(req.Role)).Scan(
			&created.ID, &created.TenantID, &created.FullName, &created.Email, &roleStr, &created.IsActive,
		)
		created.Role = Role(roleStr)
		return err
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "user with this email already exists in tenant")
			return
		}
		h.logger.Error("create user failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create user")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, created)
}

// ValidateSession checks PostgreSQL for user active state and matching token_version
// so revoked or deactivated accounts are rejected immediately.
func (h *Handler) ValidateSession(ctx context.Context, c Claims) bool {
	var (
		active       bool
		tokenVersion int
	)
	err := h.db.WithTenantTx(ctx, c.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT u.is_active, u.token_version
			FROM users u
			JOIN tenants t ON t.id = u.tenant_id
			WHERE u.id = $1 AND u.tenant_id = $2 AND t.is_active = TRUE
		`, c.UserID, c.TenantID).Scan(&active, &tokenVersion)
	})
	if err != nil {
		return false
	}
	return active && tokenVersion == c.TokenVersion
}

// Me handles GET /api/v1/auth/me so browser SPA clients using HttpOnly cookies
// can restore the active user's profile on reload without storing tokens in localStorage.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var (
		user    userDTO
		roleStr string
	)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			SELECT id, tenant_id, full_name, email, role, is_active
			FROM users
			WHERE id = $1 AND tenant_id = $2
		`, claims.UserID, claims.TenantID).Scan(
			&user.ID, &user.TenantID, &user.FullName, &user.Email, &roleStr, &user.IsActive,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "user not found")
			return
		}
		h.logger.Error("auth me failed", "tenant_id", claims.TenantID, "user_id", claims.UserID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to load profile")
		return
	}
	user.Role = Role(roleStr)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": user})
}

// LogoutAll handles POST /api/v1/auth/logout-all, immediately invalidating all
// active JWT sessions issued for the current user across all devices.
func (h *Handler) LogoutAll(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `
			UPDATE users SET token_version = token_version + 1
			WHERE id = $1 AND tenant_id = $2
		`, claims.UserID, claims.TenantID)
		return err
	})
	if err != nil {
		h.logger.Error("logout-all failed", "tenant_id", claims.TenantID, "user_id", claims.UserID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to revoke sessions")
		return
	}

	ClearSessionCookie(w, r, h.secureCookies)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

type revokeUserRequest struct {
	Deactivate bool `json:"deactivate"`
}

// RevokeUser handles POST /api/v1/users/{id}/revoke (salon_owner only) to immediately
// terminate a staff member's sessions and optionally deactivate their account.
func (h *Handler) RevokeUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}

	var req revokeUserRequest
	_ = httpx.DecodeJSON(w, r, &req)

	var (
		affected      int64
		errLastOwner  = errors.New("cannot deactivate the last active salon owner")
	)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		if req.Deactivate {
			var targetRole string
			var otherOwners int
			if err := tx.QueryRow(r.Context(), `
				SELECT role FROM users WHERE id = $1 AND tenant_id = $2 FOR UPDATE
			`, targetID, claims.TenantID).Scan(&targetRole); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			if Role(targetRole) == RoleSalonOwner {
				if err := tx.QueryRow(r.Context(), `
					SELECT COUNT(*) FROM users
					WHERE tenant_id = $1 AND role = $2 AND is_active = TRUE AND id <> $3
				`, claims.TenantID, string(RoleSalonOwner), targetID).Scan(&otherOwners); err != nil {
					return err
				}
				if otherOwners == 0 {
					return errLastOwner
				}
			}
		}

		tag, err := tx.Exec(r.Context(), `
			UPDATE users
			SET token_version = token_version + 1,
			    is_active = CASE WHEN $3 THEN FALSE ELSE is_active END
			WHERE id = $1 AND tenant_id = $2
		`, targetID, claims.TenantID, req.Deactivate)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if errors.Is(err, errLastOwner) {
			httpx.WriteError(w, http.StatusConflict, "last_owner_protected", errLastOwner.Error())
			return
		}
		h.logger.Error("revoke user failed", "tenant_id", claims.TenantID, "target_user_id", targetID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to revoke user")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"revoked": true, "user_id": targetID, "deactivated": req.Deactivate})
}

// ListUsers handles GET /api/v1/users (salon_owner only) returning all staff accounts in the tenant.
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]userDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, full_name, email, role, is_active
			FROM users
			WHERE tenant_id = $1
			ORDER BY is_active DESC,
			         CASE role WHEN 'salon_owner' THEN 0 WHEN 'reception' THEN 1 ELSE 2 END ASC,
			         LOWER(full_name) ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u userDTO
			var roleStr string
			if err := rows.Scan(&u.ID, &u.TenantID, &u.FullName, &u.Email, &roleStr, &u.IsActive); err != nil {
				return err
			}
			u.Role = Role(roleStr)
			items = append(items, u)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list tenant users failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcılar yüklenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ActivateUser handles POST /api/v1/users/{id}/activate (salon_owner only) to reactivate a disabled user.
func (h *Handler) ActivateUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid user id")
		return
	}

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			UPDATE users
			SET is_active = TRUE
			WHERE id = $1 AND tenant_id = $2
		`, targetID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("activate user failed", "tenant_id", claims.TenantID, "target_user_id", targetID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kullanıcı aktifleştirilemedi")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"activated": true, "user_id": targetID})
}
