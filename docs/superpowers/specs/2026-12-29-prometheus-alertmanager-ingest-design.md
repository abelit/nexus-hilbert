# Prometheus / Alertmanager 告警接入系统告警设计

**2026-12-29 修订 · 分级与发送归属已确认，尚未实施。** 本文定义接收端和路由变更。[HLD-004](../../design/HLD-004-aiops-alert-center.md)给出全局设计与现场快照，[RFC-014](../../rfc/RFC-014-aiops-alert-center.md)定义状态机、数据模型和 P0～P4 判定，[PRD-013](../../requirements/PRD-013-aiops-alert-center.md)定义值班流程与验收。

## 目标和边界

保留 Prometheus 求值及 Alertmanager 路由，**保留 nexus-morse 的告警存储、发送、恢复动作和宜搭流程**。Hilbert 通过独立 webhook 接收副本。原路径不能依赖 Hilbert 的可用性。镜像不调用 `MaybeNotify`、不产生通知投递或重试、不重复建单、不触发原生通配工作流。原生规则按原发送策略执行。

| 数据 | 入口和处理 |
| --- | --- |
| 五级业务告警 | 系统告警的 Prometheus 来源，提供本地确认、解决、时间线、资源定位和关联调查。汇总为事件后按 P0～P4 调度 RCA |
| `none` | 独立控制状态。保持原有心跳、抑制及外部投递策略，不进入业务告警、故障、工单和 AI 队列 |
| 未识别等级 | 记录接入质量问题，保留受控的脱敏摘要和原因，进入待映射队列 |
| Morse 外部记录 | 按 [ADR-038](../../adr/ADR-038-external-observability-sources.md) 只读联邦查询，不同步整库，不作状态权威。仅由程序写入 Morse 的记录仍仅在外部视图可见 |
| Prometheus 活动快照 | 保留 CI 详情和表单样例。快照缺失不能证明恢复 |

不导入或修改 `PrometheusRule`，不向上游回写确认、解决或静默。首期不开放镜像的旧全局静默操作，避免一次操作让多个集群的同名实例静默。授权、路由和凭据通过部署配置管理。

## 现场规则与接收策略

