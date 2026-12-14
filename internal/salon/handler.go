package salon

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/crypto"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

var e164Regex = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// Handler provides tenant-scoped CRUD endpoints for salon resources:
// WhatsApp config (AES-256-GCM encrypted token), customers, services,
// staff/rooms/devices, and session packages.
type Handler struct {
	db        *database.DB
	encryptor *crypto.Encryptor
	logger    *slog.Logger
}

// NewHandler builds a salon domain HTTP handler.
func NewHandler(db *database.DB, encryptor *crypto.Encryptor, logger *slog.Logger) *Handler {
	return &Handler{
		db:        db,
		encryptor: encryptor,
		logger:    logger,
	}
}

// ============================================================================
// WhatsApp Config (AES-256-GCM Encrypted Access Token)
// ============================================================================

type upsertWhatsAppConfigRequest struct {
	WABAID        string `json:"waba_id"`
	PhoneNumberID string `json:"phone_number_id"`
	AccessToken   string `json:"access_token"`
	IsVerified    bool   `json:"is_verified"`
}

type whatsAppConfigDTO struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	WABAID        string    `json:"waba_id"`
	PhoneNumberID string    `json:"phone_number_id"`
	IsVerified    bool      `json:"is_verified"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// UpsertWhatsAppConfig encrypts the Meta Cloud API Access Token with AES-256-GCM
// (bound to tenant_id AAD) and persists the tenant's WhatsApp configuration.
func (h *Handler) UpsertWhatsAppConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req upsertWhatsAppConfigRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.WABAID = strings.TrimSpace(req.WABAID)
	req.PhoneNumberID = strings.TrimSpace(req.PhoneNumberID)
	req.AccessToken = strings.TrimSpace(req.AccessToken)
	if req.WABAID == "" || req.PhoneNumberID == "" || req.AccessToken == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "waba_id, phone_number_id, and access_token are required")
		return
	}

	encryptedToken, err := h.encryptor.Encrypt(req.AccessToken, claims.TenantID.String())
	if err != nil {
		h.logger.Error("encrypt whatsapp token failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "encryption_error", "failed to encrypt access token")
		return
	}

	var cfg whatsAppConfigDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			INSERT INTO tenant_whatsapp_configs (tenant_id, waba_id, phone_number_id, access_token_encrypted, is_verified, updated_at)
			VALUES ($1, $2, $3, $4, $5, NOW())
			ON CONFLICT (tenant_id) DO UPDATE
			SET waba_id = EXCLUDED.waba_id,
			    phone_number_id = EXCLUDED.phone_number_id,
			    access_token_encrypted = EXCLUDED.access_token_encrypted,
			    is_verified = EXCLUDED.is_verified,
			    updated_at = NOW()
			RETURNING id, tenant_id, waba_id, phone_number_id, is_verified, updated_at
		`, claims.TenantID, req.WABAID, req.PhoneNumberID, encryptedToken, req.IsVerified).Scan(
			&cfg.ID, &cfg.TenantID, &cfg.WABAID, &cfg.PhoneNumberID, &cfg.IsVerified, &cfg.UpdatedAt,
		)
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "phone_number_id_conflict", "phone_number_id is already linked to another salon")
			return
		}
		h.logger.Error("upsert whatsapp config failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to save whatsapp configuration")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, cfg)
}

// GetWhatsAppConfig returns the tenant's WhatsApp configuration without exposing the secret token.
func (h *Handler) GetWhatsAppConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var cfg whatsAppConfigDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			SELECT id, tenant_id, waba_id, phone_number_id, is_verified, updated_at
			FROM tenant_whatsapp_configs
			WHERE tenant_id = $1
		`, claims.TenantID).Scan(
			&cfg.ID, &cfg.TenantID, &cfg.WABAID, &cfg.PhoneNumberID, &cfg.IsVerified, &cfg.UpdatedAt,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "whatsapp configuration not found")
			return
		}
		h.logger.Error("get whatsapp config failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to fetch whatsapp configuration")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, cfg)
}

// ============================================================================
// Customers
// ============================================================================

type createCustomerRequest struct {
	FullName      string  `json:"full_name"`
	Phone         string  `json:"phone"`
	WAID          *string `json:"wa_id,omitempty"`
	Email         *string `json:"email,omitempty"`
	SkinTypeNotes string  `json:"skin_type_notes"`
	TCKimlikNo    string  `json:"tc_kimlik_no,omitempty"`
	BirthDate     *string `json:"birth_date,omitempty"`
	Address       string  `json:"address,omitempty"`
	Occupation    string  `json:"occupation,omitempty"`
	HairType           string   `json:"hair_type,omitempty"`
	SkinConcern        string   `json:"skin_concern,omitempty"`
	PreferredStaffName string   `json:"preferred_staff_name,omitempty"`
	MedicalFlags       []string `json:"medical_flags,omitempty"`
	MedicalAlert       string   `json:"medical_alert,omitempty"`
	WhatsAppOptIn      *bool    `json:"whatsapp_opt_in,omitempty"`
	EmailOptIn         *bool    `json:"email_opt_in,omitempty"`
}

type updateCustomerRequest struct {
	FullName           *string  `json:"full_name,omitempty"`
	Phone              *string  `json:"phone,omitempty"`
	Email              *string  `json:"email,omitempty"`
	SkinTypeNotes      *string  `json:"skin_type_notes,omitempty"`
	TCKimlikNo         *string  `json:"tc_kimlik_no,omitempty"`
	BirthDate          *string  `json:"birth_date,omitempty"`
	Address            *string  `json:"address,omitempty"`
	Occupation         *string  `json:"occupation,omitempty"`
	HairType           *string  `json:"hair_type,omitempty"`
	SkinConcern        *string  `json:"skin_concern,omitempty"`
	PreferredStaffName *string  `json:"preferred_staff_name,omitempty"`
	MedicalFlags       []string `json:"medical_flags,omitempty"`
	HasMedicalFlags    bool     `json:"has_medical_flags,omitempty"`
	MedicalAlert       *string  `json:"medical_alert,omitempty"`
}

type customerDTO struct {
	ID                   uuid.UUID `json:"id"`
	TenantID             uuid.UUID `json:"tenant_id"`
	FullName             string    `json:"full_name"`
	Phone                string    `json:"phone"`
	WAID                 *string   `json:"wa_id,omitempty"`
	Email                *string   `json:"email,omitempty"`
	SkinTypeNotes        string    `json:"skin_type_notes"`
	TCKimlikNo           string    `json:"tc_kimlik_no,omitempty"`
	BirthDate            *string   `json:"birth_date,omitempty"`
	Address              string    `json:"address,omitempty"`
	Occupation           string    `json:"occupation,omitempty"`
	HairType             string    `json:"hair_type,omitempty"`
	SkinConcern          string    `json:"skin_concern,omitempty"`
	PreferredStaffName   string    `json:"preferred_staff_name,omitempty"`
	MedicalFlags         []string  `json:"medical_flags"`
	MedicalAlert         string    `json:"medical_alert,omitempty"`
	WhatsAppOptIn        bool      `json:"whatsapp_opt_in"`
	EmailOptIn        bool      `json:"email_opt_in"`
	TotalSessions        int       `json:"total_sessions"`
	RemainingSessions    int       `json:"remaining_sessions"`
	CompletedSessions    int       `json:"completed_sessions"`
	RemainingBalance     float64   `json:"remaining_balance"`
	OverdueCount         int       `json:"overdue_count"`
	DueTodayCount        int       `json:"due_today_count"`
	OverdueAmount        float64   `json:"overdue_amount"`
	MaxOverdueDays       int       `json:"max_overdue_days"`
	IsArchived           bool      `json:"is_archived"`
	ArchivedPackageCount int       `json:"archived_package_count"`
	NoShowCount          int       `json:"no_show_count"`
	IsBlacklisted     bool      `json:"is_blacklisted"`
	BlacklistReason   string    `json:"blacklist_reason,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

