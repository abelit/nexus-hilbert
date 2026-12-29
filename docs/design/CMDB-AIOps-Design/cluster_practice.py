"""Offline HA reference compiler. Inputs are metadata, aggregate counts and synthetic fixtures only."""

import argparse
import json
import sys
from collections import Counter, defaultdict
from datetime import datetime
from pathlib import Path

from best_practice import KINDS, encode, read, require

BASE = Path(__file__).resolve().parent
STEM = BASE.parent / "aiops-model-altas-cluster-best-practice"
JSON = STEM.with_suffix(".json")
HTML = STEM.with_suffix(".html")
CACHE = BASE.parents[2] / "internal/cmdb/biz/citype/aiops_cache.json"
# A single read-only snapshot. The result contains no CI identifiers, tenant keys or raw CI values.
SQL = """SET SESSION time_zone='+00:00';
SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ;
START TRANSACTION WITH CONSISTENT SNAPSHOT, READ ONLY;
SET @cutoff=UTC_TIMESTAMP(3);
SELECT 'T', @cutoff;
SELECT 'L',code,name FROM c_ci_type_layers WHERE delete_marker=0 ORDER BY `order`,id;
SELECT 'M',t.name,t.id,HEX(t.alias),IFNULL(t.layer,''),k.name,HEX(t.definition),HEX(t.description),t.enabled,
 IFNULL((SELECT p.name FROM c_ci_type_inheritance h JOIN c_ci_types p ON p.id=h.parent_id
  WHERE h.child_id=t.id AND h.delete_marker=0 AND p.delete_marker=0 LIMIT 1),''),
 (SELECT COUNT(*) FROM c_cis i WHERE i.type_id=t.id AND i.delete_marker=0 AND i.deleted_at IS NULL)
FROM c_ci_types t JOIN c_attributes k ON k.id=t.unique_id
WHERE t.delete_marker=0 AND t.deleted_at IS NULL ORDER BY t.id;
SELECT 'F',t.name,a.name,a.id,HEX(IFNULL(a.alias,'')),a.value_type,b.ownership,b.is_required,
 a.is_choice,a.is_list,a.is_reference,IFNULL(x.name,''),a.is_password,a.is_computed,a.is_unique,
 a.is_index,b.default_show
FROM c_ci_type_attributes b JOIN c_ci_types t ON t.id=b.type_id JOIN c_attributes a ON a.id=b.attr_id
LEFT JOIN c_ci_types x ON x.id=a.reference_type_id
WHERE t.delete_marker=0 AND b.delete_marker=0 AND a.delete_marker=0 ORDER BY t.id,b.id;
SELECT DISTINCT 'Q',a.name,HEX(q.value)
FROM c_choice_texts q JOIN c_attributes a ON a.id=q.attr_id
WHERE q.delete_marker=0 AND a.delete_marker=0 AND a.is_choice=1
 AND a.name IN ('environment','cluster_role','db_type','run_mode','database_role','engine',
 'lifecycle_status','cluster_type','runtime_type','host_kind','tenancy','hypervisor_type','platform_type',
 'workload_kind','inst_role','lb_role','cluster_mode','comp_type')
ORDER BY a.name,HEX(q.value);
SELECT 'D',r.id,p.name,v.name,c.name,v.id,r.`constraint`,v.propagates_default,v.direction,v.weight_default
FROM c_ci_type_relations r JOIN c_ci_types p ON p.id=r.parent_id JOIN c_ci_types c ON r.child_id=c.id
JOIN c_relation_types v ON v.id=r.relation_type_id
WHERE p.delete_marker=0 AND c.delete_marker=0 AND v.deleted_at IS NULL AND r.deleted_at IS NULL
 AND r.delete_marker=0 AND v.deprecated=0 ORDER BY r.id;
WITH edges AS (
 SELECT a.type_id s,b.type_id d,v.name rel,r.evidence_source src,
 JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(r.props_json),r.props_json,'{}'),'$.synthetic')) synthetic
 FROM c_ci_relations r JOIN c_cis a ON a.id=r.first_ci_id AND a.tenant_id=r.tenant_id AND a.delete_marker=0
 JOIN c_cis b ON b.id=r.second_ci_id AND b.tenant_id=r.tenant_id AND b.delete_marker=0
 JOIN c_relation_types v ON v.id=r.relation_type_id AND v.deprecated=0 AND v.deleted_at IS NULL
 WHERE r.delete_marker=0 AND r.deleted_at IS NULL AND (r.valid_from IS NULL OR r.valid_from<=@cutoff)
 AND (r.valid_to IS NULL OR r.valid_to>@cutoff) AND (r.observed_at IS NULL OR r.observed_at<=@cutoff)
)
SELECT 'E',a.name,e.rel,b.name,COUNT(*),SUM(IF(e.synthetic='true',1,0)),SUM(IF(e.src='inference',1,0))
FROM edges e JOIN c_ci_types a ON a.id=e.s JOIN c_ci_types b ON b.id=e.d
WHERE a.delete_marker=0 AND b.delete_marker=0 GROUP BY a.name,e.rel,b.name ORDER BY a.name,e.rel,b.name;
WITH vals AS (
 SELECT ci_id,attr_id,CONVERT(value USING utf8mb4) COLLATE utf8mb4_general_ci v FROM c_value_index_texts WHERE delete_marker=0
 UNION ALL SELECT ci_id,attr_id,CONVERT(value USING utf8mb4) COLLATE utf8mb4_general_ci FROM c_value_texts WHERE delete_marker=0
 UNION ALL SELECT ci_id,attr_id,CAST(value AS CHAR CHARACTER SET utf8mb4) COLLATE utf8mb4_general_ci FROM c_value_index_datetime WHERE delete_marker=0
), ci AS (
 SELECT i.tenant_id tenant,i.id,t.name, MAX(IF(a.name='cluster_type',v.v,NULL)) ct,
 MAX(IF(a.name='db_type',v.v,NULL)) dt,MAX(IF(a.name='cluster_role',v.v,NULL)) cr,
 MAX(IF(a.name='ha_role',NULLIF(v.v,''),NULL)) ha,MAX(IF(a.name='role_epoch',NULLIF(v.v,''),NULL)) ep,
 MAX(IF(a.name='role_observed_at',NULLIF(v.v,''),NULL)) ot,
 MAX(IF(a.name IN ('shard_id','shard_scope'),NULLIF(v.v,''),NULL)) sh,
 MAX(IF(a.name='slot_ranges',NULLIF(v.v,''),NULL)) slots,MAX(IF(a.name='quorum_policy',NULLIF(v.v,''),NULL)) qp
 FROM c_cis i JOIN c_ci_types t ON i.type_id=t.id LEFT JOIN vals v ON v.ci_id=i.id
 LEFT JOIN c_attributes a ON a.id=v.attr_id AND a.delete_marker=0
 WHERE t.name IN ('database','db_cluster','cache_mw_cluster','cache_mw_instance') AND i.delete_marker=0 AND t.delete_marker=0
 GROUP BY i.tenant_id,i.id,t.name
), members AS (
 SELECT e.tenant_id tenant,e.first_ci_id a,e.second_ci_id b,v.name rel
 FROM c_ci_relations e JOIN c_relation_types v ON v.id=e.relation_type_id
 WHERE e.delete_marker=0 AND e.deleted_at IS NULL AND v.deprecated=0 AND v.deleted_at IS NULL
 AND (e.valid_from IS NULL OR e.valid_from<=@cutoff) AND (e.valid_to IS NULL OR e.valid_to>@cutoff)
 AND (e.observed_at IS NULL OR e.observed_at<=@cutoff) AND v.name IN ('HAS_MEMBER','CONTAINS')
), profiles AS (
 SELECT g.id,CASE WHEN g.dt='tidb' THEN 'tidb' WHEN g.dt='mysql' AND g.ct LIKE 'ora-%' THEN 'mysql_oracle_mismatch'
 ELSE g.ct END arch,COUNT(DISTINCT i.id) n,COUNT(DISTINCT IF(COALESCE(i.ha,i.cr)='primary',i.id,NULL)) prim,
 COUNT(DISTINCT IF(i.ha='shard',i.id,NULL)) mislabeled,COUNT(DISTINCT i.ep,i.id) epoch_count,
 COUNT(DISTINCT i.ot,i.id) observed_count, COUNT(DISTINCT i.sh,i.id) shard_count,COUNT(DISTINCT i.slots,i.id) slot_count,
 MAX(g.qp IS NOT NULL) quorum_seen
 FROM ci g LEFT JOIN members m ON g.id=m.a AND g.tenant=m.tenant
 LEFT JOIN ci i ON m.b=i.id AND i.tenant=m.tenant AND ((g.name='db_cluster' AND i.name='database' AND m.rel='CONTAINS')
 OR (g.name='cache_mw_cluster' AND i.name='cache_mw_instance' AND m.rel='HAS_MEMBER'))
 WHERE g.name IN ('db_cluster','cache_mw_cluster') AND
 (g.ct IN ('ora-rac','mys-cluster','mys-group-replication','red-cluster','red-sentinel','ora-dataguard')
 OR g.dt='tidb' OR (g.dt='mysql' AND g.ct LIKE 'ora-%'))
 GROUP BY g.id,g.ct,g.dt
)
SELECT 'P',arch,n,prim,mislabeled,epoch_count,observed_count,shard_count,slot_count,quorum_seen,COUNT(*)
FROM profiles GROUP BY arch,n,prim,mislabeled,epoch_count,observed_count,shard_count,slot_count,quorum_seen ORDER BY arch,n,prim;
COMMIT;"""


