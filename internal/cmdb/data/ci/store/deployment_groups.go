package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Deployment groups bridge the legacy app_cluster table into the AIOps L4
// deployment_group model. It is additive and resumable: the legacy CIs and
// edges stay untouched, a layer mapping row records every source -> target
// pair, and a second run reuses existing targets and relations.
//
// One legacy app_cluster maps to one deployment_group whose stable code is the
// legacy UUID, so the two graphs can be joined by identity as well as by the
// mapping table. Legacy application/application_service and
// app_instance/service_instance mappings are reused when mirroring the two
// structural edges:
//
//	application CONTAINS app_cluster      -> application_service DEPLOYED_TO deployment_group
//	app_cluster HAS_MEMBER app_instance   -> deployment_group HAS_MEMBER service_instance
//
// Edges whose endpoints disagree on environment stay in review instead of
// being mirrored across environments; the legacy edge remains readable.

const deploymentGroupBatch = "deployment-groups"
const serviceLayerMappingBatch = "service-layers"

var errDeploymentGroupDryRunRollback = errors.New("deployment group migration dry run rollback")

type DeploymentGroupPlan struct {
	Rows             []DeploymentGroupPlanRow      `json:"rows"`
	Items            []DeploymentGroupPlanItem     `json:"items,omitempty"`
	Review           []DeploymentGroupReviewRow    `json:"review,omitempty"`
	RelationReview   []DeploymentGroupRelationSkip `json:"relation_review,omitempty"`
	MissingSources   []string                      `json:"missing_sources,omitempty"`
	MissingTargets   []string                      `json:"missing_targets,omitempty"`
	TotalInstances   int64                         `json:"total_instances"`
	Mappable         int64                         `json:"mappable"`
	ExistingMappings int64                         `json:"existing_mappings"`
	ReviewCount      int64                         `json:"review_count"`
	Relations        DeploymentGroupRelationPlan   `json:"relations"`
}

type DeploymentGroupPlanRow struct {
	SourceModel string `json:"source_model"`
	TargetModel string `json:"target_model"`
	Instances   int64  `json:"instances"`
	Mappable    int64  `json:"mappable"`
	Existing    int64  `json:"existing"`
	Review      int64  `json:"review"`
}

type DeploymentGroupPlanItem struct {
	SourceCIID     model.ID `json:"source_ci_id"`
	Name           string   `json:"name,omitempty"`
	TargetCode     string   `json:"target_code,omitempty"`
	Environment    string   `json:"environment,omitempty"`
	ServiceRef     string   `json:"service_ref,omitempty"`
	ExistingTarget model.ID `json:"existing_target_ci_id,omitempty"`
	Status         string   `json:"status"`
}

type DeploymentGroupReviewRow struct {
	SourceModel string   `json:"source_model"`
	CIID        model.ID `json:"ci_id"`
	Name        string   `json:"name,omitempty"`
	Identifier  string   `json:"identifier,omitempty"`
	Reason      string   `json:"reason"`
}

type DeploymentGroupRelationPlan struct {
	ApplicationPlanned  int64 `json:"application_planned"`
	ApplicationExisting int64 `json:"application_existing"`
	ApplicationSkipped  int64 `json:"application_skipped"`
	MemberPlanned       int64 `json:"member_planned"`
	MemberExisting      int64 `json:"member_existing"`
	MemberSkipped       int64 `json:"member_skipped"`
}

type DeploymentGroupRelationSkip struct {
	Category     string   `json:"category"`
	LegacyFirst  model.ID `json:"legacy_first_ci_id"`
	LegacySecond model.ID `json:"legacy_second_ci_id"`
	Reason       string   `json:"reason"`
}

type DeploymentGroupApplyReport struct {
	DryRun            bool                          `json:"dry_run"`
	Batch             string                        `json:"batch"`
	Created           int64                         `json:"created"`
	Updated           int64                         `json:"updated"`
	Existing          int64                         `json:"existing"`
	Skipped           int64                         `json:"skipped"`
	RelationsCreated  int64                         `json:"relations_created"`
	RelationsExisting int64                         `json:"relations_existing"`
	RelationsSkipped  int64                         `json:"relations_skipped"`
	Review            []DeploymentGroupReviewRow    `json:"review,omitempty"`
	RelationReview    []DeploymentGroupRelationSkip `json:"relation_review,omitempty"`
	MissingSources    []string                      `json:"missing_sources,omitempty"`
	MissingTargets    []string                      `json:"missing_targets,omitempty"`
}

