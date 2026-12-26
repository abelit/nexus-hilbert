package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// LegacyK8sRelationCleanupItem describes one old model relation inspected by
// the k8s_cluster migration.
type LegacyK8sRelationCleanupItem struct {
	Parent       string              `json:"parent"`
	Child        string              `json:"child"`
	RelationType string              `json:"relation_type"`
	RuleID       model.ID            `json:"rule_id,omitempty"`
	LiveEdges    int64               `json:"live_edges"`
	EdgeSamples  []LegacyK8sLiveEdge `json:"edge_samples,omitempty"`
	Action       string              `json:"action"`
}

// LegacyK8sLiveEdge is a read-only sample of a CI relation still using a
// legacy model rule, shown by dry-run so an operator can decide how to clean it.
type LegacyK8sLiveEdge struct {
	RelationID     model.ID   `json:"relation_id"`
	FirstCIID      model.ID   `json:"first_ci_id"`
	SecondCIID     model.ID   `json:"second_ci_id"`
	EvidenceSource string     `json:"evidence_source,omitempty"`
	ObservedAt     *time.Time `json:"observed_at,omitempty"`
}

// LegacyK8sRelationCleanupReport is the operator-facing result of removing
// the old k8s_node/k8s_workload -> cluster model rules.
type LegacyK8sRelationCleanupReport struct {
	DryRun       bool                           `json:"dry_run"`
	Planned      int                            `json:"planned"`
	Removed      int                            `json:"removed"`
	EdgesPlanned int                            `json:"edges_planned"`
	EdgesRemoved int                            `json:"edges_removed"`
	Items        []LegacyK8sRelationCleanupItem `json:"items"`
}

// CleanupLegacyK8sClusterRelations removes the old generic-cluster rules for
// Kubernetes node and workload after the k8s_cluster rules are in place.
//
// It removes imported example edges with the old rule but refuses any
// non-import live CI relation, and it requires both new rules first so cleanup
// can never leave Kubernetes without a cluster relation. Dry-run reports the
// same decisions without writing.
func CleanupLegacyK8sClusterRelations(ctx context.Context, db *gorm.DB, dryRun bool) (*LegacyK8sRelationCleanupReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	if !dryRun {
		var report *LegacyK8sRelationCleanupReport
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			got, err := cleanupLegacyK8sClusterRelationsTx(tx, false)
			if err != nil {
				return err
			}
			report = got
			return nil
		})
		if err != nil {
			return nil, err
		}
		report.DryRun = false
		return report, nil
	}
	report, err := cleanupLegacyK8sClusterRelationsTx(db.WithContext(ctx), true)
	if err != nil {
		return nil, err
	}
	report.DryRun = true
	return report, nil
}

