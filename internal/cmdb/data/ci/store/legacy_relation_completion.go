package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// LegacyRelationCompletion closes the additive migration gaps left after the
// service-layer and deployment-group batches:
//
//   - the 50 cross-environment application CONTAINS app_cluster and
//     app_cluster HAS_MEMBER app_instance edges that the deployment-group
//     batch deliberately left in review;
//   - app_instance DEPENDS_ON db_cluster -> service_instance DEPENDS_ON db_cluster;
//   - app_instance RUNS_ON container -> service_instance RUNS_ON container.
//
// Legacy CIs and edges stay untouched. New target edges use inference
// provenance and carry a migration batch marker in props_json so the batch can
// be audited or rolled back without guessing. The command is idempotent and
// dry-run rolls the whole transaction back.
const legacyRelationCompletionBatch = "legacy-relation-completion"

var errLegacyRelationCompletionDryRunRollback = errors.New("legacy relation completion dry run rollback")

const (
	legacyCompletionApplicationDeployed  = "application_deployed"
	legacyCompletionDeploymentMember     = "deployment_member"
	legacyCompletionInstanceDBDependency = "instance_db_dependency"
	legacyCompletionInstanceContainer    = "instance_container"
)

var legacyCompletionCategoryOrder = []string{
	legacyCompletionApplicationDeployed,
	legacyCompletionDeploymentMember,
	legacyCompletionInstanceDBDependency,
	legacyCompletionInstanceContainer,
}

var legacyCompletionRelations = map[string]string{
	legacyCompletionApplicationDeployed:  "application_service DEPLOYED_TO deployment_group",
	legacyCompletionDeploymentMember:     "deployment_group HAS_MEMBER service_instance",
	legacyCompletionInstanceDBDependency: "service_instance DEPENDS_ON db_cluster",
	legacyCompletionInstanceContainer:    "service_instance RUNS_ON container",
}

type LegacyRelationCompletionRow struct {
	Category string `json:"category"`
	Relation string `json:"relation"`
	Total    int64  `json:"total"`
	Planned  int64  `json:"planned"`
	Existing int64  `json:"existing"`
	Skipped  int64  `json:"skipped"`
}

type LegacyRelationCompletionReview struct {
	Category       string   `json:"category"`
	Relation       string   `json:"relation"`
	LegacyFirstCI  model.ID `json:"legacy_first_ci_id"`
	LegacySecondCI model.ID `json:"legacy_second_ci_id"`
	Reason         string   `json:"reason"`
}

type LegacyRelationCompletionPlan struct {
	Rows     []LegacyRelationCompletionRow    `json:"rows"`
	Review   []LegacyRelationCompletionReview `json:"review,omitempty"`
	Total    int64                            `json:"total"`
	Planned  int64                            `json:"planned"`
	Existing int64                            `json:"existing"`
	Skipped  int64                            `json:"skipped"`
}

type LegacyRelationCompletionApplyReport struct {
	DryRun   bool                             `json:"dry_run"`
	Batch    string                           `json:"batch"`
	Rows     []LegacyRelationCompletionRow    `json:"rows"`
	Review   []LegacyRelationCompletionReview `json:"review,omitempty"`
	Total    int64                            `json:"total"`
	Created  int64                            `json:"created"`
	Existing int64                            `json:"existing"`
	Skipped  int64                            `json:"skipped"`
}

type legacyCompletionAction struct {
	category     string
	legacyFirst  model.ID
	legacySecond model.ID
	firstCIID    model.ID
	secondCIID   model.ID
	rule         citypemodel.CITypeRelation
	skipReason   string
	existing     bool
}

func (a legacyCompletionAction) relation() string {
	return legacyCompletionRelations[a.category]
}