type deploymentGroupSnapshot struct {
	metas              map[string]*hostMappingModelMeta
	clusters           []cimodel.CI
	clusterValues      map[model.ID][]cibiz.ValueRow
	clusterIdentifiers map[model.ID]string
	clusterNames       map[model.ID]string
	clusterEnvironment map[model.ID]string
	clusterDataStatus  map[model.ID]string
	clusterReviews     map[model.ID]string
	clusterValid       map[model.ID]bool
	dgMappings         map[model.ID]model.ID
	appMappings        map[model.ID]model.ID
	instanceMappings   map[model.ID]model.ID
	targetValues       map[model.ID][]cibiz.ValueRow
	appServiceEnv      map[model.ID]string
	instanceEnv        map[model.ID]string
	instanceSourceEnv  map[model.ID]string
	targetUnique       map[model.ID]string
	relations          []cimodel.Relation
	relationByPair     map[[2]model.ID]cimodel.Relation
	appIDs             map[model.ID]bool
	instanceIDs        map[model.ID]bool
	clusterIDs         map[model.ID]bool
	rules              map[[2]model.ID]citypemodel.CITypeRelation
	serviceRefs        map[model.ID]string
}

func metaAttrID(meta *hostMappingModelMeta, name string) model.ID {
	if meta == nil {
		return 0
	}
	if attr, ok := meta.ByName[name]; ok {
		return attr.Attribute.ID
	}
	return 0
}

func metaText(rows []cibiz.ValueRow, meta *hostMappingModelMeta, name string) string {
	return strings.TrimSpace(rowsText(rows, metaAttrID(meta, name)))
}

type deploymentGroupRelationAction struct {
	category     string
	legacyFirst  model.ID
	legacySecond model.ID
	firstCIID    model.ID
	secondCIID   model.ID
	rule         citypemodel.CITypeRelation
	skipReason   string
	existing     bool
}

