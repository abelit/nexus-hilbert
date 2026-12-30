# M0 脱敏回放样本集与预期结果

- 生成时间：规则矩阵 `2026-12-29T16:54:45Z`；场景用例 `2026-12-29T16:57:05Z`；复核修订 `2026-12-29T17:32:48Z`（UTC；以 JSON 内字段为准）
- 设计基线：Hilbert `main` 分支 `52c6967d`；nexus-morse `HEAD 6a31641`（工作区含未提交 v2.1.3 变更，部署镜像 `nexus-morse:v2.1.3`）
- 交付物（同目录 `docs/superpowers/specs/`，均为本次只读调查生成；未修改代码/数据库/集群对象/Prometheus/Alertmanager 配置，未发送通知/工单/工作流）：
  1. `2026-12-30-aiops-m0-replay-rule-matrix.json`（规则矩阵，大小与 sha256 见基线报告 §11.2）
  2. `2026-12-30-aiops-m0-replay-cases.json`（场景用例）
  3. `2026-12-30-aiops-m0-replay-cases.md`（本文）
- 输入快照：内部只读快照 `prom_rules.json`、`live-rules.json`、`am_sanitized.json`、`live-summary.json`（不随仓库发布，交付前已清理原始文件）
- 证据标记：`[合成]` 合成样本/合成证据；`[代码结论]` 来自 Morse 源码分析（附 `nexus-morse/<path>:line`）；`[设计契约]` 来自 RFC-014 / 接入设计 / HLD-004 / PRD-013 / 实施计划；`[现场观测]` 来自只读现场观测（附时间/快照）；`[未核实]/[缺口]` 无现场证据，不当作事实。

> **数据边界**：两个 JSON 与本文中的回放标签、时间、`fingerprint`、注解、URL、业务影响证据均为**合成样本（synthetic）**，不是现场活动告警标签值。未复制任何现场告警的实例、主机名、内网地址、负责人、联系方式或个人账号标识；仅规则名/组名/静态规则标签来自规则定义快照。验证脚本对现场活动告警与分组标签值做了精确值重叠检查，仅剩规则定义/通用组件词与路由必备词，见 §7。

> **快照时间校正**：任务文本曾写“约 2026-12-30 00:24 UTC 复制”；实际文件 mtime 为 `2026-12-30 00:24:05 +0800` = **`2026-12-29T16:24:05Z`**（Track 3 §0 校正）。`live-rules.json` 复核快照为 `2026-12-29T16:26:53Z`；HLD 基线为 `2026-12-29T15:49:24Z`；Alertmanager 实时复核 `2026-12-29T16:27:16Z`。

---

## 1. 样本总量与覆盖断言

### 1.1 规则矩阵（`2026-12-30-aiops-m0-replay-rule-matrix.json`）

`generated_from` 记录：主快照 `prom_rules.json`（`2026-12-29T16:24:05Z`，sha256 `d36d01b00588b37e3a27a91c11b3811f4d66e1134060f27961d201d43b8e1ba4`）；确认快照 `live-rules.json`（`2026-12-29T16:26:53Z`，sha256 `5da30dcc38d2dbd8f9f03c55f1e90a69953b6d357aac229fa31212cdd296bb2b`）。`[代码结论/现场观测]` 脚本断言：两份快照的 219 条规则在 `group / name / static labels / duration / query / annotations` 上完全一致，仅活动实例状态字段不同（Track 4 §1、§7）。因此规则覆盖与最新现场一致。

| 指标 | 断言值 | 说明 |
| --- | ---: | --- |
| 规则组 | **36** | 与 HLD/Snapshot 一致 |
| 规则数 | **219** | `sample_id` 为 `r001..r219`，按快照组序/组内规则序编号 |
| 业务 / 控制 | **217 / 2** | 业务 = `disaster/critical/important/warning/info`；控制 = `none`（`Watchdog`、`InfoInhibitor`） |
| 带 `level` / 无 `level` | **60 / 159** | `level`：`"0"`×20、`"2"`×31、`"3"`×2、`"4"`×7；无 `"1"`/`"5"` |
| severity 分布 | disaster 20、critical 72、important 2、warning 116、info 7、none 2 | 与 HLD/现场一致 |
| 扩展五标签齐全 | **60** | 同时含 `level`、`actionable="true"`、`category`、`signal`、`alert_name_cn` |
| `category` | availability 23、capacity 7、configuration 11、performance 19 | 60 条扩展规则 |
| `signal` | errors 33、latency 3、saturation 19、traffic 5 | 60 条扩展规则 |
| 去重名称 / 跨等级名称 | 192 / 14 | 14 个名称跨 severity；`KubeAPIErrorBudgetBurn` 等 |
| 同名+同 severity+同 level 重复组 | 11 | 7 组 Linux/Windows 静态标签完全相同，靠运行标签区分；若最终标签也相同只能标来源限制 |
| firing 批次 / resolved 批次 | **36 / 36** | 每组 1 个纯 v4 信封；`alerts[]` 合计各 219 条 |
| `v4_batches` 字段 | `version="4"`、`status`、`receiver="hilbert-observe-a"`、`groupKey="synthetic:rule-group:<group>"`、`truncatedAlerts=0` | `rules[].firing_v4_alert/resolved_v4_alert` 与批次内对象逐字段一致 |
| `contract_class` / `expected_disposition` | 217 `business`→`business_signal`；2 `control`→`control_signal` | `info` 的 detail 为 `business_info_context_default`；`Watchdog`/`InfoInhibitor` 各有控制 detail |
| 预期路由（现行 live 树） | `nxmorse_send_to_blackhole` **187**、`nxmorse_send_to_yidaflow` **27**、`nxmorse_send_to_database` **5** | 用 Track 4 288 行真值表复算，0 mismatch |
| 命中路由路径 | route_0 **5**、route_1 **5**、route_2 **5**、route_3 **27**、route_5 **18**、route_6 **159**、route_4 **0** | route_4 为死分支（被 route_2 遮蔽）；无 `level` 的 159 条全部 route_6 |

