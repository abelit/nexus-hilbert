"""Build or verify the standalone CMDB handbook. Never write to a database."""
import argparse
import hashlib
import json
import re
import sys
import uuid
from collections import Counter, defaultdict
from copy import deepcopy
from datetime import datetime, timezone
from pathlib import Path

import check_deployment as audit
from resilience import current
from verify_design import BASE, expand, require, triple
from verify_entry_examples import check, exercise

STEM = BASE.parent / "aiops-model-altas-best-practice"
DATA = STEM.with_suffix(".json")
HTML = STEM.with_suffix(".html")
SQL = audit.SQL.replace("COMMIT;", """SET @cutoff=UTC_TIMESTAMP(3);
SELECT 'T',@cutoff;
SELECT 'F',t.name,t.id,a.name,a.id,HEX(IFNULL(a.alias,'')),a.value_type,b.ownership,b.is_required,
 a.is_choice,a.is_list,a.is_reference,IFNULL(x.name,''),a.is_password,a.is_computed,a.is_unique,
 a.is_index,a.is_bool,a.is_file,a.is_link,a.is_dynamic,a.deleted_at IS NOT NULL,b.default_show
FROM c_ci_type_attributes b JOIN c_ci_types t ON t.id=b.type_id JOIN c_attributes a ON a.id=b.attr_id
LEFT JOIN c_ci_types x ON x.id=a.reference_type_id
WHERE t.delete_marker=0 AND b.delete_marker=0 AND a.delete_marker=0 ORDER BY t.id,b.id;
SELECT DISTINCT 'Q', a.name, HEX(q.value)
FROM c_choice_texts q JOIN c_attributes a ON a.id=q.attr_id
WHERE q.delete_marker=0 AND a.delete_marker=0 AND a.is_choice=1
 AND a.name IN ('environment','cluster_role','db_type','run_mode','database_role','engine',
 'lifecycle_status','account_type','cluster_type','runtime_type','host_kind','tenancy',
 'hypervisor_type','platform_type','workload_kind')
ORDER BY a.name,HEX(q.value);
SELECT 'D',r.id,p.name,v.name,c.name,v.id,r.`constraint`,v.propagates_default,v.direction,v.weight_default
FROM c_ci_type_relations r JOIN c_ci_types p ON r.parent_id=p.id JOIN c_ci_types c ON r.child_id=c.id
JOIN c_relation_types v ON v.id=r.relation_type_id
WHERE r.deleted_at IS NULL AND r.delete_marker=0 AND v.deprecated=0 ORDER BY r.id;
COMMIT;""")
KINDS = ("int", "float", "text", "datetime", "date", "time", "json", "bool")
NS = uuid.UUID("8f3c2a1e-5b7d-4c9a-9e21-7d6b4f0a1c23")


def resolve(path):
    """Inputs stay in this design directory; the unified pair lives in its parent."""
    return path if isinstance(path, Path) else BASE / path


def read(name):
    return json.loads(resolve(name).read_text(encoding="utf-8"))


def extract(html, element):
    return json.loads(re.search(fr'<script id="{element}" type="application/json">(.+?)</script>',
                                resolve(html).read_text(), re.S)[1])


def read_rows():
    rows = defaultdict(list)
    for line in sys.stdin:
        tag, *fields = line.rstrip("\n").split("\t")
        rows[tag].append(fields)
    require(rows["T"] and rows["D"] and rows["I"], "需要同一次只读事务的完整结果")
    return rows


def plan_for(plan, case):
    """Reuse the 26 reviewed sets. For additional cases require every directed edge."""
    cid = case["id"]
    known = next((s for s in plan["scenarios"] if s["id"] == cid), None)
    roles = {role: {"model": node["model"], **{k: node["values"][k] for k in audit.ROLE_FIELDS
                                               if k in node["values"]}}
             for role, node in case["nodes"].items()}
    paths = [" ".join((e["src"], e["rule"], e["dst"])) for e in case["edges"]]
    if known:
        for role, required in plan["scenario_roles"].items():
            if role in roles:
                require(required.items() <= roles[role].items(), (cid, role))
        # Preserve multi-hop assertions while checking the newly integrated branches too.
        existing = expand(plan, known)
        require(existing <= {(e["src"], e["rule"], e["dst"]) for e in case["edges"]}, cid)
        paths = [p for group in known["sets"] for p in plan["path_sets"][group]["paths"]] + [
            p for p in paths if tuple(p.split()) not in existing]
    scene = dict(id=cid, name=case["title"], sets=[cid])
    return dict(plan, scenarios=[scene], path_sets={cid: dict(paths=paths)}, scenario_roles=roles)


def site_snapshot(rows, data, plan):
    """Keep schema and counts. No CI IDs, tenant identifiers or real values in the artifact."""
    catalog = read_catalog()
    audit.check_catalog(read("model-relations.json"), catalog)
    current(read("model-relations.json"), catalog)
    audit.validate_inventory(plan, catalog, rows)
    models, rules = data["models"], data["rules"]
    require(len(rows["M"]) == len(models), "模型总数发生变化")
    for m, key, _, group, name, _, _, definition, description, enabled in rows["M"]:
        x = models[m]
        require((key, group, name, enabled, bytes.fromhex(definition).decode(), bytes.fromhex(description).decode())
                == (x["key"], x["group"], x["name"], str(int(x["enabled"])), x["definition"], x["description"]), m)
    require(set(map(tuple, rows["A"])) == {(k, x["parent"]) for k, x in models.items() if x["parent"]}, "继承变化")
    attributes, bindings, ids = {}, defaultdict(dict), {}
    for m, mid, key, aid, alias, vt, owner, required, choice, multi, ref, ref_type, password, compute, unique, index, boolean, file, link, dynamic, historical, show in rows["F"]:
        require(key not in bindings[m], (m, key))
        require(models[m]["ownership"][key] == owner and (key in models[m]["required"]) == (required == "1"), (m, key))
        ids[m] = int(mid)
        bindings[m][key] = int(show)
        flags = ("choice", "list", "reference", "password", "computed", "unique", "index", "bool", "file", "link", "dynamic", "historical_timestamp")
        bits = (choice, multi, ref, password, compute, unique, index, boolean, file, link, dynamic, historical)
        item = dict(id=int(aid), label=bytes.fromhex(alias).decode() or key, type=KINDS[int(vt)],
                    flags=[flag for flag, bit in zip(flags, bits) if bit == "1"])
        if ref_type:
            item["ref_model"] = ref_type
        require(attributes.setdefault(key, item) == item, key)
    for key, val in rows["Q"]:
        attributes[key].setdefault("choices", []).append(bytes.fromhex(val).decode())
    for k, m in models.items():
        require(set(bindings[k]) == set(m["bindings"]), k)
    current_rules = {triple(v): k for k, v in rules.items() if v["channel"] != "投影"}
    require(len(rows["D"]) == len(current_rules), "实体规则数量变化")
    vocabulary = {}
    for rid, src, pred, dst, pid, card, propagate, direction, weight in rows["D"]:
        rule = rules[current_rules[src, pred, dst]]
        require((rule["id"], rule["predicate_id"], rule["constraint"]) ==
                (int(rid), int(pid), ["1:N", "1:1", "M:N"][int(card)]), rid)
        vocabulary[pred] = dict(id=int(pid), direction=direction, propagates_default=propagate == "1",
                                weight_default=float(weight))
    ci = {i: (m, t) for i, m, t, _ in rows["I"]}
    active, inferred = Counter(), Counter()
    for a, p, b, t, _, source, _ in rows["E"]:
        require(a in ci and b in ci and t == ci[a][1] == ci[b][1] and a != b, "端点或租户冲突")
        k = current_rules.get((ci[a][0], p, ci[b][0]), "unmatched")
        active[k] += 1
        if source == "inference":
            inferred[k] += 1
    result = audit.evaluate(plan, rows)
    require(len(rows["Q"]) == sum(len(a.get("choices", [])) for a in attributes.values()) > 0,
            "缺少技术枚举")
    scenes = {}
    for case in data["cases"]:
        if case["id"] == "C00":
            continue
        actual, = audit.evaluate(plan_for(plan, case), rows)["cases"]
        scenes[case["id"]] = actual
    return dict(utc=rows["T"][0][0].replace(" ", "T") + "Z", instances=len(ci), active_edges=len(rows["E"]),
                model_ids=ids, model_counts=Counter(m for m, _ in ci.values()),
                attributes=attributes, default_show={k: [a for a, v in values.items() if v]
                                                    for k, values in bindings.items()},
                vocabulary=vocabulary, active=active, inferred=inferred,
                eligible_pairs=result["pairs"], ignored_edges=result["ignored_edges"],
                direct_placement=result["direct_placement"], scenes=scenes)


