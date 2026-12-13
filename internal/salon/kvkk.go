package salon

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

type recordConsentRequest struct {
	ConsentType string `json:"consent_type"` // kvkk_health_data | whatsapp_notifications | email_notifications
	Granted     bool   `json:"granted"`
	Note        string `json:"note,omitempty"`
}

type consentDTO struct {
	ID          uuid.UUID `json:"id"`
	CustomerID  uuid.UUID `json:"customer_id"`
	ConsentType string    `json:"consent_type"`
	Granted     bool      `json:"granted"`
	IPAddress   string    `json:"ip_address"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"created_at"`
}

// RecordCustomerConsent handles POST /api/v1/customers/{id}/consents.
// Records an immutable KVKK consent entry and syncs opt-in flags on customers.
func (h *Handler) RecordCustomerConsent(w http.ResponseWriter, r *http.Request) {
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

	var req recordConsentRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.ConsentType = strings.TrimSpace(req.ConsentType)
	if req.ConsentType != "kvkk_health_data" && req.ConsentType != "whatsapp_notifications" && req.ConsentType != "email_notifications" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "consent_type must be kvkk_health_data, whatsapp_notifications, or email_notifications")
		return
	}

	ipAddr := strings.TrimSpace(r.Header.Get("X-Real-IP"))
	if ipAddr == "" {
		ipAddr = r.RemoteAddr
	}

	var out consentDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM customers WHERE id = $1 AND tenant_id = $2)`, custID, claims.TenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}

		if err := tx.QueryRow(r.Context(), `
			INSERT INTO customer_consents (tenant_id, customer_id, consent_type, granted, ip_address, note, recorded_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, customer_id, consent_type, granted, ip_address, note, created_at
		`, claims.TenantID, custID, req.ConsentType, req.Granted, ipAddr, strings.TrimSpace(req.Note), claims.UserID).Scan(
			&out.ID, &out.CustomerID, &out.ConsentType, &out.Granted, &out.IPAddress, &out.Note, &out.CreatedAt,
		); err != nil {
			return err
		}

		// Keep customer opt-in columns synchronized with latest consent decision.
		switch req.ConsentType {
		case "whatsapp_notifications":
			_, err = tx.Exec(r.Context(), `UPDATE customers SET whatsapp_opt_in = $1 WHERE id = $2 AND tenant_id = $3`, req.Granted, custID, claims.TenantID)
		case "email_notifications":
			_, err = tx.Exec(r.Context(), `UPDATE customers SET email_opt_in = $1 WHERE id = $2 AND tenant_id = $3`, req.Granted, custID, claims.TenantID)
		}
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		h.logger.Error("record customer consent failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to record consent")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, out)
}

// ListCustomerConsents handles GET /api/v1/customers/{id}/consents.
func (h *Handler) ListCustomerConsents(w http.ResponseWriter, r *http.Request) {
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

	items := make([]consentDTO, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, customer_id, consent_type, granted, ip_address, note, created_at
			FROM customer_consents
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY created_at DESC
			LIMIT 50
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c consentDTO
			if err := rows.Scan(&c.ID, &c.CustomerID, &c.ConsentType, &c.Granted, &c.IPAddress, &c.Note, &c.CreatedAt); err != nil {
				return err
			}
			items = append(items, c)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list customer consents failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list consents")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// AnonymizeCustomer handles POST /api/v1/customers/{id}/anonymize (salon_owner only).
// Fulfils KVKK right-to-be-forgotten by scrubbing PII while retaining financial &
// appointment ledger integrity.
func (h *Handler) AnonymizeCustomer(w http.ResponseWriter, r *http.Request) {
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

	var rndBuf [8]byte
	_, _ = rand.Read(rndBuf[:])
	anonDigits := binary.BigEndian.Uint64(rndBuf[:]) % 10000000000
	anonPhone := fmt.Sprintf("+999%010d", anonDigits)
	anonName := "Anonim Müşteri #" + strings.ToUpper(custID.String()[:6])

	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			UPDATE customers
			SET full_name = $1,
			    phone = $2,
			    wa_id = NULL,
			    email = NULL,
			    skin_type_notes = '',
			    tc_kimlik_no = '',
			    birth_date = NULL,
			    address = '',
			    occupation = '',
			    hair_type = '',
			    skin_concern = '',
			    medical_flags = '[]'::jsonb,
			    medical_alert = '',
			    whatsapp_opt_in = FALSE,
			    email_opt_in = FALSE,
			    blacklist_reason = ''
			WHERE id = $3 AND tenant_id = $4
		`, anonName, anonPhone, custID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		if affected > 0 {
			if _, err := tx.Exec(r.Context(), `
				DELETE FROM customer_forms
				WHERE customer_id = $1 AND tenant_id = $2
			`, custID, claims.TenantID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		h.logger.Error("anonymize customer failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to anonymize customer")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"anonymized": true, "id": custID, "full_name": anonName})
}
