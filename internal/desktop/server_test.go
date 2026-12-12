package desktop

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"salon-saas/internal/localstore"
)

func doReq(t *testing.T, handler http.Handler, method, path string, body any, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "fetch")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestDesktopEndToEndWorkflow(t *testing.T) {
	st, err := localstore.Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	srv, err := NewServer(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	h := srv.Router()

	// 1. Initial config reports desktop_mode + needs_setup.
	cfgRec := doReq(t, h, http.MethodGet, "/api/v1/auth/config", nil, nil)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("config status=%d", cfgRec.Code)
	}
	var cfg map[string]any
	_ = json.Unmarshal(cfgRec.Body.Bytes(), &cfg)
	if cfg["desktop_mode"] != true || cfg["needs_setup"] != true {
		t.Fatalf("unexpected auth config: %+v", cfg)
	}

	// 2. Setup local password -> sets HttpOnly session cookie.
	setupRec := doReq(t, h, http.MethodPost, "/api/v1/auth/desktop-setup", map[string]string{
		"salon_name": "Aura Güzellik",
		"password":   "123456",
	}, nil)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	cookies := setupRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after setup")
	}

	// 3. Create service + seed default zones + create customer.
	svcRec := doReq(t, h, http.MethodPost, "/api/v1/services", map[string]any{
		"name":     "Alexandrite Lazer",
		"category": "laser_epilation",
		"price":    0,
	}, cookies)
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create service failed: %d %s", svcRec.Code, svcRec.Body.String())
	}
	var svc struct{ ID string }
	_ = json.Unmarshal(svcRec.Body.Bytes(), &svc)

	seedRec := doReq(t, h, http.MethodPost, "/api/v1/zones/seed-defaults", map[string]any{}, cookies)
	if seedRec.Code != http.StatusOK {
		t.Fatalf("seed zones failed: %d", seedRec.Code)
	}

	custRec := doReq(t, h, http.MethodPost, "/api/v1/customers", map[string]any{
		"full_name": "Ayşe Yılmaz",
		"phone":     "+905551234567",
	}, cookies)
	if custRec.Code != http.StatusCreated {
		t.Fatalf("create customer failed: %d %s", custRec.Code, custRec.Body.String())
	}
	var cust struct{ ID string }
	_ = json.Unmarshal(custRec.Body.Bytes(), &cust)

	// 4. Create package sale with down payment + 2 installments.
	saleRec := doReq(t, h, http.MethodPost, "/api/v1/finance/package-sales", map[string]any{
		"customer_id":       cust.ID,
		"service_id":        svc.ID,
		"zone_names":        []string{"Tam Bacak"},
		"total_sessions":    4,
		"package_price":     4000,
		"down_payment":      1000,
		"installment_count": 2,
		"first_due_date":    "2026-12-07",
		"initial_splits":    []map[string]any{{"method": "cash", "amount": 1000}},
	}, cookies)
	if saleRec.Code != http.StatusCreated {
		t.Fatalf("package sale failed: %d %s", saleRec.Code, saleRec.Body.String())
	}

	// 5. Save digital form with PNG signature and reject SVG XSS.
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	validSig := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	formRec := doReq(t, h, http.MethodPost, "/api/v1/customers/"+cust.ID+"/forms", map[string]any{
		"form_type":          "general_consent",
		"title":              "Genel Onam",
		"payload":            map[string]any{"date": "2026-12-07"},
		"customer_signature": validSig,
	}, cookies)
	if formRec.Code != http.StatusCreated {
		t.Fatalf("create form failed: %d %s", formRec.Code, formRec.Body.String())
	}

	badFormRec := doReq(t, h, http.MethodPost, "/api/v1/customers/"+cust.ID+"/forms", map[string]any{
		"form_type":          "general_consent",
		"customer_signature": "data:image/svg+xml;base64,PHN2Zz4=",
	}, cookies)
	if badFormRec.Code != http.StatusBadRequest {
		t.Fatalf("expected SVG signature rejected, got %d", badFormRec.Code)
	}

	// 6. Export backup JSON cleanly.
	bkpRec := doReq(t, h, http.MethodGet, "/api/v1/desktop/backup", nil, cookies)
	if bkpRec.Code != http.StatusOK || len(bkpRec.Body.Bytes()) < 50 {
		t.Fatalf("backup download failed: %d", bkpRec.Code)
	}

	// 7. Reset salon: wipes data, invalidates old cookie, and returns to needs_setup.
	resetRec := doReq(t, h, http.MethodPost, "/api/v1/desktop/reset", map[string]any{}, cookies)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
	meAfter := doReq(t, h, http.MethodGet, "/api/v1/auth/me", nil, cookies)
	if meAfter.Code != http.StatusUnauthorized {
		t.Fatalf("expected old session rejected after reset, got %d", meAfter.Code)
	}
	cfgAfter := doReq(t, h, http.MethodGet, "/api/v1/auth/config", nil, nil)
	var cfg2 map[string]any
	_ = json.Unmarshal(cfgAfter.Body.Bytes(), &cfg2)
	if cfg2["needs_setup"] != true {
		t.Fatalf("expected needs_setup=true after reset, got %+v", cfg2)
	}
}