**合成标签如何选择路由（覆盖所有可达分支）** `[合成]`：
- 无 `level` 的 159 条（含 7 `info`、2 `none`）在 `prod_1_1 / test_1_1 / prod_flag0 / no_ci` 之间循环，均验证 route_6 → blackhole；控制规则用最小标签（`alertname`、`severity=none`、合成 `cluster`），贴近现场 Watchdog 无 `level/ci/env` 的形状，合成批次中仍由服务端按 `severity=none` 识别。
- `level` 为 `0`/`2`/`3` 的 53 条按 12 周期覆盖：prod+1/1 → route_3 yidaflow；`ci_mon_alert_enabled=0` → route_0；`ci_mon_enabled=0` → route_1；`test/uat`、缺 env、缺 ci、`prod` 但缺 ci → route_5。
- `level=4` 的 7 条显式覆盖：`prod_1_1`→route_2、`test_1_1`→route_2（证明 route_4 死分支）、`prod_flag0`→route_0、`prod_mon_disabled`→route_1、`no_ci`→route_2（route_2 不要求 ci/env）、`uat_1_1`→route_2。
- 路由编号：本文与 replay JSON 的 `route_N` 为 0-based 配置下标；基线报告使用 1-based `route #`（`route_N` = route #N+1）。
- 路由事实 `[现场观测]`（`am_sanitized.json`，mtime `2026-12-29T16:24:05Z`；Track 4 §2.2/§3）：根 receiver `nxmorse_send_to_blackhole`；`group_by=["alertname"]`、`group_wait=10s`、`group_interval=1m`、`repeat_interval=12h`；7 个平铺子路由全部 `continue=false`；route_3 `repeat_interval=6h`；route_4 死分支；无 `severity` matcher；无任何 `cluster` matcher，且规则静态标签/活跃告警均无 `cluster` 标签（Track 4 §5.3）。`dingtalk_webhook*` 与 `email` receiver 未被任何路由引用。

**合成规则与字段说明** `[合成]`：
- `fingerprint`：`sha256("aiops-m0-replay-v1:" + sample_id + ":" + nonce).hexdigest()[:16]`（小写 16 hex；`nonce` 为不产生 11 位手机样式数字串的最小非负整数）。合成的，不声称与 Prometheus fingerprint 算法一致。
- `startsAt = 2026-12-29T08:00:00Z + (index-1) 分钟`；firing `endsAt="0001-01-01T00:00:00Z"`；resolved `endsAt=startsAt+10 分钟`。时间仅用于回放，与规则 `for` 阈值无必然关系。
- `generatorURL` 仅用 `https://prometheus.example.invalid/...`；`externalURL` 仅用 `https://alertmanager.example.invalid`；`runbook_url` 仅用 `https://runbooks.example.invalid/...`（原规则无 `runbook_url` 的 60 条定制规则省略）。
- `annotations.summary/title` 用合成标签渲染规则模板中的 `{{ $labels.x }}`，复杂模板替换为 `a synthetic value`；`description` 为合成说明，不复制规则长文本/PromQL/真实命名空间。
- 资源标签按规则族使用合成名称（`node-a1`、`node-w1`、`pod-a1`、`db-01`、`svc-a1`、`netdev-a1`、`idc-sensor-a1`、`vmware-a1` 等），`job` 统一 `synthetic-*` 前缀；`cluster` 仅用 `prod-a/test-b/uat-a`。所有 `job`、`instance`、`node`、`pod` 等均非现场值。

### 1.2 场景用例（`2026-12-30-aiops-m0-replay-cases.json`）

| 指标 | 结果 |
| --- | ---: |
| 场景数 | **24**（≥16） |
| 覆盖必需字母 | **a–p 全覆盖**（a=4、b=2、c=1、d=1、e=1、f=3、g=1、h=1、i=1、j=3、k=1、l=1、m=1、n=1、o=1、p=1） |
| `assertions[]` 总数 | **108** |
| v4 请求体数量（含前置步骤） | **64** 请求 / **75** 条 alert（61 `inputs` + 3 `preconditions`；72 + 3 条 alert；回放按 `preconditions → inputs` 顺序） |
| 含 M3 优先级预期的场景 | 7 个：a1–a4、b1、b2、m |
| 含 M4 调查预期的场景 | a1–a4、b1、b2、m（a1/a2/a4 自动事件调查 1 次、a3 为 0 次，逐条自动调查均为 0 次） |
| 全量 JSON 校验 | `json.load` 通过；v4 信封/alert 字段、16-hex fingerprint、累计计数一致性全部通过 |

`2026-12-30-aiops-m0-replay-cases.json` 顶层记录合同参考（计数桶、HTTP 状态、`severity`/`level`/`priority` 契约、影子 vs 正式写入）、合成约定、Morse 现场投递缺口声明、场景覆盖与 `coverage_assertions`。每个 case 含：`id`、`title`、`category`、`description`、`design_refs[]`（仅指向 5 份设计文档及其章节）、`inputs[]`（v4 请求体，可带合成 `delivery_context`/`concurrent_group`）、可选 `preconditions[]`/`non_v4_events`/`synthetic_observations`、`morse_expected`、`hilbert_expected`（`m1_contract.per_step/cumulative_counts`、`m2_active`、`priority_expectations`、`m4_investigation`，m 场景另有 `stage_expectations`）、`assertions[]`。

---

## 2. 场景索引表（24 例）

