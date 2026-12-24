# RFC-013：CMDB 模型/CI 级访问控制、多租户隔离与敏感字段审计

- 状态：已实施（P1 访问审计、P2 ACL 策略/入口/导出、P3 核心表 tenant_id 隔离已完成；Q1–Q5 实现决策见 [ADR-040](../adr/ADR-040-cmdb-access-control-defaults.md)，生产切换 `enforce` 前按 Runbook 评审）
- 日期：2026-12-24
- 作者：Claude
- 范围：`internal/cmdb` 模型/实例/关系/搜索/影响面/导入/投影 API、认证 claims、manager→CMDB 调用链、`web` 控制台、`deploy/`、`docs/`
- 关联：RFC-011（CMDB 服务层模型）、RFC-012（基础设施受控投影）、[M5 实施记录](../design/cmdb-host-platform-m5-decisions.md)、[主机/平台模型设计](../design/cmdb-host-platform-model.md)、ADR-037、ADR-039、`internal/pkg/authzmw`、`internal/pkg/authscope`、`internal/pkg/tenantctx`

## 实施进展（2026-12-24）

已按 P1 落地最小、向后兼容的访问审计基础（详见 [M5 实施记录 5.9](../design/cmdb-host-platform-m5-decisions.md)）：

- `c_access_audits` 表、`AccessAuditRepo`/Usecase 与 store 实现；
- 密码显式读取的成功/拒绝审计（审计失败时拒绝返回密码值）、文件属性值读取审计；
- admin-only `GET /v1/cmdb/audit/access` 查询接口；
- 审计 detail 上限 4 KiB，禁止写入秘密值/请求正文。

进一步实现 P2 基础：`c_acl_policies`、`c_acl_policy_versions`、`ACLPolicyRepo`/策略管理 API（`allow` 策略校验资源存在性，`deny` 可预创建）、默认角色矩阵与 `EvaluateACL`，配置 `NEXUS_HILBERT_CMDB_ACL_MODE=off|shadow|enforce`；文件属性读取的 `read_sensitive` 和密码读取的 `password_read` 已接入 shadow/enforce；策略列表按 `c_acl_policy_versions` 版本缓存并在策略变更/本进程写入后失效；实例 CRUD/list/baseline/rollback、关系读取/层级/路径/新增/删除/批量关联，以及搜索/质量/导入/影响面入口的全局或目标资源检查已接入 shadow/enforce（模型级规则对 CI 继承，关系操作同时校验端点）；`enforce` 下导入在单事务写入前逐项校验既有 CI 与父端点权限，任一拒绝整体 403 且无部分写入。`enforce` 下搜索在计数/分页/聚合前按可见模型与显式 CI deny 限制查询；影响面按边/端点/业务服务过滤并返回 `filtered`/`filtered_count`，且不复用未授权的影响面缓存；已导出固定标签指标 `nexus_hilbert_cmdb_acl_decisions_total`、`nexus_hilbert_cmdb_acl_policy_version`、`nexus_hilbert_cmdb_audit_write_errors_total`。

DCIM/IPAM 路由已按模块级全局 `read`/`write` 接入；Discovery 读取/写入按全局 `read`/`write`、模板导出按全局 `export` 接入；Projection 批次写、状态查询、身份解析、身份关联分别接入全局 `projection_write`/`read`/`resolve_identity`/`link_identity`（`shadow` 记录、`enforce` 拒绝并写访问审计）。DCIM/IPAM 逐 CI/模型、Discovery target/pool 模型/CI 与 Projection 逐项模型校验均已接入（见下文进展）。

访问审计保留清理已提供显式维护命令 `--cleanup-access-audits`（默认 180 天，可用 `--audit-retention-days` 覆盖；`--dry-run` 只统计；删除与 `audit_cleanup` 审计行同事务）。

