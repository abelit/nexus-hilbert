# RFC-012 基础设施同步 Connector 部署说明

`nexus-hilbert-infra-connector` 是 RFC-012 的独立同步进程，只通过 HTTP 与 manager、CMDB 交互：

- 从 manager 的只读快照接口分页读取设备、网络设备、K8s 集群和 K8s 节点；
- 把静态字段映射为确定性投影批次，调用 CMDB 的 `POST /api/v1/cmdb/projection/v1/batches`；
- 不连接数据库，不 import 任何业务域实现，也不向 manager/CMDB 写入快照数据。

本次交付同步 CI 静态字段，并提供设置页的**基础设施模型与 CMDB 模型选择、字段映射配置**、单设备/单网络设备/节点手动同步和同步状态展示。**不同步删除/stale 生命周期、关系投影、运行态字段（online、last_seen_at、CPU/内存/磁盘使用率、Pod/Workload/Event）和模型 bootstrap**，详见文末[限制](#限制)。

默认配置包含 4 个基础设施模型：主机设备（`device` → `host`）、网络设备（`network_device` → `network_device`）、K8s 集群（`k8s_cluster` → `k8s_cluster`）、K8s 节点（`k8s_node` → `k8s_node`）。网络设备通过独立的 `network_device` 快照同步，只有具备强网络身份（提升指纹以 `network-identity:` 开头，例如 SNMP Engine ID / LLDP Chassis ID / 桥接 MAC / 厂商序列号）的设备才会获得稳定 `source_id`；弱身份设备跳过并显示 `identity_unavailable`。

## 前置条件

1. manager 已提供机器只读快照接口：
   - `GET /api/v1/infra-sync/v1/devices`
   - `GET /api/v1/infra-sync/v1/network-devices`
   - `GET /api/v1/infra-sync/v1/k8s/clusters`
   - `GET /api/v1/infra-sync/v1/k8s/nodes`

   接口只接受 `kind=api` 的机器 JWT，普通用户会话返回 403。
2. CMDB 已提供投影批次接口 `POST /api/v1/cmdb/projection/v1/batches`。
3. 在 manager 创建一组 AK/SK，并在 scopes 中**同时**授予：
   - `infra-sync:read`（读取 manager 快照和运行时配置）
   - `infra-sync:write`（领取并回报手动同步任务）
   - `cmdb:read`
   - `cmdb:projection`（提交投影批次）

   四个 scope 缺一不可（`infra-sync:write` 的变更操作还会按 API catalog 要求同时具备 `infra-sync:read`）；AK/SK 属于高权限机器凭证，只通过容器环境变量或 Secret 注入，不要写入镜像、compose 文件或日志。已有部署升级时需为 Access Key 补授 `infra-sync:write`。
4. 管理员先完成 CMDB 模型准备（connector 不会自动创建模型）：
   - 为设备、网络设备、集群、节点创建目标模型，默认引用名分别为 `host`、`network_device`、`k8s_cluster`、`k8s_node`；也可以在设置页选择其他已有 CMDB 模型并配置字段映射。
   - 模型需设置唯一属性；推荐唯一属性名为 `uuid`（与 CMDB 其他模型一致），ownership 必须是 `source_owned` 或 `system`，且不能是敏感属性。投影时 canonical key 是确定性的 **UUIDv5**（固定命名空间 `8f3c2a1e-5b7d-4c9a-9e21-7d6b4f0a1c23` + `source_system:source_entity_type:source_id`），会自动写入该唯一属性，connector 不会也**不能**显式提交唯一属性值。
   - 如果模型还绑定一个非唯一的 `external_id` 属性（ownership `source_owned` 或 `system`、非敏感/计算），投影会自动把历史 canonical key `source_system:source_entity_type:source_id` 写入 `external_id`，保留已有 CI 的兼容字段；如果字段映射显式映射到 `external_id`，以显式映射为准。
   - 从旧模型（唯一属性为 `external_id`）升级到 `uuid` 唯一属性时，需要先暂停连接器、绑定 `uuid` 并切换模型唯一属性、保留 `external_id`，再部署新的 CMDB 投影代码并恢复同步；已有 CI 在下一次投影时会回填 `uuid`（UUIDv5）并保留 `external_id` 原值，也可提前按相同规则迁移已有 CI 和 `c_ci_external_identities.canonical_key`。
   - 所有需要同步的属性必须使用 `source_owned` ownership 且为非敏感属性。`curated`、`observed` 或未知属性会被 CMDB 逐项拒绝（`attribute_not_allowed`、`unknown_attribute` 等），批次不会静默写入。
   - 当前仓库内的模型/属性绑定仍以历史 `curated` 为主，需要管理员按上述规则调整后才能进行真实写入。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL` | `http://nexus-hilbert-manager:8080` | manager 基础 URL，仅支持 `http`/`https`，不能带 query/fragment。 |
| `NEXUS_HILBERT_INFRA_SYNC_CMDB_URL` | `http://nexus-hilbert-cmdb:8082` | CMDB 基础 URL，规则同上。 |
| `NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY` | 必填 | 机器 AK；缺失或为空时启动失败。 |
| `NEXUS_HILBERT_INFRA_SYNC_SECRET_KEY` | 必填 | 机器 SK；缺失或为空时启动失败，日志和错误信息不会输出其值。 |
| `NEXUS_HILBERT_INFRA_SYNC_INTERVAL` | `5m` | 同步周期，必须大于 0。 |
| `NEXUS_HILBERT_INFRA_SYNC_HTTP_TIMEOUT` | `30s` | 单次 HTTP 请求超时，必须大于 0。 |
| `NEXUS_HILBERT_INFRA_SYNC_BATCH_SIZE` | `200` | 每个投影批次的最大条目数，范围 `1..1000`。 |
| `NEXUS_HILBERT_INFRA_SYNC_DRY_RUN` | `false` | 设为 `true` 时批次带 `dry_run=true`，CMDB 只计算预览不落库。 |
| `NEXUS_HILBERT_INFRA_SYNC_SOURCE_SYSTEM` | `manager` | 写入投影的 `source_system`，同时作为 canonical key 与 `batch_id` 前缀；最长 64 字节。 |
| `NEXUS_HILBERT_INFRA_SYNC_DEVICE_MODEL` | `host` | 设备目标模型引用名。 |
| `NEXUS_HILBERT_INFRA_SYNC_K8S_CLUSTER_MODEL` | `k8s_cluster` | K8s 集群目标模型引用名。 |
| `NEXUS_HILBERT_INFRA_SYNC_K8S_NODE_MODEL` | `k8s_node` | K8s 节点目标模型引用名。 |
| `NEXUS_HILBERT_INFRA_SYNC_HTTP_ADDR` | `:8083` | 常驻模式健康端点监听地址。 |

配置非法（缺少 AK/SK、非法 URL、非正间隔/超时、越界批大小、非法布尔值等）时进程打印错误并以退出码 1 启动失败，不会回退到空凭证。错误信息只包含变量名，不包含 AK/SK。

环境变量是启动时的基线和兜底值。Manager 的「设置 → 基础设施同步」保存到 `system_settings` 后，连接器在常驻模式下每轮（最长约 10 秒）通过 `GET /api/v1/infra-sync/v1/config` 拉取并覆盖以下运行时配置：`enabled`、`interval_seconds`、`dry_run` 以及 `sources`（基础设施模型、启用状态、目标 CMDB 模型和字段映射）。旧版 Manager 不返回 `sources` 时，连接器回退到环境变量的三类默认映射。`--once` 模式只执行一次全量同步，不拉取远端配置，也不处理手动任务。

## 镜像与运行

仓库根目录构建镜像：

```bash
make docker-nexus-hilbert-infra-connector
# 或
docker build -f deploy/Dockerfile.nexus-hilbert-infra-connector \
  --build-arg VERSION=$(git describe --tags --always) \
  -t nexus-hilbert-infra-connector:dev .
```

镜像为多阶段纯 Go 构建，运行阶段为 distroless nonroot，没有数据库依赖。示例运行命令（请通过环境变量或 Docker Secret 注入真实 AK/SK，不要提交到仓库）：

```bash
docker run --rm \
  -e NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL=http://nexus-hilbert-manager:8080 \
  -e NEXUS_HILBERT_INFRA_SYNC_CMDB_URL=http://nexus-hilbert-cmdb:8082 \
  -e NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY="$AK" \
  -e NEXUS_HILBERT_INFRA_SYNC_SECRET_KEY="$SK" \
  -e NEXUS_HILBERT_INFRA_SYNC_DRY_RUN=true \
  -p 8083:8083 \
  nexus-hilbert-infra-connector:dev
```

参数：

- 默认（无参数）为常驻模式：启动后**立即执行一次同步**，之后按 `INTERVAL` 周期重复；单个周期失败只记录日志和错误计数，下一个周期继续重试。
- `--once`：执行一次同步后退出。存在任意快照读取或批次提交错误时退出码为 1；`--once` 不启动健康监听。
- `--version` / `-v`：打印版本后退出。

常驻模式的健康端点监听 `HTTP_ADDR`：

| 路径 | 含义 |
| --- | --- |
| `GET /healthz` | 进程存活，返回 `ok`。 |
| `GET /readyz` | 配置有效且进程可服务，返回 `ready`。 |

`/readyz` 不反映最近一次同步结果；同步失败通过日志中的 `infra sync batch failed` / `infra sync cycle failed` 与各实体计数观测。

## 设置页、手动同步与状态

- **设置页**：管理员在「设置 → 基础设施同步」配置启用开关、同步周期（10–86400 秒，默认 300 秒）、dry-run，以及一组「基础设施模型 → CMDB 模型」映射卡片。每个卡片可选择基础设施模型（主机设备 / 网络设备 / K8s 集群 / K8s 节点）、启用开关、目标 CMDB 模型和字段映射行（基础设施字段 → CMDB 属性）；可添加/移除基础设施模型和字段映射，也可恢复默认映射。保存时 Manager 会通过 CMDB 模型定义校验：目标模型存在、唯一属性 ownership 为 `source_owned`/`system`、映射属性存在且为 `source_owned`、非敏感/计算/文件/链接属性，唯一属性不能手工映射；启用的映射有错误时拒绝保存，禁用映射会显示问题但允许暂存。`enabled=false` 只暂停周期全量同步，管理员手动触发的同步仍会执行；`dry_run=true` 同时作用于周期和手动同步。凭据不在设置页展示。
- **字段映射**：映射按源快照字段名 → CMDB 属性名保存，Connector 只发送当前模型配置中映射且存在于快照里的字段，不再使用固定全局白名单。快照只包含静态字段，运行态字段不会因配置映射而泄漏。默认映射见下方字段映射表；修改映射只影响后续投影，不迁移已有 CI。
- **手动同步**：管理员可在设备详情（含网络设备）页面点击「同步到 CMDB」，或在 Kubernetes 集群详情/节点行触发单实体同步。Manager 记录 `infra_sync_requests` 任务，连接器领取后按当前配置投影单个实体，并把 `succeeded`/`dry_run`/`conflict`/`rejected`/`failed` 结果回报。同一目标已有 `pending`/`running` 任务时复用原任务，不重复排队；运行中任务超过 10 分钟未回报会重新变为 `pending`。手动批次使用独立的 `manual-<request_id>` 批次标识，重试保持幂等。
- **CMDB 手工删除与恢复**：在 CMDB 资源数据中删除由投影创建的 CI 后，对应的 `c_ci_external_identities` 会转为 `suppressed`。周期同步不会静默重建已删除的 CI，而是返回 `rejected` / `identity_suppressed`（状态显示「已抑制」）；如果在基础设施页面点击「同步到 CMDB」，手动同步批次会带 `allow_recreate=true`，显式重建 CI 并把原外部身份重新绑定到新 CI（`external_id` 保留、`uuid` 为同一确定性 UUIDv5），随后状态恢复 `synced`。
- **状态展示**：CMDB 通过 `POST /api/v1/cmdb/projection/v1/statuses` 按 `source_system` 批量查询外部身份和最近投影结果（只读，需 `cmdb:read`）；Manager 在设备、网络设备、K8s 集群和节点响应中聚合为 `cmdb_sync` 字段，包含 `state`、`ci_id`、`reason`、`last_synced_at`、`request_id` 等。可能的状态为 `synced`、`pending`、`syncing`、`dry_run`、`conflict`、`rejected`、`failed`、`never`、`suppressed`、`retired`；CMDB 不可达或不可用时显式返回 `state=unavailable`（`reason=cmdb_unavailable` / `cmdb_not_configured`），不会把未知状态伪装成未同步。Manager 只通过 CMDB HTTP API 读取状态，不直接访问 `c_ci_*` 表。

## 首次上线与 dry-run 验收

1. 先在 manager 创建具备 `infra-sync:read`、`infra-sync:write`、`cmdb:read`、`cmdb:projection` 的 AK/SK，并确认 CMDB 目标模型的唯一属性与 `source_owned` 属性配置完成。升级现有连接器时还需在访问密钥中补上 `infra-sync:write`、让 manager/cmdb 升级到包含状态接口的版本，并在「设置 → 基础设施同步」确认目标模型就绪。
2. **先用 dry-run 跑一次**：

   ```bash
   docker run --rm \
     -e NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL=... \
     -e NEXUS_HILBERT_INFRA_SYNC_CMDB_URL=... \
     -e NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY="$AK" \
     -e NEXUS_HILBERT_INFRA_SYNC_SECRET_KEY="$SK" \
     -e NEXUS_HILBERT_INFRA_SYNC_DRY_RUN=true \
     nexus-hilbert-infra-connector:dev --once
   ```

   检查日志中的 `infra sync completed` 摘要与各批次计数：`rejected > 0` 通常表示模型不存在、属性 ownership 不是 `source_owned` 或属性类型/选项不匹配；`conflict > 0` 表示 canonical key 或映射 CI 冲突，需要人工核对。dry-run 不写入任何 CI 或投影账本。
3. 确认无误后去掉 `DRY_RUN=true` 再执行一次 `--once`（或直接启动常驻模式），随后核对 CMDB 中的目标 CI 与 `source_system=manager` 的投影批次记录。
4. 同一 `snapshot_at` 与条目内容重复执行会生成相同的 `source_revision` 与 `batch_id`，CMDB 按批次幂等重放；不同快照时间会产生新的批次标识。

## 字段映射

| 基础设施模型 | `entity_type` / `item_key` 前缀 | 默认 CMDB 模型 | 默认字段映射（源字段 → CMDB 属性） |
| --- | --- | --- | --- |
| 主机设备 | `device` / `device:` | `host` | `name→name, description→description, hostname→hostname, environment→device_environment, os→os, os_version→os_version, arch→arch, kernel_version→kernel_version, ip_address→ip_address, cpu_count→cpu_count, mem_total_bytes→mem_total_bytes, disk_total_bytes→disk_total_bytes, roles→roles` |
| 网络设备 | `network_device` / `network_device:` | `network_device` | `name→name, description→description, hostname→hostname, environment→device_environment, ip_address→ip_address, roles→roles, device_kind→device_kind, vendor→vendor, model→model, serial_number→serial_number, management_address→management_address, sys_name→sys_name, sys_description→sys_description, snmp_engine_id→snmp_engine_id, lldp_chassis_id→lldp_chassis_id, lldp_chassis_subtype→lldp_chassis_subtype, bridge_base_mac→bridge_base_mac` |
| K8s 集群 | `k8s_cluster` / `k8s_cluster:` | `k8s_cluster` | `cluster_uid→cluster_uid, name→name, version→version, mode→mode` |
| K8s 节点 | `k8s_node` / `k8s_node:` | `k8s_node` | `cluster_uid→cluster_uid, node_uid→node_uid, node_name→node_name, provider_id→provider_id, kubelet_version→kubelet_version, capacity_json→capacity_json, allocatable_json→allocatable_json` |

- 主机设备 `source_id` 是 manager 计算的 `sha256("device:" + fingerprint)` 十六进制摘要；网络设备仅在强身份指纹（`network-identity:...`）下生成 `sha256("network_device:" + fingerprint)`；K8s 集群为原始 UID；K8s 节点为 `<clusterUID>/<nodeUID>`。
- manager 设备的自由文本 `environment` 映射到 CMDB 的非枚举属性 `device_environment`（CMDB 共享的 `environment` 属性是固定枚举，不能承载任意环境值）。
- 映射只能选择对应基础设施模型的快照字段；manager 快照中即使出现 `online`、`last_seen_at`、使用率、`status` 等运行态字段也不会发送给 CMDB。
- `deleted=true` 的条目当前跳过并计入 `skipped_deleted`（CMDB 尚无 stale/删除 API，不会向 CMDB 删除 CI）。
- `source_id` 为空（如弱身份网络设备）、超过 canonical key 128 字节/`item_key` 191 字节限制或重复的条目跳过并计入 `skipped_invalid`，不会导致整批被 CMDB 拒绝。
- 批次内条目按 `item_key` 排序并按 `BATCH_SIZE` 分块；`observed_at` 取该实体快照的 `snapshot_at`（UTC RFC3339Nano）；`source_revision` 为批次内容摘要（sha256 hex）；`batch_id` 为 `<source_system>-<entity_type>-<chunkIndex>-<digest[:16]>`。

## 限制

- **不处理删除与 stale**：跳过 `deleted=true`，不会删除或标记 CMDB 中的 CI；K8s 节点在 manager 侧为硬删除，快照只返回 live 节点，因此节点消失也不会产生 tombstone。
- **不投影关系**：设备与集群/节点的成员关系、`collector:manager` 等关系写入由后续计划实现。
- **不做模型 bootstrap**：connector 不会创建模型、属性或调整 ownership；需要管理员按前置条件准备。
- **不自动修复冲突**：`conflict`/`rejected` 逐项记录在 CMDB 投影账本和 connector 日志计数中，需要人工处理配置或数据后由下一周期重试。
- **不发送敏感数据**：凭据、PII 不在同步范围；模型中的敏感属性会被 CMDB 拒绝写入。
- **无数据库与本地状态**：connector 不持久化游标或批次状态，分页只在单次快照读取内完成；重启后从完整快照重新开始，依赖确定性 `batch_id` 实现幂等。

## 回滚

停止并删除 connector 容器即可停止后续同步；已提交的批次不会提供删除接口，CMDB 中已写入的 CI 可通过常规 CMDB 管理流程人工处理。回滚前请确认没有其他 `source_system=manager` 的写入方。
