package appointment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/database"
)

// Service encapsulates transactional booking, double-booking locking, and atomic
// package session tracking under PostgreSQL RLS.
type Service struct {
	db *database.DB
}

// NewService creates an appointment domain service.
func NewService(db *database.DB) *Service {
	return &Service{db: db}
}

// Create books an appointment inside a tenant-scoped transaction using:
//  1. SELECT ... FOR UPDATE on the target staff_or_rooms resource to serialize concurrent bookings
//  2. Overlap check against [start_at, end_at + buffer_min) with FOR UPDATE
//  3. Database-level EXCLUDE USING gist constraint as an absolute guarantee against double-booking
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, in CreateInput) (*Appointment, error) {
	resourceIDs := NormalizeResourceIDs(in.ResourceID, in.ResourceIDs)
	if len(resourceIDs) == 0 || in.StartAt.IsZero() {
		return nil, errors.New("at least one resource_id (or resource_ids) and start_at are required")
	}
	primaryResourceID := in.ResourceID
	if primaryResourceID == uuid.Nil {
		primaryResourceID = resourceIDs[0]
	}

	if in.IsControlSession {
		if in.ParentAppointmentID == nil || *in.ParentAppointmentID == uuid.Nil {
			return nil, errors.New("parent_appointment_id is required for a control session")
		}
	} else {
		if in.CustomerID == uuid.Nil || in.ServiceID == uuid.Nil {
			return nil, errors.New("customer_id and service_id are required")
		}
	}

	var created Appointment
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		// 0. If booking a free control session, validate parent appointment & 15-20 day eligibility window.
		if in.IsControlSession {
			var (
				parentCustomerID uuid.UUID
				parentServiceID  uuid.UUID
				parentPkgID      *uuid.UUID
				parentStatus     string
				parentIsControl  bool
				eligFrom         *string
				eligUntil        *string
				tz               string
			)
			if err := tx.QueryRow(ctx, `
				SELECT a.customer_id, a.service_id, a.package_id, a.status, a.is_control_session,
				       to_char(a.control_eligible_from, 'YYYY-MM-DD'),
				       to_char(a.control_eligible_until, 'YYYY-MM-DD'),
				       t.timezone
				FROM appointments a
				JOIN tenants t ON t.id = a.tenant_id
				WHERE a.id = $1 AND a.tenant_id = $2
				FOR UPDATE OF a
			`, *in.ParentAppointmentID, tenantID).Scan(
				&parentCustomerID, &parentServiceID, &parentPkgID, &parentStatus,
				&parentIsControl, &eligFrom, &eligUntil, &tz,
			); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrControlSessionNotEligible
				}
				return err
			}
			if parentStatus != string(StatusCompleted) || parentIsControl || eligFrom == nil || eligUntil == nil {
				return ErrControlSessionNotEligible
			}

			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = time.FixedZone("TRT", 3*3600)
			}
			if err := ValidateControlWindow(in.StartAt, *eligFrom, *eligUntil, loc); err != nil {
				return err
			}

			var alreadyExists bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS(
					SELECT 1 FROM appointments
					WHERE tenant_id = $1
					  AND parent_appointment_id = $2
					  AND status IN ('pending', 'confirmed', 'in_progress', 'completed')
				)
			`, tenantID, *in.ParentAppointmentID).Scan(&alreadyExists); err != nil {
				return err
			}
			if alreadyExists {
				return ErrControlSessionAlreadyBooked
			}

			in.CustomerID = parentCustomerID
			in.ServiceID = parentServiceID
			in.PackageID = parentPkgID
		}

		// 1. Lock ALL requested resources (specialist + laser device + room) in deterministic sorted order
		// to serialize concurrent multi-resource bookings without deadlocks.
		resRows, err := tx.Query(ctx, `
			SELECT id FROM staff_or_rooms
			WHERE tenant_id = $1 AND id = ANY($2)
			ORDER BY id ASC
			FOR UPDATE
		`, tenantID, resourceIDs)
		if err != nil {
			return fmt.Errorf("lock resources: %w", err)
		}
		lockedCount := 0
		for resRows.Next() {
			var id uuid.UUID
			if err := resRows.Scan(&id); err != nil {
				resRows.Close()
				return err
			}
			lockedCount++
		}
		resRows.Close()
		if err := resRows.Err(); err != nil {
			return err
		}
		if lockedCount != len(resourceIDs) {
			return ErrResourceNotFound
		}

		// 2. Verify customer exists and check No-Show blacklist warning.
		var (
			custID          uuid.UUID
			isBlacklisted   bool
			blacklistReason string
		)
		if err := tx.QueryRow(ctx, `
			SELECT id, is_blacklisted, blacklist_reason
			FROM customers
			WHERE id = $1 AND tenant_id = $2
		`, in.CustomerID, tenantID).Scan(&custID, &isBlacklisted, &blacklistReason); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrCustomerNotFound
			}
			return fmt.Errorf("lookup customer: %w", err)
		}
		if isBlacklisted && !in.AllowBlacklisted {
			if blacklistReason != "" {
				return fmt.Errorf("%w: %s", ErrCustomerBlacklisted, blacklistReason)
			}
			return ErrCustomerBlacklisted
		}

		// 3. Fetch primary service duration, buffer_min, price, and verify service_resources eligibility.
		var (
			durationMin int
			bufferMin   int
			basePrice   float64
		)
		if err := tx.QueryRow(ctx, `
			SELECT duration_min, buffer_min, price::float8 FROM services
			WHERE id = $1 AND tenant_id = $2
		`, in.ServiceID, tenantID).Scan(&durationMin, &bufferMin, &basePrice); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrServiceNotFound
			}
			return fmt.Errorf("lookup service: %w", err)
		}

		if err := verifyServiceResourceEligibilityTx(ctx, tx, tenantID, in.ServiceID, resourceIDs); err != nil {
			return err
		}

		// 3b. Resolve optional extra combo services (e.g., Manikür + Pedikür + Kalıcı Oje in one visit).
		var (
			extraSvcIDs   []uuid.UUID
			extraSvcNames []string
			totalPrice    = basePrice
		)
		filteredExtras := filterExtraServiceIDs(in.ServiceID, in.ExtraServiceIDs)
		if len(filteredExtras) > 0 && !in.IsControlSession {
			eRows, err := tx.Query(ctx, `
				SELECT id, name, duration_min, buffer_min, price::float8
				FROM services
				WHERE tenant_id = $1 AND id = ANY($2)
				ORDER BY name ASC
			`, tenantID, filteredExtras)
			if err != nil {
				return fmt.Errorf("lookup extra combo services: %w", err)
			}
			for eRows.Next() {
				var eid uuid.UUID
				var ename string
				var edur, ebuf int
				var eprice float64
				if err := eRows.Scan(&eid, &ename, &edur, &ebuf, &eprice); err != nil {
					eRows.Close()
					return err
				}
				extraSvcIDs = append(extraSvcIDs, eid)
				extraSvcNames = append(extraSvcNames, ename)
				durationMin += edur
				if ebuf > bufferMin {
					bufferMin = ebuf
				}
				totalPrice += eprice
			}
			eRows.Close()
			if err := eRows.Err(); err != nil {
				return err
			}
		}

		resolvedZones := cleanZoneNames(in.ZoneNames)
		var durationOverride *int
		if len(extraSvcIDs) > 0 {
			durCopy := durationMin
			durationOverride = &durCopy
		}
		if len(in.ZoneIDs) > 0 {
			zRows, err := tx.Query(ctx, `
				SELECT name, duration_min, price::float8
				FROM body_zones
				WHERE tenant_id = $1 AND id = ANY($2)
				ORDER BY sort_order ASC, name ASC
			`, tenantID, in.ZoneIDs)
			if err != nil {
				return fmt.Errorf("lookup body zones: %w", err)
			}
			var zoneNamesFromDB []string
			totalZoneDur := 0
			totalZonePrice := 0.0
			for zRows.Next() {
				var zName string
				var zDur int
				var zPrice float64
				if err := zRows.Scan(&zName, &zDur, &zPrice); err != nil {
					zRows.Close()
					return err
				}
				zoneNamesFromDB = append(zoneNamesFromDB, zName)
				totalZoneDur += zDur
				totalZonePrice += zPrice
			}
			zRows.Close()
			if err := zRows.Err(); err != nil {
				return err
			}
			if len(zoneNamesFromDB) > 0 {
				resolvedZones = cleanZoneNames(append(zoneNamesFromDB, resolvedZones...))
			}
			if !in.IsControlSession && totalZoneDur > 0 {
				// Replace primary service base duration with summed zones, keeping any combo extras.
				extraDur := 0
				if durationOverride != nil {
					extraDur = *durationOverride - baseDurationDiff(durationMin, totalZoneDur)
				}
				_ = extraDur
				if len(extraSvcIDs) > 0 {
					durationMin = totalZoneDur + (durationMin - baseDurationForCombo(ctx, tx, tenantID, in.ServiceID))
				} else {
					durationMin = totalZoneDur
				}
				durCopy := durationMin
				durationOverride = &durCopy
				if totalZonePrice > 0 {
					totalPrice = totalZonePrice + (totalPrice - basePrice)
				}
			}
		}
		if in.DurationOverrideMin != nil && *in.DurationOverrideMin > 0 {
			durationMin = *in.DurationOverrideMin
			durCopy := *in.DurationOverrideMin
			durationOverride = &durCopy
		}
		var totalListPricePtr *float64
		if len(extraSvcIDs) > 0 || len(in.ZoneIDs) > 0 {
			pCopy := totalPrice
			totalListPricePtr = &pCopy
		}

		// 4. For regular appointments linked to a package, verify active status & remaining sessions.
		if !in.IsControlSession && in.PackageID != nil {
			var pkgCustomerID, pkgServiceID uuid.UUID
			var remaining int
			var pkgStatus string
			var pkgZonesRaw []byte
			if err := tx.QueryRow(ctx, `
				SELECT customer_id, service_id, remaining_sessions, status, zone_names
				FROM packages
				WHERE id = $1 AND tenant_id = $2
				FOR UPDATE
			`, *in.PackageID, tenantID).Scan(&pkgCustomerID, &pkgServiceID, &remaining, &pkgStatus, &pkgZonesRaw); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrPackageNotFound
				}
				return fmt.Errorf("lock package: %w", err)
			}
			if pkgCustomerID != in.CustomerID || pkgServiceID != in.ServiceID {
				return ErrPackageNotFound
			}
			if pkgStatus == "frozen" {
				return ErrPackageFrozen
			}
			if pkgStatus != "active" {
				return ErrPackageNotFound
			}
			if remaining <= 0 {
				return ErrInsufficientPackageSessions
			}
			if len(resolvedZones) == 0 {
				resolvedZones = decodeZoneNames(pkgZonesRaw)
			}
		}

		startAt := in.StartAt.UTC()
		endAt, blockedUntil := ComputeTimeWindow(startAt, durationMin, bufferMin)

		// 5. Multi-resource overlap check across ALL assigned resources (specialist, device, room)
		// covering [start_at, blocked_until) with FOR UPDATE.
		var conflictResName string
		err = tx.QueryRow(ctx, `
			SELECT r.name
			FROM appointment_resources ar
			JOIN staff_or_rooms r ON r.id = ar.resource_id
			WHERE ar.tenant_id = $1
			  AND ar.resource_id = ANY($2)
			  AND ar.is_active = TRUE
			  AND tstzrange(ar.start_at, ar.blocked_until, '[)') && tstzrange($3, $4, '[)')
			LIMIT 1
			FOR UPDATE OF ar
		`, tenantID, resourceIDs, startAt, blockedUntil).Scan(&conflictResName)
		if err == nil {
			return fmt.Errorf("%w (%s)", ErrTimeSlotConflict, conflictResName)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("check multi-resource overlap: %w", err)
		}

		// 6. Insert appointment and all resource lock rows (backed by GiST exclusion constraints).
		zonesJSON := encodeZoneNames(resolvedZones)
		extraSvcIDsJSON := encodeUUIDSlice(extraSvcIDs)
		extraSvcNamesJSON := encodeZoneNames(extraSvcNames)
		var sessionNotesPtr *string
		if trimmedNote := strings.TrimSpace(in.SessionNotes); trimmedNote != "" {
			sessionNotesPtr = &trimmedNote
		}
		var (
			statusStr           string
			rawExtraSvcIDsOut   []byte
			rawExtraSvcNamesOut []byte
			rawZonesOut         []byte
		)
		err = tx.QueryRow(ctx, `
			INSERT INTO appointments (
				tenant_id, customer_id, service_id, resource_id, package_id,
				extra_service_ids, extra_service_names, total_list_price,
				zone_names, duration_override_min, session_notes,
				start_at, end_at, blocked_until, status,
				is_control_session, parent_appointment_id
			)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9::jsonb, $10, $11, $12, $13, $14, 'pending', $15, $16)
			RETURNING id, tenant_id, customer_id, service_id, resource_id, package_id,
			          extra_service_ids, extra_service_names, total_list_price::float8,
			          zone_names, duration_override_min, actual_minutes, COALESCE(session_notes, ''),
			          start_at, end_at, blocked_until, status,
			          is_control_session, parent_appointment_id,
			          to_char(control_eligible_from, 'YYYY-MM-DD'),
			          to_char(control_eligible_until, 'YYYY-MM-DD'),
			          to_char(next_recommended_date, 'YYYY-MM-DD'),
			          reminder_24h_sent, reminder_2h_sent, created_at
		`, tenantID, in.CustomerID, in.ServiceID, primaryResourceID, in.PackageID,
			extraSvcIDsJSON, extraSvcNamesJSON, totalListPricePtr,
			zonesJSON, durationOverride, sessionNotesPtr,
			startAt, endAt, blockedUntil, in.IsControlSession, in.ParentAppointmentID,
		).Scan(
			&created.ID, &created.TenantID, &created.CustomerID, &created.ServiceID,
			&created.ResourceID, &created.PackageID,
			&rawExtraSvcIDsOut, &rawExtraSvcNamesOut, &created.TotalListPrice,
			&rawZonesOut, &created.DurationOverrideMin, &created.ActualMinutes, &created.SessionNotes,
			&created.StartAt, &created.EndAt,
			&created.BlockedUntil, &statusStr,
			&created.IsControlSession, &created.ParentAppointmentID,
			&created.ControlEligibleFrom, &created.ControlEligibleUntil,
			&created.NextRecommendedDate,
			&created.Reminder24hSent, &created.Reminder2hSent, &created.CreatedAt,
		)
		if err != nil {
			if database.IsPgErrorCode(err, "23P01") {
				return ErrTimeSlotConflict
			}
			if database.IsPgErrorCode(err, "23505") {
				return ErrControlSessionAlreadyBooked
			}
			return fmt.Errorf("insert appointment: %w", err)
		}
		created.ExtraServiceIDs = decodeUUIDSlice(rawExtraSvcIDsOut)
		created.ExtraServiceNames = decodeZoneNames(rawExtraSvcNamesOut)
		created.ZoneNames = decodeZoneNames(rawZonesOut)

		for _, resID := range resourceIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO appointment_resources (tenant_id, appointment_id, resource_id, start_at, blocked_until, is_active)
				VALUES ($1, $2, $3, $4, $5, TRUE)
			`, tenantID, created.ID, resID, startAt, blockedUntil); err != nil {
				if database.IsPgErrorCode(err, "23P01") {
					return ErrTimeSlotConflict
				}
				return fmt.Errorf("insert appointment_resource: %w", err)
			}
		}

		created.Status = Status(statusStr)
		created.ResourceIDs = resourceIDs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// Reschedule updates an appointment's start_at, resource_id, or service_id with