def read_catalog():
    return json.loads((BASE.parents[2] / "internal/cmdb/biz/citype/aiops_catalog.json").read_text())


def add_edge(case, src, rule, dst, **facts):
    case["edges"].append(dict(src=src, rule=rule, dst=dst, **facts))


def scene_cards(data):
    """Normalize the four editorial stories to actual model bindings, keys and endpoint directions."""
    raw = extract("aiops-model-atlas.html", "atlas-data")
    templates = data["cases"][-1]["nodes"]
    require(data["cases"][-1]["id"] == "C00", "缺逐项样本")
    models = data["models"]
    cases = []
    for index, old in enumerate(raw["examples"], 1):
        name = old["id"]
        tag = "E0" + str(index)
        title = {"order": "订单履约 · K8s 与 HCI", "payment": "支付受理 · K8s 与 IDC 虚机",
                 "inventory": "库存查询 · 独立容器与虚机", "points": "会员积分 · 公有云 ECS 与托管服务"}[name]
        story = old["story"].replace("k8s_cluster 承载", "统一集群承载").replace("；", "。").replace("环境：", "环境。")
        case = dict(id=tag, title=title, nodes={}, edges=[], spine=old["spine"], story=story,
                    boundary=old["arch"].replace("k8s_cluster", "cluster"), acceptance="按同一环境、有效期、真实调用与接流副本核对影响范围")
        nodes = case["nodes"]
        k8s = name in ("order", "payment")
        public = name == "points"
        originals = old["entities"]
        app = old["spine"][4]
        k_uid = next((v["attrs"]["cluster_uid"] for v in originals if v["model"] == "k8s_cluster"), None)
        namespace = next((v["attrs"]["namespace"] for v in originals if v["model"] == "k8s_namespace"), "")
        for seq, x in enumerate(originals, 1):
            role, m, attrs = x["id"], x["model"], x["attrs"]
            canon = "cluster" if m == "k8s_cluster" else m
            meta = models[canon]
            sid = (tag + "-" + role).lower()
            ident = str(uuid.uuid5(NS, "example:" + canon + ":" + sid))
            if canon == "message_queue":
                x["name"] = x["name"].replace("消息集群", "消息服务")
            node = nodes[role] = dict(model=canon, label=x["name"], values={})
            if m == "k8s_cluster":
                node["identity"] = dict(source_model=m, cluster_uid=k_uid, policy="集群 UID 一致且授权后关联，避免双计")
            key = meta["key"]
            if meta["ownership"][key] == "system":
                node["source_id"] = sid
            value = node["values"]
            for field, val in templates[canon]["values"].items():
                if field in meta["required"] or field in ("observed_at", "source_system", "lifecycle_status", "scope_ref",
                                                            "valid_from_at", "valid_until_at", "role_observed_at", "role_epoch"):
                    value[field] = val.replace("c00", tag.lower()) if isinstance(val, str) else val
            value[key] = ident if "source_id" in node or key == "uuid" else sid
            addr = f"192.0.2.{seq + 8}"
            v = dict(name=x["name"], alias=x["name"], code=sid, external_id=sid, native_id=sid,
                     environment="prod", owner_team=tag.lower() + "-ops", site_ref="east", region="lab-1",
                     failure_domain="east-" + ("b" if role.endswith("02") else "a"))
            if canon == "host":
                v.update(host_kind=attrs["host_kind"], hostname=sid + ".example", ip_address=addr)
                if attrs.get("cpu"):
                    v["cpu_count"] = int(attrs["cpu"].rstrip("c"))
                if attrs.get("mem"):
                    v["mem_total_bytes"] = int(attrs["mem"].rstrip("Gi")) * (1 << 30)
                if attrs["host_kind"] == "virtual_machine":
                    v.update(vm_uuid=ident, hypervisor_type="kvm")
                elif attrs["host_kind"] == "physical_server":
                    v.update(serial_number=sid)
                    v.pop("region")
                else:
                    v.update(tenancy="shared", instance_id=sid, cloud_provider="lab-cloud", cloud_account="demo-member-prod")
            if canon == "cluster":
                v.update(cluster_type="kubernetes" if k_uid and m == "k8s_cluster" else attrs["cluster_type"],
                         cluster_uid=k_uid if m == "k8s_cluster" else sid)
            if canon == "platform":
                v.update(platform_type=attrs["platform_type"], account=attrs.get("account", sid),
                         platform_vendor=attrs["vendor"])
            if canon in ("k8s_node", "k8s_workload", "k8s_namespace"):
                v.update(cluster_uid=k_uid, node_uid=sid, node_name=sid, namespace=namespace,
                         namespace_uid=tag.lower() + "-ns", workload_kind="deployment", desired_replicas=2)
            if canon == "application_service":
                v.update(service_type="internal" if role == app else "external")
            if canon == "deployment_group":
                v.update(service_ref=(tag+"-"+app).lower(), release_ref=sid+"-release", min_ready=2,
                         runtime_kind="kubernetes" if k8s else "container", ha_role="active", rollout_slot="blue")
            if canon == "service_instance":
                v.update(runtime_kind="kubernetes" if k8s else "container", object_generation="12", version="1.8.0")
                if k8s:
                    v.update(pod_uid=sid+"-pod", cluster_uid=k_uid, namespace_uid=tag.lower()+"-ns")
            if canon == "container":
                v.update(container_native_id=sid, image_name=attrs["image"].split(":")[0], image_tag="1.8.0")
                if name == "inventory":
                    node["identity"] = dict(runtime="containerd", policy="当前 runtime_type 枚举不含 containerd，保留来源证据，禁止改写成 docker。")
            if canon == "domain":
                v.update(domain_name=name+".example")
            if canon == "dns_record":
                v.update(dns_name="api."+name+".example", value="192.0.2.101", ttl=60)
            if canon == "service_endpoint":
                v.update(endpoint_kind=attrs["endpoint_kind"], endpoint_protocol=attrs["protocol"].lower(),
                         listen_port=int(attrs["port"]), access_role=attrs["access_role"], route_id=sid)
            if canon == "db_cluster":
                v.update(db_type="mysql", cluster_type="mys-replication", cluster_size=2, cluster_name=sid,
                         replication_mode="async", failover_policy_ref=sid+"-ha")
            if canon == "database":
                primary = attrs["cluster_role"] == "primary"
                v.update(db_name=attrs["db_name"], db_port=3306, db_type="mysql", version="8.0", engine="mysql",
                         cluster_role="primary" if primary else "standby", database_role="rw" if primary else "ro",
                         replication_mode="async", run_mode="rds" if public else "vm")
            if canon in ("message_queue", "cache"):
                v.update(run_mode="cloud-managed" if public else "vm", version="5" if canon == "message_queue" else "7.2",
                         mq_engine="rocketmq")
            if canon == "message_topic":
                v.update(partition_count=int(attrs.get("partitions", 8)), retention_policy=attrs.get("retention", "7d"))
            if canon == "dcim_rack":
                v.update(rack_code=sid, rack_order=seq, u_count=42, free_u_count=20)
            if canon == "monitor_target":
                v.update(collector_ref=attrs["collector"], scrape_job=attrs["job"], refresh_seconds=30)
            if canon == "slo":
                v.update(slo_threshold=99.95, window_seconds=2592000, threshold_unit="percent", sli_query_ref=sid+"-success")
            if canon == "business_journey":
                v.update(operation_code=name)
            value.update({k: val for k, val in v.items() if k in meta["ownership"] and k != key})
            if "uuid" in value:
                value["uuid"] = ident
        for rel in old["relations"]:
            a, b, rule = rel["src"], rel["dst"], rel["rule"]
            if rule == "R127":
                copied = deepcopy(nodes[a])
                a += "-API"
                copied["label"] = title.split(" · ")[0] + " API 可用性"
                copied["values"].update(slo_ref=a.lower(), name=copied["label"], alias=copied["label"],
                                        sli_query_ref=a.lower()+"-technical")
                nodes[a] = copied
            if rule == "R167":
                require(rel["pred"] == "MONITORS" and nodes[b]["values"]["cluster_type"] == "kubernetes", "旧 R167")
                rule = "R151"
            add_edge(case, a, rule, b)
            if rule == "R041":
                nodes[a]["values"]["container_native_id"] = nodes[b]["values"]["container_native_id"]
            if rule == "R077":
                nodes[b]["values"]["mq_scope_ref"] = nodes[a]["values"]["mq_code"]
        if public:
            secondary = next(e["dst"] for e in case["edges"] if e["rule"] == "R064")
            add_edge(case, secondary, "R068", next(k for k, x in nodes.items() if x["model"] == "platform"))
        cases.append(case)
    return cases


