# AIOps Alert Center M0 — 规则盘点与路由命中集摘要（Task A）

- **范围**：基于 `prom.aiops.cgzair.com` 与 KPS Alertmanager 的只读快照，生成规则清单、Alertmanager 路由真值表、活动告警路由对账与脱敏路由配置。严格只读：未修改仓库、数据库、集群对象、Prometheus/Alertmanager 配置，未发送通知、未建单、未触发工作流/表单测试，未读取 Kubernetes Secret。
- **证据标记**：`[现场观测]` 带快照时间与来源；`[代码结论]` 带 `file:line`（本 Task 未新增代码结论）；`[合成]` 表示按配置/规则枚举或模拟；`[缺口]/[未核实]` 表示无法从只读快照证明。
- **产物**（同目录 `docs/superpowers/specs/`，文件名前缀 `2026-12-30-aiops-m0-`）：`rule-inventory.csv`（219 行）、`route-hit-set.csv`（189 行）、`active-alert-routes.csv`（48 行）、`route-config-sanitized.yaml`、`inventory-summary.md`（本文件）。下文沿用短文件名，对应同目录 `2026-12-30-aiops-m0-<短名>`。

## 0. 快照与输入

| 输入 | UTC 观测/生成时间 | 来源 / 命令 | 用途 |
| --- | --- | --- | --- |
| `live-rules.json` | `2026-12-29T16:26:53Z` | `GET https://prom.aiops.cgzair.com/api/v1/rules?type=alert` | 规则盘点主数据 `[现场观测]` |
| `live-am-config-sanitized.json` | `2026-12-29T16:27:16Z` | `kubectl --context kubernetes-admin@kubernetes get --raw "/api/v1/namespaces/cgzair-aiops/services/kps-kube-prometheus-stack-alertmanager:9093/proxy/api/v2/status"`（经脱敏器） | 路由树/接收器/抑制规则 `[现场观测]` |
| `live-am-alerts.json`、`live-am-groups.json` | `2026-12-29T16:27:16Z–16:27:17Z` | 同上 service proxy `/api/v2/alerts`、`/api/v2/alerts/groups` | 活动告警对账 `[现场观测]` |
| `live-am-silences.json` | `2026-12-29T16:27:16Z` | 同上 `/api/v2/silences`（内容 `[]`） | 静默基线 `[现场观测]` |
| `live-am-alerts-allflags.json`、`live-am-groups-allflags.json` | `2026-12-29T16:35:05Z` | 同上 all-flags 复核 | 指纹 48/48 与默认查询一致 `[现场观测]` |
| StatefulSet 副本/镜像 | `2026-12-29T16:34:00Z` | `kubectl --context kubernetes-admin@kubernetes -n cgzair-aiops get statefulset ...` 选定非敏感字段 | Alertmanager `replicas=1`、`ready=1` `[现场观测]` |
| `live-summary.json` | generated `2026-12-29T16:39:20Z`，observed `16:26:53Z` | Track 4 机读摘要 | 交叉核对（非唯一来源） |
| `04-live-monitoring.md` | 本地 mtime `2026-12-30 00:42 +0800` | Track 4 现场审计笔记 | 观测佐证、标签来源、缺口 |
| 既有快照 `prom_rules.json`、`am_sanitized.json`、`am_alerts.json`、`am_groups.json`、`am_silences.json` | 文件 mtime `2026-12-30 00:24:05 +0800`（约 `2026-12-29T16:24Z`） | 任务提供的 baseline | 仅作一致性核对：规则/路由树/抑制规则/告警指纹均与 `live-*` 一致；`am_sanitized.json` 的旧邮箱字段**未复制** |

> `[现场观测]` `live-rules.json` 与 `prom_rules.json` 的 219 条规则（组名、规则名、时长、静态标签、查询、告警实例）逐项一致；`live-am-config-sanitized.json` 与 `am_sanitized.json` 的路由树及 12 条 inhibit 规则一致；`live-am-alerts.json` 与 `am_alerts.json` 的 48 个 fingerprint 一致。因此本文件统一引用 `live-*`。`am_alerts.json`/`live-am-alerts.json` 原始标签含个人数据，本任务仅提取路由相关字段与计数，不复制任何 owner/手机号/unionid/userid/个人邮箱/实例/主机名。

## 1. 规则盘点（36 组 / 219 条）

`[现场观测]` `live-rules.json`：36 个告警组、219 条告警规则（全部 `type=alerting`）；去重 `alertname` 192 个；`firing` 实例 48、`pending` 实例 3；规则 health `ok` 218、`err` 1（`SystemLoadHigh`）。

