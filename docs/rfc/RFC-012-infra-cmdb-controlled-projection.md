# RFC-012：基础设施数据到 CMDB 的最小受控投影

- 状态：草案（待评审）
- 日期：2026-12-22
- 作者：Claude
- 范围：`internal/manager`、`internal/cmdb`、`cmd/`、`web`、`deploy/`、`docs/`
- 关联：ADR-035、ADR-037、ADR-038、ADR-039、RFC-011（CMDB 三层服务模型）、`docs/design/aiops-topology-entries.md`、`docs/design/discovery-agent-api.md`、`docs/design/cmdb-relation-provenance.md`、`docs/design/cmdb-relation-direction-mapping.md`

## 背景与问题

AIOps 同时使用两张图：manager 拓扑（`nodes.id`）和 CMDB 关系图（`c_ci_relations`、`ci_id`）。两者身份空间独立，当前没有确定性映射；`docs/design/aiops-topology-entries.md` 明确说明名称匹配只是启发式，重名会取第一条。

产品“基础设施”菜单的数据由 manager 拥有：

- `devices` 同时混合身份（`Fingerprint`）、主机静态事实、运维字段（Name/Roles/Environment）、运行态（Online/LastSeenAt/使用率）和拓扑绑定（`NodeID`）；
- K8s 集群/节点清单、网络设备与发现候选、Edge 注册信息；
- `nodes`/`relations` 是一张混合图，包含设备镜像、Kubernetes 成员、APM 服务、网络采集关系和人工关系。

CMDB 拥有 CI 模型/实例、关系边和发现池，但与“可安全持续同步”还有明显距离：

- 内置模型只有 DCIM/IPAM 与三个服务层模板，`host`/`server`/`cluster` 由部署方自建；
- CI 唯一键是模型声明的单个可变属性，没有数据库唯一约束；没有字段级所有权和冲突审核；
- `auto_accept` 使用 `ExistReplace` 覆盖映射字段；UI、导入、发现和通用 API 共享同一写入面；
- 发现池不消费 `AgentReport.ObservedAt`，不更新 `last_seen_at`；`deleted=true` 只写 `stale_at`，没有宽限期和清理任务，池到 CI 的接受不是同一事务；
- 关系 HTTP API 不接收 `evidence_source`/`observed_at`/`confidence`，仅 CLI `--ingest-call-edges` 支持；关系身份不含 `relation_type`，同端点重报会原地改类型；
- 后台调用缺少调用者身份时 fail-closed；没有可用的服务身份。

因此问题不是“要不要复制一份数据”，而是：**AIOps 需要的是统一身份和可治理的资产/关系语义，还是可离线审计的资产台账。** 本 RFC 给出兼顾两者、但风险与成本可控的方案：**身份映射 + 最小受控投影 + 运行态联邦**。

## 目标

1. 建立确定性的 CI ↔ manager 实体映射，让告警、RCA 和影响面不再依赖名称启发式。
2. 把基础设施中低频、稳定、来源可归属的资产事实和已声明白名单关系，通过受控单向链路投影到 CMDB。
3. 保持领域边界：manager 仍拥有基础设施身份、静态事实和运行态；CMDB 拥有资产关系与治理语义；两者不直接共享写入。
4. 所有投影可幂等重放、可审计、可对账、可关闭、可按批次撤销，不自动删除已有 CI。
5. 让 AIOps 后台路径在无用户上下文时可使用专用只读身份，并在 CMDB 不可用时显式降级。

## 非目标

- 不把 `devices`、`k8s_*`、`nodes/relations` 或 CMDB 历史/发现池/回执整库镜像；
- 不同步运行态、Pod/Workload/Event、端口快照、在线心跳和使用率；
- 不做通用双向同步或 last-write-wins 回写；
- 不把 CMDB 作为业务治理字段（owner、business_service、criticality、SLA、lifecycle）的生成器；
- 不让 manager 直接写 `c_*` 表、import `internal/cmdb` 或复用共享 DSN 作为集成通道；
- 不把发现池当作持续同步主通道；
- 不在影子对账和确定性映射完成前合并 AIOps 两套拓扑入口；
- 不新增图数据库或第二套迁移框架。

## 关键决策