func buildDeploymentGroupSnapshot(ctx context.Context, db *gorm.DB) (*deploymentGroupSnapshot, error) {
	names := []string{"app_cluster", "deployment_group", "application", "application_service", "app_instance", "service_instance", "db_cluster", "container"}
	metas, err := loadEffectiveModelMetas(db, names)
	if err != nil {
		return nil, fmt.Errorf("deployment groups: load model metadata: %w", err)
	}
	snap := &deploymentGroupSnapshot{
		metas:              metas,
		clusterValues:      map[model.ID][]cibiz.ValueRow{},
		clusterIdentifiers: map[model.ID]string{},
		clusterNames:       map[model.ID]string{},
		clusterEnvironment: map[model.ID]string{},
		clusterDataStatus:  map[model.ID]string{},
		clusterReviews:     map[model.ID]string{},
		clusterValid:       map[model.ID]bool{},
		dgMappings:         map[model.ID]model.ID{},
		appMappings:        map[model.ID]model.ID{},
		instanceMappings:   map[model.ID]model.ID{},
		targetValues:       map[model.ID][]cibiz.ValueRow{},
		appServiceEnv:      map[model.ID]string{},
		instanceEnv:        map[model.ID]string{},
		instanceSourceEnv:  map[model.ID]string{},
		targetUnique:       map[model.ID]string{},
		relationByPair:     map[[2]model.ID]cimodel.Relation{},
		appIDs:             map[model.ID]bool{},
		instanceIDs:        map[model.ID]bool{},
		clusterIDs:         map[model.ID]bool{},
		rules:              map[[2]model.ID]citypemodel.CITypeRelation{},
		serviceRefs:        map[model.ID]string{},
	}
	for _, name := range names {
		if snap.metas[name] == nil {
			if name == "app_cluster" || name == "deployment_group" {
				return snap, nil
			}
		}
	}
	clusterMeta := snap.metas["app_cluster"]
	dgMeta := snap.metas["deployment_group"]
	appMeta := snap.metas["application"]
	appServiceMeta := snap.metas["application_service"]
	instanceMeta := snap.metas["app_instance"]
	serviceInstanceMeta := snap.metas["service_instance"]
	if clusterMeta == nil || dgMeta == nil || appMeta == nil || appServiceMeta == nil || instanceMeta == nil || serviceInstanceMeta == nil {
		return snap, nil
	}

	repo := NewRepo(db)
	clusters, err := loadCIsByType(db, clusterMeta.Type.ID)
	if err != nil {
		return nil, err
	}
	snap.clusters = clusters
	clusterIDs := make([]model.ID, 0, len(clusters))
	for _, ci := range clusters {
		clusterIDs = append(clusterIDs, ci.ID)
		snap.clusterIDs[ci.ID] = true
	}
	clusterValues, err := repo.ValueRowsForCIs(ctx, clusterIDs)
	if err != nil {
		return nil, fmt.Errorf("deployment groups: load app_cluster values: %w", err)
	}
	snap.clusterValues = clusterValues

	appCIs, err := loadCIsByType(db, appMeta.Type.ID)
	if err != nil {
		return nil, err
	}
	for _, ci := range appCIs {
		snap.appIDs[ci.ID] = true
	}
	instanceCIs, err := loadCIsByType(db, instanceMeta.Type.ID)
	if err != nil {
		return nil, err
	}
	instanceIDs := make([]model.ID, 0, len(instanceCIs))
	for _, ci := range instanceCIs {
		snap.instanceIDs[ci.ID] = true
		instanceIDs = append(instanceIDs, ci.ID)
	}
	instanceValues, err := repo.ValueRowsForCIs(ctx, instanceIDs)
	if err != nil {
		return nil, fmt.Errorf("deployment groups: load app_instance values: %w", err)
	}
	for id, rows := range instanceValues {
		snap.instanceSourceEnv[id] = metaText(rows, instanceMeta, "environment")
	}

	var mappings []cimodel.LayerMapping
	if err := db.Where("batch IN ? AND delete_marker = 0 AND deleted_at IS NULL",
		[]string{serviceLayerMappingBatch, deploymentGroupBatch}).Find(&mappings).Error; err != nil {
		return nil, fmt.Errorf("deployment groups: load layer mappings: %w", err)
	}
	targetIDs := make([]model.ID, 0)
	for _, m := range mappings {
		if m.Batch == serviceLayerMappingBatch && m.SourceModel == "application" && m.TargetModel == "application_service" {
			snap.appMappings[m.SourceCIID] = m.TargetCIID
		}
		if m.Batch == serviceLayerMappingBatch && m.SourceModel == "app_instance" && m.TargetModel == "service_instance" {
			snap.instanceMappings[m.SourceCIID] = m.TargetCIID
		}
		if m.Batch == deploymentGroupBatch && m.SourceModel == "app_cluster" && m.TargetModel == "deployment_group" {
			snap.dgMappings[m.SourceCIID] = m.TargetCIID
		}
		if m.TargetCIID != 0 {
			targetIDs = append(targetIDs, m.TargetCIID)
		}
	}
	targetValues, err := repo.ValueRowsForCIs(ctx, uniqueIDs(targetIDs))
	if err != nil {
		return nil, fmt.Errorf("deployment groups: load mapped target values: %w", err)
	}
	snap.targetValues = targetValues
	for _, target := range snap.appMappings {
		if rows, ok := targetValues[target]; ok {
			snap.targetUnique[target] = metaText(rows, appServiceMeta, "application_service_code")
			if snap.targetUnique[target] == "" {
				snap.targetUnique[target] = metaText(rows, appServiceMeta, appServiceMeta.Type.Name)
			}
		}
	}
	for _, local := range []struct {
		mapping map[model.ID]model.ID
		meta    *hostMappingModelMeta
		env     map[model.ID]string
	}{
		{snap.appMappings, appServiceMeta, snap.appServiceEnv},
		{snap.instanceMappings, serviceInstanceMeta, snap.instanceEnv},
	} {
		for _, target := range local.mapping {
			rows := targetValues[target]
			if rows == nil {
				continue
			}
			local.env[target] = metaText(rows, local.meta, "environment")
			if local.meta == appServiceMeta {
				snap.targetUnique[target] = metaText(rows, local.meta, "application_service_code")
			}
		}
	}

	// Active legacy relations and the target relation rules.
	if err := db.Where("delete_marker = 0").Find(&snap.relations).Error; err != nil {
		return nil, fmt.Errorf("deployment groups: load relations: %w", err)
	}
	for _, relation := range snap.relations {
		key := [2]model.ID{relation.FirstCIID, relation.SecondCIID}
		if _, exists := snap.relationByPair[key]; !exists {
			snap.relationByPair[key] = relation
		}
	}
	var typeRelations []citypemodel.CITypeRelation
	if err := db.Where("delete_marker = 0").Find(&typeRelations).Error; err != nil {
		return nil, fmt.Errorf("deployment groups: load relation rules: %w", err)
	}
	for _, rule := range typeRelations {
		snap.rules[[2]model.ID{rule.ParentID, rule.ChildID}] = rule
	}

	// Index the legacy source rows; duplicates stay in review.
	counts := map[string]int{}
	for _, ci := range clusters {
		rows := clusterValues[ci.ID]
		identifier := metaText(rows, clusterMeta, "uuid")
		if identifier == "" {
			identifier = metaText(rows, clusterMeta, clusterMeta.Type.Name)
		}
		name := metaText(rows, clusterMeta, "name")
		if name == "" {
			name = metaText(rows, clusterMeta, "alias")
		}
		if name == "" {
			name = identifier
		}
		snap.clusterIdentifiers[ci.ID] = identifier
		snap.clusterNames[ci.ID] = name
		snap.clusterEnvironment[ci.ID] = metaText(rows, clusterMeta, "environment")
		snap.clusterDataStatus[ci.ID] = metaText(rows, clusterMeta, "data_status")
		if identifier != "" {
			counts[identifier]++
		}
	}
	for _, ci := range clusters {
		identifier := snap.clusterIdentifiers[ci.ID]
		reason := ""
		switch {
		case identifier == "":
			reason = "missing the model's unique identifier"
		case counts[identifier] > 1:
			reason = "duplicate unique identifier " + identifier
		}
		if reason != "" {
			snap.clusterReviews[ci.ID] = reason
		} else {
			snap.clusterValid[ci.ID] = true
		}
	}

	// A deployment group's service_ref follows the unique mapped parent
	// application_service, when the legacy application -> app_cluster edge
	// names one.
	for _, relation := range snap.relations {
		if !snap.appIDs[relation.FirstCIID] || !snap.clusterIDs[relation.SecondCIID] {
			continue
		}
		appService, ok := snap.appMappings[relation.FirstCIID]
		if !ok {
			continue
		}
		code := snap.targetUnique[appService]
		if code == "" {
			continue
		}
		cluster := relation.SecondCIID
		if existing := snap.serviceRefs[cluster]; existing != "" && existing != code {
			snap.serviceRefs[cluster] = ""
			continue
		}
		snap.serviceRefs[cluster] = code
	}
	return snap, nil
}

