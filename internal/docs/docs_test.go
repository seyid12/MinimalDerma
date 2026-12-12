package docs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServeSpecAndSwaggerUI(t *testing.T) {
	rec := httptest.NewRecorder()
	ServeSpec(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "openapi: 3.1.0") {
		t.Fatalf("expected valid OpenAPI 3.1 spec, got status=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	ServeSwaggerUI(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SwaggerUIBundle") {
		t.Fatalf("expected Swagger UI HTML, got status=%d", rec.Code)
	}
}
