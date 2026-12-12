package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/crypto"
	"salon-saas/internal/database"
	"salon-saas/internal/notification/email"
	"salon-saas/internal/notification/whatsapp"
)

var errPermanent = errors.New("permanent job error")

// PoolConfig controls worker concurrency and polling intervals.
type PoolConfig struct {
	Concurrency  int
	PollInterval time.Duration
	LockTimeout  time.Duration
}

// Pool runs concurrent goroutine workers executing queued WhatsApp and email jobs.
type Pool struct {
	db          *database.DB
	queue       *Queue
	encryptor   *crypto.Encryptor
	waClient    *whatsapp.Client
	emailSender email.Sender
	cfg         PoolConfig
	logger      *slog.Logger
}

// NewPool creates a goroutine worker pool backed by PostgreSQL SKIP LOCKED queue.
func NewPool(
	db *database.DB,
	queue *Queue,
	encryptor *crypto.Encryptor,
	waClient *whatsapp.Client,
	emailSender email.Sender,
	cfg PoolConfig,
	logger *slog.Logger,
) *Pool {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.LockTimeout <= 0 {
		cfg.LockTimeout = 5 * time.Minute
	}
	return &Pool{
		db:          db,
		queue:       queue,
		encryptor:   encryptor,
		waClient:    waClient,
		emailSender: emailSender,
		cfg:         cfg,
		logger:      logger,
	}
}

// Start launches all worker goroutines and a stale-lock recovery loop.
// It blocks until ctx is cancelled and all in-flight jobs finish cleanly.
func (p *Pool) Start(ctx context.Context) {
	var wg sync.WaitGroup

	// Stale lock recovery goroutine.
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				n, err := p.queue.RecoverStaleLocks(ctx, p.cfg.LockTimeout)
				if err != nil {
					p.logger.Error("recover stale job locks failed", "error", err)
				} else if n > 0 {
					p.logger.Warn("recovered_stale_jobs", "count", n)
				}
			}
		}
	}()

	// Worker goroutines.
	for i := 0; i < p.cfg.Concurrency; i++ {
		workerID := fmt.Sprintf("worker-%d-%s", i+1, uuid.NewString()[:8])
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			p.runWorker(ctx, id)
		}(workerID)
	}

	p.logger.Info("worker_pool_started", "concurrency", p.cfg.Concurrency, "poll_interval", p.cfg.PollInterval.String())
	wg.Wait()
	p.logger.Info("worker_pool_stopped")
}

func (p *Pool) runWorker(ctx context.Context, workerID string) {
	for {
		if ctx.Err() != nil {
			return
		}

		job, err := p.queue.ClaimNext(ctx, workerID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			p.logger.Error("claim job failed", "worker_id", workerID, "error", err)
			sleepContext(ctx, p.cfg.PollInterval)
			continue
		}

		if job == nil {
			sleepContext(ctx, p.cfg.PollInterval)
			continue
		}

		p.executeJob(ctx, workerID, job)
	}
}

func (p *Pool) executeJob(ctx context.Context, workerID string, job *Job) {
	jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var err error
	switch job.JobType {
	case JobTypeSendWhatsAppReminder:
		err = p.handleWhatsAppReminder(jobCtx, job)
	case JobTypeSendEmailReminder:
		err = p.handleEmailReminder(jobCtx, job)
	default:
		err = fmt.Errorf("%w: unknown job type %s", errPermanent, job.JobType)
	}

	if err == nil {
		if markErr := p.queue.MarkCompleted(context.Background(), job.ID); markErr != nil {
			p.logger.Error("mark job completed failed", "job_id", job.ID, "error", markErr)
		}
		return
	}

	permanent := errors.Is(err, errPermanent)
	p.logger.Warn("job_execution_failed",
		"worker_id", workerID,
		"job_id", job.ID,
		"tenant_id", job.TenantID,
		"job_type", job.JobType,
		"attempt", job.Attempts,
		"permanent", permanent,
		"error", err,
	)

	if markErr := p.queue.MarkFailed(context.Background(), job, permanent, err.Error()); markErr != nil {
		p.logger.Error("mark job failed error", "job_id", job.ID, "error", markErr)
	}
}