1. **混合架构**：采用“最小锚点 + curated 字段 + 运行态按需 hydrate”的混合方案，不采用全量镜像。CMDB 持久化稳定身份锚点、必要静态属性、白名单关系和人工治理字段；详情和运行态实时查询 manager/监控。
2. **事实源划分**：manager 是基础设施身份、静态事实和运行态的事实源；CMDB 是资产模型、关系语义和业务治理字段的事实源。属性级所有权必须在写入边界强制执行，不能依赖 connector 自律。
3. **同步链路**：新增独立 connector 进程。manager 提供窄的机器只读同步模型，CMDB 提供专用 Projection API；connector 只经 HTTP 调用两端，不直读表、不直写表。
4. **确定性身份**：CMDB 独占外部身份映射表，键为 `(source_system, source_entity_type, source_id)`；CMDB CI 使用不可变 canonical key，原始指纹/UID 仅作为 alias 或 observed 属性。禁止使用 hostname、IP、Device.Name、拓扑 Node.Name 或发现池 unique value 作为身份。
5. **写入契约**：Projection API 是基础设施投影的唯一写入口，批次幂等、逐项结果、字段白名单、provenance、`observed_at` 单调、未知属性 fail-fast；冲突与拒绝按项记录稳定原因并保留审计供 review，不静默覆盖。
6. **访问控制**：同步写身份仅允许 upsert 声明模型/字段/关系，无 DELETE、无 admin、无 import、无密码读取；AIOps 后台读取使用独立只读服务身份，不使用用户 JWT，也不回退管理员。
7. **同步范围**：MVP 只投影主机静态信息、K8s 集群/节点静态信息和 K8s 成员关系；网络设备强身份设备、更多关系按阶段扩展。运行态、凭据/PII、混合拓扑整图和人工治理字段不同步。
8. **删除与生命周期**：源端消失只标记 stale；可配置宽限期后经人工审核软删/归档，绝不自动硬删 CI；手工删除通过 tombstone/抑制防止重建。
9. **发现池定位**：继续用于未知资产 intake 和人工审核；在现有缺口修复前（观察时间、last_seen、stale 生命周期、原子接受、字段所有权、分页），不承担持续投影。
10. **分阶段交付**：先零写入的契约与影子对账，再最小投影，再 AIOps 闭环，最后扩展；每阶段有 kill switch 和回滚路径。

## 目标架构

```text
Edge / K8s controller / SNMP
            │
            ▼
manager（身份/静态事实/运行态 SoR）
   devices / k8s_clusters+k8s_nodes / network devices / topology
            │
            │ 只读同步读模型（机器身份；分页、revision、墓碑）
            ▼
nexus-hilbert-infra-connector（独立进程，单写者）
            │
            │ 专用 Projection API（upsert-only、字段白名单、provenance）
            ▼
CMDB（资产关系与治理 SoR）
   外部身份映射 / CI 静态属性 / curated 字段 / 白名单关系 / stale 生命周期
            │
            ▼
AIOps：确定性实体解析、影响面、责任归属、RCA
       运行态健康继续实时查询 manager/监控，不读 CMDB 副本
```

### 部署与边界

- connector 作为独立进程/二进制部署（`cmd/nexus-hilbert-infra-connector` 或等价入口），使用自己的健康检查、指标、资源配额和单写者租约；过渡期可作为 manager 内独立 worker，但必须保持同样的 HTTP 边界。
- 不新增直接数据库依赖：connector 只走 HTTP；如未来需要本地游标，应优先由 CMDB 的投影账本保存，而不是引入第三套存储。
- CMDB 新表/列由 `internal/cmdb/data` 的 AutoMigrate 和 `cmd/nexus-hilbert-cmdb` 的 `dbx.RunMigrationsLocked` 管理，只做增量变更，旧代码可忽略；不维护独立 SQL 迁移文件。
- 数据库连接预算计入 manager（默认 50/10）、CMDB（默认 20/5）、副本数和 connector（纯 HTTP 不新增 DB 连接）。部署文档需给出示例拓扑和容量说明。

## 数据范围与属性所有权

