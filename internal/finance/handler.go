package finance

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

// Handler exposes REST endpoints for cash register, cari receivables,
// multi-method split collections, and package cancellation/refund settlements.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler creates a finance HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{
		svc:    svc,
		logger: logger,
	}
}

// CreatePackageSale handles POST /api/v1/finance/package-sales.
func (h *Handler) CreatePackageSale(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req PackageSaleInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	rec, err := h.svc.CreatePackageSale(r.Context(), claims.TenantID, claims.UserID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "create package sale", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, rec)
}

// CreateReceivable handles POST /api/v1/finance/receivables.
func (h *Handler) CreateReceivable(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req ReceivableInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	rec, err := h.svc.CreateReceivable(r.Context(), claims.TenantID, claims.UserID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "create receivable", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, rec)
}

// ListReceivables handles GET /api/v1/finance/receivables[?customer_id=...&only_open=true&limit=...&offset=...].
func (h *Handler) ListReceivables(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var custFilter *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("customer_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid customer_id")
			return
		}
		custFilter = &id
	}
	onlyOpen := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("only_open")), "true")
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > 5000 {
		limit = 5000
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}

	items, total, err := h.svc.ListReceivablesPaged(r.Context(), claims.TenantID, custFilter, onlyOpen, limit, offset)
	if err != nil {
		h.writeError(w, claims.TenantID, "list receivables", err)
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

// ListInstallments handles GET /api/v1/finance/installments?filter=overdue|open|paid&limit=50&offset=0.
func (h *Handler) ListInstallments(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}

	page, err := h.svc.ListInstallments(r.Context(), claims.TenantID, filter, limit, offset)
	if err != nil {
		h.writeError(w, claims.TenantID, "list installments", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// RecordPayment handles POST /api/v1/finance/payments.
func (h *Handler) RecordPayment(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req RecordPaymentInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	txDTO, err := h.svc.RecordPayment(r.Context(), claims.TenantID, claims.UserID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "record payment", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, txDTO)
}

// GetCustomerLedger handles GET /api/v1/finance/customers/{id}/ledger.
func (h *Handler) GetCustomerLedger(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	customerID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	ledger, err := h.svc.GetCustomerLedger(r.Context(), claims.TenantID, customerID)
	if err != nil {
		h.writeError(w, claims.TenantID, "get customer ledger", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ledger)
}

// GetCashRegisterReport handles GET /api/v1/finance/cash-register?from=YYYY-MM-DD&to=YYYY-MM-DD.
func (h *Handler) GetCashRegisterReport(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	rawFrom := strings.TrimSpace(r.URL.Query().Get("from"))
	rawTo := strings.TrimSpace(r.URL.Query().Get("to"))

	report, err := h.svc.GetCashRegisterReport(r.Context(), claims.TenantID, rawFrom, rawTo)
	if err != nil {
		h.writeError(w, claims.TenantID, "cash register report", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, report)
}

// PreviewPackageSettlement handles GET /api/v1/packages/{id}/settlement-preview[?unit_list_price=...].
func (h *Handler) PreviewPackageSettlement(w http.ResponseWriter, r *http.Request) {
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

	var overridePrice *float64
	if raw := strings.TrimSpace(r.URL.Query().Get("unit_list_price")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "unit_list_price must be a non-negative number")
			return
		}
		overridePrice = &v
	}

	preview, err := h.svc.PreviewPackageSettlement(r.Context(), claims.TenantID, pkgID, overridePrice)
	if err != nil {
		h.writeError(w, claims.TenantID, "preview package settlement", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, preview)
}

// SettleCancelPackage handles POST /api/v1/packages/{id}/settle-cancel.
func (h *Handler) SettleCancelPackage(w http.ResponseWriter, r *http.Request) {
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

	var req SettleCancelPackageInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	result, err := h.svc.SettleCancelPackage(r.Context(), claims.TenantID, claims.UserID, pkgID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "settle cancel package", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// PreviewBundleSettlement handles GET /api/v1/packages/bundles/{bundleId}/settlement-preview.
func (h *Handler) PreviewBundleSettlement(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	bundleID, err := uuid.Parse(chi.URLParam(r, "bundleId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid bundle id")
		return
	}

	includeProducts := true
	if raw := strings.TrimSpace(r.URL.Query().Get("include_products")); raw == "false" || raw == "0" {
		includeProducts = false
	}

	overrides := make(map[uuid.UUID]float64)
	if rawOv := strings.TrimSpace(r.URL.Query().Get("overrides")); rawOv != "" {
		for _, pair := range strings.Split(rawOv, ",") {
			parts := strings.SplitN(strings.TrimSpace(pair), ":", 2)
			if len(parts) != 2 {
				continue
			}
			pid, pErr := uuid.Parse(strings.TrimSpace(parts[0]))
			val, vErr := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if pErr == nil && vErr == nil && val >= 0 {
				overrides[pid] = val
			}
		}
	}

	preview, err := h.svc.PreviewBundleSettlement(r.Context(), claims.TenantID, bundleID, overrides, includeProducts)
	if err != nil {
		h.writeError(w, claims.TenantID, "preview bundle settlement", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, preview)
}

// SettleCancelBundle handles POST /api/v1/packages/bundles/{bundleId}/settle-cancel.
func (h *Handler) SettleCancelBundle(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	bundleID, err := uuid.Parse(chi.URLParam(r, "bundleId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid bundle id")
		return
	}

	var req SettleCancelBundleInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	result, err := h.svc.SettleCancelBundle(r.Context(), claims.TenantID, claims.UserID, bundleID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "settle cancel bundle", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// UpdateInstallment handles PATCH /api/v1/finance/installments/{id}.
func (h *Handler) UpdateInstallment(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	instID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid installment id")
		return
	}
	var req UpdateInstallmentInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := h.svc.UpdateInstallment(r.Context(), claims.TenantID, instID, req); err != nil {
		h.writeError(w, claims.TenantID, "update installment", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"updated": true, "id": instID})
}

// DeleteInstallment handles DELETE /api/v1/finance/installments/{id}.
func (h *Handler) DeleteInstallment(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	instID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid installment id")
		return
	}
	if err := h.svc.DeleteInstallment(r.Context(), claims.TenantID, instID); err != nil {
		h.writeError(w, claims.TenantID, "delete installment", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": instID})
}

// DeleteReceivable handles DELETE /api/v1/finance/receivables/{id}.
func (h *Handler) DeleteReceivable(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	recID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid receivable id")
		return
	}
	if err := h.svc.DeleteReceivable(r.Context(), claims.TenantID, recID); err != nil {
		h.writeError(w, claims.TenantID, "delete receivable", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": recID})
}

// GetPaymentReceipt handles GET /api/v1/finance/payments/{id}/receipt.
func (h *Handler) GetPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid payment id")
		return
	}
	rec, err := h.svc.GetPaymentReceipt(r.Context(), claims.TenantID, txID)
	if err != nil {
		h.writeError(w, claims.TenantID, "get payment receipt", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rec)
}

// PutPaymentReceipt handles PUT /api/v1/finance/payments/{id}/receipt.
func (h *Handler) PutPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid payment id")
		return
	}
	var req UploadReceiptInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	rec, err := h.svc.UpsertPaymentReceipt(r.Context(), claims.TenantID, txID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "upsert payment receipt", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rec)
}

// DeletePaymentReceipt handles DELETE /api/v1/finance/payments/{id}/receipt.
func (h *Handler) DeletePaymentReceipt(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid payment id")
		return
	}
	if err := h.svc.DeletePaymentReceipt(r.Context(), claims.TenantID, txID); err != nil {
		h.writeError(w, claims.TenantID, "delete payment receipt", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": txID})
}

// DeletePayment handles DELETE /api/v1/finance/payments/{id} (undoes a mistaken payment or refund).
func (h *Handler) DeletePayment(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid payment id")
		return
	}
	if err := h.svc.DeletePayment(r.Context(), claims.TenantID, txID); err != nil {
		h.writeError(w, claims.TenantID, "delete payment", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": txID})
}

// RefundPayment handles POST /api/v1/finance/payments/{id}/refund (records partial or full refund).
func (h *Handler) RefundPayment(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid payment id")
		return
	}
	var req RefundPaymentInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	dto, err := h.svc.RefundPayment(r.Context(), claims.TenantID, claims.UserID, txID, req)
	if err != nil {
		h.writeError(w, claims.TenantID, "refund payment", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, dto)
}

func (h *Handler) writeError(w http.ResponseWriter, tenantID uuid.UUID, op string, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrValidation):
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrOverpayment), errors.Is(err, ErrAlreadySettled), errors.Is(err, ErrReceivableNotActive):
		httpx.WriteError(w, http.StatusConflict, "finance_conflict", err.Error())
	default:
		h.logger.Error(op+" failed", "tenant_id", tenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to process finance request")
	}
}