def decode(x):
    return bytes.fromhex(x).decode("utf-8")


def collect(lines):
    rows = defaultdict(list)
    for line in lines:
        tag, *args = line.rstrip("\n").split("\t")
        rows[tag].append(args)
    require(set(rows) == set("TLMFQDEP") and len(rows["T"]) == 1, "需要完整的单次只读查询结果")
    models, attributes, relations = {}, {}, {}
    for name, mid, title, layer, key, definition, desc, enabled, parent, count in rows["M"]:
        models[name] = dict(
            id=int(mid),
            name=decode(title),
            layer=layer,
            key=key,
            parent=parent or None,
            definition=decode(definition),
            description=decode(desc),
            enabled=enabled == "1",
            count=int(count),
            bindings={},
            required=[],
            default_show=[],
        )
    for (
        model,
        key,
        aid,
        label,
        kind,
        owner,
        required,
        choice,
        multi,
        ref,
        target,
        secret,
        computed,
        unique,
        index,
        show,
    ) in rows["F"]:
        flags = [
            s
            for s, v in zip(
                ("choice", "list", "reference", "password", "computed", "unique", "index"),
                (choice, multi, ref, secret, computed, unique, index),
            )
            if v == "1"
        ]
        info = dict(id=int(aid), label=decode(label) or key, type=KINDS[int(kind)], flags=flags)
        if target:
            info["reference"] = target
        require(attributes.setdefault(key, info) == info, key)
        m = models[model]
        require(key not in m["bindings"], (model, key))
        m["bindings"][key] = owner
        if required == "1":
            m["required"].append(key)
        if show == "1":
            m["default_show"].append(key)
    for key, val in rows["Q"]:
        if key in attributes:
            attributes[key].setdefault("choices", []).append(decode(val))
    for rid, a, p, b, pid, card, prop, direction, weight in rows["D"]:
        require(rid not in relations and a in models and b in models, rid)
        relations[rid] = dict(
            src=a,
            predicate=p,
            dst=b,
            predicate_id=int(pid),
            constraint=["1:N", "1:1", "M:N"][int(card)],
            propagates=prop == "1",
            direction=direction,
            weight=float(weight),
        )
    profiles = []
    for name, *nums in rows["P"]:
        profiles.append(
            dict(
                architecture=name,
                **dict(
                    zip(
                        (
                            "members",
                            "primary_labels",
                            "shard_as_role",
                            "epoch",
                            "role_time",
                            "shard",
                            "slots",
                            "quorum",
                            "groups",
                        ),
                        map(int, nums),
                        strict=True,
                    )
                )
            )
        )
    return dict(
        utc=rows["T"][0][0].replace(" ", "T") + "Z",
        layers=dict(rows["L"]),
        models=models,
        attributes=attributes,
        relations=relations,
        profiles=profiles,
        counts=[
            dict(src=a, predicate=p, dst=b, active=int(t), synthetic=int(s), inferred=int(i))
            for a, p, b, t, s, i in rows["E"]
        ],
    )


def triple(r):
    return r["src"], r["predicate"], r["dst"]


def effective(models, code, seen=()):
    require(code not in seen, "继承环")
    m = models[code]
    fields, required = effective(models, m["parent"], (*seen, code)) if m["parent"] else ({}, set())
    return {**fields, **m["bindings"]}, required.union(m["required"])


CACHE_NOTES = [
    "源到副本。校验同分片、任期和有效期，禁止实例自连。",
    "仅独立容器，核对原生 ID 和代次。",
    "核对 Pod UID 与调度节点。",
    "云平台可见边界，隐藏宿主不推断。",
    "按读写操作与权重确认实际路由。",
    "已核实的固定直连，避免与集群重复计数。",
    "副本访问需独立运行证据。",
    "仅有持久化挂载证据时建立。",
    "用于升级通知，不能传播数据面故障。",
]


def reconcile(site):
    old = read("../aiops-model-altas-best-practice.json")
    models = site["models"]
    base = {triple(r): k for k, r in old["rules"].items() if r["channel"] != "投影"}
    cache = json.loads(CACHE.read_text(encoding="utf-8"))
    for r in cache["rules"]:
        base[triple(r)] = r["id"]
    for k in ("R035", "R036"):
        r = old["rules"][k]
        base[r["src"], r["predicate"], "k8s_cluster"] = k
    counts = {triple(r): r for r in site["counts"]}
    rules, pairs = {}, {}
    for rid, live in site["relations"].items():
        a, p, b = triple(live)
        key = base.get((a, p, b), "#" + rid)
        require(key not in rules and (a, b) not in pairs, (key, a, b))
        pairs[a, b] = key
        old_rule = old["rules"].get(key, {})
        note = old_rule.get("condition", "现场实体规则，需按来源及有效期复核。")
        if key == "R005":
            note = "业务服务与应用服务的核实归属。现场推断仅作线索，按本次统计和责任方确认。"
        elif key == "R047":
            note = "虚机归属虚拟化、HCI 或私有云，云主机归属公有云或私有云。普通物理机经集群关联，裸金属云资源须有厂商身份。"
        elif key == "R062":
            note = "以当前服务实例访问证据和有效时间核实数据库集群，多库按操作分开。历史来源仅供对照。"
        elif key in ("R035", "R036"):
            note = "工作负载或节点归属 k8s_cluster，按集群 UID 及资源 UID 绑定。"
        elif key.startswith("R") and int(key[1:]) >= 193:
            note = CACHE_NOTES[int(key[1:]) - 193]
        elif key in ("R092", "R166", "R093"):
            note = {
                "R092": "当前缓存集群到成员，角色和分片分开。只登记有成员清单的自管或可见托管节点。",
                "R166": "服务稳定依赖缓存集群，直连与集群按访问范围消重。",
                "R093": "自管缓存成员直接运行于主机，与容器和节点互斥。",
            }[key]
        fact = counts.get((a, p, b), {})
        cardinality = old_rule.get("cardinality", "N:1" if key in ("R194", "R195", "R196") else live["constraint"])
        rules[key] = dict(
            **live,
            id=int(rid),
            channel="实体",
            cardinality=cardinality,
            condition=note,
            active=fact.get("active", 0),
            synthetic=fact.get("synthetic", 0),
            inferred=fact.get("inferred", 0)
        )
    require(set(counts) <= {triple(r) for r in rules.values()}, "未匹配实体规则")
    require(all(rules[r["id"]]["constraint"] == r["cardinality"] for r in cache["rules"]), "缓存表约束漂移")
    for k, r in old["rules"].items():
        if r["channel"] == "投影" and {r["src"], r["dst"]} <= models.keys():
            rules[k] = {f: r[f] for f in ("src", "predicate", "dst", "cardinality", "condition", "channel")}
    rules["R039"].update(src="k8s_cluster", condition="按当前集群 UID 与命名空间 UID 查询，不落实体边。")
    rules["R151"]["condition"] = "通用技术集群监控。Kubernetes 使用独立监控投影。"
    changes = dict(
        previous_utc=old["site"]["utc"],
        removed_models=sorted(old["models"].keys() - models.keys()),
        removed_rule_keys=sorted(old["rules"].keys() - rules.keys()),
        replaced={k: dict(previous=old["rules"][k]["id"], current=rules[k]["id"]) for k in ("R035", "R036")},
        new_rule_keys=sorted(rules.keys() - old["rules"].keys()),
        policy="现场实体三元组优先。R 为文档键，# 为环境 ID。历史差异仅追溯，禁止重放、自动合并或删除。",
    )
    return rules, changes


