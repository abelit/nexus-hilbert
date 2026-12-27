package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

type legacyRetirementSpec struct {
	Source     string
	Targets    []string
	ViewTarget string
}

var legacyRetirementSpecs = []legacyRetirementSpec{
	{Source: "service", Targets: []string{"business_service", "application_service", "service_catalog"}, ViewTarget: "business_service"},
	{Source: "app_cluster", Targets: []string{"deployment_group"}, ViewTarget: "deployment_group"},
	{Source: "app_instance", Targets: []string{"service_instance"}, ViewTarget: "service_instance"},
}

var errLegacyModelRetirementDryRunRollback = errors.New("legacy model retirement dry run rollback")

type LegacyModelRetirementRow struct {
	Name            string   `json:"name"`
	ID              model.ID `json:"id"`
	Enabled         bool     `json:"enabled"`
	ActiveInstances int64    `json:"active_instances"`
	MappedInstances int64    `json:"mapped_instances"`
	ActiveRelations int64    `json:"active_relations"`
	ActiveRules     int64    `json:"active_rules"`
	Status          string   `json:"status"`
}

type LegacyAttributeReferenceRewrite struct {
	AttributeID   model.ID `json:"attribute_id"`
	AttributeName string   `json:"attribute_name"`
	BoundModel    string   `json:"bound_model"`
	FromModel     string   `json:"from_model"`
	ToModel       string   `json:"to_model"`
	ToModelID     model.ID `json:"to_model_id"`
}

type LegacyServiceTreeRewrite struct {
	ViewID   model.ID               `json:"view_id"`
	ViewName string                 `json:"view_name"`
	Before   []citypemodel.TypePair `json:"before"`
	After    []citypemodel.TypePair `json:"after"`
}

type LegacyModelRetirementPlan struct {
	Models            []LegacyModelRetirementRow        `json:"models"`
	AttributeRewrites []LegacyAttributeReferenceRewrite `json:"attribute_rewrites,omitempty"`
	ViewRewrites      []LegacyServiceTreeRewrite        `json:"view_rewrites,omitempty"`
	Blockers          []string                          `json:"blockers,omitempty"`
	TotalInstances    int64                             `json:"total_instances"`
	TotalRelations    int64                             `json:"total_relations"`
	TotalRules        int64                             `json:"total_rules"`
}

type LegacyModelRetirementReport struct {
	DryRun            bool                              `json:"dry_run"`
	Models            []LegacyModelRetirementRow        `json:"models"`
	AttributeRewrites []LegacyAttributeReferenceRewrite `json:"attribute_rewrites,omitempty"`
	ViewRewrites      []LegacyServiceTreeRewrite        `json:"view_rewrites,omitempty"`
	Blockers          []string                          `json:"blockers,omitempty"`
	ModelsDisabled    int64                             `json:"models_disabled"`
	InstancesRemoved  int64                             `json:"instances_removed"`
	RelationsRemoved  int64                             `json:"relations_removed"`
	RulesRemoved      int64                             `json:"rules_removed"`
	ModelsDeleted     int64                             `json:"models_deleted"`
}

type legacyRetirementState struct {
	models []citypemodel.CIType
	oldIDs []model.ID
	ciIDs  []model.ID
	views  []legacyRetirementViewState
}

type legacyRetirementViewState struct {
	row  citypemodel.PreferenceRelationView
	next citypemodel.TypePairList
}

// PlanLegacyModelRetirement is read-only. The supplied verify callback runs
// inside the same database snapshot and must return an error while migration
// data or relations are incomplete.
func PlanLegacyModelRetirement(ctx context.Context, db *gorm.DB, verify func(context.Context, *gorm.DB) error) (*LegacyModelRetirementPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	plan, _, err := buildLegacyModelRetirementPlan(ctx, db, verify)
	return plan, err
}

