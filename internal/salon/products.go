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
	ID           uuid.UUID `json:"id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	Name         string    `json:"name"`
	DefaultPrice float64   `json:"default_price"`
	CreatedAt    time.Time `json:"created_at"`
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
			SELECT id, tenant_id, name, default_price::float8, created_at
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
			if err := rows.Scan(&p.ID, &p.TenantID, &p.Name, &p.DefaultPrice, &p.CreatedAt); err != nil {
				return err
			}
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

// CreateProduct handles POST /api/v1/products (upserts default price if same product name already exists).
func (h *Handler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req struct {
		Name         string  `json:"name"`
		DefaultPrice float64 `json:"default_price"`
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

	var out productDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			INSERT INTO products (tenant_id, name, default_price)
			VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, LOWER(name))
			DO UPDATE SET default_price = CASE WHEN EXCLUDED.default_price > 0 THEN EXCLUDED.default_price ELSE products.default_price END
			RETURNING id, tenant_id, name, default_price::float8, created_at
		`, claims.TenantID, name, price).Scan(&out.ID, &out.TenantID, &out.Name, &out.DefaultPrice, &out.CreatedAt)
	})
	if err != nil {
		h.logger.Error("create product failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "ürün kaydedilemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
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
