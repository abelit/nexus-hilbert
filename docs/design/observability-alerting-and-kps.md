# 可观测告警、KPS 集成与设备指标链路说明

本文整理 Nexus Hilbert 在 Kubernetes 环境下的可观测告警实现，包括系统告警、外部告警、Prometheus / Grafana 集成、设备指标进入 KPS Prometheus 的链路，以及告警详情页各区域的数据来源。内容对应当前代码实现与 `cgzair-aiops` 集群的运维约定。

## 1. 总体结论

- **系统告警**：由 Manager 自己维护规则和 incident，存储在 Manager MySQL，通过自己的 Evaluator 查询 Prometheus / 日志 / 链路后产生，不依赖 KPS PrometheusRule 或 Alertmanager。
- **外部告警**：通过 federation 模块从 nexus-morse 等外部告警源实时查询，只读、不落库，符合 [ADR-038](../adr/ADR-038-external-observability-sources.md) 的只读联邦设计。
- **建议保留两套数据源和领域模型**：系统告警和外部告警在数据所有权、写入能力、状态机和故障语义上不同；页面层面继续作为“告警中心”的两个标签展示，不做存储合并。
- **KPS Prometheus 集成**：默认使用集群内的 `https://prom.aiops.cgzair.com`；Manager 通过 remote write 接收 Edge 上报的设备指标并写入 KPS Prometheus。KPS Prometheus 自己的 `PrometheusRule` 与 Hilbert 的 `alert_rules` 目前没有同步关系。
- **Grafana 集成**：默认使用 `https://grafana.aiops.cgzair.com`；“同步 Grafana”只向 Grafana 推送 Manager 托管的 datasource 和 dashboard，不修改 KPS 现有规则或告警。

## 2. 集成配置

### 2.1 默认地址

| 集成 | 默认地址 | 说明 |
| --- | --- | --- |
| Prometheus | `https://prom.aiops.cgzair.com` | KPS kube-prometheus-stack Prometheus，routePrefix 为 `/` |
| Grafana | `https://grafana.aiops.cgzair.com` | KPS Grafana，开启匿名 Viewer 与 `allow_embedding=true` |

对应实现：

- 设置页：`web/src/pages/settings/Integrations.tsx`
- K8s 默认值：`deploy/kubernetes/nexus-hilbert/values.yaml`
- 原始清单：`deploy/kubernetes/nexus-hilbert/manifests/manager.yaml`

### 2.2 Prometheus 集成注意点

- KPS Prometheus 需要开启 remote write receiver：

  ```yaml
  # Prometheus CR
  spec:
    enableRemoteWriteReceiver: true
  ```

  等价于启动参数 `--web.enable-remote-write-receiver`。没有开启时，PromQL 查询可以成功，但 remote write 探针和指标写入会失败。

- 当前 KPS 使用 `aiops-wildcard-tls` 自签证书。Manager 侧通过 `system_settings.prom.tls_ca_pem` 写入该证书并保持 `tls_insecure=false`，或按部署情况设置 `prom.tls_insecure=true`。
- `NEXUS_HILBERT_PROM_QUERY_URL`、`NEXUS_HILBERT_PROM_TLS_INSECURE` 等环境变量只在首次启动时通过 `SetIfAbsent` 写入 `system_settings`；已有数据库需要在“设置 → 集成”更新或在运行中通过 Manager API 更新。

### 2.3 Grafana 集成注意点

- `root_url` 必须同时被：

  - Manager 服务端访问：健康检查、同步 datasource / dashboard、读取 dashboard JSON；
  - 用户浏览器访问：Grafana 跳转、CI 监控深链和 iframe 嵌入。

- “测试连接”只调用 Grafana `/api/health`，该接口允许匿名访问，不能证明 token 有创建文件夹、数据源和看板的权限。
- “同步 Grafana”调用 Grafana API，依次执行：

  1. 确保存在 `nexus-hilbert` 文件夹；
  2. 创建/更新 `nexus-hilbert-prometheus`、`nexus-hilbert-loki`、`nexus-hilbert-elasticsearch` 等托管数据源；
  3. 覆盖更新 `nexus-hilbert` 文件夹下的内置 dashboard。

  因此服务账号需要 Admin 或等价的 `folders:create`、`datasources:write`、`dashboards:write` 权限。旧的内嵌 Grafana token 不能直接用于 KPS Grafana。

