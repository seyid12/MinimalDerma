package analytics

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

// Handler exposes tenant-scoped revenue, appointment, and notification analytics.
type Handler struct {
	db     *database.DB
	logger *slog.Logger
}

// NewHandler creates an analytics HTTP handler.
func NewHandler(db *database.DB, logger *slog.Logger) *Handler {
	return &Handler{
		db:     db,
		logger: logger,
	}
}

// SummaryReport is the response payload for GET /api/v1/reports/summary.
type SummaryReport struct {
	FromDate               string               `json:"from_date"`
	ToDate                 string               `json:"to_date"`
	Timezone               string               `json:"timezone"`
	CompletedRevenue       float64              `json:"completed_revenue"`
	ProjectedRevenue       float64              `json:"projected_revenue"`
	CashCollected          float64              `json:"cash_collected"`
	CashRefunded           float64              `json:"cash_refunded"`
	NetCashCollected       float64              `json:"net_cash_collected"`
	OpenReceivables        float64              `json:"open_receivables"`
	TotalCustomers         int                  `json:"total_customers"`
	NewCustomersCount      int                  `json:"new_customers_count"`
	ActivePackages         int                  `json:"active_packages"`
	PackagesSoldCount      int                  `json:"packages_sold_count"`
	PackagesSoldAmount     float64              `json:"packages_sold_amount"`
	SessionsPerformedCount int                  `json:"sessions_performed_count"`
	AppointmentsByState    map[string]int       `json:"appointments_by_status"`
	TotalAppointments      int                  `json:"total_appointments"`
	NoShowRatePct          float64              `json:"no_show_rate_pct"`
	TopServices            []ServiceMetric      `json:"top_services"`
	TopSalonServices       []SalonServiceMetric `json:"top_salon_services"`
	StaffSessions          []StaffSessionMetric `json:"staff_sessions"`
	ResourceUtilization    []ResourceMetric     `json:"resource_utilization"`
	Notifications          []NotificationMetric `json:"notifications"`
}

// SalonServiceMetric summarizes real package sales and logged sessions per service in the period.
type SalonServiceMetric struct {
	ServiceID      uuid.UUID `json:"service_id"`
	ServiceName    string    `json:"service_name"`
	SessionsDone   int       `json:"sessions_done"`
	PackagesSold   int       `json:"packages_sold"`
	PackageRevenue float64   `json:"package_revenue"`
}

// StaffSessionMetric summarizes logged sessions performed per specialist in the period.
type StaffSessionMetric struct {
	StaffName    string `json:"staff_name"`
	SessionsDone int    `json:"sessions_done"`
}

// ServiceMetric summarizes appointment volume and revenue per service.
type ServiceMetric struct {
	ServiceID        uuid.UUID `json:"service_id"`
	ServiceName      string    `json:"service_name"`
	AppointmentCount int       `json:"appointment_count"`
	CompletedCount   int       `json:"completed_count"`
	CompletedRevenue float64   `json:"completed_revenue"`
}

// ResourceMetric summarizes scheduled minutes and appointments per specialist/device/room.
type ResourceMetric struct {
	ResourceID       uuid.UUID `json:"resource_id"`
	ResourceName     string    `json:"resource_name"`
	ResourceRole     string    `json:"resource_role"`
	AppointmentCount int       `json:"appointment_count"`
	BookedMinutes    int       `json:"booked_minutes"`
}

// NotificationMetric summarizes WhatsApp vs Email delivery states.
type NotificationMetric struct {
	Channel string `json:"channel"`
	Status  string `json:"status"`
	Count   int    `json:"count"`
}

