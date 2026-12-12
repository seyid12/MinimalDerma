package appointment

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

// Handler exposes REST endpoints for appointment scheduling and status updates.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler creates an appointment HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	return &Handler{
		svc:    svc,
		logger: logger,
	}
}

// Create handles POST /api/v1/appointments.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req CreateInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	apt, err := h.svc.Create(r.Context(), claims.TenantID, req)
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "create appointment", err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, apt)
}

// Get handles GET /api/v1/appointments/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid appointment id")
		return
	}

	apt, err := h.svc.GetByID(r.Context(), claims.TenantID, id)
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "get appointment", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, apt)
}

// GetSlip handles GET /api/v1/appointments/{id}/slip for customer appointment card printing.
func (h *Handler) GetSlip(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid appointment id")
		return
	}

	slip, err := h.svc.GetSlip(r.Context(), claims.TenantID, id)
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "get appointment slip", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, slip)
}

// List handles GET /api/v1/appointments.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var filter ListFilter
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("from")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "from must be RFC3339 timestamp")
			return
		}
		filter.From = &t
	}
	if raw := strings.TrimSpace(q.Get("to")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "to must be RFC3339 timestamp")
			return
		}
		filter.To = &t
	}
	if raw := strings.TrimSpace(q.Get("resource_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid resource_id")
			return
		}
		filter.ResourceID = &id
	}
	if raw := strings.TrimSpace(q.Get("customer_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid customer_id")
			return
		}
		filter.CustomerID = &id
	}
	if raw := strings.TrimSpace(q.Get("status")); raw != "" {
		st := Status(raw)
		if !st.IsValid() {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid status filter")
			return
		}
		filter.Status = &st
	}

	items, err := h.svc.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "list appointments", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Reschedule handles PATCH /api/v1/appointments/{id}.
func (h *Handler) Reschedule(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid appointment id")
		return
	}

	var req RescheduleInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	apt, err := h.svc.Reschedule(r.Context(), claims.TenantID, id, req)
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "reschedule appointment", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, apt)
}

type updateStatusRequest struct {
	Status        Status  `json:"status"`
	SessionNotes  *string `json:"session_notes,omitempty"`
	ActualMinutes *int    `json:"actual_minutes,omitempty"`
}

// UpdateStatus handles PATCH /api/v1/appointments/{id}/status.
func (h *Handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid appointment id")
		return
	}

	var req updateStatusRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.ActualMinutes != nil && *req.ActualMinutes < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "actual_minutes must be >= 0")
		return
	}

	var specialistUserID *uuid.UUID
	if claims.Role == auth.RoleSpecialist {
		uid := claims.UserID
		specialistUserID = &uid
	}

	apt, err := h.svc.UpdateStatusWithOptions(r.Context(), claims.TenantID, id, req.Status, StatusUpdateOptions{
		SpecialistUserID: specialistUserID,
		SessionNotes:     req.SessionNotes,
		ActualMinutes:    req.ActualMinutes,
	})
	if err != nil {
		h.writeDomainError(w, claims.TenantID, "update appointment status", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, apt)
}

// Delete handles DELETE /api/v1/appointments/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid appointment id")
		return
	}

	if err := h.svc.Delete(r.Context(), claims.TenantID, id); err != nil {
		h.writeDomainError(w, claims.TenantID, "delete appointment", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (h *Handler) writeDomainError(w http.ResponseWriter, tenantID uuid.UUID, op string, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrForbiddenAppointment):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrCustomerNotFound), errors.Is(err, ErrServiceNotFound),
		errors.Is(err, ErrResourceNotFound), errors.Is(err, ErrPackageNotFound):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_reference", err.Error())
	case errors.Is(err, ErrResourceNotEligible):
		httpx.WriteError(w, http.StatusBadRequest, "resource_not_eligible", err.Error())
	case errors.Is(err, ErrTimeSlotConflict):
		httpx.WriteError(w, http.StatusConflict, "time_slot_conflict", err.Error())
	case errors.Is(err, ErrCustomerBlacklisted), errors.Is(err, ErrCannotDeleteAppointment):
		httpx.WriteError(w, http.StatusConflict, "operation_blocked", err.Error())
	case errors.Is(err, ErrInsufficientPackageSessions), errors.Is(err, ErrPackageFrozen), errors.Is(err, ErrControlSessionAlreadyBooked):
		httpx.WriteError(w, http.StatusConflict, "package_or_control_conflict", err.Error())
	case errors.Is(err, ErrInvalidStatus), errors.Is(err, ErrInvalidStatusTransition), errors.Is(err, ErrCannotReschedule),
		errors.Is(err, ErrControlSessionNotEligible), errors.Is(err, ErrControlSessionOutOfWindow):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_state", err.Error())
	default:
		h.logger.Error(op+" failed", "tenant_id", tenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to process appointment request")
	}
}
