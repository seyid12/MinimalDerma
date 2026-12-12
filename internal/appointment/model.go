package appointment

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

// Status represents the lifecycle state of an appointment.
type Status string

const (
	StatusPending    Status = "pending"
	StatusConfirmed  Status = "confirmed"
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
	StatusNoShow     Status = "no_show"
)

// IsValid checks if status is one of the allowed appointment states.
func (s Status) IsValid() bool {
	switch s {
	case StatusPending, StatusConfirmed, StatusInProgress, StatusCompleted, StatusCancelled, StatusNoShow:
		return true
	default:
		return false
	}
}

// IsActiveBlock reports whether an appointment status actively locks its assigned resources.
func (s Status) IsActiveBlock() bool {
	return s == StatusPending || s == StatusConfirmed || s == StatusInProgress
}

// ValidateTransition enforces legal appointment state transitions and prevents
// re-completing or reopening terminal appointments (preventing double session deductions).
func ValidateTransition(from, to Status) error {
	if !to.IsValid() {
		return fmt.Errorf("%w: %s", ErrInvalidStatus, to)
	}
	if from == to {
		return nil
	}
	switch from {
	case StatusPending:
		// pending -> confirmed | in_progress | completed | cancelled | no_show
		return nil
	case StatusConfirmed:
		// confirmed -> in_progress | completed | cancelled | no_show
		if to == StatusPending {
			return fmt.Errorf("%w: cannot revert confirmed appointment to pending", ErrInvalidStatusTransition)
		}
		return nil
	case StatusInProgress:
		// in_progress -> completed | cancelled | no_show
		if to == StatusPending || to == StatusConfirmed {
			return fmt.Errorf("%w: cannot revert in_progress appointment to %s", ErrInvalidStatusTransition, to)
		}
		return nil
	case StatusCompleted, StatusCancelled, StatusNoShow:
		return fmt.Errorf("%w: cannot change status from terminal state %s to %s", ErrInvalidStatusTransition, from, to)
	default:
		return fmt.Errorf("%w: unknown current state %s", ErrInvalidStatus, from)
	}
}