- **字段口径**：`rule_id=r001..r219` 按 `/api/v1/rules` 返回的组顺序、组内规则顺序编号；`level` 保留原始字符串（空表示无该标签）；`severity_cn` 映射 `disaster=灾难, critical=严重, important=重要, warning=一般, info=信息, none=控制信号`；`category/signal/actionable/alert_name_cn` 取规则静态标签，缺失留空；`expr_sha256` 为原始 `query` 字符串 UTF-8 的 SHA-256；`static_labels_json` 为排除空值后的静态标签 JSON（键排序，本快照仅含 `severity, level, actionable, alert_name_cn, category, signal, long, short, resource`，已核验无 PII）。`[代码结论]` 无；`[现场观测]` 来自 `live-rules.json`；口径为 `[合成]`。
- **`rule_role` / `contract_class`**：`rule_role` 按规则语义角色，`control` 仅 `Watchdog`、`InfoInhibitor`（均为 `severity=none`），其余 217 条 `business`；`contract_class` 按设计契约分类，`severity ∈ {disaster,critical,important,warning,info}` 为 `business`（217 条），`none` 为 `control`（2 条）。本快照两者一致、交集为 0。`[合成]`（依据 HLD-004 与接入设计分类；计数来自 `[现场观测]` `live-rules.json`）
- **数量校验**：36 组 / 219 行；`has_level=yes` 60 / `no` 159；`level` 取值 `0`×20、`2`×31、`3`×2、`4`×7（无 `1`、无 `5`）；`severity`：disaster 20、critical 72、important 2、warning 116、info 7、none 2；`rule_role` 217/2，`contract_class` 217/2；firing 48、pending 3；去重名称 192；跨 severity 名称 14；同名+同 severity+同 level 重复组 11（涉及 24 条规则）；不存在同名多 `level`（0 个名称）。`[现场观测]`

### 1.1 severity × level 矩阵（规则数）

| severity | 中文 | 无 level | 0 | 1 | 2 | 3 | 4 | 5 | 合计 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `disaster` | 灾难 | 0 | 20 | 0 | 0 | 0 | 0 | 0 | 20 |
| `critical` | 严重 | 41 | 0 | 0 | 31 | 0 | 0 | 0 | 72 |
| `important` | 重要 | 0 | 0 | 0 | 0 | 2 | 0 | 0 | 2 |
| `warning` | 一般 | 109 | 0 | 0 | 0 | 0 | 7 | 0 | 116 |
| `info` | 信息 | 7 | 0 | 0 | 0 | 0 | 0 | 0 | 7 |
| `none` | 控制信号 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 2 |
| **合计** | | **159** | **20** | **0** | **31** | **2** | **7** | **0** | **219** |

### 1.2 category × signal 交叉表（仅 60 条带扩展标签规则）

| category \ signal | errors | latency | saturation | traffic | 合计 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `availability` | 21 | 0 | 2 | 0 | 23 |
| `capacity` | 0 | 0 | 7 | 0 | 7 |
| `configuration` | 11 | 0 | 0 | 0 | 11 |
| `performance` | 1 | 3 | 10 | 5 | 19 |
| **合计** | **33** | **3** | **19** | **5** | **60** |

`[现场观测]` 60 条扩展规则同时含 `level`、`actionable="true"`、`category`、`signal`、`alert_name_cn`；其余 159 条上述字段全空（`category/signal` 缺失，需后续完整分类，见 §6 `[缺口]`）。60 条中 `alert_name_cn` 去重后仅 47 个（重复示例：5 条数据库规则共用 `数据库实例不可用(灾难)`；Linux/Windows 各 7 对同名；SSL 2 对），显示名不能作为规则身份。`[现场观测]`

### 1.3 36 个规则组与规则名（按 API 返回顺序）

