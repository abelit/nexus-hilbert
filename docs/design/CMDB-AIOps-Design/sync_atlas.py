"""Refresh or verify the offline CMDB atlas using the reviewed dictionary and aggregate audit."""
import argparse
import json
import re

from resilience import current
from verify_design import BASE, require, triple, verify


def take(row, fields):
    return {k: row[k] for k in fields.split() if k in row}


def snapshot(doc, report, stamp):
    rules = {r["key"] for r in doc["target_patterns"] if r["channel"] == "主图"}
    require(set(report["pairs"]) == rules, "核验结果与主图关系不匹配")
    require(report["models"] == len(doc["existing_models"] + doc["proposed_objects"]), "模型数量不匹配")
    require(report["rules"] == len(rules) + len(doc["current_rules_by_triple"]) -
            sum(r["action"] == "现有规则" for r in doc["target_patterns"]), "存量规则数量不匹配")
    cases = {s["id"]: s for s in report["cases"]}
    require(set(cases) == {s["id"] for s in doc["scenarios"]}, "场景缺失")
    for scene in doc["scenarios"]:
        paths = [p for name in scene["sets"] for p in doc["path_sets"][name]["paths"]]
        case = cases[scene["id"]]
        require(case["paths"] == len(paths) and set(case["hits"]) <= set(paths), scene["id"])
    return dict(stamp=stamp, models=report["models"], rules=report["rules"], pairs=report["pairs"],
                cases=[take(s, "id paths hits connected") for s in report["cases"]])


def pack(doc, audit):
    models = [take(m, "code zh layer definition description current_unique suggested_key note identity "
                      "fields source condition definition_status") for m in doc["existing_models"] + doc["proposed_objects"]]
    target = {triple(r) for r in doc["target_patterns"]}
    rules = [take(r, "key src predicate dst cardinality rule_cardinality impact source condition phase channel")
             for r in doc["target_patterns"]]
    for r in doc["current_rules_by_triple"]:
        if triple(r) not in target:
            require(len(r["rule_ids"]) == 1, "核对存量规则 ID")
            rules.append(dict(key="#" + str(r["rule_ids"][0]), channel="存量", condition=r["decision"],
                              **take(r, "src predicate dst cardinality")))
    require(len(rules) == audit["rules"] + sum(r["channel"] == "投影" for r in rules), "重复关系")
    return dict(layers=doc["layers"], models=models, rules=rules, guide=doc["relation_guide"],
                roles=doc["scenario_roles"], sets=doc["path_sets"], audit=audit,
                scenes=[take(s, "id name sets boundary acceptance") for s in doc["scenarios"]])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--render", action="store_true")
    parser.add_argument("--audit", help="check_deployment.py 输出的 JSON")
    parser.add_argument("--stamp", help="备份时间，含时区")
    args = parser.parse_args()
    require(bool(args.audit) == bool(args.stamp), "需同时提供 --audit 和 --stamp")
    doc = json.loads((BASE / "model-relations.json").read_text(encoding="utf-8"))
    verify(doc)
    doc = current(doc)
    path = BASE / "cmdb-atlas.html"
    html = path.read_text(encoding="utf-8")
    block = re.search(r'<script id="data" type="application/json">(.+?)</script>', html, re.S)
    require(block, "内嵌数据块缺失")
    if args.audit:
        with open(args.audit, encoding="utf-8") as fp:
            audit = snapshot(doc, json.load(fp), args.stamp)
    else:
        previous = json.loads(block[1])
        audit = snapshot(doc, previous["audit"], previous["audit"]["stamp"])
        require(previous["rules"] == pack(doc, audit)["rules"] and previous["roles"] == doc["scenario_roles"]
                and previous["sets"] == doc["path_sets"], "规则或场景角色变化，请重新核验并指定 --audit")
    data = pack(doc, audit)
    encoded = json.dumps(data, ensure_ascii=False, separators=(",", ":")).replace("<", r"\u003c")
    if args.render:
        path.write_text(html[:block.start(1)] + encoded + html[block.end(1):], encoding="utf-8")
    else:
        require(block[1] == encoded, "图谱与字典不一致，请用 --render 同步")
    print(f"{len(data['models'])} models, {len(data['rules'])} relationships, {len(data['scenes'])} scenarios")


if __name__ == "__main__":
    main()
