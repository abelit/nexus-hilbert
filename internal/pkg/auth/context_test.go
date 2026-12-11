package auth

import "testing"

func TestClaimsContextRoundTrip(t *testing.T) {
	want := &Claims{Kind: "api", Scopes: []string{"cmdb:read"}, TokenID: "abc"}
	got, ok := ClaimsFrom(WithClaims(t.Context(), want))
	if !ok || got.Kind != "api" || got.TokenID != "abc" || len(got.Scopes) != 1 {
		t.Fatalf("claims = %+v, ok=%v", got, ok)
	}
}
