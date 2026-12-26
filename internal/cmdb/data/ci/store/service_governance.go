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
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Service governance edge projection (RFC-011/M2 follow-up).
//
// The legacy graph records product HAS_BELONGING service and sla COVERS service
// edges against the old service model. Once a service has a live
// service -> business_service mapping, the target pair has a model rule
// (R003 / R118) and the edge is projected with inference provenance. Edges whose
// service maps to application_service or service_catalog stay in review because
// the AIOps model has no matching relation rule for those targets.

const governanceServiceLayerBatch = "service-layers"

type ServiceGovernancePlanRow struct {
	Relation    string `json:"relation"`
	SourceModel string `json:"source_model"`
	TargetModel string `json:"target_model"`
	Total       int64  `json:"total"`
	Planned     int64  `json:"planned"`
	Existing    int64  `json:"existing"`
	Skipped     int64  `json:"skipped"`
}

type ServiceGovernanceReviewRow struct {
	Relation    string   `json:"relation"`
	SourceCIID  model.ID `json:"source_ci_id"`
	ServiceCIID model.ID `json:"service_ci_id"`
	Reason      string   `json:"reason"`
}

type ServiceGovernancePlan struct {
	Rows     []ServiceGovernancePlanRow   `json:"rows"`
	Review   []ServiceGovernanceReviewRow `json:"review,omitempty"`
	Total    int64                        `json:"total"`
	Planned  int64                        `json:"planned"`
	Existing int64                        `json:"existing"`
	Skipped  int64                        `json:"skipped"`
}

type ServiceGovernanceApplyReport struct {
	DryRun   bool                         `json:"dry_run"`
	Created  int64                        `json:"created"`
	Existing int64                        `json:"existing"`
	Skipped  int64                        `json:"skipped"`
	Total    int64                        `json:"total"`
	Rows     []ServiceGovernancePlanRow   `json:"rows"`
	Review   []ServiceGovernanceReviewRow `json:"review,omitempty"`
}

type serviceGovernanceAction struct {
	relation   string
	sourceCIID model.ID
	serviceCI  model.ID
	firstCIID  model.ID
	secondCIID model.ID
	rule       citypemodel.CITypeRelation
	existing   bool
	skipReason string
}

var errServiceGovernanceDryRunRollback = errors.New("service governance dry run rollback")

func governanceRule(db *gorm.DB, parentID, childID model.ID) (citypemodel.CITypeRelation, bool, error) {
	var rule citypemodel.CITypeRelation
	err := db.Where("parent_id = ? AND child_id = ? AND delete_marker = 0", parentID, childID).
		Order("id").First(&rule).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return citypemodel.CITypeRelation{}, false, nil
	}
	if err != nil {
		return citypemodel.CITypeRelation{}, false, fmt.Errorf("service governance: load rule %d -> %d: %w", parentID, childID, err)
	}
	return rule, true, nil
}

