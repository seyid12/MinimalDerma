package salon

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

const (
	maxSignatureDataURLLen = 220 * 1024 // ~165KB raw PNG
	maxFormPayloadBytes    = 256 * 1024
)

var validFormTypes = map[string]string{
	"installment_contract":   "Taksitli Hizmet Satış Sözleşmesi",
	"general_consent":        "Genel Uygulama Bilgilendirme ve Onam Formu",
	"skincare_risk_consent":  "Cilt Bakımı Riskleri ve İşlem Onayı",
	"epilation_risk_consent": "Epilasyon Riskleri ve İşlem Onayı",
	"pmu_consent":            "Kalıcı Makyaj Konsültasyon Muvafakat Formu",
	"skincare_tracking":      "Cilt Bakımı Seans Takip Formu",
	"laser_tracking":         "Lazer Epilasyon Seans Takip ve Memnuniyet Formu",
}

// IsValidFormType reports whether ft is a supported salon form type.
func IsValidFormType(ft string) bool {
	_, ok := validFormTypes[ft]
	return ok
}

// ValidateSignatureDataURL enforces that digital signatures are either empty or
// a bounded base64-encoded PNG data URL (preventing SVG/HTML XSS payloads).
func ValidateSignatureDataURL(sig string) error {
	sig = strings.TrimSpace(sig)
	if sig == "" {
		return nil
	}
	if len(sig) > maxSignatureDataURLLen {
		return errors.New("imza verisi çok büyük")
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(sig, prefix) {
		return errors.New("imza yalnızca PNG formatında olabilir")
	}
	raw, err := base64.StdEncoding.DecodeString(sig[len(prefix):])
	if err != nil || len(raw) < 8 {
		return errors.New("geçersiz imza verisi")
	}
	// Verify 8-byte PNG magic header.
	pngMagic := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	for i := 0; i < 8; i++ {
		if raw[i] != pngMagic[i] {
			return errors.New("geçersiz PNG imza başlığı")
		}
	}
	return nil
}

// ============================================================================
// Tenant Profile (Salon Header / Footer Branding on Printable Forms)
// ============================================================================

type tenantProfileDTO struct {
	TenantID    uuid.UUID `json:"tenant_id"`
	SalonName   string    `json:"salon_name"`
	DisplayName string    `json:"display_name"`
	Tagline     string    `json:"tagline"`
	Address     string    `json:"address"`
	Phone       string    `json:"phone"`
	IBAN        string    `json:"iban"`
	CourtCity   string    `json:"court_city"`
}

type upsertTenantProfileRequest struct {
	DisplayName string `json:"display_name"`
	Tagline     string `json:"tagline"`
	Address     string `json:"address"`
	Phone       string `json:"phone"`
	IBAN        string `json:"iban"`
	CourtCity   string `json:"court_city"`
}

// GetTenantProfile handles GET /api/v1/settings/profile.
func (h *Handler) GetTenantProfile(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	out := tenantProfileDTO{TenantID: claims.TenantID}
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			SELECT t.name,
			       COALESCE(p.display_name, ''),
			       COALESCE(p.tagline, ''),
			       COALESCE(p.address, ''),
			       COALESCE(p.phone, ''),
			       COALESCE(p.iban, ''),
			       COALESCE(p.court_city, '')
			FROM tenants t
			LEFT JOIN tenant_profiles p ON p.tenant_id = t.id
			WHERE t.id = $1
		`, claims.TenantID).Scan(
			&out.SalonName, &out.DisplayName, &out.Tagline,
			&out.Address, &out.Phone, &out.IBAN, &out.CourtCity,
		)
	})
	if err != nil {
		h.logger.Error("get tenant profile failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to fetch salon profile")
		return
	}
	if strings.TrimSpace(out.DisplayName) == "" {
		out.DisplayName = out.SalonName
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}

// UpsertTenantProfile handles PUT /api/v1/settings/profile (salon_owner only).
func (h *Handler) UpsertTenantProfile(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req upsertTenantProfileRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Tagline = strings.TrimSpace(req.Tagline)
	req.Address = strings.TrimSpace(req.Address)
	req.Phone = strings.TrimSpace(req.Phone)
	req.IBAN = strings.TrimSpace(req.IBAN)
	req.CourtCity = strings.TrimSpace(req.CourtCity)

	out := tenantProfileDTO{TenantID: claims.TenantID}
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_profiles (tenant_id, display_name, tagline, address, phone, iban, court_city, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
			ON CONFLICT (tenant_id) DO UPDATE
			SET display_name = EXCLUDED.display_name,
			    tagline      = EXCLUDED.tagline,
			    address      = EXCLUDED.address,
			    phone        = EXCLUDED.phone,
			    iban         = EXCLUDED.iban,
			    court_city   = EXCLUDED.court_city,
			    updated_at   = NOW()
		`, claims.TenantID, req.DisplayName, req.Tagline, req.Address, req.Phone, req.IBAN, req.CourtCity); err != nil {
			return err
		}

		return tx.QueryRow(r.Context(), `
			SELECT t.name, p.display_name, p.tagline, p.address, p.phone, p.iban, p.court_city
			FROM tenants t
			JOIN tenant_profiles p ON p.tenant_id = t.id
			WHERE t.id = $1
		`, claims.TenantID).Scan(
			&out.SalonName, &out.DisplayName, &out.Tagline,
			&out.Address, &out.Phone, &out.IBAN, &out.CourtCity,
		)
	})
	if err != nil {
		h.logger.Error("upsert tenant profile failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to save salon profile")
		return
	}
	if strings.TrimSpace(out.DisplayName) == "" {
		out.DisplayName = out.SalonName
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}

