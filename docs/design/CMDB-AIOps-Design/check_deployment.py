"""Read-only MySQL inventory and path checks. Feed --sql to mysql -BN, then pipe TSV here."""
import argparse
import json
import sys
from datetime import datetime, timezone
from collections import Counter, defaultdict

from resilience import current
from verify_design import BASE, expand, require, triple, verify

ROLE_FIELDS = ("host_kind", "tenancy", "cluster_type", "platform_type", "service_type")
# Old CIs often have no props_json. Prefer indexed values and leave conflicting values unresolved.
ROLE_VALUES = ",\n".join(
    f"""CASE WHEN COUNT(DISTINCT IF(a.name='{name}',v.value,NULL))<=1 THEN COALESCE(
 MAX(IF(a.name='{name}',v.value,NULL)),
 JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(i.props_json),i.props_json,'{{}}'),'$.{name}'))) END"""
    for name in ROLE_FIELDS)

SQL = """
SET SESSION time_zone = '+00:00';
SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ;
START TRANSACTION WITH CONSISTENT SNAPSHOT, READ ONLY;
SELECT 'M',t.name,k.name,IFNULL(s.name,''),IFNULL(g.name,''),t.alias,
 CHAR_LENGTH(TRIM(IFNULL(t.definition,'')))>0,CHAR_LENGTH(TRIM(IFNULL(t.description,'')))>0,
 HEX(t.definition),HEX(t.description),t.enabled
FROM c_ci_types t
LEFT JOIN c_attributes k ON k.id=t.unique_id
LEFT JOIN c_attributes s ON s.id=t.show_id
LEFT JOIN c_ci_type_group_items i ON i.type_id=t.id AND i.deleted_at IS NULL AND i.delete_marker=0
LEFT JOIN c_ci_type_groups g ON g.id=i.group_id AND g.deleted_at IS NULL AND g.delete_marker=0
WHERE t.deleted_at IS NULL AND t.delete_marker=0;
SELECT 'B',t.name,a.name,a.value_type,a.is_unique,b.is_required,b.ownership,b.default_show
FROM c_ci_type_attributes b JOIN c_ci_types t ON t.id=b.type_id JOIN c_attributes a ON a.id=b.attr_id
WHERE b.deleted_at IS NULL AND b.delete_marker=0 AND a.deleted_at IS NULL AND a.delete_marker=0
 AND t.deleted_at IS NULL AND t.delete_marker=0;
SELECT 'A',c.name,p.name FROM c_ci_type_inheritance i
JOIN c_ci_types c ON c.id=i.child_id JOIN c_ci_types p ON p.id=i.parent_id
WHERE i.deleted_at IS NULL AND i.delete_marker=0 AND p.deleted_at IS NULL AND c.deleted_at IS NULL;
SELECT 'R',p.name,v.name,c.name,r.`constraint`,v.propagates_default,v.weight_default,v.direction
FROM c_ci_type_relations r JOIN c_ci_types p ON p.id=r.parent_id
JOIN c_ci_types c ON c.id=r.child_id JOIN c_relation_types v ON v.id=r.relation_type_id
WHERE r.deleted_at IS NULL AND r.delete_marker=0 AND p.deleted_at IS NULL AND c.deleted_at IS NULL
 AND v.deleted_at IS NULL AND v.deprecated=0;
SELECT 'I',i.id,t.name,HEX(i.tenant_id),
 JSON_ARRAY(__ROLE_VALUES__)
FROM c_cis i JOIN c_ci_types t ON t.id=i.type_id
LEFT JOIN c_value_index_texts v ON v.ci_id=i.id AND v.deleted_at IS NULL AND v.delete_marker=0
LEFT JOIN c_attributes a ON a.id=v.attr_id AND a.delete_marker=0
WHERE i.deleted_at IS NULL AND i.delete_marker=0 AND t.deleted_at IS NULL AND t.delete_marker=0
GROUP BY i.id,t.name,i.tenant_id;
SELECT 'E',r.first_ci_id,v.name,r.second_ci_id,HEX(r.tenant_id),
 r.observed_at IS NOT NULL,IFNULL(r.evidence_source,''),IFNULL(r.stance,'')
FROM c_ci_relations r JOIN c_relation_types v ON v.id=r.relation_type_id
WHERE r.deleted_at IS NULL AND r.delete_marker=0 AND v.deleted_at IS NULL AND v.deprecated=0
 AND (r.valid_from IS NULL OR r.valid_from<=NOW()) AND (r.valid_to IS NULL OR r.valid_to>NOW())
 AND (r.observed_at IS NULL OR r.observed_at<=NOW());
COMMIT;
""".replace("__ROLE_VALUES__", ROLE_VALUES)

