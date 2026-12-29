package store

import (
	"context"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestCacheCatalogueUpgradesCacheModelsAndRelations(t *testing.T) {
	repo, db := aiopsFixture(t)
	ctx := context.Background()
	seedAttr(t, db, "version")
	seedAttr(t, db, "engine")
	key := seedAttr(t, db, "inventory_key")
	for _, name := range []string{"RAM", "dcim_rack", "network_device"} {
		m, err := repo.GetTypeByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if m == nil {
			mustType(t, repo, name, key.ID)
		}
	}
	if _, err := repo.EnsureAIOpsModels(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureResilienceModels(ctx, false); err != nil {
		t.Fatal(err)
	}
	// Retired baseline models (for example app_cluster in production) must not
	// block the cache overlay.
	var retired ct.CIType
	if err := db.Where("name = ?", "app_cluster").First(&retired).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&retired).Error; err != nil {
		t.Fatal(err)
	}
	legacy := map[string][3]string{
		"cache":            {"缓存", "一个具有独立服务身份的缓存资源。", "区分托管、自建及容器化部署。记录失效后的回源、降级和共享范围。"},
		"cache_mw_cluster": {"数据缓存集群", "旧平台中的一组缓存中间件成员。", "核实对外地址、键空间和管理域。映射统一缓存资源后只计算一次影响。"},
		"cache_mw_instance": {
			"数据缓存实例", "旧缓存集群中的一个运行成员。", "按实例 ID、分片和角色核对故障转移，保留旧接入来源。",
		},
	}
	for name, text := range legacy {
		if err := db.Model(&ct.CIType{}).Where("name = ?", name).UpdateColumns(map[string]any{
			"alias": text[0], "definition": text[1], "description": text[2],
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&ct.CIType{}).Where("name = ?", "cache").UpdateColumn("description", "本地自定义缓存说明").Error; err != nil {
		t.Fatal(err)
	}

	changes, err := repo.EnsureCacheModels(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Models != 0 || changes.UpdatedModels != 3 || changes.Rules != 9 || changes.Attributes != 6 {
		t.Fatalf("unexpected changes: %+v", changes)
	}
	for name, want := range map[string][3]string{
		"cache": {"缓存服务", "向应用提供独立访问能力的缓存资源，适用于单机直连、云厂商托管及内部成员不可见的缓存服务。", "本地自定义缓存说明"},
		"cache_mw_cluster": {
			"缓存集群", "由一个或多个缓存运行实例组成，通过复制、分片、选举、仲裁或故障转移机制协同提供缓存服务的逻辑资源组。",
			"按管理范围、来源和原生集群标识建档。记录引擎、分片、副本、仲裁和部署方式，通过成员关系定位实例。单机直连或成员不可见的托管服务沿用缓存服务，不重复建档。",
		},
		"cache_mw_instance": {
			"缓存实例", "具有独立运行身份、监听地址、端口、运行状态和角色的缓存运行单元，可作为主节点、副本、分片成员或其他缓存运行成员。",
			"按集群、节点或实例原生标识和运行代次识别。记录监听端口、分片、哈希槽、角色与直接运行载体；主从关系按观测窗口核实，禁止实例复制到自身。K8s 部署保留 Pod UID 与工作负载。",
		},
	} {
		m, err := repo.GetTypeByName(ctx, name)
		if err != nil || m == nil {
			t.Fatalf("model %s: %v", name, err)
		}
		if m.Alias != want[0] || m.Definition == nil || *m.Definition != want[1] || m.Description == nil || *m.Description != want[2] {
			t.Fatalf("model %s text = %q %v %v", name, m.Alias, m.Definition, m.Description)
		}
	}
	for name, alias := range map[string]string{
		"shard_count": "分片数量", "min_available_replicas": "最低可用成员数",
		"sentinel_master_name": "哨兵主组名称", "node_id": "缓存节点 ID",
		"shard_id": "分片 ID", "slot_ranges": "哈希槽范围",
	} {
		attr, err := repo.GetAttributeByName(ctx, name)
		if err != nil || attr == nil || attr.Alias != alias {
			t.Fatalf("attribute %s = %+v, %v", name, attr, err)
		}
	}
	pairs := []struct{ src, predicate, dst string }{
		{"cache_mw_instance", "REPLICATES_TO", "cache_mw_instance"},
		{"cache_mw_instance", "RUNS_ON", "container"},
		{"cache_mw_instance", "RUNS_ON", "k8s_node"},
		{"cache_mw_cluster", "DEPLOYED_TO", "platform"},
		{"service_endpoint", "ROUTES_TO", "cache_mw_instance"},
		{"application_service", "DEPENDS_ON", "cache_mw_instance"},
		{"service_instance", "DEPENDS_ON", "cache_mw_instance"},
		{"cache_mw_instance", "DEPENDS_ON", "storage_volume"},
		{"team", "MANAGES", "cache_mw_cluster"},
	}
	for _, pair := range pairs {
		src, err := repo.GetTypeByName(ctx, pair.src)
		if err != nil || src == nil {
			t.Fatalf("model %s: %v", pair.src, err)
		}
		dst, err := repo.GetTypeByName(ctx, pair.dst)
		if err != nil || dst == nil {
			t.Fatalf("model %s: %v", pair.dst, err)
		}
		rule, err := repo.TypeRelationByPair(ctx, src.ID, dst.ID)
		if err != nil || rule == nil || rule.DeletedAt != nil {
			t.Fatalf("missing rule %s %s %s: %v %v", pair.src, pair.predicate, pair.dst, rule, err)
		}
		if rule.Constraint == nil || *rule.Constraint != string(model.ConstraintMany2Many) {
			t.Fatalf("rule %s %s %s constraint = %v", pair.src, pair.predicate, pair.dst, rule.Constraint)
		}
		var rt ct.RelationType
		if err := db.First(&rt, rule.RelationTypeID).Error; err != nil || rt.Name != pair.predicate {
			t.Fatalf("rule %s %s %s predicate = %q, %v", pair.src, pair.predicate, pair.dst, rt.Name, err)
		}
	}
	again, err := repo.EnsureCacheModels(ctx, false)
	if err != nil || again.Models+again.UpdatedModels+again.Attributes+again.Bindings+again.Rules != 0 {
		t.Fatalf("non-idempotent: %+v %v", again, err)
	}
}
