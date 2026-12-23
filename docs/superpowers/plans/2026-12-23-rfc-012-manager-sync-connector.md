# RFC-012 Manager 同步读模型与 Connector Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 manager 增加机器只读的基础设施同步快照接口（设备、K8s 集群/节点），并实现一个独立 connector 进程，按周期读取 manager 快照并通过已部署的 CMDB Projection API 受控投影。

**Architecture:** manager 新增 `biz/infrasync` + `data/infrasync/store` + `server/infrasync` 分层，提供 id 游标分页、稳定 `source_id`、`revision`、`observed_at`、`deleted` 标记的快照接口；connector 放在 `internal/pkg/infraconnector` + `cmd/nexus-hilbert-infra-connector`，只通过 HTTP 访问 manager/CMDB，使用 AK/SK 换取的机器 JWT，按确定性 payload 生成批次，调用 `POST /api/v1/cmdb/projection/v1/batches`。relation 同步、stale 生命周期与模型 bootstrap 仍由后续计划完成。

**Tech Stack:** Go、chi、GORM（SQLite 测试、MySQL 兼容）、现有 `internal/pkg/auth`/`authscope`/`apiscope`/`integrationauth`。

**Spec:** `docs/rfc/RFC-012-infra-cmdb-controlled-projection.md`

## Global Constraints

- 数据库 schema 只通过 GORM AutoMigrate 与入口 `Migrate` 管理；本计划 manager 快照只读，不新增 manager 表/列。
- 不把运行态字段（online、last_seen_at、CPU/内存/磁盘使用率、Pod/Workload/Event）同步进 CMDB；不同步凭据或 PII。
- manager 不 import `internal/cmdb`；connector 只经 HTTP 调用 manager/CMDB，不引任何业务域实现（`internal/pkg/infraconnector` 只依赖 shared_pkg）。
- 新路由、API catalog、authscope、integrationauth、既有测试数量断言必须同步更新；manager 机器读默认可调用，但 handler 仍必须拒绝非 `kind=api` 会话。
- 新 scope 名为 `infra-sync:read`；connector 使用的 machine token 必须同时拥有 `infra-sync:read`、`cmdb:read`、`cmdb:projection`。
- 设备 source_id 使用 `sha256("device:" + fingerprint)` 的十六进制值，避免通过外部 API 暴露原始 fingerprint；K8s source_id 使用原始 UID / `clusterUID/nodeUID`。
- connector 的 batch 必须确定性（同一 snapshot_at + payload 重复执行返回同一批次结果），使用 CMDB API 的字段白名单；不记录 token/secret/原始值到日志。
- 本计划不实现 CMDB stale/删除接口、关系投影、AIOps 消费或生产模型自动 bootstrap；connector 跳过 `deleted=true` 项并计数记录。

## Review Focus

- manager 快照删除语义：软删除的设备/集群必须作为 tombstone 返回（除非同指纹/UID 有 live 行遮罩）；K8s node 硬删除无 tombstone，必须在报告/文档说明。
- 只读接口只能由 machine JWT（`kind=api`）且拥有 `infra-sync:read` 调用，普通用户 token 403；返回内容不得含运行态或凭据。
- connector 分页、token 过期刷新、batch 分块、确定性 batch_id、跳过缺身份/已删除项、CMDB HTTP 错误不得吞掉。
- connector 的字段映射不得写入 `online`、`last_seen_at`、使用率或集群 status；不把空 source_id 发给 CMDB。
- 配置缺失 AK/SK 或非法间隔/批大小时启动失败，不静默使用空凭证。

---

### Task 1: manager 同步快照查询层（biz + data）

**Files:**
- Create: `internal/manager/biz/infrasync/usecase.go`
- Create: `internal/manager/data/infrasync/store/store.go`
- Test: `internal/manager/biz/infrasync/usecase_test.go`（新建）, `internal/manager/data/infrasync/store/store_test.go`（新建）