- **alertmanager.rules** — 9 rules；level-bearing 0；severity: critical 6, warning 3. Rules: AlertmanagerFailedReload, AlertmanagerMembersInconsistent, AlertmanagerFailedToSendAlerts, AlertmanagerClusterFailedToSendAlerts, AlertmanagerClusterFailedToSendAlerts, AlertmanagerConfigInconsistent, AlertmanagerClusterDown, AlertmanagerClusterCrashlooping, AlertmanagerClusterFailedPeers
- **config-reloaders** — 1 rule；level-bearing 0；severity: warning 1. Rules: ConfigReloaderSidecarErrors
- **etcd** — 15 rules；level-bearing 0；severity: critical 6, warning 9. Rules: etcdMembersDown, etcdInsufficientMembers, etcdNoLeader, etcdHighNumberOfLeaderChanges, etcdHighNumberOfFailedGRPCRequests, etcdHighNumberOfFailedGRPCRequests, etcdGRPCRequestsSlow, etcdMemberCommunicationSlow, etcdHighNumberOfFailedProposals, etcdHighFsyncDurations, etcdHighFsyncDurations, etcdHighCommitDurations, etcdDatabaseQuotaLowSpace, etcdExcessiveDatabaseGrowth, etcdDatabaseHighFragmentationRatio
- **general.rules** — 3 rules；level-bearing 0；severity: warning 1, none 2. Rules: TargetDown, Watchdog, InfoInhibitor
- **kube-apiserver-slos** — 4 rules；level-bearing 0；severity: critical 2, warning 2. Rules: KubeAPIErrorBudgetBurn, KubeAPIErrorBudgetBurn, KubeAPIErrorBudgetBurn, KubeAPIErrorBudgetBurn
- **kube-state-metrics** — 4 rules；level-bearing 0；severity: critical 4. Rules: KubeStateMetricsListErrors, KubeStateMetricsWatchErrors, KubeStateMetricsShardingMismatch, KubeStateMetricsShardsMissing
- **kubernetes-apps** — 17 rules；level-bearing 0；severity: warning 17. Rules: KubePodCrashLooping, KubePodNotReady, KubeDeploymentGenerationMismatch, KubeDeploymentReplicasMismatch, KubeDeploymentRolloutStuck, KubeStatefulSetReplicasMismatch, KubeStatefulSetGenerationMismatch, KubeStatefulSetUpdateNotRolledOut, KubeDaemonSetRolloutStuck, KubeContainerWaiting, KubeDaemonSetNotScheduled, KubeDaemonSetMisScheduled, KubeJobNotCompleted, KubeJobFailed, KubeHpaReplicasMismatch, KubeHpaMaxedOut, KubePdbNotEnoughHealthyPods
- **kubernetes-resources** — 8 rules；level-bearing 0；severity: warning 5, info 3. Rules: KubeCPUOvercommit, KubeMemoryOvercommit, KubeCPUQuotaOvercommit, KubeMemoryQuotaOvercommit, KubeQuotaAlmostFull, KubeQuotaFullyUsed, KubeQuotaExceeded, CPUThrottlingHigh
- **kubernetes-storage** — 5 rules；level-bearing 0；severity: critical 3, warning 2. Rules: KubePersistentVolumeFillingUp, KubePersistentVolumeFillingUp, KubePersistentVolumeInodesFillingUp, KubePersistentVolumeInodesFillingUp, KubePersistentVolumeErrors
- **kubernetes-system** — 2 rules；level-bearing 0；severity: warning 2. Rules: KubeVersionMismatch, KubeClientErrors
- **kubernetes-system-apiserver** — 7 rules；level-bearing 0；severity: critical 2, warning 5. Rules: KubeClientCertificateExpiration, KubeClientCertificateExpiration, KubeAggregatedAPIErrors, KubeAggregatedAPIDown, KubeAPIDown, KubeAPIInstanceUnreachable, KubeAPITerminatedRequests
- **kubernetes-system-controller-manager** — 2 rules；level-bearing 0；severity: critical 1, warning 1. Rules: KubeControllerManagerDown, KubeControllerManagerInstanceUnreachable
- **kubernetes-system-kube-proxy** — 2 rules；level-bearing 0；severity: critical 1, warning 1. Rules: KubeProxyDown, KubeProxyInstanceUnreachable
- **kubernetes-system-kubelet** — 16 rules；level-bearing 0；severity: critical 3, warning 10, info 3. Rules: KubeNodeNotReady, KubeNodePressure, KubeNodeUnreachable, KubeletTooManyPods, KubeNodeReadinessFlapping, KubeNodeEviction, KubeletPlegDurationHigh, KubeletPodStartUpLatencyHigh, KubeletClientCertificateExpiration, KubeletClientCertificateExpiration, KubeletServerCertificateExpiration, KubeletServerCertificateExpiration, KubeletClientCertificateRenewalErrors, KubeletServerCertificateRenewalErrors, KubeletInstanceUnreachable, KubeletDown
- **kubernetes-system-scheduler** — 2 rules；level-bearing 0；severity: critical 1, warning 1. Rules: KubeSchedulerDown, KubeSchedulerInstanceUnreachable
- **node-exporter** — 26 rules；level-bearing 0；severity: critical 6, warning 19, info 1. Rules: NodeFilesystemSpaceFillingUp, NodeFilesystemSpaceFillingUp, NodeFilesystemAlmostOutOfSpace, NodeFilesystemAlmostOutOfSpace, NodeFilesystemFilesFillingUp, NodeFilesystemFilesFillingUp, NodeFilesystemAlmostOutOfFiles, NodeFilesystemAlmostOutOfFiles, NodeNetworkReceiveErrs, NodeNetworkTransmitErrs, NodeHighNumberConntrackEntriesUsed, NodeTextFileCollectorScrapeError, NodeClockSkewDetected, NodeClockNotSynchronising, NodeRAIDDegraded, NodeRAIDDiskFailure, NodeFileDescriptorLimit, NodeFileDescriptorLimit, NodeCPUHighUsage, NodeSystemSaturation, NodeMemoryMajorPagesFaults, NodeMemoryHighUtilization, NodeDiskIOSaturation, NodeSystemdServiceFailed, NodeSystemdServiceCrashlooping, NodeBondingDegraded
- **node-network** — 1 rule；level-bearing 0；severity: warning 1. Rules: NodeNetworkInterfaceFlapping
- **prometheus** — 23 rules；level-bearing 0；severity: critical 6, warning 17. Rules: PrometheusBadConfig, PrometheusSDRefreshFailure, PrometheusKubernetesListWatchFailures, PrometheusNotificationQueueRunningFull, PrometheusErrorSendingAlertsToSomeAlertmanagers, PrometheusNotConnectedToAlertmanagers, PrometheusTSDBReloadsFailing, PrometheusTSDBCompactionsFailing, PrometheusNotIngestingSamples, PrometheusDuplicateTimestamps, PrometheusOutOfOrderTimestamps, PrometheusRemoteStorageFailures, PrometheusRemoteWriteBehind, PrometheusRemoteWriteDesiredShards, PrometheusRuleFailures, PrometheusMissingRuleEvaluations, PrometheusTargetLimitHit, PrometheusLabelLimitHit, PrometheusScrapeBodySizeLimitHit, PrometheusScrapeSampleLimitHit, PrometheusTargetSyncFailure, PrometheusHighQueryLoad, PrometheusErrorSendingAlertsToAnyAlertmanager
- **prometheus-operator** — 12 rules；level-bearing 0；severity: warning 12. Rules: PrometheusOperatorListErrors, PrometheusOperatorWatchErrors, PrometheusOperatorSyncFailed, PrometheusOperatorReconcileErrors, PrometheusOperatorStatusUpdateErrors, PrometheusOperatorNodeLookupErrors, PrometheusOperatorNotReady, PrometheusOperatorRejectedResources, PrometheusOperatorResourceError, PrometheusOperatorResourceError, PrometheusOperatorResourceError, PrometheusOperatorResourceError
- **account-lifecycle-alerts** — 2 rules；level-bearing 2；severity: disaster 1, critical 1. Rules: AccountExpiringDisaster, AccountExpiringCritical
- **apple-profile-lifecycle-alerts** — 2 rules；level-bearing 2；severity: disaster 1, critical 1. Rules: AppleProfileExpiringDisaster, AppleProfileExpiringCritical
- **certificate-lifecycle-alerts** — 2 rules；level-bearing 2；severity: disaster 1, critical 1. Rules: CertificateExpiringDisaster, CertificateExpiringCritical
- **clickhouse-database-alerts** — 1 rule；level-bearing 1；severity: disaster 1. Rules: ClickHouseInstanceDown
- **mysql-database-alerts** — 1 rule；level-bearing 1；severity: disaster 1. Rules: MySQLInstanceDown
- **oracle-database-alerts** — 3 rules；level-bearing 3；severity: disaster 1, critical 2. Rules: OracleInstanceDown, OracleDataGuardLagHigh, OracleTablespaceHighUtilization
- **postgresql-database-alerts** — 1 rule；level-bearing 1；severity: disaster 1. Rules: PostgreSQLInstanceDown
- **redis-database-alerts** — 1 rule；level-bearing 1；severity: disaster 1. Rules: RedisInstanceDown
- **idc-environment-monitoring** — 2 rules；level-bearing 2；severity: critical 2. Rules: PrecisionAirConFaultAlarmActive, DataCenterTemperatureHigh
- **idc-power-monitoring** — 10 rules；level-bearing 10；severity: disaster 3, critical 3, warning 4. Rules: EnvMonitorUPSOffline, EnvMonitorNormalDeviceOffline, UPSBatteryVoltageLow, UPSBatteryDischargeCurrentHigh, UPSInputFrequencyOutOfRange, UPSBatteryChargingCurrentHigh, UPSBatteryDischargingCritical, UPSBatteryCapacityDisaster, UPSFaultAlarmActive, UPSBackupTimeInsufficient
- **network-device-alerts** — 5 rules；level-bearing 5；severity: disaster 2, important 2, warning 1. Rules: DeviceUnavailable, TCPRetransmitRateHigh, InterfaceInErrorRateHigh, IPFragFailRateHigh, UDPNoPortsRateHigh
- **linux-server-resources** — 14 rules；level-bearing 14；severity: disaster 3, critical 11. Rules: ServerNodeDown, CPUHighUtilization, CPUIowaitHigh, SystemLoadHigh, MemoryHighUtilization, DiskCapacityDisaster, DiskCapacityCritical, DiskIOHighUtilization, NetworkReceiveHigh, NetworkTransmitHigh, TCPConnectionsExceeded, ConntrackHighUtilization, ClockSkewDetected, InodeHighUtilization
- **windows-server-monitoring** — 8 rules；level-bearing 8；severity: disaster 1, critical 6, warning 1. Rules: CPUHighUtilization, MemoryHighUtilization, DiskCapacityDisaster, DiskCapacityWarning, NetworkReceiveHigh, NetworkTransmitHigh, TCPConnectionsExceeded, ClockSkewDetected
- **windows-server-resources** — 1 rule；level-bearing 1；severity: disaster 1. Rules: ServerNodeDown
- **other-service-monitoring** — 1 rule；level-bearing 1；severity: disaster 1. Rules: GenericServiceDown
- **ssl-blackbox-expiry-alerts** — 3 rules；level-bearing 3；severity: disaster 1, critical 1, warning 1. Rules: SSLCertExpiringWarning, SSLCertExpiringCritical, SSLCertExpiringDisaster
- **vmware-resource-monitoring** — 3 rules；level-bearing 3；severity: critical 3. Rules: VMwareDatastoreCapacityCritical, VMwareHostMemoryHigh, VMwareVMMemoryHigh

