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

func TestApplyLegacyRelationCompletionProjectsCrossEnvAndEvidenceEdges(t *testing.T) {
	db := newTestDB(t)
	types, attrs, relationTypes := seedDeploymentGroupTest(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	dbClusterType, dbClusterAttrs := seedApplyModel(t, db, "db_cluster", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
	})
	containerType, containerAttrs := seedApplyModel(t, db, "container", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
	})
	types["db_cluster"] = dbClusterType
	types["container"] = containerType
	attrs["db_cluster"] = dbClusterAttrs
	attrs["container"] = containerAttrs
	for _, name := range []string{"DEPENDS_ON", "RUNS_ON"} {
		row := citypemodel.RelationType{Name: name}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		relationTypes[name] = row.ID
	}
	two := "2"
	for _, rule := range []struct {
		parent, child string
		relation      string
	}{
		{"service_instance", dbClusterType.Name, "DEPENDS_ON"},
		{"service_instance", containerType.Name, "RUNS_ON"},
	} {
		row := citypemodel.CITypeRelation{
			ParentID: types[rule.parent].ID, ChildID: types[rule.child].ID,
			RelationTypeID: relationTypes[rule.relation], Constraint: &two,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed rule %s->%s: %v", rule.parent, rule.child, err)
		}
	}

	app := seedApplyCI(t, db, types["application"], attrs["application"], map[string]any{
		"uuid": "app-legacy-1", "name": "App legacy 1",
	})
	appService := seedApplyCI(t, db, types["application_service"], attrs["application_service"], map[string]any{
		"application_service_code": "svc-legacy-1", "name": "App service legacy 1", "environment": "prod",
	})
	cluster := seedApplyCI(t, db, types["app_cluster"], attrs["app_cluster"], map[string]any{
		"uuid": "cluster-legacy-1", "name": "Cluster legacy 1", "alias": "Cluster legacy 1", "environment": "test",
		"data_status": "active",
	})
	deploymentGroup := seedApplyCI(t, db, types["deployment_group"], attrs["deployment_group"], map[string]any{
		"deployment_group_code": "dg-legacy-1", "name": "DG legacy 1", "environment": "test",
	})
	instance := seedApplyCI(t, db, types["app_instance"], attrs["app_instance"], map[string]any{
		"uuid": "inst-legacy-1", "name": "Instance legacy 1",
	})
	unmappedInstance := seedApplyCI(t, db, types["app_instance"], attrs["app_instance"], map[string]any{
		"uuid": "inst-legacy-unmapped", "name": "Instance legacy unmapped",
	})
	serviceInstance := seedApplyCI(t, db, types["service_instance"], attrs["service_instance"], map[string]any{
		"service_instance_code": "si-legacy-1", "name": "SI legacy 1", "environment": "prod",
	})
	dbCluster := seedApplyCI(t, db, dbClusterType, dbClusterAttrs, map[string]any{
		"uuid": "db-1", "name": "DB 1",
	})
	container := seedApplyCI(t, db, containerType, containerAttrs, map[string]any{
		"uuid": "container-1", "name": "Container 1",
	})
	for _, mapping := range []*cimodel.LayerMapping{
		{Batch: "service-layers", SourceModel: "application", SourceCIID: app.ID, TargetModel: "application_service", TargetCIID: appService.ID},
		{Batch: "deployment-groups", SourceModel: "app_cluster", SourceCIID: cluster.ID, TargetModel: "deployment_group", TargetCIID: deploymentGroup.ID},
		{Batch: "service-layers", SourceModel: "app_instance", SourceCIID: instance.ID, TargetModel: "service_instance", TargetCIID: serviceInstance.ID},
	} {
		if err := repo.SaveLayerMapping(ctx, mapping); err != nil {
			t.Fatalf("seed layer mapping: %v", err)
		}
	}
	for _, relation := range []cimodel.Relation{
		{FirstCIID: app.ID, SecondCIID: cluster.ID, RelationTypeID: relationTypes["CONTAINS"]},
		{FirstCIID: cluster.ID, SecondCIID: instance.ID, RelationTypeID: relationTypes["HAS_MEMBER"]},
		{FirstCIID: instance.ID, SecondCIID: dbCluster.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
		{FirstCIID: instance.ID, SecondCIID: container.ID, RelationTypeID: relationTypes["RUNS_ON"]},
		{FirstCIID: unmappedInstance.ID, SecondCIID: dbCluster.ID, RelationTypeID: relationTypes["DEPENDS_ON"]},
	} {
		row := relation
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	plan, err := PlanLegacyRelationCompletion(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Total != 5 || plan.Planned != 4 || plan.Existing != 0 || plan.Skipped != 1 {
		t.Fatalf("plan summary = %+v", plan)
	}
	if len(plan.Review) != 1 || !strings.Contains(plan.Review[0].Reason, "no service_instance mapping") {
		t.Fatalf("plan review = %+v", plan.Review)
	}
	for _, row := range plan.Rows {
		switch row.Category {
		case legacyCompletionApplicationDeployed, legacyCompletionDeploymentMember, legacyCompletionInstanceContainer:
			if row.Total != 1 || row.Planned != 1 || row.Existing != 0 || row.Skipped != 0 {
				t.Fatalf("row %s = %+v", row.Category, row)
			}
		case legacyCompletionInstanceDBDependency:
			if row.Total != 2 || row.Planned != 1 || row.Existing != 0 || row.Skipped != 1 {
				t.Fatalf("row %s = %+v", row.Category, row)
			}
		}
	}

	dry, err := ApplyLegacyRelationCompletion(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.Created != 4 || dry.Existing != 0 || dry.Skipped != 1 {
		t.Fatalf("dry report = %+v", dry)
	}
	if got := countActiveRelationsForTypes(t, db, relationTypes["CONTAINS"], relationTypes["DEPLOYED_TO"], relationTypes["HAS_MEMBER"], relationTypes["DEPENDS_ON"], relationTypes["RUNS_ON"]); got != 5 {
		t.Fatalf("dry run changed relation count: %d", got)
	}

	report, err := ApplyLegacyRelationCompletion(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.DryRun || report.Created != 4 || report.Existing != 0 || report.Skipped != 1 {
		t.Fatalf("apply report = %+v", report)
	}
	for _, check := range []struct {
		first, second model.ID
		relation      model.ID
	}{
		{appService.ID, deploymentGroup.ID, relationTypes["DEPLOYED_TO"]},
		{deploymentGroup.ID, serviceInstance.ID, relationTypes["HAS_MEMBER"]},
		{serviceInstance.ID, dbCluster.ID, relationTypes["DEPENDS_ON"]},
		{serviceInstance.ID, container.ID, relationTypes["RUNS_ON"]},
	} {
		var relation cimodel.Relation
		if err := db.Where("first_ci_id = ? AND second_ci_id = ? AND relation_type_id = ? AND delete_marker = 0",
			check.first, check.second, check.relation).First(&relation).Error; err != nil {
			t.Fatalf("missing target relation %d -> %d: %v", check.first, check.second, err)
		}
		if relation.EvidenceSource != string(model.RelationEvidenceInference) {
			t.Fatalf("relation evidence = %q, want inference", relation.EvidenceSource)
		}
		if relation.PropsJSON == nil || !strings.Contains(*relation.PropsJSON, legacyRelationCompletionBatch) {
			t.Fatalf("relation props = %v, want migration batch marker", relation.PropsJSON)
		}
	}
	if got := countActiveRelationsForTypes(t, db, relationTypes["CONTAINS"], relationTypes["DEPLOYED_TO"], relationTypes["HAS_MEMBER"], relationTypes["DEPENDS_ON"], relationTypes["RUNS_ON"]); got != 9 {
		t.Fatalf("relation count after apply = %d, want 9 (5 legacy + 4 target)", got)
	}

	againPlan, err := PlanLegacyRelationCompletion(ctx, db)
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	if againPlan.Total != 5 || againPlan.Planned != 0 || againPlan.Existing != 4 || againPlan.Skipped != 1 {
		t.Fatalf("second plan summary = %+v", againPlan)
	}
	again, err := ApplyLegacyRelationCompletion(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.Created != 0 || again.Existing != 4 || again.Skipped != 1 {
		t.Fatalf("second report = %+v", again)
	}
}

func countActiveRelationsForTypes(t *testing.T, db *gorm.DB, relationTypeIDs ...model.ID) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&cimodel.Relation{}).
		Where("delete_marker = 0 AND relation_type_id IN ?", relationTypeIDs).
		Count(&count).Error; err != nil {
		t.Fatalf("count relations: %v", err)
	}
	return count
}