type reminderContextData struct {
	SalonName      string
	SalonTimezone  string
	CustomerID     uuid.UUID
	CustomerName   string
	CustomerPhone  string
	CustomerWAID   *string
	CustomerEmail  *string
	WhatsAppOptIn  bool
	EmailOptIn     bool
	ServiceName    string
	StartAt        time.Time
	AptStatus      string
	PhoneNumberID  string
	EncryptedToken []byte
	WAIsVerified   bool
	HasWAConfig    bool
}

func (p *Pool) loadReminderContext(ctx context.Context, tenantID, appointmentID uuid.UUID) (*reminderContextData, error) {
	var d reminderContextData
	err := p.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT t.name, t.timezone,
			       c.id, c.full_name, c.phone, c.wa_id, c.email, c.whatsapp_opt_in, c.email_opt_in,
			       s.name, a.start_at, a.status
			FROM appointments a
			JOIN tenants t ON t.id = a.tenant_id
			JOIN customers c ON c.id = a.customer_id
			JOIN services s ON s.id = a.service_id
			WHERE a.id = $1 AND a.tenant_id = $2
		`, appointmentID, tenantID).Scan(
			&d.SalonName, &d.SalonTimezone,
			&d.CustomerID, &d.CustomerName, &d.CustomerPhone, &d.CustomerWAID, &d.CustomerEmail,
			&d.WhatsAppOptIn, &d.EmailOptIn,
			&d.ServiceName, &d.StartAt, &d.AptStatus,
		); err != nil {
			return err
		}

		err := tx.QueryRow(ctx, `
			SELECT phone_number_id, access_token_encrypted, is_verified
			FROM tenant_whatsapp_configs
			WHERE tenant_id = $1
		`, tenantID).Scan(&d.PhoneNumberID, &d.EncryptedToken, &d.WAIsVerified)
		if err == nil {
			d.HasWAConfig = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (p *Pool) handleWhatsAppReminder(ctx context.Context, job *Job) error {
	var payload ReminderJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("%w: invalid whatsapp job payload: %v", errPermanent, err)
	}

	data, err := p.loadReminderContext(ctx, job.TenantID, payload.AppointmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	// Skip if appointment is no longer active.
	if data.AptStatus != "pending" && data.AptStatus != "confirmed" {
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "skipped", "", "appointment is "+data.AptStatus)
		return nil
	}

	// If customer opted out of WhatsApp, skip WhatsApp and trigger email fallback.
	if !data.WhatsAppOptIn {
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "skipped", "", "customer whatsapp_opt_in=false")
		_ = p.queue.EnqueueEmailFallback(ctx, job.TenantID, payload.AppointmentID, payload.ReminderKind, "whatsapp opt-out")
		return nil
	}

	// If salon hasn't configured/verified WhatsApp, log failure and fall back to email.
	if !data.HasWAConfig || !data.WAIsVerified || len(data.EncryptedToken) == 0 {
		reason := "tenant whatsapp configuration missing or unverified"
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "failed", "", reason)
		_ = p.queue.EnqueueEmailFallback(ctx, job.TenantID, payload.AppointmentID, payload.ReminderKind, reason)
		return fmt.Errorf("%w: %s", errPermanent, reason)
	}

	accessToken, err := p.encryptor.Decrypt(data.EncryptedToken, job.TenantID.String())
	if err != nil {
		reason := "failed to decrypt tenant whatsapp access token"
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "failed", "", reason)
		_ = p.queue.EnqueueEmailFallback(ctx, job.TenantID, payload.AppointmentID, payload.ReminderKind, reason)
		return fmt.Errorf("%w: %v", errPermanent, err)
	}

	localizedTime := formatInTimezone(data.StartAt, data.SalonTimezone)
	res, sendErr := p.waClient.SendAppointmentReminder(ctx, whatsapp.ReminderParams{
		PhoneNumberID:  data.PhoneNumberID,
		AccessToken:    accessToken,
		RecipientPhone: data.CustomerPhone,
		AppointmentID:  payload.AppointmentID,
		CustomerName:   data.CustomerName,
		SalonName:      data.SalonName,
		ServiceName:    data.ServiceName,
		AppointmentAt:  localizedTime,
	})
	if sendErr != nil {
		var apiErr *whatsapp.APIError
		isPermanent := errors.As(sendErr, &apiErr) && apiErr.IsNonRetryable()
		isLastAttempt := job.Attempts >= job.MaxAttempts

		if isPermanent || isLastAttempt {
			_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "failed", "", sendErr.Error())
			_ = p.queue.EnqueueEmailFallback(ctx, job.TenantID, payload.AppointmentID, payload.ReminderKind, sendErr.Error())
			if isPermanent {
				return fmt.Errorf("%w: %v", errPermanent, sendErr)
			}
		}
		return sendErr
	}

	// Mark notification sent and persist returned wa_id if customer didn't have one yet.
	if err := p.db.WithTenantTx(ctx, job.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE notification_logs
			SET status = 'sent',
			    provider_message_id = $1,
			    sent_at = NOW(),
			    error_detail = NULL
			WHERE tenant_id = $2 AND idempotency_key = $3
		`, res.MessageID, job.TenantID, job.IdempotencyKey); err != nil {
			return err
		}
		if res.WAID != "" && (data.CustomerWAID == nil || *data.CustomerWAID == "") {
			_, _ = tx.Exec(ctx, `
				UPDATE customers SET wa_id = $1 WHERE id = $2 AND tenant_id = $3
			`, res.WAID, data.CustomerID, job.TenantID)
		}
		return nil
	}); err != nil {
		return err
	}

	p.logger.Info("whatsapp_reminder_sent",
		"tenant_id", job.TenantID,
		"appointment_id", payload.AppointmentID,
		"wamid", res.MessageID,
	)
	return nil
}

