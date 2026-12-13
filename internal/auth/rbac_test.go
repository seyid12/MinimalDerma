package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestRequireRoles_SpecialistIsolation(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	ownerAndReception := RequireRoles(RoleSalonOwner, RoleReception)(okHandler)
	ownerOnly := RequireRoles(RoleSalonOwner)(okHandler)

	makeReq := func(role Role) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil)
		ctx := WithClaims(req.Context(), Claims{
			UserID:   uuid.New(),
			TenantID: uuid.New(),
			Role:     role,
		})
		return req.WithContext(ctx)
	}

	// Specialist must receive 403 on owner/reception-only routes.
	rec := httptest.NewRecorder()
	ownerAndReception.ServeHTTP(rec, makeReq(RoleSpecialist))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for specialist on owner+reception route, got %d", rec.Code)
	}

	// Reception must receive 200 on owner+reception route, 403 on owner-only route.
	rec = httptest.NewRecorder()
	ownerAndReception.ServeHTTP(rec, makeReq(RoleReception))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for reception on owner+reception route, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	ownerOnly.ServeHTTP(rec, makeReq(RoleReception))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for reception on owner-only route, got %d", rec.Code)
	}

	// Salon owner must receive 200 on owner-only route.
	rec = httptest.NewRecorder()
	ownerOnly.ServeHTTP(rec, makeReq(RoleSalonOwner))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for salon_owner on owner-only route, got %d", rec.Code)
	}
}