// full double-booking lock protection.
func (s *Service) Reschedule(ctx context.Context, tenantID, appointmentID uuid.UUID, in RescheduleInput) (*Appointment, error) {
	var updated Appointment
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var cur Appointment
		var curStatusStr string
		if err := tx.QueryRow(ctx, `
			SELECT id, tenant_id, customer_id, service_id, resource_id, package_id,
			       start_at, end_at, blocked_until, status,
			       reminder_24h_sent, reminder_2h_sent, created_at
			FROM appointments
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, appointmentID, tenantID).Scan(
			&cur.ID, &cur.TenantID, &cur.CustomerID, &cur.ServiceID,
			&cur.ResourceID, &cur.PackageID, &cur.StartAt, &cur.EndAt,
			&cur.BlockedUntil, &curStatusStr, &cur.Reminder24hSent,
			&cur.Reminder2hSent, &cur.CreatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lock appointment: %w", err)
		}
		cur.Status = Status(curStatusStr)
		if cur.Status != StatusPending && cur.Status != StatusConfirmed {
			return ErrCannotReschedule
		}

		newServiceID := cur.ServiceID
		if in.ServiceID != nil && *in.ServiceID != uuid.Nil {
			newServiceID = *in.ServiceID
		}
		newResourceID := cur.ResourceID
		if in.ResourceID != nil && *in.ResourceID != uuid.Nil {
			newResourceID = *in.ResourceID
		}
		var targetResourceIDs []uuid.UUID
		if len(in.ResourceIDs) > 0 || in.ResourceID != nil {
			var pRes uuid.UUID
			if in.ResourceID != nil {
				pRes = *in.ResourceID
			}
			targetResourceIDs = NormalizeResourceIDs(pRes, in.ResourceIDs)
			if len(targetResourceIDs) > 0 && newResourceID == cur.ResourceID && in.ResourceID == nil {
				newResourceID = targetResourceIDs[0]
			}
		} else {
			curRes, err := loadAppointmentResourceIDsTx(ctx, tx, tenantID, appointmentID, cur.ResourceID)
			if err != nil {
				return err
			}
			targetResourceIDs = curRes
		}

		newStartAt := cur.StartAt
		startChanged := false
		if in.StartAt != nil && !in.StartAt.IsZero() {
			newStartAt = in.StartAt.UTC()
			startChanged = !newStartAt.Equal(cur.StartAt)
		}

		// Lock ALL target resources in sorted order.
		resRows, err := tx.Query(ctx, `
			SELECT id FROM staff_or_rooms
			WHERE tenant_id = $1 AND id = ANY($2)
			ORDER BY id ASC
			FOR UPDATE
		`, tenantID, targetResourceIDs)
		if err != nil {
			return fmt.Errorf("lock target resources: %w", err)
		}
		lockedCount := 0
		for resRows.Next() {
			var id uuid.UUID
			if err := resRows.Scan(&id); err != nil {
				resRows.Close()
				return err
			}
			lockedCount++
		}
		resRows.Close()
		if lockedCount != len(targetResourceIDs) {
			return ErrResourceNotFound
		}

		var durationMin, bufferMin int
		if err := tx.QueryRow(ctx, `
			SELECT duration_min, buffer_min FROM services
			WHERE id = $1 AND tenant_id = $2
		`, newServiceID, tenantID).Scan(&durationMin, &bufferMin); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrServiceNotFound
			}
			return fmt.Errorf("lookup target service: %w", err)
		}

		newEndAt, newBlockedUntil := ComputeTimeWindow(newStartAt, durationMin, bufferMin)

		var conflictResName string
		err = tx.QueryRow(ctx, `
			SELECT r.name
			FROM appointment_resources ar
			JOIN staff_or_rooms r ON r.id = ar.resource_id
			WHERE ar.tenant_id = $1
			  AND ar.resource_id = ANY($2)
			  AND ar.appointment_id <> $3
			  AND ar.is_active = TRUE
			  AND tstzrange(ar.start_at, ar.blocked_until, '[)') && tstzrange($4, $5, '[)')
			LIMIT 1
			FOR UPDATE OF ar
		`, tenantID, targetResourceIDs, appointmentID, newStartAt, newBlockedUntil).Scan(&conflictResName)
		if err == nil {
			return fmt.Errorf("%w (%s)", ErrTimeSlotConflict, conflictResName)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("check reschedule overlap: %w", err)
		}

		rem24 := cur.Reminder24hSent
		rem2 := cur.Reminder2hSent
		if startChanged {
			rem24 = false
			rem2 = false
		}

		// Replace resource allocations atomically.
		if _, err := tx.Exec(ctx, `DELETE FROM appointment_resources WHERE appointment_id = $1 AND tenant_id = $2`, appointmentID, tenantID); err != nil {
			return err
		}

		var statusStr string
		err = tx.QueryRow(ctx, `
			UPDATE appointments
			SET service_id = $1,
			    resource_id = $2,
			    start_at = $3,
			    end_at = $4,
			    blocked_until = $5,
			    reminder_24h_sent = $6,
			    reminder_2h_sent = $7
			WHERE id = $8 AND tenant_id = $9
			RETURNING id, tenant_id, customer_id, service_id, resource_id, package_id,
			          start_at, end_at, blocked_until, status,
			          is_control_session, parent_appointment_id,
			          to_char(control_eligible_from, 'YYYY-MM-DD'),
			          to_char(control_eligible_until, 'YYYY-MM-DD'),
			          to_char(next_recommended_date, 'YYYY-MM-DD'),
			          reminder_24h_sent, reminder_2h_sent, created_at
		`, newServiceID, newResourceID, newStartAt, newEndAt, newBlockedUntil,
			rem24, rem2, appointmentID, tenantID,
		).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID,
			&updated.ResourceID, &updated.PackageID, &updated.StartAt, &updated.EndAt,
			&updated.BlockedUntil, &statusStr,
			&updated.IsControlSession, &updated.ParentAppointmentID,
			&updated.ControlEligibleFrom, &updated.ControlEligibleUntil,
			&updated.NextRecommendedDate,
			&updated.Reminder24hSent, &updated.Reminder2hSent, &updated.CreatedAt,
		)
		if err != nil {
			if database.IsPgErrorCode(err, "23P01") {
				return ErrTimeSlotConflict
			}
			return fmt.Errorf("update appointment: %w", err)
		}

		for _, resID := range targetResourceIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO appointment_resources (tenant_id, appointment_id, resource_id, start_at, blocked_until, is_active)
				VALUES ($1, $2, $3, $4, $5, $6)
			`, tenantID, appointmentID, resID, newStartAt, newBlockedUntil, cur.Status.IsActiveBlock()); err != nil {
				if database.IsPgErrorCode(err, "23P01") {
					return ErrTimeSlotConflict
				}
				return err
			}
		}

		updated.Status = Status(statusStr)
		updated.ResourceIDs = targetResourceIDs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// UpdateStatus transitions an appointment's status without specialist ownership restriction
