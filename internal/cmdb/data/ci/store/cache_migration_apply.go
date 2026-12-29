package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

const cacheMigrationBatch = "cache-model"

var errCacheMigrationDryRunRollback = errors.New("cache migration dry run rollback")

// CacheMigrationApplyReport describes one additive cache migration run.
// Legacy database/db_cluster CIs and relations are left untouched; target CIs,
// mappings and remapped relations are created in one transaction.
type CacheMigrationApplyReport struct {
	DryRun                bool                   `json:"dry_run"`
	CreatedCacheServices  int                    `json:"created_cache_services"`
	CreatedCacheClusters  int                    `json:"created_cache_clusters"`
	CreatedCacheInstances int                    `json:"created_cache_instances"`
	ExistingTargets       int                    `json:"existing_targets"`
	MappingsCreated       int                    `json:"mappings_created"`
	MappingsExisting      int                    `json:"mappings_existing"`
	RelationsCreated      int                    `json:"relations_created"`
	RelationsExisting     int                    `json:"relations_existing"`
	RelationsSkipped      int                    `json:"relations_skipped"`
	ReviewCount           int                    `json:"review_count"`
	Review                []CacheMigrationReview `json:"review,omitempty"`
}

type cacheMigrationMappingKey struct {
	sourceModel string
	sourceCIID  model.ID
	targetModel string
}

type cacheMigrationApplyContext struct {
	ctx        context.Context
	tx         *gorm.DB
	report     *CacheMigrationApplyReport
	metas      map[string]*hostMappingModelMeta
	mappings   map[cacheMigrationMappingKey]model.ID
	targetType map[model.ID]model.ID
	typeByID   map[model.ID]citypemodel.CIType
	typeMap    map[model.ID]string
	rules      map[[2]model.ID]citypemodel.CITypeRelation
}

// ApplyCacheMigration creates cache/cache cluster/cache instance CIs from Redis
// database/db_cluster records, records legacy->target mappings, and mirrors
// incident relations onto the target graph. It is additive and idempotent.
func ApplyCacheMigration(ctx context.Context, db *gorm.DB, dryRun bool) (*CacheMigrationApplyReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &CacheMigrationApplyReport{DryRun: dryRun}
	var plan *CacheMigrationPlan
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		plan, err = PlanCacheMigration(ctx, tx)
		if err != nil {
			return err
		}
		report.ReviewCount = len(plan.Review)
		report.Review = plan.Review
		if len(plan.MissingSources) > 0 {
			return fmt.Errorf("cache migration: missing source models: %s", strings.Join(plan.MissingSources, ", "))
		}
		if len(plan.MissingTargets) > 0 {
			return fmt.Errorf("cache migration: missing target models: %s", strings.Join(plan.MissingTargets, ", "))
		}
		if err := applyCacheMigrationTx(ctx, tx, plan, report, dryRun); err != nil {
			return err
		}
		if dryRun {
			return errCacheMigrationDryRunRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errCacheMigrationDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func applyCacheMigrationTx(ctx context.Context, tx *gorm.DB, plan *CacheMigrationPlan, report *CacheMigrationApplyReport, dryRun bool) error {
	names := []string{"db_cluster", "database", "cache", "cache_mw_cluster", "cache_mw_instance"}
	metas, err := loadCacheModelMetas(tx, names)
	if err != nil {
		return err
	}
	var allTypes []citypemodel.CIType
	if err := tx.Find(&allTypes).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load model names: %w", err)
	}
	typeByID := make(map[model.ID]citypemodel.CIType, len(allTypes))
	typeMap := make(map[model.ID]string, len(allTypes))
	for _, ct := range allTypes {
		typeByID[ct.ID] = ct
		typeMap[ct.ID] = ct.Name
	}
	var existingMappings []cimodel.LayerMapping
	if err := tx.Where("batch = ?", cacheMigrationBatch).Find(&existingMappings).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load mappings: %w", err)
	}
	mappings := make(map[cacheMigrationMappingKey]model.ID, len(existingMappings))
	for _, m := range existingMappings {
		mappings[cacheMigrationMappingKey{m.SourceModel, m.SourceCIID, m.TargetModel}] = m.TargetCIID
	}
	var typeRelations []citypemodel.CITypeRelation
	if err := tx.Where("delete_marker = 0").Find(&typeRelations).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load relation rules: %w", err)
	}
	rules := make(map[[2]model.ID]citypemodel.CITypeRelation, len(typeRelations))
	for _, tr := range typeRelations {
		rules[[2]model.ID{tr.ParentID, tr.ChildID}] = tr
	}
	ac := &cacheMigrationApplyContext{
		ctx: ctx, tx: tx, report: report, metas: metas, mappings: mappings,
		targetType: map[model.ID]model.ID{}, typeByID: typeByID, typeMap: typeMap, rules: rules,
	}
	if err := ac.loadAndWriteTargets(plan, dryRun); err != nil {
		return err
	}
	return ac.mirrorRelations(plan)
}

