package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestMiddlewareAttachesClaimsAndKeepsUserTokensLegacy(t *testing.T) {
	signer := NewSigner("test-secret", time.Minute, time.Hour)
	token, err := signer.SignAccess(Claims{UserID: 7, Email: "a@b.c", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFrom(r.Context())
		if !ok || claims.UserID != 7 || claims.Kind != "" {
			t.Fatalf("claims = %+v, ok=%v", claims, ok)
		}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	Middleware(signer)(next).ServeHTTP(httptest.NewRecorder(), req)
}

func TestMiddlewarePropagatesAndRejectsInvalidTenantClaim(t *testing.T) {
	signer := NewSigner("test-secret", time.Minute, time.Hour)
	token, err := signer.SignAccess(Claims{UserID: 7, Email: "a@b.c", Role: "user", TenantID: "tenant-a"})
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenant, ok := tenantctx.From(r.Context())
		if !ok || tenant.TenantID != "tenant-a" {
			t.Fatalf("tenant = %+v, ok=%v", tenant, ok)
		}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	Middleware(signer)(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid tenant claim status = %d", rec.Code)
	}

	bad, err := signer.SignAccess(Claims{UserID: 7, Role: "user", TenantID: "bad tenant!"})
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+bad)
	rec = httptest.NewRecorder()
	Middleware(signer)(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid tenant claim status = %d, want 401", rec.Code)
	}
}
