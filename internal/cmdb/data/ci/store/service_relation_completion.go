package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Completion of the last legacy service relations:
//
//   - service DEPENDS_ON application where the source service maps to
//     application_service or service_catalog, or where the target application
//     is already contained by a different business_service (cross-business
//     dependency);
//   - product HAS_BELONGING service and sla COVERS service whose service maps
//     to application_service or service_catalog.
//
// Target model pairs that have no stored rule get one M:N rule, created
// idempotently. The application_service self-pair already owns CALLS, so the
// legacy DEPENDS_ON edges there use CALLS with inference provenance rather
// than rewriting the model contract. Cross-business dependencies use the
// containing business_service as the target endpoint and preserve DEPENDS_ON.

const completionRuleConstraint = "2"

type completionRuleSpec struct {
	ParentModel    string
	ChildModel     string
	Relation       string
	RelationTypeID model.ID
	ParentID       model.ID
	ChildID        model.ID
}

type completionAction struct {
	relation       string
	firstLegacy    model.ID
	secondLegacy   model.ID
	firstCIID      model.ID
	secondCIID     model.ID
	parentTypeID   model.ID
	childTypeID    model.ID
	relationTypeID model.ID
	constraint     string
	existing       bool
	skipReason     string
}

type ServiceCompletionRow struct {
	Relation string `json:"relation"`
	Total    int64  `json:"total"`
	Planned  int64  `json:"planned"`
	Existing int64  `json:"existing"`
	Skipped  int64  `json:"skipped"`
}

type ServiceCompletionRuleRow struct {
	ParentModel string `json:"parent_model"`
	Relation    string `json:"relation"`
	ChildModel  string `json:"child_model"`
	Status      string `json:"status"`
}

type ServiceCompletionReview struct {
	Relation       string   `json:"relation"`
	FirstLegacyCI  model.ID `json:"first_legacy_ci_id"`
	SecondLegacyCI model.ID `json:"second_legacy_ci_id"`
	Reason         string   `json:"reason"`
}

type ServiceCompletionPlan struct {
	Rows          []ServiceCompletionRow     `json:"rows"`
	Rules         []ServiceCompletionRuleRow `json:"rules,omitempty"`
	Review        []ServiceCompletionReview  `json:"review,omitempty"`
	Total         int64                      `json:"total"`
	Planned       int64                      `json:"planned"`
	Existing      int64                      `json:"existing"`
	Skipped       int64                      `json:"skipped"`
	RulesPlanned  int64                      `json:"rules_planned"`
	RulesExisting int64                      `json:"rules_existing"`
}

type ServiceCompletionApplyReport struct {
	DryRun        bool                       `json:"dry_run"`
	RulesCreated  int64                      `json:"rules_created"`
	RulesExisting int64                      `json:"rules_existing"`
	Created       int64                      `json:"created"`
	Existing      int64                      `json:"existing"`
	Skipped       int64                      `json:"skipped"`
	Total         int64                      `json:"total"`
	Rows          []ServiceCompletionRow     `json:"rows"`
	Rules         []ServiceCompletionRuleRow `json:"rules,omitempty"`
	Review        []ServiceCompletionReview  `json:"review,omitempty"`
}

var errServiceCompletionDryRunRollback = errors.New("service relation completion dry run rollback")