// (used by salon_owner, reception, and internal automated flows).
func (s *Service) UpdateStatus(ctx context.Context, tenantID, appointmentID uuid.UUID, nextStatus Status) (*Appointment, error) {
	return s.UpdateStatusWithOptions(ctx, tenantID, appointmentID, nextStatus, StatusUpdateOptions{})
}

// UpdateStatusForActor transitions an appointment's status enforcing specialist ownership when non-nil.
func (s *Service) UpdateStatusForActor(ctx context.Context, tenantID, appointmentID uuid.UUID, nextStatus Status, specialistUserID *uuid.UUID) (*Appointment, error) {
	return s.UpdateStatusWithOptions(ctx, tenantID, appointmentID, nextStatus, StatusUpdateOptions{
		SpecialistUserID: specialistUserID,
	})
}

// UpdateStatusWithOptions transitions an appointment's status, enforces specialist ownership,
// deducts package sessions atomically on completion, and optionally saves per-session
// technical notes (joule/shots, serum/acid, pigment code) and actual performed minutes.
func (s *Service) UpdateStatusWithOptions(ctx context.Context, tenantID, appointmentID uuid.UUID, nextStatus Status, opts StatusUpdateOptions) (*Appointment, error) {
	if !nextStatus.IsValid() {
		return nil, fmt.Errorf("%w: %s", ErrInvalidStatus, nextStatus)
	}

	var updated Appointment
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			currentStatusStr string
			customerID       uuid.UUID
			serviceID        uuid.UUID
			resourceID       uuid.UUID
			packageID        *uuid.UUID
			startAt          time.Time
			isControlSession bool
		)
		if err := tx.QueryRow(ctx, `
			SELECT status, customer_id, service_id, resource_id, package_id, start_at, is_control_session
			FROM appointments
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, appointmentID, tenantID).Scan(&currentStatusStr, &customerID, &serviceID, &resourceID, &packageID, &startAt, &isControlSession); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lock appointment for status update: %w", err)
		}

		if opts.SpecialistUserID != nil {
			var owned bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM staff_or_rooms r
					WHERE r.tenant_id = $1
					  AND r.user_id = $2
					  AND (
						  r.id = $3
						  OR EXISTS (
							  SELECT 1
							  FROM appointment_resources ar
							  WHERE ar.tenant_id = $1 AND ar.appointment_id = $4 AND ar.resource_id = r.id
						  )
					  )
				)
			`, tenantID, *opts.SpecialistUserID, resourceID, appointmentID).Scan(&owned); err != nil {
				return fmt.Errorf("verify specialist appointment ownership: %w", err)
			}
			if !owned {
				return ErrForbiddenAppointment
			}
		}

		currentStatus := Status(currentStatusStr)
		if err := ValidateTransition(currentStatus, nextStatus); err != nil {
			return err
		}

		// Atomic package session deduction when marking a REGULAR appointment as completed.
		// Free control sessions (is_control_session = true) NEVER deduct from package sessions.
		resolvedPackageID := packageID
		var eligFrom, eligUntil, nextRecDate *string
		if currentStatus != StatusCompleted && nextStatus == StatusCompleted && !isControlSession {
			if packageID != nil {
				var pkgStatus string
				var remaining int
				if err := tx.QueryRow(ctx, `
					SELECT status, remaining_sessions FROM packages
					WHERE id = $1 AND tenant_id = $2
					FOR UPDATE
				`, *packageID, tenantID).Scan(&pkgStatus, &remaining); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return ErrInsufficientPackageSessions
					}
					return err
				}
				if pkgStatus == "frozen" {
					return ErrPackageFrozen
				}
				if pkgStatus != "active" || remaining <= 0 {
					return ErrInsufficientPackageSessions
				}
				if _, err := tx.Exec(ctx, `
					UPDATE packages
					SET remaining_sessions = remaining_sessions - 1,
					    status = CASE WHEN remaining_sessions - 1 = 0 THEN 'completed' ELSE status END
					WHERE id = $1 AND tenant_id = $2 AND status = 'active' AND remaining_sessions > 0
				`, *packageID, tenantID); err != nil {
					return fmt.Errorf("deduct package session: %w", err)
				}
			} else {
				var autoPkgID uuid.UUID
				err := tx.QueryRow(ctx, `
					SELECT id
					FROM packages
					WHERE tenant_id = $1
					  AND customer_id = $2
					  AND service_id = $3
					  AND status = 'active'
					  AND remaining_sessions > 0
					ORDER BY created_at ASC
					LIMIT 1
					FOR UPDATE
				`, tenantID, customerID, serviceID).Scan(&autoPkgID)
				if err == nil {
					if _, err := tx.Exec(ctx, `
						UPDATE packages
						SET remaining_sessions = remaining_sessions - 1,
						    status = CASE WHEN remaining_sessions - 1 = 0 THEN 'completed' ELSE status END
						WHERE id = $1 AND tenant_id = $2 AND status = 'active' AND remaining_sessions > 0
					`, autoPkgID, tenantID); err != nil {
						return fmt.Errorf("deduct auto-matched package session: %w", err)
					}
					resolvedPackageID = &autoPkgID
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("lookup customer active package: %w", err)
				}
			}

			// Compute free control session window (15-20d) AND smart next-session suggestion (e.g., 28d face / 42-56d body).
			var (
				ctrlEnabled  bool
				minDays      int
				maxDays      int
				intervalDays int
				tz           string
			)
			if err := tx.QueryRow(ctx, `
				SELECT s.control_session_enabled, s.control_min_days, s.control_max_days,
				       s.recommended_interval_days, t.timezone
				FROM services s
				JOIN tenants t ON t.id = s.tenant_id
				WHERE s.id = $1 AND s.tenant_id = $2
			`, serviceID, tenantID).Scan(&ctrlEnabled, &minDays, &maxDays, &intervalDays, &tz); err == nil {
				loc, lerr := time.LoadLocation(tz)
				if lerr != nil {
					loc = time.FixedZone("TRT", 3*3600)
				}
				if ctrlEnabled {
					fromStr, untilStr := ComputeControlWindow(startAt, minDays, maxDays, loc)
					eligFrom = &fromStr
					eligUntil = &untilStr
				}
				if intervalDays > 0 {
					nextRecDate = ComputeNextRecommendedDate(startAt, intervalDays, loc)
				}
			}
		}

		// Automatic No-Show tracking & blacklist threshold (>= 2 no-shows triggers warning/blacklist).
		if currentStatus != StatusNoShow && nextStatus == StatusNoShow {
			if _, err := tx.Exec(ctx, `
				UPDATE customers
				SET no_show_count = no_show_count + 1,
				    is_blacklisted = CASE WHEN no_show_count + 1 >= 2 THEN TRUE ELSE is_blacklisted END,
				    blacklist_reason = CASE
				        WHEN no_show_count + 1 >= 2 AND blacklist_reason = ''
				        THEN 'Otomatik uyarı: 2+ randevuya gelmedi (No-Show)'
				        ELSE blacklist_reason
				    END
				WHERE id = $1 AND tenant_id = $2
			`, customerID, tenantID); err != nil {
				return fmt.Errorf("update customer no_show counter: %w", err)
			}
		}

		// Sync multi-resource active lock state (releases all resources on completed/cancelled/no_show).
		if _, err := tx.Exec(ctx, `
			UPDATE appointment_resources
			SET is_active = $1
			WHERE appointment_id = $2 AND tenant_id = $3
		`, nextStatus.IsActiveBlock(), appointmentID, tenantID); err != nil {
			return fmt.Errorf("sync appointment_resources active state: %w", err)
		}

		var (
			statusStr           string
			rawExtraSvcIDsOut   []byte
			rawExtraSvcNamesOut []byte
			rawZonesOut         []byte
			sessionNoteVal      *string
		)
		if opts.SessionNotes != nil {
			trimmed := strings.TrimSpace(*opts.SessionNotes)
			if trimmed != "" {
				sessionNoteVal = &trimmed
			}
		}
		err := tx.QueryRow(ctx, `
			UPDATE appointments
			SET status = $1,
			    package_id = $2,
			    control_eligible_from = COALESCE($3::date, control_eligible_from),
			    control_eligible_until = COALESCE($4::date, control_eligible_until),
			    next_recommended_date = COALESCE($5::date, next_recommended_date),
			    session_notes = COALESCE($6, session_notes),
			    actual_minutes = COALESCE($7, actual_minutes)
			WHERE id = $8 AND tenant_id = $9
			RETURNING id, tenant_id, customer_id, service_id, resource_id, package_id,
			          extra_service_ids, extra_service_names, total_list_price::float8,
			          zone_names, duration_override_min, actual_minutes, COALESCE(session_notes, ''),
			          start_at, end_at, blocked_until, status,
			          is_control_session, parent_appointment_id,
			          to_char(control_eligible_from, 'YYYY-MM-DD'),
			          to_char(control_eligible_until, 'YYYY-MM-DD'),
			          to_char(next_recommended_date, 'YYYY-MM-DD'),
			          reminder_24h_sent, reminder_2h_sent, created_at
		`, string(nextStatus), resolvedPackageID, eligFrom, eligUntil, nextRecDate,
			sessionNoteVal, opts.ActualMinutes, appointmentID, tenantID,
		).Scan(
			&updated.ID, &updated.TenantID, &updated.CustomerID, &updated.ServiceID,
			&updated.ResourceID, &updated.PackageID,
			&rawExtraSvcIDsOut, &rawExtraSvcNamesOut, &updated.TotalListPrice,
			&rawZonesOut, &updated.DurationOverrideMin, &updated.ActualMinutes, &updated.SessionNotes,
			&updated.StartAt, &updated.EndAt,
			&updated.BlockedUntil, &statusStr,
			&updated.IsControlSession, &updated.ParentAppointmentID,
			&updated.ControlEligibleFrom, &updated.ControlEligibleUntil,
			&updated.NextRecommendedDate,
			&updated.Reminder24hSent, &updated.Reminder2hSent, &updated.CreatedAt,
		)
		if err != nil {
			return fmt.Errorf("update appointment status: %w", err)
		}
		updated.ExtraServiceIDs = decodeUUIDSlice(rawExtraSvcIDsOut)
		updated.ExtraServiceNames = decodeZoneNames(rawExtraSvcNamesOut)
		updated.ZoneNames = decodeZoneNames(rawZonesOut)
		updated.Status = Status(statusStr)
		resIDs, err := loadAppointmentResourceIDsTx(ctx, tx, tenantID, appointmentID, updated.ResourceID)
		if err != nil {
			return err
		}
		updated.ResourceIDs = resIDs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// GetByID fetches a single appointment within the tenant's RLS boundary.
