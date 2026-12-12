package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"salon-saas/internal/admin"
	"salon-saas/internal/analytics"
	"salon-saas/internal/appointment"
	"salon-saas/internal/auth"
	"salon-saas/internal/crypto"
	"salon-saas/internal/database"
	"salon-saas/internal/finance"
	"salon-saas/internal/middleware"
	"salon-saas/internal/observability"
	"salon-saas/internal/salon"
	"salon-saas/internal/worker"
	"salon-saas/migrations"
)

func apiReq(t *testing.T, handler http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	req.RemoteAddr = "127.0.0.1:45000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "fetch")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestPostgresIntegration_RLS_Bundles_Overpayment_Archive_Pagination(t *testing.T) {
	appURL := os.Getenv("TEST_DATABASE_URL")
	if appURL == "" {
		t.Skip("set TEST_DATABASE_URL (and optionally TEST_MIGRATION_DATABASE_URL) to run PostgreSQL integration tests")
	}
	migURL := os.Getenv("TEST_MIGRATION_DATABASE_URL")
	if migURL == "" {
		migURL = appURL
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// 1. Run all embedded SQL migrations (000001..000021) using admin/migration connection.
	migDB, err := database.New(ctx, database.Config{URL: migURL, MaxConns: 2, MinConns: 1})
	if err != nil {
		t.Fatalf("connect migration db: %v", err)
	}
	if err := database.RunMigrations(ctx, migDB, migrations.Files); err != nil {
		migDB.Close()
		t.Fatalf("run migrations: %v", err)
	}
	migDB.Close()

	// 2. Connect runtime pool (non-superuser salon_app role in CI so FORCE RLS is enforced).
	db, err := database.New(ctx, database.Config{URL: appURL, MaxConns: 10, MinConns: 1})
	if err != nil {
		t.Fatalf("connect runtime db: %v", err)
	}
	defer db.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	encryptor, err := crypto.NewEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("init encryptor: %v", err)
	}
	jwtSecret := "integration-test-jwt-secret-key-at-least-32-chars"
	tm := auth.NewTokenManager(jwtSecret, time.Hour)
	authH := auth.NewHandler(db, tm, logger).WithRegistrationPolicy(true, "").WithSecureCookies(false)
	adminH := admin.NewHandler(db, "integration-super-admin-key-2026", jwtSecret, false, logger)
	salonH := salon.NewHandler(db, encryptor, logger)
	apptSvc := appointment.NewService(db)
	apptH := appointment.NewHandler(apptSvc, logger)
	analyticsH := analytics.NewHandler(db, logger)
	finSvc := finance.NewService(db)
	finH := finance.NewHandler(finSvc, logger)
	workerH := worker.NewAdminHandler(db, logger)

	ipRL := middleware.NewRateLimiter(1000, 1000)
	defer ipRL.Close()
	authRL := middleware.NewRateLimiter(1000, 1000)
	defer authRL.Close()
	tenantRL := middleware.NewRateLimiter(1000, 1000)
	defer tenantRL.Close()

	router := buildRouter(
		db, tm, authH, authH.ValidateSession, adminH, salonH, apptH, analyticsH, finH, workerH, nil,
		ipRL, authRL, tenantRL, nil, observability.NewMetrics(db, "metrics-token"), false, logger,
	)

	// 3. Register two completely independent tenants (Salon A and Salon B) to prove strict RLS isolation.
	runSuffix := uuid.NewString()[:8]
	registerSalon := func(name, slug, email string) (string, string) {
		t.Helper()
		rec := apiReq(t, router, http.MethodPost, "/api/v1/auth/register-tenant", map[string]any{
			"salon_name":      name,
			"slug":            slug,
			"timezone":        "Europe/Istanbul",
			"owner_full_name": name + " Sahibi",
			"owner_email":     email,
			"password":        "StrongPass123!",
		}, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("register tenant %s failed: %d %s", slug, rec.Code, rec.Body.String())
		}
		var out struct {
			AccessToken string `json:"access_token"`
			User        struct {
				TenantID string `json:"tenant_id"`
			} `json:"user"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode register response: %v", err)
		}
		return out.AccessToken, out.User.TenantID
	}

	tokenA, tenantA := registerSalon("Salon Alpha", "salon-alpha-"+runSuffix, "alpha-"+runSuffix+"@test.local")
	tokenB, _ := registerSalon("Salon Beta", "salon-beta-"+runSuffix, "beta-"+runSuffix+"@test.local")

	// 4. Create services with sub-types in Salon A + PATCH sub-types.
	var skinSvc, laserSvc struct {
		ID       string   `json:"id"`
		SubTypes []string `json:"sub_types"`
	}
	svcRec := apiReq(t, router, http.MethodPost, "/api/v1/services", map[string]any{
		"name":         "Cilt Bakımı",
		"category":     "skin_care",
		"sub_types":    []string{" Hydrafacial ", "Klasik Bakım", "hydrafacial"},
		"pricing_mode": "fixed",
		"duration_min": 45,
		"price":        0,
	}, tokenA)
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create skin service: %d %s", svcRec.Code, svcRec.Body.String())
	}
	_ = json.Unmarshal(svcRec.Body.Bytes(), &skinSvc)
	if len(skinSvc.SubTypes) != 2 {
		t.Fatalf("expected 2 deduplicated sub_types, got %+v", skinSvc.SubTypes)
	}

	patchSvc := apiReq(t, router, http.MethodPatch, "/api/v1/services/"+skinSvc.ID, map[string]any{
		"has_sub_types": true,
		"sub_types":     []string{"Hydrafacial", "Dermapen"},
	}, tokenA)
	if patchSvc.Code != http.StatusOK {
		t.Fatalf("patch service sub_types: %d %s", patchSvc.Code, patchSvc.Body.String())
	}

	laserRec := apiReq(t, router, http.MethodPost, "/api/v1/services", map[string]any{
		"name":           "Buz Lazer",
		"category":       "laser_epilation",
		"supports_zones": true,
		"pricing_mode":   "fixed",
		"duration_min":   30,
		"price":          0,
	}, tokenA)
	if laserRec.Code != http.StatusCreated {
		t.Fatalf("create laser service: %d %s", laserRec.Code, laserRec.Body.String())
	}
	_ = json.Unmarshal(laserRec.Body.Bytes(), &laserSvc)

	// Create 1 customer in Salon B for cross-tenant isolation testing.
	custBRec := apiReq(t, router, http.MethodPost, "/api/v1/customers", map[string]any{
		"full_name": "Beta Gizli Müşteri",
		"phone":     "+905399990001",
	}, tokenB)
	if custBRec.Code != http.StatusCreated {
		t.Fatalf("create Salon B customer: %d %s", custBRec.Code, custBRec.Body.String())
	}
	var custB struct{ ID string }
	_ = json.Unmarshal(custBRec.Body.Bytes(), &custB)

	// Prove Salon A CANNOT access Salon B's customer directly (RLS must block -> 404).
	crossGet := apiReq(t, router, http.MethodGet, "/api/v1/customers/"+custB.ID, nil, tokenA)
	if crossGet.Code != http.StatusNotFound {
		t.Fatalf("RLS VIOLATION: Salon A fetched Salon B customer %s with status %d", custB.ID, crossGet.Code)
	}

	// 5. Multi-service + multi-subtype bundle create -> edit (rebalance installments) -> delete.
	custARec := apiReq(t, router, http.MethodPost, "/api/v1/customers", map[string]any{
		"full_name": "Ayşe Bundle",
		"phone":     "+905311112201",
	}, tokenA)
	if custARec.Code != http.StatusCreated {
		t.Fatalf("create Salon A customer: %d %s", custARec.Code, custARec.Body.String())
	}
	var custA struct{ ID string }
	_ = json.Unmarshal(custARec.Body.Bytes(), &custA)

	bundleSale := apiReq(t, router, http.MethodPost, "/api/v1/finance/package-sales", map[string]any{
		"customer_id":       custA.ID,
		"down_payment":      2000,
		"installment_count": 4,
		"first_due_date":    "2027-01-15",
		"initial_splits":    []map[string]any{{"method": "cash", "amount": 2000}},
		"items": []map[string]any{
			{"service_id": skinSvc.ID, "sub_type": "Hydrafacial", "total_sessions": 4, "package_price": 3000},
			{"service_id": skinSvc.ID, "sub_type": "Dermapen", "total_sessions": 4, "package_price": 2000},
			{"service_id": laserSvc.ID, "zone_names": []string{"Tam Bacak"}, "total_sessions": 6, "package_price": 5000},
		},
	}, tokenA)
	if bundleSale.Code != http.StatusCreated {
		t.Fatalf("bundle sale failed: %d %s", bundleSale.Code, bundleSale.Body.String())
	}
	var saleOut struct {
		ID         string   `json:"id"`
		BundleID   string   `json:"bundle_id"`
		PackageIDs []string `json:"package_ids"`
		Total      float64  `json:"total_amount"`
	}
	_ = json.Unmarshal(bundleSale.Body.Bytes(), &saleOut)
	if saleOut.BundleID == "" || len(saleOut.PackageIDs) != 3 || saleOut.Total != 10000 {
		t.Fatalf("unexpected bundle sale response: %+v", saleOut)
	}

	// Edit bundle: drop Dermapen, change total 10000 -> 8000 (2000 paid + 4x 1500 unpaid).
	editBundle := apiReq(t, router, http.MethodPut, "/api/v1/packages/bundles/"+saleOut.BundleID, map[string]any{
		"items": []map[string]any{
			{"id": saleOut.PackageIDs[0], "service_id": skinSvc.ID, "sub_type": "Hydrafacial", "total_sessions": 4, "remaining_sessions": 4, "package_price": 4000},
			{"id": saleOut.PackageIDs[2], "service_id": laserSvc.ID, "zone_names": []string{"Tam Bacak"}, "total_sessions": 6, "remaining_sessions": 6, "package_price": 4000},
		},
	}, tokenA)
	if editBundle.Code != http.StatusOK {
		t.Fatalf("edit bundle failed: %d %s", editBundle.Code, editBundle.Body.String())
	}

	recsCheck := apiReq(t, router, http.MethodGet, "/api/v1/finance/receivables?customer_id="+custA.ID+"&only_open=false", nil, tokenA)
	var recsResp struct {
		Items []struct {
			TotalAmount  float64 `json:"total_amount"`
			Installments []struct {
				Amount float64 `json:"amount"`
				Status string  `json:"status"`
			} `json:"installments"`
		} `json:"items"`
	}
	_ = json.Unmarshal(recsCheck.Body.Bytes(), &recsResp)
	if len(recsResp.Items) != 1 || recsResp.Items[0].TotalAmount != 8000 {
		t.Fatalf("expected updated bundle receivable 8000, got %+v", recsResp.Items)
	}
	for _, inst := range recsResp.Items[0].Installments {
		if inst.Status != "paid" && math.Abs(inst.Amount-1500) > 0.01 {
			t.Fatalf("expected rebalanced unpaid installment 1500, got %.2f", inst.Amount)
		}
	}

	// Salon B MUST NOT be able to delete Salon A's bundle (RLS).
	crossDel := apiReq(t, router, http.MethodDelete, "/api/v1/packages/bundles/"+saleOut.BundleID, nil, tokenB)
	if crossDel.Code == http.StatusOK {
		t.Fatalf("RLS VIOLATION: Salon B deleted Salon A bundle!")
	}

	// Salon A deletes its bundle cleanly.
	delBundle := apiReq(t, router, http.MethodDelete, "/api/v1/packages/bundles/"+saleOut.BundleID, nil, tokenA)
	if delBundle.Code != http.StatusOK {
		t.Fatalf("delete bundle failed: %d %s", delBundle.Code, delBundle.Body.String())
	}

	// 6. Overpayment cascade + auto-archive workflow.
	archCustRec := apiReq(t, router, http.MethodPost, "/api/v1/customers", map[string]any{
		"full_name": "Selin Arşiv",
		"phone":     "+905311112202",
	}, tokenA)
	var archCust struct{ ID string }
	_ = json.Unmarshal(archCustRec.Body.Bytes(), &archCust)

	singleSale := apiReq(t, router, http.MethodPost, "/api/v1/finance/package-sales", map[string]any{
		"customer_id":       archCust.ID,
		"service_id":        skinSvc.ID,
		"sub_type":          "Hydrafacial",
		"total_sessions":    2,
		"package_price":     3000,
		"down_payment":      0,
		"installment_count": 3,
		"first_due_date":    "2027-01-15",
	}, tokenA)
	if singleSale.Code != http.StatusCreated {
		t.Fatalf("single sale failed: %d %s", singleSale.Code, singleSale.Body.String())
	}
	var sOut struct {
		ID        string `json:"id"`
		PackageID string `json:"package_id"`
	}
	_ = json.Unmarshal(singleSale.Body.Bytes(), &sOut)

	// Pay 2500 on 3x1000 -> closes #1 and #2, leaves #3 partial (500/1000).
	overPay := apiReq(t, router, http.MethodPost, "/api/v1/finance/payments", map[string]any{
		"receivable_id": sOut.ID,
		"splits":        []map[string]any{{"method": "credit_card", "amount": 2500}},
	}, tokenA)
	if overPay.Code != http.StatusCreated {
		t.Fatalf("overpay 2500 failed: %d %s", overPay.Code, overPay.Body.String())
	}

	// Use both sessions -> still NOT archived because 500 remains unpaid.
	for i := 0; i < 2; i++ {
		u := apiReq(t, router, http.MethodPost, "/api/v1/packages/"+sOut.PackageID+"/use-session", map[string]any{"note": "seans"}, tokenA)
		if u.Code != http.StatusOK {
			t.Fatalf("use-session %d failed: %d %s", i+1, u.Code, u.Body.String())
		}
	}
	archBefore := apiReq(t, router, http.MethodGet, "/api/v1/packages/archived", nil, tokenA)
	var archList struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(archBefore.Body.Bytes(), &archList)
	if archList.Total != 0 {
		t.Fatalf("expected 0 archived packages before final payment, got %d", archList.Total)
	}

	// Pay final 500 -> package & customer automatically archive!
	finalPay := apiReq(t, router, http.MethodPost, "/api/v1/finance/payments", map[string]any{
		"receivable_id": sOut.ID,
		"splits":        []map[string]any{{"method": "cash", "amount": 500}},
	}, tokenA)
	if finalPay.Code != http.StatusCreated {
		t.Fatalf("final pay 500 failed: %d %s", finalPay.Code, finalPay.Body.String())
	}

	archAfter := apiReq(t, router, http.MethodGet, "/api/v1/packages/archived", nil, tokenA)
	_ = json.Unmarshal(archAfter.Body.Bytes(), &archList)
	if archList.Total != 1 {
		t.Fatalf("expected 1 archived package after full completion, got %d", archList.Total)
	}

	// 7. Pagination & Dashboard Summary beyond 100 customers (verifies LIMIT 100 removal in PostgreSQL).
	const extraCustomers = 108 // + 1 active custA = 109 active + 1 archived = 110 total in Salon A
	overdueCustName := "Müşteri-108 Gecikmiş"
	var overdueCustID string
	for i := 1; i <= extraCustomers; i++ {
		name := fmt.Sprintf("Müşteri-%03d", i)
		if i == extraCustomers {
			name = overdueCustName
		}
		cRec := apiReq(t, router, http.MethodPost, "/api/v1/customers", map[string]any{
			"full_name": name,
			"phone":     fmt.Sprintf("+90532%07d", i),
		}, tokenA)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("seed customer %d failed: %d %s", i, cRec.Code, cRec.Body.String())
		}
		if i == extraCustomers {
			var c struct{ ID string }
			_ = json.Unmarshal(cRec.Body.Bytes(), &c)
			overdueCustID = c.ID
		}
	}

	// Give customer #108 an overdue installment (due yesterday).
	yesterday := time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	ovSale := apiReq(t, router, http.MethodPost, "/api/v1/finance/package-sales", map[string]any{
		"customer_id":       overdueCustID,
		"service_id":        laserSvc.ID,
		"total_sessions":    6,
		"package_price":     1800,
		"down_payment":      0,
		"installment_count": 2,
		"first_due_date":    yesterday,
	}, tokenA)
	if ovSale.Code != http.StatusCreated {
		t.Fatalf("seed overdue sale failed: %d %s", ovSale.Code, ovSale.Body.String())
	}

	// Dashboard summary for Salon A must report exact >100 counts; Salon B must still report only its 1 customer!
	sumA := apiReq(t, router, http.MethodGet, "/api/v1/dashboard/summary", nil, tokenA)
	if sumA.Code != http.StatusOK {
		t.Fatalf("dashboard summary A failed: %d %s", sumA.Code, sumA.Body.String())
	}
	var smA struct {
		ActiveCustomers         int     `json:"active_customers"`
		ArchivedCustomers       int     `json:"archived_customers"`
		TotalCustomers          int     `json:"total_customers"`
		TotalRemainingSessions  int     `json:"total_remaining_sessions"`
		OverdueInstallmentCount int     `json:"overdue_installment_count"`
		UrgentAmount            float64 `json:"urgent_amount"`
		ArchivedPackagesCount   int     `json:"archived_packages_count"`
	}
	_ = json.Unmarshal(sumA.Body.Bytes(), &smA)
	if smA.ActiveCustomers != 109 || smA.ArchivedCustomers != 1 || smA.TotalCustomers != 110 || smA.OverdueInstallmentCount != 1 || smA.UrgentAmount != 900 || smA.ArchivedPackagesCount != 1 {
		t.Fatalf("unexpected Salon A dashboard summary (tenant=%s): %+v", tenantA, smA)
	}

	sumB := apiReq(t, router, http.MethodGet, "/api/v1/dashboard/summary", nil, tokenB)
	var smB struct {
		ActiveCustomers int `json:"active_customers"`
		TotalCustomers  int `json:"total_customers"`
	}
	_ = json.Unmarshal(sumB.Body.Bytes(), &smB)
	if smB.ActiveCustomers != 1 || smB.TotalCustomers != 1 {
		t.Fatalf("RLS VIOLATION on dashboard summary for Salon B: %+v", smB)
	}

	// Page 1 (limit 50) must return overdue customer FIRST; Page 3 (offset 100) must return remaining 9 active customers.
	p1 := apiReq(t, router, http.MethodGet, "/api/v1/customers?filter=active&limit=50&offset=0", nil, tokenA)
	var pageOut struct {
		Items []struct {
			FullName     string `json:"full_name"`
			OverdueCount int    `json:"overdue_count"`
		} `json:"items"`
		Total   int  `json:"total"`
		HasMore bool `json:"has_more"`
	}
	_ = json.Unmarshal(p1.Body.Bytes(), &pageOut)
	if pageOut.Total != 109 || len(pageOut.Items) != 50 || !pageOut.HasMore {
		t.Fatalf("unexpected page 1 metadata: total=%d len=%d has_more=%v", pageOut.Total, len(pageOut.Items), pageOut.HasMore)
	}
	if pageOut.Items[0].FullName != overdueCustName || pageOut.Items[0].OverdueCount != 1 {
		t.Fatalf("expected overdue customer sorted first on page 1, got %+v", pageOut.Items[0])
	}

	p3 := apiReq(t, router, http.MethodGet, "/api/v1/customers?filter=active&limit=50&offset=100", nil, tokenA)
	_ = json.Unmarshal(p3.Body.Bytes(), &pageOut)
	if pageOut.Total != 109 || len(pageOut.Items) != 9 || pageOut.HasMore {
		t.Fatalf("unexpected page 3 metadata: total=%d len=%d has_more=%v", pageOut.Total, len(pageOut.Items), pageOut.HasMore)
	}

	// Server-side overdue installments endpoint must surface the overdue row with exact tab counts.
	instRec := apiReq(t, router, http.MethodGet, "/api/v1/finance/installments?filter=overdue&limit=50&offset=0", nil, tokenA)
	if instRec.Code != http.StatusOK {
		t.Fatalf("list installments failed: %d %s", instRec.Code, instRec.Body.String())
	}
	var instOut struct {
		Total       int     `json:"total"`
		TotalAmount float64 `json:"total_amount"`
		Counts      struct {
			Overdue int `json:"overdue"`
			Open    int `json:"open"`
			Paid    int `json:"paid"`
		} `json:"counts"`
	}
	_ = json.Unmarshal(instRec.Body.Bytes(), &instOut)
	if instOut.Total != 1 || instOut.TotalAmount != 900 || instOut.Counts.Overdue != 1 || instOut.Counts.Open != 2 {
		t.Fatalf("unexpected overdue installments response: %+v", instOut)
	}
}
