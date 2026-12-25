"""Validate the reference instances against reviewed patterns, current bindings and stored rule IDs."""
import argparse
import json
import re
import uuid
from collections import Counter
from datetime import datetime, timedelta, timezone

from check_deployment import ROLE_FIELDS, evaluate

from resilience import current
from verify_design import BASE, expand, require, triple, verify


def exercise(plan, case, rules):
    """Run each independent fixture through the same role joins as the site audit."""
    scene = next((s for s in plan["scenarios"] if s["id"] == case["id"]), None)
    roles = plan["scenario_roles"].copy()
    paths = plan["path_sets"].copy()
    if scene is None:
        scene = {"id": case["id"], "name": case["title"], "sets": ["custom"]}
        roles = {a: {"model": n["model"], **{k: n["values"][k] for k in ROLE_FIELDS if k in n["values"]}}
                 for a, n in case["nodes"].items()}
        paths["custom"] = {"paths": [" ".join((e["src"], e["rule"], e["dst"])) for e in case["edges"]]}
    fixture = dict(plan, scenarios=[scene], scenario_roles=roles, path_sets=paths)
    rows = {"I": [], "E": []}
    facts = []
    scope = "example".encode().hex().upper()
    now = datetime.now(timezone.utc)
    for a, n in case["nodes"].items():
        props = json.dumps([n["values"].get(k) for k in ROLE_FIELDS])
        rows["I"].append((a, n["model"], scope, props))
    for i, e in enumerate(case["edges"]):
        r = rules[e["rule"]]
        if r["channel"] == "投影":
            facts.append(dict(rule=e["rule"], tenant_id="example", src_ci_id=e["src"], dst_ci_id=e["dst"],
                              source="fixture", evidence_id=str(i), consumer_group=e.get("consumer_group"),
                              observed_at=now.isoformat(), valid_from=now.isoformat(),
                              valid_to=(now + timedelta(hours=1)).isoformat()))
        else:
            rows["E"].append((e["src"], r["predicate"], e["dst"], scope,
                              "1" if "observed_at" in e else "0", "manual", "asserted"))
    result, = evaluate(fixture, rows, facts)["cases"]
    require(result["connected"] and len(result["hits"]) == result["paths"], case["id"])
    # Removing observed calls must break the fixture, even if a connection is retained.
    rows["E"] = [(a, p, b, s, "0", src, stance) for a, p, b, s, _, src, stance in rows["E"]]
    if any(e[1] == "CALLS" for e in rows["E"]):
        require(not evaluate(fixture, rows, facts)["cases"][0]["connected"], "缺时间的调用被采信")



def check():
    baseline = json.loads((BASE / "model-relations.json").read_text())
    verify(baseline)
    plan = current(baseline)
    inventory = json.loads((BASE / "model-relations-current.json").read_text())
    data = json.loads((BASE / "entry-examples.json").read_text())
    for k in ("layers", "models", "rules"):
        require(inventory[k] == data[k], k)
    models, rules = inventory["models"], inventory["rules"]
    require(len(models) == 118 and len(rules) == 247, "模型或规则缺失")
    physical = {r["id"]: triple(r) for r in rules.values() if r["channel"] != "投影"}
    require(len(physical) == len(set(physical.values())) == 185, "实体规则冲突")
    require(physical.get(145) == ("members", "MANAGES", "accounts"), "#145")
    for pattern in plan["target_patterns"]:
        rule = rules[pattern["key"]]
        require(triple(rule) == triple(pattern) and rule["channel"] == pattern["channel"], pattern["key"])
        if rule["channel"] != "投影":
            require(rule["constraint"] == pattern["rule_cardinality"], pattern["key"])
    for pattern in plan["current_rules_by_triple"]:
        # The baseline predates P0 duplicate consolidation. One reviewed ID must survive.
        present = [physical[rid] for rid in pattern["rule_ids"] if rid in physical]
        require(present == [triple(pattern)], pattern["rule_ids"])
    for code, m in models.items():
        require(m["definition"] and m["description"] and m["layer"] in inventory["layers"], code)
        keys = set(m["bindings"])
        if m["parent"]:
            keys.update(models[m["parent"]]["ownership"])
        require(set(m["ownership"]) == keys and set(m["required"]) <= keys, code)
    cases = {c["id"]: c for c in data["cases"]}
    require(len(cases) == len(data["cases"]) == 32, "场景数量")
    require({n["model"] for n in cases["C00"]["nodes"].values()} == set(models), "缺模型示例")
    require(Counter(e["rule"] for e in cases["C00"]["edges"]) == Counter(rules.keys()), "缺关系示例")
    for scene in plan["scenarios"]:
        case = cases[scene["id"]]
        require(set(expand(plan, scene)) == {(e["src"], e["rule"], e["dst"]) for e in case["edges"]}, scene["id"])
        for role, n in case["nodes"].items():
            for k, v in plan["scenario_roles"][role].items():
                require(v == (n["model"] if k == "model" else n["values"].get(k)), (role, k))
    counts = Counter()
    keys = set()
    for name, case in cases.items():
        nodes = case["nodes"]
        for role, n in nodes.items():
            m = models[n["model"]]
            values = n["values"]
            require(set(m["required"]) <= values.keys() <= m["ownership"].keys(), (name, role))
            key = (n["model"], values[m["key"]])
            require(key not in keys, key)
            keys.add(key)
            if m["ownership"][m["key"]] == "system":
                # Same namespace and source tuple as the CMDB projection use case.
                source = f"example:{n['model']}:{n['source_id']}"
                expected = uuid.uuid5(uuid.UUID("8f3c2a1e-5b7d-4c9a-9e21-7d6b4f0a1c23"), source)
                require(str(expected) == key[1], (name, role))
                counts["projected_nodes"] += 1
            for value in values.values():
                if isinstance(value, str) and value.startswith("@"):
                    require(value[1:] in nodes, value)
        pairs = set()
        for e in case["edges"]:
            r = rules[e["rule"]]
            a, b = e["src"], e["dst"]
            require(a != b and (nodes[a]["model"], nodes[b]["model"]) == (r["src"], r["dst"]), e)
            if r["predicate"] == "SUBSCRIBES_TO":
                require(e.get("consumer_group"), e)
            if r["predicate"] == "CALLS":
                require(e.get("observed_at") and e.get("evidence"), e)
            if r["channel"] == "投影":
                counts["evidence"] += 1
            else:
                require((a, b) not in pairs, (name, a, b))
                pairs.add((a, b))
                counts["stored"] += 1
        if name != "C00":
            exercise(plan, case, rules)
            counts["complete_fixtures"] += 1
    counts["nodes"] = len(keys)
    print(dict(counts))
    return data


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--render", action="store_true")
    args = parser.parse_args()
    data = check()
    path = BASE / "entry-examples.html"
    html = path.read_text()
    block = re.search(r'<script id="example-data" type="application/json">(.+?)</script>', html, re.S)
    require(block, "缺少示例数据区")
    encoded = json.dumps(data, ensure_ascii=False, separators=(",", ":")).replace("<", r"\u003c")
    if args.render:
        path.write_text(html[:block.start(1)] + encoded + html[block.end(1):])
    else:
        require(block[1] == encoded, "请运行 verify_entry_examples.py --render 更新示例")


if __name__ == "__main__":
    main()
