package salon

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

type upcomingSessionDTO struct {
	PackageID            uuid.UUID  `json:"package_id"`
	CustomerID           uuid.UUID  `json:"customer_id"`
	CustomerName         string     `json:"customer_name"`
	CustomerPhone        string     `json:"customer_phone"`
	ServiceID            uuid.UUID  `json:"service_id"`
	ServiceName          string     `json:"service_name"`
	SubType              string     `json:"sub_type,omitempty"`
	BundleID             *uuid.UUID `json:"bundle_id,omitempty"`
	ZoneNames            []string   `json:"zone_names"`
	TotalSessions        int        `json:"total_sessions"`
	RemainingSessions    int        `json:"remaining_sessions"`
	NextSessionNo        int        `json:"next_session_no"`
	EffectiveStaffName   string     `json:"effective_staff_name,omitempty"`
	StaffSource          string     `json:"staff_source,omitempty"` // next_session | package | customer | ""
	NextSessionStaffName string     `json:"next_session_staff_name,omitempty"`
	AssignedStaffName    string     `json:"assigned_staff_name,omitempty"`
	PreferredStaffName   string     `json:"preferred_staff_name,omitempty"`
	NextSessionDate      *string    `json:"next_session_date,omitempty"`
	NextSessionTime      string     `json:"next_session_time,omitempty"`
	NextSessionNote      string     `json:"next_session_note,omitempty"`
	ScheduleStatus       string     `json:"schedule_status"` // today | overdue | upcoming | unscheduled
	MedicalFlags         []string   `json:"medical_flags"`
	MedicalAlert         string     `json:"medical_alert,omitempty"`
	LastSessionAt        *time.Time `json:"last_session_at,omitempty"`
	LastDeviceName       string     `json:"last_device_name,omitempty"`
	LastEnergyJoule      string     `json:"last_energy_joule,omitempty"`
	LastPulseMS          string     `json:"last_pulse_ms,omitempty"`
	LastSpotMM           string     `json:"last_spot_mm,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
}

type upcomingSessionCountsDTO struct {
	All         int `json:"all"`
	Today       int `json:"today"`
	Scheduled   int `json:"scheduled"`
	Unscheduled int `json:"unscheduled"`
	Completed   int `json:"completed"`
}

func parseOptionalDateParam(raw string) (*string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return nil, fmt.Errorf("tarih YYYY-MM-DD formatında olmalıdır")
	}
	formatted := parsed.Format("2006-01-02")
	return &formatted, nil
}

// ListUpcomingSessions handles GET /api/v1/sessions/upcoming.
// Lists active packages with remaining sessions with filters for schedule status,
// specialist, service, date range, special staff request, search (including zones), and sorting.
func (h *Handler) ListUpcomingSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	if filter == "" {
		filter = "all"
	}
	staffFilter := strings.TrimSpace(r.URL.Query().Get("staff"))
	serviceFilterRaw := strings.TrimSpace(r.URL.Query().Get("service_id"))
	var serviceFilter *uuid.UUID
	if serviceFilterRaw != "" {
		parsed, err := uuid.Parse(serviceFilterRaw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_service_id", "geçersiz service_id")
			return
		}
		serviceFilter = &parsed
	}
	dateFrom, err := parseOptionalDateParam(r.URL.Query().Get("date_from"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_date", err.Error())
		return
	}
	dateTo, err := parseOptionalDateParam(r.URL.Query().Get("date_to"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_date", err.Error())
		return
	}
	onlySpecial := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("only_special")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("only_special")) == "1"
	sortParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, offset := parsePagination(r, 50, 500)

	items := make([]upcomingSessionDTO, 0)
	var total int
	var counts upcomingSessionCountsDTO

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tzName)
		loc, lErr := time.LoadLocation(tzName)
		if lErr != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		todayStr := time.Now().In(loc).Format("2006-01-02")

		baseCTE := `
			WITH base AS (
				SELECT p.id AS package_id,
				       p.customer_id,
				       c.full_name AS customer_name,
				       c.phone AS customer_phone,
				       p.service_id,
				       s.name AS service_name,
				       p.sub_type,
				       p.bundle_id,
				       p.zone_names,
				       p.total_sessions,
				       p.remaining_sessions,
				       GREATEST(p.total_sessions - p.remaining_sessions + 1, 1)::int AS next_session_no,
				       p.next_session_staff_name,
				       p.assigned_staff_name,
				       c.preferred_staff_name,
				       COALESCE(NULLIF(p.next_session_staff_name, ''), NULLIF(p.assigned_staff_name, ''), NULLIF(c.preferred_staff_name, ''), '') AS effective_staff_name,
				       CASE
				           WHEN p.next_session_staff_name <> '' THEN 'next_session'
				           WHEN p.assigned_staff_name <> '' THEN 'package'
				           WHEN c.preferred_staff_name <> '' THEN 'customer'
				           ELSE ''
				       END AS staff_source,
				       p.next_session_date,
				       to_char(p.next_session_date, 'YYYY-MM-DD') AS next_session_date_str,
				       p.next_session_time,
				       p.next_session_note,
				       CASE
				           WHEN p.next_session_date IS NULL THEN 'unscheduled'
				           WHEN p.next_session_date = $2::date THEN 'today'
				           WHEN p.next_session_date < $2::date THEN 'overdue'
				           ELSE 'upcoming'
				       END AS schedule_status,
				       c.medical_flags,
				       c.medical_alert,
				       ls.created_at AS last_session_at,
				       COALESCE(BTRIM(ls.metadata->>'device_name'), '') AS last_device_name,
				       COALESCE(BTRIM(ls.metadata->>'energy_joule'), '') AS last_energy_joule,
				       COALESCE(BTRIM(ls.metadata->>'pulse_ms'), '') AS last_pulse_ms,
				       COALESCE(BTRIM(ls.metadata->>'spot_mm'), '') AS last_spot_mm,
				       p.created_at
				FROM packages p
				JOIN customers c ON c.id = p.customer_id
				JOIN services s ON s.id = p.service_id
				LEFT JOIN LATERAL (
					SELECT pe.created_at, pe.metadata
					FROM package_events pe
					WHERE pe.tenant_id = $1 AND pe.package_id = p.id AND pe.event_type = 'session_used'
					ORDER BY pe.created_at DESC
					LIMIT 1
				) ls ON TRUE
				WHERE p.tenant_id = $1
				  AND c.tenant_id = $1
				  AND s.tenant_id = $1
				  AND p.status = 'active'
				  AND p.remaining_sessions > 0
			)
		`

		// Global filter counts across the tenant.
		if err := tx.QueryRow(r.Context(), baseCTE+`
			SELECT COUNT(*)::int,
			       COUNT(*) FILTER (WHERE schedule_status IN ('today', 'overdue'))::int,
			       COUNT(*) FILTER (WHERE schedule_status <> 'unscheduled')::int,
			       COUNT(*) FILTER (WHERE schedule_status = 'unscheduled')::int
			FROM base
		`, claims.TenantID, todayStr).Scan(&counts.All, &counts.Today, &counts.Scheduled, &counts.Unscheduled); err != nil {
			return err
		}
		_ = tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM package_events
			WHERE tenant_id = $1 AND event_type = 'session_used'
		`, claims.TenantID).Scan(&counts.Completed)

		conds := []string{"1=1"}
		args := []any{claims.TenantID, todayStr}

		switch filter {
		case "today":
			conds = append(conds, "schedule_status IN ('today', 'overdue')")
		case "scheduled":
			conds = append(conds, "schedule_status <> 'unscheduled'")
		case "unscheduled":
			conds = append(conds, "schedule_status = 'unscheduled'")
		}

		if serviceFilter != nil {
			args = append(args, *serviceFilter)
			conds = append(conds, fmt.Sprintf("service_id = $%d", len(args)))
		}

		if staffFilter == "__unassigned__" {
			conds = append(conds, "effective_staff_name = ''")
		} else if staffFilter != "" {
			args = append(args, staffFilter)
			conds = append(conds, fmt.Sprintf("LOWER(effective_staff_name) = LOWER($%d)", len(args)))
		}

		if onlySpecial {
			conds = append(conds, "staff_source = 'next_session'")
		}

		if dateFrom != nil {
			args = append(args, *dateFrom)
			conds = append(conds, fmt.Sprintf("next_session_date IS NOT NULL AND next_session_date >= $%d::date", len(args)))
		}
		if dateTo != nil {
			args = append(args, *dateTo)
			conds = append(conds, fmt.Sprintf("next_session_date IS NOT NULL AND next_session_date <= $%d::date", len(args)))
		}

		if query != "" {
			args = append(args, "%"+query+"%")
			pIdx := len(args)
			if claims.Role == auth.RoleSpecialist {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR effective_staff_name ILIKE $%d OR zone_names::text ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx))
			} else {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR customer_phone ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR effective_staff_name ILIKE $%d OR next_session_note ILIKE $%d OR zone_names::text ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx, pIdx, pIdx))
			}
		}

		whereClause := strings.Join(conds, " AND ")
		if err := tx.QueryRow(r.Context(), baseCTE+`SELECT COUNT(*)::int FROM base WHERE `+whereClause, args...).Scan(&total); err != nil {
			return err
		}

		orderBy := `CASE schedule_status
			             WHEN 'today' THEN 0
			             WHEN 'overdue' THEN 1
			             WHEN 'upcoming' THEN 2
			             ELSE 3
			         END ASC,
			         next_session_date ASC NULLS LAST,
			         CASE WHEN next_session_time = '' THEN '99:99' ELSE next_session_time END ASC,
			         created_at DESC`
		switch sortParam {
		case "name_asc":
			orderBy = "LOWER(customer_name) ASC, next_session_date ASC NULLS LAST, created_at DESC"
		case "name_desc":
			orderBy = "LOWER(customer_name) DESC, next_session_date ASC NULLS LAST, created_at DESC"
		case "remaining_asc":
			orderBy = "remaining_sessions ASC, next_session_date ASC NULLS LAST, created_at DESC"
		case "remaining_desc":
			orderBy = "remaining_sessions DESC, next_session_date ASC NULLS LAST, created_at DESC"
		case "staff_asc":
			orderBy = "CASE WHEN effective_staff_name = '' THEN 1 ELSE 0 END ASC, LOWER(effective_staff_name) ASC, next_session_date ASC NULLS LAST"
		case "newest":
			orderBy = "created_at DESC"
		}

		argsWithPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsWithPage) - 1
		offIdx := len(argsWithPage)

		selectSQL := fmt.Sprintf(`%s
			SELECT package_id, customer_id, customer_name, customer_phone,
			       service_id, service_name, sub_type, bundle_id, zone_names,
			       total_sessions, remaining_sessions, next_session_no,
			       effective_staff_name, staff_source,
			       next_session_staff_name, assigned_staff_name, preferred_staff_name,
			       next_session_date_str, next_session_time, next_session_note,
			       schedule_status, medical_flags, medical_alert,
			       last_session_at, last_device_name, last_energy_joule, last_pulse_ms, last_spot_mm,
			       created_at
			FROM base
			WHERE %s
			ORDER BY %s
			LIMIT $%d OFFSET $%d
		`, baseCTE, whereClause, orderBy, limIdx, offIdx)

		rows, err := tx.Query(r.Context(), selectSQL, argsWithPage...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it upcomingSessionDTO
			var rawZones []byte
			var rawMedFlags []byte
			if err := rows.Scan(
				&it.PackageID, &it.CustomerID, &it.CustomerName, &it.CustomerPhone,
				&it.ServiceID, &it.ServiceName, &it.SubType, &it.BundleID, &rawZones,
				&it.TotalSessions, &it.RemainingSessions, &it.NextSessionNo,
				&it.EffectiveStaffName, &it.StaffSource,
				&it.NextSessionStaffName, &it.AssignedStaffName, &it.PreferredStaffName,
				&it.NextSessionDate, &it.NextSessionTime, &it.NextSessionNote,
				&it.ScheduleStatus, &rawMedFlags, &it.MedicalAlert,
				&it.LastSessionAt, &it.LastDeviceName, &it.LastEnergyJoule, &it.LastPulseMS, &it.LastSpotMM,
				&it.CreatedAt,
			); err != nil {
				return err
			}
			it.ZoneNames = unmarshalZoneNames(rawZones)
			it.MedicalFlags = unmarshalMedicalFlags(rawMedFlags)
			if claims.Role == auth.RoleSpecialist {
				it.CustomerPhone = maskPhone(it.CustomerPhone)
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list upcoming sessions failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "girilecek seanslar alınamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"counts":   counts,
		"limit":    limit,
		"offset":   offset,
		"has_more": offset+len(items) < total,
	})
}

