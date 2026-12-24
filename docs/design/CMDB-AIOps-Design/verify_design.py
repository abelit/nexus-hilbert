"""Validate the review dictionary and compare its Markdown views. Python 3.10+, standard library."""

import argparse
import json
from collections import Counter, defaultdict
from graphlib import TopologicalSorter
from pathlib import Path

BASE = Path(__file__).resolve().parent


def require(ok, message):
    if not ok:
        raise ValueError(message)


def triple(row):
    return row["src"], row["predicate"], row["dst"]


def check_dictionary(doc):
    current = doc["existing_models"]
    extra = doc["proposed_objects"]
    models = {r["code"]: r for r in current + extra}
    for code, m in models.items():
        require(
            m["definition"].strip()
            and m["description"].strip()
            and m["definition"] != m["description"],
            f"{code} 缺独立定义或描述",
        )
        require(m["definition_status"] == ("待确认" if m.get("action") == "隔离复核" else "建议"), code)
    baseline = doc["snapshot_summary"]
    require(doc["mode"] == "review_only", "仅校验评审文件")
    require(
        doc["snapshot_checks"]["snapshot_sha256"]
        == doc["candidate_paths"]["snapshot_sha256"]
        == doc["backup_sha256"],
        "快照不一致",
    )
    require(len(current) == len({x["id"] for x in current}) == baseline["models"], "存量模型不一致")
    require(sum(x["count"] for x in current) == baseline["ci_rows"], "实例合计不符")
    require(len(models) == len(current) + len(extra), "重复模型")
    require(all(x["layer"] in doc["layers"] for x in models.values()), "未知层级")
    require(len({x["suggested_key"] for x in extra}) == len(extra), "建议键重复")
    rules = doc["current_rules_by_triple"]
    by_triple = {triple(x): x for x in rules}
    ids = [i for x in rules for i in x["rule_ids"]]
    require(len(ids) == len(set(ids)) == baseline["rule_rows"], "规则 ID 重复或遗漏")
    require(len(rules) == len(by_triple) == baseline["distinct_rule_triples"], "规则三元组不一致")
    require(
        sum(x["edge_count"] for x in rules) + len(doc["unmatched_edges"]) == baseline["live_edges"],
        "实例边合计不符",
    )
    terms = set(doc["relation_terms"])
    pairs = {(r["src"], r["dst"]): r["predicate"] for r in rules}
    require(
        len(pairs) == len(rules) and len(terms) == baseline["relation_types"], "存量模型对或词表不一致"
    )
    initial = set(pairs)
    for a, word, b in by_triple:
        require(a in models and b in models and word in terms, (a, word, b))
    patterns = doc["target_patterns"]
    require(set(doc["relation_guide"]) == {r["predicate"] for r in patterns}, "关系词缺少解释")
    require(len(set(map(triple, patterns))) == len(patterns), "重复关系")
    for idx, r in enumerate(patterns, 1):
        a, word, b = triple(r)
        k = r["key"]
        require(k == f"R{idx:03d}" and {a, b} <= models.keys(), k)
        require(all(models[m]["definition_status"] != "待确认" for m in (a, b)), k)
        require(r["phase"] in {"P0", "P1"} and r["channel"] in {"主图", "投影"}, k)
        require(r["impact"] in {"聚合", "上下文", "条件"} and r["source"] and r["condition"], k)
        require(r["new_term"] == (word not in terms), k)
        require(r["cardinality"] in {"1:N", "N:1", "1:1", "M:N"}, k)
        old = by_triple.get(triple(r), {})
        require(
            r["rule_ids"] == old.get("rule_ids", []) and r["edge_count"] == old.get("edge_count", 0), k
        )
        if r["channel"] == "主图":
            require(pairs.setdefault((a, b), word) == word, f"{k} 默认模型对冲突")
            card = old.get("cardinality", "M:N" if r["cardinality"] == "N:1" else r["cardinality"])
            action = "现有规则" if old else "拟增规则"
            require(models[a]["layer"] != "O" and models[b]["layer"] != "O", k)
        else:
            card, action = "不写主图", "拟增投影"
        require((r["rule_cardinality"], r["action"]) == (card, action), k)
        for m in (a, b):
            require(
                r["phase"] != "P0" or not models[m].get("kind", "").startswith("P1"), f"{k} 阶段倒挂"
            )
    graph = TopologicalSorter()
    for a, b in pairs:
        if a != b:
            graph.add(b, a)
    list(graph.static_order())
    self_pairs = sorted(a for a, b in set(pairs) - initial if a == b)
    require(
        doc["graph_check"]
        == dict(
            distinct_existing_pairs=len(initial),
            distinct_pairs_with_proposals=len(pairs),
            conflicting_default_pairs=0,
            cross_model_cycle=False,
            new_self_pairs=self_pairs,
        ),
        "图统计过期",
    )
    require(
        doc["summary"]
        == dict(
            models=len(current),
            proposed_objects=len(extra),
            by_kind=dict(Counter(x["kind"] for x in extra)),
            target_patterns=len(patterns),
            by_action=dict(Counter(x["action"] for x in patterns)),
            scenario_count=len(doc["scenarios"]),
        ),
        "汇总过期",
    )