NEW = {
    "cluster_component": (
        "集群组件实例",
        "component_code",
        "P0",
        "具有独立运行身份和生命周期的控制、存储、代理或管理进程。",
        "用于 PD、TiKV、NDB 数据节点、ASM、Sentinel 等。已有 database、cache_mw_instance 或 mq_broker 可准确表示时不再建副本。",
        "component_code name source_system scope_ref native_id node_id component_type component_role version runtime_kind object_generation pod_uid container_native_id ha_role role_epoch role_observed_at failure_domain site_ref environment health_source_ref observed_at",
        "component_code name source_system scope_ref native_id component_type component_role",
    ),
    "cluster_node_group": (
        "集群节点组",
        "node_group_code",
        "P1",
        "具有稳定管理身份的冗余或调度单元。",
        "NDB 节点组按集群和组号识别。不能仅因同机房或同一分片就推断节点组。",
        "node_group_code name source_system scope_ref native_id group_kind min_available_replicas replication_factor failure_domain quorum_policy observed_at",
        "node_group_code name source_system scope_ref native_id group_kind",
    ),
    "data_shard": (
        "数据分片",
        "shard_code",
        "P1",
        "可独立定位和评估的数据范围。",
        "稳定 Redis 分片及关键分区可持久化。槽位会迁移，不作主键。高频 Region 和 Kafka 分区优先投影。",
        "shard_code name source_system scope_ref native_id shard_type partition_strategy slot_ranges range_ref replication_factor min_available_replicas quorum_policy routing_policy_ref observed_at",
        "shard_code name source_system scope_ref native_id shard_type",
    ),
}
# Proposed, nullable extensions. Model codes and the field ownership of existing bindings are retained.
EXT = {
    "db_cluster": (
        "P0",
        "补齐单写、多写、共享存储、分片和仲裁。Oracle RAC 以数据库资源身份标识一个组，不把多个 SID 当成多份数据库。",
        "ha_mode data_distribution write_policy read_policy role_scope consensus_protocol desired_replicas min_available_replicas replication_factor shard_count failure_domain_policy health_source_ref database_resource_ref",
    ),
    "database": (
        "P0",
        "保留 cluster_role、database_role。ha_role 保存核实的当前角色。仲裁、源端和可写是不同维度。",
        "promotion_eligible promotion_priority health_source_ref component_role",
    ),
    "cache_mw_cluster": (
        "P0",
        "保留 cluster_mode，按作用范围拆分分布、读写与冗余。确认是否要求完整槽位覆盖。",
        "ha_mode data_distribution write_policy read_policy role_scope failure_domain_policy full_coverage_required replication_mode",
    ),
    "cache_mw_instance": (
        "P0",
        "独立记录节点、分片、槽位及角色。保留 inst_role 原值，禁止 shard 作为主备角色。",
        "promotion_eligible promotion_priority",
    ),
    "cache": ("P0", "独立或托管且内部不可见的缓存服务。不得与同身份缓存集群重复计数。", "health_source_ref"),
    "mq_cluster": (
        "P1",
        "按 Topic、分区、ISR 和生产者确认策略判断可写性。",
        "ha_mode data_distribution write_policy role_scope failure_domain_policy",
    ),
    "mq_broker": ("P1", "Broker 为进程代次，分区 Leader 和 Follower 在动态记录中表达。", "component_role"),
    "message_topic": (
        "P1",
        "复用 partition_count、replication_factor、min_in_sync_replicas。生产者确认策略按调用上下文读取。",
        "",
    ),
    "deployment_group": ("P1", "按发布槽位、接流比、最低就绪数及故障域判定。", "ha_mode write_policy role_scope"),
    "service_instance": ("P1", "按运行代次、就绪状态、实际接流和采样时间判断。", "health_source_ref"),
    "lb_cluster": (
        "P1",
        "以 VIP 的实际归属和后端探测判断接管，不构造数据复制。",
        "ha_mode failover_policy_ref health_source_ref",
    ),
    "lb_instance": (
        "P1",
        "保留 lb_role，VIP 级活动角色由观测给出。",
        "ha_role role_epoch role_observed_at failure_domain",
    ),
    "service_endpoint": ("P0", "复用 access_role、route_id 和 routing_policy_ref。读、写、控制入口按操作分开。", ""),
    "dr_protection_group": ("P0", "RPO、RTO 独立验收。保护清单无法证明数据已同步或备站可接管。", ""),
    "logical_database": ("P1", "保留集群内逻辑库含义。RAC 共享身份登记在 db_cluster，PDB 按逻辑库核实。", ""),
    "storage_volume": ("P1", "以原生卷 ID 核实共享依赖。所有 RAC 实例可引用同一卷。", ""),
    "storage_pool": ("P1", "以存储管理面核对 ASM 磁盘组、冗余策略和共同故障域。", ""),
    "k8s_cluster": ("P0", "R035、R036 按现行集群身份核对。节点与 Pod 代次独立。", ""),
}
FIELD = {
    "component_code": ("组件唯一键", "text", "系统按来源身份生成"),
    "node_group_code": ("节点组唯一键", "text", "系统按来源身份生成"),
    "shard_code": ("分片唯一键", "text", "系统按来源身份生成"),
    "component_type": (
        "技术组件种类",
        "text",
        "asm clusterware pd tikv tiflash ndb_mgmd ndbd sentinel kafka_controller route_config sql_proxy",
    ),
    "component_role": ("组件职责", "text", "sql storage control analytics proxy witness"),
    "group_kind": ("节点组类型", "text", "ndb_node_group storage_group"),
    "shard_type": ("分片类型", "text", "redis_shard ndb_fragment partition"),
    "partition_strategy": ("分区策略", "text", "hash_slot hash range"),
    "range_ref": ("数据范围引用", "text", "使用不含业务键值的范围引用"),
    "ha_mode": (
        "高可用模式",
        "text",
        "standalone primary_replica active_standby active_active single_primary_group multi_primary quorum managed",
    ),
    "data_distribution": ("数据分布", "text", "shared_storage replicated sharded none"),
    "write_policy": (
        "写入策略",
        "text",
        "single_writer multi_writer multi_instance per_shard per_partition per_region routed",
    ),
    "read_policy": ("读取策略", "text", "primary_only replica_preferred routed"),
    "role_scope": ("角色作用域", "text", "cluster service node_group shard partition region vip deployment"),
    "consensus_protocol": ("共识机制", "text", "raft paxos engine_specific"),
    "failure_domain_policy": ("隔离策略", "text", "host rack az site"),
    "database_resource_ref": (
        "数据库资源身份",
        "text",
        "管理域内数据库稳定标识，RAC 使用 DB_UNIQUE_NAME 加来源域，DBID 辅助核对",
    ),
    "promotion_eligible": ("允许提升", "bool", "由受控策略与实时健康共同决定"),
    "promotion_priority": ("提升顺序", "int", "归一化后正整数，小值优先，缺失不排序"),
    "full_coverage_required": ("要求完整槽位", "bool", "以当前 Redis 配置为准"),
}
CURATED = set(
    "ha_mode write_policy read_policy failure_domain_policy promotion_eligible promotion_priority failover_policy_ref quorum_policy".split()
)


