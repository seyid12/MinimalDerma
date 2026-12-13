package salon

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/finance"
	"salon-saas/internal/httpx"
)

func parsePagination(r *http.Request, defaultLimit, maxLimit int) (int, int) {
	limit := defaultLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}
	return limit, offset
}

type dashboardSummaryDTO struct {
	ActiveCustomers         int     `json:"active_customers"`
	ArchivedCustomers       int     `json:"archived_customers"`
	TotalCustomers          int     `json:"total_customers"`
	TotalRemainingSessions  int     `json:"total_remaining_sessions"`
	OverdueInstallmentCount int     `json:"overdue_installment_count"`
	DueTodayCount           int     `json:"due_today_installment_count"`
	UrgentInstallmentCount  int     `json:"urgent_installment_count"`
	UrgentAmount            float64 `json:"urgent_amount"`
	OpenInstallmentCount       int     `json:"open_installment_count"`
	PaidInstallmentCount       int     `json:"paid_installment_count"`
	ArchivedPackagesCount      int     `json:"archived_packages_count"`
	UpcomingTodaySessionsCount int     `json:"upcoming_today_sessions_count"`
}

// DashboardSummary handles GET /api/v1/dashboard/summary.
// Computes exact tenant-wide KPIs directly in PostgreSQL without any 100-row client truncation.
func (h *Handler) DashboardSummary(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var out dashboardSummaryDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tzName)
		loc, lErr := time.LoadLocation(tzName)
		if lErr != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		todayStr := time.Now().In(loc).Format("2006-01-02")

		// 1. Customer & session aggregates
		if err := tx.QueryRow(r.Context(), `
			WITH pkg_stats AS (
				SELECT customer_id,
				       COUNT(*)::int AS pkg_count,
				       SUM(remaining_sessions)::int AS remaining_sessions
				FROM packages
				WHERE tenant_id = $1 AND status NOT IN ('cancelled_settled', 'transferred')
				GROUP BY customer_id
			),
			rec_stats AS (
				SELECT customer_id,
				       SUM(GREATEST(total_amount - (paid_amount - refunded_amount), 0))::float8 AS remaining_balance
				FROM receivables
				WHERE tenant_id = $1 AND status IN ('open', 'partial')
				GROUP BY customer_id
			),
			open_insts AS (
				SELECT r.customer_id, COUNT(*)::int AS cnt
				FROM installments i
				JOIN receivables r ON r.id = i.receivable_id
				WHERE i.tenant_id = $1 AND r.tenant_id = $1
				  AND r.status <> 'cancelled'
				  AND i.status NOT IN ('paid', 'cancelled')
				  AND GREATEST(i.amount - i.paid_amount, 0) > 0.001
				GROUP BY r.customer_id
			),
			cust_flags AS (
				SELECT c.id,
				       COALESCE(p.remaining_sessions, 0)::int AS rem_sessions,
				       (COALESCE(p.pkg_count, 0) > 0
				        AND COALESCE(p.remaining_sessions, 0) = 0
				        AND COALESCE(r.remaining_balance, 0) <= 0.001
				        AND COALESCE(oi.cnt, 0) = 0) AS is_archived
				FROM customers c
				LEFT JOIN pkg_stats p ON p.customer_id = c.id
				LEFT JOIN rec_stats r ON r.customer_id = c.id
				LEFT JOIN open_insts oi ON oi.customer_id = c.id
				WHERE c.tenant_id = $1
			)
			SELECT COUNT(*)::int AS total_customers,
			       COUNT(*) FILTER (WHERE NOT is_archived)::int AS active_customers,
			       COUNT(*) FILTER (WHERE is_archived)::int AS archived_customers,
			       COALESCE(SUM(rem_sessions), 0)::int AS total_remaining_sessions
			FROM cust_flags
		`, claims.TenantID).Scan(
			&out.TotalCustomers, &out.ActiveCustomers, &out.ArchivedCustomers, &out.TotalRemainingSessions,
		); err != nil {
			return err
		}

		// 2. Archived packages count (completed sessions + all linked receivables paid)
		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM packages p
			WHERE p.tenant_id = $1
			  AND p.status NOT IN ('cancelled_settled', 'transferred')
			  AND p.remaining_sessions = 0
			  AND NOT EXISTS (
				SELECT 1 FROM receivables r
				WHERE r.tenant_id = $1 AND r.status <> 'cancelled'
				  AND (r.package_id = p.id OR (p.bundle_id IS NOT NULL AND r.bundle_id = p.bundle_id))
				  AND (
					GREATEST(r.total_amount - (r.paid_amount - r.refunded_amount), 0) > 0.001
					OR EXISTS (
						SELECT 1 FROM installments i
						WHERE i.receivable_id = r.id AND i.tenant_id = $1
						  AND i.status NOT IN ('paid', 'cancelled')
						  AND GREATEST(i.amount - i.paid_amount, 0) > 0.001
					)
				  )
			  )
		`, claims.TenantID).Scan(&out.ArchivedPackagesCount); err != nil {
			return err
		}

		// 3. Installment KPI aggregates (non-archived receivables)
		if err := tx.QueryRow(r.Context(), `
			WITH archived_pkgs AS (
				SELECT p.id, p.bundle_id
				FROM packages p
				WHERE p.tenant_id = $1
				  AND p.status NOT IN ('cancelled_settled', 'transferred')
				  AND p.remaining_sessions = 0
			),
			rec_arch AS (
				SELECT r.id,
				       (GREATEST(r.total_amount - (r.paid_amount - r.refunded_amount), 0) <= 0.001
				        AND (
				          (r.bundle_id IS NOT NULL AND EXISTS (SELECT 1 FROM packages p WHERE p.tenant_id = $1 AND p.bundle_id = r.bundle_id AND p.status NOT IN ('cancelled_settled', 'transferred'))
				           AND NOT EXISTS (SELECT 1 FROM packages p WHERE p.tenant_id = $1 AND p.bundle_id = r.bundle_id AND p.status NOT IN ('cancelled_settled', 'transferred') AND p.remaining_sessions > 0))
				          OR
				          (r.bundle_id IS NULL AND r.package_id IS NOT NULL AND EXISTS (SELECT 1 FROM archived_pkgs ap WHERE ap.id = r.package_id))
				        )) AS is_archived
				FROM receivables r
				WHERE r.tenant_id = $1 AND r.status <> 'cancelled'
			)
			SELECT COUNT(*) FILTER (WHERE i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001 AND i.due_date < $2::date)::int,
			       COUNT(*) FILTER (WHERE i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001 AND i.due_date = $2::date)::int,
			       COALESCE(SUM(GREATEST(i.amount - i.paid_amount, 0)) FILTER (WHERE i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001 AND i.due_date <= $2::date), 0)::float8,
			       COUNT(*) FILTER (WHERE i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001)::int,
			       COUNT(*) FILTER (WHERE (i.status = 'paid' OR GREATEST(i.amount - i.paid_amount, 0) <= 0.001) AND NOT ra.is_archived)::int
			FROM installments i
			JOIN rec_arch ra ON ra.id = i.receivable_id
			WHERE i.tenant_id = $1 AND i.status <> 'cancelled'
		`, claims.TenantID, todayStr).Scan(
			&out.OverdueInstallmentCount,
			&out.DueTodayCount,
			&out.UrgentAmount,
			&out.OpenInstallmentCount,
			&out.PaidInstallmentCount,
		); err != nil {
			return err
		}

		out.UrgentInstallmentCount = out.OverdueInstallmentCount + out.DueTodayCount
		out.UrgentAmount = finance.Round2(out.UrgentAmount)

		_ = tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM packages
			WHERE tenant_id = $1 AND status = 'active' AND remaining_sessions > 0
			  AND next_session_date IS NOT NULL AND next_session_date <= $2::date
		`, claims.TenantID, todayStr).Scan(&out.UpcomingTodaySessionsCount)
		return nil
	})
	if err != nil {
		h.logger.Error("dashboard summary failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "özet bilgisi alınamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out)
}

