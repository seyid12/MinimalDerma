package worker

import (
	"context"
	"log/slog"
	"time"

	"salon-saas/internal/database"
)

// ReminderScheduler scans active tenants every 5 minutes (configurable) for
// appointments approaching their 24-hour or 2-hour reminder window and enqueues
// idempotent WhatsApp reminder jobs into the PostgreSQL job queue.
type ReminderScheduler struct {
	db       *database.DB
	queue    *Queue
	interval time.Duration
	logger   *slog.Logger
}

// NewReminderScheduler creates a reminder scheduler.
func NewReminderScheduler(db *database.DB, queue *Queue, interval time.Duration, logger *slog.Logger) *ReminderScheduler {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &ReminderScheduler{
		db:       db,
		queue:    queue,
		interval: interval,
		logger:   logger,
	}
}

// Run blocks until ctx is cancelled, polling on every interval tick.
func (s *ReminderScheduler) Run(ctx context.Context) {
	s.logger.Info("reminder_scheduler_started", "interval", s.interval.String())

	// Execute an initial scan shortly after startup.
	s.tick(ctx)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("reminder_scheduler_stopped")
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *ReminderScheduler) tick(ctx context.Context) {
	c24, err := s.scheduleDue24h(ctx)
	if err != nil {
		s.logger.Error("schedule 24h reminders failed", "error", err)
	}
	c2, err := s.scheduleDue2h(ctx)
	if err != nil {
		s.logger.Error("schedule 2h reminders failed", "error", err)
	}
	if c24 > 0 || c2 > 0 {
		s.logger.Info("reminders_enqueued", "count_24h", c24, "count_2h", c2)
	}
}

// scheduleDue24h atomically claims upcoming appointments whose start_at is
// between 2 hours and 24h+5m from now via sys_schedule_due_reminders().
func (s *ReminderScheduler) scheduleDue24h(ctx context.Context) (int, error) {
	var scheduled int
	err := s.db.Pool.QueryRow(ctx, `SELECT sys_schedule_due_reminders($1, $2)`, ReminderKind24h, 200).Scan(&scheduled)
	return scheduled, err
}

// scheduleDue2h atomically claims upcoming appointments whose start_at is
// within the next 2h+5m via sys_schedule_due_reminders().
func (s *ReminderScheduler) scheduleDue2h(ctx context.Context) (int, error) {
	var scheduled int
	err := s.db.Pool.QueryRow(ctx, `SELECT sys_schedule_due_reminders($1, $2)`, ReminderKind2h, 200).Scan(&scheduled)
	return scheduled, err
}