func (s *Service) GetByID(ctx context.Context, tenantID, appointmentID uuid.UUID) (*Appointment, error) {
	var apt Appointment
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			statusStr           string
			rawExtraSvcIDsOut   []byte
			rawExtraSvcNamesOut []byte
			rawZonesOut         []byte
		)
		err := tx.QueryRow(ctx, `
			SELECT id, tenant_id, customer_id, service_id, resource_id, package_id,
			       extra_service_ids, extra_service_names, total_list_price::float8,
			       zone_names, duration_override_min, actual_minutes, COALESCE(session_notes, ''),
			       start_at, end_at, blocked_until, status,
			       is_control_session, parent_appointment_id,
			       to_char(control_eligible_from, 'YYYY-MM-DD'),
			       to_char(control_eligible_until, 'YYYY-MM-DD'),
			       to_char(next_recommended_date, 'YYYY-MM-DD'),
			       reminder_24h_sent, reminder_2h_sent, created_at
			FROM appointments
			WHERE id = $1 AND tenant_id = $2
		`, appointmentID, tenantID).Scan(
			&apt.ID, &apt.TenantID, &apt.CustomerID, &apt.ServiceID,
			&apt.ResourceID, &apt.PackageID,
			&rawExtraSvcIDsOut, &rawExtraSvcNamesOut, &apt.TotalListPrice,
			&rawZonesOut, &apt.DurationOverrideMin, &apt.ActualMinutes, &apt.SessionNotes,
			&apt.StartAt, &apt.EndAt,
			&apt.BlockedUntil, &statusStr,
			&apt.IsControlSession, &apt.ParentAppointmentID,
			&apt.ControlEligibleFrom, &apt.ControlEligibleUntil,
			&apt.NextRecommendedDate,
			&apt.Reminder24hSent, &apt.Reminder2hSent, &apt.CreatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		apt.ExtraServiceIDs = decodeUUIDSlice(rawExtraSvcIDsOut)
		apt.ExtraServiceNames = decodeZoneNames(rawExtraSvcNamesOut)
		apt.ZoneNames = decodeZoneNames(rawZonesOut)
		apt.Status = Status(statusStr)
		resIDs, err := loadAppointmentResourceIDsTx(ctx, tx, tenantID, appointmentID, apt.ResourceID)
		if err != nil {
			return err
		}
		apt.ResourceIDs = resIDs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &apt, nil
}

