# CMDB 主机/平台/AIOps M5 实施记录（数据质量、双拓扑与治理基础）

日期：2026-12-24
状态：大部分实施（M5.1 数据质量/查询优化/映射契约；M5.2 服务身份/身份关联/趋势快照/阈值发现/schema 兼容检查/影子对账/影响面缓存与基准/敏感字段分级/质量看板前端/质量指标与告警规则/定时快照/RFC-013 P1 访问审计基础/RFC-013 P2 ACL 策略/入口 shadow/enforce/P3 核心表 tenant_id 隔离基础）；导出授权与服务端导出入口、剩余逐项模型校验、活跃 org 租户选择、双拓扑自动写入等仍待后续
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

本轮补充了 manager 侧只读影子对账任务与切换门槛（见 5.6）；自动生成映射/自动写入外部身份的 admin/连接器能力仍未启用，依赖后台服务身份与 manager/CMDB 双写权限边界。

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

### 5.4 数据质量阈值发现（告警基础）

新增只读接口：

```text
GET /v1/cmdb/quality/findings
scope: cmdb:read
```

- 在既有 `QualityReport` 上做纯函数阈值评估，不修改报告和任何 CI/关系；
- 可调阈值均为 `[0,1]` 比率，缺省使用 `DefaultQualityThresholds()`：
  - `max_host_missing_ratio` / `max_platform_missing_ratio` / `max_cluster_missing_ratio`
  - `max_governance_missing_ratio`
  - `max_service_instance_host_missing_ratio`
  - `max_relation_orphan_ratio` / `max_relation_missing_evidence_ratio`
  - `max_identity_stale_ratio`
  - `max_lifecycle_missing_ratio`
- 返回 `generated_at`、实际生效的 `thresholds`、`findings` 和 `total`；每条发现包含 `code`、`severity`、`metric`、`subject`、`observed`、`threshold`、`message`；
- 告警项覆盖主机/平台/集群分类缺失、治理字段缺失、服务实例宿主覆盖、关系孤儿/缺少证据、外部身份 stale 和生命周期缺失；观测值超过两倍阈值（或阈值为 0 且有缺失）标记 `critical`，否则 `warning`；
- 无节点或分母为 0 时不产生对应发现。后端可供看板/巡检/告警采集器轮询；Prometheus/Alertmanager 规则接入仍列后续；
- 新增 CLI `nexus-hilbert-cmdb --quality-findings`（默认阈值，输出同结构报告）和 `--fail-on-findings`（有 finding 时非零退出，适合 cron/CI 门禁）；
- 新增前端质量看板 `web/src/cmdb/pages/Quality.tsx`，路由 `/cmdb/quality`（侧栏“资源管理 / 数据质量”与命令面板入口）：
  - 当前概览：模型/实例/关系计数，主机类型、平台类型、集群类型、服务实例宿主覆盖率环图，同时显示分子/分母和缺失数；
  - 阈值发现表：按 `code` 本地化标题与级别，显示对象、观测/阈值，支持排序；区分“尚无 CMDB 数据”“已评估且无发现”“请求失败”；
  - 质量趋势：基于 `/quality/history` 快照绘制 4 条覆盖率曲线（含无障碍数据表与图例），空快照/单次快照给出明确引导；
  - 治理字段覆盖与关系/身份完整性明细；admin 可“记录快照”并刷新趋势，viewer 不渲染写入口；加载失败保留已有数据并给出重试。

### 5.5 Schema/词表兼容性检查

新增只读接口与 CI 门禁命令：

```text
GET /v1/cmdb/schema/compatibility       (cmdb:read)
nexus-hilbert-cmdb --check-schema-compatibility
```