2026-12-29 15:49:24 UTC，[现场 Prometheus](https://prom.aiops.cgzair.com/api/v1/rules?type=alert) 加载了 36 组、219 条告警规则。以下按规则定义计数。只看等级条件，两级筛选只覆盖 188 条，五级筛选覆盖 217 条，另有 2 条控制规则。是否实际收到还取决于最终标签、路由、静默、抑制、网络与载荷限制。

| `labels.severity` | 规则数 | 现场 `level` | 处理和验收样例 |
| --- | ---: | --- | --- |
| `disaster` 灾难 | 20 | 20 条为 `"0"` | `MySQLInstanceDown`、`DeviceUnavailable`。保留最高告警等级，尽快核验业务影响，不自动定 P0 |
| `critical` 严重 | 72 | 31 条为 `"2"`，41 条无 | `CertificateExpiringCritical` 与无 level 的 `KubeAPIErrorBudgetBurn` 均正常接收 |
| `important` 重要 | 2 | 2 条为 `"3"` | `InterfaceInErrorRateHigh`、`IPFragFailRateHigh`。保留独立等级与设备维度 |
| `warning` 一般 | 116 | 7 条为 `"4"`，109 条无 | `KubeNodeNotReady`、`DiskCapacityWarning`。业务实测严重受损仍可形成 P1 |
| `info` 信息 | 7 | 无 | `KubeNodePressure`。写业务实例，默认只提供上下文，不独立建案 |
| `none` 控制 | 2 | 无 | `Watchdog`、`InfoInhibitor`。只写控制状态，无 P 级 |

告警比较顺序为 `info < warning < important < critical < disaster`。`level` 是可选原始字符串，不能用于排序、授权、映射 P 级或过滤必填项。没有发现 `level=1`，不自行补号。60 条规则同时含 `level`、`alert_name_cn`、`actionable="true"`、`category`、`signal`，其余 159 条也需完整分类。

## 方案与备选

采用 **Alertmanager webhook → Manager** 单向接收，同时保留现有发送分支。每个来源由服务端绑定可见域、逻辑来源、环境和集群范围，HA 副本共享同一逻辑来源。不能确认来源时隔离。先在影子环境验证，正式写入须满足 RFC-014 的共享域与读写兼容要求。

- 轮询 Prometheus `/api/v1/alerts` 只能看到活动快照，难以还原每次恢复，也不能反映所有通知路由决策。
- 同步规则后再次求值可能产生两套阈值和重复通知。Hilbert 仍独立维护自身规则。
- 由 Hilbert 中转给 Morse 会把接入端故障传递给原链路。禁止把原 receiver 替换成唯一的 Hilbert receiver。
- [当前告警用例](../../../internal/manager/biz/alert/usecase.go)中 `RecordFiring` 在返回前就可能派发调查或工作流。接入应抽出可参与事务的写入部分，在任何派发前校验来源策略，同时覆盖启动补查和重试。只跳过末端通知无法满足约束。

## 接口

### `POST /api/v1/alerts/webhook/alertmanager`

- 参考 `cmd/nexus-hilbert/http.go` 的 `imbridge` 路由，在 `/api` 下单独注册该 POST。使用机器凭据鉴权，不经过用户 JWT 中间件。
- 将请求头 `Authorization: Bearer <token>` 与该来源的 webhook 凭据做常量时间比较。入口未启用时返回 `404`，凭据缺失或错误统一返回 `401`。
- 请求采用 Alertmanager webhook v4 JSON，`Content-Type: application/json`。正文超过 1 MiB 返回 `413`，非法 JSON、顶层字段或版本错误返回 `400`。

以下示例模拟一条数据库不可用告警。

```json
{
  "version": "4",
  "receiver": "hilbert-observe-a",
  "status": "firing",
  "groupKey": "...",
  "truncatedAlerts": 0,
  "alerts": [
    {
      "status": "firing",
      "labels": {
        "alertname": "MySQLInstanceDown", "severity": "disaster", "level": "0",
        "category": "availability", "signal": "errors", "actionable": "true",
        "alert_name_cn": "数据库实例不可用(灾难)", "cluster": "prod-a", "target": "db-01"
      },
      "annotations": {"summary": "...", "description": "...", "runbook_url": "..."},
      "startsAt": "2026-12-29T08:00:00Z",
      "endsAt": "0001-01-01T00:00:00Z",
      "generatorURL": "https://prom.example.invalid",
      "fingerprint": "a1b2c3d4e5f60718"
    }
  ]
}
```

- 以单项 `status` 为准，逐条处理混合触发和恢复。示例为合成标签，真实接收不依赖示例字段齐全。单批最多 500 项，超限 413，非 JSON 415。`truncatedAlerts > 0` 记录数据缺口，不以缺少某项判恢复。
- 每项幂等提交。合法项成功且坏项记录隔离摘要后才返回 200，例如 `{"received":5,"created":1,"reopened":0,"resolved":1,"duplicate":1,"stale":0,"control":1,"quarantined":1}`。各项只计一次。控制重投和恢复一律计入 control，独立记录控制路径的重投数。
- 单项缺少规则名、状态非法、来源不明、开始时间无效或等级未知时计入 quarantined。事务失败、接收端超时或超过背压上限返回 503，整批重放不重复产生状态转换。队列和凭据按来源隔离，控制信号不能占满业务及恢复配额。

### 配置与鉴权凭据

- 单来源拟通过 `internal/pkg/config/config.go` 读取 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN`，由 Helm chart 可选 Secret 注入。多来源分别配置 Secret 引用，不从标签推断调用者。未配置任何来源时关闭入口。
- 首期不支持在设置页修改凭据。轮换时先让 Manager 通过滚动重启接受同一逻辑来源的新旧凭据，更新 Alertmanager 并确认投递后，再撤销旧凭据。部署文档记录切换和回退步骤。

### Alertmanager 增量配置示例

原显式 Morse 子路由及控制路径保持不变，在对应层级提前插入匹配的同级分支。`continue: true` 允许后续同级路由继续匹配，但若原先依赖父级兜底，新增子路由仍可能改变结果。必须比较变更前后命中集。不能证明无影响时暂不接入该范围。[Alertmanager 路由及 webhook 配置](https://prometheus.io/docs/alerting/latest/configuration/)

下面两段分别是 `route.routes` 和 `receivers` 的**增量数组元素**。示例假设 `cluster="prod-a"` 已由可信配置唯一绑定，两个子集原本都命中显式下游路由。不得替换整棵路由树。业务与控制使用不同 receiver，共用同一来源的鉴权和接收端，服务端按单条 `labels.severity` 分类。

```yaml
# 插在已核对的原有匹配项之前，保留后续 Morse 和控制路由
- receiver: hilbert-observe-a
  matchers:
    - 'cluster="prod-a"'
    - 'severity=~"disaster|critical|important|warning|info"'
  continue: true
- receiver: hilbert-control-a
  matchers:
    - 'cluster="prod-a"'
    - 'severity="none"'
  continue: true
```

```yaml
# 追加至 receivers，原有 receiver 和 webhook 配置保持原样
- name: hilbert-observe-a
  webhook_configs:
    - url: https://hilbert.example.invalid/api/v1/alerts/webhook/alertmanager
      send_resolved: true
      http_config:
        authorization:
          type: Bearer
          credentials_file: /etc/alertmanager/secrets/hilbert-observe-a/token
- name: hilbert-control-a
  webhook_configs:
    - url: https://hilbert.example.invalid/api/v1/alerts/webhook/alertmanager
      send_resolved: true
      http_config:
        authorization:
          type: Bearer
          credentials_file: /etc/alertmanager/secrets/hilbert-observe-a/token
```

规则接口中的静态标签不能证明最终通知含有示例 `cluster`。上线前核验实际外部标签和路由。若控制信号没有集群标签，需在能唯一识别来源的独立分支按实际条件匹配，不移除多集群边界。缺失或未知等级不会命中示例，应在规则盘点和路由对账时单独列出。若直接投递到入口则隔离，不能静默降级。

先按已有 KPS 管理流程离线校验并回放，再灰度。控制信号若受静默或抑制未投递，状态显示未知。无论是否启用控制副本，都不能取消原有 Watchdog 接收器或 InfoInhibitor 抑制配置。

## 数据映射

对每个 `alerts[i]` 先分类。对原始完整标签计算身份后，才对展示值做规范化和裁剪。以下字段供业务实例和轮次使用，具体落点继承 RFC-014 第 6 节。

| 字段 | 来源与约束 |
| --- | --- |
| `SourceType` | 使用模型已预留的 `RuleSourcePrometheus = "prometheus_external"` |
| `Rule` / `RuleName` | `prometheus:<alertname>`，过长时给完整名称的摘要保留后缀，满足 128 字符限制。规则显示名优先 `alert_name_cn`，回退到 `alertname` |
| `DeviceID` / 资源 | 身份未验证前为空，保留受信来源及资源线索。按 Manager 设备、K8s UID、CMDB 外部身份解析。名称、IP 和外部传入的 ID 不能单独证明归属 |
| `DedupeKey` | `prometheus:v1:` 加授权域、逻辑来源、集群范围和完整排序标签的版本化摘要，限制在 191 字符内。`fingerprint` 用于交叉核验，不能单独跨源去重 |
| `episode_key` | 由信号键和 `startsAt` 的 UTC 秒、纳秒生成。相同瞬间的时区表达等价，缺失起点不拼成公共键 |
| `raw_severity` / `severity` | 保留原始值。去首尾空白并转小写后识别五级业务值。`none` 另行处理。未知值保留待映射，不降级。`level` 冲突时保留原值并标记异常，以有效 severity 为准 |
| `category` / `signal` / `actionable` | 作为分类、证据选择和处置提示。缺失时保持未知。明确为 false 时只作上下文，高危冲突列入复核。true 不能绕过权限与预算 |
| `Title` / `Summary` / `Description` | 标题按 title、summary、alertname 回退。摘要按 summary、description、alertname 回退。说明取 description，无则留空 |
| `Labels` / `Annotations` / `RunbookURL` | 保存白名单标签和脱敏注解。处理[字段长度限制](../../../internal/manager/data/alert/store/field_limits.go)。Runbook 仅展示审核过的链接。`generatorURL` 与 `groupKey` 不作资产、优先级或幂等依据 |
| `Value` / `Threshold` | 未提供可信样本时为空，调查时再按来源和时间查询 |
| 时间 | `startsAt` 为本轮起点，resolved 的有效 `endsAt` 为结束时间，另存接收时间。无有效结束时间标记估算。不得从 firing 携带的结束时间推断恢复 |
| `priority` | 仅存在于本地故障事件。由 P0 核心业务全面中断、P1 严重影响、P2 重要降级或高风险待核验、P3 局部异常、P4 低风险观察的判定流程产生，不从标签直译 |

### 控制信号

`none` 按已授权的来源、集群、规则和完整身份写 `alert_control_signals`。独立记录最近观测、状态、轮次和重复收件计数。恢复按原轮次核对，迟到消息不改变当前健康状态。仅在链路、范围、时间顺序可信时更新心跳。

- `Watchdog` 在现场表达式为 `vector(1)`，持续触发是预期行为。按实际重复投递间隔和宽限期检查缺失。异常恢复或超时进入控制健康检查，核对路由与接收记录，不触发业务故障。
- `InfoInhibitor` 记录上游抑制条件是否出现及其作用范围。不能据此证明某条消息已被抑制，也不在 Hilbert 再次执行抑制。
- 新出现的其他 `none` 归入待识别控制信号。无业务实例、故障优先级、AI 调查、通知、工作流或工单。独立控制入口不可用于修改上游配置。

## 幂等、恢复与故障关联

详细状态表及事务边界见 [RFC-014 第 2 节](../../rfc/RFC-014-aiops-alert-center.md)。以信号最新起点为水位，按轮次幂等。依赖数据库唯一约束、短事务和条件更新，共同提交实例、源状态、时间线及持久任务，成功提交后才唤醒后台任务。

| 到达情形 | 处理 |
| --- | --- |
| 首次触发 | 建立本轮和实例，写一次触发事件。资源解析异步执行 |
| 同轮重投或多副本并发 | 只更新最近观测与重投统计，不增加业务触发次数，不重复派发 |
| 先恢复后触发 | 保存该轮终态占位，不制造新实例或复活已结束的轮次 |
| 正常恢复、重复恢复 | 只结束匹配轮次。已人工解决时仍保存上游恢复。重复恢复不产生第二个恢复事件 |
| 新轮触发、旧消息迟到 | 新轮复用实例并保留独立时间。未证实的旧轮标待核验。旧触发不能重新打开，旧恢复只能补本轮历史 |
| 本地确认或解决 | 请求校验当前轮次。上游仍在触发时如实展示。相同轮次重投不能撤销本地操作，旧客户端不得误关新轮 |
| 上游静默、抑制、截断或中断 | 标记观测缺口。未收到消息不代表恢复，应对账或人工核验 |

现场有 14 个名称跨多个等级。`KubeAPIErrorBudgetBurn` 同时有两条 critical 和两条 warning，不能只按告警名、资源名或当前最严重等级去重。各条可辨识的完整标签保留独立轮次。仅同一资源、时间与策略证据满足时合入一个故障。若上游标签完全相同且无法区分原规则，标记限制。P 级改变不产生新轮次。

## 代码落点（建议）

| 内容 | 位置 |
| --- | --- |
| 现有实例、轮次、控制状态与任务 | 保留 `alert_incidents`。按 [RFC-014](../../rfc/RFC-014-aiops-alert-center.md) 新增水位、轮次、控制信号及任务表，时间线增加可空轮次引用 |
| 业务分流、等级比较和幂等 | `internal/manager/biz/alert/` 复用统一映射。分开落库、调查、工作流和发送策略。判定优先级由故障事件服务完成 |
| 公开 webhook HTTP handler、路由注册 | `internal/manager/server/alert/`，并在 `cmd/nexus-hilbert/http.go` 的 `/api` 公开路由组注册 |
| 依赖装配 | `cmd/nexus-hilbert` 注入来源策略、存储、身份解析和后台任务。镜像路径不注入可发信的通知器 |
| 配置环境变量 | `internal/pkg/config/config.go` |
| 存储列迁移 | 随模型由现有 AutoMigrate / `internal/manager/data/alert/store/migrate.go` 完成 |
| 指标 | 复用 `internal/pkg/prom`，新增低基数计数器（如 `nexus_hilbert_alertmanager_webhook_alerts_total{outcome}`，outcome∈created/reopened/resolved/duplicate/stale/control/quarantined/error）。不新增高基数 label |
| 部署与使用文档 | `docs/install/` 新增 Alertmanager webhook 接入说明并链接到部署文档。同步更新告警设计文档中“系统告警来源”说明 |
| Helm chart | 可选 webhook token Secret/env 注入（默认不启用） |

## 安全与可观测性

- 通过 HTTPS 和网络访问控制将入口限定给受信的 Alertmanager 实例。不得将 token 写入日志、审计、响应或指标。
- 在读取请求体时限制大小，JSON 错误尽早返回。不访问 `generatorURL` 或载荷中的其他 URL。
- 结构化日志记录处理统计、追踪标识和脱敏错误。认证失败单独计数并限频记录。沿用全局 AuditMiddleware，确认审计不会收录认证头和告警正文。

## 验证与验收

1. 离线以现场 219 条规则标签做回放基线，按等级预期 217 条业务、2 条控制。单独补齐来源范围的测试条件，不把静态规则数当作实际通知数。覆盖 60 条带扩展标签、159 条无 level、level 冲突、大小写、未知值和隔离修复。
2. 验证五级在规则创建、告警列表、渠道、工作流、调查门槛和外部筛选的顺序一致。控制信号重投更新时间但不建案。用同一 `MySQLInstanceDown` 构造 P0、P2、P3 三组影响证据，再验证多条 warning 触发 P1、低风险容量预警归 P4。
3. 对混合批、超限、鉴权、截断、HA 并发、跨集群、恢复先到、迟到消息、人工解决和重启补查做回归。数据库故障可安全整批重放，单个坏项不阻塞其余项。MySQL、SQLite 验证迁移幂等与并发条件更新。
4. 隔离环境模拟 Hilbert 停机、超时和拒绝。对照 Morse 原始记录、发送、宜搭和恢复基线。新增镜像产生的第二次投递、建单、原生工作流与逐条自动调查均为零。不得以生产表单测试发送作为压测。
5. 实施时核对 HTTP、Proto、前端、权限与指标契约，按仓库约定执行受影响包 race、全量测试、构建、vet、架构与 UI 验收。真实环境验证另行确认范围。本次仅更新文档。

## 发布与回滚

[分阶段实施计划](../plans/2026-12-29-aiops-alert-center.md)将接入拆为 M0 基线、M1 兼容部署与影子接收、M2 正式写入与资源关联。M3 起分别验收事件归并、调查与扩展。

- 先升级所有读写实例，确认原生五级兼容、来源鉴权、最小可见范围、控制健康入口和旧补查过滤，再添加副本路由。按影子接收、正式入库、归并、事件 RCA 顺序逐项开启。影子状态与正式状态隔离。切换前核对已结束水位与活动轮次，禁止批量重放历史副作用。
- 原路径异常时先撤新增路由和 receiver，对照变更前命中集，原 Morse、Watchdog 和抑制配置保持原样。停止自动调查和新写入，冻结或排空任务，再停用独立凭据。保存已接收记录和观测缺口，逐轮核对。
- 已写入新等级、镜像或控制状态后不能直接退回只识别三级的旧二进制。保留兼容读取和禁止副作用的版本。按 [RFC-014 第 7 节](../../rfc/RFC-014-aiops-alert-center.md) 处理数据与回退限制。