func planDeploymentGroupRelations(snap *deploymentGroupSnapshot) ([]deploymentGroupRelationAction, error) {
	return planDeploymentGroupRelationsMode(snap, false)
}

func planDeploymentGroupRelationsMode(snap *deploymentGroupSnapshot, includeEnvironmentMismatch bool) ([]deploymentGroupRelationAction, error) {
	clusterMeta := snap.metas["app_cluster"]
	dgMeta := snap.metas["deployment_group"]
	appServiceMeta := snap.metas["application_service"]
	serviceInstanceMeta := snap.metas["service_instance"]
	if clusterMeta == nil || dgMeta == nil || appServiceMeta == nil || serviceInstanceMeta == nil {
		return nil, nil
	}
	appRule, appRuleOK := snap.rules[[2]model.ID{appServiceMeta.Type.ID, dgMeta.Type.ID}]
	memberRule, memberRuleOK := snap.rules[[2]model.ID{dgMeta.Type.ID, serviceInstanceMeta.Type.ID}]
	var actions []deploymentGroupRelationAction
	for _, relation := range snap.relations {
		switch {
		case snap.appIDs[relation.FirstCIID] && snap.clusterIDs[relation.SecondCIID]:
			action := deploymentGroupRelationAction{
				category: "application", legacyFirst: relation.FirstCIID, legacySecond: relation.SecondCIID,
			}
			cluster := relation.SecondCIID
			if !snap.clusterValid[cluster] {
				action.skipReason = "app_cluster kept in review"
				actions = append(actions, action)
				continue
			}
			appService, ok := snap.appMappings[relation.FirstCIID]
			if !ok || appService == 0 {
				action.skipReason = "application has no application_service mapping"
				actions = append(actions, action)
				continue
			}
			if !appRuleOK {
				action.skipReason = "no model relation rule application_service -> deployment_group"
				actions = append(actions, action)
				continue
			}
			leftEnv := snap.appServiceEnv[appService]
			rightEnv := snap.clusterEnvironment[cluster]
			if !includeEnvironmentMismatch && leftEnv != "" && rightEnv != "" && !strings.EqualFold(leftEnv, rightEnv) {
				action.skipReason = fmt.Sprintf("environment mismatch: application_service=%s app_cluster=%s", leftEnv, rightEnv)
				actions = append(actions, action)
				continue
			}
			action.firstCIID = appService
			action.secondCIID = snap.dgMappings[cluster]
			action.rule = appRule
			if action.secondCIID == 0 {
				actions = append(actions, action)
				continue
			}
			actions = append(actions, classifyExistingRelation(snap, action))
		case snap.clusterIDs[relation.FirstCIID] && snap.instanceIDs[relation.SecondCIID]:
			action := deploymentGroupRelationAction{
				category: "member", legacyFirst: relation.FirstCIID, legacySecond: relation.SecondCIID,
			}
			cluster := relation.FirstCIID
			if !snap.clusterValid[cluster] {
				action.skipReason = "app_cluster kept in review"
				actions = append(actions, action)
				continue
			}
			serviceInstance, ok := snap.instanceMappings[relation.SecondCIID]
			if !ok || serviceInstance == 0 {
				action.skipReason = "app_instance has no service_instance mapping"
				actions = append(actions, action)
				continue
			}
			if !memberRuleOK {
				action.skipReason = "no model relation rule deployment_group -> service_instance"
				actions = append(actions, action)
				continue
			}
			leftEnv := snap.instanceEnv[serviceInstance]
			rightEnv := snap.clusterEnvironment[cluster]
			sourceEnv := snap.instanceSourceEnv[relation.SecondCIID]
			switch {
			case !includeEnvironmentMismatch && leftEnv != "" && rightEnv != "" && !strings.EqualFold(leftEnv, rightEnv):
				action.skipReason = fmt.Sprintf("environment mismatch: service_instance=%s app_cluster=%s", leftEnv, rightEnv)
				actions = append(actions, action)
				continue
			case !includeEnvironmentMismatch && leftEnv == "" && sourceEnv != "" && rightEnv != "" && !strings.EqualFold(sourceEnv, rightEnv):
				action.skipReason = fmt.Sprintf("environment mismatch: app_instance=%s app_cluster=%s", sourceEnv, rightEnv)
				actions = append(actions, action)
				continue
			}
			action.firstCIID = snap.dgMappings[cluster]
			action.secondCIID = serviceInstance
			action.rule = memberRule
			if action.firstCIID == 0 {
				actions = append(actions, action)
				continue
			}
			actions = append(actions, classifyExistingRelation(snap, action))
		}
	}
	return actions, nil
}

