package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeIngestControlReader struct {
	page   *ingest.ControlSignalsPage
	err    error
	last   ingest.ControlSignalFilter
	called bool
	caller svc.Caller
}

func (f *fakeIngestControlReader) ListControlSignals(_ context.Context, caller svc.Caller, filter ingest.ControlSignalFilter) (*ingest.ControlSignalsPage, error) {
	f.called = true
	f.caller = caller
	f.last = filter
	return f.page, f.err
}

func TestListControlSignalsContract(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	page := &ingest.ControlSignalsPage{
		Enabled: true, Scope: "shadow:default", OriginID: "origin-a", GeneratedAt: now,
		Health: ingest.ControlHealth{Status: ingest.ControlHealthNeverSeen, Reasons: []string{"never_seen:Watchdog"}, Expected: []ingest.ExpectedControlHealth{}},
		Items:  []ingest.ControlSignalView{{ID: 1, RuleName: "Watchdog", ControlType: "watchdog", State: "firing", Health: "healthy", QualityFlags: []string{}}},
		Total:  1, Page: 2, PageSize: 1,
	}

	t.Run("requires admin", func(t *testing.T) {
		reader := &fakeIngestControlReader{page: page}
		h := NewHandler(nil, nil, nil).WithIngestControl(reader)
		req := httptest.NewRequest(http.MethodGet, "/v1/alerts/control-signals", nil)
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 2, Role: "user"}))
		rec := httptest.NewRecorder()
		h.listControlSignals(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("code = %d, want 403", rec.Code)
		}
		if reader.called {
			t.Fatal("non-admin reached reader")
		}
	})

	t.Run("admin filters and pages", func(t *testing.T) {
		reader := &fakeIngestControlReader{page: page}
		h := NewHandler(nil, nil, nil).WithIngestControl(reader)
		req := httptest.NewRequest(http.MethodGet, "/v1/alerts/control-signals?origin_id=origin-a&cluster_uid=c1&rule=Watchdog&health=healthy&page=2&page_size=1", nil)
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 1, Role: "admin"}))
		rec := httptest.NewRecorder()
		h.listControlSignals(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("code = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		if !reader.called || reader.caller.Role != "admin" {
			t.Fatalf("reader not called with admin caller: %+v", reader)
		}
		if reader.last.OriginID != "origin-a" || reader.last.ClusterUID != "c1" || reader.last.RuleName != "Watchdog" || reader.last.Health != "healthy" || reader.last.Page != 2 || reader.last.PageSize != 1 {
			t.Fatalf("filter = %+v", reader.last)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
		}
		var out ingest.ControlSignalsPage
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !out.Enabled || out.Scope != "shadow:default" || out.Total != 1 || len(out.Items) != 1 || out.Items[0].RuleName != "Watchdog" {
			t.Fatalf("response = %+v", out)
		}
	})

	t.Run("invalid paging rejected", func(t *testing.T) {
		for _, target := range []string{
			"/v1/alerts/control-signals?page=0",
			"/v1/alerts/control-signals?page=x",
			"/v1/alerts/control-signals?page_size=101",
		} {
			reader := &fakeIngestControlReader{page: page}
			h := NewHandler(nil, nil, nil).WithIngestControl(reader)
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 1, Role: "admin"}))
			rec := httptest.NewRecorder()
			h.listControlSignals(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s code = %d, want 400", target, rec.Code)
			}
			if reader.called {
				t.Errorf("%s reached reader", target)
			}
		}
	})

	t.Run("service validation error maps to 400", func(t *testing.T) {
		reader := &fakeIngestControlReader{err: errs.ErrInvalid}
		h := NewHandler(nil, nil, nil).WithIngestControl(reader)
		req := httptest.NewRequest(http.MethodGet, "/v1/alerts/control-signals?health=bogus", nil)
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 1, Role: "admin"}))
		rec := httptest.NewRecorder()
		h.listControlSignals(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("code = %d, want 400", rec.Code)
		}
	})

	t.Run("route registered only when wired", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		router := buildRouter(h, &tenantctx.Tenant{UserID: 1, Role: "admin"})
		req := httptest.NewRequest(http.MethodGet, "/v1/alerts/control-signals", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unwired code = %d, want 404", rec.Code)
		}
		reader := &fakeIngestControlReader{page: page}
		h.WithIngestControl(reader)
		router = buildRouter(h, &tenantctx.Tenant{UserID: 1, Role: "admin"})
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("wired code = %d, want 200", rec.Code)
		}
	})
}
