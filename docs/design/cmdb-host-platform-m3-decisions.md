# CMDB 主机/平台/AIOps M3 实施记录（影响面查询与 AIOps 工具）

日期：2026-12-24
状态：已实施（M3 核心范围）
关联：[主机、平台与 AIOps 拓扑模型设计](cmdb-host-platform-model.md)、[M0 契约决策](cmdb-host-platform-m0-decisions.md)

## 1. 统一影响面查询接口

新增 CMDB 只读接口：

```text
POST /v1/cmdb/impact
scope: cmdb:read
```

请求即 `ImpactQuery`：

- `start_ci_id`：起始 CI；必填；
- `direction`：`downstream`（故障影响侧，默认）/ `upstream`（原因侧）/ `both`；
- `max_depth`：默认 4，上限 8；
- `max_nodes`：默认 500，上限 2000；
- `max_paths`：默认 50，上限 500；
- `only_propagating`：默认 true；
- `include_structural_start`：故障域起点先按结构/包含边展开直接成员（`HAS_LOCATION`/`HAS_MEMBER`/`CONTAINS`）；
- `include_structural_ancestors`：默认 true；成员起点可沿非传播的结构包含边反向上溯到所属容器（如 `database` → `db_cluster`），容器不计入受影响，仅作为传播上下文；设为 false 关闭；
- `as_of`、`confidence_min`、`include_relation_types`、`exclude_relation_types`、`include_evidence`、`group_by`。

请求体使用 `DisallowUnknownFields`，未知字段返回 400；响应为统一 `ImpactResult`，包含：

- 受影响的 CI、`distance`、`model`、`name`、`criticality`、`weight`、`confidence`、可解释路径 `paths`；
- 每条路径边的 `relation_type`、`direction`、`propagates`、`weight`，`include_evidence=true` 时附带 `evidence_source`/`confidence`/`observed_at`；
- `nodes` 路径节点摘要（`ci_id`、`type_id`、`model`、`name`、`criticality`、`role=start|affected|context`、`distance`），包含结构上溯上下文节点，供链路卡片直接渲染；
- `business_services` 业务上卷（沿结构 `CONTAINS` 反向映射 `business_service`）；
- `expanded_from_start`、`groups`、`counts`、`truncated`/`truncated_levels`；
- 未解析/缺失端点边不进入结果；节点/路径/深度/路径数超限均显式标记截断。

实现要点：

- 传播方向由关系类型的 `direction` 决定：`dst_to_src` 的 downstream 走存储 `Second→First`，`src_to_dst` 走 `First→Second`；结构关系在 `only_propagating=true` 时不作为传播边；`include_structural_ancestors=true` 时允许成员起点沿结构包含边反向上溯到容器作为传播上下文，容器不会继续沿非传播结构边向兄弟节点扩散；
- 遍历有界、按 CI 去重、环路不重复扩展、同一距离保留有限替代路径；
- `MaxPaths`/`MaxNodes`/`MaxDepth` 触发截断时不会静默丢结果；
- `confidence_min` 过滤低于阈值的边，缺失置信度的边标记 `low_confidence`；
- 结果排序：距离、criticality、权重、置信度、CI ID；`group_by` 支持 `model`/`criticality`/`business_service`；
- 存储层新增可选 `ImpactGraphRepo.ImpactEdges`（批量读取相邻关系、端点模型和关系词表语义），不改变既有 RelationRepo 测试替身。

## 2. AIOps 工具

在 manager 的 CMDB AIOps 工具集中新增只读工具：

```text
cmdb_impact_analysis
```

- 参数与 `/v1/cmdb/impact` 对齐，要求 `start_ci_id`；
- `include_evidence` 默认 true，确保 AIOps 链路卡片拿到证据来源、置信度与观测时间；
- 通过既有 CMDB HTTP client 调用 `POST /impact`，透传结果；
- 适合替代手工多跳 `cmdb_relation_graph` 拼接 blast radius；`cmdb_relation_graph` 保留用于结构拓扑探索。

## 3. 可观测性绑定现状

现有 `ciobs` 的条件路由基于 CI 实例属性名匹配，`host_kind`、`platform_type`、`cluster_type`、`service_type`、`os` 等新模型属性已经可作为 `conditions` 使用，并保留优先级、默认回退、变量/标签映射和预览能力，本轮无需改动 schema。

仍未实施（M3.2+）：

- CI 级绑定覆盖（当前绑定粒度为 CI 类型 + 条件）；
- 告警规则/日志/Trace source 的统一绑定对象；
- 维护窗口/变更上下文外部接口；
- 影响面查询缓存/读模型与容量压测（属于 M5）。

## 4. 验证

- `internal/cmdb/biz/ci`：影响面传播、业务上卷、结构起点、截断、置信度/关系过滤测试；
- `internal/cmdb/data/ci/store`：`ImpactEdges` 词表语义与已删除端点过滤测试；
- `internal/cmdb/server/ci`：`/v1/cmdb/impact` 请求校验测试；
- `internal/manager/biz/aiops/tools/cmdb`：`cmdb_impact_analysis` 请求体和响应透传测试；
- 路由 golden 和 API catalog 已同步更新。
