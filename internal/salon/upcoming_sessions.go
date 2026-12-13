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
	CreatedAt            time.Time  `json:"created_at"`
}

type upcomingSessionCountsDTO struct {
	All         int `json:"all"`
	Today       int `json:"today"`
	Scheduled   int `json:"scheduled"`
	Unscheduled int `json:"unscheduled"`
	Completed   int `json:"completed"`
}

// ListUpcomingSessions handles GET /api/v1/sessions/upcoming.
// Lists active packages with remaining sessions so reception & specialists can see
// who is coming in, which session number is next, and which specialist is assigned.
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
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, offset := parsePagination(r, 50, 500)

	items := make([]upcomingSessionDTO, 0)
	var total int
	var counts upcomingSessionCountsDTO

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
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
				       p.created_at
				FROM packages p
				JOIN customers c ON c.id = p.customer_id
				JOIN services s ON s.id = p.service_id
				WHERE p.tenant_id = $1
				  AND c.tenant_id = $1
				  AND s.tenant_id = $1
				  AND p.status = 'active'
				  AND p.remaining_sessions > 0
			)
		`

		// Global filter counts (across all active upcoming sessions for this tenant).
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

		if staffFilter == "__unassigned__" {
			conds = append(conds, "effective_staff_name = ''")
		} else if staffFilter != "" {
			args = append(args, staffFilter)
			conds = append(conds, fmt.Sprintf("LOWER(effective_staff_name) = LOWER($%d)", len(args)))
		}

		if query != "" {
			args = append(args, "%"+query+"%")
			pIdx := len(args)
			if claims.Role == auth.RoleSpecialist {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR effective_staff_name ILIKE $%d)", pIdx, pIdx, pIdx, pIdx))
			} else {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR customer_phone ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR effective_staff_name ILIKE $%d OR next_session_note ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx, pIdx))
			}
		}

		whereClause := strings.Join(conds, " AND ")
		if err := tx.QueryRow(r.Context(), baseCTE+`SELECT COUNT(*)::int FROM base WHERE `+whereClause, args...).Scan(&total); err != nil {
			return err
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
			       schedule_status, created_at
			FROM base
			WHERE %s
			ORDER BY CASE schedule_status
			             WHEN 'today' THEN 0
			             WHEN 'overdue' THEN 1
			             WHEN 'upcoming' THEN 2
			             ELSE 3
			         END ASC,
			         next_session_date ASC NULLS LAST,
			         CASE WHEN next_session_time = '' THEN '99:99' ELSE next_session_time END ASC,
			         created_at DESC
			LIMIT $%d OFFSET $%d
		`, baseCTE, whereClause, limIdx, offIdx)

		rows, err := tx.Query(r.Context(), selectSQL, argsWithPage...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it upcomingSessionDTO
			var rawZones []byte
			if err := rows.Scan(
				&it.PackageID, &it.CustomerID, &it.CustomerName, &it.CustomerPhone,
				&it.ServiceID, &it.ServiceName, &it.SubType, &it.BundleID, &rawZones,
				&it.TotalSessions, &it.RemainingSessions, &it.NextSessionNo,
				&it.EffectiveStaffName, &it.StaffSource,
				&it.NextSessionStaffName, &it.AssignedStaffName, &it.PreferredStaffName,
				&it.NextSessionDate, &it.NextSessionTime, &it.NextSessionNote,
				&it.ScheduleStatus, &it.CreatedAt,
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
	ServiceName   string    `json:"service_name"`
	SubType       string    `json:"sub_type,omitempty"`
	SessionNo     int       `json:"session_no"`
	TotalSessions int       `json:"total_sessions"`
	ZoneNames     []string  `json:"zone_names"`
	StaffName     string    `json:"staff_name,omitempty"`
	Note          string    `json:"note"`
	PerformedAt   time.Time `json:"performed_at"`
}

// ListCompletedSessions handles GET /api/v1/sessions/completed.
// Lists performed package sessions across the tenant with optional specialist filter, search, and pagination.
func (h *Handler) ListCompletedSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	staffFilter := strings.TrimSpace(r.URL.Query().Get("staff"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, offset := parsePagination(r, 50, 500)

	items := make([]completedSessionListItemDTO, 0)
	var total int

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		baseCTE := `
			WITH base AS (
				SELECT pe.id,
				       pe.package_id,
				       p.customer_id,
				       c.full_name AS customer_name,
				       c.phone AS customer_phone,
				       s.name AS service_name,
				       p.sub_type,
				       COALESCE((pe.metadata->>'session_no')::int, 0) AS session_no,
				       p.total_sessions,
				       COALESCE(pe.metadata->'zone_names', p.zone_names, '[]'::jsonb) AS zone_names,
				       COALESCE(BTRIM(pe.metadata->>'staff_name'), '') AS staff_name,
				       pe.note,
				       pe.created_at AS performed_at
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
		args := []any{claims.TenantID}

		if staffFilter == "__unassigned__" {
			conds = append(conds, "staff_name = ''")
		} else if staffFilter != "" {
			args = append(args, staffFilter)
			conds = append(conds, fmt.Sprintf("LOWER(staff_name) = LOWER($%d)", len(args)))
		}

		if query != "" {
			args = append(args, "%"+query+"%")
			pIdx := len(args)
			if claims.Role == auth.RoleSpecialist {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR staff_name ILIKE $%d OR note ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx))
			} else {
				conds = append(conds, fmt.Sprintf("(customer_name ILIKE $%d OR customer_phone ILIKE $%d OR service_name ILIKE $%d OR sub_type ILIKE $%d OR staff_name ILIKE $%d OR note ILIKE $%d)", pIdx, pIdx, pIdx, pIdx, pIdx, pIdx))
			}
		}

		whereClause := strings.Join(conds, " AND ")
		if err := tx.QueryRow(r.Context(), baseCTE+`SELECT COUNT(*)::int FROM base WHERE `+whereClause, args...).Scan(&total); err != nil {
			return err
		}

		argsWithPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsWithPage) - 1
		offIdx := len(argsWithPage)

		selectSQL := fmt.Sprintf(`%s
			SELECT id, package_id, customer_id, customer_name, customer_phone,
			       service_name, sub_type, session_no, total_sessions, zone_names,
			       staff_name, note, performed_at
			FROM base
			WHERE %s
			ORDER BY performed_at DESC
			LIMIT $%d OFFSET $%d
		`, baseCTE, whereClause, limIdx, offIdx)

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
				&it.ServiceName, &it.SubType, &it.SessionNo, &it.TotalSessions, &rawZones,
				&it.StaffName, &it.Note, &it.PerformedAt,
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