// Summary handles GET /api/v1/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD.
// Defaults to the last 30 days through today in the tenant's timezone.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	rawFrom := strings.TrimSpace(r.URL.Query().Get("from"))
	rawTo := strings.TrimSpace(r.URL.Query().Get("to"))

	report := SummaryReport{
		AppointmentsByState: map[string]int{
			"pending":     0,
			"confirmed":   0,
			"in_progress": 0,
			"completed":   0,
			"cancelled":   0,
			"no_show":     0,
		},
		TopServices:         make([]ServiceMetric, 0),
		TopSalonServices:    make([]SalonServiceMetric, 0),
		StaffSessions:       make([]StaffSessionMetric, 0),
		ResourceUtilization: make([]ResourceMetric, 0),
		Notifications:       make([]NotificationMetric, 0),
	}

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tz string
		if err := tx.QueryRow(r.Context(), `SELECT timezone FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tz); err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.FixedZone("TRT", 3*3600)
			tz = "Europe/Istanbul"
		}
		report.Timezone = tz

		nowLocal := time.Now().In(loc)
		var fromLocal, toLocal time.Time

		if rawFrom == "" {
			fromLocal = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -29)
		} else {
			fromLocal, err = time.ParseInLocation("2006-01-02", rawFrom, loc)
			if err != nil {
				return fmt.Errorf("invalid_date: from must be YYYY-MM-DD")
			}
		}

		if rawTo == "" {
			toLocal = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		} else {
			toLocal, err = time.ParseInLocation("2006-01-02", rawTo, loc)
			if err != nil {
				return fmt.Errorf("invalid_date: to must be YYYY-MM-DD")
			}
		}
		if toLocal.Before(fromLocal) {
			return fmt.Errorf("invalid_date: to date must be on or after from date")
		}

		report.FromDate = fromLocal.Format("2006-01-02")
		report.ToDate = toLocal.Format("2006-01-02")

		rangeStartUTC := fromLocal.UTC()
		rangeEndUTC := toLocal.AddDate(0, 0, 1).UTC()

		// 1. Revenue and appointment counts by status.
		statusRows, err := tx.Query(r.Context(), `
			SELECT a.status,
			       COUNT(*)::int,
			       COALESCE(SUM(s.price), 0)::float8
			FROM appointments a
			JOIN services s ON s.id = a.service_id
			WHERE a.tenant_id = $1
			  AND a.start_at >= $2
			  AND a.start_at < $3
			GROUP BY a.status
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for statusRows.Next() {
			var st string
			var cnt int
			var rev float64
			if err := statusRows.Scan(&st, &cnt, &rev); err != nil {
				statusRows.Close()
				return err
			}
			report.AppointmentsByState[st] = cnt
			report.TotalAppointments += cnt
			if st == "completed" {
				report.CompletedRevenue = round2(rev)
			}
			if st == "pending" || st == "confirmed" || st == "in_progress" {
				report.ProjectedRevenue = round2(report.ProjectedRevenue + rev)
			}
		}
		statusRows.Close()
		if err := statusRows.Err(); err != nil {
			return err
		}

		// No-show rate among finalized appointments (completed + no_show).
		finalized := report.AppointmentsByState["completed"] + report.AppointmentsByState["no_show"]
		if finalized > 0 {
			report.NoShowRatePct = round2(float64(report.AppointmentsByState["no_show"]) * 100.0 / float64(finalized))
		}

		// 2. Total customers, active packages, period operational counts, and actual cash ledger figures.
		if err := tx.QueryRow(r.Context(), `SELECT COUNT(*)::int FROM customers WHERE tenant_id = $1`, claims.TenantID).Scan(&report.TotalCustomers); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM customers
			WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3
		`, claims.TenantID, rangeStartUTC, rangeEndUTC).Scan(&report.NewCustomersCount); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `SELECT COUNT(*)::int FROM packages WHERE tenant_id = $1 AND status = 'active' AND remaining_sessions > 0`, claims.TenantID).Scan(&report.ActivePackages); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int, COALESCE(SUM(package_price), 0)::float8
			FROM packages
			WHERE tenant_id = $1
			  AND status NOT IN ('cancelled_settled', 'transferred')
			  AND created_at >= $2 AND created_at < $3
		`, claims.TenantID, rangeStartUTC, rangeEndUTC).Scan(&report.PackagesSoldCount, &report.PackagesSoldAmount); err != nil {
			return err
		}
		report.PackagesSoldAmount = round2(report.PackagesSoldAmount)
		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM package_events
			WHERE tenant_id = $1
			  AND event_type = 'session_used'
			  AND created_at >= $2 AND created_at < $3
		`, claims.TenantID, rangeStartUTC, rangeEndUTC).Scan(&report.SessionsPerformedCount); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(SUM(total_amount) FILTER (WHERE tx_type = 'collection'), 0)::float8,
			       COALESCE(SUM(total_amount) FILTER (WHERE tx_type = 'refund'), 0)::float8
			FROM payment_transactions
			WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3
		`, claims.TenantID, rangeStartUTC, rangeEndUTC).Scan(&report.CashCollected, &report.CashRefunded); err != nil {
			return err
		}
		report.CashCollected = round2(report.CashCollected)
		report.CashRefunded = round2(report.CashRefunded)
		report.NetCashCollected = round2(report.CashCollected - report.CashRefunded)
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(SUM(GREATEST(total_amount - (paid_amount - refunded_amount), 0)), 0)::float8
			FROM receivables
			WHERE tenant_id = $1 AND status IN ('open', 'partial')
		`, claims.TenantID).Scan(&report.OpenReceivables); err != nil {
			return err
		}
		report.OpenReceivables = round2(report.OpenReceivables)

		// 3. Top services by revenue and volume.
		svcRows, err := tx.Query(r.Context(), `
			SELECT s.id,
			       s.name,
			       COUNT(*)::int AS total_cnt,
			       COUNT(*) FILTER (WHERE a.status = 'completed')::int AS completed_cnt,
			       COALESCE(SUM(s.price) FILTER (WHERE a.status = 'completed'), 0)::float8 AS completed_rev
			FROM appointments a
			JOIN services s ON s.id = a.service_id
			WHERE a.tenant_id = $1
			  AND a.start_at >= $2
			  AND a.start_at < $3
			GROUP BY s.id, s.name
			ORDER BY completed_rev DESC, total_cnt DESC
			LIMIT 10
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for svcRows.Next() {
			var m ServiceMetric
			if err := svcRows.Scan(&m.ServiceID, &m.ServiceName, &m.AppointmentCount, &m.CompletedCount, &m.CompletedRevenue); err != nil {
				svcRows.Close()
				return err
			}
			m.CompletedRevenue = round2(m.CompletedRevenue)
			report.TopServices = append(report.TopServices, m)
		}
		svcRows.Close()
		if err := svcRows.Err(); err != nil {
			return err
		}

		// 3B. Top salon services by actual logged sessions & package sales in the period.
		salonSvcRows, err := tx.Query(r.Context(), `
			WITH sess AS (
				SELECT p.service_id, COUNT(*)::int AS sessions_done
				FROM package_events pe
				JOIN packages p ON p.id = pe.package_id AND p.tenant_id = pe.tenant_id
				WHERE pe.tenant_id = $1
				  AND pe.event_type = 'session_used'
				  AND pe.created_at >= $2
				  AND pe.created_at < $3
				GROUP BY p.service_id
			),
			sold AS (
				SELECT p.service_id,
				       COUNT(*)::int AS packages_sold,
				       COALESCE(SUM(p.package_price), 0)::float8 AS package_revenue
				FROM packages p
				WHERE p.tenant_id = $1
				  AND p.status NOT IN ('cancelled_settled', 'transferred')
				  AND p.created_at >= $2
				  AND p.created_at < $3
				GROUP BY p.service_id
			)
			SELECT s.id,
			       s.name,
			       COALESCE(sess.sessions_done, 0)::int AS sessions_done,
			       COALESCE(sold.packages_sold, 0)::int AS packages_sold,
			       COALESCE(sold.package_revenue, 0)::float8 AS package_revenue
			FROM services s
			LEFT JOIN sess ON sess.service_id = s.id
			LEFT JOIN sold ON sold.service_id = s.id
			WHERE s.tenant_id = $1
			  AND (COALESCE(sess.sessions_done, 0) > 0 OR COALESCE(sold.packages_sold, 0) > 0)
			ORDER BY sessions_done DESC, package_revenue DESC, packages_sold DESC, LOWER(s.name) ASC
			LIMIT 10
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for salonSvcRows.Next() {
			var m SalonServiceMetric
			if err := salonSvcRows.Scan(&m.ServiceID, &m.ServiceName, &m.SessionsDone, &m.PackagesSold, &m.PackageRevenue); err != nil {
				salonSvcRows.Close()
				return err
			}
			m.PackageRevenue = round2(m.PackageRevenue)
			report.TopSalonServices = append(report.TopSalonServices, m)
		}
		salonSvcRows.Close()
		if err := salonSvcRows.Err(); err != nil {
			return err
		}

		// 3C. Specialist session performance breakdown in the period.
		staffRows, err := tx.Query(r.Context(), `
			SELECT COALESCE(NULLIF(TRIM(pe.metadata->>'staff_name'), ''), 'Belirtilmedi') AS staff_name,
			       COUNT(*)::int AS sessions_done
			FROM package_events pe
			WHERE pe.tenant_id = $1
			  AND pe.event_type = 'session_used'
			  AND pe.created_at >= $2
			  AND pe.created_at < $3
			GROUP BY 1
			ORDER BY sessions_done DESC, LOWER(COALESCE(NULLIF(TRIM(pe.metadata->>'staff_name'), ''), 'Belirtilmedi')) ASC
			LIMIT 12
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for staffRows.Next() {
			var m StaffSessionMetric
			if err := staffRows.Scan(&m.StaffName, &m.SessionsDone); err != nil {
				staffRows.Close()
				return err
			}
			report.StaffSessions = append(report.StaffSessions, m)
		}
		staffRows.Close()
		if err := staffRows.Err(); err != nil {
			return err
		}

		// 4. Resource utilization (specialist / device / room).
		resRows, err := tx.Query(r.Context(), `
			SELECT r.id,
			       r.name,
			       r.role,
			       COUNT(*)::int AS apt_count,
			       COALESCE(SUM(EXTRACT(EPOCH FROM (a.end_at - a.start_at)) / 60.0), 0)::int AS booked_min
			FROM appointments a
			JOIN staff_or_rooms r ON r.id = a.resource_id
			WHERE a.tenant_id = $1
			  AND a.status IN ('pending', 'confirmed', 'completed')
			  AND a.start_at >= $2
			  AND a.start_at < $3
			GROUP BY r.id, r.name, r.role
			ORDER BY booked_min DESC, apt_count DESC
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for resRows.Next() {
			var m ResourceMetric
			if err := resRows.Scan(&m.ResourceID, &m.ResourceName, &m.ResourceRole, &m.AppointmentCount, &m.BookedMinutes); err != nil {
				resRows.Close()
				return err
			}
			report.ResourceUtilization = append(report.ResourceUtilization, m)
		}
		resRows.Close()
		if err := resRows.Err(); err != nil {
			return err
		}

		// 5. WhatsApp & Email notification delivery breakdown.
		notifRows, err := tx.Query(r.Context(), `
			SELECT channel, status, COUNT(*)::int
			FROM notification_logs
			WHERE tenant_id = $1
			  AND created_at >= $2
			  AND created_at < $3
			GROUP BY channel, status
			ORDER BY channel ASC, status ASC
		`, claims.TenantID, rangeStartUTC, rangeEndUTC)
		if err != nil {
			return err
		}
		for notifRows.Next() {
			var m NotificationMetric
			if err := notifRows.Scan(&m.Channel, &m.Status, &m.Count); err != nil {
				notifRows.Close()
				return err
			}
			report.Notifications = append(report.Notifications, m)
		}
		notifRows.Close()
		return notifRows.Err()
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid_date:") {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_date", strings.TrimPrefix(err.Error(), "invalid_date: "))
			return
		}
		h.logger.Error("analytics summary query failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to generate summary report")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, report)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
