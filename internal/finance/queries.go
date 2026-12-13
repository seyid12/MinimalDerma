package finance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// GetReceivable loads a single receivable with its installment rows.
func (s *Service) GetReceivable(ctx context.Context, tenantID, receivableID uuid.UUID) (*ReceivableDTO, error) {
	var dto ReceivableDTO
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var rawProducts []byte
		err := tx.QueryRow(ctx, `
			SELECT r.id, r.customer_id, c.full_name, r.package_id, r.bundle_id, r.appointment_id,
			       r.description, r.total_amount::float8, r.paid_amount::float8, r.refunded_amount::float8,
			       r.status, r.created_at, COALESCE(r.product_items, '[]'::jsonb)
			FROM receivables r
			JOIN customers c ON c.id = r.customer_id
			WHERE r.id = $1 AND r.tenant_id = $2
		`, receivableID, tenantID).Scan(
			&dto.ID, &dto.CustomerID, &dto.CustomerName, &dto.PackageID, &dto.BundleID, &dto.AppointmentID,
			&dto.Description, &dto.TotalAmount, &dto.PaidAmount, &dto.RefundedAmount,
			&dto.Status, &dto.CreatedAt, &rawProducts,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: receivable not found", ErrNotFound)
		}
		if err != nil {
			return err
		}
		dto.ProductItems = UnmarshalProductItems(rawProducts)
		dto.RemainingBalance = Round2(mathMaxZero(dto.TotalAmount - (dto.PaidAmount - dto.RefundedAmount)))

		insts, err := loadInstallmentsTx(ctx, tx, tenantID, receivableID)
		if err != nil {
			return err
		}
		dto.Installments = insts
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &dto, nil
}

// ListReceivables returns tenant receivables (optionally filtered by customer_id or open-only).
func (s *Service) ListReceivables(ctx context.Context, tenantID uuid.UUID, customerID *uuid.UUID, onlyOpen bool) ([]ReceivableDTO, error) {
	items, _, err := s.ListReceivablesPaged(ctx, tenantID, customerID, onlyOpen, 5000, 0)
	return items, err
}

