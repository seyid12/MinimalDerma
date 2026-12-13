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
			INSERT INTO receivables (tenant_id, customer_id, appointment_id, description, total_amount, paid_amount, status)
			VALUES ($1, $2, $3, $4, $5, 0, 'open')
			RETURNING id
		`, tenantID, in.CustomerID, in.AppointmentID, in.Description, Round2(in.TotalAmount)).Scan(&receivableID); err != nil {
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

// PreviewPackageSettlement computes the refund or remaining offset balance if a package
// is cancelled right now (used_sessions * unit_list_price_snapshot vs net_paid_amount).
func (s *Service) PreviewPackageSettlement(ctx context.Context, tenantID, packageID uuid.UUID, overrideUnitPrice *float64) (*SettlementPreview, error) {
	var preview SettlementPreview
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			custID        uuid.UUID
			custName      string
			svcName       string
			subType       string
			bundleID      *uuid.UUID
			pkgStatus     string
			totalSess     int
			remSess       int
			pkgPrice      float64
			unitListPrice float64
		)
		err := tx.QueryRow(ctx, `
			SELECT p.customer_id, c.full_name, s.name, COALESCE(p.sub_type, ''), p.bundle_id, p.status,
			       p.total_sessions, p.remaining_sessions,
			       p.package_price::float8,
			       CASE WHEN p.unit_list_price_snapshot > 0 THEN p.unit_list_price_snapshot::float8 ELSE s.price::float8 END
			FROM packages p
			JOIN customers c ON c.id = p.customer_id
			JOIN services s ON s.id = p.service_id
			WHERE p.id = $1 AND p.tenant_id = $2
		`, packageID, tenantID).Scan(
			&custID, &custName, &svcName, &subType, &bundleID, &pkgStatus,
			&totalSess, &remSess, &pkgPrice, &unitListPrice,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: package not found", ErrNotFound)
		}
		if err != nil {
			return err
		}

		if overrideUnitPrice != nil && *overrideUnitPrice >= 0 {
			unitListPrice = *overrideUnitPrice
		} else if unitListPrice <= 0 && totalSess > 0 && pkgPrice > 0 {
			unitListPrice = Round2(pkgPrice / float64(totalSess))
		}

		var (
			recID     *uuid.UUID
			netPaid   float64
			recTotal  float64
			recPaid   float64
			recRefund float64
		)
		var scannedRecID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT id, total_amount::float8, paid_amount::float8, refunded_amount::float8
			FROM receivables
			WHERE tenant_id = $1 AND status <> 'cancelled'
			  AND (package_id = $2 OR ($3::uuid IS NOT NULL AND bundle_id = $3::uuid))
			ORDER BY created_at DESC
			LIMIT 1
		`, tenantID, packageID, bundleID).Scan(&scannedRecID, &recTotal, &recPaid, &recRefund)
		if err == nil {
			recID = &scannedRecID
			netPaid = fromCents(toCents(recPaid) - toCents(recRefund))
			if bundleID == nil && pkgPrice == 0 {
				pkgPrice = recTotal
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		if bundleID != nil {
			var activeSiblings int
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*)::int
				FROM packages
				WHERE tenant_id = $1 AND bundle_id = $2 AND id <> $3 AND status IN ('active', 'frozen')
			`, tenantID, *bundleID, packageID).Scan(&activeSiblings); err != nil {
				return err
			}
			oldTotal := recTotal
			if oldTotal == 0 {
				oldTotal = pkgPrice
			}
			preview = CalculateBundleItemSettlement(totalSess, remSess, unitListPrice, pkgPrice, oldTotal, netPaid, activeSiblings)
			preview.BundleID = bundleID
		} else {
			preview = CalculatePackageSettlement(totalSess, remSess, unitListPrice, pkgPrice, netPaid)
		}
		displaySvc := svcName
		if strings.TrimSpace(subType) != "" {
			displaySvc = svcName + " — " + strings.TrimSpace(subType)
		}
		preview.PackageID = packageID
		preview.ReceivableID = recID
		preview.CustomerID = custID
		preview.CustomerName = custName
		preview.ServiceName = displaySvc
		preview.PackageStatus = pkgStatus
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &preview, nil
}

// SettleCancelPackage cancels an active/frozen package (standalone OR a single item inside a multi-service bundle),
// zeroes remaining sessions, adjusts or cancels unpaid installments, and records refund or final offset balance.
func (s *Service) SettleCancelPackage(ctx context.Context, tenantID, actorUserID, packageID uuid.UUID, in SettleCancelPackageInput) (*SettlementPreview, error) {
	if in.IssueRefundNow && in.RefundMethod != "" && !in.RefundMethod.IsValid() {
		return nil, fmt.Errorf("%w: invalid refund_method", ErrValidation)
	}

	var preview SettlementPreview
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			custID        uuid.UUID
			custName      string
			svcName       string
			subType       string
			bundleID      *uuid.UUID
			pkgStatus     string
			totalSess     int
			remSess       int
			pkgPrice      float64
			unitListPrice float64
		)
		err := tx.QueryRow(ctx, `
			SELECT p.customer_id, c.full_name, s.name, COALESCE(p.sub_type, ''), p.bundle_id, p.status,
			       p.total_sessions, p.remaining_sessions,
			       p.package_price::float8,
			       CASE WHEN p.unit_list_price_snapshot > 0 THEN p.unit_list_price_snapshot::float8 ELSE s.price::float8 END
			FROM packages p
			JOIN customers c ON c.id = p.customer_id
			JOIN services s ON s.id = p.service_id
			WHERE p.id = $1 AND p.tenant_id = $2
			FOR UPDATE OF p
		`, packageID, tenantID).Scan(
			&custID, &custName, &svcName, &subType, &bundleID, &pkgStatus,
			&totalSess, &remSess, &pkgPrice, &unitListPrice,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: package not found", ErrNotFound)
		}
		if err != nil {
			return err
		}
		if pkgStatus == "cancelled_settled" {
			return ErrAlreadySettled
		}
		if in.OverrideUnitListPrice != nil && *in.OverrideUnitListPrice >= 0 {
			unitListPrice = *in.OverrideUnitListPrice
		} else if unitListPrice <= 0 && totalSess > 0 && pkgPrice > 0 {
			unitListPrice = Round2(pkgPrice / float64(totalSess))
		}

		var (
			recID        *uuid.UUID
			recPkgID     *uuid.UUID
			recTotal     float64
			recPaid      float64
			recRefund    float64
		)
		var scannedRecID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT id, package_id, total_amount::float8, paid_amount::float8, refunded_amount::float8
			FROM receivables
			WHERE tenant_id = $1 AND status <> 'cancelled'
			  AND (package_id = $2 OR ($3::uuid IS NOT NULL AND bundle_id = $3::uuid))
			ORDER BY created_at DESC
			LIMIT 1
			FOR UPDATE
		`, tenantID, packageID, bundleID).Scan(&scannedRecID, &recPkgID, &recTotal, &recPaid, &recRefund)
		if err == nil {
			recID = &scannedRecID
			if bundleID == nil && pkgPrice == 0 {
				pkgPrice = recTotal
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		netPaid := fromCents(toCents(recPaid) - toCents(recRefund))
		var activeSiblings int
		var firstSiblingID *uuid.UUID
		if bundleID != nil {
			sibRows, sErr := tx.Query(ctx, `
				SELECT id
				FROM packages
				WHERE tenant_id = $1 AND bundle_id = $2 AND id <> $3 AND status IN ('active', 'frozen')
				ORDER BY created_at ASC
			`, tenantID, *bundleID, packageID)
			if sErr != nil {
				return sErr
			}
			for sibRows.Next() {
				var sid uuid.UUID
				if scErr := sibRows.Scan(&sid); scErr != nil {
					sibRows.Close()
					return scErr
				}
				if firstSiblingID == nil {
					idCopy := sid
					firstSiblingID = &idCopy
				}
				activeSiblings++
			}
			sibRows.Close()
			if err := sibRows.Err(); err != nil {
				return err
			}

			oldTotal := recTotal
			if oldTotal == 0 {
				oldTotal = pkgPrice
			}
			preview = CalculateBundleItemSettlement(totalSess, remSess, unitListPrice, pkgPrice, oldTotal, netPaid, activeSiblings)
			preview.BundleID = bundleID
		} else {
			preview = CalculatePackageSettlement(totalSess, remSess, unitListPrice, pkgPrice, netPaid)
		}

		displaySvc := svcName
		if strings.TrimSpace(subType) != "" {
			displaySvc = svcName + " — " + strings.TrimSpace(subType)
		}
		preview.PackageID = packageID
		preview.ReceivableID = recID
		preview.CustomerID = custID
		preview.CustomerName = custName
		preview.ServiceName = displaySvc
		preview.PackageStatus = "cancelled_settled"

		// 1. Mark package cancelled_settled and close remaining sessions.
		if _, err := tx.Exec(ctx, `
			UPDATE packages
			SET status = 'cancelled_settled',
			    remaining_sessions = 0
			WHERE id = $1 AND tenant_id = $2
		`, packageID, tenantID); err != nil {
			return fmt.Errorf("close package: %w", err)
		}

		// If receivable's primary package_id pointed to this cancelled item and active siblings remain, repoint it.
		if recID != nil && firstSiblingID != nil && recPkgID != nil && *recPkgID == packageID {
			if _, err := tx.Exec(ctx, `
				UPDATE receivables SET package_id = $1, updated_at = NOW()
				WHERE id = $2 AND tenant_id = $3
			`, *firstSiblingID, *recID, tenantID); err != nil {
				return err
			}
		}

		targetRecTotal := preview.ChargeableAmount
		if preview.IsBundleItem {
			targetRecTotal = preview.BundleNewTotal
		}

		// If no receivable existed yet and customer owes balance for used sessions, create one.
		if recID == nil && targetRecTotal > 0 {
			var newRecID uuid.UUID
			desc := fmt.Sprintf("%s — Paket İptal Mahsubu (%d kullanılan seans)", displaySvc, preview.UsedSessions)
			if err := tx.QueryRow(ctx, `
				INSERT INTO receivables (tenant_id, customer_id, package_id, bundle_id, description, total_amount, paid_amount, status)
				VALUES ($1, $2, $3, $4, $5, $6, 0, 'open')
				RETURNING id
			`, tenantID, custID, packageID, bundleID, desc, Round2(targetRecTotal)).Scan(&newRecID); err != nil {
				return err
			}
			recID = &newRecID
			preview.ReceivableID = recID
		}

		if recID == nil {
			return nil
		}

		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = fmt.Sprintf("Paket iptal mahsuplaşması — %s (%d/%d seans kullanıldı, liste fiyatı: %.2f TL)", displaySvc, preview.UsedSessions, preview.TotalSessions, preview.UnitListPrice)
		}

		var actorPtr *uuid.UUID
		if actorUserID != uuid.Nil {
			actorPtr = &actorUserID
		}

		// 2. Apply settlement financial outcome.
		switch preview.SettlementType {
		case "rebalance":
			// Partial cancellation inside a multi-service bundle with remaining active services & open balance.
			if err := applyOpenInstallmentsRebalanceTx(ctx, tx, tenantID, *recID, Round2(targetRecTotal), Round2(netPaid)); err != nil {
				return err
			}
			nextStatus := "open"
			if netPaid > 0.001 {
				nextStatus = "partial"
			}
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    status = $2,
				    updated_at = NOW()
				WHERE id = $3 AND tenant_id = $4
			`, Round2(targetRecTotal), nextStatus, *recID, tenantID); err != nil {
				return err
			}

		case "refund":
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET status = 'cancelled'
				WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
			`, *recID, tenantID); err != nil {
				return err
			}
			refundAmt := preview.RefundDueToCustomer
			newRefunded := recRefund
			nextRecStatus := "settled"
			if activeSiblings > 0 {
				nextRecStatus = "paid"
			}

			if in.IssueRefundNow {
				method := in.RefundMethod
				if method == "" {
					method = MethodCash
				}
				var refundTxID uuid.UUID
				if err := tx.QueryRow(ctx, `
					INSERT INTO payment_transactions (tenant_id, receivable_id, customer_id, tx_type, total_amount, note, created_by)
					VALUES ($1, $2, $3, 'refund', $4, $5, $6)
					RETURNING id
				`, tenantID, *recID, custID, Round2(refundAmt), note, actorPtr).Scan(&refundTxID); err != nil {
					return fmt.Errorf("insert refund tx: %w", err)
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
					VALUES ($1, $2, $3, $4, 'paket-iptal-iade')
				`, tenantID, refundTxID, string(method), Round2(refundAmt)); err != nil {
					return fmt.Errorf("insert refund split: %w", err)
				}
				newRefunded = fromCents(toCents(recRefund) + toCents(refundAmt))
			}

			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    refunded_amount = $2,
				    status = $3,
				    updated_at = NOW()
				WHERE id = $4 AND tenant_id = $5
			`, Round2(targetRecTotal), Round2(newRefunded), nextRecStatus, *recID, tenantID); err != nil {
				return err
			}

		case "balance_due":
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET status = 'cancelled'
				WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
			`, *recID, tenantID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    status = CASE WHEN (paid_amount - refunded_amount) >= $1 THEN 'paid' ELSE 'partial' END,
				    updated_at = NOW()
				WHERE id = $2 AND tenant_id = $3
			`, Round2(targetRecTotal), *recID, tenantID); err != nil {
				return err
			}

			var maxInstNo int
			_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(installment_no), 0) FROM installments WHERE receivable_id = $1`, *recID).Scan(&maxInstNo)
			if _, err := tx.Exec(ctx, `
				INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
				VALUES ($1, $2, $3, CURRENT_DATE, $4, 0, 'pending')
			`, tenantID, *recID, maxInstNo+1, Round2(preview.BalanceDueFromCustomer)); err != nil {
				return err
			}

			if len(in.BalanceSplits) > 0 {
				if _, err := s.recordCollectionTx(ctx, tx, tenantID, actorUserID, *recID, in.BalanceSplits, note); err != nil {
					return err
				}
			}

		default: // "even"
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET status = 'cancelled'
				WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
			`, *recID, tenantID); err != nil {
				return err
			}
			nextRecStatus := "settled"
			if activeSiblings > 0 {
				nextRecStatus = "paid"
			}
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    status = $2,
				    updated_at = NOW()
				WHERE id = $3 AND tenant_id = $4
			`, Round2(targetRecTotal), nextRecStatus, *recID, tenantID); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return &preview, nil
}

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

// UpdateInstallmentInput edits a single installment's due date and/or amount.
type UpdateInstallmentInput struct {
	DueDate *string  `json:"due_date,omitempty"` // YYYY-MM-DD
	Amount  *float64 `json:"amount,omitempty"`
}

// UpdateInstallment edits an installment's due date and/or amount and recalculates its parent receivable.
func (s *Service) UpdateInstallment(ctx context.Context, tenantID, installmentID uuid.UUID, in UpdateInstallmentInput) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			receivableID uuid.UUID
			curDue       string
			curAmt       float64
			curPaid      float64
			curStatus    string
		)
		if err := tx.QueryRow(ctx, `
			SELECT receivable_id, to_char(due_date, 'YYYY-MM-DD'), amount::float8, paid_amount::float8, status
			FROM installments
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, installmentID, tenantID).Scan(&receivableID, &curDue, &curAmt, &curPaid, &curStatus); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: taksit bulunamadı", ErrNotFound)
			}
			return err
		}
		if curStatus == "cancelled" {
			return fmt.Errorf("%w: iptal edilmiş taksit düzenlenemez", ErrValidation)
		}

		newDue := curDue
		if in.DueDate != nil && strings.TrimSpace(*in.DueDate) != "" {
			parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*in.DueDate))
			if err != nil {
				return fmt.Errorf("%w: vade tarihi YYYY-MM-DD formatında olmalıdır", ErrValidation)
			}
			newDue = parsed.Format("2006-01-02")
		}

		newAmt := curAmt
		if in.Amount != nil {
			if *in.Amount <= 0 {
				return fmt.Errorf("%w: taksit tutarı 0'dan büyük olmalıdır", ErrValidation)
			}
			if Round2(*in.Amount) < Round2(curPaid)-0.001 {
				return fmt.Errorf("%w: taksit tutarı daha önce ödenen tutardan (%.2f ₺) küçük olamaz", ErrValidation, curPaid)
			}
			newAmt = Round2(*in.Amount)
		}

		newInstStatus := "pending"
		if curPaid >= newAmt-0.001 {
			newInstStatus = "paid"
		} else if curPaid > 0 {
			newInstStatus = "partial"
		}

		if _, err := tx.Exec(ctx, `
			UPDATE installments
			SET due_date = $1::date, amount = $2, status = $3
			WHERE id = $4 AND tenant_id = $5
		`, newDue, newAmt, newInstStatus, installmentID, tenantID); err != nil {
			return err
		}

		delta := Round2(newAmt - curAmt)
		if delta != 0 {
			var recTotal, recPaid, recRef float64
			if err := tx.QueryRow(ctx, `
				SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8
				FROM receivables
				WHERE id = $1 AND tenant_id = $2
				FOR UPDATE
			`, receivableID, tenantID).Scan(&recTotal, &recPaid, &recRef); err != nil {
				return err
			}
			newRecTotal := Round2(mathMaxZero(recTotal + delta))
			netPaid := Round2(mathMaxZero(recPaid - recRef))
			recStatus := "open"
			if newRecTotal <= 0.001 || netPaid >= newRecTotal-0.001 {
				recStatus = "paid"
			} else if netPaid > 0 {
				recStatus = "partial"
			}
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1, status = $2, updated_at = NOW()
				WHERE id = $3 AND tenant_id = $4
			`, newRecTotal, recStatus, receivableID, tenantID); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteInstallment removes a single installment and recalculates (or removes) its parent receivable.
func (s *Service) DeleteInstallment(ctx context.Context, tenantID, installmentID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var (
			receivableID uuid.UUID
			instAmt      float64
			instPaid     float64
		)
		if err := tx.QueryRow(ctx, `
			SELECT receivable_id, amount::float8, paid_amount::float8
			FROM installments
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, installmentID, tenantID).Scan(&receivableID, &instAmt, &instPaid); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: taksit bulunamadı", ErrNotFound)
			}
			return err
		}

		var (
			recTotal    float64
			recPaid     float64
			recRefunded float64
		)
		if err := tx.QueryRow(ctx, `
			SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8
			FROM receivables
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, receivableID, tenantID).Scan(&recTotal, &recPaid, &recRefunded); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE id = $1 AND tenant_id = $2`, installmentID, tenantID); err != nil {
			return err
		}

		var remainingCount int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)::int FROM installments WHERE receivable_id = $1 AND tenant_id = $2
		`, receivableID, tenantID).Scan(&remainingCount); err != nil {
			return err
		}

		newTotal := Round2(mathMaxZero(recTotal - instAmt))
		newPaid := Round2(mathMaxZero(recPaid - instPaid))
		if newPaid > newTotal {
			newPaid = newTotal
		}

		if remainingCount == 0 && newTotal <= 0.001 {
			if _, err := tx.Exec(ctx, `DELETE FROM payment_transactions WHERE receivable_id = $1 AND tenant_id = $2`, receivableID, tenantID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM receivables WHERE id = $1 AND tenant_id = $2`, receivableID, tenantID)
			return err
		}

		netPaid := Round2(mathMaxZero(newPaid - recRefunded))
		newStatus := "open"
		if remainingCount == 0 && netPaid >= newTotal-0.001 {
			newStatus = "paid"
		} else if newTotal > 0 && netPaid >= newTotal-0.001 {
			newStatus = "paid"
		} else if netPaid > 0 {
			newStatus = "partial"
		}

		_, err := tx.Exec(ctx, `
			UPDATE receivables
			SET total_amount = $1,
			    paid_amount = $2,
			    status = $3,
			    updated_at = NOW()
			WHERE id = $4 AND tenant_id = $5
		`, newTotal, newPaid, newStatus, receivableID, tenantID)
		return err
	})
}