P3 核心行级隔离基础已实现（见 M5 5.12）：`auth.Claims.tenant_id`、`tenantctx.TenantID`、核心 CI/关系/历史/质量/IPAM/DCIM/ACL/Projection/文件/Discovery 规则与 agent 控制面数据表 `tenant_id` 与租户复合唯一键、GORM 自动范围回调与原生 SQL 过滤、ACL 缓存按租户分片、CLI `--tenant-id`、IAM 活跃 org 登录与 API key 租户绑定；跨租户读写/搜索/关系/影响面/ACL/审计/Projection/文件/Discovery/agent 测试通过。当前 IAM 登录支持可选 `tenant_id=default|org:<id>`（`org:<id>` 校验用户成员关系，refresh 保留并重新校验），API access key 创建时绑定创建者当前租户，exchange 写入 token 的 `tenant_id`。

已新增 ACL Prometheus 告警规则组与 [CMDB 访问控制 Runbook](../runbooks/cmdb-access-control.md)。服务端导出入口 `POST /v1/cmdb/export` 已实现：要求 `export`+`search` 权限、`secret` 永不导出、`sensitive` 在 `enforce` 下要求 `read_sensitive`、带截断上限和 `export` 访问审计；前端搜索页/实例页/IPAM 地址搜索页已改用服务端导出接口；包含派生字段、关系槽位或非 CI 历史的本地导出（DCIM/IPAM 历史等）通过 `POST /v1/cmdb/export/authorize` 校验 `export` 并写导出审计后生成文件。DCIM/IPAM 已补充逐 CI/模型校验，并对 DCIM/IPAM 树与 IPAM 地址列表按 `read` 过滤且重算可见计数；拓扑/历史/关系词表/模型配置/偏好路由已接入模块级或按方法 `read`/`write`/`manage_schema` ACL 守卫；文件下载/预览 URL 成功访问前同步写 `read_sensitive` 审计；Projection 已按项校验模型 `projection_write` 并返回 `acl_denied`；Discovery target/pool 接受已增加模型/CI 校验；`shadow` 模式已对搜索/导入/影响面/导出/Projection 输出细粒度 would-deny 日志；`enforce` 下普通实例 get/list/search 对 `secret`/`sensitive` 字段执行分级省略/授权。

DCIM 房间机柜列表与 IPAM 子网汇总/地址列表已按可见结果过滤并重算计数；搜索结果、影响面与导入行级过滤目前仅在 `enforce` 生效。Q1–Q5 中 Q1 已按字符串 tenant_id 落地实现、Q3 已有 180 天可配置保留，其余产品/安全确认仍待评审。

## 背景与现状

CMDB 是独立进程（`cmd/nexus-hilbert-cmdb`），只验签 manager 签发的 JWT，不读取 IAM 数据库。当前权限与数据保护现状如下：

- **认证与角色**：`auth.Middleware` 注入 `tenantctx.Tenant{UserID, Email, Role, IsSuperuser}`；大部分实例/关系/搜索/质量读接口只要求“任意已认证用户”，模型配置、内置模型 bootstrap、质量快照、密码读取等少数写/敏感接口使用 `requireAdmin`（`IsSuperuser || Role=="admin"`）。
- **机器身份**：API access key 的 `Kind="api"` claim 走 `authscope.Middleware`，按 `internal/pkg/apiscope/api_catalog.json` 限制到审阅过的只读/写入 scope（如 `cmdb:read`、`cmdb:write`、`cmdb:projection`）；有 scope 限制，但没有模型/CI 级细粒度。
- **无模型/CI 级 ACL**：无法限制某用户/团队只能读取或修改特定模型、特定 CI、特定关系；所有已认证用户能看到全量实例、关系、搜索、影响面和导出数据。
- **无行级多租户隔离**：`tenantctx` 仅表示调用者身份；CMDB 绝大多数表没有 `tenant_id`/`org_id`；关系、搜索、发现、投影、质量报告都是部署级全局数据。manager 侧已有 IAM org + casbin，但 JWT 当前不携带 org/租户作用域，CMDB 也无法直接访问 IAM 数据库。
- **敏感字段**：`c_attributes` 的 `IsPassword`/`IsLink`/`IsFile`/`IsComputed` 等标志控制脱敏；属性视图中已返回 `sensitivity`（`public/internal/sensitive/secret`）元数据；普通读取不返回密码值，历史对敏感值做掩码，密码读取接口仅 admin 且写日志；但没有统一的分级策略执行、字段级读权限、导出审批/审计或持久化读审计记录。
- **审计**：`c_records`/`c_attribute_histories`/`c_relation_histories` 覆盖写操作及旧值/新值；敏感字段值在历史中掩码；密码显式读取只有结构化日志，没有可查询的访问审计表。导出、搜索、影响面和普通读没有访问审计。
- **缓存与查询**：影响面缓存键目前只有查询参数，不含调用者授权范围；一旦加入 ACL/租户，缓存必须按授权域隔离，否则会跨权限复用结果。

