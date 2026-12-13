package salon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/finance"
	"salon-saas/internal/httpx"
)

// CalculateFrozenDays returns whole days elapsed between frozenAt and now (minimum 0).
func CalculateFrozenDays(frozenAt, now time.Time) int {
	if frozenAt.IsZero() || !now.After(frozenAt) {
		return 0
	}
	return int(math.Floor(now.Sub(frozenAt).Hours() / 24.0))
}

type freezePackageRequest struct {
	Reason      string `json:"reason"`       // e.g., hamilelik, yaz_bronzlasma, saglik, diger
	FrozenUntil string `json:"frozen_until"` // optional YYYY-MM-DD
	Note        string `json:"note,omitempty"`
}

// FreezePackage handles POST /api/v1/packages/{id}/freeze.
// Suspends an active package (pregnancy, summer tanning, health reasons) and logs an audit event.
func (h *Handler) FreezePackage(w http.ResponseWriter, r *http.Request) {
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

	var req freezePackageRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "dondurma sebebi (reason) zorunludur")
		return
	}

	var untilPtr *string
	if strings.TrimSpace(req.FrozenUntil) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(req.FrozenUntil))
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "frozen_until YYYY-MM-DD formatında olmalıdır")
			return
		}
		formatted := parsed.Format("2006-01-02")
		untilPtr = &formatted
	}

	var updated packageDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var curStatus string
		var rem int
		if err := tx.QueryRow(r.Context(), `
			SELECT status, remaining_sessions FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&curStatus, &rem); err != nil {
			return err
		}
		if curStatus != "active" || rem <= 0 {
			return errors.New("not_active")
		}

		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET status = 'frozen',
			    frozen_at = NOW(),
			    frozen_until = $1::date,
			    freeze_reason = $2
			WHERE id = $3 AND tenant_id = $4
			RETURNING id, tenant_id, customer_id, service_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status,
			          frozen_at, to_char(frozen_until, 'YYYY-MM-DD'), freeze_reason,
			          to_char(expires_at, 'YYYY-MM-DD'), transferred_from_package_id, created_at
		`, untilPtr, req.Reason, pkgID, claims.TenantID).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID,
			&updated.TotalSessions, &updated.RemainingSessions,
			&updated.PackagePrice, &updated.UnitListPriceSnapshot, &updated.Status,
			&updated.FrozenAt, &updated.FrozenUntil, &updated.FreezeReason,
			&updated.ExpiresAt, &updated.TransferredFromPackageID, &updated.CreatedAt,
		); err != nil {
			return err
		}

		meta, _ := json.Marshal(map[string]any{"reason": req.Reason, "frozen_until": untilPtr})
		note := strings.TrimSpace(req.Note)
		if note == "" {
			note = "Paket donduruldu: " + req.Reason
		}
		_, err = tx.Exec(r.Context(), `
			INSERT INTO package_events (tenant_id, package_id, event_type, note, metadata, created_by)
			VALUES ($1, $2, 'freeze', $3, $4, $5)
		`, claims.TenantID, pkgID, note, meta, claims.UserID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "package not found")
			return
		}
		if err.Error() == "not_active" {
			httpx.WriteError(w, http.StatusConflict, "invalid_state", "yalnızca aktif ve kalan seansı olan paketler dondurulabilir")
			return
		}
		h.logger.Error("freeze package failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to freeze package")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

// UnfreezePackage handles POST /api/v1/packages/{id}/unfreeze.
// Reactivates a frozen package and extends expires_at by the exact number of frozen days.
func (h *Handler) UnfreezePackage(w http.ResponseWriter, r *http.Request) {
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

	var updated packageDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var curStatus string
		var frozenAt *time.Time
		if err := tx.QueryRow(r.Context(), `
			SELECT status, frozen_at FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&curStatus, &frozenAt); err != nil {
			return err
		}
		if curStatus != "frozen" {
			return errors.New("not_frozen")
		}

		frozenDays := 0
		if frozenAt != nil {
			frozenDays = CalculateFrozenDays(*frozenAt, time.Now().UTC())
		}

		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET status = 'active',
			    expires_at = CASE WHEN expires_at IS NOT NULL THEN (expires_at + ($1 * INTERVAL '1 day'))::date ELSE NULL END,
			    frozen_at = NULL,
			    frozen_until = NULL,
			    freeze_reason = ''
			WHERE id = $2 AND tenant_id = $3
			RETURNING id, tenant_id, customer_id, service_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status,
			          frozen_at, to_char(frozen_until, 'YYYY-MM-DD'), freeze_reason,
			          to_char(expires_at, 'YYYY-MM-DD'), transferred_from_package_id, created_at
		`, frozenDays, pkgID, claims.TenantID).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID,
			&updated.TotalSessions, &updated.RemainingSessions,
			&updated.PackagePrice, &updated.UnitListPriceSnapshot, &updated.Status,
			&updated.FrozenAt, &updated.FrozenUntil, &updated.FreezeReason,
			&updated.ExpiresAt, &updated.TransferredFromPackageID, &updated.CreatedAt,
		); err != nil {
			return err
		}

		meta, _ := json.Marshal(map[string]any{"frozen_days": frozenDays})
		_, err = tx.Exec(r.Context(), `
			INSERT INTO package_events (tenant_id, package_id, event_type, note, metadata, created_by)
			VALUES ($1, $2, 'unfreeze', $3, $4, $5)
		`, claims.TenantID, pkgID, fmt.Sprintf("Paket aktifleştirildi (%d gün donduruldu)", frozenDays), meta, claims.UserID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "package not found")
			return
		}
		if err.Error() == "not_frozen" {
			httpx.WriteError(w, http.StatusConflict, "invalid_state", "bu paket dondurulmuş durumda değil")
			return
		}
		h.logger.Error("unfreeze package failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to unfreeze package")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

