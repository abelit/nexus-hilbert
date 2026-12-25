"""Read a single CMDB snapshot from mysql -BN and build a private, offline instance atlas."""
import argparse
import json
import os
import re
import sys
import tempfile
from collections import Counter, defaultdict
from pathlib import Path

from resilience import current
from verify_design import BASE, require, triple, verify

# Only selected business and infrastructure CIs need display names. Never read full props,
# credentials, personnel, contacts, network addresses, certificates or evidence payloads.
DISPLAY = """biz product_line product service business_service business_journey application
application_service module app_cluster app_instance deployment_group service_instance service_endpoint
container docker k8s_workload k8s_node k8s_namespace cluster k8s_cluster host platform virtual_platform
server vserver vmware db_cluster database logical_database cache message_queue message_topic mq_cluster mq_broker dr_protection_group
app_mw_cluster app_mw_instance data_mw_cluster data_mw_instance cache_mw_cluster cache_mw_instance
aps_mw_cluster aps_mw_instance lb_cluster lb_instance api_gateway_cluster api_gateway_instance
dcim_region dcim_idc dcim_server_room dcim_rack pdu ups breaker power_source
availability_zone cloud_project resource_pool storage_volume storage_pool vpc""".split()

SQL = """
SET SESSION time_zone='+00:00';
SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ;
START TRANSACTION WITH CONSISTENT SNAPSHOT, READ ONLY;
SET @stamp=UTC_TIMESTAMP(3);
SELECT 'T',@stamp;
SELECT 'R',r.id,s.name,p.name,t.name
FROM c_ci_type_relations r JOIN c_ci_types s ON s.id=r.parent_id JOIN c_ci_types t ON t.id=r.child_id
JOIN c_relation_types p ON p.id=r.relation_type_id
WHERE r.delete_marker=0 AND r.deleted_at IS NULL AND p.deprecated=0 AND p.delete_marker=0 AND p.deleted_at IS NULL
AND s.delete_marker=0 AND s.deleted_at IS NULL AND t.delete_marker=0 AND t.deleted_at IS NULL;
SELECT 'N',c.id,t.name,t.enabled,
 COUNT(CASE WHEN v.attr_id=t.unique_id AND v.value<>'' THEN 1 END),
 COUNT(CASE WHEN v.attr_id=214 THEN 1 END),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=124 OR (t.name='k8s_node' AND v.attr_id=517) THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=214 THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=294 THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=34 THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=533 THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN v.attr_id=535 THEN v.value END),'')),
 HEX(IFNULL(MAX(CASE WHEN t.name IN ('application_service','business_service') AND v.attr_id=295 THEN v.value END),''))
FROM c_cis c JOIN c_ci_types t ON t.id=c.type_id
LEFT JOIN c_value_index_texts v ON v.ci_id=c.id AND v.delete_marker=0 AND v.deleted_at IS NULL
 AND t.name IN (__DISPLAY__) AND (v.attr_id IN (124,214,294,34,533,535,517,295) OR v.attr_id=t.unique_id)
WHERE c.delete_marker=0 AND c.deleted_at IS NULL AND c.tenant_id='default' AND t.delete_marker=0 AND t.deleted_at IS NULL
GROUP BY c.id,t.name,t.enabled ORDER BY c.id;
SELECT 'E',r.id,r.first_ci_id,p.name,r.second_ci_id,IFNULL(r.evidence_source,''),IFNULL(r.observed_at,''),
 IFNULL(r.stance,''),IFNULL(r.valid_from,''),IFNULL(r.valid_to,'')
FROM c_ci_relations r JOIN c_relation_types p ON p.id=r.relation_type_id
WHERE r.tenant_id='default' AND r.delete_marker=0 AND r.deleted_at IS NULL
AND p.deleted_at IS NULL AND p.delete_marker=0 AND p.deprecated=0
AND (r.valid_from IS NULL OR r.valid_from<=@stamp) AND (r.valid_to IS NULL OR r.valid_to>@stamp)
AND (r.observed_at IS NULL OR r.observed_at<=@stamp) ORDER BY r.id;
SELECT 'M',m.id,c.id,d.id,BINARY a.value=BINARY b.value
FROM c_ci_layer_mappings m JOIN c_cis c ON m.source_ci_id=c.id AND c.tenant_id=m.tenant_id
JOIN c_cis d ON m.target_ci_id=d.id AND d.tenant_id=m.tenant_id
JOIN c_ci_types s ON s.id=c.type_id AND s.name=m.source_model
JOIN c_ci_types t ON t.id=d.type_id AND t.name=m.target_model
JOIN c_value_index_texts a ON a.ci_id=c.id AND a.attr_id=s.unique_id AND a.delete_marker=0 AND a.deleted_at IS NULL
JOIN c_value_index_texts b ON b.ci_id=d.id AND b.attr_id=t.unique_id AND b.delete_marker=0 AND b.deleted_at IS NULL
WHERE m.tenant_id='default' AND m.batch='service-layers' AND m.delete_marker=0 AND m.deleted_at IS NULL
AND c.deleted_at IS NULL AND c.delete_marker=0 AND d.deleted_at IS NULL AND d.delete_marker=0
AND m.source_model IN ('application','app_instance','service') ORDER BY m.id;
SELECT 'X',x.id,v.ci_id,x.ci_id
FROM c_ci_external_identities x JOIN c_cis d ON d.id=x.ci_id AND d.tenant_id=x.tenant_id
JOIN c_ci_types t ON t.id=d.type_id
JOIN c_value_index_texts b ON b.ci_id=d.id AND b.attr_id=t.unique_id AND b.delete_marker=0 AND b.deleted_at IS NULL
JOIN c_ci_types s ON s.name=x.source_entity_type AND s.delete_marker=0 AND s.deleted_at IS NULL
JOIN c_value_index_texts v ON v.attr_id=s.unique_id AND v.delete_marker=0 AND v.deleted_at IS NULL
 AND BINARY v.value=BINARY x.source_id
JOIN c_cis c ON c.id=v.ci_id AND c.type_id=s.id AND c.tenant_id=x.tenant_id
WHERE x.tenant_id='default' AND x.source_system='legacy' AND x.delete_marker=0 AND x.deleted_at IS NULL
AND x.source_entity_type IN ('server','vserver','app_instance','virtual_platform','vmware')
AND x.identity_state='active' AND x.stale_at IS NULL AND BINARY x.source_id=BINARY b.value
AND c.deleted_at IS NULL AND c.delete_marker=0 AND d.deleted_at IS NULL AND d.delete_marker=0 ORDER BY x.id;
SELECT 'S',source_entity_type,identity_state,count(*) FROM c_ci_external_identities
WHERE tenant_id='default' AND source_system='manager' AND source_entity_type IN ('k8s_cluster','k8s_node')
AND delete_marker=0 AND deleted_at IS NULL GROUP BY source_entity_type,identity_state;
COMMIT;
""".replace("__DISPLAY__", ",".join("'"+name+"'" for name in DISPLAY))


