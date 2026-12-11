package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