// CreateCustomer registers a salon customer with E.164 phone validation and notification opt-ins.
func (h *Handler) CreateCustomer(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createCustomerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.FullName = strings.TrimSpace(req.FullName)
	req.Phone = strings.TrimSpace(req.Phone)
	if req.FullName == "" || !e164Regex.MatchString(req.Phone) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "full_name and valid E.164 phone (e.g. +905551234567) are required")
		return
	}
	cleanTC, tcErr := normalizeAndValidateTCKimlikNo(req.TCKimlikNo)
	if tcErr != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", tcErr.Error())
		return
	}
	req.TCKimlikNo = cleanTC

	waOptIn := true
	if req.WhatsAppOptIn != nil {
		waOptIn = *req.WhatsAppOptIn
	}
	emailOptIn := true
	if req.EmailOptIn != nil {
		emailOptIn = *req.EmailOptIn
	}

	var emailPtr *string
	if req.Email != nil && strings.TrimSpace(*req.Email) != "" {
		clean := strings.ToLower(strings.TrimSpace(*req.Email))
		if strings.ContainsAny(clean, "\r\n<>") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "invalid customer email address")
			return
		}
		parsed, err := mail.ParseAddress(clean)
		if err != nil || parsed.Address != clean || !strings.Contains(clean, "@") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "invalid customer email address")
			return
		}
		emailPtr = &clean
	}
	var waIDPtr *string
	if req.WAID != nil && strings.TrimSpace(*req.WAID) != "" {
		clean := strings.TrimSpace(*req.WAID)
		waIDPtr = &clean
	}

	var birthDatePtr *string
	if req.BirthDate != nil && strings.TrimSpace(*req.BirthDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*req.BirthDate))
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "birth_date YYYY-MM-DD formatında olmalıdır")
			return
		}
		formatted := parsed.Format("2006-01-02")
		birthDatePtr = &formatted
	}

	var c customerDTO
	medFlagsJSON := marshalMedicalFlags(req.MedicalFlags)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var rawMedFlags []byte
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customers (
				tenant_id, full_name, phone, wa_id, email, skin_type_notes,
				tc_kimlik_no, birth_date, address, occupation, hair_type, skin_concern, preferred_staff_name,
				medical_flags, medical_alert, whatsapp_opt_in, email_opt_in
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9, $10, $11, $12, $13, $14::jsonb, $15, $16, $17)
			RETURNING id, tenant_id, full_name, phone, wa_id, email, skin_type_notes,
			          tc_kimlik_no, to_char(birth_date, 'YYYY-MM-DD'), address, occupation, hair_type, skin_concern, preferred_staff_name,
			          medical_flags, medical_alert, whatsapp_opt_in, email_opt_in, created_at
		`, claims.TenantID, req.FullName, req.Phone, waIDPtr, emailPtr, strings.TrimSpace(req.SkinTypeNotes),
			strings.TrimSpace(req.TCKimlikNo), birthDatePtr, strings.TrimSpace(req.Address),
			strings.TrimSpace(req.Occupation), strings.TrimSpace(req.HairType), strings.TrimSpace(req.SkinConcern),
			strings.TrimSpace(req.PreferredStaffName),
			medFlagsJSON, strings.TrimSpace(req.MedicalAlert),
			waOptIn, emailOptIn,
		).Scan(
			&c.ID, &c.TenantID, &c.FullName, &c.Phone, &c.WAID, &c.Email, &c.SkinTypeNotes,
			&c.TCKimlikNo, &c.BirthDate, &c.Address, &c.Occupation, &c.HairType, &c.SkinConcern, &c.PreferredStaffName,
			&rawMedFlags, &c.MedicalAlert, &c.WhatsAppOptIn, &c.EmailOptIn, &c.CreatedAt,
		); err != nil {
			return err
		}
		c.MedicalFlags = unmarshalMedicalFlags(rawMedFlags)
		return nil
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "a customer with this phone already exists")
			return
		}
		h.logger.Error("create customer failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create customer")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, c)
}

// ListCustomers returns customers scoped strictly to the authenticated tenant
// with optional search, filter (active | archived | overdue | all), and pagination.
func (h *Handler) ListCustomers(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	if filter == "" {
		filter = "all"
	}
	sortParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	limit, offset := parsePagination(r, 50, 5000)

	items := make([]customerDTO, 0)
	var total int

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tzName)
		loc, lErr := time.LoadLocation(tzName)
		if lErr != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		todayStr := time.Now().In(loc).Format("2006-01-02")

		cte := `
			WITH pkg_stats AS (
				SELECT customer_id,
				       COUNT(*)::int AS pkg_count,
				       SUM(total_sessions)::int AS total_sessions,
				       SUM(remaining_sessions)::int AS remaining_sessions,
				       SUM(GREATEST(total_sessions - remaining_sessions, 0))::int AS completed_sessions
				FROM packages
				WHERE tenant_id = $1 AND status NOT IN ('cancelled_settled', 'transferred')
				GROUP BY customer_id
			),
			rec_stats AS (
				SELECT customer_id,
				       SUM(GREATEST(total_amount - (paid_amount - refunded_amount), 0))::float8 AS remaining_balance
				FROM receivables
				WHERE tenant_id = $1 AND status IN ('open', 'partial')
				GROUP BY customer_id
			),
			inst_stats AS (
				SELECT r.customer_id,
				       COUNT(*) FILTER (WHERE i.due_date < $2::date)::int AS overdue_count,
				       COUNT(*) FILTER (WHERE i.due_date = $2::date)::int AS due_today_count,
				       COALESCE(SUM(GREATEST(i.amount - i.paid_amount, 0)) FILTER (WHERE i.due_date <= $2::date), 0)::float8 AS overdue_amount,
				       COALESCE(MAX(($2::date - i.due_date)) FILTER (WHERE i.due_date < $2::date), 0)::int AS max_overdue_days,
				       COUNT(*)::int AS open_inst_count
				FROM installments i
				JOIN receivables r ON r.id = i.receivable_id
				WHERE i.tenant_id = $1 AND r.tenant_id = $1
				  AND r.status <> 'cancelled'
				  AND i.status NOT IN ('paid', 'cancelled')
				  AND GREATEST(i.amount - i.paid_amount, 0) > 0.001
				GROUP BY r.customer_id
			),
			enriched AS (
				SELECT c.id, c.tenant_id, c.full_name, c.phone, c.wa_id, c.email, c.skin_type_notes,
				       c.tc_kimlik_no, to_char(c.birth_date, 'YYYY-MM-DD') AS birth_date, c.address, c.occupation, c.hair_type, c.skin_concern, c.preferred_staff_name,
				       c.medical_flags, c.medical_alert,
				       c.whatsapp_opt_in, c.email_opt_in, c.no_show_count, c.is_blacklisted, c.blacklist_reason, c.created_at,
				       COALESCE(p.pkg_count, 0)::int AS pkg_count,
				       COALESCE(p.total_sessions, 0)::int AS total_sessions,
				       COALESCE(p.remaining_sessions, 0)::int AS remaining_sessions,
				       COALESCE(p.completed_sessions, 0)::int AS completed_sessions,
				       COALESCE(r.remaining_balance, 0)::float8 AS remaining_balance,
				       COALESCE(ins.overdue_count, 0)::int AS overdue_count,
				       COALESCE(ins.due_today_count, 0)::int AS due_today_count,
				       COALESCE(ins.overdue_amount, 0)::float8 AS overdue_amount,
				       COALESCE(ins.max_overdue_days, 0)::int AS max_overdue_days,
				       (COALESCE(p.pkg_count, 0) > 0
				        AND COALESCE(p.remaining_sessions, 0) = 0
				        AND COALESCE(r.remaining_balance, 0) <= 0.001
				        AND COALESCE(ins.open_inst_count, 0) = 0) AS is_archived
				FROM customers c
				LEFT JOIN pkg_stats p ON p.customer_id = c.id
				LEFT JOIN rec_stats r ON r.customer_id = c.id
				LEFT JOIN inst_stats ins ON ins.customer_id = c.id
				WHERE c.tenant_id = $1
			)
		`

		conds := []string{"1=1"}
		args := []any{claims.TenantID, todayStr}

		if query != "" {
			args = append(args, "%"+query+"%")
			pIdx := len(args)
			if claims.Role == auth.RoleSpecialist {
				conds = append(conds, fmt.Sprintf("full_name ILIKE $%d", pIdx))
			} else {
				conds = append(conds, fmt.Sprintf("(full_name ILIKE $%d OR phone ILIKE $%d OR tc_kimlik_no ILIKE $%d OR COALESCE(email, '') ILIKE $%d)", pIdx, pIdx, pIdx, pIdx))
			}
		}

		switch filter {
		case "active":
			conds = append(conds, "NOT is_archived")
		case "archived":
			conds = append(conds, "is_archived")
		case "overdue":
			conds = append(conds, "NOT is_archived AND (overdue_count > 0 OR due_today_count > 0)")
		}

		whereClause := strings.Join(conds, " AND ")
		if err := tx.QueryRow(r.Context(), cte+`SELECT COUNT(*)::int FROM enriched WHERE `+whereClause, args...).Scan(&total); err != nil {
			return err
		}

		argsWithPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsWithPage) - 1
		offIdx := len(argsWithPage)

		orderBy := "CASE WHEN overdue_count > 0 THEN 0 WHEN due_today_count > 0 THEN 1 ELSE 2 END ASC, max_overdue_days DESC, created_at DESC"
		if filter == "archived" {
			orderBy = "created_at DESC"
		}
		switch sortParam {
		case "newest":
			orderBy = "created_at DESC"
		case "oldest":
			orderBy = "created_at ASC"
		case "name_asc":
			orderBy = "LOWER(full_name) ASC, created_at DESC"
		case "name_desc":
			orderBy = "LOWER(full_name) DESC, created_at DESC"
		case "debt_desc":
			orderBy = "remaining_balance DESC, overdue_amount DESC, created_at DESC"
		case "overdue_days_desc":
			orderBy = "max_overdue_days DESC, overdue_amount DESC, remaining_balance DESC, created_at DESC"
		case "sessions_desc":
			orderBy = "remaining_sessions DESC, total_sessions DESC, created_at DESC"
		}

		selectSQL := fmt.Sprintf(`%s
			SELECT id, tenant_id, full_name, phone, wa_id, email, skin_type_notes,
			       tc_kimlik_no, birth_date, address, occupation, hair_type, skin_concern, preferred_staff_name,
			       medical_flags, medical_alert,
			       whatsapp_opt_in, email_opt_in, no_show_count, is_blacklisted, blacklist_reason, created_at,
			       total_sessions, remaining_sessions, completed_sessions, remaining_balance,
			       overdue_count, due_today_count, overdue_amount, max_overdue_days, is_archived, pkg_count
			FROM enriched
			WHERE %s
			ORDER BY %s
			LIMIT $%d OFFSET $%d
		`, cte, whereClause, orderBy, limIdx, offIdx)

		rows, err := tx.Query(r.Context(), selectSQL, argsWithPage...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var c customerDTO
			var rawMedFlags []byte
			var pkgCount int
			if err := rows.Scan(
				&c.ID, &c.TenantID, &c.FullName, &c.Phone, &c.WAID,
				&c.Email, &c.SkinTypeNotes,
				&c.TCKimlikNo, &c.BirthDate, &c.Address, &c.Occupation, &c.HairType, &c.SkinConcern, &c.PreferredStaffName,
				&rawMedFlags, &c.MedicalAlert,
				&c.WhatsAppOptIn, &c.EmailOptIn,
				&c.NoShowCount, &c.IsBlacklisted, &c.BlacklistReason, &c.CreatedAt,
				&c.TotalSessions, &c.RemainingSessions, &c.CompletedSessions, &c.RemainingBalance,
				&c.OverdueCount, &c.DueTodayCount, &c.OverdueAmount, &c.MaxOverdueDays, &c.IsArchived, &pkgCount,
			); err != nil {
				return err
			}
			c.MedicalFlags = unmarshalMedicalFlags(rawMedFlags)
			if c.IsArchived {
				c.ArchivedPackageCount = pkgCount
			}
			if claims.Role == auth.RoleSpecialist {
				maskCustomerForSpecialist(&c)
				c.OverdueCount = 0
				c.DueTodayCount = 0
				c.OverdueAmount = 0
				c.MaxOverdueDays = 0
			}
			items = append(items, c)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list customers failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list customers")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
		"has_more": offset+len(items) < total,
	})
}

// GetCustomer fetches a single customer by ID within the authenticated tenant.
func (h *Handler) GetCustomer(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	var c customerDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var rawMedFlags []byte
		if err := tx.QueryRow(r.Context(), `
			SELECT c.id, c.tenant_id, c.full_name, c.phone, c.wa_id, c.email, c.skin_type_notes,
			       c.tc_kimlik_no, to_char(c.birth_date, 'YYYY-MM-DD'), c.address, c.occupation, c.hair_type, c.skin_concern, c.preferred_staff_name,
			       c.medical_flags, c.medical_alert,
			       c.whatsapp_opt_in, c.email_opt_in, c.no_show_count, c.is_blacklisted, c.blacklist_reason, c.created_at,
			       COALESCE(p.total_sessions, 0)::int,
			       COALESCE(p.remaining_sessions, 0)::int,
			       COALESCE(p.completed_sessions, 0)::int,
			       COALESCE(r.remaining_balance, 0)::float8
			FROM customers c
			LEFT JOIN (
				SELECT customer_id,
				       SUM(total_sessions) AS total_sessions,
				       SUM(remaining_sessions) AS remaining_sessions,
				       SUM(total_sessions - remaining_sessions) AS completed_sessions
				FROM packages
				WHERE tenant_id = $2 AND customer_id = $1 AND status NOT IN ('cancelled_settled', 'transferred')
				GROUP BY customer_id
			) p ON p.customer_id = c.id
			LEFT JOIN (
				SELECT customer_id,
				       SUM(GREATEST(total_amount - (paid_amount - refunded_amount), 0)) AS remaining_balance
				FROM receivables
				WHERE tenant_id = $2 AND customer_id = $1 AND status IN ('open', 'partial')
				GROUP BY customer_id
			) r ON r.customer_id = c.id
			WHERE c.id = $1 AND c.tenant_id = $2
		`, id, claims.TenantID).Scan(
			&c.ID, &c.TenantID, &c.FullName, &c.Phone, &c.WAID,
			&c.Email, &c.SkinTypeNotes,
			&c.TCKimlikNo, &c.BirthDate, &c.Address, &c.Occupation, &c.HairType, &c.SkinConcern, &c.PreferredStaffName,
			&rawMedFlags, &c.MedicalAlert,
			&c.WhatsAppOptIn, &c.EmailOptIn,
			&c.NoShowCount, &c.IsBlacklisted, &c.BlacklistReason, &c.CreatedAt,
			&c.TotalSessions, &c.RemainingSessions, &c.CompletedSessions, &c.RemainingBalance,
		); err != nil {
			return err
		}
		c.MedicalFlags = unmarshalMedicalFlags(rawMedFlags)
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		h.logger.Error("get customer failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to get customer")
		return
	}

	if claims.Role == auth.RoleSpecialist {
		maskCustomerForSpecialist(&c)
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// UpdateCustomer handles PATCH /api/v1/customers/{id}.
func (h *Handler) UpdateCustomer(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	var req updateCustomerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated customerDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var cur customerDTO
		var rawMedFlags []byte
		if err := tx.QueryRow(r.Context(), `
			SELECT id, tenant_id, full_name, phone, wa_id, email, skin_type_notes,
			       tc_kimlik_no, to_char(birth_date, 'YYYY-MM-DD'), address, occupation, hair_type, skin_concern, preferred_staff_name,
			       medical_flags, medical_alert,
			       whatsapp_opt_in, email_opt_in, no_show_count, is_blacklisted, blacklist_reason, created_at
			FROM customers
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, id, claims.TenantID).Scan(
			&cur.ID, &cur.TenantID, &cur.FullName, &cur.Phone, &cur.WAID, &cur.Email, &cur.SkinTypeNotes,
			&cur.TCKimlikNo, &cur.BirthDate, &cur.Address, &cur.Occupation, &cur.HairType, &cur.SkinConcern, &cur.PreferredStaffName,
			&rawMedFlags, &cur.MedicalAlert,
			&cur.WhatsAppOptIn, &cur.EmailOptIn, &cur.NoShowCount, &cur.IsBlacklisted, &cur.BlacklistReason, &cur.CreatedAt,
		); err != nil {
			return err
		}
		cur.MedicalFlags = unmarshalMedicalFlags(rawMedFlags)

		if req.FullName != nil {
			v := strings.TrimSpace(*req.FullName)
			if v == "" {
				return errors.New("validation:ad soyad boş olamaz")
			}
			cur.FullName = v
		}
		if req.Phone != nil {
			v := strings.TrimSpace(*req.Phone)
			if !e164Regex.MatchString(v) {
				return errors.New("validation:geçerli bir E.164 telefon numarası giriniz")
			}
			cur.Phone = v
		}
		if req.Email != nil {
			v := strings.ToLower(strings.TrimSpace(*req.Email))
			if v == "" {
				cur.Email = nil
			} else {
				if strings.ContainsAny(v, "\r\n<>") {
					return errors.New("validation:geçersiz e-posta adresi")
				}
				parsed, err := mail.ParseAddress(v)
				if err != nil || parsed.Address != v || !strings.Contains(v, "@") {
					return errors.New("validation:geçersiz e-posta adresi")
				}
				cur.Email = &v
			}
		}
		if req.SkinTypeNotes != nil {
			cur.SkinTypeNotes = strings.TrimSpace(*req.SkinTypeNotes)
		}
		if req.TCKimlikNo != nil {
			cleanTC, tcErr := normalizeAndValidateTCKimlikNo(*req.TCKimlikNo)
			if tcErr != nil {
				return errors.New("validation:" + tcErr.Error())
			}
			cur.TCKimlikNo = cleanTC
		}
		if req.BirthDate != nil {
			v := strings.TrimSpace(*req.BirthDate)
			if v == "" {
				cur.BirthDate = nil
			} else {
				parsed, err := time.Parse("2006-01-02", v)
				if err != nil {
					return errors.New("validation:doğum tarihi YYYY-MM-DD formatında olmalıdır")
				}
				formatted := parsed.Format("2006-01-02")
				cur.BirthDate = &formatted
			}
		}
		if req.Address != nil {
			cur.Address = strings.TrimSpace(*req.Address)
		}
		if req.Occupation != nil {
			cur.Occupation = strings.TrimSpace(*req.Occupation)
		}
		if req.HairType != nil {
			cur.HairType = strings.TrimSpace(*req.HairType)
		}
		if req.SkinConcern != nil {
			cur.SkinConcern = strings.TrimSpace(*req.SkinConcern)
		}
		if req.PreferredStaffName != nil {
			cur.PreferredStaffName = strings.TrimSpace(*req.PreferredStaffName)
		}
		if req.HasMedicalFlags || req.MedicalFlags != nil {
			cur.MedicalFlags = normalizeMedicalFlags(req.MedicalFlags)
		}
		if req.MedicalAlert != nil {
			cur.MedicalAlert = strings.TrimSpace(*req.MedicalAlert)
		}

		if _, err := tx.Exec(r.Context(), `
			UPDATE customers
			SET full_name = $1,
			    phone = $2,
			    email = $3,
			    skin_type_notes = $4,
			    tc_kimlik_no = $5,
			    birth_date = $6::date,
			    address = $7,
			    occupation = $8,
			    hair_type = $9,
			    skin_concern = $10,
			    preferred_staff_name = $11,
			    medical_flags = $12::jsonb,
			    medical_alert = $13
			WHERE id = $14 AND tenant_id = $15
		`, cur.FullName, cur.Phone, cur.Email, cur.SkinTypeNotes,
			cur.TCKimlikNo, cur.BirthDate, cur.Address, cur.Occupation, cur.HairType, cur.SkinConcern, cur.PreferredStaffName,
			marshalMedicalFlags(cur.MedicalFlags), cur.MedicalAlert,
			id, claims.TenantID,
		); err != nil {
			return err
		}

		updated = cur
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu telefon numarası başka bir müşteride kayıtlı")
			return
		}
		h.logger.Error("update customer failed", "tenant_id", claims.TenantID, "customer_id", id, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to update customer")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

// normalizeAndValidateTCKimlikNo strips whitespace/dashes and checks that any non-empty
// Turkish T.C. Kimlik No / YKN is an 11-digit number not starting with 0.
func normalizeAndValidateTCKimlikNo(raw string) (string, error) {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r == ' ' || r == '-' {
			continue
		}
		if r < '0' || r > '9' {
			return "", errors.New("T.C. Kimlik No yalnızca rakamlardan oluşmalıdır")
		}
		b.WriteRune(r)
	}
	clean := b.String()
	if clean == "" {
		return "", nil
	}
	if len(clean) != 11 || clean[0] == '0' {
		return "", errors.New("T.C. Kimlik No 11 haneli rakam olmalıdır (0 ile başlayamaz)")
	}
	return clean, nil
}