def complete_cases(data, plan):
    original = {case["id"]: case for case in data["cases"]}
    reviewed = {s["id"]: s for s in plan["scenarios"]}
    data["cases"] = scene_cards(data) + data["cases"]
    original.update({case["id"]: case for case in data["cases"][:4]})
    for case in data["cases"]:
        cid, nodes, edges = case["id"], case["nodes"], case["edges"]
        if cid == "C00":
            case["independent_pairs"] = True
            for e in edges:
                if "observed_at" in e:
                    e["evidence"] = dict(source="trace", synthetic=True, evidence_id=e["evidence"],
                                         observed_at=e.pop("observed_at"), tenant_id="example",
                                         valid_from="2026-12-20T02:55:00Z", valid_to="2026-12-20T03:05:00Z")
            continue
        def has(rule, src=None, dst=None):
            return any(e["rule"] == rule and (not src or e["src"] == src) and (not dst or e["dst"] == dst)
                       for e in edges)

        def clone(role, sample, key, label=None):
            if role in nodes:
                return
            node = deepcopy(original[sample]["nodes"][key])
            model, fields = node["model"], node["values"]
            meta = data["models"][model]
            sid = (cid + "-" + role).lower()
            identity = str(uuid.uuid5(NS, "example:" + model + ":" + sid))
            for field, val in fields.items():
                if isinstance(val, str):
                    fields[field] = val.replace(sample.lower(), cid.lower()).replace(sample, cid)
            for field, val in dict(name=label, alias=label, code="example-"+sid, uuid=identity,
                                   native_id=sid, external_id="external-"+sid).items():
                if field in fields and val:
                    fields[field] = val
            if "source_id" in node:
                node["source_id"] = sid
                fields[meta["key"]] = identity
            elif meta["key"] not in ("name", "uuid"):
                fields[meta["key"]] = sid
            if model == "host":
                fields.update(hostname=sid+".example", serial_number="LAB-"+sid,
                              ip_address="198.51.100."+str(10 + len(nodes)))
            nodes[role] = node

        if cid.startswith("A"):
            spec = reviewed[cid]
            case.update(boundary=spec["boundary"], acceptance=spec["acceptance"])
            for role in ("domainBiz", "line", "product", "app"):
                clone(role, "A01", role)
            for a, rule, b in (("domainBiz", "R001", "line"), ("line", "R002", "product"),
                               ("product", "R003", "biz"), ("app", "R004", "svc"), ("biz", "R005", "svc")):
                if not has(rule, a, b):
                    add_edge(case, a, rule, b)
            clone("edgeH", "A01", "edgeH", "结算宿主 · " + cid)
            add_edge(case, "ci", "R043", "edgeH")
            # An independent caller site never discloses a managed service's hidden hosts.
            for role in ("region", "idc", "room", "rack"):
                clone(role, "A01", role, "调用方 " + data["models"][original["A01"]["nodes"][role]["model"]]["name"] + " · " + cid)
            for a, rule, b in (("region", "R049", "idc"), ("idc", "R050", "room"), ("room", "R051", "rack")):
                if not has(rule, a, b):
                    add_edge(case, a, rule, b)
            for role, node in nodes.items():
                v = node["values"]
                if v.get("host_kind") == "physical_server" and not v.get("tenancy") and not has("R052", dst=role):
                    add_edge(case, "rack", "R052", role)
            if cid == "A19":
                for a in ("backup", "replica"):
                    nodes[a]["values"].update(runtime_kind="container", ha_role="active")
                    nodes[a]["values"].pop("cluster_uid", None)
                    nodes[a]["values"].pop("namespace_uid", None)
                nodes["backup"]["values"].update(name="西站绿组", alias="西站绿组")
                nodes["replica"]["values"].update(name="西站运行副本", alias="西站运行副本")
        if cid == "A19":
            for token in ("idcB", "roomB", "rackB"):
                clone(token, "B04", token, "东站 · " + token)
            add_edge(case, "region", "R049", "idcB")
            add_edge(case, "idcB", "R050", "roomB")
            add_edge(case, "roomB", "R051", "rackB")
            for e in edges:
                if e["rule"] == "R052" and e["dst"] in ("primaryH", "edgeH"):
                    e["src"] = "rackB"
            nodes["h"]["values"].update(failure_domain="west-b", zone="west-b")
            nodes["idc"]["values"]["name"] = "西区机房 · A19"
        if cid == "B01":
            clone("restore", "B04", "dr", "单机备份恢复组")
            nodes["restore"]["values"].update(dr_strategy="backup_restore", recovery_scope="orders/test/backups")
            add_edge(case, "team", "R184", "restore")
            for order, (rule, token) in enumerate((("R179", "db"), ("R181", "cache"), ("R183", "mq"), ("R177", "dg")), 1):
                add_edge(case, "restore", rule, token, member_site="east", recovery_order=order)
            case["story"] = "按备份恢复顺序保护单库、缓存、消息队列和部署组。保护清单不能证明已配置热备。"
        if cid == "A22":
            clone("bus", "B03", "bus", "托管审计事件 Kafka")
            nodes["bus"]["values"].update(run_mode="cloud-managed")
            add_edge(case, "svc", "R167", "bus")
            add_edge(case, "si", "R186", "bus")
            add_edge(case, "bus", "R175", "pub")
            add_edge(case, "team", "R185", "bus")
            case["story"] = "交易队列与审计 Kafka 是两个独立云资源。集群只登记厂商可见信息，不虚构 Broker。"
        if cid == "B03":
            case["story"] = "Kafka 滚动迁移期间，三个 Broker 分别运行在宿主、独立容器和 Kubernetes 节点。每个成员只有一个直接载体。"
            clone("mqBox", "A03", "box", "Kafka 迁移容器")
            clone("mqNode", "B03", "node", "Kafka 调度节点")
            nodes["mqNode"]["values"].update(node_uid="b03-node-mq", node_name="b03-mq", zone="east-c", failure_domain="east-c")
            nodes["mqBox"]["values"].update(image_name="registry.example/kafka", image_tag="3.8", container_native_id="b03-mq-box")
            nodes["bus"]["values"].pop("run_mode", None)
            nodes["broker2"]["values"]["runtime_kind"] = "container"
            nodes["broker3"]["values"]["runtime_kind"] = "kubernetes"
            for e in edges:
                if e["rule"] == "R171" and e["src"] in ("broker2", "broker3"):
                    e["rule"], e["dst"] = ("R172", "mqBox") if e["src"] == "broker2" else ("R173", "mqNode")
            add_edge(case, "mqBox", "R042", "b2h")
            add_edge(case, "mqNode", "R036", "kc")
            add_edge(case, "mqNode", "R038", "b3h")
        if cid == "E01":
            clone("paymentEndpoint", "E02", "EP-BANK-EXT-01", "外部支付通道入口")
            ep = nodes["paymentEndpoint"]
            ep.update(label="外部支付通道入口")
            ep["values"].update(route_id="e01-external-payment", owner_team="e01-ops")
            add_edge(case, "SVC-ORD-001", "R146", "paymentEndpoint")
            add_edge(case, "paymentEndpoint", "R147", "SVC-PAY-EXT-001")
        if cid == "E03":
            clone("caller", "B01", "caller", "出库校验服务")
            clone("cg", "B01", "cg", "出库校验组")
            clone("ci", "B01", "ci", "出库校验副本")
            clone("edgeH", "B01", "edgeH", "出库物理机")
            for role in ("caller", "cg", "ci", "edgeH"):
                nodes[role]["values"]["environment"] = "prod"
            add_edge(case, "caller", "R011", "cg")
            add_edge(case, "cg", "R012", "ci")
            add_edge(case, "ci", "R043", "edgeH")
            add_edge(case, "RACK-INV-01", "R052", "edgeH")
            add_edge(case, "caller", "R016", case["spine"][4])
        if cid == "A24":
            for role in ("consumerGroup", "consumer", "workerH"):
                clone(role, "B03", role)
            add_edge(case, "worker", "R011", "consumerGroup")
            add_edge(case, "consumerGroup", "R012", "consumer")
            add_edge(case, "consumer", "R043", "workerH")
            add_edge(case, "rack", "R052", "workerH")
        if cid == "A25":
            for role in ("db", "cache", "mq"):
                workload = role + "Work"
                clone(workload, "B03", "work", role + " · 有状态工作负载")
                nodes[workload]["values"].update(workload_kind="statefulset",
                                                 cluster_uid=nodes["kc"]["values"]["cluster_uid"])
                add_edge(case, workload, "R035", "kc")
                add_edge(case, workload, "R034", role+"Si")
        if cid.startswith("B"):
            case["boundary"], case["acceptance"] = {
                "B01": ("物理机直连", "单库直接关联 database，无需占位集群"),
                "B02": ("异步主备", "只对主库记录写流量，切换时核验任期及复制延迟"),
                "B03": ("消息与缓存", "按分区判断同步副本和消费者积压，缓存按角色及仲裁策略判断"),
                "B04": ("跨站灾备", "比较可恢复点与 RPO，演练耗时与 RTO 分开核对。保护范围不证明备用站可接管"),
                "B05": ("组复制", "三成员单写双读，检查多数派与写路由，不构造异步主备边"),
            }[cid]
        svc = case["spine"][4] if "spine" in case else "svc"
        case["root"] = svc
        if "caller" in nodes and "cg" in nodes:
            clone("callerApp", "A01", "app", ("出库应用" if cid == "E03" else "结算应用") + " · "+cid)
            add_edge(case, "callerApp", "R004", "caller")
            if cid == "E03":
                nodes["callerApp"]["values"]["environment"] = "prod"
            add_edge(case, case["spine"][3] if cid == "E03" else "biz", "R005", "caller")
        if "worker" in nodes:
            clone("workerApp", "A01", "app", "库存应用 · "+cid)
            add_edge(case, "workerApp", "R004", "worker")
            add_edge(case, "biz", "R005", "worker")
        if cid.startswith("B"):
            add_edge(case, "biz", "R006", "svc")
            if "dbEntry" in nodes:
                add_edge(case, "svc", "R146", "dbEntry")
            for token in ("mqEntry", "cacheEntry"):
                if token in nodes:
                    add_edge(case, "svc", "R146", token)
            for role, key, target in (("appProbe", "R125", "svc"), ("slo", "R126", "biz"), ("appSlo", "R127", "svc")):
                clone(role, "A01", role)
                add_edge(case, role, key, target)
        for role, node in nodes.items():
            if cid.startswith("E") and "scope_ref" in node["values"]:
                node["values"]["scope_ref"] = cid.lower() + "-prod"
            if node["model"] == "service_instance":
                # Use the actual direct carrier rather than the technology of a sibling.
                route = next((e for e in edges if e["src"] == role and e["rule"] in ("R037","R041","R043","R044")), None)
                if route:
                    runtime = {"R037": "kubernetes", "R041": "container", "R043": "host", "R044": "middleware"}[route["rule"]]
                    node["values"]["runtime_kind"] = runtime
                    if runtime == "container":
                        node["values"]["container_native_id"] = nodes[route["dst"]]["values"]["container_native_id"]
                    for e in edges:
                        if e["rule"] == "R012" and e["dst"] == role:
                            nodes[e["src"]]["values"]["runtime_kind"] = runtime
            if node["model"] in ("monitor_target", "slo"):
                targets = [e["dst"] for e in edges if e["src"] == role and data["rules"][e["rule"]]["predicate"] in ("MEASURES", "MONITORS")]
                require(len(targets) == 1, (cid, role, targets))
                target = nodes[targets[0]]
                node["values"].update(subject_type=target["model"], subject_ref="@"+targets[0])
        for key, device in (("broker2", "b2h"), ("broker3", "b3h"), ("secondary", "dbH")):
            if key in nodes and device in nodes:
                area = nodes[key]["values"]["failure_domain"]
                nodes[device]["values"].update(zone=area, failure_domain=area)
        for e in edges:
            if e["rule"] == "R037" and cid.startswith("E"):
                nodes[e["src"]]["values"]["failure_domain"] = nodes[e["dst"]]["values"]["failure_domain"]
        # All evidence here is deliberately synthetic, separate from live site observations.
        for seq, edge in enumerate(edges, 1):
            rule = data["rules"][edge["rule"]]
            source = rule.get("source") or "示例目录"
            if rule["predicate"] == "CALLS":
                source = "trace"
            edge.pop("evidence", None)
            edge.pop("observed_at", None)
            edge["evidence"] = dict(source=source, evidence_id=f"fixture/{cid}/{seq:03d}",
                                    observed_at="2026-12-20T03:00:00Z", valid_from="2026-12-20T02:55:00Z",
                                    valid_to="2026-12-20T03:05:00Z", tenant_id="example", synthetic=True)
            if rule["predicate"] == "CALLS":
                edge.update(operation="submit", trace_ref=f"example/{cid}/submit", span_scope=rule["src"])
                edge["evidence"].update(window_seconds=300, requests=1200, errors=3)
            if rule["predicate"] == "SUBSCRIBES_TO":
                edge.setdefault("consumer_group", "inventory-"+cid.lower())
            if rule["predicate"] == "ROUTES_TO":
                siblings = [e for e in edges if e["src"] == edge["src"] and e["rule"] == edge["rule"]]
                edge["traffic_percent"] = 100 / len(siblings)
                edge["traffic_scope"] = rule["dst"]
                if edge["rule"] in ("R027", "R028"):
                    edge["operation"] = ("read" if nodes[edge["dst"]]["values"].get("database_role") == "ro"
                                         else "read_write" if edge["rule"] == "R028" else "write")
            if rule["predicate"] == "REPLICATES_TO":
                edge.update(mode="async", lag_seconds=4, epoch="term-7")
            if rule["predicate"] == "DEPENDS_ON":
                edge.update(strength="required", operation="submit")



