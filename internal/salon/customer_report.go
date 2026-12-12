package salon

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/httpx"
)

type customerReportDTO struct {
	SalonName    string                     `json:"salon_name"`
	Timezone     string                     `json:"timezone"`
	GeneratedAt  string                     `json:"generated_at"`
	Customer     customerReportProfile      `json:"customer"`
	Summary      customerReportSummary      `json:"summary"`
	Packages     []customerReportPackage    `json:"packages"`
	Appointments []customerReportAppt       `json:"appointments"`
	Receivables  []customerReportReceivable `json:"receivables"`
	Transactions []customerReportTx         `json:"transactions"`
	Consents     []customerReportConsent    `json:"consents"`
}

type customerReportConsent struct {
	ConsentType string `json:"consent_type"`
	Granted     bool   `json:"granted"`
	Note        string `json:"note"`
	SignedAt    string `json:"signed_at"`
}

type customerReportProfile struct {
	ID              uuid.UUID `json:"id"`
	FullName        string    `json:"full_name"`
	Phone           string    `json:"phone"`
	Email           *string   `json:"email,omitempty"`
	SkinTypeNotes   string    `json:"skin_type_notes"`
	WhatsAppOptIn   bool      `json:"whatsapp_opt_in"`
	EmailOptIn      bool      `json:"email_opt_in"`
	NoShowCount     int       `json:"no_show_count"`
	IsBlacklisted   bool      `json:"is_blacklisted"`
	BlacklistReason string    `json:"blacklist_reason,omitempty"`
	RegisteredAt    string    `json:"registered_at"`
}

type customerReportSummary struct {
	TotalAppointments   int     `json:"total_appointments"`
	CompletedSessions   int     `json:"completed_sessions"`
	ControlSessions     int     `json:"control_sessions"`
	UpcomingCount       int     `json:"upcoming_count"`
	CancelledCount      int     `json:"cancelled_count"`
	NoShowCount         int     `json:"no_show_count"`
	PackageTotalSess    int     `json:"package_total_sessions"`
	PackageRemSess      int     `json:"package_remaining_sessions"`
	TotalDebt           float64 `json:"total_debt"`
	TotalPaid           float64 `json:"total_paid"`
	TotalRefunded       float64 `json:"total_refunded"`
	RemainingBalance    float64 `json:"remaining_balance"`
}

type customerReportPackage struct {
	ID                uuid.UUID `json:"id"`
	ServiceName       string    `json:"service_name"`
	ZoneNames         []string  `json:"zone_names"`
	TotalSessions     int       `json:"total_sessions"`
	UsedSessions      int       `json:"used_sessions"`
	RemainingSessions int       `json:"remaining_sessions"`
	PackagePrice      float64   `json:"package_price"`
	Status            string    `json:"status"`
	FreezeReason      string    `json:"freeze_reason,omitempty"`
	FrozenUntil       *string   `json:"frozen_until,omitempty"`
	CreatedAt         string    `json:"created_at"`
}

type customerReportAppt struct {
	ID                   uuid.UUID `json:"id"`
	LocalDate            string    `json:"local_date"`
	LocalTimeRange       string    `json:"local_time_range"`
	ServiceName          string    `json:"service_name"`
	ExtraServiceNames    []string  `json:"extra_service_names"`
	ZoneNames            []string  `json:"zone_names"`
	DurationMin          int       `json:"duration_min"`
	ActualMinutes        *int      `json:"actual_minutes,omitempty"`
	SessionNotes         string    `json:"session_notes,omitempty"`
	Resources            []string  `json:"resources"`
	SessionType          string    `json:"session_type"` // package | single | free_control
	Status               string    `json:"status"`
	ControlEligibleFrom  *string   `json:"control_eligible_from,omitempty"`
	ControlEligibleUntil *string   `json:"control_eligible_until,omitempty"`
	NextRecommendedDate  *string   `json:"next_recommended_date,omitempty"`
}

type customerReportReceivable struct {
	ID               uuid.UUID `json:"id"`
	Description      string    `json:"description"`
	TotalAmount      float64   `json:"total_amount"`
	PaidAmount       float64   `json:"paid_amount"`
	RefundedAmount   float64   `json:"refunded_amount"`
	RemainingBalance float64   `json:"remaining_balance"`
	Status           string    `json:"status"`
	CreatedAt        string    `json:"created_at"`
}

type customerReportTx struct {
	ID          uuid.UUID `json:"id"`
	LocalTime   string    `json:"local_time"`
	TxType      string    `json:"tx_type"`
	TotalAmount float64   `json:"total_amount"`
	Methods     []string  `json:"methods"`
	Note        string    `json:"note"`
}

