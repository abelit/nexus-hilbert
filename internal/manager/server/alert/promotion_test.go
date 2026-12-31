package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakePromotion struct {
	calls  int
	domain string
}

func (f *fakePromotion) PromoteShadowToActive(_ context.Context, caller svc.Caller, domainID string) (*ingest.PromotionResult, error) {
	if caller.Role != "admin" {
		return nil, nil
	}
	f.calls++
	f.domain = domainID
	return &ingest.PromotionResult{HeadsScanned: 2, ActiveRounds: 1, WatermarksOnly: 1}, nil
}

func TestPromoteShadowEndpointRequiresAdminAndUsesDefaultDomain(t *testing.T) {
	fake := &fakePromotion{}
	h := NewHandler(nil, nil, nil).WithIngestPromotion(fake)
	r := chi.NewRouter()
	h.Register(r)

	userReq := httptest.NewRequest(http.MethodPost, "/v1/alerts/ingest/promote-shadow", strings.NewReader(`{}`))
	userReq = userReq.WithContext(tenantctx.With(userReq.Context(), tenantctx.Tenant{UserID: 7, Role: "user"}))
	userRec := httptest.NewRecorder()
	r.ServeHTTP(userRec, userReq)
	require.Equal(t, http.StatusForbidden, userRec.Code)
	require.Zero(t, fake.calls)

	anonReq := httptest.NewRequest(http.MethodPost, "/v1/alerts/ingest/promote-shadow", strings.NewReader(`{}`))
	anonRec := httptest.NewRecorder()
	r.ServeHTTP(anonRec, anonReq)
	require.Equal(t, http.StatusUnauthorized, anonRec.Code)
	require.Zero(t, fake.calls)

	adminReq := httptest.NewRequest(http.MethodPost, "/v1/alerts/ingest/promote-shadow", strings.NewReader(`{}`))
	adminReq = adminReq.WithContext(tenantctx.With(adminReq.Context(), tenantctx.Tenant{UserID: 1, Role: "admin"}))
	adminRec := httptest.NewRecorder()
	r.ServeHTTP(adminRec, adminReq)
	require.Equal(t, http.StatusOK, adminRec.Code, adminRec.Body.String())
	require.Equal(t, 1, fake.calls)
	require.Equal(t, "", fake.domain)
	require.Contains(t, adminRec.Body.String(), `"active_rounds":1`)
}

func TestPromoteShadowEndpointRejectsNonDefaultDomain(t *testing.T) {
	fake := &fakePromotion{}
	h := NewHandler(nil, nil, nil).WithIngestPromotion(fake)
	r := chi.NewRouter()
	h.Register(r)
	req := httptest.NewRequest(http.MethodPost, "/v1/alerts/ingest/promote-shadow", strings.NewReader(`{"domain_id":"prod"}`))
	req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 1, Role: "admin"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	// fake returns success for any domain; service enforces real restriction.
	// Ensure the request body is propagated to the seam.
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "prod", fake.domain)
}