`[现场观测]` 组数与规则名来自 `live-rules.json`；kube-prometheus-stack 19 组/159 条规则全部无 `level`，定制 17 组/60 条全部带 `level`（对应 `live-summary.json` 的对象归属统计；本 Task 未重新读取 Kubernetes PrometheusRule 对象）。`SystemLoadHigh` 规则 `health=err`、`lastError` 为 duplicate series/many-to-many，规则 API 仍显示 1 个 firing 实例但 16:27:16Z 与 16:35:05Z Alertmanager 均无该告警（`[现场观测]` `live-rules.json`、`04-live-monitoring.md` §1.5/§4.3；根因不在此处断言）。

### 1.4 跨 severity（跨等级）名称（14 个，均无 level）

`[现场观测]` 同名不同 `severity` 共 14 个，涉及 30 条规则；均无 `level`。其中 `KubeAPIErrorBudgetBurn` 有 4 条定义（critical×2、warning×2），其余 13 个各 2 条。

| alertname | severity 组合 | 规则数 | 所在组 |
| --- | --- | ---: | --- |
| `AlertmanagerClusterFailedToSendAlerts` | critical×1, warning×1 | 2 | alertmanager.rules |
| `etcdHighFsyncDurations` | critical×1, warning×1 | 2 | etcd |
| `etcdHighNumberOfFailedGRPCRequests` | critical×1, warning×1 | 2 | etcd |
| `KubeAPIErrorBudgetBurn` | critical×2, warning×2 | 4 | kube-apiserver-slos |
| `KubeClientCertificateExpiration` | critical×1, warning×1 | 2 | kubernetes-system-apiserver |
| `KubePersistentVolumeFillingUp` | critical×1, warning×1 | 2 | kubernetes-storage |
| `KubePersistentVolumeInodesFillingUp` | critical×1, warning×1 | 2 | kubernetes-storage |
| `KubeletClientCertificateExpiration` | critical×1, warning×1 | 2 | kubernetes-system-kubelet |
| `KubeletServerCertificateExpiration` | critical×1, warning×1 | 2 | kubernetes-system-kubelet |
| `NodeFileDescriptorLimit` | critical×1, warning×1 | 2 | node-exporter |
| `NodeFilesystemAlmostOutOfFiles` | critical×1, warning×1 | 2 | node-exporter |
| `NodeFilesystemAlmostOutOfSpace` | critical×1, warning×1 | 2 | node-exporter |
| `NodeFilesystemFilesFillingUp` | critical×1, warning×1 | 2 | node-exporter |
| `NodeFilesystemSpaceFillingUp` | critical×1, warning×1 | 2 | node-exporter |