func (c *cacheMigrationApplyContext) loadAndWriteTargets(plan *CacheMigrationPlan, dryRun bool) error {
	sourceIDs := []model.ID{}
	for _, g := range plan.Groups {
		sourceIDs = append(sourceIDs, g.CIID)
	}
	for _, inst := range plan.Instances {
		sourceIDs = append(sourceIDs, inst.CIID)
	}
	sourceIDs = uniqueIDs(sourceIDs)
	repo := &Repo{db: c.tx}
	allValues, err := repo.ValueRowsForCIs(c.ctx, sourceIDs)
	if err != nil {
		return fmt.Errorf("cmdb cache migration apply: load source values: %w", err)
	}
	sourceCI := map[model.ID]cimodel.CI{}
	var cis []cimodel.CI
	if err := c.tx.Where("id IN ?", sourceIDs).Find(&cis).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load source CIs: %w", err)
	}
	for _, ci := range cis {
		sourceCI[ci.ID] = ci
	}
	groupMember := map[model.ID]model.ID{}
	groupType := map[model.ID]string{}
	for _, g := range plan.Groups {
		groupType[g.CIID] = g.ClusterType
		for _, member := range g.MemberCIIDs {
			groupMember[member] = g.CIID
		}
	}
	groupTarget := map[model.ID]model.ID{}
	for _, g := range plan.Groups {
		rows := allValues[g.CIID]
		sourceMeta := c.metas["db_cluster"]
		if sourceMeta == nil {
			return fmt.Errorf("cmdb cache migration apply: source model db_cluster is missing")
		}
		identity := cacheSourceIdentity(rows, sourceMeta)
		name := cacheSourceName(rows, sourceMeta, "name", "cluster_name", "alias", "code", identity)
		switch g.RecommendedModel {
		case "cache_mw_cluster":
			targetMeta := c.metas["cache_mw_cluster"]
			if targetMeta == nil {
				return fmt.Errorf("cmdb cache migration apply: target model cache_mw_cluster is missing")
			}
			extra := map[string]string{"engine": "redis", "source_system": "legacy"}
			if engine := cacheMigrationValue(rows, sourceMeta, "engine", "db_type", "comp_type"); engine != "" {
				extra["engine"] = engine
			}
			targetID, created, err := c.ensureTarget("db_cluster", g.CIID, "cache_mw_cluster", sourceMeta, targetMeta, rows, identity, name, extra, dryRun)
			if err != nil {
				return err
			}
			groupTarget[g.CIID] = targetID
			if created {
				c.report.CreatedCacheClusters++
			} else {
				c.report.ExistingTargets++
			}
		case "cache":
			// A standalone group may already have been promoted to a one-member
			// cache cluster; keep that mapping rather than recreating a cache CI.
			if promoted := c.mappings[cacheMigrationMappingKey{"db_cluster", g.CIID, "cache_mw_cluster"}]; promoted != 0 {
				groupTarget[g.CIID] = promoted
				if meta := c.metas["cache_mw_cluster"]; meta != nil {
					c.targetType[promoted] = meta.Type.ID
				}
				c.report.MappingsExisting++
				continue
			}
			// A standalone group delegates identity to its single Redis member;
			// the member write below creates the cache service.
			if len(g.MemberCIIDs) == 1 {
				continue
			}
		default:
			return fmt.Errorf("cmdb cache migration apply: group %d requires review before apply", g.CIID)
		}
	}
	for _, inst := range plan.Instances {
		rows := allValues[inst.CIID]
		sourceMeta := c.metas["database"]
		if sourceMeta == nil {
			return fmt.Errorf("cmdb cache migration apply: source model database is missing")
		}
		identity := cacheSourceIdentity(rows, sourceMeta)
		name := cacheSourceName(rows, sourceMeta, "name", "db_name", "alias", "instance_id", "db_ip", identity)
		extra := map[string]string{"engine": "redis", "source_system": "legacy"}
		if engine := cacheMigrationValue(rows, sourceMeta, "engine", "db_type", "comp_type"); engine != "" {
			extra["engine"] = engine
		}
		if role := cacheMigrationValue(rows, sourceMeta, "ha_role", "cluster_role", "inst_role", "database_role", "role"); role != "" {
			extra["ha_role"] = role
		}
		if inst.GroupCIID != 0 {
			extra["group_ci_id"] = fmt.Sprint(inst.GroupCIID)
		}
		var targetModel string
		promotedStandalone := false
		switch inst.RecommendedModel {
		case "cache_mw_instance":
			targetModel = "cache_mw_instance"
		case "cache":
			if promoted := c.mappings[cacheMigrationMappingKey{"database", inst.CIID, "cache_mw_instance"}]; promoted != 0 {
				targetModel = "cache_mw_instance"
				promotedStandalone = true
			} else {
				targetModel = "cache"
			}
		default:
			return fmt.Errorf("cmdb cache migration apply: instance %d requires review before apply", inst.CIID)
		}
		targetMeta := c.metas[targetModel]
		if targetMeta == nil {
			return fmt.Errorf("cmdb cache migration apply: target model %s is missing", targetModel)
		}
		targetID, created, err := c.ensureTarget("database", inst.CIID, targetModel, sourceMeta, targetMeta, rows, identity, name, extra, dryRun)
		if err != nil {
			return err
		}
		if targetModel == "cache" {
			if created {
				c.report.CreatedCacheServices++
			} else {
				c.report.ExistingTargets++
			}
		} else {
			if created {
				c.report.CreatedCacheInstances++
			} else {
				c.report.ExistingTargets++
			}
		}
		// Standalone group maps to the same cache service for relations that
		// referenced the db_cluster rather than the database instance. Promoted
		// standalone instances already have their cluster/instance mappings.
		if inst.RecommendedModel == "cache" && !promotedStandalone {
			if groupID := inst.GroupCIID; groupID != 0 && groupType[groupID] != "" && groupTarget[groupID] == 0 {
				groupTarget[groupID] = targetID
				if _, exists := c.mappings[cacheMigrationMappingKey{"db_cluster", groupID, "cache"}]; !exists {
					if err := c.ensureMapping("db_cluster", groupID, "cache", targetID, dryRun); err != nil {
						return err
					}
				} else {
					c.report.MappingsExisting++
				}
			}
		}
	}
	_ = groupMember
	return nil
}

