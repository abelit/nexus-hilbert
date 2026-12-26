package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func seedServiceGovernanceTest(t *testing.T, db *gorm.DB) (map[string]citypemodel.CIType, map[string]model.ID) {
	t.Helper()
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}, &citypemodel.RelationType{}, &citypemodel.CITypeInheritance{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	types := map[string]citypemodel.CIType{}
	for _, name := range []string{"product", "sla", "service", "business_service"} {
		ct := citypemodel.CIType{Name: name, Alias: name, Enabled: true}
		if err := db.Create(&ct).Error; err != nil {
			t.Fatalf("seed model %s: %v", name, err)
		}
		types[name] = ct
	}
	relationTypes := map[string]model.ID{}
	for name, category := range map[string]string{"HAS_BELONGING": "structure", "COVERS": "ownership"} {
		row := citypemodel.RelationType{Name: name, Category: category}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		relationTypes[name] = row.ID
	}
	constraint := "2"
	for _, rule := range []struct{ parent, child, relation string }{
		{"product", "business_service", "HAS_BELONGING"},
		{"sla", "business_service", "COVERS"},
	} {
		row := citypemodel.CITypeRelation{
			ParentID: types[rule.parent].ID, ChildID: types[rule.child].ID,
			RelationTypeID: relationTypes[rule.relation], Constraint: &constraint,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed rule %s->%s: %v", rule.parent, rule.child, err)
		}
	}
	return types, relationTypes
}

func seedGovernanceCI(t *testing.T, db *gorm.DB, typeID model.ID) cimodel.CI {
	t.Helper()
	ci := cimodel.CI{TypeID: typeID, PropsJSON: "{}"}
	if err := db.Create(&ci).Error; err != nil {
		t.Fatalf("seed CI: %v", err)
	}
	return ci
}

func countGovernanceRelations(t *testing.T, db *gorm.DB, first, second, relationTypeID model.ID) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&cimodel.Relation{}).Where(
		"first_ci_id = ? AND second_ci_id = ? AND relation_type_id = ?",
		first, second, relationTypeID,
	).Count(&count).Error; err != nil {
		t.Fatalf("count relations: %v", err)
	}
	return count
}

func TestApplyServiceGovernanceProjectsProductAndSLAEdges(t *testing.T) {
	db := newTestDB(t)
	types, relationTypes := seedServiceGovernanceTest(t, db)
	repo := NewRepo(db)
	ctx := context.Background()

	product1 := seedGovernanceCI(t, db, types["product"].ID)
	product2 := seedGovernanceCI(t, db, types["product"].ID)
	sla1 := seedGovernanceCI(t, db, types["sla"].ID)
	service1 := seedGovernanceCI(t, db, types["service"].ID)
	service2 := seedGovernanceCI(t, db, types["service"].ID)
	service3 := seedGovernanceCI(t, db, types["service"].ID)
	business1 := seedGovernanceCI(t, db, types["business_service"].ID)
	if err := repo.SaveLayerMapping(ctx, &cimodel.LayerMapping{
		Batch: "service-layers", SourceModel: "service", SourceCIID: service1.ID,
		TargetModel: "business_service", TargetCIID: business1.ID,
	}); err != nil {
		t.Fatalf("seed mapping: %v", err)
	}
	for _, relation := range []cimodel.Relation{
		{FirstCIID: product1.ID, SecondCIID: service1.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: product2.ID, SecondCIID: service2.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: product1.ID, SecondCIID: service3.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: sla1.ID, SecondCIID: service1.ID, RelationTypeID: relationTypes["COVERS"]},
	} {
		row := relation
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	plan, err := PlanServiceGovernance(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Total != 4 || plan.Planned != 2 || plan.Existing != 0 || plan.Skipped != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Review) != 2 || plan.Review[0].Reason != "service has no business_service mapping" {
		t.Fatalf("review = %+v", plan.Review)
	}

	dry, err := ApplyServiceGovernance(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.Created != 2 || dry.Existing != 0 || dry.Skipped != 2 {
		t.Fatalf("dry report = %+v", dry)
	}
	if got := countGovernanceRelations(t, db, product1.ID, business1.ID, relationTypes["HAS_BELONGING"]); got != 0 {
		t.Fatalf("dry run created %d product relations", got)
	}

	report, err := ApplyServiceGovernance(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Created != 2 || report.Existing != 0 || report.Skipped != 2 {
		t.Fatalf("report = %+v", report)
	}
	if got := countGovernanceRelations(t, db, product1.ID, business1.ID, relationTypes["HAS_BELONGING"]); got != 1 {
		t.Fatalf("product->business_service = %d, want 1", got)
	}
	if got := countGovernanceRelations(t, db, sla1.ID, business1.ID, relationTypes["COVERS"]); got != 1 {
		t.Fatalf("sla->business_service = %d, want 1", got)
	}
	var legacy int64
	if err := db.Model(&cimodel.Relation{}).Where("delete_marker = 0").Count(&legacy).Error; err != nil || legacy != 6 {
		t.Fatalf("total relations = %d, err = %v (4 legacy + 2 projected)", legacy, err)
	}

	again, err := ApplyServiceGovernance(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.Created != 0 || again.Existing != 2 || again.Skipped != 2 {
		t.Fatalf("second report = %+v", again)
	}
	if got := countGovernanceRelations(t, db, product1.ID, business1.ID, relationTypes["HAS_BELONGING"]); got != 1 {
		t.Fatalf("second apply duplicated product relation: %d", got)
	}
}
