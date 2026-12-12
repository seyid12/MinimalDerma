package worker

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

// AdminHandler exposes tenant-scoped notification logs and dead-letter job retry endpoints.
type AdminHandler struct {
	db     *database.DB
	logger *slog.Logger
}

// NewAdminHandler builds a notification/job observability HTTP handler.
func NewAdminHandler(db *database.DB, logger *slog.Logger) *AdminHandler {
	return &AdminHandler{db: db, logger: logger}
}

type notificationLogDTO struct {
	ID                uuid.UUID  `json:"id"`
	AppointmentID     uuid.UUID  `json:"appointment_id"`
	CustomerName      string     `json:"customer_name"`
	CustomerPhone     string     `json:"customer_phone"`
	Channel           string     `json:"channel"`
	ProviderMessageID *string    `json:"provider_message_id,omitempty"`
	IdempotencyKey    string     `json:"idempotency_key"`
	Status            string     `json:"status"`
	ErrorDetail       *string    `json:"error_detail,omitempty"`
	SentAt            *time.Time `json:"sent_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type jobDTO struct {
	ID             uuid.UUID       `json:"id"`
	JobType        string          `json:"job_type"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotency_key"`
	Status         string          `json:"status"`
	Attempts       int             `json:"attempts"`
	MaxAttempts    int             `json:"max_attempts"`
	RunAt          time.Time       `json:"run_at"`
	LastError      *string         `json:"last_error,omitempty"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// ListNotificationLogs handles GET /api/v1/notifications/logs.
func (h *AdminHandler) ListNotificationLogs(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]notificationLogDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT n.id, n.appointment_id, c.full_name, c.phone,
			       n.channel, n.provider_message_id, n.idempotency_key,
			       n.status, n.error_detail, n.sent_at, n.created_at
			FROM notification_logs n
			JOIN appointments a ON a.id = n.appointment_id
			JOIN customers c ON c.id = a.customer_id
			WHERE n.tenant_id = $1
			ORDER BY n.created_at DESC
			LIMIT 100
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d notificationLogDTO
			if err := rows.Scan(
				&d.ID, &d.AppointmentID, &d.CustomerName, &d.CustomerPhone,
				&d.Channel, &d.ProviderMessageID, &d.IdempotencyKey,
				&d.Status, &d.ErrorDetail, &d.SentAt, &d.CreatedAt,
			); err != nil {
				return err
			}
			items = append(items, d)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list notification logs failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list notification logs")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ListJobs handles GET /api/v1/notifications/jobs[?status=dead].
func (h *AdminHandler) ListJobs(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	items := make([]jobDTO, 0)

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var (
			rows pgx.Rows
			err  error
		)
		if statusFilter != "" {
			rows, err = tx.Query(r.Context(), `
				SELECT id, job_type, payload, idempotency_key, status, attempts, max_attempts, run_at, last_error, updated_at
				FROM job_queue
				WHERE tenant_id = $1 AND status = $2
				ORDER BY updated_at DESC
				LIMIT 100
			`, claims.TenantID, statusFilter)
		} else {
			rows, err = tx.Query(r.Context(), `
				SELECT id, job_type, payload, idempotency_key, status, attempts, max_attempts, run_at, last_error, updated_at
				FROM job_queue
				WHERE tenant_id = $1
				ORDER BY updated_at DESC
				LIMIT 100
			`, claims.TenantID)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j jobDTO
			if err := rows.Scan(
				&j.ID, &j.JobType, &j.Payload, &j.IdempotencyKey,
				&j.Status, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.LastError, &j.UpdatedAt,
			); err != nil {
				return err
			}
			items = append(items, j)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list jobs failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to list notification jobs")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// RetryJob handles POST /api/v1/notifications/jobs/{id}/retry.
// Resets a dead or failed tenant job back to 'pending' for immediate worker pickup.
func (h *AdminHandler) RetryJob(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	jobID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid job id")
		return
	}

	var rowsAffected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `
			UPDATE job_queue
			SET status = 'pending',
			    attempts = 0,
			    run_at = NOW(),
			    locked_at = NULL,
			    locked_by = NULL,
			    last_error = NULL,
			    updated_at = NOW()
			WHERE id = $1 AND tenant_id = $2 AND status IN ('dead', 'failed')
		`, jobID, claims.TenantID)
		if err != nil {
			return err
		}
		rowsAffected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("retry job failed", "tenant_id", claims.TenantID, "job_id", jobID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to requeue job")
		return
	}
	if rowsAffected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "requeueable dead/failed job not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"requeued": true, "id": jobID})
}
