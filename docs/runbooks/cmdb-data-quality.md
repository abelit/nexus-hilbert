# CMDB 数据质量监控与告警

适用：M5.2 CMDB 数据质量监控器、Prometheus 指标和 Alertmanager 规则。数据质量问题通常不会让服务进程宕机，但会直接影响 AIOps 影响面分析、影子对账和治理看板的可信度。

## 指标

CMDB `/metrics`（默认 `:9102`，Compose/K8s 的 `nexus-hilbert-cmdb` job）新增：

| 指标 | 类型 | 标签 | 说明 |
| --- | --- | --- | --- |
| `nexus_hilbert_cmdb_quality_findings` | gauge | `severity=critical\|warning` | 当前阈值评估得到的发现数量；每条 finding 归入一个级别 |
| `nexus_hilbert_cmdb_quality_missing_ratio` | gauge | `metric` | 缺失/问题比例 `[0,1]`：`host_kind`、`platform_type`、`cluster_type`、`service_instance_host`、`relation_orphan`、`relation_missing_evidence`、`identity_stale`、`lifecycle_missing` |
| `nexus_hilbert_cmdb_quality_last_success_timestamp_seconds` | gauge | — | 最近一次成功评估的 Unix 时间戳 |
| `nexus_hilbert_cmdb_quality_evaluation_duration_seconds` | histogram | — | 单次质量报告评估耗时 |
| `nexus_hilbert_cmdb_quality_evaluation_errors_total` | counter | — | 评估失败次数（DB 不可达、查询错误等） |
| `nexus_hilbert_cmdb_quality_snapshot_last_success_timestamp_seconds` | gauge | — | 最近一次自动趋势快照成功的时间戳（未启用快照时无序列） |
| `nexus_hilbert_cmdb_quality_snapshot_errors_total` | counter | — | 自动趋势快照写入失败次数 |

标签都是固定闭集，不含主机名、CI ID、模型 ID、URL 或任意属性名；不要扩展为高基数字段。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL` | `5m` | 评估质量报告并刷新指标的周期；`0` 关闭监控器（指标不再刷新） |
| `NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL` | `0` | 自动记录 `c_quality_snapshots` 的周期；`0` 关闭（默认）。启用后启动时先记录一次，之后按周期记录 |

- 监控器使用 `DefaultQualityThresholds()`；阈值调整当前仍通过 HTTP `GET /api/v1/cmdb/quality/findings?...` 或后续配置扩展，不在 Prometheus 侧改写阈值。
- 快照周期小于评估周期时，实际按评估周期执行（每次评估到期时写入）。
- 快照仅追加到 `c_quality_snapshots`，当前没有自动清理；请按数据保留策略管理该表大小，并避免多个 CMDB 副本同时启用自动快照导致重复趋势点。
- 关闭自动快照不会删除已有历史；关闭整个监控器（监控间隔为 `0`）后，`MonitorStale` 规则会按预期触发或需同时停用规则。

## 告警与处理

规则文件：`deploy/install/prometheus-rules.yml`；Helm 版本在 `deploy/kubernetes/nexus-hilbert/files/prometheus-rules.yml`（由 chart ConfigMap 以 `rules.yml` 加载，测试要求两份文件一致）。

| 告警 | 含义 | 排查/处理 |
| --- | --- | --- |
| `NexusHilbertCMDBDown` | CMDB `/metrics` 连续 2m 抓取失败 | 查 CMDB 容器/Pod、`/readyz`、数据库连接与进程日志；不要误判为数据质量问题 |
| `NexusHilbertCMDBQualityCriticalFindings` | 存在 critical 级别质量发现持续 15m | 打开控制台“数据质量”（`/cmdb/quality`）或调用 `GET /api/v1/cmdb/quality/findings`，按 `code`/`subject` 处理严重缺失；也可用 `nexus-hilbert-cmdb --quality-findings --fail-on-findings` 在定时任务中复核 |
| `NexusHilbertCMDBQualityWarningFindings` | 存在 warning 级别发现持续 1h | 结合治理覆盖、关系完整性和主机映射计划安排人工治理；确认阈值是否适合本环境 |
| `NexusHilbertCMDBQualityMonitorStale` | 质量评估超过 15m 未成功 | 检查 CMDB 日志中 `cmdb-quality-monitor` 或 `cmdb quality monitor: evaluation failed`，确认 DB 与监控间隔配置；默认 5m 周期下 15m 无成功即异常 |
| `NexusHilbertCMDBQualityEvaluationErrors` | 30m 内出现评估错误 | 先查数据库连接/超时与慢查询；评估错误不会立即清空上次成功指标，但会停止刷新 |
| `NexusHilbertCMDBQualitySnapshotErrors` | 30m 内自动快照写入失败 | 只需在启用 `SNAPSHOT_INTERVAL` 时关注；检查 `c_quality_snapshots` 写入权限、磁盘/DB 容量和日志 |

常用查询：

```promql
# 当前各类缺失比例
nexus_hilbert_cmdb_quality_missing_ratio

# 按级别查看发现数量
nexus_hilbert_cmdb_quality_findings

# 最近一次质量评估距今秒数
time() - nexus_hilbert_cmdb_quality_last_success_timestamp_seconds

# 质量评估 P95 耗时
histogram_quantile(0.95, sum(rate(nexus_hilbert_cmdb_quality_evaluation_duration_seconds_bucket[15m])) by (le))
```

## 只读基线联动

需要人工采集完整报告时，使用只读基线脚本（`--skip-migrations`，不触发迁移）：

```bash
scripts/cmdb-readonly-baseline.sh --output-dir /tmp/cmdb-baseline-$(date +%Y%m%d)
```

脚本会同时采集质量报告、阈值发现、schema 兼容性、主机映射计划和短生命周期实例清理 preview。详见 [CMDB 只读基线采集](../install/cmdb-readonly-baseline.md)。

## 回滚

- 仅关闭监控：`NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL=0` 后重启 CMDB；指标停止更新，历史快照与 CI/关系数据不变。
- 仅关闭自动快照：`NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL=0` 后重启；已写入的趋势点保留。
- 规则变更可先更新 Prometheus rule_files 并 reload；如误告警，核对 `/metrics` 实际序列和评估时间戳后再决定是否调整 `for` 或阈值。