func buildServiceCompletionPlan(ctx context.Context, db *gorm.DB) (*ServiceCompletionPlan, []completionAction, []completionRuleSpec, error) {
	plan := &ServiceCompletionPlan{}
	modelNames := []string{"service", "application", "product", "sla", "business_service", "application_service", "service_catalog"}
	metas, err := loadHostMappingModelMetas(db, modelNames)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("service completion: load models: %w", err)
	}
	for _, name := range modelNames {
		if metas[name] == nil {
			return nil, nil, nil, fmt.Errorf("service completion: model %q is missing", name)
		}
	}
	targetModels := map[string]bool{
		"business_service": true, "application_service": true, "service_catalog": true,
	}

	var relationTypes []citypemodel.RelationType
	if err := db.Find(&relationTypes).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service completion: load relation types: %w", err)
	}
	relationTypeByName := map[string]model.ID{}
	relationTypeName := map[model.ID]string{}
	for _, rt := range relationTypes {
		relationTypeByName[rt.Name] = rt.ID
		relationTypeName[rt.ID] = rt.Name
	}
	for _, name := range []string{"DEPENDS_ON", "CALLS", "HAS_BELONGING", "COVERS", "CONTAINS"} {
		if relationTypeByName[name] == 0 {
			return nil, nil, nil, fmt.Errorf("service completion: relation type %q is missing", name)
		}
	}

	sets := map[string]map[model.ID]bool{}
	for _, name := range []string{"service", "application", "product", "sla"} {
		cis, err := loadCIsByType(db, metas[name].Type.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		set := make(map[model.ID]bool, len(cis))
		for _, ci := range cis {
			set[ci.ID] = true
		}
		sets[name] = set
	}

	var mappings []cimodel.LayerMapping
	if err := db.Where("batch = ? AND delete_marker = 0 AND deleted_at IS NULL", governanceServiceLayerBatch).
		Find(&mappings).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service completion: load service mappings: %w", err)
	}
	type mappedTarget struct {
		modelName string
		ciID      model.ID
	}
	serviceTargets := map[model.ID]mappedTarget{}
	applicationTargets := map[model.ID]model.ID{}
	appServiceSet := map[model.ID]bool{}
	for _, mapping := range mappings {
		if mapping.SourceModel == "service" && targetModels[mapping.TargetModel] {
			serviceTargets[mapping.SourceCIID] = mappedTarget{modelName: mapping.TargetModel, ciID: mapping.TargetCIID}
		}
		if mapping.SourceModel == "application" && mapping.TargetModel == "application_service" {
			applicationTargets[mapping.SourceCIID] = mapping.TargetCIID
			appServiceSet[mapping.TargetCIID] = true
		}
	}

	var typeRelations []citypemodel.CITypeRelation
	if err := db.Where("delete_marker = 0").Order("id").Find(&typeRelations).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service completion: load model rules: %w", err)
	}
	ruleByPair := map[[2]model.ID]citypemodel.CITypeRelation{}
	for _, rule := range typeRelations {
		key := [2]model.ID{rule.ParentID, rule.ChildID}
		if _, exists := ruleByPair[key]; !exists {
			ruleByPair[key] = rule
		}
	}

	var relations []cimodel.Relation
	if err := db.Where("delete_marker = 0").Find(&relations).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service completion: load relations: %w", err)
	}
	relationByPair := map[[2]model.ID]cimodel.Relation{}
	for _, relation := range relations {
		key := [2]model.ID{relation.FirstCIID, relation.SecondCIID}
		if _, exists := relationByPair[key]; !exists {
			relationByPair[key] = relation
		}
	}
	// Existing business_service CONTAINS application_service parents, used to
	// represent cross-business dependencies without duplicating containment.
	businessCIs, err := loadCIsByType(db, metas["business_service"].Type.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	businessSet := make(map[model.ID]bool, len(businessCIs))
	for _, ci := range businessCIs {
		businessSet[ci.ID] = true
	}
	containingBusiness := map[model.ID]model.ID{}
	for _, relation := range relations {
		if relation.RelationTypeID != relationTypeByName["CONTAINS"] {
			continue
		}
		if businessSet[relation.FirstCIID] && appServiceSet[relation.SecondCIID] {
			if _, exists := containingBusiness[relation.SecondCIID]; !exists {
				containingBusiness[relation.SecondCIID] = relation.FirstCIID
			}
		}
	}

	plannedRules := map[[2]model.ID]completionRuleSpec{}
	ruleRows := map[[2]model.ID]ServiceCompletionRuleRow{}
	ensureRule := func(parentModel, childModel, relationName string, desiredType model.ID, fallbackName string) (model.ID, model.ID, model.ID, string, bool) {
		parentID := metas[parentModel].Type.ID
		childID := metas[childModel].Type.ID
		key := [2]model.ID{parentID, childID}
		if rule, ok := ruleByPair[key]; ok {
			if rule.RelationTypeID == desiredType ||
				(fallbackName != "" && relationTypeName[rule.RelationTypeID] == fallbackName) {
				ruleRows[key] = ServiceCompletionRuleRow{
					ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "existing",
				}
				return parentID, childID, rule.RelationTypeID, residualConstraint(rule), true
			}
			ruleRows[key] = ServiceCompletionRuleRow{
				ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "conflict",
			}
			return parentID, childID, 0, "", false
		}
		if _, queued := plannedRules[key]; !queued {
			plannedRules[key] = completionRuleSpec{
				ParentModel: parentModel, ChildModel: childModel, Relation: relationName,
				RelationTypeID: desiredType, ParentID: parentID, ChildID: childID,
			}
		}
		ruleRows[key] = ServiceCompletionRuleRow{
			ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "planned",
		}
		return parentID, childID, desiredType, completionRuleConstraint, true
	}

	rows := map[string]*ServiceCompletionRow{
		"DEPENDS_ON":    {Relation: "DEPENDS_ON"},
		"HAS_BELONGING": {Relation: "HAS_BELONGING"},
		"COVERS":        {Relation: "COVERS"},
	}
	var actions []completionAction
	record := func(action completionAction, row *ServiceCompletionRow) {
		switch {
		case action.skipReason != "":
			row.Skipped++
			plan.Review = append(plan.Review, ServiceCompletionReview{
				Relation: action.relation, FirstLegacyCI: action.firstLegacy, SecondLegacyCI: action.secondLegacy,
				Reason: action.skipReason,
			})
		case action.existing:
			row.Existing++
		default:
			row.Planned++
		}
		actions = append(actions, action)
	}
	finish := func(action completionAction, existingRel *cimodel.Relation, relationTypeID model.ID) completionAction {
		if action.skipReason != "" {
			return action
		}
		if action.firstCIID == action.secondCIID {
			action.skipReason = "self relation after mapping"
			return action
		}
		if existingRel != nil {
			if existingRel.RelationTypeID == relationTypeID {
				action.existing = true
			} else {
				action.skipReason = fmt.Sprintf("mapped pair already has relation type %d", existingRel.RelationTypeID)
			}
		}
		return action
	}

	for _, relation := range relations {
		predicate := relationTypeName[relation.RelationTypeID]
		switch {
		case predicate == "DEPENDS_ON" && sets["service"][relation.FirstCIID] && sets["application"][relation.SecondCIID]:
			row := rows["DEPENDS_ON"]
			row.Total++
			action := completionAction{relation: "DEPENDS_ON", firstLegacy: relation.FirstCIID, secondLegacy: relation.SecondCIID}
			source, sourceOK := serviceTargets[relation.FirstCIID]
			appService, appOK := applicationTargets[relation.SecondCIID]
			switch {
			case !sourceOK || source.ciID == 0 || !appOK || appService == 0:
				action.skipReason = "service or application has no mapped target model"
			case source.modelName == "business_service":
				// Existing containment for this business service is the normal
				// path (124 already projected). Otherwise use the containing
				// business_service as a cross-business dependency.
				existing := relationByPair[[2]model.ID{source.ciID, appService}]
				if existing.RelationTypeID == relationTypeByName["CONTAINS"] {
					action.firstCIID = source.ciID
					action.secondCIID = appService
					action.relationTypeID = relationTypeByName["CONTAINS"]
					action.existing = true
				} else {
					container := containingBusiness[appService]
					if container == 0 || container == source.ciID {
						action.skipReason = "application_service has no distinct containing business_service"
						break
					}
					parentID, childID, actualType, constraint, ruleOK := ensureRule("business_service", "business_service", "DEPENDS_ON", relationTypeByName["DEPENDS_ON"], "CONNECTS_TO")
					if !ruleOK {
						action.skipReason = "business_service DEPENDS_ON rule is unavailable"
						break
					}
					action.firstCIID = source.ciID
					action.secondCIID = container
					action.parentTypeID = parentID
					action.childTypeID = childID
					action.relationTypeID = actualType
					action.constraint = constraint
				}
			case source.modelName == "application_service":
				parentID, childID, actualType, constraint, ruleOK := ensureRule("application_service", "application_service", "DEPENDS_ON", relationTypeByName["DEPENDS_ON"], "CALLS")
				if !ruleOK {
					action.skipReason = "application_service self-pair rule is unavailable"
					break
				}
				action.firstCIID = source.ciID
				action.secondCIID = appService
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualType
				action.constraint = constraint
			case source.modelName == "service_catalog":
				parentID, childID, actualType, constraint, ruleOK := ensureRule("service_catalog", "application_service", "DEPENDS_ON", relationTypeByName["DEPENDS_ON"], "")
				if !ruleOK {
					action.skipReason = "service_catalog DEPENDS_ON rule is unavailable"
					break
				}
				action.firstCIID = source.ciID
				action.secondCIID = appService
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualType
				action.constraint = constraint
			default:
				action.skipReason = "unsupported source target model " + source.modelName
			}
			if !action.existing {
				var existing *cimodel.Relation
				if pair, ok := relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]; ok {
					existing = &pair
				}
				action = finish(action, existing, action.relationTypeID)
			}
			record(action, row)
		case predicate == "HAS_BELONGING" && sets["product"][relation.FirstCIID] && sets["service"][relation.SecondCIID]:
			row := rows["HAS_BELONGING"]
			row.Total++
			action := completionAction{relation: "HAS_BELONGING", firstLegacy: relation.FirstCIID, secondLegacy: relation.SecondCIID}
			target, ok := serviceTargets[relation.SecondCIID]
			switch {
			case !ok || target.ciID == 0:
				action.skipReason = "service has no mapped target model"
			default:
				parentID, childID, actualType, constraint, ruleOK := ensureRule("product", target.modelName, "HAS_BELONGING", relationTypeByName["HAS_BELONGING"], "")
				if !ruleOK {
					action.skipReason = "target HAS_BELONGING rule is unavailable"
					break
				}
				action.firstCIID = relation.FirstCIID
				action.secondCIID = target.ciID
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualType
				action.constraint = constraint
			}
			if !action.existing {
				var existing *cimodel.Relation
				if pair, ok := relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]; ok {
					existing = &pair
				}
				action = finish(action, existing, action.relationTypeID)
			}
			record(action, row)
		case predicate == "COVERS" && sets["sla"][relation.FirstCIID] && sets["service"][relation.SecondCIID]:
			row := rows["COVERS"]
			row.Total++
			action := completionAction{relation: "COVERS", firstLegacy: relation.FirstCIID, secondLegacy: relation.SecondCIID}
			target, ok := serviceTargets[relation.SecondCIID]
			switch {
			case !ok || target.ciID == 0:
				action.skipReason = "service has no mapped target model"
			default:
				parentID, childID, actualType, constraint, ruleOK := ensureRule("sla", target.modelName, "COVERS", relationTypeByName["COVERS"], "")
				if !ruleOK {
					action.skipReason = "target COVERS rule is unavailable"
					break
				}
				action.firstCIID = relation.FirstCIID
				action.secondCIID = target.ciID
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualType
				action.constraint = constraint
			}
			if !action.existing {
				var existing *cimodel.Relation
				if pair, ok := relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]; ok {
					existing = &pair
				}
				action = finish(action, existing, action.relationTypeID)
			}
			record(action, row)
		}
	}

	for _, name := range []string{"DEPENDS_ON", "HAS_BELONGING", "COVERS"} {
		plan.Rows = append(plan.Rows, *rows[name])
	}
	for _, row := range plan.Rows {
		plan.Total += row.Total
		plan.Planned += row.Planned
		plan.Existing += row.Existing
		plan.Skipped += row.Skipped
	}
	keys := make([][2]model.ID, 0, len(ruleRows))
	for key := range ruleRows {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left, right := ruleRows[keys[i]], ruleRows[keys[j]]
		return left.ParentModel+left.ChildModel+left.Relation < right.ParentModel+right.ChildModel+right.Relation
	})
	var specs []completionRuleSpec
	for _, key := range keys {
		row := ruleRows[key]
		plan.Rules = append(plan.Rules, row)
		switch row.Status {
		case "planned":
			plan.RulesPlanned++
			specs = append(specs, plannedRules[key])
		case "existing":
			plan.RulesExisting++
		}
	}
	return plan, actions, specs, nil
}

