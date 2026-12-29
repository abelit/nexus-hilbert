package store

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// CacheMigrationPlan is the READ-ONLY review of legacy Redis data recorded in
// database/db_cluster. It identifies Redis clusters and members, recommends a
// target cache model, lists relation remap actions and keeps ambiguous or
// inferred facts in review. It writes nothing.
type CacheMigrationPlan struct {
	RedisModelPresent    bool                      `json:"redis_model_present"`
	RedisInstances       int64                     `json:"redis_instances"`
	DuplicateUUIDs       []CacheMigrationDuplicate `json:"duplicate_uuids,omitempty"`
	MissingSources       []string                  `json:"missing_sources,omitempty"`
	MissingTargets       []string                  `json:"missing_targets,omitempty"`
	Groups               []CacheMigrationGroup     `json:"groups"`
	Instances            []CacheMigrationInstance  `json:"instances"`
	Relations            []CacheMigrationRelation  `json:"relations"`
	InferredDependencies []CacheMigrationRelation  `json:"inferred_dependencies"`
	Review               []CacheMigrationReview    `json:"review"`
	Summary              CacheMigrationSummary     `json:"summary"`
}

type CacheMigrationSummary struct {
	RedisGroups          int `json:"redis_groups"`
	DatabaseInstances    int `json:"database_instances"`
	Relations            int `json:"relations"`
	InferredDependencies int `json:"inferred_dependencies"`
	Review               int `json:"review"`
	DuplicateUUIDs       int `json:"duplicate_uuids"`
}

type CacheMigrationDuplicate struct {
	UUID         string   `json:"uuid"`
	RedisCIID    model.ID `json:"redis_ci_id"`
	DatabaseCIID model.ID `json:"database_ci_id"`
}

type CacheMigrationGroup struct {
	CIID             model.ID   `json:"ci_id"`
	Name             string     `json:"name,omitempty"`
	ClusterType      string     `json:"cluster_type,omitempty"`
	RecommendedModel string     `json:"recommended_model"`
	MemberCIIDs      []model.ID `json:"member_ci_ids,omitempty"`
	MemberCount      int        `json:"member_count"`
	Review           []string   `json:"review,omitempty"`
}

type CacheMigrationInstance struct {
	CIID             model.ID `json:"ci_id"`
	Name             string   `json:"name,omitempty"`
	Engine           string   `json:"engine,omitempty"`
	GroupCIID        model.ID `json:"group_ci_id,omitempty"`
	GroupType        string   `json:"group_type,omitempty"`
	HaRole           string   `json:"ha_role,omitempty"`
	ShardScope       string   `json:"shard_scope,omitempty"`
	ShardID          string   `json:"shard_id,omitempty"`
	SlotRanges       string   `json:"slot_ranges,omitempty"`
	ReplicationMode  string   `json:"replication_mode,omitempty"`
	RecommendedModel string   `json:"recommended_model"`
	Review           []string `json:"review,omitempty"`
}

type CacheMigrationRelation struct {
	RelationID        model.ID `json:"relation_id"`
	Predicate         string   `json:"predicate"`
	FirstCIID         model.ID `json:"first_ci_id"`
	FirstModel        string   `json:"first_model,omitempty"`
	SecondCIID        model.ID `json:"second_ci_id"`
	SecondModel       string   `json:"second_model,omitempty"`
	EvidenceSource    string   `json:"evidence_source,omitempty"`
	Inferred          bool     `json:"inferred,omitempty"`
	TargetFirstModel  string   `json:"target_first_model,omitempty"`
	TargetSecondModel string   `json:"target_second_model,omitempty"`
	Action            string   `json:"action"`
	Reason            string   `json:"reason,omitempty"`
}

type CacheMigrationReview struct {
	Scope      string   `json:"scope"`
	CIID       model.ID `json:"ci_id,omitempty"`
	RelationID model.ID `json:"relation_id,omitempty"`
	Model      string   `json:"model,omitempty"`
	Reason     string   `json:"reason"`
}

type cacheMigrationMember struct {
	ci     cimodel.CI
	values []cibiz.ValueRow
}