// ============================================================================
// Customer Forms (Contracts, Consents, and Session Tracking Sheets)
// ============================================================================

type customerFormDTO struct {
	ID                uuid.UUID       `json:"id"`
	CustomerID        uuid.UUID       `json:"customer_id"`
	FormType          string          `json:"form_type"`
	Title             string          `json:"title"`
	Status            string          `json:"status"`
	Payload           json.RawMessage `json:"payload"`
	HandwrittenAck    string          `json:"handwritten_ack"`
	CustomerSignature string          `json:"customer_signature"`
	StaffSignature    string          `json:"staff_signature"`
	SignedAt          *time.Time      `json:"signed_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

type saveCustomerFormRequest struct {
	FormType          string          `json:"form_type"`
	Title             string          `json:"title,omitempty"`
	Status            string          `json:"status,omitempty"` // draft | signed
	Payload           json.RawMessage `json:"payload"`
	HandwrittenAck    string          `json:"handwritten_ack,omitempty"`
	CustomerSignature string          `json:"customer_signature,omitempty"`
	StaffSignature    string          `json:"staff_signature,omitempty"`
}

func validateFormSaveRequest(req *saveCustomerFormRequest, requireFormType bool) error {
	req.FormType = strings.TrimSpace(req.FormType)
	if requireFormType || req.FormType != "" {
		if !IsValidFormType(req.FormType) {
			return errors.New("geçersiz form türü")
		}
	}
	req.Status = strings.TrimSpace(req.Status)
	if req.Status == "" {
		req.Status = "draft"
	}
	if req.Status != "draft" && req.Status != "signed" {
		return errors.New("status yalnızca draft veya signed olabilir")
	}
	if len(req.Payload) == 0 {
		req.Payload = json.RawMessage(`{}`)
	}
	if len(req.Payload) > maxFormPayloadBytes {
		return errors.New("form içeriği çok büyük")
	}
	var obj map[string]any
	if err := json.Unmarshal(req.Payload, &obj); err != nil || obj == nil {
		return errors.New("payload geçerli bir JSON nesnesi olmalıdır")
	}
	if err := ValidateSignatureDataURL(req.CustomerSignature); err != nil {
		return err
	}
	if err := ValidateSignatureDataURL(req.StaffSignature); err != nil {
		return err
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" && req.FormType != "" {
		req.Title = validFormTypes[req.FormType]
	}
	req.HandwrittenAck = strings.TrimSpace(req.HandwrittenAck)
	req.CustomerSignature = strings.TrimSpace(req.CustomerSignature)
	req.StaffSignature = strings.TrimSpace(req.StaffSignature)
	return nil
}

// ListCustomerForms handles GET /api/v1/customers/{id}/forms.
func (h *Handler) ListCustomerForms(w http.ResponseWriter, r *http.Request) {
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

	items := make([]customerFormDTO, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, customer_id, form_type, title, status, payload,
			       handwritten_ack, customer_signature, staff_signature,
			       signed_at, created_at, updated_at
			FROM customer_forms
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY updated_at DESC, created_at DESC
			LIMIT 100
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var f customerFormDTO
			if err := rows.Scan(
				&f.ID, &f.CustomerID, &f.FormType, &f.Title, &f.Status, &f.Payload,
				&f.HandwrittenAck, &f.CustomerSignature, &f.StaffSignature,
				&f.SignedAt, &f.CreatedAt, &f.UpdatedAt,
			); err != nil {
				return err
			}
			items = append(items, f)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list customer forms failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list customer forms")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateCustomerForm handles POST /api/v1/customers/{id}/forms.
func (h *Handler) CreateCustomerForm(w http.ResponseWriter, r *http.Request) {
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

	var req saveCustomerFormRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := validateFormSaveRequest(&req, true); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var signedAt *time.Time
	if req.Status == "signed" || req.CustomerSignature != "" {
		now := time.Now().UTC()
		signedAt = &now
		if req.CustomerSignature != "" {
			req.Status = "signed"
		}
	}

	var out customerFormDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM customers WHERE id = $1 AND tenant_id = $2)
		`, custID, claims.TenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}

		return tx.QueryRow(r.Context(), `
			INSERT INTO customer_forms (
				tenant_id, customer_id, form_type, title, status, payload,
				handwritten_ack, customer_signature, staff_signature, signed_at, created_by
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING id, customer_id, form_type, title, status, payload,
			          handwritten_ack, customer_signature, staff_signature,
			          signed_at, created_at, updated_at
		`, claims.TenantID, custID, req.FormType, req.Title, req.Status, []byte(req.Payload),
			req.HandwrittenAck, req.CustomerSignature, req.StaffSignature, signedAt, claims.UserID,
		).Scan(
			&out.ID, &out.CustomerID, &out.FormType, &out.Title, &out.Status, &out.Payload,
			&out.HandwrittenAck, &out.CustomerSignature, &out.StaffSignature,
			&out.SignedAt, &out.CreatedAt, &out.UpdatedAt,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		h.logger.Error("create customer form failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to save form")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, out)
}