| Case ID | 组 | 标题 | 预期亮点（摘要） | 优先级 |
| --- | --- | --- | --- | --- |
| `case-a1-mysql-down-p0` | a | MySQLInstanceDown 核心生产业务全面中断 | firing+resolved；M1 `created=1`→`resolved=1`；M2 1 实例/轮次；M3 **P0**（业务探测+独立观测+负责人确认）；M4 P0 立即排队（等待 0s）、自动事件调查 1 次、逐条 0 次；Morse yidaflow 同一 `alert_id` 一行，status=resolved、duration=300、宜搭创建/更新各一次（假定） | P0 |
| `case-a2-mysql-down-p2` | a | MySQLInstanceDown 关键冗余丧失 | 生产从库不可用、主库正常、探测正常；M3 **P2**；原始 disaster 不变；M4 P2 等 30 秒后自动调查 1 次、逐条 0 次 | P2 |
| `case-a3-mysql-down-p3` | a | MySQLInstanceDown 隔离测试库中断 | `environment=test`、level=0 → route_5 blackhole（Morse 仅日志 0 文档）；M3 **P3**；10 分钟恢复 < 15 分钟 → 未启动即取消，自动调查 0 次、逐条 0 次 | P3 |
| `case-a4-mysql-down-missing-evidence` | a | MySQLInstanceDown 缺证据暂定 P2 | 业务影响缺失/冲突 → RFC §4.3 第 4 行 **暂定 P2 + pending_review**；保留原 disaster；M4 按 P2 等 30 秒后自动调查 1 次（pending_review 不阻断、不改写 P 级）、逐条 0 次；Morse yidaflow 一行 | P2（待核验） |
| `case-b1-multi-warning-core-degradation-p1` | b | 多个 warning + 核心交易严重下降 | 3 条 no-level warning（`KubePodNotReady/ KubePodCrashLooping/ KubeDeploymentReplicasMismatch`）同服务实例；M1 `created=3`；M3 1 案 **P1**（`max/peak severity=warning`）；M4 立即调查 1 次、0 次逐条；现行路由全部 blackhole | P1 |
| `case-b2-low-risk-disk-warning-p4` | b | 低风险 DiskCapacityWarning | firing+resolved；level=4 → database（route_2，非 yidaflow）；M3 **P4**；M4 仅手动；Morse 一行更新 status=resolved、duration=900、`count=1` | P4 |
| `case-c-kubeapi-burn-four-variants-and-level-zero` | c | KubeAPIErrorBudgetBurn 四变体 + level=0 | 4 条同名 critical/warning × long/short 完整标签 → **4 个独立轮次**（`created=4`），无 level 保持 null；另 MySQL `level="0"` 保留字符串、`created=1`；KubeAPI 现行路由 blackhole | —（M1/M2 不判 P） |
| `case-d-native-vs-prometheus-external-same-alertname` | d | 原生 vs prometheus_external 同名 | 原生 `device_offline`（预置）+ 外部同 alertname 副本；M2 **2 实例/2 episode**、dedupe_key 不同（原生 pipeline key vs `prometheus:v1:`）；Morse 仅见外部副本一行 | — |
| `case-e-duplicate-retry-same-payload` | e | 重复/重试同一 payload | 3 次 firing + 1 次 resolved；M1 `created=1, duplicate=2, resolved=1`；M2 1 实例/轮次/触发事件；Morse 同 `alert_id` 一行：events=4、notifications=2、success_count=2、宜搭只建单一次 | — |
| `case-f1-resolved-before-firing` | f | 乱序：resolved 先到 | M1 `resolved=1`（终态占位、无活动实例），后到 firing 计 `duplicate=1`（RFC 允许 duplicate 或 stale；断言不复活、`created/reopened=0`）；Morse 分支 A 可能建 resolved 行且后到 firing 新建宜搭（风险） | — |
| `case-f2-new-round-then-old-resolved` | f | 乱序：新轮后旧 resolved 迟到 | E1 08:00 firing → E2 08:20 firing（`reopened=1`，E1 标 `superseded_unverified`）→ E1 resolved（历史补齐 `resolved=1`）；**E2 仍 firing**；Morse 两个 `alert_id` 两行，旧 resolved 只更新 doc1 | — |
| `case-f3-old-firing-after-newer-round` | f | 乱序：新轮后旧 firing 迟到 | 第 3 步旧轮 firing 计 **`stale=1`**；不重开 E1、不改指针；E2 保持当前 firing；Morse doc1 追加 fired 事件但不重复投递 | — |
| `case-g-cross-cluster-same-labels-scope-isolation` | g | 跨集群相同标签 scope 隔离 | 同一请求体字节相同、两来源 `origin_id/cluster_uid` 不同 → M1 `created=2`（同 scope 才会 duplicate）；M2/M3 不跨集群合并；**Morse 同一 `alert_id` 一行**（无法区分两集群） | — |
| `case-h-unauthorized-wrong-source-scope-quarantine` | h | 来源/范围不匹配隔离 + 401 | 集群不在白名单→200 `quarantined=1`；多集群来源缺 cluster 标签无法映射→200 `quarantined=1`；凭据缺失/错误→**401** 无计数（未启用 404）；隔离不影响 Morse 原路径 | — |
| `case-i-truncated-and-missing-recovery` | i | 截断与缺失恢复（观测缺口） | step1 `truncatedAlerts=2` → created=1 + 缺口；step2 空 alerts `truncatedAlerts=3` → 全 0 计数+缺口；合成 12h15m 沉默后标 `unknown` 不判 resolved；Morse events=[fired,truncated] 后永远 firing | — |
| `case-j1-unknown-missing-severity-quarantine` | j | 缺失/未知 severity 隔离 | 3 项：缺 severity→隔离、`fatal`→隔离（保留受限原值不降级）、`" Critical "`→规范化为 critical `created=1`、`raw_severity` 保留原串；HTTP 200 | — |
| `case-j2-level-conflict-preserved-and-flagged` | j | level 与 severity 冲突 | `DiskCapacityWarning` severity=warning + level=`"0"`：不隔离、`created=1`；保留原 level、有效 severity=warning、记 `level_conflict`；不由 level 推 P0；路由按 raw level=`0`→yidaflow | —（M3 由有效 severity+证据） |
| `case-j3-actionable-false-and-info-context` | j | actionable=false 与 info 上下文 | critical+actionable=false（高危冲突复核）+ info；M1 `created=2`；M3 单独不建案、作为上下文不阻塞恢复；Morse item1 仍按 yidaflow 假定建单，item2 blackhole | — |
| `case-k-mixed-batch-one-invalid` | k | 混合批含 1 坏项 | 前置两项 + 5 项批（新 firing/resolved/duplicate/Watchdog/缺 alertname）；**精确计数 {received:5, created:1, reopened:0, resolved:1, duplicate:1, stale:0, control:1, quarantined:1}**、HTTP 200；合法项持久化；半批失败 503 重放 0 额外转换 | — |
| `case-l-control-watchdog-infoinhibitor` | l | Watchdog/InfoInhibitor 控制信号 | 5 请求全 `control=1`（含 Watchdog 重投、InfoInhibitor 恢复、未知 none）；0 业务实例/故障/P 级/通知/调查/工单；12h15m 未观测→控制健康缺口（非业务故障）；Morse 现行路由 blackhole 仅日志 | — |
| `case-m-hld-node-failure-e2e-stages` | m | HLD §3.1 节点故障贯穿 M0–M5 | 9 个 webhook 步骤累计 `received=9, created=3, duplicate=2, resolved=2, reopened=1, stale=1`；原生 `device_offline` 另计 1 轮次；A 3 实例/3 轮次、B 独立；M3 A **1 个 P2 案**（3 成员，峰值 critical）、B 独立（建议 P3）、缺调度证据 Pod 独立成案；M4 1 次事件调查；M5 新轮新案不被旧恢复误关；Morse 全部 blackhole 0 行 | P2（B 建议 P3） |
| `case-n-linux-windows-same-name-severity-level` | n | Linux/Windows 同名同等级同 level | 静态规则标签完全相同（CPUHighUtilization/critical/level=2）；运行标签 node-a1/node-linux vs node-w1/node-windows → M1 `created=2`、2 episode、M3 不同资源不合并；Morse 2 文档 2 `alert_id` | — |
| `case-o-ha-concurrency-timezone-equivalence` | o | HA 并发 + 同一瞬间不同时区 | 5 个并发请求：3 个 `08:00:00Z` + 2 个 `10:00:00+02:00`；M1 聚合恰好 `created=1, duplicate=4`（同 episode_key）；M2 1 实例/1 轮次；**Morse 两个 `alert_id` 两行**（Z 与 +02:00 原始字符串不同，同一瞬间可能重复建单）；纳秒不同视为不同瞬间 | — |
| `case-p-status-mixed-batch` | p | 信封 firing 但含 resolved 项 | 前置 node-w3 firing；批内 item1 node-w2 firing→`created=1`，item2 node-w3 resolved→`resolved=1`；信封 `status="firing"` 不覆盖单项；Morse 逐条按 `alert.status` 处理，`count=2` | — |

---

## 3. 关键预期与设计对照（补充说明）

### 3.1 业务影响与 P0–P4（a、b、m）

`[设计契约]` RFC-014 §4.3 规定按顺序取首个符合条件的行；`priority` 仅存在于 M3 本地故障事件，不能从标签直译。样本集严格区分：