// DeleteReceivable removes a receivable along with all its installments and linked payment transactions.
func (s *Service) DeleteReceivable(ctx context.Context, tenantID, receivableID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			DELETE FROM payment_transactions
			WHERE receivable_id = $1 AND tenant_id = $2
		`, receivableID, tenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM receivables
			WHERE id = $1 AND tenant_id = $2
		`, receivableID, tenantID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: alacak kaydı bulunamadı", ErrNotFound)
		}
		return nil
	})
}

func upsertReceiptTx(ctx context.Context, tx pgx.Tx, tenantID, txID uuid.UUID, fileName, mimeType, dataURL string) error {
	cleanName := SanitizeReceiptFileName(fileName, mimeType)
	_, err := tx.Exec(ctx, `
		INSERT INTO payment_receipts (tenant_id, transaction_id, file_name, mime_type, data_url, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (transaction_id) DO UPDATE
		SET file_name = EXCLUDED.file_name,
		    mime_type = EXCLUDED.mime_type,
		    data_url  = EXCLUDED.data_url,
		    updated_at = NOW()
	`, tenantID, txID, cleanName, mimeType, strings.TrimSpace(dataURL))
	return err
}

// GetPaymentReceipt fetches an attached bank transfer receipt for a payment transaction.
func (s *Service) GetPaymentReceipt(ctx context.Context, tenantID, txID uuid.UUID) (*PaymentReceiptDTO, error) {
	var out PaymentReceiptDTO
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT transaction_id, file_name, mime_type, data_url, created_at
			FROM payment_receipts
			WHERE transaction_id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&out.TransactionID, &out.FileName, &out.MimeType, &out.DataURL, &out.CreatedAt)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: bu ödemeye ekli dekont bulunamadı", ErrNotFound)
		}
		return nil, err
	}
	return &out, nil
}

