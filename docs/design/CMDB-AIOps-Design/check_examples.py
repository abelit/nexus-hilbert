"""Exercise the design checker with synthetic errors. Does not modify any files."""

import json
from copy import deepcopy
from graphlib import CycleError

from verify_design import BASE, verify


def main():
    original = json.loads((BASE / "model-relations.json").read_text(encoding="utf-8"))
    verify(original)
    rejected = 0

    def reject(label, mutate, message, expected=ValueError):
        nonlocal rejected
        doc = deepcopy(original)
        mutate(doc)
        try:
            verify(doc)
        except expected as err:
            if message not in str(err):
                raise
            print("已识别", label)
            rejected += 1
            return
        raise AssertionError(label)

    def extra(group, path):
        return lambda doc: doc["path_sets"][group]["paths"].append(path)

    def omit(case, group):
        def change(doc):
            row = next(s for s in doc["scenarios"] if s["id"] == case)
            row["sets"].remove(group)

        return change

    def replace(group, path, new):
        def change(doc):
            paths = doc["path_sets"][group]["paths"]
            paths[paths.index(path)] = new

        return change

    def reverse_management(doc):
        edge = next(e for e in doc["target_patterns"] if e["key"] == "R129")
        edge.update(channel="主图", action="拟增规则", rule_cardinality="M:N")

    reject("共享云实例直挂物理机", extra("共享云", "ecs R045 h"), "不合法的物理放置")
    reject("稳定期双宿主", extra("宿主", "vm R045 dbH"), "角色冲突")
    reject("直接与容器双挂", extra("容器物理", "si R043 h"), "角色冲突")
    reject(
        "K8s 与 HCI 集群混用",
        lambda d: d["scenario_roles"]["kc"].update(cluster_type="hci"),
        "集群类型错误",
    )
    reject("机柜方向颠倒", extra("机位", "h R052 rack"), "端点或方向错误")
    reject("反向纳管写入主图", reverse_management, "", CycleError)
    reject("监控目标多绑", extra("观测", "target R120 entry"), "角色冲突")
    reject("副本调用反向", replace("调用", "ci R145 si", "si R145 ci"), "缺少公共链路")
    reject("云实例关联错误平台", extra("专属", "dedicated R047 hci"), "平台归属")
    reject("以外部服务替代内部后端", extra("外部API", "extEntry R147 svc"), "跳过内部部署")
    reject("可见节点缺主机", omit("A15", "K8s云"), "R038")
    reject("缺 HCI 计算成员", omit("A17", "超融合"), "R046")
    reject("虚机缺放置", omit("A02", "宿主"), "R045")
    reject(
        "缺 HCI 存储贡献节点",
        lambda d: d["path_sets"]["HCI存储"]["paths"].remove("pool R138 h"),
        "HCI 计算与存储成员不完整",
    )
    reject("持久卷缺后端", replace("持久卷", "si R111 pvc R137 pool", "si R111 pvc"), "R137")
    reject(
        "存量模型空定义", lambda d: d["existing_models"][0].update(definition=" "), "缺独立定义或描述"
    )
    reject(
        "新模型描述照抄定义",
        lambda d: d["proposed_objects"][0].update(description=d["proposed_objects"][0]["definition"]),
        "缺独立定义或描述",
    )
    print(f"共识别 {rejected} 个预期错误。")


if __name__ == "__main__":
    main()