func (c *cacheMigrationApplyContext) ensureTarget(sourceModel string, sourceCIID model.ID, targetModel string, sourceMeta, targetMeta *hostMappingModelMeta, sourceRows []cibiz.ValueRow, identity, name string, extra map[string]string, dryRun bool) (model.ID, bool, error) {
	key := cacheMigrationMappingKey{sourceModel, sourceCIID, targetModel}
	if targetID := c.mappings[key]; targetID != 0 {
		var count int64
		if err := c.tx.Model(&cimodel.CI{}).Where("id = ? AND type_id = ?", targetID, targetMeta.Type.ID).Count(&count).Error; err != nil {
			return 0, false, err
		}
		if count > 0 {
			c.targetType[targetID] = targetMeta.Type.ID
			c.report.MappingsExisting++
			return targetID, false, nil
		}
	}
	values := buildCacheTargetValues(sourceMeta, targetMeta, sourceRows, identity, name, extra)
	incoming, uniqueValue := buildTargetValues(targetMeta, values)
	if uniqueValue == "" {
		return 0, false, fmt.Errorf("cmdb cache migration apply: target %s has empty unique value", targetModel)
	}
	if err := cibiz.ValidateRequired(targetMeta.Specs, incoming); err != nil {
		return 0, false, fmt.Errorf("cmdb cache migration apply: %s from %s/%d: %w", targetModel, sourceModel, sourceCIID, err)
	}
	res, err := writeCITx(c.tx, cibiz.WriteSpec{
		TypeRef: targetMeta.Type.Name, TypeID: targetMeta.Type.ID,
		UniqueAttrID: targetMeta.Type.UniqueID, UniqueValue: uniqueValue,
		Policy: cibiz.ExistReplace, Specs: targetMeta.Specs, Values: incoming,
		Audit: cibiz.AuditInfo{Origin: "cache_migration", Reason: "legacy " + sourceModel + " cache mapping"},
	})
	if err != nil {
		return 0, false, fmt.Errorf("cmdb cache migration apply: write %s from %s/%d: %w", targetModel, sourceModel, sourceCIID, err)
	}
	c.targetType[res.CIID] = targetMeta.Type.ID
	if err := c.ensureMapping(sourceModel, sourceCIID, targetModel, res.CIID, dryRun); err != nil {
		return 0, false, err
	}
	return res.CIID, res.Created, nil
}