// UpsertPaymentReceipt attaches or replaces a bank receipt on an existing payment transaction.
func (s *Service) UpsertPaymentReceipt(ctx context.Context, tenantID, txID uuid.UUID, in UploadReceiptInput) (*PaymentReceiptDTO, error) {
	mimeType, err := ValidateReceiptDataURL(in.DataURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrValidation, err.Error())
	}
	if mimeType == "" {
		return nil, fmt.Errorf("%w: dekont dosyası zorunludur", ErrValidation)
	}
	cleanName := SanitizeReceiptFileName(in.FileName, mimeType)

	var out PaymentReceiptDTO
	err = s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM payment_transactions WHERE id = $1 AND tenant_id = $2)
		`, txID, tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: ödeme kaydı bulunamadı", ErrNotFound)
		}
		if err := upsertReceiptTx(ctx, tx, tenantID, txID, cleanName, mimeType, in.DataURL); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			SELECT transaction_id, file_name, mime_type, data_url, created_at
			FROM payment_receipts
			WHERE transaction_id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&out.TransactionID, &out.FileName, &out.MimeType, &out.DataURL, &out.CreatedAt)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeletePaymentReceipt removes an attached bank receipt from a payment transaction.
func (s *Service) DeletePaymentReceipt(ctx context.Context, tenantID, txID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			DELETE FROM payment_receipts
			WHERE transaction_id = $1 AND tenant_id = $2
		`, txID, tenantID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: dekont bulunamadı", ErrNotFound)
		}
		return nil
	})
}

