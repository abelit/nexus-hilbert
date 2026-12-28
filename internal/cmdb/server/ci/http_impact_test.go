package ci

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
)

func TestImpactRouteRejectsMalformedQuery(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	for _, body := range []string{
		`{"start_ci_id":`,
		`{"start_ci_id":1,"unexpected":true}`,
		`{"start_ci_id":1}{"extra":true}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/cmdb/impact", strings.NewReader(body))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400 (resp: %s)", body, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/cmdb/impact", strings.NewReader(`{"start_ci_id":1}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unwired impact status = %d, want 501", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/cmdb/impact", strings.NewReader(`{"start_ci_id":1,"include_structural_ancestors":false}`))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("structural ancestor flag status = %d, want 501 (resp: %s)", rec.Code, rec.Body.String())
	}
}

func TestQualityRouteUnwiredReturnsNotImplemented(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/quality", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestQualityHistoryAndSnapshotAuth(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/quality/history", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("history status = %d, want 501", rec.Code)
	}
	snap := httptest.NewRequest(http.MethodPost, "/v1/cmdb/quality/snapshots", nil)
	snapRec := httptest.NewRecorder()
	r.ServeHTTP(snapRec, snap)
	if snapRec.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot without caller status = %d, want 401", snapRec.Code)
	}
}

func TestQualityFindingsRouteValidatesThresholds(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/quality/findings?max_host_missing_ratio=2", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid threshold status = %d, want 400 (resp: %s)", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/cmdb/quality/findings", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unwired findings status = %d, want 501", rec.Code)
	}
}
