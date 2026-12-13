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

type bundlePkgRow struct {
	id            uuid.UUID
	customerID    uuid.UUID
	customerName  string
	serviceName   string
	subType       string
	status        string
	totalSessions int
	remSessions   int
	pkgPrice      float64
	unitListPrice float64
}

func loadBundleSettlementContextTx(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, bundleID uuid.UUID,
	forUpdate bool,
) (pkgs []bundlePkgRow, recID *uuid.UUID, recTotal, recPaid, recRefund, productsTotal float64, err error) {
	lockClause := ""
	if forUpdate {
		lockClause = " FOR UPDATE OF p"
	}
	rows, err := tx.Query(ctx, `
		SELECT p.id, p.customer_id, c.full_name, s.name, COALESCE(p.sub_type, ''), p.status,
		       p.total_sessions, p.remaining_sessions,
		       p.package_price::float8,
		       CASE WHEN p.unit_list_price_snapshot > 0 THEN p.unit_list_price_snapshot::float8 ELSE s.price::float8 END
		FROM packages p
		JOIN customers c ON c.id = p.customer_id
		JOIN services s ON s.id = p.service_id
		WHERE p.bundle_id = $1 AND p.tenant_id = $2
		  AND p.status IN ('active', 'frozen')
		ORDER BY p.created_at ASC, p.id ASC`+lockClause, bundleID, tenantID)
	if err != nil {
		return nil, nil, 0, 0, 0, 0, err
	}
	for rows.Next() {
		var r bundlePkgRow
		if scanErr := rows.Scan(
			&r.id, &r.customerID, &r.customerName, &r.serviceName, &r.subType, &r.status,
			&r.totalSessions, &r.remSessions, &r.pkgPrice, &r.unitListPrice,
		); scanErr != nil {
			rows.Close()
			return nil, nil, 0, 0, 0, 0, scanErr
		}
		pkgs = append(pkgs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, 0, 0, 0, 0, err
	}
	if len(pkgs) == 0 {
		return nil, nil, 0, 0, 0, 0, fmt.Errorf("%w: iptal edilebilecek aktif paket kalemi bulunamadı", ErrNotFound)
	}

	pkgIDs := make([]uuid.UUID, len(pkgs))
	for i := range pkgs {
		pkgIDs[i] = pkgs[i].id
	}

	recLock := ""
	if forUpdate {
		recLock = " FOR UPDATE"
	}
	var scannedRecID uuid.UUID
	var rawProds []byte
	recErr := tx.QueryRow(ctx, `
		SELECT id, total_amount::float8, paid_amount::float8, refunded_amount::float8, COALESCE(product_items, '[]'::jsonb)
		FROM receivables
		WHERE tenant_id = $1 AND status <> 'cancelled'
		  AND (bundle_id = $2 OR package_id = ANY($3))
		ORDER BY created_at DESC
		LIMIT 1`+recLock, tenantID, bundleID, pkgIDs).Scan(&scannedRecID, &recTotal, &recPaid, &recRefund, &rawProds)
	if recErr == nil {
		recID = &scannedRecID
		_, productsTotal = NormalizeProductItems(UnmarshalProductItems(rawProds))
	} else if !errors.Is(recErr, pgx.ErrNoRows) {
		return nil, nil, 0, 0, 0, 0, recErr
	}
	return pkgs, recID, recTotal, recPaid, recRefund, productsTotal, nil
}

func buildBundleSettlementPreview(
	bundleID uuid.UUID,
	pkgs []bundlePkgRow,
	recID *uuid.UUID,
	recTotal, recPaid, recRefund, productsTotal float64,
	overrides map[uuid.UUID]float64,
	includeProducts bool,
) BundleSettlementPreview {
	items := make([]BundleSettlementItemPreview, 0, len(pkgs))
	var activePkgSumCents int64
	var itemsChargeableCents int64

	for _, p := range pkgs {
		unitPrice := p.unitListPrice
		if ov, ok := overrides[p.id]; ok && ov >= 0 {
			unitPrice = ov
		} else if unitPrice <= 0 && p.totalSessions > 0 && p.pkgPrice > 0 {
			unitPrice = Round2(p.pkgPrice / float64(p.totalSessions))
		}
		used := p.totalSessions - p.remSessions
		if used < 0 {
			used = 0
		}
		rawUsedCents := int64(used) * toCents(unitPrice)
		pkgCents := toCents(p.pkgPrice)
		chargeableCents := rawUsedCents
		if pkgCents > 0 && chargeableCents > pkgCents {
			chargeableCents = pkgCents
		}
		activePkgSumCents += pkgCents
		itemsChargeableCents += chargeableCents

		items = append(items, BundleSettlementItemPreview{
			PackageID:         p.id,
			ServiceName:       p.serviceName,
			SubType:           p.subType,
			PackageStatus:     p.status,
			TotalSessions:     p.totalSessions,
			UsedSessions:      used,
			RemainingSessions: p.remSessions,
			PackagePrice:      fromCents(pkgCents),
			UnitListPrice:     fromCents(toCents(unitPrice)),
			RawUsedListValue:  fromCents(rawUsedCents),
			ChargeableAmount:  fromCents(chargeableCents),
		})
	}

	prodCents := toCents(productsTotal)
	oldTotalCents := toCents(recTotal)
	if oldTotalCents == 0 {
		oldTotalCents = activePkgSumCents + prodCents
	}
	priorSettledCents := oldTotalCents - activePkgSumCents - prodCents
	if priorSettledCents < 0 {
		priorSettledCents = 0
	}

	totalChargeableCents := priorSettledCents + itemsChargeableCents
	if includeProducts {
		totalChargeableCents += prodCents
	}

	netPaidCents := toCents(recPaid) - toCents(recRefund)
	diffCents := netPaidCents - totalChargeableCents

	out := BundleSettlementPreview{
		BundleID:              bundleID,
		ReceivableID:          recID,
		CustomerID:            pkgs[0].customerID,
		CustomerName:          pkgs[0].customerName,
		Items:                 items,
		ProductsTotal:         fromCents(prodCents),
		IncludeProductsCharge: includeProducts,
		PriorSettledTotal:     fromCents(priorSettledCents),
		BundleOldTotal:        fromCents(oldTotalCents),
		TotalChargeableAmount: fromCents(totalChargeableCents),
		NetPaidAmount:         fromCents(netPaidCents),
		SettlementType:        "even",
	}
	if diffCents > 0 {
		out.RefundDueToCustomer = fromCents(diffCents)
		out.SettlementType = "refund"
	} else if diffCents < 0 {
		out.BalanceDueFromCustomer = fromCents(-diffCents)
		out.SettlementType = "balance_due"
	}
	return out
}

// PreviewBundleSettlement calculates full-bundle cancellation settlement math without mutating data.
func (s *Service) PreviewBundleSettlement(
	ctx context.Context,
	tenantID, bundleID uuid.UUID,
	overrides map[uuid.UUID]float64,
	includeProducts bool,
) (*BundleSettlementPreview, error) {
	var preview BundleSettlementPreview
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		pkgs, recID, recTotal, recPaid, recRefund, productsTotal, err := loadBundleSettlementContextTx(ctx, tx, tenantID, bundleID, false)
		if err != nil {
			return err
		}
		preview = buildBundleSettlementPreview(bundleID, pkgs, recID, recTotal, recPaid, recRefund, productsTotal, overrides, includeProducts)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &preview, nil
}

// SettleCancelBundle atomically cancels all active/frozen service items in a bundle,
// cancels open future installments, and settles refund or remaining balance on the shared receivable.
func (s *Service) SettleCancelBundle(
	ctx context.Context,
	tenantID, actorUserID, bundleID uuid.UUID,
	in SettleCancelBundleInput,
) (*BundleSettlementPreview, error) {
	if in.IssueRefundNow && in.RefundMethod != "" && !in.RefundMethod.IsValid() {
		return nil, fmt.Errorf("%w: invalid refund_method", ErrValidation)
	}
	includeProducts := true
	if in.IncludeProductsCharge != nil {
		includeProducts = *in.IncludeProductsCharge
	}
	overrides := make(map[uuid.UUID]float64, len(in.ItemOverrides))
	for _, ov := range in.ItemOverrides {
		if ov.PackageID != uuid.Nil && ov.UnitListPrice >= 0 {
			overrides[ov.PackageID] = ov.UnitListPrice
		}
	}

	var preview BundleSettlementPreview
	err := s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		pkgs, recID, recTotal, recPaid, recRefund, productsTotal, err := loadBundleSettlementContextTx(ctx, tx, tenantID, bundleID, true)
		if err != nil {
			return err
		}
		preview = buildBundleSettlementPreview(bundleID, pkgs, recID, recTotal, recPaid, recRefund, productsTotal, overrides, includeProducts)

		pkgIDs := make([]uuid.UUID, len(pkgs))
		for i := range pkgs {
			pkgIDs[i] = pkgs[i].id
		}

		// 1. Mark all active/frozen items in this bundle as cancelled_settled.
		if _, err := tx.Exec(ctx, `
			UPDATE packages
			SET status = 'cancelled_settled',
			    remaining_sessions = 0
			WHERE tenant_id = $1 AND id = ANY($2)
		`, tenantID, pkgIDs); err != nil {
			return fmt.Errorf("close bundle packages: %w", err)
		}

		// If no receivable existed yet and customer owes chargeable amount, create one.
		if recID == nil && preview.TotalChargeableAmount > 0 {
			var newRecID uuid.UUID
			desc := fmt.Sprintf("Hizmet Paketi — Toplu İptal Mahsubu (%d hizmet)", len(pkgs))
			if err := tx.QueryRow(ctx, `
				INSERT INTO receivables (tenant_id, customer_id, package_id, bundle_id, description, total_amount, paid_amount, status)
				VALUES ($1, $2, $3, $4, $5, $6, 0, 'open')
				RETURNING id
			`, tenantID, preview.CustomerID, pkgIDs[0], bundleID, desc, Round2(preview.TotalChargeableAmount)).Scan(&newRecID); err != nil {
				return err
			}
			recID = &newRecID
			preview.ReceivableID = recID
		}
		if recID == nil {
			return nil
		}

		// 2. Cancel all future unpaid installments on the shared receivable.
		if _, err := tx.Exec(ctx, `
			UPDATE installments
			SET status = 'cancelled'
			WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
		`, *recID, tenantID); err != nil {
			return err
		}

		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = fmt.Sprintf("Çoklu hizmet paketi iptal mahsuplaşması (%d hizmet)", len(pkgs))
		}
		var actorPtr *uuid.UUID
		if actorUserID != uuid.Nil {
			actorPtr = &actorUserID
		}

		// 3. Apply settlement financial outcome.
		switch preview.SettlementType {
		case "refund":
			refundAmt := preview.RefundDueToCustomer
			newRefunded := recRefund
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
				`, tenantID, *recID, preview.CustomerID, Round2(refundAmt), note, actorPtr).Scan(&refundTxID); err != nil {
					return fmt.Errorf("insert bundle refund tx: %w", err)
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
					VALUES ($1, $2, $3, $4, 'paket-iptal-iade')
				`, tenantID, refundTxID, string(method), Round2(refundAmt)); err != nil {
					return fmt.Errorf("insert bundle refund split: %w", err)
				}
				newRefunded = fromCents(toCents(recRefund) + toCents(refundAmt))
			}
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    refunded_amount = $2,
				    status = 'settled',
				    updated_at = NOW()
				WHERE id = $3 AND tenant_id = $4
			`, Round2(preview.TotalChargeableAmount), Round2(newRefunded), *recID, tenantID); err != nil {
				return err
			}

		case "balance_due":
			if _, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = $1,
				    status = CASE WHEN (paid_amount - refunded_amount) >= $1 THEN 'paid' ELSE 'partial' END,
				    updated_at = NOW()
				WHERE id = $2 AND tenant_id = $3
			`, Round2(preview.TotalChargeableAmount), *recID, tenantID); err != nil {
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
				UPDATE receivables
				SET total_amount = $1,
				    status = 'settled',
				    updated_at = NOW()
				WHERE id = $2 AND tenant_id = $3
			`, Round2(preview.TotalChargeableAmount), *recID, tenantID); err != nil {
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

// applyOpenInstallmentsRebalanceTx redistributes open installments on a receivable after partial bundle cancellation.
func applyOpenInstallmentsRebalanceTx(ctx context.Context, tx pgx.Tx, tenantID, recID uuid.UUID, newTotal, netPaid float64) error {
	rows, err := tx.Query(ctx, `
		SELECT id, installment_no, to_char(due_date, 'YYYY-MM-DD'), amount::float8, paid_amount::float8, status
		FROM installments
		WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
		ORDER BY due_date ASC, installment_no ASC
		FOR UPDATE
	`, recID, tenantID)
	if err != nil {
		return err
	}
	var openInsts []Installment
	for rows.Next() {
		var it Installment
		if err := rows.Scan(&it.ID, &it.InstallmentNo, &it.DueDate, &it.Amount, &it.PaidAmount, &it.Status); err != nil {
			rows.Close()
			return err
		}
		openInsts = append(openInsts, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	updates, extraAmt, err := RebalanceOpenInstallments(newTotal, netPaid, openInsts)
	if err != nil {
		return err
	}
	for _, u := range updates {
		if u.Delete {
			if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE id = $1 AND tenant_id = $2`, u.InstallmentID, tenantID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE installments
				SET amount = $1,
				    status = $2,
				    paid_at = CASE WHEN $2 = 'paid' THEN COALESCE(paid_at, NOW()) ELSE NULL END
				WHERE id = $3 AND tenant_id = $4
			`, u.NewAmount, u.NewStatus, u.InstallmentID, tenantID); err != nil {
				return err
			}
		}
	}
	if extraAmt > 0 {
		var maxNo int
		_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(installment_no), 0)::int FROM installments WHERE receivable_id = $1 AND tenant_id = $2`, recID, tenantID).Scan(&maxNo)
		due := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
		if _, err := tx.Exec(ctx, `
			INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
			VALUES ($1, $2, $3, $4::date, $5, 0, 'pending')
		`, tenantID, recID, maxNo+1, due, extraAmt); err != nil {
			return err
		}
	}
	return nil
}