**Interfaces:**
- Produces:
  - `infrasyncbiz.DeviceRecord`、`K8sClusterRecord`、`K8sNodeRecord`、`SnapshotPage`
  - `infrasyncbiz.Repo`：`ListDevices(ctx, afterID uint64, limit int) ([]DeviceRecord, int64, error)`、`ListK8sClusters(...)`、`ListK8sNodes(...)`
  - `infrasyncbiz.Usecase`：`SnapshotDevices(ctx, cursor uint64, limit int) (*SnapshotPage, error)`、`SnapshotK8sClusters(...)`、`SnapshotK8sNodes(...)`
  - `infrasyncstore.NewRepo(db *gorm.DB) *Repo` 实现 `infrasyncbiz.Repo`
  - 常量 `DefaultSnapshotLimit = 100`、`MaxSnapshotLimit = 500`

**具体规则：**
- `SnapshotPage` 字段：`Entity string`、`SnapshotAt time.Time`、`Items []SnapshotItem`、`NextCursor string,omitempty`、`Total int64`；`SnapshotItem`：`SourceID`、`Revision`、`ObservedAt time.Time`、`Deleted bool`、`DeletedAt *time.Time`、`Values map[string]any`。
- `Revision` 取 `UpdatedAt.UTC().Format(time.RFC3339Nano)`；已删除项若 `DeletedAt != nil` 取 `DeletedAt`，否则 `UpdatedAt`。
- 设备：`SourceID = hex(sha256("device:" + Fingerprint))`；查询 `devices` 使用 `Unscoped()`，`id > afterID`，包含 live 与软删除；软删除且同 `fingerprint` 存在 live 行时排除（被 live 遮罩）；按 `id ASC` 排序；`limit` 取 `limit+1` 判断是否有下一页。`Values` 只包含 `hostname, os, os_version, arch, kernel_version, ip_address, cpu_count, mem_total_bytes, disk_total_bytes, roles`（`model.DecodeRoles` 数组）、`environment`（nil 时不写）、`name, description`；不包含 online、last_seen_at、usage、edge/token。
- K8s 集群：`Unscoped()`，过滤 `uid IS NOT NULL AND uid <> ''`，排除被 live 同 UID 遮罩的软删除行；`SourceID = *UID`；`Values = {cluster_uid, name, version, mode}`。
- K8s 节点：只查 live（`k8s_nodes` + `k8s_clusters` live 且 UID 非空），过滤 `node_uid <> ''`；`SourceID = cluster_uid + "/" + node_uid`；`Values = {cluster_uid, node_uid, node_name, provider_id, kubelet_version, capacity_json, allocatable_json}`；不返回 Pod/Workload/Event，不返回 status。
- `total` 为同过滤条件下的真实行数；`NextCursor` 是当前页最后一条的 ID；`SnapshotAt` 在 usecase 调用开始取 `time.Now().UTC()`。
- `SnapshotDevices` 等负责调用 repo `limit+1`、裁剪、生成 NextCursor/分页；空页仍返回 `Total`。

- [ ] **Step 1: 写失败测试**
  - biz 测试用 fake Repo：断言 mapper（设备 source_id hash、roles 数组、deleted/revision/observed_at）、`limit+1` 分页、`NextCursor`、空页、非法 limit clamp。
  - data 测试用 SQLite（`glebarez/sqlite`）：`AutoMigrate` device/k8s models；创建 live device、软删 device、同 fingerprint 的 live+deleted shadow、软删 cluster、无 UID cluster、live cluster+node、缺失 cluster UID/空 node_uid node；断言列表、过滤、顺序、total、游标续页、tombstone 和 K8s node 仅 live。
- [ ] **Step 2: 运行测试确认失败**
  Run: `go test ./internal/manager/biz/infrasync ./internal/manager/data/infrasync/store -count=1`
  Expected: FAIL（包/类型不存在）。
- [ ] **Step 3: 实现 biz + data 查询层**
  - 数据层使用 `dbx.WithContext(ctx, r.db)`；GORM 软删模型用 `Unscoped()` 与明确 `delete_marker` 条件；不引入 SQL 注入字符串，所有过滤参数化。
  - 不修改任何表结构或现有 device/k8s store。