def expand(doc, case):
    """Resolve named fixture paths, including inverse lookups, into stored edge direction."""
    roles = doc["scenario_roles"]
    rules = {x["key"]: x for x in doc["target_patterns"]}
    edges = set()
    for group in case["sets"]:
        for path in doc["path_sets"][group]["paths"]:
            t = path.split()
            require(len(t) >= 3 and len(t) % 2 == 1, path)
            for a, token, b in zip(t[::2], t[1::2], t[2::2]):
                k = token.removeprefix("-")
                if token.startswith("-"):
                    a, b = b, a
                rule = rules[k]
                require(
                    a != b and (roles[a]["model"], roles[b]["model"]) == (rule["src"], rule["dst"]),
                    f"{case['id']} 端点或方向错误 {path}",
                )
                edges.add((a, k, b))
    return edges


def verify_case(doc, case):
    roles = doc["scenario_roles"]
    edges = expand(doc, case)
    graph = defaultdict(set)
    unique = {}

    def bind(key, value):
        require(unique.setdefault(key, value) == value, f"{case['id']} 角色冲突 {key}")

    for a, k, b in sorted(edges):
        graph[a].add(b)
        graph[b].add(a)
        left, right = roles[a], roles[b]
        rule = doc["target_patterns"][int(k[1:]) - 1]
        kind = left.get("host_kind", "")
        tenant = left.get("tenancy", "")
        tag = kind + (":" + tenant if tenant else "")
        if rule["cardinality"] in ("1:N", "1:1"):
            bind((k, "parent", b), a)
        if rule["cardinality"] in ("N:1", "1:1"):
            bind((k, "target", a), b)
        if rule["predicate"] in ("MONITORS", "MEASURES"):
            bind(("scope", a), b)
        for group in doc["contracts"]["mutually_exclusive"]:
            if k in group:
                bind((group[0], "runtime", a), (k, b))
        if k == "R045":
            require(
                tag in doc["contracts"][k]["source"]
                and right["host_kind"] == doc["contracts"][k]["target"],
                "不合法的物理放置",
            )
        if k == "R047":
            scope = tag if kind == "physical_server" else kind
            require(right["platform_type"] in doc["contracts"][k].get(scope, []), "不合法的平台归属")
        if k in {"R035", "R036"}:
            require(right["cluster_type"] == "kubernetes", "节点或工作负载集群类型错误")
            bind(("k8s", "sample"), b)
        if k in {"R052", "R138"}:
            require(right["host_kind"] == "physical_server", "需要物理成员")
        if k in {"R053", "R141"}:
            require(kind == "physical_server", "物理设备角色错误")
        if k == "R129":
            require(left["platform_type"] == "private_cloud", "私有云纳管方向错误")
        if k == "R139":
            require(right["cluster_type"] == "hci", "存储池所属集群类型错误")
        if k == "R147":
            require(right.get("service_type") == "external", "不得用逻辑服务跳过内部部署")
    # Distinct named nodes matter even for same-model calls and placements.
    required = {
        ("biz", "R006", "svc"),
        ("biz", "R010", "entry"),
        ("svc", "R011", "dg"),
        ("dg", "R012", "si"),
        ("entry", "R023", "dg"),
        ("entry", "R024", "si"),
        ("caller", "R011", "cg"),
        ("cg", "R012", "ci"),
        ("ci", "R032", "entry"),
        ("caller", "R016", "svc"),
        ("caller", "R017", "svc"),
        ("cg", "R018", "dg"),
        ("ci", "R145", "si"),
        ("target", "R122", "si"),
        ("slo", "R126", "biz"),
        ("team", "R114", "svc"),
    }
    require(required <= edges, f"{case['id']} 缺少公共链路 {required-edges}")
    if case["hidden_compute"]:
        require("node" in graph and not any(k == "R038" for _, k, _ in edges), "托管边界冲突")
    for name in graph:
        role = roles[name]
        needed = set()
        if role["model"] == "k8s_node":
            needed = {"R036"} if case["hidden_compute"] else {"R036", "R038"}
        if role["model"] == "k8s_workload":
            needed = {"R034", "R035"}
        if role["model"] == "container":
            needed = {"R042"}
        if role.get("cluster_type") == "hci":
            needed = {"R048"}
            require(
                {
                    ("vm", "R046", name),
                    ("h", "R046", name),
                    ("pool", "R139", name),
                    ("pool", "R138", "h"),
                    ("pool", "R138", "storageH"),
                    ("storageH", "R046", name),
                }
                <= edges,
                f"{case['id']} HCI 计算与存储成员不完整",
            )
        if role["model"] == "storage_volume" and name != "cloudVol":
            needed = {"R137"}
        if role.get("host_kind") == "virtual_machine":
            needed = {"R045", "R046", "R047"}
        if role.get("host_kind") == "cloud_instance":
            needed = {"R047"}
            if role.get("tenancy") == "dedicated_host":
                needed.add("R045")
        missing = needed - {k for a, k, _ in edges if a == name}
        require(not missing, f"{case['id']} {name} 缺少 {missing}")
        if roles[name]["model"] == "service_instance" and name != "ci":
            require(
                any(a == name and k in doc["contracts"]["mutually_exclusive"][0] for a, k, _ in edges),
                f"{case['id']} 缺少直接承载 {name}",
            )
    reached = set()
    todo = ["biz"]
    while todo:
        node = todo.pop()
        if node not in reached:
            reached.add(node)
            todo.extend(graph[node] - reached)
    require(reached == set(graph), f"{case['id']} 孤立支路 {set(graph)-reached}")
    return {k for _, k, _ in edges}