type completedSessionListItemDTO struct {
	ID            uuid.UUID `json:"id"`
	PackageID     uuid.UUID `json:"package_id"`
	CustomerID    uuid.UUID `json:"customer_id"`
	CustomerName  string    `json:"customer_name"`
	CustomerPhone string    `json:"customer_phone"`
	ServiceID     uuid.UUID `json:"service_id"`
	ServiceName   string    `json:"service_name"`
	SubType       string    `json:"sub_type,omitempty"`
	SessionNo     int       `json:"session_no"`
	TotalSessions int       `json:"total_sessions"`
	ZoneNames     []string  `json:"zone_names"`
	StaffName     string    `json:"staff_name,omitempty"`
	DeviceName    string    `json:"device_name,omitempty"`
	EnergyJoule   string    `json:"energy_joule,omitempty"`
	PulseMS       string    `json:"pulse_ms,omitempty"`
	SpotMM        string    `json:"spot_mm,omitempty"`
	SkinReaction  string    `json:"skin_reaction,omitempty"`
	Note          string    `json:"note"`
	PerformedAt   time.Time `json:"performed_at"`
}

// ListCompletedSessions handles GET /api/v1/sessions/completed.
// Lists performed package sessions across the tenant with specialist, service,
// timezone-aware date range, search (including zones), sorting, and pagination.
func (h *Handler) ListCompletedSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	staffFilter := strings.TrimSpace(r.URL.Query().Get("staff"))
	serviceFilterRaw := strings.TrimSpace(r.URL.Query().Get("service_id"))
	var serviceFilter *uuid.UUID
	if serviceFilterRaw != "" {
		parsed, err := uuid.Parse(serviceFilterRaw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_service_id", "geçersiz service_id")
			return
		}
		serviceFilter = &parsed
	}
	dateFrom, err := parseOptionalDateParam(r.URL.Query().Get("date_from"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_date", err.Error())
		return
	}
	dateTo, err := parseOptionalDateParam(r.URL.Query().Get("date_to"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_date", err.Error())
		return
	}
	sortParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, offset := parsePagination(r, 50, 500)

	items := make([]completedSessionListItemDTO, 0)
	var total int

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tzName)
		if strings.TrimSpace(tzName) == "" {
			tzName = "Europe/Istanbul"
		}
		if _, lErr := time.LoadLocation(tzName); lErr != nil {
			tzName = "Europe/Istanbul"
		}

		baseCTE := `
			WITH base AS (
				SELECT pe.id,
				       pe.package_id,
				       p.customer_id,
				       c.full_name AS customer_name,
				       c.phone AS customer_phone,
				       p.service_id,
				       s.name AS service_name,
				       p.sub_type,
				       COALESCE((pe.metadata->>'session_no')::int, 0) AS session_no,
				       p.total_sessions,
				       COALESCE(pe.metadata->'zone_names', p.zone_names, '[]'::jsonb) AS zone_names,
				       COALESCE(BTRIM(pe.metadata->>'staff_name'), '') AS staff_name,
				       COALESCE(BTRIM(pe.metadata->>'device_name'), '') AS device_name,
				       COALESCE(BTRIM(pe.metadata->>'energy_joule'), '') AS energy_joule,
				       COALESCE(BTRIM(pe.metadata->>'pulse_ms'), '') AS pulse_ms,
				       COALESCE(BTRIM(pe.metadata->>'spot_mm'), '') AS spot_mm,
				       COALESCE(BTRIM(pe.metadata->>'skin_reaction'), '') AS skin_reaction,
				       pe.note,
				       pe.created_at AS performed_at,
				       (pe.created_at AT TIME ZONE $2)::date AS local_date
				FROM package_events pe
				JOIN packages p ON p.id = pe.package_id
				JOIN customers c ON c.id = p.customer_id
				JOIN services s ON s.id = p.service_id
				WHERE pe.tenant_id = $1
				  AND p.tenant_id = $1
				  AND c.tenant_id = $1
				  AND s.tenant_id = $1
				  AND pe.event_type = 'session_used'
			)
		`

		conds := []string{"1=1"}
		args := []any{claims.TenantID, tzName}

		if serviceFilter != nil {
			args = append(args, *serviceFilter)
			conds = append(conds, fmt.Sprintf("service_id = $%d", len(args)))
		}

		if staffFilter == "__unassigned__" {
			conds = append(conds, "staff_name = ''")
		} else if staffFilter != "" {
			args = append(args, staffFilter)
			conds = append(conds, fmt.Sprintf("LOWER(staff_name) = LOWER($%d)", len(args)))
		}

		if dateFrom != nil {
			args = append(args, *dateFrom)
			conds = append(conds, fmt.Sprintf("local_date >= $%d::date", len(args)))
		}
		if dateTo != nil {
			args = append(args, *dateTo)
			conds = append(conds, fmt.Sprintf("local_date <= $%d::date", len(args)))
		}

		if query != "" {
			args = append(args, "%"+query+"%")
			pIdx := len(args)
			if claims.Role == auth.RoleSpecialist {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR staff_name ILIKE $%d OR note ILIKE $%d OR zone_names::text ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx, pIdx))
			} else {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR customer_phone ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR staff_name ILIKE $%d OR note ILIKE $%d OR zone_names::text ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx, pIdx, pIdx))
			}
		}

		whereClause := strings.Join(conds, " AND ")
		if err := tx.QueryRow(r.Context(), baseCTE+`SELECT COUNT(*)::int FROM base WHERE `+whereClause, args...).Scan(&total); err != nil {
			return err
		}

		orderBy := "performed_at DESC"
		switch sortParam {
		case "oldest":
			orderBy = "performed_at ASC"
		case "name_asc":
			orderBy = "LOWER(customer_name) ASC, performed_at DESC"
		case "name_desc":
			orderBy = "LOWER(customer_name) DESC, performed_at DESC"
		case "staff_asc":
			orderBy = "CASE WHEN staff_name = '' THEN 1 ELSE 0 END ASC, LOWER(staff_name) ASC, performed_at DESC"
		}

		argsWithPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsWithPage) - 1
		offIdx := len(argsWithPage)

		selectSQL := fmt.Sprintf(`%s
			SELECT id, package_id, customer_id, customer_name, customer_phone,
			       service_id, service_name, sub_type, session_no, total_sessions, zone_names,
			       staff_name, device_name, energy_joule, pulse_ms, spot_mm, skin_reaction, note, performed_at
			FROM base
			WHERE %s
			ORDER BY %s
			LIMIT $%d OFFSET $%d
		`, baseCTE, whereClause, orderBy, limIdx, offIdx)

		rows, err := tx.Query(r.Context(), selectSQL, argsWithPage...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it completedSessionListItemDTO
			var rawZones []byte
			if err := rows.Scan(
				&it.ID, &it.PackageID, &it.CustomerID, &it.CustomerName, &it.CustomerPhone,
				&it.ServiceID, &it.ServiceName, &it.SubType, &it.SessionNo, &it.TotalSessions, &rawZones,
				&it.StaffName, &it.DeviceName, &it.EnergyJoule, &it.PulseMS, &it.SpotMM, &it.SkinReaction, &it.Note, &it.PerformedAt,
			); err != nil {
				return err
			}
			it.ZoneNames = unmarshalZoneNames(rawZones)
			if claims.Role == auth.RoleSpecialist {
				it.CustomerPhone = maskPhone(it.CustomerPhone)
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list completed sessions failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "girilmiş seanslar alınamadı")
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

type sessionConflictItemDTO struct {
	PackageID          uuid.UUID `json:"package_id"`
	CustomerID         uuid.UUID `json:"customer_id"`
	CustomerName       string    `json:"customer_name"`
	ServiceName        string    `json:"service_name"`
	SubType            string    `json:"sub_type,omitempty"`
	NextSessionNo      int       `json:"next_session_no"`
	TotalSessions      int       `json:"total_sessions"`
	EffectiveStaffName string    `json:"effective_staff_name,omitempty"`
	NextSessionTime    string    `json:"next_session_time,omitempty"`
	ExactTime          bool      `json:"exact_time"`
	DiffMinutes        int       `json:"diff_minutes"`
}

// parseHHMMMinutes parses "HH:MM" into minutes since midnight; returns -1 if empty or invalid.
func parseHHMMMinutes(raw string) int {
	s := strings.TrimSpace(raw)
	if len(s) != 5 || s[2] != ':' {
		return -1
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' || s[3] < '0' || s[3] > '9' || s[4] < '0' || s[4] > '9' {
		return -1
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// CheckSessionConflicts handles GET /api/v1/sessions/conflicts?date=YYYY-MM-DD&time=HH:MM&staff=...&exclude_package_id=...
// Detects exact and near-time (<=30 min) double-bookings for the same specialist on the same day.
func (h *Handler) CheckSessionConflicts(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	datePtr, err := parseOptionalDateParam(r.URL.Query().Get("date"))
	if err != nil || datePtr == nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_date", "geçerli bir tarih (YYYY-MM-DD) gereklidir")
		return
	}
	reqTime := strings.TrimSpace(r.URL.Query().Get("time"))
	reqMin := parseHHMMMinutes(reqTime)
	reqStaff := strings.TrimSpace(r.URL.Query().Get("staff"))
	reqStaffLow := strings.ToLower(reqStaff)

	var excludePkgID *uuid.UUID
	if rawEx := strings.TrimSpace(r.URL.Query().Get("exclude_package_id")); rawEx != "" {
		parsed, pErr := uuid.Parse(rawEx)
		if pErr == nil {
			excludePkgID = &parsed
		}
	}

	staffConflicts := make([]sessionConflictItemDTO, 0)
	sameTimeOthers := make([]sessionConflictItemDTO, 0)
	staffDayCount := 0

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, qErr := tx.Query(r.Context(), `
			SELECT p.id,
			       p.customer_id,
			       c.full_name,
			       s.name,
			       COALESCE(p.sub_type, ''),
			       GREATEST(p.total_sessions - p.remaining_sessions + 1, 1) AS next_session_no,
			       p.total_sessions,
			       COALESCE(
			           NULLIF(TRIM(p.next_session_staff_name), ''),
			           NULLIF(TRIM(p.assigned_staff_name), ''),
			           NULLIF(TRIM(c.preferred_staff_name), ''),
			           ''
			       ) AS effective_staff_name,
			       COALESCE(p.next_session_time, '') AS next_session_time
			FROM packages p
			JOIN customers c ON c.id = p.customer_id AND c.tenant_id = p.tenant_id
			JOIN services s ON s.id = p.service_id AND s.tenant_id = p.tenant_id
			WHERE p.tenant_id = $1
			  AND p.status = 'active'
			  AND p.remaining_sessions > 0
			  AND p.next_session_date = $2::date
			  AND ($3::uuid IS NULL OR p.id <> $3::uuid)
			ORDER BY COALESCE(NULLIF(p.next_session_time, ''), '99:99') ASC, LOWER(c.full_name) ASC
		`, claims.TenantID, *datePtr, excludePkgID)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()

		for rows.Next() {
			var it sessionConflictItemDTO
			if sErr := rows.Scan(
				&it.PackageID, &it.CustomerID, &it.CustomerName, &it.ServiceName, &it.SubType,
				&it.NextSessionNo, &it.TotalSessions, &it.EffectiveStaffName, &it.NextSessionTime,
			); sErr != nil {
				return sErr
			}

			sameStaff := reqStaffLow != "" && strings.ToLower(strings.TrimSpace(it.EffectiveStaffName)) == reqStaffLow
			if sameStaff {
				staffDayCount++
			}

			rowMin := parseHHMMMinutes(it.NextSessionTime)
			if reqMin >= 0 && rowMin >= 0 {
				diff := absInt(rowMin - reqMin)
				it.DiffMinutes = diff
				it.ExactTime = diff == 0
				if sameStaff && diff <= 30 {
					staffConflicts = append(staffConflicts, it)
				} else if !sameStaff && diff == 0 {
					sameTimeOthers = append(sameTimeOthers, it)
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("check session conflicts failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "çakışma kontrolü yapılamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"date":             *datePtr,
		"time":             reqTime,
		"staff":            reqStaff,
		"staff_day_count":  staffDayCount,
		"staff_conflicts":  staffConflicts,
		"same_time_others": sameTimeOthers,
	})
}
