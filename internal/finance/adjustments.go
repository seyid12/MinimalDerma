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

// adjustProductStockTx updates tracked product inventory atomically (deltaSign = -1 on sale, +1 on restore).
func adjustProductStockTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, items []ProductSaleItem, deltaSign int) error {
	if len(items) == 0 || deltaSign == 0 {
		return nil
	}
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		qty := it.Qty
		if name == "" || qty <= 0 {
			continue
		}
		delta := qty * deltaSign
		if _, err := tx.Exec(ctx, `
			UPDATE products
			SET stock_qty = GREATEST(0, stock_qty + $1)
			WHERE tenant_id = $2
			  AND track_stock = TRUE
			  AND LOWER(name) = LOWER($3)
		`, delta, tenantID, name); err != nil {
			return fmt.Errorf("adjust product stock: %w", err)
		}
	}
	return nil
}

// DeleteReceivable removes a receivable along with all its installments and linked payment transactions.
func (s *Service) DeleteReceivable(ctx context.Context, tenantID, receivableID uuid.UUID) error {
	return s.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var rawProds []byte
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(product_items, '[]'::jsonb)
			FROM receivables
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, receivableID, tenantID).Scan(&rawProds)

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
		if restored := UnmarshalProductItems(rawProds); len(restored) > 0 {
			if err := adjustProductStockTx(ctx, tx, tenantID, restored, +1); err != nil {
				return err
			}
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

