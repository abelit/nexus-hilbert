# CMDB 主机/平台/AIOps M5 实施记录（数据质量、双拓扑与治理基础）

日期：2026-12-24
状态：部分实施（M5.1 数据质量/查询优化/映射契约；M5.2 服务身份/身份关联/趋势快照）；权限、租户、压测与双拓扑自动对账仍待后续
关联：[主机、平台与 AIOps 拓扑模型设计](cmdb-host-platform-model.md)、[M0 契约决策](cmdb-host-platform-m0-decisions.md)、[M3 实施记录](cmdb-host-platform-m3-decisions.md)、[M4 实施记录](cmdb-host-platform-m4-decisions.md)

## 1. 数据质量报告

新增只读接口：

```text
GET /v1/cmdb/quality
scope: cmdb:read
```

以及 CLI：

```text
nexus-hilbert-cmdb --quality-report
```

报告字段：

- 模型数、存活 CI 数、存活关系数；
- 主机/平台/集群分类覆盖：`total` / `with_value` / `missing` / `values` 分布；
- 服务实例宿主/K8s 节点覆盖：`service_instance --RUNS_ON--> host/k8s_node` 覆盖；
- 站点治理字段覆盖：`host.environment`、`host.owner_team`、`host.criticality`、`host.lifecycle_status`、`service_instance.lifecycle_status`；
- 关系质量：
  - 按关系类型分布；
  - 孤儿端点边、孤儿关系类型边；
  - 自环边；
  - 缺少 `evidence_source`、`legacy` 来源、缺少 `observed_at` 的边；
- 外部身份质量：按 `identity_state` 分布、stale/retired/suppressed 数量、投影账本 `c_ci_projection_items` 结果分布；
- 生命周期：`service_instance` 按 `lifecycle_status` 分布及缺失数量。

实现为纯聚合只读查询，兼容 SQLite/MySQL；无写入副作用。

## 2. AIOps 查询性能基础

`ImpactAnalysis` 的多跳遍历优化为**每层一次批量 `ImpactEdges` 读取**，避免按节点 N+1 查询；层内邻居按端点索引复用。遍历仍受 `max_depth`/`max_nodes`/`max_paths` 限制并显式报告截断。

## 3. CI↔manager Node 映射契约（双拓扑）

CI↔manager 节点映射复用现有外部身份表：

```text
source_system  = manager
source_entity_type = topology_node
source_id      = <manager nodes.id>
(ci_id)        = 对应 CMDB CI
```

- Resolver `/v1/cmdb/identities/resolve` 已支持按该三元组确定性解析；
- `identity_state` 使用 active/aliased/replaced/retired/merged/suppressed；
- 工具仍按 ID 域使用：CMDB 工具用 `ci_id`，manager 拓扑工具用 `node_id`；
- 不按名称启发式自动绑定。

本轮不包含 manager 侧自动生成映射的 admin/连接器 API 与影子对账任务；该工作依赖后台服务身份与 manager/CMDB 双写权限边界，列为 M5.2。

## 4. 生命周期与身份治理现状

- M4 已提供 `SweepStaleServiceInstances`（`--sweep-short-lived`）和 `lifecycle_status`；本轮质量报告提供其分布与缺失度量；
- 外部身份 stale/retired/suppressed 通过质量报告暴露，供 review 队列和看板使用；
- 未执行生产数据变更；硬删除仍被禁止。

## 5. M5.2 已实施

### 5.1 AIOps 后台只读服务身份

- `cmdb.Client` 新增 `WithServiceIdentity` 和 `NewServiceSignerMinter`；
- 配置 `NEXUS_HILBERT_CMDB_SERVICE_READ=true`（默认 false，保持 fail-closed）时，无交互调用者的后台请求使用 `Kind=api`、`TokenID=aiops-service`、`Scopes=[cmdb:read]` 的短时 token；
- 存在交互调用者时始终优先使用调用者 token；
- 未配置服务身份时后台调用仍返回 `ErrNoCaller`，不回退管理员；
- 服务 token 只有 `cmdb:read`，CMDB authscope 会拒绝其发起写操作。

### 5.2 外部身份关联接口（CI↔Node 映射维护入口）

新增管理接口：

```text
POST /v1/cmdb/identities/link   (admin user only)
```

- 请求：`source_system`、`entity_type`、`source_id`、`ci_id`，可选 `canonical_key`/`identity_kind`；
- 将已有 CI 绑定到外部身份（例如 `manager/topology_node/<node_id>`）；
- 同一三元组已映射到其他 CI 返回 409，不静默重绑；
- 同一 CI 重复关联为幂等更新（刷新 observed_at/stale 状态）；
- 机器 token 被拒绝，避免连接器绕过人工/受控映射决策；
- Resolver 可立即按该身份解析到 CI。

### 5.3 数据质量趋势快照

- 新增表 `c_quality_snapshots`（append-only，JSON 报告）；
- 新增接口：
  - `GET /v1/cmdb/quality/history?limit=20`（只读，最近快照）；
  - `POST /v1/cmdb/quality/snapshots`（admin，记录当前快照）；
- 支持按需生成趋势点，不修改既有 CI/关系数据。

## 6. 后续 M5.2 剩余项

- 模型级/CI 级 ACL、多租户隔离、敏感字段分级和审计扩展；
- manager 侧 topology node↔CI 自动维护/影子对账任务和切换门槛指标；
- 影响面查询跨请求缓存/读模型、容量基线压测与热点路径预计算；
- 数据质量趋势可视化看板与阈值告警；
- Schema/词表版本演进与兼容性检查流程。

## 6. 验证

- `internal/cmdb/data/ci/store/quality_test.go`：覆盖分类/治理/宿主覆盖/关系完整性/身份/生命周期统计；
- `internal/cmdb/server/ci/http_impact_test.go`：质量接口未接线返回 501；
- `internal/cmdb/biz/ci/impact_test.go`：批量读取后传播/截断/过滤回归；
- `internal/cmdb/server/testdata/routes.golden` 与 `internal/pkg/apiscope/api_catalog.json` 已同步 `/v1/cmdb/quality`。