def check_catalog(doc, catalog):
    verify(doc)
    ext = {m["name"] for m in catalog["extensions"]}
    require(len(ext) == len(catalog["extensions"]) == 17 and ext <= {m["code"] for m in doc["existing_models"]},
            "存量扩展编码或数量错误")
    require(Counter(r["action"] for r in doc["target_patterns"]) ==
            {"拟增规则": 59, "现有规则": 45, "拟增投影": 62}, "评审分类有变")
    intended = {m["code"]: m for m in doc["proposed_objects"]}
    require(len(catalog["models"]) == len(intended) == 14, "14 个新模型")
    require({m["name"] for m in catalog["models"]} == set(intended), "新增编码")
    attrs = {a["name"]: a for a in catalog["attributes"]}
    require(len(attrs) == len(catalog["attributes"]), "属性名重复")
    for m in catalog["models"]:
        plan = intended[m["name"]]
        for key, field in [("alias", "zh"), ("layer", "layer"), ("key", "suggested_key"),
                           ("definition", "definition"), ("description", "description")]:
            require(m[key] == plan[field], (m["name"], key))
        require(attrs[m["key"]]["kind"] == "key", m["key"])
    for m in catalog["models"] + catalog["extensions"]:
        require(set(m["fields"] + catalog["shared"]) <= attrs.keys(), m["name"])
    required = {r["key"]: (*triple(r), r["rule_cardinality"]) for r in doc["target_patterns"]
                if r["action"] == "拟增规则"}
    actual = {r["id"]: (*triple(r), r["cardinality"]) for r in catalog["rules"]}
    require(actual == required and len(catalog["rules"]) == len(required) == 59, "主图规则偏离评审稿")


def validate_inventory(doc, catalog, rows):
    models = {m[0]: m[1:] for m in rows["M"]}
    require(len(models) == len(rows["M"]), "模型编码重复或分组不唯一")
    fields = {(t, name): detail for t, name, *detail in rows["B"]}
    # Inheritance is transitive. Direct bindings take precedence.
    parents = defaultdict(list)
    for child, parent in rows["A"]:
        parents[child].append(parent)

    def bound(t, name):
        pending, seen = [t], set()
        while pending:
            current = pending.pop()
            if (current, name) in fields:
                return fields[current, name]
            seen.add(current)
            pending.extend(p for p in parents[current] if p not in seen)
        return []

    expected = {m["code"] for m in doc["existing_models"] + doc["proposed_objects"]}
    for code in expected:
        require(code in models and models[code][4:6] == ["1", "1"], f"{code} 缺模型或说明")
    for m in catalog["models"]:
        code = m["name"]
        got = models[code]
        require(got[:4] == [m["key"], "name", m["group"], m["alias"]] and got[8] == "1", code)
        require([bytes.fromhex(x).decode() for x in got[6:8]] ==
                [m["definition"], m["description"]], f"{code} 文案有变")
        owner = "curated" if code in ("business_journey", "slo") else "system"
        require(fields[code, m["key"]][:4] == ["2", "1", "1", owner], m["key"])
    attrs = {a["name"]: a["kind"] for a in catalog["attributes"]}
    for m in catalog["models"] + catalog["extensions"]:
        for name in m["fields"] + (catalog["shared"] if "key" in m else []):
            key = (m["name"], name)
            vt = {"int": "0", "float": "1", "text": "2", "datetime": "3"}[attrs[name]]
            require(bound(*key)[:1] == [vt], f"缺绑定或类型冲突 {key}")
    rules = defaultdict(list)
    for src, p, dst, cardinality, propagates, weight, direction in rows["R"]:
        rules[src, p, dst].append(cardinality)
        if p in ("ROUTES_TO", "USES", "RESOLVES_TO"):
            require(propagates == "0" and float(weight) == 0 and direction == "dst_to_src", p)
    require(rules.get(("members", "MANAGES", "accounts")) == ["2"], "人员账号管理关系")
    checked = 0
    for r in doc["target_patterns"]:
        if r["action"] == "拟增投影":
            continue
        cardinality = {"1:N": "0", "1:1": "1", "M:N": "2"}[r["rule_cardinality"]]
        found = rules.get(triple(r), [])
        require(found and set(found) == {cardinality}, (r["key"], found, cardinality))
        checked += 1
        if r["action"] == "拟增规则":
            require(len(found) == 1, f"新增规则重复 {r['key']}")
    return {"models": len(models), "documented": len(expected), "rules": len(rows["R"]),
            "physical": checked, "duplicate_triples": sum(len(x) > 1 for x in rules.values())}