func classifyExistingRelation(snap *deploymentGroupSnapshot, action deploymentGroupRelationAction) deploymentGroupRelationAction {
	if action.firstCIID == 0 || action.secondCIID == 0 {
		return action
	}
	if action.firstCIID == action.secondCIID {
		action.skipReason = "self relation after mapping"
		return action
	}
	existing, ok := snap.relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]
	if !ok {
		return action
	}
	if existing.RelationTypeID == action.rule.RelationTypeID {
		action.existing = true
		return action
	}
	action.skipReason = fmt.Sprintf("mapped pair already has relation type %d", existing.RelationTypeID)
	return action
}

func relationPlanCounts(actions []deploymentGroupRelationAction) (DeploymentGroupRelationPlan, []DeploymentGroupRelationSkip) {
	var plan DeploymentGroupRelationPlan
	var review []DeploymentGroupRelationSkip
	for _, action := range actions {
		switch action.category {
		case "application":
			switch {
			case action.skipReason != "":
				plan.ApplicationSkipped++
			case action.existing:
				plan.ApplicationExisting++
			default:
				plan.ApplicationPlanned++
			}
		case "member":
			switch {
			case action.skipReason != "":
				plan.MemberSkipped++
			case action.existing:
				plan.MemberExisting++
			default:
				plan.MemberPlanned++
			}
		}
		if action.skipReason != "" {
			review = append(review, DeploymentGroupRelationSkip{
				Category: action.category, LegacyFirst: action.legacyFirst, LegacySecond: action.legacySecond,
				Reason: action.skipReason,
			})
		}
	}
	return plan, review
}

