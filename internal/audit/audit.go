package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/auth"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

const maxAuditBodyInspectBytes = 64 * 1024

// EntryDTO represents a single immutable audit trail entry for a salon tenant.
type EntryDTO struct {
	ID          uuid.UUID      `json:"id"`
	ActorUserID *uuid.UUID     `json:"actor_user_id,omitempty"`
	ActorName   string         `json:"actor_name"`
	ActorRole   string         `json:"actor_role"`
	Action      string         `json:"action"`
	EntityType  string         `json:"entity_type"`
	EntityID    string         `json:"entity_id,omitempty"`
	Severity    string         `json:"severity"` // normal | critical
	Summary     string         `json:"summary"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}

// Handler provides automatic tenant-scoped audit logging middleware and query endpoints.
type Handler struct {
	db     *database.DB
	logger *slog.Logger
}

// NewHandler creates an audit Handler.
func NewHandler(db *database.DB, logger *slog.Logger) *Handler {
	return &Handler{db: db, logger: logger}
}

type statusCapturingWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCapturingWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

type routeAuditSpec struct {
	Action     string
	EntityType string
	Severity   string
	Label      string
	ParamKey   string
}

func classifyAuditRoute(method, pattern string) (routeAuditSpec, bool) {
	key := strings.ToUpper(method) + " " + pattern
	specs := map[string]routeAuditSpec{
		// Payments & Receipts
		"POST /api/v1/finance/payments":                 {Action: "payment.create", EntityType: "payment", Severity: "normal", Label: "Taksit / cari tahsilatı alındı"},
		"DELETE /api/v1/finance/payments/{id}":          {Action: "payment.delete", EntityType: "payment", Severity: "critical", Label: "Ödeme kaydı tamamen geri alındı (silindi)", ParamKey: "id"},
		"POST /api/v1/finance/payments/{id}/refund":     {Action: "payment.refund", EntityType: "payment", Severity: "critical", Label: "Ödeme iadesi kaydedildi", ParamKey: "id"},
		"PUT /api/v1/finance/payments/{id}/receipt":     {Action: "receipt.upload", EntityType: "payment", Severity: "normal", Label: "Banka dekontu eklendi/güncellendi", ParamKey: "id"},
		"DELETE /api/v1/finance/payments/{id}/receipt":  {Action: "receipt.delete", EntityType: "payment", Severity: "critical", Label: "Banka dekontu silindi", ParamKey: "id"},
		// Installments & Receivables
		"POST /api/v1/finance/receivables":              {Action: "receivable.create", EntityType: "receivable", Severity: "normal", Label: "Ürün satışı / cari alacak oluşturuldu"},
		"DELETE /api/v1/finance/receivables/{id}":       {Action: "receivable.delete", EntityType: "receivable", Severity: "critical", Label: "Alacak / ürün satışı silindi", ParamKey: "id"},
		"PATCH /api/v1/finance/installments/{id}":       {Action: "installment.update", EntityType: "installment", Severity: "critical", Label: "Taksit vadesi / tutarı düzenlendi", ParamKey: "id"},
		"DELETE /api/v1/finance/installments/{id}":      {Action: "installment.delete", EntityType: "installment", Severity: "critical", Label: "Taksit kaydı silindi", ParamKey: "id"},
		// Packages & Bundles
		"POST /api/v1/finance/package-sales":                   {Action: "package.sale", EntityType: "package", Severity: "normal", Label: "Yeni paket & taksit planı oluşturuldu"},
		"POST /api/v1/packages":                                {Action: "package.create", EntityType: "package", Severity: "normal", Label: "Fiyatsız seans paketi eklendi"},
		"PATCH /api/v1/packages/{id}":                          {Action: "package.update", EntityType: "package", Severity: "normal", Label: "Paket bilgileri / planlaması güncellendi", ParamKey: "id"},
		"DELETE /api/v1/packages/{id}":                         {Action: "package.delete", EntityType: "package", Severity: "critical", Label: "Seans paketi silindi", ParamKey: "id"},
		"POST /api/v1/packages/{id}/freeze":                    {Action: "package.freeze", EntityType: "package", Severity: "normal", Label: "Paket donduruldu", ParamKey: "id"},
		"POST /api/v1/packages/{id}/unfreeze":                  {Action: "package.unfreeze", EntityType: "package", Severity: "normal", Label: "Dondurulmuş paket aktifleştirildi", ParamKey: "id"},
		"POST /api/v1/packages/{id}/transfer":                  {Action: "package.transfer", EntityType: "package", Severity: "critical", Label: "Paket devredildi", ParamKey: "id"},
		"POST /api/v1/packages/{id}/settle-cancel":             {Action: "package.settle_cancel", EntityType: "package", Severity: "critical", Label: "Paket iptal & mahsuplaşması yapıldı", ParamKey: "id"},
		"PUT /api/v1/packages/bundles/{bundleId}":              {Action: "bundle.update", EntityType: "package", Severity: "critical", Label: "Çoklu hizmet paketi düzenlendi", ParamKey: "bundleId"},
		"DELETE /api/v1/packages/bundles/{bundleId}":           {Action: "bundle.delete", EntityType: "package", Severity: "critical", Label: "Çoklu hizmet paketi silindi", ParamKey: "bundleId"},
		"POST /api/v1/packages/bundles/{bundleId}/settle-cancel": {Action: "bundle.settle_cancel", EntityType: "package", Severity: "critical", Label: "Çoklu hizmet paketi toplu iptal & mahsubu yapıldı", ParamKey: "bundleId"},
		// Sessions
		"POST /api/v1/packages/{id}/use-session":               {Action: "session.create", EntityType: "session", Severity: "normal", Label: "Seans işlendi (-1)", ParamKey: "id"},
		"PATCH /api/v1/packages/{id}/next-session":             {Action: "session.schedule", EntityType: "session", Severity: "normal", Label: "Sonraki seans planlandı", ParamKey: "id"},
		"PATCH /api/v1/customers/{id}/sessions/{eventId}":      {Action: "session.update", EntityType: "session", Severity: "critical", Label: "Seans kaydı düzenlendi", ParamKey: "eventId"},
		"DELETE /api/v1/customers/{id}/sessions/{eventId}":     {Action: "session.delete", EntityType: "session", Severity: "critical", Label: "Seans kaydı silindi (+1 seans geri eklendi)", ParamKey: "eventId"},
		// Customers & Forms
		"POST /api/v1/customers":                               {Action: "customer.create", EntityType: "customer", Severity: "normal", Label: "Yeni müşteri eklendi"},
		"PATCH /api/v1/customers/{id}":                         {Action: "customer.update", EntityType: "customer", Severity: "normal", Label: "Müşteri bilgileri güncellendi", ParamKey: "id"},
		"DELETE /api/v1/customers/{id}":                        {Action: "customer.delete", EntityType: "customer", Severity: "critical", Label: "Müşteri kalıcı olarak silindi", ParamKey: "id"},
		"PATCH /api/v1/customers/{id}/blacklist":               {Action: "customer.blacklist", EntityType: "customer", Severity: "critical", Label: "Müşteri kara liste durumu güncellendi", ParamKey: "id"},
		"POST /api/v1/customers/{id}/anonymize":                {Action: "customer.anonymize", EntityType: "customer", Severity: "critical", Label: "Müşteri verileri KVKK anonimleştirildi", ParamKey: "id"},
		"DELETE /api/v1/customers/{id}/forms/{formId}":         {Action: "form.delete", EntityType: "form", Severity: "critical", Label: "Müşteri formu / sözleşmesi silindi", ParamKey: "formId"},
		// Catalog & Settings
		"DELETE /api/v1/services/{id}":                         {Action: "service.delete", EntityType: "catalog", Severity: "critical", Label: "Hizmet katalogdan silindi", ParamKey: "id"},
		"PATCH /api/v1/products/{id}":                          {Action: "product.update", EntityType: "catalog", Severity: "normal", Label: "Ürün bilgisi / stoğu güncellendi", ParamKey: "id"},
		"DELETE /api/v1/products/{id}":                         {Action: "product.delete", EntityType: "catalog", Severity: "critical", Label: "Ürün katalogdan silindi", ParamKey: "id"},
		"DELETE /api/v1/resources/{id}":                        {Action: "staff.delete", EntityType: "catalog", Severity: "critical", Label: "Personel / kaynak silindi", ParamKey: "id"},
		"PUT /api/v1/settings/profile":                         {Action: "profile.update", EntityType: "settings", Severity: "normal", Label: "Salon profil / form başlığı güncellendi"},
		"PUT /api/v1/settings/whatsapp":                        {Action: "whatsapp.update", EntityType: "settings", Severity: "normal", Label: "WhatsApp Cloud API ayarları güncellendi"},
		"POST /api/v1/users":                                   {Action: "user.create", EntityType: "settings", Severity: "critical", Label: "Yeni salon kullanıcısı oluşturuldu"},
		"POST /api/v1/users/{id}/revoke":                       {Action: "user.revoke", EntityType: "settings", Severity: "critical", Label: "Kullanıcı oturumu iptal edildi / pasife alındı", ParamKey: "id"},
		"POST /api/v1/users/{id}/activate":                     {Action: "user.activate", EntityType: "settings", Severity: "normal", Label: "Kullanıcı hesabı tekrar aktifleştirildi", ParamKey: "id"},
	}
	spec, ok := specs[key]
	return spec, ok
}

var sensitiveKeys = map[string]bool{
	"password":       true,
	"receipt_data":   true,
	"data_url":       true,
	"signature_data": true,
	"access_token":   true,
	"token":          true,
	"payload":        true,
}

func sanitizeBodyMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sensitiveKeys[strings.ToLower(k)] {
			continue
		}
		// Keep primitive/compact fields; avoid huge nested blobs.
		switch tv := v.(type) {
		case string:
			if len(tv) > 240 {
				out[k] = tv[:240] + "..."
			} else if tv != "" {
				out[k] = tv
			}
		case float64, bool:
			out[k] = tv
		case []any:
			if len(tv) <= 10 {
				out[k] = tv
			} else {
				out[k] = fmt.Sprintf("[%d items]", len(tv))
			}
		}
	}
	return out
}

func formatTRY(v float64) string {
	return fmt.Sprintf("%.2f ₺", v)
}

func (h *Handler) lookupPreSnapshot(ctx context.Context, tenantID uuid.UUID, method, path string) string {
	// Parse resource UUIDs directly from URL path before deletion/modification.
	segs := strings.Split(strings.Trim(path, "/"), "/")
	// Expected patterns all start with api/v1/...
	if len(segs) < 4 || segs[0] != "api" || segs[1] != "v1" {
		return ""
	}
	var snap string
	_ = h.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		switch {
		case segs[2] == "finance" && len(segs) >= 5 && segs[3] == "payments":
			id, err := uuid.Parse(segs[4])
			if err != nil {
				return nil
			}
			var custName, txType, note string
			var amt float64
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, pt.tx_type, pt.total_amount::float8, COALESCE(pt.note, '')
				FROM payment_transactions pt
				JOIN customers c ON c.id = pt.customer_id
				WHERE pt.id = $1 AND pt.tenant_id = $2
			`, id, tenantID).Scan(&custName, &txType, &amt, &note); err == nil {
				lbl := "Tahsilat"
				if txType == "refund" {
					lbl = "İade"
				}
				snap = fmt.Sprintf("%s • %s (%s)", custName, formatTRY(amt), lbl)
				if note != "" {
					snap += " — " + note
				}
			}

		case segs[2] == "finance" && len(segs) >= 5 && segs[3] == "installments":
			id, err := uuid.Parse(segs[4])
			if err != nil {
				return nil
			}
			var custName, due string
			var no int
			var amt float64
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, i.installment_no, to_char(i.due_date, 'DD.MM.YYYY'), i.amount::float8
				FROM installments i
				JOIN receivables r ON r.id = i.receivable_id
				JOIN customers c ON c.id = r.customer_id
				WHERE i.id = $1 AND i.tenant_id = $2
			`, id, tenantID).Scan(&custName, &no, &due, &amt); err == nil {
				snap = fmt.Sprintf("%s • #%d. taksit (%s, vade: %s)", custName, no, formatTRY(amt), due)
			}

		case segs[2] == "finance" && len(segs) >= 5 && segs[3] == "receivables":
			id, err := uuid.Parse(segs[4])
			if err != nil {
				return nil
			}
			var custName, desc string
			var total float64
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, r.description, r.total_amount::float8
				FROM receivables r
				JOIN customers c ON c.id = r.customer_id
				WHERE r.id = $1 AND r.tenant_id = $2
			`, id, tenantID).Scan(&custName, &desc, &total); err == nil {
				snap = fmt.Sprintf("%s • %s (%s)", custName, desc, formatTRY(total))
			}

		case segs[2] == "packages" && len(segs) >= 4 && segs[3] != "bundles":
			id, err := uuid.Parse(segs[3])
			if err != nil {
				return nil
			}
			var custName, svcName, subType string
			var tot, rem int
			var price float64
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, s.name, COALESCE(p.sub_type, ''), p.total_sessions, p.remaining_sessions, p.package_price::float8
				FROM packages p
				JOIN customers c ON c.id = p.customer_id
				JOIN services s ON s.id = p.service_id
				WHERE p.id = $1 AND p.tenant_id = $2
			`, id, tenantID).Scan(&custName, &svcName, &subType, &tot, &rem, &price); err == nil {
				if subType != "" {
					svcName += " — " + subType
				}
				snap = fmt.Sprintf("%s • %s (%d/%d kalan, %s)", custName, svcName, rem, tot, formatTRY(price))
			}

		case segs[2] == "packages" && len(segs) >= 5 && segs[3] == "bundles":
			id, err := uuid.Parse(segs[4])
			if err != nil {
				return nil
			}
			var custName string
			var cnt int
			var sum float64
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, COUNT(*)::int, COALESCE(SUM(p.package_price), 0)::float8
				FROM packages p
				JOIN customers c ON c.id = p.customer_id
				WHERE p.bundle_id = $1 AND p.tenant_id = $2
				GROUP BY c.full_name
			`, id, tenantID).Scan(&custName, &cnt, &sum); err == nil {
				snap = fmt.Sprintf("%s • %d hizmetli paket (%s)", custName, cnt, formatTRY(sum))
			}

		case segs[2] == "customers" && len(segs) >= 6 && segs[4] == "sessions":
			evID, err := uuid.Parse(segs[5])
			if err != nil {
				return nil
			}
			var custName, svcName string
			var dt time.Time
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, s.name, pe.created_at
				FROM package_events pe
				JOIN packages p ON p.id = pe.package_id
				JOIN customers c ON c.id = p.customer_id
				JOIN services s ON s.id = p.service_id
				WHERE pe.id = $1 AND pe.tenant_id = $2
			`, evID, tenantID).Scan(&custName, &svcName, &dt); err == nil {
				snap = fmt.Sprintf("%s • %s (%s)", custName, svcName, dt.Format("02.01.2006"))
			}

		case segs[2] == "customers" && len(segs) == 4 && method == http.MethodDelete:
			id, err := uuid.Parse(segs[3])
			if err != nil {
				return nil
			}
			var fullName, phone string
			if err := tx.QueryRow(ctx, `SELECT full_name, phone FROM customers WHERE id = $1 AND tenant_id = $2`, id, tenantID).Scan(&fullName, &phone); err == nil {
				snap = fmt.Sprintf("%s (%s)", fullName, phone)
			}

		case segs[2] == "customers" && len(segs) >= 6 && segs[4] == "forms" && method == http.MethodDelete:
			fid, err := uuid.Parse(segs[5])
			if err != nil {
				return nil
			}
			var custName, fType string
			if err := tx.QueryRow(ctx, `
				SELECT c.full_name, cf.form_type
				FROM customer_forms cf
				JOIN customers c ON c.id = cf.customer_id
				WHERE cf.id = $1 AND cf.tenant_id = $2
			`, fid, tenantID).Scan(&custName, &fType); err == nil {
				snap = fmt.Sprintf("%s • %s", custName, fType)
			}
		}
		return nil
	})
	return snap
}

func buildAuditSummary(spec routeAuditSpec, preSnap string, body map[string]any) (string, string) {
	severity := spec.Severity
	// Elevate package.update to critical if package_price or remaining_sessions/total_sessions was changed.
	if spec.Action == "package.update" && body != nil {
		if _, hasPrice := body["package_price"]; hasPrice {
			severity = "critical"
		}
		if _, hasRem := body["remaining_sessions"]; hasRem {
			severity = "critical"
		}
	}

	parts := []string{spec.Label}
	if preSnap != "" {
		parts = append(parts, preSnap)
	}

	if body != nil {
		switch spec.Action {
		case "payment.refund":
			if amt, ok := body["amount"].(float64); ok && amt > 0 {
				parts = append(parts, fmt.Sprintf("İade: %s", formatTRY(amt)))
			}
		case "installment.update":
			var changes []string
			if amt, ok := body["amount"].(float64); ok && amt > 0 {
				changes = append(changes, "Yeni tutar: "+formatTRY(amt))
			}
			if due, ok := body["due_date"].(string); ok && due != "" {
				changes = append(changes, "Yeni vade: "+due)
			}
			if len(changes) > 0 {
				parts = append(parts, strings.Join(changes, ", "))
			}
		case "package.update":
			var changes []string
			if pr, ok := body["package_price"].(float64); ok {
				changes = append(changes, "Yeni fiyat: "+formatTRY(pr))
			}
			if dt, ok := body["next_session_date"].(string); ok && dt != "" {
				tm, _ := body["next_session_time"].(string)
				changes = append(changes, strings.TrimSpace("Plan: "+dt+" "+tm))
			}
			if len(changes) > 0 {
				parts = append(parts, strings.Join(changes, ", "))
			}
		case "package.sale":
			if pr, ok := body["package_price"].(float64); ok && pr > 0 {
				parts = append(parts, fmt.Sprintf("Toplam: %s", formatTRY(pr)))
			}
			if dn, ok := body["down_payment"].(float64); ok && dn > 0 {
				parts = append(parts, fmt.Sprintf("Peşinat: %s", formatTRY(dn)))
			}
		case "receivable.create":
			if desc, ok := body["description"].(string); ok && desc != "" {
				parts = append(parts, desc)
			}
			if tot, ok := body["total_amount"].(float64); ok && tot > 0 {
				parts = append(parts, formatTRY(tot))
			}
		case "customer.create":
			if fn, ok := body["full_name"].(string); ok && fn != "" {
				parts = append(parts, fn)
			}
		case "package.freeze":
			if rsn, ok := body["reason"].(string); ok && rsn != "" {
				parts = append(parts, "Sebep: "+rsn)
			}
		case "session.create":
			if st, ok := body["staff_name"].(string); ok && st != "" {
				parts = append(parts, "Uzman: "+st)
			}
		case "session.schedule":
			var changes []string
			if dt, ok := body["next_session_date"].(string); ok && dt != "" {
				tm, _ := body["next_session_time"].(string)
				changes = append(changes, strings.TrimSpace("Tarih: "+dt+" "+tm))
			}
			if st, ok := body["next_session_staff_name"].(string); ok && st != "" {
				changes = append(changes, "Uzman: "+st)
			}
			if len(changes) > 0 {
				parts = append(parts, strings.Join(changes, ", "))
			}
		}
	}

	return strings.Join(parts, " — "), severity
}

// Middleware automatically records successful authenticated salon mutations to audit_logs.
func (h *Handler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		claims, ok := auth.FromContext(r.Context())
		if !ok || claims.TenantID == uuid.Nil {
			next.ServeHTTP(w, r)
			return
		}

		// Inspect compact JSON body (without breaking large receipt uploads).
		var bodySnippet []byte
		if r.Body != nil && !strings.HasSuffix(r.URL.Path, "/receipt") {
			cl := r.ContentLength
			if cl <= maxAuditBodyInspectBytes {
				raw, err := io.ReadAll(io.LimitReader(r.Body, maxAuditBodyInspectBytes+1))
				if err == nil {
					r.Body = io.NopCloser(bytes.NewReader(raw))
					if len(raw) <= maxAuditBodyInspectBytes {
						bodySnippet = raw
					}
				}
			}
		}

		preSnap := h.lookupPreSnapshot(r.Context(), claims.TenantID, r.Method, r.URL.Path)

		cw := &statusCapturingWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(cw, r)

		if cw.status < 200 || cw.status >= 300 {
			return
		}

		rc := chi.RouteContext(r.Context())
		if rc == nil {
			return
		}
		pattern := rc.RoutePattern()
		spec, tracked := classifyAuditRoute(r.Method, pattern)
		if !tracked {
			return
		}

		entityID := ""
		if spec.ParamKey != "" {
			entityID = chi.URLParam(r, spec.ParamKey)
		}
		cleanBody := sanitizeBodyMap(bodySnippet)
		summary, severity := buildAuditSummary(spec, preSnap, cleanBody)

		meta := map[string]any{
			"method": r.Method,
			"path":   r.URL.Path,
			"status": cw.status,
		}
		if len(cleanBody) > 0 {
			meta["input"] = cleanBody
		}

		recordCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := h.insertAuditLog(recordCtx, claims.TenantID, claims.UserID, string(claims.Role), spec.Action, spec.EntityType, entityID, severity, summary, meta); err != nil {
			h.logger.Warn("audit log insert failed", "tenant_id", claims.TenantID, "action", spec.Action, "error", err)
		}
	})
}

func (h *Handler) insertAuditLog(
	ctx context.Context,
	tenantID, actorUserID uuid.UUID,
	actorRole, action, entityType, entityID, severity, summary string,
	metadata map[string]any,
) error {
	metaBytes, err := json.Marshal(metadata)
	if err != nil {
		metaBytes = []byte("{}")
	}
	var actorPtr *uuid.UUID
	if actorUserID != uuid.Nil {
		actorPtr = &actorUserID
	}
	return h.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		actorName := ""
		if actorUserID != uuid.Nil {
			_ = tx.QueryRow(ctx, `
				SELECT COALESCE(NULLIF(TRIM(full_name), ''), email)
				FROM users
				WHERE id = $1 AND tenant_id = $2
			`, actorUserID, tenantID).Scan(&actorName)
		}
		if actorName == "" {
			actorName = "Sistem"
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO audit_logs (tenant_id, actor_user_id, actor_name, actor_role, action, entity_type, entity_id, severity, summary, metadata)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb)
		`, tenantID, actorPtr, actorName, actorRole, action, entityType, entityID, severity, summary, metaBytes)
		return err
	})
}