def design(site):
    attributes, models = site["attributes"], site["models"]
    proposals, extensions = {}, {}
    for k, (name, key, phase, definition, desc, fields, required) in NEW.items():
        require(k not in models, k)
        proposals[k] = dict(
            name=name,
            layer="L5",
            key=key,
            phase=phase,
            definition=definition,
            description=desc,
            required=required.split(),
            bindings={
                f: "system" if f == key else ("curated" if f in CURATED or f == "name" else "source_owned")
                for f in fields.split()
            },
        )
    for k, (phase, reason, fields) in EXT.items():
        current, _ = effective(models, k)
        require(not current.keys() & set(fields.split()), "已落地扩展需要复核 " + k)
        extensions[k] = dict(
            phase=phase,
            reason=reason,
            bindings={f: ("curated" if f in CURATED else "source_owned") for f in fields.split()},
        )
    new_fields = {}
    for f, (label, kind, spec) in FIELD.items():
        require(f not in attributes, "属性重名 " + f)
        new_fields[f] = dict(label=label, type=kind, spec=spec)
    for m in [*proposals.values(), *extensions.values()]:
        require(
            m["bindings"].keys() <= attributes.keys() | new_fields.keys(),
            m["bindings"].keys() - attributes.keys() - new_fields.keys(),
        )
    return dict(
        models=proposals,
        extensions=extensions,
        attributes=new_fields,
        choices={"cluster_type": ["tidb"], "engine": ["redis", "valkey", "memcached"]},
        compatibility="新增绑定默认可空，不修改现有字段所有权。engine 为共享字典，扩枚举时按模型校验，缓存优先复用 comp_type。",
    )


# HA and VIEW keys are local to the proposal, never database rule IDs.
RELATIONS = """HA01 db_cluster HAS_MEMBER cluster_component 1:N 按原生管理域核对组件身份
HA02 cache_mw_cluster HAS_MEMBER cluster_component 1:N 区分控制面与数据成员
HA03 mq_cluster HAS_MEMBER cluster_component 1:N 仅独立控制进程
HA04 db_cluster CONTAINS cluster_node_group 1:N 按集群与原生组号定位
HA05 cluster_node_group HAS_MEMBER cluster_component 1:N 仅同一集群的组成员
HA06 db_cluster CONTAINS data_shard 1:N 稳定分片直接挂集群，若节点组管理则用HA08
HA07 cache_mw_cluster CONTAINS data_shard 1:N 节点角色变化不能改变分片身份
HA08 cluster_node_group CONTAINS data_shard 1:N 数据分区只选择一个直接父级
HA09 cluster_component RUNS_ON host N:1 直接载体三选一
HA10 cluster_component RUNS_ON container N:1 对照原生容器ID
HA11 cluster_component RUNS_ON k8s_node N:1 按Pod代次及调度事件
HA12 cluster_component DEPENDS_ON storage_volume M:N 核实挂载及共享故障域
HA13 service_endpoint ROUTES_TO cluster_component M:N 代理或组件对外实际接流
HA14 data_shard HAS_MEMBER database M:N 稳定分片到数据库实例
HA15 data_shard HAS_MEMBER cache_mw_instance M:N 稳定分片到缓存节点，副本角色必须带任期
HA16 data_shard HAS_MEMBER cluster_component M:N 稳定分区的主副本可落在不同组件
VIEW01 monitor_target MONITORS cache_mw_cluster N:1 核对集群级指标及采集自健康
VIEW02 monitor_target MONITORS cache_mw_instance N:1 核对节点与复制通道
VIEW03 monitor_target MONITORS cluster_component N:1 按组件原生身份核对
VIEW04 monitor_target MONITORS k8s_cluster N:1 集群UID与监控目标一致
VIEW05 monitor_target MONITORS mq_cluster N:1 按集群标识解析
VIEW06 db_cluster REPLICATES_TO db_cluster M:N DataGuard数据库资源对，按日志传输记录投影，禁止推断SID配对
VIEW07 monitor_target MONITORS lb_cluster N:1 VIP与后端探测
VIEW08 monitor_target MONITORS mq_broker N:1 以Broker代次映射
VIEW09 monitor_target MONITORS data_shard N:1 分片身份与槽范围独立
VIEW10 monitor_target MONITORS cluster_node_group N:1 核实各节点组覆盖
VIEW11 service_endpoint ROUTES_TO lb_instance M:N VIP当前归属，实际探测后展示
VIEW12 cluster_component DEPENDS_ON cluster_component M:N 仅有管理面或运行证据的组件依赖
VIEW13 database DEPENDS_ON cluster_component M:N 按SQL层与控制或存储面真实调用证据，在查询时解析
VIEW14 service_endpoint ROUTES_TO mq_broker M:N 按元数据与分区路由解析
VIEW15 mq_cluster CONTAINS data_shard 1:N 仅关键Kafka分区视图，高频数据不落库"""


def add_proposals(rules):
    for line in RELATIONS.splitlines():
        key, src, p, dst, card, condition = line.split(maxsplit=5)
        entity = key.startswith("HA")
        rules[key] = dict(
            src=src,
            predicate=p,
            dst=dst,
            cardinality=card,
            condition=condition,
            channel="建议实体" if entity else "建议投影",
            phase="P0" if key in "HA01 HA02 HA03 HA09 HA10 HA11 HA12 HA13 VIEW01 VIEW02 VIEW03".split() else "P1",
        )
        if entity:
            rules[key]["proposed_constraint"] = "M:N" if card == "N:1" else card


SOURCES = [
    {
        "key": "RAC",
        "title": "Oracle RAC 共享存储",
        "url": "https://docs.oracle.com/en/database/oracle/oracle-database/26/racad/introduction-to-oracle-rac/overview-of-oracle-rac-architecture-and-processing.html",
    },
    {
        "key": "DG",
        "title": "Oracle Data Guard 数据库角色",
        "url": "https://docs.oracle.com/en/database/oracle/oracle-database/19/sbydb/introduction-to-oracle-data-guard-concepts.html",
    },
    {
        "key": "NDB",
        "title": "MySQL NDB 数据节点组和分区",
        "url": "https://dev.mysql.com/doc/refman/8.4/en/mysql-cluster-nodes-groups.html",
    },
    {
        "key": "MGR",
        "title": "MySQL 组复制运行模式",
        "url": "https://dev.mysql.com/doc/refman/8.4/en/group-replication.html",
    },
    {
        "key": "MGR-Q",
        "title": "MySQL 组复制容错",
        "url": "https://dev.mysql.com/doc/refman/8.4/en/group-replication-fault-tolerance.html",
    },
    {"key": "TIDB", "title": "TiDB 组件架构", "url": "https://docs.pingcap.com/tidb/stable/tidb-architecture/"},
    {"key": "TIKV", "title": "TiKV Region 和 Peer", "url": "https://docs.pingcap.com/tidb/stable/tikv-overview/"},
    {"key": "REDIS", "title": "Redis 分片与槽位", "url": "https://redis.io/docs/latest/commands/cluster-shards/"},
    {
        "key": "REDIS-C",
        "title": "Redis Cluster 覆盖策略",
        "url": "https://redis.io/docs/latest/operate/oss_and_stack/management/scaling/",
    },
    {
        "key": "SENTINEL",
        "title": "Redis Sentinel 仲裁",
        "url": "https://redis.io/docs/latest/operate/oss_and_stack/management/sentinel/",
    },
    {"key": "KAFKA", "title": "Kafka 分区与副本", "url": "https://kafka.apache.org/41/design/design/"},
    {"key": "MYSQL", "title": "MySQL 源与副本", "url": "https://dev.mysql.com/doc/refman/8.4/en/replication.html"},
    {
        "key": "K8S",
        "title": "Kubernetes Deployment 副本",
        "url": "https://kubernetes.io/docs/concepts/workloads/controllers/deployment/",
    },
    {
        "key": "PG",
        "title": "PostgreSQL 流复制与热备",
        "url": "https://www.postgresql.org/docs/current/warm-standby.html",
    },
    {
        "key": "MONGO",
        "title": "MongoDB 副本集与仲裁节点",
        "url": "https://www.mongodb.com/docs/manual/core/replica-set-arbiter/",
    },
    {
        "key": "GALERA",
        "title": "Galera 多主复制",
        "url": "https://mariadb.com/docs/galera-cluster/galera-architecture/introduction-to-galera-architecture",
    },
]

