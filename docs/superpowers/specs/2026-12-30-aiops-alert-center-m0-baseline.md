# AIOps 告警中心 M0 基线调查报告

> 本文与同目录的 CSV / JSON / YAML / Markdown 产物共同构成 M0 基线交付物；所有相对链接按本文件所在 `docs/superpowers/specs/` 目录书写（同目录产物见文件名；Hilbert 代码 `../../../internal/...`；设计文档 `../../design/...`；计划 `../plans/...`）。

## 1. 文档头与范围

| 项 | 值 | 证据 |
| --- | --- | --- |
| 标题 | AIOps 告警中心 M0 基线调查报告 | — |
| 日期 | 2026-12-30（本地 UTC+8）；现场观测 UTC 窗口 `2026-12-29T16:24Z–16:38Z`；产物生成于 `2026-12-29T16:54Z–16:57Z`，复核修订至 `2026-12-29T17:33Z`，TSDB 标签内存全量复核 `2026-12-29T17:30Z` | [现场观测] |
| 状态 | **M0 基线调查部分完成，未验收通过；严格只读；未进入 M1** | 本文 §10 |
| Hilbert 代码基线 | `main@52c6967d`（`52c6967dc014f5b991820748cdbecec9d22df52b`）；工作区既有 1 个已修改文档 + 6 个未跟踪设计文档，未触碰 | [代码结论] `git rev-parse HEAD` / `git status` |
| Morse 代码基线 | `HEAD 6a31641`（`6a316415e45f632a893c9b37b33110bcac96db14`）；工作区有未提交 v2.1.3 改动（`dingtalk.py`、`metrics.py`、`k8s/02-deployment.yaml`、`k8s/README.md`、未跟踪 `tests/test_db_offload.py`） | [代码结论] `git status` |
| Morse 部署镜像 | `nexus-morse:v2.1.3`；`/api/v1/version` 返回 `2.0.5`（版本标识不一致） | [现场观测 2026-12-29T16:27:18Z]；[代码结论] `nexus-morse/pyproject.toml:2-3` |
| Hilbert 部署镜像 | `nexus-hilbert:cache-model-20261229`（1/1 副本，`Recreate`，Pod 创建 `2026-12-29T03:00:36Z`、进程启动 `03:00:40Z`，0 重启）；与 `52c6967d` 的对应关系 [未核实] | [现场观测 2026-12-29T16:27:37Z] |
| 设计/计划基线 | [开发入口](../aiops-alert-center.md)、[实施计划](../plans/2026-12-29-aiops-alert-center.md)、[HLD-004](../../design/HLD-004-aiops-alert-center.md)、[接入设计](2026-12-29-prometheus-alertmanager-ingest-design.md)、[RFC-014](../../rfc/RFC-014-aiops-alert-center.md)、[PRD-013](../../requirements/PRD-013-aiops-alert-center.md)、[现有告警设计](../../design/observability-alerting-and-kps.md) | 只读 |
| 主要现场快照 UTC | 基线快照文件 mtime `2026-12-29T16:24:05Z`（本地 2026-12-30 00:24:05 +08:00，**不是任务文本写的 00:24 UTC**）；Prometheus 规则 `16:26:53Z`；Prometheus config/alerts `16:26:54Z`；Alertmanager status/alerts/groups/silences/receivers `16:27:16Z–16:27:17Z`；all-flags 复核 `16:35:05Z`；Alertmanager metrics `16:35:54Z`；日志窗口 `16:16:29Z–16:35:50Z`；PrometheusRule/StatefulSet 元数据 `16:34:00Z`；Hilbert 自建 Prometheus `16:33:26Z`；Hilbert manager `/metrics` `16:31:18Z–16:31:53Z`、`16:34:04Z`；KPS PromQL `16:30:33Z–16:36:16Z`；TSDB 标签内存全量复核 `17:30Z` | [现场观测] Track 4/5；详见 §3 |
| 范围声明 | 调查期间仅生成文档与脱敏/合成样本；**未修改任何代码、数据库、集群对象、Prometheus/Alertmanager 配置或路由；未发送通知、未创建工单、未触发工作流或表单测试；未读取任何 Kubernetes Secret 值**。交付时仅在本仓库新增 M0 基线文档与同目录产物，并在实施计划 M0 下添加交付物链接；草稿阶段仅读取内部调查记录与 Task A/B 产物，未新增现场查询 | 只读约束；`git status` 复核见 §11 |

## 2. 摘要

### 2.1 已核实事实

- **[现场观测]** `prom.aiops.cgzair.com` 的 Prometheus（`3.17.0`）加载 **36 组 / 219 条**告警规则：`disaster` 20、`critical` 72、`important` 2、`warning` 116、`info` 7、`none` 2；业务 217 / 控制 2；带 `level` 60（`0`×20、`2`×31、`3`×2、`4`×7）、无 `level` 159；14 个名称跨 severity；11 组同名+同 severity+同 level 重复（24 条）；无 `level=1/5`；`SystemLoadHigh` 规则 `health=err`。详见 [rule-inventory.csv](2026-12-30-aiops-m0-rule-inventory.csv) 与 [inventory-summary.md](2026-12-30-aiops-m0-inventory-summary.md)。
- **[现场观测]** 现行 Alertmanager（`0.35.1`，单副本，HA `disabled`，0 silences）根路由下为 7 条平铺子路由，全部 `continue=false`、**无 `severity` matcher**；实际只按 `level`、`ci_mon_alert_enabled`、`ci_mon_enabled`、`environment` 路由。无 `level` 的告警恒落 route #7（1-based）→ `nxmorse_send_to_blackhole`；route #5（dev/test/pre/uat + level=4 → database）被 route #3 完全遮蔽，是死分支；`dingtalk_webhook*` 与 `email` 4 个 receiver 未被任何路由引用。详见 [route-config-sanitized.yaml](2026-12-30-aiops-m0-route-config-sanitized.yaml)、[route-hit-set.csv](2026-12-30-aiops-m0-route-hit-set.csv)。
- **[现场观测]** 48 条 active 告警 / 26 个 group / 最大组 6 条；receiver 分布 `yidaflow` 24（8 组）、`blackhole` 23（17 组）、`database` 1（1 组）；48/48 逐条路由模拟与实际 receiver 及 group receiver 一致；16 条无 `level` 全部 blackhole；Watchdog → blackhole；活跃告警无 `cluster` 标签（仅 1 条远程写带 `cluster_id`）。详见 [active-alert-routes.csv](2026-12-30-aiops-m0-active-alert-routes.csv)。
- **[现场观测]** 路由命中 ≠ 送达：`2026-12-29T16:16:29Z–16:35:50Z` Alertmanager 日志中 60 次失败 dispatch（yidaflow 40、database 20、blackhole 0），均为 Morse 返回 HTTP 500（响应体含 MongoDB 超时）；累计 webhook 通知失败率约 81.5%（3826/4693，`16:35:54Z`），24h 失败率 98.1%（3494.6/3561.6，`16:32:02Z`）。Morse Pod 于 `15:20:22Z–15:20:24Z` 启动 v2.1.3 后处于 Mongo 不可连状态；`blackhole` 是否真正送达未被证明（无 per-receiver 指标）。
- **[代码结论]** Morse 以 `alert_instances` 单集合为准，身份 `alert_id = uuid5(NAMESPACE_DNS, (fingerprint or "") + raw_startsAt)`；同 `fingerprint`+同原始 `startsAt` 字符串的 firing→resolved 更新**同一行**（resolved 覆盖 `status/ends_at/duration_seconds`，`alert`/`alertmanager` 首写不变）；同事件重投仍 upsert 并追加 `events`，但 `delivery_claims` 阻止重复投递/建单；claim 先于投递且失败不回收；未匹配 binding 的 firing 不进库；resolved 只更新已有宜搭实例、不关闭流程；Morse 自身无冷却/重试/TTL。
- **[代码结论]** Hilbert 原生告警与 Prometheus→Alertmanager→Morse 是两条独立链路；原生 `RecordFiring` 在返回前即派发调查与工作流，之后求值器才调用 `MaybeNotify`；原生链路当前无来源策略、无 Alertmanager 入站 webhook、无五级实现（多处三级且未知值处理不一致）；`/api/v1/alerts/webhook/alertmanager` 与 RFC 新表/接口均未实现。
- **[代码结论]** 权限基线存在明确缺口：告警域无细粒度 RBAC；`ack/resolve/silence/POST investigation` 后端仅要求登录（viewer 可调）；`Caller` 不参与列表/总数/详情/时间线过滤，告警表无 `tenant_id`；联邦 `reveal` 无审计、`test-send` 无速率限制/开关且会经 Morse 创建**真实宜搭流程实例**；CMDB 后台只读身份默认关闭且集群未启用，CMDB ACL 当前为 `off`。
- **[现场观测]** 组件均为单副本：KPS Prometheus、KPS Alertmanager、`nexus-hilbert-prometheus`、Hilbert Manager、MySQL、Morse、CMDB 等，均无 PDB；KPS Prometheus 为 emptyDir、无 PVC、retention 90d / size 0，当前 38.71 GiB ≈ 5.29 GiB/天，节点根分区仅剩约 95.5 GiB；Morse Mongo 无 TTL；`alert_*` 无保留清理代码。

### 2.2 主要发现与对 M1 的阻塞

| 编号 | 发现 | 证据 | 对 M1 的影响 |
| --- | --- | --- | --- |
| F1 | **路由覆盖与标签依赖**：现行路由只匹配 `level`、`ci_mon_*`、`environment`，不匹配 `severity`；159 条无 `level` 规则（含 7 info、41 critical、109 warning）恒落 blackhole；route #5 死分支、4 个未引用 receiver | [现场观测] 16:26–16:27Z；§4.5 | 不能按 `cluster`/`severity` 示例直接加分支；需先确定 159 条规则与 blackhole 是否纳入、并补可信标签/来源绑定 |
| F2 | **`cluster` 标签不存在**：219 条规则静态标签、scrape relabel、external_labels、48 条活跃告警均无 `cluster`；仅 1 条远程写带 `cluster_id`；`environment` 来自 Consul metadata，不能推断集群 | [现场观测] 16:24–16:35Z；§4.5、§6.1 | 接入设计/RFC 示例的 `cluster="prod-a"` 无法命中；M1 按集群分流必须先由服务端绑定或可信 relabel 生成 |
| F3 | **最终标签 ≠ 静态规则标签**：`ci_mon_*`、`environment` 来自 Consul labelmap/relabel 与远程写；存在 job-less 远程写序列与第二个来源 `nexus-hilbert-prometheus`（无 external_labels）；`librenms` 用旧 `mon_*`；`vmware`/`consul-prometheus-scrape` 缺显式 `environment` relabel | [现场观测] Track 4 §5；§4.5、§6.2 | 仅按静态标签或单一来源模拟会失真；M1 影子必须用真实最终标签比对命中集，并识别多来源 |
| F4 | **原通知链路当前故障**：Morse 返回 HTTP 500（Mongo 超时），yidaflow/database 持续失败；Morse LKG 保存失败 20 次、可能仍处于 seed 绑定状态；`fields_mapping.json` 仍用 `cmdb_*` 而现场标签为 `ci_*` | [现场观测] 16:32–16:36Z；[代码结论] `nexus-morse/app/services/binding_sync.py`、`binding_seed.py` | 无法建立“原链路正常态基线”；M1“原路径差异 0”验收需先恢复 Mongo 并确认 binding 实际状态/映射 |
| F5 | **规则健康异常**：`SystemLoadHigh` `health=err`（duplicate series/many-to-many），Prometheus `/alerts` 显示 firing 但 Alertmanager 无；`PrometheusRuleFailures` 在 firing；规则求值失败全部来自 `linux-server-resources` 组 | [现场观测] 16:26–16:38Z，日志 16:33–16:35Z | 回放/对账会误计 stale firing；M1 需修复规则或隔离 job-less 重复序列，并把 `rule health=err` 纳入接入健康检查 |
| F6 | **覆盖缺口**：30/48（62.5%）活跃告警带 `ci_uuid/ci_mon_*/environment`，18/48 全缺；目标层 981/1054（93.1%）带 `ci_uuid`（327 CI）；规则静态标签 159 条缺 `category/signal/actionable/alert_name_cn` | [现场观测] 16:24–16:36Z；§6.2 | 资源解析与投影覆盖无法仅从活跃告警推断；M1 试点需按规则族明确覆盖分母并补分类 |
| F7 | **共享可见域未确认**：代码支持 `org:<id>` 租户且 admin 可跨租户；告警表无 `tenant_id`；CMDB ACL `off`；`NEXUS_HILBERT_CMDB_SERVICE_READ` 未启用 | [代码结论] Track 6；[现场观测] 16:27–16:28Z | RFC-014 §6.2 / 计划 2.5 前提不成立；未确认前不得把新来源提升到共享实例表或接入生产数据 |
| F8 | **权限与审计缺口**：viewer 可调原生写接口；手动调查/渠道测试/证据读取未审计；`test-send` 创建真实宜搭实例且无限流；`/api/v1/metrics`（Morse）无认证返回原始文档；Prometheus/AM ingress 无鉴权且 admin/lifecycle/remote-write 开启，暴露 owner PII | [代码结论] Track 6；[现场观测] Track 5 §8.4/§9 | M1 1.2/1.4 必须做来源保护与最小权限；新增写入口默认 admin-only 或新权限，不能复用现状 |
| F9 | **HA/容量/保留不足**：KPS Prometheus/AM/Morse/Manager 全单副本、无 PDB；KPS Prom 无 PVC 且预计十余天耗尽根分区；MySQL `max_connections` 未配置（推断 151），3 Manager 副本将超限；无备份/DR；Mongo 与 `alert_*` 无 TTL/清理；峰值/两倍峰值未测 | [现场观测] Track 5；[合成] 推算 | M1 影子与后续多副本/压测前需先确定连接预算、持久化/备份与测量方案；不能以当前故障放大态作为容量基线 |
| F10 | **样本仅为合成集，现场对账字段缺失**：219 规则矩阵与 24 场景验证通过，但无真实 firing/resolved 配对载荷、无 Mongo 实际文档/索引/精度、无生产 binding 快照、无 receiver URL path | [合成] Task B；[缺口] §8 | 可用于离线契约开发与回归，不能替代现场“原路径差异 0”与 Morse 行对账验收；M1 需补采 |

**结论**：M0 已取得可复现的规则/路由/链路/权限/容量证据并形成脱敏回放固定集，但 **不能判定 M0 通过**；M1 应先关闭 §8 中阻塞项（尤其是共享可见域确认、原链路恢复正常态基线、receiver/binding 核实、cluster/来源绑定、159 条无 level 规则与 blackhole 处理决策、权限/审计基线），再进入影子接收。

## 3. 证据来源与分级

### 3.1 证据标记约定

- **[现场观测]**：带 UTC 时间与来源（Prometheus/Alertmanager API、kubectl 只读命令、日志聚合、快照文件）；本报告中现场数字以最新快照/产物为准，同项数值若在不同时间点采样则分别注明时间。
- **[代码结论]**：来自 Hilbert 仓库（源码以相对链接引用，如 `../../../internal/...`）或 Morse 仓库（独立仓库，使用 `nexus-morse/<path>:line` 纯文本引用）源码 `文件:行`。
- **[合成]**：由配置/规则枚举、模拟、推算或人工构造的样本/表格，不代表现场事实。
- **[未核实]/[缺口]**：只读快照无法证明或缺少授权/凭据；需要后续核实。笔记中标注为 `[推断]` 的推断在本报告中与 `[未核实]` 一并呈现，不当作事实。
- **冲突处理**：现场事实优先采用最新现场快照与 Task A/B 产物；行为采用代码引用。已知差异在 §3.3 与 §11 记录。
- **内部调查记录说明**：文中 “Track 1–6” 指六条内部只读调查线路（Hilbert 原生链路、Hilbert 联邦/绑定、Morse 链路、现场规则与路由、基础设施容量、权限与文档），“Task A/B” 指产物生成与校验步骤；原始记录与快照不随仓库发布，并已按 §11.3 在交付前清理。本文结论可由代码、§11.1 只读命令与同目录产物复核。

### 3.2 现场快照与版本

| 来源 | UTC 时间 | 版本/关键值 | 保存/备注 |
| --- | --- | --- | --- |
| 基线快照 `prom_rules.json` / `am_sanitized.json` / `am_alerts.json` / `am_groups.json` / `am_silences.json` | 文件 mtime `2026-12-29T16:24:05Z`（= 本地 2026-12-30 00:24:05 +08:00） | 219 规则、36 组、48 active；与 `live-*` 对照一致 | 内部只读快照（不随仓库发布）；`prom_rules.json` sha256 `d36d01b0…ba4`；`am_sanitized.json` sha256 `3e923a2e…8b` |
| Prometheus `/api/v1/rules?type=alert` | `2026-12-29T16:26:53Z` | 36 组 / 219 规则；firing 48、pending 3；health ok 218 / err 1 | `live-rules.json` sha256 `5da30dcc…b2b` |
| Prometheus `/api/v1/status/config`、`/alerts`、`/alertmanagers` | `16:26:54Z` | Prometheus `3.17.0`，`go1.27.4`，启动 `2026-12-22T09:09:30Z`；51 条（48 firing + 3 pending） | `live-prom-config.json` 原文含敏感信息未复制；Track 5 仅提取非敏感项 |
| Alertmanager `/api/v2/status` | `16:27:16Z` | `0.35.1`；uptime 起 `2026-12-21T07:30:52.935Z`；`cluster.status=disabled`、peers 0 | 原始 `live-am-status.json` 含凭据占位/SMTP 身份，仅脱敏读取；产物 `route-config-sanitized.yaml` |
| Alertmanager `/api/v2/alerts`、`/alerts/groups`、`/silences`、`/receivers` | `16:27:16Z–16:27:17Z` | 48 active / 26 group / 最大组 6 / 0 silence / 7 receiver | 原始含 PII，仅聚合并保存脱敏产物；all-flags 复核 `16:35:05Z` 指纹 48/48 一致 |
| Alertmanager `/metrics` | `16:35:54Z` | `notifications_total{webhook}=4693`，failed serverError 3820 + other 6；active/suppressed/unprocessed 48/0/0 | `live-am-metrics.txt` |
| Alertmanager 日志窗口 | `16:16:29.492Z–16:35:50.383Z`（20m） | 180 行 WARN/ERROR = 60 次失败 dispatch（yidaflow 40、database 20、blackhole 0）；均 HTTP 500 / Mongo timeout | 安全聚合，未打印 aggrGroup 标签值/内网地址 |
| PrometheusRule / StatefulSet / Deployment / Pod 元数据 | `16:34:00Z` | 50 个 PrometheusRule 对象（34 含告警、16 仅录制）；KPS Prom/AM 单副本；镜像版本等 | `kubectl get` 只取非敏感字段 |
| `nexus-hilbert-prometheus` 规则与配置 | `16:33:26Z` | `prometheus:v2.54.0`，单副本，无 `external_labels`；3 组 16 条规则，1 firing | `live-hilbert-prom-rules.json` / `live-hilbert-prom-config.json` |
| Hilbert Manager Deployment / ConfigMap / `/metrics` | `16:27:37Z–16:28Z`；metrics `16:31:18Z–16:31:53Z`、`16:34:04Z` | 1/1，镜像 `nexus-hilbert:cache-model-20261229`，limits 2 CPU/4Gi；进程启动 `03:00:40Z`；DB pool open 3–4；LLM 进程级 79 次/≈2.47M tokens | Track 1；仅白名单键，未读 Secret 值 |
| KPS PromQL / TSDB / targets / flags / 日志 | `16:30:33Z–16:36:16Z`（日志约 16:32–16:35Z） | 815,522–815,758 head series；1054 active targets；90d 保留；38.71 GiB；20.08 次评估/s | Track 5；原始含 PII 快照仅本地受限使用，未复制到本报告或交付物，并已在交付前清理 |
| Hilbert 自建 Prometheus 24h 增量 | `16:32:51Z–16:33:01Z` | `alert_events` 24h 3716.6；LLM 88 次/2.90M tokens；DB pool max 8 | `t5_hilbert_prom_queries_1635.json` |
| Morse Deployment/Pod/logs | `16:27:18Z`、`16:28:09Z`、`16:36:15Z` | 1/1，镜像 `nexus-morse:v2.1.3`，Pod 启动 `15:20:22Z–15:20:24Z`，0 重启；20m 日志 2099 行（yidaflow 500×318、database 500×158） | Track 2/3/5；日志仅计数与脱敏错误摘要 |
| 集群/K8s 元数据 | `16:26:35Z–16:26:45Z`、`16:33:54Z` | k8s `v1.37.1`；10 节点；`cgzair-aiops` ns UID `bc877cfb-dc2a-4fe5-a197-9f094c2429df`；`kube-system` UID `4554a43c-5b54-4c92-b990-53ff8f9ffbfe` | Track 5 §1 |

> **时间校正与冲突**：[现场观测] 任务文本写快照“约 2026-12-30 00:24 UTC”，实际文件 mtime 为 `2026-12-30 00:24:05 +0800` = `2026-12-29T16:24:05Z`；HLD 引用时刻为 `2026-12-29T15:49:24Z`；Track 2 记 Morse Pod 启动 `15:20:22Z`，Track 3/5 记 `15:20:24Z`（相差 2 秒，均取自只读 `kubectl`，以 Pod `startedAt` 原始字段为准，报告并列记录）；不同时间点的 metrics 数值（如 manager `16:29:15Z` firing 2214 vs `16:31:29Z` 2229）不可混用。

### 3.3 版本/计数冲突与口径说明

- [现场观测] HLD 表（`15:49:24Z`）记 firing 49 / pending 5；本次快照（`16:26:53Z`）为 firing 48 / pending 3（差 −1 / −2；critical firing −1；pending critical −1、warning −1）。规则组/规则数/severity 分布/level 计数完全一致。HLD 时刻与保存快照时刻不同，不能互证为同一时刻；M0 以带时间戳的快照为准，建议 M1 开始前重取并记录共同时间戳。
- [现场观测] Prometheus rules API 的 48 个 firing 实例 = 47 条健康且到达 Alertmanager 的 KPS 告警 + 1 条 `SystemLoadHigh`（规则 `err`，未到 Alertmanager）；Alertmanager 48 = 47 条 KPS + 1 条来自 `nexus-hilbert-prometheus` 的 `NexusHilbertCMDBQualityCriticalFindings`。**两边各 48 是抵消后的巧合**，不能据此判定全部送达。
- [合成] 路由编号口径：`route-hit-set.csv` 使用 **1-based** `matched_route_index`（route #1–#7，对应配置数组下标 0–6）；Track 4 `live-summary.json` 与 `replay-rule-matrix.json` 使用 **0-based** `route_0..route_6`。本文除特别说明外使用 1-based route #；引用 0-based 时显式写 `route_0` 等。
- [合成] `live-summary.json` 真值表 288 行包含 `level=other` 与 `environment=other`；`route-hit-set.csv` 为 189 行（`level ∈ {none,0,1,2,3,4,5}` × flags 3×3 × environment_class 3）。两者在重叠 189 组合上 0 mismatch；`route-hit-set.csv` 覆盖了现场规则与 active 告警实际出现的取值。

## 4. 0.1 规则、来源与副作用盘点

### 4.1 规则盘点（36 组 / 219 条）

- **[现场观测]** `live-rules.json`（`2026-12-29T16:26:53Z`）与基线 `prom_rules.json`（`16:24:05Z`）的 219 条规则在组名、规则名、时长、静态标签、查询、注解上逐项一致（仅活动实例状态不同）。规则清单全部 219 行见 [rule-inventory.csv](2026-12-30-aiops-m0-rule-inventory.csv)，汇总与校验见 [inventory-summary.md](2026-12-30-aiops-m0-inventory-summary.md)。
- **[现场观测]** 数量校验：36 组、219 条（全部 `type=alerting`）；去重 `alertname` 192；severity：disaster 20 / critical 72 / important 2 / warning 116 / info 7 / none 2；`has_level` 60 / 159；`level`：`0`×20、`2`×31、`3`×2、`4`×7（无 `1`/`5`）；`rule_role`/`contract_class`：business 217 / control 2；firing 实例 48、pending 实例 3；规则级状态 firing 21 / pending 2 / inactive 196；health `ok` 218 / `err` 1（`SystemLoadHigh`）。
- **[现场观测]** 对象归属：50 个 PrometheusRule 对象（34 含告警规则，16 仅录制；另有 17 组 97 条录制规则）；**kube-prometheus-stack 19 组 / 159 条 / 0 条带 level**（critical 41、warning 109、info 7、none 2），**定制 kps-rules 17 组 / 60 条 / 60 条带 level**（disaster 20、critical 31、warning 7、important 2）。全部对象均由 Helm release `kps` 管理；36/36 告警组、50/50 对象均已加载。最长规则名 47 字符（`PrometheusErrorSendingAlertsToSomeAlertmanagers`），`prometheus:<alertname>` 最长 58 字符（47 + 11）< 128。

**severity × level 矩阵（规则数）** [现场观测]

| severity | 中文 | 无 level | 0 | 1 | 2 | 3 | 4 | 5 | 合计 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `disaster` | 灾难 | 0 | 20 | 0 | 0 | 0 | 0 | 0 | 20 |
| `critical` | 严重 | 41 | 0 | 0 | 31 | 0 | 0 | 0 | 72 |
| `important` | 重要 | 0 | 0 | 0 | 0 | 2 | 0 | 0 | 2 |
| `warning` | 一般 | 109 | 0 | 0 | 0 | 0 | 7 | 0 | 116 |
| `info` | 信息 | 7 | 0 | 0 | 0 | 0 | 0 | 0 | 7 |
| `none` | 控制信号 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 2 |
| **合计** | | **159** | **20** | **0** | **31** | **2** | **7** | **0** | **219** |

**扩展五标签与分类** [现场观测]：60 条扩展规则同时含 `level`、`actionable="true"`、`category`、`signal`、`alert_name_cn`；其余 159 条上述字段全空（`[缺口]` 需后续完整分类）。`category`：availability 23、capacity 7、configuration 11、performance 19；`signal`：errors 33、latency 3、saturation 19、traffic 5；`alert_name_cn` 去重仅 47 个（5 条数据库规则共用“数据库实例不可用(灾难)”；Linux/Windows 7 对同名）。

**规则时长分布（秒）** [现场观测]：`0`×14、`60`×9、`120`×5、`180`×17、`300`×36、`600`×48、`900`×69、`1200`×3、`1800`×3、`3600`×12、`10800`×1、`14400`×2（范围 0s–4h；0s 含 Watchdog/InfoInhibitor；14400s 为 `PrometheusTSDBReloadsFailing`/`PrometheusTSDBCompactionsFailing`）。

