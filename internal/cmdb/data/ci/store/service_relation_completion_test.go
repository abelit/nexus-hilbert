package store

import (
	"context"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestApplyServiceRelationCompletionProjectsRemainingEdges(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}, &citypemodel.RelationType{}, &citypemodel.CITypeInheritance{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	types := map[string]citypemodel.CIType{}
	for name, unique := range map[string]string{
		"service": "uuid", "application": "uuid", "product": "uuid", "sla": "uuid",
		"business_service": "business_service_code", "application_service": "application_service_code", "service_catalog": "uuid",
	} {
		ct, _ := seedApplyModel(t, db, name, unique, []applyAttrSeed{
			{name: unique, typ: "2", indexed: true, unique: true, required: true},
		})
		types[name] = ct
	}
	relationTypes := map[string]model.ID{}
	for name, category := range map[string]string{
		"DEPENDS_ON": "dependency", "CALLS": "dependency", "HAS_BELONGING": "structure",
		"COVERS": "ownership", "CONTAINS": "structure", "CONNECTS_TO": "dependency",
	} {
		row := citypemodel.RelationType{Name: name, Category: category}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		relationTypes[name] = row.ID
	}
	constraintM := "2"
	constraintOne := "0"
	for _, rule := range []struct {
		parent, child, relation, constraint string
	}{
		{"business_service", "application_service", "CONTAINS", constraintOne},
		{"application_service", "application_service", "CALLS", constraintM},
		{"product", "business_service", "HAS_BELONGING", constraintM},
		{"sla", "business_service", "COVERS", constraintM},
		{"business_service", "business_service", "CONNECTS_TO", constraintM},
	} {
		c := rule.constraint
		if err := db.Create(&citypemodel.CITypeRelation{
			ParentID: types[rule.parent].ID, ChildID: types[rule.child].ID,
			RelationTypeID: relationTypes[rule.relation], Constraint: &c,
		}).Error; err != nil {
			t.Fatalf("seed rule %s %s %s: %v", rule.parent, rule.relation, rule.child, err)
		}
	}
	repo := NewRepo(db)
	ctx := context.Background()
	serviceCI := func() cimodel.CI { return seedGovernanceCI(t, db, types["service"].ID) }
	appCI := func() cimodel.CI { return seedGovernanceCI(t, db, types["application"].ID) }
	business1 := seedGovernanceCI(t, db, types["business_service"].ID)
	businessOther := seedGovernanceCI(t, db, types["business_service"].ID)
	businessCross := seedGovernanceCI(t, db, types["business_service"].ID)
	appService1 := seedGovernanceCI(t, db, types["application_service"].ID)
	appService2 := seedGovernanceCI(t, db, types["application_service"].ID)
	appService3 := seedGovernanceCI(t, db, types["application_service"].ID)
	appService4 := seedGovernanceCI(t, db, types["application_service"].ID)
	catalog1 := seedGovernanceCI(t, db, types["service_catalog"].ID)
	product1 := seedGovernanceCI(t, db, types["product"].ID)
	sla1 := seedGovernanceCI(t, db, types["sla"].ID)

	sBs, sApp, sCat, sCross := serviceCI(), serviceCI(), serviceCI(), serviceCI()
	a1, a2, a3, a4 := appCI(), appCI(), appCI(), appCI()
	for _, mapping := range []*cimodel.LayerMapping{
		{Batch: "service-layers", SourceModel: "service", SourceCIID: sBs.ID, TargetModel: "business_service", TargetCIID: business1.ID},
		{Batch: "service-layers", SourceModel: "service", SourceCIID: sApp.ID, TargetModel: "application_service", TargetCIID: appService1.ID},
		{Batch: "service-layers", SourceModel: "service", SourceCIID: sCat.ID, TargetModel: "service_catalog", TargetCIID: catalog1.ID},
		{Batch: "service-layers", SourceModel: "service", SourceCIID: sCross.ID, TargetModel: "business_service", TargetCIID: businessCross.ID},
		{Batch: "service-layers", SourceModel: "application", SourceCIID: a1.ID, TargetModel: "application_service", TargetCIID: appService1.ID},
		{Batch: "service-layers", SourceModel: "application", SourceCIID: a2.ID, TargetModel: "application_service", TargetCIID: appService2.ID},
		{Batch: "service-layers", SourceModel: "application", SourceCIID: a3.ID, TargetModel: "application_service", TargetCIID: appService3.ID},
		{Batch: "service-layers", SourceModel: "application", SourceCIID: a4.ID, TargetModel: "application_service", TargetCIID: appService4.ID},
	} {
		if err := repo.SaveLayerMapping(ctx, mapping); err != nil {
			t.Fatalf("seed mapping: %v", err)
		}
	}
	for _, relation := range []cimodel.Relation{
		{FirstCIID: business1.ID, SecondCIID: appService1.ID, RelationTypeID: relationTypes["CONTAINS"]},
		{FirstCIID: businessOther.ID, SecondCIID: appService2.ID, RelationTypeID: relationTypes["CONTAINS"]},
		{FirstCIID: product1.ID, SecondCIID: business1.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: sla1.ID, SecondCIID: business1.ID, RelationTypeID: relationTypes["COVERS"]},
		{FirstCIID: sBs.ID, SecondCIID: a1.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
		{FirstCIID: sCross.ID, SecondCIID: a2.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
		{FirstCIID: sApp.ID, SecondCIID: a3.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
		{FirstCIID: sCat.ID, SecondCIID: a4.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
		{FirstCIID: product1.ID, SecondCIID: sBs.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: product1.ID, SecondCIID: sApp.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: product1.ID, SecondCIID: sCat.ID, RelationTypeID: relationTypes["HAS_BELONGING"]},
		{FirstCIID: sla1.ID, SecondCIID: sBs.ID, RelationTypeID: relationTypes["COVERS"]},
		{FirstCIID: sla1.ID, SecondCIID: sApp.ID, RelationTypeID: relationTypes["COVERS"]},
		{FirstCIID: sla1.ID, SecondCIID: sCat.ID, RelationTypeID: relationTypes["COVERS"]},
	} {
		row := relation
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	plan, err := PlanServiceRelationCompletion(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Total != 10 || plan.Planned != 7 || plan.Existing != 3 || plan.Skipped != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.RulesPlanned != 5 || plan.RulesExisting != 4 {
		t.Fatalf("plan rules = %+v", plan.Rules)
	}
	dry, err := ApplyServiceRelationCompletion(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.RulesCreated != 5 || dry.RulesExisting != 4 || dry.Created != 7 || dry.Existing != 3 || dry.Skipped != 0 {
		t.Fatalf("dry report = %+v", dry)
	}
	report, err := ApplyServiceRelationCompletion(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.RulesCreated != 5 || report.RulesExisting != 4 || report.Created != 7 || report.Existing != 3 || report.Skipped != 0 {
		t.Fatalf("report = %+v", report)
	}
	checks := []struct {
		first, second, relation model.ID
	}{
		{businessCross.ID, businessOther.ID, relationTypes["CONNECTS_TO"]},
		{appService1.ID, appService3.ID, relationTypes["CALLS"]},
		{catalog1.ID, appService4.ID, relationTypes["DEPENDS_ON"]},
		{product1.ID, appService1.ID, relationTypes["HAS_BELONGING"]},
		{product1.ID, catalog1.ID, relationTypes["HAS_BELONGING"]},
		{sla1.ID, appService1.ID, relationTypes["COVERS"]},
		{sla1.ID, catalog1.ID, relationTypes["COVERS"]},
	}
	for _, check := range checks {
		if got := countGovernanceRelations(t, db, check.first, check.second, check.relation); got != 1 {
			t.Fatalf("relation %d -> %d type %d count = %d", check.first, check.second, check.relation, got)
		}
	}
	again, err := ApplyServiceRelationCompletion(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.RulesCreated != 0 || again.RulesExisting != 9 || again.Created != 0 || again.Existing != 10 || again.Skipped != 0 {
		t.Fatalf("second report = %+v", again)
	}
}