// PlanCacheMigration reads database/db_cluster Redis records and reports the
// mapping review. It is read-only and safe to run before cache rules exist.
func PlanCacheMigration(ctx context.Context, db *gorm.DB) (*CacheMigrationPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	repo := NewRepo(db)
	plan := &CacheMigrationPlan{
		Groups: []CacheMigrationGroup{}, Instances: []CacheMigrationInstance{},
		Relations: []CacheMigrationRelation{}, InferredDependencies: []CacheMigrationRelation{},
		Review: []CacheMigrationReview{},
	}
	sourceNames := []string{"db_cluster", "database"}
	targetNames := []string{"cache", "cache_mw_cluster", "cache_mw_instance"}
	names := append(append([]string{}, sourceNames...), targetNames...)
	names = append(names, "redis")
	metas, err := loadCacheModelMetas(db, names)
	if err != nil {
		return nil, err
	}
	for _, name := range sourceNames {
		if metas[name] == nil {
			plan.MissingSources = append(plan.MissingSources, name)
		}
	}
	for _, name := range targetNames {
		if metas[name] == nil {
			plan.MissingTargets = append(plan.MissingTargets, name)
		}
	}
	clusterMeta, databaseMeta := metas["db_cluster"], metas["database"]
	if clusterMeta == nil && databaseMeta == nil {
		return plan, nil
	}

	var allTypes []citypemodel.CIType
	if err := db.Find(&allTypes).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load model names: %w", err)
	}
	modelByType := make(map[model.ID]string, len(allTypes))
	for _, ct := range allTypes {
		modelByType[ct.ID] = ct.Name
	}

	loadInstances := func(meta *hostMappingModelMeta) ([]cacheMigrationMember, error) {
		if meta == nil {
			return nil, nil
		}
		cis, err := loadCIsByType(db, meta.Type.ID)
		if err != nil {
			return nil, err
		}
		ids := make([]model.ID, 0, len(cis))
		for _, ci := range cis {
			ids = append(ids, ci.ID)
		}
		values, err := repo.ValueRowsForCIs(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("cmdb cache migration: load values of %s: %w", meta.Type.Name, err)
		}
		out := make([]cacheMigrationMember, 0, len(cis))
		for _, ci := range cis {
			out = append(out, cacheMigrationMember{ci: ci, values: values[ci.ID]})
		}
		return out, nil
	}
	clusters, err := loadInstances(clusterMeta)
	if err != nil {
		return nil, err
	}
	databases, err := loadInstances(databaseMeta)
	if err != nil {
		return nil, err
	}
	redisMembers, err := loadInstances(metas["redis"])
	if err != nil {
		return nil, err
	}
	if metas["redis"] != nil {
		plan.RedisModelPresent = true
		plan.RedisInstances = int64(len(redisMembers))
	}

	allIDs := make([]model.ID, 0, len(clusters)+len(databases)+len(redisMembers))
	ciType := map[model.ID]model.ID{}
	for _, m := range clusters {
		allIDs = append(allIDs, m.ci.ID)
		ciType[m.ci.ID] = m.ci.TypeID
	}
	for _, m := range databases {
		allIDs = append(allIDs, m.ci.ID)
		ciType[m.ci.ID] = m.ci.TypeID
	}
	for _, m := range redisMembers {
		allIDs = append(allIDs, m.ci.ID)
		ciType[m.ci.ID] = m.ci.TypeID
	}
	if len(allIDs) == 0 {
		return plan, nil
	}
	var relationTypes []citypemodel.RelationType
	if err := db.Where("delete_marker = 0").Find(&relationTypes).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load relation types: %w", err)
	}
	relationTypeName := make(map[model.ID]string, len(relationTypes))
	for _, rt := range relationTypes {
		relationTypeName[rt.ID] = rt.Name
	}
	var relationRows []cimodel.Relation
	if err := db.Where("delete_marker = 0 AND (first_ci_id IN ? OR second_ci_id IN ?)", allIDs, allIDs).
		Order("id").Find(&relationRows).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load relations: %w", err)
	}
	var otherIDs []model.ID
	seenOther := map[model.ID]bool{}
	for _, rel := range relationRows {
		for _, id := range []model.ID{rel.FirstCIID, rel.SecondCIID} {
			if _, ok := ciType[id]; !ok && !seenOther[id] {
				seenOther[id] = true
				otherIDs = append(otherIDs, id)
			}
		}
	}
	if len(otherIDs) > 0 {
		var otherCIs []cimodel.CI
		if err := db.Where("id IN ?", otherIDs).Find(&otherCIs).Error; err != nil {
			return nil, fmt.Errorf("cmdb cache migration: load relation endpoint types: %w", err)
		}
		for _, ci := range otherCIs {
			ciType[ci.ID] = ci.TypeID
		}
	}

	// Redis database instances and their cluster membership.
	redisDB := map[model.ID]bool{}
	databaseValues := map[model.ID][]cibiz.ValueRow{}
	for _, m := range databases {
		databaseValues[m.ci.ID] = m.values
		engine := cacheMigrationValue(m.values, databaseMeta, "engine", "db_type", "comp_type", "database_type", "type")
		if isRedisEngine(engine) {
			redisDB[m.ci.ID] = true
		}
	}
	memberOf := map[model.ID]model.ID{}
	memberIDs := map[model.ID][]model.ID{}
	for _, rel := range relationRows {
		predicate := relationTypeName[rel.RelationTypeID]
		if predicate != "CONTAINS" && predicate != "HAS_MEMBER" {
			continue
		}
		if redisDB[rel.SecondCIID] {
			if _, ok := memberOf[rel.SecondCIID]; !ok {
				memberOf[rel.SecondCIID] = rel.FirstCIID
			}
			memberIDs[rel.FirstCIID] = append(memberIDs[rel.FirstCIID], rel.SecondCIID)
		}
	}

	clusterByID := map[model.ID]cacheMigrationGroupInput{}
	for _, m := range clusters {
		clusterType := cacheMigrationValue(m.values, clusterMeta, "cluster_type", "comp_type", "engine", "type")
		members := memberIDs[m.ci.ID]
		hasRedisMember := len(members) > 0
		if !hasRedisMember && !isRedisEngine(clusterType) {
			continue
		}
		clusterByID[m.ci.ID] = cacheMigrationGroupInput{
			ci: m.ci, name: cacheMigrationName(m.values, clusterMeta, "cluster_name", "name"),
			clusterType: clusterType, members: members,
		}
	}

	targetByCI := map[model.ID]string{}
	groupTargets := map[model.ID]string{}
	for ciID, group := range clusterByID {
		rec, reasons := classifyCacheGroup(group.clusterType, group.members)
		groupTargets[ciID] = rec
		targetByCI[ciID] = rec
		plan.Groups = append(plan.Groups, CacheMigrationGroup{
			CIID: ciID, Name: group.name, ClusterType: group.clusterType,
			RecommendedModel: rec, MemberCIIDs: append([]model.ID{}, group.members...),
			MemberCount: len(group.members), Review: reasons,
		})
		for _, reason := range reasons {
			plan.Review = append(plan.Review, CacheMigrationReview{Scope: "group", CIID: ciID, Model: "db_cluster", Reason: reason})
		}
	}
	sort.Slice(plan.Groups, func(i, j int) bool { return plan.Groups[i].CIID < plan.Groups[j].CIID })

	for _, m := range databases {
		if !redisDB[m.ci.ID] {
			continue
		}
		groupID := memberOf[m.ci.ID]
		groupType := ""
		if g, ok := clusterByID[groupID]; ok {
			groupType = g.clusterType
		}
		values := databaseValues[m.ci.ID]
		role := cacheMigrationValue(values, databaseMeta, "ha_role", "cluster_role", "inst_role", "role")
		engine := cacheMigrationValue(values, databaseMeta, "engine", "db_type", "comp_type", "database_type", "type")
		inst := CacheMigrationInstance{
			CIID: m.ci.ID, Name: cacheMigrationName(m.values, databaseMeta, "db_name", "name"),
			Engine: engine, GroupCIID: groupID, GroupType: groupType,
			HaRole:          role,
			ShardScope:      cacheMigrationValue(values, databaseMeta, "shard_scope", "shard"),
			ShardID:         cacheMigrationValue(values, databaseMeta, "shard_id"),
			SlotRanges:      cacheMigrationValue(values, databaseMeta, "slot_ranges", "slots"),
			ReplicationMode: cacheMigrationValue(values, databaseMeta, "replication_mode"),
		}
		switch {
		case groupID == 0:
			inst.RecommendedModel = "cache"
			inst.Review = append(inst.Review, "Redis database instance has no cluster membership; confirm cache service")
		case groupTargets[groupID] == "cache":
			inst.RecommendedModel = "cache"
		case groupTargets[groupID] == "cache_mw_cluster":
			inst.RecommendedModel = "cache_mw_instance"
			lowerType := strings.ToLower(groupType)
			if strings.Contains(lowerType, "sentinel") || strings.Contains(lowerType, "cluster") {
				normalized := strings.ToLower(strings.TrimSpace(role))
				switch normalized {
				case "primary", "master", "leader", "secondary", "replica", "slave", "standby":
				default:
					inst.Review = append(inst.Review, fmt.Sprintf("role %q does not determine primary or replica", role))
				}
				if strings.Contains(lowerType, "cluster") {
					if inst.ShardID == "" && inst.ShardScope == "" && inst.SlotRanges == "" {
						inst.Review = append(inst.Review, "missing shard or slot range evidence for Redis Cluster")
					}
				}
				if inst.ReplicationMode == "" {
					inst.Review = append(inst.Review, "missing replication_mode evidence")
				}
			}
		default:
			inst.RecommendedModel = "review"
			inst.Review = append(inst.Review, "group classification requires review")
		}
		targetByCI[m.ci.ID] = inst.RecommendedModel
		if inst.RecommendedModel == "review" {
			targetByCI[m.ci.ID] = ""
		}
		for _, reason := range inst.Review {
			plan.Review = append(plan.Review, CacheMigrationReview{Scope: "instance", CIID: m.ci.ID, Model: "database", Reason: reason})
		}
		plan.Instances = append(plan.Instances, inst)
	}
	sort.Slice(plan.Instances, func(i, j int) bool { return plan.Instances[i].CIID < plan.Instances[j].CIID })

	// Legacy redis model duplicates: same unique value as a database CI.
	if len(redisMembers) > 0 {
		redisMeta := metas["redis"]
		dbByUUID := map[string]model.ID{}
		for _, m := range databases {
			if !redisDB[m.ci.ID] {
				continue
			}
			if uuid := cacheMigrationUnique(m.values, databaseMeta); uuid != "" {
				dbByUUID[uuid] = m.ci.ID
			}
		}
		for _, m := range redisMembers {
			uuid := cacheMigrationUnique(m.values, redisMeta)
			if dbID, ok := dbByUUID[uuid]; ok && uuid != "" {
				plan.DuplicateUUIDs = append(plan.DuplicateUUIDs, CacheMigrationDuplicate{
					UUID: uuid, RedisCIID: m.ci.ID, DatabaseCIID: dbID,
				})
			}
		}
		sort.Slice(plan.DuplicateUUIDs, func(i, j int) bool {
			if plan.DuplicateUUIDs[i].UUID != plan.DuplicateUUIDs[j].UUID {
				return plan.DuplicateUUIDs[i].UUID < plan.DuplicateUUIDs[j].UUID
			}
			return plan.DuplicateUUIDs[i].RedisCIID < plan.DuplicateUUIDs[j].RedisCIID
		})
		for _, dup := range plan.DuplicateUUIDs {
			plan.Review = append(plan.Review, CacheMigrationReview{
				Scope: "identity", CIID: dup.RedisCIID, Model: "redis",
				Reason: fmt.Sprintf("duplicate Redis UUID %s also exists on database CI %d", dup.UUID, dup.DatabaseCIID),
			})
		}
	}

	// Relation remap plan.
	selected := map[model.ID]bool{}
	for id := range clusterByID {
		selected[id] = true
	}
	for id := range redisDB {
		selected[id] = true
	}
	for _, rel := range relationRows {
		if !selected[rel.FirstCIID] && !selected[rel.SecondCIID] {
			continue
		}
		predicate := relationTypeName[rel.RelationTypeID]
		mappedFirst := targetByCI[rel.FirstCIID]
		if mappedFirst == "" && !selected[rel.FirstCIID] {
			mappedFirst = modelByType[ciType[rel.FirstCIID]]
		}
		mappedSecond := targetByCI[rel.SecondCIID]
		if mappedSecond == "" && !selected[rel.SecondCIID] {
			mappedSecond = modelByType[ciType[rel.SecondCIID]]
		}
		item := CacheMigrationRelation{
			RelationID: rel.ID, Predicate: predicate,
			FirstCIID: rel.FirstCIID, FirstModel: modelByType[ciType[rel.FirstCIID]],
			SecondCIID: rel.SecondCIID, SecondModel: modelByType[ciType[rel.SecondCIID]],
			EvidenceSource:   rel.EvidenceSource,
			TargetFirstModel: mappedFirst, TargetSecondModel: mappedSecond,
			Inferred: rel.EvidenceSource == "inference",
		}
		item.Action, item.Reason = classifyCacheRelation(item, predicate, selected, groupTargets, memberOf)
		plan.Relations = append(plan.Relations, item)
		if item.Inferred {
			plan.InferredDependencies = append(plan.InferredDependencies, item)
		}
		if item.Action == "review" {
			plan.Review = append(plan.Review, CacheMigrationReview{
				Scope: "relation", RelationID: rel.ID, Reason: item.Reason,
			})
		}
	}
	plan.Summary = CacheMigrationSummary{
		RedisGroups:          len(plan.Groups),
		DatabaseInstances:    len(plan.Instances),
		Relations:            len(plan.Relations),
		InferredDependencies: len(plan.InferredDependencies),
		Review:               len(plan.Review),
		DuplicateUUIDs:       len(plan.DuplicateUUIDs),
	}
	return plan, nil
}