- 按 `AllBuiltinModels()`/`AllBuiltinRelations()` 与 `TargetRelationTypes()` 对比当前数据库；
- 检查模型存在、属性存在且已绑定、属性值类型/列表/唯一标志、静态 choice 值、必填与 ownership、唯一键/展示键、模型关系存在、关系类型/基数以及词表方向和存在性；
- `severity=error` 表示内建 AIOps 契约不可用（缺模型/属性/绑定/choice/关系/关系类型）；`severity=warning` 表示运维自定义漂移（ownership、required、基数、词表方向等），bootstrap 不会覆盖这些漂移；
- 只读、不写 schema；CLI 在 `compatible=false` 时以非零退出，适合发布前门禁；HTTP 返回 `compatible`、检查计数、`errors`/`warnings` 和逐条 issue；
- CLI 新增 `--skip-migrations`，仅允许与只读命令组合，避免基线命令在启动阶段执行 AutoMigrate/回填或触发迁移锁；默认启动仍执行迁移；未知 `--` 选项改为显式报错；
- 只读基线采集脚本与清单见 [CMDB 只读基线采集](../install/cmdb-readonly-baseline.md)（仓库内路径 `docs/install/cmdb-readonly-baseline.md`）；
- 词表检查通过可选的 `RelationTypeByName` 能力完成，测试替身可继续实现原 `Repo` 接口；
- 兼容性检查显式接受已评审的存量 legacy 形态，不再将其作为 warning：`host` 保留 `uuid`/`hostname` 标识、DCIM 模型保留共享 `name` 唯一键、`database` 保留 `uuid`、`ipam_address` 保留 `ipam_address_id` 与非 unique 共享 `ip`、`k8s_node` 保留 `uuid`/`node_name` 及 `node_uid` 非 unique/source_owned、`ipam_scope->ipam_subnet` 保留 many2many 基数。声明位于 `BuiltinModelSpec.Legacy*` / `BuiltinAttributeSpec.Legacy*` / `BuiltinRelationSpec.LegacyConstraints`；其他未声明的漂移仍按 warning 报告。

### 5.6 manager 侧双拓扑影子对账

新增 manager 管理接口（admin）：

```text
GET /v1/topology/shadow-reconciliation
```

- 只读遍历 manager `nodes`，通过 CMDB 确定性 Resolver（`source_system=manager`、`entity_type=topology_node`、`source_id=<nodes.id>`）批量解析（每批 500，最多 5000 节点，超出显式标记 `nodes_truncated`）；
- 返回 `total_nodes`、`mapped`、`unmatched`、`ambiguous`、`stale`、各项比例、阈值、`blocking_reasons`、`ready_to_switch`、批次计数和可选逐节点 `items`；
- 默认切换门槛：`min_mapped_ratio=0.95`、`max_unmatched_ratio=0.05`、`max_ambiguous_ratio=0.00`、`max_stale_ratio=0.02`；空拓扑不会声称可切换，截断也会阻塞切换；
- 不按名称/IP 启发式匹配；节点映射仍通过 5.2 的 admin 身份关联接口人工/受控维护；影子对账本身不写任何 CI、关系或外部身份；
- 后台自动写入/自动维护未启用：需要先明确服务身份写权限、人工审批与审计边界，当前只提供可调用的只读任务和切换门槛指标。

### 5.7 影响面查询缓存与容量基准

- `ImpactAnalysis` 增加默认启用的有界跨请求缓存：默认 TTL 10s、最多 128 条，达到上限时淘汰最早过期项；键为规范化后的完整查询参数 JSON；
- 所有 CI/关系写路径（普通增删改、关系增删/批量、导入、Projection、Call Edge、生命周期清理、DCIM/IPAM/Rack）在入口调用 `InvalidateImpactCache()` 失效缓存；可用 `WithImpactCache(ttl,max)` 调整或关闭；
- 缓存结果为只读共享对象，调用方不得修改；当前 CMDB 尚无行级租户/ACL，引入后缓存键必须纳入授权范围；
- 当前失效模型为单进程写路径主动失效 + 10s TTL，未实现跨进程图版本水位键；多副本部署时其他实例的写入最多 10s 后可见，正式多副本强一致读模型前需要补充图版本键；
- 新增 `BenchmarkImpactAnalysis` / `BenchmarkImpactAnalysisCached`（500 个受影响服务实例的合成内存图）：本机 AMD Ryzen 7 8845H 单次冷查询约 1.34 ms/op、2.05 MB/op、4743 allocs/op，缓存命中约 805 ns/op、640 B/op、4 allocs/op。该数字仅作为代码路径基线与回归对比，不是生产数据容量结论；生产容量基线仍需只读环境实测；
- 未引入独立读模型/图数据库：现有每层批量读取 + 缓存 + 有界遍历已满足 M5.2 的查询基础，后续以生产 P95/P99、截断率和命中率决定是否升级。