- [ ] **Step 4: 运行测试**
  Run: `go test -race ./internal/manager/biz/infrasync ./internal/manager/data/infrasync/store -count=1`
  Expected: PASS。
- [ ] **Step 5: Commit**
  `git add internal/manager/biz/infrasync internal/manager/data/infrasync && git commit -m "feat(infrasync): add manager infrastructure snapshot read model"`

---

### Task 2: manager 快照 HTTP API、权限与装配

**Files:**
- Create: `internal/manager/server/infrasync/http.go`
- Create: `internal/manager/server/infrasync/http_test.go`
- Modify: `cmd/nexus-hilbert/bootstrap_devices.go`
- Modify: `cmd/nexus-hilbert/http.go`
- Modify: `internal/pkg/apiscope/api_catalog.json`
- Modify: `internal/pkg/integrationauth/identity.go`
- Modify: `internal/pkg/apiscope/catalog_test.go`, `internal/pkg/apiscope/machine_test.go`, `internal/pkg/integrationauth/identity_test.go`
- Modify: `docs/design/ADR-039-api-access-keys.md`（记录新 `infra-sync:read` 机器只读面与目录计数）

**Interfaces:**
- Produces:
  - `infrasyncserver.NewHandler(service Service) *Handler`，`Service` 接口包含三个 Snapshot 方法（或接收 `*infrasyncbiz.Usecase` 的薄适配）
  - `Handler.RegisterProtected(r chi.Router)` 注册：
    - `GET /v1/infra-sync/v1/devices`
    - `GET /v1/infra-sync/v1/k8s/clusters`
    - `GET /v1/infra-sync/v1/k8s/nodes`
  - 查询参数：`cursor`（可选非负整数，默认 0）、`limit`（可选 1..500，默认 100）；非法返回 `errs.ErrInvalid` 400。
  - 响应 JSON 字段：`entity`、`snapshot_at`（RFC3339Nano UTC）、`items[]`（`source_id`, `revision`, `observed_at`, `deleted`, `deleted_at?`, `values`）、`next_cursor`（omitempty）、`total`。
- 认证：`auth.Middleware` + `authscope.Middleware(ServiceManager)` 已在 protected group；handler 内检查 `auth.ClaimsFrom` 存在且 `Kind == "api"`，否则 403；普通用户 token 也必须 403。
- `apiscope`：新增 3 条 manager GET 操作，`module: "infra-sync"`、`scope: "infra-sync:read"`、query 列出 `cursor,limit`、source 为 `internal/manager/server/infrasync/http.go`；`integrationauth.Scopes()` 加入 `"infra-sync:read"`；更新 catalog 测试的 manager 操作数（292 → 295）与 machine scope 断言。`api_exclusions.json` 不需要为新路由添加（路由已入目录，外部 MCP 可按 scope 暴露只读操作）。
- 装配：`devicesModule` 增加 `infraSyncHandler`；`bootstrapDevices` 创建 `infrasyncstore.NewRepo(storage.db)` + `infrasyncbiz.NewUsecase` + `infrasyncserver.NewHandler`；`buildHTTPServers` 在 `registerProtected` 中调用 `devices.infraSyncHandler.RegisterProtected(protected)`。

- [ ] **Step 1: 写失败测试**
  - handler 测试：无 claims / 普通用户 claims → 403；machine claims（Kind api）→ 200；query 解析/clamp/非法 cursor/limit → 400；响应 JSON 字段与 `snapshot_at` UTC 格式；service 错误映射。
  - catalog/identity 测试更新：新请求 catalog 数量、scope 在 `integrationauth.APIScopes()` 中、`MachineCallable` 为 true；外部 MCP 的静态路由覆盖测试通过。
- [ ] **Step 2: 运行失败验证**
  Run: `go test ./internal/manager/server/infrasync ./internal/pkg/apiscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp -run 'InfraSync|Catalog|Machine' -count=1`
  Expected: FAIL。