| 数据项 | 归属/权威 | 是否同步 | 约束 |
| --- | --- | --- | --- |
| 设备身份：`devices.Fingerprint`、硬指纹/legacy 指纹、rebind 别名 | 基础设施 source-owned | 是 | 作为映射/alias，不直接作为可变 UniqueID；canonical key + 外部映射表 |
| 主机静态事实：Hostname、OS、OSVersion、Arch、KernelVersion、CPU/内存/磁盘容量、IPAddress | 基础设施 source-owned | 是（P1 MVP） | diff-only，带 observed_at/revision；IP 变化不影响身份 |
| 主机运维字段：Name、Description、Roles、Environment | 基础设施（ops） | 是，但单独列入所有权矩阵 | CMDB 侧按 source-owned 只读展示；不能同时允许两边编辑 |
| 主机运行态：Online、LastSeenAt、CPU/Mem/DiskUsagePct | 基础设施/监控 observed | 否 | 实时查询；使用率当前无可靠生产写入 |
| 网络设备静态：device_kind、vendor、model、serial、snmp_engine_id、lldp_chassis_id、bridge_base_mac、management_address | 基础设施 source-owned（强身份） | 是（P3，强验证设备） | source_id 取提升指纹的 4 类强标识；vendor+serial 仅普通属性 |
| 网络设备运行态/配置：Reachability、LastPoll、端口快照、轮询配置、credential name | 基础设施 observed/config | 否 | 凭据引用和秘密绝不同步；端口快照为覆盖式高频观测 |
| 发现候选原始数据：SourceData/Interfaces/Links/ExpiresAt/ignored | 基础设施 intake | 否（仅审核入池） | 候选不是长期资产主数据 |
| K8s 集群：绑定后的 Cluster UID、name、version | 基础设施 source-owned | 是（P1 MVP） | UID 未绑定则跳过并进 review；name 是可变更属性 |
| K8s 集群运行态：status、LastSeen、InventorySyncedAt | 基础设施 observed | 否 | 在线状态使用 `EffectiveClusterStatus` 读时推导 |
| K8s 节点：真实 `node_uid`、node name、kubelet_version、capacity、allocatable、白名单 labels/taints | 基础设施 source-owned | 是（P1 MVP） | `node_uid` 为空或 `name:` 占位时跳过/review；labels 采用 allowlist 和大小预算 |
| K8s 工作负载/运行态：Workload、Pod、Event、watch 状态 | 基础设施 observed | 否 | Event 有 24h/5000 TTL；离线分析另建带 TTL 的观测面 |
| K8s 成员关系：`k8s_nodes`（cluster_id + node_uid） | 基础设施 source-owned | 白名单是（P1 MVP 或紧随其后） | 权威源是 `k8s_nodes`，不是 topology；映射为 CMDB `HAS_MEMBER`，结构不传播，按 `inverse_of` 转换 |
| 混合拓扑关系：APM `source=apm`、manual、`edge_enrollment`、`network_collection` | APM/人工/运维 | 默认否 | 不整图复制；`collects_from` 非物理邻接；`NetworkLink` 当前无生产写入方 |
| CMDB curated：owner、owner_team、business_service、criticality、SLA、lifecycle、DCIM/IPAM、手工关系 | CMDB/ITSM | 永不覆盖 | 冲突进 drift/review；同步不产生业务治理 |
| 秘密与 PII：Edge token、K8s Secret/telemetry token、SNMP community、trigger 凭据、密码、个人邮箱/进程命令 | 敏感/个人 | 禁止 | 正向 allowlist + payload 扫描；只传引用或 has_* 标志 |
| 投影元数据：外部身份映射、canonical key、last_observed_at、stale_at、drift/review、批次账本、游标 | CMDB/connector 新增 | 新增 | 不复用无业务写入的 `c_cis.status`/`heartbeat` |

### 属性所有权策略

| 策略 | 含义 | 谁能写 |
| --- | --- | --- |
| `source_owned` | 基础设施事实 | 仅 Projection API 或经审核的显式覆盖 |
| `curated` | 业务治理值 | CMDB 人工/导入/流程 |
| `observed` | 最近观测时间、来源、置信度 | connector/系统 |
| `system` | 内部标识和生命周期字段 | 系统 |

P0 产出逐模型逐属性的所有权矩阵并签认。写保护必须覆盖所有写路径：CMDB UI、导入、通用实例/关系 API、发现池和 connector。`curated` 字段被投影请求触碰时拒绝或进入 drift/review，不静默覆盖；UI 上 `source_owned` 字段显示来源徽标和只读状态。

## 数据模型与契约

### 外部身份映射

新增 CMDB 拥有的表（由 `internal/cmdb/data` 的 `Migrate` 创建）：

```text
c_ci_external_identities
  source_system          -- 例如 manager；包含部署/DR 命名空间
  source_entity_type     -- device / k8s_cluster / k8s_node / network_device
  source_id              -- 来源稳定标识
  ci_id                  -- 对应 CMDB CI
  canonical_key          -- 不可变内部键（用于 CI UniqueID 或映射查找）
  identity_kind          -- fingerprint / cluster_uid_node_uid / strong_network_id
  identity_state         -- active / aliased / replaced / retired / merged / suppressed
  observed_at
  last_seen_at
  stale_at
  created_at / updated_at
```

- 唯一索引：`(source_system, source_entity_type, source_id)`；`ci_id` 建普通索引，允许一个 CI 对应多条 alias（设备 rebind、K8s `name:`→UID 迁移、集群重建）。
- canonical key 由映射层生成，不随原始指纹变化；CMDB CI 的唯一属性使用 canonical key，原始指纹/UID 保留为 alias 与 observed 属性。
- 身份生命周期状态机：`active / aliased / replaced / retired / merged / suppressed`。覆盖 rebind、重装、node UID 迁移、集群重建、软删后同指纹重注册、手工删除 CI 后的抑制重建、DR 命名空间。
- 跨来源 canonical asset 规则在 P0 明确：同一物理机可能同时是普通 Edge Device、K8s node host 和网络设备。默认不静默合并：`host` CI 由设备指纹确定；`k8s_node` 作为独立 CI，通过 `RUNS_ON` 关联宿主；`device_id` 存在时建立关系，不存在时进入 review。merge/split、replacement/克隆判定需审核和审计。

