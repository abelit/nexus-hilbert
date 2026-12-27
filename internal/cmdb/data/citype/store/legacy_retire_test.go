package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestApplyLegacyModelRetirementRequiresVerification(t *testing.T) {
	_, db := newWriteRepo(t)
	if err := db.AutoMigrate(&cimodel.LayerMapping{}, &cimodel.Relation{}); err != nil {
		t.Fatalf("migrate ci tables: %v", err)
	}
	repo := NewRepo(db)
	attr := seedAttr(t, db, "uuid")
	service := mustType(t, repo, "service", attr.ID)
	ci := cimodel.CI{TypeID: service.ID, PropsJSON: "{}"}
	if err := db.Create(&ci).Error; err != nil {
		t.Fatalf("seed service CI: %v", err)
	}
	ctx := context.Background()
	verifyErr := errors.New("migration incomplete")
	if _, err := PlanLegacyModelRetirement(ctx, db, func(context.Context, *gorm.DB) error {
		return verifyErr
	}); !errors.Is(err, verifyErr) {
		t.Fatalf("plan error = %v, want verification error", err)
	}
	if _, err := ApplyLegacyModelRetirement(ctx, db, false, func(context.Context, *gorm.DB) error {
		return verifyErr
	}); !errors.Is(err, verifyErr) {
		t.Fatalf("apply error = %v, want verification error", err)
	}
	var enabled citypemodel.CIType
	if err := db.First(&enabled, service.ID).Error; err != nil {
		t.Fatalf("service model disappeared: %v", err)
	}
	if !enabled.Enabled {
		t.Fatal("service model was disabled despite verification failure")
	}
	var active int64
	if err := db.Model(&cimodel.CI{}).Where("type_id = ? AND delete_marker = 0", service.ID).Count(&active).Error; err != nil {
		t.Fatalf("count service CI: %v", err)
	}
	if active != 1 {
		t.Fatalf("service instances active = %d, want 1", active)
	}
}