STRATEGY = {
    "summary": "成员关系回答属于谁，角色描述某时刻在指定范围内的职责，复制边指出数据流向，入口决定读写路径，健康和业务证据决定实际影响。",
    "layers": [
        [
            "对象与身份",
            "同租户内按来源系统、原生管理域、实体类型和原生 ID 对齐。进程换代保留 object_generation。IP、名称、端口和相同 UUID 只提供核实线索。",
        ],
        [
            "成员与职责",
            "数据库沿用 R063，缓存 R092，消息 R169，负载均衡 R082，部署组 R012。组件职责、分片、读写权限、高可用角色分别登记。不能由成员数推断复制。",
        ],
        [
            "访问与数据流",
            "R058、R166、R167 是服务级稳定依赖。R062、R187、R186 需副本级证据。R016 只用于有观测时间的服务调用。R028、R197 表示路由，入口和后端两层权重分开计数。",
        ],
        [
            "复制与接管",
            "R064、R193 均从源指向接收方。主机、数据库服务和 VIP 接管不等于复制。组复制、共享盘和多活应用不生成两两复制边。反向名称仅作显示。",
        ],
        [
            "保护与故障域",
            "保护组 R177–183 记录业务范围、站点和恢复顺序。RPO 用最近可验证恢复点计算，RTO 以业务恢复耗时验收。逐级检查主机、机柜、存储、可用区和站点，合并同源故障。",
        ],
        [
            "观测与保留",
            "稳定集群、组件、责任、位置进入 CMDB。指标库保管延迟、ISR、错误率和槽位健康。动态索引保存分区、Peer、槽位迁移快照，事件库保留切换历史。仪表盘按时间和权限联查。",
        ],
    ],
    "roles": {
        "primary": "单写域的主节点，或多主策略内的合法写节点",
        "replica": "数据副本，提升资格另查",
        "standby": "候选接管节点",
        "leader": "当前一致性组或分区的领导者",
        "follower": "一致性组跟随者",
        "learner": "非投票学习副本",
        "active": "正在提供服务",
        "passive": "被动接管节点",
        "arbiter": "仲裁成员，无数据副本",
        "witness": "见证节点",
        "standalone": "独立运行",
        "unknown": "缺证或冲突",
    },
    "mapping": [
        [
            "ha_role",
            "按角色字典标准化，保留原始观测。仅作当前单一作用域的摘要。多个作用域并存时由 data_replica 或角色历史查询，不能用最后一个分区覆盖节点。",
        ],
        [
            "cluster_role / inst_role / lb_role",
            "保留原值。master、primary-node 是 primary 候选，slave、secondary 在核实复制语义后映射。standby 和 replica 保持区别。shard 移交分片识别，角色先标未知。",
        ],
        [
            "database_role / access_role",
            "rw、ro、voting 代表能力。写权限、实际接流、主节点身份需要三份独立证据。source 不自动等于写主。",
        ],
        [
            "role_epoch / role_observed_at",
            "按来源和作用域保存任期与 UTC 观测时间，按引擎定义比较任期。不能按字符串排序或跨集群比较。冲突时保留两份证据并停止自动动作。",
        ],
        [
            "HA 模式",
            "同一时刻单写域最多一个有效写主。零个主可能是选举中。多主、共享存储、分片模式按各自范围判断。多写告警仅在单写策略下触发。",
        ],
    ],
    "contracts": {
        "data_replica": {
            "storage": "动态快照，非新增 CI。高频 Region、Peer、分区无需逐条写入 CMDB。",
            "identity": ["tenant", "cluster_ref", "scope_type", "scope_id", "replica_id", "generation"],
            "required": [
                "member_ref",
                "replica_role",
                "voting",
                "role_epoch",
                "source",
                "observed_at",
                "valid_from",
                "valid_to",
            ],
            "rule": "每个 scope_id 独立判断 Leader 和投票，多数派按有投票权的配置成员计算。迁槽双归属保留迁移阶段和代次。",
        },
        "replication": {
            "identity": ["tenant", "source_ci", "target_ci", "scope", "channel", "epoch", "valid_from"],
            "props": [
                "replication_mode",
                "replication_channel",
                "replication_scope",
                "shard_scope",
                "role_epoch",
                "cross_site",
                "promotion_eligible",
                "health_source_ref",
                "failover_policy_ref",
            ],
            "rule": "可级联复制，禁止自连。跨站、跨集群或双向复制必须提供通道证据，按方向分别登记。同步 ACK 约束只对关联写操作生效。",
        },
        "role_history": {
            "storage": "建议独立的追加式角色和通道历史，现有 CI 与关系表只投影当前态。常规新增接口按端点对复用边，同一对多通道需独立记录。",
            "identity": ["tenant", "scope_type", "scope_id", "member", "generation", "source", "event_id"],
            "required": ["before", "after", "role_epoch", "observed_at", "valid_from", "valid_to", "evidence_id"],
            "interval": "UTC [valid_from,valid_to)，结束为空仅表示尚未关闭，不能跳过新鲜度检查。按 as_of 回放成员、角色、复制、路由和健康。",
            "steps": [
                "按租户和作用域锁定当前任期，去重事件并核实来源、权限和时钟偏差。迟到事件进入审计，禁止回写旧任期。",
                "同一切换事务结束已失效的角色与通道，将确认的新角色写入历史和当前投影。路由事件按实际到达时刻独立生效。",
                "对同一端点的再次切回生成新历史区间，禁止覆盖旧时间段。事务提交后使影响缓存失效，查询失败或冲突返回待确认。",
                "配置失效只关闭区间。恢复旧主需隔离、重同步和健康检查，不因主机恢复便重新接流。",
            ],
        },
        "impact": {
            "input": [
                "tenant",
                "as_of",
                "scope",
                "failed_ci_ids",
                "operation",
                "authorization",
                "topology_revision",
                "health_window",
            ],
            "output": [
                "availability",
                "impact_scope",
                "affected_operations",
                "paths",
                "evidence",
                "contradictions",
                "unknowns",
                "actions",
                "confidence",
            ],
            "states": {
                "healthy": "正常",
                "degraded": "降级",
                "at_risk": "保护能力不足",
                "failing_over": "切换中",
                "read_only": "只读",
                "partial_failure": "局部故障",
                "unavailable": "不可用",
                "split_brain_suspected": "疑似脑裂",
                "unknown": "待确认",
            },
            "pipeline": [
                "校验 ACL、租户、来源、代次、有效期和证据新鲜度。权限过滤、截断、过期、角色冲突均不得推断缺边或自动抑制。",
                "聚合同时失效的宿主、站点和共享存储，按实例 ID 与代次去重。对角色、任期、实测健康及路由做同一时点连接。",
                "先按产品检查控制面与数据面，再对每个写域、分片和操作计算可用性。不能用剩余全局主节点数量替代同分片健康。",
                "沿真实接流入口反查应用、调用者与业务。零权重、只读、异步消费、回源降级分别处理，连接事实不能升级为调用。",
                "候选影响与已证实损失分列。用独立探测、请求成功率、延迟和 SLO 交叉确认。只有证据齐全才停止扩散，保留降级告警及原因。",
            ],
            "propagation": "现场 REPLICATES_TO 默认为 dst_to_src，权重 0.6。保留词汇默认值。产品级策略应在扩散前检查同步确认、替补、路由和业务证据。权重不是故障概率。",
        },
    },
    "implementation": [
        [
            "P0",
            "数据治理",
            "核实 2 组 MySQL 与 Oracle 枚举冲突。按引擎、部署清单及管理面确认。先试点现有 Redis 和 MGR，拒绝按命名推断。",
            "internal/cmdb/data/ci/store/cache_migration.go",
            "只读差异单，区分示例、推断及已核准数据。",
        ],
        [
            "P0",
            "字段和模型",
            "复用目录覆盖层。新增可选绑定、受控枚举、集群组件及运行载体，校验继承、类型、唯一键、同端点冲突和模型环。",
            "internal/cmdb/biz/citype/aiops_cache.json",
            "幂等预检两次，原始 ID、所有权、用户文案和旧查询不变。",
        ],
        [
            "P0",
            "事件与回放",
            "为并发切换、同一对的多通道和迟到观测增加受控写入与追加历史。保留普通关系 API。统一链路与影响分析结束时刻排他语义。",
            "internal/cmdb/data/ci/store/relation.go",
            "A→B→A 不丢历史，切换边界只命中一个版本，过期事件不能重启旧主。",
        ],
        [
            "P0",
            "条件传播",
            "缓存判断当前使用角色标签和数量。增加同分片健康、槽位覆盖和选举校验。组复制按成员视图和多数派判断，排除示例、失效和越权边。",
            "internal/cmdb/biz/ci/impact_cache_availability.go",
            "对照案例及反例，故障域共因、缺证与选举中分别返回，关闭开关可回退旧策略。",
        ],
        [
            "P1",
            "拓扑投影",
            "按需增加节点组与稳定分片。连接管理面、监控和动态快照，Redis 复用已有指标发现。归档故障时间窗，按租户控制查询上限和版本缓存。",
            "internal/manager/biz/aiops/tools/analyze_database_status.go",
            "压测高基数数据，过期、限流、权限不足时保留未知，禁止跨域直接 import。",
        ],
        [
            "P1",
            "控制台与发布",
            "集群详情增加分片、角色、复制及入口视图，按时刻展示主备切换与反证。经隔离试录、同服务影子比对和人工验收后灰度。",
            "web/src/cmdb/components/ImpactCard.tsx",
            "切换前后角色与路由分开显示。回滚先停消费、关新读路径，再按批次恢复受控前值，不覆盖后续合法写入。",
        ],
    ],
    "guardrails": [
        "只读起步。变更前完成备份和恢复演练，按批次保存前后摘要，禁止把示例、投影和候选规则作为生产写入。",
        "沿用业务用例、权限校验、租户隔离、GORM AutoMigrate 与模块 Migrate，验证 MySQL 与 SQLite。无独立 SQL 迁移。",
        "系统键由来源生成，source_owned 只经授权来源同步，curated 按人工权限维护。dry_run 后检查每项结果，禁止直接提交图谱 JSON。",
        "统一更新后端契约、前端及测试。先跑受影响包 go test -race、权限和时间边界测试，再按项目要求全量验证。禁止自动切换、删边、合并或关闭告警。",
    ],
    "code": [
        "internal/cmdb/model/ci/ci.go",
        "internal/cmdb/biz/ci/usecase_relation.go",
        "internal/cmdb/data/ci/store/lineage.go",
        "internal/cmdb/biz/ci/lineage_checks.go",
        "internal/cmdb/biz/ci/impact.go",
        "internal/cmdb/biz/ci/relationvocab.go",
        "internal/cmdb/biz/citype/aiops_catalog.json",
        "internal/cmdb/biz/citype/aiops_resilience.json",
    ],
    "prompt": "读取 #atlas-data 的 schema_version、site、delta 和 strategy。按 case.id 提取示例，核对 models、attributes、rules 与 plan。先报告环境差异和证据缺口，再输出兼容改动、验收用例、灰度及回滚。仅实施明确授权的阶段。案例、候选规则与动态投影不得导入生产。",
}