| 场景 | 证据（合成） | 预期 priority | 关键点 |
| --- | --- | --- | --- |
| a1 | 核心生产全部关键路径中断；探测+独立观测+负责人确认 | P0 | 原始 disaster 保留；立即调查 |
| a2 | 关键冗余丧失；探测正常 | P2 | disaster 也可为 P2 |
| a3 | 隔离测试库中断、生产无影响；10 分钟恢复 | P3 | 未满 15 分钟不自动调查 |
| a4 | 关键生产目标；证据缺失/冲突 | P2（`pending_review=true`） | 不按无影响处理；不自动降级 |
| b1 | 3 条 warning + 核心交易严重下降达到登记阈值 | P1 | 仅告警数量不能升级；`max_active_severity=warning`、`peak_priority=P1`；M4 不得被旧 `MinSeverity` 拦截 |
| b2 | 非关键卷、容量窗口充足、无当前业务影响、15 分钟恢复 | P4 | 无 P5；P4 仅手动调查 |
| m | 节点失联导致关键冗余丧失、业务探测正常 | P2（B 建议 P3，待核验） | 峰值等级 critical；Pod 未恢复不能结案；缺底层证据根因未确定 |

`[未核实]/建议`：HLD/PRD 未明确测试集群 B 的 P 级；本文按 RFC §4.3 第 6 行与最佳实践建议 P3 并标“建议/待核验”，不宣称为既定规则。业务探测阈值、观察窗口、M4 预算均为设计建议值，需试点校准。

### 3.2 五级、控制与隔离（c、j、k、l）

- `[设计契约]` 五级顺序 `info < warning < important < critical < disaster`；`none` 独立控制；未知/缺失 severity 隔离待映射；`level` 为可空原始字符串，`"0"` 保留；冲突保留并标记、以有效 severity 为准；`actionable=false` 与 `info` 仍写业务实例，但默认仅作上下文、不独立建案、不阻塞恢复。样本 c/j1/j2/j3 逐项覆盖。
- `[设计契约]` k 的精确计数来自接入设计示例：`{"received":5,"created":1,"reopened":0,"resolved":1,"duplicate":1,"stale":0,"control":1,"quarantined":1}`；合法项与隔离记录提交后才返回 200；半批失败/超时/背压返回 503，整批重放按幂等处理。
- `[设计契约]` l 的控制项统一计入 `control`（含重投与恢复），独立记录控制路径重投数；Watchdog 持续 firing 是预期心跳，按重复间隔+宽限期检查缺失并进入控制健康缺口，不生成业务故障。**宽限期 15 分钟为合成策略参数**（文档未固定数值）。
- `[现场观测]` 现场 48 条活跃告警无 suppressed/silenced，最大组 6 条；Alertmanager 0.35.1 单副本、HA 关闭；KPS Prometheus、Hilbert Prometheus 也均单副本（Track 4 §2.1/§4）。o 的 HA 并发是合同测试 `[合成]`，不代表当前副本数。

### 3.3 节点故障贯穿样例（m）的分阶段观察

`[设计契约]` 按 HLD-004 §3.1 与实施计划 §8.1；`[合成]` 时钟/拓扑/探测证据。`hilbert_expected.stage_expectations` 完整记录：

| 阶段 | 必须观察到的结果 |
| --- | --- |
| M0 | 三个信号（KubeNodeNotReady、原生 device_offline、KubePodNotReady）各有身份、责任链、预期接收人；保留发生时节点与 Pod 调度关系证据；记录无 level 告警落 route_6 blackhole、Morse 无记录与 HLD §3.1 叙事差异 |
| M1 | prod-A 节点通知影子 1 个轮次 + 2 次重投；模拟 Hilbert 不可达 60s 不改原路径；无正式实例/外发/工单；native device_offline 不进 webhook 计数 |
| M2 | A 内 3 实例/3 轮次（external 节点 + native device_offline + external Pod），节点身份一致、Pod 宿主关系可查、本地确认保留；B 独立；旧 episode 操作 409；11:00 新轮复用实例、旧恢复不关闭 |
| M3 | A 归并为 1 个 **P2** 案（3 成员，峰值 critical），B 不加入；10:08 节点恢复但 Pod 活跃→保留并突出未恢复成员；10:10 全恢复→observing→5 分钟探测通过→pending_close→人工 closed；11:00 新轮/新案并链接旧案；移除调度证据→Pod 独立成案（策略 2 证据不足） |
| M4 | P2 等待 30 秒汇集后启动 **1 次事件级自动调查**、**0 次逐条自动调查**；预算满足；缺主机/网络底层证据时根因未确定并列缺口，不以相关性冒充因果 |
| M5 | 关闭后超窗复发新轮/新案；迟到旧恢复不关闭新案；撤回范围后既有事件与原始记录仍可核对 |

`[现场观测+缺口]` 现场 219 条规则及 48 条活跃告警均无 `cluster` 标签；m/g/o 的集群归属由合成 `cluster` 标签与 `delivery_context.cluster_uid/origin_id` 提供。上线前必须通过可信 relabel 或服务端来源绑定补齐；一个来源汇集多集群且标签无法唯一映射时按 RFC §1.1 隔离（case-h），不得猜测。

### 3.4 PRD-013 §4.1 覆盖矩阵与缺口

> 合成覆盖 ≠ 现场验收；未覆盖项在 M2–M5/UI 阶段补齐，详见基线报告 §5.4 与 §8。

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

---

## 4. Morse 行形状、时间精度、指纹与更新/插入语义

> 以下 `[代码结论]` 来自 Track 3（nexus-morse `6a31641` + v2.1.3 小 diff；存储/发送/恢复核心文件与 HEAD 一致）。端点 URL 路径在 Alertmanager 状态 API 中被掩码，映射为 `[推断]`；生产 binding 快照、真实宜搭响应、Mongo 索引/BSON 实际精度为 `[未核实]/[缺口]`。

### 4.1 行身份与形状（`[代码结论]`）