## 3. 系统告警

### 3.1 拓扑

```text
KPS Prometheus（PromQL 查询）
        │
        │ Manager 按 alert_rules 定时查询
        ▼
PipelineEvaluator
        │
        ├── RecordFiring ──▶ alert_incidents
        │                     alert_events
        │
        ├── 静默 / 冷却 / 发送策略 / 抑制判断
        ├── AI Investigator（仅新建告警，异步）
        ├── Workflow Dispatcher（新建 / 重新打开）
        │
        ▼
MaybeNotify → ChannelResolver → Notify Router / Sender
        │
        ├── notification_deliveries
        └── notification_sent / notification_failed 事件

RetryWorker（失败投递重试）
```

### 3.2 存储表

| 表 | 用途 |
| --- | --- |
| `alert_rules` | 规则定义：类型、PromQL / spec、级别、作用范围、通知渠道、发送策略 |
| `alert_incidents` | 告警实例：状态、摘要、值、标签、去重键、首次/最近触发时间、确认和解决信息 |
| `alert_events` | 生命周期事件：firing、reopened、ack、silence、resolved、通知结果、AI 初查 |
| `alert_silences` | 静默记录和匹配条件 |
| `notification_channels` | 通知渠道配置及级别/范围过滤条件 |
| `notification_deliveries` | 每个渠道的投递记录、重试次数和结果 |
| `investigation_reports` | AI 根因分析报告、证据核对、关联告警和建议动作 |

### 3.3 规则求值

`PipelineEvaluator` 由 Manager 后台 goroutine 运行，周期由 `NEXUS_HILBERT_ALERT_EVAL_INTERVAL` 配置，默认 5 分钟。

每轮求值：

1. 刷新 `device_last_seen_seconds_ago` 指标；
2. 指标类规则查询 Prometheus：
   - `metric_raw`：原始 PromQL；
   - `metric_anomaly`：基线偏离；
   - `metric_forecast`：`predict_linear`；
   - `metric_burn_rate`：多窗口 burn rate；
   - `trace_latency` / `trace_error_rate`：spanmetrics 指标；
3. 日志类规则查询当前日志后端（Loki 或 Elasticsearch）；
4. 每个命中序列生成 dedupe key，例如：

   ```text
   pipeline:disk_high:device_id=217,device=/dev/mapper/vg_abelit-lv_os,fstype=xfs,mountpoint=/
   ```

5. 调用 `RecordFiring`：

   - 新 dedupe key 创建 `open` incident；
   - 已 `resolved` 的 dedupe key 重新打开为 `open`；
   - 已有 open / acknowledged / silenced 记录只递增 `event_count`、更新摘要和当前值，不改变已有状态；
   - 写入 firing / reopened 事件。

6. 查询结果中不再出现的序列调用 `SystemResolveIncident` 自动恢复，并写入 system resolved 事件。

### 3.4 通知发送

通知发送入口是 `MaybeNotify`，门禁顺序为：

1. 是否被静默（incident 状态或 `alert_silences` 匹配）；
2. cooldown 冷却是否未到（默认 10 分钟）；
3. 规则的发送策略 dampening（`notify_window_seconds` / `notify_min_fires`）是否达标；
4. 是否被内置抑制规则抑制：
   - 主机 `device_offline` 抑制同一主机其他 host 级告警；
   - `prom_ingest_fail` 抑制 `scrape_down`；
5. 解析通知渠道：
   - 优先使用规则的 `notify_channel_ids`；
   - 否则按 `notification_channels` 的启用状态、`match_severity_min`、`match_scope_types` 过滤；
   - 无匹配时回退到环境变量默认渠道名。

实际发送使用数据库渠道对应的 Sender（webhook / slack / feishu / dingtalk / wecom / telegram），持久化渠道会写入 `notification_deliveries` 和通知事件。失败投递由 `RetryWorker` 做有限次数重试，不阻塞求值主循环。

### 3.5 ack / resolve / silence