// NormalizeResourceIDs merges a primary resource_id with additional resource_ids,
// removes Nil/duplicates, and returns them sorted lexicographically to prevent
// PostgreSQL lock-order deadlocks during concurrent multi-resource booking.
func NormalizeResourceIDs(primary uuid.UUID, extras []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(extras)+1)
	out := make([]uuid.UUID, 0, len(extras)+1)
	if primary != uuid.Nil {
		seen[primary] = struct{}{}
		out = append(out, primary)
	}
	for _, id := range extras {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// ComputeNextRecommendedDate returns YYYY-MM-DD for the next recommended epilation
// session (e.g., face +28 days / 4 weeks, body +42..56 days / 6-8 weeks).
func ComputeNextRecommendedDate(sessionAt time.Time, intervalDays int, loc *time.Location) *string {
	if intervalDays <= 0 {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	localDay := sessionAt.In(loc)
	base := time.Date(localDay.Year(), localDay.Month(), localDay.Day(), 0, 0, 0, 0, loc)
	next := base.AddDate(0, 0, intervalDays).Format("2006-01-02")
	return &next
}

// CanDeleteStatus checks whether an appointment may be hard-deleted without breaking
// session history or financial audit integrity.
func CanDeleteStatus(s Status) error {
	if s == StatusCompleted || s == StatusInProgress {
		return ErrCannotDeleteAppointment
	}
	return nil
}

// ComputeTimeWindow calculates end_at and blocked_until (including buffer_min)
// from start_at and service duration/buffer parameters.
func ComputeTimeWindow(startAt time.Time, durationMin, bufferMin int) (endAt time.Time, blockedUntil time.Time) {
	endAt = startAt.Add(time.Duration(durationMin) * time.Minute)
	blockedUntil = endAt.Add(time.Duration(bufferMin) * time.Minute)
	return endAt, blockedUntil
}

// ComputeControlWindow calculates the inclusive [from, until] YYYY-MM-DD eligibility window
// (e.g., 15-20 days after a completed laser epilation session) in the salon's timezone.
func ComputeControlWindow(sessionAt time.Time, minDays, maxDays int, loc *time.Location) (string, string) {
	if loc == nil {
		loc = time.UTC
	}
	localDay := sessionAt.In(loc)
	base := time.Date(localDay.Year(), localDay.Month(), localDay.Day(), 0, 0, 0, 0, loc)
	return base.AddDate(0, 0, minDays).Format("2006-01-02"), base.AddDate(0, 0, maxDays).Format("2006-01-02")
}

// ValidateControlWindow verifies that a requested free control appointment falls within
// the inclusive [eligibleFrom, eligibleUntil] date window in the salon's timezone.
func ValidateControlWindow(controlStartAt time.Time, eligibleFrom, eligibleUntil string, loc *time.Location) error {
	if eligibleFrom == "" || eligibleUntil == "" {
		return ErrControlSessionNotEligible
	}
	if loc == nil {
		loc = time.UTC
	}
	dayStr := controlStartAt.In(loc).Format("2006-01-02")
	if dayStr < eligibleFrom || dayStr > eligibleUntil {
		return fmt.Errorf("%w: kontrol randevusu %s ile %s tarihleri arasında olmalıdır", ErrControlSessionOutOfWindow, eligibleFrom, eligibleUntil)
	}
	return nil
}

// Domain errors for clean HTTP status code mapping.
var (
	ErrNotFound                    = errors.New("appointment not found")
	ErrForbiddenAppointment        = errors.New("bu randevu size atanmadığı için durumunu güncelleyemezsiniz")
	ErrCustomerNotFound            = errors.New("customer not found")
	ErrServiceNotFound             = errors.New("service not found")
	ErrResourceNotFound            = errors.New("resource not found")
	ErrResourceNotEligible         = errors.New("seçilen uzman, cihaz veya oda bu hizmet için tanımlı yetkinlik listesinde değil")
	ErrPackageNotFound             = errors.New("package not found or mismatched")
	ErrPackageFrozen               = errors.New("paket dondurulmuş durumda; randevu için önce paketi aktifleştirin")
	ErrCustomerBlacklisted         = errors.New("bu müşteri kara listede / gelmeme (no-show) uyarısına sahip; devam etmek için onay gereklidir")
	ErrInsufficientPackageSessions = errors.New("package has no remaining sessions")
	ErrTimeSlotConflict            = errors.New("selected resource is already booked in this time window")
	ErrInvalidStatus               = errors.New("invalid appointment status")
	ErrInvalidStatusTransition     = errors.New("invalid appointment status transition")
	ErrCannotReschedule            = errors.New("only pending or confirmed appointments can be rescheduled")
	ErrCannotDeleteAppointment     = errors.New("tamamlanmış veya işlemdeki randevular finansal ve seans bütünlüğü nedeniyle kalıcı silinemez")
	ErrControlSessionNotEligible   = errors.New("bu randevu ücretsiz kontrol seansı hakkına sahip değil (ana seans tamamlanmış ve hizmette kontrol aktif olmalı)")
	ErrControlSessionOutOfWindow   = errors.New("ücretsiz kontrol seansı geçerlilik aralığı dışında")
	ErrControlSessionAlreadyBooked = errors.New("bu ana seans için ücretsiz kontrol randevusu zaten tanımlanmış")
)

// Appointment is the core scheduling entity.
type Appointment struct {
	ID                   uuid.UUID   `json:"id"`
	TenantID             uuid.UUID   `json:"tenant_id"`
	CustomerID           uuid.UUID   `json:"customer_id"`
	ServiceID            uuid.UUID   `json:"service_id"`
	ResourceID           uuid.UUID   `json:"resource_id"`
	ResourceIDs          []uuid.UUID `json:"resource_ids"`
	PackageID            *uuid.UUID  `json:"package_id,omitempty"`
	ExtraServiceIDs      []uuid.UUID `json:"extra_service_ids"`
	ExtraServiceNames    []string    `json:"extra_service_names"`
	TotalListPrice       *float64    `json:"total_list_price,omitempty"`
	ZoneNames            []string    `json:"zone_names"`
	DurationOverrideMin  *int        `json:"duration_override_min,omitempty"`
	ActualMinutes        *int        `json:"actual_minutes,omitempty"`
	SessionNotes         string      `json:"session_notes,omitempty"`
	StartAt              time.Time   `json:"start_at"`
	EndAt                time.Time   `json:"end_at"`
	BlockedUntil         time.Time   `json:"blocked_until"`
	Status               Status      `json:"status"`
	IsControlSession     bool        `json:"is_control_session"`
	ParentAppointmentID  *uuid.UUID  `json:"parent_appointment_id,omitempty"`
	ControlEligibleFrom  *string     `json:"control_eligible_from,omitempty"`
	ControlEligibleUntil *string     `json:"control_eligible_until,omitempty"`
	NextRecommendedDate  *string     `json:"next_recommended_date,omitempty"`
	Reminder24hSent      bool        `json:"reminder_24h_sent"`
	Reminder2hSent       bool        `json:"reminder_2h_sent"`
	CreatedAt            time.Time   `json:"created_at"`
}

// CreateInput holds parameters to book a new appointment (regular or free control session)
// across 1 or multiple resources (e.g., specialist + laser device + room) and optional body zones.
type CreateInput struct {
	CustomerID          uuid.UUID   `json:"customer_id"`
	ServiceID           uuid.UUID   `json:"service_id"`
	ResourceID          uuid.UUID   `json:"resource_id"`
	ResourceIDs         []uuid.UUID `json:"resource_ids,omitempty"`
	PackageID           *uuid.UUID  `json:"package_id,omitempty"`
	ExtraServiceIDs     []uuid.UUID `json:"extra_service_ids,omitempty"`
	ZoneIDs             []uuid.UUID `json:"zone_ids,omitempty"`
	ZoneNames           []string    `json:"zone_names,omitempty"`
	DurationOverrideMin *int        `json:"duration_override_min,omitempty"`
	SessionNotes        string      `json:"session_notes,omitempty"`
	StartAt             time.Time   `json:"start_at"`
	IsControlSession    bool        `json:"is_control_session,omitempty"`
	ParentAppointmentID *uuid.UUID  `json:"parent_appointment_id,omitempty"`
	AllowBlacklisted    bool        `json:"allow_blacklisted,omitempty"`
}

// StatusUpdateOptions carries optional actor ownership and per-session technical notes
// recorded when updating or completing an appointment.
type StatusUpdateOptions struct {
	SpecialistUserID *uuid.UUID
	SessionNotes     *string
	ActualMinutes    *int
}

// RescheduleInput holds parameters to move or modify a pending/confirmed appointment.
type RescheduleInput struct {
	ServiceID   *uuid.UUID  `json:"service_id,omitempty"`
	ResourceID  *uuid.UUID  `json:"resource_id,omitempty"`
	ResourceIDs []uuid.UUID `json:"resource_ids,omitempty"`
	StartAt     *time.Time  `json:"start_at,omitempty"`
}

// ListFilter filters appointments for a tenant.
type ListFilter struct {
	From       *time.Time
	To         *time.Time
	ResourceID *uuid.UUID
	CustomerID *uuid.UUID
	Status     *Status
}

// Slip is the joined, print-ready appointment receipt/card payload for customers.
type Slip struct {
	AppointmentID     uuid.UUID  `json:"appointment_id"`
	ReferenceCode     string     `json:"reference_code"`
	SalonName         string     `json:"salon_name"`
	SalonTimezone     string     `json:"salon_timezone"`
	CustomerName      string     `json:"customer_name"`
	CustomerPhone     string     `json:"customer_phone"`
	ServiceName       string     `json:"service_name"`
	ExtraServiceNames []string   `json:"extra_service_names"`
	PricingMode       string     `json:"pricing_mode"`
	ZoneNames         []string   `json:"zone_names"`
	DurationMin       int        `json:"duration_min"`
	ActualMinutes     *int       `json:"actual_minutes,omitempty"`
	SessionNotes      string     `json:"session_notes,omitempty"`
	ServicePrice      float64    `json:"service_price"`
	ResourceName         string     `json:"resource_name"`
	ResourceRole         string     `json:"resource_role"`
	ResourceNames        []string   `json:"resource_names,omitempty"`
	StartAt              time.Time  `json:"start_at"`
	EndAt                time.Time  `json:"end_at"`
	LocalDate            string     `json:"local_date"`
	LocalTimeRange       string     `json:"local_time_range"`
	Status               Status     `json:"status"`
	IsControlSession     bool       `json:"is_control_session"`
	ControlEligibleFrom  *string    `json:"control_eligible_from,omitempty"`
	ControlEligibleUntil *string    `json:"control_eligible_until,omitempty"`
	NextRecommendedDate  *string    `json:"next_recommended_date,omitempty"`
	PackageID            *uuid.UUID `json:"package_id,omitempty"`
	PackageTotal         *int       `json:"package_total_sessions,omitempty"`
	PackageRemaining     *int       `json:"package_remaining_sessions,omitempty"`
	CustomerTotalSess    int        `json:"customer_total_sessions"`
	CustomerRemSess      int        `json:"customer_remaining_sessions"`
	CompletedVisitsCount int        `json:"completed_visits_count"`
	PaymentStatus        string     `json:"payment_status"` // package | free_control | paid | partial | unpaid
	PaidAmount           float64    `json:"paid_amount"`
	RemainingAmount      float64    `json:"remaining_amount"`
	PrintedAt            string     `json:"printed_at"`
}