type cacheMigrationGroupInput struct {
	ci          cimodel.CI
	name        string
	clusterType string
	members     []model.ID
}

func classifyCacheGroup(clusterType string, members []model.ID) (string, []string) {
	lower := strings.ToLower(strings.TrimSpace(clusterType))
	var review []string
	switch {
	case len(members) == 0:
		review = append(review, "Redis group has no database members; confirm whether it is an empty logical cluster")
		return "review", review
	case strings.Contains(lower, "sentinel"):
		review = append(review, "sentinel arbitration and quorum topology require confirmation")
		return "cache_mw_cluster", review
	case strings.Contains(lower, "cluster"):
		return "cache_mw_cluster", review
	case strings.Contains(lower, "standalone") || strings.Contains(lower, "single"):
		review = append(review, "standalone Redis is recorded in a db_cluster group; confirm cache service versus one-member cache cluster")
		return "cache", review
	case lower == "":
		review = append(review, "db_cluster has no cluster_type; confirm cache cluster versus cache service")
		return "review", review
	default:
		review = append(review, fmt.Sprintf("unrecognized Redis cluster_type %q; confirm target model", clusterType))
		return "review", review
	}
}

func classifyCacheRelation(item CacheMigrationRelation, predicate string, selected map[model.ID]bool, groupTargets map[model.ID]string, memberOf map[model.ID]model.ID) (string, string) {
	if item.Inferred {
		return "review", "inferred dependency requires confirmation before remapping"
	}
	if item.EvidenceSource != "" && item.EvidenceSource != "legacy" && item.EvidenceSource != "manual" && item.EvidenceSource != "import" && item.EvidenceSource != "discovery" && item.EvidenceSource != "manager" && item.EvidenceSource != "collector:autodiscovery" && item.EvidenceSource != "system:ipam" {
		return "review", fmt.Sprintf("unverified evidence source %q requires confirmation", item.EvidenceSource)
	}
	if (selected[item.FirstCIID] && item.TargetFirstModel == "") || (selected[item.SecondCIID] && item.TargetSecondModel == "") {
		return "review", "target model requires review"
	}
	if predicate == "CONTAINS" || predicate == "HAS_MEMBER" {
		// A standalone cache service has no member relation.
		if groupTargets[item.FirstCIID] == "cache" || (memberOf[item.SecondCIID] != 0 && groupTargets[memberOf[item.SecondCIID]] == "cache") {
			return "review", "standalone cache service has no cluster member relation; confirm mapping"
		}
	}
	switch predicate {
	case "DEPENDS_ON", "RUNS_ON", "DEPLOYED_TO", "ROUTES_TO", "CONTAINS", "HAS_MEMBER", "REPLICATES_TO", "MANAGES", "HAS_LOCATION":
		return "remap", ""
	default:
		return "review", fmt.Sprintf("predicate %s has no cache remap rule", predicate)
	}
}

