package appointment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

// WorkingHour defines opening and closing times for a weekday (0 = Sunday .. 6 = Saturday).
type WorkingHour struct {
	DayOfWeek int    `json:"day_of_week"`
	OpenTime  string `json:"open_time"`  // HH:MM
	CloseTime string `json:"close_time"` // HH:MM
	IsClosed  bool   `json:"is_closed"`
}

// TimeBlock represents an occupied resource interval [StartAt, BlockedUntil).
type TimeBlock struct {
	StartAt      time.Time
	BlockedUntil time.Time
}

// Slot represents a single bookable appointment slot.
type Slot struct {
	StartAt      time.Time `json:"start_at"`
	EndAt        time.Time `json:"end_at"`
	BlockedUntil time.Time `json:"blocked_until"`
	LocalStart   string    `json:"local_start"`
	LocalEnd     string    `json:"local_end"`
}

// ResourceAvailability groups available slots for one specialist, device, or room.
type ResourceAvailability struct {
	ResourceID   uuid.UUID `json:"resource_id"`
	ResourceName string    `json:"resource_name"`
	ResourceRole string    `json:"resource_role"`
	Slots        []Slot    `json:"slots"`
}

// AvailabilityResponse is returned by GET /api/v1/availability.
type AvailabilityResponse struct {
	Date                string                 `json:"date"`
	Timezone            string                 `json:"timezone"`
	ServiceID           uuid.UUID              `json:"service_id"`
	ServiceName         string                 `json:"service_name"`
	DurationMin         int                    `json:"duration_min"`
	BufferMin           int                    `json:"buffer_min"`
	IsClosed            bool                   `json:"is_closed"`
	CombinedResourceIDs []uuid.UUID            `json:"combined_resource_ids,omitempty"`
	CombinedSlots       []Slot                 `json:"combined_slots,omitempty"`
	Resources           []ResourceAvailability `json:"resources"`
}

// DefaultWorkingHours returns sensible beauty salon hours (Mon-Sat 09:00-19:00, Sun closed).
func DefaultWorkingHours() []WorkingHour {
	hours := make([]WorkingHour, 7)
	for day := 0; day < 7; day++ {
		hours[day] = WorkingHour{
			DayOfWeek: day,
			OpenTime:  "09:00",
			CloseTime: "19:00",
			IsClosed:  day == 0,
		}
	}
	return hours
}

// CalculateSlots computes all conflict-free slots inside [windowStart, windowEnd]
// that satisfy the GiST exclusion rule [start_at, end_at + buffer_min) against busy blocks.
func CalculateSlots(
	windowStart, windowEnd, now time.Time,
	durationMin, bufferMin, stepMin int,
	busy []TimeBlock,
	loc *time.Location,
) []Slot {
	if durationMin <= 0 || !windowEnd.After(windowStart) {
		return []Slot{}
	}
	if stepMin <= 0 {
		stepMin = 15
	}
	if loc == nil {
		loc = time.UTC
	}

	step := time.Duration(stepMin) * time.Minute
	slots := make([]Slot, 0)

	for cursor := windowStart; ; cursor = cursor.Add(step) {
		endAt, blockedUntil := ComputeTimeWindow(cursor, durationMin, bufferMin)
		if endAt.After(windowEnd) {
			break
		}
		if !now.IsZero() && cursor.Before(now) {
			continue
		}

		conflict := false
		for _, b := range busy {
			if cursor.Before(b.BlockedUntil) && blockedUntil.After(b.StartAt) {
				conflict = true
				break
			}
		}
		if conflict {
			continue
		}

		slots = append(slots, Slot{
			StartAt:      cursor.UTC(),
			EndAt:        endAt.UTC(),
			BlockedUntil: blockedUntil.UTC(),
			LocalStart:   cursor.In(loc).Format("15:04"),
			LocalEnd:     endAt.In(loc).Format("15:04"),
		})
	}
	return slots
}