接口定义在 `internal/manager/server/alert/http.go`：

```text
POST /api/v1/alerts/incidents/{id}/ack
POST /api/v1/alerts/incidents/{id}/resolve
POST /api/v1/alerts/incidents/{id}/silence
```

实现链路：

```text
HTTP Handler
  → alert Service
  → alert Usecase.transition / SilenceIncident
  → Repo.UpdateIncidentStatus
  → Repo.CreateEvent
```

- **ack**：状态改为 `acknowledged`，写入 `acknowledged_at`、`acknowledged_by` 和 `acknowledged` 事件。
- **resolve**：状态改为 `resolved`，写入 `resolved_at`、`resolved_by` 和 `resolved` 事件。
- **silence**：校验截止时间和原因，修改 incident 状态并创建 `alert_silences` 行，写入 `silenced` 事件。
- 操作人来自 Manager 鉴权后的登录用户，不由前端传入；操作会写入审计日志。
- 前端按钮受 `canMutate` 控制，viewer 不显示可写操作。

### 3.6 状态与级别定义

**状态**定义在 `internal/manager/model/alert/model.go`，数据库校验在 `internal/manager/data/alert/store/types.go`：

| 值 | 页面含义 |
| --- | --- |
| `open` | 未确认 |
| `acknowledged` | 已确认 |
| `silenced` | 静默中 |
| `resolved` | 已解决 |

**业务级别定义**见 `internal/pkg/notify/notify.go` 与 `internal/pkg/notify/severity.go`：

```go
SeverityInfo      = "info"
SeverityWarning   = "warning"
SeverityImportant = "important"
SeverityCritical  = "critical"
SeverityDisaster  = "disaster"
```

共享顺序为 `info < warning < important < critical < disaster`；旧别名只接受 `error` / `high → important`，未知值不降级。`none` 是控制信号（`Watchdog`、`InfoInhibitor` 等），由隔离影子入口单独处理，不进入业务等级。规则级别存储在 `alert_rules.severity`（写入时规范为五级），Matching 后复制到 `alert_incidents.severity` 和 `alert_events.severity`；渠道门槛、工作流 `min_severity`、调查门槛与聊天查询工具共用同一等级比较。

[AIOps 告警中心设计](HLD-004-aiops-alert-center.md)的目标业务等级为 `disaster / critical / important / warning / info`，故障优先级别按业务影响另定 P0～P4。M1 已实现五级读写兼容、来源策略隔离和默认关闭的影子接收（`POST /api/v1/alerts/webhook/alertmanager`，仅 `shadow` 模式；配置与轮换见 [Alertmanager 影子接收入口](../install/alertmanager-shadow-webhook.md)）；M0 阻塞项未关闭前不启用 M1.5 真实影子流量或线上路由变更。接入与回放契约见 [Prometheus 接入设计](../superpowers/specs/2026-12-29-prometheus-alertmanager-ingest-design.md)。

### 3.7 告警详情页数据来源

页面组件：`web/src/pages/IncidentDetail.tsx`。

| 页面区域 | 数据来源 |
| --- | --- |
| 标题、级别、状态、规则 ID / 名称 | `GET /api/v1/alerts/incidents/{id}` → `alert_incidents` |
| 触发时间、最近触发、次数 | `alert_incidents.first_fired_at`、`last_fired_at`、`event_count` |
| 时间线 | `GET /api/v1/alerts/incidents/{id}/events` → `alert_events` |
| Labels | `alert_incidents.labels_json` |
| Dedupe key | `alert_incidents.dedupe_key` |
| 根因报告 / 分析记录 | `GET /api/v1/alerts/incidents/{id}/investigation` → `investigation_reports` |
| 报告证据的“返回数据时间” | `investigation_reports.evidence_check_json` 中 `sources[].data_start/data_end` |
| 关联告警 | `investigation_reports.related_alerts_json`，由同设备、`last_fired_at` 前后 5 分钟内的其他 incident 生成 |
| 影响面（拓扑邻居） | `getDevice(target_id)` 取得 `node_id`，再调用 topology 的 `getNode` / `listRelations` / `listRelationTypes` |
| 在 Grafana 查看相关指标 | 前端根据 Grafana 配置和 Dashboard UID 拼 URL，携带 `var-device_id=<target_id>` 与触发时间 |
| 深入诊断 | `POST /api/v1/chat/sessions`，带 `related_incident_id`，跳转到 AI Chat 执行诊断工具 |
| Ack / Resolve / Silence | 调用对应的 incident 写接口，更新 `alert_incidents` 并写 `alert_events` |