def path_exists(pattern, edges):
    parts = pattern.split()
    ends = None
    for start, token, end in zip(parts[::2], parts[1::2], parts[2::2]):
        pairs = edges.get((start, token, end), ())
        if token.startswith("-"):
            pairs = ((b, a) for a, b in edges.get((end, token[1:], start), ()))
        ends = {b for a, b in pairs if ends is None or a in ends}
        if not ends:
            return False
    return True


def project(rules, nodes, facts, now):
    """Read previously approved, time-bounded evidence. No SQL writes or heuristic matching."""
    links = defaultdict(set)
    owners = {}
    for n, fact in enumerate(facts, 1):
        key = fact["rule"]
        rule = rules[key]
        label = f"证据第 {n} 行 {key}"
        require(rule["action"] == "拟增投影", label + " 禁止替代主图规则")
        require(all(isinstance(fact.get(k), str) and fact[k].strip()
                    for k in ("source", "evidence_id", "tenant_id")), label + " 来源不完整")
        start, observed, end = [datetime.fromisoformat(fact[k].replace("Z", "+00:00"))
                                for k in ("valid_from", "observed_at", "valid_to")]
        require(all(t.tzinfo for t in (start, observed, end)) and start < end,
                label + " 缺时区或有效区间非法")
        if not (start <= now < end and observed <= now):
            continue
        a, b = str(fact["src_ci_id"]), str(fact["dst_ci_id"])
        scope = fact["tenant_id"].encode().hex().upper()
        require(a != b and all(i in nodes and nodes[i][0] == scope for i in (a, b)), label + " 端点或租户错误")
        require((nodes[a][1]["model"], nodes[b][1]["model"]) == (rule["src"], rule["dst"]),
                label + " 端点方向或类型不匹配")
        if rule["predicate"] in ("MONITORS", "MEASURES"):
            require(owners.setdefault(a, b) == b, label + " 同时指向多个主对象")
        if rule["predicate"] == "SUBSCRIBES_TO":
            require(str(fact.get("consumer_group") or "").strip(), label + " 缺消费组")
        links[key].add((a, b))
    return links


def connected(edges, matched):
    """Find one assignment of CI IDs shared across every branch in a scenario."""
    remaining = sorted(edges, key=lambda e: len(matched.get(e, ())))
    if any(not matched.get(e) for e in remaining):
        return False
    budget = 100000

    def join(todo, ids):
        nonlocal budget
        if not todo:
            return True
        edge = max(todo, key=lambda e: (e[0] in ids) + (e[2] in ids))
        a, _, b = edge
        rest = [e for e in todo if e != edge]
        for i, j in sorted(matched[edge]):
            budget -= 1
            if budget < 0:
                return None
            if ids.get(a, i) != i or ids.get(b, j) != j:
                continue
            found = join(rest, {**ids, a: i, b: j})
            if found is not False:
                return found
        return False

    return join(remaining, {})



