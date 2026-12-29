package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

var errDeleteCacheLegacyDryRunRollback = errors.New("delete cache legacy dry run rollback")

// CacheLegacyDeleteReport is the operator-facing result of removing legacy
// Redis records from database/db_cluster after cache migration.
type CacheLegacyDeleteReport struct {
	DryRun           bool     `json:"dry_run"`
	LegacyClusters   int      `json:"legacy_clusters_deleted"`
	LegacyInstances  int      `json:"legacy_instances_deleted"`
	RelationsRemoved int      `json:"relations_removed"`
	MappingsKept     int      `json:"mappings_kept"`
	SkippedUnmapped  []string `json:"skipped_unmapped,omitempty"`
}

// DeleteCacheLegacy removes legacy Redis database/db_cluster CIs that already
// have authoritative cache_mw_cluster/cache_mw_instance mappings. Target CIs,
// target relations and the cache-model mappings are kept for traceability.
func DeleteCacheLegacy(ctx context.Context, db *gorm.DB, dryRun bool) (*CacheLegacyDeleteReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &CacheLegacyDeleteReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := deleteCacheLegacyTx(ctx, tx, report); err != nil {
			return err
		}
		if dryRun {
			return errDeleteCacheLegacyDryRunRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDeleteCacheLegacyDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func deleteCacheLegacyTx(ctx context.Context, tx *gorm.DB, report *CacheLegacyDeleteReport) error {
	var legacyMappings []cimodel.LayerMapping
	var pendingCache int64
	if err := tx.Model(&cimodel.LayerMapping{}).Where("batch = ? AND target_model = ?", cacheMigrationBatch, "cache").Count(&pendingCache).Error; err != nil {
		return fmt.Errorf("cmdb cache delete: count cache mappings: %w", err)
	}
	if pendingCache > 0 {
		return fmt.Errorf("cmdb cache delete: %d cache targets remain; run --promote-cache-standalone first", pendingCache)
	}
	if err := tx.Where("batch = ? AND source_model IN ?", cacheMigrationBatch, []string{"db_cluster", "database"}).
		Order("id").Find(&legacyMappings).Error; err != nil {
		return fmt.Errorf("cmdb cache delete: load legacy mappings: %w", err)
	}
	plan, err := PlanCacheMigration(ctx, tx)
	if err != nil {
		return err
	}
	mapped := map[model.ID]cimodel.LayerMapping{}
	targetIDs := map[model.ID]bool{}
	for _, m := range legacyMappings {
		if m.TargetModel != "cache_mw_cluster" && m.TargetModel != "cache_mw_instance" {
			continue
		}
		mapped[m.SourceCIID] = m
		targetIDs[m.TargetCIID] = true
	}
	// Every legacy Redis source still present must be mapped before deletion.
	for _, g := range plan.Groups {
		if _, ok := mapped[g.CIID]; !ok {
			report.SkippedUnmapped = append(report.SkippedUnmapped, fmt.Sprintf("db_cluster:%d", g.CIID))
		}
	}
	for _, inst := range plan.Instances {
		if _, ok := mapped[inst.CIID]; !ok {
			report.SkippedUnmapped = append(report.SkippedUnmapped, fmt.Sprintf("database:%d", inst.CIID))
		}
	}
	if len(report.SkippedUnmapped) > 0 {
		return fmt.Errorf("cmdb cache delete: unmapped Redis source records: %v", report.SkippedUnmapped)
	}
	report.MappingsKept = len(legacyMappings)

	// Verify every target CI still exists before deleting any source.
	if len(targetIDs) > 0 {
		ids := make([]model.ID, 0, len(targetIDs))
		for id := range targetIDs {
			ids = append(ids, id)
		}
		var targetCount int64
		if err := tx.Model(&cimodel.CI{}).Where("id IN ? AND delete_marker = 0 AND deleted_at IS NULL", ids).Count(&targetCount).Error; err != nil {
			return fmt.Errorf("cmdb cache delete: verify targets: %w", err)
		}
		if targetCount != int64(len(ids)) {
			return fmt.Errorf("cmdb cache delete: expected %d target CIs, found %d", len(ids), targetCount)
		}
	}

	sourceIDs := make([]model.ID, 0, len(mapped))
	for id := range mapped {
		sourceIDs = append(sourceIDs, id)
	}
	if len(sourceIDs) == 0 {
		return nil
	}
	var liveSources []cimodel.CI
	if err := tx.Where("id IN ? AND delete_marker = 0 AND deleted_at IS NULL", sourceIDs).Find(&liveSources).Error; err != nil {
		return fmt.Errorf("cmdb cache delete: load live sources: %w", err)
	}
	if len(liveSources) == 0 {
		return nil
	}
	liveIDs := make([]model.ID, 0, len(liveSources))
	for _, ci := range liveSources {
		liveIDs = append(liveIDs, ci.ID)
	}
	var relationCount int64
	if err := tx.Model(&cimodel.Relation{}).
		Where("delete_marker = 0 AND deleted_at IS NULL AND (first_ci_id IN ? OR second_ci_id IN ?)", liveIDs, liveIDs).
		Count(&relationCount).Error; err != nil {
		return fmt.Errorf("cmdb cache delete: count source relations: %w", err)
	}
	for _, ci := range liveSources {
		mapping, ok := mapped[ci.ID]
		if !ok {
			continue
		}
		if mapping.SourceModel == "db_cluster" {
			report.LegacyClusters++
		} else if mapping.SourceModel == "database" {
			report.LegacyInstances++
		}
		if err := deleteCITx(tx, ci.ID); err != nil {
			return fmt.Errorf("cmdb cache delete: delete legacy %s %d: %w", mapping.SourceModel, ci.ID, err)
		}
	}
	report.RelationsRemoved = int(relationCount)
	return nil
}