M5.2 已实现的基础（可复用）：

- 属性 `sensitivity` 分级元数据；
- 模型/关系/词表兼容性检查与内置模型 bootstrap；
- 外部身份解析/关联、质量报告/发现/快照、影子对账和影响面有界查询；
- `authscope` 的机器目录与 scope 约束、`authzmw` 的 manager 侧 casbin 模式。

本 RFC 解决的是“**谁可以读/写哪些模型、哪些 CI、哪些字段，以及在什么租户边界内**”，不把局部角色判断继续堆到各 handler 上。

## 目标

1. 建立统一的 **CMDB 授权决策点**，覆盖模型级、CI 级、关系级和敏感字段级操作，所有入口（HTTP、导入、发现接受、Projection、批量关系、CLI/后台任务）使用同一决策。
2. 提供可审计、可解释的默认策略与显式策略覆盖，支持 `allow`/`deny`，默认不因 ACL 开启而破坏现有单租户部署；支持 shadow/enforce 灰度。
3. 为多租户隔离定义明确的边界、schema 演进和越权测试，不依赖名称/归属属性猜测租户。
4. 让敏感字段的读取、密码显式读取和导出具备字段级授权、脱敏和持久化访问审计；秘密值永不进入日志、审计详情或普通 API 响应。
5. 保持现有认证、机器 scope、admin 门禁和管理接口兼容；不引入第二套迁移框架，不破坏滚动发布。

## 非目标

- 不在本 RFC 内实现通用 IAM/ABAC 平台或新的策略 DSL；只解决 CMDB 资源与字段范围。
- 不把 IAM 数据库搬到 CMDB，也不让 CMDB 直连 Casbin 表；跨边界通过签名 claims、受控管理 API 或独立策略同步实现。
- 不改变 `c_ci_types`/`c_attributes` 作为共享模型字典的事实；模型/关系 schema 默认部署级共享（多租户模型隔离另立议题）。
- 不在首期引入字段级加密或密钥轮换系统；敏感值加密存储、审批流、字段级水印作为后续增强。
- 不删除旧写审计、历史记录、密码标志或现有 `requireAdmin` 路由；只在其上增加统一授权。

## 关键决策

### 决策 1：两层授权 + 显式租户边界

授权分两层，任一失败即拒绝：

1. **租户/工作区边界**（Phase 2）：请求属于某个 `tenant_id`；实例、关系、外部身份、发现/投影批次、ACL 和审计按租户隔离。默认部署使用保留租户 `default`（`tenant_id = 0` 或字符串 `"default"`，见开放问题 Q1），不改变已有数据语义。
2. **资源 ACL**（Phase 1）：在租户内部，按 `(subject, resource, action)` 判定模型/CI/关系/字段权限；资源可以是模型、单个 CI、关系、属性或全局能力。

判定顺序：

1. 无认证 → 401；机器 token 先通过 `authscope` 目录/scope 校验；
2. 超级管理员（`IsSuperuser=true`）或系统内置任务（显式系统身份，非用户请求）→ 读取/管理绕过 ACL，但**敏感字段读取仍受审计**；
3. 租户不匹配 → 404（不暴露资源存在性）或 403（仅当 API 已确认调用者所在租户）；默认采用 404 防止跨租户枚举；
4. 显式 `deny` 优先于任何 `allow`；
5. 没有匹配策略时，`enforce` 模式默认拒绝（fail-closed）；`off`/`shadow` 模式按当前行为兼容并记录判定；
6. 通过 ACL 后，现有业务语义校验、字段所有权（`source_owned`/`curated`/`observed`/`system`）和 `requireAdmin` 门禁仍继续执行，二者是 AND 关系。

### 决策 2：主体与资源模型

**主体（subject）**：