def load_rows(stream):
    rows = defaultdict(list)
    lengths = dict(T=1, N=12, E=9, R=4, M=4, X=3, S=3)
    for line in stream:
        tag, *fields = line.rstrip("\r\n").split("\t")
        require(tag in lengths and len(fields) == lengths[tag], "快照格式不匹配")
        rows[tag].append(fields)
    require(len(rows["T"]) == 1 and rows["R"] and rows["N"], "快照缺失或混入多批数据")
    return rows


def read_text(h):
    value = bytes.fromhex(h).decode("utf-8").strip()
    # Never expose credentials, mail addresses or literal IPv4 addresses in display names.
    if re.search(r"@|://|password\s*=|secret\s*=|token\s*=", value, re.I):
        return ""
    return re.sub(r"\b(?:\d{1,3}\.){3}\d{1,3}\b", "[地址]", value)


def node_rows(rows, models):
    nodes = {}
    for i, model, enabled, key_count, env_count, *fields in rows["N"]:
        require(model in models and i.isdigit() and i not in nodes, "未知模型或重复 CI")
        name, env, state, status, life, kind, alias = map(read_text, fields)
        anomalies = []
        if enabled != "1":
            anomalies.append("模型停用")
        if key_count != "1" and model in DISPLAY:
            anomalies.append("唯一键待核")
        if env_count not in ("0", "1"):
            anomalies.append("环境值冲突")
            env = ""
        for val, allowed in ((state, "active"), (status, "active"), (life, "in_use")):
            if val and val != allowed:
                anomalies.append(val)
        nodes[i] = dict(m=model, n=name if model in DISPLAY else "", env=env, kind=kind,
                        note="、".join(dict.fromkeys(anomalies)), alias=alias if alias != name else "")
    return nodes