// maskCustomerForSpecialist redacts contact PII and financial debt balance for
// specialist accounts while preserving clinical fields (full_name, skin_type_notes, hair_type, skin_concern, sessions).
func maskCustomerForSpecialist(c *customerDTO) {
	c.Phone = maskPhone(c.Phone)
	c.Email = nil
	c.WAID = nil
	c.TCKimlikNo = ""
	c.BirthDate = nil
	c.Address = ""
	c.Occupation = ""
	c.RemainingBalance = 0
}

func maskPhone(phone string) string {
	trimmed := strings.TrimSpace(phone)
	if len(trimmed) <= 2 {
		return "***"
	}
	return "*** ***" + trimmed[len(trimmed)-2:]
}

// ============================================================================
// Services
// ============================================================================

type createServiceRequest struct {
	Name                    string      `json:"name"`
	Category                string      `json:"category,omitempty"`
	SubTypes                []string    `json:"sub_types,omitempty"`
	SupportsZones           *bool       `json:"supports_zones,omitempty"`
	PricingMode             string      `json:"pricing_mode,omitempty"` // fixed | per_minute
	DurationMin             int         `json:"duration_min"`
	BufferMin               int         `json:"buffer_min"`
	Price                   float64     `json:"price"`
	ControlSessionEnabled   bool        `json:"control_session_enabled"`
	ControlMinDays          *int        `json:"control_min_days,omitempty"`
	ControlMaxDays          *int        `json:"control_max_days,omitempty"`
	RecommendedIntervalDays int         `json:"recommended_interval_days"`
	AllowedResourceIDs      []uuid.UUID `json:"allowed_resource_ids,omitempty"`
}