```text
user:<user_id>          登录用户（JWT user_id）
role:<role>             admin / user / viewer（来自已验证 JWT）
tenant:<tenant_id>      租户级默认主体（Phase 2）
token:<token_id>        API access key / 服务身份（只能收窄 authscope scope，不放大权限）
```

首期只支持精确主体与 `role:*`，不支持通配用户；后续如需团队/组，通过 IAM org/group 同步为 `tenant:<id>` 或受控组表，禁止从自由文本 `owner_team` 推导授权。

**资源（resource）**：

| resource_type | resource_id | 含义 |
| --- | --- | --- |
| `global` | `0` | 全局能力：schema 管理、ACL 管理、审计查询、词表维护 |
| `model` | `ci_type_id` | 模型级（覆盖该模型全部实例、属性和关系端点） |
| `ci` | `ci_id` | 单个 CI；可与模型策略叠加 |
| `relation` | `relation_id` | 单条关系（可选，首期关系权限由端点推导） |
| `attribute` | `attr_id` | 字段级（敏感字段、导出字段） |

**动作（action）**：`read`、`write`、`delete`、`export`、`search`（可按 read 归并但单独审计）、`impact`、`password_read`、`read_sensitive`、`manage_schema`、`manage_acl`、`audit_read`、`resolve_identity`、`link_identity`、`projection_write`。

**推导规则**：

- CI 操作需要同时检查 `model`（若有策略）和 `ci` 策略；无 CI 特例时可继承模型策略；`deny` 覆盖模型/CI 的任意 `allow`。
- 关系读取要求两个端点 CI 都可 `read`（或端点所属模型可 read）；关系写入要求两个端点都可 `write` 且关系规则/所有权校验通过；删除要求两个端点都可 `delete`（或关系管理权限）；不存在“只能读关系不能读端点”。
- 搜索/全局查询按可见 CI/模型集合过滤后再执行；不返回不可见 CI 的数量、名称或关系，避免通过搜索/计数旁路。
- 影响面查询先校验起点可 `impact` + `read`，遍历时过滤不可见节点/边；如果过滤掉任何节点，响应必须包含 `filtered: true`/`filtered_count`，不把不可见节点当作普通截断；缓存键必须包含授权作用域和策略版本/租户（当前 M5.2 缓存仅在单进程无 ACL 场景有效，启用 ACL/租户时必须扩展键或禁用跨请求缓存）。
- 批量导入、发现池接受、Projection 写入和关系批量写必须在每个 item/事务边界检查；一条拒绝不能静默部分写入，失败项保留稳定 reason code（对齐 Projection 逐项 reason）。

### 决策 3：策略存储与默认矩阵

新增 CMDB 自有表（AutoMigrate，无独立 SQL 迁移文件）：

```text
c_acl_policies
  id
  subject_type      -- user | role | tenant | token
  subject_id        -- 数字 id 或 role/token 字符串
  resource_type     -- global | model | ci | relation | attribute
  resource_id       -- 0 表示该类型全部（仅 global/model 允许 0 通配）
  action            -- 见上
  effect            -- allow | deny
  reason            -- 人工说明，可空
  created_by        -- admin user id
  created_at / updated_at / delete_marker
  unique(subject_type, subject_id, resource_type, resource_id, action, effect, delete_marker)

c_acl_policy_versions
  id
  version           -- 单调递增；策略变更时递增，用于缓存失效与审计
  changed_by
  created_at
```

- 策略变更通过 admin-only 管理 API（见下）进行，写入时校验资源存在性、动作合法性和主体格式；`deny` 不需要资源存在即可创建（预置灰度）；删除为软删除，保留审计。
- 首期不引入 `priority` 数字；`deny` 恒优先于 `allow`，同一 `(subject,resource,action,effect)` 幂等 upsert；冲突语义由“显式 deny 胜出”明确。
- `off`/`shadow` 模式不改变响应，但 `shadow` 应把 would-deny 写入访问审计并计数，用于切换前盘点和策略调优。
- `enforce` 模式没有任何策略时：超级管理员/admin 拒绝？不，**superuser/admin 始终允许**；普通用户/viewer 按内置角色默认矩阵（下表），避免“开启 ACL 后所有普通用户全部失去读写”的意外停服。内置矩阵不是数据库里的可编辑策略，而是代码默认规则，管理员可以用 `deny` 收窄；需要给特定用户扩权时显式 `allow`。