## 4. 设备指标进入 KPS Prometheus 的链路

以 `device_id=217`（nodename `datapeacock.com`）为例：

```text
datapeacock.com
  node_exporter (:9102)
        │
        ▼
Nexus Hilbert Edge Agent（metrics 插件）
  周期性抓取本地 /metrics，解析为 PromSample
        │
        │ Frontier Tunnel：push_prom_samples
        ▼
Manager / frontierbound
        │ 校验 edge_id
        │ 解析 edge → host device_id（edge_devices host junction）
        ▼
Manager / biz/promwrite.Ingester
        │ 注入 device_id="217" 标签
        │ 过滤保留标签、排序、组装 remote_write 请求
        ▼
https://prom.aiops.cgzair.com/api/v1/write
        │
        ▼
KPS Prometheus TSDB
```

关键点：

- **不是 KPS Prometheus 直接 scrape 设备**。设备数据由 Edge Agent 主动上报，经 Manager 转成 Prometheus remote write。
- `device_id` 标签由 Manager 注入；Edge 自己不知道 Hilbert 数字设备 ID。
- 当前 Prometheus 中该设备序列没有 `job` / `instance` 标签，因此 `up{device_id="217"}` 为空，Targets / Service Discovery 页面也找不到它。
- 可在 Prometheus 中用以下查询查看：

  ```promql
  node_uname_info{device_id="217"}
  node_filesystem_avail_bytes{device_id="217",mountpoint="/"}
  node_filesystem_size_bytes{device_id="217"}
  count by (__name__) ({device_id="217"})
  ```

  在 `device_id=217` 的 `node_uname_info` 中可以确认 `nodename="datapeacock.com"`，文件系统序列的 `device` 标签是块设备路径 `/dev/mapper/vg_abelit-lv_os`，不是主机名。

## 5. 系统告警与外部告警

| 维度 | 系统告警 | 外部告警 |
| --- | --- | --- |
| 页面 | 告警 → 系统告警 | 告警 → 外部告警 |
| 数据源 | Manager MySQL `alert_incidents` | `external_alert` 连接，实时查询 nexus-morse 等上游 |
| 是否落库 | 是 | 否，只读联邦查询 |
| 写入操作 | ack / resolve / silence | 无 |
| 状态机 | open / acknowledged / silenced / resolved | 上游告警状态，只读展示 |
| API | `/api/v1/alerts/*` | `/api/v1/federation/alerts*` |
| 规则 / 映射 | `alert_rules` + 规则配置页 | 外部数据源连接 + CI 映射 / 展示列 |

**保留两套的必要性**：外部告警不属于 Hilbert，按 ADR-038 不做写回、不做定时同步；强行合并存储会引入所有权冲突、同步延迟和回写冲突。页面可以统一在一个“告警中心”下，通过标签区分系统告警（可操作）和外部告警（只读）。

## 6. 与 KPS PrometheusRule 的关系

[AIOps 告警中心改造方案](HLD-004-aiops-alert-center.md)保留 Morse 存储与发送，计划通过 Alertmanager 副本接入故障分析，无需同步规则。下文描述当前实现和独立的规则同步设想。

当前**没有同步**：

- Hilbert 的 `alert_rules` 存在 Manager MySQL，由 `PipelineEvaluator` 调用 Prometheus 查询 API 求值。
- KPS 的规则存在 `PrometheusRule` CR，由 Prometheus Operator 加载，由 Prometheus 自己求值并发送给 KPS Alertmanager。
- 在 Hilbert 规则页新建/编辑规则，不会修改 `prom.aiops.cgzair.com/rules` 或 `PrometheusRule`。
- KPS 规则产生的告警不会自动进入 Hilbert 的“系统告警”。

如果后续需要规则双向同步，建议遵循以下原则：