func (c *cacheMigrationApplyContext) ensureMapping(sourceModel string, sourceCIID model.ID, targetModel string, targetCIID model.ID, dryRun bool) error {
	key := cacheMigrationMappingKey{sourceModel, sourceCIID, targetModel}
	if _, exists := c.mappings[key]; exists {
		c.report.MappingsExisting++
		return nil
	}
	mapping := cimodel.LayerMapping{
		TenantID: tenantctx.ID(c.ctx), Batch: cacheMigrationBatch,
		SourceModel: sourceModel, SourceCIID: sourceCIID,
		TargetModel: targetModel, TargetCIID: targetCIID,
	}
	if err := c.tx.Create(&mapping).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: create mapping %s/%d->%s/%d: %w", sourceModel, sourceCIID, targetModel, targetCIID, err)
	}
	c.mappings[key] = targetCIID
	c.report.MappingsCreated++
	_ = dryRun
	return nil
}

func (c *cacheMigrationApplyContext) mirrorRelations(plan *CacheMigrationPlan) error {
	if len(plan.Relations) == 0 {
		return nil
	}
	relationIDs := make([]model.ID, 0, len(plan.Relations))
	for _, item := range plan.Relations {
		relationIDs = append(relationIDs, item.RelationID)
	}
	var sourceRelations []cimodel.Relation
	if err := c.tx.Where("id IN ?", relationIDs).Find(&sourceRelations).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load source relations: %w", err)
	}
	byID := make(map[model.ID]cimodel.Relation, len(sourceRelations))
	for _, rel := range sourceRelations {
		byID[rel.ID] = rel
	}
	mappedByCI := map[model.ID]model.ID{}
	for key, targetID := range c.mappings {
		mappedByCI[key.sourceCIID] = targetID
	}
	var ciIDs []model.ID
	for _, rel := range sourceRelations {
		ciIDs = append(ciIDs, rel.FirstCIID, rel.SecondCIID)
	}
	ciIDs = uniqueIDs(ciIDs)
	var cis []cimodel.CI
	if err := c.tx.Where("id IN ?", ciIDs).Find(&cis).Error; err != nil {
		return fmt.Errorf("cmdb cache migration apply: load relation endpoints: %w", err)
	}
	sourceType := make(map[model.ID]model.ID, len(cis))
	cisByID := make(map[model.ID]cimodel.CI, len(cis))
	for _, ci := range cis {
		sourceType[ci.ID] = ci.TypeID
		cisByID[ci.ID] = ci
	}
	// Legacy database RUNS_ON edges point at vserver/server rather than the
	// mapped host. Resolve those endpoints through the existing legacy
	// external identities so the remapped instance keeps its host carrier.
	legacyNames := []string{"vserver", "server"}
	legacyMetas, err := loadCacheModelMetas(c.tx, legacyNames)
	if err != nil {
		return err
	}
	allEndpointValues, err := (&Repo{db: c.tx}).ValueRowsForCIs(c.ctx, ciIDs)
	if err != nil {
		return fmt.Errorf("cmdb cache migration apply: load endpoint values: %w", err)
	}
	endpointOverride := map[model.ID]model.ID{}
	endpointType := map[model.ID]model.ID{}
	for _, id := range ciIDs {
		if _, mapped := mappedByCI[id]; mapped {
			continue
		}
		ci, ok := cisByID[id]
		if !ok {
			continue
		}
		modelName := c.typeMap[ci.TypeID]
		meta := legacyMetas[modelName]
		if meta == nil {
			continue
		}
		identity := cacheSourceIdentity(allEndpointValues[id], meta)
		if identity == "" {
			continue
		}
		var ident projectionmodel.ExternalIdentity
		err := c.tx.Where("source_system = ? AND source_entity_type = ? AND source_id = ? AND identity_state = ? AND delete_marker = 0",
			"legacy", modelName, identity, projectionmodel.IdentityStateActive).First(&ident).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("cmdb cache migration apply: resolve legacy %s/%s: %w", modelName, identity, err)
		}
		var targetCI cimodel.CI
		if err := c.tx.First(&targetCI, ident.CIID).Error; err != nil {
			return fmt.Errorf("cmdb cache migration apply: load mapped %s target %d: %w", modelName, ident.CIID, err)
		}
		endpointOverride[id] = ident.CIID
		endpointType[id] = targetCI.TypeID
	}
	for _, item := range plan.Relations {
		rel, ok := byID[item.RelationID]
		if !ok {
			c.report.RelationsSkipped++
			continue
		}
		first, firstMapped := mappedByCI[rel.FirstCIID]
		if !firstMapped {
			if override := endpointOverride[rel.FirstCIID]; override != 0 {
				first, firstMapped = override, true
			} else {
				first = rel.FirstCIID
			}
		}
		second, secondMapped := mappedByCI[rel.SecondCIID]
		if !secondMapped {
			if override := endpointOverride[rel.SecondCIID]; override != 0 {
				second, secondMapped = override, true
			} else {
				second = rel.SecondCIID
			}
		}
		if first == second {
			c.report.RelationsSkipped++
			continue
		}
		firstType := sourceType[rel.FirstCIID]
		if firstMapped {
			firstType = c.targetType[first]
			if firstType == 0 {
				firstType = endpointType[rel.FirstCIID]
			}
		}
		secondType := sourceType[rel.SecondCIID]
		if secondMapped {
			secondType = c.targetType[second]
			if secondType == 0 {
				secondType = endpointType[rel.SecondCIID]
			}
		}
		if firstType == 0 || secondType == 0 {
			c.report.RelationsSkipped++
			continue
		}
		rule, ok := c.rules[[2]model.ID{firstType, secondType}]
		if !ok {
			c.report.RelationsSkipped++
			continue
		}
		existing, err := findRelation(c.tx, cibiz.RelationRef{FirstCIID: first, SecondCIID: second})
		if err != nil {
			return fmt.Errorf("cmdb cache migration apply: check relation %d->%d: %w", first, second, err)
		}
		if existing != nil {
			c.report.RelationsExisting++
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
		props := cacheMigrationRelationProps(rel)
		if _, err := addRelationTx(c.tx, cibiz.RelationAddSpec{
			FirstCIID: first, SecondCIID: second,
			FirstTypeID: firstType, SecondTypeID: secondType,
			RelationTypeID: rule.RelationTypeID, Constraint: constraint,
			EnforceConstraint: constraint.Valid(),
			Source:            rel.Source, EvidenceSource: evidence,
			ObservedAt: rel.ObservedAt, Confidence: rel.Confidence, PropsJSON: props,
		}); err != nil {
			return fmt.Errorf("cmdb cache migration apply: mirror relation %d (%s %s %s): %w", rel.ID, item.FirstModel, item.Predicate, item.SecondModel, err)
		}
		c.report.RelationsCreated++
	}
	_ = c.typeMap
	_ = c.typeByID
	return nil
}

