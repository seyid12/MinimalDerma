package appointment

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/database"
)

func TestComputeTimeWindow(t *testing.T) {
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	end, blocked := ComputeTimeWindow(start, 45, 15)

	if !end.Equal(time.Date(2026, 12, 6, 10, 45, 0, 0, time.UTC)) {
		t.Fatalf("unexpected end_at: %v", end)
	}
	if !blocked.Equal(time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected blocked_until: %v", blocked)
	}
}

func TestControlSessionWindow(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	mainSession := time.Date(2026, 12, 6, 14, 0, 0, 0, loc)

	from, until := ComputeControlWindow(mainSession, 15, 20, loc)
	if from != "2026-12-21" || until != "2026-12-26" {
		t.Fatalf("unexpected control window: %s .. %s", from, until)
	}

	// Day 15 (inclusive) -> valid
	if err := ValidateControlWindow(time.Date(2026, 12, 21, 10, 0, 0, 0, loc), from, until, loc); err != nil {
		t.Fatalf("expected day 15 to be valid, got %v", err)
	}
	// Day 20 (inclusive) -> valid
	if err := ValidateControlWindow(time.Date(2026, 12, 26, 18, 0, 0, 0, loc), from, until, loc); err != nil {
		t.Fatalf("expected day 20 to be valid, got %v", err)
	}
	// Day 14 -> too early
	if err := ValidateControlWindow(time.Date(2026, 12, 20, 12, 0, 0, 0, loc), from, until, loc); !errors.Is(err, ErrControlSessionOutOfWindow) {
		t.Fatalf("expected ErrControlSessionOutOfWindow for day 14, got %v", err)
	}
	// Day 21 -> expired
	if err := ValidateControlWindow(time.Date(2026, 12, 27, 12, 0, 0, 0, loc), from, until, loc); !errors.Is(err, ErrControlSessionOutOfWindow) {
		t.Fatalf("expected ErrControlSessionOutOfWindow for day 21, got %v", err)
	}
}

func TestValidateTransition(t *testing.T) {
	validCases := [][2]Status{
		{StatusPending, StatusConfirmed},
		{StatusPending, StatusInProgress},
		{StatusPending, StatusCompleted},
		{StatusPending, StatusCancelled},
		{StatusPending, StatusNoShow},
		{StatusConfirmed, StatusInProgress},
		{StatusConfirmed, StatusCompleted},
		{StatusConfirmed, StatusCancelled},
		{StatusConfirmed, StatusNoShow},
		{StatusInProgress, StatusCompleted},
		{StatusInProgress, StatusCancelled},
		{StatusInProgress, StatusNoShow},
		{StatusCompleted, StatusCompleted}, // idempotent
	}
	for _, tc := range validCases {
		if err := ValidateTransition(tc[0], tc[1]); err != nil {
			t.Errorf("expected transition %s -> %s to succeed, got %v", tc[0], tc[1], err)
		}
	}

	invalidCases := [][2]Status{
		{StatusConfirmed, StatusPending},
		{StatusInProgress, StatusPending},
		{StatusInProgress, StatusConfirmed},
		{StatusCompleted, StatusCancelled},
		{StatusCompleted, StatusPending},
		{StatusCancelled, StatusConfirmed},
		{StatusNoShow, StatusCompleted},
	}
	for _, tc := range invalidCases {
		if err := ValidateTransition(tc[0], tc[1]); err == nil {
			t.Errorf("expected transition %s -> %s to fail", tc[0], tc[1])
		}
	}
}

func TestNormalizeResourceIDs_And_NextRecommendedDate(t *testing.T) {
	idA := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001")
	idB := uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000002")
	idC := uuid.MustParse("cccccccc-0000-0000-0000-000000000003")

	got := NormalizeResourceIDs(idC, []uuid.UUID{idB, idA, idC, uuid.Nil})
	if len(got) != 3 || got[0] != idA || got[1] != idB || got[2] != idC {
		t.Fatalf("expected sorted deduplicated [A, B, C], got %v", got)
	}

	loc := time.FixedZone("TRT", 3*3600)
	session := time.Date(2026, 12, 6, 15, 0, 0, 0, loc)
	// Face 4 weeks (28 days) -> 2027-01-03
	nextFace := ComputeNextRecommendedDate(session, 28, loc)
	if nextFace == nil || *nextFace != "2027-01-03" {
		t.Fatalf("expected 2027-01-03 for 28d face interval, got %v", nextFace)
	}
	// Body 6 weeks (42 days) -> 2027-01-17
	nextBody := ComputeNextRecommendedDate(session, 42, loc)
	if nextBody == nil || *nextBody != "2027-01-17" {
		t.Fatalf("expected 2027-01-17 for 42d body interval, got %v", nextBody)
	}
	if ComputeNextRecommendedDate(session, 0, loc) != nil {
		t.Fatalf("expected nil when interval is 0")
	}
}

func TestCanDeleteStatus(t *testing.T) {
	for _, protected := range []Status{StatusCompleted, StatusInProgress} {
		if err := CanDeleteStatus(protected); !errors.Is(err, ErrCannotDeleteAppointment) {
			t.Errorf("expected ErrCannotDeleteAppointment for %s, got %v", protected, err)
		}
	}
	for _, deletable := range []Status{StatusPending, StatusConfirmed, StatusCancelled, StatusNoShow} {
		if err := CanDeleteStatus(deletable); err != nil {
			t.Errorf("expected %s to be deletable, got %v", deletable, err)
		}
	}
}