### 1.5 同名 + 同 severity + 同 level 重复（11 组，涉及 24 条规则）

| alertname | severity | level | 条数 | 不同静态标签集 | 不同 expr | 时长(s) | 所在组 | 说明 |
| --- | --- | --- | ---: | ---: | ---: | --- | --- | --- |
| `CPUHighUtilization` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `ClockSkewDetected` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `DiskCapacityDisaster` | disaster | 0 | 2 | 1 | 2 | 180 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `KubeAPIErrorBudgetBurn` | critical | 无 | 2 | 2 | 2 | 120, 900 | kube-apiserver-slos（同组） | 靠 `long`/`short` 区分 |
| `KubeAPIErrorBudgetBurn` | warning | 无 | 2 | 2 | 2 | 3600, 10800 | kube-apiserver-slos（同组） | 靠 `long`/`short` 区分 |
| `MemoryHighUtilization` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `NetworkReceiveHigh` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `NetworkTransmitHigh` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |
| `PrometheusOperatorResourceError` | warning | 无 | 4 | 4 | 4 | 300 | prometheus-operator（同组） | 靠 `resource` 区分 |
| `ServerNodeDown` | disaster | 0 | 2 | 2 | 2 | 60 | linux-server-resources / windows-server-resources | 靠 `alert_name_cn` 区分（Linux/Windows） |
| `TCPConnectionsExceeded` | critical | 2 | 2 | 1 | 2 | 600 | linux-server-resources / windows-server-monitoring | 静态标签完全相同 |

`[现场观测]+[合成]` 7 组 Linux/Windows 规则的静态标签（含 `alert_name_cn`）完全一致，仅查询/注解不同；去重必须使用最终完整标签集（接入设计 `prometheus:v1:` 摘要），不能只用 `alertname`、`alertname+severity+level` 或静态标签。`PrometheusOperatorResourceError` 与 `KubeAPIErrorBudgetBurn` 分别靠 `resource`、`long/short` 区分。`[现场观测]` 当前无任何 `alertname` 拥有多个 `level` 值，活动告警中也不存在同 `alertname+instance` 不同 `level` 配对。

## 2. Alertmanager 路由与真值表（189 行）

`[现场观测]` `live-am-config-sanitized.json`（16:27:16Z）：Alertmanager 0.35.1，单副本（StatefulSet 16:34:00Z `replicas=1, ready=1`），cluster `disabled`、peers 0；根路由 `receiver=nxmorse_send_to_blackhole`、`group_by=["alertname"]`、`group_wait=10s`、`group_interval=1m`、`repeat_interval=12h`、`continue=false`；7 个平铺子路由全部 `continue=false`；12 条 inhibit 规则；1 个 template；0 silences；7 个 receiver。

### 2.1 路由树与首命中分布（1-based route #）

| route # | receiver | matchers（AND；缺失标签按空串匹配；`=~` 全锚定） | 覆盖 repeat_interval | 真值表首命中行数 | 可达性 |
| ---: | --- | --- | --- | ---: | --- |
| 1 | `nxmorse_send_to_blackhole` | `ci_mon_alert_enabled="0"`, `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 54 | 可达 |
| 2 | `nxmorse_send_to_blackhole` | `ci_mon_enabled="0"`, `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 36 | 可达 |
| 3 | `nxmorse_send_to_database` | `level=~"4\|5"` | 继承 12h | 24 | 可达 |
| 4 | `nxmorse_send_to_yidaflow` | `ci_mon_alert_enabled="1"`, `ci_mon_enabled="1"`, `environment="prod"`, `level=~"0\|1\|2\|3"` | `6h` | 4 | 可达 |
| 5 | `nxmorse_send_to_database` | `environment=~"dev\|test\|pre\|uat"`, `level="4"` | `1d` | **0** | **死分支/不可达**（被 route #3 完全遮蔽） |
| 6 | `nxmorse_send_to_blackhole` | `level=~"0\|1\|2\|3\|4\|5"` | 继承 12h | 44 | 可达 |
| 7 | `nxmorse_send_to_blackhole` | （无 matcher，恒真兜底） | 继承 12h | 27 | 可达 |
| root fallback | `nxmorse_send_to_blackhole` | （无 matcher） | 12h | 0 | 不可达（route #7 恒真） |