### manager 同步读模型

新增窄的机器只读端点（例如 `/api/v1/manager/infra-sync/v1/{entity}`，最终路径以 API 设计为准），返回：

- 主机：hashed/原始 `Fingerprint`、身份别名、Hostname、OS/Arch/Kernel、IP、容量、Roles/Environment、`updated_at`、单调 `revision/sequence`、删除墓碑；
- K8s：Cluster UID（绑定状态）、集群名称/版本、节点真实 `node_uid`/name/版本/容量、成员关系、`updated_at`/revision、墓碑；
- 网络设备：提升指纹的强身份、厂商/型号/序列号/管理地址、`updated_at`/revision、墓碑；
- 分页游标、真实 `total`、快照一致性保证和版本协商。

现状约束：manager 设备 HTTP DTO 不暴露 `Fingerprint`，列表的 `Total` 是当前页长度；K8s node DTO 没有 `updated_at`/revision 和墓碑流。因此不能直接复用现有用户 API，必须新增同步读模型，并纳入权限、审计和契约测试。

### CMDB Projection API

新增内部接口（建议路径 `/api/v1/cmdb/projection/v1/batches`）：

- 认证：专用同步机器身份，scope 为 `cmdb:projection`（需同时持有 `cmdb:read`）；只能 upsert 声明模型/字段/关系，不提供 DELETE、admin、import、模型配置或密码读取。
- 请求包含：`source_system`、`batch_id`、`source_revision`/`observed_at`、`dry_run`、`items[]`（`item_key`、实体类型、source_id、模型、字段值、可选关系）。
- 响应逐项返回：`applied`、`unchanged`、`conflict`、`rejected`，附原因和当前值摘要；批次级幂等：完整批次重复提交返回原始逐项结果，上次部分失败的批次以同一 `batch_id` 重提时按账本续跑缺失项，不返回成功的部分结果。
- 服务端执行：字段白名单/所有权检查、必填/默认校验、`observed_at`/revision 单调检查、未知属性 fail-fast、关系类型/端点/方向/基数检查。
- 写入投影账本（`c_ci_projection_batches`、`c_ci_projection_items`）：批次与 item 幂等键、`source_system`、`source_id`、`observed_at`、字段新旧摘要、模型/规则版本、服务身份、逐项结果与稳定原因，供审计、对账和后续批次撤销/恢复；外部身份映射保存在 `c_ci_external_identities`。
- 新资产处理（MVP 解释）：显式提供模型引用（`model`/ModelRef）且能生成确定性 `(source_system, source_entity_type, source_id)` canonical key 的新实体，视为可解析映射，允许创建其 canonical CI；缺少或无法解析模型、模型声明不匹配、canonical key 已被未映射 CI 占用（冲突）、唯一属性非 `source_owned`/`system` 等模型配置不合法、字段不支持/敏感/非 `source_owned`、必填缺失或类型非法、或来源身份不可解析/超宽的，按项拒绝或返回冲突并写入账本。发现池/review 门禁不在本轮 MVP 实现，可在后续策略中补充；不得把未映射或歧义实体静默合并到既有 CI。
- 关系写入：通过同一批次或独立投影端点，显式携带 `evidence_source=collector:manager`、`observed_at`、`confidence`；只接受白名单关系。

### 关系写路径与词表

- 关系身份纳入 `relation_type`（或强制同一端点对只能有一种关系），避免同端点重报原地改类型。
- 支持并校验 `evidence_source`、`observed_at`、`confidence`；旧观察不得覆盖新观察；更新和类型变更补写关系历史。
- 按 `evidence_source` 回收/更新 connector 自有边，不触碰手工和其他来源边。
- 新增 `collector:manager` 常量、文档和测试（它是普通字符串，不需要 ontology 流程）；关系类型语义仍由 topocortex/CMDB 目标词表管理。
- 显式映射表：manager 关系类型 → CMDB 关系类型，包含存储方向、传播方向、weight、`inverse_of`。只同步白名单关系；CMDB 存储保持 whole→part，connector 按 `inverse_of` 交换端点。
- 首批只同步 K8s 成员关系（`k8s_nodes` → `HAS_MEMBER`，结构关系不传播）；`RUNS_ON` 待 topocortex 声明 Node→Host 语义且权威确定后再做。不同步 `network_collection`、APM `deployed_on`、手工/`edge_enrollment` 关系和无生产写入方的 `NetworkLink`。
- 修正现有语义缺口：`DEPLOYED_TO`/`DEPLOYS_TO`、ownership 无 `OWNED_BY` 目标词、`RUNS_ON` 未声明 Node→Host；明确 topocortex 与 CMDB 词表的单一权威并版本化。

