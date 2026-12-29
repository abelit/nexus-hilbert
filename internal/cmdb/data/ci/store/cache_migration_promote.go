package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

var errPromoteStandaloneDryRunRollback = errors.New("promote standalone cache dry run rollback")

// CachePromoteReport is the operator-facing result of converting mapped
// standalone cache services into one-member cache clusters plus cache
// instances.
type CachePromoteReport struct {
	DryRun            bool `json:"dry_run"`
	CachesPromoted    int  `json:"caches_promoted"`
	CreatedClusters   int  `json:"created_cache_clusters"`
	CreatedInstances  int  `json:"created_cache_instances"`
	MappingsCreated   int  `json:"mappings_created"`
	MappingsRemoved   int  `json:"mappings_removed"`
	RelationsCreated  int  `json:"relations_created"`
	RelationsExisting int  `json:"relations_existing"`
	RelationsSkipped  int  `json:"relations_skipped"`
	RelationsRemoved  int  `json:"relations_removed"`
}

// PromoteStandaloneCacheToClusters converts cache CIs created from legacy
// standalone Redis groups into cache_mw_cluster + cache_mw_instance targets.
// It updates the cache-model mapping rows, mirrors legacy relations onto the
// new targets, and removes the obsolete cache targets and their migration
// relations. It is idempotent: once no mapping targets model cache it is a
// no-op.
func PromoteStandaloneCacheToClusters(ctx context.Context, db *gorm.DB, dryRun bool) (*CachePromoteReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &CachePromoteReport{DryRun: dryRun}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := promoteStandaloneCacheTx(ctx, tx, report); err != nil {
			return err
		}
		if dryRun {
			return errPromoteStandaloneDryRunRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errPromoteStandaloneDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func promoteStandaloneCacheTx(ctx context.Context, tx *gorm.DB, report *CachePromoteReport) error {
	var oldMappings []cimodel.LayerMapping
	if err := tx.Where("batch = ? AND target_model = ?", cacheMigrationBatch, "cache").Order("id").Find(&oldMappings).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load cache mappings: %w", err)
	}
	if len(oldMappings) == 0 {
		return nil
	}
	type standaloneMapping struct {
		cluster  *cimodel.LayerMapping
		database *cimodel.LayerMapping
	}
	byTarget := map[model.ID]*standaloneMapping{}
	var targetOrder []model.ID
	for i := range oldMappings {
		m := oldMappings[i]
		entry := byTarget[m.TargetCIID]
		if entry == nil {
			entry = &standaloneMapping{}
			byTarget[m.TargetCIID] = entry
			targetOrder = append(targetOrder, m.TargetCIID)
		}
		switch m.SourceModel {
		case "db_cluster":
			if entry.cluster != nil {
				return fmt.Errorf("cmdb cache promote: cache target %d has duplicate db_cluster mappings", m.TargetCIID)
			}
			copy := m
			entry.cluster = &copy
		case "database":
			if entry.database != nil {
				return fmt.Errorf("cmdb cache promote: cache target %d has duplicate database mappings", m.TargetCIID)
			}
			copy := m
			entry.database = &copy
		}
	}
	sortIDs(targetOrder)
	names := []string{"db_cluster", "database", "cache", "cache_mw_cluster", "cache_mw_instance"}
	metas, err := loadCacheModelMetas(tx, names)
	if err != nil {
		return err
	}
	legacyMetas, err := loadCacheModelMetas(tx, []string{"vserver", "server"})
	if err != nil {
		return err
	}
	var allTypes []citypemodel.CIType
	if err := tx.Find(&allTypes).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load model names: %w", err)
	}
	typeMap := make(map[model.ID]string, len(allTypes))
	for _, ct := range allTypes {
		typeMap[ct.ID] = ct.Name
	}
	var typeRelations []citypemodel.CITypeRelation
	if err := tx.Where("delete_marker = 0").Find(&typeRelations).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load relation rules: %w", err)
	}
	ruleMap := make(map[[2]model.ID]citypemodel.CITypeRelation, len(typeRelations))
	for _, tr := range typeRelations {
		ruleMap[[2]model.ID{tr.ParentID, tr.ChildID}] = tr
	}
	var existingMappings []cimodel.LayerMapping
	if err := tx.Where("batch = ?", cacheMigrationBatch).Find(&existingMappings).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load existing mappings: %w", err)
	}
	mappings := make(map[cacheMigrationMappingKey]model.ID, len(existingMappings))
	for _, m := range existingMappings {
		mappings[cacheMigrationMappingKey{m.SourceModel, m.SourceCIID, m.TargetModel}] = m.TargetCIID
	}
	ac := &cacheMigrationApplyContext{
		ctx: ctx, tx: tx, report: &CacheMigrationApplyReport{}, metas: metas,
		mappings: mappings, targetType: map[model.ID]model.ID{}, typeMap: typeMap, rules: ruleMap,
	}
	// Keep the legacy tables for relation endpoint resolution.
	for _, oldTarget := range targetOrder {
		entry := byTarget[oldTarget]
		if entry.cluster == nil || entry.database == nil {
			return fmt.Errorf("cmdb cache promote: cache target %d lacks db_cluster or database mapping", oldTarget)
		}
		sourceIDs := []model.ID{entry.cluster.SourceCIID, entry.database.SourceCIID}
		values, err := (&Repo{db: tx}).ValueRowsForCIs(ctx, sourceIDs)
		if err != nil {
			return fmt.Errorf("cmdb cache promote: load source values: %w", err)
		}
		clusterRows := values[entry.cluster.SourceCIID]
		dbRows := values[entry.database.SourceCIID]
		clusterSource := metas["db_cluster"]
		dbSource := metas["database"]
		clusterTargetMeta := metas["cache_mw_cluster"]
		instanceTargetMeta := metas["cache_mw_instance"]
		if clusterSource == nil || dbSource == nil || clusterTargetMeta == nil || instanceTargetMeta == nil {
			return fmt.Errorf("cmdb cache promote: required models are missing")
		}
		clusterIdentity := cacheSourceIdentity(clusterRows, clusterSource)
		clusterName := cacheSourceName(clusterRows, clusterSource, "name", "cluster_name", "alias", "code", clusterIdentity)
		clusterExtra := map[string]string{"engine": "redis", "source_system": "legacy"}
		if engine := cacheMigrationValue(clusterRows, clusterSource, "engine", "db_type", "comp_type"); engine != "" {
			clusterExtra["engine"] = engine
		}
		clusterTarget, created, err := ac.ensureTarget("db_cluster", entry.cluster.SourceCIID, "cache_mw_cluster",
			clusterSource, clusterTargetMeta, clusterRows, clusterIdentity, clusterName, clusterExtra, false)
		if err != nil {
			return err
		}
		if created {
			report.CreatedClusters++
		}
		dbIdentity := cacheSourceIdentity(dbRows, dbSource)
		dbName := cacheSourceName(dbRows, dbSource, "name", "db_name", "alias", "instance_id", "db_ip", dbIdentity)
		dbExtra := map[string]string{"engine": "redis", "source_system": "legacy"}
		if engine := cacheMigrationValue(dbRows, dbSource, "engine", "db_type", "comp_type"); engine != "" {
			dbExtra["engine"] = engine
		}
		if role := cacheMigrationValue(dbRows, dbSource, "ha_role", "cluster_role", "inst_role", "database_role", "role"); role != "" {
			dbExtra["ha_role"] = role
		}
		instanceTarget, created, err := ac.ensureTarget("database", entry.database.SourceCIID, "cache_mw_instance",
			dbSource, instanceTargetMeta, dbRows, dbIdentity, dbName, dbExtra, false)
		if err != nil {
			return err
		}
		if created {
			report.CreatedInstances++
		}
		// Map legacy group and member endpoints to the promoted targets.
		sourceToTarget := map[model.ID]model.ID{
			entry.cluster.SourceCIID:  clusterTarget,
			entry.database.SourceCIID: instanceTarget,
		}
		sourceType := map[model.ID]model.ID{
			entry.cluster.SourceCIID:  clusterTargetMeta.Type.ID,
			entry.database.SourceCIID: instanceTargetMeta.Type.ID,
		}
		ac.targetType[clusterTarget] = clusterTargetMeta.Type.ID
		ac.targetType[instanceTarget] = instanceTargetMeta.Type.ID
		if err := promoteStandaloneRelations(ac, sourceIDs, sourceToTarget, sourceType, legacyMetas, typeMap, report); err != nil {
			return err
		}
		// Remove obsolete migration relations on the old cache target.
		var oldRelations []cimodel.Relation
		if err := tx.Where("delete_marker = 0 AND (first_ci_id = ? OR second_ci_id = ?)", oldTarget, oldTarget).
			Order("id").Find(&oldRelations).Error; err != nil {
			return fmt.Errorf("cmdb cache promote: load old cache relations: %w", err)
		}
		for _, rel := range oldRelations {
			if !cacheMigrationRelationOwned(rel) {
				return fmt.Errorf("cmdb cache promote: cache target %d has non-migration relation %d", oldTarget, rel.ID)
			}
			if err := tx.Delete(&cimodel.Relation{}, rel.ID).Error; err != nil {
				return fmt.Errorf("cmdb cache promote: delete old cache relation %d: %w", rel.ID, err)
			}
			report.RelationsRemoved++
		}
		var oldMappingIDs []model.ID
		for _, m := range oldMappings {
			if m.TargetCIID == oldTarget {
				oldMappingIDs = append(oldMappingIDs, m.ID)
			}
		}
		if len(oldMappingIDs) > 0 {
			res := tx.Where("id IN ?", oldMappingIDs).Delete(&cimodel.LayerMapping{})
			if res.Error != nil {
				return fmt.Errorf("cmdb cache promote: delete old mappings: %w", res.Error)
			}
			report.MappingsRemoved += int(res.RowsAffected)
		}
		if err := deleteCITx(tx, oldTarget); err != nil {
			return fmt.Errorf("cmdb cache promote: delete old cache CI %d: %w", oldTarget, err)
		}
		report.CachesPromoted++
	}
	report.MappingsCreated = ac.report.MappingsCreated
	return nil
}