type updateServiceRequest struct {
	Name          *string  `json:"name,omitempty"`
	Category      *string  `json:"category,omitempty"`
	SupportsZones *bool    `json:"supports_zones,omitempty"`
	SubTypes      []string `json:"sub_types,omitempty"`
	HasSubTypes   bool     `json:"has_sub_types,omitempty"`
}

type serviceDTO struct {
	ID                      uuid.UUID   `json:"id"`
	TenantID                uuid.UUID   `json:"tenant_id"`
	Name                    string      `json:"name"`
	Category                string      `json:"category"`
	SubTypes                []string    `json:"sub_types"`
	SupportsZones           bool        `json:"supports_zones"`
	PricingMode             string      `json:"pricing_mode"`
	DurationMin             int         `json:"duration_min"`
	BufferMin               int         `json:"buffer_min"`
	Price                   float64     `json:"price"`
	ControlSessionEnabled   bool        `json:"control_session_enabled"`
	ControlMinDays          int         `json:"control_min_days"`
	ControlMaxDays          int         `json:"control_max_days"`
	RecommendedIntervalDays int         `json:"recommended_interval_days"`
	AllowedResourceIDs      []uuid.UUID `json:"allowed_resource_ids"`
}

// CreateService adds a service (e.g., Alexandrite Lazer, Hydrafacial, G5 Masajı) with category,
// zone support, fixed/per-minute pricing, duration, buffer time, and repeat/control rules.
func (h *Handler) CreateService(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createServiceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Category = strings.ToLower(strings.TrimSpace(req.Category))
	if req.Category == "" {
		req.Category = "laser_epilation"
	}
	if !ValidServiceCategories[req.Category] {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "invalid service category")
		return
	}
	req.PricingMode = strings.ToLower(strings.TrimSpace(req.PricingMode))
	if req.PricingMode == "" {
		req.PricingMode = "fixed"
	}
	if req.PricingMode != "fixed" && req.PricingMode != "per_minute" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "pricing_mode must be 'fixed' or 'per_minute'")
		return
	}
	supportsZones := req.Category == "laser_epilation"
	if req.SupportsZones != nil {
		supportsZones = *req.SupportsZones
	}

	minDays := 15
	maxDays := 20
	if req.ControlMinDays != nil {
		minDays = *req.ControlMinDays
	}
	if req.ControlMaxDays != nil {
		maxDays = *req.ControlMaxDays
	}
	if req.Name == "" || req.DurationMin <= 0 || req.BufferMin < 0 || req.Price < 0 || minDays < 0 || maxDays < minDays || req.RecommendedIntervalDays < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "name, duration_min > 0, buffer_min >= 0, price >= 0, and valid control/interval days are required")
		return
	}

	var s serviceDTO
	s.AllowedResourceIDs = make([]uuid.UUID, 0)
	subTypesJSON := marshalZoneNames(req.SubTypes)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var rawSubTypes []byte
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO services (
				tenant_id, name, category, sub_types, supports_zones, pricing_mode,
				duration_min, buffer_min, price,
				control_session_enabled, control_min_days, control_max_days, recommended_interval_days
			)
			VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			RETURNING id, tenant_id, name, category, sub_types, supports_zones, pricing_mode,
			          duration_min, buffer_min, price::float8,
			          control_session_enabled, control_min_days, control_max_days, recommended_interval_days
		`, claims.TenantID, req.Name, req.Category, subTypesJSON, supportsZones, req.PricingMode,
			req.DurationMin, req.BufferMin, req.Price,
			req.ControlSessionEnabled, minDays, maxDays, req.RecommendedIntervalDays,
		).Scan(
			&s.ID, &s.TenantID, &s.Name, &s.Category, &rawSubTypes, &s.SupportsZones, &s.PricingMode,
			&s.DurationMin, &s.BufferMin, &s.Price,
			&s.ControlSessionEnabled, &s.ControlMinDays, &s.ControlMaxDays, &s.RecommendedIntervalDays,
		); err != nil {
			return err
		}
		s.SubTypes = unmarshalZoneNames(rawSubTypes)
		if len(req.AllowedResourceIDs) > 0 {
			for _, rid := range dedupUUIDs(req.AllowedResourceIDs) {
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO service_resources (tenant_id, service_id, resource_id)
					SELECT $1, $2, r.id FROM staff_or_rooms r
					WHERE r.id = $3 AND r.tenant_id = $1
					ON CONFLICT DO NOTHING
				`, claims.TenantID, s.ID, rid); err != nil {
					return err
				}
			}
			s.AllowedResourceIDs = dedupUUIDs(req.AllowedResourceIDs)
		}
		return nil
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "service name already exists")
			return
		}
		h.logger.Error("create service failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create service")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, s)
}