// ApplyLegacyModelRetirement disables and soft-deletes the migration-source
// models only after the verification gate passes. It rewrites the known
// service_link reference attributes and the service-tree view step to their
// target models, soft-deletes the legacy instances and relations, then uses
// the normal delete guards and cascade in one transaction.
func ApplyLegacyModelRetirement(ctx context.Context, db *gorm.DB, dryRun bool, verify func(context.Context, *gorm.DB) error) (*LegacyModelRetirementReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	report := &LegacyModelRetirementReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		plan, state, err := buildLegacyModelRetirementPlan(ctx, tx, verify)
		if err != nil {
			return err
		}
		report.Models = plan.Models
		report.AttributeRewrites = plan.AttributeRewrites
		report.ViewRewrites = plan.ViewRewrites
		report.Blockers = plan.Blockers
		if len(plan.Blockers) > 0 {
			return fmt.Errorf("legacy model retirement blocked: %s", strings.Join(plan.Blockers, "; "))
		}
		if len(state.models) == 0 {
			return nil
		}
		if dryRun {
			report.ModelsDisabled = int64(len(state.models))
			report.InstancesRemoved = plan.TotalInstances
			report.RelationsRemoved = plan.TotalRelations
			report.RulesRemoved = plan.TotalRules
			report.ModelsDeleted = int64(len(state.models))
			return errLegacyModelRetirementDryRunRollback
		}
		for _, rewrite := range plan.AttributeRewrites {
			if err := tx.Model(&citypemodel.Attribute{}).
				Where("id = ?", rewrite.AttributeID).
				Update("reference_type_id", rewrite.ToModelID).Error; err != nil {
				return fmt.Errorf("retire legacy models: rewrite attribute %s: %w", rewrite.AttributeName, err)
			}
		}
		for _, view := range state.views {
			if err := tx.Model(&citypemodel.PreferenceRelationView{}).
				Where("id = ?", view.row.ID).
				Select("cr_ids").
				Updates(&citypemodel.PreferenceRelationView{CRIDs: view.next}).Error; err != nil {
				return fmt.Errorf("retire legacy models: rewrite service tree %d: %w", view.row.ID, err)
			}
		}
		if err := tx.Model(&citypemodel.CIType{}).
			Where("id IN ?", state.oldIDs).
			Update("enabled", false).Error; err != nil {
			return fmt.Errorf("retire legacy models: disable models: %w", err)
		}
		report.ModelsDisabled = int64(len(state.models))

		if len(state.ciIDs) > 0 {
			res := tx.Where("first_ci_id IN ? OR second_ci_id IN ?", state.ciIDs, state.ciIDs).
				Where("delete_marker = 0 AND deleted_at IS NULL").
				Delete(&cimodel.Relation{})
			if res.Error != nil {
				return fmt.Errorf("retire legacy models: delete legacy relations: %w", res.Error)
			}
			report.RelationsRemoved = res.RowsAffected
		}
		res := tx.Where("type_id IN ?", state.oldIDs).
			Where("delete_marker = 0 AND deleted_at IS NULL").
			Delete(&cimodel.CI{})
		if res.Error != nil {
			return fmt.Errorf("retire legacy models: delete legacy instances: %w", res.Error)
		}
		report.InstancesRemoved = res.RowsAffected

		report.RulesRemoved = plan.TotalRules
		for _, row := range state.models {
			in := citypebiz.DeleteTypeInput{ID: row.ID, Previous: row}
			if err := checkTypeDeleteGuards(tx, in); err != nil {
				return fmt.Errorf("retire legacy model %s: %w", row.Name, err)
			}
			if err := cascadeDelete(tx, row.ID); err != nil {
				return fmt.Errorf("retire legacy model %s: %w", row.Name, err)
			}
			deleted := tx.Delete(&citypemodel.CIType{}, row.ID)
			if deleted.Error != nil {
				return fmt.Errorf("retire legacy model %s: %w", row.Name, deleted.Error)
			}
			if deleted.RowsAffected == 0 {
				return fmt.Errorf("retire legacy model %s: %w", row.Name, gorm.ErrRecordNotFound)
			}
			if err := insertTypeHistory(tx, model.CITypeOpDelete, row.ID, 0,
				map[string]any{"old": renderType(row)}); err != nil {
				return fmt.Errorf("retire legacy model %s: history: %w", row.Name, err)
			}
			report.ModelsDeleted++
		}
		return nil
	})
	if err != nil && !errors.Is(err, errLegacyModelRetirementDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func buildLegacyModelRetirementPlan(ctx context.Context, db *gorm.DB, verify func(context.Context, *gorm.DB) error) (*LegacyModelRetirementPlan, *legacyRetirementState, error) {
	if verify == nil {
		return nil, nil, fmt.Errorf("legacy model retirement: migration verification is required")
	}
	if err := verify(ctx, db); err != nil {
		return nil, nil, err
	}
	plan := &LegacyModelRetirementPlan{
		Models:            []LegacyModelRetirementRow{},
		AttributeRewrites: []LegacyAttributeReferenceRewrite{},
		ViewRewrites:      []LegacyServiceTreeRewrite{},
		Blockers:          []string{},
	}
	state := &legacyRetirementState{}

	var types []citypemodel.CIType
	if err := db.Where("delete_marker = 0 AND deleted_at IS NULL").Order("id").Find(&types).Error; err != nil {
		return nil, nil, fmt.Errorf("legacy model retirement: load models: %w", err)
	}
	byName := map[string]citypemodel.CIType{}
	byID := map[model.ID]citypemodel.CIType{}
	for _, row := range types {
		byName[row.Name] = row
		byID[row.ID] = row
	}
	specBySource := map[string]legacyRetirementSpec{}
	for _, spec := range legacyRetirementSpecs {
		specBySource[spec.Source] = spec
		for _, target := range spec.Targets {
			if _, ok := byName[target]; !ok {
				plan.Blockers = append(plan.Blockers, fmt.Sprintf("target model %s is missing", target))
			}
		}
		if _, ok := byName[spec.ViewTarget]; !ok {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("service tree target model %s is missing", spec.ViewTarget))
		}
	}

	var rules []citypemodel.CITypeRelation
	if err := db.Where("delete_marker = 0 AND deleted_at IS NULL").Find(&rules).Error; err != nil {
		return nil, nil, fmt.Errorf("legacy model retirement: load model rules: %w", err)
	}
	rulePairs := map[[2]model.ID]bool{}
	for _, rule := range rules {
		rulePairs[[2]model.ID{rule.ParentID, rule.ChildID}] = true
	}

	for _, spec := range legacyRetirementSpecs {
		row, ok := byName[spec.Source]
		if !ok {
			plan.Models = append(plan.Models, LegacyModelRetirementRow{Name: spec.Source, Status: "already_retired"})
			continue
		}
		state.models = append(state.models, row)
		state.oldIDs = append(state.oldIDs, row.ID)
		var cis []cimodel.CI
		if err := db.Where("type_id = ? AND delete_marker = 0 AND deleted_at IS NULL", row.ID).Order("id").Find(&cis).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: load %s instances: %w", spec.Source, err)
		}
		ciIDs := make([]model.ID, 0, len(cis))
		for _, ci := range cis {
			ciIDs = append(ciIDs, ci.ID)
			state.ciIDs = append(state.ciIDs, ci.ID)
		}
		var mappedRow struct{ N int64 }
		if err := db.Table("c_cis c").
			Joins("JOIN c_ci_layer_mappings m ON m.source_ci_id = c.id AND m.delete_marker = 0 AND m.deleted_at IS NULL").
			Joins("JOIN c_cis t ON t.id = m.target_ci_id AND t.delete_marker = 0 AND t.deleted_at IS NULL").
			Joins("JOIN c_ci_types tt ON tt.id = t.type_id AND tt.delete_marker = 0 AND tt.deleted_at IS NULL").
			Where("c.type_id = ? AND c.delete_marker = 0 AND c.deleted_at IS NULL", row.ID).
			Where("m.source_model = ? AND m.target_model IN ?", spec.Source, spec.Targets).
			Where("tt.name IN ?", spec.Targets).
			Select("COUNT(DISTINCT c.id) AS n").Scan(&mappedRow).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: count mapped %s instances: %w", spec.Source, err)
		}
		var relationCount int64
		if len(ciIDs) > 0 {
			if err := db.Model(&cimodel.Relation{}).
				Where("(first_ci_id IN ? OR second_ci_id IN ?) AND delete_marker = 0 AND deleted_at IS NULL", ciIDs, ciIDs).
				Count(&relationCount).Error; err != nil {
				return nil, nil, fmt.Errorf("legacy model retirement: count %s relations: %w", spec.Source, err)
			}
		}
		var ruleCount int64
		if err := db.Model(&citypemodel.CITypeRelation{}).
			Where("(parent_id = ? OR child_id = ?) AND delete_marker = 0 AND deleted_at IS NULL", row.ID, row.ID).
			Count(&ruleCount).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: count %s model rules: %w", spec.Source, err)
		}
		item := LegacyModelRetirementRow{
			Name:            spec.Source,
			ID:              row.ID,
			Enabled:         row.Enabled,
			ActiveInstances: int64(len(ciIDs)),
			MappedInstances: mappedRow.N,
			ActiveRelations: relationCount,
			ActiveRules:     ruleCount,
			Status:          "ready",
		}
		if mappedRow.N != int64(len(ciIDs)) {
			item.Status = "blocked"
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("%s: %d/%d active instances mapped", spec.Source, mappedRow.N, len(ciIDs)))
		}
		plan.TotalInstances += int64(len(ciIDs))
		plan.Models = append(plan.Models, item)
	}
	if len(state.ciIDs) > 0 {
		var relTotal struct{ N int64 }
		if err := db.Table("c_ci_relations").
			Where("(first_ci_id IN ? OR second_ci_id IN ?) AND delete_marker = 0 AND deleted_at IS NULL", state.ciIDs, state.ciIDs).
			Select("COUNT(*) AS n").Scan(&relTotal).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: count total legacy relations: %w", err)
		}
		plan.TotalRelations = relTotal.N
	}
	if len(state.oldIDs) > 0 {
		var ruleTotal struct{ N int64 }
		if err := db.Table("c_ci_type_relations").
			Where("(parent_id IN ? OR child_id IN ?) AND delete_marker = 0 AND deleted_at IS NULL", state.oldIDs, state.oldIDs).
			Select("COUNT(*) AS n").Scan(&ruleTotal).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: count total legacy rules: %w", err)
		}
		plan.TotalRules = ruleTotal.N
	}

	var serviceLinkType *citypemodel.CIType
	if row, ok := byName["service_link"]; ok {
		serviceLinkType = &row
	}
	var refs []citypemodel.Attribute
	if err := db.Where("delete_marker = 0 AND deleted_at IS NULL AND reference_type_id IS NOT NULL").Find(&refs).Error; err != nil {
		return nil, nil, fmt.Errorf("legacy model retirement: load reference attributes: %w", err)
	}
	for _, attr := range refs {
		from, referenced := byID[*attr.ReferenceTypeID]
		if !referenced {
			continue
		}
		if _, isOld := specBySource[from.Name]; !isOld {
			continue
		}
		// Only service_link.caller/callee are retargeted to application_service.
		target, allow := legacyReferenceRewriteTarget(from.Name, attr.Name)
		if !allow || serviceLinkType == nil || target == "" {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("attribute %s still references model %s", attr.Name, from.Name))
			continue
		}
		targetRow, ok := byName[target]
		if !ok {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("attribute %s target model %s is missing", attr.Name, target))
			continue
		}
		var bound int64
		if err := db.Model(&citypemodel.CITypeAttribute{}).
			Where("type_id = ? AND attr_id = ? AND delete_marker = 0 AND deleted_at IS NULL", serviceLinkType.ID, attr.ID).
			Count(&bound).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: check attribute binding: %w", err)
		}
		if bound == 0 {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("attribute %s references model %s but is not bound to service_link", attr.Name, from.Name))
			continue
		}
		var activeLinkCIs int64
		if err := db.Model(&cimodel.CI{}).
			Where("type_id = ? AND delete_marker = 0 AND deleted_at IS NULL", serviceLinkType.ID).
			Count(&activeLinkCIs).Error; err != nil {
			return nil, nil, fmt.Errorf("legacy model retirement: check service_link instances: %w", err)
		}
		if activeLinkCIs > 0 {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("service_link has %d active instance(s); verify caller/callee values before retargeting", activeLinkCIs))
			continue
		}
		plan.AttributeRewrites = append(plan.AttributeRewrites, LegacyAttributeReferenceRewrite{
			AttributeID:   attr.ID,
			AttributeName: attr.Name,
			BoundModel:    serviceLinkType.Name,
			FromModel:     from.Name,
			ToModel:       targetRow.Name,
			ToModelID:     targetRow.ID,
		})
	}

	var views []citypemodel.PreferenceRelationView
	if err := db.Where("delete_marker = 0 AND deleted_at IS NULL").Find(&views).Error; err != nil {
		return nil, nil, fmt.Errorf("legacy model retirement: load service trees: %w", err)
	}
	for _, view := range views {
		next := append(citypemodel.TypePairList(nil), view.CRIDs...)
		changed := false
		for i := range next {
			for _, spec := range legacyRetirementSpecs {
				oldRow, ok := byName[spec.Source]
				if !ok {
					continue
				}
				targetRow, targetOK := byName[spec.ViewTarget]
				if !targetOK {
					continue
				}
				if next[i].ParentID == oldRow.ID {
					next[i].ParentID = targetRow.ID
					changed = true
				}
				if next[i].ChildID == oldRow.ID {
					next[i].ChildID = targetRow.ID
					changed = true
				}
			}
		}
		if !changed {
			continue
		}
		for _, pair := range next {
			if !rulePairs[[2]model.ID{pair.ParentID, pair.ChildID}] {
				plan.Blockers = append(plan.Blockers, fmt.Sprintf("service tree %q pair %d -> %d has no target relation rule",
					view.Name, pair.ParentID, pair.ChildID))
			}
		}
		before := append([]citypemodel.TypePair(nil), view.CRIDs...)
		plan.ViewRewrites = append(plan.ViewRewrites, LegacyServiceTreeRewrite{
			ViewID: view.ID, ViewName: view.Name, Before: before, After: append([]citypemodel.TypePair(nil), next...),
		})
		state.views = append(state.views, legacyRetirementViewState{row: view, next: next})
	}
	_ = ctx
	return plan, state, nil
}

func legacyReferenceRewriteTarget(sourceModel, attrName string) (string, bool) {
	if sourceModel == "service" && (attrName == "caller" || attrName == "callee") {
		return "application_service", true
	}
	return "", false
}