// UpdateCustomerForm handles PUT /api/v1/customers/{id}/forms/{formId}.
func (h *Handler) UpdateCustomerForm(w http.ResponseWriter, r *http.Request) {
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
	formID, err := uuid.Parse(chi.URLParam(r, "formId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid form id")
		return
	}

	var req saveCustomerFormRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := validateFormSaveRequest(&req, false); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if req.CustomerSignature != "" {
		req.Status = "signed"
	}

	var out customerFormDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			UPDATE customer_forms
			SET title = CASE WHEN $1 <> '' THEN $1 ELSE title END,
			    status = $2,
			    payload = $3,
			    handwritten_ack = $4,
			    customer_signature = $5,
			    staff_signature = $6,
			    signed_at = CASE
			        WHEN $2 = 'signed' AND signed_at IS NULL THEN NOW()
			        ELSE signed_at
			    END,
			    updated_at = NOW()
			WHERE id = $7 AND customer_id = $8 AND tenant_id = $9
			RETURNING id, customer_id, form_type, title, status, payload,
			          handwritten_ack, customer_signature, staff_signature,
			          signed_at, created_at, updated_at
		`, req.Title, req.Status, []byte(req.Payload), req.HandwrittenAck,
			req.CustomerSignature, req.StaffSignature, formID, custID, claims.TenantID,
		).Scan(
			&out.ID, &out.CustomerID, &out.FormType, &out.Title, &out.Status, &out.Payload,
			&out.HandwrittenAck, &out.CustomerSignature, &out.StaffSignature,
			&out.SignedAt, &out.CreatedAt, &out.UpdatedAt,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "form not found")
			return
		}
		h.logger.Error("update customer form failed", "tenant_id", claims.TenantID, "form_id", formID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to update form")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}

// DeleteCustomerForm handles DELETE /api/v1/customers/{id}/forms/{formId}.
func (h *Handler) DeleteCustomerForm(w http.ResponseWriter, r *http.Request) {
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
	formID, err := uuid.Parse(chi.URLParam(r, "formId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid form id")
		return
	}

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			DELETE FROM customer_forms
			WHERE id = $1 AND customer_id = $2 AND tenant_id = $3
		`, formID, custID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("delete customer form failed", "tenant_id", claims.TenantID, "form_id", formID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to delete form")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "form not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