func buildLegacyRelationCompletionPlan(ctx context.Context, db *gorm.DB) (*LegacyRelationCompletionPlan, []legacyCompletionAction, error) {
	snap, err := buildDeploymentGroupSnapshot(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	required := []string{
		"app_cluster", "deployment_group", "application", "application_service",
		"app_instance", "service_instance", "db_cluster", "container",
	}
	if snap == nil {
		return nil, nil, fmt.Errorf("legacy relation completion: snapshot is empty")
	}
	for _, name := range required {
		if snap.metas[name] == nil {
			return nil, nil, fmt.Errorf("legacy relation completion: model %q is missing", name)
		}
	}

	var relationTypes []citypemodel.RelationType
	if err := db.Where("delete_marker = 0").Find(&relationTypes).Error; err != nil {
		return nil, nil, fmt.Errorf("legacy relation completion: load relation types: %w", err)
	}
	relationTypeName := make(map[model.ID]string, len(relationTypes))
	for _, rt := range relationTypes {
		relationTypeName[rt.ID] = rt.Name
	}

	var actions []legacyCompletionAction
	deploymentActions, err := planDeploymentGroupRelationsMode(snap, true)
	if err != nil {
		return nil, nil, err
	}
	for _, item := range deploymentActions {
		category := legacyCompletionApplicationDeployed
		if item.category == "member" {
			category = legacyCompletionDeploymentMember
		}
		action := legacyCompletionAction{
			category:     category,
			legacyFirst:  item.legacyFirst,
			legacySecond: item.legacySecond,
			firstCIID:    item.firstCIID,
			secondCIID:   item.secondCIID,
			rule:         item.rule,
			skipReason:   item.skipReason,
			existing:     item.existing,
		}
		if action.skipReason == "" && (action.firstCIID == 0 || action.secondCIID == 0) {
			action.skipReason = "mapped target endpoint is missing"
		}
		actions = append(actions, action)
	}

	instanceMappings := snap.instanceMappings
	dbClusterMeta := snap.metas["db_cluster"]
	containerMeta := snap.metas["container"]
	serviceInstanceType := snap.metas["service_instance"].Type.ID
	dbRule, dbRuleOK := snap.rules[[2]model.ID{serviceInstanceType, dbClusterMeta.Type.ID}]
	containerRule, containerRuleOK := snap.rules[[2]model.ID{serviceInstanceType, containerMeta.Type.ID}]

	dbClusters, err := loadCIsByType(db, dbClusterMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	dbClusterIDs := make(map[model.ID]bool, len(dbClusters))
	for _, ci := range dbClusters {
		dbClusterIDs[ci.ID] = true
	}
	containers, err := loadCIsByType(db, containerMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	containerIDs := make(map[model.ID]bool, len(containers))
	for _, ci := range containers {
		containerIDs[ci.ID] = true
	}

	for _, relation := range snap.relations {
		if !snap.instanceIDs[relation.FirstCIID] {
			continue
		}
		predicate := relationTypeName[relation.RelationTypeID]
		var category string
		var rule citypemodel.CITypeRelation
		var ruleOK bool
		switch {
		case predicate == "DEPENDS_ON" && dbClusterIDs[relation.SecondCIID]:
			category = legacyCompletionInstanceDBDependency
			rule, ruleOK = dbRule, dbRuleOK
		case predicate == "RUNS_ON" && containerIDs[relation.SecondCIID]:
			category = legacyCompletionInstanceContainer
			rule, ruleOK = containerRule, containerRuleOK
		default:
			continue
		}
		action := legacyCompletionAction{
			category:     category,
			legacyFirst:  relation.FirstCIID,
			legacySecond: relation.SecondCIID,
			secondCIID:   relation.SecondCIID,
			rule:         rule,
		}
		target := instanceMappings[relation.FirstCIID]
		if target == 0 {
			action.skipReason = "app_instance has no service_instance mapping"
			actions = append(actions, action)
			continue
		}
		action.firstCIID = target
		if !ruleOK {
			action.skipReason = fmt.Sprintf("no model relation rule %s", legacyCompletionRelations[category])
			actions = append(actions, action)
			continue
		}
		if got := relationTypeName[rule.RelationTypeID]; got != predicate {
			action.skipReason = fmt.Sprintf("model relation rule uses relation type %s, want %s", got, predicate)
			actions = append(actions, action)
			continue
		}
		actions = append(actions, classifyLegacyCompletionRelation(snap, action))
	}

	plan := &LegacyRelationCompletionPlan{}
	rows := make(map[string]*LegacyRelationCompletionRow, len(legacyCompletionCategoryOrder))
	for _, category := range legacyCompletionCategoryOrder {
		rows[category] = &LegacyRelationCompletionRow{
			Category: category,
			Relation: legacyCompletionRelations[category],
		}
	}
	// Deduplicate target pairs inside the batch: a legacy duplicate that maps
	// to an already planned target pair is recorded for review, not written twice.
	plannedPairs := make(map[[3]model.ID]bool)
	for i := range actions {
		action := &actions[i]
		if action.skipReason == "" && !action.existing && action.firstCIID != 0 && action.secondCIID != 0 {
			key := [3]model.ID{action.firstCIID, action.secondCIID, action.rule.RelationTypeID}
			if plannedPairs[key] {
				action.skipReason = "duplicate target relation in batch"
			} else {
				plannedPairs[key] = true
			}
		}
		row := rows[action.category]
		row.Total++
		plan.Total++
		switch {
		case action.skipReason != "":
			row.Skipped++
			plan.Skipped++
			plan.Review = append(plan.Review, LegacyRelationCompletionReview{
				Category:       action.category,
				Relation:       action.relation(),
				LegacyFirstCI:  action.legacyFirst,
				LegacySecondCI: action.legacySecond,
				Reason:         action.skipReason,
			})
		case action.existing:
			row.Existing++
			plan.Existing++
		default:
			row.Planned++
			plan.Planned++
		}
	}
	for _, category := range legacyCompletionCategoryOrder {
		plan.Rows = append(plan.Rows, *rows[category])
	}
	return plan, actions, nil
}

func classifyLegacyCompletionRelation(snap *deploymentGroupSnapshot, action legacyCompletionAction) legacyCompletionAction {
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

// PlanLegacyRelationCompletion is read-only.
func PlanLegacyRelationCompletion(ctx context.Context, db *gorm.DB) (*LegacyRelationCompletionPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, _, err := buildLegacyRelationCompletionPlan(ctx, db)
	return plan, err
}

// ApplyLegacyRelationCompletion projects the remaining legacy edges. Dry-run
// runs inside the same transaction and rolls back every write.
func ApplyLegacyRelationCompletion(ctx context.Context, db *gorm.DB, dryRun bool) (*LegacyRelationCompletionApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &LegacyRelationCompletionApplyReport{DryRun: dryRun, Batch: legacyRelationCompletionBatch}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, actions, err := buildLegacyRelationCompletionPlan(ctx, tx)
		if err != nil {
			return err
		}
		report.Total = plan.Total
		report.Rows = plan.Rows
		report.Review = append([]LegacyRelationCompletionReview(nil), plan.Review...)
		report.Existing = plan.Existing
		if dryRun {
			report.Created = plan.Planned
			report.Skipped = plan.Skipped
			return errLegacyRelationCompletionDryRunRollback
		}
		now := time.Now().UTC()
		for _, action := range actions {
			if action.skipReason != "" || action.existing {
				continue
			}
			props, err := json.Marshal(map[string]any{
				"migration_batch":       legacyRelationCompletionBatch,
				"legacy_first_ci_id":    int64(action.legacyFirst),
				"legacy_second_ci_id":   int64(action.legacySecond),
				"legacy_relation_type":  action.rule.RelationTypeID,
				"legacy_relation_label": action.relation(),
			})
			if err != nil {
				return fmt.Errorf("legacy relation completion: encode props: %w", err)
			}
			constraint := model.Constraint("")
			if action.rule.Constraint != nil {
				constraint = model.Constraint(strings.TrimSpace(*action.rule.Constraint))
			}
			_, err = addRelationTx(tx, cibiz.RelationAddSpec{
				FirstCIID:         action.firstCIID,
				SecondCIID:        action.secondCIID,
				RelationTypeID:    action.rule.RelationTypeID,
				FirstTypeID:       action.rule.ParentID,
				SecondTypeID:      action.rule.ChildID,
				Constraint:        constraint,
				EnforceConstraint: constraint.Valid(),
				EvidenceSource:    string(model.RelationEvidenceInference),
				ObservedAt:        &now,
				PropsJSON:         string(props),
			})
			if err != nil {
				if errors.Is(err, cibiz.ErrRelationConstraint) {
					report.Skipped++
					report.Review = append(report.Review, LegacyRelationCompletionReview{
						Category:       action.category,
						Relation:       action.relation(),
						LegacyFirstCI:  action.legacyFirst,
						LegacySecondCI: action.legacySecond,
						Reason:         err.Error(),
					})
					continue
				}
				return fmt.Errorf("legacy relation completion: mirror %s %d -> %d: %w",
					action.relation(), action.legacyFirst, action.legacySecond, err)
			}
			report.Created++
		}
		report.Skipped += plan.Skipped
		return nil
	})
	if err != nil && !errors.Is(err, errLegacyRelationCompletionDryRunRollback) {
		return nil, err
	}
	return report, nil
}