def deployment(case):
    """Return the principal walk. Edge indices retain stored direction even on reverse walks."""
    links = case["edges"]
    path = [case["root"]]

    def step(tokens, reverse=False, prepend=False):
        a = path[0] if prepend else path[-1]
        t, u = ("dst", "src") if reverse else ("src", "dst")
        for key in tokens.split():
            for e in links:
                if e[t] == a and e["rule"] == key and e[u] not in path:
                    path.insert(0 if prepend else len(path), e[u])
                    return True
        return False

    for k in ("R005", "R003", "R002", "R001"):
        require(step(k, True, True), (case["id"], k))
    if case.get("spine"):
        require(path == case["spine"][:5], case["id"])
        path = case["spine"]
        workload = next((e["dst"] for e in links if e["rule"] == "R033" and e["src"] == path[5]), None)
        if workload:
            path.insert(6, workload)
    else:
        require(step("R011"), case["id"])
        if step("R033"):
            require(step("R034"), case["id"])
        else:
            require(step("R012"), case["id"])
        while step("R037 R041 R043 R044 R038 R042 R087 R045 R047"):
            pass
        if case["nodes"][path[-1]]["model"] == "k8s_node":
            require(case["id"] == "A16", path)
        elif case["nodes"][path[-1]]["model"] == "host":
            require(step("R052", True), path)
    while step("R051 R050 R049", True):
        pass
    hops = []
    for a, b in zip(path, path[1:]):
        idx = next((i for i, e in enumerate(links) if {a, b} == {e["src"], e["dst"]}
                    and e["rule"] != "R006"), None)
        require(idx is not None, (case["id"], a, b))
        hops.append(dict(edge=idx, reverse=links[idx]["dst"] == a))
    case.update(spine=path, hops=hops)