// UpdateService handles PATCH /api/v1/services/{id} to update a service's name, category, or sub_types.
func (h *Handler) UpdateService(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	svcID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid service id")
		return
	}
	var req updateServiceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var s serviceDTO
	s.AllowedResourceIDs = make([]uuid.UUID, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var rawSub []byte
		if err := tx.QueryRow(r.Context(), `
			SELECT id, tenant_id, name, category, sub_types, supports_zones, pricing_mode,
			       duration_min, buffer_min, price::float8,
			       control_session_enabled, control_min_days, control_max_days, recommended_interval_days
			FROM services
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, svcID, claims.TenantID).Scan(
			&s.ID, &s.TenantID, &s.Name, &s.Category, &rawSub, &s.SupportsZones, &s.PricingMode,
			&s.DurationMin, &s.BufferMin, &s.Price,
			&s.ControlSessionEnabled, &s.ControlMinDays, &s.ControlMaxDays, &s.RecommendedIntervalDays,
		); err != nil {
			return err
		}
		s.SubTypes = unmarshalZoneNames(rawSub)

		if req.Name != nil {
			v := strings.TrimSpace(*req.Name)
			if v == "" {
				return errors.New("validation:hizmet adı boş olamaz")
			}
			s.Name = v
		}
		if req.Category != nil {
			v := strings.ToLower(strings.TrimSpace(*req.Category))
			if !ValidServiceCategories[v] {
				return errors.New("validation:geçersiz kategori")
			}
			s.Category = v
		}
		if req.SupportsZones != nil {
			s.SupportsZones = *req.SupportsZones
		}
		if req.HasSubTypes || req.SubTypes != nil {
			s.SubTypes = normalizeZoneNames(req.SubTypes)
		}

		subJSON := marshalZoneNames(s.SubTypes)
		_, err := tx.Exec(r.Context(), `
			UPDATE services
			SET name = $1, category = $2, supports_zones = $3, sub_types = $4::jsonb
			WHERE id = $5 AND tenant_id = $6
		`, s.Name, s.Category, s.SupportsZones, subJSON, svcID, claims.TenantID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "hizmet bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu isimde bir hizmet zaten kayıtlı")
			return
		}
		h.logger.Error("update service failed", "tenant_id", claims.TenantID, "service_id", svcID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "hizmet güncellenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

// ListServices lists all services for the authenticated tenant.
func (h *Handler) ListServices(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]serviceDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, name, category, sub_types, supports_zones, pricing_mode,
			       duration_min, buffer_min, price::float8,
			       control_session_enabled, control_min_days, control_max_days, recommended_interval_days
			FROM services
			WHERE tenant_id = $1
			ORDER BY category ASC, name ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s serviceDTO
			var rawSub []byte
			if err := rows.Scan(
				&s.ID, &s.TenantID, &s.Name, &s.Category, &rawSub, &s.SupportsZones, &s.PricingMode,
				&s.DurationMin, &s.BufferMin, &s.Price,
				&s.ControlSessionEnabled, &s.ControlMinDays, &s.ControlMaxDays, &s.RecommendedIntervalDays,
			); err != nil {
				return err
			}
			s.SubTypes = unmarshalZoneNames(rawSub)
			s.AllowedResourceIDs = make([]uuid.UUID, 0)
			items = append(items, s)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()

		// Batch-load service <-> resource eligibility bindings (single query, zero N+1).
		if len(items) > 0 {
			srRows, err := tx.Query(r.Context(), `
				SELECT service_id, resource_id
				FROM service_resources
				WHERE tenant_id = $1
			`, claims.TenantID)
			if err != nil {
				return err
			}
			bySvc := make(map[uuid.UUID][]uuid.UUID)
			for srRows.Next() {
				var sid, rid uuid.UUID
				if err := srRows.Scan(&sid, &rid); err != nil {
					srRows.Close()
					return err
				}
				bySvc[sid] = append(bySvc[sid], rid)
			}
			srRows.Close()
			if err := srRows.Err(); err != nil {
				return err
			}
			for i := range items {
				if rids := bySvc[items[i].ID]; len(rids) > 0 {
					items[i].AllowedResourceIDs = rids
				}
			}
		}
		return nil
	})
	if err != nil {
		h.logger.Error("list services failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list services")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type updateServiceResourcesRequest struct {
	AllowedResourceIDs []uuid.UUID `json:"allowed_resource_ids"`
}

// UpdateServiceResources handles PUT /api/v1/services/{id}/resources (salon_owner only)
// to assign or clear eligible devices, rooms, and specialists for a service.
func (h *Handler) UpdateServiceResources(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	svcID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid service id")
		return
	}
	var req updateServiceResourcesRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	saved := make([]uuid.UUID, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM services WHERE id = $1 AND tenant_id = $2)`, svcID, claims.TenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM service_resources WHERE tenant_id = $1 AND service_id = $2`, claims.TenantID, svcID); err != nil {
			return err
		}
		for _, rid := range dedupUUIDs(req.AllowedResourceIDs) {
			tag, err := tx.Exec(r.Context(), `
				INSERT INTO service_resources (tenant_id, service_id, resource_id)
				SELECT $1, $2, r.id FROM staff_or_rooms r
				WHERE r.id = $3 AND r.tenant_id = $1
				ON CONFLICT DO NOTHING
			`, claims.TenantID, svcID, rid)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				saved = append(saved, rid)
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "service not found")
			return
		}
		h.logger.Error("update service resources failed", "tenant_id", claims.TenantID, "service_id", svcID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to update service resources")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"service_id": svcID, "allowed_resource_ids": saved})
}

func dedupUUIDs(raw []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(raw))
	out := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// ============================================================================
// Staff / Devices / Rooms (Bookable Resources)
// ============================================================================

type createResourceRequest struct {
	Name   string     `json:"name"`
	Role   string     `json:"role"` // specialist, device, room
	UserID *uuid.UUID `json:"user_id,omitempty"`
}

type resourceDTO struct {
	ID       uuid.UUID  `json:"id"`
	TenantID uuid.UUID  `json:"tenant_id"`
	Name     string     `json:"name"`
	Role     string     `json:"role"`
	UserID   *uuid.UUID `json:"user_id,omitempty"`
}

// CreateResource creates a bookable specialist, laser device, or treatment room.
func (h *Handler) CreateResource(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createResourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Name == "" || (req.Role != "specialist" && req.Role != "device" && req.Role != "room") {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "name and role (specialist|device|room) are required")
		return
	}
	if req.UserID != nil && req.Role != "specialist" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "user_id can only be linked to specialist resources")
		return
	}

	var (
		res             resourceDTO
		errUserNotFound = errors.New("linked user not found in tenant")
	)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		if req.UserID != nil {
			var exists bool
			if err := tx.QueryRow(r.Context(), `
				SELECT EXISTS(SELECT 1 FROM users WHERE id = $1 AND tenant_id = $2)
			`, *req.UserID, claims.TenantID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return errUserNotFound
			}
		}
		return tx.QueryRow(r.Context(), `
			INSERT INTO staff_or_rooms (tenant_id, name, role, user_id)
			VALUES ($1, $2, $3, $4)
			RETURNING id, tenant_id, name, role, user_id
		`, claims.TenantID, req.Name, req.Role, req.UserID).Scan(&res.ID, &res.TenantID, &res.Name, &res.Role, &res.UserID)
	})
	if err != nil {
		if errors.Is(err, errUserNotFound) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_reference", err.Error())
			return
		}
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "resource name or linked user already exists")
			return
		}
		h.logger.Error("create resource failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create resource")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, res)
}

// ListResources returns all bookable specialists, devices, and rooms for the tenant.
func (h *Handler) ListResources(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]resourceDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, name, role, user_id
			FROM staff_or_rooms
			WHERE tenant_id = $1
			ORDER BY role ASC, name ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var res resourceDTO
			if err := rows.Scan(&res.ID, &res.TenantID, &res.Name, &res.Role, &res.UserID); err != nil {
				return err
			}
			items = append(items, res)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list resources failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list resources")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ============================================================================
// Packages (Multi-Session Epilation Packages)
// ============================================================================

type createPackageRequest struct {
	CustomerID        uuid.UUID  `json:"customer_id"`
	ServiceID         uuid.UUID  `json:"service_id"`
	SubType           string     `json:"sub_type,omitempty"`
	BundleID          *uuid.UUID `json:"bundle_id,omitempty"`
	TotalSessions     int        `json:"total_sessions"`
	PackagePrice      *float64   `json:"package_price,omitempty"`
	ZoneNames         []string   `json:"zone_names,omitempty"`
	AssignedStaffName string     `json:"assigned_staff_name,omitempty"`
}

type packageDTO struct {
	ID                       uuid.UUID  `json:"id"`
	TenantID                 uuid.UUID  `json:"tenant_id"`
	CustomerID               uuid.UUID  `json:"customer_id"`
	ServiceID                uuid.UUID  `json:"service_id"`
	SubType                  string     `json:"sub_type,omitempty"`
	BundleID                 *uuid.UUID `json:"bundle_id,omitempty"`
	TotalSessions            int        `json:"total_sessions"`
	RemainingSessions        int        `json:"remaining_sessions"`
	PackagePrice             float64    `json:"package_price"`
	UnitListPriceSnapshot    float64    `json:"unit_list_price_snapshot"`
	Status                   string     `json:"status"`
	ZoneNames                []string   `json:"zone_names"`
	AssignedStaffName        string     `json:"assigned_staff_name,omitempty"`
	NextSessionStaffName     string     `json:"next_session_staff_name,omitempty"`
	NextSessionDate          *string    `json:"next_session_date,omitempty"`
	NextSessionTime          string     `json:"next_session_time,omitempty"`
	NextSessionNote          string     `json:"next_session_note,omitempty"`
	FrozenAt                 *time.Time `json:"frozen_at,omitempty"`
	FrozenUntil              *string    `json:"frozen_until,omitempty"`
	FreezeReason             string     `json:"freeze_reason,omitempty"`
	ExpiresAt                *string    `json:"expires_at,omitempty"`
	TransferredFromPackageID *uuid.UUID `json:"transferred_from_package_id,omitempty"`
	LastSessionAt            *time.Time `json:"last_session_at,omitempty"`
	LastDeviceName           string     `json:"last_device_name,omitempty"`
	LastEnergyJoule          string     `json:"last_energy_joule,omitempty"`
	LastPulseMS              string     `json:"last_pulse_ms,omitempty"`
	LastSpotMM               string     `json:"last_spot_mm,omitempty"`
	CreatedAt                time.Time  `json:"created_at"`
}

// CreatePackage assigns a new multi-session treatment package to a customer.
func (h *Handler) CreatePackage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createPackageRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.CustomerID == uuid.Nil || req.ServiceID == uuid.Nil || req.TotalSessions <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "customer_id, service_id, and total_sessions > 0 are required")
		return
	}

	var pkg packageDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var listPrice float64
		if err := tx.QueryRow(r.Context(), `
			SELECT price::float8 FROM services WHERE id = $1 AND tenant_id = $2
		`, req.ServiceID, claims.TenantID).Scan(&listPrice); err != nil {
			return err
		}
		pkgPrice := listPrice * float64(req.TotalSessions)
		if req.PackagePrice != nil && *req.PackagePrice >= 0 {
			pkgPrice = *req.PackagePrice
		}
		zonesJSON := marshalZoneNames(req.ZoneNames)
		subType := strings.TrimSpace(req.SubType)
		assignedStaff := strings.TrimSpace(req.AssignedStaffName)
		var rawZones []byte
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO packages (tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions, package_price, unit_list_price_snapshot, status, zone_names, assigned_staff_name)
			VALUES ($1, $2, $3, $4, $5, $6, $6, $7, $8, 'active', $9::jsonb, $10)
			RETURNING id, tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, created_at
		`, claims.TenantID, req.CustomerID, req.ServiceID, subType, req.BundleID, req.TotalSessions, pkgPrice, listPrice, zonesJSON, assignedStaff).Scan(
			&pkg.ID, &pkg.TenantID, &pkg.CustomerID, &pkg.ServiceID, &pkg.SubType, &pkg.BundleID,
			&pkg.TotalSessions, &pkg.RemainingSessions,
			&pkg.PackagePrice, &pkg.UnitListPriceSnapshot, &pkg.Status, &rawZones, &pkg.AssignedStaffName, &pkg.CreatedAt,
		); err != nil {
			return err
		}
		pkg.ZoneNames = unmarshalZoneNames(rawZones)
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || database.IsPgErrorCode(err, "23503") {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_reference", "customer_id or service_id not found in tenant")
			return
		}
		h.logger.Error("create package failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to create package")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, pkg)
}

