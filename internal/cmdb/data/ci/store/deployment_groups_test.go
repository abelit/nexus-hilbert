package store

import (
	"context"
	"strings"
	"testing"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func seedDeploymentGroupTest(t *testing.T, db *gorm.DB) (map[string]citypemodel.CIType, map[string]map[string]citypemodel.Attribute, map[string]model.ID) {
	t.Helper()
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}, &citypemodel.RelationType{}, &citypemodel.CITypeInheritance{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	types := map[string]citypemodel.CIType{}
	attrs := map[string]map[string]citypemodel.Attribute{}
	seedModel := func(name, unique string, seeds []applyAttrSeed) {
		ct, as := seedApplyModel(t, db, name, unique, seeds)
		types[name] = ct
		attrs[name] = as
	}
	seedModel("app_cluster", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "alias", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
		{name: "data_status", typ: "2", indexed: true},
		{name: "code", typ: "2", indexed: true},
		{name: "owner_team", typ: "2", indexed: true},
	})
	seedModel("deployment_group", "deployment_group_code", []applyAttrSeed{
		{name: "deployment_group_code", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "alias", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
		{name: "lifecycle_status", typ: "2", indexed: true},
		{name: "source_system", typ: "2", indexed: true},
		{name: "observed_at", typ: "3", indexed: true},
		{name: "native_id", typ: "2", indexed: true},
		{name: "service_ref", typ: "2", indexed: true},
		{name: "owner_team", typ: "2", indexed: true},
	})
	seedModel("application", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
	})
	seedModel("application_service", "application_service_code", []applyAttrSeed{
		{name: "application_service_code", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
	})
	seedModel("app_instance", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
	})
	seedModel("service_instance", "service_instance_code", []applyAttrSeed{
		{name: "service_instance_code", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
	})
	relationTypes := map[string]model.ID{}
	for name, category := range map[string]string{
		"CONTAINS":    "structure",
		"DEPLOYED_TO": "deployment",
		"HAS_MEMBER":  "structure",
	} {
		row := citypemodel.RelationType{Name: name, Category: category}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		relationTypes[name] = row.ID
	}
	constraint := "0"
	for _, rule := range []struct {
		parent, child string
		relation      string
	}{
		{"application_service", "deployment_group", "DEPLOYED_TO"},
		{"deployment_group", "service_instance", "HAS_MEMBER"},
	} {
		row := citypemodel.CITypeRelation{
			ParentID: types[rule.parent].ID, ChildID: types[rule.child].ID,
			RelationTypeID: relationTypes[rule.relation], Constraint: &constraint,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed rule %s->%s: %v", rule.parent, rule.child, err)
		}
	}
	return types, attrs, relationTypes
}

func TestApplyDeploymentGroupsCreatesTargetsMappingsAndMirrorsRelations(t *testing.T) {
	db := newTestDB(t)
	types, attrs, relationTypes := seedDeploymentGroupTest(t, db)
	repo := NewRepo(db)
	ctx := context.Background()

	app := seedApplyCI(t, db, types["application"], attrs["application"], map[string]any{
		"uuid": "app-1", "name": "App 1",
	})
	appService := seedApplyCI(t, db, types["application_service"], attrs["application_service"], map[string]any{
		"application_service_code": "svc-app-1", "name": "App service 1", "environment": "prod",
	})
	cluster1 := seedApplyCI(t, db, types["app_cluster"], attrs["app_cluster"], map[string]any{
		"uuid": "cluster-1", "name": "Cluster 1", "alias": "Cluster 1", "environment": "prod",
		"data_status": "active", "owner_team": "team-a",
	})
	cluster2 := seedApplyCI(t, db, types["app_cluster"], attrs["app_cluster"], map[string]any{
		"uuid": "cluster-2", "name": "Cluster 2", "alias": "Cluster 2", "environment": "prod",
		"data_status": "active",
	})
	instance1 := seedApplyCI(t, db, types["app_instance"], attrs["app_instance"], map[string]any{
		"uuid": "inst-1", "name": "Instance 1",
	})
	instance2 := seedApplyCI(t, db, types["app_instance"], attrs["app_instance"], map[string]any{
		"uuid": "inst-2", "name": "Instance 2",
	})
	serviceInstance1 := seedApplyCI(t, db, types["service_instance"], attrs["service_instance"], map[string]any{
		"service_instance_code": "si-1", "name": "SI 1", "environment": "prod",
	})
	serviceInstance2 := seedApplyCI(t, db, types["service_instance"], attrs["service_instance"], map[string]any{
		"service_instance_code": "si-2", "name": "SI 2", "environment": "test",
	})
	for _, mapping := range []*cimodel.LayerMapping{
		{Batch: "service-layers", SourceModel: "application", SourceCIID: app.ID, TargetModel: "application_service", TargetCIID: appService.ID},
		{Batch: "service-layers", SourceModel: "app_instance", SourceCIID: instance1.ID, TargetModel: "service_instance", TargetCIID: serviceInstance1.ID},
		{Batch: "service-layers", SourceModel: "app_instance", SourceCIID: instance2.ID, TargetModel: "service_instance", TargetCIID: serviceInstance2.ID},
	} {
		if err := repo.SaveLayerMapping(ctx, mapping); err != nil {
			t.Fatalf("seed layer mapping: %v", err)
		}
	}
	for _, relation := range []cimodel.Relation{
		{FirstCIID: app.ID, SecondCIID: cluster1.ID, RelationTypeID: relationTypes["CONTAINS"]},
		{FirstCIID: app.ID, SecondCIID: cluster2.ID, RelationTypeID: relationTypes["CONTAINS"]},
		{FirstCIID: cluster1.ID, SecondCIID: instance1.ID, RelationTypeID: relationTypes["HAS_MEMBER"]},
		{FirstCIID: cluster2.ID, SecondCIID: instance2.ID, RelationTypeID: relationTypes["HAS_MEMBER"]},
	} {
		row := relation
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	plan, err := PlanDeploymentGroups(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.TotalInstances != 2 || plan.Mappable != 2 || plan.ReviewCount != 0 {
		t.Fatalf("plan summary = %+v", plan)
	}
	if plan.Relations.ApplicationPlanned != 2 || plan.Relations.MemberPlanned != 1 || plan.Relations.MemberSkipped != 1 {
		t.Fatalf("relation plan = %+v", plan.Relations)
	}
	if len(plan.RelationReview) != 1 || !strings.Contains(plan.RelationReview[0].Reason, "environment mismatch") {
		t.Fatalf("relation review = %+v", plan.RelationReview)
	}

	dry, err := ApplyDeploymentGroups(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.Created != 2 || dry.RelationsCreated != 3 || dry.RelationsSkipped != 1 {
		t.Fatalf("dry report = %+v", dry)
	}
	if got := serviceLayerCountCIs(t, repo, types["deployment_group"].ID); got != 0 {
		t.Fatalf("dry run created %d deployment groups", got)
	}

	report, err := ApplyDeploymentGroups(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Created != 2 || report.RelationsCreated != 3 || report.RelationsSkipped != 1 {
		t.Fatalf("apply report = %+v", report)
	}
	dg1 := serviceLayerFindCIByUnique(t, db, types["deployment_group"].ID, attrs["deployment_group"]["deployment_group_code"].ID, "cluster-1")
	if dg1 == 0 {
		t.Fatal("deployment_group for cluster-1 was not created")
	}
	if got := applyValueByAttr(t, db, dg1, attrs["deployment_group"]["name"].ID); got != "Cluster 1" {
		t.Fatalf("name = %v", got)
	}
	if got := applyValueByAttr(t, db, dg1, attrs["deployment_group"]["environment"].ID); got != "prod" {
		t.Fatalf("environment = %v", got)
	}
	if got := applyValueByAttr(t, db, dg1, attrs["deployment_group"]["source_system"].ID); got != "legacy" {
		t.Fatalf("source_system = %v", got)
	}
	if got := applyValueByAttr(t, db, dg1, attrs["deployment_group"]["service_ref"].ID); got != "svc-app-1" {
		t.Fatalf("service_ref = %v", got)
	}
	if got := applyValueByAttr(t, db, dg1, attrs["deployment_group"]["lifecycle_status"].ID); got != "in_use" {
		t.Fatalf("lifecycle_status = %v", got)
	}
	if mapping, err := repo.LayerMappingFor(ctx, cluster1.ID, "deployment_group"); err != nil || mapping == nil || mapping.TargetCIID != dg1 {
		t.Fatalf("mapping = %+v, err = %v", mapping, err)
	}
	var deployed int64
	if err := db.Model(&cimodel.Relation{}).Where(
		"first_ci_id = ? AND second_ci_id = ? AND relation_type_id = ?",
		appService.ID, dg1, relationTypes["DEPLOYED_TO"],
	).Count(&deployed).Error; err != nil || deployed != 1 {
		t.Fatalf("DEPLOYED_TO count = %d, err = %v", deployed, err)
	}
	var member int64
	if err := db.Model(&cimodel.Relation{}).Where(
		"first_ci_id = ? AND second_ci_id = ? AND relation_type_id = ?",
		dg1, serviceInstance1.ID, relationTypes["HAS_MEMBER"],
	).Count(&member).Error; err != nil || member != 1 {
		t.Fatalf("HAS_MEMBER count = %d, err = %v", member, err)
	}
	dg2 := serviceLayerFindCIByUnique(t, db, types["deployment_group"].ID, attrs["deployment_group"]["deployment_group_code"].ID, "cluster-2")
	if dg2 == 0 {
		t.Fatal("deployment_group for cluster-2 was not created")
	}
	var mismatch int64
	if err := db.Model(&cimodel.Relation{}).Where(
		"first_ci_id = ? AND second_ci_id = ?",
		dg2, serviceInstance2.ID,
	).Count(&mismatch).Error; err != nil || mismatch != 0 {
		t.Fatalf("cross-environment relation count = %d, err = %v", mismatch, err)
	}
	if got := serviceLayerCountCIs(t, repo, types["app_cluster"].ID); got != 2 {
		t.Fatalf("legacy app_cluster count = %d, want 2", got)
	}

	again, err := ApplyDeploymentGroups(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.Created != 0 || again.Existing != 2 || again.RelationsCreated != 0 || again.RelationsExisting != 3 || again.RelationsSkipped != 1 {
		t.Fatalf("second report = %+v", again)
	}
	if got := serviceLayerCountCIs(t, repo, types["deployment_group"].ID); got != 2 {
		t.Fatalf("second apply duplicated deployment groups: %d", got)
	}
}

func TestLoadEffectiveModelMetasIncludesInheritedAttributes(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeInheritance{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	base, baseAttrs := seedApplyModel(t, db, "base_model", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true},
		{name: "name", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
	})
	child, _ := seedApplyModel(t, db, "app_cluster", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "owner_team", typ: "2", indexed: true},
	})
	if err := db.Create(&citypemodel.CITypeInheritance{ParentID: base.ID, ChildID: child.ID}).Error; err != nil {
		t.Fatalf("seed inheritance: %v", err)
	}
	metas, err := loadEffectiveModelMetas(db, []string{"app_cluster"})
	if err != nil {
		t.Fatalf("load effective metas: %v", err)
	}
	meta := metas["app_cluster"]
	if meta == nil || meta.ByName["environment"].Attribute.ID != baseAttrs["environment"].ID || meta.ByName["name"].Attribute.ID != baseAttrs["name"].ID {
		t.Fatalf("inherited attributes not resolved: %+v", meta)
	}
}