def crosswalk(rows, nodes):
    maps, external, mapping_ids = {}, {}, {}
    expected = {"service": "business_service", "application": "application_service",
                "app_instance": "service_instance"}
    for k, a, b, exact in rows["M"]:
        require(exact == "1" and a not in maps and b not in maps.values(), "分层身份有冲突")
        require(expected[nodes[a]["m"]] == nodes[b]["m"], "分层模型不匹配")
        maps[a], mapping_ids[a] = b, k
    for k, a, b in rows["X"]:
        require(a not in external and b not in (v[0] for v in external.values()), "外部身份有冲突")
        require(a in nodes and b in nodes, "外部身份端点无效")
        external[a] = (b, k)
    refs = []
    for a, b in maps.items():
        if nodes[a]["m"] == "app_instance":
            require(external.get(a, (None,))[0] == b, "服务实例缺少一致的外部身份")
        refs.append(["M"+mapping_ids[a], a, b, external.get(a, ("", ""))[1]])
    refs.extend(["X"+k, a, b, k] for a, (b, k) in external.items() if a not in maps)
    return maps, refs


def build(rows, doc):
    models = {m["code"]: [m["zh"], m["layer"]] for m in doc["existing_models"]+doc["proposed_objects"]}
    nodes = node_rows(rows, models)
    maps, refs = crosswalk(rows, nodes)
    back = {v: k for k, v in maps.items()}
    kind = lambda i: nodes[i]["m"]
    env = lambda i: nodes[i]["env"]
    def ids(model):
        return [i for i in nodes if kind(i) == model]

    configured = {(a, p, b): k for k, a, p, b in rows["R"]}
    target = {triple(r): r["key"] for r in doc["target_patterns"] if r["channel"] == "主图"}
    require(len(configured) == len(rows["R"]), "存在重复模型三元组，需先核对")
    require(target.keys() <= configured.keys(), "主图规则缺失，请先核对模型结构")
    rules = {r["key"]: [*triple(r), r["channel"], r["source"], r["condition"], configured.get(triple(r), "")]
             for r in doc["target_patterns"]}
    for t, k in configured.items():
        if t not in target:
            rules["#"+k] = [*t, "存量", "原始台账", "保留原始方向与语义", k]

    edges, forward, reverse = {}, defaultdict(list), defaultdict(list)
    totals = Counter()
    for k, a, p, b, source, obs, stance, start, end in rows["E"]:
        require(a in nodes and b in nodes, "有效边端点不属于当前租户或已失效")
        t = kind(a), p, kind(b)
        rule = target.get(t, "#"+configured[t] if t in configured else "")
        totals[t] += 1
        require(k.isdigit() and k not in edges, "实例边 ID 冲突")
        notes = []
        if not rule:
            notes.append("模型规则冲突")
        if source == "inference":
            notes.append("来源为历史推断，需业务主责核准")
        elif source not in {"legacy", "manual", "discovery", "manager", "import", "system:ipam", "collector:autodiscovery"}:
            notes.append("来源需复核")
        if stance and stance not in ("asserted", "positive"):
            notes.append("证据立场需复核")
        if nodes[a]["note"] or nodes[b]["note"]:
            notes.append("端点状态或标识异常")
        if env(a) and env(b) and env(a) != env(b):
            notes.append("端点跨环境")
        if p == "CALLS" and (not obs or source in ("", "legacy", "inference")):
            notes.append("缺调用观测证据")
        if p == "CONNECTS_TO":
            notes.append("仅为连接线索，不证明调用")
        if kind(a) == "dcim_rack" and p == "POWERED_BY":
            notes.append("机柜供电仅为范围线索")
        edges[k] = dict(a=a, b=b, p=p, r=rule, src=source, seen=obs, flags=notes, start=start, end=end)
        forward[a, kind(b), p].append(b)
        reverse[b, kind(a), p].append(a)
    def out(i, model, verb="RUNS_ON"):
        return forward[i, model, verb]

    def inc(i, model, verb):
        return reverse[i, model, verb]

    for e in edges.values():
        a, b, p = e["a"], e["b"], e["p"]
        if kind(a) in ("app_instance", "service_instance") and p == "RUNS_ON":
            old = back.get(a) if kind(a) == "service_instance" else a
            if old and env(old) and env(b) and env(old) != env(b) and not env(a):
                e["flags"].append("旧实例与载体环境不同")
            if sum(len(out(a, t)) for t in ("host", "server", "vserver", "container", "k8s_node", "app_mw_instance")) > 1:
                e["flags"].append("存在多个直接运行载体")
            if old and old != a and out(old, "container") and kind(b) == "host":
                e["flags"].append("旧容器与直连宿主并存")

    candidates = []
    for g in ids("app_cluster"):
        apps = inc(g, "application", "CONTAINS")
        members = out(g, "app_instance", "HAS_MEMBER")
        for a in apps:
            for i in members:
                if a not in maps or i not in maps:
                    continue
                svc, si = maps[a], maps[i]
                hs = out(si, "host")
                why = []
                if len(hs) != 1:
                    why.append("缺直接宿主" if not hs else "多宿主")
                envs = {env(x) for x in [a, svc, g, i]+hs}
                if "" in envs or len(envs) != 1:
                    why.append("环境缺失或不一致")
                if len({env(x) for x in members}) > 1:
                    why.append("同组跨环境")
                if out(i, "container"):
                    why.append("旧容器路径")
                if any(nodes[x]["note"] for x in [a, svc, g, i, si]+hs):
                    why.append("状态或身份异常")
                if len(apps) != 1 or len(inc(i, "app_cluster", "HAS_MEMBER")) != 1:
                    why.append("多归属")
                candidates.append([svc, a, g, i, si, why])
    require(ids("application_service"), "无应用服务")
    stats = Counter(kind(i) for i in nodes)
    # Keep all graph endpoints. For non-display models only the CI ID and model code are exported.
    allowed = {i: ({k: v for k, v in n.items() if v} if kind(i) in DISPLAY else {"m": kind(i)})
               for i, n in nodes.items()}
    return dict(stamp=rows["T"][0][0], models=models, rules=rules, nodes=allowed, edges=edges, refs=refs,
                candidates=candidates, counts=stats, statuses=rows["S"], total=sum(totals.values()),
                aggregate=[[*t, n] for t, n in sorted(totals.items())])