- `alert_id = uuid5(NAMESPACE_DNS, (fingerprint or "") + (raw startsAt or ""))`（无分隔符，直接用**原始字符串**；`app/services/alert_instance.py:77-88`；`app/utils/handle.py:6-8`）。`_id` 是 MongoDB ObjectId，不参与定位/幂等。
- 集合 `alertmanagerdb.alert_instances` 一条文档 = 一个 `alert_id`；两写入端点 `/database/alerts` 与 `/yidaflow/instances` 对同一 `alert_id` 做 upsert，`sources` 以 `$addToSet` 累积 `dbonly/yidaflow`（`nexus-morse/app/services/alert_instance.py:19-20,166-172`；`nexus-morse/app/services/alert_writer.py:16-102`）。
- 顶层主要字段：`alert_id, fingerprint, push_id, group_key, sources, status, starts_at, ends_at, duration_seconds, alertname, mon_type, alert, alertmanager, events, notifications, delivery_claims, notify_summary, notify_data, incidents, created_at, updated_at`（`nexus-morse/app/services/alert_instance.py:128-206`；`README.md:137-193`）。
  - `alert` 保存**首次写入**的完整原件（后续不改写）；`alertmanager` 保存**首写信封**的 10 个固定字段（`version, groupKey, truncatedAlerts, status, receiver, groupLabels, commonLabels, commonAnnotations, externalURL, notification_reason`；缺失为 null）。因此 firing→resolved 同一行后，`alert.status` 与 `alertmanager.status` 可能仍是 `firing`（`nexus-morse/app/services/alert_instance.py:28-32,108-115,136-139,180-181`）。
  - `mon_type` 仅取 `labels.mon_type` 提升；`alertname` 取 `labels.alertname`。
  - `events[]` 每次到达都 `$push` 一条（fired/resolved/truncated；`fired.at=starts_at`、`resolved.at=ends_at`、`received_at=now`、带 `push_id/group_key`），`$slice:-50`；`notifications[]` 仅记录成功认领并尝试的投递，`$slice:-100`（`nexus-morse/app/services/alert_instance.py:157-161,182-192,272-289`；`nexus-morse/app/services/alert_writer.py:264-289`）。
  - `delivery_claims.<channel>.<event>` 是判重唯一依据（`dbonly.fired/resolved`；`yida_flow.<binding_key>.fired/resolved`，`default` 同时双写旧 scalar `yida_flow.fired/resolved`）；认领先于投递，失败/超时/跳过不回收（`nexus-morse/app/services/alert_instance.py:218-245`；`nexus-morse/app/services/alert_writer.py:132-144,219-247`）。
  - `notify_summary` 的 `success_count/failed_count` 仅计非 skipped 投递（`unknown` 计入 failed）；`skipped` 只写 `last_status=skipped`，不加入 channels/计数；`last_*` 跨渠道覆盖写（`nexus-morse/app/services/alert_writer.py:249-305`）。
  - `notify_data.dbonly={}`；yidaflow 存 `notify_data.yida_flow_bindings.<key>`，`default` 另镜像 `notify_data.yida_flow`；无 `default` 时镜像最高 priority 成功快照（`nexus-morse/app/services/binding_runtime.py:148-179`；`nexus-morse/app/api/v1/endpoints/dingtalk.py:2183-2233`）。
- 渠道语义（`[代码结论]` + 端点路径 `[推断]`）：
  - `/api/v1/webhook/dingtalk/blackhole`：仅 INFO 日志、HTTP 200，不落库/不发送/不建单（`nexus-morse/app/api/v1/endpoints/dingtalk.py:182-185`）。
  - `/api/v1/webhook/dingtalk/database/alerts`：只入库，`channel=dbonly`；响应 `count` 是**载荷条数**（含重复/认领失败项），不是新增/成功数（`nexus-morse/app/api/v1/endpoints/dingtalk.py:633-681`）。
  - `/api/v1/webhook/dingtalk/yidaflow/instances`：`use_bindings=true` 按 binding fan-out；firing 匹配 binding → 建宜搭实例并入库；resolved 只按 firing 历史 binding 更新既有实例，不新建/不删除/不关闭流程；未匹配 binding 的 firing、无历史/兜底的 resolved 在 `record_delivery` 前 `continue`，**不落库**，返回 201 `data=[]`；重复/跳过项不进 `data[]`，`data[]` 只含本次真正尝试的 firing（`nexus-morse/app/api/v1/endpoints/dingtalk.py:2236-2436,2439-2671`；`README.md:210-219`）。
  - `/robot/notify` 是唯一钉钉发送端点（query 显式传 `at_*`），当前路由树无 receiver 引用；Morse **无**从 labels 自动提及人员的逻辑；`email` receiver 未被引用且 Morse 无邮件发送代码（Track 3 §1.3/§3.3）。

### 4.2 时间精度、指纹与身份边界

| 主题 | Hilbert（`[设计契约]`） | Morse（`[代码结论]`） | 回放对账要点 |
| --- | --- | --- | --- |
| `startsAt` 等价 | `episode_key = H(signal_key, utc_seconds, utc_nanoseconds)`；时区表达归一同一瞬间；纳秒不同属不同瞬间（RFC §2.1） | `alert_id` 使用**原始字符串**；`parse_alert_time` 归一到 UTC BSON Date（毫秒精度，微秒截断）；`2026-12-29T08:00:00Z` 与 `10:00:00+02:00` 解析同瞬间但 `alert_id` 不同（`nexus-morse/app/services/alert_instance.py:77-105`；`morse-shapes.json`） | case-o：Hilbert 1 个 episode、1 created+4 duplicate；Morse 2 行/同一瞬间可能 2 次建单。M1/M2 外部关联必须比对解析后的精确时间+完整标签摘要，不能直接用 `alert_id` 或 BSON 毫秒列 |
| `endsAt` | resolved 有效 `endsAt` 为结束时间；无有效结束时间标“估算”；firing 携带的 `endsAt` 不当恢复依据（接入设计数据映射；RFC §2.2） | `0001-01-01T00:00:00Z` 哨兵 → null；`duration_seconds=int((ends_at-starts_at).total_seconds())`，截断取整、不校验负数；仅 resolved 写覆盖 `status/ends_at/duration_seconds`（`nexus-morse/app/services/alert_instance.py:41-66,91-105,148-155`） | 样本 firing 用哨兵、resolved 用合成有效 `endsAt`；case-f1/f2/f3 展示乱序时不要用 firing 的 `endsAt` 推断恢复 |
| `fingerprint` | 用于交叉核验与联邦查询索引，不能单独跨源去重；身份由完整原始标签摘要+scope 计算（RFC §2.1） | 原样存储；为空时 `alert_id` 退化为 `uuid5("" + startsAt)`，同 `startsAt` 不同告警可能碰撞合并；现场是否缺 fingerprint 未核实（`nexus-morse/app/services/alert_instance.py:77-88,147-149`） | 样本 `fingerprint` 为合成 16-hex（公式见 §1.1），不声称匹配 Prometheus 算法；case-n 用不同 fingerprint 区分 Linux/Windows；缺失 fingerprint 风险列为缺口 |
| `groupKey` / `receiver` / `annotation` | 不参与身份；`generatorURL`/`groupKey` 不作资产/优先级/幂等依据（接入设计） | `group_key` 来自信封；`alertmanager.receiver` 仅存首写；`alert.window` 深拷贝保留首次；`sources` 只记录端点，不是来源 | 不能用 `receiver`/`groupKey` 判来源或集群；Morse 无法区分 Alertmanager 与程序直写（Track 3 §6） |
| 标签与 PII | 保存白名单标签与脱敏注解；完整原始标签算身份；展示值后才规范化裁剪 | 原始 `alert.labels`/`annotations` 深拷贝保留；`/api/v1/metrics` 无认证返回最近 30 天原始文档（含完整标签/注解），存在 PII 暴露面（`nexus-morse/app/api/v1/endpoints/metrics.py:1-50`；Track 3 §7.2） | 回放样本不复制现场标签；Hilbert 外部视图不得直接透传 Morse 原始文档；/metrics 列为安全/容量缺口 |

