package store

import (
	"context"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/cmdb/biz/search"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func tenantContext(id string) context.Context {
	return tenantctx.With(context.Background(), tenantctx.Tenant{UserID: 7, Role: "admin", TenantID: id})
}

func TestTenantIsolationOnInstancesRelationsSearchAndHistory(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db)
	ctxA, ctxB := tenantContext("tenant-a"), tenantContext("tenant-b")

	ciA := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ciA.ID = 101
	if err := db.WithContext(ctxA).Create(&ciA).Error; err != nil {
		t.Fatal(err)
	}
	ciA2 := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ciA2.ID = 103
	if err := db.WithContext(ctxA).Create(&ciA2).Error; err != nil {
		t.Fatal(err)
	}
	ciB := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ciB.ID = 102
	if err := db.WithContext(ctxB).Create(&ciB).Error; err != nil {
		t.Fatal(err)
	}

	// Direct loads and searches honour the caller's tenant.
	if got, err := repo.LoadCI(ctxA, 101); err != nil || got == nil || got.TenantID != "tenant-a" {
		t.Fatalf("load own CI = %+v, err=%v", got, err)
	}
	if got, err := repo.LoadCI(ctxA, 102); err != nil || got != nil {
		t.Fatalf("load other-tenant CI = %+v, err=%v", got, err)
	}
	plan := search.Plan{Root: &search.TypeTerm{Types: []model.ID{1}}}
	rowsA, totalA, err := repo.QueryInstances(ctxA, plan, 20, 0)
	if err != nil || totalA != 2 || len(rowsA) != 2 {
		t.Fatalf("tenant A search total=%d rows=%d err=%v", totalA, len(rowsA), err)
	}
	for _, row := range rowsA {
		if row.TenantID != "tenant-a" {
			t.Fatalf("tenant A search leaked %+v", row)
		}
	}
	rowsB, totalB, err := repo.QueryInstances(ctxB, plan, 20, 0)
	if err != nil || totalB != 1 || len(rowsB) != 1 || rowsB[0].ID != 102 {
		t.Fatalf("tenant B search total=%d rows=%+v err=%v", totalB, rowsB, err)
	}

	rel := cimodel.Relation{FirstCIID: 101, SecondCIID: 103, RelationTypeID: 1}
	rel.ID = 500
	if err := db.WithContext(ctxA).Create(&rel).Error; err != nil {
		t.Fatal(err)
	}
	if _, total, err := repo.RelationsFrom(ctxA, 101, 0, 10, 0); err != nil || total != 1 {
		t.Fatalf("tenant A relations total=%d err=%v", total, err)
	}
	if _, total, err := repo.RelationsFrom(ctxB, 101, 0, 10, 0); err != nil || total != 0 {
		t.Fatalf("tenant B relations total=%d err=%v", total, err)
	}
	if kids, err := repo.WalkChildren(ctxA, []cibiz.WalkKey{{Node: 101, Path: "101"}}, false); err != nil || len(kids) != 1 {
		t.Fatalf("tenant A walk = %+v, err=%v", kids, err)
	}
	if kids, err := repo.WalkChildren(ctxB, []cibiz.WalkKey{{Node: 101, Path: "101"}}, false); err != nil || len(kids) != 0 {
		t.Fatalf("tenant B walk = %+v, err=%v", kids, err)
	}

	// Writes, deletes and graph reads are scoped the same way.
	if err := repo.DeleteCI(ctxA, 102); err == nil {
		t.Fatal("tenant A deleted tenant B's CI")
	}
	if got, err := repo.LoadCI(ctxB, 102); err != nil || got == nil {
		t.Fatalf("tenant B CI vanished after cross-tenant delete: %+v err=%v", got, err)
	}
	res := db.WithContext(ctxA).Model(&cimodel.CI{}).Where("id = ?", 102).Update("props_json", `{"leaked":true}`)
	if res.Error != nil || res.RowsAffected != 0 {
		t.Fatalf("cross-tenant update rows=%d err=%v", res.RowsAffected, res.Error)
	}
	ciB201 := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ciB201.ID = 201
	ciB202 := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
	ciB202.ID = 202
	for _, row := range []*cimodel.CI{&ciB201, &ciB202} {
		if err := db.WithContext(ctxB).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	relB := cimodel.Relation{FirstCIID: 201, SecondCIID: 202, RelationTypeID: 10}
	relB.ID = 501
	if err := db.WithContext(ctxB).Create(&relB).Error; err != nil {
		t.Fatal(err)
	}
	if edges, err := repo.ImpactEdges(ctxB, []model.ID{201}); err != nil || len(edges) != 1 {
		t.Fatalf("tenant B impact edges = %+v err=%v", edges, err)
	}
	if edges, err := repo.ImpactEdges(ctxA, []model.ID{201}); err != nil || len(edges) != 0 {
		t.Fatalf("tenant A impact edges leaked = %+v err=%v", edges, err)
	}
	if removed, err := repo.DeleteRelation(ctxA, 501, 7); err != nil || removed {
		t.Fatalf("tenant A delete relation = %v err=%v", removed, err)
	}
	if got, err := repo.LoadRelation(ctxB, 501); err != nil || got == nil {
		t.Fatalf("tenant B relation vanished after cross-tenant delete: %+v err=%v", got, err)
	}
}