### 5.8 质量监控指标、定时快照与告警规则

- CMDB 进程新增质量监控器（默认每 `5m` 评估一次，`NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL=0` 可关闭），复用 `QualityReport` 和 `EvaluateQualityFindings(DefaultQualityThresholds())`；
- `/metrics`（CMDB 默认 `:9102`）新增低基数指标：
  - `nexus_hilbert_cmdb_quality_findings{severity}`（`critical`/`warning`）；
  - `nexus_hilbert_cmdb_quality_missing_ratio{metric}`（主机/平台/集群/实例宿主、孤儿关系、关系缺证据、身份 stale、生命周期缺失）；
  - `nexus_hilbert_cmdb_quality_last_success_timestamp_seconds`、评估耗时直方图与评估错误总数；
  - 自动快照成功时间戳与失败总数；标签不含主机名/CI ID/URL 等高基数字段；
- 新增可选定时快照：`NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL`（默认 `0` 关闭；启用后启动时先记录一次，之后按周期写入 append-only `c_quality_snapshots`）；自动快照失败不停止监控循环，失败计数和日志保留，下个到期 tick 重试；
- 更新 `deploy/install/prometheus-rules.yml` 与 Helm `files/prometheus-rules.yml`（两份保持字节一致）：
  - `NexusHilbertCMDBDown`：CMDB `/metrics` 2m 不可抓取；
  - `NexusHilbertCMDBQualityCriticalFindings` / `...WarningFindings`：阈值发现持续存在；
  - `NexusHilbertCMDBQualityMonitorStale`：15m 无成功评估（含指标缺失检测）；
  - `...EvaluationErrors` / `...SnapshotErrors`：评估/快照错误增长；
- 新增 Runbook [CMDB 数据质量监控与告警](../runbooks/cmdb-data-quality.md)，记录指标、配置、排查与回滚；Compose / Helm / 原生清单和 `.env.example` 已暴露两个环境变量；
- 边界：快照表暂无自动保留清理；多个 CMDB 副本同时启用自动快照会写入重复趋势点，当前默认单副本部署；阈值调整仍需通过 HTTP 查询参数或后续配置扩展。

### 5.9 RFC-013 P1 访问审计基础（部分实施）

- 新增 append-only 表 `c_access_audits`（`internal/cmdb/model/ci/access_audit.go`，由 CI Migrate 创建），与写审计 `c_records` 分离；字段包含时间、租户 `default`、请求/链路 ID、操作者、动作、资源类型/ID、属性 ID、sensitivity、结果、稳定 reason code 和受 4 KiB 上限约束的 JSON detail；
- 新增 `AccessAuditRepo` 持久化端口、`Usecase.RecordAccessAudit`/`ListAccessAudits` 与 store 实现；detail 不保存密码、文件内容、请求正文或 token；
- 密码显式读取 `GET /instances/{id}/attributes/{attr}/password`：
  - 保留 admin/superuser 门禁，改为 handler 内鉴权以便记录拒绝；
  - 成功读取前同步写审计（allow），审计失败则不返回密码值；非 admin 记录 deny（`admin_required`）后返回 403；
  - 支持可选 `reason`/`ticket_id` 查询参数写入审计 detail，响应仍 `Cache-Control: no-store`；日志和审计均不含密码值；