func buildServiceGovernancePlan(ctx context.Context, db *gorm.DB) (*ServiceGovernancePlan, []serviceGovernanceAction, error) {
	plan := &ServiceGovernancePlan{Rows: []ServiceGovernancePlanRow{}}
	names := []string{"product", "sla", "service", "business_service"}
	metas, err := loadHostMappingModelMetas(db, names)
	if err != nil {
		return nil, nil, fmt.Errorf("service governance: load models: %w", err)
	}
	for _, name := range names {
		if metas[name] == nil {
			return nil, nil, fmt.Errorf("service governance: model %q is missing", name)
		}
	}
	productMeta := metas["product"]
	slaMeta := metas["sla"]
	serviceMeta := metas["service"]
	businessMeta := metas["business_service"]

	productCIs, err := loadCIsByType(db, productMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	slaCIs, err := loadCIsByType(db, slaMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	serviceCIs, err := loadCIsByType(db, serviceMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	productIDs := map[model.ID]bool{}
	for _, ci := range productCIs {
		productIDs[ci.ID] = true
	}
	slaIDs := map[model.ID]bool{}
	for _, ci := range slaCIs {
		slaIDs[ci.ID] = true
	}
	serviceIDs := map[model.ID]bool{}
	for _, ci := range serviceCIs {
		serviceIDs[ci.ID] = true
	}

	var mappings []cimodel.LayerMapping
	if err := db.Where("batch = ? AND source_model = ? AND target_model = ? AND delete_marker = 0 AND deleted_at IS NULL",
		governanceServiceLayerBatch, "service", "business_service").Find(&mappings).Error; err != nil {
		return nil, nil, fmt.Errorf("service governance: load service mappings: %w", err)
	}
	serviceToBusiness := make(map[model.ID]model.ID, len(mappings))
	for _, mapping := range mappings {
		serviceToBusiness[mapping.SourceCIID] = mapping.TargetCIID
	}

	productRule, productRuleOK, err := governanceRule(db, productMeta.Type.ID, businessMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}
	slaRule, slaRuleOK, err := governanceRule(db, slaMeta.Type.ID, businessMeta.Type.ID)
	if err != nil {
		return nil, nil, err
	}

	var relations []cimodel.Relation
	if err := db.Where("delete_marker = 0").Find(&relations).Error; err != nil {
		return nil, nil, fmt.Errorf("service governance: load relations: %w", err)
	}
	var relationTypes []citypemodel.RelationType
	if err := db.Find(&relationTypes).Error; err != nil {
		return nil, nil, fmt.Errorf("service governance: load relation types: %w", err)
	}
	relationTypeName := make(map[model.ID]string, len(relationTypes))
	for _, rt := range relationTypes {
		relationTypeName[rt.ID] = rt.Name
	}
	relationByPair := map[[2]model.ID]cimodel.Relation{}
	for _, relation := range relations {
		key := [2]model.ID{relation.FirstCIID, relation.SecondCIID}
		if _, exists := relationByPair[key]; !exists {
			relationByPair[key] = relation
		}
	}

	productRow := ServiceGovernancePlanRow{
		Relation: "HAS_BELONGING", SourceModel: "product", TargetModel: "business_service",
	}
	slaRow := ServiceGovernancePlanRow{
		Relation: "COVERS", SourceModel: "sla", TargetModel: "business_service",
	}
	var actions []serviceGovernanceAction
	for _, relation := range relations {
		predicate := relationTypeName[relation.RelationTypeID]
		var (
			relationName string
			sourceCIID   model.ID
			serviceCIID  model.ID
			rule         citypemodel.CITypeRelation
			ruleOK       bool
			row          *ServiceGovernancePlanRow
		)
		switch {
		case productIDs[relation.FirstCIID] && serviceIDs[relation.SecondCIID] && predicate == "HAS_BELONGING":
			relationName, sourceCIID, serviceCIID = "product", relation.FirstCIID, relation.SecondCIID
			rule, ruleOK, row = productRule, productRuleOK, &productRow
		case slaIDs[relation.FirstCIID] && serviceIDs[relation.SecondCIID] && predicate == "COVERS":
			relationName, sourceCIID, serviceCIID = "sla", relation.FirstCIID, relation.SecondCIID
			rule, ruleOK, row = slaRule, slaRuleOK, &slaRow
		default:
			continue
		}
		row.Total++
		action := serviceGovernanceAction{
			relation: relationName, sourceCIID: sourceCIID, serviceCI: serviceCIID,
		}
		businessCI, mapped := serviceToBusiness[serviceCIID]
		switch {
		case !mapped || businessCI == 0:
			action.skipReason = "service has no business_service mapping"
		case !ruleOK:
			action.skipReason = "no target model relation rule"
		default:
			action.firstCIID = sourceCIID
			action.secondCIID = businessCI
			action.rule = rule
			if sourceCIID == businessCI {
				action.skipReason = "self relation after mapping"
			} else if existing, ok := relationByPair[[2]model.ID{sourceCIID, businessCI}]; ok {
				if existing.RelationTypeID == rule.RelationTypeID {
					action.existing = true
				} else {
					action.skipReason = fmt.Sprintf("mapped pair already has relation type %d", existing.RelationTypeID)
				}
			}
		}
		switch {
		case action.skipReason != "":
			row.Skipped++
			plan.Review = append(plan.Review, ServiceGovernanceReviewRow{
				Relation: relationName, SourceCIID: sourceCIID, ServiceCIID: serviceCIID, Reason: action.skipReason,
			})
		case action.existing:
			row.Existing++
		default:
			row.Planned++
		}
		actions = append(actions, action)
	}
	plan.Rows = append(plan.Rows, productRow, slaRow)
	for _, row := range plan.Rows {
		plan.Total += row.Total
		plan.Planned += row.Planned
		plan.Existing += row.Existing
		plan.Skipped += row.Skipped
	}
	return plan, actions, nil
}

// PlanServiceGovernance reports product/sla governance edges that can be
// projected to business_service. It is read-only.
func PlanServiceGovernance(ctx context.Context, db *gorm.DB) (*ServiceGovernancePlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, _, err := buildServiceGovernancePlan(ctx, db)
	return plan, err
}

// ApplyServiceGovernance projects the planned governance edges with inference
// provenance. Dry-run executes the plan inside a transaction and rolls back.
func ApplyServiceGovernance(ctx context.Context, db *gorm.DB, dryRun bool) (*ServiceGovernanceApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &ServiceGovernanceApplyReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, actions, err := buildServiceGovernancePlan(ctx, tx)
		if err != nil {
			return err
		}
		report.Rows = plan.Rows
		report.Review = plan.Review
		report.Total = plan.Total
		if dryRun {
			report.Created = plan.Planned
			report.Existing = plan.Existing
			report.Skipped = plan.Skipped
			return errServiceGovernanceDryRunRollback
		}
		now := time.Now().UTC()
		for _, action := range actions {
			if action.skipReason != "" || action.existing {
				continue
			}
			constraint := model.Constraint("")
			if action.rule.Constraint != nil {
				constraint = model.Constraint(strings.TrimSpace(*action.rule.Constraint))
			}
			_, err := addRelationTx(tx, cibiz.RelationAddSpec{
				FirstCIID: action.firstCIID, SecondCIID: action.secondCIID,
				RelationTypeID: action.rule.RelationTypeID,
				FirstTypeID:    action.rule.ParentID, SecondTypeID: action.rule.ChildID,
				Constraint: constraint, EnforceConstraint: constraint.Valid(),
				EvidenceSource: string(model.RelationEvidenceInference),
				ObservedAt:     &now,
			})
			if err != nil {
				if errors.Is(err, cibiz.ErrRelationConstraint) {
					report.Skipped++
					report.Review = append(report.Review, ServiceGovernanceReviewRow{
						Relation: action.relation, SourceCIID: action.sourceCIID,
						ServiceCIID: action.serviceCI, Reason: err.Error(),
					})
					continue
				}
				return fmt.Errorf("service governance: mirror %s relation %d -> %d: %w",
					action.relation, action.sourceCIID, action.serviceCI, err)
			}
			report.Created++
		}
		report.Existing = plan.Existing
		report.Skipped += plan.Skipped
		return nil
	})
	if err != nil && !errors.Is(err, errServiceGovernanceDryRunRollback) {
		return nil, err
	}
	return report, nil
}