func (p *Pool) handleEmailReminder(ctx context.Context, job *Job) error {
	var payload ReminderJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("%w: invalid email job payload: %v", errPermanent, err)
	}

	data, err := p.loadReminderContext(ctx, job.TenantID, payload.AppointmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	if data.AptStatus != "pending" && data.AptStatus != "confirmed" {
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "skipped", "", "appointment is "+data.AptStatus)
		return nil
	}

	if !data.EmailOptIn || data.CustomerEmail == nil || strings.TrimSpace(*data.CustomerEmail) == "" {
		_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "skipped", "", "customer has email_opt_in=false or empty email")
		return nil
	}

	msg := email.BuildAppointmentReminderEmail(*data.CustomerEmail, email.ReminderData{
		SalonName:     data.SalonName,
		CustomerName:  data.CustomerName,
		ServiceName:   data.ServiceName,
		AppointmentAt: formatInTimezone(data.StartAt, data.SalonTimezone),
		ReminderKind:  payload.ReminderKind,
	})

	providerMsgID, sendErr := p.emailSender.Send(ctx, msg)
	if sendErr != nil {
		if job.Attempts >= job.MaxAttempts {
			_ = p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "failed", "", sendErr.Error())
		}
		return sendErr
	}

	if err := p.updateNotificationLog(ctx, job.TenantID, job.IdempotencyKey, "sent", providerMsgID, ""); err != nil {
		return err
	}

	p.logger.Info("email_reminder_sent",
		"tenant_id", job.TenantID,
		"appointment_id", payload.AppointmentID,
		"provider_message_id", providerMsgID,
	)
	return nil
}

func (p *Pool) updateNotificationLog(ctx context.Context, tenantID uuid.UUID, idempotencyKey, status, providerMsgID, errDetail string) error {
	return p.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var msgIDPtr, errPtr *string
		if providerMsgID != "" {
			msgIDPtr = &providerMsgID
		}
		if errDetail != "" {
			errPtr = &errDetail
		}
		_, err := tx.Exec(ctx, `
			UPDATE notification_logs
			SET status = $1,
			    provider_message_id = COALESCE($2, provider_message_id),
			    error_detail = COALESCE($3, error_detail),
			    sent_at = CASE WHEN $1 = 'sent' THEN NOW() ELSE sent_at END
			WHERE tenant_id = $4 AND idempotency_key = $5
		`, status, msgIDPtr, errPtr, tenantID, idempotencyKey)
		return err
	})
}

func formatInTimezone(t time.Time, tzName string) string {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.FixedZone("TRT", 3*3600)
	}
	return t.In(loc).Format("02.01.2006 15:04")
}

func sleepContext(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