`[合成]` 真值表 `route-hit-set.csv` 对 `level ∈ {none(缺失),0,1,2,3,4,5}` × `ci_mon_alert_enabled ∈ {0,1,missing}` × `ci_mon_enabled ∈ {0,1,missing}` × `environment_class ∈ {prod,dev_test_pre_uat,missing}` 做 7×3×3×3=189 行完整枚举；`matched_route_index` 为 1-based（对应上表 route # / YAML `route_index`；0-based 配置数组下标为 `route_index - 1`，即 Track 4 笔记中的 index）。所有 `continue=false`，首命中即最终 receiver；route #7 恒真，故 `fallback` 行数为 0。`dev/test/pre/uat` 四值对每个组合逐一验证结果完全一致（真值表以代表值 `dev` 求值，`note` 已标注）。`reachable` 列全部为 `yes`，因为每行记录的是实际首命中路由（均可达）；死分支 route #5 永远不会成为首命中，故不出现在 `matched_route_index=5` 中，已在 9 个 `level=4` 且 `environment_class=dev_test_pre_uat` 的行（3×3 个 flag 组合，实际分别命中 route #1/#2/#3）的 `note` 中标注其被遮蔽。`[合成]` 189 行与 `live-summary.json` 288 行真值表的重叠 189 个组合逐行一致（0 mismatch）。

**关键语义**（按优先级，`[合成]` 自配置枚举）：
1. `level` 缺失（none）→ route #7 → blackhole；无论 `ci_mon_*` 或 `environment` 取何值（27 行）。
2. `level ∈ 0–5` 且 `ci_mon_alert_enabled="0"` → route #1 → blackhole（54 行）；即使 `ci_mon_enabled="0"` 也先命中 route #1。
3. 否则 `ci_mon_enabled="0"` → route #2 → blackhole（36 行）。
4. 否则 `level ∈ {4,5}` → route #3 → database（24 行；与 environment / 另一 flag 无关；route #5 永不可达）。
5. 否则 `level ∈ {0,1,2,3}` 且两 flag 均非 0（即 1 或 missing）：仅当 `ci_mon_alert_enabled=1 & ci_mon_enabled=1 & environment="prod"` → route #4 → yidaflow（4 行：level 0/1/2/3）；其余 → route #6 → blackhole（44 行）。

**死分支与未用 receiver**：`[现场观测]` 配置中 route #5（dev/test/pre/uat + level=4 → database）被 route #3 完全覆盖，且其 `repeat_interval=1d` 永不生效；根 receiver 因 route #7 无 matcher 而不可达；`dingtalk_webhook`、`dingtalk_webhook_mention_all`、`dingtalk_webhook_mention_users`、`email` 4 个 receiver 无任何 route/root 引用，可达性为 0；`nxmorse_send_to_database` 虽被 route #5 引用，但仍经 route #3 可达。`[缺口]` 12 条 inhibit 规则均以 `level=a` 抑制 `level=b` 且 `equal=[instance, alertname]`；当前无任何 `alertname` 定义多个 `level`，故没有可命中的源/目标对（`[合成]`）；若设计意图是跨规则抑制同实例其他告警，`equal` 含 `alertname` 会阻止该行为，需复核。

**路由标签与静态规则标签的差异**：`[现场观测]` 219 条规则的静态标签键仅有 `severity/level/actionable/alert_name_cn/category/signal/long/short/resource`；`ci_mon_alert_enabled`、`ci_mon_enabled`、`environment` 不在任何规则静态标签中（`live-summary.json` 的 219 条查询扫描显示这些标签在 query 中出现 0 次；`04-live-monitoring.md` §5.1–§5.2）。`[合成]` 仅用静态标签跑同一路由树：159 条无 level → route #7 blackhole；53 条 level 0/2/3 → route #6 blackhole；7 条 level 4 → route #3 database；route #1/#2/#4 命中为 0。实际路由依赖抓取时富化的最终标签（Consul metadata `labelmap`、`ci_environment→environment`、远程写标签、Prometheus `external_labels`）。

## 3. 活动告警路由对账（48 条）