func isRedisEngine(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(lower, "redis") || lower == "red-cluster" || lower == "red-sentinel" || lower == "red-standalone" || lower == "valkey"
}

// loadCacheModelMetas loads direct and inherited bindings for the requested
// models. Legacy cache models inherit base_model fields such as code/name, so a
// direct-binding-only view would drop them on create.
func loadCacheModelMetas(db *gorm.DB, names []string) (map[string]*hostMappingModelMeta, error) {
	var types []citypemodel.CIType
	if err := db.Where("name IN ?", names).Find(&types).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load models: %w", err)
	}
	byName := make(map[string]*hostMappingModelMeta, len(types))
	for i := range types {
		ct := types[i]
		byName[ct.Name] = &hostMappingModelMeta{
			Type: ct, ByName: map[string]hostMappingAttr{}, ByID: map[model.ID]hostMappingAttr{},
			Specs: map[model.ID]cibiz.AttributeSpec{},
		}
	}
	var edges []citypemodel.CITypeInheritance
	if err := db.Where("delete_marker = 0").Find(&edges).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load inheritance: %w", err)
	}
	parents := map[model.ID][]model.ID{}
	for _, e := range edges {
		parents[e.ChildID] = append(parents[e.ChildID], e.ParentID)
	}
	needed := map[model.ID]bool{}
	var visit func(model.ID)
	visit = func(id model.ID) {
		if id == 0 || needed[id] {
			return
		}
		needed[id] = true
		for _, p := range parents[id] {
			visit(p)
		}
	}
	for _, t := range types {
		visit(t.ID)
	}
	if len(needed) == 0 {
		return byName, nil
	}
	ids := make([]model.ID, 0, len(needed))
	for id := range needed {
		ids = append(ids, id)
	}
	var allTypes []citypemodel.CIType
	if err := db.Where("id IN ?", ids).Find(&allTypes).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load inherited models: %w", err)
	}
	typeByID := make(map[model.ID]citypemodel.CIType, len(allTypes))
	for _, t := range allTypes {
		typeByID[t.ID] = t
	}
	var bindings []citypemodel.CITypeAttribute
	if err := db.Where("type_id IN ?", ids).Find(&bindings).Error; err != nil {
		return nil, fmt.Errorf("cmdb cache migration: load bindings: %w", err)
	}
	attrIDs := make([]model.ID, 0, len(bindings))
	for _, b := range bindings {
		attrIDs = append(attrIDs, b.AttrID)
	}
	attrIDs = uniqueIDs(attrIDs)
	var attrs []citypemodel.Attribute
	if len(attrIDs) > 0 {
		if err := db.Where("id IN ?", attrIDs).Find(&attrs).Error; err != nil {
			return nil, fmt.Errorf("cmdb cache migration: load attributes: %w", err)
		}
	}
	attrsByID := make(map[model.ID]citypemodel.Attribute, len(attrs))
	for _, a := range attrs {
		attrsByID[a.ID] = a
	}
	bindingsByType := map[model.ID][]citypemodel.CITypeAttribute{}
	for _, b := range bindings {
		bindingsByType[b.TypeID] = append(bindingsByType[b.TypeID], b)
	}
	for _, t := range types {
		meta := byName[t.Name]
		seenName := map[string]bool{}
		seenID := map[model.ID]bool{}
		queue := []model.ID{t.ID}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, b := range bindingsByType[id] {
				a, ok := attrsByID[b.AttrID]
				if !ok || seenID[a.ID] || seenName[a.Name] {
					continue
				}
				spec := cibiz.AttributeSpec{
					ID: a.ID, Name: a.Name, Alias: a.Alias,
					ValueType: valuemodel.ValueType(a.ValueType),
					IsList:    a.IsList, IsIndex: a.IsIndex, IsUnique: a.IsUnique,
					IsRequired: b.IsRequired, IsDynamic: a.IsDynamic, Ownership: b.Ownership,
					IsPassword: a.IsPassword, IsLink: a.IsLink, IsFile: a.IsFile, IsChoice: a.IsChoice,
				}
				entry := hostMappingAttr{Attribute: a, Binding: b, Spec: spec}
				meta.ByName[a.Name] = entry
				meta.ByID[a.ID] = entry
				meta.Specs[a.ID] = spec
				seenID[a.ID] = true
				seenName[a.Name] = true
			}
			for _, p := range parents[id] {
				if _, ok := typeByID[p]; ok {
					queue = append(queue, p)
				}
			}
		}
	}
	return byName, nil
}

func cacheMigrationValue(rows []cibiz.ValueRow, meta *hostMappingModelMeta, names ...string) string {
	if meta == nil {
		return ""
	}
	for _, name := range names {
		entry, ok := meta.ByName[name]
		if !ok {
			continue
		}
		if v := strings.TrimSpace(rowsText(rows, entry.Attribute.ID)); v != "" {
			return v
		}
	}
	return ""
}

func cacheMigrationName(rows []cibiz.ValueRow, meta *hostMappingModelMeta, names ...string) string {
	if v := cacheMigrationValue(rows, meta, names...); v != "" {
		return v
	}
	return cacheMigrationUnique(rows, meta)
}

func cacheMigrationUnique(rows []cibiz.ValueRow, meta *hostMappingModelMeta) string {
	if meta == nil {
		return ""
	}
	if v := strings.TrimSpace(rowsText(rows, meta.Type.UniqueID)); v != "" {
		return v
	}
	return ""
}