func cacheMigrationRelationProps(rel cimodel.Relation) string {
	props := map[string]any{}
	if rel.PropsJSON != nil && strings.TrimSpace(*rel.PropsJSON) != "" {
		if err := json.Unmarshal([]byte(*rel.PropsJSON), &props); err != nil {
			props = map[string]any{}
		}
	}
	props["migration_batch"] = cacheMigrationBatch
	props["legacy_relation_id"] = rel.ID
	raw, err := json.Marshal(props)
	if err != nil {
		return ""
	}
	return string(raw)
}

func buildCacheTargetValues(sourceMeta, targetMeta *hostMappingModelMeta, sourceRows []cibiz.ValueRow, identity, name string, extra map[string]string) map[string]any {
	values := map[string]any{}
	for attrName, targetAttr := range targetMeta.ByName {
		sourceAttr, ok := sourceMeta.ByName[attrName]
		if !ok || sourceAttr.Attribute.ValueType != targetAttr.Attribute.ValueType {
			continue
		}
		if value, ok := rowsAny(sourceRows, sourceAttr.Attribute.ID); ok {
			values[attrName] = value
		}
	}
	uniqueName := ""
	if entry, ok := targetMeta.ByID[targetMeta.Type.UniqueID]; ok {
		uniqueName = entry.Attribute.Name
	}
	if uniqueName != "" {
		values[uniqueName] = identity
	}
	if _, ok := targetMeta.ByName["uuid"]; ok {
		values["uuid"] = identity
	}
	if _, ok := targetMeta.ByName["code"]; ok {
		if current, exists := values["code"]; !exists || strings.TrimSpace(fmt.Sprint(current)) == "" {
			values["code"] = identity
		}
	}
	if targetMeta.Type.ShowID != nil {
		if entry, ok := targetMeta.ByID[*targetMeta.Type.ShowID]; ok {
			if name != "" {
				values[entry.Attribute.Name] = name
			}
		}
	}
	if _, ok := targetMeta.ByName["name"]; ok && name != "" {
		values["name"] = name
	}
	if _, ok := targetMeta.ByName["alias"]; ok && name != "" {
		if current, exists := values["alias"]; !exists || strings.TrimSpace(fmt.Sprint(current)) == "" {
			values["alias"] = name
		}
	}
	for attrName, value := range extra {
		if _, ok := targetMeta.ByName[attrName]; !ok || strings.TrimSpace(value) == "" {
			continue
		}
		if attrName == "engine" || attrName == "ha_role" || attrName == "source_system" {
			if current, exists := values[attrName]; !exists || strings.TrimSpace(fmt.Sprint(current)) == "" {
				values[attrName] = value
			}
		}
	}
	// The target cluster keeps the source role flags and cluster type; map
	// role aliases when the target model has no matching source attribute.
	if value, ok := extra["ha_role"]; ok {
		if _, has := targetMeta.ByName["ha_role"]; has {
			if current, exists := values["ha_role"]; !exists || strings.TrimSpace(fmt.Sprint(current)) == "" {
				values["ha_role"] = value
			}
		}
	}
	// Drop obvious placeholder values copied from legacy numeric defaults.
	for k, v := range values {
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			delete(values, k)
		}
	}
	return values
}