func TestTenantIsolationOnACLPoliciesCacheAndAudits(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db)
	ctxA, ctxB := tenantContext("tenant-a"), tenantContext("tenant-b")

	for _, tc := range []struct {
		ctx context.Context
		id  model.ID
	}{{ctxA, 101}, {ctxB, 102}} {
		ci := cimodel.CI{TypeID: 1, PropsJSON: "{}"}
		ci.ID = tc.id
		if err := db.WithContext(tc.ctx).Create(&ci).Error; err != nil {
			t.Fatal(err)
		}
	}
	uc := cibiz.NewUsecase(repo, nil, nil).WithACLMode(cibiz.ACLModeEnforce)
	audit := cibiz.AccessAuditEvent{ActorUserID: 7}
	if _, _, err := uc.UpsertACLPolicy(ctxA, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 101,
		Action: cibiz.ACLActionRead, Effect: cibiz.ACLEffectDeny,
	}, audit); err != nil {
		t.Fatalf("tenant A policy: %v", err)
	}
	if _, _, err := uc.UpsertACLPolicy(ctxB, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 102,
		Action: cibiz.ACLActionRead, Effect: cibiz.ACLEffectAllow,
	}, audit); err != nil {
		t.Fatalf("tenant B policy: %v", err)
	}
	subjectA := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "tenant-a"}
	subjectB := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "tenant-b"}
	if d, err := uc.AuthorizeAccess(ctxA, subjectA, cibiz.ACLResource{Type: cibiz.ACLResourceCI, ID: 101}, cibiz.ACLActionRead); err != nil || d.Allowed {
		t.Fatalf("tenant A decision = %+v err=%v, want deny", d, err)
	}
	if d, err := uc.AuthorizeAccess(ctxB, subjectB, cibiz.ACLResource{Type: cibiz.ACLResourceCI, ID: 102}, cibiz.ACLActionRead); err != nil || !d.Allowed || d.PolicyID == 0 {
		t.Fatalf("tenant B decision = %+v err=%v, want explicit allow", d, err)
	}
	// Cache entries are per tenant, so the interleaved B decision must not
	// overwrite A's policy snapshot.
	if d, err := uc.AuthorizeAccess(ctxA, subjectA, cibiz.ACLResource{Type: cibiz.ACLResourceCI, ID: 101}, cibiz.ACLActionRead); err != nil || d.Allowed {
		t.Fatalf("tenant A cached decision = %+v err=%v, want deny", d, err)
	}
	listA, err := uc.ListACLPolicies(ctxA, cibiz.ACLPolicyFilter{})
	if err != nil || len(listA.Items) != 1 || listA.Items[0].Effect != cibiz.ACLEffectDeny {
		t.Fatalf("tenant A policies = %+v err=%v", listA, err)
	}
	listB, err := uc.ListACLPolicies(ctxB, cibiz.ACLPolicyFilter{})
	if err != nil || len(listB.Items) != 1 || listB.Items[0].Effect != cibiz.ACLEffectAllow {
		t.Fatalf("tenant B policies = %+v err=%v", listB, err)
	}

	for _, tc := range []struct {
		ctx  context.Context
		attr model.ID
	}{{ctxA, 1}, {ctxB, 2}} {
		attr := tc.attr
		if _, err := uc.RecordAccessAudit(tc.ctx, cibiz.AccessAuditEvent{
			Action: cibiz.AccessAuditActionReadSensitive, ResourceType: "ci", ResourceID: 100 + attr,
			AttributeID: &attr, Sensitivity: "secret", Result: cibiz.AccessAuditResultAllow,
		}); err != nil {
			t.Fatal(err)
		}
	}
	pageA, err := uc.ListAccessAudits(ctxA, cibiz.AccessAuditFilter{Action: cibiz.AccessAuditActionReadSensitive})
	if err != nil || pageA.Total != 1 || pageA.Items[0].TenantID != "tenant-a" {
		t.Fatalf("tenant A audits = %+v err=%v", pageA, err)
	}
	pageB, err := uc.ListAccessAudits(ctxB, cibiz.AccessAuditFilter{Action: cibiz.AccessAuditActionReadSensitive})
	if err != nil || pageB.Total != 1 || pageB.Items[0].TenantID != "tenant-b" {
		t.Fatalf("tenant B audits = %+v err=%v", pageB, err)
	}
}

func TestTenantIsolationOnProjectionIdentities(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewProjectionRepo(db)
	ctxA, ctxB := tenantContext("tenant-a"), tenantContext("tenant-b")
	for i, ctx := range []context.Context{ctxA, ctxB} {
		row := projectionmodel.ExternalIdentity{
			SourceSystem: "manager", SourceEntityType: "device", SourceID: "fp-same",
			CIID: model.ID(100 + i), CanonicalKey: "manager:device:fp-same",
			IdentityState: projectionmodel.IdentityStateActive,
		}
		if err := db.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatalf("create identity tenant %d: %v", i, err)
		}
	}
	statusesA, err := repo.QueryProjectionStatuses(ctxA, "manager", []cibiz.ProjectionStatusQuery{{EntityType: "device", SourceID: "fp-same"}})
	if err != nil || len(statusesA) != 1 || statusesA[0].CIID == nil || *statusesA[0].CIID != 100 {
		t.Fatalf("tenant A statuses = %+v err=%v", statusesA, err)
	}
	statusesB, err := repo.QueryProjectionStatuses(ctxB, "manager", []cibiz.ProjectionStatusQuery{{EntityType: "device", SourceID: "fp-same"}})
	if err != nil || len(statusesB) != 1 || statusesB[0].CIID == nil || *statusesB[0].CIID != 101 {
		t.Fatalf("tenant B statuses = %+v err=%v", statusesB, err)
	}
}
