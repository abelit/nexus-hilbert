package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// VerifyLegacyModelMigrationComplete is the gate before retiring the legacy
// migration-source models (service, app_cluster, app_instance). It refuses when
// any live legacy instance has no active target mapping, when any migration
// plan still has pending work, or when the legacy app_instance host evidence
// has no target host edge.
func VerifyLegacyModelMigrationComplete(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return errNilDB
	}
	checks := []struct {
		name    string
		targets []string
	}{
		{name: "service", targets: []string{"business_service", "application_service", "service_catalog"}},
		{name: "app_cluster", targets: []string{"deployment_group"}},
		{name: "app_instance", targets: []string{"service_instance"}},
	}
	activeLegacy := 0
	for _, check := range checks {
		var row citypemodel.CIType
		err := db.Where("name = ? AND delete_marker = 0 AND deleted_at IS NULL", check.name).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue // already retired
		}
		activeLegacy++
		if err != nil {
			return fmt.Errorf("verify legacy migration %s: load model: %w", check.name, err)
		}
		var total struct{ N int64 }
		if err := db.Table("c_cis c").
			Where("c.type_id = ? AND c.delete_marker = 0 AND c.deleted_at IS NULL", row.ID).
			Select("COUNT(*) AS n").Scan(&total).Error; err != nil {
			return fmt.Errorf("verify legacy migration %s: count instances: %w", check.name, err)
		}
		var mapped struct{ N int64 }
		if err := db.Table("c_cis c").
			Joins("JOIN c_ci_layer_mappings m ON m.source_ci_id = c.id AND m.delete_marker = 0 AND m.deleted_at IS NULL").
			Joins("JOIN c_cis t ON t.id = m.target_ci_id AND t.delete_marker = 0 AND t.deleted_at IS NULL").
			Joins("JOIN c_ci_types tt ON tt.id = t.type_id AND tt.delete_marker = 0 AND tt.deleted_at IS NULL").
			Where("c.type_id = ? AND c.delete_marker = 0 AND c.deleted_at IS NULL", row.ID).
			Where("m.source_model = ? AND m.target_model IN ?", check.name, check.targets).
			Where("tt.name IN ?", check.targets).
			Select("COUNT(DISTINCT c.id) AS n").Scan(&mapped).Error; err != nil {
			return fmt.Errorf("verify legacy migration %s: count mapped instances: %w", check.name, err)
		}
		if mapped.N != total.N {
			return fmt.Errorf("verify legacy migration %s: %d/%d active instances mapped", check.name, mapped.N, total.N)
		}
	}
	if activeLegacy == 0 {
		return nil // all migration-source models are already retired
	}

	governance, err := PlanServiceGovernance(ctx, db)
	if err != nil {
		return fmt.Errorf("verify legacy migration: plan service governance: %w", err)
	}
	if governance.Planned != 0 {
		return fmt.Errorf("verify legacy migration: service governance has %d planned edge(s)", governance.Planned)
	}
	residual, err := PlanServiceResidualRelations(ctx, db)
	if err != nil {
		return fmt.Errorf("verify legacy migration: plan service residual relations: %w", err)
	}
	if residual.Planned != 0 || residual.RulesPlanned != 0 {
		return fmt.Errorf("verify legacy migration: service residual relations have planned=%d rules_planned=%d",
			residual.Planned, residual.RulesPlanned)
	}
	completion, err := PlanServiceRelationCompletion(ctx, db)
	if err != nil {
		return fmt.Errorf("verify legacy migration: plan service relation completion: %w", err)
	}
	if completion.Planned != 0 || completion.RulesPlanned != 0 {
		return fmt.Errorf("verify legacy migration: service relation completion has planned=%d rules_planned=%d",
			completion.Planned, completion.RulesPlanned)
	}
	legacyCompletion, err := PlanLegacyRelationCompletion(ctx, db)
	if err != nil {
		return fmt.Errorf("verify legacy migration: plan legacy relation completion: %w", err)
	}
	if legacyCompletion.Planned != 0 || legacyCompletion.Skipped != 0 {
		return fmt.Errorf("verify legacy migration: legacy relation completion has planned=%d skipped=%d",
			legacyCompletion.Planned, legacyCompletion.Skipped)
	}
	deploymentGroups, err := PlanDeploymentGroups(ctx, db)
	if err != nil {
		return fmt.Errorf("verify legacy migration: plan deployment groups: %w", err)
	}
	if deploymentGroups.ReviewCount != 0 ||
		deploymentGroups.Relations.ApplicationPlanned != 0 ||
		deploymentGroups.Relations.MemberPlanned != 0 {
		return fmt.Errorf("verify legacy migration: deployment groups still have review=%d planned=%d",
			deploymentGroups.ReviewCount,
			deploymentGroups.Relations.ApplicationPlanned+deploymentGroups.Relations.MemberPlanned)
	}

	// The host-side evidence of app_instance was projected before the legacy
	// relation completion command. Require every legacy vserver/server host
	// edge to have a RUNS_ON host edge on its mapped service_instance.
	var uncovered struct{ N int64 }
	if err := db.Raw(`
SELECT COUNT(*) AS n
FROM c_ci_relations e
JOIN c_cis src ON src.id = e.first_ci_id AND src.delete_marker = 0 AND src.deleted_at IS NULL
JOIN c_ci_types st ON st.id = src.type_id AND st.name = 'app_instance'
JOIN c_relation_types rt ON rt.id = e.relation_type_id AND rt.name = 'RUNS_ON'
JOIN c_cis dst ON dst.id = e.second_ci_id AND dst.delete_marker = 0 AND dst.deleted_at IS NULL
JOIN c_ci_types dt ON dt.id = dst.type_id AND dt.name IN ('vserver', 'server')
JOIN c_ci_layer_mappings m ON m.source_ci_id = src.id
 AND m.source_model = 'app_instance' AND m.target_model = 'service_instance'
 AND m.delete_marker = 0 AND m.deleted_at IS NULL
WHERE e.delete_marker = 0 AND e.deleted_at IS NULL
 AND NOT EXISTS (
   SELECT 1 FROM c_ci_relations ne
   JOIN c_cis nh ON nh.id = ne.second_ci_id AND nh.delete_marker = 0 AND nh.deleted_at IS NULL
   JOIN c_ci_types nht ON nht.id = nh.type_id AND nht.name = 'host'
   WHERE ne.first_ci_id = m.target_ci_id
     AND ne.relation_type_id = e.relation_type_id
     AND ne.delete_marker = 0 AND ne.deleted_at IS NULL
 )`).Scan(&uncovered).Error; err != nil {
		return fmt.Errorf("verify legacy migration: check app_instance host evidence: %w", err)
	}
	if uncovered.N != 0 {
		return fmt.Errorf("verify legacy migration: %d app_instance host edge(s) have no mapped service_instance host edge", uncovered.N)
	}
	return nil
}