// ListPackages lists treatment packages for the tenant (optionally filtered by customer_id) with pagination.
func (h *Handler) ListPackages(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var customerFilter *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("customer_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_customer_id", "invalid customer_id query parameter")
			return
		}
		customerFilter = &parsed
	}
	limit, offset := parsePagination(r, 200, 5000)

	items := make([]packageDTO, 0)
	var total int
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			rows pgx.Rows
			err  error
		)
		if customerFilter != nil {
			if err := tx.QueryRow(r.Context(), `
				SELECT COUNT(*)::int FROM packages WHERE tenant_id = $1 AND customer_id = $2
			`, claims.TenantID, *customerFilter).Scan(&total); err != nil {
				return err
			}
			rows, err = tx.Query(r.Context(), `
				SELECT p.id, p.tenant_id, p.customer_id, p.service_id, p.sub_type, p.bundle_id, p.total_sessions, p.remaining_sessions,
				       p.package_price::float8, p.unit_list_price_snapshot::float8, p.status, p.zone_names, p.assigned_staff_name, p.next_session_staff_name,
				       to_char(p.next_session_date, 'YYYY-MM-DD'), p.next_session_time, p.next_session_note,
				       p.frozen_at, to_char(p.frozen_until, 'YYYY-MM-DD'), p.freeze_reason,
				       to_char(p.expires_at, 'YYYY-MM-DD'), p.transferred_from_package_id,
				       ls.created_at,
				       COALESCE(BTRIM(ls.metadata->>'device_name'), ''),
				       COALESCE(BTRIM(ls.metadata->>'energy_joule'), ''),
				       COALESCE(BTRIM(ls.metadata->>'pulse_ms'), ''),
				       COALESCE(BTRIM(ls.metadata->>'spot_mm'), ''),
				       p.created_at
				FROM packages p
				LEFT JOIN LATERAL (
					SELECT pe.created_at, pe.metadata
					FROM package_events pe
					WHERE pe.tenant_id = $1 AND pe.package_id = p.id AND pe.event_type = 'session_used'
					ORDER BY pe.created_at DESC
					LIMIT 1
				) ls ON TRUE
				WHERE p.tenant_id = $1 AND p.customer_id = $2
				ORDER BY p.created_at DESC
				LIMIT $3 OFFSET $4
			`, claims.TenantID, *customerFilter, limit, offset)
		} else {
			if err := tx.QueryRow(r.Context(), `
				SELECT COUNT(*)::int FROM packages WHERE tenant_id = $1
			`, claims.TenantID).Scan(&total); err != nil {
				return err
			}
			rows, err = tx.Query(r.Context(), `
				SELECT p.id, p.tenant_id, p.customer_id, p.service_id, p.sub_type, p.bundle_id, p.total_sessions, p.remaining_sessions,
				       p.package_price::float8, p.unit_list_price_snapshot::float8, p.status, p.zone_names, p.assigned_staff_name, p.next_session_staff_name,
				       to_char(p.next_session_date, 'YYYY-MM-DD'), p.next_session_time, p.next_session_note,
				       p.frozen_at, to_char(p.frozen_until, 'YYYY-MM-DD'), p.freeze_reason,
				       to_char(p.expires_at, 'YYYY-MM-DD'), p.transferred_from_package_id,
				       ls.created_at,
				       COALESCE(BTRIM(ls.metadata->>'device_name'), ''),
				       COALESCE(BTRIM(ls.metadata->>'energy_joule'), ''),
				       COALESCE(BTRIM(ls.metadata->>'pulse_ms'), ''),
				       COALESCE(BTRIM(ls.metadata->>'spot_mm'), ''),
				       p.created_at
				FROM packages p
				LEFT JOIN LATERAL (
					SELECT pe.created_at, pe.metadata
					FROM package_events pe
					WHERE pe.tenant_id = $1 AND pe.package_id = p.id AND pe.event_type = 'session_used'
					ORDER BY pe.created_at DESC
					LIMIT 1
				) ls ON TRUE
				WHERE p.tenant_id = $1
				ORDER BY p.created_at DESC
				LIMIT $2 OFFSET $3
			`, claims.TenantID, limit, offset)
		}
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var p packageDTO
			var rawZones []byte
			if err := rows.Scan(
				&p.ID, &p.TenantID, &p.CustomerID, &p.ServiceID, &p.SubType, &p.BundleID,
				&p.TotalSessions, &p.RemainingSessions,
				&p.PackagePrice, &p.UnitListPriceSnapshot, &p.Status, &rawZones, &p.AssignedStaffName, &p.NextSessionStaffName,
				&p.NextSessionDate, &p.NextSessionTime, &p.NextSessionNote,
				&p.FrozenAt, &p.FrozenUntil, &p.FreezeReason,
				&p.ExpiresAt, &p.TransferredFromPackageID,
				&p.LastSessionAt, &p.LastDeviceName, &p.LastEnergyJoule, &p.LastPulseMS, &p.LastSpotMM,
				&p.CreatedAt,
			); err != nil {
				return err
			}
			p.ZoneNames = unmarshalZoneNames(rawZones)
			items = append(items, p)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list packages failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list packages")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
		"has_more": offset+len(items) < total,
	})
}

