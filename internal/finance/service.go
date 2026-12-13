package finance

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

// Service implements transactional multi-tenant cash register, installment (cari),
// split payment, and package cancellation/refund settlement operations under RLS.
type Service struct {
	db *database.DB
}

// NewService creates a finance domain service.
func NewService(db *database.DB) *Service {
	return &Service{db: db}
}

// CreatePackageSale atomically creates:
//  1. A treatment package storing both package_price and unit_list_price_snapshot (from services.price)
//  2. A cari receivable linked to the package
//  3. The installment schedule (peşinat + remaining taksitler with due dates)
//  4. Optional immediate multi-method split payment applied FIFO to installments
func (s *Service) CreatePackageSale(ctx context.Context, tenantID, actorUserID uuid.UUID, in PackageSaleInput) (*ReceivableDTO, error) {
	items := in.NormalizedItems()
	if in.CustomerID == uuid.Nil || len(items) == 0 {
		return nil, fmt.Errorf("%w: customer_id and at least one service item are required", ErrValidation)
	}

	var sumCents int64
	for i, it := range items {
		if it.ServiceID == uuid.Nil || it.TotalSessions <= 0 {
			return nil, fmt.Errorf("%w: item[%d] service_id and total_sessions > 0 are required", ErrValidation, i)
		}
		if it.PackagePrice < 0 {
			return nil, fmt.Errorf("%w: item[%d] package_price cannot be negative", ErrValidation, i)
		}
		sumCents += toCents(it.PackagePrice)
	}
	cleanProducts, productsTotal := NormalizeProductItems(in.ProductItems)
	totalPrice := fromCents(sumCents + toCents(productsTotal))
	if totalPrice <= 0 && in.PackagePrice > 0 {
		totalPrice = Round2(in.PackagePrice)
	}
	if totalPrice <= 0 {
		return nil, fmt.Errorf("%w: package_price must be > 0", ErrValidation)
	}
	productsJSON, err := json.Marshal(cleanProducts)
	if err != nil {
		productsJSON = []byte("[]")
	}

	if len(in.InitialSplits) > 0 {
		resolvedDown, err := ResolveInitialDownPayment(totalPrice, in.DownPayment, in.InitialSplits)
		if err != nil {
			return nil, err
		}
		in.DownPayment = resolvedDown
	}

	now := time.Now().UTC()
	interval := in.IntervalDays
	if interval <= 0 {
		interval = 30
	}
	firstDue := now.AddDate(0, 0, interval)
	if strings.TrimSpace(in.FirstDueDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(in.FirstDueDate))
		if err != nil {
			return nil, fmt.Errorf("%w: first_due_date must be YYYY-MM-DD", ErrValidation)
		}
		firstDue = parsed
	}

	schedule, err := BuildInstallmentSchedule(totalPrice, in.DownPayment, in.InstallmentCount, now, firstDue, interval)
	if err != nil {
		return nil, err
	}

	receiptMime, err := ValidateReceiptDataURL(in.ReceiptData)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, err.Error())
	}

	var bundlePtr *uuid.UUID
	if len(items) > 1 {
		b := uuid.New()
		bundlePtr = &b
	}

	var receivableID uuid.UUID
	var createdPkgIDs []uuid.UUID
	err = s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var custName string
		if err := tx.QueryRow(ctx, `SELECT full_name FROM customers WHERE id = $1 AND tenant_id = $2`, in.CustomerID, tenantID).Scan(&custName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: customer not found", ErrNotFound)
			}
			return err
		}

		// 1. Insert one package per service item (grouped by bundle_id when multi-service).
		descParts := make([]string, 0, len(items))
		createdPkgIDs = make([]uuid.UUID, 0, len(items))
		for _, it := range items {
			var svcName string
			var listPrice float64
			if err := tx.QueryRow(ctx, `SELECT name, price::float8 FROM services WHERE id = $1 AND tenant_id = $2`, it.ServiceID, tenantID).Scan(&svcName, &listPrice); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fmt.Errorf("%w: service not found", ErrNotFound)
				}
				return err
			}

			cleanZones := make([]string, 0, len(it.ZoneNames))
			for _, z := range it.ZoneNames {
				if t := strings.TrimSpace(z); t != "" {
					cleanZones = append(cleanZones, t)
				}
			}
			zonesJSON, err := json.Marshal(cleanZones)
			if err != nil {
				zonesJSON = []byte("[]")
			}
			subType := strings.TrimSpace(it.SubType)
			assignedStaff := strings.TrimSpace(it.AssignedStaffName)
			if assignedStaff == "" {
				assignedStaff = strings.TrimSpace(in.AssignedStaffName)
			}
			itemPrice := Round2(it.PackagePrice)
			if len(items) == 1 && itemPrice <= 0 && productsTotal <= 0 {
				itemPrice = totalPrice
			}

			var pkgID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO packages (
					tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
					package_price, unit_list_price_snapshot, status, zone_names, assigned_staff_name
				)
				VALUES ($1, $2, $3, $4, $5, $6, $6, $7, $8, 'active', $9::jsonb, $10)
				RETURNING id
			`, tenantID, in.CustomerID, it.ServiceID, subType, bundlePtr, it.TotalSessions, itemPrice, Round2(listPrice), zonesJSON, assignedStaff).Scan(&pkgID); err != nil {
				return fmt.Errorf("insert package: %w", err)
			}
			createdPkgIDs = append(createdPkgIDs, pkgID)

			svcLabel := svcName
			if subType != "" {
				svcLabel = svcName + " — " + subType
			}
			part := fmt.Sprintf("%s (%d Seans)", svcLabel, it.TotalSessions)
			if len(cleanZones) > 0 {
				part = fmt.Sprintf("%s [%s] (%d Seans)", svcLabel, strings.Join(cleanZones, ", "), it.TotalSessions)
			}
			descParts = append(descParts, part)
		}

		// 2. Insert one unified receivable covering the entire package/bundle + any included products.
		if prodDesc := FormatProductItemsDescription(cleanProducts); prodDesc != "" {
			descParts = append(descParts, prodDesc)
		}
		desc := strings.Join(descParts, " + ")
		if err := tx.QueryRow(ctx, `
			INSERT INTO receivables (tenant_id, customer_id, package_id, bundle_id, description, total_amount, paid_amount, status, product_items)
			VALUES ($1, $2, $3, $4, $5, $6, 0, 'open', $7::jsonb)
			RETURNING id
		`, tenantID, in.CustomerID, createdPkgIDs[0], bundlePtr, desc, totalPrice, productsJSON).Scan(&receivableID); err != nil {
			return fmt.Errorf("insert receivable: %w", err)
		}

		// Automatically decrement tracked retail product inventory for bundled products.
		if err := adjustProductStockTx(ctx, tx, tenantID, cleanProducts, -1); err != nil {
			return err
		}

		// 3. Insert installment schedule.
		for _, item := range schedule {
			if _, err := tx.Exec(ctx, `
				INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
				VALUES ($1, $2, $3, $4::date, $5, 0, 'pending')
			`, tenantID, receivableID, item.InstallmentNo, item.DueDate.Format("2006-01-02"), Round2(item.Amount)); err != nil {
				return fmt.Errorf("insert installment: %w", err)
			}
		}

		// 4. Apply initial split payment (peşinat) if provided.
		if len(in.InitialSplits) > 0 {
			note := strings.TrimSpace(in.Note)
			if note == "" {
				note = "Paket satış peşinatı"
			}
			txDTO, err := s.recordCollectionTx(ctx, tx, tenantID, actorUserID, receivableID, in.InitialSplits, note)
			if err != nil {
				return err
			}
			if receiptMime != "" && txDTO != nil {
				if err := upsertReceiptTx(ctx, tx, tenantID, txDTO.ID, in.ReceiptName, receiptMime, in.ReceiptData); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	dto, err := s.GetReceivable(ctx, tenantID, receivableID)
	if err != nil {
		return nil, err
	}
	dto.PackageIDs = createdPkgIDs
	return dto, nil
}

// CreateReceivable creates a standalone cari debt (e.g., single-session or skincare product).
func (s *Service) CreateReceivable(ctx context.Context, tenantID, actorUserID uuid.UUID, in ReceivableInput) (*ReceivableDTO, error) {
	in.Description = strings.TrimSpace(in.Description)
	if in.CustomerID == uuid.Nil || in.Description == "" || in.TotalAmount <= 0 {
		return nil, fmt.Errorf("%w: customer_id, description, and total_amount > 0 are required", ErrValidation)
	}

	if len(in.InitialSplits) > 0 {
		resolvedDown, err := ResolveInitialDownPayment(in.TotalAmount, in.DownPayment, in.InitialSplits)
		if err != nil {
			return nil, err
		}
		in.DownPayment = resolvedDown
	}

	receiptMime, err := ValidateReceiptDataURL(in.ReceiptData)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, err.Error())
	}

	now := time.Now().UTC()
	interval := in.IntervalDays
	if interval <= 0 {
		interval = 30
	}
	firstDue := now
	if strings.TrimSpace(in.FirstDueDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(in.FirstDueDate))
		if err != nil {
			return nil, fmt.Errorf("%w: first_due_date must be YYYY-MM-DD", ErrValidation)
		}
		firstDue = parsed
	}

	schedule, err := BuildInstallmentSchedule(in.TotalAmount, in.DownPayment, in.InstallmentCount, now, firstDue, interval)
	if err != nil {
		return nil, err
	}

	cleanProducts, _ := NormalizeProductItems(in.ProductItems)
	productsJSON, err := json.Marshal(cleanProducts)
	if err != nil {
		productsJSON = []byte("[]")
	}

	var receivableID uuid.UUID
	err = s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM customers WHERE id = $1 AND tenant_id = $2)`, in.CustomerID, tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: customer not found", ErrNotFound)
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO receivables (tenant_id, customer_id, appointment_id, description, total_amount, paid_amount, status, product_items)
			VALUES ($1, $2, $3, $4, $5, 0, 'open', $6::jsonb)
			RETURNING id
		`, tenantID, in.CustomerID, in.AppointmentID, in.Description, Round2(in.TotalAmount), productsJSON).Scan(&receivableID); err != nil {
			return err
		}

		if err := adjustProductStockTx(ctx, tx, tenantID, cleanProducts, -1); err != nil {
			return err
		}

		for _, item := range schedule {
			if _, err := tx.Exec(ctx, `
				INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
				VALUES ($1, $2, $3, $4::date, $5, 0, 'pending')
			`, tenantID, receivableID, item.InstallmentNo, item.DueDate.Format("2006-01-02"), Round2(item.Amount)); err != nil {
				return err
			}
		}

		if len(in.InitialSplits) > 0 {
			txDTO, err := s.recordCollectionTx(ctx, tx, tenantID, actorUserID, receivableID, in.InitialSplits, in.Note)
			if err != nil {
				return err
			}
			if receiptMime != "" && txDTO != nil {
				if err := upsertReceiptTx(ctx, tx, tenantID, txDTO.ID, in.ReceiptName, receiptMime, in.ReceiptData); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return s.GetReceivable(ctx, tenantID, receivableID)
}

// RecordPayment records a multi-method split collection against an open receivable,
// distributing paid funds FIFO across unpaid installments atomically.
func (s *Service) RecordPayment(ctx context.Context, tenantID, actorUserID uuid.UUID, in RecordPaymentInput) (*PaymentTransactionDTO, error) {
	if in.ReceivableID == uuid.Nil {
		return nil, fmt.Errorf("%w: receivable_id is required", ErrValidation)
	}
	if _, err := ValidateSplits(in.Splits); err != nil {
		return nil, err
	}
	receiptMime, err := ValidateReceiptDataURL(in.ReceiptData)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, err.Error())
	}

	var txDTO *PaymentTransactionDTO
	err = s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var err error
		txDTO, err = s.recordCollectionTx(ctx, tx, tenantID, actorUserID, in.ReceivableID, in.Splits, strings.TrimSpace(in.Note))
		if err != nil {
			return err
		}
		if receiptMime != "" && txDTO != nil {
			cleanName := SanitizeReceiptFileName(in.ReceiptName, receiptMime)
			if err := upsertReceiptTx(ctx, tx, tenantID, txDTO.ID, cleanName, receiptMime, in.ReceiptData); err != nil {
				return err
			}
			txDTO.HasReceipt = true
			txDTO.ReceiptName = cleanName
		}
		return nil
	})
	return txDTO, err
}

func (s *Service) recordCollectionTx(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, actorUserID, receivableID uuid.UUID,
	splits []PaymentSplitInput,
	note string,
) (*PaymentTransactionDTO, error) {
	payTotal, err := ValidateSplits(splits)
	if err != nil {
		return nil, err
	}

	var (
		customerID  uuid.UUID
		custName    string
		totalAmt    float64
		paidAmt     float64
		refundedAmt float64
		status      string
	)
	if err := tx.QueryRow(ctx, `
		SELECT r.customer_id, c.full_name, r.total_amount::float8, r.paid_amount::float8, r.refunded_amount::float8, r.status
		FROM receivables r
		JOIN customers c ON c.id = r.customer_id
		WHERE r.id = $1 AND r.tenant_id = $2
		FOR UPDATE OF r
	`, receivableID, tenantID).Scan(&customerID, &custName, &totalAmt, &paidAmt, &refundedAmt, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: receivable not found", ErrNotFound)
		}
		return nil, err
	}

	if status == "paid" || status == "cancelled" {
		return nil, ErrReceivableNotActive
	}

	netPaidCents := toCents(paidAmt) - toCents(refundedAmt)
	remainingCents := toCents(totalAmt) - netPaidCents
	payCents := toCents(payTotal)
	if remainingCents <= 0 {
		return nil, ErrReceivableNotActive
	}
	if payCents > remainingCents {
		return nil, fmt.Errorf("%w: remaining balance is %.2f, attempted %.2f", ErrOverpayment, fromCents(remainingCents), payTotal)
	}

	// Insert payment header.
	var (
		txID      uuid.UUID
		createdAt time.Time
		actorPtr  *uuid.UUID
	)
	if actorUserID != uuid.Nil {
		actorPtr = &actorUserID
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO payment_transactions (tenant_id, receivable_id, customer_id, tx_type, total_amount, note, created_by)
		VALUES ($1, $2, $3, 'collection', $4, $5, $6)
		RETURNING id, created_at
	`, tenantID, receivableID, customerID, Round2(payTotal), note, actorPtr).Scan(&txID, &createdAt); err != nil {
		return nil, fmt.Errorf("insert payment transaction: %w", err)
	}

	// Insert split payment lines.
	splitDTOs := make([]PaymentSplitDTO, 0, len(splits))
	for _, sp := range splits {
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
			VALUES ($1, $2, $3, $4, $5)
		`, tenantID, txID, string(sp.Method), Round2(sp.Amount), strings.TrimSpace(sp.Reference)); err != nil {
			return nil, fmt.Errorf("insert payment split: %w", err)
		}
		splitDTOs = append(splitDTOs, PaymentSplitDTO{
			Method:    sp.Method,
			Amount:    Round2(sp.Amount),
			Reference: strings.TrimSpace(sp.Reference),
		})
	}

	// Load open installments ordered by due date / sequence and allocate FIFO.
	rows, err := tx.Query(ctx, `
		SELECT id, installment_no, to_char(due_date, 'YYYY-MM-DD'), amount::float8, paid_amount::float8, status
		FROM installments
		WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
		ORDER BY due_date ASC, installment_no ASC
		FOR UPDATE
	`, receivableID, tenantID)
	if err != nil {
		return nil, err
	}
	var openInst []Installment
	for rows.Next() {
		var inst Installment
		if err := rows.Scan(&inst.ID, &inst.InstallmentNo, &inst.DueDate, &inst.Amount, &inst.PaidAmount, &inst.Status); err != nil {
			rows.Close()
			return nil, err
		}
		openInst = append(openInst, inst)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, alloc := range AllocatePaymentToInstallments(payTotal, openInst) {
		if _, err := tx.Exec(ctx, `
			UPDATE installments
			SET paid_amount = $1,
			    status = $2,
			    paid_at = CASE WHEN $2 = 'paid' THEN NOW() ELSE paid_at END
			WHERE id = $3 AND tenant_id = $4
		`, Round2(alloc.NewPaidAmount), alloc.NewStatus, alloc.InstallmentID, tenantID); err != nil {
			return nil, fmt.Errorf("update installment allocation: %w", err)
		}
	}

	// Update receivable paid_amount & status.
	newPaid := fromCents(toCents(paidAmt) + payCents)
	newNetPaidCents := toCents(newPaid) - toCents(refundedAmt)
	nextStatus := "partial"
	if newNetPaidCents >= toCents(totalAmt) {
		nextStatus = "paid"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE receivables
		SET paid_amount = $1,
		    status = $2,
		    updated_at = NOW()
		WHERE id = $3 AND tenant_id = $4
	`, Round2(newPaid), nextStatus, receivableID, tenantID); err != nil {
		return nil, fmt.Errorf("update receivable: %w", err)
	}

	return &PaymentTransactionDTO{
		ID:           txID,
		ReceivableID: receivableID,
		CustomerID:   customerID,
		CustomerName: custName,
		TxType:       "collection",
		TotalAmount:  Round2(payTotal),
		Note:         note,
		CreatedAt:    createdAt,
		Splits:       splitDTOs,
	}, nil
}


func mathMaxZero(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}
