# RFC-012 基础设施同步 Connector 部署说明

`nexus-hilbert-infra-connector` 是 RFC-012 的独立同步进程，只通过 HTTP 与 manager、CMDB 交互：

- 从 manager 的只读快照接口分页读取设备、K8s 集群和 K8s 节点；
- 把静态字段映射为确定性投影批次，调用 CMDB 的 `POST /api/v1/cmdb/projection/v1/batches`；
- 不连接数据库，不 import 任何业务域实现，也不向 manager/CMDB 写入快照数据。

本次交付只同步 CI 静态字段。**不同步删除/stale 生命周期、关系投影、运行态字段（online、last_seen_at、CPU/内存/磁盘使用率、Pod/Workload/Event）和模型 bootstrap**，详见文末[限制](#限制)。

## 前置条件

1. manager 已提供机器只读快照接口：
   - `GET /api/v1/infra-sync/v1/devices`
   - `GET /api/v1/infra-sync/v1/k8s/clusters`
   - `GET /api/v1/infra-sync/v1/k8s/nodes`

   接口只接受 `kind=api` 的机器 JWT，普通用户会话返回 403。
2. CMDB 已提供投影批次接口 `POST /api/v1/cmdb/projection/v1/batches`。
3. 在 manager 创建一组 AK/SK，并在 scopes 中**同时**授予：
   - `infra-sync:read`（读取 manager 快照）
   - `cmdb:read`
   - `cmdb:projection`（提交投影批次）

   三个 scope 缺一不可；AK/SK 属于高权限机器凭证，只通过容器环境变量或 Secret 注入，不要写入镜像、compose 文件或日志。
4. 管理员先完成 CMDB 模型准备（connector 不会自动创建模型）：
   - 为设备、集群、节点创建目标模型，默认引用名分别为 `host`、`k8s_cluster`、`k8s_node`（可通过环境变量覆盖）。
   - 模型需设置唯一属性；唯一属性的 ownership 必须是 `source_owned` 或 `system`，且不能是敏感属性。投影时 canonical key 会写入该唯一属性，connector 不会也**不能**显式提交唯一属性值。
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

## 首次上线与 dry-run 验收

1. 先在 manager 创建具备 `infra-sync:read`、`cmdb:read`、`cmdb:projection` 的 AK/SK，并确认 CMDB 目标模型的唯一属性与 `source_owned` 属性配置完成。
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

| 实体 | `entity_type` / `item_key` 前缀 | 默认模型 | 同步字段 |
| --- | --- | --- | --- |
| 设备 | `device` / `device:` | `host` | `name, hostname, os, os_version, arch, kernel_version, ip_address, cpu_count, mem_total_bytes, disk_total_bytes, roles, environment, description` |
| K8s 集群 | `k8s_cluster` / `k8s_cluster:` | `k8s_cluster` | `cluster_uid, name, version, mode` |
| K8s 节点 | `k8s_node` / `k8s_node:` | `k8s_node` | `cluster_uid, node_uid, node_name, provider_id, kubelet_version, capacity_json, allocatable_json` |

- 设备 `source_id` 是 manager 计算的 `sha256("device:" + fingerprint)` 十六进制摘要；K8s 集群为原始 UID；K8s 节点为 `<clusterUID>/<nodeUID>`。
- manager 设备的自由文本 `environment` 映射到 CMDB 的非枚举属性 `device_environment`（CMDB 共享的 `environment` 属性是固定枚举，不能承载任意环境值）。
- 映射采用严格白名单，manager 快照中即使出现 `online`、`last_seen_at`、使用率、`status` 等运行态字段也不会发送给 CMDB。
- `deleted=true` 的条目当前跳过并计入 `skipped_deleted`（CMDB 尚无 stale/删除 API，不会向 CMDB 删除 CI）。
- `source_id` 为空、超过 canonical key 128 字节/`item_key` 191 字节限制或重复的条目跳过并计入 `skipped_invalid`，不会导致整批被 CMDB 拒绝。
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