### 发现池定位

发现池/Agent API 继续承担未知资产 intake 和人工审核，不作为持续投影主通道。若未来需要复用它做同步，必须先完成：消费 `ObservedAt`、写 `last_seen_at`、stale 宽限期/清理/查询 DTO、池→CI 与 receipt 原子性、字段所有权/白名单 `auto_accept`、peer 分页、同/跨 target 唯一性和 `collector:manager` 语义。P0 ADR 必须唯一选定 Projection API 作为主写入契约。

## 同步语义与运行规则

### 幂等、顺序与一致性

- connector 生成稳定 batch/item 幂等键；增量使用 revision/updated_at 游标，周期性全量对账兜底。
- 只写 diff 字段；CMDB 服务端以 `observed_at`/revision 单调条件更新，拒绝乱序旧观察并记指标。
- 同一实体单写者/租约，避免并发覆盖；全量对账使用一致分页并记录 `total`/`truncated`，不能用 `expand_topology` 的截断结果宣称“未解释差异 0”。
- 影子对账报告必须分类：matched、only-infra、only-cmdb、identity unmatched/ambiguous、source-owned 属性差异、curated 差异、关系 missing/extra/mistyped、stale/orphan、截断/覆盖不足、禁止字段/PII 命中。

### 删除与 stale 生命周期

- 源端软删、K8s 硬删/TTL、拓扑清理补偿统一转换为 `stale_at`/`missing_since`，不直接映射为 CMDB 删除。
- 可配置宽限期（具体天数按生产基线和合规要求签认，不在代码中硬编码），期间重现自动清除 stale。
- 期满经人工审核后软删/归档，绝不自动硬删 CI；批量消失设置异常阈值和双人复核。
- 手工删除同步 CI 时写入 tombstone/抑制状态，避免下一条未变化报告自动重建；删除、合并、恢复均有审计和可撤销路径。

### 失败隔离、背压与容量

- connector 独立故障域：严格超时、批量上限（不超过现有 discovery 1000 条/批，关系批量另设上限）、限并发、指数退避+抖动、熔断、DLQ/重放；CMDB 故障只暂停同步，不阻塞 manager 注册、心跳、拓扑。
- diff-only 变更检测，避免周期全量刷新写 CI；关注同模型行锁和长事务；导入 5000 行单事务不作为同步原语。
- 初始导入或大批量修复期间暂停/抑制 CMDB 触发器（现有触发器为 128 容量内存队列、无重试、满即丢）；上线前审计已有 webhook 规则，决定按 origin 抑制、暂停或补持久队列。
- 评估同步对交互式查询延迟、模型锁、历史表和备份增长的影响；测量生产资产规模/变更率/表增长后再定批大小、周期与保留期。

### 可观测性

新增低基数指标（禁止 user_id、email、device_id、ci_id、完整 URL 等高基数字段）：

- 同步延迟、批次成功/失败/重试、写入实体/关系数、单批耗时；
- 未匹配/歧义实体、属性/关系冲突、stale 数量、被拒绝/跳过、旧 observed_at 被拒、DLQ 深度；
- CMDB 5xx/延迟、DB 连接池/事务时长/锁等待、历史/池/回执增长率、触发器丢弃数；
- 权限失败、凭证到期、kill switch 状态。

补齐 CMDB 请求/领域指标、DB pool sampler、带 `trace_id` 的结构化日志和告警 Runbook。影子对账报告需持久化并分配给负责人，包含差异归因和保留策略。

### 保留、敏感数据与合规

- 严禁 Edge/K8s/SNMP/trigger 凭据、token、community、Secret、密码、私钥、个人邮箱/进程命令进入 CI 属性、发现报告、历史或 webhook；负责人优先团队/角色。
- 治理 CMDB 现有风险：password/link/file 值与历史明文入库（仅 API mask）、触发器模板只跳过 `IsPassword`、普通属性可被 webhook 外发。
- 定义历史、发现池、执行日志、receipt、投影账本、软删 CI/关系/值行的 retention、归档、物理清除/匿名化、PII 分类和法务保留；备份、导出和已外发 webhook 纳入处置范围。

## 服务身份、权限与审计

