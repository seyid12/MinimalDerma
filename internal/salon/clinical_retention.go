package salon

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

// normalizeMedicalFlags trims, deduplicates (case-insensitively), and caps medical warning flags.
func normalizeMedicalFlags(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		clean := strings.TrimSpace(raw)
		if clean == "" || len(clean) > 80 {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
		if len(out) >= 16 {
			break
		}
	}
	return out
}

func marshalMedicalFlags(in []string) []byte {
	b, _ := json.Marshal(normalizeMedicalFlags(in))
	return b
}

func unmarshalMedicalFlags(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

// computeDaysUntilBirthday returns the number of calendar days from today until the next
// occurrence of (birthMonth, birthDay). Returns 0 if today is the customer's birthday.
// Handles Feb 29 on non-leap years by mapping it to Feb 28.
func computeDaysUntilBirthday(birthMonth, birthDay int, today time.Time) int {
	if birthMonth < 1 || birthMonth > 12 || birthDay < 1 || birthDay > 31 {
		return -1
	}
	base := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	makeTarget := func(year int) time.Time {
		d := birthDay
		if birthMonth == 2 && d == 29 {
			isLeap := (year%4 == 0 && year%100 != 0) || (year%400 == 0)
			if !isLeap {
				d = 28
			}
		}
		return time.Date(year, time.Month(birthMonth), d, 0, 0, 0, 0, time.UTC)
	}
	target := makeTarget(base.Year())
	if target.Before(base) {
		target = makeTarget(base.Year() + 1)
	}
	return int(target.Sub(base).Hours() / 24)
}

type dormantCustomerDTO struct {
	CustomerID          uuid.UUID  `json:"customer_id"`
	FullName            string     `json:"full_name"`
	Phone               string     `json:"phone"`
	PreferredStaffName  string     `json:"preferred_staff_name,omitempty"`
	RemainingSessions   int        `json:"remaining_sessions"`
	ActivePackagesCount int        `json:"active_packages_count"`
	ServicesSummary     string     `json:"services_summary"`
	LastActivityAt      time.Time  `json:"last_activity_at"`
	LastSessionAt       *time.Time `json:"last_session_at,omitempty"`
	DaysSinceLast       int        `json:"days_since_last"`
	IsBlacklisted       bool       `json:"is_blacklisted"`
}

type upcomingBirthdayDTO struct {
	CustomerID        uuid.UUID `json:"customer_id"`
	FullName          string    `json:"full_name"`
	Phone             string    `json:"phone"`
	BirthDate         string    `json:"birth_date"`
	DaysUntil         int       `json:"days_until"`
	TurningAge        int       `json:"turning_age,omitempty"`
	RemainingSessions int       `json:"remaining_sessions"`
}

// GetRetentionOverview handles GET /api/v1/customers/retention?days=45&birthday_days=14.
// Surfaces dormant customers with unused sessions (45+ days without a visit),
// upcoming customer birthdays, and low-stock retail products for proactive salon follow-up.
func (h *Handler) GetRetentionOverview(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	dormantDays := 45
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 7 && parsed <= 365 {
			dormantDays = parsed
		}
	}
	birthdayDays := 14
	if raw := strings.TrimSpace(r.URL.Query().Get("birthday_days")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 && parsed <= 60 {
			birthdayDays = parsed
		}
	}

	dormant := make([]dormantCustomerDTO, 0)
	birthdays := make([]upcomingBirthdayDTO, 0)
	lowStock := make([]productDTO, 0)

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, claims.TenantID).Scan(&tzName)
		loc, lErr := time.LoadLocation(tzName)
		if lErr != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		nowLocal := time.Now().In(loc)

		// 1. Dormant customers: active packages with remaining_sessions > 0 and no session/purchase in >= dormantDays.
		rows, err := tx.Query(r.Context(), `
			WITH active_pkgs AS (
				SELECT p.customer_id,
				       COUNT(*)::int AS active_packages_count,
				       SUM(p.remaining_sessions)::int AS remaining_sessions,
				       MAX(p.created_at) AS latest_pkg_created_at,
				       STRING_AGG(DISTINCT CASE WHEN p.sub_type <> '' THEN s.name || ' — ' || p.sub_type ELSE s.name END, ', ' ORDER BY CASE WHEN p.sub_type <> '' THEN s.name || ' — ' || p.sub_type ELSE s.name END) AS services_summary
				FROM packages p
				JOIN services s ON s.id = p.service_id
				WHERE p.tenant_id = $1
				  AND p.status = 'active'
				  AND p.remaining_sessions > 0
				GROUP BY p.customer_id
			),
			last_sess AS (
				SELECT p.customer_id,
				       MAX(pe.created_at) AS last_session_at
				FROM package_events pe
				JOIN packages p ON p.id = pe.package_id
				WHERE pe.tenant_id = $1
				  AND p.tenant_id = $1
				  AND pe.event_type = 'session_used'
				GROUP BY p.customer_id
			)
			SELECT c.id, c.full_name, c.phone, c.preferred_staff_name,
			       ap.remaining_sessions, ap.active_packages_count, ap.services_summary,
			       COALESCE(ls.last_session_at, ap.latest_pkg_created_at) AS last_activity_at,
			       ls.last_session_at,
			       FLOOR(EXTRACT(EPOCH FROM (NOW() - COALESCE(ls.last_session_at, ap.latest_pkg_created_at))) / 86400)::int AS days_since_last,
			       c.is_blacklisted
			FROM active_pkgs ap
			JOIN customers c ON c.id = ap.customer_id AND c.tenant_id = $1
			LEFT JOIN last_sess ls ON ls.customer_id = c.id
			WHERE c.phone NOT LIKE '+999%'
			  AND COALESCE(ls.last_session_at, ap.latest_pkg_created_at) <= NOW() - ($2 * INTERVAL '1 day')
			ORDER BY days_since_last DESC, ap.remaining_sessions DESC
			LIMIT 200
		`, claims.TenantID, dormantDays)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d dormantCustomerDTO
			if err := rows.Scan(
				&d.CustomerID, &d.FullName, &d.Phone, &d.PreferredStaffName,
				&d.RemainingSessions, &d.ActivePackagesCount, &d.ServicesSummary,
				&d.LastActivityAt, &d.LastSessionAt, &d.DaysSinceLast, &d.IsBlacklisted,
			); err != nil {
				rows.Close()
				return err
			}
			dormant = append(dormant, d)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		// 2. Upcoming birthdays within birthdayDays.
		bRows, err := tx.Query(r.Context(), `
			SELECT c.id, c.full_name, c.phone, to_char(c.birth_date, 'YYYY-MM-DD'),
			       EXTRACT(YEAR FROM c.birth_date)::int,
			       EXTRACT(MONTH FROM c.birth_date)::int,
			       EXTRACT(DAY FROM c.birth_date)::int,
			       COALESCE(p.rem, 0)::int
			FROM customers c
			LEFT JOIN (
				SELECT customer_id, SUM(remaining_sessions)::int AS rem
				FROM packages
				WHERE tenant_id = $1 AND status = 'active' AND remaining_sessions > 0
				GROUP BY customer_id
			) p ON p.customer_id = c.id
			WHERE c.tenant_id = $1
			  AND c.birth_date IS NOT NULL
			  AND c.phone NOT LIKE '+999%'
		`, claims.TenantID)
		if err != nil {
			return err
		}
		for bRows.Next() {
			var (
				b                           upcomingBirthdayDTO
				bYear, bMonth, bDay         int
			)
			if err := bRows.Scan(&b.CustomerID, &b.FullName, &b.Phone, &b.BirthDate, &bYear, &bMonth, &bDay, &b.RemainingSessions); err != nil {
				bRows.Close()
				return err
			}
			daysUntil := computeDaysUntilBirthday(bMonth, bDay, nowLocal)
			if daysUntil >= 0 && daysUntil <= birthdayDays {
				b.DaysUntil = daysUntil
				targetYear := nowLocal.AddDate(0, 0, daysUntil).Year()
				if bYear > 1900 && targetYear > bYear {
					b.TurningAge = targetYear - bYear
				}
				birthdays = append(birthdays, b)
			}
		}
		if err := bRows.Err(); err != nil {
			bRows.Close()
			return err
		}
		bRows.Close()

		// Sort birthdays by soonest first.
		for i := 0; i < len(birthdays); i++ {
			for j := i + 1; j < len(birthdays); j++ {
				if birthdays[j].DaysUntil < birthdays[i].DaysUntil ||
					(birthdays[j].DaysUntil == birthdays[i].DaysUntil && strings.ToLower(birthdays[j].FullName) < strings.ToLower(birthdays[i].FullName)) {
					birthdays[i], birthdays[j] = birthdays[j], birthdays[i]
				}
			}
		}

		// 3. Low-stock products where stock tracking is enabled.
		pRows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, name, default_price::float8, stock_qty, low_stock_threshold, track_stock, created_at
			FROM products
			WHERE tenant_id = $1
			  AND track_stock = TRUE
			  AND stock_qty <= low_stock_threshold
			ORDER BY stock_qty ASC, LOWER(name) ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		for pRows.Next() {
			var p productDTO
			if err := pRows.Scan(&p.ID, &p.TenantID, &p.Name, &p.DefaultPrice, &p.StockQty, &p.LowStockThreshold, &p.TrackStock, &p.CreatedAt); err != nil {
				pRows.Close()
				return err
			}
			p.IsLowStock = p.TrackStock && p.StockQty <= p.LowStockThreshold
			lowStock = append(lowStock, p)
		}
		if err := pRows.Err(); err != nil {
			pRows.Close()
			return err
		}
		pRows.Close()
		return nil
	})
	if err != nil {
		h.logger.Error("retention overview failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "geri kazanım verileri yüklenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"dormant_days":       dormantDays,
		"birthday_days":      birthdayDays,
		"dormant":            dormant,
		"birthdays":          birthdays,
		"low_stock_products": lowStock,
	})
}