def branch_walks(case):
    """Only traverse listed, typed edges. Each alternate path is a reading aid, never a new relation."""
    edges, nodes = case["edges"], case["nodes"]
    walks = []
    prefix = case["spine"][:5]
    # Reverse the physical location and protection lookup, without reversing a stored edge.
    up = {"R049", "R050", "R051", "R052", "R177"}
    allowed = set("""R011 R012 R016 R017 R033 R034 R035 R036 R037 R038 R041 R042 R043 R044 R045 R046 R047
        R048 R058 R059 R060 R061 R063 R064 R065 R066 R067 R068 R069 R070 R071 R072 R073 R076 R077
        R086 R087 R088 R089 R090 R091 R092 R093 R094 R095 R096 R130 R146 R147 R166 R167 R169 R170 R171
        R172 R173 R175 R177 R178 R179 R180 R181 R182 R183""".split())
    adjacency = defaultdict(list)
    for i, e in enumerate(edges):
        k, a, b = e["rule"], e["src"], e["dst"]
        if k in allowed:
            adjacency[a].append((b, i, False))
        if k in up or (k == "R016" and b == case["root"]):
            adjacency[b].append((a, i, True))

    def visit(path, hops):
        last = path[-1]
        choices = [(b, i, rev) for b, i, rev in adjacency[last] if b not in path]
        if len(path) == 5:
            choices = [(b, i, rev) for b, i, rev in choices if edges[i]["rule"] != "R017"]
        if any(edges[i]["rule"] == "R033" for _, i, _ in choices):
            choices = [(b, i, rev) for b, i, rev in choices if edges[i]["rule"] != "R012"]
        for b, i, rev in choices:
            visit(path + [b], hops + [dict(edge=i, reverse=rev)])
        if choices or len(path) < 6 or path == case["spine"]:
            return
        rules = [edges[h["edge"]]["rule"] for h in hops]
        kind = ("灾备" if "R177" in rules else "复制" if "R064" in rules else
                "被调用" if "R016" in rules and hops[4]["reverse"] else "调用" if "R016" in rules else
                "访问" if "R146" in rules else "平台" if any(k in rules for k in ("R035","R036","R046","R047")) else
                "部署" if "R011" in rules else "依赖")
        labels = [a for a in path[5:] if nodes[a]["model"] in
                  ("service_instance", "database", "mq_broker", "host", "cache_mw_instance", "deployment_group", "cluster")]
        via = list(dict.fromkeys([path[5], *labels, path[-1]]))
        walks.append(dict(title=kind + " · " + " / ".join(via), spine=path, hops=hops))

    visit(prefix, case["hops"][:4])
    case["branches"] = walks
    require(len({w["title"] for w in walks}) == len(walks), (case["id"], "重名分支"))
    for walk in [case, *walks]:
        require(len(walk["hops"]) == len(walk["spine"]) - 1, case["id"])
        for i, hop in enumerate(walk["hops"]):
            e = edges[hop["edge"]]
            ends = [e["src"], e["dst"]]
            require(walk["spine"][i:i+2] == (ends[::-1] if hop["reverse"] else ends), case["id"])