// GetWorkingHours returns the tenant's configured weekly schedule (falling back to defaults).
func (s *Service) GetWorkingHours(ctx context.Context, tenantID uuid.UUID) ([]WorkingHour, error) {
	defaults := DefaultWorkingHours()
	byDay := make(map[int]WorkingHour, 7)
	for _, d := range defaults {
		byDay[d.DayOfWeek] = d
	}

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT day_of_week, to_char(open_time, 'HH24:MI'), to_char(close_time, 'HH24:MI'), is_closed
			FROM salon_working_hours
			WHERE tenant_id = $1
			ORDER BY day_of_week ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var wh WorkingHour
			if err := rows.Scan(&wh.DayOfWeek, &wh.OpenTime, &wh.CloseTime, &wh.IsClosed); err != nil {
				return err
			}
			byDay[wh.DayOfWeek] = wh
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}

	result := make([]WorkingHour, 0, 7)
	for day := 0; day < 7; day++ {
		result = append(result, byDay[day])
	}
	return result, nil
}

// UpsertWorkingHours saves weekly working hours for the authenticated tenant.
func (s *Service) UpsertWorkingHours(ctx context.Context, tenantID uuid.UUID, items []WorkingHour) ([]WorkingHour, error) {
	if len(items) == 0 {
		return nil, errors.New("at least one working hour entry is required")
	}

	for _, item := range items {
		if item.DayOfWeek < 0 || item.DayOfWeek > 6 {
			return nil, fmt.Errorf("day_of_week must be between 0 and 6, got %d", item.DayOfWeek)
		}
		openT, err := parseHHMM(item.OpenTime)
		if err != nil {
			return nil, fmt.Errorf("invalid open_time %q (expected HH:MM)", item.OpenTime)
		}
		closeT, err := parseHHMM(item.CloseTime)
		if err != nil {
			return nil, fmt.Errorf("invalid close_time %q (expected HH:MM)", item.CloseTime)
		}
		if !item.IsClosed && !closeT.After(openT) {
			return nil, fmt.Errorf("close_time (%s) must be after open_time (%s) for day %d", item.CloseTime, item.OpenTime, item.DayOfWeek)
		}
	}

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		for _, item := range items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO salon_working_hours (tenant_id, day_of_week, open_time, close_time, is_closed, updated_at)
				VALUES ($1, $2, $3::time, $4::time, $5, NOW())
				ON CONFLICT (tenant_id, day_of_week) DO UPDATE
				SET open_time = EXCLUDED.open_time,
				    close_time = EXCLUDED.close_time,
				    is_closed = EXCLUDED.is_closed,
				    updated_at = NOW()
			`, tenantID, item.DayOfWeek, item.OpenTime, item.CloseTime, item.IsClosed); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return s.GetWorkingHours(ctx, tenantID)
}

// GetAvailability computes open appointment slots for a given date, service, and
// optional resource filter(s). When multiple resourceIDs are provided (e.g., specialist +
// laser device + room), CombinedSlots returns slots where ALL selected resources are free.
func (s *Service) GetAvailability(
	ctx context.Context,
	tenantID uuid.UUID,
	serviceID uuid.UUID,
	resourceFilters []uuid.UUID,
	dateStr string,
	stepMin int,
) (*AvailabilityResponse, error) {
	return s.GetAvailabilityWithZones(ctx, tenantID, serviceID, resourceFilters, nil, dateStr, stepMin)
}

// GetAvailabilityWithZones computes open slots using the summed duration of selected
// body_zones when zoneIDs is non-empty.
func (s *Service) GetAvailabilityWithZones(
	ctx context.Context,
	tenantID uuid.UUID,
	serviceID uuid.UUID,
	resourceFilters []uuid.UUID,
	zoneIDs []uuid.UUID,
	dateStr string,
	stepMin int,
) (*AvailabilityResponse, error) {
	return s.GetAvailabilityWithOptions(ctx, tenantID, serviceID, nil, resourceFilters, zoneIDs, dateStr, stepMin)
}

// GetAvailabilityWithOptions computes open slots taking into account combo extra
// services, selected body zones, and optional service_resources eligibility bindings.
func (s *Service) GetAvailabilityWithOptions(
	ctx context.Context,
	tenantID uuid.UUID,
	serviceID uuid.UUID,
	extraServiceIDs []uuid.UUID,
	resourceFilters []uuid.UUID,
	zoneIDs []uuid.UUID,
	dateStr string,
	stepMin int,
) (*AvailabilityResponse, error) {
	if stepMin <= 0 {
		stepMin = 15
	}
	if stepMin < 5 || stepMin > 120 {
		return nil, errors.New("step_min must be between 5 and 120")
	}

	var (
		timezone    string
		serviceName string
		durationMin int
		bufferMin   int
		dayHours    WorkingHour
		resources   []ResourceAvailability
		busyByRes   = make(map[uuid.UUID][]TimeBlock)
		loc         *time.Location
		dayDate     time.Time
	)

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT timezone FROM tenants WHERE id = $1`, tenantID).Scan(&timezone); err != nil {
			return fmt.Errorf("lookup tenant timezone: %w", err)
		}

		var err error
		loc, err = time.LoadLocation(timezone)
		if err != nil {
			loc = time.FixedZone("TRT", 3*3600)
			timezone = "Europe/Istanbul"
		}

		dayDate, err = time.ParseInLocation("2006-01-02", dateStr, loc)
		if err != nil {
			return errors.New("date must be in YYYY-MM-DD format")
		}

		if err := tx.QueryRow(ctx, `
			SELECT name, duration_min, buffer_min
			FROM services
			WHERE id = $1 AND tenant_id = $2
		`, serviceID, tenantID).Scan(&serviceName, &durationMin, &bufferMin); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrServiceNotFound
			}
			return err
		}

		if len(zoneIDs) > 0 {
			var zoneTotalMin int
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE(SUM(duration_min), 0)::int
				FROM body_zones
				WHERE tenant_id = $1 AND id = ANY($2)
			`, tenantID, zoneIDs).Scan(&zoneTotalMin); err != nil {
				return err
			}
			if zoneTotalMin > 0 {
				durationMin = zoneTotalMin
			}
		}

		filteredExtras := filterExtraServiceIDs(serviceID, extraServiceIDs)
		if len(filteredExtras) > 0 {
			var extraDur, extraMaxBuf int
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE(SUM(duration_min), 0)::int, COALESCE(MAX(buffer_min), 0)::int
				FROM services
				WHERE tenant_id = $1 AND id = ANY($2)
			`, tenantID, filteredExtras).Scan(&extraDur, &extraMaxBuf); err != nil {
				return err
			}
			durationMin += extraDur
			if extraMaxBuf > bufferMin {
				bufferMin = extraMaxBuf
			}
		}

		// Apply optional service_resources eligibility filter.
		eligibleRows, err := tx.Query(ctx, `
			SELECT resource_id FROM service_resources
			WHERE tenant_id = $1 AND service_id = $2
		`, tenantID, serviceID)
		if err != nil {
			return err
		}
		var eligibleIDs []uuid.UUID
		eligibleSet := make(map[uuid.UUID]struct{})
		for eligibleRows.Next() {
			var rid uuid.UUID
			if err := eligibleRows.Scan(&rid); err != nil {
				eligibleRows.Close()
				return err
			}
			eligibleIDs = append(eligibleIDs, rid)
			eligibleSet[rid] = struct{}{}
		}
		eligibleRows.Close()
		if err := eligibleRows.Err(); err != nil {
			return err
		}
		if len(eligibleIDs) > 0 {
			if len(resourceFilters) == 0 {
				resourceFilters = eligibleIDs
			} else {
				for _, rf := range resourceFilters {
					if _, ok := eligibleSet[rf]; !ok {
						return ErrResourceNotEligible
					}
				}
			}
		}

		// Load weekday working hours or fall back to defaults.
		weekday := int(dayDate.Weekday())
		dayHours = DefaultWorkingHours()[weekday]
		err = tx.QueryRow(ctx, `
			SELECT day_of_week, to_char(open_time, 'HH24:MI'), to_char(close_time, 'HH24:MI'), is_closed
			FROM salon_working_hours
			WHERE tenant_id = $1 AND day_of_week = $2
		`, tenantID, weekday).Scan(&dayHours.DayOfWeek, &dayHours.OpenTime, &dayHours.CloseTime, &dayHours.IsClosed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		// Load target resources.
		var rows pgx.Rows
		if len(resourceFilters) > 0 {
			rows, err = tx.Query(ctx, `
				SELECT id, name, role FROM staff_or_rooms
				WHERE tenant_id = $1 AND id = ANY($2)
				ORDER BY role ASC, name ASC
			`, tenantID, resourceFilters)
		} else {
			rows, err = tx.Query(ctx, `
				SELECT id, name, role FROM staff_or_rooms
				WHERE tenant_id = $1
				ORDER BY role ASC, name ASC
			`, tenantID)
		}
		if err != nil {
			return err
		}
		for rows.Next() {
			var ra ResourceAvailability
			if err := rows.Scan(&ra.ResourceID, &ra.ResourceName, &ra.ResourceRole); err != nil {
				rows.Close()
				return err
			}
			ra.Slots = []Slot{}
			resources = append(resources, ra)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(resourceFilters) > 0 && len(resources) == 0 {
			return ErrResourceNotFound
		}

		if dayHours.IsClosed || len(resources) == 0 {
			return nil
		}

		// Fetch all active resource locks from appointment_resources overlapping that day.
		dayStartUTC := dayDate.UTC()
		dayEndUTC := dayDate.Add(24 * time.Hour).UTC()
		aptRows, err := tx.Query(ctx, `
			SELECT resource_id, start_at, blocked_until
			FROM appointment_resources
			WHERE tenant_id = $1
			  AND is_active = TRUE
			  AND tstzrange(start_at, blocked_until, '[)') && tstzrange($2, $3, '[)')
			ORDER BY start_at ASC
		`, tenantID, dayStartUTC, dayEndUTC)
		if err != nil {
			return err
		}
		defer aptRows.Close()

		for aptRows.Next() {
			var resID uuid.UUID
			var tb TimeBlock
			if err := aptRows.Scan(&resID, &tb.StartAt, &tb.BlockedUntil); err != nil {
				return err
			}
			busyByRes[resID] = append(busyByRes[resID], tb)
		}
		return aptRows.Err()
	})
	if err != nil {
		return nil, err
	}

	resp := &AvailabilityResponse{
		Date:        dateStr,
		Timezone:    timezone,
		ServiceID:   serviceID,
		ServiceName: serviceName,
		DurationMin: durationMin,
		BufferMin:   bufferMin,
		IsClosed:    dayHours.IsClosed,
		Resources:   resources,
	}

	if dayHours.IsClosed {
		return resp, nil
	}

	openParsed, _ := parseHHMM(dayHours.OpenTime)
	closeParsed, _ := parseHHMM(dayHours.CloseTime)
	windowStart := time.Date(dayDate.Year(), dayDate.Month(), dayDate.Day(), openParsed.Hour(), openParsed.Minute(), 0, 0, loc)
	windowEnd := time.Date(dayDate.Year(), dayDate.Month(), dayDate.Day(), closeParsed.Hour(), closeParsed.Minute(), 0, 0, loc)
	now := time.Now().In(loc)

	for i := range resp.Resources {
		busy := busyByRes[resp.Resources[i].ResourceID]
		sort.Slice(busy, func(a, b int) bool { return busy[a].StartAt.Before(busy[b].StartAt) })
		resp.Resources[i].Slots = CalculateSlots(windowStart, windowEnd, now, durationMin, bufferMin, stepMin, busy, loc)
	}

	// If caller selected multiple resources (e.g., specialist + device + room),
	// union all their busy intervals to compute exact joint conflict-free slots.
	if len(resourceFilters) > 1 {
		var combinedBusy []TimeBlock
		for _, r := range resp.Resources {
			combinedBusy = append(combinedBusy, busyByRes[r.ResourceID]...)
		}
		sort.Slice(combinedBusy, func(a, b int) bool { return combinedBusy[a].StartAt.Before(combinedBusy[b].StartAt) })
		resp.CombinedResourceIDs = resourceFilters
		resp.CombinedSlots = CalculateSlots(windowStart, windowEnd, now, durationMin, bufferMin, stepMin, combinedBusy, loc)
	}

	return resp, nil
}

