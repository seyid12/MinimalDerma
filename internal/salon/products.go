package salon

import (
	"errors"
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

type productDTO struct {
	ID                uuid.UUID `json:"id"`
	TenantID          uuid.UUID `json:"tenant_id"`
	Name              string    `json:"name"`
	DefaultPrice      float64   `json:"default_price"`
	StockQty          int       `json:"stock_qty"`
	LowStockThreshold int       `json:"low_stock_threshold"`
	TrackStock        bool      `json:"track_stock"`
	IsLowStock        bool      `json:"is_low_stock"`
	CreatedAt         time.Time `json:"created_at"`
}

// ListProducts handles GET /api/v1/products.
func (h *Handler) ListProducts(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]productDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, name, default_price::float8, stock_qty, low_stock_threshold, track_stock, created_at
			FROM products
			WHERE tenant_id = $1
			ORDER BY LOWER(name) ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p productDTO
			if err := rows.Scan(&p.ID, &p.TenantID, &p.Name, &p.DefaultPrice, &p.StockQty, &p.LowStockThreshold, &p.TrackStock, &p.CreatedAt); err != nil {
				return err
			}
			p.IsLowStock = p.TrackStock && p.StockQty <= p.LowStockThreshold
			items = append(items, p)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list products failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "ürünler yüklenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateProduct handles POST /api/v1/products (upserts default price & optional stock config if same product name already exists).
func (h *Handler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req struct {
		Name              string  `json:"name"`
		DefaultPrice      float64 `json:"default_price"`
		StockQty          *int    `json:"stock_qty,omitempty"`
		LowStockThreshold *int    `json:"low_stock_threshold,omitempty"`
		TrackStock        *bool   `json:"track_stock,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "ürün adı zorunludur")
		return
	}
	price := finance.Round2(math.Max(0, req.DefaultPrice))
	stockQty := 0
	if req.StockQty != nil && *req.StockQty > 0 {
		stockQty = *req.StockQty
	}
	lowThreshold := 3
	if req.LowStockThreshold != nil && *req.LowStockThreshold >= 0 {
		lowThreshold = *req.LowStockThreshold
	}
	trackStock := stockQty > 0
	if req.TrackStock != nil {
		trackStock = *req.TrackStock
	}

	var out productDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			INSERT INTO products (tenant_id, name, default_price, stock_qty, low_stock_threshold, track_stock)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, LOWER(name))
			DO UPDATE SET
				default_price = CASE WHEN EXCLUDED.default_price > 0 THEN EXCLUDED.default_price ELSE products.default_price END,
				stock_qty = CASE WHEN EXCLUDED.track_stock THEN EXCLUDED.stock_qty ELSE products.stock_qty END,
				low_stock_threshold = CASE WHEN EXCLUDED.track_stock THEN EXCLUDED.low_stock_threshold ELSE products.low_stock_threshold END,
				track_stock = products.track_stock OR EXCLUDED.track_stock
			RETURNING id, tenant_id, name, default_price::float8, stock_qty, low_stock_threshold, track_stock, created_at
		`, claims.TenantID, name, price, stockQty, lowThreshold, trackStock).Scan(
			&out.ID, &out.TenantID, &out.Name, &out.DefaultPrice, &out.StockQty, &out.LowStockThreshold, &out.TrackStock, &out.CreatedAt,
		)
	})
	if err != nil {
		h.logger.Error("create product failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "ürün kaydedilemedi")
		return
	}
	out.IsLowStock = out.TrackStock && out.StockQty <= out.LowStockThreshold
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// UpdateProduct handles PATCH /api/v1/products/{id} to adjust stock, threshold, tracking flag, or price.
func (h *Handler) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	prodID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz ürün ID")
		return
	}
	var req struct {
		Name              *string  `json:"name,omitempty"`
		DefaultPrice      *float64 `json:"default_price,omitempty"`
		StockQty          *int     `json:"stock_qty,omitempty"`
		StockDelta        *int     `json:"stock_delta,omitempty"`
		LowStockThreshold *int     `json:"low_stock_threshold,omitempty"`
		TrackStock        *bool    `json:"track_stock,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var out productDTO
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		var cur productDTO
		if err := tx.QueryRow(r.Context(), `
			SELECT id, tenant_id, name, default_price::float8, stock_qty, low_stock_threshold, track_stock, created_at
			FROM products
			WHERE id = $1 AND tenant_id = $2
			FOR UPDATE
		`, prodID, claims.TenantID).Scan(
			&cur.ID, &cur.TenantID, &cur.Name, &cur.DefaultPrice, &cur.StockQty, &cur.LowStockThreshold, &cur.TrackStock, &cur.CreatedAt,
		); err != nil {
			return err
		}
		if req.Name != nil {
			clean := strings.TrimSpace(*req.Name)
			if clean == "" {
				return errors.New("validation:ürün adı boş olamaz")
			}
			cur.Name = clean
		}
		if req.DefaultPrice != nil {
			cur.DefaultPrice = finance.Round2(math.Max(0, *req.DefaultPrice))
		}
		if req.TrackStock != nil {
			cur.TrackStock = *req.TrackStock
		}
		if req.StockQty != nil {
			if *req.StockQty < 0 {
				return errors.New("validation:stok adedi negatif olamaz")
			}
			cur.StockQty = *req.StockQty
			cur.TrackStock = true
		} else if req.StockDelta != nil {
			next := cur.StockQty + *req.StockDelta
			if next < 0 {
				next = 0
			}
			cur.StockQty = next
			cur.TrackStock = true
		}
		if req.LowStockThreshold != nil {
			if *req.LowStockThreshold < 0 {
				return errors.New("validation:kritik eşik negatif olamaz")
			}
			cur.LowStockThreshold = *req.LowStockThreshold
		}

		return tx.QueryRow(r.Context(), `
			UPDATE products
			SET name = $1, default_price = $2, stock_qty = $3, low_stock_threshold = $4, track_stock = $5
			WHERE id = $6 AND tenant_id = $7
			RETURNING id, tenant_id, name, default_price::float8, stock_qty, low_stock_threshold, track_stock, created_at
		`, cur.Name, cur.DefaultPrice, cur.StockQty, cur.LowStockThreshold, cur.TrackStock, prodID, claims.TenantID).Scan(
			&out.ID, &out.TenantID, &out.Name, &out.DefaultPrice, &out.StockQty, &out.LowStockThreshold, &out.TrackStock, &out.CreatedAt,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "ürün bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		h.logger.Error("update product failed", "tenant_id", claims.TenantID, "product_id", prodID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "ürün güncellenemedi")
		return
	}
	out.IsLowStock = out.TrackStock && out.StockQty <= out.LowStockThreshold
	httpx.WriteJSON(w, http.StatusOK, out)
}

// DeleteProduct handles DELETE /api/v1/products/{id}.
func (h *Handler) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	prodID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz ürün ID")
		return
	}
	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM products WHERE id = $1 AND tenant_id = $2`, prodID, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "ürün bulunamadı")
			return
		}
		h.logger.Error("delete product failed", "tenant_id", claims.TenantID, "product_id", prodID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "ürün silinemedi")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "ürün bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": prodID})
}