def verify(doc):
    check_dictionary(doc)
    for role in doc["scenario_roles"].values():
        shape = doc["classifications"].get(role["model"])
        if shape:
            require(role[shape["field"]] in shape["values"], role)
            if "tenancy" in role:
                require(role["tenancy"] in shape["tenancy"], role)
    coverage = {}
    for sc in doc["scenarios"]:
        require(
            sc["id"] not in coverage and sc["boundary"] and sc["snapshot"] and sc["acceptance"],
            sc["id"],
        )
        coverage[sc["id"]] = verify_case(doc, sc)
    expected = {r["key"] for r in doc["target_patterns"]}
    require(set.union(*coverage.values()) == expected, "存在未覆盖关系")
    require(
        {k for sc in doc["scenarios"] for k in sc["sets"]} == doc["path_sets"].keys(), "存在未用路径组"
    )
    return coverage


def table(header, rows):
    lines = ["", "| " + " | ".join(header) + " |", "|" + " --- |" * len(header)]
    for row in rows:
        lines.append(
            "| " + " | ".join(str(v).replace("|", "／").replace("\n", " ") for v in row) + " |"
        )
    return lines + [""]


def overview(doc):
    s = doc["summary"]
    return f"存量模型 {s['models']} 个，建议对象 {s['proposed_objects']} 个，目标关系 {s['target_patterns']} 项，场景 {s['scenario_count']} 个。"


