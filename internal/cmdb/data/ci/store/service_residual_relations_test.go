package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func seedResidualRelationTest(t *testing.T, db *gorm.DB) (map[string]citypemodel.CIType, map[string]model.ID) {
	t.Helper()
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}, &citypemodel.RelationType{}, &citypemodel.CITypeInheritance{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	types := map[string]citypemodel.CIType{}
	for name, unique := range map[string]string{
		"members": "userid", "service": "uuid", "business_service": "business_service_code",
		"application_service": "application_service_code", "service_catalog": "uuid",
	} {
		ct, _ := seedApplyModel(t, db, name, unique, []applyAttrSeed{
			{name: unique, typ: "2", indexed: true, unique: true, required: true},
		})
		types[name] = ct
	}
	relationTypes := map[string]model.ID{}
	for name, category := range map[string]string{"MANAGES": "ownership", "CONNECTS_TO": "dependency", "CALLS": "dependency"} {
		row := citypemodel.RelationType{Name: name, Category: category}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		relationTypes[name] = row.ID
	}
	constraint := "2"
	if err := db.Create(&citypemodel.CITypeRelation{
		ParentID: types["application_service"].ID, ChildID: types["application_service"].ID,
		RelationTypeID: relationTypes["CALLS"], Constraint: &constraint,
	}).Error; err != nil {
		t.Fatalf("seed application_service CALLS rule: %v", err)
	}
	return types, relationTypes
}

func TestApplyServiceResidualRelationsCreatesRulesAndProjectsEdges(t *testing.T) {
	db := newTestDB(t)
	types, relationTypes := seedResidualRelationTest(t, db)
	repo := NewRepo(db)
	ctx := context.Background()

	member := seedGovernanceCI(t, db, types["members"].ID)
	services := map[string]cimodel.CI{
		"s1": seedGovernanceCI(t, db, types["service"].ID),
		"s2": seedGovernanceCI(t, db, types["service"].ID),
		"s3": seedGovernanceCI(t, db, types["service"].ID),
		"s4": seedGovernanceCI(t, db, types["service"].ID),
		"s5": seedGovernanceCI(t, db, types["service"].ID),
	}
	targets := map[string]cimodel.CI{
		"business1": seedGovernanceCI(t, db, types["business_service"].ID),
		"business2": seedGovernanceCI(t, db, types["business_service"].ID),
		"app1":      seedGovernanceCI(t, db, types["application_service"].ID),
		"app2":      seedGovernanceCI(t, db, types["application_service"].ID),
		"catalog1":  seedGovernanceCI(t, db, types["service_catalog"].ID),
	}
	for _, target := range []struct {
		service, model string
		ciID           model.ID
	}{
		{"s1", "business_service", targets["business1"].ID},
		{"s2", "application_service", targets["app1"].ID},
		{"s3", "service_catalog", targets["catalog1"].ID},
		{"s4", "business_service", targets["business2"].ID},
		{"s5", "application_service", targets["app2"].ID},
	} {
		if err := repo.SaveLayerMapping(ctx, &cimodel.LayerMapping{
			Batch: "service-layers", SourceModel: "service", SourceCIID: services[target.service].ID,
			TargetModel: target.model, TargetCIID: target.ciID,
		}); err != nil {
			t.Fatalf("seed mapping %s: %v", target.service, err)
		}
	}
	for _, relation := range []cimodel.Relation{
		{FirstCIID: member.ID, SecondCIID: services["s1"].ID, RelationTypeID: relationTypes["MANAGES"]},
		{FirstCIID: member.ID, SecondCIID: services["s2"].ID, RelationTypeID: relationTypes["MANAGES"]},
		{FirstCIID: member.ID, SecondCIID: services["s3"].ID, RelationTypeID: relationTypes["MANAGES"]},
		{FirstCIID: services["s1"].ID, SecondCIID: services["s4"].ID, RelationTypeID: relationTypes["CONNECTS_TO"]},
		{FirstCIID: services["s2"].ID, SecondCIID: services["s5"].ID, RelationTypeID: relationTypes["CONNECTS_TO"]},
	} {
		row := relation
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	plan, err := PlanServiceResidualRelations(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Total != 5 || plan.Planned != 5 || plan.RulesPlanned != 4 || plan.RulesExisting != 1 || plan.Skipped != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	var ruleCount int64
	if err := db.Model(&citypemodel.CITypeRelation{}).Where("delete_marker = 0").Count(&ruleCount).Error; err != nil || ruleCount != 1 {
		t.Fatalf("plan wrote %d model rules, err = %v", ruleCount, err)
	}

	dry, err := ApplyServiceResidualRelations(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.RulesCreated != 4 || dry.RulesExisting != 1 || dry.Created != 5 || dry.Existing != 0 || dry.Skipped != 0 {
		t.Fatalf("dry report = %+v", dry)
	}
	if err := db.Model(&citypemodel.CITypeRelation{}).Where("delete_marker = 0").Count(&ruleCount).Error; err != nil || ruleCount != 1 {
		t.Fatalf("dry run wrote %d model rules, err = %v", ruleCount, err)
	}

	report, err := ApplyServiceResidualRelations(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.RulesCreated != 4 || report.RulesExisting != 1 || report.Created != 5 || report.Existing != 0 || report.Skipped != 0 {
		t.Fatalf("report = %+v", report)
	}
	if err := db.Model(&citypemodel.CITypeRelation{}).Where("delete_marker = 0 AND `constraint` = ?", "2").Count(&ruleCount).Error; err != nil || ruleCount != 5 {
		t.Fatalf("model rules = %d, err = %v", ruleCount, err)
	}
	checks := []struct {
		first, second, relation model.ID
	}{
		{member.ID, targets["business1"].ID, relationTypes["MANAGES"]},
		{member.ID, targets["app1"].ID, relationTypes["MANAGES"]},
		{member.ID, targets["catalog1"].ID, relationTypes["MANAGES"]},
		{targets["business1"].ID, targets["business2"].ID, relationTypes["CONNECTS_TO"]},
		{targets["app1"].ID, targets["app2"].ID, relationTypes["CALLS"]},
	}
	for _, check := range checks {
		if got := countGovernanceRelations(t, db, check.first, check.second, check.relation); got != 1 {
			t.Fatalf("relation %d -> %d type %d count = %d", check.first, check.second, check.relation, got)
		}
	}

	again, err := ApplyServiceResidualRelations(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.RulesCreated != 0 || again.RulesExisting != 5 || again.Created != 0 || again.Existing != 5 || again.Skipped != 0 {
		t.Fatalf("second report = %+v", again)
	}
}