type archivedPackageDTO struct {
	ID            uuid.UUID  `json:"id"`
	CustomerID    uuid.UUID  `json:"customer_id"`
	CustomerName  string     `json:"customer_name"`
	CustomerPhone string     `json:"customer_phone"`
	ServiceID     uuid.UUID  `json:"service_id"`
	ServiceName   string     `json:"service_name"`
	SubType       string     `json:"sub_type,omitempty"`
	BundleID      *uuid.UUID `json:"bundle_id,omitempty"`
	ZoneNames     []string   `json:"zone_names"`
	TotalSessions int        `json:"total_sessions"`
	PackagePrice  float64    `json:"package_price"`
	CreatedAt     time.Time  `json:"created_at"`
}

// ListArchivedPackages handles GET /api/v1/packages/archived?q=...&limit=...&offset=...
// Returns completed & fully paid packages with server-side search and pagination.
func (h *Handler) ListArchivedPackages(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit, offset := parsePagination(r, 50, 500)

	items := make([]archivedPackageDTO, 0)
	var total int

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		baseWhere := `
			p.tenant_id = $1
			AND p.status NOT IN ('cancelled_settled', 'transferred')
			AND p.remaining_sessions = 0
			AND NOT EXISTS (
				SELECT 1 FROM receivables r
				WHERE r.tenant_id = $1 AND r.status <> 'cancelled'
				  AND (r.package_id = p.id OR (p.bundle_id IS NOT NULL AND r.bundle_id = p.bundle_id))
				  AND (
					GREATEST(r.total_amount - (r.paid_amount - r.refunded_amount), 0) > 0.001
					OR EXISTS (
						SELECT 1 FROM installments i
						WHERE i.receivable_id = r.id AND i.tenant_id = $1
						  AND i.status NOT IN ('paid', 'cancelled')
						  AND GREATEST(i.amount - i.paid_amount, 0) > 0.001
					)
				  )
			)
		`
		args := []any{claims.TenantID}
		if q != "" {
			args = append(args, "%"+q+"%")
			idx := len(args)
			baseWhere += fmt.Sprintf(" AND (c.full_name ILIKE $%d OR c.phone ILIKE $%d OR s.name ILIKE $%d OR p.sub_type ILIKE $%d OR p.zone_names::text ILIKE $%d)", idx, idx, idx, idx, idx)
		}

		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*)::int
			FROM packages p
			JOIN customers c ON c.id = p.customer_id
			JOIN services s ON s.id = p.service_id
			WHERE `+baseWhere, args...).Scan(&total); err != nil {
			return err
		}

		argsPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsPage) - 1
		offIdx := len(argsPage)

		rows, err := tx.Query(r.Context(), fmt.Sprintf(`
			SELECT p.id, p.customer_id, c.full_name, c.phone, p.service_id, s.name, p.sub_type, p.bundle_id,
			       p.zone_names, p.total_sessions, p.package_price::float8, p.created_at
			FROM packages p
			JOIN customers c ON c.id = p.customer_id
			JOIN services s ON s.id = p.service_id
			WHERE %s
			ORDER BY p.created_at DESC
			LIMIT $%d OFFSET $%d
		`, baseWhere, limIdx, offIdx), argsPage...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it archivedPackageDTO
			var rawZones []byte
			if err := rows.Scan(
				&it.ID, &it.CustomerID, &it.CustomerName, &it.CustomerPhone,
				&it.ServiceID, &it.ServiceName, &it.SubType, &it.BundleID,
				&rawZones, &it.TotalSessions, &it.PackagePrice, &it.CreatedAt,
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
		h.logger.Error("list archived packages failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "arşivlenen paketler alınamadı")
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
