package ci_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cistore "github.com/abelit/nexus-hilbert/internal/cmdb/data/ci/store"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type exportResolver struct{}

func exportSet() *cibiz.AttributeSet {
	specs := map[model.ID]cibiz.AttributeSpec{
		1: {ID: 1, Name: "hostname", Alias: "主机名", ValueType: value.TypeText, IsIndex: true, IsUnique: true, Sensitivity: "public"},
		2: {ID: 2, Name: "api_token", Alias: "令牌", ValueType: value.TypeText, Sensitivity: "secret"},
		3: {ID: 3, Name: "owner_email", Alias: "负责人邮箱", ValueType: value.TypeText, Sensitivity: "sensitive"},
		4: {ID: 4, Name: "version", Alias: "版本", ValueType: value.TypeText, Sensitivity: "internal"},
	}
	return &cibiz.AttributeSet{
		Type:         citypemodel.CIType{Base: model.Base{ID: 1}, Name: "host", Alias: "主机"},
		Specs:        specs,
		ByName:       map[string]model.ID{"hostname": 1, "api_token": 2, "owner_email": 3, "version": 4},
		ByAlias:      map[string]model.ID{"主机名": 1, "令牌": 2, "负责人邮箱": 3, "版本": 4},
		UniqueAttrID: 1, UniqueAttr: specs[1], ShowAttr: specs[1],
	}
}

func (exportResolver) ResolveForCI(_ context.Context, ref string) (*cibiz.AttributeSet, error) {
	if ref == "1" || ref == "host" {
		return exportSet(), nil
	}
	return nil, nil
}
func (exportResolver) RelationBetween(context.Context, model.ID, model.ID) (cibiz.TypeRelationRule, bool, error) {
	return cibiz.TypeRelationRule{}, false, nil
}
func (exportResolver) HierarchyLevels(context.Context, model.ID, int, bool) (cibiz.HierarchyLevels, error) {
	return cibiz.HierarchyLevels{}, nil
}

func newExportUsecase(t *testing.T, mode cibiz.ACLMode) *cibiz.Usecase {
	t.Helper()
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "export.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cistore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}); err != nil {
		t.Fatal(err)
	}
	ct := citypemodel.CIType{Name: "host", Alias: "主机", UniqueID: 1, Enabled: true}
	ct.ID = 1
	if err := db.Create(&ct).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id    model.ID
		props string
	}{
		{101, `{"hostname":"host-a","api_token":"tok-a","owner_email":"a@example.com","version":"1"}`},
		{102, `{"hostname":"host-b","api_token":"tok-b","owner_email":"b@example.com","version":"2"}`},
	} {
		ci := cimodel.CI{TypeID: 1, PropsJSON: row.props}
		ci.ID = row.id
		if err := db.Create(&ci).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := cistore.NewRepo(db)
	return cibiz.NewUsecase(repo, exportResolver{}, nil).WithACLMode(mode)
}

func TestExportAuthorizedRedactsFieldsAndAppliesACL(t *testing.T) {
	ctx := context.Background()
	uc := newExportUsecase(t, cibiz.ACLModeEnforce)
	user := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	admin := cibiz.ACLSubject{UserID: 7, Role: "admin", TenantID: "default"}
	viewer := cibiz.ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}

	// User: secret is always omitted; sensitive needs read_sensitive (denied by default).
	page, err := uc.ExportAuthorized(ctx, user, cibiz.ExportRequest{MaxRows: 10})
	if err != nil {
		t.Fatalf("user export: %v", err)
	}
	if len(page.Hits) != 2 || page.Total != 2 || page.Truncated {
		t.Fatalf("user page = %+v", page)
	}
	for _, hit := range page.Hits {
		if _, ok := hit.Values["api_token"]; ok {
			t.Fatalf("secret leaked: %+v", hit.Values)
		}
		if _, ok := hit.Values["owner_email"]; ok {
			t.Fatalf("sensitive leaked to user: %+v", hit.Values)
		}
		if hit.Values["hostname"] == nil || hit.Values["version"] == nil {
			t.Fatalf("public/internal missing: %+v", hit.Values)
		}
	}
	// Admin may export sensitive fields, but still never secrets.
	page, err = uc.ExportAuthorized(ctx, admin, cibiz.ExportRequest{MaxRows: 10})
	if err != nil {
		t.Fatalf("admin export: %v", err)
	}
	for _, hit := range page.Hits {
		if _, ok := hit.Values["api_token"]; ok {
			t.Fatalf("secret leaked to admin: %+v", hit.Values)
		}
		if hit.Values["owner_email"] == nil {
			t.Fatalf("admin missing sensitive field: %+v", hit.Values)
		}
	}
	// Viewer has no export grant by default.
	if _, err := uc.ExportAuthorized(ctx, viewer, cibiz.ExportRequest{MaxRows: 10}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("viewer export error = %v, want ErrForbidden", err)
	}

	// Explicit read_sensitive allow opens only the named CI's sensitive field.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 101,
		Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectAllow,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	page, err = uc.ExportAuthorized(ctx, user, cibiz.ExportRequest{MaxRows: 10})
	if err != nil {
		t.Fatalf("allowed sensitive export: %v", err)
	}
	for _, hit := range page.Hits {
		_, has := hit.Values["owner_email"]
		if hit.ID == 101 && !has {
			t.Fatalf("allowed CI missing sensitive field: %+v", hit)
		}
		if hit.ID == 102 && has {
			t.Fatalf("other CI leaked sensitive field: %+v", hit)
		}
	}

	// Truncation and field projection.
	page, err = uc.ExportAuthorized(ctx, admin, cibiz.ExportRequest{Fields: []string{"hostname", "_id"}, MaxRows: 1})
	if err != nil || len(page.Hits) != 1 || page.Total != 2 || !page.Truncated {
		t.Fatalf("truncated export = %+v err=%v", page, err)
	}
	if _, ok := page.Hits[0].Values["version"]; ok {
		t.Fatalf("field projection returned version: %+v", page.Hits[0].Values)
	}

	// An explicit model export deny refuses the export.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectRole, SubjectID: "user",
		ResourceType: cibiz.ACLResourceModel, ResourceID: 1,
		Action: cibiz.ACLActionExport, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	denied, err := uc.ExportAuthorized(ctx, user, cibiz.ExportRequest{MaxRows: 10})
	if err != nil || len(denied.Hits) != 0 {
		t.Fatalf("model export deny page = %+v err=%v, want no rows", denied, err)
	}

	// Shadow mode preserves the fields while still never exporting secrets.
	shadow := newExportUsecase(t, cibiz.ACLModeShadow)
	page, err = shadow.ExportAuthorized(ctx, user, cibiz.ExportRequest{MaxRows: 10})
	if err != nil {
		t.Fatalf("shadow export: %v", err)
	}
	for _, hit := range page.Hits {
		if _, ok := hit.Values["api_token"]; ok {
			t.Fatalf("shadow export leaked secret: %+v", hit.Values)
		}
		if hit.Values["owner_email"] == nil {
			t.Fatalf("shadow export redacted sensitive field: %+v", hit.Values)
		}
	}
}