func TestApplyLegacyModelRetirementRetiresOnlyAfterVerification(t *testing.T) {
	_, db := newWriteRepo(t)
	if err := db.AutoMigrate(&cimodel.LayerMapping{}, &cimodel.Relation{}); err != nil {
		t.Fatalf("migrate ci tables: %v", err)
	}
	repo := NewRepo(db)
	ctx := context.Background()

	uuid := seedAttr(t, db, "uuid")
	service := mustType(t, repo, "service", uuid.ID)
	appCluster := mustType(t, repo, "app_cluster", uuid.ID)
	appInstance := mustType(t, repo, "app_instance", uuid.ID)
	business := mustType(t, repo, "business_service", uuid.ID)
	appService := mustType(t, repo, "application_service", uuid.ID)
	serviceCatalog := mustType(t, repo, "service_catalog", uuid.ID)
	deploymentGroup := mustType(t, repo, "deployment_group", uuid.ID)
	serviceInstance := mustType(t, repo, "service_instance", uuid.ID)
	serviceLink := mustType(t, repo, "service_link", uuid.ID)
	product := mustType(t, repo, "product", uuid.ID)

	relationType := citypemodel.RelationType{Name: "HAS_BELONGING"}
	if err := db.Create(&relationType).Error; err != nil {
		t.Fatalf("seed relation type: %v", err)
	}
	constraint := "0"
	if err := db.Create(&citypemodel.CITypeRelation{
		ParentID: product.ID, ChildID: business.ID, RelationTypeID: relationType.ID, Constraint: &constraint,
	}).Error; err != nil {
		t.Fatalf("seed target rule: %v", err)
	}
	if err := db.Create(&citypemodel.CITypeRelation{
		ParentID: appCluster.ID, ChildID: appInstance.ID, RelationTypeID: relationType.ID, Constraint: &constraint,
	}).Error; err != nil {
		t.Fatalf("seed legacy rule: %v", err)
	}

	caller := citypemodel.Attribute{Name: "caller", Alias: "caller", ValueType: "2", IsReference: true, ReferenceTypeID: &service.ID}
	callee := citypemodel.Attribute{Name: "callee", Alias: "callee", ValueType: "2", IsReference: true, ReferenceTypeID: &service.ID}
	for _, attr := range []*citypemodel.Attribute{&caller, &callee} {
		if err := db.Create(attr).Error; err != nil {
			t.Fatalf("seed service_link attr: %v", err)
		}
		if err := db.Create(&citypemodel.CITypeAttribute{
			TypeID: serviceLink.ID, AttrID: attr.ID, DefaultShow: true,
		}).Error; err != nil {
			t.Fatalf("bind service_link attr: %v", err)
		}
	}
	view := citypemodel.PreferenceRelationView{
		UID: 1, Name: "产品服务", IsPublic: true,
		CRIDs: citypemodel.TypePairList{{ParentID: product.ID, ChildID: service.ID}},
	}
	if err := db.Create(&view).Error; err != nil {
		t.Fatalf("seed service tree: %v", err)
	}

	oldService := cimodel.CI{TypeID: service.ID, PropsJSON: "{}"}
	oldCluster := cimodel.CI{TypeID: appCluster.ID, PropsJSON: "{}"}
	oldInstance := cimodel.CI{TypeID: appInstance.ID, PropsJSON: "{}"}
	newBusiness := cimodel.CI{TypeID: business.ID, PropsJSON: "{}"}
	newAppService := cimodel.CI{TypeID: appService.ID, PropsJSON: "{}"}
	newCatalog := cimodel.CI{TypeID: serviceCatalog.ID, PropsJSON: "{}"}
	newDeploymentGroup := cimodel.CI{TypeID: deploymentGroup.ID, PropsJSON: "{}"}
	newServiceInstance := cimodel.CI{TypeID: serviceInstance.ID, PropsJSON: "{}"}
	for _, ci := range []*cimodel.CI{
		&oldService, &oldCluster, &oldInstance,
		&newBusiness, &newAppService, &newCatalog, &newDeploymentGroup, &newServiceInstance,
	} {
		if err := db.Create(ci).Error; err != nil {
			t.Fatalf("seed CI: %v", err)
		}
	}
	for _, mapping := range []cimodel.LayerMapping{
		{Batch: "service-layers", SourceModel: "service", SourceCIID: oldService.ID, TargetModel: "business_service", TargetCIID: newBusiness.ID},
		{Batch: "deployment-groups", SourceModel: "app_cluster", SourceCIID: oldCluster.ID, TargetModel: "deployment_group", TargetCIID: newDeploymentGroup.ID},
		{Batch: "service-layers", SourceModel: "app_instance", SourceCIID: oldInstance.ID, TargetModel: "service_instance", TargetCIID: newServiceInstance.ID},
	} {
		row := mapping
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed mapping: %v", err)
		}
	}

	oldRelation := cimodel.Relation{FirstCIID: oldCluster.ID, SecondCIID: oldInstance.ID, RelationTypeID: relationType.ID}
	targetRelation := cimodel.Relation{FirstCIID: newDeploymentGroup.ID, SecondCIID: newServiceInstance.ID, RelationTypeID: relationType.ID}
	for _, relation := range []*cimodel.Relation{&oldRelation, &targetRelation} {
		if err := db.Create(relation).Error; err != nil {
			t.Fatalf("seed relation: %v", err)
		}
	}

	verifyOK := func(context.Context, *gorm.DB) error { return nil }
	plan, err := PlanLegacyModelRetirement(ctx, db, verifyOK)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Blockers) != 0 {
		t.Fatalf("plan blockers = %v", plan.Blockers)
	}
	if plan.TotalInstances != 3 || plan.TotalRelations != 1 || plan.TotalRules != 1 {
		t.Fatalf("plan totals = %+v", plan)
	}
	if len(plan.AttributeRewrites) != 2 || len(plan.ViewRewrites) != 1 {
		t.Fatalf("rewrites = attrs=%d views=%d", len(plan.AttributeRewrites), len(plan.ViewRewrites))
	}
	for _, row := range plan.Models {
		if row.Status != "ready" || row.ActiveInstances != 1 || row.MappedInstances != 1 {
			t.Fatalf("model row = %+v", row)
		}
	}

	dry, err := ApplyLegacyModelRetirement(ctx, db, true, verifyOK)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.ModelsDisabled != 3 || dry.InstancesRemoved != 3 || dry.RelationsRemoved != 1 || dry.ModelsDeleted != 3 {
		t.Fatalf("dry report = %+v", dry)
	}
	var stillEnabled citypemodel.CIType
	if err := db.First(&stillEnabled, service.ID).Error; err != nil || !stillEnabled.Enabled {
		t.Fatalf("dry run changed service model: %+v err=%v", stillEnabled, err)
	}

	report, err := ApplyLegacyModelRetirement(ctx, db, false, verifyOK)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.DryRun || report.ModelsDisabled != 3 || report.ModelsDeleted != 3 ||
		report.InstancesRemoved != 3 || report.RelationsRemoved != 1 || report.RulesRemoved != 1 {
		t.Fatalf("report = %+v", report)
	}
	for _, old := range []citypemodel.CIType{service, appCluster, appInstance} {
		var count int64
		if err := db.Model(&citypemodel.CIType{}).Where("id = ? AND delete_marker = 0", old.ID).Count(&count).Error; err != nil {
			t.Fatalf("count model: %v", err)
		}
		if count != 0 {
			t.Fatalf("model %s is still active", old.Name)
		}
	}
	var activeOldRule int64
	if err := db.Model(&citypemodel.CITypeRelation{}).
		Where("parent_id = ? AND child_id = ? AND delete_marker = 0", appCluster.ID, appInstance.ID).
		Count(&activeOldRule).Error; err != nil || activeOldRule != 0 {
		t.Fatalf("legacy rule still active: %d err=%v", activeOldRule, err)
	}
	var activeTargetRule int64
	if err := db.Model(&citypemodel.CITypeRelation{}).
		Where("parent_id = ? AND child_id = ? AND delete_marker = 0", product.ID, business.ID).
		Count(&activeTargetRule).Error; err != nil || activeTargetRule != 1 {
		t.Fatalf("target rule count = %d err=%v, want 1", activeTargetRule, err)
	}
	var activeOldRelation, activeTargetRelation int64
	if err := db.Model(&cimodel.Relation{}).Where("first_ci_id = ? AND delete_marker = 0", oldCluster.ID).Count(&activeOldRelation).Error; err != nil || activeOldRelation != 0 {
		t.Fatalf("legacy relation still active: %d err=%v", activeOldRelation, err)
	}
	if err := db.Model(&cimodel.Relation{}).Where("first_ci_id = ? AND delete_marker = 0", newDeploymentGroup.ID).Count(&activeTargetRelation).Error; err != nil || activeTargetRelation != 1 {
		t.Fatalf("target relation count = %d err=%v, want 1", activeTargetRelation, err)
	}
	var checkCaller citypemodel.Attribute
	if err := db.First(&checkCaller, caller.ID).Error; err != nil {
		t.Fatalf("load caller attribute: %v", err)
	}
	if checkCaller.ReferenceTypeID == nil || *checkCaller.ReferenceTypeID != appService.ID {
		t.Fatalf("caller reference = %v, want application_service %d", checkCaller.ReferenceTypeID, appService.ID)
	}
	var checkView citypemodel.PreferenceRelationView
	if err := db.First(&checkView, view.ID).Error; err != nil {
		t.Fatalf("load service tree: %v", err)
	}
	if len(checkView.CRIDs) != 1 || checkView.CRIDs[0].ChildID != business.ID {
		t.Fatalf("service tree CRIDs = %+v, want child business_service", checkView.CRIDs)
	}
	var deleteHistory int64
	if err := db.Model(&cimodel.TypeHistory{}).
		Where("operate_type = ? AND type_id IN ?", string(model.CITypeOpDelete), []model.ID{service.ID, appCluster.ID, appInstance.ID}).
		Count(&deleteHistory).Error; err != nil || deleteHistory != 3 {
		t.Fatalf("delete history count = %d err=%v, want 3", deleteHistory, err)
	}
	if strings.TrimSpace(report.Models[0].Name) == "" {
		t.Fatal("report model name is empty")
	}

	again, err := PlanLegacyModelRetirement(ctx, db, verifyOK)
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	for _, row := range again.Models {
		if row.Status != "already_retired" {
			t.Fatalf("second plan row = %+v", row)
		}
	}
	second, err := ApplyLegacyModelRetirement(ctx, db, false, verifyOK)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if second.ModelsDeleted != 0 || second.ModelsDisabled != 0 {
		t.Fatalf("second report = %+v", second)
	}
}
