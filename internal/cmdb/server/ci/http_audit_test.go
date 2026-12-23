package ci

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cistore "github.com/abelit/nexus-hilbert/internal/cmdb/data/ci/store"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestAccessAuditRouteIsAdminGatedAndValidatesQuery(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	admin := tenantctx.Tenant{UserID: 7, Role: "admin"}
	cases := []struct {
		name string
		ctx  *tenantctx.Tenant
		path string
		want int
	}{
		{name: "no caller", path: "/v1/cmdb/audit/access", want: http.StatusUnauthorized},
		{name: "ordinary user", ctx: &tenantctx.Tenant{UserID: 8, Role: "user"}, path: "/v1/cmdb/audit/access", want: http.StatusForbidden},
		{name: "viewer", ctx: &tenantctx.Tenant{UserID: 9, Role: "viewer"}, path: "/v1/cmdb/audit/access", want: http.StatusForbidden},
		{name: "admin unwired", ctx: &admin, path: "/v1/cmdb/audit/access", want: http.StatusNotImplemented},
		{name: "invalid from", ctx: &admin, path: "/v1/cmdb/audit/access?from=not-a-time", want: http.StatusBadRequest},
		{name: "invalid limit", ctx: &admin, path: "/v1/cmdb/audit/access?limit=0", want: http.StatusBadRequest},
		{name: "invalid actor", ctx: &admin, path: "/v1/cmdb/audit/access?actor_user_id=-1", want: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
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

type passwordTestResolver struct{}

func (passwordTestResolver) ResolveForCI(_ context.Context, ref string) (*cibiz.AttributeSet, error) {
	if ref != "1" && ref != "host" {
		return nil, nil
	}
	spec := cibiz.AttributeSpec{ID: 2, Name: "root_password", Alias: "密码", ValueType: value.TypeText, IsPassword: true}
	fileSpec := cibiz.AttributeSpec{ID: 3, Name: "attachment", Alias: "附件", ValueType: value.TypeText, IsFile: true}
	return &cibiz.AttributeSet{
		Type:         citypemodel.CIType{Base: model.Base{ID: 1}, Name: "host"},
		Specs:        map[model.ID]cibiz.AttributeSpec{2: spec, 3: fileSpec},
		ByName:       map[string]model.ID{"root_password": 2, "attachment": 3},
		ByAlias:      map[string]model.ID{"密码": 2, "附件": 3},
		UniqueAttrID: 2,
		UniqueAttr:   spec,
		ShowAttr:     spec,
	}, nil
}
func (passwordTestResolver) RelationBetween(context.Context, model.ID, model.ID) (cibiz.TypeRelationRule, bool, error) {
	return cibiz.TypeRelationRule{}, false, nil
}
func (passwordTestResolver) HierarchyLevels(context.Context, model.ID, int, bool) (cibiz.HierarchyLevels, error) {
	return cibiz.HierarchyLevels{}, nil
}

func TestPasswordRevealAuditsAllowAndDenyWithoutLeakingSecret(t *testing.T) {
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "cmdb.db")}, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := cistore.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ci := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ci.ID = 42
	if err := db.Create(&ci).Error; err != nil {
		t.Fatalf("create CI: %v", err)
	}
	if err := db.Create(&value.ValueText{CIID: 42, AttrID: 2, Value: "hunter2"}).Error; err != nil {
		t.Fatalf("create password value: %v", err)
	}
	if err := db.Create(&value.ValueText{CIID: 42, AttrID: 3, Value: `[{"file_id":9}]`}).Error; err != nil {
		t.Fatalf("create file value: %v", err)
	}
	uc := cibiz.NewUsecase(cistore.NewRepo(db), passwordTestResolver{}, nil)
	r := chi.NewRouter()
	NewHandler(uc).Register(r)

	adminReq := httptest.NewRequest(http.MethodGet,
		"/v1/cmdb/instances/42/attributes/root_password/password?reason=rotation&ticket_id=CHG-1", nil)
	adminReq.Header.Set("X-Request-ID", "req-password-1")
	adminReq = adminReq.WithContext(tenantctx.With(adminReq.Context(), tenantctx.Tenant{UserID: 7, Email: "admin@example.test", Role: "admin"}))
	adminRec := httptest.NewRecorder()
	r.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusOK || !strings.Contains(adminRec.Body.String(), "hunter2") {
		t.Fatalf("admin reveal = %d %s", adminRec.Code, adminRec.Body.String())
	}
	if adminRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", adminRec.Header().Get("Cache-Control"))
	}

	filesReq := httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/42/files", nil)
	filesReq = filesReq.WithContext(tenantctx.With(filesReq.Context(), tenantctx.Tenant{UserID: 8, Email: "user@example.test", Role: "user"}))
	filesRec := httptest.NewRecorder()
	r.ServeHTTP(filesRec, filesReq)
	if filesRec.Code != http.StatusOK || !strings.Contains(filesRec.Body.String(), "file_id") {
		t.Fatalf("file values = %d %s", filesRec.Code, filesRec.Body.String())
	}

	denyReq := httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/42/attributes/root_password/password", nil)
	denyReq = denyReq.WithContext(tenantctx.With(denyReq.Context(), tenantctx.Tenant{UserID: 8, Email: "user@example.test", Role: "user"}))
	denyRec := httptest.NewRecorder()
	r.ServeHTTP(denyRec, denyReq)
	if denyRec.Code != http.StatusForbidden || strings.Contains(denyRec.Body.String(), "hunter2") {
		t.Fatalf("denied reveal = %d %s", denyRec.Code, denyRec.Body.String())
	}

	passwordItems, passwordTotal, err := cistore.NewRepo(db).ListAccessAudits(context.Background(), cibiz.AccessAuditFilter{
		Action: cibiz.AccessAuditActionPasswordRead, ResourceType: "ci", ResourceID: 42, Limit: 10,
	})
	if err != nil {
		t.Fatalf("ListAccessAudits: %v", err)
	}
	if passwordTotal != 2 || len(passwordItems) != 2 {
		t.Fatalf("password audit rows = %d/%d", len(passwordItems), passwordTotal)
	}
	seen := map[string]cibiz.AccessAuditEvent{}
	for _, item := range passwordItems {
		raw, err := json.Marshal(item.Detail)
		if err != nil {
			t.Fatalf("marshal detail: %v", err)
		}
		if strings.Contains(string(raw), "hunter2") {
			t.Fatalf("audit leaked secret: %+v", item)
		}
		seen[item.Result] = item
	}
	allow, ok := seen[cibiz.AccessAuditResultAllow]
	if !ok || allow.ActorUserID != 7 || allow.AttributeID == nil || *allow.AttributeID != 2 ||
		allow.RequestID != "req-password-1" || allow.Sensitivity != "secret" || allow.Detail["reason"] != "rotation" || allow.Detail["ticket_id"] != "CHG-1" {
		t.Fatalf("allow audit = %+v", allow)
	}
	deny, ok := seen[cibiz.AccessAuditResultDeny]
	if !ok || deny.ActorUserID != 8 || deny.ReasonCode != "admin_required" {
		t.Fatalf("deny audit = %+v", deny)
	}
	fileItems, fileTotal, err := cistore.NewRepo(db).ListAccessAudits(context.Background(), cibiz.AccessAuditFilter{
		Action: cibiz.AccessAuditActionReadSensitive, ResourceType: "ci", ResourceID: 42, Limit: 10,
	})
	if err != nil || fileTotal != 1 || len(fileItems) != 1 || fileItems[0].Result != cibiz.AccessAuditResultAllow {
		t.Fatalf("file audit items = %+v total = %d, err = %v", fileItems, fileTotal, err)
	}
}
