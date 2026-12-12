package salon

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

// ValidServiceCategories defines supported beauty salon service categories.
var ValidServiceCategories = map[string]bool{
	"laser_epilation": true,
	"skin_care":       true,
	"body_contouring": true,
	"brow_lash_pmu":   true,
	"nail_care":       true,
	"classic_beauty":  true,
}

type bodyZoneDTO struct {
	ID                      uuid.UUID `json:"id"`
	TenantID                uuid.UUID `json:"tenant_id"`
	Name                    string    `json:"name"`
	BodyGroup               string    `json:"body_group"` // face | body | full
	DurationMin             int       `json:"duration_min"`
	Price                   float64   `json:"price"`
	RecommendedIntervalDays int       `json:"recommended_interval_days"`
	SortOrder               int       `json:"sort_order"`
	CreatedAt               time.Time `json:"created_at"`
}

type createZoneRequest struct {
	Name                    string  `json:"name"`
	BodyGroup               string  `json:"body_group"`
	DurationMin             int     `json:"duration_min"`
	Price                   float64 `json:"price"`
	RecommendedIntervalDays int     `json:"recommended_interval_days"`
	SortOrder               *int    `json:"sort_order,omitempty"`
}

type defaultZonePreset struct {
	Name         string
	BodyGroup    string
	DurationMin  int
	Price        float64
	IntervalDays int
	SortOrder    int
}

var defaultLaserZonePresets = []defaultZonePreset{
	{Name: "Tüm Vücut", BodyGroup: "full", DurationMin: 60, Price: 2500, IntervalDays: 42, SortOrder: 10},
	{Name: "Tam Bacak", BodyGroup: "body", DurationMin: 30, Price: 1100, IntervalDays: 42, SortOrder: 20},
	{Name: "Yarım Bacak", BodyGroup: "body", DurationMin: 20, Price: 700, IntervalDays: 42, SortOrder: 30},
	{Name: "Koltuk Altı", BodyGroup: "body", DurationMin: 10, Price: 400, IntervalDays: 42, SortOrder: 40},
	{Name: "Genital", BodyGroup: "body", DurationMin: 15, Price: 650, IntervalDays: 42, SortOrder: 50},
	{Name: "Tam Kol", BodyGroup: "body", DurationMin: 20, Price: 750, IntervalDays: 42, SortOrder: 60},
	{Name: "Yarım Kol", BodyGroup: "body", DurationMin: 15, Price: 500, IntervalDays: 42, SortOrder: 70},
	{Name: "Tüm Yüz", BodyGroup: "face", DurationMin: 20, Price: 600, IntervalDays: 28, SortOrder: 80},
	{Name: "Yüz — Bıyık", BodyGroup: "face", DurationMin: 10, Price: 250, IntervalDays: 28, SortOrder: 90},
	{Name: "Yüz — Çene", BodyGroup: "face", DurationMin: 10, Price: 250, IntervalDays: 28, SortOrder: 100},
	{Name: "Yüz — Favori", BodyGroup: "face", DurationMin: 10, Price: 250, IntervalDays: 28, SortOrder: 110},
	{Name: "Sırt", BodyGroup: "body", DurationMin: 25, Price: 950, IntervalDays: 42, SortOrder: 120},
	{Name: "Göğüs", BodyGroup: "body", DurationMin: 20, Price: 800, IntervalDays: 42, SortOrder: 130},
	{Name: "Göbek / Bel", BodyGroup: "body", DurationMin: 15, Price: 600, IntervalDays: 42, SortOrder: 140},
}

// ListZones handles GET /api/v1/zones.
func (h *Handler) ListZones(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	items := make([]bodyZoneDTO, 0)
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `
			SELECT id, tenant_id, name, body_group, duration_min, price::float8,
			       recommended_interval_days, sort_order, created_at
			FROM body_zones
			WHERE tenant_id = $1
			ORDER BY sort_order ASC, name ASC
		`, claims.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var z bodyZoneDTO
			if err := rows.Scan(
				&z.ID, &z.TenantID, &z.Name, &z.BodyGroup, &z.DurationMin, &z.Price,
				&z.RecommendedIntervalDays, &z.SortOrder, &z.CreatedAt,
			); err != nil {
				return err
			}
			items = append(items, z)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list zones failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölgeler listelenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateZone handles POST /api/v1/zones (salon_owner only).
func (h *Handler) CreateZone(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createZoneRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.BodyGroup = strings.ToLower(strings.TrimSpace(req.BodyGroup))
	if req.BodyGroup == "" {
		req.BodyGroup = "body"
	}
	if req.Name == "" || (req.BodyGroup != "face" && req.BodyGroup != "body" && req.BodyGroup != "full") || req.DurationMin <= 0 || req.Price < 0 || req.RecommendedIntervalDays < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "bölge adı, geçerli grup (face|body|full), süre > 0 ve geçerli fiyat/aralık gereklidir")
		return
	}
	sortOrder := 100
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}

	var z bodyZoneDTO
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			INSERT INTO body_zones (tenant_id, name, body_group, duration_min, price, recommended_interval_days, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, tenant_id, name, body_group, duration_min, price::float8,
			          recommended_interval_days, sort_order, created_at
		`, claims.TenantID, req.Name, req.BodyGroup, req.DurationMin, req.Price, req.RecommendedIntervalDays, sortOrder).Scan(
			&z.ID, &z.TenantID, &z.Name, &z.BodyGroup, &z.DurationMin, &z.Price,
			&z.RecommendedIntervalDays, &z.SortOrder, &z.CreatedAt,
		)
	})
	if err != nil {
		if database.IsPgErrorCode(err, "23505") {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "bu isimde bir bölge zaten tanımlı")
			return
		}
		h.logger.Error("create zone failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölge eklenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, z)
}

// SeedDefaultZones handles POST /api/v1/zones/seed-defaults (salon_owner only)
// to idempotently populate the standard 14 laser epilation body zones.
func (h *Handler) SeedDefaultZones(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	inserted := 0
	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		for _, p := range defaultLaserZonePresets {
			tag, err := tx.Exec(r.Context(), `
				INSERT INTO body_zones (tenant_id, name, body_group, duration_min, price, recommended_interval_days, sort_order)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (tenant_id, name) DO NOTHING
			`, claims.TenantID, p.Name, p.BodyGroup, p.DurationMin, p.Price, p.IntervalDays, p.SortOrder)
			if err != nil {
				return err
			}
			inserted += int(tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		h.logger.Error("seed default zones failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "hazır bölgeler yüklenemedi")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"inserted": inserted, "total_presets": len(defaultLaserZonePresets)})
}

// DeleteZone handles DELETE /api/v1/zones/{id} (salon_owner only).
func (h *Handler) DeleteZone(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz bölge ID")
		return
	}
	var affected int64
	err = h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM body_zones WHERE id = $1 AND tenant_id = $2`, id, claims.TenantID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		h.logger.Error("delete zone failed", "tenant_id", claims.TenantID, "zone_id", id, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölge silinemedi")
		return
	}
	if affected == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "bölge bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func normalizeZoneNames(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, z := range raw {
		trimmed := strings.TrimSpace(z)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func marshalZoneNames(zones []string) []byte {
	clean := normalizeZoneNames(zones)
	b, err := json.Marshal(clean)
	if err != nil {
		return []byte("[]")
	}
	return b
}

func unmarshalZoneNames(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}