func promoteStandaloneRelations(ac *cacheMigrationApplyContext, sourceIDs []model.ID, sourceToTarget, sourceType map[model.ID]model.ID, legacyMetas map[string]*hostMappingModelMeta, typeMap map[model.ID]string, report *CachePromoteReport) error {
	var relations []cimodel.Relation
	if err := ac.tx.Where("delete_marker = 0 AND (first_ci_id IN ? OR second_ci_id IN ?)", sourceIDs, sourceIDs).Order("id").Find(&relations).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load source relations: %w", err)
	}
	if len(relations) == 0 {
		return nil
	}
	endpointIDs := []model.ID{}
	for _, rel := range relations {
		endpointIDs = append(endpointIDs, rel.FirstCIID, rel.SecondCIID)
	}
	endpointIDs = uniqueIDs(endpointIDs)
	var endpointCIs []cimodel.CI
	if err := ac.tx.Where("id IN ?", endpointIDs).Find(&endpointCIs).Error; err != nil {
		return fmt.Errorf("cmdb cache promote: load endpoints: %w", err)
	}
	endpointCIByID := make(map[model.ID]cimodel.CI, len(endpointCIs))
	sourceEndpointType := make(map[model.ID]model.ID, len(endpointCIs))
	for _, ci := range endpointCIs {
		endpointCIByID[ci.ID] = ci
		sourceEndpointType[ci.ID] = ci.TypeID
	}
	values, err := (&Repo{db: ac.tx}).ValueRowsForCIs(ac.ctx, endpointIDs)
	if err != nil {
		return fmt.Errorf("cmdb cache promote: load endpoint values: %w", err)
	}
	override := map[model.ID]model.ID{}
	overrideType := map[model.ID]model.ID{}
	for _, id := range endpointIDs {
		if _, ok := sourceToTarget[id]; ok {
			continue
		}
		ci, ok := endpointCIByID[id]
		if !ok {
			continue
		}
		meta := legacyMetas[typeMap[ci.TypeID]]
		if meta == nil {
			continue
		}
		identity := cacheSourceIdentity(values[id], meta)
		if identity == "" {
			continue
		}
		var ident projectionmodel.ExternalIdentity
		err := ac.tx.Where("source_system = ? AND source_entity_type = ? AND source_id = ? AND identity_state = ? AND delete_marker = 0",
			"legacy", typeMap[ci.TypeID], identity, projectionmodel.IdentityStateActive).First(&ident).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		var targetCI cimodel.CI
		if err := ac.tx.First(&targetCI, ident.CIID).Error; err != nil {
			return err
		}
		override[id] = ident.CIID
		overrideType[id] = targetCI.TypeID
	}
	for _, rel := range relations {
		first, firstMapped := sourceToTarget[rel.FirstCIID]
		if !firstMapped {
			if o := override[rel.FirstCIID]; o != 0 {
				first, firstMapped = o, true
			} else {
				first = rel.FirstCIID
			}
		}
		second, secondMapped := sourceToTarget[rel.SecondCIID]
		if !secondMapped {
			if o := override[rel.SecondCIID]; o != 0 {
				second, secondMapped = o, true
			} else {
				second = rel.SecondCIID
			}
		}
		if first == second {
			report.RelationsSkipped++
			continue
		}
		firstType := sourceEndpointType[rel.FirstCIID]
		if _, ok := sourceToTarget[rel.FirstCIID]; ok {
			firstType = sourceType[rel.FirstCIID]
		} else if override[rel.FirstCIID] != 0 {
			firstType = overrideType[rel.FirstCIID]
		}
		secondType := sourceEndpointType[rel.SecondCIID]
		if _, ok := sourceToTarget[rel.SecondCIID]; ok {
			secondType = sourceType[rel.SecondCIID]
		} else if override[rel.SecondCIID] != 0 {
			secondType = overrideType[rel.SecondCIID]
		}
		rule, ok := ac.rules[[2]model.ID{firstType, secondType}]
		if !ok {
			report.RelationsSkipped++
			continue
		}
		existing, err := findRelation(ac.tx, cibiz.RelationRef{FirstCIID: first, SecondCIID: second})
		if err != nil {
			return err
		}
		if existing != nil {
			report.RelationsExisting++
			continue
		}
		constraint := model.Constraint("")
		if rule.Constraint != nil {
			constraint = model.Constraint(strings.TrimSpace(*rule.Constraint))
		}
		evidence := strings.TrimSpace(rel.EvidenceSource)
		if evidence == "" {
			evidence = string(model.RelationEvidenceLegacy)
		}
		if _, err := addRelationTx(ac.tx, cibiz.RelationAddSpec{
			FirstCIID: first, SecondCIID: second,
			FirstTypeID: firstType, SecondTypeID: secondType,
			RelationTypeID: rule.RelationTypeID, Constraint: constraint,
			EnforceConstraint: constraint.Valid(),
			Source:            rel.Source, EvidenceSource: evidence,
			ObservedAt: rel.ObservedAt, Confidence: rel.Confidence,
			PropsJSON: cacheMigrationRelationProps(rel),
		}); err != nil {
			return fmt.Errorf("cmdb cache promote: mirror relation %d: %w", rel.ID, err)
		}
		report.RelationsCreated++
	}
	return nil
}

func cacheMigrationRelationOwned(rel cimodel.Relation) bool {
	if rel.PropsJSON == nil {
		return false
	}
	props := map[string]any{}
	if err := json.Unmarshal([]byte(*rel.PropsJSON), &props); err != nil {
		return false
	}
	return props["migration_batch"] == cacheMigrationBatch
}

func sortIDs(ids []model.ID) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}