type transferPackageRequest struct {
	TargetCustomerID   *uuid.UUID `json:"target_customer_id,omitempty"`
	TargetServiceID    *uuid.UUID `json:"target_service_id,omitempty"`
	SessionsToTransfer int        `json:"sessions_to_transfer,omitempty"` // 0 = all remaining sessions
	PriceDifference    float64    `json:"price_difference,omitempty"`     // optional upgrade fee added to target customer's cari
	Note               string     `json:"note,omitempty"`
}

type transferPackageResponse struct {
	SourcePackage packageDTO `json:"source_package"`
	TargetPackage packageDTO `json:"target_package"`
	ReceivableID  *uuid.UUID `json:"receivable_id,omitempty"`
}

// TransferPackage handles POST /api/v1/packages/{id}/transfer.
// Atomically transfers remaining sessions (full or partial) to another customer
// and/or another service, optionally adding a price difference to cari receivables.
func (h *Handler) TransferPackage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	srcPkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}

	var req transferPackageRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.PriceDifference < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "price_difference cannot be negative")
		return
	}

	var resp transferPackageResponse
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			srcCustID uuid.UUID
			srcSvcID  uuid.UUID
			srcTotal  int
			srcRem    int
			srcPrice  float64
			srcStatus string
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT customer_id, service_id, total_sessions, remaining_sessions, package_price::float8, status
			FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, srcPkgID, claims.TenantID).Scan(&srcCustID, &srcSvcID, &srcTotal, &srcRem, &srcPrice, &srcStatus); err != nil {
			return err
		}

		if (srcStatus != "active" && srcStatus != "frozen") || srcRem <= 0 {
			return errors.New("not_transferable")
		}

		dstCustID := srcCustID
		if req.TargetCustomerID != nil && *req.TargetCustomerID != uuid.Nil {
			dstCustID = *req.TargetCustomerID
		}
		dstSvcID := srcSvcID
		if req.TargetServiceID != nil && *req.TargetServiceID != uuid.Nil {
			dstSvcID = *req.TargetServiceID
		}
		if dstCustID == srcCustID && dstSvcID == srcSvcID {
			return errors.New("same_target")
		}

		count := req.SessionsToTransfer
		if count <= 0 {
			count = srcRem
		}
		if count > srcRem {
			return errors.New("exceeds_remaining")
		}

		// Verify destination customer and service exist in tenant.
		var dstCustName, dstSvcName string
		var dstSvcListPrice float64
		if err := tx.QueryRow(r.Context(), `SELECT full_name FROM customers WHERE id = $1 AND tenant_id = $2`, dstCustID, claims.TenantID).Scan(&dstCustName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errors.New("target_customer_not_found")
			}
			return err
		}
		if err := tx.QueryRow(r.Context(), `SELECT name, price::float8 FROM services WHERE id = $1 AND tenant_id = $2`, dstSvcID, claims.TenantID).Scan(&dstSvcName, &dstSvcListPrice); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errors.New("target_service_not_found")
			}
			return err
		}

		// 1. Update source package remaining sessions (and mark transferred if 0 left).
		newSrcRem := srcRem - count
		newSrcStatus := srcStatus
		if newSrcRem == 0 {
			newSrcStatus = "transferred"
		}
		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET remaining_sessions = $1,
			    status = $2,
			    frozen_at = CASE WHEN $2 = 'transferred' THEN NULL ELSE frozen_at END,
			    frozen_until = CASE WHEN $2 = 'transferred' THEN NULL ELSE frozen_until END
			WHERE id = $3 AND tenant_id = $4
			RETURNING id, tenant_id, customer_id, service_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status,
			          frozen_at, to_char(frozen_until, 'YYYY-MM-DD'), freeze_reason,
			          to_char(expires_at, 'YYYY-MM-DD'), transferred_from_package_id, created_at
		`, newSrcRem, newSrcStatus, srcPkgID, claims.TenantID).Scan(
			&resp.SourcePackage.ID, &resp.SourcePackage.TenantID, &resp.SourcePackage.CustomerID, &resp.SourcePackage.ServiceID,
			&resp.SourcePackage.TotalSessions, &resp.SourcePackage.RemainingSessions,
			&resp.SourcePackage.PackagePrice, &resp.SourcePackage.UnitListPriceSnapshot, &resp.SourcePackage.Status,
			&resp.SourcePackage.FrozenAt, &resp.SourcePackage.FrozenUntil, &resp.SourcePackage.FreezeReason,
			&resp.SourcePackage.ExpiresAt, &resp.SourcePackage.TransferredFromPackageID, &resp.SourcePackage.CreatedAt,
		); err != nil {
			return err
		}

		// Pro-rata carried value + any upgrade price difference.
		carriedPrice := 0.0
		if srcTotal > 0 {
			carriedPrice = math.Round(((srcPrice/float64(srcTotal))*float64(count)+req.PriceDifference)*100) / 100
		}

		// 2. Create destination package linked to source via transferred_from_package_id.
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO packages (
				tenant_id, customer_id, service_id, total_sessions, remaining_sessions,
				package_price, unit_list_price_snapshot, status, transferred_from_package_id
			)
			VALUES ($1, $2, $3, $4, $4, $5, $6, 'active', $7)
			RETURNING id, tenant_id, customer_id, service_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status,
			          frozen_at, to_char(frozen_until, 'YYYY-MM-DD'), freeze_reason,
			          to_char(expires_at, 'YYYY-MM-DD'), transferred_from_package_id, created_at
		`, claims.TenantID, dstCustID, dstSvcID, count, carriedPrice, dstSvcListPrice, srcPkgID).Scan(
			&resp.TargetPackage.ID, &resp.TargetPackage.TenantID, &resp.TargetPackage.CustomerID, &resp.TargetPackage.ServiceID,
			&resp.TargetPackage.TotalSessions, &resp.TargetPackage.RemainingSessions,
			&resp.TargetPackage.PackagePrice, &resp.TargetPackage.UnitListPriceSnapshot, &resp.TargetPackage.Status,
			&resp.TargetPackage.FrozenAt, &resp.TargetPackage.FrozenUntil, &resp.TargetPackage.FreezeReason,
			&resp.TargetPackage.ExpiresAt, &resp.TargetPackage.TransferredFromPackageID, &resp.TargetPackage.CreatedAt,
		); err != nil {
			return err
		}

		// 3. If upgrade price_difference > 0, record a cari receivable + single due installment.
		if req.PriceDifference > 0 {
			var recID uuid.UUID
			desc := fmt.Sprintf("Paket Devir Farkı — %s (%d seans)", dstSvcName, count)
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO receivables (tenant_id, customer_id, package_id, description, total_amount, paid_amount, status)
				VALUES ($1, $2, $3, $4, $5, 0, 'open')
				RETURNING id
			`, claims.TenantID, dstCustID, resp.TargetPackage.ID, desc, req.PriceDifference).Scan(&recID); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
				VALUES ($1, $2, 1, CURRENT_DATE, $3, 0, 'pending')
			`, claims.TenantID, recID, req.PriceDifference); err != nil {
				return err
			}
			resp.ReceivableID = &recID
		}

		// 4. Write audit events on both source and target packages.
		note := strings.TrimSpace(req.Note)
		if note == "" {
			note = fmt.Sprintf("%d seans %s / %s paketine devredildi", count, dstCustName, dstSvcName)
		}
		meta, _ := json.Marshal(map[string]any{
			"sessions":           count,
			"source_package_id":  srcPkgID,
			"target_package_id":  resp.TargetPackage.ID,
			"target_customer_id": dstCustID,
			"target_service_id":  dstSvcID,
			"price_difference":   req.PriceDifference,
		})
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO package_events (tenant_id, package_id, event_type, note, metadata, created_by)
			VALUES ($1, $2, 'transfer_out', $3, $4, $5),
			       ($1, $6, 'transfer_in', $3, $4, $5)
		`, claims.TenantID, srcPkgID, note, meta, claims.UserID, resp.TargetPackage.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			httpx.WriteError(w, http.StatusNotFound, "not_found", "package not found")
		case err.Error() == "not_transferable":
			httpx.WriteError(w, http.StatusConflict, "invalid_state", "yalnızca aktif veya dondurulmuş ve kalan seansı olan paketler devredilebilir")
		case err.Error() == "same_target":
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "devir için farklı bir müşteri veya farklı bir hizmet seçilmelidir")
		case err.Error() == "exceeds_remaining":
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", "devredilecek seans sayısı kalan seanstan fazla olamaz")
		case err.Error() == "target_customer_not_found", err.Error() == "target_service_not_found":
			httpx.WriteError(w, http.StatusBadRequest, "invalid_reference", err.Error())
		default:
			h.logger.Error("transfer package failed", "tenant_id", claims.TenantID, "package_id", srcPkgID, "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to transfer package")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

type packageEventDTO struct {
	ID        uuid.UUID       `json:"id"`
	PackageID uuid.UUID       `json:"package_id"`
	EventType string          `json:"event_type"`
	Note      string          `json:"note"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"created_at"`
}

// ListPackageEvents handles GET /api/v1/packages/{id}/events.
func (h *Handler) ListPackageEvents(w http.ResponseWriter, r *http.Request) {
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

	items := make([]packageEventDTO, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, package_id, event_type, note, metadata, created_at
			FROM package_events
			WHERE tenant_id = $1 AND package_id = $2
			ORDER BY created_at DESC
			LIMIT 50
		`, claims.TenantID, pkgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ev packageEventDTO
			if err := rows.Scan(&ev.ID, &ev.PackageID, &ev.EventType, &ev.Note, &ev.Metadata, &ev.CreatedAt); err != nil {
				return err
			}
			items = append(items, ev)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list package events failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list package events")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type useSessionRequest struct {
	Note                 string   `json:"note,omitempty"`
	ZoneNames            []string `json:"zone_names,omitempty"`
	StaffName            string   `json:"staff_name,omitempty"`
	DeviceName           string   `json:"device_name,omitempty"`
	EnergyJoule          string   `json:"energy_joule,omitempty"`
	PulseMS              string   `json:"pulse_ms,omitempty"`
	SpotMM               string   `json:"spot_mm,omitempty"`
	SkinReaction         string   `json:"skin_reaction,omitempty"`
	NextSessionStaffName string   `json:"next_session_staff_name,omitempty"`
	NextSessionDate      string   `json:"next_session_date,omitempty"` // YYYY-MM-DD
	NextSessionTime      string   `json:"next_session_time,omitempty"` // HH:MM
	NextSessionNote      string   `json:"next_session_note,omitempty"`
}