func buildDeploymentGroupPlan(ctx context.Context, db *gorm.DB) (*DeploymentGroupPlan, *deploymentGroupSnapshot, []deploymentGroupRelationAction, error) {
	plan := &DeploymentGroupPlan{Rows: []DeploymentGroupPlanRow{}, MissingSources: []string{}, MissingTargets: []string{}}
	snap, err := buildDeploymentGroupSnapshot(ctx, db)
	if err != nil {
		return plan, nil, nil, err
	}
	for _, name := range []string{"app_cluster"} {
		if snap.metas[name] == nil {
			plan.MissingSources = append(plan.MissingSources, name)
		}
	}
	for _, name := range []string{"deployment_group"} {
		if snap.metas[name] == nil {
			plan.MissingTargets = append(plan.MissingTargets, name)
		}
	}
	if len(plan.MissingSources) > 0 || len(plan.MissingTargets) > 0 {
		return plan, snap, nil, nil
	}
	row := DeploymentGroupPlanRow{SourceModel: "app_cluster", TargetModel: "deployment_group"}
	for _, ci := range snap.clusters {
		row.Instances++
		plan.TotalInstances++
		if reason, bad := snap.clusterReviews[ci.ID]; bad {
			row.Review++
			plan.ReviewCount++
			plan.Review = append(plan.Review, DeploymentGroupReviewRow{
				SourceModel: "app_cluster", CIID: ci.ID, Name: snap.clusterNames[ci.ID],
				Identifier: snap.clusterIdentifiers[ci.ID], Reason: reason,
			})
			continue
		}
		row.Mappable++
		plan.Mappable++
		item := DeploymentGroupPlanItem{
			SourceCIID: ci.ID, Name: snap.clusterNames[ci.ID],
			TargetCode:  snap.clusterIdentifiers[ci.ID],
			Environment: snap.clusterEnvironment[ci.ID],
			ServiceRef:  snap.serviceRefs[ci.ID],
		}
		if target, mapped := snap.dgMappings[ci.ID]; mapped && target != 0 {
			item.ExistingTarget = target
			item.Status = "existing"
			row.Existing++
			plan.ExistingMappings++
		} else {
			item.Status = "create"
		}
		plan.Items = append(plan.Items, item)
	}
	actions, err := planDeploymentGroupRelations(snap)
	if err != nil {
		return plan, snap, nil, err
	}
	plan.Relations, plan.RelationReview = relationPlanCounts(actions)
	plan.Rows = append(plan.Rows, row)
	return plan, snap, actions, nil
}

// PlanDeploymentGroups is the read-only inventory for the legacy app_cluster
// -> deployment_group migration.
func PlanDeploymentGroups(ctx context.Context, db *gorm.DB) (*DeploymentGroupPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, _, _, err := buildDeploymentGroupPlan(ctx, db)
	return plan, err
}