首期内置默认矩阵（单租户、无显式策略时）：

| 主体 | read / search / impact | write / delete | export | password_read | schema/ACL 管理 |
| --- | --- | --- | --- | --- | --- |
| superuser / admin | allow | allow | allow | allow | allow |
| user | allow | allow（受所有权/语义校验） | allow | deny | deny |
| viewer | allow | deny | deny | deny | deny |
| token（`cmdb:read`） | allow（按 scope） | deny | deny | deny | deny |
| token（`cmdb:write`） | allow | allow（按 scope） | deny | deny | deny |
| token（`cmdb:projection`） | 仅 Projection 合约字段 upsert | 仅 Projection API | deny | deny | deny |

说明：现有 CMDB 对普通用户并未强制 `viewer` 只读（仅前端隐藏写按钮），`enforce` 模式启用后后端才真正执行 `viewer` 只读；这是预期的安全收紧，切换前通过 `shadow` 观察影响并补策略。机器 token 继续先过 `authscope`，ACL 只能进一步收窄，绝不能通过 ACL 获得 scope 之外的写/密码读取能力。

### 决策 4：敏感字段分级与访问审计

**分级与来源**：

- 沿用属性 `sensitivity`：`public` / `internal` / `sensitive` / `secret`；现有 `IsPassword`/`IsLink`/`IsFile` 固定 `secret`，`option.sensitivity` 可覆盖（合法等级内），computed/reference 默认 `sensitive`，名称规则给默认分类。
- 普通列表/详情：`secret` 一律不返回值；`sensitive` 默认掩码或省略，只有 `read_sensitive` 允许才返回值；`public/internal` 正常返回。
- `GET /api/v1/cmdb/instances/{id}/attributes/{attr}/password`：必须 `password_read`（显式策略或 admin），响应 `Cache-Control: no-store`，值不进入日志、审计详情或错误消息；建议请求携带 `reason`/`ticket_id`（可空但审计记录保留）。
- 导出/批量接口：要求 `export`，并遵循相同的字段敏感策略；默认不允许把 `secret` 导出，`sensitive` 需 `read_sensitive` + `export`；导出文件名/行数/字段集合写访问审计，不写行内容。
- 历史/回滚接口继续掩码敏感旧值/新值；回滚写操作按 `write` + `rollback`（归入 write）授权。

**持久化访问审计**：

新增 append-only 表 `c_access_audits`（不复用写审计 `c_records`）：

```text
c_access_audits
  id
  occurred_at
  request_id / trace_id      -- 允许为空；用于与日志/链路关联
  tenant_id                  -- Phase 2，默认租户
  actor_user_id              -- 0 表示机器/系统
  actor_email                -- 仅用于显示；不进入 Prometheus label
  token_id                   -- 机器 token 标识（如有）
  action                     -- read|search|list|export|impact|password_read|read_sensitive|deny|policy_change
  resource_type / resource_id
  attribute_id               -- 字段级访问可空
  sensitivity                -- public|internal|sensitive|secret（若无字段级则为空）
  result                     -- allow|deny
  reason_code                -- 稳定原因码：acl_no_policy|acl_deny|scope_missing|tenant_mismatch|...
  detail_json                -- 受长度上限约束的元数据；禁止写入字段值/密码/请求正文/DSN
  created_at / delete_marker
  index(tenant_id, occurred_at), index(actor_user_id, occurred_at), index(resource_type, resource_id)
```

写入策略：

