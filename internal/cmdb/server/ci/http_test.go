package ci

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestWriteResponseKeepsTheCreateShapeAndReportsUpdateChanges(t *testing.T) {
	create := writeResponse(&cibiz.WriteResult{
		CIID: 1, Created: true,
		Changes: []cibiz.Change{{AttrID: 10, New: "web-01"}},
	})
	if _, ok := create["changes"]; ok {
		t.Fatalf("create response = %+v, want no changes key", create)
	}
	update := writeResponse(&cibiz.WriteResult{
		CIID:    1,
		Changes: []cibiz.Change{{AttrID: 10, Old: "web-00", New: "web-01"}},
	})
	changes, ok := update["changes"].([]map[string]any)
	if !ok || len(changes) != 1 || changes[0]["attr_id"] != model.ID(10) {
		t.Fatalf("update response = %+v", update)
	}
}

func TestPasswordRevealRouteIsAdminGated(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)

	cases := []struct {
		name string
		ctx  *tenantctx.Tenant
		want int
	}{
		{name: "no caller identity", want: http.StatusUnauthorized},
		{name: "ordinary user", ctx: &tenantctx.Tenant{UserID: 8, Role: "user"}, want: http.StatusForbidden},
		{name: "viewer", ctx: &tenantctx.Tenant{UserID: 9, Role: "viewer"}, want: http.StatusForbidden},
		// Passing the admin gate reaches the unwired usecase, which refuses
		// with 501 rather than touching a nil repo.
		{name: "admin", ctx: &tenantctx.Tenant{UserID: 7, Role: "admin"}, want: http.StatusNotImplemented},
		{name: "superuser", ctx: &tenantctx.Tenant{UserID: 1, IsSuperuser: true}, want: http.StatusNotImplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/42/attributes/root_password/password", nil)
			if tc.ctx != nil {
				req = req.WithContext(tenantctx.With(req.Context(), *tc.ctx))
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestInstanceLineageRequiresAuth(t *testing.T) {
	router := chi.NewRouter()
	NewHandler(nil).Register(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/1/lineage", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", w.Code)
	}
}
