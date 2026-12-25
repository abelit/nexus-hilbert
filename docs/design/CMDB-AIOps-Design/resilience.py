"""Apply the deployed MQ/DR supplement without rewriting the original review snapshot."""
import json
from copy import deepcopy

from verify_design import BASE, require, triple


def current(baseline, catalog=None):
    doc = deepcopy(baseline)
    supplement = json.loads((BASE.parents[2] / "internal/cmdb/biz/citype/aiops_resilience.json").read_text())
    if catalog is not None:
        for group in ("attributes", "extensions", "models", "rules"):
            catalog[group].extend(supplement[group])
    names = {m["code"] for m in doc["existing_models"] + doc["proposed_objects"]}
    for model in supplement["models"]:
        name = model["name"]
        require(name not in names, name)
        names.add(name)
        doc["proposed_objects"].append(dict(
            code=name, zh=model["alias"], layer=model["layer"], kind="实体",
            identity=model["key"], suggested_key=model["key"], fields=", ".join(model["fields"]),
            definition=model["definition"], description=model["description"], definition_status="已配置",
            source="灾备编排记录" if name == "dr_protection_group" else "消息平台元数据",
            condition="使用稳定标识，切换时保留原身份"))
    account, = [r for r in doc["current_rules_by_triple"] if r["rule_ids"] == [145]]
    require(triple(account) == ("members", "POWERED_BY", "accounts"), "#145 基线有变")
    account.update(predicate="MANAGES", decision="按历史规则及实例边 #527 核实。仅表明管理责任。")
    pairs = {(r["src"], r["dst"]) for r in doc["current_rules_by_triple"] + doc["target_patterns"]
             if r.get("channel") != "投影"}
    for row in supplement["rules"]:
        a, p, b = triple(row)
        require({a, b} <= names and (a, b) not in pairs, row["id"])
        pairs.add((a, b))
        source, condition = {
            "HAS_MEMBER": ("灾备计划", "保护范围，接管需演练与恢复点证据") if a == "dr_protection_group"
                          else ("集群元数据", "按副本和分区评估可用性"),
            "MANAGES": ("责任目录", "仅表示责任"),
            "HAS_LOCATION": ("机房台账", "仅表示位置"),
            "CONTAINS": ("资产或平台清单", "仅表示归属"),
            "DEPENDS_ON": ("配置或访问观测", "按环境和有效期核实，访问不等同于调用"),
            "ROUTES_TO": ("路由配置", "核对实际接流与权重"),
            "RUNS_ON": ("调度记录", "绑定当前运行载体"),
            "DEPLOYED_TO": ("平台清单", "限定实际部署范围"),
        }[p]
        doc["target_patterns"].append(dict(
            key=row["id"], src=a, predicate=p, dst=b, cardinality=row["cardinality"],
            rule_cardinality=row["cardinality"], channel="主图", phase="P1", action="拟增规则",
            source=source, condition=condition, impact="需核实" if p in ("DEPENDS_ON", "RUNS_ON") else "上下文"))
    require(len(names) == 118 and len({r["key"] for r in doc["target_patterns"]}) == 192,
            "增量模型或模式不完整")
    return doc