def catalog(doc):
    lines = [
        "# CMDB 模型清单与关系字典",
        "",
        "[合并方案](model-plan.md) · [场景与路径](architecture-checks.md) · [结构化字典](model-relations.json)",
        "",
        f"代码 {doc['source_commit']}，{doc['snapshot']} 离线备份。" + overview(doc),
        "数量按同一时点的存活记录统计，不代表独立资产数。建议键、基数、阶段和影响判断供设计评审。",
        "每层先列存量及处理方式，再列模型定义与描述。第 2 节为新对象，第 3 节为关系词和方向，第 4 节为原规则对照。",
        "",
        "## 1. 现有模型",
        "",
        "当前键按备份模型定义。新库的内置键可能不同，保留旧 ID、来源身份、引用与继承关系。",
    ]

    def meanings(rows):
        return table(
            ["代码", "模型定义", "描述", "口径"],
            [(x["code"], x["definition"], x["description"], x["definition_status"]) for x in rows],
        )

    lines += [doc["model_metadata"]["definition_status"], ""]
    for layer, title in doc["layers"].items():
        sub = [x for x in doc["existing_models"] if x["layer"] == layer]
        if sub:
            lines += ["", f"### {layer}　{title}（{len(sub)} 类）"]
            lines += table(
                ["ID", "代码", "名称", "CI 数", "当前键", "建议", "处理边界"],
                [
                    (
                        x["id"],
                        x["code"],
                        x["zh"],
                        x["count"],
                        x["current_unique"],
                        x["action"],
                        x["note"],
                    )
                    for x in sub
                ],
            )
            lines += meanings(sub)
    lines += [
        "## 2. 新增主档、引用与条件对象",
        "",
        "身份范围隐含租户和来源。建议键为不可变的单值字段或外部引用。P0 场景只对运行在 HCI 或共享存储上的试点启用。P1 按独立生命周期和采集能力决定。",
    ]
    lines += table(
        ["层", "阶段", "对象", "建议键", "身份范围", "核心信息", "来源及启用条件"],
        [
            (
                x["layer"],
                x["kind"],
                x["code"] + " " + x["zh"],
                x["suggested_key"],
                x["identity"],
                x["fields"],
                x["source"] + "。" + x["condition"],
            )
            for x in doc["proposed_objects"]
        ],
    )
    lines += meanings(doc["proposed_objects"])
    lines += ["### 内置类型复用"]
    lines += table(
        ["模型", "分类字段", "现有枚举"],
        [
            (m, field, ", ".join(values))
            for m, x in doc["classifications"].items()
            for field, values in [(x["field"], x["values"])]
            + ([("tenancy", x["tenancy"])] if "tenancy" in x else [])
        ],
    )
    lines += [
        "## 3. 目标关系清单",
        "",
        "R001–R128 保留原有三元组和编号。R129–R144 补纳管、配额和存储，R145–R149 补副本调用、外部入口和操作目标，R150 起补监控、责任与旧缓存路径。",
        "",
        "规则列为备份 ID，括号内为去重后的实例边数。基数按源到目标解释。N:1 在主图用 M:N 加源、角色和时间互斥约束。原 #63 仍为 1:1。",
        "",
        "主图按有向模型对选择一个默认谓词。投影由授权查询或历史明细提供，不写第二条默认规则。上下文仅定位，条件要求实际证据，聚合先判断健康、角色或冗余。P0 按试点选取。",
    ]
    patterns = doc["target_patterns"]
    lines += table(
        ["关系词", "方向与用途", "出现范围"],
        [
            (word, text, "、".join(sorted({r["channel"] for r in patterns if r["predicate"] == word})))
            for word, text in doc["relation_guide"].items()
        ],
    )
    for phase in ("P0", "P1"):
        for channel in ("主图", "投影"):
            sub = [x for x in patterns if x["channel"] == channel and x["phase"] == phase]
            lines += [f"### {phase} · {channel} · {len(sub)} 项"]
            lines += table(
                [
                    "编号",
                    "源模型",
                    "关系",
                    "目标模型",
                    "业务基数 / 主图基数",
                    "当前规则或建议",
                    "策略",
                    "证据与约束",
                ],
                [
                    (
                        x["key"],
                        x["src"],
                        x["predicate"],
                        x["dst"],
                        x["cardinality"] + " / " + x["rule_cardinality"],
                        (
                            ", ".join(map(str, x["rule_ids"])) + "（" + str(x["edge_count"]) + "）"
                            if x["rule_ids"]
                            else x["action"]
                        ),
                        x["impact"],
                        x["source"] + "。" + x["condition"],
                    )
                    for x in sub
                ],
            )
    lines += [
        "## 4. 备份规则逐组处理",
        "",
        "按源模型、关系词、目标模型合并 108 条规则为 100 组，共 3,745 条去重边。另有 #527（members MANAGES accounts）未匹配 #145 的供电语义，交账号负责人核准。",
    ]
    lines += table(
        ["规则 ID", "源模型", "类型", "目标模型", "基数", "实例边", "处理"],
        [
            (
                ", ".join(map(str, x["rule_ids"])),
                x["src"],
                x["predicate"],
                x["dst"],
                x["cardinality"],
                x["edge_count"],
                x["decision"],
            )
            for x in doc["current_rules_by_triple"]
        ],
    )
    return "\n".join(lines).rstrip() + "\n"