**同名/跨等级/重复** [现场观测]：
- 14 个名称跨 severity（均无 `level`），涉及 30 条规则：`AlertmanagerClusterFailedToSendAlerts`、`etcdHighFsyncDurations`、`etcdHighNumberOfFailedGRPCRequests`、`KubeAPIErrorBudgetBurn`（4 条：critical×2、warning×2；时长 120/900/3600/10800s）、`KubeClientCertificateExpiration`、`KubePersistentVolumeFillingUp`、`KubePersistentVolumeInodesFillingUp`、`KubeletClientCertificateExpiration`、`KubeletServerCertificateExpiration`、`NodeFileDescriptorLimit`、`NodeFilesystemAlmostOutOfFiles`、`NodeFilesystemAlmostOutOfSpace`、`NodeFilesystemFilesFillingUp`、`NodeFilesystemSpaceFillingUp`。
- 11 组同名+同 severity+同 level 重复（24 条）：`KubeAPIErrorBudgetBurn`（critical/warning 各 2 条，靠 `long/short` 区分）、`PrometheusOperatorResourceError`（4 条，靠 `resource` 区分）、`ServerNodeDown`（Linux/Windows 靠 `alert_name_cn` 区分）、7 组 Linux/Windows（`CPUHighUtilization`、`MemoryHighUtilization`、`DiskCapacityDisaster`、`NetworkReceiveHigh`、`NetworkTransmitHigh`、`TCPConnectionsExceeded`、`ClockSkewDetected`，静态标签完全相同，仅查询/注解不同）。
- 不存在任何 `alertname` 拥有多个 `level`（0 个）；但 **身份必须用最终完整标签集**，不能用 `alertname`、`alertname+severity+level` 或静态标签。
- 规则 query 中显式引用 `ci_mon_*`、`mon_alert_enabled`、`environment`、`level`、`device_id`、`nexus_hilbert_source` 的次数均为 0 → 路由相关标签全部来自运行时指标/重标记/远程写/外部标签。

**规则健康异常** [现场观测]：`SystemLoadHigh`（`linux-server-resources`，critical/level=2，duration 600s，state=firing）`health=err`，`lastError` 为 duplicate series / many-to-many matching not allowed；Prometheus 日志每 15s 报错（20m 窗口 80 条）；`16:26:54Z` 与 `16:35:05Z` Prometheus `/alerts` 仍有该 firing（`activeAt=2026-12-22T09:09:43Z`），但 Alertmanager 两次均无。count 探针显示无 `job` 的 12 条 `node_load1`/`node_uname_info` 远程写序列造成 `(instance,job)` 空组多序列；具体触发侧与 Alertmanager 缺失根因 `[未核实]`，但规则错误与未被 Alertmanager 接收是已观测事实。`PrometheusRuleFailures` 也在 firing；规则求值失败计数 34,939→34,943（`16:30:49Z–16:32:02Z`），全部来自 `linux-server-resources` 组。

### 4.2 36 个规则组清单与路由归属（全覆盖）

> “现行可达 receiver”按当前路由树与最终标签条件推导：`B`=blackhole，`Y`=yidaflow（需 `environment=prod` 且 `ci_mon_alert_enabled=ci_mon_enabled=1` 且 `level∈{0,1,2,3}`），`D`=database（`level∈{4,5}` 且未被 flags=0 截获）。未标注条件的均为 [合成] 推导，实际取决于 Consul/远程写最终标签。

| # | 规则组 | PrometheusRule 对象 | 规则数 | severity 分布 | level 分布 | 现行可达 receiver | firing/pending | 备注 |
| ---: | --- | --- | ---: | --- | --- | --- | ---: | --- |
| 1 | `alertmanager.rules` | `kps-kube-prometheus-stack-alertmanager.rules` | 9 | critical 6, warning 3 | 无 | B（无 level→route #7） | 2/0 | 含 `AlertmanagerFailedToSendAlerts` 等 |
| 2 | `config-reloaders` | `kps-kube-prometheus-stack-config-reloaders` | 1 | warning 1 | 无 | B | 0/0 | — |
| 3 | `etcd` | `kps-kube-prometheus-stack-etcd` | 15 | critical 6, warning 9 | 无 | B | 0/0 | — |
| 4 | `general.rules` | `kps-kube-prometheus-stack-general.rules` | 3 | warning 1, none 2 | 无 | B | 2/0 | `Watchdog`(none,firing)、`InfoInhibitor`(none,inactive) |
| 5 | `kube-apiserver-slos` | `kps-kube-prometheus-stack-kube-apiserver-slos` | 4 | critical 2, warning 2 | 无 | B | 0/0 | `KubeAPIErrorBudgetBurn` 4 变体 |
| 6 | `kube-state-metrics` | `kps-kube-prometheus-stack-kube-state-metrics` | 4 | critical 4 | 无 | B | 0/0 | — |
| 7 | `kubernetes-apps` | `kps-kube-prometheus-stack-kubernetes-apps` | 17 | warning 17 | 无 | B | 10/2 | `KubePodNotReady` 4、`KubeDeployment*` 等 |
| 8 | `kubernetes-resources` | `kps-kube-prometheus-stack-kubernetes-resources` | 8 | warning 5, info 3 | 无 | B | 0/0 | 含 info 配额规则 |
| 9 | `kubernetes-storage` | `kps-kube-prometheus-stack-kubernetes-storage` | 5 | critical 3, warning 2 | 无 | B | 0/0 | — |
| 10 | `kubernetes-system` | `kps-kube-prometheus-stack-kubernetes-system` | 2 | warning 2 | 无 | B | 0/0 | — |
| 11 | `kubernetes-system-apiserver` | `kps-kube-prometheus-stack-kubernetes-system-apiserver` | 7 | critical 2, warning 5 | 无 | B | 0/0 | — |
| 12 | `kubernetes-system-controller-manager` | `kps-kube-prometheus-stack-kubernetes-system-controller-manager` | 2 | critical 1, warning 1 | 无 | B | 0/0 | — |
| 13 | `kubernetes-system-kube-proxy` | `kps-kube-prometheus-stack-kubernetes-system-kube-proxy` | 2 | critical 1, warning 1 | 无 | B | 0/0 | — |
| 14 | `kubernetes-system-kubelet` | `kps-kube-prometheus-stack-kubernetes-system-kubelet` | 16 | critical 3, warning 10, info 3 | 无 | B | 0/0 | 含 `KubeNodeNotReady` 等 |
| 15 | `kubernetes-system-scheduler` | `kps-kube-prometheus-stack-kubernetes-system-scheduler` | 2 | critical 1, warning 1 | 无 | B | 0/0 | — |
| 16 | `node-exporter` | `kps-kube-prometheus-stack-node-exporter` | 26 | critical 6, warning 19, info 1 | 无 | B | 0/0 | 含 `NodeFilesystem*`、`NodeCPUHighUsage` 等 |
| 17 | `node-network` | `kps-kube-prometheus-stack-node-network` | 1 | warning 1 | 无 | B | 0/0 | — |
| 18 | `prometheus` | `kps-kube-prometheus-stack-prometheus` | 23 | critical 6, warning 17 | 无 | B | 1/0 | `PrometheusRuleFailures` firing |
| 19 | `prometheus-operator` | `kps-kube-prometheus-stack-prometheus-operator` | 12 | warning 12 | 无 | B | 0/0 | `PrometheusOperatorResourceError` 4 变体 |
| 20 | `account-lifecycle-alerts` | `kps-rules-accounts` | 2 | disaster 1, critical 1 | 0×1, 2×1 | Y/B | 0/0 | 自定义 |
| 21 | `apple-profile-lifecycle-alerts` | `kps-rules-apple-profiles` | 2 | disaster 1, critical 1 | 0×1, 2×1 | Y/B | 2/0 | 2 条 firing |
| 22 | `certificate-lifecycle-alerts` | `kps-rules-certificate` | 2 | disaster 1, critical 1 | 0×1, 2×1 | Y/B | 3/0 | 含 dev 环境 blackhole 实例 |
| 23 | `clickhouse-database-alerts` | `kps-rules-db-clickhouse` | 1 | disaster 1 | 0×1 | Y/B | 0/0 | — |
| 24 | `mysql-database-alerts` | `kps-rules-db-mysql` | 1 | disaster 1 | 0×1 | Y/B | 0/0 | `MySQLInstanceDown` |
| 25 | `oracle-database-alerts` | `kps-rules-db-oracle` | 3 | disaster 1, critical 2 | 0×1, 2×2 | Y/B | 0/1 | 1 条 pending |
| 26 | `postgresql-database-alerts` | `kps-rules-db-postgresql` | 1 | disaster 1 | 0×1 | Y/B | 0/0 | — |
| 27 | `redis-database-alerts` | `kps-rules-db-redis` | 1 | disaster 1 | 0×1 | Y/B | 7/0 | 6 prod yidaflow + 1 test blackhole |
| 28 | `idc-environment-monitoring` | `kps-rules-idcs` | 2 | critical 2 | 2×2 | Y/B | 0/0 | — |
| 29 | `idc-power-monitoring` | `kps-rules-idcs` | 10 | disaster 3, critical 3, warning 4 | 0×3, 2×3, 4×4 | Y/D/B | 0/0 | level 4 → database |
| 30 | `network-device-alerts` | `kps-rules-librenms` | 5 | disaster 2, important 2, warning 1 | 0×2, 3×2, 4×1 | [合成] 0/3→B（librenms 无 `ci_mon_*`）、4→D；[未核实] | 0/0 | important 仅此组；`mon_*` vs `ci_mon_*` 分叉 |
| 31 | `linux-server-resources` | `kps-rules-node-linux` | 14 | disaster 3, critical 11 | 0×3, 2×11 | Y/B；远程写同规则可 B | 11/0 | `SystemLoadHigh` health=err；`DiskCapacityCritical` 有远程写 blackhole 实例 |
| 32 | `windows-server-monitoring` | `kps-rules-node-windows` | 8 | disaster 1, critical 6, warning 1 | 0×1, 2×6, 4×1 | Y/D/B | 2/0 | — |
| 33 | `windows-server-resources` | `kps-rules-node-windows` | 1 | disaster 1 | 0×1 | Y/B | 4/0 | `ServerNodeDown` |
| 34 | `other-service-monitoring` | `kps-rules-service` | 1 | disaster 1 | 0×1 | Y/B；远程写→B | 4/0 | `GenericServiceDown`；3 prod yidaflow + 1 远程写 blackhole |
| 35 | `ssl-blackbox-expiry-alerts` | `kps-rules-ssl` | 3 | disaster 1, critical 1, warning 1 | 0×1, 2×1, 4×1 | Y/D/B | 0/0 | — |
| 36 | `vmware-resource-monitoring` | `kps-rules-vmware` | 3 | critical 3 | 2×3 | [未核实] 仅当 env/ci 齐备→Y，否则 B | 0/0 | `vmware` job 未显式映射 `environment`，用旧 `mon_*` drop |

> 汇总：1–19 共 19 组 / 159 条 / 全部无 level；20–36 共 17 组 / 60 条 / 全部带 level。**无 Kafka 相关规则组或规则**。

### 4.3 通知归属与路由对照表（按规则族）

| 规则族（组 / 规则数） | 求值方 | 触发 / 恢复条件 | HA 副本 | 最终标签 | 接收人 / 实际路径 | 存储 | 发送 | 宜搭 | 调查归属 | 备注 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **A. kube-prometheus-stack 平台自监控/控制面**：`alertmanager.rules`(9)、`config-reloaders`(1)、`etcd`(15)、`general.rules`(3)、`kube-apiserver-slos`(4)、`kube-state-metrics`(4)、`prometheus`(23)、`prometheus-operator`(12) — 8 组 / 71 条 | KPS Prometheus（`prom.aiops.cgzair.com`，eval 15s；`resend-delay=1m`） | 规则表达式按 `for` 0–4h 触发；表达式清除后 resolved；AM `resolve_timeout=1m`；`send_resolved=true` | KPS Prom 1/1；KPS AM 1/1（HA disabled）；Morse 1/1 | 静态 `severity` + 指标标签 + 外部标签 `prometheus=...`（`prometheus_replica` 被 labeldrop）；无 `level`/`ci_*`/`environment` | 恒 route #7 → `nxmorse_send_to_blackhole`；URL host+path 被掩码 [未核实]；[代码结论] 对应 `POST /api/v1/webhook/dingtalk/blackhole`（仅 INFO 日志） | 不落库；仅 Morse 日志 | 不发送 | 不建单 | 不进入 Hilbert 调查（当前无镜像入口） | `general.rules` 含 Watchdog/InfoInhibitor；`KubeAPIErrorBudgetBurn` 同名多级靠 `long/short` 区分 |
| **B. Kubernetes 工作负载/资源/存储/系统**：`kubernetes-apps`(17)、`kubernetes-resources`(8)、`kubernetes-storage`(5)、`kubernetes-system`(2)、`kubernetes-system-apiserver`(7)、`kubernetes-system-controller-manager`(2)、`kubernetes-system-kube-proxy`(2)、`kubernetes-system-kubelet`(16)、`kubernetes-system-scheduler`(2) — 9 组 / 61 条 | 同上 | 同上 | 同上 | 同上（无 `level`） | 恒 route #7 → blackhole | 不落库 | 不发送 | 不建单 | 不进入 | 包含 `KubeNodeNotReady` 等 HLD §3.1 样例规则；当前全部不进 Morse |
| **C. 节点/网络 exporter**：`node-exporter`(26)、`node-network`(1) — 2 组 / 27 条 | 同上 | 同上 | 同上 | 同上（无 `level`；含 info 1 条） | 恒 route #7 → blackhole | 不落库 | 不发送 | 不建单 | 不进入 | 与原生主机资源规则存在潜在重复覆盖（§4.6） |
| **D. 生命周期与证书**：`account-lifecycle-alerts`(2)、`apple-profile-lifecycle-alerts`(2)、`certificate-lifecycle-alerts`(2)、`ssl-blackbox-expiry-alerts`(3) — 4 组 / 9 条 | 同上 | 表达式 + `for`（60–600s 等）；resolved 同左 | 同上 | 静态含 `level`、`category=availability/configuration` 等；Consul 元数据 labelmap 提供 `ci_*`；`environment` 由 `ci_environment` 重标记 | level 0/2 → route #4 需 prod+1/1 → yidaflow；否则 blackhole；`ssl-blackbox` 的 level=4 → route #3 database | yidaflow/database 匹配后写 Morse `alert_instances`；blackhole 不写 | yidaflow 外发宜搭；database 无外发；blackhole 仅日志 | yidaflow 调宜搭 StartInstance/UpdateFormData；database/blackhole 不建单 | 不进入 Hilbert 调查 | 证书/账号到期类；`CertificateExpiringDisaster` 有 dev 环境 blackhole 实例 |
| **E. 数据库可用性**：`clickhouse-database-alerts`(1)、`mysql-database-alerts`(1)、`oracle-database-alerts`(3)、`postgresql-database-alerts`(1)、`redis-database-alerts`(1) — 5 组 / 7 条 | 同上 | 同上（`for` 通常 60s–300s） | 同上 | 静态含 `level=0`/`2`、`category=availability`、`signal=errors`；`ci_*`/`environment` 来自 Consul `database` job | route #4（prod 1/1）→ yidaflow；否则 blackhole；当前活跃 `RedisInstanceDown` 6 prod → yidaflow、1 test → blackhole | yidaflow 写 Morse；blackhole 不写 | yidaflow 外发宜搭 | 建/更新宜搭实例 | 不进入 | 5 条数据库规则共用显示名；无 `oracle` 活跃 |
| **F. IDC 动环与供电**：`idc-environment-monitoring`(2)、`idc-power-monitoring`(10) — 2 组 / 12 条 | 同上 | 同上（`for` 0–600s） | 同上 | 静态含 `level` 0/2/4、`category=capacity/availability`；Consul job `env_monitor_*` 显式 `environment`；目标应带 `ci_*` | level 0/2 → route #4（prod 1/1）→ yidaflow；level 4 → route #3 database；flags=0/非 prod → blackhole | 同上 | 同上 | 同上 | 不进入 | 当前无活跃告警，路径为 [合成] 配置推导 |
| **G. 网络设备**：`network-device-alerts`(5) — 1 组 / 5 条 | 同上 | 同上（librenms 发现） | 同上 | 规则静态含 `level`；`librenms` static job 注入旧前缀 `mon_alert_enabled=True`、`mon_enabled=True`、`environment=prod`，**无 `ci_mon_*`** | [合成] level 0/3 因缺 `ci_mon_*` → route #6 blackhole（若原意应投宜搭则为缺口）；level=4 → route #3 database；[未核实] 实际最终标签 | 同上 | 同上 | 同上 | 不进入 | 唯一含 `important` 级别规则的组；当前无活跃告警 |
| **H. Linux/Windows 主机资源**：`linux-server-resources`(14)、`windows-server-monitoring`(8)、`windows-server-resources`(1) — 3 组 / 23 条 | 同上 | 同上（`for` 60–600s） | 同上 | 静态含 `level` 0/2/4；Consul `node-linux`/`node-windows` job 显式映射 `environment` 并按 `ci_mon_*` drop 目标；远程写 job-less 序列无 `ci_*`/`environment` | 正常 Consul 目标 level 0/2 → route #4（prod 1/1）→ yidaflow；level 4 → database；远程写无 flags → route #6 blackhole（0-based route_5；route #5 为死分支） | yidaflow/database 写 Morse；blackhole 不写 | 同上 | 同上 | 不进入 | 7 组 Linux/Windows 重复静态标签；`SystemLoadHigh` err；`DiskCapacityCritical` 远程写 blackhole |
| **I. 其他服务**：`other-service-monitoring`(1) — 1 组 / 1 条 | 同上 | 同上 | 同上 | 静态含 `level=0`；Consul 数据源带 `ci_*`；远程写 `up` 序列带 `cluster_id/nexus_hilbert_source/plugin/target_id/target_name` 无 `ci_*` | Consul prod 1/1 → route #4 yidaflow；远程写 → route #6 blackhole | 同上 | 同上 | 同上 | 不进入 | `GenericServiceDown` 4 条：3 yidaflow + 1 blackhole |
| **J. 虚拟化**：`vmware-resource-monitoring`(3) — 1 组 / 3 条 | 同上 | 同上（`for` 300–600s） | 同上 | 静态含 `level=2`；`vmware` Consul job 无显式 `environment` relabel，drop 仍用旧 `mon_*`；[未核实] metadata 是否提供 `environment`/`ci_mon_*` | 若 env=prod 且 ci flags=1/1 → route #4 yidaflow；否则 route #6 blackhole | 同上 | 同上 | 同上 | 不进入 | 3 条 critical 规则；当前无活跃告警，yidaflow 可达性 [未核实] |
| **原生 Hilbert 告警（对照）**：`alert_rules` 表（现场推断约 10 条启用 `metric_raw` 规则：`disk_full_warning`、`disk_high`、`mem_high`、`scrape_down`、`swap_high` 等） | Hilbert Manager `PipelineEvaluator`（默认 5m；无 HA/leader） | 规则表达式（PromQL/日志/链路）每 tick 求值；上一 tick snapshot 缺失 → `SystemResolveIncident`；无 resolved 通知 | Manager 1/1、`Recreate`；无 leader election | 规则 static labels + 结果标签（跳过 `__name__`/`nexus_hilbert_source`/`source_id`）+ `rule`/`trigger` | Hilbert 渠道（DB 渠道或 env DefaultChannels）；当前无通知事件；**不写 Morse** | Hilbert MySQL `alert_incidents`/`alert_events`/`notification_deliveries` | 原生渠道发送（webhook/slack/feishu/dingtalk/wecom/telegram）；当前现场无任何通知事件 [现场观测] | 无原生宜搭；经独立 `alert-binding test-send` 可触发 Morse 建单 | Hilbert 原生调查（legacy 初查 + 结构化报告）；不覆盖 Morse | 见 §4.4；`swap_high` 代码默认 disabled 但现场 firing → DB 规则与 seed 不一致 |

### 4.4 重复覆盖、只入库、表单测试、静默/抑制范围

**重复覆盖（原生 Hilbert vs KPS/Alertmanager→Morse）** [代码结论 + 现场观测；实际同时触发频次未核实]

| 原生 Hilbert 规则（内置/seed） | 原生逻辑 | KPS 可能重叠规则 | 说明 |
| --- | --- | --- | --- |
| `device_offline`（critical，global） | `device_last_seen_seconds_ago > 90`（本地 gauge 仅 manager/bundled Prom） | `DeviceUnavailable`、`EnvMonitorUPSOffline`/`EnvMonitorNormalDeviceOffline`、`ServerNodeDown`、`KubeNodeNotReady`、`KubeNodeUnreachable`、`GenericServiceDown` | 同一设备可能产生不同来源/等级/身份的“离线”信号；RFC 规定不批量提升 `device_offline` 等级 |
| `cpu_high`、`mem_high`、`disk_high`、`disk_full_warning`（warning，阈值 90/85） | 基于 `device_id` 的 PromQL；`load1_high` 默认未启用 | `CPUHighUtilization`（critical 95）、`MemoryHighUtilization`、`DiskCapacityWarning/Critical/Disaster`、`NodeFilesystem*`、`NodeCPUHighUsage`、`NodeMemoryHighUtilization`、`NodeSystemSaturation` | 名称、阈值、等级、标签维度不同；都可能来自同一 KPS 指标 |
| `scrape_down`（warning，monitoring_pipeline） | `up == 0` | `TargetDown`、`KubeletInstanceUnreachable`、`KubeAPIInstanceUnreachable`、`KubeProxy/Scheduler/ControllerManagerInstanceUnreachable`、`KubeletDown` | 原生按 series 建 incident；`prom_ingest_fail` 的抑制在现行 key 下可能失效 |
| `prom_ingest_fail`（critical） | `increase(prom_write_total{result="fail"}[5m]) >= 5` | 无直接等价 KPS 规则（KPS 有 `PrometheusNotIngestingSamples` 等自监控） | 自监控来源仅在 manager/bundled Prom，云 Prom 无序列 |
| `fd_exhaustion`（critical，seed 默认 disabled） | filefd > 85% | `NodeFileDescriptorLimit`（warning >70 / critical >90） | 阈值/等级不同 |
| `swap_high`（warning，seed 默认 disabled，现场却 firing） | swap > 50% | 219 条中未见直接 swap 规则 | 现场 DB 规则与 seed 不一致 |

- **Kafka**：219 条 KPS 规则与当前原生规则中均无 Kafka 规则组/规则（[现场观测] + [代码结论]）。
- **只入库路径**：route #3（`level=~"4|5"`，flags 非 0）→ `nxmorse_send_to_database` → [推断] Morse `POST /api/v1/webhook/dingtalk/database/alerts`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:633-681`）→ `channel=dbonly`，只 upsert `alert_instances`，不外部发送/建单；当前 7 条含 level=4 的规则可能命中，活跃告警 1 条（`DiskCapacityWarning`）。route #5 本意覆盖 dev/test/pre/uat level=4 → database（`repeat_interval=1d`），但被 route #3 遮蔽 → 死分支。
- **表单测试（创建真实宜搭实例）**：`POST /api/v1/alert-bindings/{key}/test-send`（admin；[代码结论] `internal/manager/biz/alertbinding/test_send.go` 36-177、85-177；`internal/manager/biz/alertbinding/hilbert_forwarder.go` 104-181、262-306）→ 每次生成新 16 位 `fingerprint`、`startsAt=now`、`endsAt=0001-01-01T00:00:00Z`、`status=firing`、标题加 `[测试]` 前缀 → `POST {baseURL}/api/v1/webhook/dingtalk/yidaflow/instances/{key}`（忽略连接 `api_path/method`）；Morse pinned key **跳过 match 规则**（`nexus-morse/app/services/binding_runtime.py:25-71`），调用 `_upsert_instance` 写真实 `alert_instances`、claims 后调用宜搭 `StartInstance` **创建真实宜搭流程实例**（`nexus-morse/app/api/v1/endpoints/dingtalk.py:2178-2436`；`2026-12-29` 当前 Mongo 超时下该步会 500，不成功建单）。无速率限制/开关/幂等，且不检查 binding `enabled` 与 Morse 是否已同步当前 active version。预览 `POST /api/v1/alert-bindings/preview` 为 Morse 纯函数（不读写 Mongo、不调宜搭，`nexus-morse/app/api/v1/endpoints/bindings.py:1-6,31-82`）。**禁止用生产 test-send 做压测或验证去重**（RFC-014:17；PRD-013:104）。
- **静默与抑制范围**：
  - Alertmanager：当前 `silences=[]`、0 suppressed；12 条 inhibit 均为 `source level=a` → `target level=b` 且 `equal=[instance, alertname]`（0→1..5 5 条、1→2..5 4 条、2→3..5 3 条）。当前无任何 `alertname` 多 `level`、无活跃同 `alertname+instance` 不同 level 配对 → [合成] 无可命中源/目标；`equal` 含 `alertname` 也使其不能跨规则名抑制同实例其他告警。若未来出现多 level 规则才可能生效。
  - Alertmanager 分组：`group_by=["alertname"]`、`group_wait=10s`、`group_interval=1m`、根 `repeat_interval=12h`，route #4 `6h`、route #5（死）`1d`。同 alertname 可能因命中路由不同拆成多个 group（如 `DiskCapacityCritical`、`ServerNodeDown` 的 blackhole 各成 1+1）；API 不暴露 `groupKey`。
  - Hilbert 原生静默：`SilenceIncident` 写 incident `status=silenced`（`silenced_until` 被写成 `now` 而非请求 `endsAt`，[代码结论] `usecase.go` 177-236；`store/repo.go` 169-170）+ `alert_silences` 行；`matchSilence` 按 `ScopeType/DeviceID/Rule` 匹配，**`MatchersJSON` 不参与匹配**（`usecase.go` 1626-1663）；`DeviceID` 为空视为通配，global scope 规则被单条静默会波及同规则全部设备；过期后 incident 状态不自动回 `open`；无静默列表/取消 API；不同步 Alertmanager/Morse。
  - Hilbert 内置抑制：`BuiltinInhibitor` 查 legacy key `host:<id>:edge_offline` 与 `pipeline:prom_ingest_fail`（`inhibit.go` 43-59），与现行 pipeline 生成的 `pipeline:<rule>:<labels>`/global `device_offline` 不一致 → [代码结论] 很可能两条都不生效；现场 1796 次 `scrape_down` firing 无 `inhibited` 事件亦吻合。
  - Morse：无自身冷却/静默/重试；只按 `(alert_id, channel/binding, event)` 认领。`/robot/notify` 无 @ 自动推导（仅 query 参数）；当前无 route 引用。

### 4.5 路由审计（真值表、死分支、活动告警对账）

- **[现场观测]** 脱敏配置（`live-am-config-sanitized.json`，`16:27:16Z`；与 `am_sanitized.json` 路由树/抑制规则一致）：根路由 `receiver=nxmorse_send_to_blackhole`、`group_by=["alertname"]`、`group_wait=10s`、`group_interval=1m`、`repeat_interval=12h`、`continue=false`；7 条平铺子路由全部 `continue=false`；12 inhibit；1 template；0 silences；7 receiver；`global.resolve_timeout=1m`。完整脱敏配置见 [route-config-sanitized.yaml](2026-12-30-aiops-m0-route-config-sanitized.yaml)。