- 文件属性值读取 `GET /instances/{id}/files` 记录 `read_sensitive` 审计；敏感读取审计失败时 fail-closed；
- 新增 admin-only 查询接口 `GET /v1/cmdb/audit/access`（支持 from/to/actor_user_id/action/resource_type/resource_id/tenant_id/limit，默认 50、上限 200，返回 `{items,total}`）；已登记到 API catalog，但从 `cmdbMachineReadDeniedPrefixes` 排除，机器 token 不可查询审计；
- 新增访问审计保留清理：`AccessAuditRetentionRepo`、`Usecase.CleanupAccessAudits` 与 store 实现；显式维护命令 `--cleanup-access-audits`（支持 `--dry-run` 统计与 `--audit-retention-days` 覆盖，默认取 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS=180`）；删除与写入 `audit_cleanup` 审计行在同一事务，未删除时不写审计；清理截止时间严格小于 cutoff，不会自动定期执行；
- ACL 策略表/决策引擎与 `read_sensitive` 敏感入口授权见 5.10；`export` 字段授权与导出审计、服务端导出入口、租户 claim/`tenant_id` 行隔离仍未实施，等待 RFC-013 Q1–Q5 评审后继续 P2/P3。

### 5.10 RFC-013 P2 ACL 策略基础（部分实施）

- 新增表 `c_acl_policies`（策略）和 `c_acl_policy_versions`（append-only 版本标记），由 CI Migrate 创建；
- 新增策略模型/决策引擎 [acl.go](../../internal/cmdb/biz/ci/acl.go)：
  - 主体 `user/role/tenant/token`，资源 `global/model/ci/relation/attribute`，动作覆盖 read/search/impact/write/delete/export/password_read/read_sensitive/manage_schema/manage_acl/audit_read/resolve_identity/link_identity/projection_write；
  - 显式 `deny` 优先于 `allow`，无策略时使用默认角色/scope 矩阵；superuser 绕过；`allow` 策略写入时校验资源存在性（模型/CI/关系/属性；模型/全局 id 0 通配除外），`deny` 允许预创建；
  - CI/attribute 可通过 `ModelID` 继承模型级规则，模型 `resource_id=0` 为模型通配；
  - 模式 `off`（默认兼容）、`shadow`（评估并记录 would-deny，不拒绝）、`enforce`（已接入入口拒绝）；
- 新增策略管理 API（admin-only，策略变更、版本号递增和 `policy_change` 审计在同一事务）：
  - `GET /v1/cmdb/acl/policies`（过滤 subject/resource/action/effect，返回 items/total/version）；
  - `POST /v1/cmdb/acl/policies`（幂等 upsert，按 subject/resource/action/effect 自然键）；
  - `DELETE /v1/cmdb/acl/policies/{id}`（软删除）；
  - 已登记 API catalog，并从 `cmdbMachineReadDeniedPrefixes` 排除 `/v1/cmdb/acl/`，机器 token 不可管理策略；
- 策略决策缓存：`Usecase` 按 `c_acl_policy_versions` 最新版本号缓存 `c_acl_policies` 列表，版本未变时复用；他进程通过策略 API 变更并递增版本后下次决策自动重载；本进程 `UpsertACLPolicy`/`DeleteACLPolicy` 成功后立即失效缓存；
- 已接入的强制执行入口：
  - 敏感读取：`GET /v1/cmdb/instances/{id}/files` 的 `read_sensitive` 和密码显式读取的 `password_read`；`enforce` 下默认 `user` 不能读文件属性值，`admin` 允许，可用显式 `allow`/`deny` 覆盖；
  - 实例：列表/详情（`read`）、创建/替换/更新（`write`）、删除（`delete`）、baseline（`read`）、rollback（`write`）；创建/替换按模型级规则判定，其余按 CI 级规则并继承所属模型策略；
  - 关系：children/parents 读取、层级搜索/全树/统计（按根 CI `read`）、路径搜索（按 source 与路径模型 `read`）、两点新增/删除（两端 CI `write`/`delete`）、按边 ID 删除（关系资源 + 两端 CI `delete`）、批量关联（所有涉及 CI `write`）；删除两点关系时已不存在的端点跳过校验，保持 DELETE 幂等 204 语义；
  - 搜索/质量/导入/影响面检查：实例搜索要求全局 `search`，`enforce` 下按模型 `search` 权限构造查询限制，并把显式 CI `search` deny 作为排除条件，过滤在计数/分页/聚合之前完成；质量报告/历史/发现要求全局 `read`；导入预览要求目标模型 `read` 及涉及既有 CI/父端点的 `read`，提交要求目标模型 `write` 及涉及既有 CI/父端点的 `write`，逐项在单事务写入前校验，任一拒绝整体返回 403 且不产生部分写入；影响面要求全局和起点 CI 的 `impact`/`read`，遍历时按边和端点过滤不可见关系，业务服务 rollup 同样过滤，响应返回 `filtered`/`filtered_count`，且授权过滤结果不走跨请求影响面缓存；搜索/影响面过滤在 `enforce` 生效，`shadow`/`off` 保持原有行为；
  - 服务端导出：新增 `POST /v1/cmdb/export`（请求 `q/sort/fields/max_rows/file_name`，默认 5000、上限 10000 行），要求全局和可见模型的 `export`+`search` 权限；`secret` 字段永不导出，`sensitive` 字段在 `enforce` 下需 `read_sensitive`（`shadow` 记录 would-deny 但保留字段，`off` 兼容）；返回搜索行结构 `{filename,fields,omitted_fields,rows,exported,total,truncated}`；成功前同步写 `export` 访问审计（`filename/row_count/total/truncated/fields/omitted_fields`，不写行内容），审计失败 fail-closed；新增 `POST /v1/cmdb/export/authorize` 供包含前端派生字段/关系槽位/非 CI 历史的本地导出在执行前校验全局 `export` 并写同样的导出审计（仅记录 source/filename/row_count/fields，不接收行内容），前端所有导出菜单已接入服务端导出或该授权审计接口；已登记 API catalog；
  - DCIM/IPAM、Discovery 与 Projection/identity：DCIM/IPAM 路由按模块级全局 `read`/`write` 准入，并对带 CI/模型地址的操作补充逐资源校验（DCIM/IPAM 节点、网段、作用域、地址与机柜设备操作的 CI `read`/`write`/`delete`，创建节点/网段/作用域/分配地址校验模型 `write`）；Discovery 读取/写入按全局 `read`/`write`、模板导出按全局 `export` 准入，并对按模型引用的 target/relations/discoverable 接口校验模型 `read`/`write`/`delete`，池接受校验已有 CI `write` 或目标模型 `write`（规则/账号等非 CI 配置仍模块级）；文件路由上传/删除要求全局 `write`/`delete`，下载与预览 URL 要求全局 `read_sensitive` 且成功读取前同步写 `read_sensitive` 审计（审计失败 fail-closed），预览配置读要求 `read`（配置写仍 admin 门禁）；拓扑视图读取/写入按全局 `read`/`write` 准入，历史读取按全局 `read`、关系词表读取按 `read`/写入按 `manage_schema`，模型配置读取按 `read`、写按 `manage_schema`（仍叠加原 admin 门禁），偏好/层级视图按 `read`/`write` 准入；Projection 批次写、批次状态查询、身份解析、身份关联分别要求全局 `projection_write`/`read`/`resolve_identity`/`link_identity`，`enforce` 下按项校验模型 `projection_write`，拒绝项返回稳定 reason `acl_denied` 并写入 ledger；`shadow` 记录 would-deny，`enforce` 拒绝并写访问审计；搜索/导入/影响面/导出/Projection 的 `shadow` 模式已输出逐模型/逐节点/逐行/逐项 would-deny 日志；`enforce` 下实例 get/list/search 普通读取对 `secret` 字段一律省略、对 `sensitive` 字段校验 `read_sensitive`（`shadow` 仅记录 would-deny，`off` 保持兼容）；
  - 可观测性：新增固定标签指标 `nexus_hilbert_cmdb_acl_decisions_total{mode,action,result}`、`nexus_hilbert_cmdb_acl_policy_version`、`nexus_hilbert_cmdb_audit_write_errors_total`（启动时由 `WithACLMetrics` 注册，不含 user/email/CI/model 标签）；同步新增 `nexus-hilbert-cmdb-acl` Prometheus 告警组（审计写失败、enforce 拒绝升高、shadow would-deny、策略版本变化）与 [CMDB 访问控制 Runbook](../runbooks/cmdb-access-control.md)；
  - `shadow` 只记录 would-deny 日志而不改变响应；`off` 短路不做额外读取；评估错误在 `shadow` 下记录并允许，在 `enforce` 下 fail-closed；
- 新增配置 `NEXUS_HILBERT_CMDB_ACL_MODE=off|shadow|enforce`（默认 `off`），已暴露到 Compose/Helm/原生清单和 `.env.example`；
- 实现决策：Q1–Q5 默认决策见 [ADR-040](../adr/ADR-040-cmdb-access-control-defaults.md)；搜索/影响面/导入行级过滤在 `enforce` 下生效，`shadow` 记录 would-deny；租户隔离实现见 5.12；Q4 字段加密/审批流按后续独立 RFC 处理。

### 5.11 敏感字段分级基础

- 属性视图（`GET /v1/cmdb/ci-types/{ref}/attributes` 等返回的 `Attribute`）新增 `sensitivity` 字段，取值 `public` / `internal` / `sensitive` / `secret`；
- 派生规则：password/link/file 固定 `secret`；可显式用 `option.sensitivity` 覆盖（合法等级内）；computed/reference 默认 `sensitive`；名称含 password/secret/token/credential/key 等默认 `secret`，含 ip/mac/serial/uuid/owner/contact/email/phone/hostname 默认 `internal`；其余 `public`；
- 该分级是元数据，供前端脱敏、导出策略和后续审计策略使用；普通读取仍沿用既有秘密字段不返回、历史脱敏与密码显式读取日志；不替代 ACL/租户隔离。

### 5.12 RFC-013 P3 多租户行级隔离基础（部分实施）

- 租户标识：采用字符串 `tenant_id`（Q1 实现决策），默认保留值 `default`，允许字符 `[A-Za-z0-9._:-]{1,64}`；JWT `auth.Claims` 新增 `tenant_id` claim，`auth.Middleware` 校验并写入 `tenantctx.Tenant.TenantID`，非法 claim 直接 401；manager CMDB 调用 signer 透传调用者 `tenant_id`；IAM 登录请求支持可选 `tenant_id`（`default` 或 `org:<id>`，`org:<id>` 通过用户当前成员关系校验，superuser/admin 可显式跨租户选择 org；refresh 保留租户并重新校验成员关系）；API access key 创建时绑定创建者当前租户，exchange 把绑定租户写入 token claim；
- 表与索引：为 `c_cis`、`c_ci_relations`、`c_records`/属性/关系/触发器历史、`c_quality_snapshots`、`c_ipam_*` 扫描/历史、`c_dcim_operation_histories`、`c_ci_layer_mappings`、`c_topology_views`/`c_topology_view_groups`、`c_acl_policies`/`c_acl_policy_versions`、`c_ci_external_identities`、`c_ci_projection_batches`/`items`、`c_files`、`c_ad_rules`/`c_ad_ci_types`/`c_ad_ci_type_relations`/`c_ad_rule_sync_histories`/`c_ad_accounts`/`c_ad_ci`/`c_ad_exec_histories` 以及 agent 控制面表 `c_ad_agent_principals`/`c_ad_eulers`/`c_ad_enrollment_tokens`/`c_ad_euler_task_states`/`c_ad_report_receipts` 增加 `tenant_id`（已有 `c_access_audits.tenant_id`）；外部身份、Projection 批次/条目及 Discovery 规则名称唯一键扩展为包含 `tenant_id`，CI Migrate 在 AutoMigrate 前删除旧单租户唯一索引（SQLite/MySQL 兼容）；旧数据由列默认值回填 `default`；
- 数据层强制：新增 `dbx.EnsureTenantScope` GORM query/create/update/delete 回调，按调用 context 的租户自动写入和过滤 `tenant_id`；显式 `Table(...)` 查询和原生 SQL（搜索、关系层级、影响面、质量聚合、Service Layer、Projection 状态、IPAM/DCIM/Rack/History 联表）补充租户过滤或端点租户匹配；
- 业务层：ACL 策略缓存按租户分片；访问审计默认使用调用者租户；Projection identity/ledger、Discovery 规则/目标/账号/池、Discovery agent 控制面（principal 认证跨租户按 PublicID 查找后写入 principal 租户上下文，agent 后续 euler/task/receipt 均在所属租户内）、文件元数据、触发器异步历史与文件清理保留触发方租户；CMDB CLI 增加 `--tenant-id` 用于维护命令；
- 验证：新增跨租户隔离测试覆盖 CI 读写/搜索/关系遍历/影响面、ACL 策略隔离与缓存、访问审计、Projection 身份/状态、文件元数据、Discovery 规则及 JWT claim 校验；
- 边界：模型/属性/关系词表 schema 继续部署级共享；API key 绑定租户、跨租户超级管理员显式 claim 与拓扑视图/agent 控制面租户隔离已实现；审计保留清理按选定 `--tenant-id` 执行。

## 6. 后续 M5.2 剩余项与边界

- **模型级/CI 级 ACL 与多租户隔离**：设计草案见 [RFC-013](../rfc/RFC-013-cmdb-access-control-multitenancy.md)；P1 访问审计、P2 ACL 策略/入口/敏感读取/服务端导出、P3 核心表 `tenant_id` 行级隔离、claim 传播、活跃 org 选择与跨租户回归测试已实施（见 5.9–5.12）。剩余边界包括部分前端导出菜单/批量统计过滤、agent 控制面表与跨租户共享策略，以及 Q2–Q5 产品/安全确认。
- **敏感字段访问审计与审批**：只实现了敏感字段分级元数据和既有秘密字段读取日志；统一的敏感字段读取审计表、审批流和导出审计仍待后续。
- **质量快照保留与多副本调度**：自动快照已实现；`c_quality_snapshots` 暂无自动清理/保留策略，多个副本同时启用会重复记录，尚需按部署规模补充保留与单写者约束。
- **新模型标准字段**：`host`、`platform`、`cluster`、`k8s_node`、`k8s_workload`、`database`、`cache`、`message_queue` 统一声明 `uuid`（参考 vserver ID 字段，text 唯一必填 system 所有权）、`name` 与 `alias`；服务层 `business_service`/`application_service`/`service_instance` 同步补齐 `name`/`alias`；模型专属唯一键继续保留，CI 顶层 `id` 保持数据库主键，`id` 保留给搜索 DSL；新增 `--backfill-model-uuids`/`--backfill-model-aliases`（均支持 `--dry-run`）回填已有值。
- **存量映射回填**：新增 `--apply-host-mapping [--dry-run]`（显式维护命令，事务内执行/回滚），将可映射 legacy server/vserver/vmware 物化为 host/platform，写入 `legacy` 外部身份，镜像目标关系，并按稳定 UUID 匹配回填 `service_instance` 生命周期与宿主关系；legacy CI/关系保留，幂等可重跑。`virtual_platform` 的明确 provider 自动分类为 platform_type，剩余 review 项支持 `--host-kind-overrides` / `--platform-type-overrides` 显式人工决策。
- **双拓扑自动维护/自动写入**：影子对账与切换门槛已实现，但自动把 manager node 写入 CMDB 外部身份未启用；仍需服务身份写权限、审批/审计与回滚方案。
- **跨进程图版本缓存键**：当前影响面缓存依赖单进程失效与 TTL，多副本下不能保证写后立即可见；
- **生产容量与告警接入**：需要在可访问的只读环境运行 `scripts/cmdb-readonly-baseline.sh`（内部使用 `--skip-migrations` 调用 `--check-schema-compatibility`、`--quality-report`、`--quality-findings`、`--plan-host-mapping`、`--sweep-short-lived --dry-run`）并采集真实影响面延迟/截断率/缓存命中率；Prometheus/Alertmanager 规则尚未接入。
- **Schema/词表版本演进流程**：兼容性门禁已具备；正式 revision/别名/废弃策略和自动化版本记录流程仍需结合发布流程评审。

## 7. 验证

- `internal/cmdb/data/ci/store/quality_test.go`：覆盖分类/治理/宿主覆盖/关系完整性/身份/生命周期统计；
- `internal/cmdb/biz/ci/quality_findings_test.go`：阈值发现、默认值、参数校验；
- `internal/cmdb/biz/ci/quality_monitor_test.go`：指标/比例计算、初始与周期快照、快照失败计数、评估失败保留上次成功、禁用/仅快照配置与 Run 取消；
- `internal/cmdb/data/ci/store/access_audit_test.go`、`internal/cmdb/biz/ci/access_audit_test.go`、`internal/cmdb/server/ci/http_audit_test.go`：访问审计持久化/过滤、输入校验、密码/文件权限审计 allow/deny、审计详情不泄漏秘密、查询接口 admin 门禁与参数校验；
- `internal/cmdb/biz/ci/acl_test.go`、`internal/cmdb/data/ci/store/acl_policy_test.go`、`internal/cmdb/server/ci/http_acl_test.go`：ACL 模式/默认矩阵/显式 deny 优先/模型继承、策略校验、策略与版本/审计事务、admin 策略 API 门禁、`enforce` 下文件属性读取默认拒绝与显式策略覆盖；
- `internal/pkg/config/config_test.go`：质量监控/快照间隔默认值与覆盖；
- `deploy/install/prometheus-rules.yml` 与 `deploy/kubernetes/nexus-hilbert/files/prometheus-rules.yml`：新增 6 条 CMDB 质量告警规则并保持两份一致；
- `internal/cmdb/data/citype/store/compat_test.go`：空库不兼容、bootstrap 后兼容、缺失 choice 值报错；
- `internal/cmdb/biz/ci/impact_test.go`、`impact_cache_test.go`：批量传播/截断/过滤、缓存命中/过期/失效、基线与缓存基准；
- `internal/manager/biz/topology/shadow_reconcile_test.go`：影子对账覆盖统计、切换门槛、缺失结果/无 CI 处理、空拓扑与参数校验；
- `cmd/nexus-hilbert/cmdb_wiring_test.go`：manager 影子对账适配器对 Resolver HTTP 契约的请求/响应断言；
- `internal/cmdb/biz/citype/usecase_attr_test.go`：敏感字段分级派生与覆盖；
- `web/src/cmdb/api/quality.test.ts`、`web/src/cmdb/pages/Quality.test.tsx`、`web/src/cmdb/routes.test.tsx`：质量接口、页面状态/权限/空态/失败重试/中英文与路由标签；
- `web/e2e/cmdb-quality-responsive.spec.ts`：真实浏览器（Chrome headless + Vite + route mock）覆盖 390/768/1280/1920px × light/dark × zh-CN/en-US、findings 表格内部横向滚动与末列可达、admin 记录快照、viewer 空库存无写入口、失败重试；截图输出在 `output/playwright/results/`（已忽略）；
- `scripts/test-cmdb-readonly-baseline.sh`：只读基线脚本参数、JSON 校验和失败继续执行回归；
- `internal/cmdb/server/testdata/routes.golden` 与 `internal/pkg/apiscope/api_catalog.json` 已同步 `/v1/cmdb/quality`、`/v1/cmdb/quality/findings`、`/v1/cmdb/schema/compatibility`、`/v1/cmdb/audit/access`、`/v1/topology/shadow-reconciliation`。