type customerSessionItemDTO struct {
	ID           uuid.UUID `json:"id"`
	PackageID    uuid.UUID `json:"package_id"`
	ServiceName  string    `json:"service_name"`
	SessionNo    int       `json:"session_no"`
	TotalSess    int       `json:"total_sessions"`
	ZoneNames    []string  `json:"zone_names"`
	StaffName    string    `json:"staff_name,omitempty"`
	DeviceName   string    `json:"device_name,omitempty"`
	EnergyJoule  string    `json:"energy_joule,omitempty"`
	PulseMS      string    `json:"pulse_ms,omitempty"`
	SpotMM       string    `json:"spot_mm,omitempty"`
	SkinReaction string    `json:"skin_reaction,omitempty"`
	Note         string    `json:"note"`
	PerformedAt  time.Time `json:"performed_at"`
}

// UsePackageSession handles POST /api/v1/packages/{id}/use-session.
// Atomically deducts 1 session from an active package and records an immutable
// `session_used` audit event without requiring appointment/resource scheduling.
func (h *Handler) UsePackageSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}

	var req useSessionRequest
	_ = httpx.DecodeJSON(w, r, &req)

	var (
		updated   packageDTO
		sessionNo int
	)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			status        string
			totalSess     int
			remainingSess int
			rawPkgZones   []byte
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT status, total_sessions, remaining_sessions, zone_names
			FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&status, &totalSess, &remainingSess, &rawPkgZones); err != nil {
			return err
		}
		if status == "frozen" {
			return errors.New("package_frozen")
		}
		if status != "active" || remainingSess <= 0 {
			return errors.New("no_remaining_sessions")
		}

		newRemaining := remainingSess - 1
		newStatus := status
		if newRemaining == 0 {
			newStatus = "completed"
		}
		sessionNo = totalSess - newRemaining

		zones := normalizeZoneNames(req.ZoneNames)
		if len(zones) == 0 {
			zones = unmarshalZoneNames(rawPkgZones)
		}

		nextSessionStaff := strings.TrimSpace(req.NextSessionStaffName)
		nextSessionTime := strings.TrimSpace(req.NextSessionTime)
		nextSessionNote := strings.TrimSpace(req.NextSessionNote)
		var nextSessionDatePtr *string
		if rawDate := strings.TrimSpace(req.NextSessionDate); rawDate != "" {
			parsed, pErr := time.Parse("2006-01-02", rawDate)
			if pErr != nil {
				return errors.New("validation:sonraki seans tarihi YYYY-MM-DD formatında olmalıdır")
			}
			formatted := parsed.Format("2006-01-02")
			nextSessionDatePtr = &formatted
		}
		if newRemaining == 0 {
			nextSessionStaff = ""
			nextSessionDatePtr = nil
			nextSessionTime = ""
			nextSessionNote = ""
		}

		var rawZonesOut []byte
		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET remaining_sessions = $1,
			    status = $2,
			    next_session_staff_name = $5,
			    next_session_date = $6::date,
			    next_session_time = $7,
			    next_session_note = $8
			WHERE id = $3 AND tenant_id = $4
			RETURNING id, tenant_id, customer_id, service_id, sub_type, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, next_session_staff_name,
			          to_char(next_session_date, 'YYYY-MM-DD'), next_session_time, next_session_note, created_at
		`, newRemaining, newStatus, pkgID, claims.TenantID, nextSessionStaff, nextSessionDatePtr, nextSessionTime, nextSessionNote).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID, &updated.SubType,
			&updated.TotalSessions, &updated.RemainingSessions,
			&updated.PackagePrice, &updated.UnitListPriceSnapshot, &updated.Status, &rawZonesOut, &updated.AssignedStaffName, &updated.NextSessionStaffName,
			&updated.NextSessionDate, &updated.NextSessionTime, &updated.NextSessionNote, &updated.CreatedAt,
		); err != nil {
			return err
		}
		updated.ZoneNames = unmarshalZoneNames(rawZonesOut)

		metaObj := map[string]any{
			"session_no":     sessionNo,
			"total_sessions": totalSess,
			"zone_names":     zones,
		}
		if stName := strings.TrimSpace(req.StaffName); stName != "" {
			metaObj["staff_name"] = stName
		}
		if v := strings.TrimSpace(req.DeviceName); v != "" {
			metaObj["device_name"] = v
		}
		if v := strings.TrimSpace(req.EnergyJoule); v != "" {
			metaObj["energy_joule"] = v
		}
		if v := strings.TrimSpace(req.PulseMS); v != "" {
			metaObj["pulse_ms"] = v
		}
		if v := strings.TrimSpace(req.SpotMM); v != "" {
			metaObj["spot_mm"] = v
		}
		if v := strings.TrimSpace(req.SkinReaction); v != "" {
			metaObj["skin_reaction"] = v
		}
		meta, _ := json.Marshal(metaObj)
		_, err := tx.Exec(r.Context(), `
			INSERT INTO package_events (tenant_id, package_id, event_type, note, metadata, created_by)
			VALUES ($1, $2, 'session_used', $3, $4::jsonb, $5)
		`, claims.TenantID, pkgID, strings.TrimSpace(req.Note), meta, claims.UserID)
		if err != nil {
			return err
		}

		// Automatically record the attended session date into the customer's matching tracking form (if any).
		var svcName, svcCategory, tzName string
		_ = tx.QueryRow(r.Context(), `
			SELECT s.name, COALESCE(s.category, ''), COALESCE(t.timezone, 'Europe/Istanbul')
			FROM services s
			JOIN tenants t ON t.id = s.tenant_id
			WHERE s.id = $1 AND s.tenant_id = $2
		`, updated.ServiceID, claims.TenantID).Scan(&svcName, &svcCategory, &tzName)

		if targetFormType := TrackingFormTypeForService(svcCategory, svcName); targetFormType != "" {
			var formID uuid.UUID
			var rawPayload []byte
			if fErr := tx.QueryRow(r.Context(), `
				SELECT id, payload
				FROM customer_forms
				WHERE tenant_id = $1 AND customer_id = $2 AND form_type = $3
				ORDER BY updated_at DESC, created_at DESC
				LIMIT 1
				FOR UPDATE
			`, claims.TenantID, updated.CustomerID, targetFormType).Scan(&formID, &rawPayload); fErr == nil {
				loc, lErr := time.LoadLocation(tzName)
				if lErr != nil {
					loc = time.UTC
				}
				sessionDate := time.Now().In(loc).Format("2006-01-02")
				protoName := svcName
				if updated.SubType != "" {
					protoName = svcName + " — " + updated.SubType
				}
				if newPayload, changed := ApplySessionToTrackingPayload(
					targetFormType, rawPayload, sessionNo, sessionDate, protoName, strings.TrimSpace(req.Note), zones,
				); changed {
					_, _ = tx.Exec(r.Context(), `
						UPDATE customer_forms
						SET payload = $1::jsonb, updated_at = NOW()
						WHERE id = $2 AND tenant_id = $3
					`, []byte(newPayload), formID, claims.TenantID)
				}
			}
		}

		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
		case err.Error() == "package_frozen":
			httpx.WriteError(w, http.StatusConflict, "package_frozen", "paket dondurulmuş durumda; önce aktifleştirin")
		case err.Error() == "no_remaining_sessions":
			httpx.WriteError(w, http.StatusConflict, "no_remaining_sessions", "bu pakette kalan seans hakkı yok")
		case strings.HasPrefix(err.Error(), "validation:"):
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
		default:
			h.logger.Error("use package session failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans işlenemedi")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"package":    updated,
		"session_no": sessionNo,
	})
}

// ListCustomerSessions handles GET /api/v1/customers/{id}/sessions to list all
// completed quick-deducted package sessions for a customer.
func (h *Handler) ListCustomerSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}

	items := make([]customerSessionItemDTO, 0)
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT pe.id, pe.package_id,
			       CASE WHEN p.sub_type <> '' THEN s.name || ' — ' || p.sub_type ELSE s.name END,
			       p.total_sessions, pe.note, pe.metadata, pe.created_at
			FROM package_events pe
			JOIN packages p ON p.id = pe.package_id
			JOIN services s ON s.id = p.service_id
			WHERE pe.tenant_id = $1 AND p.customer_id = $2 AND pe.event_type = 'session_used'
			ORDER BY pe.created_at DESC
			LIMIT 1000
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				it       customerSessionItemDTO
				rawMeta  []byte
			)
			if err := rows.Scan(&it.ID, &it.PackageID, &it.ServiceName, &it.TotalSess, &it.Note, &rawMeta, &it.PerformedAt); err != nil {
				return err
			}
			var meta struct {
				SessionNo    int      `json:"session_no"`
				ZoneNames    []string `json:"zone_names"`
				StaffName    string   `json:"staff_name"`
				DeviceName   string   `json:"device_name"`
				EnergyJoule  string   `json:"energy_joule"`
				PulseMS      string   `json:"pulse_ms"`
				SpotMM       string   `json:"spot_mm"`
				SkinReaction string   `json:"skin_reaction"`
			}
			_ = json.Unmarshal(rawMeta, &meta)
			it.SessionNo = meta.SessionNo
			it.StaffName = strings.TrimSpace(meta.StaffName)
			it.DeviceName = strings.TrimSpace(meta.DeviceName)
			it.EnergyJoule = strings.TrimSpace(meta.EnergyJoule)
			it.PulseMS = strings.TrimSpace(meta.PulseMS)
			it.SpotMM = strings.TrimSpace(meta.SpotMM)
			it.SkinReaction = strings.TrimSpace(meta.SkinReaction)
			if meta.ZoneNames != nil {
				it.ZoneNames = meta.ZoneNames
			} else {
				it.ZoneNames = []string{}
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list customer sessions failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans geçmişi alınamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// DeleteCustomerSession handles DELETE /api/v1/customers/{id}/sessions/{eventId}.
// Removes a mistaken session_used event and restores +1 remaining session to its package.
func (h *Handler) DeleteCustomerSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	eventID, err := uuid.Parse(chi.URLParam(r, "eventId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz seans kaydı ID")
		return
	}

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var pkgID uuid.UUID
		if err := tx.QueryRow(r.Context(), `
			SELECT pe.package_id
			FROM package_events pe
			JOIN packages p ON p.id = pe.package_id
			WHERE pe.id = $1 AND pe.tenant_id = $2 AND p.customer_id = $3 AND pe.event_type = 'session_used'
			FOR UPDATE OF p
		`, eventID, claims.TenantID, custID).Scan(&pkgID); err != nil {
			return err
		}

		if _, err := tx.Exec(r.Context(), `
			DELETE FROM package_events
			WHERE id = $1 AND tenant_id = $2
		`, eventID, claims.TenantID); err != nil {
			return err
		}

		_, err := tx.Exec(r.Context(), `
			UPDATE packages
			SET remaining_sessions = LEAST(total_sessions, remaining_sessions + 1),
			    status = CASE WHEN status = 'completed' THEN 'active' ELSE status END
			WHERE id = $1 AND tenant_id = $2
		`, pkgID, claims.TenantID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "seans kaydı bulunamadı")
			return
		}
		h.logger.Error("delete customer session failed", "tenant_id", claims.TenantID, "event_id", eventID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans kaydı silinemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": eventID})
}

type updatePackageRequest struct {
	ServiceID         *uuid.UUID                `json:"service_id,omitempty"`
	SubType           *string                   `json:"sub_type,omitempty"`
	ZoneNames         []string                  `json:"zone_names,omitempty"`
	HasZoneNames      bool                      `json:"has_zone_names,omitempty"`
	TotalSessions     *int                      `json:"total_sessions,omitempty"`
	RemainingSessions *int                      `json:"remaining_sessions,omitempty"`
	PackagePrice         *float64                  `json:"package_price,omitempty"`
	AssignedStaffName    *string                   `json:"assigned_staff_name,omitempty"`
	NextSessionStaffName *string                   `json:"next_session_staff_name,omitempty"`
	NextSessionDate      *string                   `json:"next_session_date,omitempty"`
	NextSessionTime      *string                   `json:"next_session_time,omitempty"`
	NextSessionNote      *string                   `json:"next_session_note,omitempty"`
	HasProductItems      bool                      `json:"has_product_items,omitempty"`
	ProductItems         []finance.ProductSaleItem `json:"product_items,omitempty"`
}

// summarizeBundleTx returns the combined description and total price of all active/completed packages in a bundle.
func (h *Handler) summarizeBundleTx(ctx context.Context, tx pgx.Tx, tenantID, bundleID uuid.UUID) (string, float64, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.name, p.sub_type, p.zone_names, p.total_sessions, p.package_price::float8
		FROM packages p
		JOIN services s ON s.id = p.service_id
		WHERE p.tenant_id = $1 AND p.bundle_id = $2 AND p.status NOT IN ('cancelled_settled', 'transferred')
		ORDER BY p.created_at ASC
	`, tenantID, bundleID)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()

	var parts []string
	var total float64
	for rows.Next() {
		var svcName, subType string
		var rawZones []byte
		var sessions int
		var price float64
		if err := rows.Scan(&svcName, &subType, &rawZones, &sessions, &price); err != nil {
			return "", 0, err
		}
		total += price
		label := svcName
		if strings.TrimSpace(subType) != "" {
			label = svcName + " — " + strings.TrimSpace(subType)
		}
		zones := unmarshalZoneNames(rawZones)
		part := fmt.Sprintf("%s (%d Seans)", label, sessions)
		if len(zones) > 0 {
			part = fmt.Sprintf("%s [%s] (%d Seans)", label, strings.Join(zones, ", "), sessions)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		return "", 0, err
	}
	return strings.Join(parts, " + "), finance.Round2(total), nil
}