- `password_read`、`read_sensitive`、`export`、`policy_change` 和所有拒绝（`deny`）**同步写审计**；审计写入失败时敏感操作必须拒绝（fail-closed），普通读写可记录指标并继续（避免因审计故障扩大可用性影响，但 `enforce` 拒绝必须至少记录到应用日志；后续可评估强制同步审计）。
- 审计详情只记录资源 ID/字段名/结果/原因码和请求关联信息；禁止秘密值、密码、token、完整请求体、原始 IP 明文（如需客户端信息，使用受控截断/哈希并明确保留策略）。
- 保留策略：初始默认 180 天（可配置，按部署容量评审），由显式维护任务清理（已实现 `--cleanup-access-audits`，默认 180 天、可配置 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS`，删除与 `audit_cleanup` 审计行同事务）；审计表增长与索引纳入容量基线。
- 查询接口（admin-only）：`GET /api/v1/cmdb/audit/access?from=&to=&actor=&action=&resource_type=&resource_id=&limit=`；只返回脱敏元数据，不返回任何字段值。管理策略 API（admin-only，需 `manage_acl`）：
  - `GET/POST/PATCH/DELETE /api/v1/cmdb/acl/policies`；
  - 机器 token 不可调用（保持 `requireAdmin` + 非 `Kind=api` 校验，与身份关联接口一致）；
  - 所有变更写 `policy_change` 审计并递增 `c_acl_policy_versions.version`。

### 决策 5：多租户隔离（Phase 2）

**隔离键**：统一使用显式 `tenant_id`（或 `workspace_id`，见开放问题 Q1）；默认租户是保留值，现有数据回填默认租户，不按 owner/team/name 猜测。

**数据归属**：

| 表/数据 | 是否按租户隔离 | 说明 |
| --- | --- | --- |
| `c_ci_types` / `c_attributes` / 关系词表/规则 | 否（部署级 schema） | 模型定义共享；若未来需要租户自定义模型，另立设计 |
| `c_cis` | 是 | 租户内实例；查询/搜索/导入/发现接受/Projection 必须带租户 |
| `c_ci_relations` | 是 | 两个端点必须同租户；跨租户关系默认禁止，除非显式跨租户授权能力（Phase 3） |
| `c_ci_external_identities` / 投影账本 | 是 | 同一 `(tenant, source_system, entity_type, source_id)` 唯一；解析器按租户隔离 |
| 发现规则/池/账号/任务 | 是 | 发现配置归属租户；agent 上报必须绑定租户/来源 |
| ACL 策略/访问审计 | 是 | 租户内策略与审计；全局 schema 管理仅 superuser |
| 质量报告/快照 | 是（Phase 2 评估） | 首期全局报告可保留；多租户后默认按调用者租户计算/存储，管理员可跨租户汇总（需显式 `audit_read`/global 权限） |
| `c_records` 写审计/历史 | 是（通过资源归属推导/冗余 tenant_id） | 不从旧行删除租户信息 |

**请求租户来源**：

- manager 签发 CMDB 调用 JWT 时在签名 claims 中加入有效租户/org 标识（如 `tenant_id` 或 `org_id`）；CMDB 只信任验证后的 claim，不从 query/body 或用户输入推导；缺省单租户部署使用默认租户。
- 机器 token 绑定租户（或默认租户），scope 之外不能跨租户；跨租户管理员操作使用单独的超级管理员 claim 并审计。
- HTTP 层在请求进入 handler 前解析并校验租户，业务层和 data 层强制带租户过滤；**不能只在 handler 过滤**，否则导入、搜索、影响面、Projection、CLI 会绕过。
- 搜索/影响面/质量统计/关系图等聚合查询必须按租户过滤后再聚合；缓存键包含 `tenant_id` 与策略版本；跨租户边/身份解析返回拒绝，不静默丢失。

**Schema 演进与兼容**：

- 新增列使用 AutoMigrate 增量迁移：先 nullable/default 默认租户、回填、再建复合索引；现有唯一约束/索引需包含 `tenant_id`（例如外部身份唯一键、CI 唯一值检查、relation 唯一键）。
- 滚动发布期间旧版本忽略新列、新版本兼容默认租户；`BATCH`/导入/Projection 写事务同时写租户；跨租户请求 fail-closed。
- 回滚保留新增列和租户数据；不自动删除列/表。回滚应用版本后可能重新出现跨租户可见性，因此切换回旧版本前必须关闭 `TENANT_MODE=enforced` 并评估数据暴露；生产回滚需先备份并确认入口。

### 决策 6：执行点与模块边界

- 在 `internal/cmdb/biz` 定义消费方接口（如 `Authorizer` / `AccessDecision`），由 `internal/cmdb/server` 或 composition root 注入 IAM/本地策略实现；`biz` 不依赖 `data` 具体实现、不 import IAM。
- `internal/cmdb/data` 负责租户过滤、策略/审计持久化和事务内审计；策略判断所需上下文随 `context.Context` 或显式参数传入，禁止 goroutine 丢失身份。
- HTTP 层负责把已验证 JWT 的 `tenantctx` + 机器 claims（scope/token_id）转换为授权请求，保留现有 `requireAdmin`、`authscope` 和行为边界；`requireAdmin` 不再等同于业务 ACL 唯一实现，而是叠加的 schema/admin 门禁。
- 导入、发现接受、Projection、关系批量和 CLI 后台任务：显式构造系统/来源身份；无调用者的 CLI 只允许本地管理员场景并记录系统审计；服务身份只能按其 scope + 租户执行。
- 影响面缓存、搜索缓存、质量聚合缓存必须按 `(tenant_id, authorization_scope, policy_version)` 分片或在 ACL/租户启用时关闭；策略变更使相关缓存失效。
- 可观测性：`cmdb_acl_decisions_total{mode,action,result}`、`cmdb_acl_policy_version`、`cmdb_audit_write_errors_total` 等固定标签指标；不把 user id/email/CI id 放 Prometheus label；拒绝日志只记录稳定 reason code 和请求关联 ID，不记录字段值。

## 管理 API 与兼容行为

- 既有接口路径/状态码/响应结构不因 ACL 默认关闭而改变；`off` 模式除记录 shadow 审计（若配置）外保持当前行为。
- 所有新管理接口挂 `/api/v1/cmdb/acl/policies` 和 `/api/v1/cmdb/audit/access`，admin-only，使用 JWT；不加入机器可写 catalog；如需机器读取审计，单独评审只读 scope。
- 错误语义：
  - 未认证/无效 token：401；
  - 已认证但无权限：403（不返回策略细节）；跨租户资源按 404 处理；
  - 请求字段/策略非法：400；冲突/重复策略按幂等 upsert 或 409（由 API 设计固定并测试）；
  - 敏感读取审计写入失败：503/500 且不返回秘密值。
- 内部接口/测试替身：授权接口最小化，现有不关心 ACL 的单元测试可通过默认允许实现或显式 off 模式继续运行；新增回归测试必须覆盖 enforce 拒绝和 shadow 不改响应。

## 分阶段实施计划

| 阶段 | 内容 | 数据变更 | 验收门槛 | 回滚 |
| --- | --- | --- | --- | --- |
| **P0 规范与矩阵** | 评审本 RFC 的 Q1/Q2；确定默认角色矩阵、租户来源、审计保留期；列出全部读写入口和资源映射 | 无 | 入口清单覆盖 HTTP/导入/发现/投影/CLI/工具；安全与产品签认 | 文档回退 |
| **P1 审计与敏感字段** | 新增 `c_access_audits`、访问审计写入/查询接口、`export`/`password_read`/`read_sensitive` 校验、审计失败 fail-closed；不改变普通用户默认读行为 | 新增表/索引；无业务表改动 | 密码读取/导出/敏感字段必须审计；秘密值不进入审计/日志；保留策略可配置；SQLite/MySQL 测试通过 | 关闭审计开关（仅非敏感路径）；保留表；敏感接口继续沿用 admin 门禁 |
| **P2 ACL shadow → enforce** | 新增 `c_acl_policies`/版本表、策略管理 API、授权决策点接入所有入口；`ACL_MODE=shadow` 收集 would-deny；切换 `enforce` 前清零 shadow 差异并迁移默认角色 | 新增表/索引；不影响已有业务行 | 正反权限矩阵、越权搜索/关系/影响面/导出测试；admin/superuser 不回归；缓存按策略版本失效；无高基数指标 | 切回 `shadow`/`off`；保留策略表；无需删列 |
| **P3 多租户隔离** | 资源表加入 `tenant_id` 并回填默认租户；claims 携带租户；所有查询/写入/关系/身份/发现/投影/质量按租户过滤；跨租户关系拒绝 | 增量列/索引/回填；不删旧列 | 跨租户测试（读写/搜索/影响面/关系/身份/审计）全部拒绝或不可见；默认租户数据无损；迁移幂等；滚动发布检查 | 关闭 `TENANT_MODE=enforced`、回滚应用；保留列/数据；回滚前审查暴露面 |

## 验收与测试计划

1. **授权矩阵单元/集成测试**：user/admin/viewer、显式 allow/deny、模型与 CI 叠加、关系两端、关系 deny、批量导入部分拒绝回滚、Projection 逐项 reason、CLI 系统身份。
2. **越权路径**：搜索计数/排序/聚合不泄漏不可见 CI；影响面过滤与 `filtered` 标记；关系邻居/路径不泄漏端点；外部身份 Resolver 不跨租户猜中；导出/密码/历史回滚；缓存不跨授权域复用。
3. **敏感字段**：secret 永不返回除密码接口；sensitive 默认掩码；`read_sensitive`/`export` 需要策略；密码读取审计同步且失败拒绝；审计表不含秘密值；历史/日志/错误不泄漏。
4. **迁移与方言**：SQLite/MySQL AutoMigrate 幂等；旧数据回填默认租户；索引/唯一约束含租户；滚动发布兼容；回滚脚本/流程验证。
5. **并发与容量**：策略缓存与失效 race；影响面/搜索授权过滤在 maxNodes 上限内无 N+1；审计写入批量/异步边界与背压；连接池预算不因审计额外放大。
6. **可观测性**：固定标签指标、告警规则（拒绝激增、审计错误、策略版本变化）；日志只带 reason code 和 trace 关联。

## 开放问题（已按 ADR-040 记录实现决策）

> Q1–Q5 当前实现决策已固化到 [ADR-040](../adr/ADR-040-cmdb-access-control-defaults.md)；Q4 字段加密/审批流转入后续独立 RFC。

- **Q1 租户标识**：使用 IAM `org_id` 数值作为 `tenant_id`，还是 CMDB 自有 `workspace` 字符串？前者与现有 IAM 复用但需要处理无 org 用户/全局管理员；后者解耦但需要同步/声明。建议首期默认单租户 `default`，Phase 2 前确定；选定后不在实现中混用两套键。**当前实现决策**：使用字符串 `tenant_id`（默认 `default`，字符集 `[A-Za-z0-9._:-]{1,64}`）；IAM org 到 tenant 的映射与活跃 org 选择作为部署策略/后续接口，不在 CMDB 内猜测。
- **Q2 默认角色矩阵**：`enforce` 模式下 `user` 是否保留当前任意实例写权限，还是收紧为 curator 角色？建议保留 `user` 现有写能力并新增显式只读 `viewer`，由部署方按策略收窄；需产品/安全确认。**当前实现**：按建议矩阵落地（`user` 保留写/删除/导出，`viewer` 只读，`admin`/superuser 全量）；决策见 ADR-040。
- **Q3 审计保留期与合规**：180 天是否满足部署要求；是否需要对 `public/internal` 读取也采样审计（默认只强制敏感/导出/拒绝）？**当前实现**：默认 180 天且可通过 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS`/`--audit-retention-days` 调整，保留期合规由部署/安全按 ADR-040 确认。
- **Q4 字段加密与审批**：secret 字段是否需要在数据库层加密/密钥轮换及密码读取审批流？本 RFC 首期只做权限与审计，建议作为后续独立 RFC。**当前实现**：未做字段加密/审批流，按后续独立 RFC 处理。
- **Q5 跨租户共享**：是否需要跨租户只读共享平台 CI/外部身份（如共享公有云账号）？默认禁止；如需要，单独定义带审批的显式共享策略，不用关系边或名称推断。**当前实现**：默认禁止，不提供隐式跨租户读取或关系边（ADR-040）。

## 结论

先在单租户内建立统一的授权决策点、默认兼容的 shadow/enforce 模型和持久化敏感访问审计，再引入显式 `tenant_id` 行级隔离；任何阶段都不以 UI 隐藏替代服务端校验，不把权限判断散落在 handler，也不让缓存/搜索/影响面成为越权旁路。评审通过 Q1–Q5 后按 P0→P3 分阶段交付，每阶段保留 kill switch、回滚和越权回归测试。
