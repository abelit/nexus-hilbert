package ci

import (
	"context"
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

func TestACLRoutesAreAdminGatedAndValidateInput(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(cibiz.NewUsecase(nil, nil, nil)).Register(r)
	admin := tenantctx.Tenant{UserID: 7, Role: "admin"}
	for _, tc := range []struct {
		name, method, path, body string
		ctx                      *tenantctx.Tenant
		want                     int
	}{
		{"no caller get", http.MethodGet, "/v1/cmdb/acl/policies", "", nil, http.StatusUnauthorized},
		{"user get", http.MethodGet, "/v1/cmdb/acl/policies", "", &tenantctx.Tenant{UserID: 8, Role: "user"}, http.StatusForbidden},
		{"admin get unwired", http.MethodGet, "/v1/cmdb/acl/policies", "", &admin, http.StatusNotImplemented},
		{"admin bad filter", http.MethodGet, "/v1/cmdb/acl/policies?resource_id=-1", "", &admin, http.StatusBadRequest},
		{"admin bad json", http.MethodPost, "/v1/cmdb/acl/policies", "{nope", &admin, http.StatusBadRequest},
		{"admin unknown field", http.MethodPost, "/v1/cmdb/acl/policies", `{"subject_type":"user","subject_id":"8","resource_type":"ci","resource_id":1,"action":"read","effect":"allow","bogus":1}`, &admin, http.StatusBadRequest},
		{"admin delete bad id", http.MethodDelete, "/v1/cmdb/acl/policies/not-a-number", "", &admin, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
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

func TestFileValuesEnforcesACLPolicyInEnforceMode(t *testing.T) {
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "cmdb.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cistore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	ci := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ci.ID = 42
	if err := db.Create(&ci).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&value.ValueText{CIID: 42, AttrID: 3, Value: `[{"file_id":9}]`}).Error; err != nil {
		t.Fatal(err)
	}
	uc := cibiz.NewUsecase(cistore.NewRepo(db), passwordTestResolver{}, nil).WithACLMode(cibiz.ACLModeEnforce)
	r := chi.NewRouter()
	NewHandler(uc).Register(r)
	call := func(user uint64, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/42/files", nil)
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: user, Role: role}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	// user default denies read_sensitive; admin default allows it.
	if rec := call(8, "user"); rec.Code != http.StatusForbidden {
		t.Fatalf("user file values = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := call(7, "admin"); rec.Code != http.StatusOK {
		t.Fatalf("admin file values = %d %s, want 200", rec.Code, rec.Body.String())
	}
	// Explicit allow overrides the default; explicit deny still wins.
	if _, _, err := uc.UpsertACLPolicy(context.Background(), cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8", ResourceType: cibiz.ACLResourceCI, ResourceID: 42,
		Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectAllow,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	if rec := call(8, "user"); rec.Code != http.StatusOK {
		t.Fatalf("allowed user file values = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if _, _, err := uc.UpsertACLPolicy(context.Background(), cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8", ResourceType: cibiz.ACLResourceCI, ResourceID: 42,
		Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	if rec := call(8, "user"); rec.Code != http.StatusForbidden {
		t.Fatalf("denied user file values = %d %s, want 403", rec.Code, rec.Body.String())
	}
	// Policy version advanced for each change.
	if got, err := uc.ListACLPolicies(context.Background(), cibiz.ACLPolicyFilter{}); err != nil || got.Version != 2 || len(got.Items) != 2 {
		t.Fatalf("policy list = %+v, err = %v", got, err)
	}
	var auditCount int64
	if err := db.Table("c_access_audits").Where("action = ?", cibiz.AccessAuditActionReadSensitive).Count(&auditCount).Error; err != nil || auditCount < 3 {
		t.Fatalf("read_sensitive audit count = %d, err = %v", auditCount, err)
	}
	_ = model.ID(0)
}

func TestInstanceAndRelationEndpointsEnforceACL(t *testing.T) {
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "cmdb.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cistore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []model.ID{42, 43} {
		ci := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
		ci.ID = id
		if err := db.Create(&ci).Error; err != nil {
			t.Fatal(err)
		}
	}
	rel := cimodel.Relation{FirstCIID: 42, SecondCIID: 43, RelationTypeID: 99}
	rel.ID = 100
	if err := db.Create(&rel).Error; err != nil {
		t.Fatal(err)
	}

	uc := cibiz.NewUsecase(cistore.NewRepo(db), passwordTestResolver{}, nil).WithACLMode(cibiz.ACLModeEnforce)
	r := chi.NewRouter()
	NewHandler(uc).Register(r)
	callBody := func(tenant *tenantctx.Tenant, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tenant != nil {
			req = req.WithContext(tenantctx.With(req.Context(), *tenant))
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	call := func(tenant *tenantctx.Tenant, method, path string) *httptest.ResponseRecorder {
		return callBody(tenant, method, path, "")
	}
	guest := &tenantctx.Tenant{UserID: 20, Role: "guest"}
	viewer := &tenantctx.Tenant{UserID: 9, Role: "viewer"}
	user := &tenantctx.Tenant{UserID: 8, Role: "user"}

	// Instance reads: missing identity 401, default deny 403, allowed role 200.
	if rec := call(nil, http.MethodGet, "/v1/cmdb/instances/42"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("instance without identity = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(guest, http.MethodGet, "/v1/cmdb/instances/42"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest instance read = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodGet, "/v1/cmdb/instances/42"); rec.Code != http.StatusOK {
		t.Fatalf("viewer instance read = %d %s", rec.Code, rec.Body.String())
	}

	// Relation reads and writes are authorized on the edge and its endpoints.
	if rec := call(guest, http.MethodGet, "/v1/cmdb/ci-relations/42/children"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest relation children = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodPost, "/v1/cmdb/ci-relations/42/43"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer add relation = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodDelete, "/v1/cmdb/ci-relations/100"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer delete relation = %d %s", rec.Code, rec.Body.String())
	}
	// Deleting a pair whose endpoints are already gone stays an idempotent no-op.
	if rec := call(user, http.MethodDelete, "/v1/cmdb/ci-relations/900/901"); rec.Code != http.StatusNoContent {
		t.Fatalf("user delete missing relation pair = %d %s", rec.Code, rec.Body.String())
	}
	if _, _, err := uc.UpsertACLPolicy(context.Background(), cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8", ResourceType: cibiz.ACLResourceCI, ResourceID: 42,
		Action: cibiz.ACLActionDelete, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	// A model/CI deny on one endpoint blocks deleting the edge even though the
	// relation resource itself has no explicit rule.
	if rec := call(user, http.MethodDelete, "/v1/cmdb/ci-relations/100"); rec.Code != http.StatusForbidden {
		t.Fatalf("user delete relation with endpoint deny = %d %s", rec.Code, rec.Body.String())
	}

	// Global/read entry points gate guest roles before reaching the usecase.
	if rec := call(guest, http.MethodGet, "/v1/cmdb/ci/s?q="); rec.Code != http.StatusForbidden {
		t.Fatalf("guest search = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodGet, "/v1/cmdb/ci/s?q="); rec.Code != http.StatusOK {
		t.Fatalf("viewer search = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(guest, http.MethodPost, "/v1/cmdb/impact", `{"start_ci_id":42}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest impact = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodPost, "/v1/cmdb/impact"); rec.Code != http.StatusBadRequest {
		t.Fatalf("viewer impact with empty body = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(guest, http.MethodPost, "/v1/cmdb/import/preview", `{"ci_type":"1","headers":[],"rows":[]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest import preview = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(guest, http.MethodPost, "/v1/cmdb/import/commit", `{"ci_type":"1","headers":[],"rows":[]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest import commit = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(guest, http.MethodGet, "/v1/cmdb/quality"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest quality report = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(guest, http.MethodGet, "/v1/cmdb/quality/findings"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest quality findings = %d %s", rec.Code, rec.Body.String())
	}

	// DCIM/IPAM routes are gated at the module action level until per-model
	// mappings exist: viewers write-deny, guests read-deny, global deny blocks.
	if rec := call(guest, http.MethodGet, "/v1/cmdb/dcim/tree-view"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest dcim tree = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodPost, "/v1/cmdb/dcim/racks/recalc-units"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer dcim write = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(guest, http.MethodGet, "/v1/cmdb/ipam/tree-view"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest ipam tree = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(viewer, http.MethodPost, "/v1/cmdb/ipam/addresses"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer ipam write = %d %s", rec.Code, rec.Body.String())
	}
	if _, _, err := uc.UpsertACLPolicy(context.Background(), cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectRole, SubjectID: "viewer",
		ResourceType: cibiz.ACLResourceGlobal, ResourceID: 0,
		Action: cibiz.ACLActionRead, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	if rec := call(viewer, http.MethodGet, "/v1/cmdb/dcim/tree-view"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer dcim global deny = %d %s", rec.Code, rec.Body.String())
	}

	// Server export requires export permission and writes an access audit on
	// success; page formatting stays in the caller.
	if rec := callBody(guest, http.MethodPost, "/v1/cmdb/export", `{"max_rows":10}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest export = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(viewer, http.MethodPost, "/v1/cmdb/export", `{"max_rows":10}`); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer export = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(user, http.MethodPost, "/v1/cmdb/export", `{"max_rows":10,"fields":["hostname"]}`); rec.Code != http.StatusOK {
		t.Fatalf("user export = %d %s", rec.Code, rec.Body.String())
	}
	var exportAudits int64
	if err := db.Table("c_access_audits").Where("action = ? AND result = ?", cibiz.AccessAuditActionExport, cibiz.AccessAuditResultAllow).Count(&exportAudits).Error; err != nil || exportAudits != 1 {
		t.Fatalf("export audit count = %d err=%v", exportAudits, err)
	}
	// Client-generated derived exports use the same export action and audit.
	if rec := callBody(guest, http.MethodPost, "/v1/cmdb/export/authorize", `{"source":"dcim.devices","file_name":"dcim-devices","row_count":2,"fields":["name"]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest export authorize = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(viewer, http.MethodPost, "/v1/cmdb/export/authorize", `{"source":"dcim.devices","file_name":"dcim-devices","row_count":2,"fields":["name"]}`); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer export authorize = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(user, http.MethodPost, "/v1/cmdb/export/authorize", `{"source":"dcim.devices","file_name":"dcim-devices","row_count":2,"fields":["name"]}`); rec.Code != http.StatusOK {
		t.Fatalf("user export authorize = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(user, http.MethodPost, "/v1/cmdb/export/authorize", `{"source":"","file_name":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid export authorize = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.Table("c_access_audits").Where("action = ? AND result = ? AND reason_code = ?", cibiz.AccessAuditActionExport, cibiz.AccessAuditResultAllow, "export_authorized_local").Count(&exportAudits).Error; err != nil || exportAudits != 1 {
		t.Fatalf("local export audit count = %d err=%v", exportAudits, err)
	}

	// Per-CI deny blocks a DCIM/IPAM write even though the module write action
	// is allowed for the caller's role.
	if _, _, err := uc.UpsertACLPolicy(context.Background(), cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 42,
		Action: cibiz.ACLActionWrite, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	if rec := callBody(user, http.MethodPut, "/v1/cmdb/dcim/rack/42", `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("user dcim node update with CI deny = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callBody(user, http.MethodPut, "/v1/cmdb/ipam/subnets/42", `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("user ipam subnet update with CI deny = %d %s", rec.Code, rec.Body.String())
	}

	// Shadow mode logs would-deny but preserves the pre-ACL behavior.
	shadow := cibiz.NewUsecase(cistore.NewRepo(db), passwordTestResolver{}, nil).WithACLMode(cibiz.ACLModeShadow)
	sr := chi.NewRouter()
	NewHandler(shadow).Register(sr)
	req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/instances/42", nil)
	req = req.WithContext(tenantctx.With(req.Context(), *guest))
	rec := httptest.NewRecorder()
	sr.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("shadow guest instance read = %d %s", rec.Code, rec.Body.String())
	}
}