def snapshot_key(data, plan):
    # Refresh site statistics if any role, matching criteria or directed edge has changed.
    inputs = [data["models"], data["rules"]]
    for c in data["cases"][:-1]:
        fixture = plan_for(plan, c)
        inputs.append((c["id"], c["title"], fixture["scenario_roles"], fixture["path_sets"]))
    return hashlib.sha256(json.dumps(inputs, sort_keys=True, ensure_ascii=False).encode()).hexdigest()


def validate_cases(data, plan):
    models, rules, site = data["models"], data["rules"], data["site"]
    refs, covered, totals = set(), set(), Counter()
    for case in data["cases"]:
        cid, nodes = case["id"], case["nodes"]
        catalog = cid == "C00"
        used, pairs, incident = set(), set(), defaultdict(set)
        fixtures, facts = {}, []
        instant = datetime(2026, 12, 20, 3, tzinfo=timezone.utc)
        for role, n in nodes.items():
            val, model = n["values"], n["model"]
            fixtures[role] = ("example".encode().hex().upper(), {"model": model})
            m = models[model]
            require(set(m["required"]) <= val.keys() <= m["ownership"].keys(), (cid, role, val.keys() - m["ownership"].keys()))
            key = (model, val[m["key"]])
            require(key not in refs and key[1], key)
            refs.add(key)
            if m["ownership"][m["key"]] == "system":
                require(str(uuid.uuid5(NS, f"example:{model}:{n['source_id']}")) == key[1], (cid, role))
            for name, value in val.items():
                attr = site["attributes"][name]
                require("password" not in attr["flags"], (model, name))
                if "choice" in attr["flags"]:
                    require(value in attr.get("choices", []), (cid, role, name, "枚举未核实"))
                if isinstance(value, str) and value.startswith("@"):
                    target = nodes[value[1:]]["model"]
                    require(attr.get("ref_model", target) == target, (cid, role, name))
                elif "list" in attr["flags"]:
                    require(isinstance(value, list), (cid, role, name))
                elif attr["type"] in ("int", "float"):
                    require(type(value) is int or (type(value) is float and attr["type"] == "float"), (cid, role, name))
                elif attr["type"] in ("datetime", "date"):
                    datetime.fromisoformat(value)
                else:
                    require(isinstance(value, str), (cid, role, name))
        for e in case["edges"]:
            a, b, k = e["src"], e["dst"], e["rule"]
            r = rules[k]
            require(a != b and (nodes[a]["model"], nodes[b]["model"]) == (r["src"], r["dst"]), (cid, a, k, b))
            require((a, k, b) not in used, (cid, a, b))
            used.add((a, k, b))
            incident[a].add(b)
            incident[b].add(a)
            totals[r["channel"]] += 1
            if r["channel"] != "投影":
                require((a, b) not in pairs, (cid, a, b))
                pairs.add((a, b))
            if catalog:
                continue
            covered.add(k)
            ev = e["evidence"]
            require(ev["synthetic"] and ev["source"] and ev["evidence_id"] and
                    ev["valid_from"] <= ev["observed_at"] < ev["valid_to"], (cid, k))
            if r["channel"] == "投影":
                facts.append(dict(rule=k, src_ci_id=a, dst_ci_id=b, consumer_group=e.get("consumer_group"), **ev))
            if r["predicate"] == "CALLS":
                require(ev["source"] == "trace" and ev["window_seconds"] > 0, cid)
            if k == "R011":
                require(nodes[b]["values"]["service_ref"] == nodes[a]["values"][models["application_service"]["key"]], cid)
            if k in ("R035", "R036", "R039"):
                cl, item = (a, b) if k == "R039" else (b, a)
                x, y = (nodes[t]["values"] for t in (cl, item))
                require(x["cluster_type"] == "kubernetes" and x["cluster_uid"] == y["cluster_uid"], (cid, cl, item))
        if catalog:
            continue
        require({"R001","R002","R003","R004","R005","R011","R012","R016"} <= {k for _, k, _ in used}, cid)
        for a, node in nodes.items():
            if node["model"] == "service_instance":
                require(sum(s == a and k in {"R037", "R041", "R043", "R044"} for s, k, _ in used) == 1, (cid, a))
        visited, todo = set(), [case["root"]]
        while todo:
            x = todo.pop()
            visited.add(x)
            todo.extend(incident[x] - visited)
        require(visited == nodes.keys(), (cid, nodes.keys() - visited))
        projections = audit.project({r["key"]: r for r in plan["target_patterns"]}, fixtures, facts, instant)
        require(sum(map(len, projections.values())) == len(facts), cid)
        deployment(case)
        branch_walks(case)
        fixture = plan_for(plan, case)
        sample = deepcopy(case)
        for e in sample["edges"]:
            e["observed_at"] = e["evidence"]["observed_at"]
        exercise(fixture, sample, rules)
        case["checks"] = fixture["path_sets"][cid]["paths"]
        totals["checks"] += len(case["checks"])
        totals["scenarios"] += 1
    require(covered == {k for k in rules if k.startswith("R")}, rules.keys() - covered)
    return dict(nodes=len(refs), stored=totals["主图"] + totals["存量"], projections=totals["投影"],
                scenarios=totals["scenarios"], checks=totals["checks"], scenario_rules=len(covered),
                business_storage_differences=[k for k, r in rules.items() if r["channel"] == "主图"
                                              and r["cardinality"] != r["constraint"]])