# Conditions refine existing edges without changing the global predicate dictionary.
POLICY = [
    [
        "R063 R092 R169 R082 R012",
        "成员",
        "每个运行代次按管理域核实归属，跨域或多重归属需独立证据。",
        "先移除同源失效成员，再按作用域、可用容量和健康评估，不能直接上升为集群故障。",
    ],
    [
        "R058 R059 R060 R166 R167 R198",
        "服务依赖",
        "应用服务优先指向逻辑集群。独立服务或确定直连才指向特定实例，同一访问按操作和端点去重。",
        "依赖中断先查读写、强弱依赖、降级、回源和实际错误率。",
    ],
    [
        "R062 R186 R187 R188 R189 R199",
        "运行依赖",
        "记录副本、部署组、环境、时间窗和实际目标。服务级依赖不能自动复制到每个副本。",
        "只影响相关代次的可见流量，核对剩余容量。",
    ],
    [
        "R016 R018 R145 R078 R080",
        "业务调用",
        "按 Trace、消息主题、消费组、窗口和操作取证。推断连接待核实。",
        "同步按调用逆向追溯，异步另算积压、重试和补偿。",
    ],
    [
        "R022 R023 R024 R028 R029 R176 R197 VIEW11 VIEW14",
        "入口",
        "入口、发现和最终读写目的地区分。按规则、操作和分片分组验证有效权重。",
        "只跟随已验证的活动路由，零权重保留为上下文。切换中需检查连接池和端到端探测。",
    ],
    [
        "R064 R193 VIEW06",
        "复制",
        "源到目标，记录通道、范围、模式、跨站、任期及信号。组内无明确通道不生成复制边。",
        "副本故障先查同步确认、可替代性及 RPO。源故障检查同域候选和写入口，禁止将数据库失联直接解释为丢数据。",
    ],
    [
        "R065 R093 R194 R195 HA09 HA10 HA11 R041 R042 R043 R037 R038 R045 R047",
        "放置",
        "直接载体按事实互斥。沿 Pod、容器、节点、虚机继续追踪，托管内部不可见即止。",
        "按同一物理宿主或区域批量移除失效节点，区分管理面与运行依赖。",
    ],
    [
        "R112 R137 R200 HA12",
        "存储",
        "核实卷挂载、磁盘组和实际 I/O 路径。",
        "多路径失一、整卷不可访问和共享池故障分开判断。",
    ],
    [
        "R177 R178 R179 R180 R181 R182 R183",
        "灾备",
        "确认站点、保护对象、恢复顺序、恢复点时间和演练记录。",
        "恢复点差值超 RPO 标记保护不足。业务恢复时刻减中断起点对照 RTO，未恢复时仅报已耗时。",
    ],
]
STRATEGY["policy"] = [dict(rules=ids.split(), purpose=name, evidence=e, impact=i) for ids, name, e, i in POLICY]
STRATEGY["gaps"] = [
    [
        "缓存抑制条件",
        "现有逻辑在整个缓存集群查主标签和剩余数量，无法证明同分片的数据可用。增加范围、角色任期、槽覆盖、健康与选举输入，缺证时返回待确认。",
        "internal/cmdb/biz/ci/impact_cache_availability.go",
    ],
    [
        "时间边界",
        "链路查询使用 valid_to > T。影响查询仅排除 valid_to 早于 T 的边，恰好等于 T 时口径不同。统一为左闭右开，测试相同时间戳切换与回切。",
        "internal/cmdb/biz/ci/impact.go",
    ],
    [
        "关系版本",
        "同一端点对可能有多个通道和多次回切。保留一条当前实体边，历史与并行通道用独立明细聚合，不能只覆盖 props_json。",
        "internal/cmdb/data/ci/store/relation.go",
    ],
]
STRATEGY["contracts"]["role_history"][
    "example_format"
] = "S01 为按事件合并的演练帧。展开 members 时继承帧的租户、范围、来源、任期和有效区间。isolated 表示被隔离，落地时作为成员状态，ha_role 置 unknown。字符串 a>b 表示复制源到目标。"
STRATEGY["contracts"]["routing"] = {
    "identity": ["tenant", "entry_ref", "target_ref", "operation", "scope", "route_id", "revision"],
    "observation": [
        "weight_percent",
        "healthy",
        "accepting_traffic",
        "role_epoch",
        "observed_at",
        "valid_from",
        "valid_to",
        "evidence_id",
    ],
    "rule": "权重描述期望或实际流量份额，需在来源中标明口径，不能复用关系词汇的传播权重。按相同入口、操作、层级、分片和版本独立校验。实际探测优先。",
}
STRATEGY["contracts"]["identity"] = {
    "cluster_component": ["tenant", "source_system", "scope_ref", "component_type", "native_id"],
    "cluster_node_group": ["tenant", "source_system", "scope_ref", "group_kind", "native_id"],
    "data_shard": ["tenant", "source_system", "scope_ref", "shard_type", "native_id"],
    "rule": "scope_ref 必须包含集群稳定身份或能唯一解析至该身份。示例每个场景为独立域，原生 ID 带场景前缀。使用项目既有唯一键生成方式，域内重名拒绝写入。",
}
STRATEGY["contracts"]["impact"]["evidence_levels"] = {
    "confirmed": "同时间窗的管理面、健康探针、实际路由和业务请求相互印证，且范围完整。",
    "candidate": "仅结构可达或仅单侧告警。列出受影响候选、未知项和所缺证据。",
    "unknown": "证据冲突、范围不完整、数据过期或权限不可见。禁止自动抑制、接管或写回。",
}
STRATEGY["contracts"]["impact"]["thresholds"] = [
    "多数派门槛为 floor(当前配置投票成员数/2)+1。按引擎的成员变更规则取配置，不能用在线数重算分母。NDB、Redis、ISR 单独按产品规则判断。",
    "最低副本数是容量或冗余约束，不能代替提交多数、读写确认或主节点唯一性。副本因子在示例中包含主副本。",
    "采集周期、新鲜度上限、时钟偏差、延迟与积压阈值均来自服务策略。缺失时不宣告健康。按操作统计失败请求占比，按唯一请求消重。",
]
STRATEGY["contracts"]["collection"] = [
    ["MySQL / PostgreSQL", "复制通道、GTID 或 WAL 发送与重放位置、只读设置、选主记录及代理实际写路由。"],
    ["MGR / Galera", "组 ID、成员视图、状态、模式、投票配置、Primary Component、流控或事务冲突及提交结果。"],
    [
        "RAC / Data Guard",
        "DB_UNIQUE_NAME、实例 SID、服务放置、SCAN 监听与 ASM 卷。站间核实角色、日志传输和应用进度。",
    ],
    ["NDB", "管理面节点组、数据节点、分区放置和仲裁结果。SQL 进程独立观测。"],
    ["TiDB", "PD 视图、Store、Region epoch、Peer 角色、TSO、缺副本和 SQL 延迟。按受影响键范围解析，保留范围引用。"],
    [
        "Redis",
        "节点 ID、主节点引用、槽表、复制位点、配置任期、迁移阶段、客户端路由。Sentinel 使用主名称、投票、授权与接管事件。",
    ],
    [
        "Kafka / MongoDB",
        "Kafka 记录控制器视图、Topic、ISR、acks、最小同步副本和消费延迟。MongoDB 区分投票、数据承载与写关注。",
    ],
    [
        "应用 / 入口 / 宿主",
        "Pod UID、Ready、EndpointSlice、实际流量、租约、卷 ID、宿主放置、流量回源、Trace 与 SLO。",
    ],
]