| route # (1-based) | 配置下标 | receiver | matchers（AND；缺标签按空串；`=~` 全锚定） | 覆盖 repeat | 189 行真值表首命中 [合成] | 288 行真值表首命中（0-based）[合成] | 可达性 |
| ---: | ---: | --- | --- | --- | ---: | ---: | --- |
| 1 | 0 | `nxmorse_send_to_blackhole` | `ci_mon_alert_enabled="0"`, `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 54 | `route_0`=72 | 可达 |
| 2 | 1 | `nxmorse_send_to_blackhole` | `ci_mon_enabled="0"`, `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 36 | `route_1`=48 | 可达 |
| 3 | 2 | `nxmorse_send_to_database` | `level=~"4\|5"` | 继承 12h | 24 | `route_2`=32 | 可达 |
| 4 | 3 | `nxmorse_send_to_yidaflow` | `ci_mon_alert_enabled="1"`, `ci_mon_enabled="1"`, `environment="prod"`, `level=~"0\|1\|2\|3"` | `6h` | 4 | `route_3`=4 | 可达 |
| 5 | 4 | `nxmorse_send_to_database` | `environment=~"dev\|test\|pre\|uat"`, `level="4"` | `1d` | **0** | `route_4`=0 | **死分支/不可达**（被 route #3 遮蔽） |
| 6 | 5 | `nxmorse_send_to_blackhole` | `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 44 | `route_5`=60 | 可达 |
| 7 | 6 | `nxmorse_send_to_blackhole` | （无 matcher，恒真兜底） | 继承 12h | 27 | `route_6`=72 | 可达 |
| root fallback | — | `nxmorse_send_to_blackhole` | （无 matcher） | 12h | 0 | 0 | 不可达（route #7 恒真） |

- **[合成]** [route-hit-set.csv](2026-12-30-aiops-m0-route-hit-set.csv)（189 行 = `level∈{none,0,1,2,3,4,5}` × `ci_mon_alert_enabled∈{0,1,missing}` × `ci_mon_enabled∈{0,1,missing}` × `environment_class∈{prod,dev_test_pre_uat,missing}`）；receiver 分布 blackhole 161 / database 24 / yidaflow 4；`reachable` 全 yes（死分支在 9 行 `level=4` 非 prod 行 `note` 标注被遮蔽）。`dev/test/pre/uat` 四值等价性在 63 个组合上逐一验证。与 Track 4 `live-summary.json` 288 行重叠的 189 行 0 mismatch。
- **关键路由语义** [合成]：
  1. `level` 缺失/未知 → route #7 → blackhole（无视全部 ci/env；189 行中 27、288 行中 72）。
  2. `level∈0–5` 且 `ci_mon_alert_enabled="0"` → route #1 → blackhole（54/72）。
  3. 否则 `ci_mon_enabled="0"` → route #2 → blackhole（36/48）。
  4. 否则 `level∈{4,5}` → route #3 → database（24/32；与 env 及另一 flag 无关；route #5 永不命中）。
  5. 否则 `level∈{0,1,2,3}`：仅当两 flag 均 `1` 且 `environment="prod"` → route #4 yidaflow（4/4）；其余 → route #6 → blackhole（44/60）。
- **死分支与未用 receiver** [现场观测]：route #5 被 route #3 完全覆盖，其 `repeat_interval=1d` 无效；根 receiver 因 route #7 恒真不可达；`dingtalk_webhook`、`dingtalk_webhook_mention_all`、`dingtalk_webhook_mention_users`、`email` 4 个 receiver 无任何 route/根引用，可达性 0。`nxmorse_send_to_database` 仍经 route #3 可达。
- **静态规则标签直接跑路由** [合成]：159 条无 level → route #7 blackhole；53 条 level 0/2/3 → route #6 blackhole（0-based route_5）；7 条 level 4 → route #3 database；route #1/#2/#4 命中 0。加入运行时标签可能性：level 缺失恒 blackhole；level 0/2/3 可能 blackhole 或 yidaflow（仅 prod+1/1）；level 4 可能 blackhole（flag 0）或 database。**结论：路由必须基于最终 Alertmanager 标签，且接入身份必须用完整标签集。**

**活动告警对账（48 条，`16:27:16Z`）** [现场观测]

| 维度 | 实际 = 模拟 = group receiver | 明细 |
| --- | --- | --- |
| receiver | yidaflow 24（8 组）、blackhole 23（17 组）、database 1（1 组） | 48/48 match，每告警 receiver 数=1 |
| severity | disaster 24（yidaflow 19 / blackhole 5）；critical 9（yidaflow 5 / blackhole 4）；warning 14（blackhole 13 / database 1）；none 1（blackhole 1） | info/important 无活跃 |
| level | `0` 24（yidaflow 19 / blackhole 5）；`2` 7（yidaflow 5 / blackhole 2）；`4` 1（database 1）；无 level 16（全 blackhole） | — |
| environment_class | prod 27（yidaflow 24 / blackhole 2 / database 1）；dev/test/pre/uat 3（全 blackhole）；missing 18（全 blackhole） | test 2、dev 1 |
| flags（alert_enabled/mon_enabled） | 1/1 28（yidaflow 24 / blackhole 3 / database 1）；0/1 2（blackhole，route #1）；missing/missing 18（全 blackhole：16 无 level + 2 远程写 level-bearing） | — |
| 命中路由 | #1: 2；#3: 1；#4: 24；#6: 5（2 远程写无 flags + 3 非 prod level 0）；#7: 16 | — |
| group 大小 | 1 条×17、2×3、3×2、4×2、5×1、6×1；最大组 `RedisInstanceDown`→yidaflow 6 条 | 26 组 |
| 标签存在性 | `level` 32；`ci_*` 块 30；`prometheus` 外部标签 47；`cluster` 0；`cluster_id` 1；`nexus_hilbert_source` 1 | 47 条有 `prometheus`，唯一缺失者为外部 `NexusHilbertCMDBQualityCriticalFindings` |

- 逐行 48 条（不含 PII，26 种组合）见 [active-alert-routes.csv](2026-12-30-aiops-m0-active-alert-routes.csv)；与 Prometheus 活动告警的差异：Prometheus 51 条（48 firing + 3 pending）；47 条 KPS firing 到达 Alertmanager，缺 `SystemLoadHigh`；Alertmanager 多出 1 条 `nexus-hilbert-prometheus` 的 `NexusHilbertCMDBQualityCriticalFindings`（warning、无 level、命中 route #7 blackhole）；3 条 pending（`KubeContainerWaiting`×2、`OracleInstanceDown`×1）未到 Alertmanager（符合预期）。
- **投递层** [现场观测]：路由 48/48 一致不代表送达。Alertmanager 日志 20m 内 60 次失败 dispatch：yidaflow 40（`DiskCapacityDisaster` 3 条、`DiskCapacityCritical` 5 条）、database 20（`DiskCapacityWarning` 2 条）、blackhole 0；180 行均含 `unexpected status code 500`、`timed out`，Morse 响应体含 Mongo `socketTimeoutMS/connectTimeoutMS 20000ms`、`Timeout: 5.0s`；[代码结论] 与 `server_selection_timeout_ms=5000` 吻合。`/metrics` 累计 webhook 通知 4693、失败 3826（81.5%），不按 receiver 拆分；24h 指标 notifications 3561.6、failed 3494.6（98.1%），请求 28119.9、failed 28055.9（99.8%），p95 9.75s（`16:32:02Z`）。`blackhole` 无错误日志不等于成功，且无 success 计数/`<secret>` URL → [未核实] 是否真正送达 Morse。
- **控制信号行为** [现场观测 + 代码结论]：`Watchdog`（severity=none，expr=`vector(1)`，duration=0s）当前 firing 1，无 level/ci/env，命中 route #7 → `nxmorse_send_to_blackhole`，按 Morse 代码只记 INFO 日志、不落库不发送；`InfoInhibitor`（none，duration=0s）当前 `health=ok`、`state=inactive`、无实例。按接入设计/HLD：Watchdog 持续触发是预期心跳，需按实际重复间隔 + 宽限期检查缺失，异常/超时进入控制健康缺口，不生成业务故障；InfoInhibitor 仅记录上游抑制条件，不在 Hilbert 重复抑制；两者及未知 `none` 均不应产生业务实例、P 级、通知、工作流、调查或工单。当前既无独立控制入口/表，也无控制健康指标，且 blackhole 是否送达未证明 → 控制链路基线为 [缺口]。

### 4.6 原生 Hilbert 链路归属与副作用（代码结论）

**求值与身份**：
- 唯一求值器 `PipelineEvaluator`（[`pipeline.go`](../../../internal/manager/biz/alert/pipeline.go) 105-139；`cmd/nexus-hilbert/workers.go` 97-118）；启动立即求值一次后按 ticker（`NEXUS_HILBERT_ALERT_EVAL_INTERVAL` 默认 **5m**，`internal/pkg/config/config.go` 363-370、811；现场未设置）。每 tick 串行：设备新鲜度 gauge → Prom metric_raw/anomaly/forecast/burn_rate/trace_* → log_*；查询失败仅 warn 并跳过该规则（metric_raw 失败不更新 snapshot、不误判恢复；`metric_burn_rate` 任一窗口查询失败会 `SystemResolveIncident`，为代码风险；anomaly/forecast 无自动恢复）。
- 身份：`dedupe_key` 由各求值器传入 `pipeline:<ruleKey>:<labelSetKey>`（metric_raw 等，`pipeline.go` 347、497-533）；`labelSetKey` 排序并排除 `__name__`/`nexus_hilbert_source`/`source_id`；`alert_incidents.dedupe_key` 191 上限，超长用 `sha256:` 归一（`store/field_limits.go` 22-28）。无来源/轮次/水位模型，`RuleSourcePrometheus="prometheus_external"` 仅定义未使用（`model/alert/model.go` 53）。
- 生命周期：`RecordFiring`（[`usecase.go`](../../../internal/manager/biz/alert/usecase.go) 358-522）→ 新建（`open`，`event_count=1`）/ 重复 bump（`event_count+1`，状态不变，不改 severity/title/labels）/ resolved 后 reopen（清 `silenced_until/resolved_at/resolved_by`，不清 ack/last_notified，写 `reopened` 事件）；`SystemResolveIncident`（1304-1339）仅在序列消失时自动 resolve，不发恢复通知；`event_count` 是采样计数（5m tick 下持续告警约 288 次/天）。
- HA：无 leader election/锁/租约；多副本会各自求值、重复 bump/写事件、并发通知（cooldown 非原子）、重复重试；`firingSnapshot` 进程内，重启后不会自动 resolve 重启前已恢复的告警。现场 1 副本 + `Recreate` → 发版短暂停机。
- 现场基线 [现场观测]：进程 `03:00:40Z` 启动，`16:31:29Z` 采样 1630 次 metric_raw、0 error → 推断约 10 条启用 `metric_raw` 规则（163 ticks×10）；`alert_events_total` firing 2229（`scrape_down` 1796、`disk_full_warning` 234、`disk_high` 111、`swap_high` 82、`mem_high` 6）、reopened 11、resolved 12；24h 增量 3716.6（firing 3683.6、reopened 19.0、resolved 14.0）。无任何 notification_sent/failed/repeat_suppressed/acknowledged/silenced/inhibited 事件；HTTP `GET /alerts/incidents` 1349 2xx + 58 4xx，detail/events/investigation 各 5 次 2xx，无 POST 写路由计数；DB pool open 3–4 / max 50，wait 0。
- `swap_high` 代码 seed 默认 `enabled=false`，现场却 firing → DB `alert_rules` 与 seed 不一致（`UpsertBuiltinRule` 不覆盖已有行）；实际规则/渠道/DB 行 `[缺口]`。

**通知门禁与副作用**（`MaybeNotify` `usecase.go` 1358-1505；求值器在 `RecordFiring` 返回后调用 `pipeline.go` 381-388、466）：
1. 空值守卫；2. 静默（`res.Silenced` 直接 return，不写事件）；3. 冷却（默认 10m；未过写 `repeat_suppressed`）；4. 规则 dampening（`notify_window_seconds`/`notify_min_fires`，按 rule 全 incident firing 事件计数；查询失败 fail-open）；5. 内置抑制（`BuiltinInhibitor`，见 §4.4，很可能不生效）；6. 渠道解析（`DBChannelResolver` [`router.go`](../../../internal/manager/biz/alert/router.go) 31-193：规则 pin 优先，其次 enabled 渠道的 `match_severity_min`/`match_scope_types`，无匹配回退 `DefaultChannels` 合成名；severityRank 仅三级且 unknown=0）；7. 逐渠道发送（持久渠道先写 `notification_deliveries`，`channelHasDestination` 无 endpoint/url 则跳过；失败写 `notification_failed`；任一成功即 `MarkNotified`）；8. 无渠道时静默 return（无事件/日志）。
- 职责边界：镜像必须不调用 `MaybeNotify`、不产生投递/重试、不建单、不触发 `trigger.alert_fired`（`ingest` 设计:7；RFC-014:14）。
- 工作流：`RecordFiring` 在 `isNew` 时调用 `investigator.InvestigateAsync`（491-493），在 `isNew || isReopen` 时调用 `workflowDispatcher.OnAlertFired`（502-513）——**均发生在 `MaybeNotify` 之前**，不受静默/冷却/抑制影响。`Dispatcher`（[`dispatcher.go`](../../../internal/manager/biz/flow/dispatcher.go) 38-112）非阻塞 `go dispatch`，匹配 `trigger.alert_fired` 的 `rule` 子串 + `min_severity`（map 仅 `info/warning/error/critical`，未知=0 → `important/disaster` 被 `min_severity>=warning` 过滤）；工作流 `notify` 节点直接发送、不写 delivery/event；`http`/tool 节点可产生真实外部/写副作用。DB `flows`/`flow_runs`（另 `flow_run_nodes`）状态 `[缺口]`。
- 调查：两条并行自动链（“双调查装配”）：legacy `aiops/investigator`（任何新建 incident 入队，无 severity 门槛，固定 3 worker/100 队列，满则丢；写 `ai_initial_diagnosis` 事件，不经 `alert_events_total`）与结构化 `alert/investigator`（`INVESTIGATOR_ENABLED=true` 且 runtime 可用；`MinSeverity` 默认 `warning`，`severityRank` 未知按 warning(2)，`critical=4`；`MaxConcurrent=5`；`investigation_reports.incident_id` 唯一；worker OwnerUserID=0 为系统所有 → 非 admin 不能读原始证据，仅 admin 可读；`WorkerTimeout=5m`、Summarizer 30s；`ForceEnqueue` 硬删旧报告并可停旧 worker；`POST investigation` 无角色检查、无审计）。
- 启动补查：`BackfillInvestigations` 仅结构化装配时异步执行；窗口 24h、limit 100、`ORDER BY first_fired_at DESC`，**SQL 无 source/status/severity 预过滤**（仅 Go 层跳过 resolved），会先占名额挤出原生候选（计划 1.2 要求修复）；`FailOrphaned` 启动把 pending/running 标 failed，不进补查、不自动重试。
- 重试：`RetryWorker`（[`retry.go`](../../../internal/manager/biz/alert/retry.go) 47-52、117-201）`MaxAttempts=5`、`BackoffPerAttempt=1m`、每 tick 最多 200 行；当前 tick 取自 evaluator interval = 5m（非默认 30s）；最多 4 次重试（合计 5 次）；incident 已 resolved → 把 delivery 标 success 不发；channel 禁用 → 烧完预算标 failed；重试按**渠道名**走环境 Router（UI-only 渠道会报 not configured）；不复查 silence/inhibition/dampening/cooldown；无来源判断；不触发调查/工作流。
- 手动动作（[`server/alert/http.go`](../../../internal/manager/server/alert/http.go)）：`ack`/`resolve`/`silence` 均无前置状态校验、无角色检查（viewer 可调）、写审计（note/reason 原文）；不发送通知、不触发工作流/调查、不同步 Morse/Alertmanager；`silence` 建 `alert_silences` 行且 `silenced_until=now` 缺陷；无静默取消/列表 API；`POST investigation` 任意登录用户可调、无审计、硬删旧报告；`TestChannel` 仅 admin、绕过 `NOTIFY_ENABLED` 真实外发、无审计；规则/渠道 CRUD admin + 审计。审计仅 handler 显式 `SetAuditEvent`，失败路径/读接口/证据读取不审计。
- 读路径污染面：[代码结论] 若镜像写入 `alert_incidents`，以下均无 `source_type` 过滤：列表/总数（`service.go` 241-303；repo `store/repo.go` 26-87）、徽标/Dashboard、详情/事件、调查/证据/`ForceEnqueue`、启动补查、`RelatedToIncident` ±5m、定时报表 facts（直接 SQL `GROUP BY severity`，三级 rank）、外部 MCP、AIOps 工具（`query_incidents` 仅三级枚举；`get_incident_detail`；`correlate_incident`；`get_host_summary`）、`@` 提及搜索、`related_incident_id` 校验、`alert_events_total{severity,rule}` 指标（高基数 + 自观测规则可能被镜像触发）。`Incident` DTO 不返回 `source_type`，`alert_incidents` 无 `source_type` 索引；`query` 搜索在 service 被忽略。
- 原生通知渠道现状 [现场观测 + 代码结论]：ConfigMap 无任何 `NEXUS_HILBERT_NOTIFY_*`；代码默认 `Notification.Enabled=true`、`DefaultChannels=[]`、env webhook/slack/feishu/dingtalk 全 disabled，`SeedChannelsFromConfig` 仅在 enabled 或 URL 非空时 upsert → env 渠道为 0；DB `notification_channels` 是否有行 [缺口]；因此现场 0 通知事件与“无可用渠道”一致，但不能证明。env-seeded secret 在 `encodeChannelConfig` 只写 `secret_set` 不写明文，UI 创建渠道明文存 `config_json`（`service.go` 867-884）。`match_severity_min`/`match_scope_types` 无 API/UI 写入入口。

### 4.7 nexus-morse 链路归属与副作用（代码结论 + Track 3）

**端点与 receiver 映射**（`nexus-morse/app/api/v1/router.py:1-33`；`app/api/v1/endpoints/dingtalk.py`）：
- `/api/v1/webhook/dingtalk/blackhole`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:182-185`，`write`）：仅 INFO 日志、HTTP 200，不落库/不发送。
- `/api/v1/webhook/dingtalk/database/alerts`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:633-681`，`write`；GET 查询 `200-294`，`stats` `nexus-morse/app/api/v1/endpoints/dingtalk.py:397-631`，`read`）：POST 只入库 `channel=dbonly`，返回 `count=len(alerts)`（载荷条数，非新增/成功）；GET 按 `created_at` 时间窗查询。
- `/api/v1/webhook/dingtalk/yidaflow/instances`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:2236-2436, 2426`，`write`；单 key 路由 `2434-2436`）：binding 模式 firing 建/更新宜搭并入库；resolved 按历史 fired binding 更新；未匹配 binding 的 firing 在 `record_delivery` 前 `continue`（不落库、返回 201 `data=[]`）；`use_bindings=false` 回退 legacy `fields_mapping.json` 路径。
- `/api/v1/webhook/dingtalk/yidaflow/alerts/sync`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:1442-1727`，`write`）：破坏性对账，默认 `sync_strategy=yida_first, dry_run=false` 会真删数据；后续演练必须 `dry_run=true`。
- `/api/v1/webhook/dingtalk/robot/notify`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:2738-2867`，`write`）：唯一钉钉群机器人发送端点，@ 对象仅来自 query（`at_all/at_mobiles/at_user_ids`），不读告警 labels/owner；当前无 route 引用。
- `/api/v1/webhook/dingtalk/yida/instances`（`nexus-morse/app/api/v1/endpoints/yida.py:47-391`，`write`）：通用宜搭写入，写独立 `alert_yida_generic_alerts`（不写 `alert_instances`）；`/yida/bindings/preview`（`nexus-morse/app/api/v1/endpoints/bindings.py:31-82`，`read`）纯函数；`/yida/bindings/status`（`nexus-morse/app/api/v1/endpoints/bindings.py:116-123`）返回 `source=seed|lkg|synced` 等（需 `read` scope，未调用）。
- 不存在 `dingtalk_webhook*` 或邮件端点；Morse 全仓库无 SMTP 代码。

**receiver → Morse 路径映射** [推断，URL 被 AM 掩码，`[未核实]`]：

| AM receiver | 推测 Morse 路径 | Morse 行为 | 活跃命中 |
| --- | --- | --- | ---: |
| `nxmorse_send_to_yidaflow` | `POST /api/v1/webhook/dingtalk/yidaflow/instances` | 入库 + 建/更新宜搭 | 24 |
| `nxmorse_send_to_database` | `POST /api/v1/webhook/dingtalk/database/alerts` | 只入库 | 1 |
| `nxmorse_send_to_blackhole` | `POST /api/v1/webhook/dingtalk/blackhole` | 仅日志 | 23 |
| `dingtalk_webhook` / `..._mention_all` / `..._mention_users` | 无对应端点 | 未引用，无行为 | 0 |
| `email` | 无 | AM 自身 email 集成；Morse 不参与 | 0 |

**存储模型与时间精度**（`nexus-morse/app/services/alert_instance.py`、`alert_writer.py`）：
- 集合 `alertmanagerdb.alert_instances`；`alert_id = uuid5(NAMESPACE_DNS, (fingerprint or "") + (raw startsAt or ""))`（无分隔符，原始字符串；`nexus-morse/app/services/alert_instance.py:77-88`；`nexus-morse/app/utils/handle.py:6-8`）；`_id` 为 Mongo ObjectId，不参与定位。
- 关键字段：`alert_id, fingerprint, push_id, group_key, sources, status, starts_at, ends_at, duration_seconds, alertname, mon_type, alert, alertmanager, events, notifications, delivery_claims, notify_summary, notify_data, incidents, created_at, updated_at`（`nexus-morse/app/services/alert_instance.py:128-206`）。
- 同行更新：`_upsert_instance` `$setOnInsert` 固定 `alert`（首次完整原件）与 `alertmanager`（首写信封 10 字段）；`$set` resolved 覆盖 `status, ends_at, duration_seconds, updated_at`，firing 只更新 `updated_at`；`$addToSet sources`；每次 `$push events`（`$slice:-50`）；`truncatedAlerts>0` 时每个 alert 额外追加 `truncated` 事件。
- 认领：`delivery_claims.<channel>.<event>`（`dbonly.fired/resolved`；`yida_flow.<binding_key>.fired/resolved`，`default` 同时要求/写旧键 `yida_flow.<event>`）；claim 先于投递，失败/超时/跳过不回收；`notifications[]` 仅成功认领并尝试的记录（`$slice:-100`）；`notify_summary.success_count/failed_count` 只计非 skipped（`unknown` 计 failed）；`last_*` 跨渠道覆盖写。
- 时间：所有 DB 时间字段为 BSON Date（UTC，毫秒精度，微秒截断）；原始 ISO 字符串保留在 `alert.startsAt/endsAt`；`endsAt` 哨兵 `0001-01-01T00:00:00Z` 或空 → null；`duration_seconds=int((ends_at-starts_at).total_seconds())` 截断取整、不校验负数。同一瞬间不同 `startsAt` 字符串（如 `...00Z` 与 `...00.000Z`）或不同时区表示 → 不同 `alert_id` → 两行；缺 `fingerprint` 时 `alert_id=uuid5("" + startsAt)`，同 `startsAt` 不同告警可能碰撞。现场 BSON 实际精度/重复行/索引 `[缺口]`。
- 索引：`idx_alert_id` 声明为**部分唯一**（`partialFilterExpression: {alert_id: {$exists: true}}`），是否已换回普通唯一 [缺口]；另有 `idx_created_at`、`idx_current_alerts`（partial firing）、`idx_starts_at`、severity/env/alertname 组合索引等；**无 TTL/retention**。`ensure_indexes()` 在守护线程执行，失败不阻塞 `/healthy`。代码注释记录的迁移窗口风险：旧唯一索引 `idx_fingerprint_startsat` 尚未退役时，同一并发首写可能同时违反旧索引与部分 `idx_alert_id`，若服务端报旧索引则可能返回 500（`nexus-morse/app/services/alert_writer.py:74-92`）；重排前存量两批旧文档（约 816 条 + 第二批）缺少 `alert_id`，建索引失败只在守护线程记日志（`nexus-morse/app/database/indexes.py:65-86`）。M1 影子/M2 正式写入前须只读核对 `getIndexes()`、旧索引退役和重排完成证据。
- 恢复：`database/alerts` 同一行更新 `status=resolved`、`ends_at`、`duration_seconds`，认领 `dbonly.resolved`；resolved 先到会建 `status=resolved` 文档，后续 firing 不覆盖状态；`yidaflow` 恢复到历史 firing 成功 binding 集合（不重新 match），有 `process_instance_id` 则 `update_form_data`，无则记 `skipped`，无历史/兜底 entries 则在 `record_delivery` 前 `continue`（不落库）；resolved 不新建、不删除、不关闭/终止宜搭流程；`blackhole` 仅日志。所有 receiver `send_resolved=true`。

**发送、去重与恢复要点**：
- 去重粒度 `(alert_id, channel/binding, event)`；同事件重投仍 upsert（`updated_at`/`events` 变化）但 claim 挡住再次投递；无冷却/限流/定时重复（频率由 AM `group_wait/group_interval/repeat_interval` 决定）；失败不重试。
- 批量无事务：单条失败不影响其他（除非异常中断循环）；500 时 AM 可重试整批，已处理项 claim 挡住投递但会再 upsert/追加 events。
- `count`/`data[]` 语义见上；`notify_summary.failed_count` 含 unknown；`skipped` 不计 channels/计数但写 `last_status=skipped`。
- 宜搭：Hilbert 是 binding 配置权威；Morse 用 AK/SK 换 15m 机器 JWT 轮询 `GET /api/v1/alert-bindings/sync`（`ETag`/304，整份校验后写 LKG `alert_form_bindings_cache` 并原子切换；`initialized=false` 保持 seed；`sync_enabled/use_bindings` 默认 true，来自镜像内 `conf/config.yaml`）；seed 来自 `conf/fields_mapping.json`（仍用 `labels.cmdb_*`，现场活跃告警为 `ci_*`，0 个 `cmdb_*`）；多 binding 为 fan-out（按 `priority DESC, key ASC` 排序，不是只选最高）；`events.fired/resolved.action` 主要做字段过滤，运行时由 `alert.status` 决定建单/更新；firing 建单成功后抓详情刷新快照，失败回退最小快照 `{process_instance_id, instance_status:"RUNNING", data}`；resolved 更新时若详情抓取失败则不覆盖旧 `notify_data`（保留旧快照，避免把已恢复实例写回 RUNNING）；`default` 额外双写旧键并镜像 `notify_data.yida_flow`。
- **只由程序写入的记录**：`sources` 只记端点（`dbonly`/`yidaflow`），不是调用方来源；`alertmanager.receiver` 来自请求体、可伪造；无 `origin_id`/调用方身份/程序写入标记；旧迁移文档（`alertmanager:null` 等）有助区分但不能证明；直接写 Mongo 不可见。故 RFC-014 §6.4 的“仅程序写入只在外部视图可见”不能靠 Morse 字段准确识别，M2 只能按字段证据匹配并保留外部记录/候选；未来需写入程序显式提供来源标识、幂等键和恢复契约（另评审）。
- 认证/健康：API Key `read`/`write` 独立 scope（`api_auth.py`、`api_keys.py`）；`/api/v1/healthy`、`/ping`、`/version`、`/metrics` 无认证；`/healthy` 不检查 Mongo/宜搭/绑定同步；`/metrics` 非 Prometheus 格式且无认证返回最近 30 天原始文档（含完整 labels/annotations，PII 暴露面）；无请求大小/批大小/限流/审计中间件；`/api/v1/version` 返回 `2.0.5`。
- 现场部署 [现场观测]：Morse 1/1，`RollingUpdate maxUnavailable=0/maxSurge=1`，imagePullPolicy Always，requests 100m/256Mi、limits 500m/512Mi，日志/tmp 为 emptyDir，无 PVC；envFrom Secret `nexus-morse`；Mongo 单例客户端 `serverSelectionTimeoutMS=5000`、未显式设 pool（pymongo 默认 100）；Pod 启动 `15:20:22Z–15:20:24Z`。Track 2 观测：14h 窗口 1020 次 ingress yidaflow 500、603 次 database 500、1 次 Hilbert probe database 500；`binding_sync` 1 次 LKG 加载失败 + 20 次保存失败（Mongo 超时），无 fetch/reject 日志。现场 binding 状态/版本 `[缺口]`。

### 4.8 两系统关系