// Delete permanently deletes a non-finalized appointment within the tenant's RLS boundary.
// Completed and in_progress appointments (or appointments linked to financial receivables)
// are protected from hard deletion to preserve session & accounting integrity.
func (s *Service) Delete(ctx context.Context, tenantID, appointmentID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var statusStr string
		if err := tx.QueryRow(ctx, `
			SELECT status FROM appointments
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, appointmentID, tenantID).Scan(&statusStr); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lock appointment for delete: %w", err)
		}

		if err := CanDeleteStatus(Status(statusStr)); err != nil {
			return err
		}

		var hasReceivable bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM receivables WHERE appointment_id = $1 AND tenant_id = $2)
		`, appointmentID, tenantID).Scan(&hasReceivable); err != nil {
			return err
		}
		if hasReceivable {
			return fmt.Errorf("%w: bu randevuya bağlı cari/tahsilat kaydı mevcut", ErrCannotDeleteAppointment)
		}

		tag, err := tx.Exec(ctx, `
			DELETE FROM appointments
			WHERE id = $1 AND tenant_id = $2
		`, appointmentID, tenantID)
		if err != nil {
			return fmt.Errorf("delete appointment: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// GetSlip loads a complete, print-ready appointment card/receipt inside the tenant's RLS boundary.
func (s *Service) GetSlip(ctx context.Context, tenantID, appointmentID uuid.UUID) (*Slip, error) {
	var slip Slip
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			statusStr           string
			customerID          uuid.UUID
			rawExtraSvcNamesOut []byte
			rawZonesOut         []byte
		)
		err := tx.QueryRow(ctx, `
			SELECT a.id,
			       t.name, t.timezone,
			       c.id, c.full_name, c.phone,
			       s.name, a.extra_service_names, s.pricing_mode, a.zone_names,
			       COALESCE(a.duration_override_min, s.duration_min),
			       a.actual_minutes, COALESCE(a.session_notes, ''),
			       COALESCE(a.total_list_price, s.price)::float8,
			       r.name, r.role,
			       a.start_at, a.end_at, a.status,
			       a.is_control_session,
			       to_char(a.control_eligible_from, 'DD.MM.YYYY'),
			       to_char(a.control_eligible_until, 'DD.MM.YYYY'),
			       to_char(a.next_recommended_date, 'DD.MM.YYYY'),
			       a.package_id, p.total_sessions, p.remaining_sessions
			FROM appointments a
			JOIN tenants t ON t.id = a.tenant_id
			JOIN customers c ON c.id = a.customer_id
			JOIN services s ON s.id = a.service_id
			JOIN staff_or_rooms r ON r.id = a.resource_id
			LEFT JOIN packages p ON p.id = a.package_id
			WHERE a.id = $1 AND a.tenant_id = $2
		`, appointmentID, tenantID).Scan(
			&slip.AppointmentID,
			&slip.SalonName, &slip.SalonTimezone,
			&customerID, &slip.CustomerName, &slip.CustomerPhone,
			&slip.ServiceName, &rawExtraSvcNamesOut, &slip.PricingMode, &rawZonesOut,
			&slip.DurationMin, &slip.ActualMinutes, &slip.SessionNotes,
			&slip.ServicePrice,
			&slip.ResourceName, &slip.ResourceRole,
			&slip.StartAt, &slip.EndAt, &statusStr,
			&slip.IsControlSession, &slip.ControlEligibleFrom, &slip.ControlEligibleUntil,
			&slip.NextRecommendedDate,
			&slip.PackageID, &slip.PackageTotal, &slip.PackageRemaining,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		slip.ExtraServiceNames = decodeZoneNames(rawExtraSvcNamesOut)
		slip.ZoneNames = decodeZoneNames(rawZonesOut)
		slip.Status = Status(statusStr)

		// Load all assigned resources (specialist + laser device + room) for the printed card.
		rRows, err := tx.Query(ctx, `
			SELECT r.name
			FROM appointment_resources ar
			JOIN staff_or_rooms r ON r.id = ar.resource_id
			WHERE ar.appointment_id = $1 AND ar.tenant_id = $2
			ORDER BY r.role ASC, r.name ASC
		`, appointmentID, tenantID)
		if err != nil {
			return err
		}
		for rRows.Next() {
			var name string
			if err := rRows.Scan(&name); err != nil {
				rRows.Close()
				return err
			}
			slip.ResourceNames = append(slip.ResourceNames, name)
		}
		rRows.Close()
		if len(slip.ResourceNames) == 0 && slip.ResourceName != "" {
			slip.ResourceNames = []string{slip.ResourceName}
		}

		// Also fetch customer's aggregate active/completed session summary across non-cancelled, non-transferred packages.
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(total_sessions), 0)::int,
			       COALESCE(SUM(remaining_sessions), 0)::int
			FROM packages
			WHERE tenant_id = $1
			  AND customer_id = $2
			  AND status NOT IN ('cancelled_settled', 'transferred')
		`, tenantID, customerID).Scan(&slip.CustomerTotalSess, &slip.CustomerRemSess); err != nil {
			return err
		}

		// Count customer's total completed regular visits (useful for single-session customers).
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::int
			FROM appointments
			WHERE tenant_id = $1
			  AND customer_id = $2
			  AND status = 'completed'
			  AND is_control_session = FALSE
		`, tenantID, customerID).Scan(&slip.CompletedVisitsCount); err != nil {
			return err
		}

		// Determine live payment status for the slip.
		switch {
		case slip.IsControlSession:
			slip.PaymentStatus = "free_control"
		case slip.PackageID != nil:
			slip.PaymentStatus = "package"
		default:
			var recTotal, recPaid, recRefund float64
			err := tx.QueryRow(ctx, `
				SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8
				FROM receivables
				WHERE tenant_id = $1 AND appointment_id = $2
				ORDER BY created_at DESC
				LIMIT 1
			`, tenantID, appointmentID).Scan(&recTotal, &recPaid, &recRefund)
			if err == nil {
				netPaid := recPaid - recRefund
				if netPaid < 0 {
					netPaid = 0
				}
				rem := recTotal - netPaid
				if rem < 0 {
					rem = 0
				}
				slip.PaidAmount = netPaid
				slip.RemainingAmount = rem
				if rem == 0 && recTotal > 0 {
					slip.PaymentStatus = "paid"
				} else if netPaid > 0 {
					slip.PaymentStatus = "partial"
				} else {
					slip.PaymentStatus = "unpaid"
				}
			} else {
				slip.PaymentStatus = "unpaid"
				slip.RemainingAmount = slip.ServicePrice
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	loc, err := time.LoadLocation(slip.SalonTimezone)
	if err != nil {
		loc = time.FixedZone("TRT", 3*3600)
	}
	localStart := slip.StartAt.In(loc)
	localEnd := slip.EndAt.In(loc)

	slip.ReferenceCode = strings.ToUpper(slip.AppointmentID.String()[:8])
	slip.LocalDate = localStart.Format("02.01.2006")
	slip.LocalTimeRange = fmt.Sprintf("%s – %s", localStart.Format("15:04"), localEnd.Format("15:04"))
	slip.PrintedAt = time.Now().In(loc).Format("02.01.2006 15:04")
	return &slip, nil
}

// List returns appointments matching the filter within the tenant's RLS boundary.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID, filter ListFilter) ([]Appointment, error) {
	items := make([]Appointment, 0)
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			conds = []string{"tenant_id = $1"}
			args  = []any{tenantID}
		)
		if filter.From != nil {
			args = append(args, filter.From.UTC())
			conds = append(conds, fmt.Sprintf("start_at >= $%d", len(args)))
		}
		if filter.To != nil {
			args = append(args, filter.To.UTC())
			conds = append(conds, fmt.Sprintf("start_at <= $%d", len(args)))
		}
		if filter.ResourceID != nil {
			args = append(args, *filter.ResourceID)
			conds = append(conds, fmt.Sprintf("resource_id = $%d", len(args)))
		}
		if filter.CustomerID != nil {
			args = append(args, *filter.CustomerID)
			conds = append(conds, fmt.Sprintf("customer_id = $%d", len(args)))
		}
		if filter.Status != nil {
			args = append(args, string(*filter.Status))
			conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
		}

		query := fmt.Sprintf(`
			SELECT id, tenant_id, customer_id, service_id, resource_id, package_id,
			       extra_service_ids, extra_service_names, total_list_price::float8,
			       zone_names, duration_override_min, actual_minutes, COALESCE(session_notes, ''),
			       start_at, end_at, blocked_until, status,
			       is_control_session, parent_appointment_id,
			       to_char(control_eligible_from, 'YYYY-MM-DD'),
			       to_char(control_eligible_until, 'YYYY-MM-DD'),
			       to_char(next_recommended_date, 'YYYY-MM-DD'),
			       reminder_24h_sent, reminder_2h_sent, created_at
			FROM appointments
			WHERE %s
			ORDER BY start_at ASC
			LIMIT 200
		`, strings.Join(conds, " AND "))

		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var a Appointment
			var statusStr string
			var rawExtraSvcIDsOut, rawExtraSvcNamesOut, rawZonesOut []byte
			if err := rows.Scan(
				&a.ID, &a.TenantID, &a.CustomerID, &a.ServiceID,
				&a.ResourceID, &a.PackageID,
				&rawExtraSvcIDsOut, &rawExtraSvcNamesOut, &a.TotalListPrice,
				&rawZonesOut, &a.DurationOverrideMin, &a.ActualMinutes, &a.SessionNotes,
				&a.StartAt, &a.EndAt,
				&a.BlockedUntil, &statusStr,
				&a.IsControlSession, &a.ParentAppointmentID,
				&a.ControlEligibleFrom, &a.ControlEligibleUntil,
				&a.NextRecommendedDate,
				&a.Reminder24hSent, &a.Reminder2hSent, &a.CreatedAt,
			); err != nil {
				rows.Close()
				return err
			}
			a.ExtraServiceIDs = decodeUUIDSlice(rawExtraSvcIDsOut)
			a.ExtraServiceNames = decodeZoneNames(rawExtraSvcNamesOut)
			a.ZoneNames = decodeZoneNames(rawZonesOut)
			a.Status = Status(statusStr)
			items = append(items, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		if len(items) > 0 {
			aptIDs := make([]uuid.UUID, len(items))
			for i := range items {
				aptIDs[i] = items[i].ID
			}
			resMap, err := loadAppointmentResourceIDsBatchTx(ctx, tx, tenantID, aptIDs)
			if err != nil {
				return err
			}
			for i := range items {
				if ids := resMap[items[i].ID]; len(ids) > 0 {
					items[i].ResourceIDs = ids
				} else if items[i].ResourceID != uuid.Nil {
					items[i].ResourceIDs = []uuid.UUID{items[i].ResourceID}
				}
			}
		}
		return nil
	})
	return items, err
}