CONTRACT = {
    "scope": "集群与主备实施设计。当前字段来自只读快照，方案和示例未写入 CMDB。全环境汇总不能替代单租户授权查询。",
    "baseline": "docs/design/aiops-model-altas-best-practice.json",
    "dictionary": "models.bindings 是直接绑定，fields 包含继承。all_required 为有效必填。attributes 仅白名单技术枚举导出 choices，其他选项从目标环境读取。plan 中新增模型、属性、枚举、扩展须先评审。",
    "rules": "实体仅表示现场模型允许。active 是按有效期过滤后的关系数，synthetic 和 inferred 为独立标记，可重叠。投影是设计查询口径，未保证存在接口。constraint 是现场存储基数，cardinality 为业务口径。N:1 按 M:N 存储并在用例中限制同一时刻唯一直接载体。",
    "fixtures": "cases 全为隔离示例。projection_only 标记的节点仅为运行视图对象，禁止持久化。nodes 的键是场景内引用，@ 引用同一场景的对象。values 为已绑定属性示例，proposed 为拟新增或扩枚举值。system 和 source_owned 不能直接人工写入。edges.props 是设计语义，不是 API 请求体。",
    "coverage": "rule_coverage 按案例用到的规则对照全库。仅示例、仅推断、无有效边分别处理。其他情况也必须逐实例查证，均不表示已匹配完整链路。faults.candidate_path 为一条结构反查示例，upstream_checks 为待核对的服务、调用者、业务与 SLO。",
    "paths": "paths 中的 edges 是 cases[].edges 的零基下标。从业务域到每个目标提供一条可达路径，允许反向浏览，三元组方向不变。完整关系见 edges，不能将可达路径当成故障传播路径。",
    "time": "示例静态图为 as_of 的基线。观测时间统一 UTC。历史帧和 faults 为独立演练，非生产事件或在线预测。",
}


def check_time(row, t):
    def parse(value):
        require(value.endswith("Z"), value)
        return datetime.fromisoformat(value.replace("Z", "+00:00"))

    require(
        parse(row["observed_at"]) <= parse(t)
        and parse(row["valid_from"]) <= parse(t)
        and (not row["valid_to"] or parse(t) < parse(row["valid_to"])),
        row,
    )


def compare_rules(c, rules):
    """Inventory evidence only. A positive global count is never a scenario match."""
    out = defaultdict(list)
    for k in dict.fromkeys(e["rule"] for e in c["edges"]):
        r = rules[k]
        if r["channel"] != "实体":
            status = r["channel"]
        elif not r["active"]:
            status = "无有效边"
        elif r["active"] == r["synthetic"]:
            status = "仅示例"
        elif r["active"] == r["inferred"]:
            status = "仅推断"
        else:
            status = "需逐实例核实"
        out[status].append(k)
    return dict(out)


def paths(c):
    # Prefer the service dependency and placement paths over location and ownership shortcuts.
    adj = defaultdict(list)
    for i, e in enumerate(c["edges"]):
        a, b = e["src"], e["dst"]
        adj[a].append((b, i))
        adj[b].append((a, i))
    found = {"domain": dict(nodes=["domain"], edges=[])}
    queue = ["domain"]
    for a in queue:
        for b, i in adj[a]:
            if b in found or a == "ops":
                continue
            queue.append(b)
            found[b] = dict(nodes=found[a]["nodes"] + [b], edges=found[a]["edges"] + [i])
    require(found.keys() == c["nodes"].keys(), (c["id"], c["nodes"].keys() - found.keys()))
    return [found[a] for a in c["nodes"] if a != "domain"]