func parseHHMM(raw string) (time.Time, error) {
	return time.Parse("15:04", strings.TrimSpace(raw))
}

// ============================================================================
// HTTP Handlers for Working Hours & Availability
// ============================================================================

// GetWorkingHours handles GET /api/v1/settings/working-hours.
func (h *Handler) GetWorkingHours(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	hours, err := h.svc.GetWorkingHours(r.Context(), claims.TenantID)
	if err != nil {
		h.logger.Error("get working hours failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to fetch working hours")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": hours})
}

type upsertWorkingHoursRequest struct {
	Items []WorkingHour `json:"items"`
}

// UpsertWorkingHours handles PUT /api/v1/settings/working-hours.
func (h *Handler) UpsertWorkingHours(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req upsertWorkingHoursRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	hours, err := h.svc.UpsertWorkingHours(r.Context(), claims.TenantID, req.Items)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": hours})
}

// GetAvailability handles GET /api/v1/availability?service_id=...&date=YYYY-MM-DD[&resource_id=...&step_min=15].
func (h *Handler) GetAvailability(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	q := r.URL.Query()
	serviceID, err := uuid.Parse(strings.TrimSpace(q.Get("service_id")))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "valid service_id query parameter is required")
		return
	}
	dateStr := strings.TrimSpace(q.Get("date"))
	if dateStr == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "date query parameter (YYYY-MM-DD) is required")
		return
	}

	var resourceFilters []uuid.UUID
	if rawRes := strings.TrimSpace(q.Get("resource_id")); rawRes != "" {
		parsed, err := uuid.Parse(rawRes)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid resource_id")
			return
		}
		resourceFilters = append(resourceFilters, parsed)
	}
	if rawList := strings.TrimSpace(q.Get("resource_ids")); rawList != "" {
		for _, part := range strings.Split(rawList, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			parsed, err := uuid.Parse(part)
			if err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid uuid in resource_ids")
				return
			}
			resourceFilters = append(resourceFilters, parsed)
		}
	}
	resourceFilters = NormalizeResourceIDs(uuid.Nil, resourceFilters)

	stepMin := 15
	if rawStep := strings.TrimSpace(q.Get("step_min")); rawStep != "" {
		parsed, err := strconv.Atoi(rawStep)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "step_min must be an integer")
			return
		}
		stepMin = parsed
	}

	var zoneIDs []uuid.UUID
	if rawZones := strings.TrimSpace(q.Get("zone_ids")); rawZones != "" {
		for _, part := range strings.Split(rawZones, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			parsed, err := uuid.Parse(part)
			if err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid uuid in zone_ids")
				return
			}
			zoneIDs = append(zoneIDs, parsed)
		}
	}

	var extraServiceIDs []uuid.UUID
	if rawExtras := strings.TrimSpace(q.Get("extra_service_ids")); rawExtras != "" {
		for _, part := range strings.Split(rawExtras, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			parsed, err := uuid.Parse(part)
			if err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_param", "invalid uuid in extra_service_ids")
				return
			}
			extraServiceIDs = append(extraServiceIDs, parsed)
		}
	}

	resp, err := h.svc.GetAvailabilityWithOptions(r.Context(), claims.TenantID, serviceID, extraServiceIDs, resourceFilters, zoneIDs, dateStr, stepMin)
	if err != nil {
		if errors.Is(err, ErrServiceNotFound) || errors.Is(err, ErrResourceNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		if errors.Is(err, ErrResourceNotEligible) {
			httpx.WriteError(w, http.StatusBadRequest, "resource_not_eligible", err.Error())
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "availability_error", err.Error())
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}