func TestWriteDomainError_ForbiddenAppointmentReturns403(t *testing.T) {
	h := NewHandler(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	h.writeDomainError(rec, uuid.New(), "update appointment status", ErrForbiddenAppointment)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for ErrForbiddenAppointment, got %d", rec.Code)
	}

	rec2 := httptest.NewRecorder()
	h.writeDomainError(rec2, uuid.New(), "create appointment", ErrResourceNotEligible)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for ErrResourceNotEligible, got %d", rec2.Code)
	}

	primary := uuid.New()
	extraA := uuid.New()
	extraB := uuid.New()
	got := filterExtraServiceIDs(primary, []uuid.UUID{primary, extraA, uuid.Nil, extraB, extraA})
	if len(got) != 2 || got[0] != extraA || got[1] != extraB {
		t.Fatalf("unexpected filtered extra service IDs: %v", got)
	}
}

// TestIntegration_DoubleBooking_PackageDeduction_And_RLSIsolation verifies:
//  1. Concurrent bookings on the same resource within [start_at, end_at + buffer_min)
//     allow strictly one winner (FOR UPDATE + GiST exclusion constraint).
//  2. Completing an appointment atomically decrements packages.remaining_sessions by 1.
//  3. PostgreSQL RLS prevents Tenant B from reading Tenant A's appointment.
//
// Set TEST_DATABASE_URL (using non-superuser role salon_app) to execute against Postgres.
func TestIntegration_DoubleBooking_PackageDeduction_And_RLSIsolation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	db, err := database.New(ctx, database.Config{URL: dsn, MaxConns: 10, MinConns: 2})
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	defer db.Close()

	var tenantA, tenantB, customerA, serviceA, resourceA, packageA uuid.UUID
	slugSuffix := uuid.NewString()[:8]

	err = db.WithSystemTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO tenants (name, slug) VALUES ('Salon A', $1) RETURNING id`, "salon-a-"+slugSuffix).Scan(&tenantA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tenants (name, slug) VALUES ('Salon B', $1) RETURNING id`, "salon-b-"+slugSuffix).Scan(&tenantB); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO customers (tenant_id, full_name, phone) VALUES ($1, 'Selin Demir', '+905559998877') RETURNING id`, tenantA).Scan(&customerA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO services (tenant_id, name, duration_min, buffer_min, price) VALUES ($1, 'Lazer', 45, 15, 1200) RETURNING id`, tenantA).Scan(&serviceA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO staff_or_rooms (tenant_id, name, role) VALUES ($1, 'Cihaz 1', 'device') RETURNING id`, tenantA).Scan(&resourceA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO packages (tenant_id, customer_id, service_id, total_sessions, remaining_sessions) VALUES ($1, $2, $3, 6, 6) RETURNING id`, tenantA, customerA, serviceA).Scan(&packageA); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed integration fixtures: %v", err)
	}
	defer func() {
		_ = db.WithSystemTx(ctx, func(tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, `DELETE FROM tenants WHERE id IN ($1, $2)`, tenantA, tenantB)
			return nil
		})
	}()

	svc := NewService(db)
	startAt := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)

	// 1. Concurrent double-booking race: 5 goroutines try to book overlapping times (including buffer window).
	const goroutines = 5
	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
		conflicts atomic.Int32
		winnerID  uuid.UUID
		winnerMu  sync.Mutex
	)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(offsetMin int) {
			defer wg.Done()
			apt, err := svc.Create(ctx, tenantA, CreateInput{
				CustomerID: customerA,
				ServiceID:  serviceA,
				ResourceID: resourceA,
				PackageID:  &packageA,
				// Offsets 0, 10, 20, 30, 50m all overlap with [0, 45m + 15m buffer = 60m)
				StartAt: startAt.Add(time.Duration(offsetMin) * time.Minute),
			})
			if err == nil {
				succeeded.Add(1)
				winnerMu.Lock()
				winnerID = apt.ID
				winnerMu.Unlock()
			} else if errors.Is(err, ErrTimeSlotConflict) {
				conflicts.Add(1)
			} else {
				t.Errorf("unexpected create error: %v", err)
			}
		}(i * 10)
	}
	wg.Wait()

	if succeeded.Load() != 1 || conflicts.Load() != goroutines-1 {
		t.Fatalf("expected 1 winner and %d conflicts, got winners=%d conflicts=%d", goroutines-1, succeeded.Load(), conflicts.Load())
	}

	// 2. RLS Isolation: Tenant B must NOT see Tenant A's appointment.
	if _, err := svc.GetByID(ctx, tenantB, winnerID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant read (RLS), got %v", err)
	}

	// 3. Atomic package deduction on completion.
	if _, err := svc.UpdateStatus(ctx, tenantA, winnerID, StatusCompleted); err != nil {
		t.Fatalf("UpdateStatus(completed): %v", err)
	}

	var remaining int
	err = db.WithTenantTx(ctx, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT remaining_sessions FROM packages WHERE id = $1`, packageA).Scan(&remaining)
	})
	if err != nil {
		t.Fatalf("query remaining_sessions: %v", err)
	}
	if remaining != 5 {
		t.Fatalf("expected remaining_sessions=5 after completion, got %d", remaining)
	}
}