// ============================================================================
// Tenant-Scoped Delete Operations (RLS-Enforced)
// ============================================================================

func (h *Handler) deleteEntity(w http.ResponseWriter, r *http.Request, query, entityName, fkConflictMsg string) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid "+entityName+" id")
		return
	}

	var rowsAffected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), query, id, claims.TenantID)
		if err != nil {
			return err
		}
		rowsAffected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23503") {
			httpx.WriteError(w, http.StatusConflict, "in_use", fkConflictMsg)
			return
		}
		h.logger.Error("delete "+entityName+" failed", "tenant_id", claims.TenantID, "id", id, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to delete "+entityName)
		return
	}
	if rowsAffected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", entityName+" not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

// DeleteCustomer handles DELETE /api/v1/customers/{id}.
// Removes the customer along with all dependent packages, installments, payments,
// appointments, forms, and consents inside a tenant-scoped transaction.
func (h *Handler) DeleteCustomer(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		stmts := []string{
			`DELETE FROM payment_transactions WHERE customer_id = $1 AND tenant_id = $2`,
			`DELETE FROM receivables WHERE customer_id = $1 AND tenant_id = $2`,
			`DELETE FROM appointments WHERE customer_id = $1 AND tenant_id = $2`,
			`DELETE FROM packages WHERE customer_id = $1 AND tenant_id = $2`,
		}
		for _, q := range stmts {
			if _, err := tx.Exec(r.Context(), q, custID, claims.TenantID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(r.Context(), `DELETE FROM customers WHERE id = $1 AND tenant_id = $2`, custID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("delete customer failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to delete customer")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": custID})
}

// DeleteService handles DELETE /api/v1/services/{id}.
// Removes the service and any dependent packages/appointments cleanly within the tenant.
func (h *Handler) DeleteService(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	svcID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid service id")
		return
	}

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		stmts := []string{
			`DELETE FROM payment_transactions WHERE tenant_id = $2 AND receivable_id IN (
				SELECT r.id FROM receivables r
				LEFT JOIN packages p ON p.id = r.package_id
				LEFT JOIN appointments a ON a.id = r.appointment_id
				WHERE r.tenant_id = $2 AND (p.service_id = $1 OR a.service_id = $1)
			)`,
			`DELETE FROM receivables WHERE tenant_id = $2 AND (
				package_id IN (SELECT id FROM packages WHERE service_id = $1 AND tenant_id = $2)
				OR appointment_id IN (SELECT id FROM appointments WHERE service_id = $1 AND tenant_id = $2)
			)`,
			`DELETE FROM appointments WHERE service_id = $1 AND tenant_id = $2`,
			`DELETE FROM packages WHERE service_id = $1 AND tenant_id = $2`,
		}
		for _, q := range stmts {
			if _, err := tx.Exec(r.Context(), q, svcID, claims.TenantID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(r.Context(), `DELETE FROM services WHERE id = $1 AND tenant_id = $2`, svcID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("delete service failed", "tenant_id", claims.TenantID, "service_id", svcID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to delete service")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "service not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": svcID})
}

// DeleteResource handles DELETE /api/v1/resources/{id}.
func (h *Handler) DeleteResource(w http.ResponseWriter, r *http.Request) {
	h.deleteEntity(
		w, r,
		`DELETE FROM staff_or_rooms WHERE id = $1 AND tenant_id = $2`,
		"resource",
		"Bu kaynağa (uzman/cihaz/oda) bağlı randevu bulunduğu için silinemez; önce bağlı randevuları silin.",
	)
}

// DeletePackage handles DELETE /api/v1/packages/{id}.
// Completely deletes the package along with its linked receivables, installments,
// payment transactions, and session events within the authenticated tenant.
func (h *Handler) DeletePackage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var bundleID *uuid.UUID
		var custID uuid.UUID
		if err := tx.QueryRow(r.Context(), `
			SELECT bundle_id, customer_id FROM packages WHERE id = $1 AND tenant_id = $2 FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&bundleID, &custID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}

		// If this package is part of a multi-service bundle and other sibling packages remain,
		// detach the shared receivable from pkgID (repoint to a remaining sibling) and rebalance its installments.
		var remainingSibling uuid.UUID
		if bundleID != nil {
			_ = tx.QueryRow(r.Context(), `
				SELECT id FROM packages
				WHERE tenant_id = $1 AND bundle_id = $2 AND id <> $3
				ORDER BY created_at ASC
				LIMIT 1
			`, claims.TenantID, *bundleID, pkgID).Scan(&remainingSibling)
		}

		if remainingSibling != uuid.Nil {
			if _, err := tx.Exec(r.Context(), `
				UPDATE receivables
				SET package_id = $1, updated_at = NOW()
				WHERE tenant_id = $2 AND (package_id = $3 OR bundle_id = $4)
			`, remainingSibling, claims.TenantID, pkgID, *bundleID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(r.Context(), `
				DELETE FROM payment_transactions
				WHERE tenant_id = $2
				  AND receivable_id IN (
					SELECT id FROM receivables
					WHERE tenant_id = $2 AND (package_id = $1 OR ($3::uuid IS NOT NULL AND bundle_id = $3))
				  )
			`, pkgID, claims.TenantID, bundleID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				DELETE FROM receivables
				WHERE tenant_id = $2 AND (package_id = $1 OR ($3::uuid IS NOT NULL AND bundle_id = $3))
			`, pkgID, claims.TenantID, bundleID); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(r.Context(), `
			DELETE FROM package_events
			WHERE package_id = $1 AND tenant_id = $2
		`, pkgID, claims.TenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `DELETE FROM packages WHERE id = $1 AND tenant_id = $2`, pkgID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()

		if remainingSibling != uuid.Nil && bundleID != nil {
			newDesc, newTotal, bErr := h.summarizeBundleTx(r.Context(), tx, claims.TenantID, *bundleID)
			if bErr != nil {
				return bErr
			}
			var recID uuid.UUID
			recErr := tx.QueryRow(r.Context(), `
				SELECT id
				FROM receivables
				WHERE tenant_id = $1 AND status <> 'cancelled'
				  AND (bundle_id = $2 OR package_id = $3)
				ORDER BY created_at DESC
				LIMIT 1
				FOR UPDATE
			`, claims.TenantID, *bundleID, remainingSibling).Scan(&recID)
			if recErr == nil {
				if err := h.rebalanceReceivableAfterChangeTx(
					r.Context(), tx, claims.TenantID, claims.UserID, custID,
					recID, bundleID, newDesc, newTotal, "Paketten hizmet çıkarılması iadesi",
					false, nil,
				); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		h.logger.Error("delete package failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to delete package")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "package not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": pkgID})
}

type updateBlacklistRequest struct {
	IsBlacklisted bool   `json:"is_blacklisted"`
	Reason        string `json:"reason"`
	ResetNoShow   bool   `json:"reset_no_show,omitempty"`
}

// UpdateCustomerBlacklist handles PATCH /api/v1/customers/{id}/blacklist.
func (h *Handler) UpdateCustomerBlacklist(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	var req updateBlacklistRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if !req.IsBlacklisted {
		reason = ""
	} else if reason == "" {
		reason = "Manuel kara liste uyarısı"
	}

	var out struct {
		ID              uuid.UUID `json:"id"`
		NoShowCount     int       `json:"no_show_count"`
		IsBlacklisted   bool      `json:"is_blacklisted"`
		BlacklistReason string    `json:"blacklist_reason"`
	}
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			UPDATE customers
			SET is_blacklisted = $1,
			    blacklist_reason = $2,
			    no_show_count = CASE WHEN $3 THEN 0 ELSE no_show_count END
			WHERE id = $4 AND tenant_id = $5
			RETURNING id, no_show_count, is_blacklisted, blacklist_reason
		`, req.IsBlacklisted, reason, req.ResetNoShow, custID, claims.TenantID).Scan(
			&out.ID, &out.NoShowCount, &out.IsBlacklisted, &out.BlacklistReason,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		h.logger.Error("update customer blacklist failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to update customer blacklist")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}
