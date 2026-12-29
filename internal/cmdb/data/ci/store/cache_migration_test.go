package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func seedCacheMigrationFixture(t *testing.T) *gorm.DB {
	t.Helper()
	return seedCacheMigrationFixtureWithOptions(t, true)
}

func seedCacheMigrationFixtureWithOptions(t *testing.T, orphan bool) *gorm.DB {
	t.Helper()
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeInheritance{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	type typeSeed struct {
		id, unique, show model.ID
		name             string
	}
	types := []typeSeed{
		{10, 1, 2, "db_cluster"},
		{11, 3, 4, "database"},
		{12, 5, 6, "redis"},
		{13, 7, 8, "cache"},
		{14, 9, 10, "cache_mw_cluster"},
		{15, 11, 12, "cache_mw_instance"},
		{16, 13, 14, "host"},
		{17, 15, 16, "application_service"},
		{18, 17, 18, "service_instance"},
	}
	for _, seed := range types {
		ct := citypemodel.CIType{Name: seed.name, Alias: seed.name, UniqueID: seed.unique, Enabled: true}
		ct.ID = seed.id
		show := seed.show
		ct.ShowID = &show
		if err := db.Create(&ct).Error; err != nil {
			t.Fatalf("seed type %s: %v", seed.name, err)
		}
	}
	attrs := []struct {
		id   model.ID
		name string
	}{
		{1, "cluster_uuid"}, {2, "cluster_name"}, {3, "db_uuid"}, {4, "db_name"},
		{5, "redis_uuid"}, {6, "redis_name"}, {7, "cache_code"}, {8, "cache_name"},
		{9, "cw_cluster_uuid"}, {10, "cw_cluster_name"}, {11, "cw_instance_uuid"}, {12, "cw_instance_name"},
		{13, "host_uuid"}, {14, "host_name"}, {15, "app_code"}, {16, "app_name"},
		{17, "si_uuid"}, {18, "si_name"}, {19, "cluster_type"}, {20, "engine"},
		{21, "ha_role"}, {22, "shard_scope"}, {23, "shard_id"}, {24, "slot_ranges"},
		{25, "replication_mode"}, {26, "cluster_role"}, {27, "inst_role"}, {28, "code"},
	}
	for _, a := range attrs {
		attr := citypemodel.Attribute{Name: a.name, Alias: a.name, ValueType: "2", IsUnique: false}
		attr.ID = a.id
		if err := db.Create(&attr).Error; err != nil {
			t.Fatalf("seed attribute %s: %v", a.name, err)
		}
	}
	bindings := []struct {
		typeID model.ID
		attrs  []model.ID
	}{
		{10, []model.ID{1, 2, 19}},
		{11, []model.ID{3, 4, 20, 21, 22, 23, 24, 25, 26, 27}},
		{12, []model.ID{5, 6}},
		{13, []model.ID{7, 8, 28}},
		{14, []model.ID{9, 10, 28}},
		{15, []model.ID{11, 12, 28}},
		{16, []model.ID{13, 14}},
		{17, []model.ID{15, 16}},
		{18, []model.ID{17, 18}},
	}
	for _, b := range bindings {
		for _, id := range b.attrs {
			required := b.typeID >= 13 && id == 28
			if err := db.Create(&citypemodel.CITypeAttribute{TypeID: b.typeID, AttrID: id, DefaultShow: true, IsRequired: required}).Error; err != nil {
				t.Fatalf("bind %d/%d: %v", b.typeID, id, err)
			}
		}
	}
	cis := []struct {
		id, typeID model.ID
	}{
		{1001, 10}, {1002, 10}, {1003, 10}, {1004, 10},
		{2001, 11}, {2002, 11}, {2003, 11}, {2004, 11}, {2006, 11}, {2008, 11},
		{3001, 12},
		{4001, 16}, {5001, 17}, {6001, 18},
	}
	for _, ci := range cis {
		row := cimodel.CI{TypeID: ci.typeID, PropsJSON: "{}"}
		row.ID = ci.id
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed ci %d: %v", ci.id, err)
		}
	}
	if orphan {
		row := cimodel.CI{TypeID: 11, PropsJSON: "{}"}
		row.ID = 2007
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed orphan ci: %v", err)
		}
	}
	values := []struct {
		ci, attr model.ID
		text     string
	}{
		{1001, 1, "cluster-sentinel"}, {1001, 2, "redis-sentinel"}, {1001, 19, "red-sentinel"},
		{1002, 1, "cluster-redis"}, {1002, 2, "redis-cluster"}, {1002, 19, "red-cluster"},
		{1003, 1, "cluster-standalone"}, {1003, 2, "single-redis"}, {1003, 19, "red-standalone"},
		{1004, 1, "cluster-mysql"}, {1004, 2, "mysql-cluster"}, {1004, 19, "mysql"},
		{2008, 3, "db-2008"}, {2008, 4, "mysql-1"}, {2008, 20, "mysql"},
		{2001, 3, "db-2001"}, {2001, 4, "sentinel-primary"}, {2001, 20, "redis"}, {2001, 21, "primary"}, {2001, 25, "async"},
		{2002, 3, "db-2002"}, {2002, 4, "sentinel-replica"}, {2002, 20, "redis"}, {2002, 21, "secondary"}, {2002, 25, "async"},
		{2003, 3, "db-2003"}, {2003, 4, "cluster-shard-a"}, {2003, 20, "redis"}, {2003, 26, "shard"}, {2003, 25, "async"},
		{2004, 3, "db-2004"}, {2004, 4, "cluster-replica"}, {2004, 20, "redis"}, {2004, 21, "secondary"}, {2004, 22, "slot-0"}, {2004, 25, "async"},
		{2006, 3, "db-2006"}, {2006, 4, "standalone-redis"}, {2006, 20, "redis"}, {2006, 21, "standalone"},
		{3001, 5, "db-2001"}, {3001, 6, "legacy-redis"},
		{4001, 13, "host-1"}, {4001, 14, "host-1"},
		{5001, 15, "app-1"}, {5001, 16, "order-api"},
		{6001, 17, "si-1"}, {6001, 18, "order-api-1"},
	}
	for _, v := range values {
		row := value.ValueIndexText{CIID: v.ci, AttrID: v.attr, Value: v.text}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed value %v: %v", v, err)
		}
	}
	if orphan {
		for _, v := range []struct {
			ci, attr model.ID
			text     string
		}{{2007, 3, "db-2007"}, {2007, 4, "orphan-redis"}, {2007, 20, "redis"}} {
			if err := db.Create(&value.ValueIndexText{CIID: v.ci, AttrID: v.attr, Value: v.text}).Error; err != nil {
				t.Fatalf("seed orphan value: %v", err)
			}
		}
	}
	rts := map[string]model.ID{}
	for _, name := range []string{"CONTAINS", "HAS_MEMBER", "RUNS_ON", "DEPENDS_ON", "ROUTES_TO"} {
		rt := citypemodel.RelationType{Name: name}
		if err := db.Create(&rt).Error; err != nil {
			t.Fatalf("seed relation type %s: %v", name, err)
		}
		rts[name] = rt.ID
	}
	for _, rule := range []struct {
		parent, child model.ID
		relation      string
	}{
		{14, 15, "HAS_MEMBER"},
		{15, 16, "RUNS_ON"},
		{17, 14, "DEPENDS_ON"},
		{18, 15, "DEPENDS_ON"},
		{18, 14, "DEPENDS_ON"},
	} {
		constraint := "2"
		row := citypemodel.CITypeRelation{ParentID: rule.parent, ChildID: rule.child, RelationTypeID: rts[rule.relation], Constraint: &constraint}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed rule %d->%d: %v", rule.parent, rule.child, err)
		}
	}
	relations := []cimodel.Relation{
		{FirstCIID: 1001, SecondCIID: 2001, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
		{FirstCIID: 1001, SecondCIID: 2002, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
		{FirstCIID: 1002, SecondCIID: 2003, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
		{FirstCIID: 1002, SecondCIID: 2004, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
		{FirstCIID: 1003, SecondCIID: 2006, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
		{FirstCIID: 2001, SecondCIID: 4001, RelationTypeID: rts["RUNS_ON"], EvidenceSource: "manual"},
		{FirstCIID: 5001, SecondCIID: 1001, RelationTypeID: rts["DEPENDS_ON"], EvidenceSource: "inference"},
		{FirstCIID: 6001, SecondCIID: 2003, RelationTypeID: rts["DEPENDS_ON"], EvidenceSource: "inference"},
		{FirstCIID: 1004, SecondCIID: 2008, RelationTypeID: rts["CONTAINS"], EvidenceSource: "manual"},
	}
	for i := range relations {
		if err := db.Create(&relations[i]).Error; err != nil {
			t.Fatalf("seed relation %d: %v", i, err)
		}
	}
	return db
}

func TestPlanCacheMigrationReportsRedisInventoryAndRemap(t *testing.T) {
	db := seedCacheMigrationFixture(t)
	ctx := context.Background()
	plan, err := PlanCacheMigration(ctx, db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !plan.RedisModelPresent || plan.RedisInstances != 1 || len(plan.DuplicateUUIDs) != 1 {
		t.Fatalf("legacy redis summary = %+v", plan)
	}
	if plan.DuplicateUUIDs[0].UUID != "db-2001" || plan.DuplicateUUIDs[0].DatabaseCIID != 2001 || plan.DuplicateUUIDs[0].RedisCIID != 3001 {
		t.Fatalf("duplicate = %+v", plan.DuplicateUUIDs)
	}
	if len(plan.MissingTargets) != 0 || len(plan.MissingSources) != 0 {
		t.Fatalf("unexpected missing sets: %+v %+v", plan.MissingSources, plan.MissingTargets)
	}
	if plan.Summary.RedisGroups != 3 || plan.Summary.DatabaseInstances != 6 {
		t.Fatalf("summary = %+v", plan.Summary)
	}
	groups := map[model.ID]CacheMigrationGroup{}
	for _, g := range plan.Groups {
		groups[g.CIID] = g
	}
	if got := groups[1001]; got.ClusterType != "red-sentinel" || got.RecommendedModel != "cache_mw_cluster" || len(got.MemberCIIDs) != 2 || len(got.Review) == 0 {
		t.Fatalf("sentinel group = %+v", got)
	}
	if got := groups[1002]; got.ClusterType != "red-cluster" || got.RecommendedModel != "cache_mw_cluster" || len(got.MemberCIIDs) != 2 {
		t.Fatalf("cluster group = %+v", got)
	}
	if got := groups[1003]; got.RecommendedModel != "cache" || len(got.Review) == 0 {
		t.Fatalf("standalone group = %+v", got)
	}
	instances := map[model.ID]CacheMigrationInstance{}
	for _, in := range plan.Instances {
		instances[in.CIID] = in
	}
	if got := instances[2001]; got.RecommendedModel != "cache_mw_instance" || got.GroupCIID != 1001 || got.HaRole != "primary" {
		t.Fatalf("sentinel primary = %+v", got)
	}
	if got := instances[2003]; got.RecommendedModel != "cache_mw_instance" || len(got.Review) == 0 {
		t.Fatalf("shard instance = %+v", got)
	}
	if got := instances[2006]; got.RecommendedModel != "cache" || got.GroupCIID != 1003 {
		t.Fatalf("standalone instance = %+v", got)
	}
	if got := instances[2007]; got.RecommendedModel != "cache" || len(got.Review) == 0 {
		t.Fatalf("orphan instance = %+v", got)
	}
	if plan.Summary.InferredDependencies != 2 || len(plan.InferredDependencies) != 2 {
		t.Fatalf("inferred = %+v", plan.InferredDependencies)
	}
	if len(plan.Relations) != 8 {
		t.Fatalf("relations = %d, want 8 Redis relations: %+v", len(plan.Relations), plan.Relations)
	}
	rels := map[model.ID]CacheMigrationRelation{}
	for _, r := range plan.Relations {
		rels[r.RelationID] = r
	}
	// R1: sentinel group contains primary -> cache_mw_cluster contains cache_mw_instance.
	if got := rels[1]; got.Action != "remap" || got.TargetFirstModel != "cache_mw_cluster" || got.TargetSecondModel != "cache_mw_instance" {
		t.Fatalf("contains relation = %+v", got)
	}
	// R6: database RUNS_ON host -> cache_mw_instance RUNS_ON host.
	if got := rels[6]; got.Action != "remap" || got.TargetFirstModel != "cache_mw_instance" || got.TargetSecondModel != "host" {
		t.Fatalf("runs_on relation = %+v", got)
	}
	// R7: inferred app dependency stays in review.
	if got := rels[7]; got.Action != "review" || !got.Inferred || got.TargetSecondModel != "cache_mw_cluster" {
		t.Fatalf("inferred relation = %+v", got)
	}
	// R5: standalone group membership is not a cluster membership.
	if got := rels[5]; got.Action != "review" {
		t.Fatalf("standalone membership = %+v", got)
	}
	// Plan is read-only.
	if got := countCIs(t, db, 10); got != 4 {
		t.Fatalf("planner mutated CIs: %d", got)
	}
}

func TestApplyCacheMigrationCreatesTargetsMappingsAndRelations(t *testing.T) {
	db := seedCacheMigrationFixture(t)
	ctx := context.Background()
	dry, err := ApplyCacheMigration(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.CreatedCacheClusters != 2 || dry.CreatedCacheInstances != 4 || dry.CreatedCacheServices != 2 ||
		dry.MappingsCreated != 9 || dry.RelationsCreated != 7 || dry.RelationsSkipped != 1 {
		t.Fatalf("dry run report = %+v", dry)
	}
	if got := countCIs(t, db, 13); got != 0 {
		t.Fatalf("dry run created cache CIs: %d", got)
	}
	report, err := ApplyCacheMigration(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.CreatedCacheClusters != 2 || report.CreatedCacheInstances != 4 || report.CreatedCacheServices != 2 ||
		report.MappingsCreated != 9 || report.RelationsCreated != 7 || report.RelationsSkipped != 1 {
		t.Fatalf("apply report = %+v", report)
	}
	if countCIs(t, db, 13) != 2 || countCIs(t, db, 14) != 2 || countCIs(t, db, 15) != 4 {
		t.Fatalf("target counts = cache %d cluster %d instance %d", countCIs(t, db, 13), countCIs(t, db, 14), countCIs(t, db, 15))
	}
	var mappings []cimodel.LayerMapping
	if err := db.Where("batch = ?", cacheMigrationBatch).Order("id").Find(&mappings).Error; err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 9 {
		t.Fatalf("mappings = %d", len(mappings))
	}
	bySource := map[model.ID]model.ID{}
	for _, m := range mappings {
		bySource[m.SourceCIID] = m.TargetCIID
	}
	var clusterTarget, instanceTarget, cacheTarget model.ID
	if err := db.First(&cimodel.CI{}, bySource[1001]).Error; err == nil {
		clusterTarget = bySource[1001]
	}
	instanceTarget = bySource[2001]
	cacheTarget = bySource[2006]
	if bySource[1003] != cacheTarget || bySource[2007] == cacheTarget {
		t.Fatalf("standalone mappings = %+v", bySource)
	}
	// Target unique values and display names follow the source CI.
	var unique citypemodel.Attribute
	if err := db.Where("id = ?", 9).First(&unique).Error; err != nil {
		t.Fatal(err)
	}
	if got := cacheMigrationTextValue(t, db, clusterTarget, 9); got != "cluster-sentinel" {
		t.Fatalf("cluster target unique = %q", got)
	}
	if got := cacheMigrationTextValue(t, db, clusterTarget, 10); got != "redis-sentinel" {
		t.Fatalf("cluster target name = %q", got)
	}
	if got := cacheMigrationTextValue(t, db, instanceTarget, 11); got != "db-2001" {
		t.Fatalf("instance target unique = %q", got)
	}
	if got := cacheMigrationTextValue(t, db, cacheTarget, 7); got != "db-2006" {
		t.Fatalf("cache target unique = %q", got)
	}
	if got := cacheMigrationTextValue(t, db, cacheTarget, 8); got != "standalone-redis" {
		t.Fatalf("cache target name = %q", got)
	}
	// Target relations exist for cluster cluster->instance, runs-on and dependencies.
	var relations []cimodel.Relation
	if err := db.Order("id").Find(&relations).Error; err != nil {
		t.Fatal(err)
	}
	if len(relations) != 9+7 {
		t.Fatalf("relations = %d, want 16 (9 source + 7 mirrored)", len(relations))
	}
	// Second run is idempotent.
	again, err := ApplyCacheMigration(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.CreatedCacheClusters != 0 || again.CreatedCacheInstances != 0 || again.CreatedCacheServices != 0 ||
		again.MappingsCreated != 0 || again.RelationsCreated != 0 || again.RelationsExisting != 7 || again.ExistingTargets != 8 {
		t.Fatalf("second report = %+v", again)
	}
}

func cacheMigrationTextValue(t *testing.T, db *gorm.DB, ciID, attrID model.ID) string {
	t.Helper()
	rows, err := (&Repo{db: db}).ValueRowsForCIs(context.Background(), []model.ID{ciID})
	if err != nil {
		t.Fatal(err)
	}
	value := rowsText(rows[ciID], attrID)
	if value == "" {
		t.Fatalf("value ci=%d attr=%d missing in %+v", ciID, attrID, rows[ciID])
	}
	return value
}

func TestPromoteStandaloneCacheToClusters(t *testing.T) {
	db := seedCacheMigrationFixtureWithOptions(t, false)
	ctx := context.Background()
	var depType citypemodel.RelationType
	if err := db.Where("name = ?", "DEPENDS_ON").First(&depType).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&cimodel.Relation{
		FirstCIID: 6001, SecondCIID: 1003, RelationTypeID: depType.ID, EvidenceSource: "manual",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyCacheMigration(ctx, db, false); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if countCIs(t, db, 13) != 1 || countCIs(t, db, 14) != 2 || countCIs(t, db, 15) != 4 {
		t.Fatalf("before promote counts: cache %d cluster %d instance %d", countCIs(t, db, 13), countCIs(t, db, 14), countCIs(t, db, 15))
	}
	var oldCache model.ID
	if err := db.Model(&cimodel.LayerMapping{}).Where("batch = ? AND target_model = ?", cacheMigrationBatch, "cache").
		Select("target_ci_id").Scan(&oldCache).Error; err != nil || oldCache == 0 {
		t.Fatalf("old cache target = %d, %v", oldCache, err)
	}
	dry, err := PromoteStandaloneCacheToClusters(ctx, db, true)
	if err != nil {
		t.Fatalf("promote dry: %v", err)
	}
	if dry.CachesPromoted != 1 || dry.CreatedClusters != 1 || dry.CreatedInstances != 1 ||
		dry.MappingsCreated != 2 || dry.MappingsRemoved != 2 || dry.RelationsCreated != 2 || dry.RelationsRemoved != 0 {
		t.Fatalf("promote dry report = %+v", dry)
	}
	if countCIs(t, db, 13) != 1 {
		t.Fatal("dry run removed cache CI")
	}
	report, err := PromoteStandaloneCacheToClusters(ctx, db, false)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if report.CachesPromoted != 1 || report.CreatedClusters != 1 || report.CreatedInstances != 1 ||
		report.MappingsCreated != 2 || report.MappingsRemoved != 2 || report.RelationsCreated != 2 || report.RelationsRemoved != 0 {
		t.Fatalf("promote report = %+v", report)
	}
	if countCIs(t, db, 13) != 0 || countCIs(t, db, 14) != 3 || countCIs(t, db, 15) != 5 {
		t.Fatalf("after promote counts: cache %d cluster %d instance %d", countCIs(t, db, 13), countCIs(t, db, 14), countCIs(t, db, 15))
	}
	var mappings []cimodel.LayerMapping
	if err := db.Where("batch = ?", cacheMigrationBatch).Find(&mappings).Error; err != nil {
		t.Fatal(err)
	}
	models := map[model.ID]string{}
	for _, m := range mappings {
		models[m.SourceCIID] = m.TargetModel
	}
	if models[1003] != "cache_mw_cluster" || models[2006] != "cache_mw_instance" {
		t.Fatalf("promoted mapping models = %+v", models)
	}
	var relations []cimodel.Relation
	if err := db.Order("id").Find(&relations).Error; err != nil {
		t.Fatal(err)
	}
	clusterID := model.ID(0)
	for _, m := range mappings {
		if m.SourceCIID == 1003 {
			clusterID = m.TargetCIID
		}
	}
	if clusterID == 0 {
		t.Fatal("missing promoted cluster mapping")
	}
	foundMember, foundDep := false, false
	for _, rel := range relations {
		if rel.FirstCIID == clusterID && rel.SecondCIID == mappings[0].TargetCIID {
			_ = rel
		}
		if rel.FirstCIID == clusterID || rel.SecondCIID == clusterID {
			foundMember = true
		}
		if rel.FirstCIID == 6001 && rel.SecondCIID == clusterID {
			foundDep = true
		}
	}
	if !foundMember || !foundDep {
		t.Fatalf("promoted relations missing member=%v dep=%v: %+v", foundMember, foundDep, relations)
	}
	again, err := PromoteStandaloneCacheToClusters(ctx, db, false)
	if err != nil || again.CachesPromoted != 0 || again.RelationsCreated != 0 {
		t.Fatalf("second promote = %+v, %v", again, err)
	}
	// Re-running the base cache migration must respect promoted mappings and
	// must not recreate cache services.
	reapply, err := ApplyCacheMigration(ctx, db, true)
	if err != nil {
		t.Fatalf("apply after promote: %v", err)
	}
	if reapply.CreatedCacheServices != 0 || reapply.CreatedCacheClusters != 0 || reapply.CreatedCacheInstances != 0 || reapply.RelationsSkipped != 0 {
		t.Fatalf("apply after promote: %+v", reapply)
	}
}

func TestDeleteCacheLegacyAfterMigration(t *testing.T) {
	db := seedCacheMigrationFixtureWithOptions(t, false)
	ctx := context.Background()
	if _, err := ApplyCacheMigration(ctx, db, false); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := DeleteCacheLegacy(ctx, db, true); err == nil {
		t.Fatal("expected pending cache mapping guard")
	}
	if _, err := PromoteStandaloneCacheToClusters(ctx, db, false); err != nil {
		t.Fatalf("promote: %v", err)
	}
	dry, err := DeleteCacheLegacy(ctx, db, true)
	if err != nil {
		t.Fatalf("delete dry: %v", err)
	}
	if dry.LegacyClusters != 3 || dry.LegacyInstances != 5 || dry.RelationsRemoved != 8 || dry.MappingsKept != 8 {
		t.Fatalf("dry delete report = %+v", dry)
	}
	if countCIs(t, db, 10) != 4 {
		t.Fatal("dry run deleted source CIs")
	}
	report, err := DeleteCacheLegacy(ctx, db, false)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if report.LegacyClusters != 3 || report.LegacyInstances != 5 || report.RelationsRemoved != 8 || report.MappingsKept != 8 {
		t.Fatalf("delete report = %+v", report)
	}
	if countCIs(t, db, 10) != 1 || countCIs(t, db, 11) != 1 {
		t.Fatalf("source counts = db_cluster %d database %d", countCIs(t, db, 10), countCIs(t, db, 11))
	}
	if countCIs(t, db, 13) != 0 || countCIs(t, db, 14) != 3 || countCIs(t, db, 15) != 5 {
		t.Fatalf("target counts = cache %d cluster %d instance %d", countCIs(t, db, 13), countCIs(t, db, 14), countCIs(t, db, 15))
	}
	var relations []cimodel.Relation
	if err := db.Find(&relations).Error; err != nil {
		t.Fatal(err)
	}
	if len(relations) != 9 {
		t.Fatalf("relations after delete = %d, want 9 (1 non-redis source + 8 target)", len(relations))
	}
	again, err := DeleteCacheLegacy(ctx, db, false)
	if err != nil || again.LegacyClusters != 0 || again.LegacyInstances != 0 || again.RelationsRemoved != 0 {
		t.Fatalf("second delete = %+v, %v", again, err)
	}
}