1. 每条规则只允许一个求值方，避免 Manager 与 Prometheus 重复求值和重复通知。
2. 指标规则的权威来源统一为 KPS `PrometheusRule`；Hilbert 通过 K8s API 写入专用 CR（例如 `nexus-hilbert-alert-rules`），并满足 KPS 的 `ruleSelector`（当前为 `release: kps`）。
3. 用独立绑定表记录 Hilbert 规则与 CR / group / alert 的对应关系、owner、hash、`resourceVersion` 和冲突状态。
4. KPS Alertmanager 告警通过 webhook（或过渡期轮询 `/api/v2/alerts`）接入 Manager，形成 `alert_incidents` 和 AIOps 事件流。
5. 日志、链路、异常、预测、燃烧率等无法无损映射为 PrometheusRule 的规则，继续由 Manager 原生求值。
6. 规则同步属于跨模块和求值归属变更，实施前应先补 RFC/ADR。

## 7. 排查与验证

### Prometheus

```bash
# 查看集成配置的 query_url 是否指向 KPS
curl -s http://<manager>/api/v1/system-settings?category=prom

# 验证设备 217 的指标
curl -sk 'https://prom.aiops.cgzair.com/api/v1/query' \
  --data-urlencode 'query=node_filesystem_avail_bytes{device_id="217",mountpoint="/"}'

# 查看 KPS 已加载的 rule groups
curl -sk 'https://prom.aiops.cgzair.com/api/v1/rules'

# 查看 remote write receiver 开关
curl -sk 'https://prom.aiops.cgzair.com/api/v1/status/flags' | grep remote-write
```

### 告警

```bash
# 告警列表
curl -s 'http://<manager>/api/v1/alerts/incidents?status=open'

# 告警时间线和 AI 报告
curl -s 'http://<manager>/api/v1/alerts/incidents/<id>/events'
curl -s 'http://<manager>/api/v1/alerts/incidents/<id>/investigation'
```

### Grafana

- 测试连接只证明 `/api/health` 可达；验证同步权限需要执行“同步 Grafana”或检查 Grafana Service Account 是否为 Admin。
- 同步成功后同步结果包含文件夹 `nexus-hilbert`、数据源列表和 dashboard 标题列表。
- 如果当前集群没有 Loki，`loki.url` 应配置为实际地址或清空，避免同步生成不可用的 `nexus-hilbert-loki` 数据源。

## 8. 代码索引

| 内容 | 文件 |
| --- | --- |
| 告警数据模型 | `internal/manager/model/alert/model.go` |
| 告警用例 / 生命周期 / 通知 | `internal/manager/biz/alert/usecase.go` |
| 规则求值器 | `internal/manager/biz/alert/pipeline.go`、`evaluators_phaseA.go`、`evaluators_phaseB.go` |
| 通知路由 / 抑制 | `internal/manager/biz/alert/router.go`、`inhibit.go`、`retry.go` |
| 告警 HTTP API | `internal/manager/server/alert/http.go` |
| 告警存储 | `internal/manager/data/alert/store/` |
| AI 调查报告 | `internal/manager/biz/alert/investigator/`、`internal/manager/data/alert/store/investigation_repo.go` |
| 规则配置页 | `web/src/pages/AlertRules.tsx` |
| 告警详情页 | `web/src/pages/IncidentDetail.tsx` |
| 告警列表 / 外部告警 | `web/src/pages/Alerts.tsx`、`web/src/pages/alerts/` |
| Grafana 集成与同步 | `internal/manager/biz/grafana/service.go`、`web/src/pages/settings/Integrations.tsx` |
| Edge 指标采集 | `internal/edgeagent/plugins/hostmetrics/`、`internal/edgeagent/plugins/metrics/`、`internal/edgeagent/collector/` |
| Manager 指标上报与 remote write | `internal/manager/service/frontierbound/handlers.go`、`internal/manager/biz/promwrite/ingester.go` |
| K8s 默认配置 | `deploy/kubernetes/nexus-hilbert/values.yaml`、`deploy/kubernetes/nexus-hilbert/manifests/` |
| 外部告警设计 | `docs/adr/ADR-038-external-observability-sources.md` |