def scenarios(doc, coverage):
    lines = [
        "# 混合架构链路核验",
        "",
        "[合并方案](model-plan.md) · [模型清单与关系编号](catalog.md) · [结构化用例](model-relations.json)",
        "",
        overview(doc) + "以下为静态结构检查与离线备份对照，未接入生产环境。",
        "",
        "## 1. 结论与口径",
        "",
        "每个用例都为一个受内部客户端调用的业务操作配套同一组测试条件。测试覆盖业务依赖、接流、部署、调用、主责、监控和 SLO。调用方止于已解析的来源副本。若现场没有同步调用，应标记不适用并以真实入口或异步消费证据代替。",
        "",
        "检查逐条验证关系编号、存储方向、角色模型、约束、同一角色复用和支路连通。表中的三列计数分别为该用例引用的主图现有规则、拟增规则、投影的不同编号数。多次引用只计一次。现有规则可为零边。",
        "",
        "**所有用例在目标字典中可表达。备份未能验证任何用例端到端跑通。** 共同缺口为入口、部署组、真实调用和观测绑定。每行还列出各自的现场核查项。",
        "",
        "## 2. 分场景对照",
    ]
    by_key = {r["key"]: r for r in doc["target_patterns"]}
    rows = []
    for sc in doc["scenarios"]:
        counts = Counter(by_key[k]["action"] for k in coverage[sc["id"]])
        rows.append(
            (
                sc["id"],
                sc["name"],
                counts["现有规则"],
                counts["拟增规则"],
                counts["拟增投影"],
                sc["boundary"],
                sc["snapshot"],
                sc["acceptance"],
            )
        )
    lines += table(
        ["编号", "场景", "复用", "拟增", "投影", "合法终点", "备份证据或缺口", "上线前回放要求"], rows
    )
    lines += [
        "## 3. 可复查路径",
        "",
        "每行叠加公共的 **服务、调用、观测** 三组。每个场景是一张独立示例图。同名角色共用一个示例节点，不同名角色分别建节点。角色名不代表真实资产。每个片段都按字典验证。",
    ]
    lines += table(
        ["场景", "附加路径组"],
        [
            (
                sc["id"] + " " + sc["name"],
                "、".join(k for k in sc["sets"] if k not in ("服务", "调用", "观测")),
            )
            for sc in doc["scenarios"]
        ],
    )
    lines += [
        "路径中 R 编号表示按字典方向读取，负号表示反查入边。例如 h -R052 rack 是从物理主机查所属机柜，落库方向仍为机柜指向主机。每条竖排路径独立检查，在同名角色处汇合。"
    ]
    lines += table(
        ["路径组", "含义", "角色与关系编号"],
        [
            (k, v["purpose"], "<br>".join("\x60" + s + "\x60" for s in v["paths"]))
            for k, v in doc["path_sets"].items()
        ],
    )
    lines += [
        "## 4. 角色索引",
        "",
        "相同类型的角色按用途分名，如 vm 是自管虚机，tenantVM 是租户视角的云实例。K8s 节点与计算主机共享放置证据，仍有各自的身份。",
    ]
    names = defaultdict(list)
    for role, spec in doc["scenario_roles"].items():
        names[
            spec["model"], ", ".join(k + "=" + v for k, v in spec.items() if k != "model") or "通用"
        ].append(role)
    lines += table(
        ["模型", "场景条件", "角色"],
        [(m, conditions, ", ".join(roles)) for (m, conditions), roles in sorted(names.items())],
    )
    return "\n".join(lines).rstrip() + "\n"


def go_defaults(doc):
    # Ship only the two text fields from the existing model list. The
    # service must not depend on a docs checkout or embed the review data.
    lines = [
        "// Code generated from model-relations.json by verify_design.py. DO NOT EDIT.",
        "",
        "package citype",
        "",
        "// ModelTextDefaults returns the catalog text for an exact, case-sensitive model code.",
        "func ModelTextDefaults(name string) (definition, description string) {",
        "\tswitch name {",
    ]
    for row in sorted(doc["existing_models"], key=lambda x: x["code"]):
        code, definition, description = (
            json.dumps(row[field], ensure_ascii=False)
            for field in ("code", "definition", "description")
        )
        lines.extend([f"\tcase {code}:", f"\t\treturn {definition}, {description}"])
    return "\n".join(lines + ["\t}", '\treturn "", ""', "}", ""])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--render", action="store_true", help="从字典重建清单和核验表。默认只读比对")
    parser.add_argument("--go-defaults", type=Path, help="为 CMDB 生成存量模型的默认定义和描述")
    args = parser.parse_args()
    doc = json.loads((BASE / "model-relations.json").read_text(encoding="utf-8"))
    coverage = verify(doc)
    for name, body in (
        ("catalog.md", catalog(doc)),
        ("architecture-checks.md", scenarios(doc, coverage)),
    ):
        path = BASE / name
        if args.render:
            path.write_text(body, encoding="utf-8")
        require(path.read_text(encoding="utf-8") == body, f"{name} 与字典不一致")
    require(
        overview(doc) in (BASE / "model-plan.md").read_text(encoding="utf-8"), "方案概要与字典不一致"
    )
    if args.go_defaults:
        args.go_defaults.write_text(go_defaults(doc), encoding="utf-8")
    print(overview(doc) + "字典、路径与表格检查通过。")


if __name__ == "__main__":
    main()