// UpdatePackage handles PATCH /api/v1/packages/{id}.
// Allows staff to correct mistaken service, zones, total/remaining sessions, or price.
func (h *Handler) UpdatePackage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}

	var req updatePackageRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated packageDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			curServiceID     uuid.UUID
			curSubType       string
			curBundleID      *uuid.UUID
			curTotal         int
			curRem           int
			curPrice         float64
			curStatus        string
			curAssignedStaff string
			curNextStaff     string
			curNextDate      *string
			curNextTime      string
			curNextNote      string
			rawZones         []byte
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT service_id, sub_type, bundle_id, total_sessions, remaining_sessions, package_price::float8, status, zone_names,
			       assigned_staff_name, next_session_staff_name, to_char(next_session_date, 'YYYY-MM-DD'), next_session_time, next_session_note
			FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&curServiceID, &curSubType, &curBundleID, &curTotal, &curRem, &curPrice, &curStatus, &rawZones,
			&curAssignedStaff, &curNextStaff, &curNextDate, &curNextTime, &curNextNote); err != nil {
			return err
		}

		if req.ServiceID != nil && *req.ServiceID != uuid.Nil {
			var svcExists bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM services WHERE id = $1 AND tenant_id = $2)`, *req.ServiceID, claims.TenantID).Scan(&svcExists); err != nil {
				return err
			}
			if !svcExists {
				return errors.New("validation:seçilen hizmet bulunamadı")
			}
			curServiceID = *req.ServiceID
		}
		if req.SubType != nil {
			curSubType = strings.TrimSpace(*req.SubType)
		}

		zones := unmarshalZoneNames(rawZones)
		if req.HasZoneNames || req.ZoneNames != nil {
			zones = normalizeZoneNames(req.ZoneNames)
		}

		if req.TotalSessions != nil {
			if *req.TotalSessions <= 0 {
				return errors.New("validation:toplam seans en az 1 olmalıdır")
			}
			curTotal = *req.TotalSessions
		}
		if req.RemainingSessions != nil {
			if *req.RemainingSessions < 0 {
				return errors.New("validation:kalan seans negatif olamaz")
			}
			curRem = *req.RemainingSessions
		}
		if curRem > curTotal {
			return errors.New("validation:kalan seans toplam seanstan büyük olamaz")
		}
		if req.PackagePrice != nil {
			if *req.PackagePrice < 0 {
				return errors.New("validation:paket fiyatı negatif olamaz")
			}
			curPrice = *req.PackagePrice
		}

		if curStatus == "active" && curRem == 0 {
			curStatus = "completed"
		} else if curStatus == "completed" && curRem > 0 {
			curStatus = "active"
		}

		if req.AssignedStaffName != nil {
			curAssignedStaff = strings.TrimSpace(*req.AssignedStaffName)
		}
		if req.NextSessionStaffName != nil {
			curNextStaff = strings.TrimSpace(*req.NextSessionStaffName)
		}
		if req.NextSessionDate != nil {
			rawDate := strings.TrimSpace(*req.NextSessionDate)
			if rawDate == "" {
				curNextDate = nil
			} else {
				parsed, pErr := time.Parse("2006-01-02", rawDate)
				if pErr != nil {
					return errors.New("validation:sonraki seans tarihi YYYY-MM-DD formatında olmalıdır")
				}
				formatted := parsed.Format("2006-01-02")
				curNextDate = &formatted
			}
		}
		if req.NextSessionTime != nil {
			curNextTime = strings.TrimSpace(*req.NextSessionTime)
		}
		if req.NextSessionNote != nil {
			curNextNote = strings.TrimSpace(*req.NextSessionNote)
		}
		if curRem == 0 {
			curNextStaff = ""
			curNextDate = nil
			curNextTime = ""
			curNextNote = ""
		}

		zonesJSON, _ := json.Marshal(zones)
		var rawZonesOut []byte
		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET service_id = $1,
			    sub_type = $2,
			    zone_names = $3::jsonb,
			    total_sessions = $4,
			    remaining_sessions = $5,
			    package_price = $6,
			    status = $7,
			    assigned_staff_name = $10,
			    next_session_staff_name = $11,
			    next_session_date = $12::date,
			    next_session_time = $13,
			    next_session_note = $14
			WHERE id = $8 AND tenant_id = $9
			RETURNING id, tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, next_session_staff_name,
			          to_char(next_session_date, 'YYYY-MM-DD'), next_session_time, next_session_note, created_at
		`, curServiceID, curSubType, zonesJSON, curTotal, curRem, curPrice, curStatus, pkgID, claims.TenantID,
			curAssignedStaff, curNextStaff, curNextDate, curNextTime, curNextNote).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID, &updated.SubType, &updated.BundleID,
			&updated.TotalSessions, &updated.RemainingSessions,
			&updated.PackagePrice, &updated.UnitListPriceSnapshot, &updated.Status, &rawZonesOut, &updated.AssignedStaffName, &updated.NextSessionStaffName,
			&updated.NextSessionDate, &updated.NextSessionTime, &updated.NextSessionNote, &updated.CreatedAt,
		); err != nil {
			return err
		}
		updated.ZoneNames = unmarshalZoneNames(rawZonesOut)

		// Keep linked receivable description AND (when price changed) open installments in sync.
		targetTotal := finance.Round2(curPrice)
		desc := ""
		if curBundleID != nil {
			if bDesc, bTotal, bErr := h.summarizeBundleTx(r.Context(), tx, claims.TenantID, *curBundleID); bErr == nil {
				desc = bDesc
				targetTotal = bTotal
			}
		} else {
			var svcName string
			_ = tx.QueryRow(r.Context(), `SELECT name FROM services WHERE id = $1 AND tenant_id = $2`, curServiceID, claims.TenantID).Scan(&svcName)
			if svcName != "" {
				label := svcName
				if curSubType != "" {
					label = svcName + " — " + curSubType
				}
				desc = fmt.Sprintf("%s (%d Seans)", label, curTotal)
				if len(zones) > 0 {
					desc += " — " + strings.Join(zones, ", ")
				}
			}
		}

		var recID uuid.UUID
		recErr := tx.QueryRow(r.Context(), `
			SELECT id
			FROM receivables
			WHERE tenant_id = $2 AND status <> 'cancelled'
			  AND (package_id = $1 OR ($3::uuid IS NOT NULL AND bundle_id = $3))
			ORDER BY created_at DESC
			LIMIT 1
			FOR UPDATE
		`, pkgID, claims.TenantID, curBundleID).Scan(&recID)
		if recErr == nil {
			if req.PackagePrice != nil || req.HasProductItems {
				if err := h.rebalanceReceivableAfterChangeTx(
					r.Context(), tx, claims.TenantID, claims.UserID, updated.CustomerID,
					recID, curBundleID, desc, targetTotal, "Paket ücreti güncelleme iadesi",
					req.HasProductItems, req.ProductItems,
				); err != nil {
					return err
				}
			} else if desc != "" {
				_, _ = tx.Exec(r.Context(), `
					UPDATE receivables
					SET description = $1, updated_at = NOW()
					WHERE id = $2 AND tenant_id = $3
				`, desc, recID, claims.TenantID)
			}
		} else if errors.Is(recErr, pgx.ErrNoRows) && (req.PackagePrice != nil || req.HasProductItems) {
			cleanProds, prodTotal := finance.NormalizeProductItems(req.ProductItems)
			grandTotal := finance.Round2(targetTotal + prodTotal)
			if grandTotal > 0 {
				if desc == "" {
					desc = fmt.Sprintf("Paket (%d Seans)", curTotal)
				}
				if prodDesc := finance.FormatProductItemsDescription(cleanProds); prodDesc != "" {
					desc = desc + " + " + prodDesc
				}
				prodsJSON, _ := json.Marshal(cleanProds)
				var newRecID uuid.UUID
				if err := tx.QueryRow(r.Context(), `
					INSERT INTO receivables (tenant_id, customer_id, package_id, bundle_id, description, total_amount, paid_amount, status, product_items)
					VALUES ($1, $2, $3, $4, $5, $6, 0, 'open', $7::jsonb)
					RETURNING id
				`, claims.TenantID, updated.CustomerID, pkgID, curBundleID, desc, grandTotal, prodsJSON).Scan(&newRecID); err != nil {
					return err
				}
				due := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
					VALUES ($1, $2, 1, $3::date, $4, 0, 'pending')
				`, claims.TenantID, newRecID, due, grandTotal); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		h.logger.Error("update package failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "paket güncellenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

type updateCustomerSessionRequest struct {
	Note         *string `json:"note,omitempty"`
	SessionDate  *string `json:"session_date,omitempty"` // YYYY-MM-DD
	StaffName    *string `json:"staff_name,omitempty"`
	DeviceName   *string `json:"device_name,omitempty"`
	EnergyJoule  *string `json:"energy_joule,omitempty"`
	PulseMS      *string `json:"pulse_ms,omitempty"`
	SpotMM       *string `json:"spot_mm,omitempty"`
	SkinReaction *string `json:"skin_reaction,omitempty"`
}

// UpdateCustomerSession handles PATCH /api/v1/customers/{id}/sessions/{eventId}.
// Lets staff edit a logged session's date or note and syncs the updated date to the tracking form.
func (h *Handler) UpdateCustomerSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	eventID, err := uuid.Parse(chi.URLParam(r, "eventId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz seans kaydı ID")
		return
	}

	var req updateCustomerSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			pkgID       uuid.UUID
			svcName     string
			svcCategory string
			tzName      string
			curNote     string
			curCreated  time.Time
			rawMeta     []byte
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT pe.package_id, s.name, COALESCE(s.category, ''), COALESCE(t.timezone, 'Europe/Istanbul'),
			       pe.note, pe.created_at, pe.metadata
			FROM package_events pe
			JOIN packages p ON p.id = pe.package_id
			JOIN services s ON s.id = p.service_id
			JOIN tenants t ON t.id = pe.tenant_id
			WHERE pe.id = $1 AND pe.tenant_id = $2 AND p.customer_id = $3 AND pe.event_type = 'session_used'
			FOR UPDATE OF pe
		`, eventID, claims.TenantID, custID).Scan(&pkgID, &svcName, &svcCategory, &tzName, &curNote, &curCreated, &rawMeta); err != nil {
			return err
		}
		_ = pkgID

		newNote := curNote
		if req.Note != nil {
			newNote = strings.TrimSpace(*req.Note)
		}

		newCreated := curCreated
		var newDateStr string
		if req.SessionDate != nil && strings.TrimSpace(*req.SessionDate) != "" {
			parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*req.SessionDate))
			if err != nil {
				return errors.New("validation:tarih YYYY-MM-DD formatında olmalıdır")
			}
			loc, lErr := time.LoadLocation(tzName)
			if lErr != nil {
				loc = time.UTC
			}
			oldLocal := curCreated.In(loc)
			newCreated = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), oldLocal.Hour(), oldLocal.Minute(), oldLocal.Second(), 0, loc).UTC()
			newDateStr = parsed.Format("2006-01-02")
		}

		newMeta := rawMeta
		if req.StaffName != nil || req.DeviceName != nil || req.EnergyJoule != nil || req.PulseMS != nil || req.SpotMM != nil || req.SkinReaction != nil {
			metaMap := make(map[string]any)
			_ = json.Unmarshal(rawMeta, &metaMap)
			setOptMeta := func(key string, ptr *string) {
				if ptr == nil {
					return
				}
				v := strings.TrimSpace(*ptr)
				if v != "" {
					metaMap[key] = v
				} else {
					delete(metaMap, key)
				}
			}
			setOptMeta("staff_name", req.StaffName)
			setOptMeta("device_name", req.DeviceName)
			setOptMeta("energy_joule", req.EnergyJoule)
			setOptMeta("pulse_ms", req.PulseMS)
			setOptMeta("spot_mm", req.SpotMM)
			setOptMeta("skin_reaction", req.SkinReaction)
			if encoded, mErr := json.Marshal(metaMap); mErr == nil {
				newMeta = encoded
			}
		}

		if _, err := tx.Exec(r.Context(), `
			UPDATE package_events
			SET note = $1, created_at = $2, metadata = $5::jsonb
			WHERE id = $3 AND tenant_id = $4
		`, newNote, newCreated, eventID, claims.TenantID, newMeta); err != nil {
			return err
		}

		// Sync corrected date into the customer's matching tracking form if present.
		if newDateStr != "" {
			if targetFormType := TrackingFormTypeForService(svcCategory, svcName); targetFormType != "" {
				var meta struct {
					SessionNo int      `json:"session_no"`
					ZoneNames []string `json:"zone_names"`
				}
				_ = json.Unmarshal(rawMeta, &meta)
				if meta.SessionNo > 0 {
					var formID uuid.UUID
					var rawPayload []byte
					if fErr := tx.QueryRow(r.Context(), `
						SELECT id, payload
						FROM customer_forms
						WHERE tenant_id = $1 AND customer_id = $2 AND form_type = $3
						ORDER BY updated_at DESC, created_at DESC
						LIMIT 1
						FOR UPDATE
					`, claims.TenantID, custID, targetFormType).Scan(&formID, &rawPayload); fErr == nil {
						if newPayload, changed := ApplySessionToTrackingPayload(
							targetFormType, rawPayload, meta.SessionNo, newDateStr, svcName, newNote, meta.ZoneNames,
						); changed {
							_, _ = tx.Exec(r.Context(), `
								UPDATE customer_forms
								SET payload = $1::jsonb, updated_at = NOW()
								WHERE id = $2 AND tenant_id = $3
							`, []byte(newPayload), formID, claims.TenantID)
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "seans kaydı bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		h.logger.Error("update customer session failed", "tenant_id", claims.TenantID, "event_id", eventID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans kaydı güncellenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"updated": true, "id": eventID})
}

type scheduleNextSessionRequest struct {
	NextSessionStaffName *string `json:"next_session_staff_name"`
	NextSessionDate      *string `json:"next_session_date"`
	NextSessionTime      *string `json:"next_session_time"`
	NextSessionNote      *string `json:"next_session_note"`
}

// ScheduleNextSession handles PATCH /api/v1/packages/{id}/next-session.
// Accessible to salon_owner, reception, AND specialist so specialists can schedule
// the next session date/time/specialist/note without being able to edit package pricing or totals.
func (h *Handler) ScheduleNextSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}
	var req scheduleNextSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated packageDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			curRem       int
			curNextStaff string
			curNextDate  *string
			curNextTime  string
			curNextNote  string
		)
		if err := tx.QueryRow(r.Context(), `
			SELECT remaining_sessions, next_session_staff_name, to_char(next_session_date, 'YYYY-MM-DD'), next_session_time, next_session_note
			FROM packages
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, pkgID, claims.TenantID).Scan(&curRem, &curNextStaff, &curNextDate, &curNextTime, &curNextNote); err != nil {
			return err
		}

		if req.NextSessionStaffName != nil {
			curNextStaff = strings.TrimSpace(*req.NextSessionStaffName)
		}
		if req.NextSessionDate != nil {
			rawDate := strings.TrimSpace(*req.NextSessionDate)
			if rawDate == "" {
				curNextDate = nil
			} else {
				parsed, pErr := time.Parse("2006-01-02", rawDate)
				if pErr != nil {
					return errors.New("validation:sonraki seans tarihi YYYY-MM-DD formatında olmalıdır")
				}
				formatted := parsed.Format("2006-01-02")
				curNextDate = &formatted
			}
		}
		if req.NextSessionTime != nil {
			curNextTime = strings.TrimSpace(*req.NextSessionTime)
		}
		if req.NextSessionNote != nil {
			curNextNote = strings.TrimSpace(*req.NextSessionNote)
		}
		if curRem == 0 {
			curNextStaff = ""
			curNextDate = nil
			curNextTime = ""
			curNextNote = ""
		}

		var rawZonesOut []byte
		if err := tx.QueryRow(r.Context(), `
			UPDATE packages
			SET next_session_staff_name = $1,
			    next_session_date = $2::date,
			    next_session_time = $3,
			    next_session_note = $4
			WHERE id = $5 AND tenant_id = $6
			RETURNING id, tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
			          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, next_session_staff_name,
			          to_char(next_session_date, 'YYYY-MM-DD'), next_session_time, next_session_note, created_at
		`, curNextStaff, curNextDate, curNextTime, curNextNote, pkgID, claims.TenantID).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID, &updated.SubType, &updated.BundleID,
			&updated.TotalSessions, &updated.RemainingSessions,
			&updated.PackagePrice, &updated.UnitListPriceSnapshot, &updated.Status, &rawZonesOut, &updated.AssignedStaffName, &updated.NextSessionStaffName,
			&updated.NextSessionDate, &updated.NextSessionTime, &updated.NextSessionNote, &updated.CreatedAt,
		); err != nil {
			return err
		}
		updated.ZoneNames = unmarshalZoneNames(rawZonesOut)
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		h.logger.Error("schedule next session failed", "tenant_id", claims.TenantID, "package_id", pkgID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "sonraki seans planlanamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}