// GetCustomerReport handles GET /api/v1/customers/{id}/report.
// Returns a complete, print-ready dossier of the customer's profile, packages,
// all appointments/sessions (including control sessions), receivables, and payment history.
func (h *Handler) GetCustomerReport(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "invalid customer id")
		return
	}

	report := customerReportDTO{
		Packages:     make([]customerReportPackage, 0),
		Appointments: make([]customerReportAppt, 0),
		Receivables:  make([]customerReportReceivable, 0),
		Transactions: make([]customerReportTx, 0),
		Consents:     make([]customerReportConsent, 0),
	}

	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		// 1. Salon & customer profile
		var createdAt time.Time
		err := tx.QueryRow(r.Context(), `
			SELECT t.name, t.timezone,
			       c.id, c.full_name, c.phone, c.email, c.skin_type_notes,
			       c.whatsapp_opt_in, c.email_opt_in,
			       c.no_show_count, c.is_blacklisted, c.blacklist_reason, c.created_at
			FROM customers c
			JOIN tenants t ON t.id = c.tenant_id
			WHERE c.id = $1 AND c.tenant_id = $2
		`, custID, claims.TenantID).Scan(
			&report.SalonName, &report.Timezone,
			&report.Customer.ID, &report.Customer.FullName, &report.Customer.Phone, &report.Customer.Email,
			&report.Customer.SkinTypeNotes, &report.Customer.WhatsAppOptIn, &report.Customer.EmailOptIn,
			&report.Customer.NoShowCount, &report.Customer.IsBlacklisted, &report.Customer.BlacklistReason,
			&createdAt,
		)
		if err != nil {
			return err
		}

		loc, lerr := time.LoadLocation(report.Timezone)
		if lerr != nil {
			loc = time.FixedZone("TRT", 3*3600)
			report.Timezone = "Europe/Istanbul"
		}
		report.GeneratedAt = time.Now().In(loc).Format("02.01.2006 15:04")
		report.Customer.RegisteredAt = createdAt.In(loc).Format("02.01.2006")

		// 2. Packages
		pkgRows, err := tx.Query(r.Context(), `
			SELECT p.id,
			       CASE WHEN p.sub_type <> '' THEN s.name || ' — ' || p.sub_type ELSE s.name END,
			       p.zone_names, p.total_sessions, p.remaining_sessions,
			       p.package_price::float8, p.status, p.freeze_reason,
			       to_char(p.frozen_until, 'DD.MM.YYYY'), p.created_at
			FROM packages p
			JOIN services s ON s.id = p.service_id
			WHERE p.tenant_id = $1 AND p.customer_id = $2
			ORDER BY p.created_at DESC
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		for pkgRows.Next() {
			var p customerReportPackage
			var rawZones []byte
			var pkgCreated time.Time
			if err := pkgRows.Scan(
				&p.ID, &p.ServiceName, &rawZones, &p.TotalSessions, &p.RemainingSessions,
				&p.PackagePrice, &p.Status, &p.FreezeReason, &p.FrozenUntil, &pkgCreated,
			); err != nil {
				pkgRows.Close()
				return err
			}
			p.ZoneNames = unmarshalZoneNames(rawZones)
			p.UsedSessions = p.TotalSessions - p.RemainingSessions
			if p.UsedSessions < 0 {
				p.UsedSessions = 0
			}
			p.CreatedAt = pkgCreated.In(loc).Format("02.01.2006")
			if p.Status != "cancelled_settled" && p.Status != "transferred" {
				report.Summary.PackageTotalSess += p.TotalSessions
				report.Summary.PackageRemSess += p.RemainingSessions
			}
			report.Packages = append(report.Packages, p)
		}
		pkgRows.Close()
		if err := pkgRows.Err(); err != nil {
			return err
		}

		// 3. All appointments + batch-loaded resources (O(1) queries, no N+1)
		aptRows, err := tx.Query(r.Context(), `
			SELECT a.id, a.start_at, a.end_at, s.name, a.extra_service_names, a.zone_names,
			       COALESCE(a.duration_override_min, s.duration_min),
			       a.actual_minutes, COALESCE(a.session_notes, ''),
			       r.name, a.package_id, a.is_control_session, a.status,
			       to_char(a.control_eligible_from, 'DD.MM.YYYY'),
			       to_char(a.control_eligible_until, 'DD.MM.YYYY'),
			       to_char(a.next_recommended_date, 'DD.MM.YYYY')
			FROM appointments a
			JOIN services s ON s.id = a.service_id
			JOIN staff_or_rooms r ON r.id = a.resource_id
			WHERE a.tenant_id = $1 AND a.customer_id = $2
			ORDER BY a.start_at DESC
			LIMIT 500
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		var aptIDs []uuid.UUID
		fallbackRes := make(map[uuid.UUID]string)
		for aptRows.Next() {
			var (
				a              customerReportAppt
				rawExtraSvcs   []byte
				rawZones       []byte
				startAt        time.Time
				endAt          time.Time
				primaryRes     string
				pkgID          *uuid.UUID
				isControl      bool
			)
			if err := aptRows.Scan(
				&a.ID, &startAt, &endAt, &a.ServiceName, &rawExtraSvcs, &rawZones,
				&a.DurationMin, &a.ActualMinutes, &a.SessionNotes,
				&primaryRes, &pkgID, &isControl, &a.Status,
				&a.ControlEligibleFrom, &a.ControlEligibleUntil, &a.NextRecommendedDate,
			); err != nil {
				aptRows.Close()
				return err
			}
			a.ExtraServiceNames = unmarshalZoneNames(rawExtraSvcs)
			a.ZoneNames = unmarshalZoneNames(rawZones)
			ls := startAt.In(loc)
			le := endAt.In(loc)
			a.LocalDate = ls.Format("02.01.2006")
			a.LocalTimeRange = fmt.Sprintf("%s – %s", ls.Format("15:04"), le.Format("15:04"))
			switch {
			case isControl:
				a.SessionType = "free_control"
			case pkgID != nil:
				a.SessionType = "package"
			default:
				a.SessionType = "single"
			}

			report.Summary.TotalAppointments++
			switch a.Status {
			case "completed":
				if isControl {
					report.Summary.ControlSessions++
				} else {
					report.Summary.CompletedSessions++
				}
			case "pending", "confirmed", "in_progress":
				report.Summary.UpcomingCount++
			case "cancelled":
				report.Summary.CancelledCount++
			case "no_show":
				report.Summary.NoShowCount++
			}

			aptIDs = append(aptIDs, a.ID)
			fallbackRes[a.ID] = primaryRes
			report.Appointments = append(report.Appointments, a)
		}
		aptRows.Close()
		if err := aptRows.Err(); err != nil {
			return err
		}

		if len(aptIDs) > 0 {
			resRows, err := tx.Query(r.Context(), `
				SELECT ar.appointment_id, r.name
				FROM appointment_resources ar
				JOIN staff_or_rooms r ON r.id = ar.resource_id
				WHERE ar.tenant_id = $1 AND ar.appointment_id = ANY($2)
				ORDER BY r.role ASC, r.name ASC
			`, claims.TenantID, aptIDs)
			if err != nil {
				return err
			}
			resMap := make(map[uuid.UUID][]string, len(aptIDs))
			for resRows.Next() {
				var aptID uuid.UUID
				var name string
				if err := resRows.Scan(&aptID, &name); err != nil {
					resRows.Close()
					return err
				}
				resMap[aptID] = append(resMap[aptID], name)
			}
			resRows.Close()
			if err := resRows.Err(); err != nil {
				return err
			}
			for i := range report.Appointments {
				id := report.Appointments[i].ID
				if names := resMap[id]; len(names) > 0 {
					report.Appointments[i].Resources = names
				} else if fb := fallbackRes[id]; fb != "" {
					report.Appointments[i].Resources = []string{fb}
				}
			}
		}

		// 4. Receivables (Cari accounts)
		recRows, err := tx.Query(r.Context(), `
			SELECT id, description, total_amount::float8, paid_amount::float8, refunded_amount::float8, status, created_at
			FROM receivables
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY created_at DESC
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		for recRows.Next() {
			var rec customerReportReceivable
			var recCreated time.Time
			if err := recRows.Scan(
				&rec.ID, &rec.Description, &rec.TotalAmount, &rec.PaidAmount,
				&rec.RefundedAmount, &rec.Status, &recCreated,
			); err != nil {
				recRows.Close()
				return err
			}
			rem := rec.TotalAmount - (rec.PaidAmount - rec.RefundedAmount)
			if rem < 0 {
				rem = 0
			}
			rec.RemainingBalance = roundMoney(rem)
			rec.CreatedAt = recCreated.In(loc).Format("02.01.2006")
			report.Summary.TotalDebt = roundMoney(report.Summary.TotalDebt + rec.TotalAmount)
			report.Summary.TotalPaid = roundMoney(report.Summary.TotalPaid + rec.PaidAmount)
			report.Summary.TotalRefunded = roundMoney(report.Summary.TotalRefunded + rec.RefundedAmount)
			report.Summary.RemainingBalance = roundMoney(report.Summary.RemainingBalance + rec.RemainingBalance)
			report.Receivables = append(report.Receivables, rec)
		}
		recRows.Close()
		if err := recRows.Err(); err != nil {
			return err
		}

		// 5. Payment & Refund transactions + batch-loaded splits
		txRows, err := tx.Query(r.Context(), `
			SELECT id, tx_type, total_amount::float8, note, created_at
			FROM payment_transactions
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY created_at DESC
			LIMIT 200
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		var txIDs []uuid.UUID
		for txRows.Next() {
			var t customerReportTx
			var txAt time.Time
			if err := txRows.Scan(&t.ID, &t.TxType, &t.TotalAmount, &t.Note, &txAt); err != nil {
				txRows.Close()
				return err
			}
			t.LocalTime = txAt.In(loc).Format("02.01.2006 15:04")
			t.Methods = make([]string, 0)
			txIDs = append(txIDs, t.ID)
			report.Transactions = append(report.Transactions, t)
		}
		txRows.Close()
		if err := txRows.Err(); err != nil {
			return err
		}

		if len(txIDs) > 0 {
			spRows, err := tx.Query(r.Context(), `
				SELECT transaction_id, method, amount::float8
				FROM payment_splits
				WHERE tenant_id = $1 AND transaction_id = ANY($2)
			`, claims.TenantID, txIDs)
			if err != nil {
				return err
			}
			spMap := make(map[uuid.UUID][]string, len(txIDs))
			for spRows.Next() {
				var tid uuid.UUID
				var method string
				var amt float64
				if err := spRows.Scan(&tid, &method, &amt); err != nil {
					spRows.Close()
					return err
				}
				spMap[tid] = append(spMap[tid], fmt.Sprintf("%s: %.2f ₺", paymentMethodLabelTR(method), amt))
			}
			spRows.Close()
			if err := spRows.Err(); err != nil {
				return err
			}
			for i := range report.Transactions {
				if m := spMap[report.Transactions[i].ID]; len(m) > 0 {
					report.Transactions[i].Methods = m
				}
			}
		}

		// 3b. Also include quick 1-click package sessions (`package_events.event_type = 'session_used'`)
		qRows, err := tx.Query(r.Context(), `
			SELECT pe.id, s.name, s.duration_min, pe.note, pe.metadata, pe.created_at
			FROM package_events pe
			JOIN packages p ON p.id = pe.package_id
			JOIN services s ON s.id = p.service_id
			WHERE pe.tenant_id = $1 AND p.customer_id = $2 AND pe.event_type = 'session_used'
			ORDER BY pe.created_at DESC
			LIMIT 200
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		for qRows.Next() {
			var (
				evID        uuid.UUID
				svcName     string
				durMin      int
				note        string
				rawMeta     []byte
				performedAt time.Time
			)
			if err := qRows.Scan(&evID, &svcName, &durMin, &note, &rawMeta, &performedAt); err != nil {
				qRows.Close()
				return err
			}
			var meta struct {
				SessionNo int      `json:"session_no"`
				ZoneNames []string `json:"zone_names"`
			}
			_ = json.Unmarshal(rawMeta, &meta)
			localTime := performedAt.In(loc)
			sessionNote := note
			if meta.SessionNo > 0 {
				prefix := fmt.Sprintf("%d. Seans", meta.SessionNo)
				if sessionNote != "" {
					sessionNote = prefix + " — " + sessionNote
				} else {
					sessionNote = prefix
				}
			}
			report.Appointments = append(report.Appointments, customerReportAppt{
				ID:                evID,
				LocalDate:         localTime.Format("02.01.2006"),
				LocalTimeRange:    localTime.Format("15:04"),
				ServiceName:       svcName,
				ExtraServiceNames: []string{},
				ZoneNames:         meta.ZoneNames,
				DurationMin:       durMin,
				SessionNotes:      sessionNote,
				Resources:         []string{"Hızlı Seans"},
				SessionType:       "package",
				Status:            "completed",
			})
			report.Summary.TotalAppointments++
			report.Summary.CompletedSessions++
		}
		qRows.Close()
		if err := qRows.Err(); err != nil {
			return err
		}

		// 6. KVKK & health declaration consents
		cRows, err := tx.Query(r.Context(), `
			SELECT consent_type, granted, note, created_at
			FROM customer_consents
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY created_at DESC
			LIMIT 20
		`, claims.TenantID, custID)
		if err != nil {
			return err
		}
		for cRows.Next() {
			var cs customerReportConsent
			var signedAt time.Time
			if err := cRows.Scan(&cs.ConsentType, &cs.Granted, &cs.Note, &signedAt); err != nil {
				cRows.Close()
				return err
			}
			cs.SignedAt = signedAt.In(loc).Format("02.01.2006 15:04")
			report.Consents = append(report.Consents, cs)
		}
		cRows.Close()
		if err := cRows.Err(); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "customer not found")
			return
		}
		h.logger.Error("get customer report failed", "tenant_id", claims.TenantID, "customer_id", custID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "failed to build customer report")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, report)
}

func paymentMethodLabelTR(method string) string {
	switch strings.ToLower(method) {
	case "cash":
		return "Nakit"
	case "credit_card":
		return "Kredi Kartı"
	case "bank_transfer":
		return "Havale/EFT"
	case "gift_card":
		return "Hediye Çeki"
	default:
		return method
	}
}

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}