- **同步写身份**：新建专用机器身份/scope（AK/SK 或 sync principal），仅允许声明模型/字段/关系的 upsert，无 DELETE、admin、import、模型配置和密码读取。现有 `cmdb:write` 包含 3 条 DELETE 且无模型/资源级限制，不能直接授予同步。
- **AIOps 后台读身份**：为后台调查/flow 配置独立只读服务身份（或专用读 scope），不再依赖用户 `tenantctx`；无身份/过期/吊销时停止操作并告警，不回退管理员或伪造 token。交互式调用保留原用户身份，系统后台使用固定系统 actor 并在审计中区分（双 actor）。
- **资源授权**：CMDB 当前单租户、无行级 ACL，任何登录用户可读写 CI/关系/发现池。本 RFC 要求明确接受单租户假设并通过 connector 模型 allowlist + 单写者租约兜底，或增加模型/字段/环境/业务单元级限制；映射表和 CI 预留 tenant/org 维度和迁移路径；敏感网络拓扑、管理地址、序列号限制读权限并审计。
- **最小权限与吊销**：AK/SK 吊销只阻止后续交换，已签发 JWT 存活至 TTL（默认 15 分钟）；需监控到期、演练吊销；限制访问 token 进入日志。
- **审批**：人工删除/合并/覆盖 curated 字段、批量同步修复等高风险操作需人工审批、冻结参数和双人复核，不能只依赖 AI reviewer。
- **审计账本**：append-only 记录批次、source_id、observed_at、字段旧/新摘要、证据哈希、模型/规则版本、服务身份、决策、审批人/理由，导出到 SIEM；补齐删除 CI 无 OperationRecord、已有边更新无 RelationHistory、自动接受 ActorEmail 为空等现有缺口。

## AIOps 接入

1. **确定性实体解析**：告警中的 `device_id`、K8s cluster/node UID、IP 等通过外部身份映射解析到 `ci_id`；`cmdb_relation_graph` 和 `find_topology_node` 不再使用名称首条启发式作为默认路径，未匹配/歧义显式返回。
2. **Incident 上下文**：告警/Incident 关联 `ci_id`、owner、business_service、criticality、SLA；`correlate_incident` 使用拓扑/CMDB 关系；RCA evidence 在验证后把 `cmdb_*`、`expand_topology` 从 context_only 升级为可比对证据。
3. **影响面与语义**：影响面遍历遵循 CMDB 关系方向/传播/weight 和 manager 关系语义；运行态健康继续实时查询 manager/监控，CMDB 只回答“是什么、归谁管、依赖谁”。
4. **显式降级**：CMDB 不可用时返回 `cmdb_unavailable`，不把失败画成空数据；AIOps 后台使用只读服务身份并记录系统 actor。
5. **两套入口的收敛**：本 RFC 不直接合并 manager 拓扑与 CMDB 关系图。先建立 CI↔Node 映射、只读联合查询和影子对账；未解释差异归零、语义测试通过、回滚开关验证后，再决定是否收敛为单入口。

## 兼容性、迁移与回滚

- 新表/列全部通过现有 GORM AutoMigrate 和 `cmdbdata.Migrate` / `dbx.RunMigrationsLocked` 增量添加，不维护 SQL 迁移文件，不引入第二套迁移框架。
- 模型 bootstrap：`host`、`k8s_cluster`、`k8s_node`、`network_device` 提供可选模板或管理员显式 bootstrap，不隐式创建猜测模型；实际路由以 `POST /v1/cmdb/ci-types/builtin-models` 为准，并修正文档中 `ensure-builtin` 的漂移。
- 存量 CMDB 模型/唯一键/重复值需先盘点、审计和设计迁移/回填；不可变 canonical key 的引入不能破坏已有 CI/关系，必要变更走受控 rename API，不走 HTTP PUT 直接改唯一值。
- 现有发现体系（euler 规则/目标/发现池、`server/vserver` 的 `machine_uuid`、`oneagent_id`）先盘点归并规则；禁止两个主机采集器无优先级并行上报。
- 新增/变更 API 同步更新 `routes.golden`（当前 201 行）、`api_catalog`（当前 316 条）、authscope、契约测试和文档；修正 ADR/RFC 中的路由数、请求路径与关系唯一键等漂移。
- 升级顺序与版本矩阵：manager、CMDB、connector 需声明兼容版本；Projection API 带版本协商，旧 CMDB 不得静默忽略未知属性（fail-fast 或告警）。
- 回滚：关闭 connector/同步开关即停写，保留映射与已有 CI，不删除数据；吊销机器凭证并等待 TTL；schema 仅增量，旧代码可忽略新表和列；批次撤销/恢复、错误合并 unmerge 通过投影账本执行；回滚前完成备份和恢复演练。

## 分阶段实施与验收

以下数值门槛均为示例，须在试点采集基线和运维/数据治理/安全签认后确定。

