# CMDB 主机/平台/AIOps 拓扑 M0 契约决策（M0–M2）

日期：2026-12-23
状态：已实施（M0–M2 范围内）
关联：[主机、平台与 AIOps 拓扑模型设计](cmdb-host-platform-model.md)、[RFC-011](../rfc/RFC-011-cmdb-service-layer-model.md)、[RFC-012](../rfc/RFC-012-infra-cmdb-controlled-projection.md)

本文记录 M0–M2 阶段冻结的实现契约，避免模型、写入边界和 Resolver 在后续阶段漂移。M3 及以后的能力（影响面查询服务、监控绑定扩展、K8s 工作负载、双拓扑融合等）不在本轮实施范围内。

## 1. 模型与 bootstrap

- 新增内置模型：`host`、`platform`、`cluster`，通过 `AllBuiltinModels` / `ensure-builtin-models` 显式 bootstrap；不启动隐式创建。
- 已有 `host` 模型保留其现有配置（bootstrap 不覆盖已有模型/属性/绑定），仅补充缺失属性和绑定。`server`/`vserver` 不在 M1 中被删除或原地改名。
- 模型身份属性采用模型专属名称，避免共享属性字典唯一键冲突：
  - `host.host_uuid`（unique，ownership `system`）
  - `platform.platform_code`（unique，ownership `system`）
  - `cluster.cluster_code`（unique，ownership `system`）
- 新建模型由 `CreateType` 自动把唯一属性绑定为 required，bootstrap 仅对**本轮新建模型**把唯一绑定所有权修正为 `system`；已有 `host` 模型保留原唯一键（如 `external_id`）和原绑定配置，不强行改成 `host_uuid`，身份迁移通过 Resolver/Projection 和新属性回填推进。
- 控制枚举使用静态 choice 属性：
  - `host_kind` = `physical_server` / `virtual_machine` / `cloud_instance`
  - `tenancy` = `shared` / `dedicated_host` / `bare_metal`
  - `hypervisor_type` = `kvm` / `vmware` / `hyperv` / `xen` / `hci` / `other`
  - `platform_type` = `bare_metal` / `virtualization` / `hci` / `private_cloud` / `public_cloud` / `other`
  - `cluster_type` = `virtualization` / `hci` / `kubernetes` / `database` / `other`
  - `lifecycle_status` = `planned` / `in_use` / `maintenance` / `retired` / `archived`
- 所有权初版约定：
  - 身份属性 `system`；
  - 分类、云/虚拟化/物理事实、观测与证据字段 `source_owned`（由 Projection/受控采集写入；人工纠正走后续受控 override，不在普通写路径偷偷修改）；
  - 治理字段（`environment`、`owner_team`、`owner`、`criticality`、`lifecycle_status`、`name`）`curated`。
- `environment`、`owner_team`、`owner`、`criticality` 在 M1 bootstrap 中使用普通 text+index，不设置全局 choice/reference：属性字典是共享的，强制类型会影响已有模型和已有数据；引用/受控枚举升级在后续治理阶段评估。
- 现网核对后的限制消解（2026-12-24）：共享属性 `owner` 在生产库中已是 `members` 模型引用（`value_type=0`、`is_reference=true`），AI/Ops 模型契约接受该引用，`owner_team` 继续使用 text；`host.mem_total_bytes` / `host.disk_total_bytes` 的历史 TEXT 值通过显式维护命令 `--migrate-host-attribute-types [--dry-run]` 原值转换为 FLOAT，不修改启动迁移行为。

## 2. 关系规则与模型图约束

- 复用现有词汇表：`RUNS_ON`、`DEPLOYED_TO`、`HAS_MEMBER`、`HAS_LOCATION`、`CALLS`、`CONTAINS`、`HAS_INSTANCE`，不新增未评审词表。
- M0 决议（模型图限制）：当前 CMDB 模型关系规则每个模型对只允许一条规则，且方向相反的模型对会触发环路校验。因此 AIOps 故障传播方向占用以下模型对：
  - `host --RUNS_ON--> host`（Many2Many，AllowSelf，用于 VM/云主机→物理宿主）
  - `host --DEPLOYED_TO--> platform`（Many2Many）
  - `host --DEPLOYED_TO--> cluster`（Many2Many）
  - `cluster --DEPLOYED_TO--> platform`（Many2Many）
  - `service_instance --RUNS_ON--> host`（Many2Many）
  - `application_service --DEPLOYED_TO--> platform` / `cluster`（Many2Many）
  - `dcim_rack --HAS_LOCATION--> host`（One2Many）
  - 保留 `k8s_cluster --HAS_MEMBER--> k8s_node`、`business_service --CONTAINS--> application_service`、`application_service --HAS_INSTANCE--> service_instance`、`application_service --CALLS--> application_service`。