- [ ] **Step 3: 实现 handler、catalog、scope、装配与文档**
  - handler 使用本地 `writeJSON`/`writeErr`（`errs.HTTPStatus` 风格）与现有 manager server 一致；不返回内部错误详情中的敏感数据；日志不记录 token/cookie。
  - 更新 `api_catalog.json` 时保持合法 JSON 一行一条风格；更新 ADR-039 计数与只读面说明。
- [ ] **Step 4: 运行测试**
  Run: `go test -race ./internal/manager/server/infrasync ./internal/pkg/apiscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp ./cmd/nexus-hilbert -run 'InfraSync|Catalog|Machine' -count=1`
  Expected: PASS。
- [ ] **Step 5: Commit**
  `git add internal/manager/server/infrasync cmd/nexus-hilbert internal/pkg/apiscope internal/pkg/integrationauth docs/design/ADR-039-api-access-keys.md && git commit -m "feat(infrasync): expose machine-only infrastructure snapshot API"`

---

### Task 3: connector HTTP 客户端与 AK/SK token 交换

**Files:**
- Create: `internal/pkg/infraconnector/config.go`
- Create: `internal/pkg/infraconnector/client.go`
- Test: `internal/pkg/infraconnector/client_test.go`、`internal/pkg/infraconnector/config_test.go`（新建）

**Interfaces:**
- Produces:
  - `Config` / `LoadConfig(getenv func(string) string) (Config, error)`：
    - `ManagerURL`（`NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL`，默认 `http://nexus-hilbert-manager:8080`）
    - `CMDBURL`（`NEXUS_HILBERT_INFRA_SYNC_CMDB_URL`，默认 `http://nexus-hilbert-cmdb:8082`）
    - `AccessKey`/`SecretKey`（`NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY`/`..._SECRET_KEY`，必填，缺失返回错误）
    - `Interval`（`NEXUS_HILBERT_INFRA_SYNC_INTERVAL`，默认 `5m`，必须 >0）
    - `HTTPTimeout`（默认 `30s`）
    - `BatchSize`（默认 200，范围 1..1000）
    - `DryRun`（`NEXUS_HILBERT_INFRA_SYNC_DRY_RUN`，默认 false）
    - `SourceSystem`（默认 `manager`）
    - `DeviceModel`（默认 `host`）、`K8sClusterModel`（默认 `k8s_cluster`）、`K8sNodeModel`（默认 `k8s_node`）
    - `HTTPAddr`（`NEXUS_HILBERT_INFRA_SYNC_HTTP_ADDR`，默认 `:8083`）
  - `TokenSource`：`Token(ctx) (string, error)`，向 manager `POST /api/v1/auth/aksk/token` 发送 `{access_key,secret_key}`，缓存 `access_token` 至 `expires_in - 60s`，并发安全；401 时可强制刷新一次。
  - Manager 客户端：`SnapshotDevices(ctx) (Snapshot, error)`、`SnapshotK8sClusters`、`SnapshotK8sNodes`，自动按 `next_cursor` 分页直到空，返回首个 `snapshot_at`、所有 items、total/totalSeen；解析 snake_case JSON 字段。
  - CMDB 客户端：`ApplyProjectionBatch(ctx, BatchRequest) (*BatchResult, error)`，解析逐项状态与 counts；非 2xx 返回包含状态码与有界响应体的错误（不包含 token）。
  - `Snapshot`/`SnapshotItem`/`BatchRequest`/`BatchItem`/`BatchResult` 结构定义。
- 所有 HTTP 请求使用 `http.Client{Timeout}`、context、`Authorization: Bearer`；响应体读取上限（如 16 MiB）；不记录 AK/SK/token。

- [ ] **Step 1: 写失败测试**
  - config：缺 AK/SK 报错、默认值、非法 interval/batch size/URL 报错、环境变量覆盖。
  - client：httptest 模拟 token 交换 + 分页快照 + CMDB batch；断言 token 缓存（同一 token 不重复交换）、过期/401 刷新、分页拼接、snapshot_at 取第一页、请求 JSON 字段、错误状态传播、响应大小限制。