def evaluate(doc, rows, facts=()):
    """Match directed instance pairs inside one tenant. Never equate a path with a service impact."""
    roles = doc["scenario_roles"]
    props = ROLE_FIELDS
    nodes = {i: (scope, {"model": t, **dict(zip(props, json.loads(data)))})
             for i, t, scope, data in rows["I"]}
    require(nodes and len(nodes) == len(rows["I"]), "实例数据缺失或重复")
    candidates = defaultdict(set)
    observed = Counter()
    ignored = 0
    for a, p, b, scope, has_time, source, stance in rows["E"]:
        if (source not in {"legacy", "manual", "discovery", "manager", "import", "system:ipam", "collector:autodiscovery"}
                or stance not in ("", "asserted", "positive")
                or (p == "CALLS" and (source == "legacy" or has_time != "1"))):
            ignored += 1
            continue
        if a == b or any(i not in nodes or nodes[i][0] != scope for i in (a, b)):
            ignored += 1
            continue
        key = (nodes[a][1]["model"], p, nodes[b][1]["model"])
        candidates[key].add((a, b))
        if has_time == "1" and source:
            observed[key] += 1
    matched = {}
    rules = {r["key"]: r for r in doc["target_patterns"]}
    links = project(rules, nodes, facts, datetime.now(timezone.utc))
    for case in doc["scenarios"]:
        for a, k, b in expand(doc, case):
            if (a, k, b) in matched:
                continue
            pairs = links[k] if rules[k]["action"] == "拟增投影" else candidates[triple(rules[k])]
            matched[a, k, b] = {(i, j) for i, j in pairs
                                if roles[a].items() <= nodes[i][1].items()
                                and roles[b].items() <= nodes[j][1].items()}
    cases = []
    for case in doc["scenarios"]:
        paths = [p for s in case["sets"] for p in doc["path_sets"][s]["paths"]]
        missing = sorted({k for a, k, b in expand(doc, case)
                          if rules[k]["action"] != "拟增投影" and not matched[a, k, b]})
        projections = sorted({k for a, k, b in expand(doc, case)
                              if rules[k]["action"] == "拟增投影" and not matched[a, k, b]})
        hits = [p for p in paths if path_exists(p, matched)]
        cases.append(dict(id=case["id"], name=case["name"], paths=len(paths), hits=hits,
                          connected=connected(expand(doc, case), matched),
                          missing_rules_with_no_instance=missing, projections_without_input=projections))
    counts = {k: len(candidates[triple(r)]) for k, r in rules.items() if r["action"] != "拟增投影"}
    split = Counter(nodes[b][1].get("host_kind") or "unknown"
                    for _, b in candidates[triple(rules["R043"])])
    per_type = Counter(meta["model"] for _, meta in nodes.values())
    per_instance = Counter(a for a, _ in candidates[triple(rules["R043"])])
    starts = {a: {a} for a in per_instance}
    for token in ("R043", "-R052", "-R051", "-R050"):
        step = defaultdict(set)
        for a, b in candidates[triple(rules[token.lstrip("-")])]:
            if token.startswith("-"):
                a, b = b, a
            step[b].update(starts.get(a, set()))
        starts = step
    return dict(instances=len(nodes), ignored_edges=ignored, pairs=counts,
                direct_placement=split, instances_to_idc=len(set().union(*starts.values())),
                service_instances=per_type["service_instance"], direct_hosts_histogram=Counter(per_instance.values()),
                instances_without_direct_host=per_type["service_instance"] - len(per_instance),
                new_model_instances={m["code"]: per_type[m["code"]] for m in doc["proposed_objects"]},
                projected_pairs={k: len(v) for k, v in links.items() if v},
                calls_with_time_and_source=observed[triple(rules["R016"])], cases=cases)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sql", action="store_true", help="emit SELECTs for mysql -BN")
    parser.add_argument("--static", action="store_true", help="validate without a database")
    parser.add_argument("--evidence", type=argparse.FileType("r", encoding="utf-8"),
                        help="optional approved projection facts in JSON Lines")
    args = parser.parse_args()
    doc = json.loads((BASE / "model-relations.json").read_text())
    catalog = json.loads((BASE.parents[2] / "internal/cmdb/biz/citype/aiops_catalog.json").read_text())
    check_catalog(doc, catalog)
    doc = current(doc, catalog)
    if args.static:
        print("OK 17 models, 27 extension sets, 85 new rules, 45 reused, 62 projection contracts")
    elif args.sql:
        print(SQL)
    else:
        rows = defaultdict(list)
        for line in sys.stdin:
            tag, *values = line.rstrip("\n").split("\t")
            rows[tag].append(values)
        result = validate_inventory(doc, catalog, rows)
        facts = (json.loads(line) for line in args.evidence) if args.evidence else ()
        result.update(evaluate(doc, rows, facts))
        print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