`[现场观测]` 16:27:16Z Alertmanager `/api/v2/alerts`：48 条 active；`/api/v2/alerts/groups`：26 个 group，最大组 6 条（`RedisInstanceDown` → yidaflow）；silences 0；active/suppressed/unprocessed = 48/0/0（16:35:54Z metrics）；全部告警 `silencedBy/inhibitedBy/mutedBy` 为空；all-flags 16:35:05Z 复核 fingerprint 集合与默认查询一致（48/48）。活动告警含 16 条无 `level`、2 条 `ci_mon_alert_enabled=0`/`ci_mon_enabled=1`、3 条非 prod（dev/test）level 0，均按配置落 blackhole；1 条 level 4（`DiskCapacityWarning`，prod/1/1）落 database；24 条落 yidaflow。`[合成+现场观测]` 用 §2 路由树对 48 条活动告警逐条模拟（输入为实际最终标签中的 `level/ci_mon_*/environment`），**48/48 与实际 receiver 一致（0 mismatch）**；`receiver_group`（按 fingerprint 从 groups API 关联）48/48 与实际一致；每条告警 receiver 数均为 1。`active-alert-routes.csv` 按 `(alertname,severity,level,environment_class,flags,...)` 排序，48 行对应 26 种唯一组合（无 `instance`/主机名等 PII）。

| 维度 | 分布（实际 = 模拟 = group receiver） |
| --- | --- |
| receiver | `nxmorse_send_to_yidaflow` 24（8 组）；`nxmorse_send_to_blackhole` 23（17 组）；`nxmorse_send_to_database` 1（1 组） |
| severity | disaster 24（yidaflow 19 / blackhole 5）；critical 9（yidaflow 5 / blackhole 4）；warning 14（blackhole 13 / database 1）；none 1（blackhole 1） |
| level | `0` 24（yidaflow 19 / blackhole 5）；`2` 7（yidaflow 5 / blackhole 2）；`4` 1（database 1）；无 level 16（全 blackhole，route #7） |
| environment_class | prod 27（yidaflow 24 / blackhole 2 / database 1）；dev_test_pre_uat 3（全 blackhole）；missing 18（全 blackhole） |
| flags (`alert_enabled`/`mon_enabled`) | `1/1` 28（yidaflow 24 / blackhole 3 / database 1）；`0/1` 2（blackhole，route #1）；`missing/missing` 18（全 blackhole：16 无 level + 2 远程写 level-bearing → route #6） |
| 命中路由 | route #1: 2；route #3: 1；route #4: 24；route #6: 5（其中 2 条 flag 缺失的 level-bearing + 3 条非 prod level 0）；route #7: 16 |

`[现场观测]` 与 Prometheus 规则实例的差异（`04-live-monitoring.md` §4.3）：KPS Prometheus 48 条 firing 中 47 条到达 Alertmanager，1 条为 `SystemLoadHigh`（规则 health=err，Alertmanager 无）；Alertmanager 48 条中 1 条为外部 `nexus-hilbert-prometheus` 来源的 `NexusHilbertCMDBQualityCriticalFindings`（warning/无 level，命中 route #7 blackhole）。“两边各 48 条”是抵消后的巧合，不能据此断言全部送达。`[现场观测]` 路由命中不等于投递成功：`04-live-monitoring.md` §4.4 观测到 yidaflow/database receiver 在 20 分钟窗口内因 Morse 返回 HTTP 500（错误消息含 MongoDB 超时）持续失败；本 Task 只验证路由归属，不声称原通知成功，也不对 Mongo 根因作结论。

## 4. 关键缺口、未核实项与最佳实践建议

