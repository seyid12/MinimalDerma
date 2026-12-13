package salon

import (
	"context"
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
	"salon-saas/internal/finance"
	"salon-saas/internal/httpx"
)

type updateBundleItemRequest struct {
	ID                *uuid.UUID `json:"id,omitempty"`
	ServiceID         uuid.UUID  `json:"service_id"`
	SubType           string     `json:"sub_type,omitempty"`
	ZoneNames         []string   `json:"zone_names,omitempty"`
	TotalSessions     int        `json:"total_sessions"`
	RemainingSessions *int       `json:"remaining_sessions,omitempty"`
	PackagePrice      float64    `json:"package_price"`
	AssignedStaffName string     `json:"assigned_staff_name,omitempty"`
}

type updateBundleRequest struct {
	Items             []updateBundleItemRequest `json:"items"`
	AssignedStaffName *string                   `json:"assigned_staff_name,omitempty"`
	HasProductItems   bool                      `json:"has_product_items,omitempty"`
	ProductItems      []finance.ProductSaleItem `json:"product_items,omitempty"`
}

// UpdateBundle handles PUT /api/v1/packages/bundles/{bundleId}.
// Atomically updates existing items, inserts newly added services/sub-types, removes deleted items,
// and rebalances the shared receivable's open installments.
func (h *Handler) UpdateBundle(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	bundleID, err := uuid.Parse(chi.URLParam(r, "bundleId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}

	var req updateBundleRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.Items) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "pakette en az 1 hizmet kalemi olmalıdır")
		return
	}
	for i, it := range req.Items {
		if it.ServiceID == uuid.Nil {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", fmt.Sprintf("%d. satırda hizmet seçilmelidir", i+1))
			return
		}
		if it.TotalSessions <= 0 {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", fmt.Sprintf("%d. satırda toplam seans en az 1 olmalıdır", i+1))
			return
		}
		if it.PackagePrice < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", fmt.Sprintf("%d. satırda fiyat negatif olamaz", i+1))
			return
		}
		if it.RemainingSessions != nil && (*it.RemainingSessions < 0 || *it.RemainingSessions > it.TotalSessions) {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", fmt.Sprintf("%d. satırda kalan seans 0 ile toplam seans arasında olmalıdır", i+1))
			return
		}
	}

	var resultItems []packageDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, customer_id, status
			FROM packages
			WHERE tenant_id = $1 AND bundle_id = $2
			FOR UPDATE
		`, claims.TenantID, bundleID)
		if err != nil {
			return err
		}
		existingStatus := make(map[uuid.UUID]string)
		var customerID uuid.UUID
		for rows.Next() {
			var id, cid uuid.UUID
			var st string
			if err := rows.Scan(&id, &cid, &st); err != nil {
				rows.Close()
				return err
			}
			existingStatus[id] = st
			customerID = cid
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(existingStatus) == 0 {
			return pgx.ErrNoRows
		}

		keptSet := make(map[uuid.UUID]bool, len(req.Items))
		keptIDs := make([]uuid.UUID, 0, len(req.Items))
		resultItems = make([]packageDTO, 0, len(req.Items))

		for _, it := range req.Items {
			var listPrice float64
			if err := tx.QueryRow(r.Context(), `
				SELECT price::float8 FROM services WHERE id = $1 AND tenant_id = $2
			`, it.ServiceID, claims.TenantID).Scan(&listPrice); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errors.New("validation:seçilen hizmet bulunamadı")
				}
				return err
			}

			zones := normalizeZoneNames(it.ZoneNames)
			zonesJSON, _ := json.Marshal(zones)
			subType := strings.TrimSpace(it.SubType)
			assignedStaff := strings.TrimSpace(it.AssignedStaffName)
			if assignedStaff == "" && req.AssignedStaffName != nil {
				assignedStaff = strings.TrimSpace(*req.AssignedStaffName)
			}
			price := finance.Round2(it.PackagePrice)

			if it.ID != nil {
				if curStatus, ok := existingStatus[*it.ID]; ok {
					rem := it.TotalSessions
					if it.RemainingSessions != nil {
						rem = *it.RemainingSessions
					}
					nextStatus := curStatus
					if nextStatus == "active" && rem == 0 {
						nextStatus = "completed"
					} else if nextStatus == "completed" && rem > 0 {
						nextStatus = "active"
					}
					var dto packageDTO
					var rawZones []byte
					if err := tx.QueryRow(r.Context(), `
						UPDATE packages
						SET service_id = $1,
						    sub_type = $2,
						    zone_names = $3::jsonb,
						    total_sessions = $4,
						    remaining_sessions = $5,
						    package_price = $6,
						    status = $7,
						    assigned_staff_name = CASE WHEN $10::boolean THEN $11 ELSE assigned_staff_name END
						WHERE id = $8 AND tenant_id = $9
						RETURNING id, tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
						          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, created_at
					`, it.ServiceID, subType, zonesJSON, it.TotalSessions, rem, price, nextStatus, *it.ID, claims.TenantID, req.AssignedStaffName != nil || it.AssignedStaffName != "", assignedStaff).Scan(
						&dto.ID, &dto.TenantID, &dto.CustomerID, &dto.ServiceID, &dto.SubType, &dto.BundleID,
						&dto.TotalSessions, &dto.RemainingSessions,
						&dto.PackagePrice, &dto.UnitListPriceSnapshot, &dto.Status, &rawZones, &dto.AssignedStaffName, &dto.CreatedAt,
					); err != nil {
						return err
					}
					dto.ZoneNames = unmarshalZoneNames(rawZones)
					keptSet[dto.ID] = true
					keptIDs = append(keptIDs, dto.ID)
					resultItems = append(resultItems, dto)
					continue
				}
			}

			// Insert newly added item into this bundle.
			rem := it.TotalSessions
			if it.RemainingSessions != nil {
				rem = *it.RemainingSessions
			}
			nextStatus := "active"
			if rem == 0 {
				nextStatus = "completed"
			}
			var dto packageDTO
			var rawZones []byte
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO packages (
					tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
					package_price, unit_list_price_snapshot, status, zone_names, assigned_staff_name
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12)
				RETURNING id, tenant_id, customer_id, service_id, sub_type, bundle_id, total_sessions, remaining_sessions,
				          package_price::float8, unit_list_price_snapshot::float8, status, zone_names, assigned_staff_name, created_at
			`, claims.TenantID, customerID, it.ServiceID, subType, bundleID, it.TotalSessions, rem, price, listPrice, nextStatus, zonesJSON, assignedStaff).Scan(
				&dto.ID, &dto.TenantID, &dto.CustomerID, &dto.ServiceID, &dto.SubType, &dto.BundleID,
				&dto.TotalSessions, &dto.RemainingSessions,
				&dto.PackagePrice, &dto.UnitListPriceSnapshot, &dto.Status, &rawZones, &dto.AssignedStaffName, &dto.CreatedAt,
			); err != nil {
				return err
			}
			dto.ZoneNames = unmarshalZoneNames(rawZones)
			keptSet[dto.ID] = true
			keptIDs = append(keptIDs, dto.ID)
			resultItems = append(resultItems, dto)
		}

		// Delete items removed by the user from this bundle (repointing shared receivable first).
		removedIDs := make([]uuid.UUID, 0)
		for oldID := range existingStatus {
			if !keptSet[oldID] {
				removedIDs = append(removedIDs, oldID)
			}
		}
		if len(removedIDs) > 0 {
			if _, err := tx.Exec(r.Context(), `
				UPDATE receivables
				SET package_id = $1, updated_at = NOW()
				WHERE tenant_id = $2 AND (bundle_id = $3 OR package_id = ANY($4))
			`, keptIDs[0], claims.TenantID, bundleID, removedIDs); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				DELETE FROM package_events WHERE tenant_id = $1 AND package_id = ANY($2)
			`, claims.TenantID, removedIDs); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `
				DELETE FROM packages WHERE tenant_id = $1 AND id = ANY($2)
			`, claims.TenantID, removedIDs); err != nil {
				return err
			}
		}

		// Recompute bundle description & total, then rebalance shared receivable installments.
		desc, targetTotal, err := h.summarizeBundleTx(r.Context(), tx, claims.TenantID, bundleID)
		if err != nil {
			return err
		}

		var recID uuid.UUID
		recErr := tx.QueryRow(r.Context(), `
			SELECT id
			FROM receivables
			WHERE tenant_id = $1 AND status <> 'cancelled'
			  AND (bundle_id = $2 OR package_id = ANY($3))
			ORDER BY created_at DESC
			LIMIT 1
			FOR UPDATE
		`, claims.TenantID, bundleID, keptIDs).Scan(&recID)
		if recErr == nil {
			if err := h.rebalanceReceivableAfterChangeTx(
				r.Context(), tx, claims.TenantID, claims.UserID, customerID,
				recID, &bundleID, desc, targetTotal, "Paketten hizmet çıkarılması / güncelleme iadesi",
				req.HasProductItems, req.ProductItems,
			); err != nil {
				return err
			}
		} else if errors.Is(recErr, pgx.ErrNoRows) {
			cleanProds, prodTotal := finance.NormalizeProductItems(req.ProductItems)
			grandTotal := finance.Round2(targetTotal + prodTotal)
			if grandTotal > 0 {
				if desc == "" {
					desc = "Hizmet Paketi"
				}
				if prodDesc := finance.FormatProductItemsDescription(cleanProds); prodDesc != "" {
					desc = desc + " + " + prodDesc
				}
				prodsJSON, _ := json.Marshal(cleanProds)
				var newRecID uuid.UUID
				if err := tx.QueryRow(r.Context(), `
					INSERT INTO receivables (tenant_id, customer_id, package_id, bundle_id, description, total_amount, paid_amount, status, product_items)
					VALUES ($1, $2, $3, $4, $5, $6, 0, 'open', $7::jsonb)
					RETURNING id
				`, claims.TenantID, customerID, keptIDs[0], bundleID, desc, grandTotal, prodsJSON).Scan(&newRecID); err != nil {
					return err
				}
				due := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
				if _, err := tx.Exec(r.Context(), `
					INSERT INTO installments (tenant_id, receivable_id, installment_no, due_date, amount, paid_amount, status)
					VALUES ($1, $2, 1, $3::date, $4, 0, 'pending')
				`, claims.TenantID, newRecID, due, grandTotal); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		h.logger.Error("update bundle failed", "tenant_id", claims.TenantID, "bundle_id", bundleID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "paket güncellenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"bundle_id": bundleID,
		"items":     resultItems,
	})
}

// DeleteBundle handles DELETE /api/v1/packages/bundles/{bundleId}.
// Atomically deletes all packages in a bundle along with its linked receivable,
// installments, payment transactions, and session events.
func (h *Handler) DeleteBundle(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	bundleID, err := uuid.Parse(chi.URLParam(r, "bundleId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}

	var deletedCount int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			DELETE FROM payment_transactions
			WHERE tenant_id = $2
			  AND receivable_id IN (
				SELECT id FROM receivables
				WHERE tenant_id = $2
				  AND (bundle_id = $1 OR package_id IN (SELECT id FROM packages WHERE bundle_id = $1 AND tenant_id = $2))
			  )
		`, bundleID, claims.TenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			DELETE FROM receivables
			WHERE tenant_id = $2
			  AND (bundle_id = $1 OR package_id IN (SELECT id FROM packages WHERE bundle_id = $1 AND tenant_id = $2))
		`, bundleID, claims.TenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			DELETE FROM package_events
			WHERE tenant_id = $2
			  AND package_id IN (SELECT id FROM packages WHERE bundle_id = $1 AND tenant_id = $2)
		`, bundleID, claims.TenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `
			DELETE FROM packages WHERE bundle_id = $1 AND tenant_id = $2
		`, bundleID, claims.TenantID)
		if err != nil {
			return err
		}
		deletedCount = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("delete bundle failed", "tenant_id", claims.TenantID, "bundle_id", bundleID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "paket silinemedi")
		return
	}
	if deletedCount == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "karma paket bulunamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted":   true,
		"bundle_id": bundleID,
		"count":     deletedCount,
	})
}

