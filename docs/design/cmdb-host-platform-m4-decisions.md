# CMDB 主机/平台/AIOps M4 实施记录（K8s、依赖模型与短生命周期）

日期：2026-12-24
状态：已实施（M4 核心模型/关系/生命周期；采集连接器另行实施）
关联：[主机、平台与 AIOps 拓扑模型设计](cmdb-host-platform-model.md)、[M0 契约决策](cmdb-host-platform-m0-decisions.md)、[M3 实施记录](cmdb-host-platform-m3-decisions.md)

## 1. Kubernetes 模型与关系

新增内置模型（`K8sBuiltinModels`）：

- `k8s_node`：`node_uid`（unique/system）、`name`、`kubelet_version`、`cpu_capacity_cores`、`memory_capacity_bytes`、allowlist `labels`、`source_system`/`observed_at`、治理字段；
- `k8s_workload`（可选稳定 CI）：`workload_uid`（unique/system）、`name`、`workload_kind`（Deployment/StatefulSet/DaemonSet/Job/CronJob/other choice）、`namespace`、allowlist `labels`、`source_system`/`observed_at`、治理字段。

`cluster`（`cluster_type=kubernetes`）继续作为集群/故障域模型；K8s 节点不并入 `host`，Pod/Container 继续作为短生命周期 `service_instance`。

关系规则：

- `k8s_node --DEPLOYED_TO--> cluster`（Many2Many，传播）：替代反向 `cluster --HAS_MEMBER--> k8s_node`，避免与 `host --DEPLOYED_TO--> cluster`、`k8s_node --RUNS_ON--> host` 形成模型图环；成员通过入边读取；
- `k8s_node --RUNS_ON--> host`（Many2Many，传播）；
- `service_instance --RUNS_ON--> k8s_node`（Many2Many，传播）；
- `k8s_workload --DEPLOYED_TO--> cluster`（Many2Many，传播）；
- `k8s_workload --HAS_INSTANCE--> service_instance`（One2Many，结构，不传播）。

写入/关系语义校验：

- `k8s_node`/`k8s_workload` 关联 `cluster` 时，若 cluster 带有 `cluster_type`，必须为 `kubernetes`；
- `RUNS_ON` 指向 `host` 仍要求目标已分类；
- `k8s_node`/`k8s_workload` 唯一身份属性 ownership=`system`，由 bootstrap 自动绑定 required 并修正 ownership。

## 2. 数据库/缓存/消息队列依赖模型

新增最小依赖模型（`DependencyBuiltinModels`）：

- `database`：`database_code`（unique/system）、`name`、`engine`、`version`、`instance_id`、治理字段、观测字段；
- `cache`：`cache_code`（unique/system），字段同构；
- `message_queue`：`mq_code`（unique/system），字段同构。

关系规则（`DependencyBuiltinRelations`）：

- `application_service --DEPENDS_ON--> database/cache/message_queue`（默认依赖规则，Many2Many，传播）；
- `database/cache/message_queue --DEPLOYED_TO--> platform`（Many2Many，传播）；
- `database/cache/message_queue --RUNS_ON--> host`（Many2Many，传播）；
- `database --REPLICATES_TO--> database`（Many2Many，AllowSelf，传播）。

异步消息词表新增（`TargetRelationTypes`）：`PUBLISHES_TO`、`SUBSCRIBES_TO`、`REPLICATES_TO`（均为 `dst_to_src`、传播、dependency）。
由于当前 CMDB 每个模型对只允许一条默认规则，`application_service -> message_queue` 的默认规则为 `DEPENDS_ON`；生产者可用显式 `relation_type_id` 写入 `PUBLISHES_TO`/`SUBSCRIBES_TO`，该显式类型的语义与默认规则的关系校验按 M0 规则处理（语义核心类型不允许绕过模型对规则）。

## 3. 服务实例与短生命周期

- `service_instance` 内置属性补充：`source_system`、`observed_at`、`lifecycle_status`（choice：planned/in_use/maintenance/retired/archived）；
- 新增 `Usecase.SweepStaleServiceInstances`：
  - 读取 `service_instance` 的 `observed_at`，早于 cutoff 且未 retired/archived 的实例在非 dry-run 下将 `lifecycle_status` 更新为 `retired`；
  - 不硬删除 CI；缺少/非法 `observed_at` 进入 `skipped` 报告；
  - 默认 TTL `24h`。
- CLI 新增：

```text
nexus-hilbert-cmdb --sweep-short-lived [--older-than 24h] [--dry-run]
```

## 4. 采集/投影连接器范围

本轮完成模型、关系规则、语义校验和短生命周期清理基础，不包含实际云/虚拟化/HCI/K8s/APM/DB 采集进程实现。连接器可继续使用现有 Projection API（source_owned 字段、批次幂等、审计账本）写入 K8s/依赖模型；运行态状态（Pod phase、重启次数、事件）不写入静态 CI。

后续 M4.2 建议：

- K8s 采集器持续上报 `k8s_node`/`k8s_workload`/`service_instance`（带 `observed_at`、allowlist labels、TTL）；
- APM/Trace/eBPF/Service Mesh 按 CALLS 契约持续写入边属性/置信度/观测窗口；
- 异步 `PUBLISHES_TO`/`SUBSCRIBES_TO` 的关系类型选择与生产者接入（需确认模型对默认规则与显式类型的约定）；
- 主从复制 `REPLICATES_TO` 的采集与 RCA 接线。

## 5. 验证

- `internal/cmdb/biz/ci`：K8s/依赖 builtin specs、关系语义、短生命周期清理测试；
- `internal/cmdb/data/citype/store`：AllBuiltin bootstrap 幂等与 choice/ownership 测试；
- `internal/cmdb/data/ci/store`：既有 CI store 回归；
- `go test ./...`、受影响包 `go test -race`、`go vet`、`git diff --check`。