- **Hilbert 联邦只读**：通用 `external_alert` 连接（`federation_connections`，kind=`external_alert`，默认 7 天/50 条/最大 500；`biz/federation/usecase.go` 323-380、382-410）查 Morse 原始记录；列表缓存 15s、统计 60s（6 分面、每面 6s、4 并发）、`my` 不缓存；CI 映射每 mapping 只取第一页（最多 500）再截 100；时间窗/排序按 Morse `created_at`（入库时间，UTC 日边界），不是 `alert.startsAt`；默认展示列把 `created_at` 标为“触发/Fired”与语义不符；severity 仅 3 分桶；`我的告警` 仅为 IAM 身份便利过滤（`email/phone/username`，无 `dingtalk_userid`），非授权边界；连接可配 POST 且 `api_path` 任意（误配可能打到写路由）；调用者可选 `connection_id`；无 `/alerts/episodes/{id}/external-records`、无 match_state/coverage。
- **告警绑定同步**：Hilbert 配置权威（草稿/发布不可变版本/回滚，ETag=revision）→ Morse 单向拉取；`GET /api/v1/alert-bindings/sync` 仅接受 `Kind=api` 且 `alert-bindings:read` 机器 JWT（任何用户 JWT 含 admin 均 403）；管理路由 admin；Morse 不回写 Hilbert。预览（纯函数）与测试发送（真实写）不同；测试发送说明见 §4.4。
- **外部视图语义**：Hilbert 页面“系统告警/外部告警”两个 tab；外部视图只读，不写 Morse；Morse 原始文档默认返回全部 JSON（含 `notifications`/`notify_data`/labels/annotations 可能含 PII/负责人），无字段白名单；无专用精确关联/候选端点；`received alert ≠ 发送成功/建单成功`（发送结果需看 `notifications[]`/`notify_data`）；程序直写记录保留在外部视图（不能自动进入实时故障统计）；Hilbert 的 `test-send` 与 binding 配置写入是独立于查询只读的写/副作用路径；联邦列表当前不可用（19 次 `/federation/alerts` 5xx、105 次上游 error；Morse 因 Mongo 超时返回 500）。
- **重复覆盖与状态权威**：两链路当前无法跨系统去重；原生与 KPS 在主机/节点/服务离线、CPU/内存/磁盘、scrape 等存在潜在同源重复，但各自记账、各自通知；M2 计划外部记录只读关联，不补建实例；原生通知/冷却/抑制和工作流保持原行为；镜像不得重复发送/建单/触发原生工作流。

## 5. 0.2 回放样本与预期结果

### 5.1 样本设计、覆盖断言与产物

> **合成声明** [合成]：以下回放标签、时间、`fingerprint`、注解、URL、业务影响证据均为**合成样本**，不是现场活动告警标签值。未复制现场告警的实例、主机名、内网地址、负责人、联系方式或个人账号标识；仅规则名/组名/静态规则标签来自规则定义快照。样本 `fingerprint` 为 `sha256("aiops-m0-replay-v1:" + sample_id + ":" + nonce)[:16]`，不声称与 Prometheus 算法一致。禁止把样本中的合成 token/来源标识当真实凭据，禁止将回放记录回写生产。

- 产物：[replay-rule-matrix.json](2026-12-30-aiops-m0-replay-rule-matrix.json)（规则级矩阵，36 组 firing + 36 组 resolved 纯 v4 批次，各覆盖 219 条）、[replay-cases.json](2026-12-30-aiops-m0-replay-cases.json)（24 个场景、108 条断言）、[replay-cases.md](2026-12-30-aiops-m0-replay-cases.md)（说明与索引）。类型：`aiops-m0-replay-rule-matrix/v1`、`aiops-m0-replay-cases/v1`；规则矩阵生成 `2026-12-29T16:54:45Z`、场景生成 `2026-12-29T16:57:05Z`，并于 `2026-12-29T17:32:48Z` 复核修订（a1–a4 M4 预期与断言、PRD-013 §4.1 覆盖矩阵）。
- 输入：主快照 `prom_rules.json`（`16:24:05Z`，sha256 `d36d01b0…ba4`）与确认快照 `live-rules.json`（`16:26:53Z`，sha256 `5da30dcc…b2b`），二者 219 条规则定义完全一致；路由树来自 `am_sanitized.json`（sha256 `3e923a2e…8b`）并在 `16:27:16Z` 复核；真值表来自 `live-summary.json`（sha256 `1dc86669…726`）。
- 规则级矩阵：每条规则 `r001..r219` 按 36 个组顺序编号；`firing_v4_alert`/`resolved_v4_alert` 与批次内对象逐字段一致；`contract_class` business 217 → `business_signal`，control 2 → `control_signal`；`info` 默认 detail 为 `business_info_context_default`；Watchdog/InfoInhibitor 各有控制 detail；`fingerprint` 219 个唯一 16-hex。
- 场景级：24 个场景覆盖 a–p 全部必需字母（a=4、b=2、f=3、j=3，其余各 1）；含 64 个 v4 请求 / 75 条 alert（61 个 `inputs` 请求 + 3 个 `preconditions` 请求；72 + 3 条 alert；回放按 `preconditions → inputs` 顺序）；`priority_expectations.applicable=true` 与 `m4_investigation.applicable=true` 各有 **7 个**（a1–a4、b1、b2、m），其中 a1/a2/a4 自动事件调查 1 次、a3 为 0 次（持续 10 分钟 < 15 分钟，未启动即取消），逐条自动调查均为 0 次；其余场景显式标 `applicable=false` 并附说明。
- 校验：使用内部只读校验脚本（不随仓库发布）复核，断言全部通过：JSON 可解析；36 组/219 规则/217+2/60+159/severity/category/signal 分布一致；36 firing + 36 resolved 批次各 219 条；219 唯一 16-hex fingerprint；路由路径/接收器与现场真值表 0 mismatch；24 场景 a–p 全覆盖、108 条断言、64 请求/75 alert 信封（含 61 `inputs` + 3 `preconditions`）与累计计数一致；k 精确计数；o 聚合 1 created + 4 duplicate；m 累计 9 项且 M0–M5 阶段期望齐全；p 混合状态信封通过；a1–a4 M4 预期与优先级/持续时长一致；PRD-013 §4.1 覆盖矩阵 14 行及缺口已列出。PII/凭据模式扫描 0 命中；与现场活动告警/分组标签值的精确重叠检查仅剩规则名/通用组件/路由必备词；两仓库代码未新增/修改文件。

**规则矩阵覆盖断言** [合成]

| 指标 | 断言值 | 说明 |
| --- | ---: | --- |
| 规则组 / 规则数 | 36 / 219 | 与 HLD/Snapshot 一致 |
| 业务 / 控制 | 217 / 2 | business=`disaster/critical/important/warning/info`；control=`none` |
| 带 level / 无 level | 60 / 159 | level `0`×20、`2`×31、`3`×2、`4`×7；无 `1`/`5` |
| severity 分布 | disaster 20、critical 72、important 2、warning 116、info 7、none 2 | 与现场一致 |
| 扩展五标签齐全 | 60 | category 23/7/11/19；signal 33/3/19/5 |
| 去重名称 / 跨等级名称 | 192 / 14 | — |
| 同名+同 severity+同 level 重复组 | 11（24 条） | 7 组 Linux/Windows 静态标签完全相同 |
| firing 批次 / resolved 批次 | 36 / 36（各 219 条） | 纯 v4 信封，可直接 POST 隔离环境 |
| 预期路由（现行 live 树） | blackhole **187**、yidaflow **27**、database **5** | 用 288 行真值表复算 0 mismatch |
| 预期路由路径（0-based） | `route_0` 5、`route_1` 5、`route_2` 5、`route_3` 27、`route_5` 18、`route_6` 159、`route_4` 0 | 无 level 159 条全部 `route_6`；`route_4` 为死分支 |
| 合成标签选择 | 无 level 159 条循环覆盖 prod_1_1/test_1_1/prod_flag0/no_ci；level 0/2/3 按 12 周期覆盖 route_0/1/3/5；level 4 的 7 条显式覆盖 prod/test/flag0/mon_disabled/no_ci/uat | 覆盖所有可达分支；不代表现场真实最终标签 |

**场景覆盖断言** [合成]：24 场景 ≥16；a–p 全覆盖；每个 case 含 `id/title/category/description/design_refs[]/inputs[]/hilbert_expected/assertions[]`，可选 `preconditions/non_v4_events/synthetic_observations/morse_expected`；`design_refs` 仅指向 5 份设计文档；断言合计 108；64 个 v4 请求（61 `inputs` + 3 `preconditions`）全部通过信封/字段/状态/16-hex fingerprint 校验；除并发场景 o 外 `preconditions + per_step` 之和 = `cumulative_counts`；k 精确计数匹配；o 聚合 1 created + 4 duplicate；m 累计 9 项；p 混合状态信封通过。

### 5.2 时间精度、指纹、同行更新与多条记录（代码结论 vs 未核实）

| 主题 | Hilbert（设计契约） | Morse（[代码结论]） | 回放对账要点 |
| --- | --- | --- | --- |
| `startsAt` 等价 | `episode_key = H(signal_key, utc_seconds, utc_nanoseconds)`；时区表达归一同一瞬间；纳秒不同属不同瞬间（RFC §2.1） | `alert_id` 用**原始字符串**；`parse_alert_time` 归一到 UTC BSON Date（毫秒精度，微秒截断）；`2026-12-29T08:00:00Z` 与 `10:00:00+02:00` 解析同瞬间但 `alert_id` 不同（`nexus-morse/app/services/alert_instance.py:77-105`；`morse-shapes.json`） | case-o：Hilbert 1 个 episode（created=1, duplicate=4）；Morse 2 行，同一瞬间可能 2 次建单。M1/M2 外部关联必须比对解析后的精确时间 + 完整标签摘要，不能直接用 `alert_id` 或 BSON 毫秒列 |
| `endsAt` | resolved 有效 `endsAt` 为结束时间；无有效结束时间标“估算”；firing 的 `endsAt` 不当恢复依据 | `0001-01-01T00:00:00Z` 哨兵/空 → null；`duration_seconds=int((ends_at-starts_at).total_seconds())` 截断取整、不校验负数；仅 resolved 写覆盖 `status/ends_at/duration_seconds` | 样本 firing 用哨兵、resolved 用合成有效 `endsAt`；case-f1/f2/f3 体现不要从 firing 的 `endsAt` 推断恢复 |
| `fingerprint` | 用于交叉核验与联邦查询索引，不能单独跨源去重；身份由完整原始标签摘要 + scope 计算 | 原样存储；为空时 `alert_id=uuid5("" + startsAt)`，同 `startsAt` 不同告警可能碰撞合并；现场是否缺 fingerprint 未核实 | 样本 fingerprint 为合成 16-hex（公式见上），不声称匹配 Prometheus 算法；case-n 用不同 fingerprint/运行标签区分 Linux/Windows |
| `groupKey` / `receiver` / 注解 | 不参与身份；`generatorURL`/`groupKey` 不作资产/优先级/幂等依据 | `group_key` 来自信封；`alertmanager.receiver` 仅存首写；`alert` 原件深拷贝保留首次；`sources` 只记录端点，不是来源 | 不能用 `receiver`/`groupKey` 判来源或集群；Morse 无法区分 Alertmanager 与程序直写 |
| 标签与 PII | 保存白名单标签与脱敏注解；完整原始标签算身份；展示值后才规范化裁剪 | 原始 `alert.labels/annotations` 深拷贝保留；`/api/v1/metrics` 无认证返回最近 30 天原始文档（含完整标签/注解），存在 PII 暴露面 | 回放样本不复制现场标签；Hilbert 外部视图不得直接透传 Morse 原始文档；`/metrics` 列为安全/容量缺口 |
| 身份/去重结论 | `dedupe_key = "prometheus:v1:" + H(signal_key)`；`episode_key = H(signal_key, start_sec, start_ns)`；scope=(domain, origin, cluster) | 一条文档 = 一个 `alert_id`（fingerprint+原始 startsAt 字符串）；两个写入端点对同一 `alert_id` upsert，`sources` 累积 | **代码结论**：Morse 行数与 Hilbert 实例/轮次不是一一对应；回放对账必须逐字段/逐时间精度比较。**未核实**：现场 Mongo 实际行、重复 `alert_id`、索引唯一性、旧文档比例 |

**同一行更新 vs 新增行 vs 未落库（Morse 行为）** [代码结论]

| 到达情形 | Morse 行为 | 场景 |
| --- | --- | --- |
| 同 fingerprint + 同原始 startsAt 的 firing→resolved | **同一行更新**：resolved 覆盖顶层 `status/ends_at/duration_seconds`，追加 resolved 事件、claim/notification；`alert`/`alertmanager` 首写不变；`duration` 取整 | a1–a4、b2、c(level0)、e、k、p |
| 同事件重投/重试 | 每次仍 upsert（刷新 `updated_at`、追加 `events`）；claim 已存在→跳过外部投递，不追加 notifications/不改 notify_summary；不重复建单 | e、g、o、m 重试 |
| 同标签、新 startsAt（新一轮） | **新增一行**（新 alert_id）；旧行保留；旧行未恢复仍显示 firing；可能新建第二个宜搭实例 | f2、f3、m 11:00 |
| 同一瞬间、不同 startsAt 字符串/时区 | 解析为相同 BSON UTC 但 `alert_id` 不同 → **两行**；可能重复建单 | o |
| 同一告警经 database + yidaflow | 仍一行；`sources` 累积；各自 claims/notifications；首写字段来自先写者；`notify_data` 合并 | 说明（未单列 case） |
| resolved 先到（无 firing） | 若有 default/legacy 兜底：先建 `status=resolved` 文档、resolved claim、`skipped`；随后 firing 同 `alert_id`：状态仍 resolved（firing 不覆盖生命周期），追加 fired 事件；若未认领 fired 且匹配 binding，可能新建宜搭实例。若无 default/legacy：resolved 直接 `continue` 不落库 | f1（分支 A/B/C） |
| 旧 firing 在新轮后到达 | 只更新旧 `alert_id` 行（`updated_at`、fired 事件）；claim 已占→跳过投递；不影响新轮行 | f3 |
| 新轮 firing 后旧轮 resolved | resolved `alert_id` 由旧 startsAt 决定，只更新旧行；新轮保持 firing；Morse 无“新轮复用实例”语义 | f2 |
| 截断 `truncatedAlerts>0` | 每个被处理 alert 额外追加 `type=truncated` 事件（与 fired 同次 `$push`）；首写保留 `truncatedAlerts`；截断项本身不建行；`alerts=[]` 时仅 WARNING 日志 | i |
| 造单/更新失败或超时 | 文档已写、claim 已占，`notifications[]` 记 failed/unknown（unknown 计 failed），保留 request/response 快照；Morse 不重试、不回收 claim；后续同事件重投被 claim 挡住 | 通用未核实项；Track 3 §3.2/§5.4 |
| blackhole | 不落库、不发送、仅 INFO 日志 | a3、b1、c KubeAPI、l、m、j1/j2 部分项 |

### 5.3 Morse 对应行形状（合成样例）与各路径预期结果

**合成样例**（`morse-shapes.json`，时间 `2026-12-29T16:29:00Z`；全部值为合成占位：`fingerprint=0123456789abcdef`、`startsAt=2026-01-01T02:00:00Z`、`endsAt=2026-01-01T02:10:00Z`、`instance=192.0.2.10:9100`、`target=db-01`、`node-a1`、`应用=app-demo`、`form_uuid=FORM-DEMO-001`、`yida_instance_id=INSTANCE-DEMO-001`）：

- `alert_id = uuid5(NAMESPACE_DNS, "0123456789abcdef" + "2026-01-01T02:00:00Z") = e0ee245c-5330-53f5-9b90-cb160d32dc7f`；同一瞬间写成 `2026-01-01T02:00:00.000Z` 得到不同 `alert_id = b06dc5b5-7d31-5336-94f7-98a1699cfd66` → 会产生第二行。
- yidaflow default 路径 firing 后文档：`sources=["yidaflow"]`、`status="firing"`、`starts_at={"$date":"2026-01-01T02:00:00.000Z"}`、`ends_at=null`、`duration_seconds=null`、`alertname="MySQLInstanceDown"`、`alert`（首写完整原始对象）、`alertmanager`（首写信封 10 字段，含 `status="firing"`、`receiver` 等）、`events=[{type:"fired", source:"alertmanager", at:starts_at, received_at:"2026-01-01T02:00:05.000Z", push_id, group_key}]`、`notifications=[{channel:"yida_flow", target:"app-demo", event_type:"fired", attempt:1, status:"success", external_id:"INSTANCE-DEMO-001", latency_ms:12, at:received_at, binding_key:"default", binding_version:3}]`、`delivery_claims={"yida_flow":{"default":{"fired":...},"fired":...}}`、`notify_summary={channels:["yida_flow"], last_status:"success", success_count:1, failed_count:0}`、`notify_data.yida_flow_bindings.default` + `notify_data.yida_flow` 镜像、`incidents=[]`、`created_at`/`updated_at`。
- resolved 后同一文档：`status="resolved"`、`ends_at=2026-01-01T02:10:00.000Z`、`duration_seconds=600`、`updated_at=02:10:05Z`；`events` 追加 resolved；`delivery_claims.yida_flow.default.resolved` 与旧 scalar `yida_flow.resolved`；`notifications` 追加 resolved（`external_id=INSTANCE-DEMO-001`）；`notify_summary.success_count=2`；`alert`/`alertmanager`/`created_at` 不变；`notify_data` 刷新（假定详情抓取成功）。
- 合成样例响应（统一信封 `{status, code, message, data?}`，HTTP 状态码与 `code` 一致；`create_response`）：blackhole HTTP 200 `{status:"success",code:200,message:"操作成功",data:{received:true}}`；database HTTP 200 `{status:"success",code:200,message:"操作成功",data:{count:N}}`（`count` 为载荷条数，非新增/成功数）；yidaflow firing HTTP 201 `{status:"success",code:201,message:"流程实例创建/更新成功",data:[...本次 firing 尝试结果...]}`；yidaflow resolved HTTP 201 同信封 `data:[]`；pinned binding 不存在/停用时 HTTP 201 `data:[{binding_key,status:"skipped",reason:"binding_not_found"|"binding_disabled"}]`（不落库）；`/database/alerts` 500 为 `{status:"error",code:500,message:"保存失败: ..."}`（无 `data`）；preview/capabilities/status 见 `morse-shapes.json` 内部样例与 Track 3。

**各路径预期结果**

| 路径 | 落库 | 外部动作 | 恢复行为 | 关键边界 |
| --- | --- | --- | --- | --- |
| blackhole | 否 | 仅 INFO 日志 | 同 firing | 当前 23 条活跃告警命中；是否真正送达 [未核实] |
| database (`dbonly`) | 是（匹配即 upsert） | 无 | 同一行覆盖 `status/ends_at/duration_seconds`，追加 resolved 事件/claim/notification | 只接 level 4/5；活跃 1 条；`count` 不表示成功数 |
| yidaflow (binding) | 仅匹配 binding 的 firing 或有历史/兜底的 resolved | Yida `StartInstance`（firing）/`UpdateFormData`（resolved） | 按 firing 历史 binding 更新既有实例；不新建、不删除/关闭流程；无实例 id 记 skipped | 未匹配 firing 不落库；多 binding fan-out；失败 claim 不回收；活跃 24 条 |
| yidaflow pinned (`/{key}`) | 仅 binding 存在且启用 | 同上；跳过 match | 同上 | 测试发送路径；当前 live 无 route 引用 |
| `/robot/notify` | 否 | 钉钉群机器人（query 指定 @） | 模板支持 resolved 但无 route 引用 | 不读 labels/owner；无去重/冷却 |
| `/yida/instances` | 写 `alert_yida_generic_alerts` | 宜搭 `StartInstance` | N/A | 独立通道，不写 `alert_instances` |
| email / dingtalk_webhook* | — | 无（无路由引用；Morse 无端点） | — | 不可达 |

### 5.4 场景索引（24 例，节选关键预期）

| Case ID | 组 | 标题 | 关键预期结果 | 优先级 |
| --- | --- | --- | --- | --- |
| `case-a1-mysql-down-p0` | a | MySQLInstanceDown 核心生产业务全面中断 | firing+resolved；M1 created=1→resolved=1；M2 1 实例/1 轮次；M3 **P0**（业务探测+独立观测+负责人确认）；M4 P0 立即排队（等待 0s）、自动事件调查 1 次、逐条 0 次；Morse yidaflow 同一 `alert_id` 一行，status=resolved、duration=300，宜搭创建/更新各一次（假定） | P0 |
| `case-a2-mysql-down-p2` | a | MySQLInstanceDown 关键冗余丧失 | 生产从库不可用、主库正常、探测正常；M3 **P2**；原始 disaster 不变；M4 P2 等 30s 后自动调查 1 次、逐条 0 次 | P2 |
| `case-a3-mysql-down-p3` | a | MySQLInstanceDown 隔离测试库中断 | `environment=test`、level=0 → route #6 blackhole（Morse 仅日志 0 文档）；M3 **P3**；10 分钟恢复 <15 分钟 → 未启动即取消，自动调查 0 次、逐条 0 次 | P3 |
| `case-a4-mysql-down-missing-evidence` | a | MySQLInstanceDown 缺证据暂定 P2 | 业务影响缺失/冲突 → RFC §4.3 第 4 行 **暂定 P2 + pending_review**；保留原 disaster；M4 按 P2 等 30s 后自动调查 1 次（pending_review 不阻断、不改写 P 级）、逐条 0 次；Morse yidaflow 一行 | P2（待核验） |
| `case-b1-multi-warning-core-degradation-p1` | b | 多个 warning + 核心交易严重下降 | 3 条 no-level warning（KubePodNotReady/KubePodCrashLooping/KubeDeploymentReplicasMismatch）同服务实例；M1 created=3；M3 1 案 **P1**（max/peak severity=warning）；M4 立即调查 1 次、0 次逐条；现行路由全 blackhole | P1 |
| `case-b2-low-risk-disk-warning-p4` | b | 低风险 DiskCapacityWarning | firing+resolved；level=4 → database（route #3，非 yidaflow）；M3 **P4**；M4 仅手动；Morse 一行更新 status=resolved、duration=900、count=1 | P4 |
| `case-c-kubeapi-burn-four-variants-and-level-zero` | c | KubeAPIErrorBudgetBurn 四变体 + level=0 | 4 条同名 critical/warning × long/short 完整标签 → **4 个独立轮次**（created=4），无 level 保持 null；另 MySQL `level="0"` 保留字符串、created=1；KubeAPI 现行路由 blackhole | — |
| `case-d-native-vs-prometheus-external-same-alertname` | d | 原生 vs prometheus_external 同名 | 原生 `device_offline`（预置）+ 外部同 alertname 副本；M2 **2 实例/2 episode**、dedupe_key 不同（原生 pipeline key vs `prometheus:v1:`）；Morse 仅见外部副本一行 | — |
| `case-e-duplicate-retry-same-payload` | e | 重复/重试同一 payload | 3 次 firing + 1 次 resolved；M1 created=1, duplicate=2, resolved=1；M2 1 实例/轮次/触发事件；Morse 同 `alert_id` 一行：events=4、notifications=2、success_count=2、宜搭只建单一次 | — |
| `case-f1-resolved-before-firing` | f | 乱序：resolved 先到 | M1 resolved=1（终态占位、无活动实例），后到 firing 计 duplicate=1（允许 duplicate 或 stale；断言不复活、created/reopened=0）；Morse 分支 A 可能建 resolved 行且后到 firing 新建宜搭（风险） | — |
| `case-f2-new-round-then-old-resolved` | f | 乱序：新轮后旧 resolved 迟到 | E1 08:00 firing → E2 08:20 firing（reopened=1，E1 标 superseded_unverified）→ E1 resolved（历史补齐 resolved=1）；**E2 仍 firing**；Morse 两个 alert_id 两行，旧 resolved 只更新 doc1 | — |
| `case-f3-old-firing-after-newer-round` | f | 乱序：新轮后旧 firing 迟到 | 第 3 步旧轮 firing 计 **stale=1**；不重开 E1、不改指针；E2 保持当前 firing；Morse doc1 追加 fired 事件但不重复投递 | — |
| `case-g-cross-cluster-same-labels-scope-isolation` | g | 跨集群相同标签 scope 隔离 | 同一请求体字节相同、两来源 origin_id/cluster_uid 不同 → M1 created=2（同 scope 才会 duplicate）；M2/M3 不跨集群合并；**Morse 同一 alert_id 一行**（无法区分两集群） | — |
| `case-h-unauthorized-wrong-source-scope-quarantine` | h | 来源/范围不匹配隔离 + 401 | 集群不在白名单→200 quarantined=1；多集群来源缺 cluster 标签无法映射→200 quarantined=1；凭据缺失/错误→**401** 无计数（未启用 404）；隔离不影响 Morse 原路径 | — |
| `case-i-truncated-and-missing-recovery` | i | 截断与缺失恢复（观测缺口） | step1 truncatedAlerts=2 → created=1 + 缺口；step2 空 alerts truncatedAlerts=3 → 全 0 计数 + 缺口；合成 12h15m 沉默后标 unknown 不判 resolved；Morse events=[fired,truncated] 后永远 firing | — |
| `case-j1-unknown-missing-severity-quarantine` | j | 缺失/未知 severity 隔离 | 缺 severity→隔离、`fatal`→隔离（保留受限原值不降级）、`" Critical "`→规范化为 critical created=1、raw_severity 保留原串；HTTP 200 | — |
| `case-j2-level-conflict-preserved-and-flagged` | j | level 与 severity 冲突 | `DiskCapacityWarning` warning + level=`"0"`：不隔离、created=1；保留原 level、有效 severity=warning、记 level_conflict；不由 level 推 P0；路由按 raw level=0→yidaflow | — |
| `case-j3-actionable-false-and-info-context` | j | actionable=false 与 info 上下文 | critical+actionable=false（高危冲突复核）+ info；M1 created=2；M3 单独不建案、作为上下文不阻塞恢复；Morse item1 仍按 yidaflow 假定建单，item2 blackhole | — |
| `case-k-mixed-batch-one-invalid` | k | 混合批含 1 坏项 | 前置两项 + 5 项批（新 firing/resolved/duplicate/Watchdog/缺 alertname）；精确计数 `{received:5, created:1, reopened:0, resolved:1, duplicate:1, stale:0, control:1, quarantined:1}`、HTTP 200；合法项持久化；半批失败 503 重放 0 额外转换 | — |
| `case-l-control-watchdog-infoinhibitor` | l | Watchdog/InfoInhibitor 控制信号 | 5 请求全 control=1（含 Watchdog 重投、InfoInhibitor 恢复、未知 none）；0 业务实例/故障/P 级/通知/调查/工单；12h15m 未观测→控制健康缺口（非业务故障）；Morse 现行路由 blackhole 仅日志 | — |
| `case-m-hld-node-failure-e2e-stages` | m | HLD §3.1 节点故障贯穿 M0–M5 | 9 个 webhook 步骤累计 received=9, created=3, duplicate=2, resolved=2, reopened=1, stale=1；原生 device_offline 另计 1 轮次；A 3 实例/3 轮次、B 独立；M3 A **1 个 P2 案**（3 成员，峰值 critical）、B 独立（建议 P3）、缺调度证据 Pod 独立成案；M4 1 次事件调查；M5 新轮新案不被旧恢复误关；Morse 全部 blackhole 0 行 | P2（B 建议 P3） |
| `case-n-linux-windows-same-name-severity-level` | n | Linux/Windows 同名同等级同 level | 静态规则标签完全相同（CPUHighUtilization/critical/level=2）；运行标签 node-a1/node-w1 → M1 created=2、2 episode、M3 不同资源不合并；Morse 2 文档 2 alert_id | — |
| `case-o-ha-concurrency-timezone-equivalence` | o | HA 并发 + 同一瞬间不同时区 | 5 并发请求：3 个 08:00:00Z + 2 个 10:00:00+02:00；M1 聚合恰好 created=1, duplicate=4；M2 1 实例/1 轮次；**Morse 两个 alert_id 两行**（Z 与 +02:00 原始字符串不同，同一瞬间可能重复建单）；纳秒不同视为不同瞬间 | — |
| `case-p-status-mixed-batch` | p | 信封 firing 但含 resolved 项 | 前置 node-w3 firing；批内 item1 node-w2 firing→created=1，item2 node-w3 resolved→resolved=1；信封 status="firing" 不覆盖单项；Morse 逐条按 alert.status 处理，count=2 | — |

