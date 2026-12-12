package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/database"
)

const (
	JobTypeSendWhatsAppReminder = "send_whatsapp_reminder"
	JobTypeSendEmailReminder    = "send_email_reminder"

	ReminderKind24h = "reminder_24h"
	ReminderKind2h  = "reminder_2h"
)

// ReminderJobPayload is serialized into job_queue.payload JSONB.
type ReminderJobPayload struct {
	AppointmentID  uuid.UUID `json:"appointment_id"`
	ReminderKind   string    `json:"reminder_kind"`
	FallbackReason string    `json:"fallback_reason,omitempty"`
}

// Job represents a claimed record from PostgreSQL job_queue.
type Job struct {
	ID             uuid.UUID
	TenantID       uuid.UUID
	JobType        string
	Payload        json.RawMessage
	IdempotencyKey string
	Attempts       int
	MaxAttempts    int
}

// Queue manages durable PostgreSQL job enqueueing and SKIP LOCKED claiming.
type Queue struct {
	db *database.DB
}

// NewQueue constructs a PostgreSQL-backed durable job queue.
func NewQueue(db *database.DB) *Queue {
	return &Queue{db: db}
}

// BuildIdempotencyKey constructs deterministic keys preventing duplicate sends.
func BuildIdempotencyKey(appointmentID uuid.UUID, reminderKind, channel string) string {
	return fmt.Sprintf("apt:%s:%s:%s", appointmentID.String(), reminderKind, channel)
}

// BackoffDuration calculates capped exponential retry delay for failed jobs.
func BackoffDuration(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	sec := 15.0 * math.Pow(2, float64(attempts-1))
	d := time.Duration(sec) * time.Second
	const maxBackoff = 30 * time.Minute
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

// EnqueueTx inserts a job inside an existing transaction with idempotency deduplication.
func (q *Queue) EnqueueTx(
	ctx context.Context,
	tx pgx.Tx,
	tenantID uuid.UUID,
	jobType string,
	idempotencyKey string,
	payload any,
	runAt time.Time,
) error {
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	if runAt.IsZero() {
		runAt = time.Now().UTC()
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO job_queue (tenant_id, job_type, payload, idempotency_key, status, run_at)
		VALUES ($1, $2, $3, $4, 'pending', $5)
		ON CONFLICT (idempotency_key) DO NOTHING
	`, tenantID, jobType, rawPayload, idempotencyKey, runAt.UTC())
	return err
}

// EnqueueEmailFallback checks whether the appointment's customer opted into email
// notifications and has a valid email address. If so, it logs and enqueues a fallback
// transactional email job idempotently.
func (q *Queue) EnqueueEmailFallback(ctx context.Context, tenantID, appointmentID uuid.UUID, reminderKind, reason string) error {
	if reminderKind == "" {
		reminderKind = ReminderKind24h
	}
	idempotencyKey := BuildIdempotencyKey(appointmentID, reminderKind, "email_fallback")

	return q.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			emailOptIn bool
			emailAddr  *string
			aptStatus  string
		)
		err := tx.QueryRow(ctx, `
			SELECT c.email_opt_in, c.email, a.status
			FROM appointments a
			JOIN customers c ON c.id = a.customer_id
			WHERE a.id = $1 AND a.tenant_id = $2
		`, appointmentID, tenantID).Scan(&emailOptIn, &emailAddr, &aptStatus)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}

		if aptStatus != "pending" && aptStatus != "confirmed" {
			return nil
		}

		if !emailOptIn || emailAddr == nil || strings.TrimSpace(*emailAddr) == "" {
			skipReason := "customer has email_opt_in=false or missing email address"
			_, err = tx.Exec(ctx, `
				INSERT INTO notification_logs (tenant_id, appointment_id, channel, idempotency_key, status, error_detail)
				VALUES ($1, $2, 'email', $3, 'skipped', $4)
				ON CONFLICT (idempotency_key) DO NOTHING
			`, tenantID, appointmentID, idempotencyKey, skipReason)
			return err
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO notification_logs (tenant_id, appointment_id, channel, idempotency_key, status, error_detail)
			VALUES ($1, $2, 'email', $3, 'queued', $4)
			ON CONFLICT (idempotency_key) DO NOTHING
		`, tenantID, appointmentID, idempotencyKey, "fallback reason: "+reason); err != nil {
			return err
		}

		return q.EnqueueTx(ctx, tx, tenantID, JobTypeSendEmailReminder, idempotencyKey, ReminderJobPayload{
			AppointmentID:  appointmentID,
			ReminderKind:   reminderKind,
			FallbackReason: reason,
		}, time.Now().UTC())
	})
}

// ClaimNext atomically claims the oldest ready job using SELECT ... FOR UPDATE SKIP LOCKED
// via the narrow SECURITY DEFINER function sys_claim_next_job().
// Returns (nil, nil) when no jobs are ready.
func (q *Queue) ClaimNext(ctx context.Context, workerID string) (*Job, error) {
	var j Job
	err := q.db.Pool.QueryRow(ctx, `
		SELECT id, tenant_id, job_type, payload, idempotency_key, attempts, max_attempts
		FROM sys_claim_next_job($1)
	`, workerID).Scan(
		&j.ID, &j.TenantID, &j.JobType, &j.Payload, &j.IdempotencyKey, &j.Attempts, &j.MaxAttempts,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// MarkCompleted marks a claimed job as successfully completed.
func (q *Queue) MarkCompleted(ctx context.Context, jobID uuid.UUID) error {
	_, err := q.db.Pool.Exec(ctx, `SELECT sys_complete_job($1)`, jobID)
	return err
}

// MarkFailed either schedules a retry with exponential backoff or moves the job to 'dead'.
func (q *Queue) MarkFailed(ctx context.Context, j *Job, permanent bool, errMsg string) error {
	isPermanent := permanent || j.Attempts >= j.MaxAttempts
	nextRun := time.Now().UTC().Add(BackoffDuration(j.Attempts))
	_, err := q.db.Pool.Exec(ctx, `SELECT sys_fail_job($1, $2, $3, $4)`, j.ID, isPermanent, nextRun, errMsg)
	return err
}

// RecoverStaleLocks unlocks jobs stuck in 'processing' longer than lockTimeout
// (e.g., if a process crashed mid-job).
func (q *Queue) RecoverStaleLocks(ctx context.Context, lockTimeout time.Duration) (int64, error) {
	if lockTimeout <= 0 {
		lockTimeout = 5 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-lockTimeout)
	var affected int64
	err := q.db.Pool.QueryRow(ctx, `SELECT sys_recover_stale_jobs($1)`, cutoff).Scan(&affected)
	return affected, err
}