- [ ] **Step 2: 运行失败验证**
  Run: `go test ./internal/pkg/infraconnector -count=1`
  Expected: FAIL（包不存在）。
- [ ] **Step 3: 实现 config/client**
  - 使用 `envcompat.Get` 或显式 getenv；只在 `LoadConfig` 读取配置；URL 仅接受 http/https 并 trim trailing slash；不在日志打印 secret。
- [ ] **Step 4: 运行测试**
  Run: `go test -race ./internal/pkg/infraconnector -count=1`
  Expected: PASS。
- [ ] **Step 5: Commit**
  `git add internal/pkg/infraconnector && git commit -m "feat(infraconnector): add config and machine-authenticated clients"`

---

### Task 4: connector 映射、批次构造与同步编排

**Files:**
- Create: `internal/pkg/infraconnector/sync.go`
- Test: `internal/pkg/infraconnector/sync_test.go`

**Interfaces:**
- Produces:
  - `Syncer`：`NewSyncer(cfg Config, client *Client, log *slog.Logger) *Syncer`；`SyncOnce(ctx) (SyncSummary, error)`；`Run(ctx) error`。
  - `SyncSummary`：每实体 `Fetched, SkippedDeleted, SkippedInvalid, Batches, Applied, Unchanged, Conflict, Rejected` 与错误计数。
  - 映射规则：
    - 设备：`entity_type="device"`、`item_key="device:"+item.SourceID`、`model=cfg.DeviceModel`、`values` 保留 manager 返回的静态字段（`name, hostname, os, os_version, arch, kernel_version, ip_address, cpu_count, mem_total_bytes, disk_total_bytes, roles, environment, description`）；禁止出现 runtime 字段；缺少 `source_id` 时跳过 `SkippedInvalid`。
    - K8s 集群：`entity_type="k8s_cluster"`、`item_key="k8s_cluster:"+source_id`、`values`：`cluster_uid,name,version,mode`。
    - K8s 节点：`entity_type="k8s_node"`、`item_key="k8s_node:"+source_id`、`values`：`cluster_uid,node_uid,node_name,provider_id,kubelet_version,capacity_json,allocatable_json`。
    - `deleted=true` 的项跳过并计 `SkippedDeleted`（CMDB 目前无 stale/删除 API）。
    - 校验 `item_key <= 191`、canonical key `manager:<entity>:<source_id> <= 128`、source_id 非空；超限/非法跳过计 `SkippedInvalid`。
  - 批次：每个实体集合按 `item_key` 排序、按 `BatchSize` 分块；`observed_at` 取该实体快照的 `SnapshotAt`（UTC RFC3339Nano）；`source_revision` 为 payload digest（sha256 hex）；`batch_id` 为 `manager-<entity>-<chunkIndex>-<digest[:16]>`（长度 <=128）；`dry_run` 使用 cfg.DryRun。
  - `SyncOnce` 顺序执行三类实体；每块调用 CMDB；单块错误记录并继续后续块/实体，最终返回聚合错误；同一快照重复调用生成相同 batch_id 与 payload（幂等）。`Run` 先立即执行一次，再按 Interval ticker，context 取消退出。
- [ ] **Step 1: 写失败测试**
  - 映射和跳过规则（deleted、空 source_id、超长 item_key/canonical key、runtime 字段不出现、values 精确集合）。
  - 分块与确定性 batch_id/source_revision；不同 snapshot_at 产生不同 batch_id；同一输入重复请求一致。
  - fake CMDB 返回 applied/unchanged/conflict/rejected 聚合到 SyncSummary；CMDB 500 不吞错且继续下一块；`Run` 在 ctx 取消时退出。
- [ ] **Step 2: 运行失败验证**
  Run: `go test ./internal/pkg/infraconnector -run 'Sync|Batch|Map' -count=1`
  Expected: FAIL。
- [ ] **Step 3: 实现 sync.go**
  - 使用 `crypto/sha256`、`encoding/json`、`sort`；日志只记录计数/实体/batch_id，不记录 values、token、secret；错误用 `%w`。