**0.2 明确列出的反例覆盖（合成）**：跨来源同名（d）、同名多级（c）、重复（e）、乱序先恢复/新轮后旧恢复/旧触发迟到（f1–f3）、跨集群（g）、无权限/来源不匹配/401（h）、采集截断与缺失恢复（i）、缺失/未知/冲突 severity 与 level（j1/j2）、actionable=false/info（j3）、混合批含坏项（k）、Watchdog/InfoInhibitor/未知 none（l）、节点故障 E2E（m）、同名同等级同 level Linux/Windows（n）、并发/时区等价（o）、信封与单项状态不一致（p）、低风险/多条 warning 业务影响（a、b）。**仍未覆盖的现场类**：真实 390/768/1280/1920px 浏览器 UI、真实 Yida 更新结果、真实 Alertmanager 静默/抑制投递（当前 0 silence、inhibit 无命中）、真实 `groupKey` 拆分效应、Morse 现场 Mongo 文档。

**PRD-013 §4.1 必放场景覆盖矩阵与缺口（合成覆盖 ≠ 现场验收）**

| PRD §4.1 行 | 场景 | 现有覆盖 | 状态 | 归属阶段 / 缺口与下一步 |
| ---: | --- | --- | --- | --- |
| 1 | `MySQLInstanceDown` P0 / P2 / P3 + 缺证据暂定 P2 | case-a1–a4 | 满足（合成） | M3 |
| 2 | 多条 warning 形成 P1 + 已核实低风险磁盘预警 P4 | case-b1、b2 | 满足（合成） | M3 |
| 3 | 同名多级、`level=0`、缺失/冲突 level、未知 severity、`actionable=false`、info | case-c、j1–j3、l | 满足（合成） | M1/M2 |
| 4 | Watchdog / InfoInhibitor / 其他 none | case-l | 满足（合成） | M1 控制信号 |
| 5 | P3 升 P1、证据消失、P1 请求降级、并发改级、人工覆盖到期 | 无专门 case | **缺口** | M3：补优先级变更、并发版本冲突、降级保护与峰值保留回放（计划 3.2/3.3） |
| 6 | 混合批含坏项 + 半批断线重试 | case-k（含 503 重放断言，无独立断线请求序列） | 部分 | M1：补显式断线→503→整批重放的请求序列与断言 |
| 7 | 同指纹跨集群、同标签跨来源、HA 重发、同一时刻不同时区 | case-g、d、o、e | 满足（合成） | M1/M2 |
| 8 | 先恢复后触发、人工解决后重投、新一轮后旧恢复、监控中断 | case-f1–f3、i；case-m 叙述 acknowledge 后重投 | 部分 | M2：补人工解决后重投的可执行步骤与断言 |
| 9 | Morse 多条发送记录、仅程序入库、测试发送、权限撤销、上游故障 | §4.7/§4.8 叙述，无 case | **缺口** | M2/M0 运维：授权只读采集真实 Morse 行与绑定；禁止生产 `test-send`；补权限撤销/上游故障回放 |
| 10 | IP 复用、Pod 迁移、两个上游同时异常、CMDB 拒绝或超时 | 无 case | **缺口** | M2/M3：补资源解析歧义/过期/不可用反例与回放（计划 2.3/3.1） |
| 11 | 观察期复发、人工拆分后再投递、成员变化时旧报告返回 | 无 case | **缺口** | M3/M4：补归并/拆分/报告版本化回放（计划 3.3/4.3） |
| 12 | 采集器故障、模型不可用、错误引用、证据删除、工具空结果、注解含指令 | 无 case | **缺口** | M4：补证据校验、权限与提示注入反例（计划 4.2/4.3） |
| 13 | 多副本竞争、租约到期、重启补查、发布与回退 | case-o 仅覆盖 HA 并发合同；无租约/重启/回滚 | 部分 | M1/M5：补租约竞争、重启补查、回滚回放（计划 1.5/5.2） |
| 14 | 390/768/1280/1920px、中英文、深浅主题、不同权限与长名称 | 无 UI case | **缺口** | M1/M2 UI：真实浏览器尺寸断言与截图（计划 §8.2） |

### 5.5 已知样本限制与不支持/未核实的预期

- **合成样本不替代现场** [合成/缺口]：无真实 firing/resolved 配对 webhook（现场 `/api/v2/alerts` 仅 active）、无 Morse 实际文档/索引/BSON 精度/旧文档、无生产 binding 快照（seed/LKG/synced、revision、match、target、fields mapping）、无真实 Yida 响应/流程状态、无 Alertmanager receiver URL/path。
- **Morse 预期依赖健康代码语义** [代码结论 + 未核实]：Morse 期望基于 `6a31641` + v2.1.3 小 diff 的代码语义，不代表现场当前（Mongo 超时导致 500）送达成功；`fields_mapping.json` 仍用 `cmdb_*`；实际 binding 是否已由 Hilbert 发布修正未知。
- **契约未钉死项** [合成/设计]：RFC §2.2 对已终结轮次的 firing 允许 `duplicate` 或 `stale`；旧轮 resolved 补齐历史时计 `resolved` 还是 `stale` 未钉死；控制宽限期/重复间隔数值未固定（样本 l 的 15 分钟为合成策略参数）；o 的 HA 并发为合同测试，不代表现场 HA（现场全单副本）。
- **已知现场异常未在样本中强制** [现场观测]：`SystemLoadHigh` `health=err` 且 Alertmanager 无；直接回放会误计 stale firing；`watchdog` 当前落 blackhole；`librenms`/`vmware`/远程写标签差异以 [未核实]/合成方式处理，不能作为真实最终标签。
- **载荷与边界** [现场观测/合成]：48 条活跃告警单条 JSON 中位 5.5KB、最大 7.8KB；500 条约 2.1–3.9MB > 1MiB 上限；当前最大组 6 条约 33KB。M1 需“500 条或 1 MiB 任一先到” + 标签白名单。
- **PRD-013 §4.1 未覆盖项** [缺口]：见 §5.4 覆盖矩阵第 5、9、10、11、12、14 行及第 6、8、13 行部分项；这些属于 M2–M5/UI 阶段，不构成 M0 的现场通过依据，也不得在验收中宣称已覆盖。
- **禁止项**：不得用生产表单测试发送做压测；不得调用 Morse `/yidaflow/alerts/sync` 默认参数（会真删）；不得用 `sample_alerts.go` 合成 fingerprint/默认 firing 作为真实预期；不得把回放记录回写生产；不得以路由命中或样本通过替代现场送达证据。

## 6. 0.3 范围、容量与业务证据基线

### 6.1 部署版本、拓扑与共享可见域

**关键工作负载** [现场观测 `2026-12-29T16:26:47Z–16:35:48Z`，`cgzair-aiops`；镜像版本见各列]

| 组件 | 类型/副本 | 镜像/版本 | requests → limits | 存储/卷 | 关键事实 |
| --- | --- | --- | --- | --- | --- |
| KPS Prometheus | StatefulSet 1/1 | `prometheus:v3.17.0-distroless`（3.17.0） | 无（BestEffort） | emptyDir `/prometheus`，**无 PVC** | ingress `prom.aiops.cgzair.com`；90d 保留、size 0；scrape/eval 15s；remote-write receiver、admin API、lifecycle 开启；runs on 16c/30.8GiB worker |
| KPS Alertmanager | StatefulSet 1/1 | `alertmanager:v0.35.1-distroless`（0.35.1） | `memory:200Mi`；无 CPU/limits | emptyDir `/alertmanager`，**无 PVC** | HA disabled（peers=[]）；`externalUrl` host 拼写 `altermanager` 且 http；与 Prometheus 同 worker |
| kube-prometheus-stack operator | Deployment 1/1 | `prometheus-operator:v0.95.2` | 未展开 | — | chart 96.4.0 |
| kube-state-metrics | Deployment 1/1 | `kube-state-metrics:v2.21.0` | 无 | — | 1 次重启（约 5d12h 前） |
| Grafana | Deployment 1/1 | `grafana:13.4.0-distroless` + 2 sidecar | 无 | `kps-grafana-data` 10Gi local PV | ingress `grafana.aiops.cgzair.com`；内存 0.799 GiB |
| node-exporter | DaemonSet 10/10 | `node-exporter:v1.13.1-distroless` | 未展开 | host paths | 部分 Pod 历史重启（1 个 66 次、1 个 2 次、1 个 1 次） |
| Hilbert Manager | Deployment 1/1，`Recreate` | `nexus-hilbert:cache-model-20261229` | 200m/512Mi → 2 CPU/4Gi | `nexus-hilbert-manager-data` 20Gi local PV；logs emptyDir；edge-artifacts 5Gi | Pod 创建 `03:00:36Z`（进程 `03:00:40Z`），0 重启；无直连 ingress；`/healthz`、`/readyz`；metrics `:9100` 仅集群内 |
| Hilbert MySQL | Deployment 1/1，`Recreate` | `mysql:8.0` | 250m/512Mi → 2 CPU/4Gi | `nexus-hilbert-mysql-data` 20Gi local PV | ClusterIP 3306；args 仅 charset/collation；无 exporter 覆盖 |
| Hilbert 自建 Prometheus | Deployment 1/1，`Recreate` | `prometheus:v2.54.0` | 100m/256Mi → 2 CPU/2Gi | `nexus-hilbert-prometheus-data` 20Gi local PV | 无 external_labels；90d/20GiB；30s；3 组 16 条自监控规则；alerts → KPS Alertmanager |
| Hilbert Web | Deployment 1/1，RollingUpdate | `nexus-hilbert-web:cache-model-20261229` | 50m/64Mi → 1 CPU/512Mi | nginx ConfigMap；edge-artifacts | ingress `nxhilbert.aiops.cgzair.com` |
| Hilbert CMDB | Deployment 1/1，`Recreate` | `nexus-hilbert-cmdb:cache-model-r9-20261229` | 100m/256Mi → 2 CPU/2Gi | `nexus-hilbert-cmdb-files` 10Gi local PV | `CMDB_ACL_MODE=off`；DB pool 20/5；audit 180d；无 DB pool 指标 |
| Hilbert Frontier / infra-connector / Qdrant | 各 1/1 | `frontier:1.2.6` / `nexus-hilbert-infra-connector:host-kind-20261227` / `qdrant:v1.11.3` | 见 `infra-summary.json` | 5Gi/—/10Gi | edge 隧道、HTTP 调 Manager/CMDB、向量库 |
| nexus-laplace-consul / apiexporter / dingtalk | 各 1/1 | `nexus-laplace-consul:1.7.5` / `nexus-laplace-apiexporter:1.0.0` / `nexus-laplace-dingtalk:1.2.3` | 见 `infra-summary.json` | 前者 config 为 Secret 未读 | 探测目标/Consul 应用/宜搭目标服务 |
| nexus-morse | Deployment 1/1，RollingUpdate（maxUnavailable=0/maxSurge=1） | `nexus-morse:v2.1.3`（`/version` 返回 `2.0.5`） | 100m/256Mi → 500m/512Mi | envFrom Secret `nexus-morse`；logs/tmp emptyDir；**无 PVC** | Pod 启动 `15:20:22Z–15:20:24Z`，0 重启；`/healthy` 返回 ok；当前 webhook 500（Mongo 超时） |
| Consul（数据面） | StatefulSet 3/3 | `consul:1.15.4` | 未展开 | 3×5Gi local PV | 唯一 PDB（minAvailable=2）；Consul SD 元数据源 |
| Edge 子系统（`nexus-hilbert-system`） | controller 1/1、telemetry-gateway 2/2、edge-node DS 10/10；metrics-scraper 0/1、edge-kube-state-metrics 0/1 | 未展开 | 未展开 | — | metrics-scraper 0/1 Running、edge-ksm ImagePullBackOff（5d/2d）为既有非相关故障 |
| vaultwarden | Deployment 0/1 | `vaultwarden/server:1.37.4` | 未展开 | 5Gi local PV | 228 次重启 CrashLoop；非相关既有故障 |

- **拓扑** [现场观测]：10 节点（3 control-plane `NoSchedule`；7 worker：2×16 vCPU/30.8 GiB、2×4 vCPU/7.16 GiB、3×4 vCPU/3.23 GiB）；allocatable 合计 64 vCPU/95.3 GiB，可调度 52 vCPU/85.6 GiB，每节点最多 110 Pod；OS openEuler 22.03/24.03，kubelet `v1.37.1`；k8s API `v1.37.1`（kubectl 客户端 `v1.26.3`）。共置：KPS Prometheus、Alertmanager、Morse、dingtalk、consul 应用、apiexporter 在同一台 16 vCPU worker；Hilbert Manager、MySQL、CMDB、Web、自建 Prometheus、Qdrant、Frontier、Grafana、KSM 在另一台 16 vCPU worker。**任一节点故障同时影响观测/通知或控制面/数据面，无跨节点冗余**；无 HPA、ResourceQuota、LimitRange、NetworkPolicy；关键 Service 单端点。
- **集群 UID 与集群标签** [现场观测 + 合成]：Kubernetes 无内建“集群 UID”；`cgzair-aiops` ns UID `bc877cfb-dc2a-4fe5-a197-9f094c2429df`（创建 `2026-10-29T07:10:11Z`），`kube-system` UID `4554a43c-5b54-4c92-b990-53ff8f9ffbfe` 可作为集群身份盐值；10 节点 `metadata.uid` 排序后 SHA-256 指纹 `421b523ddf10db47b5af4dda19d6c4b6a615e0a6b85f4c28a822be3970b73c69`。**告警上无 `cluster`/`ci_cluster`**（48 条 active 均 0；219 规则静态标签、scrape relabel、external_labels、51 条 Prom 告警均无）；仅 1 条 K8s 远程写告警带 `cluster_id="4"`。KPS external labels 仅 `prometheus="cgzair-aiops/kps-kube-prometheus-stack-prometheus"` 与 `prometheus_replica=...`（后者发送前被 labeldrop）；Hilbert 自建 Prometheus external labels 为 null；逻辑来源靠 `prometheus` 外部标签（47 条）与 `source="self"`（1 条）区分。**结论：当前没有可用于跨集群归属的 cluster UID/label；M1 不能从 `environment` 推断集群，必须由服务端来源绑定或可信 relabel 生成并保留。** 建议选定 `kube_system_uid`（或安装时生成并持久化）为 `cluster_uid`，在接入配置中白名单绑定，不依赖标签推断权限。
- **共享可见域** [代码结论 + 现场观测；缺口]：`tenantctx.DefaultTenantID="default"`；JWT `tenant_id` 空回退 `default`、非法 401；IAM 登录支持 `default` 与 `org:<id>`（需成员关系，admin/superuser 可跨租户选择）；CMDB 表有 `tenant_id` 但 `NEXUS_HILBERT_CMDB_ACL_MODE=off`；告警全部表无 `tenant_id`，service/repo 不读 `tenantctx`；联邦列表共享、`我的告警` 仅便利过滤；ConfigMap 无 tenant/domain 配置。**不能证明所有获权用户属于单一 default 域**。RFC-014 §6.2 要求首批仅开放“所有授权用户可共同查看镜像摘要的单一 default 域”；未确认前**禁止**把新来源提升到共享实例表 / M2.5 切换，M1 做隔离影子或离线。建议由服务/安全负责人书面确认并用不含个人数据的聚合证明所有获权用户 `tenant_id=default`、无 org 成员/跨租户使用；若存在多可见域，先完成实例及派生表的归属与访问隔离改造。

### 6.2 投影覆盖与业务证据

**投影覆盖** [现场观测 `16:24Z–16:36Z`；不复制 PII]

| 口径 | 结果 | 说明 |
| --- | --- | --- |
| 48 条活跃告警 | **30/48（62.5%）** 同时带 `ci_uuid`、`ci_mon_enabled`、`ci_mon_alert_enabled`、`environment`；18/48 全缺 | 30 条中 `ci_mon_enabled=1` 30；`ci_mon_alert_enabled` 1 为 28、0 为 2；env prod 27/test 2/dev 1；`level` 32/48 |
| KPS `ALERTS` / 规则实例 | 50 条中 31 带 `ci_uuid`（62.0%）；规则实例 51 条中 32 带 `ci_uuid`（62.7%） | pending/时间漂移与 Hilbert 外部 1 条造成差异 |
| 目标层 | 1,054 active targets 中 **981（93.1%）** 带 `ci_uuid`（及 `ci_mon_enabled`、`consul_service_id`）；982 带 `environment` | 73 个非 CI 平台目标（node-exporter 10、kubelet 30、kube-proxy 10、apiserver 3、controller-manager 3、etcd 3、scheduler 3、coredns 2、alertmanager 2、prometheus 2、grafana/operator/ksm/snmp/librenms 各 1） |
| CI 去重 | 327 个 `ci_uuid`（328 `consul_service_id`） | 321/327（98.2%）`ci_mon_alert_enabled=1`、6 为 0；env prod 277（84.7%）/test 49（15.0%）/dev 1（0.3%）；`ci_maintype` os 218/database 88/config 10/certificate 6/env_monitor_device 4/account 1 |
| 规则级 | 219 条规则静态标签 **无 `ci_*`/`environment`**；159 条无 level；当前 active 仅覆盖 19 个 alertname（21 个活跃规则名）/192 唯一名 | 规则投影覆盖不能由活跃告警推断；需按规则表达式→指标 job→目标标签→CI 静态核对 + 离线回放全部 219 条 |
| 18 条无 `ci_uuid` 活跃告警 | KubePodNotReady 4、KubeDeploymentReplicasMismatch 3、KubeDeploymentRolloutStuck 2、KubePodCrashLooping 1、TargetDown 1、GenericServiceDown 1、DiskCapacityCritical 1、Watchdog 1、PrometheusRuleFailures 1、AlertmanagerFailedToSendAlerts 1、AlertmanagerClusterFailedToSendAlerts 1、NexusHilbertCMDBQualityCriticalFindings 1 | 标准 K8s/自监控/无 Consul 元数据节点类告警缺投影 |
| 来源机制 | 15 个 Consul job 使用 `labelmap` 将 metadata 键（含 `ci_*`）变为标签；13 个显式映射 `ci_environment → environment` 并按 `ci_mon_*` drop；`librenms` static 用旧 `mon_*`；`vmware`/`consul-prometheus-scrape` 无显式 env relabel；17 个 ServiceMonitor job 无 ci/env 富化；远程写 job-less 序列无 ci/env | 规则静态标签不能决定路由；`[缺口]` `vmware`/`consul-prometheus-scrape` 实际 metadata 与认证细节未核实 |
| CMDB API 探测 | `nexus-hilbert-cmdb:8082` `/healthz`=ok、`/readyz`=ready；`/api/v1/cmdb/ci-types`、`/quality/findings` 无凭据 401 | `[缺口]` 无法只读取得 CMDB CI 清单/关系；需授权最小范围只读导出 |
| PII / 基数 | head series（`16:30:40Z`）：442,167/815,758（54.2%）带 `ci_product_team_owner`；483,268（59.2%）带 `ci_uuid`；864/981 目标（288/327 CI）带 owner 字段；48 条活跃告警中 **28/48（58.3%）**含任一 owner 姓名/手机号/userid/unionid 键（30/48 为 `ci_uuid/ci_mon_*/environment` 块）。TSDB 标签内存全量（`/api/v1/status/tsdb?limit=1000`，`17:30Z`，703 个标签名）合计 1,813,234,079 B（≈1.81 GB / 1,729 MiB）：6 个 owner 姓名标签 241,617,718 B（13.3%）、8 个基础 `ci_*` 标签（含 owner 姓名、`ci_alias`、`ci_name`）308,745,441 B（17.0%）、全部 98 个 `ci_*` 标签 1,529,505,254 B（84.4%）；默认 top-10 响应（379.7 MB）会高估占比，不采用 | **PII 通过 Consul metadata 进入 Prometheus/Alertmanager 且 ingress 无鉴权**；Hilbert 新表/报告/外部视图必须白名单，不复制 owner；清理现有标签需独立变更审批 |

**服务关键度、冗余、关键交易阈值与核验人（0.3）** [缺口 + 建议默认]

| 事实 | 现状与证据 | 状态 | 最佳实践默认/下一步（建议未应用） |
| --- | --- | --- | --- |
| 试点服务/规则清单与 100% 责任人 | 219 规则/192 唯一名/327 CI；规则清单已盘点；无确认的试点范围与规则责任人（owner 字段有覆盖但不是责任人表） | **[缺口]** | 由监控+Morse+平台+业务负责人评审会确认 1 个非关键集群的节点可用性规则族；以 CMDB 只读导出 + 规则清单逐条标注责任人；未 100% 覆盖前不进入现场试验 |
| 服务关键度 | CMDB 标签近似：`ci_product_level` critical 150 / important 573 / normal 72 / experimental 63 / low 9；`ci_service_level` critical 150 / important 624 / normal 66 / low 9 / experimental 15；覆盖 <981 目标（约 114–117 缺失） | 部分证据 / [缺口]（分类≠业务确认） | 只作候选输入；由业务负责人签认关键服务清单；未知影响按 RFC 暂定 P2/P3，保留原更紧急等级，不自动判 P0/P1 |
| 冗余角色 | 所有关键组件单副本、AM cluster disabled、无 PDB、跨节点无冗余；CMDB 有 RTO/RPO 字段但未核实；Mongo 拓扑未知 | [缺口] | 默认假设无 HA（单节点/单副本故障即全链路中断）；由架构评审 + 故障演练确认各组件主备/切换；试点保守定级 |
| 关键交易阈值 | CMDB 标签含 SLA 可用性目标：产品 0.9999(165)/0.9995(384)/0.999(297)/0.995(9)/null(3)；服务 0.9999(150)/0.9995(15)/0.999(627)/0.995(57)/0.99(9)/0.95(6)；含 response/resolution/RTO/RPO 字段（值未逐一核实）；**无业务交易探测指标** | 部分证据 / [缺口] | 由业务负责人提供关键交易 KPI、探测方式、严重降级阈值与持续窗口；SLA 目标仅作候选；在独立业务证据出现前不自动判 P0/P1；采用 RFC §4.3 有序判定与 `pending_review` |
| 核验人（verifier） | 告警标签含 owner 姓名/手机号/userid/unionid（28/48 active、864/981 目标、288/327 CI），属 PII 且非值班核验表 | [缺口] + 隐私风险 | 建立规则/CI 级 on-call 与核验人名单（从授权 CMDB/通讯录读取，不入告警标签）；默认由平台后端、监控、Morse 维护者及值班负责人共同核验；不从标签自动派单 |
| 共享可见域 | 见 §6.1；CMDB ACL off、API 需鉴权、告警表无 tenant | [缺口] | 未确认单一 default 域前不接生产数据；需要负责人书面确认 + 非 PII 聚合证据 |
| 允许中断窗口 | 未文档化；当前原通知链路已因 Mongo 故障中断；无维护窗约定 | [缺口] | 原路径允许中断窗口 = 0（影子/双跑）；M2 切点仅允许计划内短时 503 并记录窗口；当前先确认 Mongo 故障与恢复窗口 |
| 回退负责人 | 计划定义角色，无具名负责人 | [缺口] | 每批发布/切换前在变更记录中指定具名回退负责人（平台后端 + 监控/Morse 维护者联合）；无人确认不切换 |
| 认领/恢复耗时基线 | 无指标；模型字段 `FirstFiredAt`、`AcknowledgedAt/By`、`ResolvedAt` 存在；原生冷却 10m；AM 重复 6h/12h/1d | [缺口] | 授权只读 SQL 聚合 `alert_incidents`（ack−first_fired、resolved−first_fired）与 `alert_events` 时间线；新增 histogram；验收先用计划门槛（M2 接收→可见 P95 ≤10s、M3 初次分案 P95 ≤60s），ack/恢复基线待 DB 实测 |
| 模型用量与成本 | 24h 调用 88.0 次、tokens 2.90M（input 2.845M/output 56.5k，deepseek-flash）；无货币成本、无按调查/事件归属 | 部分证据 / [缺口] | 按调查聚合：join `investigation_reports.audit_session_id`（及 root/sub sessions）到 `chat_messages`；导出供应商账单；M4 前确认每来源日预算；默认建议单案每小时最多 2 次自动调查、并发上限 5、单次 ≤5 分钟/10 工具调用/1 次结构化提取 |
| 数据保留要求 | 代码默认：K8s Events 24h、audit 180d、flow runs 14d、附件 24h；`alert_*`/报告/报表无清理；Morse 无 TTL；无书面业务保留要求 | [缺口] | 建议（待合规/业务确认）：原始告警事件 30d、实例/事件/故障 90–180d、报告 180–365d、审计 180d、影子和隔离摘要 7d、控制状态 30d、幂等结果 30d；MySQL/Mongo 定期备份与恢复演练 |

### 6.3 容量基线（节点、规则、时序、峰值、资源、连接池、存储）

> 本节现场值来自 `infra-summary.json` 与 KPS/Hilbert Prometheus 只读查询；完整 PromQL、时间窗口与限制见 §11.1 及 Track 5 §11.3。标注 `[合成]` 的为按观测值推算；峰值、两倍峰值与长期趋势为 `[缺口]`。

**节点与资源** [现场观测]

| 指标 | 值 | 时间/来源 |
| --- | --- | --- |
| 节点数/规格 | 10 节点（3 control-plane 4c/3.23GiB；7 worker：2×16c/30.8GiB、2×4c/7.16GiB、3×4c/3.23GiB）；allocatable 64 vCPU/95.3 GiB；可调度 52 vCPU/85.6 GiB | `16:26:43Z` `kubectl get nodes` |
| 节点利用率 | CPU 5%–15%（中位 12%）；内存 18%–82%（中位 59%）；根分区 18%–77%（中位 37%），可用 13.8–108.8 GiB | `16:32:22Z` PromQL |
| 承压节点（Prom/AM/Morse/dingtalk/consul 应用/apiexporter） | 30.8 GiB 总内存、可用 20.08 GiB；根分区 412.8 GiB、可用 95.49 GiB；CPU 9.2% | `16:32:22Z` |
| 承压节点（Manager/MySQL/CMDB/Web/自建 Prom/Qdrant/Frontier/Grafana/KSM） | 30.8 GiB、根分区 423.3 GiB、可用 108.82 GiB；CPU 4.5% | `16:32:22Z` |
| 关键容器（working set GiB / cores） | KPS Prom 7.58/0.755；MySQL 1.546/0.024；Grafana 0.799/0.017；Manager 0.228/0.069；Morse 0.128/0.004；Hilbert Prom 0.118/0.001；AM 0.084/0.003；dingtalk 0.083/0.002；consul 0.080/0.002；apiexporter 0.053/0.004；KSM 0.050/0.002；Frontier 0.044/0.017 | `16:31:54Z` container metrics |