func cleanupLegacyK8sClusterRelationsTx(db *gorm.DB, dryRun bool) (*LegacyK8sRelationCleanupReport, error) {
	report := &LegacyK8sRelationCleanupReport{Items: []LegacyK8sRelationCleanupItem{}}
	typeByName := func(name string) (*citypemodel.CIType, error) {
		var row citypemodel.CIType
		err := db.Where("name = ?", name).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("k8s relation cleanup: load model %s: %w", name, err)
		}
		return &row, nil
	}
	k8sNode, err := typeByName("k8s_node")
	if err != nil {
		return nil, err
	}
	k8sWorkload, err := typeByName("k8s_workload")
	if err != nil {
		return nil, err
	}
	k8sCluster, err := typeByName("k8s_cluster")
	if err != nil {
		return nil, err
	}
	cluster, err := typeByName("cluster")
	if err != nil {
		return nil, err
	}
	if k8sNode == nil || k8sWorkload == nil || k8sCluster == nil || cluster == nil {
		// A deployment without the K8s models has no legacy rules to remove.
		return report, nil
	}
	var relationType citypemodel.RelationType
	err = db.Where("name = ?", "DEPLOYED_TO").First(&relationType).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("k8s relation cleanup: relation type DEPLOYED_TO is missing; run --ensure-builtin-models first")
	}
	if err != nil {
		return nil, fmt.Errorf("k8s relation cleanup: load DEPLOYED_TO: %w", err)
	}
	ruleByPair := func(parentID, childID model.ID) (*citypemodel.CITypeRelation, error) {
		var row citypemodel.CITypeRelation
		err := db.Where("parent_id = ? AND child_id = ?", parentID, childID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("k8s relation cleanup: load rule %d -> %d: %w", parentID, childID, err)
		}
		return &row, nil
	}
	sources := []struct {
		name string
		typ  *citypemodel.CIType
	}{
		{"k8s_node", k8sNode},
		{"k8s_workload", k8sWorkload},
	}
	for _, source := range sources {
		newRule, err := ruleByPair(source.typ.ID, k8sCluster.ID)
		if err != nil {
			return nil, err
		}
		if newRule == nil || newRule.RelationTypeID != relationType.ID {
			return nil, fmt.Errorf("k8s relation cleanup: %s DEPLOYED_TO k8s_cluster is missing; run --ensure-builtin-models first", source.name)
		}
		oldRule, err := ruleByPair(source.typ.ID, cluster.ID)
		if err != nil {
			return nil, err
		}
		if oldRule == nil {
			continue
		}
		item := LegacyK8sRelationCleanupItem{
			Parent: source.name, Child: "cluster", RelationType: "DEPLOYED_TO",
			RuleID: oldRule.ID, Action: "remove",
		}
		if oldRule.RelationTypeID != relationType.ID {
			item.Action = "skip: other relation type"
			report.Items = append(report.Items, item)
			continue
		}
		edges, err := legacyRuleLiveEdges(db, *oldRule)
		if err != nil {
			return nil, err
		}
		item.LiveEdges = int64(len(edges))
		item.EdgeSamples = edges
		nonImport := 0
		for _, edge := range edges {
			if edge.EvidenceSource != "import" {
				nonImport++
			}
		}
		if nonImport > 0 {
			item.Action = "blocked: non-import live CI relations"
			report.Items = append(report.Items, item)
			if dryRun {
				continue
			}
			return nil, fmt.Errorf("k8s relation cleanup: %s DEPLOYED_TO cluster rule #%d still has %d non-import live CI relation(s); clean them before removing the rule",
				source.name, oldRule.ID, nonImport)
		}
		if len(edges) > 0 {
			item.Action = "remove rule and imported example edges"
		}
		report.Planned++
		report.EdgesPlanned += len(edges)
		report.Items = append(report.Items, item)
		if dryRun {
			continue
		}
		if err := softDeleteLegacyEdges(db, edges); err != nil {
			return nil, err
		}
		if err := deleteLegacyTypeRelation(db, *oldRule); err != nil {
			return nil, err
		}
		report.Removed++
		report.EdgesRemoved += len(edges)
	}
	return report, nil
}

func legacyRuleLiveEdges(db *gorm.DB, rule citypemodel.CITypeRelation) ([]LegacyK8sLiveEdge, error) {
	if !db.Migrator().HasTable("c_ci_relations") || !db.Migrator().HasTable("c_cis") {
		return nil, nil
	}
	var rows []LegacyK8sLiveEdge
	err := db.Table("c_ci_relations AS r").
		Select("r.id AS relation_id, r.first_ci_id, r.second_ci_id, r.evidence_source, r.observed_at").
		Joins("JOIN c_cis AS a ON a.id = r.first_ci_id").
		Joins("JOIN c_cis AS b ON b.id = r.second_ci_id").
		Where("r.delete_marker = 0 AND a.delete_marker = 0 AND b.delete_marker = 0").
		Where("r.relation_type_id = ?", rule.RelationTypeID).
		Where("(a.type_id = ? AND b.type_id = ?) OR (a.type_id = ? AND b.type_id = ?)",
			rule.ParentID, rule.ChildID, rule.ChildID, rule.ParentID).
		Order("r.id ASC").Limit(100).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("k8s relation cleanup: list live edges for rule #%d: %w", rule.ID, err)
	}
	return rows, nil
}

func softDeleteLegacyEdges(tx *gorm.DB, edges []LegacyK8sLiveEdge) error {
	if len(edges) == 0 {
		return nil
	}
	ids := make([]model.ID, 0, len(edges))
	for _, edge := range edges {
		ids = append(ids, edge.RelationID)
	}
	res := tx.Model(&cimodel.Relation{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"deleted_at":    time.Now().UTC(),
			"delete_marker": int64(1),
		})
	if res.Error != nil {
		return fmt.Errorf("k8s relation cleanup: delete legacy CI relations: %w", res.Error)
	}
	if res.RowsAffected != int64(len(ids)) {
		return fmt.Errorf("k8s relation cleanup: soft-deleted %d of %d legacy CI relations", res.RowsAffected, len(ids))
	}
	return nil
}

func deleteLegacyTypeRelation(tx *gorm.DB, rule citypemodel.CITypeRelation) error {
	res := tx.Delete(&citypemodel.CITypeRelation{}, rule.ID)
	if res.Error != nil {
		return fmt.Errorf("k8s relation cleanup: delete rule #%d: %w", rule.ID, res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("k8s relation cleanup: rule #%d was not found", rule.ID)
	}
	if err := insertTypeHistory(tx, model.CITypeOpDeleteRelation, rule.ParentID, 0,
		map[string]any{"old": renderTypeRelation(rule)}); err != nil {
		return err
	}
	return nil
}