def validate(d):
    from cluster_examples import cases

    cases(d)
    plan = d["plan"]
    models = {**d["models"], **plan["models"]}
    attrs = {**d["attributes"], **plan["attributes"]}
    rules = d["rules"]
    sources = {s["key"] for s in d["sources"]}
    require(all(set(p["rules"]) <= rules.keys() for p in STRATEGY["policy"]), "策略中有无效关系")
    for file in [*STRATEGY["code"], *(p[3] for p in STRATEGY["implementation"]), *(p[2] for p in STRATEGY["gaps"])]:
        require((BASE.parents[2] / file).is_file(), file)
    require(len({triple(r) for r in rules.values()}) == len(rules), "重复三元组")
    arcs = defaultdict(set)
    for k, r in rules.items():
        a, _, b = triple(r)
        require(a in models and b in models, k)
        if r["channel"].endswith("实体"):
            require(b not in arcs[a], k)
            arcs[a].add(b)
    for k, r in rules.items():
        if r["channel"] == "建议实体":
            q = [r["dst"]]
            for node in q:
                require(node != r["src"], "新增模型环 " + k)
                q.extend(z for z in arcs[node] if z not in q)
    used_rules = {e["rule"] for c in d["cases"] for e in c["edges"]}
    require(all(k in used_rules for k, r in rules.items() if r["channel"].startswith("建议")), "方案缺关系示例")
    counts = Counter()
    identities = set()
    for c in d["cases"]:
        ns = c["nodes"]
        require(set(c["references"]) <= sources and c["synthetic"] and c["faults"], c["id"])
        for a, n in ns.items():
            key = n["model"]
            m = models[key]
            existing = m.get("fields", {})
            extra = plan["extensions"].get(key, plan["models"].get(key, {})).get("bindings", {})
            vals = n["values"] | n["proposed"]
            require(set(m.get("all_required", m["required"])) <= vals.keys(), (key, "必填"))
            require(n["values"].keys() <= existing.keys() and not n["values"].keys() & n["proposed"].keys(), key)
            if "owner_team" in vals:
                require(vals["owner_team"] == ns["ops"]["values"]["teamid"], (key, "归属团队"))
            uid = key, vals[m["key"]]
            require(uid not in identities, uid)
            identities.add(uid)
            for f, v in vals.items():
                spec = attrs[f]
                require(bool(str(v)) and "password" not in spec.get("flags", []), f)
                require(
                    type(v) is {"int": int, "text": str, "datetime": str, "float": float, "bool": bool}[spec["type"]],
                    f,
                )
                if spec["type"] == "datetime":
                    datetime.strptime(v, "%Y-%m-%d %H:%M:%S")
                if str(v).startswith("@"):
                    require(v[1:] in ns, v)
                new_choice = v in plan["choices"].get(f, [])
                require((f in n["proposed"]) == (f in extra or new_choice), (key, f))
                if spec.get("choices"):
                    require(new_choice or v in spec["choices"], (key, f, v))
            counts["values"] += len(vals)
        weights = Counter()
        used = set()
        slots = []
        for e in c["edges"]:
            a, k, b = e["src"], e["rule"], e["dst"]
            r = rules[k]
            require(a != b and (ns[a]["model"], ns[b]["model"]) == (r["src"], r["dst"]), (c["id"], e))
            check_time(e["evidence"], c["as_of"])
            require(e["evidence"]["synthetic"] and (a, k, b) not in used, (a, k, b))
            used.add((a, k, b))
            p = e["props"]
            if "weight_percent" in p:
                require(0 <= p["weight_percent"] <= 100, k)
                weights[a, k, p["operation"], p.get("scope")] += p["weight_percent"]
            if k in ("R064", "R193"):
                require(set(STRATEGY["contracts"]["replication"]["props"]) <= p.keys(), k)
            if k == "R193":
                require(ns[a]["values"]["shard_id"] == ns[b]["values"]["shard_id"] == p["shard_scope"], k)
            if k == "HA07":
                lo, hi = map(int, ns[b]["proposed"]["slot_ranges"].split("-"))
                slots.extend(range(lo, hi + 1))
            if k == "HA15":
                require(a == ns[b]["values"]["shard_id"], k)
        require(all(v == 100 for v in weights.values()), weights)
        if c["id"] == "S08":
            require(sorted(slots) == list(range(16384)), "Redis 槽位缺失或重叠")
        require(
            set("R001 R002 R003 R004 R005 R011 R012 R016 R023 R024 R125 R126 R127".split())
            <= {k for _, k, _ in used},
            c["id"],
        )
        c["paths"] = paths(c)
        c["rule_coverage"] = compare_rules(c, rules)
        groups = defaultdict(list)
        contract = STRATEGY["contracts"]["data_replica"]
        for row in c["replicas"]:
            require(set(contract["identity"] + contract["required"]) <= row.keys(), row)
            check_time(row, c["as_of"])
            require(
                row["member_ref"] in ns
                and row["cluster_ref"] in ns
                and not (row["voting"] and row["replica_role"] == "learner"),
                row,
            )
            groups[row["cluster_ref"], row["scope_type"], row["scope_id"]].append(row)
        for (cluster, _, unit), rows in groups.items():
            require(len({r["member_ref"] for r in rows}) == len(rows), unit)
            mode = ns[cluster]["proposed"]["ha_mode"]
            if mode != "multi_primary":
                require(sum(r["replica_role"] in ("leader", "primary") for r in rows) == 1, unit)
        for fault in c["faults"]:
            fault["candidate_path"] = next(
                list(reversed(p["nodes"])) for p in c["paths"] if p["nodes"][-1] == fault["target"]
            )
            fault["upstream_checks"] = ["svc", "caller", "biz", "svcSlo", "bizSlo"]
            require(set(fault["upstream_checks"]) <= ns.keys(), fault)
            require(
                fault["target"] in ns
                and fault["state"] in STRATEGY["contracts"]["impact"]["states"]
                and all(fault.values()),
                fault,
            )
        for i, frame in enumerate(c["history"]):
            check_time(frame, frame["valid_from"])
            require(sum(frame["read_weights"].values()) == 100 and frame["write_route"] in ns, frame)
            if i:
                prev = c["history"][i - 1]
                require(
                    prev["valid_to"] == frame["valid_from"]
                    and {r["member"]: r["after"] for r in prev["members"]}
                    == {r["member"]: r["before"] for r in frame["members"]},
                    frame,
                )
            primaries = [r["member"] for r in frame["members"] if r["after"] == "primary"]
            require(
                len(primaries) <= 1 and (frame["state"] == "failing_over" or primaries == [frame["write_route"]]),
                frame,
            )
            for channel in frame["replication"]:
                src, dst = channel.split(">")
                require(primaries == [src] and dst in ns and src != dst, channel)
        for field in ["nodes", "edges", "replicas", "paths", "faults", "history"]:
            counts[field] += len(c[field])
    require(len({c["id"] for c in d["cases"]}) == len(d["cases"]), "场景重复")
    for case in d["cases"]:
        idx = case["id"]
        observed = {e["rule"] for e in case["edges"]}
        if idx in ("S02", "S03", "S04", "S05", "S06", "S07", "S13"):
            require("R064" not in observed, idx + " 不得构造组内复制对")
        if idx in ("S04", "S05"):
            attachments = {(e["src"], e["dst"]) for e in case["edges"] if e["rule"] == "R112"}
            require({("eastOra1", "eastVol"), ("eastOra2", "eastVol")} <= attachments, idx)
        if idx in ("S06", "S07", "S10"):
            roles = defaultdict(set)
            for r in case["replicas"]:
                roles[r["member_ref"]].add(r["replica_role"])
            require(any(len(v) > 1 for v in roles.values()), idx + " 缺少同节点跨分区角色")
        if idx == "S01":
            h = case["history"]
            require(
                len(h) == 6
                and h[0]["write_route"] == h[-1]["write_route"] != h[3]["write_route"]
                and h[2]["write_route"] != h[3]["write_route"]
                and h[2]["role_epoch"] == h[3]["role_epoch"],
                idx,
            )
    return dict(
        cases=len(d["cases"]),
        **counts,
        channels=dict(Counter(r["channel"] for r in rules.values())),
        models=len(d["models"]),
        attributes=len(d["attributes"]),
        bindings=sum(len(m["bindings"]) for m in d["models"].values()),
        changed_cardinality=[
            k for k, r in rules.items() if "constraint" in r and r["cardinality"] != r["constraint"]
        ],
        scope="静态字典、示例字段与技术枚举、关系端点、可达性、路径、权重、角色与时间边界校验。未执行线上故障演练。"
    )


def compile_atlas(site):
    rules, delta = reconcile(site)
    add_proposals(rules)
    for k, m in site["models"].items():
        m["fields"], req = effective(site["models"], k)
        m["all_required"] = sorted(req)
    d = dict(
        schema_version="cmdb.cluster.design/1.0",
        contract=CONTRACT,
        site={k: site[k] for k in ["utc", "profiles"]},
        delta=delta,
        layers=site["layers"],
        models=site["models"],
        attributes=site["attributes"],
        rules=rules,
        plan=design(site),
        strategy=STRATEGY,
        sources=SOURCES,
        cases=[],
    )
    d["validation"] = validate(d)
    return d


def from_saved():
    d = json.loads(JSON.read_text(encoding="utf-8"))
    rows = {str(r["id"]): r for r in d["rules"].values() if r["channel"] == "实体"}
    keys = "src predicate dst predicate_id constraint propagates direction weight".split()
    return dict(
        **d["site"],
        models=d["models"],
        attributes=d["attributes"],
        layers=d["layers"],
        relations={i: {k: r[k] for k in keys} for i, r in rows.items()},
        counts=[
            {k: r[k] for k in ("src", "predicate", "dst", "active", "synthetic", "inferred")}
            for r in rows.values()
            if r["active"]
        ]
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group()
    for name in ("sql", "refresh", "render"):
        modes.add_argument("--" + name, action="store_true")
    args = parser.parse_args()
    if args.sql:
        print(SQL)
        return
    d = compile_atlas(collect(sys.stdin) if args.refresh else from_saved())
    raw = encode(d)
    html = HTML.read_text(encoding="utf-8")
    start = '<script id="atlas-data" type="application/json">'
    require(html.count(start) == 1 and "</script" not in raw.lower(), "HTML 入口")
    header, body = html.split(start)
    _, footer = body.split("</script>", 1)
    updated = header + start + raw + "</script>" + footer
    if args.refresh or args.render:
        JSON.write_text(raw, encoding="utf-8")
        HTML.write_text(updated, encoding="utf-8")
    require(HTML.read_bytes() == updated.encode() and JSON.read_bytes() == raw.encode(), "字典和 HTML 需要同步")
    print(d["validation"])


if __name__ == "__main__":
    main()