**规则、求值与重发间隔** [现场观测/代码结论]

| 范围 | 参数 | 值 |
| --- | --- | --- |
| KPS Prometheus | scrape/eval；规则组 interval；resend/drop 参数 | scrape 15s（timeout 10s）/eval 15s；36 告警组均 15s；`rules.max-concurrent-evals=4`、`rules.alert.resend-delay=1m`、`for-grace-period=10m`、`for-outage-tolerance=1h`；`query.timeout=2m`、`max-concurrency=20`；AM queue capacity 10000、batch 256；`web.max-connections=512` |
| KPS 规则负荷 | 53 组 316 条（219 alert + 97 recording）；评估速率 | 20.08 次/s；p99 耗时 0.79s；最慢组 `linux-server-resources` 3.32s；`iterations_missed=0`；累计规则求值失败 34,939→34,943（全部该组）；`PrometheusRuleFailures` firing |
| KPS 抓取 | 1,054 active targets / 27 jobs；down 11（node-windows 4、node-linux 3、database 3、1 未知/空 job） | p50 24.4ms；p99 3.42s；max 15.0s；单次抓取样本量 top：apiserver 61,174、KSM 11,119、Grafana 9,116、node-windows 4,360.5 |
| KPS TSDB | 启动 `2026-12-22T09:09:30Z`；head series 815,522（`16:28:16Z`）/815,758（`16:30:40Z`）；chunks 4,756,596；head chunks storage 568,408,897 B | RSS 8,427,073,536 B（7.85 GiB）；working set 7.58 GiB；GOMEMLIMIT 29,856,249,446 B（≈节点 90%）；GOMAXPROCS 16；GOGC 75；append 52,856.5 samples/s；新序列 2.147/s；retention 90d / size 0 |
| Hilbert 自建 Prometheus | 启动 `2026-12-21T03:07:51Z`；scrape/eval 30s（manager/cmdb job 15s）；3 组 16 条规则 | head 2,807；blocks 179,731,037 B；WAL 14,185,466 B；RSS 125,005,824 B；p50 9.6ms/p99 11.47ms；eval 0.533/s；失败 0；retention 90d/20GiB |
| KPS Alertmanager | 根路由参数；路由覆盖 | `group_wait=10s`、`group_interval=1m`、`repeat_interval=12h`；route #4（yidaflow）`6h`；route #5（死）`1d`；`resolve_timeout=1m` |
| Hilbert 原生告警 | 求值/冷却/通知/重试/调查 | eval 默认 **5m**；cooldown **10m**；notify timeout 10s；RetryWorker MaxAttempts=5、backoff 1m、tick=5m、每轮 ≤200 行；结构化调查 MaxConcurrent=5、MinSeverity=warning、WorkerTimeout=5m、Summarizer 30s、启动补查 24h/≤100；legacy 初查 3 worker/100 队列 |
| Morse | 自身调度 | 无冷却/重试/TTL；依赖 AM 重复间隔；Mongo `serverSelectionTimeoutMS=5000`，socket/connect 20s，pymongo 默认 pool 100；绑定同步 30s 轮询、失败退避 5s→300s、请求超时 10s |

**组大小与活跃告警峰值（观测窗口）** [现场观测]：`16:24Z` 与 `16:27Z` 快照均为 48 active / 26 组；组大小 1×17、2×3、3×2、4×2、5×1、6×1；最大组 `RedisInstanceDown` 6 条（yidaflow）。`16:24Z→16:35Z` 期间 active 保持 48/26 组、KPS `ALERTS` 50 条（稳定）。24h Alertmanager 入站 `alertmanager_alerts_received_total` 增加 **50,004**（≈0.58 条/s）；累计 369,210（uptime ≈8.38d，日均 ≈44k；主要由 Prometheus `resend-delay=1m` 重发 firing）。**历史峰值与长期趋势 [缺口]**：KPS Prometheus 历史仅 7.3 天（emptyDir 自 `2026-12-22`），且当前投递处于失败重试放大态；无法给出真实峰值/两倍峰值。建议先恢复 Mongo、保存 7–14 天指标，再按 1×/2× 峰值做隔离压测（M5）。

**数据库连接预算** [现场观测 + 代码结论 + 合成]

| 项 | 值 | 证据 |
| --- | --- | --- |
| Manager 池 | `MAX_OPEN_CONNS=50`、`MAX_IDLE_CONNS=10`；24h open max 8 / in_use max 3 / idle max 8 / wait 0；采样 open 3–4 | ConfigMap + manager/Hilbert Prom 指标 |
| CMDB 池 | `20/5`；**未导出 DB pool 指标** | deploy env；[缺口] |
| MySQL `max_connections` | **未配置**（args 仅 charset/collation；chart 未设）→ 推断 MySQL 8.0 默认 `151`；未被 exporter 监控（`job="database"` 为外部 88 目标） | [现场观测] + [合成] 推断 |
| 预算场景（推断 151） | 1 Manager + 1 CMDB：50+20=70（46.4%，余量 81，安全）；2 Manager + 1 CMDB：100+20=120（79.5%，余量 31，偏紧）；3 Manager + 1 CMDB：150+20=170（112.6%，超出 19）；每增加 1 个 CMDB +20（+13.2%） | [合成] |
| 多副本风险 | 每 Manager 进程 50 上限；M1 要求所有副本兼容；M2+ 新增 worker/lease 共享同一池；Hilbert 自建 Prometheus 以 Service DNS `nexus-hilbert-manager:9100` 单目标抓取，多副本后会轮询随机 Pod，计数器断点/无 replica label | [代码结论 + 合成] |
| Morse→Mongo | 全局单例 `MongoClient(serverSelectionTimeoutMS=5000)`，未显式设 pool（默认 100）；Mongo 拓扑/版本/连接上限/实际连接数不可见；当前不可达 | [代码结论] + [缺口] |

**存储、保留与备份** [现场观测 + 代码结论]

| 数据/组件 | 保留配置 | 实际存储/风险 |
| --- | --- | --- |
| KPS Prometheus TSDB | `retention.time=90d`、`retention.size=0`（无限） | **emptyDir 无 PVC**；blocks 38,449,462,207 B（35.81 GiB）+ WAL 3,117,777,136 B（2.90 GiB）= **38.71 GiB**；启动 7.31 天 → 约 **5.29 GiB/天**；节点根分区可用 95.49 GiB → 线性约 **18 天**耗尽；90d 约需 476 GiB > 节点整盘 412.8 GiB；Pod 重建/漂移丢全部历史，无备份 |
| KPS Alertmanager | `--data.retention=120h` | emptyDir 无 PVC；当前 silences 0；Pod 重建丢失 silence/nflog |
| Hilbert 自建 Prometheus | `2160h`(90d)、`retention.size=20GB`（20GiB） | 20Gi local PV（Retain）；当前 blocks 171.4 MiB + WAL 13.5 MiB；保留上限=PVC 大小，无 WAL/快照余量 |
| Hilbert MySQL / Manager data / CMDB files / Qdrant / Edge artifacts / Grafana | 无应用级清理（除注明的） | 20Gi / 20Gi / 10Gi / 10Gi / 5Gi / 10Gi local PV；**kubelet volume stats 对 local PV 返回节点根分区值，不能代表 PVC 实际占用**；[缺口] |
| 全部 PV | 无 StorageClass；RWO；`Retain`；类型 **local** | 未发现快照/备份/复制/DR 机制；节点故障需人工恢复；[缺口] |
| Hilbert 告警数据 | `alert_events`/`alert_incidents`/`notification_deliveries`/`notification_channels` 无保留/清理/归档代码 | 默认永久保留，受 MySQL 20Gi 卷限制；`alert_events` 5m tick 下持续告警约 288 条/天；24h 实测 3,716.6 条 |
| Hilbert 调查/报告/聊天 | 无按时间清理；仅工具结果 pass 级清理 | 长期保留策略未定义；[缺口] |
| Morse Mongo | 无 TTL/清理（全仓无 `expireAfterSeconds`/`delete_many`）；代码注释按约 300 条/天估算 | 集合 `alert_instances`、`alert_yida_generic_alerts` 等；实际大小/版本/备份不可见且当前不可达；[缺口] |
| 其他代码默认 | K8s Events 24h/集群 ≤5000；审计 180d（每日 03:00 清理）；flow runs 14d；未绑定附件 24h；报表分享 token 30d | [代码结论]；Manager/Morse 日志 emptyDir，无集中日志/Loki，`LOG_QUERY_URL=off` |
| RFC 试点建议（未实施） | 影子/隔离摘要 7d；停用来源控制状态 30d；已完成任务/幂等结果 30d；已结案元数据与报告 180d | 需按部署保留政策调整；终态水位至少覆盖迟到/离线/重放窗口 |

**容量/保留建议（[合成]，未应用）**：M1/M2 前由监控负责人评审 KPS Prometheus 持久卷/`retention.size`/远程存储/降基数（6 个 owner 姓名标签占全量标签内存 13.3%、全部 `ci_*` 标签占 84.4%，且扩大暴露面）；平台/DBA 明确 MySQL `max_connections` 实测、按副本数重算连接预算（1 Manager 安全、2 副本偏紧、3 副本超限），并为 MySQL/Mongo/Prometheus/Alertmanager 建立备份与恢复演练；Morse 维护者恢复 Mongo 后核对 `db.stats()`/索引/连接数，确定原始记录保留期与归档；Hilbert 告警/报告表在 M2 前定义清理/归档策略，且清理按引用顺序小批执行，不级联删除原生实例/Morse/聊天证据。

### 6.4 原通知与调查计数、模型用量、耗时基线

**可测值（UTC 时间与口径）** [现场观测]

| 指标 | 观测值 | 时间/来源 |
| --- | --- | --- |
| AM 入站告警 | 24h 50,004（0.58/s）；累计 firing 366,715、resolved 2,640、invalid 0 | `16:32:02Z`、`16:35:54Z` |
| AM 出站通知 | 24h notifications 3,561.6，失败 3,494.6（98.1%）；requests 28,119.9，失败 28,055.9（99.8%）；p95 延迟 9.75s；成功约 67/24h；累计 notifications 4,693 / failed 3,826（81.5%）；[合成] 正常态估算约 68 次/日（17×2 + 8×4 + 1×2） | `16:32:02Z`、`16:35:30Z`、`16:35:54Z`；当前为 8–9 次重试放大后的故障态，**不是正常基线** |
| AM 失败构成 | 20m 日志 60 次失败 dispatch：yidaflow 40（2 组）、database 20（1 组）、blackhole 0；均 HTTP 500 / Mongo timeout；Morse 侧 20m 日志 2099 行，yidaflow 500×318、database 500×158、metrics 500×1；14h 窗口 1020/603/1 | `16:16:29Z–16:35:50Z`；`16:34:34Z`、`16:35:09Z`；Track 2 14h |
| 原生 `alert_events` | 24h 3,716.6（firing 3,683.6：`scrape_down` 3,182.6、`disk_full_warning` 257.0、`disk_high` 134.0、`swap_high` 105.0、`mem_high` 5.0；reopened 19.0；resolved 14.0）；进程内 13.48h firing 2,214（`16:29:15Z`）/2,229（`16:31:29Z`）、reopened 11、resolved 12 | Hilbert Prom `16:32:51Z`；manager `16:29:15Z` / `16:31:29Z` |
| 原生通知/确认事件 | 进程内 `notification_sent/failed`、`repeat_suppressed`、`acknowledged`、`silenced`、`inhibited` 全无序列；无 POST ack/resolve/silence/investigation 路由计数；`GET /alerts/incidents` 1,349 2xx + 58 4xx；detail/events/investigation 各 5 次 2xx；`notification-channels` 1 次 2xx | `16:31Z`；[推断] 当前无有效原生渠道或未触发写操作；DB 历史 [缺口] |
| 原生调查 | `nexus_hilbert_investigator_inflight` 进程 0；24h max=1；`chatruntime_worker_sessions` running/pending 0（24h max running=1）；`GET investigation` 5 次 2xx（无法区分报告/not_started/feature_disabled）；`investigation_reports` 计数/状态/耗时/失败原因未知；legacy `ai_initial_diagnosis` 不进指标 | 指标 + [缺口] |
| 模型用量（进程级） | `16:31:29Z`：deepseek-flash input 2,416,341 / output 40,263；默认 provider input 11,734 / output 4,483；调用 deepseek-flash 76 ok + 1 timeout、默认 2 ok；合计约 2.47M tokens / 79 次 | manager `:9100` `16:31:18Z–16:31:53Z`（含聊天/调查/提取器，非纯调查） |
| 模型用量（24h） | 调用 88.0 次（ok 88.0、timeout 0）；tokens 2,901,169（input 2,844,706 / output 56,463）；deepseek-flash 2,892,552、默认 8,617；`graph_chat_turns_total` success 86；`tool_invocations_total` 256.1 | Hilbert Prom `16:32:51Z–16:33:01Z`；无货币成本、无按调查归因 |
| 其他原生指标 | `prom_write_total` 24h ok 132,036.9 / fail 1（进程 ok 75,502–75,717 / fail 2）；Manager HTTP 24h 54,385（`/readyz` 17,278、`/healthz` 8,638、`infra-sync/requests/claim` 8,617、`infra-sync/v1/config` 8,617、`/alert-bindings/sync` 2,585、`/alerts/incidents` 1,605）；`federation_upstream_requests_total{external_alert,error}=105`，耗时 105 次合计 647.1s（avg 6.16s）；`/federation/alerts` 19 次 5xx；`federation` 24h 101.15 | manager `16:29:15Z` / Track 2 `16:35:58Z`；Hilbert Prom `16:32:51Z` |

**缺口与测量方案**

- **[缺口] 原通知正常态基线**：当前 98% 失败且重试放大；需 Mongo 修复后连续记录 24–72h 的 `alertmanager_*`、Morse 入库/发送/宜搭计数与日志计数，M1 验收前复测；当前不能宣称“原链路正常”。
- **[缺口] 认领与恢复耗时**：无指标；`alert_incidents` 有 `first_fired_at/acknowledged_at/resolved_at/acknowledged_by/resolved_by/created_at/updated_at` 字段；`acknowledged_by/resolved_by` 不在 service DTO，事件 `actor_id` 仅工具/DB 可见。建议先授权只读 SQL 聚合（同一 UTC 窗口，默认加原生来源过滤）：
  - `SELECT AVG(TIMESTAMPDIFF(SECOND, first_fired_at, acknowledged_at)), AVG(TIMESTAMPDIFF(SECOND, first_fired_at, resolved_at)), COUNT(*) FROM alert_incidents WHERE deleted_at IS NULL AND resolved_at IS NOT NULL AND first_fired_at >= ? AND first_fired_at < ?;`
  - `SELECT status, COUNT(*), MIN(first_fired_at), MAX(last_fired_at) FROM alert_incidents WHERE deleted_at IS NULL GROUP BY status;`
  - 后续在 M2/M3 增加低基数 histogram（接收→可见、接收→分案、认领、恢复），不把个人/设备名放 label。
- **[缺口] 调查次数/成功率/每调查模型用量/成本**：无 `investigator_runs_total` 等指标；建议授权只读 `SELECT status, status_reason, COUNT(*), AVG(TIMESTAMPDIFF(SECOND, created_at, ready_at)), SUM(tool_call_count) FROM investigation_reports WHERE deleted_at IS NULL AND created_at >= ? GROUP BY status, status_reason;`；模型按调查：`SELECT COUNT(DISTINCT s.id), SUM(m.prompt_tokens), SUM(m.completion_tokens) FROM chat_messages m JOIN chat_sessions s ON s.id=m.session_id WHERE s.kind='investigation' AND m.role='assistant' AND m.created_at >= ?;`（或 join `investigation_reports.audit_session_id` + root/sub sessions）；成本以供应商账单为准；M4 增加每案 token/耗时/工具调用指标与日预算。
- **[缺口] 原生规则/渠道/工作流/静默/报告实际数据**：无 DB 凭据；实际 `alert_rules` 启用集、`notification_channels`、`flows`/`flow_runs`、`alert_silences`、`investigation_reports` 均未读；`system_settings` 可能覆盖 `prom.*`/日志后端/LLM 默认模型；现有指标为进程启动后累计（重启清零），不能当历史总量。需要授权只读账号/最小权限 API（查询语句见 Track 1 §10.2；不读 secret/endpoint 全文/PII 原文）。
- **[缺口] 峰值与压测参数**：仅 24h/7.3d 观测；无长期趋势、无 2× 压测；M5 前按 M0 实测基线、峰值、两倍峰值在隔离环境压测并记录单副本资源、数据库等待、连接预算、队列年龄和失败数。

## 7. 权限与可见域基线

### 7.1 权限矩阵摘要 [代码结论]

认证链：`/api` 保护组 = `auth.Middleware`（JWT，HS256，Claims 含 `user_id/email/role/is_superuser/kind/scopes/token_id/tenant_id`；`isSuper=IsSuperuser||Role=="admin"`；tenant 归一 `default`/非法 401）→ `authscope.Middleware`（仅约束 `Kind=api` 机器令牌）→ handler。`authzmw`（casbin）**未接入** alert/federation/alertbinding/report；`authzmw` 注释提到的 `alert:rule`/`alert:incident` 对象不存在。全局 `AuditMiddleware` 只在 handler 显式 `SetAuditEvent` 时记录（不自动捕获写请求/认证失败；payload 自由 JSON，业务自行脱敏；写失败仅 warn）。

| 路由族（`/api` 前缀） | 认证 | 角色/权限 | 机器 scope / 可调用 | Caller/租户/来源范围 | 审计 |
| --- | --- | --- | --- | --- | --- |
| `GET /v1/alerts/incidents`、`/{id}`、`/{id}/events`、`/{id}/investigation`、`/runtime-info` | JWT | 任意登录角色（含 viewer） | `alerts:read`，机器可读 | **不按 Caller/租户/来源过滤**；`query` 被忽略；page_size 默认 20（HTTP 支持 page/page_size 但清单未列） | 无 |
| `GET /v1/alerts/incidents/{id}/investigation/{reportID}/evidence/{sourceID}` | JWT | 任意登录 + 报告会话 owner 或 `Role=="admin"`（自动调查 owner=0 → 仅 admin） | 不在清单，列入 exclusions | incident 未限域；证据校验 report/source/session | 无 |
| `POST /v1/alerts/incidents/{id}/ack`、`/resolve`、`/silence` | JWT | **任意已认证角色（含 viewer），后端无角色校验** | 不在清单，excluded | 仅写 operator；无归属/来源/租户校验；silence 按 device+rule 建全局静默 | 有（含 note/until/reason） |
| `POST /v1/alerts/incidents/{id}/investigation` | JWT | **任意已认证角色**；无审计 | 清单 `alerts:execute`，machine mutation 不在白名单 → 机器 403；external MCP admin PAT+审批可调 | 未限域；ForceEnqueue 硬删旧报告/可停 worker | **无** |
| `GET /v1/alert-rules*`、`GET /v1/notification-channels*` | JWT | 任意登录 | `alert-rules:read`/`notifications:read`，机器可读 | 无 Caller 过滤 | 无 |
| `POST/PUT/DELETE /v1/alert-rules*`、`/notification-channels*` | JWT | `Role=="admin"`（不含 IsSuperuser） | exclusions；机器 403 | 无归属校验；被 pin 的渠道禁删 | 有（create/update/enabled/delete） |
| `POST /v1/alert-rules/preview` | JWT | `Role=="admin"`（handler）但清单标 `alert-rules:read` + 机器可读 → 机器 token 被 authscope 放行后 handler 403；external MCP `call_api_read` 可调 | 契约不一致 | 无状态，10s 超时 | 无 |
| `POST /v1/notification-channels/{id}/test` | JWT | admin | 清单 `notifications:execute`；机器 403；MCP 可写（审批） | 绕过全局 NOTIFY_ENABLED 真实外发一条 info 测试消息 | **无** |
| `GET /v1/federation/alerts`、`/alerts/my`、`/alerts/stats`、`/tickets*`、`/columns`、`/center-filters/summaries`、`/ci/{ciId}/alerts`、`/ci/{ciId}/tickets` | JWT | 任意登录用户（viewer 可读） | 全部在 exclusions，无 MCP 工具 | fleet 共享缓存；`connection_id` 可选任一已配连接；`my` 仅 IAM 身份便利过滤，非授权边界；CI 透传调用者 JWT | 无 |
| `/v1/federation/connections*`（含 health/test/reveal）、`/mappings*`、`/center-filters`、`/columns` PUT、`/field-paths` 等 | JWT | admin（`IsSuperuser\|\|Role=="admin"`） | 全部 excluded | `reveal` 返回明文凭据且**无审计**；连接可配 POST/任意 `api_path`；写配置多数有审计 | 部分 |
| `/v1/alert-bindings`（预览/样例/能力/CRUD/publish/rollback/test-send/versions/forms fields） | JWT | admin（`IsSuperuser\|\|Role=="admin"`） | 全部 excluded，无 MCP | `test-send` 真实建单；`preview`/`sample` 不审计；`test-send`/publish 等有审计 | 部分 |
| `GET /v1/alert-bindings/sync` | **仅机器** | `Kind=="api"` 且 scope `alert-bindings:read`；用户 JWT（含 admin）403 | 清单 `alert-bindings:read` | ETag/304 快照，含 disabled binding；不含凭据 | 无 |
| `/v1/reports*`、`/report-schedules*`、`/tasks*`、`/r/{token}` | JWT | 任意登录读；写拒绝 viewer（user/admin）；`/r/{token}` 无鉴权公开分享（30d token） | 读机器可读；mutation 不在机器白名单；MCP `call_api_write` 可调；share 在 exclusions | 报表列表/详情不按 Caller/租户/来源过滤；`report-schedules` 列表仅 viewer 按 owner 过滤（`all = role != viewer`），admin/user 均可见全部；按 id 的 GET/PUT/DELETE/toggle/run-now 未见 owner 校验（既有风险，需专项确认）；facts 直接 SQL `alert_incidents` 无 source/tenant 过滤 | 部分 |
| 外部 MCP 专用工具 | PAT | `get_incident_detail`（alerts:read）、`update_incident`（alerts:read+write，mutation+审批）、`get/query_alert_rules`、`manage_alert_rule`；通用 `call_api_read/write` 需 owner admin；写操作默认审批，5 个已审核低风险动作直接执行（`post_topology_nodes`、`post_topology_relations`、`post_chat_sessions`、仅改 name 的 `patch_topology_nodes_id`、仅改 title 的 `patch_chat_sessions_id`）；`POST investigation` 仍需审批 | — | `update_incident` 走同一 service（无角色检查）；`POST investigation` 未进 exclusions，admin PAT 可经 `call_api_write` + 审批触发；输出 128KiB 截断 + `sanitize()` 但 `labels` 原样保留 | — |
| 聊天 AIOps 工具 | 同上 + 聊天权限 | `query_incidents`（schema 仅 info/warning/critical，传 important/disaster 报 invalid）、`get_incident_detail`、`correlate_incident`、`query_alert_rules` 均 read；`draft/apply_config_change`（apply 需 admin+confirmed+hash） | — | 所有告警工具不按 Caller/租户过滤；viewer 工具包按 Class 过滤只保留 read | — |
| AK/SK 与机器令牌 | `POST /v1/auth/aksk/token` 公开（AK/SK 即认证，IP/AK 节流；owner 需活跃 admin；15m JWT，无 refresh） | 机器 JWT `Role=api, Kind=api, IsSuperuser=false, TenantID=owner.TenantID` | 读操作默认机器可读（除 IAM/users/settings/secrets/credentials/approvals/webshell 等拒绝前缀）；Manager 写白名单仅 infra-sync 2 个；scopes 见下 | `alerts:read/write/execute`、`alert-rules:read/write/delete`、`notifications:read/write/delete/execute`、`alert-bindings:read`、`reports:*` 等为 API 凭据 scope，不等于人类值班权限 | — |

### 7.2 Caller 限域与角色缺口

- **Caller 被忽略** [代码结论]：`service.ListIncidents/CountIncidents/GetIncident/ListIncidentEvents` 接收 `Caller` 但忽略；repo 查询仅 status/severity/rule/device/limit/offset；`alert_incidents` 无 `tenant_id`、无 `source_type` 索引；`service.Incident` DTO 不含 `source_type`/`raw_severity`/`level`/`current_episode_id`/`source_state`/`case_id`；`query` 参数在 service 被丢弃；列表与 total 只按 status/severity 精确匹配。`Incident.Scope/ScopeType` 是规则作用域（host/global/monitoring_pipeline），不是租户。
- **角色模型** [代码结论]：IAM 系统角色仅 `admin`/`user`/`viewer`；组织成员 `org_admin/member/viewer`；casbin 种子策略对象含通配 `*`（`org_admin {*,*,*}`、`member {*,*,read/write}`、`viewer {*,*,read}`），无专门 `alert:*` 对象，且 `authzmw` 未接入告警/联邦/绑定/报表路由（当前无细粒度 RBAC）；无 `on-call`、`告警管理员`、`业务核验人`、`主管` 或细粒度 `alerts:write_incident`；前端 `canMutate = role==="admin"||role==="user"` 仅隐藏按钮（`web/src/store/me.ts` 105-116）；后端 ack/resolve/silence/POST investigation 未校验角色。管理员判定也不一致：alert handler 只看 `Role=="admin"`（`server/alert/http.go` 948-959），federation/binding/CMDB link 允许 `IsSuperuser||Role=="admin"`。
- **机器 API 默认面偏宽** [代码结论]：持有 `alerts:read`/`alert-rules:read`/`notifications:read`/`reports:read` 的 AK/SK 机器令牌可在无 Caller 限域下读全局告警/事件/调查/规则/渠道/报表；Manager 写仅 infra-sync 2 个；`/v1/federation/*`、`/v1/alert-bindings/*`、`/v1/observability/ci-*` 在 `api_exclusions.json`（仅测试用，不是运行时 ACL；运行时由 catalog + scope + MachineCallable 决定）。
- **新增接口权限建议** [合成/建议]：遵循 RFC-014 §6.3“若现网无独立处置授权，新增写入口默认仅管理员，不改原生接口原权限”。M1 新 webhook 使用独立来源凭据（常量时间比较、可轮换、仅接收），不复用 AK/SK scope；新 case/control/episode 写入口默认 admin-only 或新增细粒度权限；把现有 native ack/resolve/silence 的 viewer 缺口作为独立安全修复项评估（改动既有权限需评审/公告）；统一管理判定；新接口默认不进入 `api_catalog.json` 或显式加入 exclusions + 测试；审计覆盖状态变化、人工改判、策略变更、拒绝与证据访问，不记原始载荷/认证头/个人敏感信息；把 `TestChannel`/`test-send` 视为真实外发/建单动作并结合限流与二次确认。
- **CMDB 后台只读身份** [代码结论 + 现场观测]：`NEXUS_HILBERT_CMDB_SERVICE_READ` 默认 `false`；集群 ConfigMap/Manager env 均无该键 → **当前关闭**；代码支持显式开启后签发 `Kind=api, TokenID=aiops-service, Scopes=[cmdb:read], TenantID=default` 的 1 分钟短期令牌调 `POST /v1/cmdb/identities/resolve`；CMDB 当前 `NEXUS_HILBERT_CMDB_ACL_MODE=off`、`acl_policy_version=0`、`audit_write_errors_total=0`；`NEXUS_HILBERT_CMDB_API_URL` 已设。M2 资源解析在未开启前应 fail-closed/显示缺口；开启前须确认仅 `default` 域来源且目标 CI 属于该域；解析成功也须按当前用户权限重验目标 CI 的读取/影响面权限，不能把后台读到的名称/关系/责任人直接暴露给低权限用户；建议记录低基数 trace/metric，不写 token 到日志。
- **API 清单/文档不一致** [代码结论]：`post_alert_rules_preview` scope `alert-rules:read` 与 handler admin-only 冲突；`get_alerts_incidents` 缺 `page/page_size`、含被忽略的 `query`；`events` 缺 `limit`；`channels` 缺分页；`post_alerts_incidents_id_investigation` 未进 exclusions；`deploy/install/README.md`/compose 仍写 `NOTIFY_ENABLED=false`、默认 `log`（代码默认 true/空，log sender 已删除）；`cmd/nexus-hilbert/http.go:128` 称 AuditMiddleware 自动捕获写/认证失败已过时；ADR-037/038 仍称 CMDB 后台 fail-closed、不引入服务账号，已被可选 `SERVICE_READ` 补充；`federation-sources.md` 未说明 admin 用户 JWT 不能调 sync。建议在 M1 1.1/1.4 前统一 API 清单与文档。