- [ ] **Step 4: 运行测试**
  Run: `go test -race ./internal/pkg/infraconnector -count=1`
  Expected: PASS。
- [ ] **Step 5: Commit**
  `git add internal/pkg/infraconnector && git commit -m "feat(infraconnector): build deterministic projection batches from snapshots"`

---

### Task 5: connector 二进制、健康端点、Dockerfile 与最终验证

**Files:**
- Create: `cmd/nexus-hilbert-infra-connector/main.go`
- Create: `cmd/nexus-hilbert-infra-connector/main_test.go`
- Create: `deploy/Dockerfile.nexus-hilbert-infra-connector`
- Modify: `.go-arch-lint.yml`（新增 `cmd_infra_connector` 组件，仅依赖 shared_pkg；允许 cmd 目录）
- Modify: `Makefile`（如添加 `docker-nexus-hilbert-infra-connector` 目标；或说明使用 docker build 命令）
- Create: `docs/install/infra-sync.md`（部署前提：AK/SK scopes、CMDB 模型/属性所有权要求、connector env、smoke/dry-run、限制：无 stale/关系/模型 bootstrap）

**Interfaces:**
- `main`：
  - 支持 `--once`（执行一次后退出）、`--version`、默认常驻。
  - 从 `infraconnector.LoadConfig` 加载；配置非法打印错误 exit 1（不打印 secret）。
  - 启动 HTTP 健康服务（`cfg.HTTPAddr`）：`GET /healthz` 返回 ok；`GET /readyz` 返回 ok（或最近一次同步失败的 503? 简化：进程存活/配置有效返回 ok）；仅在非 `--once` 也可启动。
  - 日志使用 `internal/pkg/logger`，service `nexus-hilbert-infra-connector`。
  - `--once` 退出码按 SyncOnce 错误决定。
- Dockerfile 多阶段纯 Go distroless（类似 CMDB Dockerfile，binary `nexus-hilbert-infra-connector`）。
- 更新文档说明：需要管理员在 CMDB 创建模型并绑定 `source_owned` 属性、设置唯一属性、在 manager 创建 `infra-sync:read` + `cmdb:read` + `cmdb:projection` 的 AK/SK；当前 connector 只做 CI 值投影，不同步 deleted/stale 和 relations；需先 dry-run。
- **验证命令**：
  - `go test -race ./internal/manager/biz/infrasync ./internal/manager/data/infrasync/store ./internal/manager/server/infrasync ./internal/pkg/infraconnector ./internal/pkg/apiscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp ./cmd/nexus-hilbert ./cmd/nexus-hilbert-infra-connector -count=1`
  - `go test ./...`
  - `go vet ./internal/manager/... ./internal/pkg/... ./cmd/nexus-hilbert-infra-connector`
  - `git diff --check`；`make arch-lint`（工具缺失如实记录）。
- [ ] **Step 1: 写失败测试**
  - `cmd/nexus-hilbert-infra-connector/main_test.go` 测试配置/`--once` 路径（通过可注入 fake/ httptest 或直接运行 main 函数）；健康端点测试可用包内 handler。
- [ ] **Step 2: 实现 main、Dockerfile、arch-lint、Makefile、docs**
- [ ] **Step 3: 运行全部验证命令并修复**
- [ ] **Step 4: Commit**
  `git add ... && git commit -m "feat(infraconnector): add standalone connector binary and deployment docs"`

## 后续计划（不在本计划内）

1. CMDB stale/delete API 与 connector 删除/宽限期处理（当前 `deleted=true` 仅跳过并计数）。
2. 关系投影与关系写路径修复（K8s 成员关系、`collector:manager`、`inverse_of`、自有边回收）。
3. CMDB 模型 bootstrap/template 与生产所有权矩阵落地（当前所有 1328 binding 仍 `curated`，connector 需先由管理员建模型并配置 `source_owned`）。
4. AIOps 后台只读身份、告警→CI 解析、Incident 上下文与 RCA 接入。