// PlanServiceRelationCompletion is read-only.
func PlanServiceRelationCompletion(ctx context.Context, db *gorm.DB) (*ServiceCompletionPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, _, _, err := buildServiceCompletionPlan(ctx, db)
	return plan, err
}

// ApplyServiceRelationCompletion creates missing target rules and projects the
// remaining legacy edges. Dry-run rolls the whole transaction back.
func ApplyServiceRelationCompletion(ctx context.Context, db *gorm.DB, dryRun bool) (*ServiceCompletionApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &ServiceCompletionApplyReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, actions, ruleSpecs, err := buildServiceCompletionPlan(ctx, tx)
		if err != nil {
			return err
		}
		report.Total = plan.Total
		report.Rows = plan.Rows
		report.Rules = plan.Rules
		report.Review = plan.Review
		report.RulesExisting = plan.RulesExisting
		if dryRun {
			report.RulesCreated = plan.RulesPlanned
			report.Created = plan.Planned
			report.Existing = plan.Existing
			report.Skipped = plan.Skipped
			return errServiceCompletionDryRunRollback
		}
		constraint := completionRuleConstraint
		for _, spec := range ruleSpecs {
			row := citypemodel.CITypeRelation{
				ParentID: spec.ParentID, ChildID: spec.ChildID,
				RelationTypeID: spec.RelationTypeID, Constraint: &constraint,
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("service completion: create model rule %s %s %s: %w",
					spec.ParentModel, spec.Relation, spec.ChildModel, err)
			}
			report.RulesCreated++
		}
		now := time.Now().UTC()
		for _, action := range actions {
			if action.skipReason != "" || action.existing {
				continue
			}
			_, err := addRelationTx(tx, cibiz.RelationAddSpec{
				FirstCIID: action.firstCIID, SecondCIID: action.secondCIID,
				RelationTypeID: action.relationTypeID,
				FirstTypeID:    action.parentTypeID, SecondTypeID: action.childTypeID,
				Constraint: model.Constraint(action.constraint), EnforceConstraint: action.constraint != "",
				EvidenceSource: string(model.RelationEvidenceInference),
				ObservedAt:     &now,
			})
			if err != nil {
				if errors.Is(err, cibiz.ErrRelationConstraint) {
					report.Skipped++
					report.Review = append(report.Review, ServiceCompletionReview{
						Relation: action.relation, FirstLegacyCI: action.firstLegacy, SecondLegacyCI: action.secondLegacy,
						Reason: err.Error(),
					})
					continue
				}
				return fmt.Errorf("service completion: mirror %s %d -> %d: %w",
					action.relation, action.firstLegacy, action.secondLegacy, err)
			}
			report.Created++
		}
		report.Existing = plan.Existing
		report.Skipped += plan.Skipped
		return nil
	})
	if err != nil && !errors.Is(err, errServiceCompletionDryRunRollback) {
		return nil, err
	}
	return report, nil
}