### 7.3 Proto / UI severity 契约与 M1 1.1 影响面

- **当前契约** [代码结论]：Proto `AlertSeverity` 仅 `UNSPECIFIED=0, INFO=1, WARNING=2, CRITICAL=3`（`api/manager/alert/v1/alert.proto:16-21`）；`AlertService` 仅 List/Get/Ack/Resolve；`api/gen/` 被 `.gitignore:61` 忽略，仓库无 `alert.pb.go`/无 `alertv1` import → proto 当前仅契约未接线。HTTP 用字符串，规则/告警 `severity` 为自由字符串，规则保存/预览/firing 只校验非空（`service/alert/service.go` 743-760、`usecase.go` 787-789/1672-1674），无枚举/大小写/五级校验。`notify.Severity` 仅三级（`internal/pkg/notify/notify.go` 13-20）。
- **逐处现状**：通知路由 `severityRank` 仅 critical=3/warning=2/info=1/其他=0（`biz/alert/router.go` 146-161）；工作流 `severityRank` 为 info=0/warning=1/error=2/critical=3，未知=0 → `important/disaster` 被 `min_severity>=warning` 拒绝（`biz/flow/dispatcher.go` 89-112）；结构化调查 `severityAtLeast`：critical/crit/page=4、error/high=3、warning/warn=2、info/notice=1、debug=0、**默认 2（warning）** → disaster/important 按 warning 处理，`MinSeverity=critical` 时误拦（`investigator/usecase.go` 832-848）；legacy 初查无门槛；联邦 `severitiesFor` 仅 critical/warning/info（`federation/usecase_center.go` 610-616）；`query_incidents` schema/校验仅三级（`aiops/tools/query_incidents.go` 29-45、160-166）；`config_tools.go` draft schema 仅三级（530）；`facts.go` `severityRank` 仅三级、`applySeverityScope` 未知 `SeverityMin` 直接不过滤（45、429-444）；前端 `AlertRules.tsx` 966-988、`alerts/NativeAlerts.tsx` 35-40/205-214/512-522、`alerts/ExternalAlertsPanel.tsx` 25-39、`IncidentDetail.tsx` 1303-1314、`Dashboard.tsx` 855-878（未知等级一律计 info）、`ReportContent.tsx` 179、`FlowEditor.tsx` 242 均三级；`web/src/api/alerts.ts` 3-4 类型含 `| string`。
- **M1 1.1 触碰点**（计划列出：通知类型、规则校验/预览、渠道门槛、工作流、调查门槛、联邦统计、聊天查询工具、Proto、客户端、规则编辑器；[代码结论] 仅改这些会漏掉）：`internal/manager/biz/alert/router.go`、`internal/manager/data/report/store/facts.go`、`internal/manager/biz/aiops/tools/config_tools.go`、`web/src/pages/alerts/NativeAlerts.tsx`、`ExternalAlertsPanel.tsx`、`IncidentDetail.tsx`、`Dashboard.tsx`、`ReportContent.tsx`、`FlowEditor.tsx`；以及渠道过滤 `match_severity_min`/`match_scope_types` 无 API/UI 写入入口、`notifications` 端点无这些字段。建议新增共享受控五级映射（`info<warning<important<critical<disaster`，`none` 不进业务 enum/排序/默认值），保留旧值 `info/warning/critical` 与历史 `error/high` 别名显式映射，旧事件快照不回填；Proto 保留 0–3 并追加 `important=4/disaster=5`（`none` 不占 unspecified），先升级所有读写端再开放新增等级写入。

## 8. 未核实项、缺口与阻塞

> 以下缺口均不得在 M0 验收中判为通过。状态：`[缺口]` = 无证据/未授权取得；`[未核实]` = 有代码/部分观测但未证明；`[风险]` = 已观测到风险行为但未改变现场。

| ID | 缺口/未核实项 | 证据（现场/代码） | 对 M1 的影响 | 建议负责角色 | 最佳实践默认 / 下一步 |
| --- | --- | --- | --- | --- | --- |
| G-01 | Alertmanager receiver 真实 URL host+path 被 `/api/v2/status` 掩码为 `<secret>`；`dingtalk_webhook*`/`email` 历史用途不明；`blackhole` 是否真正送达 Morse 无 per-receiver 指标 | [现场观测 16:27:16Z、16:35:54Z]；[代码结论] Morse 端点存在但无对应 `dingtalk_webhook*`/邮件端点 | 无法证明 `nxmorse_send_to_*` ↔ Morse 路径映射；无法验证原路径与 `blackhole` 行为；“原链路差异 0”缺关键证据 | 监控 + Morse 维护者 | 受控环境只核对 host+path（不输出 query/userinfo/凭据）并脱敏记录；为每个 receiver 建立可验证端点/计数；先保留原 receiver 与路由不动 |
| G-02 | 生产 binding 快照不可见：`/bindings/status` 需 read key；Morse 日志显示 LKG 保存失败 20 次、可能仍为 seed；`fields_mapping.json` 仍用 `cmdb_*` 而现场标签为 `ci_*`；Hilbert 已发布 binding/版本未知 | [现场观测 16:32–16:36Z]；[代码结论] `nexus-morse/app/services/binding_sync.py:315-430`、`nexus-morse/app/services/binding_seed.py:1-229`、`nexus-morse/app/services/binding_runtime.py:25-71` | yidaflow 建单/更新/字段填充、接收人与覆盖率不可知；测试发送可能使用旧版本或 seed；不能据 `test-send` 证明已发布版本生效 | Morse 维护者 + 平台 + 业务负责人 | 授权只读核对 `/bindings/status`（source/revision/bindings）与 Hilbert active binding；保存脱敏 revision 证据；用 Morse `preview` 离线比对全部样本匹配；确认 product/service/owner/SLA 字段已从 `cmdb_*` 迁到 `ci_*` 或明确缺口 |
| G-03 | Morse Mongo 当前不可达；`alert_instances` 实际行数、`alert_id` 重复、索引是否仍为部分唯一、旧唯一索引 `idx_fingerprint_startsat` 是否已退役、旧文档缺 `alert_id`、后台建索引静默失败与并发首写 500 风险、BSON 毫秒精度、`events`/`notifications` 分布、旧文档占比、LKG 文档、集合大小/TTL 均不可见 | [现场观测 16:27–16:36Z]（500/Mongo timeout）；[代码结论] `nexus-morse/app/services/alert_instance.py:128-206`、`nexus-morse/app/database/indexes.py:71-135`、`nexus-morse/app/api/v1/endpoints/metrics.py:1-50` | 无法建立原链路正常态、Morse 行对账、重复/索引风险基线；无法验证 `source` 为 `seed`/`lkg`/`synced` 中哪一种 | Morse 维护者 + DBA | 先恢复 Mongo 访问（只读诊断拓扑/网络/凭据/容量）；只读 `db.stats()`、`getIndexes()`、按 `alert_id`/`sources`/`status`/时间抽样计数；确认 `idx_alert_id` 唯一且旧索引已退役；建立备份与 TTL/归档策略（建议原始告警 90–180 天，待确认） |
| G-04 | 原通知正常态基线缺失：当前 24h 失败率 98.1%、8–9 次重试放大为 28k 请求/日；`blackhole` 送达未证明；6 次累计 `other` 失败无法归因；Morse 失败根因仅在响应体看到 Mongo 超时 | [现场观测] AM 日志/metrics；Morse 日志 | M1 无法用故障态数值设计容量或判定“原链路不退化”；需先恢复再测 | 监控 + Morse 维护者 | 恢复 Mongo 后连续记录 24–72h `alertmanager_notifications*`、Morse 入库/发送/宜搭计数与失败率；不为容量设计使用故障放大值；M1 验收前复测并保存正常态基线 |
| G-05 | `SystemLoadHigh` `health=err`（duplicate series/many-to-many），Prometheus `/alerts` 仍 firing 但 Alertmanager 无；重复序列精确来源（远程写 vs 抓取侧）未从 TSDB 内部证明；`PrometheusRuleFailures` firing；规则求值失败全部来自 `linux-server-resources` 组 | [现场观测 16:26–16:38Z、16:33–16:35Z 日志、count 探针] | 回放/对账会误计 stale firing；接入健康与规则质量受影响 | 监控/Prometheus 规则维护者 | 隔离环境验证去重/过滤 job-less 源（如限 `job=~"node-linux\|node-exporter"` 或先按 `(instance,job)` 聚合 `node_uname_info`）；修复后确认 health 与 AM 接收；把 `rule health=err` 纳入接入健康；把当前 stale firing 记为已知例外，不直接回放计故障 |
| G-06 | 标签来源/来源绑定缺口：无 `cluster` 标签（0/219、0/48）；`environment` 来自 Consul `ci_environment`；两个 Prometheus 来源共用同一 AM；job-less 远程写混合标签（`DiskCapacityCritical`、`GenericServiceDown`）；`librenms` 用旧 `mon_*`；`vmware`/`consul-prometheus-scrape` 缺显式 env relabel；`vmware` 用旧 `mon_*` drop；`kps-additional-scrape-configs` 内容未读 | [现场观测] Track 4 §5、Track 5 §8；[代码结论] `remote_write_scraper.go:364-386`、`scrape.go:193-212` | 接入设计/RFC 的 `cluster="prod-a"` 与 `severity` 示例无法直接命中；按静态标签或单来源模拟会漏/错；来源鉴权不能靠标签 | 监控 + 平台后端 | 定义规范 `cluster_uid`（如 `kube-system` UID 或安装生成值）并在接入配置白名单绑定；由服务端配置逻辑来源/环境/集群范围，多集群来源标签无法唯一映射时隔离；为每个规则族核对最终标签并纳入回放；不以 `environment` 推集群；评估 `librenms`/`vmware` 标签与旧/新前缀统一 |
| G-07 | 159 条规则缺 `category/signal/actionable/alert_name_cn`；60 条扩展规则 `alert_name_cn` 仅 47 个去重；7 组 Linux/Windows 静态标签完全相同；无任何 `alertname` 多 `level`，12 条 inhibit 当前不可达且 `equal` 含 `alertname`；`group_by=["alertname"]` 可能混合环境/实例 | [现场观测] Track 4 §1、§2.4；[合成] 路由/抑制枚举 | 业务分类/信号选择/优先级解释不完整；去重与抑制语义需明确；M1 验收“规则清单 100% 责任”与分类要求未达 | 规则负责人 + 监控 + 业务 | 逐条补齐 159 条规则的分类与 `actionable`；复核变更/新增规则；去重必须用完整最终标签集；复核 inhibit 意图（若原意跨规则抑制，`equal` 不应含 `alertname`）；不要在 M0/M1 顺带修改生产路由规则，变更走独立评审 |
| G-08 | 路由配置异常：route #5 死分支、4 个未引用 receiver、根 receiver 不可达、无 `severity`/`cluster` matcher、无 `continue:true`；API 不暴露 `groupKey`，`routeLabels` 字段存在但当前 26 组均为空 `{}`（未配置 route labels）；无变更前后历史命中集快照；`silences=0` 仅快照 | [现场观测] Track 4 §2–§4；[合成] 真值表 | 新增同级 `continue:true` 分支可能改变依赖父级兜底的通知；分组拆分与静默/抑制未实测；不能证明“原路径不变” | 监控 + 平台后端 | 保留当前配置/命中集副本作为对照；M1 用真实最终标签对变更前后逐组合比对（含父级兜底/嵌套/静默/抑制/恢复）；在真实 webhook 中记录 `groupKey` 与 `routeLabels`；死分支/未用 receiver/抑制规则的处理单列为独立变更评审 |
| G-09 | 共享可见域无法确认：`org:<id>` 租户可能、admin 可跨租户；告警表无 `tenant_id`；`Caller` 被忽略；CMDB ACL `off`；无 tenant/domain 配置键 | [代码结论] Track 6 §3；[现场观测 16:27:43Z] | RFC-014 §6.2 / 计划 2.5 前置不成立；若提升到共享 `alert_incidents` 可能造成跨可见域泄露 | 服务负责人 + 安全负责人 + 平台 | 书面确认所有获权用户 `tenant_id=default` 且无 org 成员/跨租户使用，并以不含个人数据的聚合统计佐证；未确认前仅离线/隔离影子；禁止把非 default 范围退回 default；若存在多域先补归属/访问隔离改造 |
| G-10 | 原生 DB 事实不可见：`alert_rules` 实际启用集（约 10 条 metric_raw 推断，`swap_high` 与 seed 默认不一致）、`notification_channels`（为何 0 通知事件）、`alert_incidents/events/deliveries`、`alert_silences`、`flows`/`flow_runs`、`investigation_reports`、`system_settings` 覆盖值均未读 | [现场观测] manager 指标；[代码结论] Track 1 §10；无 DB 凭据 | 原生承载的副作用、工作流/调查真实数量、通知渠道、规则阈值无法核实；1.2 来源保护缺少真实数据验证 | 平台/DBA | 授权只读账号/最小权限 API，按 Track 1 §10.2 的 SQL 做同一 UTC 窗口聚合（不读 config_json/secret/PII 原文）；区分进程指标（重启清零）与 DB 历史；在 M1 1.2 前记录原生规则/渠道/流程/静默基线 |
| G-11 | 告警域无细粒度 RBAC；viewer JWT 可调用 ack/resolve/silence/POST investigation；无 on-call/verifier/alert-admin 角色；管理员判定不一致；手动调查/渠道测试/证据读取无审计；`query` 被忽略；清单参数/权限不一致（preview、page、limit、investigation POST 可经 MCP） | [代码结论] Track 6 §1–§2、§6.3 | M1 1.2/1.4 若复用现有路由/权限会暴露未授权写与 LLM 花费；新接口的权限边界不清 | 平台后端 + 安全 | 新 webhook/控制/镜像写入口默认 admin-only 或新增细粒度权限；现有 viewer 写缺口作为独立安全修复项评审（不静默收紧/放宽）；统一 `IsSuperuser\|\|admin`；补角色矩阵测试；审计覆盖写动作/拒绝/证据访问；新接口默认不进 catalog 或加入 exclusions；修正清单参数与 scope |
| G-12 | 联邦/绑定/外部视图风险：任意登录用户可读全量外部告警；`connection_id` 可选；`method` 可 POST/任意路径；`reveal` 无审计；`test-send` 无限流/开关/幂等且不校验 enabled/Morse 同步版本；`preview` 用草稿而 `test-send` 用已发布版本；外部详情显示完整原始 JSON；Morse `/metrics` 无认证返回原始文档；`/database/alerts` 过滤无白名单；无请求大小/限流 | [代码结论] Track 2/3；[现场观测] Track 5 | 可能误写、真实建单、PII/凭据暴露；回放/测试禁用项多 | 平台后端 + Morse 维护者 + 安全 | 评估收窄 federation 连接为 GET/只读路径白名单；为 `test-send` 加默认关闭开关、限流、幂等/确认（不用于压测）；外部视图字段白名单与按权限最小化；保护 `/metrics` 与 `/database/alerts`（鉴权/字段白名单/时间范围）；文档修正 `preview`/`test-send` 语义 |
| G-13 | CMDB 后台只读身份默认关闭且集群未启用；CMDB API 无凭据 401；`CMDB_ACL_MODE=off`；219 条规则投影覆盖率无法从活跃告警推断；`NEXUS_HILBERT_CMDB_SERVICE_READ` 未设 | [代码结论] `config.go:101-105,649`、`cmdb_wiring.go:20-34`、`client.go:113-129`；[现场观测 16:27:43Z、16:28:56Z、16:33:59Z] | M2 资源解析若现在实现会 fail-closed/缺数据；开启后若未确认 default 域/ACL 可能扩大暴露 | 平台 + CMDB + 安全 | 共享域确认前保持关闭；确认后仅对 default 域启用 `cmdb:read` 1 分钟服务身份，独立审计/低基数指标；解析成功后再按当前用户权限重验目标 CI；用授权 CMDB 只读导出（去 PII）按 219 条规则逐一核对“规则表达式→job→目标标签→ci_uuid→CI”覆盖率；不绕过 ACL |
| G-14 | 组织事实（0.3）多数未确认：试点服务/规则清单与 100% 责任人、服务关键度（CMDB 标签部分覆盖）、冗余角色、关键交易阈值、核验人/on-call、允许中断窗口、回退负责人、数据保留要求 | [现场观测] Track 5 §7；[缺口] | 试点范围与 100% 责任覆盖率未达；P0–P4 判定缺少业务依据；变更/回滚无具名责任人 | 监控 + Morse + 平台 + 业务负责人 + 值班 + 安全 | 按 §6.2 表召开评审并记录；未确认前采用保守默认（未知影响 P2/P3；原路径中断窗口 0；单副本假设无 HA；无独立业务证据不自动 P0/P1）；保留要求建议原始事件 30d、实例/事件 90–180d、报告 180–365d、审计 180d，待书面确认 |
| G-15 | 认领/恢复耗时无指标；调查次数/成功率/失败原因/每调查模型用量/货币成本无指标或归属；进程级 LLM 用量含聊天/调查/提取器；`ai_initial_diagnosis` 不进 `alert_events_total`；启动补查是否执行/派出/丢弃未知 | [现场观测] manager/Hilbert Prom；[代码结论] Track 1 §5、§10 | 无法建立值班基线、无法验证预算与调查成功率；M4 预算只能取设计初始值 | 值班负责人 + 平台 + AI | 授权 SQL 聚合 `alert_incidents` 与 `investigation_reports`（耗时/tool_call_count/状态）；按 `chat_sessions.kind='investigation'` + `audit_session_id` 聚合 token；供应商账单导出成本；M4 前补低基数 histogram/counter 与按案预算；模型日预算默认 0（无限）且仅覆盖 graph 主循环，需在 M4 前修正并跨副本共享 |
| G-16 | 容量/备份/保留未知：MySQL `max_connections` 推断 151 且无 exporter 覆盖；CMDB pool 未导出；PVC 实际占用不可靠；无备份/PITR/快照证据；KPS Prometheus emptyDir/90d/size 0/约 18 天耗尽风险；仅 7.3 天 Prom 历史；峰值/2x 未测；Morse Mongo 池/大小未知；`alert_*` 无保留清理 | [现场观测] Track 5 §3–§6；[合成] 推算 | 多副本连接预算可能超限；压测/扩展无峰值依据；升级/故障可能丢失 TSDB/MySQL/Mongo 数据；M2/M3 数据量增长不可控 | DBA + 平台 + 监控 + Morse 维护者 | 授权只读 `SHOW VARIABLES LIKE 'max_connections'` 与 `Max_used_connections`；导 CMDB pool；按 `副本数×50 + CMDB×20 + 余量` 预算（当前 1 Manager 安全、2 副本偏紧、3 副本超限）；KPS Prometheus 配置持久卷/retention.size/远程存储并评审降基数；MySQL/Mongo/Prom/AM 备份与恢复演练；Mongo 恢复后记录 7–14 天后再压测；定义 Hilbert 告警/报告保留清理 |
| G-17 | 部署版本可追溯性：Hilbert 镜像 `cache-model-20261229` 与 `52c6967d` 对应关系未核实；Morse 部署 `v2.1.3` 对应未提交工作区改动、HEAD 仍写 v2.1.2、`/version` 返回 `2.0.5`；image digest 与源码未做逐字节核对 | [现场观测 16:27:18Z]；[代码结论] `git status`、`pyproject.toml`、Track 3 §8.2 | 无法证明被测镜像=代码基线；M1 兼容版本覆盖/回退缺乏可复现依据 | 平台 + Morse 维护者 | M1 前提交/tag v2.1.3 改动并修正版本号；发布记录 image digest 与 git SHA；M1 在所有读写副本部署有明确 SHA 的兼容版本后再加影子路由；保存旧镜像 digest 便于回退 |
| G-18 | 安全边界/Secret 未核实：`kps-additional-scrape-configs` 与 receiver 凭据未读；Prom/AM ingress 无鉴权；Prom `admin-api`/`lifecycle`/`remote-write` 开启；AM status 暴露 config；owner PII 进 TSDB/AM；无 NetworkPolicy；RBAC/SA 未审计；CMDB ACL off | [现场观测] Track 5 §8.4/§9；[代码结论] | 凭据/PII 暴露面；接入凭据与来源绑定缺安全基线；可能误用现有 admin/remote-write | 安全 + 平台 + 监控 | 收敛 ingress 来源/加认证/NetworkPolicy；关闭非必要 admin/lifecycle；评审 remote-write 鉴权；PII 标签最小化/清理走独立安全变更；webhook token 与现出站 AM 凭据完全分开、Secret 注入、常量时间比较、轮换流程、不记日志/审计；审计 RBAC/SA 最小权限 |
| G-19 | 分组/静默/抑制/恢复语义未实测：AM 不暴露 `groupKey`；同 alertname 因路由不同拆组；inhibit 当前不可达；silences=0 仅快照且 AM 重启丢状态（emptyDir）；Hilbert 静默 `silenced_until=now`、`MatchersJSON` 不参与、global scope 通配、无取消 API、过期不回 open；`BuiltinInhibitor` legacy key 很可能不生效 | [现场观测] Track 4 §2.4/§4；[代码结论] `usecase.go` 177-236/1626-1663、`inhibit.go` 43-59、`store/repo.go` 169-170 | M1 影子对账/静默抑制回放、M2 拒绝镜像旧静默、恢复语义无法验证；Hilbert 原生静默可能误伤全局 | 监控 + 平台后端 | M1 在真实影子 webhook 记录 `groupKey`/routeLabels；保留 AM silence/inhibit 配置；M2 前修复或明确 Hilbert 静默语义（按设备/规则精确匹配、`silenced_until=endsAt`、取消入口、过期状态）；镜像拒绝旧全局静默与逐条调查；复核内置抑制 key 与 seed 规则 |
| G-20 | 样本与验证限制：仅合成；无真实 firing/resolved 配对、无 Morse 实际文档、无生产 binding 快照；HA 并发为合成；RFC 对 duplicate/stale 与历史 resolved 桶未钉死；控制宽限期未固定；1MiB/500 条冲突；UI 真实浏览器/中英文/深浅主题未验证；PRD-013 §4.1 仍有缺口（见 §5.4）；未读 manager/Morse 日志（除计数）；`query` 忽略、UI `/alerts/incidents` 路由缺失 | [合成] Task B；[代码结论] Track 1/6；[缺口] | 不能以样本通过替代现场对账；M1 实现前若不钉死桶/宽限期会产生预期分歧；UI 验收未做 | 平台 + QA + 值班 | 保存一对真实脱敏 firing/resolved 载荷与 Morse 实际文档（授权后）作为字段对账 fixture；在 RFC/测试中钉死 duplicate/stale、历史 resolved、控制宽限期/重复间隔；统一“500 条或 1 MiB 任一先到”与标签白名单；M1 UI 做真实浏览器尺寸/主题验收；以现场对账 + 合成回归双轨验收 |
| G-21 | 既有非相关故障与未知 4xx：edge-metrics-scraper 0/1、edge-kube-state-metrics ImagePullBackOff、vaultwarden 0/1（228 重启）；manager `GET /alerts/incidents` 58 次 4xx 原因未知；Morse pod 15:20Z 重启/启动；历史告警/事件缺失 | [现场观测] Track 5 §2.1/§9、Track 1 §0 | 变更监控中可能误归因；M1 前后对比需排除基线噪声 | 平台 + 值班 | 将上述列为 M0 既有故障并单独跟踪；M1 变更前后按组件/接口对比错误率与重启；排查 4xx 来源（权限/参数/404）不改变现有行为 |
| G-22 | 文档/指标/API 漂移：`deploy/install/README.md`/compose 通知默认值陈旧；`http.go:128` 审计注释过时；ADR-037/038 未标注 service read；`federation-sources.md` 未说明 admin JWT 不能 sync；`alert_events_total` 带任意 `rule` 高基数；`nexus_hilbert_alert_eval_ticks_total` 死代码；`alert_events_total` 不含 legacy 初查（`alert_events` 表已有 `ai_initial_diagnosis` 行）；旧列表/报表/工作流/工具无 source 过滤；Morse `/metrics` 非 Prometheus 格式 | [代码结论] Track 1/2/6；[现场观测] | 运维/实施人员被误导；镜像事件若复用 metric 会污染自观测；MCP/报表/聊天可能暴露镜像 | 文档负责人 + 平台 + Morse 维护者 | M1 PR 同步更新部署文档/注释/ADR 注记/API 清单；镜像事件指标统一映射 `prometheus_external` 并核查自观测规则；在 1.2 完成旧查询/报表/MCP/工具的原生范围过滤；修正 UI `/alerts/incidents` 路由/跳转 |

## 9. 对 M1 的前置建议（最佳实践，未应用）

> 以下均为 [合成/建议]，未改变现场或仓库；是否采纳、由谁实施需负责人确认。M1 启动前应先补齐 §8 阻塞项，而非带着假设直接加路由。**M1 新会话建议阅读顺序**：`AGENTS.md` → [开发入口](../aiops-alert-center.md) → [实施计划](../plans/2026-12-29-aiops-alert-center.md) → 本文 §7/§8/§9/§10 → [HLD-004](../../design/HLD-004-aiops-alert-center.md) / [接入设计](2026-12-29-prometheus-alertmanager-ingest-design.md) / [RFC-014](../../rfc/RFC-014-aiops-alert-center.md) / [PRD-013](../../requirements/PRD-013-aiops-alert-center.md)；固定样本用 [replay-rule-matrix.json](2026-12-30-aiops-m0-replay-rule-matrix.json) 与 [replay-cases.json](2026-12-30-aiops-m0-replay-cases.json)，先补证再动路由。