- **`[缺口]` Receiver 端点**：Alertmanager 0.35.1 `/api/v2/status` 将 webhook `url` 与 Bearer credentials 掩码为 `<secret>`；`route-config-sanitized.yaml` 的 `endpoint.host_path` 为 `null`，无法给出真实 host+path 或与 Morse 路径的一一对应。未读取 Kubernetes Secret。建议运维在受控环境核对（只保留 host+path，不导出凭据），并验证 3 个 nxmorse receiver 与 Morse 端点映射。`[未核实]` 现场 URL 未直接证实；`[代码结论]` Morse 侧存在 `POST /api/v1/webhook/dingtalk/blackhole`（`nexus-morse/app/api/v1/endpoints/dingtalk.py:182-185`）、`POST /api/v1/webhook/dingtalk/database/alerts`（同文件 `633-681`）、`POST /api/v1/webhook/dingtalk/yidaflow/instances`（同文件 `2236-2436, 2426`），路由前缀见 `nexus-morse/app/api/v1/router.py:16-33`；receiver 命名与这些路径语义相符，但实际 URL host/path 仍是 `[未核实]`。
- **`[缺口]` 静态标签 ≠ 最终标签**：路由依赖 `ci_mon_alert_enabled`、`ci_mon_enabled`、`environment`，它们来自 Consul metadata 的 `labelmap` 与 relabel（13 个 Consul job 显式映射 `environment`；`consul-prometheus-scrape` 与 `vmware` 无显式 `environment` relabel）；另有远程写 job-less 序列（无 `job/instance/ci_*/environment`）与第二个来源 `nexus-hilbert-prometheus`（无 `external_labels`，只有 1 条活动告警）。`[现场观测]` 当前所有规则静态标签、抓取 relabel、external_labels、51 条 Prometheus 告警与 48 条 Alertmanager 告警中均无 `cluster` 标签；仅 1 条远程写活动告警带 `cluster_id`。M1 若按 `cluster` 分流，需先由可信来源绑定/relabel 生成，不能从 `environment` 推断。
- **`[缺口]` `severity` 未参与当前路由**：路由仅匹配 `level/ci_mon_*/environment`；159 条无 `level` 的 kube-prometheus-stack 规则（含全部 info 与 critical/warning 标准规则）在当前树中恒落 blackhole（route #7）；其中包含 7 条 info（设计上仅上下文）与 41 条 critical、109 条 warning。`level=1`、`level=5` 无任何规则产生（真值表中仅合成组合；route #4 的 level=1 行与 route #3 的 level=5 行均无现场规则来源）。`severity` 与等级映射（disaster→0、critical→2、important→3、warning→4，且仅 60 条）只是静态标签约定，不代表 CMDB 等级或 P 级。
- **`[缺口]` 159 条规则缺少 `category/signal/actionable/alert_name_cn`**：设计（接入设计/HLD）要求“其余 159 条也需完整分类”。当前 `rule-inventory.csv` 按要求保留空值，未臆造分类；应在后续 M0/M1 由规则负责人补齐并复核（尤其对 info/actionable 与高危冲突）。`[缺口]` 60 条扩展规则的 `alert_name_cn` 仅 47 个去重值，且 7 组 Linux/Windows 规则静态标签完全相同；不得以显示名或静态标签作为告警身份。
- **`[缺口]` 抑制与分组**：12 条 inhibit 规则在当前规则集无可命中组合（`[合成]`）；`group_by=["alertname"]` 会把同 alertname 不同环境/实例合并（实际因命中不同 route 而拆成多个 group，例如 `DiskCapacityCritical`/`ServerNodeDown` 的 blackhole 组），groups API 未暴露 groupKey；`silences=0` 仅代表快照时刻。M1 回放需保留真实 `groupKey`/静默/抑制场景，不要假设 alertname 唯一或抑制生效。
- **`[未核实]` `SystemLoadHigh` 与外部来源**：规则 health=err 与告警不在 Alertmanager 的观测明确；重复序列精确来源（远程写 job-less 序列 vs 抓取）为 `04-live-monitoring.md` 的推断，未从 TSDB 内部证明。外部 `nexus-hilbert-prometheus` 与 KPS Prometheus 共用同一 Alertmanager，来源绑定不能只靠标签推断。
- **`[缺口]` 投递层与历史对照**：无历史变更前后路由命中集快照；本真值表为当前配置的静态枚举。Morse 侧是否真正落库/发送、blackhole 是否收到、Mongo 超时根因均不在本 Task 结论内。建议 M1 将 route 真值表、48 条活动告警对账与 219 条规则固定样本纳入回放回归，新增同级 `continue:true` 分支前后逐组合比对 0 差异。

## 5. 校验结果（读回断言）

- **`rule-inventory.csv`**（Python `csv.DictReader` 读回）：表头与列序精确匹配；219 行；`rule_id` 严格 `r001..r219`；36 个唯一 group；192 个唯一 alertname；`has_level` yes/no = 60/159；severity = disaster 20 / critical 72 / important 2 / warning 116 / info 7 / none 2；level = `''` 159 / `0` 20 / `2` 31 / `3` 2 / `4` 7；`rule_role` 与 `contract_class` 均 business 217 / control 2；firing 实例合计 48、pending 3；`expr_sha256` 均为 64 位 hex；`static_labels_json` 全部可解析且无空值；与 `live-summary.json` 的 219 条逐项（组、名称、severity、level、duration、expr_sha256、静态标签、firing/pending）一致，0 mismatch。`[现场观测]`
- **`route-hit-set.csv`**：表头与列序精确匹配；189 行；四维笛卡尔积 189 个唯一组合；命中分布 route #1 54、#2 36、#3 24、#4 4、#5 0、#6 44、#7 27、fallback 0；receiver 分布 blackhole 161 / database 24 / yidaflow 4；`reachable` 全为 yes（死分支通过 9 行 `note` 与摘要标注）；与 `live-summary.json` 288 行真值表重叠的 189 行逐行一致，0 mismatch；`dev/test/pre/uat` 等价性在 63 个组合上逐一验证通过。`[合成]`
- **`active-alert-routes.csv`**：表头与列序精确匹配；48 行；`match=yes` 48/48；`actual_receivers == simulated_receiver == receiver_group` 48/48；receiver 分布 yidaflow 24 / blackhole 23 / database 1；26 个唯一组合；all-flags 复核 fingerprint 一致。`[现场观测+合成]`
- **`route-config-sanitized.yaml`**：YAML 解析成功；`route.routes` 7 条、`receivers` 7 个、`inhibit_rules` 12 条；根路由字段、7 条子路由的 receiver/matchers/continue/repeat_interval、12 条 inhibit 规则与 `live-am-config-sanitized.json` 逐项一致；3 个 referenced / 4 个 unreferenced receiver 标记正确；未含 `url`、`http_config`、`authorization` 等敏感块，未含真实邮箱/手机号/IP/凭据。`[现场观测]`
- **PII/凭据扫描**：`rule-inventory.csv`、`route-hit-set.csv`、`active-alert-routes.csv` 中 email、中国手机号、IPv4、UUID、owner/unionid/userid/phone/token/password/secret/authorization 等模式均 0 命中；`route-config-sanitized.yaml` 中 email、手机号、IPv4、authorization/http_config 键、Bearer 值等均 0 命中；`inventory-summary.md` 不含真实个人数据/邮箱/IP/凭据。`[合成]`（扫描结果）