// List handles GET /api/v1/audit-logs (salon_owner only).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	q := r.URL.Query()
	entityType := strings.ToLower(strings.TrimSpace(q.Get("entity_type")))
	onlyCritical := strings.EqualFold(strings.TrimSpace(q.Get("only_critical")), "true") || strings.TrimSpace(q.Get("only_critical")) == "1"
	search := strings.TrimSpace(q.Get("q"))
	dateFrom := strings.TrimSpace(q.Get("date_from"))
	dateTo := strings.TrimSpace(q.Get("date_to"))

	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			if v > 200 {
				v = 200
			}
			limit = v
		}
	}
	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}

	conds := []string{"tenant_id = $1"}
	args := []any{claims.TenantID}
	if entityType != "" && entityType != "all" {
		args = append(args, entityType)
		conds = append(conds, fmt.Sprintf("entity_type = $%d", len(args)))
	}
	if onlyCritical {
		conds = append(conds, "severity = 'critical'")
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		idx := len(args)
		conds = append(conds, fmt.Sprintf("(summary ILIKE $%d OR actor_name ILIKE $%d OR action ILIKE $%d)", idx, idx, idx))
	}
	if dateFrom != "" {
		if parsed, err := time.Parse("2006-01-02", dateFrom); err == nil {
			args = append(args, parsed.Format("2006-01-02"))
			conds = append(conds, fmt.Sprintf("created_at >= $%d::date", len(args)))
		}
	}
	if dateTo != "" {
		if parsed, err := time.Parse("2006-01-02", dateTo); err == nil {
			args = append(args, parsed.AddDate(0, 0, 1).Format("2006-01-02"))
			conds = append(conds, fmt.Sprintf("created_at < $%d::date", len(args)))
		}
	}

	whereClause := strings.Join(conds, " AND ")
	items := make([]EntryDTO, 0)
	var total, criticalCount int

	err := h.db.WithTenantTx(r.Context(), claims.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), fmt.Sprintf(`
			SELECT COUNT(*)::int,
			       COUNT(*) FILTER (WHERE severity = 'critical')::int
			FROM audit_logs
			WHERE %s
		`, whereClause), args...).Scan(&total, &criticalCount); err != nil {
			return err
		}

		argsPaged := append(append([]any{}, args...), limit, offset)
		limIdx := len(args) + 1
		offIdx := len(args) + 2

		rows, err := tx.Query(r.Context(), fmt.Sprintf(`
			SELECT id, actor_user_id, actor_name, actor_role, action, entity_type, entity_id, severity, summary, metadata, created_at
			FROM audit_logs
			WHERE %s
			ORDER BY created_at DESC
			LIMIT $%d OFFSET $%d
		`, whereClause, limIdx, offIdx), argsPaged...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var it EntryDTO
			var rawMeta []byte
			if err := rows.Scan(
				&it.ID, &it.ActorUserID, &it.ActorName, &it.ActorRole,
				&it.Action, &it.EntityType, &it.EntityID, &it.Severity,
				&it.Summary, &rawMeta, &it.CreatedAt,
			); err != nil {
				return err
			}
			if len(rawMeta) > 0 {
				_ = json.Unmarshal(rawMeta, &it.Metadata)
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		h.logger.Error("list audit logs failed", "tenant_id", claims.TenantID, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "denetim günlüğü alınamadı")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items":          items,
		"total":          total,
		"critical_count": criticalCount,
		"limit":          limit,
		"offset":         offset,
		"has_more":       offset+len(items) < total,
	})
}