### 4.3 同一行更新 vs 新增行 vs 未落库（按场景）

| 到达情形 | Morse 行为（`[代码结论]`） | 样本 case |
| --- | --- | --- |
| 同 `fingerprint` + 同原始 `startsAt` 的 firing→resolved | **同一行更新**：resolved 覆盖顶层 `status/ends_at/duration_seconds`，追加 resolved 事件，新增 resolved claim/notification；`alert`/`alertmanager` 首写不变；`duration` 取整 | a1–a4、b2、c(level0)、e、k、p |
| 同事件重投/重试 | 每次仍 upsert：刷新 `updated_at`、追加 `events`；claim 已存在→跳过外部投递，不追加 `notifications`/不改 `notify_summary` 计数；不重复建宜搭 | e、g、o、m 重试 |
| 同标签、新 `startsAt`（新一轮） | **新增一行**（新 `alert_id`）；旧行保留；若旧行未恢复仍显示 firing；可能新建第二个宜搭实例 | f2、f3、m 11:00 |
| 同一瞬间、不同 `startsAt` 字符串/时区 | 解析为相同 BSON UTC，但 `alert_id` 不同 → **两行**；可能重复建单 | o |
| 同一告警经两个端点（database + yidaflow） | 仍一行；`sources` 累积两渠道，各自 claims/notifications；首写字段来自先写者；`notify_data` 合并两渠道 | g/f1 说明（未单列 case） |
| resolved 先到（无 firing） | 若存在 default binding（或 legacy 兜底）：先建 `status=resolved` 文档、resolved claim、`skipped`（无 `process_instance_id`）；随后 firing 同 `alert_id`：状态**仍 resolved**（firing 不覆盖生命周期），追加 fired 事件；若未认领 fired 且匹配 binding，**可能新建宜搭实例**。若无 default/legacy：resolved 直接 `continue` 不落库，firing 正常建行 | f1（分支 A/B/C 明列） |
| 旧 firing 在新轮之后到达 | 只更新旧 `alert_id` 行：刷新 `updated_at`、追加 fired 事件；claim 已占→跳过投递；不影响新轮行 | f3 |
| 新轮 firing 后旧轮 resolved | resolved 的 `alert_id` 由旧 `startsAt` 决定，只更新旧行；新轮行保持 firing；Morse 无“新轮复用实例”语义 | f2 |
| 截断 `truncatedAlerts>0` | 每个被处理 alert 额外追加 `type=truncated` 事件（与 fired 同次 `$push`），`alertmanager.truncatedAlerts` 首写保留；截断项本身不建行；`alerts=[]` 时仅 WARNING 日志、不建行 | i |
| 造单/更新失败或超时 | 文档已写、claim 已占，`notifications` 记 failed/unknown（`unknown` 计入 failed），保留请求/响应快照；Morse 不重试、不回收 claim；后续 Alertmanager 重投同事件被 claim 挡住 | a–p 的未核实项；Track 3 §3.2/§5.4 |
| 走 blackhole | 不落库、不发送、仅日志 | a3、b1、c KubeAPI、l、m、j1/j2 部分项等 |

`[代码结论]` **行数不是 `_id` 或每次请求**：同一 `alert_id` 一行；`alert_id` 由 `fingerprint`+原始 `startsAt` 决定。`[设计契约]` Hilbert 则用 `(domain, origin, cluster_uid)` 作用域 + 完整原始标签摘要 + UTC 秒/纳秒形成 `signal_key/episode_key`，并维护实例（复用 `incident_id`）与轮次；两者对象模型不同，回放对账必须逐字段/逐时间精度比较，不能假设 Morse 行与 Hilbert 实例/轮次一一对应。

---

## 5. 证据边界与已知缺口（现场观测 / 代码结论 / 未核实）

### 5.1 现场观测（Track 4，只读）

- `[现场观测]` `2026-12-29T16:26:53Z` 规则快照：36 组、219 条（disaster 20、critical 72、important 2、warning 116、info 7、none 2；60 带 level、159 无 level）；无 `level=1/5`，无未知/缺失 severity，无 >128 字符规则名（最长 47）；`SystemLoadHigh` 规则 `health=err`（duplicate series/many-to-many），虽在 Prometheus `/alerts` 显示 firing 但不在 Alertmanager（Track 4 §1.5/§4.3）。
- `[现场观测]` `2026-12-29T16:27:16Z` Alertmanager 0.35.1：48 active、26 groups、最大组 6、0 silences、0 suppressed；receiver 分布 yidaflow 24 / blackhole 23 / database 1；16 条无 level 全部 blackhole；Watchdog（none）→ blackhole；路由模拟 48/48 一致（Track 4 §4.1/§4.2）。
- `[现场观测]` 路由树：root + 7 个平铺路由全部 `continue=false`；route_4（`environment~dev|test|pre|uat` + `level="4"` → database）被 route_2 完全遮蔽（死分支）；`dingtalk_webhook*` 与 `email` 未被引用；**无 `severity` matcher**；规则静态标签/活跃告警均无 `cluster`（Track 4 §2.2/§3/§5.3）。
- `[现场观测]` 投递层：`2026-12-29T16:16:29Z–16:35:50Z` Alertmanager 日志 180 行错误 = 60 次失败 dispatch（yidaflow 40、database 20、blackhole 0），均含 `unexpected status code 500`/`timed out`，Morse 返回体为 Mongo driver socket timeout（内网 host:port 已省略）；累计 `notifications_total{webhook}=4693`、failed serverError 3820、other 6（约 81.5%）；只能证明“路由归属层 48/48 一致”，不能证明“原链路送达成功”（Track 4 §4.4）。
- `[现场观测]` 标签来源：48 条活跃告警标签键中位数 102、最大 114；`ci_*` 来自 Consul 元数据 labelmap（`ci_mon_*` 非旧 `mon_*`）；`librenms` job 使用旧 `mon_*` 静态标签；存在 remote-write job-less 序列导致混合标签（`DiskCapacityCritical`、`GenericServiceDown` 异常来源）；有第二个来源 `nexus-hilbert-prometheus`（无 external_labels、3 组 16 条规则、1 firing `NexusHilbertCMDBQualityCriticalFindings` → blackhole）（Track 4 §5）。
- `[现场观测]` 组件均为单副本：KPS Prometheus、KPS Alertmanager（HA disabled/peers=[]）、nexus-hilbert-prometheus、nexus-morse（Deployment replicas=1）（Track 4 §2.1；Track 3 §8.1）。

### 5.2 代码结论（Track 3）