| 阶段 | 关键动作 | 验收门槛 | 回滚/退出 |
| --- | --- | --- | --- |
| **P0 基线与契约（零写入）** | 评审并批准本 RFC；签认属性所有权矩阵；定义 canonical identity、跨来源 CI 基数和生命周期状态机；盘点存量模型/UniqueID/重复值/发现池/触发器/连接预算；发布 manager 同步读模型、Projection API、关系写路径修复和机器身份规格；实现只读影子对账工具 | 数据管家/安全/SRE 签认；每字段唯一 owner；生产零写入；影子对账可复现且截断/覆盖量化；威胁模型和迁移/回滚演练通过 | 无写入、无副作用；关闭影子任务即可 |
| **P1 最小投影 MVP** | 部署独立 connector；实现外部身份映射表、字段所有权/写保护、Projection API、manager 同步读模型、投影账本、stale 生命周期和 kill switch；单环境试点主机静态信息 + K8s 集群/节点静态信息 + K8s 成员关系；初始抑制触发器；UI 来源徽标只读展示 | 幂等/乱序/崩溃/超时/跨 target 测试通过；curated 字段和手工关系全路径回归零变化；重复 CI=0；secret/PII 0 命中；旧 observed_at 被拒；删除只走 stale→宽限→审核→软删；CMDB 故障不影响 manager；同步身份不能 DELETE/admin/import/读密码；`go test -race`、arch-lint、契约测试和路由/catalog 测试通过 | 关开关回影子模式，保留映射与 CI；吊销凭证等 TTL；按批次撤销/恢复；禁止删除已有 CI |
| **P2 AIOps 闭环** | 启用只读服务身份；建立告警→CI golden set；Incident 注入 ci_id/owner/business_service/criticality/SLA；`correlate_incident`、RCA evidence、影响面和 IncidentDetail 接入映射与 CMDB；补齐 CMDB 指标/日志/Runbook；保留两套图入口通过映射联动 | 告警→CI 错误绑定=0；自动解析覆盖率达到基线目标；影响面方向/传播语义测试 100% 通过；RCA 评估不劣于基线；CMDB 不可用显式降级；凭证吊销/kill switch 演练通过；治理字段由 curated 流程验收，不归因于同步 | 关闭关系同步/消费开关，保留两套入口；回退代码；吊销只读身份；不删 CI |
| **P3 扩展** | 逐步开放强验证网络设备静态字段、DCIM/IPAM 关联、更多白名单关系；仅在有规模/时延证据后引入 outbox/CDC 作为传输层演进；安全加固（password 属性加密、ACL/租户、漏洞扫描） | 每个新模型/字段重新评审和金丝雀；无通用双向 LWW；关同步/回写可停且不删 CI；retention/审计/SLO 完整；arch-lint/测试/容量/安全门禁通过 | 关闭同步/回写；按字段撤销；不删既有 CI/映射 |

### 验收指标

- 同步：延迟、批次成功率、积压、未匹配/歧义、冲突、stale、拒绝和旧 observed_at 被拒有指标和处置；重复 CI=0；curated 字段被覆盖=0；禁止字段/PII=0。
- AIOps：告警→CI golden set 错误绑定=0；影响面/关系方向和传播语义测试通过；RCA 在 CI/拓扑场景不劣于基线；运行态仍实时查询。
- 运维：kill switch 停写不删 CI；批次撤销、错误合并 unmerge、字段恢复、凭证吊销、同版本升级/回滚演练通过；备份恢复演练通过；安全扫描结果和未覆盖项如实报告。
- 治理：owner/business_service/criticality/SLA 由 CMDB curated 流程维护，覆盖率按治理验收；同步不生成业务归属。

## 反模式与明确不做

- 不整库/整表同步 `devices`、`k8s_*`、`nodes/relations` 或 CMDB 历史/池/回执表；
- 不让 manager import `internal/cmdb`、写 `c_*` 表或共享 DSN 作为集成通道；
- 不用 hostname/IP/Device.Name/Node.Name/discovery unique value 作为身份，不把原始 Fingerprint/UID 直接作为可变 UniqueID；
- 不用用户 JWT 或管理员身份跑后台任务，不把含 DELETE 的 `cmdb:write` 授予同步；
- 不假设 CMDB 已有唯一约束、必填/默认校验或字段所有权；不依赖 `target.Attributes` 自律保证 curated 不被覆盖；
- 不让秘密/PII 进入 CI、发现报告、历史或 webhook；不把秘密放在普通 text/link/file 属性；
- 不把发现池当持续同步主通道，不在补齐生命周期/所有权/原子接受前使用 `auto_accept` 做持续收敛；
- 不复制混合拓扑整图；不把 APM 服务节点、人工/Edge 注册分组、`network_collection`、`collects_from` 或 `NetworkLink` 当资产关系；
- 不忽略 `inverse_of`、whole→part 存储方向、direction/propagates/weight；不忽略同端点改类型、无条件覆盖 observed_at、无自有边回收和无关系历史；
- 不把本地软删、K8s 硬删/TTL、拓扑补偿直接映射为 CMDB 硬删；不因 auto_accept 重建已人工删除 CI；
- 不在没有影子对账、指标、kill switch、保留策略和批次撤销前写生产；不用截断结果宣称未解释差异 0；
- 不把同步耦合进 manager 主链路，不做无限重试/无退避/无 DLQ；
- 不在门禁前合并 AIOps 两套图入口，不做通用双向同步/回写。

