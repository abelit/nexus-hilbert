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