func cacheSourceIdentity(rows []cibiz.ValueRow, meta *hostMappingModelMeta) string {
	if meta == nil {
		return ""
	}
	if attr, ok := meta.ByName["uuid"]; ok {
		if value, ok := rowsAny(rows, attr.Attribute.ID); ok {
			if s := strings.TrimSpace(fmt.Sprint(value)); s != "" {
				return s
			}
		}
	}
	if value, ok := rowsAny(rows, meta.Type.UniqueID); ok {
		if s := strings.TrimSpace(fmt.Sprint(value)); s != "" {
			return s
		}
	}
	return ""
}

func cacheSourceName(rows []cibiz.ValueRow, meta *hostMappingModelMeta, candidates ...string) string {
	if meta != nil {
		for _, name := range candidates[:len(candidates)-1] {
			attr, ok := meta.ByName[name]
			if !ok {
				continue
			}
			if value, ok := rowsAny(rows, attr.Attribute.ID); ok {
				s := strings.TrimSpace(fmt.Sprint(value))
				if s != "" && s != "0" {
					return s
				}
			}
		}
	}
	return strings.TrimSpace(candidates[len(candidates)-1])
}

func cacheMigrationInt(rows []cibiz.ValueRow, meta *hostMappingModelMeta, name string) int {
	if meta == nil {
		return 0
	}
	attr, ok := meta.ByName[name]
	if !ok {
		return 0
	}
	value, ok := rowsAny(rows, attr.Attribute.ID)
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
	if err != nil {
		return 0
	}
	return n
}