func TestReadAuthorizedRedactsSensitiveAndSecretFields(t *testing.T) {
	ctx := context.Background()
	uc := newExportUsecase(t, cibiz.ACLModeEnforce)
	user := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	admin := cibiz.ACLSubject{UserID: 7, Role: "admin", TenantID: "default"}

	page, err := uc.ListByTypeAuthorized(ctx, user, "host", 1, 10, nil, cibiz.RetKeyName)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("user list = %+v err=%v", page, err)
	}
	for _, item := range page.Items {
		if _, ok := item.Values["api_token"]; ok {
			t.Fatalf("secret leaked in list: %+v", item.Values)
		}
		if _, ok := item.Values["owner_email"]; ok {
			t.Fatalf("sensitive leaked in list: %+v", item.Values)
		}
	}
	page, err = uc.ListByTypeAuthorized(ctx, admin, "host", 1, 10, nil, cibiz.RetKeyName)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("admin list = %+v err=%v", page, err)
	}
	for _, item := range page.Items {
		if _, ok := item.Values["api_token"]; ok {
			t.Fatalf("secret leaked to admin list: %+v", item.Values)
		}
		if item.Values["owner_email"] == nil {
			t.Fatalf("admin list missing sensitive field: %+v", item.Values)
		}
	}
	userGet, err := uc.GetAuthorized(ctx, user, 101, nil, cibiz.RetKeyName)
	if err != nil {
		t.Fatalf("user get: %v", err)
	}
	if _, ok := userGet.Values["owner_email"]; ok {
		t.Fatalf("sensitive leaked in get: %+v", userGet.Values)
	}
	if _, ok := userGet.Values["api_token"]; ok {
		t.Fatalf("secret leaked in get: %+v", userGet.Values)
	}
	// Explicit read_sensitive opens the named CI only.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 101,
		Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectAllow,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	userGet, err = uc.GetAuthorized(ctx, user, 101, nil, cibiz.RetKeyName)
	if err != nil || userGet.Values["owner_email"] == nil {
		t.Fatalf("allowed sensitive get = %+v err=%v", userGet, err)
	}
	userGet, err = uc.GetAuthorized(ctx, user, 102, nil, cibiz.RetKeyName)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := userGet.Values["owner_email"]; ok {
		t.Fatalf("other CI sensitive leaked: %+v", userGet.Values)
	}
	// Search uses the same redaction.
	search, err := uc.SearchAuthorized(ctx, user, cibiz.SearchRequest{Page: 1, Count: 10, RetKey: cibiz.RetKeyName})
	if err != nil || len(search.Hits) != 2 {
		t.Fatalf("search = %+v err=%v", search, err)
	}
	for _, hit := range search.Hits {
		if _, ok := hit.Values["api_token"]; ok {
			t.Fatalf("secret leaked in search: %+v", hit.Values)
		}
		if hit.ID == 102 {
			if _, ok := hit.Values["owner_email"]; ok {
				t.Fatalf("sensitive leaked in search: %+v", hit.Values)
			}
		}
	}
	// Shadow mode preserves fields while logging would-deny.
	shadow := newExportUsecase(t, cibiz.ACLModeShadow)
	shadowGet, err := shadow.GetAuthorized(ctx, user, 101, nil, cibiz.RetKeyName)
	if err != nil || shadowGet.Values["owner_email"] == nil {
		t.Fatalf("shadow get = %+v err=%v", shadowGet, err)
	}
}