- 平台/集群的物理成员关系通过 `host --DEPLOYED_TO--> platform/cluster` 的入边读取，**不再为同一模型对建立反向 `platform/cluster --HAS_MEMBER--> host` 规则**（会破坏模型图无环约束并与传播边冲突）。`HAS_MEMBER` 保留给没有反向传播规则的模型对。
- 使用 Many2Many 而非 One2Many 承载 host/platform/cluster 传播边：CMDB 只有 one2many/one2one/many2many，one2many 会把目标端强制成“只能有一个源”，与多主机/多实例场景相反。

## 3. 写入语义强校验

所有普通写入、导入、Projection API 和关系写入共用同一套纯校验函数；跨字段约束不能只依赖模型关系规则。

- 主机：
  - `host_kind` 在 create/projection 必填且只能是三值；update 只对已提供/合并后的状态校验；
  - `tenancy` 合法值检查；`virtual_machine` 不得带 tenancy；`physical_server` 只能为空/`bare_metal`/`dedicated_host`，带 `cloud_provider` 时必须有 `bare_metal`/`dedicated_host` 证据；`cloud_instance` 不得 `bare_metal`，`dedicated_host` 必须有 `dedicated_host_id`，并要求 `cloud_provider`/`cloud_account`/`region`/`instance_id`；
  - `hypervisor_type` 不允许 `cloud`；`kind_confidence` 在 [0,1]；`kind_observed_at` 必须是时间。
- 平台：`platform_type` 必填/受控；`public_cloud` 要求 `account` 和 `region`。
- 集群：`cluster_type` 必填/受控。
- 关系：
  - `RUNS_ON`：host→host 的源必须是 `virtual_machine`/`cloud_instance`，目标必须是 `physical_server`；`cloud_instance` 仅允许 `tenancy=dedicated_host`（标准共享云主机禁止伪造物理宿主；私有云放置证据在后续版本显式建模）；非 host 来源指向 host 时目标必须已分类；
  - `DEPLOYED_TO`：host→platform 按 host_kind 与 platform_type 组合校验（physical_server 仅允许 public_cloud + bare_metal/dedicated_host；virtual_machine 允许 virtualization/hci/private_cloud；cloud_instance 允许 public_cloud/private_cloud）；host→cluster 要求源 host 已分类；cluster→platform 要求 platform 已分类；
  - `HAS_LOCATION`：rack→host 目标必须是 `physical_server`；
  - `HAS_MEMBER`：platform/cluster→host 目标必须是 `physical_server`（为兼容已有部署规则保留校验）。
- 更新主机时合并已存储值再校验，避免只改 `tenancy` 绕过已有 `host_kind`。

## 4. 身份解析 Resolver 契约（M2）

- 路由：`POST /v1/cmdb/identities/resolve`，只读，受现有 CMDB 鉴权保护，机器 token 需 `cmdb:read`。
- 请求：`{"source_system":"...","items":[{"entity_type":"...","source_id":"..."}]}`；`entity_type` 可省略以跨实体类型查找，此时多个不同 CI 返回 `ambiguous` 和候选，不取第一条。
- 响应状态：`matched` / `unmatched` / `ambiguous` / `stale`；稳定原因码：`identity_unmapped`、`identity_suppressed`、`identity_retired`、`identity_stale`、`mapped_ci_missing`、`multiple_candidates`。
- 解析规则：外部身份键 `(source_system, source_entity_type, source_id)`；已映射 CI 不存在或已软删、身份 retired、`stale_at` 非空返回 `stale`；suppressed 返回 `unmatched`；只读、不创建/修改 CI 或身份，不按名称/IP 模糊匹配；匹配成功返回 `canonical_key`、`confidence=1`、`evidence_source=external_identity`、观测时间。
- 批量上限 500 条（`MaxIdentityResolveQueries`）。

## 5. 存量映射只读规划器（M2）

- 命令：`nexus-hilbert-cmdb --plan-host-mapping`，只读，不写 CI/身份/关系。
- 覆盖来源模型与目标：
  - `server` → `host(physical_server)`；
  - `vserver` → `host(virtual_machine)`；
  - 已有 `host` → 仅校验/复用，缺少或非法 `host_kind` 进入 review，不重复创建；
  - `vmware` → `platform(virtualization)`；
  - `virtual_platform` → `platform`，`platform_type` 未确定前保持 review。
- 报告包含汇总行、可映射项（提议外部身份 `(legacy, source_model, source_id)`）、review 项、跨来源唯一标识冲突（如 server/vserver 同 UUID）和缺失源/目标模型清单。
- 本轮不实现写入回填：存量写入需在 review 清零、确认标识与属性合同后作为独立操作执行；规则和证据先由规划器固定。

## 6. M0–M2 实施边界

- 已实施：内置模型/属性/choice/关系 bootstrap；写入（含导入、Projection）与关系（含单条、批量、发现/导入同事务边）语义强校验；Resolver 接口与存储实现；只读主机映射规划器。
- 后续阶段（M3+）：影响面查询服务与 AIOps 工具改造、监控绑定扩展、K8s 工作负载层与短生命周期 TTL、CALLS/依赖持续采集、双拓扑映射与影子对账、权限/多租户、容量压测与缓存。