// DeletePayment completely reverses and deletes a mistaken payment (or mistaken refund)
// transaction, rolling back installment paid_amounts and recomputing receivable status.
func (s *Service) DeletePayment(ctx context.Context, tenantID, txID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		// Step 1: Resolve parent receivable_id without FOR UPDATE (payment_transactions has UPDATE revoked for salon_app).
		var recID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT receivable_id
			FROM payment_transactions
			WHERE id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&recID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: ödeme kaydı bulunamadı", ErrNotFound)
			}
			return err
		}

		// Step 2: Lock parent receivable FOR UPDATE to serialize all concurrent ledger mutations.
		var (
			recTotal    float64
			recPaid     float64
			recRefunded float64
			recStatus   string
		)
		if err := tx.QueryRow(ctx, `
			SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8, status
			FROM receivables
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, recID, tenantID).Scan(&recTotal, &recPaid, &recRefunded, &recStatus); err != nil {
			return err
		}

		// Step 3: Re-verify the transaction row still exists under the receivable lock.
		var (
			txType string
			txAmt  float64
		)
		if err := tx.QueryRow(ctx, `
			SELECT tx_type, total_amount::float8
			FROM payment_transactions
			WHERE id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&txType, &txAmt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: ödeme kaydı bulunamadı", ErrNotFound)
			}
			return err
		}

		if txType == "collection" {
			newPaidCents := toCents(recPaid) - toCents(txAmt)
			if newPaidCents < toCents(recRefunded) {
				return fmt.Errorf("%w: bu alacağa ait iade kaydı bulunduğu için önce iade kaydını geri almalısınız", ErrValidation)
			}

			// Roll back installment allocations LIFO (latest paid installments first).
			instRows, err := tx.Query(ctx, `
				SELECT id, installment_no, amount::float8, paid_amount::float8, status
				FROM installments
				WHERE receivable_id = $1 AND tenant_id = $2 AND paid_amount > 0
				ORDER BY due_date DESC, installment_no DESC
				FOR UPDATE
			`, recID, tenantID)
			if err != nil {
				return err
			}
			var paidInsts []Installment
			for instRows.Next() {
				var it Installment
				if err := instRows.Scan(&it.ID, &it.InstallmentNo, &it.Amount, &it.PaidAmount, &it.Status); err != nil {
					instRows.Close()
					return err
				}
				paidInsts = append(paidInsts, it)
			}
			instRows.Close()
			if err := instRows.Err(); err != nil {
				return err
			}

			for _, a := range RollbackPaymentFromInstallments(txAmt, paidInsts) {
				if _, err := tx.Exec(ctx, `
					UPDATE installments
					SET paid_amount = $1,
					    status = $2,
					    paid_at = CASE WHEN $2 = 'paid' THEN paid_at ELSE NULL END
					WHERE id = $3 AND tenant_id = $4
				`, a.NewPaidAmount, a.NewStatus, a.InstallmentID, tenantID); err != nil {
					return err
				}
			}

			if _, err := tx.Exec(ctx, `DELETE FROM payment_transactions WHERE id = $1 AND tenant_id = $2`, txID, tenantID); err != nil {
				return err
			}

			newPaid := fromCents(newPaidCents)
			netPaidCents := newPaidCents - toCents(recRefunded)
			nextStatus := recStatus
			if recStatus != "cancelled" {
				if netPaidCents >= toCents(recTotal) && toCents(recTotal) > 0 {
					nextStatus = "paid"
				} else if netPaidCents > 0 {
					nextStatus = "partial"
				} else {
					nextStatus = "open"
				}
			}
			_, err = tx.Exec(ctx, `
				UPDATE receivables
				SET paid_amount = $1, status = $2, updated_at = NOW()
				WHERE id = $3 AND tenant_id = $4
			`, newPaid, nextStatus, recID, tenantID)
			return err
		}

		// Undoing a 'refund' transaction: decrease refunded_amount and re-allocate FIFO to open installments.
		newRefundCents := toCents(recRefunded) - toCents(txAmt)
		if newRefundCents < 0 {
			newRefundCents = 0
		}

		instRows, err := tx.Query(ctx, `
			SELECT id, installment_no, amount::float8, paid_amount::float8, status
			FROM installments
			WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
			ORDER BY due_date ASC, installment_no ASC
			FOR UPDATE
		`, recID, tenantID)
		if err != nil {
			return err
		}
		var openInsts []Installment
		for instRows.Next() {
			var it Installment
			if err := instRows.Scan(&it.ID, &it.InstallmentNo, &it.Amount, &it.PaidAmount, &it.Status); err != nil {
				instRows.Close()
				return err
			}
			openInsts = append(openInsts, it)
		}
		instRows.Close()
		if err := instRows.Err(); err != nil {
			return err
		}

		for _, a := range AllocatePaymentToInstallments(txAmt, openInsts) {
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET paid_amount = $1,
				    status = $2,
				    paid_at = CASE WHEN $2 = 'paid' THEN NOW() ELSE paid_at END
				WHERE id = $3 AND tenant_id = $4
			`, a.NewPaidAmount, a.NewStatus, a.InstallmentID, tenantID); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `DELETE FROM payment_transactions WHERE id = $1 AND tenant_id = $2`, txID, tenantID); err != nil {
			return err
		}

		newRefunded := fromCents(newRefundCents)
		netPaidCents := toCents(recPaid) - newRefundCents
		nextStatus := recStatus
		if recStatus != "cancelled" {
			if netPaidCents >= toCents(recTotal) && toCents(recTotal) > 0 {
				nextStatus = "paid"
			} else if netPaidCents > 0 {
				nextStatus = "partial"
			} else {
				nextStatus = "open"
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE receivables
			SET refunded_amount = $1, status = $2, updated_at = NOW()
			WHERE id = $3 AND tenant_id = $4
		`, newRefunded, nextStatus, recID, tenantID)
		return err
	})
}