GUIDANCE = {
    "identity": [
        ["模型身份", "以模型代码和唯一键查重，关联同一租户、环境、站点及有效时间内的对象。系统主键由来源三元组生成。IP、别名、相同端口或相似名称只能形成待确认线索。"],
        ["Kubernetes", "规范技术集群为 cluster 且 cluster_type=kubernetes。R035、R036 指向该集群，R039 从集群指向命名空间。k8s_cluster 保留来源身份，核准集群 UID 后映射，禁止双计。集群监控用 R151。"],
        ["规则身份", "R 编号为字典键，# 表示本次快照的实体规则 ID。R167 对应 #239，表示应用服务依赖消息集群。R020 对应 #185，DNS 解析归入主图。#145 是人员管理账号，R145 是副本调用投影。实体边按模型三元组匹配当前 ID。"],
        ["基数和生命周期", "按规则的 cardinality 校验业务基数，constraint 是实际表约束。R043 稳定期只允许一个直接宿主，R054 仍受 1:1 限制。换代或漂移时结束旧关系有效期，保留历史与来源，禁止自动删边、并模或放宽约束。"],
        ["继承与存量", "bindings 是直接绑定，ownership 给出含继承的有效字段。父类型不等于运行实例的宿主。存量边单列，保留历史追溯，未声明端点的模型不补造关联。角色名只在单个用例内有效，C00 中每一对独立解释。"],
    ],
    "decisions": [
        ["目录、部署与运行", "业务域到产品按 R001–R003 归属。应用和业务服务分别用 R004、R005 指向应用服务，R006 单列业务依赖。发布清单建立 R011，R012 标记成员，K8s 再核对 R033、R034 的工作负载与代次。"],
        ["宿主与可见边界", "实例仅选节点、独立容器、主机或中间件一个直接载体。核实虚机到物理机用 R045，平台和资源池另查管理关系。公有云、托管节点在最后可见对象停止。位置从机柜指向设备，反查时不反写边。"],
        ["单库与高可用", "应用服务按实际消费对象选择 R059 单库或 R058 集群，逻辑库用 R076 声明范围。用 R063 表示成员，R064 仅记录有证据的源库向副本复制。读写入口、实际写主、任期、复制模式、延迟和仲裁分别判定。"],
        ["缓存与消息", "R060、R061 指向独立缓存、队列。R166、R167 区分缓存集群、消息集群，按规范身份消重。R169 表示 Broker 成员，R170 表示主题。R078–R081 发布与订阅由证据投影，消费必须提供消费组。"],
        ["调用、路由与连接", "R017 声明依赖，R016 需要源端、目标端、操作和时间窗。R018、R145 按 Trace 和代次消重。DNS、路由、连接和成员边均不能替代调用。影响分析反查调用者，沿实际接流路径核对业务 SLI。"],
        ["保护与接管", "R177–R183 只定义保护范围。按站点及恢复次序记录依赖，核查最近恢复点、备站容量、隔离旧主、演练耗时和入口切换。双活、蓝绿、冷备分别判断，禁止凭保护边发起切换。"],
        ["观测与责任", "MONITORS 和 MEASURES 的源对象各自只认领一个主对象。R126、R127 分开业务目标和技术目标。分辨采集故障、服务故障与业务损失，团队关系只用于归属、通知和升级。"],
    ],
    "replay": [
        ["E01", "副本退出", "两个副本的 min_ready 为 2。退出一个且没有替补，1 < 2。先标记容量不足，再查路由权重、错误率和下单成功率。零权重副本退出不直接判业务中断。"],
        ["B02", "主备换主", "在 T 前后分别取写入口、任期和复制方向，结束旧主关系再启用新任期。双写、只读、复制落后或写主未证实均停止自动判定，检查真实写请求。"],
        ["B03", "分区积压", "副本因子 3、minISR 为 2。acks=all 时 ISR 降到 1 需核查写失败。消费组积压要另查延迟、重试和死信，不能反推生产者中断。"],
        ["B04", "灾备演练", "示例时刻 03:00:00 UTC 与恢复点 02:59:40 相差 20 秒，低于 RPO 60 秒。RTO 900 秒须用业务恢复耗时验证。缺演练起止时间时保持待确认。"],
        ["B05", "组复制", "三成员单写。按多数派、成员健康及实际写入口检查，成员归属不生成两条虚构的异步复制边。"],
        ["A16", "托管节点", "节点是本场景的合法终点。厂商不可见的物理机与机柜标记不适用，任何补造的宿主关系都应使测试失败。"],
    ],
    "implementation": [
        ["P0 · 读取和比对", "解析 atlas-data，先核对版本、模型代码、唯一键、字段归属、规则三元组与环境 ID。对照 internal/cmdb/biz/citype 的 aiops_catalog.json 和 aiops_resilience.json。冲突立即停写并输出差异。"],
        ["P0 · 补证试点", "选一条经认领的应用服务，核实业务目录、发布记录、部署组、实例代次、实际宿主与服务端点。证据缺失、推断、过期、权限过滤分开反馈。不得用示例、候选或技术投影回填现场。"],
        ["P1 · 实例与关系", "复用 internal/cmdb/biz/ci/semantic_validation.go、lineage_checks.go 和现有路由。保留鉴权与租户隔离。dry_run 先预检来源字段，确认正式身份后再维护人工字段与允许的实体边。核对请求级错误、幂等和并发换代。"],
        ["P1 · 检索与观测", "按同一实例 ID 连接上下游。展示证据、方向、时间、缺口与可见边界。动态投影只在查询层复核。用业务服务、应用服务和实例三个入口做权限及回放测试，确认图外对象不可被越权读取。"],
        ["P2 · 发布与回滚", "改动前备份并验证恢复，先隔离验证再灰度。保留变更批次、前值、来源和有效期，按批次恢复前值与读路径。不得覆盖后续合法写入。对比模型、属性、规则、实例和关系摘要。人工复核前不自动抑制告警或执行恢复。"],
    ],
    "routes": [
        "GET /api/v1/cmdb/instances/{id}/lineage",
        "POST /api/v1/cmdb/projection/v1/batches",
        "POST /api/v1/cmdb/instances",
        "PUT /api/v1/cmdb/instances/{id}",
        "POST /api/v1/cmdb/ci-relations/{first}/{second}",
    ],
    "prompt": "从本文件 script#atlas-data 读取 JSON。按 models、site.attributes、rules 校验目标环境，按 cases[].checks 重放同租户、同代次、同时间窗的有向路径。先输出阻断项和证据清单，再给出兼容实现、负例、灰度及回滚步骤。分别报告示例结果、现场缺口和待确认投影。不得自动导入样例、猜测关系、删除存量、跨租户连边或执行恢复。"
}