1. **保留原路由与命中集，先证明再新增。** 保存当前 Alertmanager 路由树（含 matcher、分组、`group_wait/group_interval/repeat_interval`、`send_resolved`、`continue`）与 189/288 真值表、48 条活动对账作为基线；新增只做同级 `continue:true` 分支，插在对应匹配项之前，不改原 receiver/匹配/分组/恢复设置；不要替换整棵树或依赖根兜底。对四类真实最终标签形态（Consul prod 1/1、非 prod/flags 0/缺失；标准 K8s 无 level；远程写 job-less；外部 `nexus-hilbert-prometheus`）逐一比对变更前后命中集，要求差异为 0；任何依赖父级兜底的路径未验证前不接入该范围。`[合成/建议]`
2. **补齐可信来源、集群与标签契约，不从标签推断权限。** 选定规范 `cluster_uid`（可用 `kube-system` UID 或安装生成值并持久化），由接入配置白名单绑定 `domain_id/origin_id/environment/cluster_uid`；需要按集群分流时通过服务端来源绑定或可信 relabel/Alertmanager 配置生成 `cluster` 等标签，不能从 `environment` 推断。一个 Alertmanager 汇集多集群而标签无法唯一映射时隔离该项；KPS Alertmanager 有 KPS Prometheus 与 Hilbert 自建 Prometheus 两个来源，来源必须由服务端配置绑定而不是从 `prometheus`/`source` 标签猜。`[合成/建议]`
3. **显式决策 159 条无 level 规则、死分支与未用 receiver。** 当前 159 条规则（含 7 info、41 critical、109 warning）恒落 `blackhole`，其中 `KubeNodeNotReady` 等是 HLD §3.1 样例；M1 试点若选节点可用性规则族，必须先确认这些规则是否纳入接收、如何补 `severity`/来源/集群/标签（或由服务端按规则名/来源绑定），并接受“M1 只覆盖显式 level 规则子集”的明确范围。route #5 死分支、4 个未引用 receiver、根 fallback、inhibit `equal` 含 `alertname` 与 `group_by=["alertname"]` 的意图需由监控/Morse 负责人复核；清理/修改它们应走独立变更，不与 M1 影子路由同批夹带。`[合成/建议]`
4. **控制信号独立且可验证。** 保留原有 Watchdog/InfoInhibitor 接收与抑制；若为 Hilbert 增加控制分支，按真实标签（当前 Watchdog 无 level/ci/env，落 route #7）与独立 receiver 匹配，不能让它占用业务/恢复配额。按实际 `repeat_interval`（当前根 12h）+ 宽限期检查缺失，缺失进入控制健康缺口而非业务故障；`InfoInhibitor` 仅记录条件与作用范围，不重复执行抑制；其他 `none` 单列待识别；控制状态不产生业务实例、P 级、通知、工作流、调查或工单。`[合成/建议]`
5. **HA/并发与单副本现实。** 当前 KPS Prometheus/Alertmanager/Morse/Manager/MySQL/CMDB 均单副本、无 PDB；AM 关闭 cluster，Prometheus/AM 为 emptyDir；Manager/MySQL/CMDB 等为 `Recreate`（发版短暂停机），Morse 为 RollingUpdate（maxUnavailable=0/maxSurge=1）。M1 兼容版本须先覆盖所有读写实例（当前各 1 个）再谈影子路由；不要假设现有多副本安全：Manager 求值/通知/重试/调查/工作流均无 leader/claim，扩副本前需修复或加互斥（至少唯一约束/条件更新/占位）并做 MySQL 多副本竞争测试。明确观测中断窗口与缺口标记（截断、重试耗尽、Pod 重建丢 silence/nflog），规划 AM/Prom/Morse HA 与持久化。`[合成/建议]`
6. **权限、审计与共享可见域先行。** 在单一 default 域书面确认前，禁止把镜像写入共享 `alert_incidents` 或把新来源提升到生产；M1 影子使用隔离作用域/表，不写正式实例、徽标、时间线、工作流、报告或工单。新增 webhook 使用独立来源凭据（Secret 注入、常量时间比较、轮换流程、仅接收），不复用 AK/SK 或现出站 AM 凭据；新写入口默认 admin-only 或新增细粒度权限，不改变原生接口权限；现有 viewer 写缺口按独立安全修复评审；审计覆盖状态变化、人工决定、策略变更、拒绝与证据访问，不记认证头/原始载荷/个人敏感信息；外部视图/报表/工具按字段白名单与当前用户权限重验，不把 Morse 原始文档或 owner PII 透传给低权限用户。`[合成/建议]`
7. **先恢复原链路、再测容量与回填预算。** 先由 Morse 维护者/DBA 恢复 Mongo 并确认 binding 实际状态（seed/lkg/synced、revision、目标表单、`ci_*` 映射）；连续记录 24–72h 正常态通知/入库/宜搭指标后再定容量。确认 MySQL `max_connections` 与 CMDB pool，按 `副本数×50 + CMDB副本数×20 + 运维余量` 重算（当前推断 151 下 1 Manager 安全、2 偏紧、3 超限）；M1 接入同时限制条数与字节（500 条或 1 MiB 任一先到）并设标签白名单/字段上限；KPS Prometheus 评估持久卷/`retention.size`/降基数；MySQL/Mongo/Prom/AM 建立备份与恢复演练；启动补查 SQL 在排序限量前排除非旧策略/镜像记录，关联告警查询同样排除镜像；`alert_events_total` 镜像映射为 `prometheus_external` 低基数并检查自观测规则不形成回路；保留/清理按引用顺序小批执行。`[合成/建议]`
8. **固定回放验收标准与“先钉死契约”事项。** 以 219 规则矩阵（217/2、60/159、firing+resolved）与 24 场景为固定集；M1 通过标准应包含：全部规则按五级/控制/隔离分流正确且交集为 0；缺失/未知 severity 直投隔离与路由对账正确；`level="0"` 保留、不推断缺失数字；同名规则仅完整身份相同才去重；旧渠道/原生工作流命中差异为 0；原接收人/Morse 记录/发送/宜搭/恢复差异为 0（需现场对账）；401/404/400/415/413/503/200 边界与混合批逐项计数；半批失败重放额外转换 0；恢复先到不复活、旧恢复不误关新轮；Watchdog/InfoInhibitor 控制健康；MySQL 多副本竞争、SQLite 旧库幂等、重启/租约；影子写正式实例/徽标/报告/镜像外发/工单/执行均为 0。实现前在 RFC/测试中钉死：已终结轮次 firing 的 `duplicate` vs `stale`、旧轮 resolved 补齐历史的桶、控制宽限期/重复间隔数值。`[合成/建议]`
9. **退出 M0 前的最小补证清单。** (a) 受控只读核对 receiver host+path 与 3 个 `nxmorse_send_to_*` 映射；(b) 授权只读 `/bindings/status`、Hilbert active binding 与 Morse Mongo 索引/抽样，确认绑定状态、`ci_*` 映射与 `idx_alert_id`；(c) 书面确认共享可见域（单一 default 域）与非 PII 聚合证据；(d) 确认规范 `cluster_uid` 及来源/集群绑定方式；(e) 恢复 Mongo 后的正常态通知基线；(f) 试点规则 100% 责任人、关键度、冗余、阈值、核验人、中断窗口、回退负责人、保留要求；(g) 权限/审计决策（viewer 写缺口、新入口权限、test-send 开关/限流）；(h) 重新获取 Prometheus 规则与 16:26:53Z 快照对比，若规则变更保留旧集并单列差异。以上未完成前，0.1–0.3 保持未勾选、M1 现场/影子不启动，仅可做不触现场的契约/代码准备。`[合成/建议]`
10. **契约与数据模型预对齐（不提前写生产数据）。** M1 1.1 五级映射用共享受控顺序而非 Proto 编号/字符串排序；保留旧值 0–3、追加 `important=4/disaster=5`，`none` 不进业务 enum；`critical` 门槛接受 critical+disaster，`important` 门槛再接受 important；逐源复核规则 pin/默认渠道与旧 `error/high` 别名。记录来源保护须在持久化后、任何调查/工作流/通知/重试/补查/手动入口之前判定（当前 `RecordFiring` 先派发调查/工作流、后 `MaybeNotify`，且 `RetryWorker` 无来源判断/不复查静默）；镜像禁止调用 `MaybeNotify`、写 delivery、触发 `trigger.alert_fired`、请求 Morse 建单或进入旧补查/报表/MCP/工具。M1 1.3 新表唯一键带 scope（domain/origin/cluster/模式）与 UTC 秒+纳秒；用 `dbx.Transaction` 同事务提交水位/终态/重投计数/任务，提交后唤醒；影子不写正式实例/时间线/工单/报告。`[合成/建议]`

## 10. M0 验收对照

> 状态取值：满足 / 部分 / 未满足 / 未评估。**结论：0.1–0.3 三项实施计划复选框均不应勾选；M0 不判通过；未进入 M1。** 下列“部分”项可用于离线/契约准备，但不能作为现场接入或 M1 验收依据。
>
> 2026-12-30 后续状态说明：M1 1.1–1.4 代码与本地隔离测试已落地但未验收，M1.5 仅完成离线准备（见[计划执行记录](../plans/2026-12-29-aiops-alert-center.md)与 [M1.5 准备说明](2026-12-30-aiops-m1.5-shadow-rollout-prep.md)）；本表 M0 结论和阻塞项保持不变。

| 验收项（计划 §2 / HLD / RFC 要求） | 状态 | 证据 | 未满足/说明 |
| --- | --- | --- | --- |
| **0.1** 盘点来源和副作用（逐条登记求值方、触发/恢复条件、HA 副本、最终标签、接收人、存储、发送、宜搭、调查归属） | **部分** | §4.1–§4.3 规则清单/36 组归属/族对照表；[rule-inventory.csv](2026-12-30-aiops-m0-rule-inventory.csv)；§4.6–§4.8 | 219 规则级清单与 36 组归属已交付；但 receiver 真实 URL/path（G-01）、生产 binding 状态（G-02）、运行时最终标签全量核对（G-06）、原生 DB 实际渠道/流程（G-10）缺失 |
| **0.1** 标记重复覆盖、只入库、表单测试与静默/抑制范围 | **部分** | §4.4、§4.6、§4.7、§4.8 | 重复覆盖对照/只入库路径/`test-send` 真实建单代码/静默抑制范围已列；原生与 KPS 实际同时触发频次、inhibit 意图、Hilbert 静默缺陷的现场影响未验证（G-07/G-19） |
| **0.1** 保留变更前实际路由树和命中集的受控副本 | **部分** | [route-config-sanitized.yaml](2026-12-30-aiops-m0-route-config-sanitized.yaml)、[route-hit-set.csv](2026-12-30-aiops-m0-route-hit-set.csv)、[active-alert-routes.csv](2026-12-30-aiops-m0-active-alert-routes.csv)、§4.5 | 路由树/matcher/分组/189+288 真值表/48 条对账已保留；receiver URL 掩码、无变更前后历史快照（G-01/G-08） |
| **0.2** 以 36 组 219 条为基准准备脱敏标签、v4 触发/恢复、Morse 对应行与预期结果 | **部分** | §5.1–§5.4；[replay-rule-matrix.json](2026-12-30-aiops-m0-replay-rule-matrix.json)、[replay-cases.json](2026-12-30-aiops-m0-replay-cases.json) | 36/219 矩阵、24 场景、108 断言、校验全部通过；全部为合成，PRD-013 §4.1 仍有缺口（§5.4 矩阵）；Morse 行/绑定/精度/实际 firing+resolved 配对为代码结论或缺口（G-02/G-03/G-20） |
| **0.2** 核对原始时间精度、指纹、同一行更新或多条记录 | **部分** | §5.2–§5.3 | Morse 行为已代码核实（`alert_id` 原始字符串、BSON 毫秒、同 `alert_id` 一行、合同/乱序表）；Hilbert 为设计契约；现场 Mongo 索引/精度/重复行未核实（G-03） |
| **0.2** 准备跨来源同名、同名多级、重复、乱序、跨集群、无权限和采集失败反例 | **部分（合成）** | §5.4；`replay-cases.json` case c/d/e/f/g/h/i/j/k/l/m/n/o/p | 0.2 字面列举的 7 类反例与 a–p 全部合成覆盖；PRD-013 §4.1 第 5/9/10/11/12/14 行及第 6/8/13 行部分项仍缺（§5.4 矩阵）；现场对账/真实载荷仍缺（G-20）；不能当作现场通过 |
| **0.2** 现场规则有变更时保留旧集并单列差异 | **满足** | §3.3、§4.1；`live-rules.json` 与 `prom_rules.json` 逐项一致；HLD 差异见 §3.3 | 16:24:05Z 与 16:26:53Z 定义逐项一致；HLD 15:49:24Z 的 firing/pending 差 −1/−2 已单列；M1 开始前仍需重取并对比（G-08/G-09 建议 9） |
| **0.3** 记录部署版本、拓扑 | **部分** | §6.1；`infra-summary.json` | 版本/副本/镜像/资源/PVC 已记录；Hilbert 镜像↔`52c6967d`、Morse `v2.1.3`↔`6a31641`/`2.0.5` 未核实（G-17） |
| **0.3** 共享可见域 | **未满足** | §6.1；Track 6 §3；CMDB ACL `off` | 无法证明单一 default 域；RFC-014 §6.2 前置不成立（G-09），M2.5 禁止提升 |
| **0.3** 集群 UID | **部分** | §6.1；`cgzair-aiops`/`kube-system` UID、节点 UID 指纹 | 候选 UID/指纹已记录；无规范 `cluster_uid` 定义、告警无 `cluster` 标签（G-06） |
| **0.3** 投影覆盖 | **部分** | §6.2；Track 5 §8.2 目标层/CI 去重 | 活跃 62.5%（30/48）、目标 93.1%（981/1054）、327 CI 已统计；219 条规则级投影未验证（CMDB API 401，G-13） |
| **0.3** 服务关键度、冗余角色、关键交易阈值及核验人 | **未满足** | §6.2；Track 5 §7 | 关键度仅有 CMDB 标签部分证据（<981 目标约 114–117 缺失）；冗余/阈值/核验人无确认清单/探测；不能自动判 P0/P1（G-14） |
| **0.3** 采集节点数、求值与重发间隔、组大小、峰值项数、资源与连接池 | **部分 / 未评估** | §6.3；§4.2/§4.5 | 节点 10、规则 219、间隔、组大小 1–6、资源、DB 池（Manager 50/10、CMDB 20/5）已记录；MySQL `max_connections` 推断 151、CMDB pool 未导出、峰值仅 48 active 观测且无长期/2×压测（G-16） |
| **0.3** 原通知和调查次数、模型用量 | **部分 / 未评估** | §6.4；§4.6 | 原通知仅故障态（24h 失败 98.1%）；正常态缺失（G-04）；调查次数/状态/耗时无数据（G-10/G-15）；模型仅进程/24h 总量（79 次/2.47M；88 次/2.90M），无按调查归因/货币成本 |
| **0.3** 认领及恢复耗时 | **未评估** | §6.4；Track 1 §10 | 无指标/DB 数据；字段存在但未聚合（G-15） |
| **0.3** 数据保留要求、允许中断窗口和回退负责人 | **未满足** | §6.2、§6.3；Track 5 §6–§7 | 仅代码默认与建议；无书面保留要求、无允许中断窗口、无具名回退负责人（G-14/G-16） |
| **M0 特别要求**：试点规则责任清单覆盖率 100% | **未满足** | §6.2；Track 5 §7 | 无确认的试点服务/规则清单与责任人；owner 字段不是责任人表；确认覆盖率 0%（未开始） |
| **M0 特别要求**：交付规则清单、投递对照表、脱敏回放集、权限矩阵及压测参数 | **部分** | §4–§7；§11.2 产物 | 规则清单、对照表、回放集、权限矩阵已交付；压测参数仅有观测基线+建议，无 2× 实测；投递对照的 receiver URL/binding 未核实（G-01/G-02/G-16） |
| **M0 特别要求**：规则数不能替代投递量 | **满足** | §4.3、§4.5、§4.8 | 已区分 219 规则、48 active/26 组、AM 入站/出站、失败放大、Morse 端；未把规则数当投递量 |
| **M0 特别要求**：没有原路由命中依据时仅做离线试验 | **满足（保持离线）** | §4.5、§5.5 | 当前仅有现行配置命中依据且原链路故障、receiver/binding 未核实；M0/M1 仅离线/样本，不执行生产测试发送或上线 |
| **M0 特别要求**：未确认共享可见域时不得接入生产数据 | **未满足前置 / 约束已遵守** | §6.1、§2.2 F7 | 共享域未确认；本调查未接入任何生产数据/未改配置；M1/M2 生产接入保持关闭 |
| **M0 整体**：“完成 0.1～0.3 后启动 M1” | **未满足** | 以上 | 0.1/0.2/0.3 保持未勾选；M1 1.1–1.5 未开始；建议仅准备不触现场的契约/离线工作，补齐 §8 阻塞后再启动 |

**需在实施计划保持未勾选的条目**：`0.1 盘点来源和副作用`、`0.2 固定可比样本`、`0.3 确定范围、容量和业务证据` 均保持 `[ ]`；M1 的 `1.1–1.5` 均未开始、保持 `[ ]`。M0 不通过，不因某项子产物已交付而勾选整项。

## 11. 复现与校验

### 11.1 只读命令与查询（脱敏；由 Track 1–6 执行，草稿阶段未重复执行）

```bash
# 1) Prometheus 只读 GET（记录 UTC；自签证书）
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/rules?type=alert'      -o live-rules.json
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/rules?type=record'     -o live-rules-record.json
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/status/config'         -o live-prom-config.json   # 原始含敏感项，仅解析白名单，不复制
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/status/flags'          -o live-prom-flags.json
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/alertmanagers'         -o live-prom-alertmanagers.json
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/alerts'                -o live-prom-alerts.json
curl -sSk 'https://prom.aiops.cgzair.com/api/v1/targets?state=active'  -o live-prom-targets.json

# 2) Alertmanager 通过 service proxy（只读 GET；status 先脱敏再查看；不打印 config.original）
CTX=kubernetes-admin@kubernetes
SVC=kps-kube-prometheus-stack-alertmanager:9093
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/api/v2/status"          > live-am-status.json
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/api/v2/alerts"          > live-am-alerts.json
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/api/v2/alerts/groups"   > live-am-groups.json
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/api/v2/silences"        > live-am-silences.json
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/api/v2/receivers"       > live-am-receivers-raw.json
kubectl --context "$CTX" get --raw "/api/v1/namespaces/cgzair-aiops/services/$SVC/proxy/metrics"               > live-am-metrics.txt

# 3) 集群元数据（仅 get / get --raw 白名单字段；Secret 只看名称；不 exec/不改资源）
kubectl --context "$CTX" get nodes -o json
kubectl --context "$CTX" get ns -o json
kubectl --context "$CTX" -n cgzair-aiops get deploy,sts,ds,pod,svc,ingress,pvc,pv,prometheusrules -o json
kubectl --context "$CTX" -n cgzair-aiops get deploy nexus-hilbert-manager -o json
kubectl --context "$CTX" -n cgzair-aiops get cm nexus-hilbert-manager-config -o json   # 只取白名单非敏感键
kubectl --context "$CTX" -n cgzair-aiops get deploy nexus-morse -o json
kubectl --context "$CTX" -n cgzair-aiops get --raw "/api/v1/namespaces/cgzair-aiops/services/nexus-hilbert-prometheus:9090/proxy/prometheus/api/v1/rules?type=alert"
kubectl --context "$CTX" -n cgzair-aiops get --raw "/api/v1/namespaces/cgzair-aiops/pods/<manager-pod>:9100/proxy/metrics"

# 4) Morse 公开只读
kubectl --context "$CTX" -n cgzair-aiops get --raw "/api/v1/namespaces/cgzair-aiops/services/nexus-morse:8062/proxy/api/v1/healthy"
kubectl --context "$CTX" -n cgzair-aiops get --raw "/api/v1/namespaces/cgzair-aiops/services/nexus-morse:8062/proxy/api/v1/version"
```

**关键 PromQL**（时间与结果见 §6.3/§6.4 与 `infra-summary.json`）：

```promql
count(ALERTS); count by (alertstate) (ALERTS); count by (severity) (ALERTS); topk(25, count by (alertname) (ALERTS))
prometheus_tsdb_head_series; prometheus_tsdb_storage_blocks_bytes; prometheus_tsdb_wal_storage_size_bytes
sum(rate(prometheus_tsdb_head_samples_appended_total[1h])); quantile(0.5, scrape_duration_seconds); quantile(0.99, scrape_duration_seconds)
max(prometheus_rule_group_last_duration_seconds); sum by (rule_group)(rate(prometheus_rule_evaluation_failures_total[1h]))
sum by (integration)(increase(alertmanager_notifications_total[24h])); sum by (integration)(increase(alertmanager_notifications_failed_total[24h]))
sum(rate(alertmanager_alerts_received_total[1h])); count({ci_product_team_owner!=""}); count({ci_uuid!=""})
count(count by (ci_uuid)(up{ci_uuid!=""})); count by (ci_maintype)(count by (ci_maintype,ci_uuid)(up{ci_uuid!=""}))
# Hilbert 自建 Prometheus 24h 增量
sum(increase(alert_events_total[24h])) by (event_type); sum(increase(alert_events_total[24h])) by (rule,event_type)
sum(increase(nexus_hilbert_llm_calls_total[24h])) by (status); sum(increase(nexus_hilbert_llm_router_tokens_total[24h])) by (kind)
max_over_time(nexus_hilbert_investigator_inflight[24h]); max_over_time(nexus_hilbert_db_pool_open_connections[24h])
sum(increase(nexus_hilbert_db_pool_wait_count_total[24h])); sum(increase(prom_write_total[24h])) by (result)
```

**约束复核**：调查期间未解码/打印 Secret、API key、token、password、Mongo URI、bearer 凭据、SMTP 密码或 env 秘密值；未修改代码/DB/集群对象/AM/Prom 配置；未发送通知/工单/工作流/表单测试；未调用 `POST /*/test-send`、`POST /*/test`、`POST /yidaflow/alerts/sync`、`robot/notify`；未执行 `kubectl apply/patch/edit/delete/exec/scale/rollout`；交付时仅新增 `docs/superpowers/specs/` 下 M0 文档与产物并回链实施计划，未改动 Hilbert/Morse 源码。

### 11.2 产物清单（同目录 `docs/superpowers/specs/`）

| 产物 | 大小 (B) | 行/规模 | sha256 | 说明 |
| --- | ---: | --- | --- | --- |
| [rule-inventory.csv](2026-12-30-aiops-m0-rule-inventory.csv) | 60,097 | 220 行（表头+219） | `5a16d505ee5fe3281385ea042af0ab7ce22a5ecfb53f5dd21eb58ee182a8a1e9` | 219 规则逐条清单（r001–r219） |
| [inventory-summary.md](2026-12-30-aiops-m0-inventory-summary.md) | 35,790 | — | `75bde90db196d7175967a486f1c89dcc70eacbd88f61f22a4ae461b267c88e30` | 规则盘点/路由真值/活动对账摘要与校验 |
| [route-hit-set.csv](2026-12-30-aiops-m0-route-hit-set.csv) | 40,013 | 190 行（表头+189） | `4cd9f40d07230ced980536b2f0f128921ed7ea920f6017054f9738cfea938eca` | 189 组合真值表（1-based route_index） |
| [active-alert-routes.csv](2026-12-30-aiops-m0-active-alert-routes.csv) | 7,563 | 49 行（表头+48） | `201fed43db20218b1092c2d48cbf76fce8f6c673614d9de1c2a941a5f12819f4` | 48 条 active 告警路由对账（无 PII） |
| [route-config-sanitized.yaml](2026-12-30-aiops-m0-route-config-sanitized.yaml) | 11,153 | 335 行 | `9ef0a6d783d29bc69777f4230f6c2a8ebfc6c42c1c46dfaf2b09370161db9dcf` | 脱敏路由树/接收器/抑制规则；不含真实 URL/凭据/邮箱 |
| [replay-rule-matrix.json](2026-12-30-aiops-m0-replay-rule-matrix.json) | 1,557,519 | 219 规则 + 36+36 批次 | `9339b2eb3e1cdd48c76d5ce9cb5d19a5700dcbf0170224bc06805761a36c542a` | 合成 v4 规则矩阵（firing/resolved） |
| [replay-cases.json](2026-12-30-aiops-m0-replay-cases.json) | 424,946 | 24 场景 / 108 断言 | `d5e39f9425b0cb16adeab6a255608c47b8747a284e01fbc7c442990dca1565b8` | 合成场景与预期结果 |
| [replay-cases.md](2026-12-30-aiops-m0-replay-cases.md) | 50,443 | — | `fca270cdbda7913a210f3db24ff9a5c970a62333c479243e36b50d461dbe7d4f` | 样本说明、索引、已知缺口与校验 |
| 本文 | — | — | — | `2026-12-30-aiops-alert-center-m0-baseline.md`（本报告，不列自身哈希） |

### 11.3 输入快照、调查记录与清理

- 调查输入为本次只读获取的 Prometheus / Alertmanager / Kubernetes 快照；其中包含真实 PII、邮箱身份或凭据占位的原始文件仅用于本地聚合与校验，**未复制到本报告或任何交付物**，并已在交付前从本地工作目录清理。
- 同目录交付物的生成与校验可由 §11.1 的只读命令复核；规则矩阵/场景 JSON 内记录的 `generated_from`、哈希与时间戳为可追溯证据。
- Hilbert / Morse 两个源码仓库在调查期间未修改任何代码或配置；本次仅在本仓库新增 M0 基线与样本文件，并在实施计划 M0 下添加交付物链接。


### 11.4 校验结果汇总

- 规则清单：219 行、36 组、192 唯一名、60/159、severity/level/role 计数精确；与现场快照逐项 0 mismatch；`static_labels_json` 全部可解析且无空值；`expr_sha256` 均 64 hex。
- 路由真值：189 行全部组合唯一；命中分布 #1 54/#2 36/#3 24/#4 4/#5 0/#6 44/#7 27；receiver blackhole 161/database 24/yidaflow 4；与 288 行重叠 189 行逐行 0 mismatch；`dev/test/pre/uat` 等价性 63 组合验证。
- 活动告警：48 行，`match=yes` 48/48；actual=simulated=group receiver 48/48；`am_alerts.json` 与 `live-am-alerts.json` 48 个 fingerprint 一致；all-flags 复核一致。
- 脱敏配置：YAML 解析通过，7 routes/7 receivers/12 inhibit 与脱敏状态一致，3 referenced/4 unreferenced 标记正确；未含真实 URL 值 / `http_config` 块 / `authorization` 块 / 邮箱 / 手机号 / IP / 凭据。
- 回放产物：`json.load` 通过；规则矩阵 36/219/217+2/60+159、36+36 批次各 219 条、219 唯一 fingerprint、预期路由 blackhole 187/yidaflow 27/database 5；24 场景 a–p 全覆盖、108 断言、64 请求/75 alert 信封（61 `inputs` + 3 `preconditions`）/计数一致；a1–a4 M4 预期与优先级/时长一致（a1/a2/a4 各 1 次、a3 为 0 次）；o 聚合 1 created+4 duplicate；m 9 项累计与 M0–M5 阶段期望齐全；PRD-013 §4.1 覆盖矩阵 14 行及缺口已列出；PII/凭据模式扫描 0 命中；与现场告警标签值精确重叠检查仅剩通用/规则/路由词。
- 仓库变更：调查与工作流运行期间未新增/修改源码；交付时仅新增 `docs/superpowers/specs/` 下 M0 基线文档与 8 个同目录产物，并更新实施计划 M0 的交付物链接；Hilbert 既有 1 个文档修改与 6 个未跟踪设计文档、Morse 既有 4 个修改与 1 个未跟踪测试保持原样。
- 时间口径：现场数值均带 UTC 时间；复核修订补充了 `17:30Z` 的 TSDB 标签内存全量查询与 §5.4 PRD 覆盖矩阵；M1 开始前应重取快照并按 §3.3 记录差异。

---

**交付说明**：本文与同目录 8 个 CSV/JSON/YAML/MD 产物为 M0 只读基线；未修改代码、数据库、集群对象、Prometheus/Alertmanager 配置、路由或通知策略，未创建工单。本文与产物已置于 `docs/superpowers/specs/`，并在[实施计划](../plans/2026-12-29-aiops-alert-center.md) M0 下链接；在 §8 阻塞项关闭前，**不勾选 0.1/0.2/0.3，不进入 M1 现场/影子**。