- Morse 存储/发送/恢复/宜搭核心语义见 §4；关键文件：`app/services/alert_instance.py`、`app/services/alert_writer.py`、`app/services/binding_runtime.py`、`app/api/v1/endpoints/dingtalk.py`、`app/database/indexes.py`、`conf/fields_mapping.json`、`k8s/02-deployment.yaml`。
- 部署版本 `v2.1.3` 对应工作区未提交的 DB offload 改动（`get_alerts`/`get_database_alerts_stats`/`get_yidaflow_alerts_by_date` 改同步、镜像 tag 更新）；`pyproject.toml` 版本仍 `2.0.5`；工作区 `alert_writer.py` 等核心文件与 HEAD 无差异（Track 3 §8.2）。
- 程序直写 Morse 不可仅凭字段识别：`sources` 只记端点、`alertmanager.receiver` 来自请求体；旧迁移文档特征（`alertmanager:null` 等）有助区分但不能证明来源（Track 3 §6）。`/yidaflow/alerts/sync` 默认参数 `sync_strategy=yida_first, dry_run=false` 会真删数据，后续演练必须 `dry_run=true`（Track 3 §0 第 12 条/§5/§10.2）。

### 5.3 未核实 / 缺口与最佳实践建议

| 缺口/未核实 | 影响回放的方面 | 建议（AIOps 最佳实践） |
| --- | --- | --- |
| Morse 生产 binding 快照（seed/LKG/synced、revision、match、target、fields mapping）不可见（`/bindings/status` 需 read key） | 所有 yidaflow 建单/更新/覆盖率期望；`conf/fields_mapping.json` 仍用 `cmdb_*`，现场活跃告警仅 `ci_*` | M1 前由授权只读流程核对 `/bindings/status` 与 Hilbert 发布 binding；保存脱敏 revision 证据；用 `preview` 离线比对各样本匹配结果 |
| Alertmanager receiver 实际 URL/path 被掩码为占位符 | `nxmorse_send_to_*` 到 Morse 端点的映射为 `[推断]` | 运维在受控环境仅读取 path（不输出 query/userinfo/凭据）并记录；回放前核对 |
| Mongo 现场数据/索引/BSON 实际精度不可见 | `alert_instances` 行数、重复 `alert_id`、旧文档、`idx_alert_id` 是否唯一/部分、`events/notifications` 分布、TTL/容量 | 分配只读账号抽样 `getIndexes()`、计数与毫秒精度；确认 `idx_alert_id` 唯一；M1 影子对账前保留索引快照 |
| 真实宜搭行为（`UpdateFormData` 结果、流程状态、表单字段、超时/unknown、列表时区） | yidaflow resolved 结果、通知/流程关闭语义 | 隔离环境/测试表单验证（禁止生产表单压测）；对 `status=resolved` 与流程是否关闭形成书面结论 |
| 现场告警路由/投递基线缺少变更前后对比；投递失败根因仅观测到 Morse 500（Mongo 超时） | “原路径不受影响”验收基线；blackhole 是否真正送达 Morse 未有 per-receiver 计数 | M1 灰度前保存当前命中集与接收端对账；修复/扩容 Mongo 超时并加 per-receiver/端点计数；blackhole 需可验证端点/计数 |
| 标签契约缺口：无 `cluster` 标签；`librenms` 用旧 `mon_*`；`vmware`/`consul-prometheus-scrape` 可能缺 env/ci；`route_4` 死分支；12 条抑制规则在当前规则集无可命中对（`equal` 含 `alertname`）；`group_by=["alertname"]` 可能混合环境/实例 | M1/M2 集群范围、控制信号分支、抑制/分组对账 | 先在可信 relabel/服务端来源绑定层补集群与来源映射；复核 route_4 与 inhibit 设计意图；记录 webhook `groupKey`/`routeLabels` 验证分组 |
| `SystemLoadHigh` 规则 `health=err` 且 fire 状态滞留 | 规则清单 219 中 1 条 stale firing 无 Alertmanager 投递；直接回放会误计 | 隔离环境修复 job-less 重复序列（限制 `job` 或先聚合）；把 `rule health=err` 纳入接入健康检查；M0 记录为规则/投递差异 |
| 单副本 Alertmanager/Prometheus/Morse；HA 并发为合成 | 断流/重启观测缺口；o 场景非现场现状 | 明确 obs 缺口语义与对账；规划 HA 时验证共享逻辑来源 `origin_id` 与副本重试 |
| 契约计数细节：RFC §2.2 对“已终结轮次的 firing”允许 `duplicate` 或 `stale`；旧轮 resolved 补齐历史时计 `resolved` 还是 `stale` 未钉死；控制宽限期/重复间隔数值未固定 | f1/f2 与 l 的精确桶可能因实现取舍不同 | M1 实现前在 RFC/测试中钉死桶映射；本样本断言以状态不变量为主（不复活、不误关、不重复实例），并对允许替代桶显式标注 |
| 请求体大小：48 条活跃告警单条 JSON 中位 5.5KB/最大 7.8KB（含注解），500 条约 2–3.9MB > 1 MiB 上限；当前最大组 6 条约 33KB | 批量上限与标签白名单；M1 需“500 条或 1 MiB 任一先到” | 接入层同时限制条数/字节数并设标签白名单/字段上限；压测覆盖峰值与 2 倍峰值 |
| Morse `/api/v1/metrics` 无认证返回原始文档（含标签/注解）；`/database/alerts` 过滤无白名单；无请求大小/批大小/限流；`/healthy` 不检查依赖；`/yidaflow/alerts/sync` 破坏性默认参数 | 安全/容量基线；外部视图不得透传 | 限制访问/字段白名单/时间范围；M1 前禁止自动调用 sync；健康检查分离依赖健康；版本号修正（镜像 v2.1.3 vs `2.0.5`） |

---

## 6. 使用与复现说明

1. **离线回放**：`2026-12-30-aiops-m0-replay-rule-matrix.json` 的 `v4_batches.firing[i]` / `v4_batches.resolved[i]` 是纯 v4 信封，可直接 POST 到隔离环境 `POST /api/v1/alerts/webhook/alertmanager`（需在隔离环境配置来源/token；不得指向生产，不得触发原 Morse/宜搭/通知）。按 `v4_batch_index` 取对应组与 `sample_ids`。`rules[]` 提供逐条覆盖、预期分流与路由；`firing_v4_alert/resolved_v4_alert` 与批次对象一致。
2. **固定规则组批次注意**：真实 Alertmanager `group_by=["alertname"]` 不会把不同 alertname 放入同一 webhook；规则矩阵按 Prometheus 规则组物化批次是回放便利格式，`groupLabels` 用合成 `rule_group`；`general.rules` 批次含 2 条控制 + 1 条警告，服务端须按单条 `severity` 分流。
3. **场景回放**：按 `2026-12-30-aiops-m0-replay-cases.json` 每个 case 的 `preconditions` → `inputs` 顺序发送；并发场景（o）按 `concurrent_group` 并发；`non_v4_events`/`synthetic_observations` 为合成时钟/原生/人工动作，不发送 HTTP；对 `m`/`l` 等按 `stage_expectations`/`priority_expectations`/`m4_investigation` 核对 M0–M5。
4. **禁止项**：不得用生产表单测试发送做压测；不得调用 Morse `/yidaflow/alerts/sync` 默认参数；不得把本样本中的合成 `token`/来源标识当真实凭据；不得将回放产生的记录回写生产。
5. **端到端对账建议**：先以 `2026-12-30-aiops-m0-replay-rule-matrix.json` 覆盖 219 条规则分流与路由，再以 `2026-12-30-aiops-m0-replay-cases.json` 验证幂等/乱序/隔离/控制/优先级的合同计数，最后在隔离环境对照 Morse 文档（`alert_instances` 行、events、claims、notifications、notify_summary、notify_data）与原始路径命中集/发送方记录。任何不足证据的项保持 `[未核实]`，不以路由命中或样本通过替代现场送达证据。

