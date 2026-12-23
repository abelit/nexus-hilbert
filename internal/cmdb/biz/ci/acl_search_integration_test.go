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

type aclSearchResolver struct{}

func aclSearchSet(ct citypemodel.CIType) *cibiz.AttributeSet {
	spec := cibiz.AttributeSpec{ID: 1, Name: "hostname", Alias: "主机名", ValueType: value.TypeText, IsIndex: true}
	return &cibiz.AttributeSet{
		Type:         ct,
		Specs:        map[model.ID]cibiz.AttributeSpec{1: spec},
		ByName:       map[string]model.ID{"hostname": 1},
		ByAlias:      map[string]model.ID{"主机名": 1},
		UniqueAttrID: 1,
		UniqueAttr:   spec,
		ShowAttr:     spec,
	}
}

func (aclSearchResolver) ResolveForCI(_ context.Context, ref string) (*cibiz.AttributeSet, error) {
	switch ref {
	case "1", "host":
		return aclSearchSet(citypemodel.CIType{Base: model.Base{ID: 1}, Name: "host", Alias: "主机"}), nil
	case "2", "switch":
		return aclSearchSet(citypemodel.CIType{Base: model.Base{ID: 2}, Name: "switch", Alias: "交换机"}), nil
	default:
		return nil, nil
	}
}

func (aclSearchResolver) RelationBetween(context.Context, model.ID, model.ID) (cibiz.TypeRelationRule, bool, error) {
	return cibiz.TypeRelationRule{}, false, nil
}

func (aclSearchResolver) HierarchyLevels(context.Context, model.ID, int, bool) (cibiz.HierarchyLevels, error) {
	return cibiz.HierarchyLevels{}, nil
}

func newACLSearchUsecase(t *testing.T, mode cibiz.ACLMode) (*cibiz.Usecase, *cistore.Repo) {
	t.Helper()
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "cmdb.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cistore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}); err != nil {
		t.Fatal(err)
	}
	for _, ct := range []citypemodel.CIType{
		{Name: "host", Alias: "主机", UniqueID: 1, Enabled: true},
		{Name: "switch", Alias: "交换机", UniqueID: 1, Enabled: true},
	} {
		if err := db.Create(&ct).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, ci := range []cimodel.CI{
		{TypeID: 1, PropsJSON: `{"hostname":"host-a"}`},
		{TypeID: 2, PropsJSON: `{"hostname":"switch-a"}`},
	} {
		if err := db.Create(&ci).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Explicit ids keep the policy file stable regardless of insert order.
	if err := db.Model(&cimodel.CI{}).Where("type_id = ?", 1).Update("id", 101).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&cimodel.CI{}).Where("type_id = ?", 2).Update("id", 102).Error; err != nil {
		t.Fatal(err)
	}
	repo := cistore.NewRepo(db)
	return cibiz.NewUsecase(repo, aclSearchResolver{}, nil).WithACLMode(mode), repo
}

func TestSearchAuthorizedFiltersModelsAndCIsBeforeCounting(t *testing.T) {
	uc, _ := newACLSearchUsecase(t, cibiz.ACLModeEnforce)
	ctx := context.Background()
	viewer := cibiz.ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}
	user := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	req := cibiz.SearchRequest{Page: 1, Count: 10}

	page, err := uc.SearchAuthorized(ctx, viewer, req)
	if err != nil || page.NumFound != 2 || len(page.Hits) != 2 {
		t.Fatalf("viewer search = %+v, err = %v", page, err)
	}

	// Denying the switch model removes its instances from hits and totals.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectRole, SubjectID: "viewer",
		ResourceType: cibiz.ACLResourceModel, ResourceID: 2,
		Action: cibiz.ACLActionSearch, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	page, err = uc.SearchAuthorized(ctx, viewer, req)
	if err != nil || page.NumFound != 1 || len(page.Hits) != 1 || page.Hits[0].ID != 101 {
		t.Fatalf("viewer filtered search = %+v, err = %v", page, err)
	}

	// A CI-level deny removes one instance while its model remains visible.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 101,
		Action: cibiz.ACLActionSearch, Effect: cibiz.ACLEffectDeny,
	}, cibiz.AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatal(err)
	}
	page, err = uc.SearchAuthorized(ctx, user, req)
	if err != nil || page.NumFound != 1 || len(page.Hits) != 1 || page.Hits[0].ID != 102 {
		t.Fatalf("user filtered search = %+v, err = %v", page, err)
	}

	// A subject with no search grant is refused rather than getting an empty page.
	if _, err := uc.SearchAuthorized(ctx, cibiz.ACLSubject{Role: "guest"}, req); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("guest search error = %v, want ErrForbidden", err)
	}

	// Shadow mode preserves the pre-ACL result set.
	shadow, _ := newACLSearchUsecase(t, cibiz.ACLModeShadow)
	if page, err := shadow.SearchAuthorized(ctx, cibiz.ACLSubject{Role: "guest"}, req); err != nil || page.NumFound != 2 {
		t.Fatalf("shadow search = %+v, err = %v", page, err)
	}
}
