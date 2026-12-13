package finance

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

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