// ApplyDeploymentGroups materializes the reviewed mapping. Dry-run runs the
// same plan inside a transaction and rolls it back; apply creates/updates the
// targets, records mapping rows, and adds the mirrored structural relations.
func ApplyDeploymentGroups(ctx context.Context, db *gorm.DB, dryRun bool) (*DeploymentGroupApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &DeploymentGroupApplyReport{DryRun: dryRun, Batch: deploymentGroupBatch}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, snap, actions, err := buildDeploymentGroupPlan(ctx, tx)
		if err != nil {
			return err
		}
		report.Review = plan.Review
		report.RelationReview = plan.RelationReview
		report.MissingSources = plan.MissingSources
		report.MissingTargets = plan.MissingTargets
		if len(plan.MissingSources) > 0 || len(plan.MissingTargets) > 0 {
			return fmt.Errorf("deployment groups: missing source or target model: sources=%v targets=%v", plan.MissingSources, plan.MissingTargets)
		}
		report.Skipped = plan.ReviewCount
		if snap == nil || snap.metas["deployment_group"] == nil || snap.metas["app_cluster"] == nil {
			return fmt.Errorf("deployment groups: missing source or target model")
		}
		if dryRun {
			report.Created = plan.Mappable - plan.ExistingMappings
			report.Existing = plan.ExistingMappings
			report.RelationsCreated = plan.Relations.ApplicationPlanned + plan.Relations.MemberPlanned
			report.RelationsExisting = plan.Relations.ApplicationExisting + plan.Relations.MemberExisting
			report.RelationsSkipped = plan.Relations.ApplicationSkipped + plan.Relations.MemberSkipped
			return errDeploymentGroupDryRunRollback
		}

		dgMeta := snap.metas["deployment_group"]
		repo := NewRepo(tx)
		now := time.Now().UTC()
		// Write the target CIs first so relation planning sees every mapping.
		for i := range plan.Items {
			item := &plan.Items[i]
			if item.Status == "existing" && item.ExistingTarget != 0 {
				var existing cimodel.CI
				if err := tx.Where("id = ? AND delete_marker = 0", item.ExistingTarget).First(&existing).Error; err == nil {
					report.Existing++
					continue
				}
				// A stale mapping points at a missing target: recreate it.
				item.ExistingTarget = 0
				item.Status = "create"
			}
			cluster := clusterByID(snap.clusters, item.SourceCIID)
			if cluster == nil {
				return fmt.Errorf("deployment groups: source CI %d disappeared", item.SourceCIID)
			}
			observedAt := cluster.UpdatedAt
			if observedAt.IsZero() {
				observedAt = cluster.CreatedAt
			}
			if observedAt.IsZero() {
				observedAt = now
			}
			values := map[string]any{
				"deployment_group_code": item.TargetCode,
				"name":                  item.Name,
				"alias":                 item.Name,
				"source_system":         "legacy",
				"observed_at":           observedAt,
				"native_id":             snap.clusterIdentifiers[item.SourceCIID],
				"lifecycle_status":      mapLegacyLifecycle(snap.clusterDataStatus[item.SourceCIID]),
			}
			if env := snap.clusterEnvironment[item.SourceCIID]; env != "" {
				values["environment"] = env
			}
			if item.ServiceRef != "" {
				values["service_ref"] = item.ServiceRef
			}
			if owner := metaText(snap.clusterValues[item.SourceCIID], snap.metas["app_cluster"], "owner_team"); owner != "" {
				values["owner_team"] = owner
			}
			incoming, uniqueValue := buildTargetValues(dgMeta, values)
			if uniqueValue == "" {
				return fmt.Errorf("deployment groups: empty deployment_group_code for app_cluster %d", item.SourceCIID)
			}
			res, err := writeMappedCIIncoming(tx, dgMeta, uniqueValue, incoming, "app_cluster")
			if err != nil {
				return fmt.Errorf("deployment groups: write deployment_group for app_cluster %d: %w", item.SourceCIID, err)
			}
			if res.Created {
				report.Created++
			} else if len(res.Changes) > 0 {
				report.Updated++
			} else {
				report.Existing++
			}
			mappingRow := &cimodel.LayerMapping{
				Batch: deploymentGroupBatch, SourceModel: "app_cluster", SourceCIID: item.SourceCIID,
				TargetModel: "deployment_group", TargetCIID: res.CIID,
			}
			if err := repo.SaveLayerMapping(ctx, mappingRow); err != nil {
				return fmt.Errorf("deployment groups: save mapping for app_cluster %d: %w", item.SourceCIID, err)
			}
			snap.dgMappings[item.SourceCIID] = res.CIID
		}

		// Recompute relation actions with the freshly written mappings.
		actions, err = planDeploymentGroupRelations(snap)
		if err != nil {
			return err
		}
		relationsPlan, relationReview := relationPlanCounts(actions)
		report.RelationReview = relationReview
		report.RelationsExisting = relationsPlan.ApplicationExisting + relationsPlan.MemberExisting
		report.RelationsSkipped = relationsPlan.ApplicationSkipped + relationsPlan.MemberSkipped
		for _, action := range actions {
			if action.skipReason != "" || action.existing {
				continue
			}
			constraint := model.Constraint("")
			if action.rule.Constraint != nil {
				constraint = model.Constraint(strings.TrimSpace(*action.rule.Constraint))
			}
			_, err := addRelationTx(tx, cibiz.RelationAddSpec{
				FirstCIID:         action.firstCIID,
				SecondCIID:        action.secondCIID,
				RelationTypeID:    action.rule.RelationTypeID,
				FirstTypeID:       action.rule.ParentID,
				SecondTypeID:      action.rule.ChildID,
				Constraint:        constraint,
				EnforceConstraint: constraint.Valid(),
				EvidenceSource:    string(model.RelationEvidenceInference),
				ObservedAt:        &now,
			})
			if err != nil {
				if errors.Is(err, cibiz.ErrRelationConstraint) {
					report.RelationsSkipped++
					report.RelationReview = append(report.RelationReview, DeploymentGroupRelationSkip{
						Category: action.category, LegacyFirst: action.legacyFirst, LegacySecond: action.legacySecond,
						Reason: err.Error(),
					})
					continue
				}
				return fmt.Errorf("deployment groups: mirror %s relation %d -> %d: %w", action.category, action.legacyFirst, action.legacySecond, err)
			}
			switch action.category {
			case "application":
				report.RelationsCreated++
			case "member":
				report.RelationsCreated++
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDeploymentGroupDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func clusterByID(clusters []cimodel.CI, id model.ID) *cimodel.CI {
	for i := range clusters {
		if clusters[i].ID == id {
			return &clusters[i]
		}
	}
	return nil
}

// loadEffectiveModelMetas extends the direct attribute bindings loaded for
// host mapping with the attributes each type inherits. Legacy models such as
// app_cluster keep environment, name and data_status on base_model, so the
// direct-only view would silently drop them and skip environment checks.
func loadEffectiveModelMetas(db *gorm.DB, names []string) (map[string]*hostMappingModelMeta, error) {
	metas, err := loadHostMappingModelMetas(db, names)
	if err != nil {
		return nil, err
	}
	allIDs := make([]model.ID, 0, len(metas))
	seen := map[model.ID]bool{}
	for _, meta := range metas {
		if meta != nil && !seen[meta.Type.ID] {
			seen[meta.Type.ID] = true
			allIDs = append(allIDs, meta.Type.ID)
		}
	}
	parentsByChild := map[model.ID][]model.ID{}
	frontier := append([]model.ID(nil), allIDs...)
	for len(frontier) > 0 {
		var edges []citypemodel.CITypeInheritance
		if err := db.Where("child_id IN ?", frontier).Order("id").Find(&edges).Error; err != nil {
			return nil, fmt.Errorf("deployment groups: load inheritance: %w", err)
		}
		next := make([]model.ID, 0)
		for _, edge := range edges {
			parentsByChild[edge.ChildID] = append(parentsByChild[edge.ChildID], edge.ParentID)
			if !seen[edge.ParentID] {
				seen[edge.ParentID] = true
				allIDs = append(allIDs, edge.ParentID)
				next = append(next, edge.ParentID)
			}
		}
		frontier = next
	}
	var bindings []citypemodel.CITypeAttribute
	if err := db.Where("type_id IN ?", allIDs).Order("id").Find(&bindings).Error; err != nil {
		return nil, fmt.Errorf("deployment groups: load effective bindings: %w", err)
	}
	bindingsByType := map[model.ID][]citypemodel.CITypeAttribute{}
	attrIDs := make([]model.ID, 0, len(bindings))
	for _, binding := range bindings {
		bindingsByType[binding.TypeID] = append(bindingsByType[binding.TypeID], binding)
		attrIDs = append(attrIDs, binding.AttrID)
	}
	var attrs []citypemodel.Attribute
	if len(attrIDs) > 0 {
		if err := db.Where("id IN ?", attrIDs).Find(&attrs).Error; err != nil {
			return nil, fmt.Errorf("deployment groups: load effective attributes: %w", err)
		}
	}
	attrsByID := make(map[model.ID]citypemodel.Attribute, len(attrs))
	for _, attr := range attrs {
		attrsByID[attr.ID] = attr
	}
	for _, meta := range metas {
		if meta == nil {
			continue
		}
		// Breadth-first inheritance order: direct bindings already exist and
		// win; nearer parents fill in before deeper ancestors.
		order := []model.ID{meta.Type.ID}
		visited := map[model.ID]bool{meta.Type.ID: true}
		for i := 0; i < len(order); i++ {
			for _, parent := range parentsByChild[order[i]] {
				if !visited[parent] {
					visited[parent] = true
					order = append(order, parent)
				}
			}
		}
		for _, typeID := range order {
			for _, binding := range bindingsByType[typeID] {
				attr, ok := attrsByID[binding.AttrID]
				if !ok {
					continue
				}
				if _, exists := meta.ByName[attr.Name]; exists {
					continue
				}
				if _, exists := meta.ByID[attr.ID]; exists {
					continue
				}
				spec := cibiz.AttributeSpec{
					ID: attr.ID, Name: attr.Name, Alias: attr.Alias,
					ValueType: valuemodel.ValueType(attr.ValueType), IsList: attr.IsList,
					IsIndex: attr.IsIndex, IsUnique: attr.IsUnique, IsRequired: binding.IsRequired,
					IsDynamic: attr.IsDynamic, Ownership: binding.Ownership,
					IsPassword: attr.IsPassword, IsLink: attr.IsLink, IsFile: attr.IsFile,
					IsChoice: attr.IsChoice,
				}
				entry := hostMappingAttr{Attribute: attr, Binding: binding, Spec: spec}
				meta.ByName[attr.Name] = entry
				meta.ByID[attr.ID] = entry
				meta.Specs[attr.ID] = spec
			}
		}
	}
	return metas, nil
}