// HandleWhatsAppAction updates an appointment's status in response to an interactive
// WhatsApp quick-reply button click (CONFIRM_APT / CANCEL_APT) scoped to the tenant
// and verified against the sender's phone or wa_id.
func (s *Service) HandleWhatsAppAction(ctx context.Context, tenantID, appointmentID uuid.UUID, senderWAID string, nextStatus Status) (bool, error) {
	if nextStatus != StatusConfirmed && nextStatus != StatusCancelled {
		return false, ErrInvalidStatus
	}

	var updated bool
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			curStatusStr  string
			customerID    uuid.UUID
			customerPhone string
			customerWAID  *string
		)
		err := tx.QueryRow(ctx, `
			SELECT a.status, a.customer_id, c.phone, c.wa_id
			FROM appointments a
			JOIN customers c ON c.id = a.customer_id
			WHERE a.id = $1 AND a.tenant_id = $2
			FOR UPDATE OF a
		`, appointmentID, tenantID).Scan(&curStatusStr, &customerID, &customerPhone, &customerWAID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		// Verify sender matches the appointment's customer (Meta wa_id omits leading '+').
		normalizedPhone := strings.TrimPrefix(customerPhone, "+")
		matchesPhone := senderWAID != "" && (senderWAID == normalizedPhone || (customerWAID != nil && *customerWAID == senderWAID))
		if !matchesPhone {
			return errors.New("webhook sender does not match appointment customer")
		}

		// Persist customer's verified wa_id if not stored yet.
		if customerWAID == nil || *customerWAID == "" {
			_, _ = tx.Exec(ctx, `UPDATE customers SET wa_id = $1 WHERE id = $2 AND tenant_id = $3`, senderWAID, customerID, tenantID)
		}

		curStatus := Status(curStatusStr)
		if curStatus == nextStatus {
			return nil
		}
		if err := ValidateTransition(curStatus, nextStatus); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE appointments SET status = $1 WHERE id = $2 AND tenant_id = $3
		`, string(nextStatus), appointmentID, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE appointment_resources SET is_active = $1 WHERE appointment_id = $2 AND tenant_id = $3
		`, nextStatus.IsActiveBlock(), appointmentID, tenantID); err != nil {
			return err
		}
		updated = true
		return nil
	})
	return updated, err
}

func loadAppointmentResourceIDsBatchTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, appointmentIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	result := make(map[uuid.UUID][]uuid.UUID, len(appointmentIDs))
	if len(appointmentIDs) == 0 {
		return result, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT appointment_id, resource_id
		FROM appointment_resources
		WHERE tenant_id = $1 AND appointment_id = ANY($2)
		ORDER BY appointment_id ASC, resource_id ASC
	`, tenantID, appointmentIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var aptID, resID uuid.UUID
		if err := rows.Scan(&aptID, &resID); err != nil {
			return nil, err
		}
		result[aptID] = append(result[aptID], resID)
	}
	return result, rows.Err()
}

func loadAppointmentResourceIDsTx(ctx context.Context, tx pgx.Tx, tenantID, appointmentID, fallbackResourceID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `
		SELECT resource_id FROM appointment_resources
		WHERE appointment_id = $1 AND tenant_id = $2
		ORDER BY resource_id ASC
	`, appointmentID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]uuid.UUID, 0, 3)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 && fallbackResourceID != uuid.Nil {
		ids = append(ids, fallbackResourceID)
	}
	return ids, nil
}

// Unused import safeguard check helper for time formatting if needed externally.
var _ = time.RFC3339

func cleanZoneNames(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, z := range raw {
		trimmed := strings.TrimSpace(z)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func encodeZoneNames(zones []string) []byte {
	clean := cleanZoneNames(zones)
	b, err := json.Marshal(clean)
	if err != nil {
		return []byte("[]")
	}
	return b
}

func decodeZoneNames(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func encodeUUIDSlice(ids []uuid.UUID) []byte {
	if len(ids) == 0 {
		return []byte("[]")
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return []byte("[]")
	}
	return b
}

func decodeUUIDSlice(raw []byte) []uuid.UUID {
	if len(raw) == 0 {
		return []uuid.UUID{}
	}
	var out []uuid.UUID
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []uuid.UUID{}
	}
	return out
}

func filterExtraServiceIDs(primaryID uuid.UUID, extras []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]struct{}{primaryID: {}}
	out := make([]uuid.UUID, 0, len(extras))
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
	return out
}

func baseDurationDiff(a, b int) int { return a - b }

func baseDurationForCombo(ctx context.Context, tx pgx.Tx, tenantID, svcID uuid.UUID) int {
	var d int
	_ = tx.QueryRow(ctx, `SELECT duration_min FROM services WHERE id = $1 AND tenant_id = $2`, svcID, tenantID).Scan(&d)
	return d
}

// verifyServiceResourceEligibilityTx enforces optional service_resources restrictions.
// When a service has zero rows in service_resources, all tenant resources remain eligible.
func verifyServiceResourceEligibilityTx(ctx context.Context, tx pgx.Tx, tenantID, serviceID uuid.UUID, selected []uuid.UUID) error {
	rows, err := tx.Query(ctx, `
		SELECT resource_id FROM service_resources
		WHERE tenant_id = $1 AND service_id = $2
	`, tenantID, serviceID)
	if err != nil {
		return err
	}
	allowed := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var rid uuid.UUID
		if err := rows.Scan(&rid); err != nil {
			rows.Close()
			return err
		}
		allowed[rid] = struct{}{}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(allowed) == 0 {
		return nil
	}
	for _, rid := range selected {
		if _, ok := allowed[rid]; !ok {
			return ErrResourceNotEligible
		}
	}
	return nil
}