// ListReceivablesPaged returns paginated tenant receivables without a hard 100-row ceiling.
func (s *Service) ListReceivablesPaged(ctx context.Context, tenantID uuid.UUID, customerID *uuid.UUID, onlyOpen bool, limit, offset int) ([]ReceivableDTO, int, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 5000 {
		limit = 5000
	}
	if offset < 0 {
		offset = 0
	}

	items := make([]ReceivableDTO, 0)
	var total int
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		conds := []string{"r.tenant_id = $1"}
		args := []any{tenantID}
		if customerID != nil {
			args = append(args, *customerID)
			conds = append(conds, fmt.Sprintf("r.customer_id = $%d", len(args)))
		}
		if onlyOpen {
			conds = append(conds, "r.status IN ('open', 'partial')")
		}
		whereSQL := strings.Join(conds, " AND ")

		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM receivables r WHERE `+whereSQL, args...).Scan(&total); err != nil {
			return err
		}

		argsPage := append(append([]any{}, args...), limit, offset)
		limIdx := len(argsPage) - 1
		offIdx := len(argsPage)

		query := fmt.Sprintf(`
			SELECT r.id, r.customer_id, c.full_name, r.package_id, r.bundle_id, r.appointment_id,
			       r.description, r.total_amount::float8, r.paid_amount::float8, r.refunded_amount::float8,
			       r.status, r.created_at, COALESCE(r.product_items, '[]'::jsonb)
			FROM receivables r
			JOIN customers c ON c.id = r.customer_id
			WHERE %s
			ORDER BY r.created_at DESC
			LIMIT $%d OFFSET $%d
		`, whereSQL, limIdx, offIdx)

		rows, err := tx.Query(ctx, query, argsPage...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d ReceivableDTO
			var rawProducts []byte
			if err := rows.Scan(
				&d.ID, &d.CustomerID, &d.CustomerName, &d.PackageID, &d.BundleID, &d.AppointmentID,
				&d.Description, &d.TotalAmount, &d.PaidAmount, &d.RefundedAmount,
				&d.Status, &d.CreatedAt, &rawProducts,
			); err != nil {
				rows.Close()
				return err
			}
			d.ProductItems = UnmarshalProductItems(rawProducts)
			d.RemainingBalance = Round2(mathMaxZero(d.TotalAmount - (d.PaidAmount - d.RefundedAmount)))
			items = append(items, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		if len(items) > 0 {
			recIDs := make([]uuid.UUID, len(items))
			for i := range items {
				recIDs[i] = items[i].ID
			}
			instMap, err := loadInstallmentsBatchTx(ctx, tx, tenantID, recIDs)
			if err != nil {
				return err
			}
			for i := range items {
				if list, ok := instMap[items[i].ID]; ok {
					items[i].Installments = list
				} else {
					items[i].Installments = []Installment{}
				}
			}
		}
		return nil
	})
	return items, total, err
}

// InstallmentListItemDTO is a flattened installment row for the paginated Taksitler tab.
type InstallmentListItemDTO struct {
	InstallmentID       uuid.UUID `json:"installment_id"`
	ReceivableID        uuid.UUID `json:"receivable_id"`
	CustomerID          uuid.UUID `json:"customer_id"`
	CustomerName        string    `json:"customer_name"`
	CustomerPhone       string    `json:"customer_phone"`
	Description         string    `json:"description"`
	InstallmentNo       int       `json:"installment_no"`
	DueDate             string    `json:"due_date"`
	Amount              float64   `json:"amount"`
	PaidAmount          float64   `json:"paid_amount"`
	Remaining           float64   `json:"remaining"`
	Status              string    `json:"status"`
	IsOverdue           bool      `json:"is_overdue"`
	IsDueToday          bool      `json:"is_due_today"`
	OverdueDays         int       `json:"overdue_days"`
	ReceivableRemaining float64   `json:"receivable_remaining"`
}

// InstallmentsPageDTO wraps paginated installments with exact server-side tab counts and sum.
type InstallmentsPageDTO struct {
	Items       []InstallmentListItemDTO `json:"items"`
	Total       int                      `json:"total"`
	TotalAmount float64                  `json:"total_amount"`
	Counts      map[string]int           `json:"counts"`
	Limit       int                      `json:"limit"`
	Offset      int                      `json:"offset"`
	HasMore     bool                     `json:"has_more"`
}

// ListInstallments queries installments directly in PostgreSQL with server-side filtering
// (overdue | open | paid) and pagination, avoiding any client-side 100-row truncation.
func (s *Service) ListInstallments(ctx context.Context, tenantID uuid.UUID, filter string, limit, offset int) (*InstallmentsPageDTO, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter != "open" && filter != "paid" {
		filter = "overdue"
	}

	out := &InstallmentsPageDTO{
		Items:  make([]InstallmentListItemDTO, 0),
		Counts: map[string]int{"overdue": 0, "open": 0, "paid": 0},
		Limit:  limit,
		Offset: offset,
	}

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var tzName string
		_ = tx.QueryRow(ctx, `SELECT COALESCE(timezone, 'Europe/Istanbul') FROM tenants WHERE id = $1`, tenantID).Scan(&tzName)
		loc, lErr := time.LoadLocation(tzName)
		if lErr != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		todayStr := time.Now().In(loc).Format("2006-01-02")

		cte := `
			WITH rec_arch AS (
				SELECT r.id,
				       (GREATEST(r.total_amount - (r.paid_amount - r.refunded_amount), 0) <= 0.001
				        AND (
				          (r.bundle_id IS NOT NULL AND EXISTS (SELECT 1 FROM packages p WHERE p.tenant_id = $1 AND p.bundle_id = r.bundle_id AND p.status NOT IN ('cancelled_settled', 'transferred'))
				           AND NOT EXISTS (SELECT 1 FROM packages p WHERE p.tenant_id = $1 AND p.bundle_id = r.bundle_id AND p.status NOT IN ('cancelled_settled', 'transferred') AND p.remaining_sessions > 0))
				          OR
				          (r.bundle_id IS NULL AND r.package_id IS NOT NULL AND EXISTS (SELECT 1 FROM packages p WHERE p.tenant_id = $1 AND p.id = r.package_id AND p.status NOT IN ('cancelled_settled', 'transferred') AND p.remaining_sessions = 0))
				        )) AS is_archived
				FROM receivables r
				WHERE r.tenant_id = $1 AND r.status <> 'cancelled'
			),
			flat AS (
				SELECT i.id AS installment_id,
				       r.id AS receivable_id,
				       r.customer_id,
				       c.full_name AS customer_name,
				       c.phone AS customer_phone,
				       r.description,
				       i.installment_no,
				       to_char(i.due_date, 'YYYY-MM-DD') AS due_date,
				       i.due_date AS due_date_val,
				       i.amount::float8 AS amount,
				       i.paid_amount::float8 AS paid_amount,
				       GREATEST(i.amount - i.paid_amount, 0)::float8 AS remaining,
				       GREATEST(r.total_amount - (r.paid_amount - r.refunded_amount), 0)::float8 AS receivable_remaining,
				       (i.status = 'paid' OR GREATEST(i.amount - i.paid_amount, 0) <= 0.001) AS is_paid,
				       (i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001 AND i.due_date < $2::date) AS is_overdue,
				       (i.status NOT IN ('paid', 'cancelled') AND GREATEST(i.amount - i.paid_amount, 0) > 0.001 AND i.due_date = $2::date) AS is_due_today,
				       CASE WHEN i.due_date < $2::date THEN ($2::date - i.due_date)::int ELSE 0 END AS overdue_days,
				       ra.is_archived
				FROM installments i
				JOIN receivables r ON r.id = i.receivable_id
				JOIN rec_arch ra ON ra.id = r.id
				JOIN customers c ON c.id = r.customer_id
				WHERE i.tenant_id = $1 AND r.tenant_id = $1 AND i.status <> 'cancelled'
			)
		`

		var cntOverdue, cntOpen, cntPaid int
		if err := tx.QueryRow(ctx, cte+`
			SELECT COUNT(*) FILTER (WHERE is_overdue OR is_due_today)::int,
			       COUNT(*) FILTER (WHERE NOT is_paid)::int,
			       COUNT(*) FILTER (WHERE is_paid AND NOT is_archived)::int
			FROM flat
		`, tenantID, todayStr).Scan(&cntOverdue, &cntOpen, &cntPaid); err != nil {
			return err
		}
		out.Counts["overdue"] = cntOverdue
		out.Counts["open"] = cntOpen
		out.Counts["paid"] = cntPaid

		var filterWhere, orderBy, sumExpr string
		switch filter {
		case "open":
			filterWhere = "NOT is_paid"
			orderBy = "due_date_val ASC, installment_no ASC"
			sumExpr = "COALESCE(SUM(remaining), 0)::float8"
			out.Total = cntOpen
		case "paid":
			filterWhere = "is_paid AND NOT is_archived"
			orderBy = "due_date_val DESC, installment_no DESC"
			sumExpr = "COALESCE(SUM(amount), 0)::float8"
			out.Total = cntPaid
		default:
			filterWhere = "is_overdue OR is_due_today"
			orderBy = "due_date_val ASC, installment_no ASC"
			sumExpr = "COALESCE(SUM(remaining), 0)::float8"
			out.Total = cntOverdue
		}

		if err := tx.QueryRow(ctx, cte+fmt.Sprintf(`SELECT %s FROM flat WHERE %s`, sumExpr, filterWhere), tenantID, todayStr).Scan(&out.TotalAmount); err != nil {
			return err
		}
		out.TotalAmount = Round2(out.TotalAmount)

		rows, err := tx.Query(ctx, cte+fmt.Sprintf(`
			SELECT installment_id, receivable_id, customer_id, customer_name, customer_phone,
			       description, installment_no, due_date, amount, paid_amount, remaining,
			       is_paid, is_overdue, is_due_today, overdue_days, receivable_remaining
			FROM flat
			WHERE %s
			ORDER BY %s
			LIMIT $3 OFFSET $4
		`, filterWhere, orderBy), tenantID, todayStr, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it InstallmentListItemDTO
			var isPaid bool
			if err := rows.Scan(
				&it.InstallmentID, &it.ReceivableID, &it.CustomerID, &it.CustomerName, &it.CustomerPhone,
				&it.Description, &it.InstallmentNo, &it.DueDate, &it.Amount, &it.PaidAmount, &it.Remaining,
				&isPaid, &it.IsOverdue, &it.IsDueToday, &it.OverdueDays, &it.ReceivableRemaining,
			); err != nil {
				return err
			}
			it.Remaining = Round2(it.Remaining)
			it.ReceivableRemaining = Round2(it.ReceivableRemaining)
			switch {
			case isPaid:
				it.Status = "paid"
			case it.IsOverdue:
				it.Status = "overdue"
			case it.IsDueToday:
				it.Status = "due_today"
			default:
				it.Status = "pending"
			}
			out.Items = append(out.Items, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	out.HasMore = offset+len(out.Items) < out.Total
	return out, nil
}

// GetCustomerLedger builds a customer's complete cari account overview.
func (s *Service) GetCustomerLedger(ctx context.Context, tenantID, customerID uuid.UUID) (*CustomerLedgerDTO, error) {
	ledger := &CustomerLedgerDTO{
		CustomerID:   customerID,
		Receivables:  make([]ReceivableDTO, 0),
		Transactions: make([]PaymentTransactionDTO, 0),
	}

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT full_name FROM customers WHERE id = $1 AND tenant_id = $2`, customerID, tenantID).Scan(&ledger.CustomerName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: customer not found", ErrNotFound)
			}
			return err
		}

		// Load receivables.
		rows, err := tx.Query(ctx, `
			SELECT id, package_id, bundle_id, appointment_id, description,
			       total_amount::float8, paid_amount::float8, refunded_amount::float8, status, created_at,
			       COALESCE(product_items, '[]'::jsonb)
			FROM receivables
			WHERE tenant_id = $1 AND customer_id = $2
			ORDER BY created_at DESC
		`, tenantID, customerID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r ReceivableDTO
			var rawProducts []byte
			r.CustomerID = customerID
			r.CustomerName = ledger.CustomerName
			if err := rows.Scan(
				&r.ID, &r.PackageID, &r.BundleID, &r.AppointmentID, &r.Description,
				&r.TotalAmount, &r.PaidAmount, &r.RefundedAmount, &r.Status, &r.CreatedAt, &rawProducts,
			); err != nil {
				rows.Close()
				return err
			}
			r.ProductItems = UnmarshalProductItems(rawProducts)
			r.RemainingBalance = Round2(mathMaxZero(r.TotalAmount - (r.PaidAmount - r.RefundedAmount)))
			ledger.TotalDebt = Round2(ledger.TotalDebt + r.TotalAmount)
			ledger.TotalPaid = Round2(ledger.TotalPaid + r.PaidAmount)
			ledger.TotalRefunded = Round2(ledger.TotalRefunded + r.RefundedAmount)
			ledger.RemainingBalance = Round2(ledger.RemainingBalance + r.RemainingBalance)
			ledger.Receivables = append(ledger.Receivables, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		if len(ledger.Receivables) > 0 {
			recIDs := make([]uuid.UUID, len(ledger.Receivables))
			for i := range ledger.Receivables {
				recIDs[i] = ledger.Receivables[i].ID
			}
			instMap, err := loadInstallmentsBatchTx(ctx, tx, tenantID, recIDs)
			if err != nil {
				return err
			}
			for i := range ledger.Receivables {
				insts := instMap[ledger.Receivables[i].ID]
				if insts == nil {
					insts = []Installment{}
				}
				for _, inst := range insts {
					if inst.IsOverdue {
						ledger.OverdueAmount = Round2(ledger.OverdueAmount + inst.Remaining)
					}
				}
				ledger.Receivables[i].Installments = insts
			}
		}

		// Load customer payment transactions.
		txs, err := loadTransactionsTx(ctx, tx, tenantID, &customerID, nil, nil, 50)
		if err != nil {
			return err
		}
		ledger.Transactions = txs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ledger, nil
}

// GetCashRegisterReport returns daily / date-range cash collections, refunds,
// breakdown by payment method (cash, credit_card, bank_transfer, gift_card),
// and total open/overdue receivables.
func (s *Service) GetCashRegisterReport(ctx context.Context, tenantID uuid.UUID, rawFrom, rawTo string) (*CashRegisterReport, error) {
	report := &CashRegisterReport{
		ByMethod:           make([]MethodSummary, 0, 4),
		RecentTransactions: make([]PaymentTransactionDTO, 0),
	}

	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var tz string
		if err := tx.QueryRow(ctx, `SELECT timezone FROM tenants WHERE id = $1`, tenantID).Scan(&tz); err != nil {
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
			fromLocal = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		} else {
			fromLocal, err = time.ParseInLocation("2006-01-02", rawFrom, loc)
			if err != nil {
				return fmt.Errorf("%w: from must be YYYY-MM-DD", ErrValidation)
			}
		}
		if rawTo == "" {
			toLocal = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		} else {
			toLocal, err = time.ParseInLocation("2006-01-02", rawTo, loc)
			if err != nil {
				return fmt.Errorf("%w: to must be YYYY-MM-DD", ErrValidation)
			}
		}
		if toLocal.Before(fromLocal) {
			return fmt.Errorf("%w: to date must be on or after from date", ErrValidation)
		}

		report.FromDate = fromLocal.Format("2006-01-02")
		report.ToDate = toLocal.Format("2006-01-02")
		startUTC := fromLocal.UTC()
		endUTC := toLocal.AddDate(0, 0, 1).UTC()

		// Payment method breakdown.
		methodMap := map[PaymentMethod]*MethodSummary{
			MethodCash:         {Method: MethodCash},
			MethodCreditCard:   {Method: MethodCreditCard},
			MethodBankTransfer: {Method: MethodBankTransfer},
			MethodGiftCard:     {Method: MethodGiftCard},
		}

		rows, err := tx.Query(ctx, `
			SELECT ps.method, pt.tx_type, COALESCE(SUM(ps.amount), 0)::float8
			FROM payment_splits ps
			JOIN payment_transactions pt ON pt.id = ps.transaction_id
			WHERE ps.tenant_id = $1
			  AND pt.created_at >= $2
			  AND pt.created_at < $3
			GROUP BY ps.method, pt.tx_type
		`, tenantID, startUTC, endUTC)
		if err != nil {
			return err
		}
		for rows.Next() {
			var methodStr, txType string
			var amt float64
			if err := rows.Scan(&methodStr, &txType, &amt); err != nil {
				rows.Close()
				return err
			}
			m := methodMap[PaymentMethod(methodStr)]
			if m == nil {
				continue
			}
			if txType == "collection" {
				m.Collections = Round2(m.Collections + amt)
				report.TotalCollections = Round2(report.TotalCollections + amt)
			} else if txType == "refund" {
				m.Refunds = Round2(m.Refunds + amt)
				report.TotalRefunds = Round2(report.TotalRefunds + amt)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		for _, key := range []PaymentMethod{MethodCash, MethodCreditCard, MethodBankTransfer, MethodGiftCard} {
			m := methodMap[key]
			m.Net = Round2(m.Collections - m.Refunds)
			report.ByMethod = append(report.ByMethod, *m)
		}
		report.NetCashIn = Round2(report.TotalCollections - report.TotalRefunds)

		// Open receivables & overdue installment totals (current snapshot across tenant).
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(GREATEST(total_amount - (paid_amount - refunded_amount), 0)), 0)::float8
			FROM receivables
			WHERE tenant_id = $1 AND status IN ('open', 'partial')
		`, tenantID).Scan(&report.TotalOpenReceivables); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(GREATEST(amount - paid_amount, 0)), 0)::float8
			FROM installments
			WHERE tenant_id = $1 AND status IN ('pending', 'partial') AND due_date < CURRENT_DATE
		`, tenantID).Scan(&report.TotalOverdueAmount); err != nil {
			return err
		}
		report.TotalOpenReceivables = Round2(report.TotalOpenReceivables)
		report.TotalOverdueAmount = Round2(report.TotalOverdueAmount)

		txs, err := loadTransactionsTx(ctx, tx, tenantID, nil, &startUTC, &endUTC, 200)
		if err != nil {
			return err
		}
		report.RecentTransactions = txs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func loadInstallmentsBatchTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, receivableIDs []uuid.UUID) (map[uuid.UUID][]Installment, error) {
	result := make(map[uuid.UUID][]Installment, len(receivableIDs))
	if len(receivableIDs) == 0 {
		return result, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT id, receivable_id, installment_no, to_char(due_date, 'YYYY-MM-DD'),
		       amount::float8, paid_amount::float8, status,
		       (status IN ('pending', 'partial') AND due_date < CURRENT_DATE) AS is_overdue,
		       paid_at
		FROM installments
		WHERE tenant_id = $1 AND receivable_id = ANY($2)
		ORDER BY receivable_id ASC, installment_no ASC
	`, tenantID, receivableIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var i Installment
		if err := rows.Scan(
			&i.ID, &i.ReceivableID, &i.InstallmentNo, &i.DueDate,
			&i.Amount, &i.PaidAmount, &i.Status, &i.IsOverdue, &i.PaidAt,
		); err != nil {
			return nil, err
		}
		if i.Status == "cancelled" {
			i.Remaining = 0
		} else {
			i.Remaining = Round2(mathMaxZero(i.Amount - i.PaidAmount))
		}
		result[i.ReceivableID] = append(result[i.ReceivableID], i)
	}
	return result, rows.Err()
}

func loadInstallmentsTx(ctx context.Context, tx pgx.Tx, tenantID, receivableID uuid.UUID) ([]Installment, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, receivable_id, installment_no, to_char(due_date, 'YYYY-MM-DD'),
		       amount::float8, paid_amount::float8, status,
		       (status IN ('pending', 'partial') AND due_date < CURRENT_DATE) AS is_overdue,
		       paid_at
		FROM installments
		WHERE receivable_id = $1 AND tenant_id = $2
		ORDER BY installment_no ASC
	`, receivableID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Installment, 0)
	for rows.Next() {
		var i Installment
		if err := rows.Scan(
			&i.ID, &i.ReceivableID, &i.InstallmentNo, &i.DueDate,
			&i.Amount, &i.PaidAmount, &i.Status, &i.IsOverdue, &i.PaidAt,
		); err != nil {
			return nil, err
		}
		if i.Status == "cancelled" {
			i.Remaining = 0
		} else {
			i.Remaining = Round2(mathMaxZero(i.Amount - i.PaidAmount))
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

func loadTransactionsTx(
	ctx context.Context,
	tx pgx.Tx,
	tenantID uuid.UUID,
	customerID *uuid.UUID,
	fromUTC, toUTC *time.Time,
	limit int,
) ([]PaymentTransactionDTO, error) {
	conds := []string{"pt.tenant_id = $1"}
	args := []any{tenantID}
	if customerID != nil {
		args = append(args, *customerID)
		conds = append(conds, fmt.Sprintf("pt.customer_id = $%d", len(args)))
	}
	if fromUTC != nil {
		args = append(args, *fromUTC)
		conds = append(conds, fmt.Sprintf("pt.created_at >= $%d", len(args)))
	}
	if toUTC != nil {
		args = append(args, *toUTC)
		conds = append(conds, fmt.Sprintf("pt.created_at < $%d", len(args)))
	}
	if limit <= 0 {
		limit = 50
	}

	query := fmt.Sprintf(`
		SELECT pt.id, pt.receivable_id, pt.customer_id, c.full_name,
		       pt.tx_type, pt.total_amount::float8, pt.note,
		       (pr.transaction_id IS NOT NULL) AS has_receipt,
		       COALESCE(pr.file_name, '') AS receipt_name,
		       pt.created_at
		FROM payment_transactions pt
		JOIN customers c ON c.id = pt.customer_id
		LEFT JOIN payment_receipts pr ON pr.transaction_id = pt.id AND pr.tenant_id = pt.tenant_id
		WHERE %s
		ORDER BY pt.created_at DESC
		LIMIT %d
	`, strings.Join(conds, " AND "), limit)

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	txs := make([]PaymentTransactionDTO, 0)
	for rows.Next() {
		var t PaymentTransactionDTO
		if err := rows.Scan(
			&t.ID, &t.ReceivableID, &t.CustomerID, &t.CustomerName,
			&t.TxType, &t.TotalAmount, &t.Note, &t.HasReceipt, &t.ReceiptName, &t.CreatedAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		t.Splits = make([]PaymentSplitDTO, 0)
		txs = append(txs, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(txs) > 0 {
		txIDs := make([]uuid.UUID, len(txs))
		for i := range txs {
			txIDs[i] = txs[i].ID
		}
		spRows, err := tx.Query(ctx, `
			SELECT transaction_id, method, amount::float8, reference
			FROM payment_splits
			WHERE tenant_id = $1 AND transaction_id = ANY($2)
		`, tenantID, txIDs)
		if err != nil {
			return nil, err
		}
		splitMap := make(map[uuid.UUID][]PaymentSplitDTO, len(txs))
		for spRows.Next() {
			var txID uuid.UUID
			var sp PaymentSplitDTO
			var methodStr string
			if err := spRows.Scan(&txID, &methodStr, &sp.Amount, &sp.Reference); err != nil {
				spRows.Close()
				return nil, err
			}
			sp.Method = PaymentMethod(methodStr)
			splitMap[txID] = append(splitMap[txID], sp)
		}
		spRows.Close()
		if err := spRows.Err(); err != nil {
			return nil, err
		}
		for i := range txs {
			if list, ok := splitMap[txs[i].ID]; ok {
				txs[i].Splits = list
			}
		}
	}
	return txs, nil
}