## 开放问题

以下问题需在 P0 评审中确认，未确认前不进入生产写入：

1. **需求边界**：是否存在只读联邦 + 按需 hydrate 无法满足的离线资产台账/审计/生命周期/法规留存需求？消费者、SLO 和保留期是什么？
2. **生产基线**：设备/K8s 节点/网络设备规模、日变更率、拓扑规模、CMDB CI 数、历史/池/回执增长、MySQL 连接余量、查询延迟和同步吞吐预算。
3. **生产现状**：实际部署了哪些 `host`/`server`/`cluster`/`team` 模型、UniqueID、属性和已有重复值？是否已有 CMDB API URL、触发器规则、发现池和已接受 CI？是否设置 `NEXUS_HILBERT_SECRET_KEY`、是否使用 SQLite、CMDB 副本数？
4. **跨来源身份**：同一物理机在 Edge Device、K8s node host、网络设备下合并为一个 CI 还是多个 CI 加关系？source priority、merge/split 审批、replacement/克隆/重装/DR、手工删除抑制规则由谁定？
5. **字段与关系权威**：Device 的 Name/Description/Roles/Environment、cluster `props.environment`、手工拓扑关系、CMDB owner/team/criticality/SLA；DCIM/IPAM 与 `Device.IPAddress`/`ManagementAddress`；CMDB 服务层模板与 APM 服务节点；topocortex 与 CMDB 词表谁是语义权威？部署中是否有 live connector？
6. **K8s 策略**：labels/taints/annotations 的 allowlist、基数/长度预算、敏感键过滤；Pod/Workload/Event 是否确有离线分析需求（需要则另建带 TTL 的观测面）。
7. **采集归并**：生产 euler 规则/目标/池/CI 与 manager Edge 指纹、`oneagent_id` 如何归并？主机/云/vSphere/SNMP 是否复用 euler、K8s 是否新建采集器？manager 是发现来源还是独立 connector？旧池行/CI 如何合并/退役？
8. **主写入契约**：确认新建 Projection API 而不是改造 discovery 池/Agent；若坚持复用 discovery，必须明确谁负责补齐观察时间、last_seen、stale 生命周期、原子接受、字段所有权、分页和 `collector:manager`。
9. **权限与审批**：同步身份采用 AK/SK 还是新 sync principal/scope？交互式如何保留原用户身份（on-behalf-of/双 actor）？AIOps 后台使用固定系统 actor 还是只读降级？能否接受 CMDB 当前单租户/无行级 ACL？资源级授权和 mapping/CI schema 迁移路径由谁负责？
10. **删除、保留与合规**：PII 分类、法务保留、物理清除/匿名化、备份/导出/已外发 webhook 处置；历史/池/回执/账本 retention；现有 webhook 触发器是否接受按 origin 抑制/暂停/补持久队列，谁负责丢失告警？
11. **回滚与修复**：是否需要批次 undo、bulk unmerge、按历史恢复字段、错误映射修复？错误合并/覆盖/已触发 webhook/已写历史如何处置？旧 CMDB 对未知字段静默忽略如何改为 fail-fast/告警？
12. **可选回写与离线运行态**：是否存在必须的 CMDB→基础设施回写（如 owner/关键级别）？若有需单独立项、逐字段授权、审批/审计/冲突处理与回滚；是否需要离线运行态/事件分析（应建带 TTL/observed_at 的独立观测面，不写 CI）。

## 参考

- `docs/adr/ADR-035-cmdb-standalone-service.md`
- `docs/adr/ADR-037-cmdb-agent-tools.md`
- `docs/adr/ADR-038-external-observability-sources.md`
- `docs/design/ADR-039-api-access-keys.md`
- `docs/design/aiops-topology-entries.md`
- `docs/design/discovery-agent-api.md`
- `docs/design/cmdb-relation-provenance.md`
- `docs/design/cmdb-relation-direction-mapping.md`
- `docs/design/cmdb-relation-split-plan.md`
- `docs/rfc/RFC-011-cmdb-service-layer-model.md`
- `internal/manager/model/device/model.go`
- `internal/manager/model/topology/model.go`
- `internal/manager/model/k8s/model.go`
- `internal/cmdb/biz/ci/builtin.go`
- `internal/cmdb/biz/ci/discoveryadapter.go`
- `internal/cmdb/biz/discovery/usecase_adc.go`
- `internal/cmdb/server/ci/http_relation.go`
- `internal/manager/biz/aiops/tools/cmdb/client.go`