---

## 7. 验证结果

验证方式（只读；使用内部校验脚本，未随仓库发布）：重新读取 JSON、CSV 与 Markdown 进行结构/计数/一致性/隐私模式检查；修订后全部断言通过。

- **JSON 可解析**：`json.load` 通过 `2026-12-30-aiops-m0-replay-rule-matrix.json`、`2026-12-30-aiops-m0-replay-cases.json`。
- **规则矩阵断言**：36 组 / 219 规则 / 36 个 `sample_id` 覆盖；217 business + 2 control；60 有 level（0:20、2:31、3:2、4:7）/159 无；severity、category、signal 分布与快照一致；firing/resolved 各 36 批次、各 219 条、规则对象与批次逐一相等；219 个唯一 16-hex fingerprint；标签/状态/时间字段语义通过；路由路径计数 route_0=5、route_1=5、route_2=5、route_3=27、route_5=18、route_6=159、route_4=0；receiver 计数 blackhole=187、yidaflow=27、database=5；无 level 规则全部 blackhole。
- **场景断言**：24 场景（≥16），a–p 全覆盖；case id 唯一；每例具备 required 字段、`design_refs`（仅 5 份设计文档）、非空 `assertions`（合计 108）；64 个 v4 请求/75 条 alert（61 `inputs` + 3 `preconditions`）全部通过信封/字段/状态/16-hex fingerprint 校验；a1–a4 的 M4 预期与优先级/持续时长一致（a1/a2/a4=1 次、a3=0 次）；PRD-013 §4.1 覆盖矩阵 14 行已列出（合成覆盖 5 行、部分 3 行、缺口 6 行）；除并发场景 o 外，各 case 的 `preconditions + per_step` 计数之和与 `cumulative_counts` 完全一致；k 精确 5 项计数匹配；o 聚合 1 created + 4 duplicate；m 累计 9 项且 M0–M5 阶段期望齐全；p 混合状态信封验证通过。
- **PII/凭据/本地路径模式扫描**：`2026-12-30-aiops-m0-replay-rule-matrix.json`、`2026-12-30-aiops-m0-replay-cases.json`、本 Markdown 均为 0 命中：真实个人数据、邮箱、手机号、个人账号标识词、私网 IP、Bearer 凭据值、`password/api_key/token` 赋值模式、本地绝对路径与临时目录路径均未出现（`example.invalid` 保留域名与 `prometheus`/`alertmanager` 等通用组件名属于设计/配置词）。
- **现场标签值重叠检查**：读取内部只读活动告警与分组快照（不打印值；不随仓库发布）提取标签值，与两 JSON 字符串集合做精确值比较；除规则定义/通用组件/路由必备词（如规则名、severity/level/ci 标志、`database/yidaflow/blackhole`、通用组件词）外，**无额外现场标签值**出现在产物中；敏感键（负责人、电话、个人标识、instance、host、url、alias、device_id 等）无实际值重叠；样本中所有资源名均为合成值（`node-a1`、`node-w1`、`pod-a1`、`db-01` 等）。
- **仓库未改动**：`nexus-hilbert` 仅保留任务开始前已有的 `docs/design/observability-alerting-and-kps.md` 修改与未跟踪设计文档；`nexus-morse` 仅保留任务开始前已有 v2.1.3 相关未提交改动（`dingtalk.py`、`metrics.py`、`k8s/02-deployment.yaml`、`k8s/README.md`、`tests/test_db_offload.py`）；本次未新增/修改任一仓库文件。同目录其他并行产物未触碰。
- **其他**：`2026-12-30-aiops-m0-replay-rule-matrix.json` 路由模拟器对 Track 4 的 288 行真值表复算 0 mismatch；`2026-12-30-aiops-m0-replay-cases.json` 的 Morse `alert_id` 按 Track 3 公式 `uuid5(NAMESPACE_DNS, fingerprint + raw startsAt)` 计算并写入预期，便于对账。

---

## 8. 参考与证据索引

- 设计文档（Hilbert 仓库）：
  - `docs/superpowers/specs/2026-12-29-prometheus-alertmanager-ingest-design.md`：接口/计数、配置与路由增量示例、数据映射、控制信号、幂等恢复表、验证与验收
  - `docs/rfc/RFC-014-aiops-alert-center.md`：§1.1–1.5 来源/路由/接收/等级/兼容；§2.1–2.3 身份/乱序/原生缺失；§3 资源；§4.1–4.3 归并/P 级；§5 调查调度；§6 存储/权限/Morse 契约；§7 运行/回滚
  - `docs/design/HLD-004-aiops-alert-center.md`：§1.1–1.2 分级与 P 级；§2 目标架构；§3.1 节点故障样例；§5 分阶段与撤回；§6 需核实事实
  - `docs/requirements/PRD-013-aiops-alert-center.md`：§2 入口与展示；§2.1 故障详情；§4 试点验收与 §4.1 必须回放场景
  - `docs/superpowers/plans/2026-12-29-aiops-alert-center.md`：§2 M0 0.1–0.3；§3–§6 M1–M4 验收；§8.1 节点故障贯穿验收
- 现场观测与路由事实：见 `2026-12-30-aiops-alert-center-m0-baseline.md` §3–§5 与同目录 `2026-12-30-aiops-m0-route-hit-set.csv`、`2026-12-30-aiops-m0-active-alert-routes.csv`、`2026-12-30-aiops-m0-route-config-sanitized.yaml`。
- Morse 代码证据（相对 `nexus-morse/` 仓库；HEAD `6a31641` + v2.1.3 小 diff）：
  - `app/services/alert_instance.py:19-289`（尤其 `:41-66,77-105,128-206,218-289`）
  - `app/services/alert_writer.py:16-307`（尤其 `:132-144,193-307`）
  - `app/api/v1/endpoints/dingtalk.py:182-185,633-681,2236-2436,2738-2867`；`app/services/binding_runtime.py:34-306`；`app/integration/yida.py:179-266`
  - `app/database/indexes.py:65-217`；`app/utils/handle.py:6-8`；`conf/fields_mapping.json`；`k8s/02-deployment.yaml:9-85`；`app/api/v1/endpoints/metrics.py:1-50`
- 内部调查记录与生成/校验脚本仅用于本地过程，不随仓库发布且已清理。