// RefundPayment records an official partial or full refund against a collection transaction,
// increases receivables.refunded_amount, and re-opens the corresponding installment amount LIFO.
func (s *Service) RefundPayment(ctx context.Context, tenantID, actorUserID, txID uuid.UUID, in RefundPaymentInput) (*PaymentTransactionDTO, error) {
	if in.Amount <= 0 {
		return nil, fmt.Errorf("%w: iade tutarı 0'dan büyük olmalıdır", ErrValidation)
	}
	method := in.Method
	if method == "" {
		method = MethodCash
	}
	if !method.IsValid() {
		return nil, fmt.Errorf("%w: geçersiz iade yöntemi", ErrValidation)
	}

	var out PaymentTransactionDTO
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		// Step 1: Resolve parent receivable_id without FOR UPDATE (payment_transactions has UPDATE revoked for salon_app).
		var recID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT receivable_id
			FROM payment_transactions
			WHERE id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&recID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: ödeme kaydı bulunamadı", ErrNotFound)
			}
			return err
		}

		// Step 2: Lock parent receivable FOR UPDATE to serialize concurrent refunds/payments.
		var (
			recTotal    float64
			recPaid     float64
			recRefunded float64
			recStatus   string
		)
		if err := tx.QueryRow(ctx, `
			SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8, status
			FROM receivables
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, recID, tenantID).Scan(&recTotal, &recPaid, &recRefunded, &recStatus); err != nil {
			return err
		}

		// Step 3: Re-read collection transaction under the receivable lock.
		var (
			customerID uuid.UUID
			txType     string
			origAmt    float64
		)
		if err := tx.QueryRow(ctx, `
			SELECT customer_id, tx_type, total_amount::float8
			FROM payment_transactions
			WHERE id = $1 AND tenant_id = $2
		`, txID, tenantID).Scan(&customerID, &txType, &origAmt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: ödeme kaydı bulunamadı", ErrNotFound)
			}
			return err
		}
		if txType != "collection" {
			return fmt.Errorf("%w: yalnızca tahsilat kayıtlarına iade yapılabilir", ErrValidation)
		}

		netPaidCents := toCents(recPaid) - toCents(recRefunded)
		reqCents := toCents(in.Amount)
		maxCents := toCents(origAmt)
		if netPaidCents < maxCents {
			maxCents = netPaidCents
		}
		if maxCents <= 0 {
			return fmt.Errorf("%w: bu ödeme için iade edilebilir tutar kalmadı", ErrValidation)
		}
		if reqCents > maxCents {
			return fmt.Errorf("%w: iade tutarı en fazla %.2f ₺ olabilir", ErrValidation, fromCents(maxCents))
		}

		refundAmt := fromCents(reqCents)
		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = "Ödeme iadesi"
		}
		var actorPtr *uuid.UUID
		if actorUserID != uuid.Nil {
			actorPtr = &actorUserID
		}

		var refundTxID uuid.UUID
		var createdAt time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO payment_transactions (tenant_id, receivable_id, customer_id, tx_type, total_amount, note, created_by)
			VALUES ($1, $2, $3, 'refund', $4, $5, $6)
			RETURNING id, created_at
		`, tenantID, recID, customerID, refundAmt, note, actorPtr).Scan(&refundTxID, &createdAt); err != nil {
			return fmt.Errorf("insert refund transaction: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
			VALUES ($1, $2, $3, $4, '')
		`, tenantID, refundTxID, string(method), refundAmt); err != nil {
			return fmt.Errorf("insert refund split: %w", err)
		}

		// Roll back paid_amount LIFO across installments so refunded balance re-opens accurately.
		instRows, err := tx.Query(ctx, `
			SELECT id, installment_no, amount::float8, paid_amount::float8, status
			FROM installments
			WHERE receivable_id = $1 AND tenant_id = $2 AND paid_amount > 0
			ORDER BY due_date DESC, installment_no DESC
			FOR UPDATE
		`, recID, tenantID)
		if err != nil {
			return err
		}
		var paidInsts []Installment
		for instRows.Next() {
			var it Installment
			if err := instRows.Scan(&it.ID, &it.InstallmentNo, &it.Amount, &it.PaidAmount, &it.Status); err != nil {
				instRows.Close()
				return err
			}
			paidInsts = append(paidInsts, it)
		}
		instRows.Close()
		if err := instRows.Err(); err != nil {
			return err
		}

		for _, a := range RollbackPaymentFromInstallments(refundAmt, paidInsts) {
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET paid_amount = $1,
				    status = $2,
				    paid_at = CASE WHEN $2 = 'paid' THEN paid_at ELSE NULL END
				WHERE id = $3 AND tenant_id = $4
			`, a.NewPaidAmount, a.NewStatus, a.InstallmentID, tenantID); err != nil {
				return err
			}
		}

		newRefunded := fromCents(toCents(recRefunded) + reqCents)
		newNetPaidCents := netPaidCents - reqCents
		nextStatus := recStatus
		if recStatus != "cancelled" {
			if newNetPaidCents >= toCents(recTotal) && toCents(recTotal) > 0 {
				nextStatus = "paid"
			} else if newNetPaidCents > 0 {
				nextStatus = "partial"
			} else {
				nextStatus = "open"
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE receivables
			SET refunded_amount = $1, status = $2, updated_at = NOW()
			WHERE id = $3 AND tenant_id = $4
		`, newRefunded, nextStatus, recID, tenantID); err != nil {
			return err
		}

		out = PaymentTransactionDTO{
			ID:           refundTxID,
			ReceivableID: recID,
			CustomerID:   customerID,
			TxType:       "refund",
			TotalAmount:  refundAmt,
			Note:         note,
			CreatedAt:    createdAt,
			Splits:       []PaymentSplitDTO{{Method: method, Amount: refundAmt}},
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func mathMaxZero(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}