// rebalanceReceivableAfterChangeTx keeps receivables, installments, and automatic excess refunds
// strictly synchronized whenever a package is removed from a bundle or a package/bundle price changes.
func (h *Handler) rebalanceReceivableAfterChangeTx(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, actorUserID, customerID, recID uuid.UUID,
	bundleID *uuid.UUID,
	desc string,
	targetTotal float64,
	refundNote string,
	hasProductItems bool,
	newProductItems []finance.ProductSaleItem,
) error {
	var (
		recTotal    float64
		recPaid     float64
		recRefunded float64
		rawProducts []byte
	)
	if err := tx.QueryRow(ctx, `
		SELECT total_amount::float8, paid_amount::float8, refunded_amount::float8, COALESCE(product_items, '[]'::jsonb)
		FROM receivables
		WHERE id = $1 AND tenant_id = $2
		FOR UPDATE
	`, recID, tenantID).Scan(&recTotal, &recPaid, &recRefunded, &rawProducts); err != nil {
		return err
	}

	var prodItems []finance.ProductSaleItem
	var prodTotal float64
	if hasProductItems {
		prodItems, prodTotal = finance.NormalizeProductItems(newProductItems)
		rawProducts, _ = json.Marshal(prodItems)
	} else {
		prodItems, prodTotal = finance.NormalizeProductItems(finance.UnmarshalProductItems(rawProducts))
	}
	if len(rawProducts) == 0 {
		rawProducts = []byte("[]")
	}
	if prodDesc := finance.FormatProductItemsDescription(prodItems); prodDesc != "" && desc != "" {
		desc = desc + " + " + prodDesc
	}
	targetTotal = finance.Round2(math.Max(0, targetTotal) + prodTotal)
	netPaid := finance.Round2(math.Max(0, recPaid-recRefunded))

	// If price didn't change, still refresh description, bundle_id, and product_items.
	if math.Abs(targetTotal-recTotal) <= 0.001 {
		if desc != "" || bundleID != nil || hasProductItems {
			_, err := tx.Exec(ctx, `
				UPDATE receivables
				SET description = CASE WHEN $1 <> '' THEN $1 ELSE description END,
				    bundle_id = COALESCE($2, bundle_id),
				    product_items = $3::jsonb,
				    updated_at = NOW()
				WHERE id = $4 AND tenant_id = $5
			`, desc, bundleID, rawProducts, recID, tenantID)
			return err
		}
		return nil
	}

	var actorPtr *uuid.UUID
	if actorUserID != uuid.Nil {
		actorPtr = &actorUserID
	}
	if strings.TrimSpace(refundNote) == "" {
		refundNote = "Paket güncelleme iadesi"
	}

	// Case A: Remaining services cost 0 TL -> refund any netPaid or delete zero-value receivable.
	if targetTotal <= 0.001 {
		if netPaid > 0.001 {
			var refundTxID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO payment_transactions (tenant_id, receivable_id, customer_id, tx_type, total_amount, note, created_by)
				VALUES ($1, $2, $3, 'refund', $4, $5, $6)
				RETURNING id
			`, tenantID, recID, customerID, netPaid, refundNote, actorPtr).Scan(&refundTxID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
				VALUES ($1, $2, 'cash', $3, '')
			`, tenantID, refundTxID, netPaid); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE receivable_id = $1 AND tenant_id = $2`, recID, tenantID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				UPDATE receivables
				SET total_amount = 0,
				    refunded_amount = paid_amount,
				    status = 'cancelled',
				    description = CASE WHEN $1 <> '' THEN $1 ELSE description END,
				    bundle_id = COALESCE($2, bundle_id),
				    product_items = $3::jsonb,
				    updated_at = NOW()
				WHERE id = $4 AND tenant_id = $5
			`, desc, bundleID, rawProducts, recID, tenantID)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payment_transactions WHERE receivable_id = $1 AND tenant_id = $2`, recID, tenantID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM receivables WHERE id = $1 AND tenant_id = $2`, recID, tenantID)
		return err
	}

	// Case B: Customer already paid MORE than new targetTotal -> automatically record excess refund & shrink installments.
	if netPaid > targetTotal+0.001 {
		excess := finance.Round2(netPaid - targetTotal)
		var refundTxID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO payment_transactions (tenant_id, receivable_id, customer_id, tx_type, total_amount, note, created_by)
			VALUES ($1, $2, $3, 'refund', $4, $5, $6)
			RETURNING id
		`, tenantID, recID, customerID, excess, refundNote, actorPtr).Scan(&refundTxID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_splits (tenant_id, transaction_id, method, amount, reference)
			VALUES ($1, $2, 'cash', $3, '')
		`, tenantID, refundTxID, excess); err != nil {
			return err
		}

		// Delete completely unpaid installments and trim paid/partial installments LIFO by excess.
		instRows, qErr := tx.Query(ctx, `
			SELECT id, amount::float8, paid_amount::float8
			FROM installments
			WHERE receivable_id = $1 AND tenant_id = $2
			ORDER BY due_date DESC, installment_no DESC
			FOR UPDATE
		`, recID, tenantID)
		if qErr != nil {
			return qErr
		}
		type instRow struct {
			id   uuid.UUID
			amt  float64
			paid float64
		}
		var allInsts []instRow
		for instRows.Next() {
			var it instRow
			if sErr := instRows.Scan(&it.id, &it.amt, &it.paid); sErr != nil {
				instRows.Close()
				return sErr
			}
			allInsts = append(allInsts, it)
		}
		instRows.Close()
		if err := instRows.Err(); err != nil {
			return err
		}

		leftExcess := excess
		for _, it := range allInsts {
			if it.paid <= 0.001 {
				if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE id = $1 AND tenant_id = $2`, it.id, tenantID); err != nil {
					return err
				}
				continue
			}
			newPaid := it.paid
			if leftExcess > 0.001 {
				cut := math.Min(leftExcess, newPaid)
				newPaid = finance.Round2(newPaid - cut)
				leftExcess = finance.Round2(leftExcess - cut)
			}
			if newPaid <= 0.001 {
				if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE id = $1 AND tenant_id = $2`, it.id, tenantID); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(ctx, `
					UPDATE installments
					SET amount = $1,
					    paid_amount = $1,
					    status = 'paid',
					    paid_at = COALESCE(paid_at, NOW())
					WHERE id = $2 AND tenant_id = $3
				`, newPaid, it.id, tenantID); err != nil {
					return err
				}
			}
		}

		newRefunded := finance.Round2(recRefunded + excess)
		_, err := tx.Exec(ctx, `
			UPDATE receivables
			SET total_amount = $1,
			    refunded_amount = $2,
			    status = 'paid',
			    bundle_id = COALESCE($3, bundle_id),
			    description = CASE WHEN $4 <> '' THEN $4 ELSE description END,
			    product_items = $5::jsonb,
			    updated_at = NOW()
			WHERE id = $6 AND tenant_id = $7
		`, targetTotal, newRefunded, bundleID, desc, rawProducts, recID, tenantID)
		return err
	}

	// Case C: Normal case (netPaid <= targetTotal) -> rebalance open installments evenly.
	instRows, qErr := tx.Query(ctx, `
		SELECT id, installment_no, to_char(due_date, 'YYYY-MM-DD'), amount::float8, paid_amount::float8, status
		FROM installments
		WHERE receivable_id = $1 AND tenant_id = $2 AND status IN ('pending', 'partial')
		ORDER BY due_date ASC, installment_no ASC
		FOR UPDATE
	`, recID, tenantID)
	if qErr != nil {
		return qErr
	}
	var openInsts []finance.Installment
	for instRows.Next() {
		var it finance.Installment
		if sErr := instRows.Scan(&it.ID, &it.InstallmentNo, &it.DueDate, &it.Amount, &it.PaidAmount, &it.Status); sErr != nil {
			instRows.Close()
			return sErr
		}
		openInsts = append(openInsts, it)
	}
	instRows.Close()
	if err := instRows.Err(); err != nil {
		return err
	}

	updates, extraAmt, rErr := finance.RebalanceOpenInstallments(targetTotal, netPaid, openInsts)
	if rErr != nil {
		return errors.New("validation:" + rErr.Error())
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

	recStatus := "open"
	if targetTotal <= 0.001 || netPaid >= targetTotal-0.001 {
		recStatus = "paid"
	} else if netPaid > 0.001 {
		recStatus = "partial"
	}
	_, err := tx.Exec(ctx, `
		UPDATE receivables
		SET total_amount = $1,
		    status = $2,
		    bundle_id = COALESCE($3, bundle_id),
		    description = CASE WHEN $4 <> '' THEN $4 ELSE description END,
		    product_items = $5::jsonb,
		    updated_at = NOW()
		WHERE id = $6 AND tenant_id = $7
	`, targetTotal, recStatus, bundleID, desc, rawProducts, recID, tenantID)
	return err
}