def render(data, output):
    template = (BASE / "instance_atlas.template.html").read_text(encoding="utf8")
    marker = '<script type="application/json" id="snapshot">null</script>'
    require(template.count(marker) == 1, "模板标识缺失")
    encoded = json.dumps(data, ensure_ascii=False, separators=(",", ":")).replace("<", r"\u003c")
    html = template.replace(marker, marker.replace("null", encoded)).replace("frame-src file:; ", "", 1)
    with open(output, "x", encoding="utf8", opener=lambda path, flags: os.open(path, flags, 0o600)) as fp:
        fp.write(html)


def set_current(output):
    """Only update the local shortcut. Never overwrite a snapshot or copy its data into docs."""
    directory = (BASE.parents[2] / "local/backups/nexus-hilbert").resolve()
    path = output.resolve(strict=True)
    shortcut = directory / "cmdb-instance-atlas.html"
    require(path.is_relative_to(directory) and path != shortcut, "当前图谱须输出到本地备份子目录")
    require(shortcut.is_symlink() or not shortcut.exists(), "本地快捷方式被普通文件占用")
    with tempfile.TemporaryDirectory(dir=directory) as work:
        link = Path(work) / shortcut.name
        link.symlink_to(path.relative_to(directory))
        link.replace(shortcut)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sql", action="store_true", help="print SELECT statements only")
    parser.add_argument("--output", type=Path, help="new private file, never overwrite an existing snapshot")
    parser.add_argument("--current", action="store_true", help="将本地模板入口指向新生成的私有快照")
    args = parser.parse_args()
    if args.sql:
        print(SQL)
        return
    if not args.output:
        parser.error("use --sql or --output")
    doc = json.loads((BASE / "model-relations.json").read_text(encoding="utf8"))
    verify(doc)
    doc = current(doc)
    data = build(load_rows(sys.stdin), doc)
    render(data, args.output)
    if args.current:
        set_current(args.output)
    print(data["stamp"], "UTC", len(data["nodes"]), "visible CIs,", len(data["edges"]), "visible edges,",
          len(data["candidates"]), "review paths")


if __name__ == "__main__":
    main()
