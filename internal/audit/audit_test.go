package audit

import (
	"net/http"
	"strings"
	"testing"
)

func TestClassifyAuditRoute(t *testing.T) {
	spec, ok := classifyAuditRoute(http.MethodDelete, "/api/v1/finance/payments/{id}")
	if !ok || spec.Severity != "critical" || spec.Action != "payment.delete" {
		t.Fatalf("unexpected spec for payment delete: ok=%v spec=%+v", ok, spec)
	}
	spec, ok = classifyAuditRoute(http.MethodPatch, "/api/v1/customers/{id}/sessions/{eventId}")
	if !ok || spec.Severity != "critical" || spec.Action != "session.update" {
		t.Fatalf("unexpected spec for session update: ok=%v spec=%+v", ok, spec)
	}
	if _, ok := classifyAuditRoute(http.MethodGet, "/api/v1/customers"); ok {
		t.Fatalf("GET routes must not be classified as audit mutations")
	}
}

func TestSanitizeBodyMap_StripsSecrets(t *testing.T) {
	raw := []byte(`{"password":"secret","receipt_data":"data:image/png;base64,AAA","amount":1250.5,"note":"İade"}`)
	clean := sanitizeBodyMap(raw)
	if _, exists := clean["password"]; exists {
		t.Fatalf("password must be stripped from audit metadata")
	}
	if _, exists := clean["receipt_data"]; exists {
		t.Fatalf("receipt_data must be stripped from audit metadata")
	}
	if clean["amount"] != 1250.5 || clean["note"] != "İade" {
		t.Fatalf("expected safe fields preserved, got %+v", clean)
	}
}

func TestBuildAuditSummary_ElevatesPriceEditToCritical(t *testing.T) {
	spec, _ := classifyAuditRoute(http.MethodPatch, "/api/v1/packages/{id}")
	summary, sev := buildAuditSummary(spec, "Ayşe Yılmaz • Lazer", map[string]any{"package_price": 5000.0})
	if sev != "critical" {
		t.Fatalf("expected package price edit to elevate severity to critical, got %s", sev)
	}
	if !strings.Contains(summary, "Ayşe Yılmaz") || !strings.Contains(summary, "5000.00") {
		t.Fatalf("unexpected summary: %s", summary)
	}
}
