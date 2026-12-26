package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Residual legacy service relations: members MANAGES service and
// service CONNECTS_TO service.
//
// The target models do not declare these pairs yet. The migration creates the
// missing model relation rules once (idempotently), then projects the edges
// with inference provenance. MANAGES keeps the individual-person semantics
// instead of inventing a member -> team mapping; CONNECTS_TO keeps its
// adjacency meaning and is deliberately not promoted to CALLS.

const residualRelationRuleConstraint = "2" // M:N, matching the legacy rules

type residualRuleSpec struct {
	ParentModel    string
	ChildModel     string
	Relation       string
	RelationTypeID model.ID
	ParentID       model.ID
	ChildID        model.ID
}

type residualRelationAction struct {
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

type ServiceResidualRelationRow struct {
	Relation string `json:"relation"`
	Total    int64  `json:"total"`
	Planned  int64  `json:"planned"`
	Existing int64  `json:"existing"`
	Skipped  int64  `json:"skipped"`
}

type ServiceResidualRuleRow struct {
	ParentModel string `json:"parent_model"`
	Relation    string `json:"relation"`
	ChildModel  string `json:"child_model"`
	Status      string `json:"status"`
}

type ServiceResidualRelationReview struct {
	Relation       string   `json:"relation"`
	FirstLegacyCI  model.ID `json:"first_legacy_ci_id"`
	SecondLegacyCI model.ID `json:"second_legacy_ci_id"`
	Reason         string   `json:"reason"`
}

type ServiceResidualRelationPlan struct {
	Rows          []ServiceResidualRelationRow    `json:"rows"`
	Rules         []ServiceResidualRuleRow        `json:"rules,omitempty"`
	Review        []ServiceResidualRelationReview `json:"review,omitempty"`
	Total         int64                           `json:"total"`
	Planned       int64                           `json:"planned"`
	Existing      int64                           `json:"existing"`
	Skipped       int64                           `json:"skipped"`
	RulesPlanned  int64                           `json:"rules_planned"`
	RulesExisting int64                           `json:"rules_existing"`
}

type ServiceResidualRelationApplyReport struct {
	DryRun        bool                            `json:"dry_run"`
	RulesCreated  int64                           `json:"rules_created"`
	RulesExisting int64                           `json:"rules_existing"`
	Created       int64                           `json:"created"`
	Existing      int64                           `json:"existing"`
	Skipped       int64                           `json:"skipped"`
	Total         int64                           `json:"total"`
	Rows          []ServiceResidualRelationRow    `json:"rows"`
	Rules         []ServiceResidualRuleRow        `json:"rules,omitempty"`
	Review        []ServiceResidualRelationReview `json:"review,omitempty"`
}

var errServiceResidualDryRunRollback = errors.New("service residual relations dry run rollback")

func buildResidualRelationPlan(ctx context.Context, db *gorm.DB) (*ServiceResidualRelationPlan, []residualRelationAction, []residualRuleSpec, error) {
	plan := &ServiceResidualRelationPlan{}
	modelNames := []string{"members", "service", "business_service", "application_service", "service_catalog"}
	metas, err := loadHostMappingModelMetas(db, modelNames)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("service residual relations: load models: %w", err)
	}
	for _, name := range modelNames {
		if metas[name] == nil {
			return nil, nil, nil, fmt.Errorf("service residual relations: model %q is missing", name)
		}
	}
	membersMeta := metas["members"]
	serviceMeta := metas["service"]
	targetModels := map[string]bool{
		"business_service": true, "application_service": true, "service_catalog": true,
	}

	var relationTypes []citypemodel.RelationType
	if err := db.Find(&relationTypes).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service residual relations: load relation types: %w", err)
	}
	relationTypeByName := map[string]model.ID{}
	relationTypeName := map[model.ID]string{}
	for _, rt := range relationTypes {
		relationTypeByName[rt.Name] = rt.ID
		relationTypeName[rt.ID] = rt.Name
	}
	for _, name := range []string{"MANAGES", "CONNECTS_TO"} {
		if relationTypeByName[name] == 0 {
			return nil, nil, nil, fmt.Errorf("service residual relations: relation type %q is missing", name)
		}
	}

	membersCIs, err := loadCIsByType(db, membersMeta.Type.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	serviceCIs, err := loadCIsByType(db, serviceMeta.Type.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	membersIDs := map[model.ID]bool{}
	for _, ci := range membersCIs {
		membersIDs[ci.ID] = true
	}
	serviceIDs := map[model.ID]bool{}
	for _, ci := range serviceCIs {
		serviceIDs[ci.ID] = true
	}

	var mappings []cimodel.LayerMapping
	if err := db.Where("batch = ? AND source_model = ? AND delete_marker = 0 AND deleted_at IS NULL",
		governanceServiceLayerBatch, "service").Find(&mappings).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service residual relations: load service mappings: %w", err)
	}
	type serviceTarget struct {
		modelName string
		ciID      model.ID
	}
	serviceTargets := map[model.ID]serviceTarget{}
	for _, mapping := range mappings {
		if targetModels[mapping.TargetModel] {
			serviceTargets[mapping.SourceCIID] = serviceTarget{modelName: mapping.TargetModel, ciID: mapping.TargetCIID}
		}
	}

	var typeRelations []citypemodel.CITypeRelation
	if err := db.Where("delete_marker = 0").Order("id").Find(&typeRelations).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("service residual relations: load model rules: %w", err)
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
		return nil, nil, nil, fmt.Errorf("service residual relations: load relations: %w", err)
	}
	relationByPair := map[[2]model.ID]cimodel.Relation{}
	for _, relation := range relations {
		key := [2]model.ID{relation.FirstCIID, relation.SecondCIID}
		if _, exists := relationByPair[key]; !exists {
			relationByPair[key] = relation
		}
	}

	plannedRules := map[[2]model.ID]residualRuleSpec{}
	ruleRows := map[[2]model.ID]ServiceResidualRuleRow{}

	// ensureRule returns the type ids and constraint of the target rule. A
	// missing rule is queued for creation; an existing rule with another
	// relation type is reported as unavailable instead of being overwritten.
	ensureRule := func(parentModel, childModel, relationName string, relationTypeID model.ID, callsFallback bool) (model.ID, model.ID, model.ID, string, bool) {
		parentID := metas[parentModel].Type.ID
		childID := metas[childModel].Type.ID
		key := [2]model.ID{parentID, childID}
		if rule, ok := ruleByPair[key]; ok {
			if rule.RelationTypeID != relationTypeID {
				// A model pair carries at most one relation type. For the
				// application_service self-pair the existing main rule is
				// CALLS; keep the legacy CONNECTS_TO migration visible by
				// using that rule with inference provenance instead of
				// rewriting the model contract.
				if callsFallback && relationTypeName[rule.RelationTypeID] == "CALLS" {
					ruleRows[key] = ServiceResidualRuleRow{
						ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "existing",
					}
					return parentID, childID, rule.RelationTypeID, residualConstraint(rule), true
				}
				ruleRows[key] = ServiceResidualRuleRow{
					ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "conflict",
				}
				return parentID, childID, 0, "", false
			}
			ruleRows[key] = ServiceResidualRuleRow{
				ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "existing",
			}
			return parentID, childID, rule.RelationTypeID, residualConstraint(rule), true
		}
		if _, queued := plannedRules[key]; !queued {
			plannedRules[key] = residualRuleSpec{
				ParentModel: parentModel, ChildModel: childModel, Relation: relationName,
				RelationTypeID: relationTypeID, ParentID: parentID, ChildID: childID,
			}
		}
		ruleRows[key] = ServiceResidualRuleRow{
			ParentModel: parentModel, Relation: relationName, ChildModel: childModel, Status: "planned",
		}
		return parentID, childID, relationTypeID, residualRelationRuleConstraint, true
	}

	managesRow := ServiceResidualRelationRow{Relation: "MANAGES"}
	connectsRow := ServiceResidualRelationRow{Relation: "CONNECTS_TO"}
	var actions []residualRelationAction

	record := func(action residualRelationAction, row *ServiceResidualRelationRow) {
		switch {
		case action.skipReason != "":
			row.Skipped++
			plan.Review = append(plan.Review, ServiceResidualRelationReview{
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

	for _, relation := range relations {
		predicate := relationTypeName[relation.RelationTypeID]
		switch {
		case predicate == "MANAGES" && membersIDs[relation.FirstCIID] && serviceIDs[relation.SecondCIID]:
			managesRow.Total++
			action := residualRelationAction{
				relation: "MANAGES", firstLegacy: relation.FirstCIID, secondLegacy: relation.SecondCIID,
			}
			target, ok := serviceTargets[relation.SecondCIID]
			switch {
			case !ok || target.ciID == 0:
				action.skipReason = "service has no mapped target model"
			default:
				parentID, childID, actualRelation, constraint, ruleOK := ensureRule("members", target.modelName, "MANAGES", relationTypeByName["MANAGES"], false)
				if !ruleOK {
					action.skipReason = "target model relation rule uses another relation type"
					break
				}
				action.firstCIID = relation.FirstCIID
				action.secondCIID = target.ciID
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualRelation
				action.constraint = constraint
				if existing, ok := relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]; ok {
					if existing.RelationTypeID == action.relationTypeID {
						action.existing = true
					} else {
						action.skipReason = fmt.Sprintf("mapped pair already has relation type %d", existing.RelationTypeID)
					}
				}
			}
			record(action, &managesRow)
		case predicate == "CONNECTS_TO" && serviceIDs[relation.FirstCIID] && serviceIDs[relation.SecondCIID]:
			connectsRow.Total++
			action := residualRelationAction{
				relation: "CONNECTS_TO", firstLegacy: relation.FirstCIID, secondLegacy: relation.SecondCIID,
			}
			first, firstOK := serviceTargets[relation.FirstCIID]
			second, secondOK := serviceTargets[relation.SecondCIID]
			switch {
			case !firstOK || first.ciID == 0 || !secondOK || second.ciID == 0:
				action.skipReason = "service endpoint has no mapped target model"
			default:
				parentID, childID, actualRelation, constraint, ruleOK := ensureRule(first.modelName, second.modelName, "CONNECTS_TO", relationTypeByName["CONNECTS_TO"], true)
				if !ruleOK {
					action.skipReason = "target model relation rule uses another relation type"
					break
				}
				action.firstCIID = first.ciID
				action.secondCIID = second.ciID
				action.parentTypeID = parentID
				action.childTypeID = childID
				action.relationTypeID = actualRelation
				action.constraint = constraint
				if first.ciID == second.ciID {
					action.skipReason = "self relation after mapping"
				} else if existing, ok := relationByPair[[2]model.ID{action.firstCIID, action.secondCIID}]; ok {
					if existing.RelationTypeID == action.relationTypeID {
						action.existing = true
					} else {
						action.skipReason = fmt.Sprintf("mapped pair already has relation type %d", existing.RelationTypeID)
					}
				}
			}
			record(action, &connectsRow)
		}
	}

	plan.Rows = append(plan.Rows, managesRow, connectsRow)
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
	var specs []residualRuleSpec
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

func residualConstraint(rule citypemodel.CITypeRelation) string {
	if rule.Constraint != nil && strings.TrimSpace(*rule.Constraint) != "" {
		return strings.TrimSpace(*rule.Constraint)
	}
	return residualRelationRuleConstraint
}

// PlanServiceResidualRelations is read-only: it reports which target model
// rules are needed and which legacy edges can be projected.
func PlanServiceResidualRelations(ctx context.Context, db *gorm.DB) (*ServiceResidualRelationPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, _, _, err := buildResidualRelationPlan(ctx, db)
	return plan, err
}

// ApplyServiceResidualRelations creates missing model rules and projects the
// edges. Dry-run runs the same plan inside a transaction and rolls back.
func ApplyServiceResidualRelations(ctx context.Context, db *gorm.DB, dryRun bool) (*ServiceResidualRelationApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &ServiceResidualRelationApplyReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, actions, ruleSpecs, err := buildResidualRelationPlan(ctx, tx)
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
			return errServiceResidualDryRunRollback
		}
		constraint := residualRelationRuleConstraint
		for _, spec := range ruleSpecs {
			row := citypemodel.CITypeRelation{
				ParentID: spec.ParentID, ChildID: spec.ChildID,
				RelationTypeID: spec.RelationTypeID, Constraint: &constraint,
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("service residual relations: create model rule %s %s %s: %w",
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
				Constraint: model.Constraint(action.constraint), EnforceConstraint: true,
				EvidenceSource: string(model.RelationEvidenceInference),
				ObservedAt:     &now,
			})
			if err != nil {
				if errors.Is(err, cibiz.ErrRelationConstraint) {
					report.Skipped++
					report.Review = append(report.Review, ServiceResidualRelationReview{
						Relation: action.relation, FirstLegacyCI: action.firstLegacy, SecondLegacyCI: action.secondLegacy,
						Reason: err.Error(),
					})
					continue
				}
				return fmt.Errorf("service residual relations: mirror %s %d -> %d: %w",
					action.relation, action.firstLegacy, action.secondLegacy, err)
			}
			report.Created++
		}
		report.Existing = plan.Existing
		report.Skipped += plan.Skipped
		return nil
	})
	if err != nil && !errors.Is(err, errServiceResidualDryRunRollback) {
		return nil, err
	}
	return report, nil
}