def reconcile(data):
    """Audit the historical target page by ID and semantics. Do not expose a second writable catalog."""
    old = extract("aiops-model-atlas.html", "atlas-data")
    models, rules = data["models"], data["rules"]
    old_rules = {r["key"]: r for r in old["relations"]}
    different = sorted(k for k, r in old_rules.items()
                       if triple(r) != triple(rules[k]) or r["channel"] != rules[k]["channel"])
    require(different == ["R035", "R036", "R039", "R167"], "旧图变化，需要复核规则映射")
    require(triple(rules["R151"]) == ("monitor_target", "MONITORS", "cluster"), "R151")
    require(rules["R167"]["id"] == 239 and rules["R020"]["id"] == 185, "规则编号漂移")
    fields = [("zh", "name"), ("key", "key"), ("layer", "layer"),
              ("definition", "definition"), ("description", "description")]
    changed = sorted(k for k, m in old["models"].items() if any(m[a] != models[k][b] for a, b in fields))
    migrated = [k for k, r in old_rules.items() if r["action"] == "拟增规则"]
    require(all(rules[k].get("id") for k in migrated), "规划状态与实体规则冲突")
    ids = {r["id"] for r in rules.values() if "id" in r}
    retired = {k: [i for i in r["rule_ids"] if i not in ids]
               for k, r in old_rules.items() if len(r.get("rule_ids", [])) > 1}
    require(all(len(v) == 1 and rules[k]["id"] in old_rules[k]["rule_ids"]
                for k, v in retired.items()), "旧规则重复 ID 未消解")
    mismatch = sorted({e["rule"] for e in old["diagram"]["edges"]
                       if (e["kind"] == "main") != (rules[e["rule"]]["channel"] == "主图")})
    return dict(added_models=sorted(models.keys() - old["models"].keys()), revised_models=changed,
                corrected_rules=different, corrected_diagram_channels=mismatch, obsolete_ids=retired,
                already_configured=migrated, obsolete_ids_policy="只用于审查差异。禁止按旧 ID 写入。",
                remap="历史 K8s 监控示例按语义改用 R151。仅在 UID 已核准时映射规范集群。")


def build(refresh):
    data = check()
    require(extract("entry-examples.html", "example-data") == data, "录入手册未同步")
    base = extract("cmdb-atlas.html", "data")
    require({m["code"] for m in base["models"]} == set(data["models"]), "模型图与字典不一致")
    require(len(base["rules"]) == len(data["rules"]), "规则数量")
    for r in base["rules"]:
        x = data["rules"][r["key"]]
        require(triple(x) == triple(r) and x["channel"] == r["channel"], r["key"])
    plan = current(read("model-relations.json"))
    complete_cases(data, plan)
    site = site_snapshot(read_rows(), data, plan) if refresh else read(DATA)["site"]
    digest = snapshot_key(data, plan)
    if refresh:
        site["basis_sha256"] = digest
    require(site.get("basis_sha256") == digest, "模型、规则或场景已变更，需要刷新现场汇总")
    require(set(site["model_ids"]) == set(data["models"]), "需要重新核验现场模型")
    data.update(schema_version="1.0", guide=base["guide"], site=site, guidance=GUIDANCE,
                reconciliation=reconcile(data),
                inputs=["aiops-model-atlas.html", "cmdb-atlas.html", "entry-examples.html",
                        "model-relations-current.json", "entry-examples.json"],
                contract=dict(source="现场只读结构与汇总，未接入外部投影证据。每个示例是独立合成数据。",
                              keys="models[code]、site.attributes[field]、rules[rule]、cases[].nodes[role]",
                              orientation="edges[].src → dst。hops[].edge 是从零开始的边下标，reverse 仅表示阅读方向。",
                              snapshot="site.active 为有效边数，eligible_pairs 为主图去重候选实例对，不能证明业务可用。",
                              evidence="示例租户 example，观测窗口 [valid_from,valid_to)，时间为 UTC。附加证据为示例上下文，不是关系写入字段。",
                              writes="curated 人工维护，source_owned 来源同步，system 系统生成。@ 引用替换为已核实的真实标识。"))
    data["validation"] = validate_cases(data, plan)
    require(set(site["scenes"]) == {c["id"] for c in data["cases"][:-1]}, "现场场景不匹配")
    for c in data["cases"][:-1]:
        require(len(c["checks"]) == site["scenes"][c["id"]]["paths"], c["id"])
    order = ("schema_version", "scope", "contract", "inputs", "validation", "reconciliation",
             "guidance", "layers", "guide", "models", "rules", "site", "cases")
    require(set(order) == set(data), "统一字典出现未编目的字段")
    return {k: data[k] for k in order}


def encode(data):
    # Stable record boundaries keep individual CI examples and rules reviewable in a diff.
    def compact(x):
        return json.dumps(x, ensure_ascii=False, separators=(",", ":")).replace("<", r"\u003c")

    def block(o, depth):
        if depth and (not isinstance(o, (dict, list)) or len(compact(o)) < 900 or depth >= 4):
            return compact(o)
        if isinstance(o, dict):
            return "{\n" + ",\n".join(compact(k) + ":" + block(v, depth+1) for k, v in o.items()) + "\n}"
        return "[\n" + ",\n".join(block(x, depth+1) for x in o) + "\n]"
    return block(data, 0) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--refresh", action="store_true", help="read a fresh MySQL snapshot from stdin")
    modes.add_argument("--render", action="store_true", help="reuse existing site summary and replace embedded data")
    modes.add_argument("--sql", action="store_true", help="print read-only MySQL collector")
    args = parser.parse_args()
    if args.sql:
        print(SQL)
        return
    data = build(args.refresh)
    encoded = encode(data)
    page = HTML.read_text(encoding="utf-8")
    start = '<script id="atlas-data" type="application/json">'
    require(page.count(start) == 1, "统一数据块缺失或重复")
    before, rest = page.split(start)
    _, after = rest.split("</script>", 1)
    output = before + start + encoded + "</script>" + after
    if args.refresh or args.render:
        DATA.write_text(encoded, encoding="utf-8")
        HTML.write_text(output, encoding="utf-8")
    require(DATA.read_text() == encoded and HTML.read_text() == output, "统一字典或 HTML 不同步")
    require(extract(HTML, "atlas-data") == data, "页面反序列化不一致")
    print("integrated", data["validation"], "site", data["site"]["utc"])


if __name__ == "__main__":
    main()

