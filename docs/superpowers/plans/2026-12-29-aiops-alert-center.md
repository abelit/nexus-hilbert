# AIOps 告警中心分阶段实施计划

**待评审 · 2026-12-29 · 代码基线 `main@52c6967d` · 2026-12-30 更新：M0 基线材料已产出（存在未核实项，未验收通过；0.1～0.3 保持未勾选）；M1 兼容/影子代码与线上 shadow 在跑但未验收（1.1～1.5 保持未勾选）；M2.1 默认关闭代码路径已落地、未验收；M2.2 默认关闭扫描器代码已落地、未验收；M2.3 默认关闭资源解析代码已落地、未验收；M2.4 来源筛选/镜像本地处置/时间线/外部记录只读关联代码已落地、未验收；M2.5 提升/水位迁移代码已落地、未验收（暂停写入/现场对账/回滚演练待执行）；M3 默认关闭的案例/事件模型、聚合构建器、案例列表/详情/认领/调级/结案 API 与故障事件页签 UI 已落地、未验收；M4 案例报告表/确定性基线报告 API 与 UI、M5 运行手册已落地；M3 合并/拆分/观察/待关闭 API 代码已落地、未验收；M3 合并/拆分/观察/待关闭前端操作、结案复盘记录/API/UI 已落地；M4 默认关闭的案例级 AI 报告 worker/API/UI、未完成报告去重与每日预算上限已落地；M5 运行手册已落地；M3 观察期复发回挂原案、拆分排除关系持久化/合并阻断已落地；M4 未完成报告去重/每日预算/低基数指标、AI JSON 结构化提取与来源引用校验已落地；M5 运行指标与手册已补充；M4 跨副本报告领取原子争用控制、running 报告租约过期回收与恢复 worker、跨副本活动报告并发配额、跨副本原子每日预算配额已落地；M5 分批扩展/交接清单已落地；M3 资源匹配展示已落地；M3 完整 P0～P4 业务证据判定/降级保护/人工覆盖期限、case 角色权限与写操作 Idempotency-Key 已落地；M4 报告上下文/权限冻结、证据引用校验、原始证据授权读取与旧报告过期已落地；M4 部署级及规则族调查策略切换、自动调度与跨副本共享并发配额已落地；M5 现场扩量演练与具名签核仍待执行**

新会话可从 [AI 开发入口](../aiops-alert-center.md)查看阅读顺序和单项任务提示词。

沿用 [HLD-004 第 5 节](../../design/HLD-004-aiops-alert-center.md)的六个阶段。[Prometheus 接入设计](../specs/2026-12-29-prometheus-alertmanager-ingest-design.md)规定投递与恢复契约，[RFC-014](../../rfc/RFC-014-aiops-alert-center.md)规定存储、权限与算法，[PRD-013](../../requirements/PRD-013-aiops-alert-center.md)规定值班流程和试点指标。本文将它们拆为可独立交付、验证和撤回的工作项。共 22 项待办。下列性能与质量门槛用于试点验收，尚无实测结论。

## 1. 实施顺序与边界

**先证明原链路不受影响，再把副本写入系统告警。先验证资源和事件归并质量，再启用事件级自动调查。** 每次按可见域、逻辑来源、环境、集群和规则族限定范围。新增能力默认关闭。试点建议选一个非关键集群的节点可用性规则族，使用隔离回放覆盖核心业务故障。

| 阶段 | 前置依赖 | 通过后可以开放 | 暂不开放 |
| --- | --- | --- | --- |
| M0 基线与样本 | 确定试点范围、责任人与可用数据 | 离线验收集、路由对照、容量和权限基线 | 现场改动 |
| M1 兼容改造与影子接收 | M0，兼容版本覆盖全部读写实例后才加副本路由 | 单来源影子接收、健康检查及对账 | 正式实例、新等级写入、事件调查 |
| M2 正式接入与资源关联 | M1 通过，已核实共享可见范围和回退方案 | 五级系统告警、控制信号、轮次、CMDB 和 Morse 只读关联 | 自动合案、事件级 AI |
| M3 故障事件中心 | M2 轮次稳定，试点资源通过复核 | P0～P4、归并、认领、恢复、人工拆并和复盘 | 事件自动调查 |
| M4 事件级根因分析 | M3 通过，证据授权和用量上限已验证 | 先手动调查，后按完整规则族切换自动调查 | AI 改级、建单、执行修复 |
| M5 分批扩展 | M4 试点复盘，下一批重新完成 M0 差异核对 | 已单独验收的新范围与策略版本 | 未评审的跨域分析或第二个状态来源 |

**部署兼容版本和开放写入分两步完成。** M1 先部署五级读写兼容、来源保护、旧补查过滤和控制健康入口，完成验证后才添加影子路由。M2 再允许新增等级写入、正式实例及值班视图。M1 的影子接收与 M3 的归并试算相互独立，后者只在隔离结果中比较算法，不改变已发布的系统告警。

- **nexus-morse 继续负责原有存储、发送、恢复和宜搭流程。** Hilbert 原生通知、冷却、抑制和已配置的工作流保持原行为。镜像不得发送、建单或触发原生工作流。只由程序写入 Morse 的记录保留在外部视图。
- **按下列工作项拆分 PR**，每个 PR 同步相关契约、权限、测试和运维说明。平台后端负责接收和状态一致性，监控与 Morse 维护者负责路由和投递对账，CMDB 与业务负责人确认身份和实际影响，前端、AI 与值班团队分别验证交互、证据和处置。角色可由同一人承担。
- **可用固定样本并行开发下一阶段。** 实际放量须按同一范围逐阶段通过。未达标的范围留在上个稳定阶段，其他已验收范围可独立推进。

## 2. M0　建立可复现的现状基线

监控、Morse、平台和值班负责人先确认试点服务清单、可读取的配置版本和脱敏样本范围。

> **M0 执行记录（2026-12-30，只读）**：已产出[基线调查报告](../specs/2026-12-30-aiops-alert-center-m0-baseline.md)及同目录交付物：[规则清单 CSV](../specs/2026-12-30-aiops-m0-rule-inventory.csv)、[路由命中真值表 CSV](../specs/2026-12-30-aiops-m0-route-hit-set.csv)、[活动告警路由对账 CSV](../specs/2026-12-30-aiops-m0-active-alert-routes.csv)、[脱敏路由配置 YAML](../specs/2026-12-30-aiops-m0-route-config-sanitized.yaml)、[规则与路由摘要 MD](../specs/2026-12-30-aiops-m0-inventory-summary.md)、[回放规则矩阵 JSON](../specs/2026-12-30-aiops-m0-replay-rule-matrix.json)、[回放场景与预期 JSON](../specs/2026-12-30-aiops-m0-replay-cases.json)、[回放样本说明 MD](../specs/2026-12-30-aiops-m0-replay-cases.md)。结论：**0.1 部分、0.2 部分（合成覆盖，PRD-013 §4.1 仍有缺口）、0.3 多为部分/未核实；未达 M0 验收，不勾选、不判定通过，不进入 M1**。阻塞与补证清单见报告 §8，验收对照见报告 §10。未修改代码、数据库、集群对象、线上路由或通知策略。

> **M0 只读补证记录（2026-12-30）**：已补充脱敏只读快照、当前路由比对、经授权的只读 MySQL 聚合与 Morse 公开/日志只读快照（[证据清单](../evidence/m1.5/README.md)、[逐门禁进展](../evidence/m1.5/m0-gate-evidence-status-2026-12-30.md)、`g-mysql-readonly-snapshot.json`、`g-morse-readonly-snapshot.json`、`g-mongo-readonly-snapshot.json`），并完成本地隔离验收测试与缺陷修复（[隔离验收报告](../evidence/m1.5/m15-isolation-acceptance-report.md)：MySQL 8 临时容器多副本/租约/迁移、SQLite 旧库文件迁移与重启、真实 webhook 全栈/边界/零正式副作用、worker/补查窗/原子汇总、历史 `ongrid_builtin` 原生来源兼容）。M0 0.1–0.3 仍不通过，所有 M0/M1/M1.5 复选框保持未勾选；Mongo 只读审计已在恢复后成功（`g-mongo-readonly-snapshot.json`：1894 条 alert_id 全有/0 重复、`idx_alert_id` unique 但 partial、无 TTL、LKG rev11/v6），并已启动恢复后正常态基线采样（原 `g-04-normal-state-baseline-24-72h.json` 8 样本至 05:44Z；05:07–05:11Z 影子上线/rollout 导致 16 个失败桶/159.1 失败增量，已另起影子稳定后 `g-04-normal-state-baseline-post-shadow-24-72h.json` 05:12Z 起 7 样本至 2026-12-31T06:07Z、约 24.93h（窗口已满足）、失败增量 0，仍远未到 24–72h；`g-08-post-shadow-route-diff-2026-12-30.json` 证实原路由/receiver/inhibit exact match），补充脱敏只读证据（AM 23 组/43 active 与 receiver、Prom 219 alert/97 recording 与 SystemLoadHigh/标签覆盖、manager 路由矩阵、K8s PVC/PV/PDB/RBAC/安全上下文摘要、Mongo receiver/group_key/生命周期/真实样本结构/标签分布与 200/200 alert_id 重算、MySQL 03:41Z IAM token/audit_logs/incident 生命周期/binlog 变量更新、G-17 镜像清单 03:44Z、G-22 本地工程检查 03:44Z），并经用户授权在 Morse Pod 内只读调用 `/bindings/status` 取得 live 状态（`g-02-morse-bindings-status.json`：`source=synced`、rev11/v6/fetched_at 02:47:37Z、Hilbert/Mongo parity=true）及刷新 Mongo LKG（`g-mongo-readonly-snapshot.json`，fetched_at 02:47:37.194Z）。仍需 G-02 具名签核与 preview 映射核验、DBA 评审 partial unique/保留策略、连续 24–72h 正常态基线采样与签核、真实最终标签/静默/抑制/恢复现场快照与具名 Owner 签核。

- [ ] **0.1 盘点来源和副作用。** 对照[原生求值](../../../internal/manager/biz/alert/pipeline.go)、[原生渠道路由](../../../internal/manager/biz/alert/router.go)、[外部联邦](../../../internal/manager/biz/federation/usecase.go)和[表单绑定](../../install/federation-sources.md)，逐条登记求值方、触发及恢复条件、HA 副本、最终标签、接收人、存储、发送、宜搭和调查归属。标记重复覆盖、只入库、表单测试与静默抑制范围。保留变更前实际路由树和命中集的受控副本。
  - 执行状态（2026-12-30）：**部分**；规则清单/路由树/命中集/归属表已交付，receiver 真实 URL、生产 binding 状态、运行时最终标签全量与原生 DB 事实未核实（报告 §8 G-01/G-02/G-06/G-10/G-19；§10 保持未勾选）。
- [ ] **0.2 固定可比样本。** 以 HLD 快照的 36 组 219 条规则为基准，准备脱敏标签、v4 触发与恢复、Morse 对应行和预期结果。核对原始时间精度、指纹、同一行更新或多条记录。准备跨来源同名、同名多级、重复、乱序、跨集群、无权限和采集失败反例。现场规则有变更时保留旧集并单列差异。
  - 执行状态（2026-12-30）：**部分（合成）**；36 组 219 条矩阵、24 场景/108 断言与 0.2 列举反例已交付；PRD-013 §4.1 仍有缺口，现场 Morse 行/索引/时间精度/真实载荷未核实（报告 §5.4、§8 G-03/G-20；§10 保持未勾选）。
- [ ] **0.3 确定范围、容量和业务证据。** 记录部署版本、共享可见域、集群 UID、投影覆盖、服务关键度、冗余角色、关键交易阈值及核验人。采集节点数、求值与重发间隔、组大小、峰值项数、资源与连接池、原通知和调查次数、模型用量、认领及恢复耗时。登记数据保留要求、允许中断窗口和回退负责人。
  - 执行状态（2026-12-30）：**部分/多项未核实**；版本、拓扑、节点、间隔、组大小、资源、权限矩阵与观测基线已记录；共享可见域、服务关键度/冗余/阈值/核验人、正常态通知、调查耗时/模型归属、保留要求与回退负责人缺失（报告 §6、§8 G-09/G-14/G-15/G-16；§10 保持未勾选）。

**试点规则责任清单覆盖率须达到 100%。** 固定集为 disaster 20、critical 72、important 2、warning 116、info 7、none 2。60 条带 `level`，159 条不带，14 个名称跨等级。交付规则清单、投递对照表、脱敏回放集、权限矩阵及压测参数。规则数不能替代投递量。没有原路由命中依据时仅做离线试验，未确认共享可见域时不得接入生产数据。

## 3. M1　部署兼容版本并验证影子接收

**完成 0.1～0.3 后启动。** 1.1～1.3 可并行，1.4 依赖 1.3 的存储契约，1.5 待前四项在隔离环境一起通过。

- [ ] **1.1 统一五级契约。** 在[通知类型](../../../internal/pkg/notify/notify.go)、规则校验和预览、渠道门槛、[工作流](../../../internal/manager/biz/flow/dispatcher.go)、[调查门槛](../../../internal/manager/biz/alert/investigator/usecase.go)、[联邦统计](../../../internal/manager/biz/federation/usecase_center.go)和[聊天查询工具](../../../internal/manager/biz/aiops/tools/query_incidents.go)共用五级顺序。同步 [Proto](../../../api/manager/alert/v1/alert.proto)、[客户端](../../../web/src/api/alerts.ts)及[规则编辑器](../../../web/src/pages/AlertRules.tsx)。保留旧枚举 0～3 和原生默认值，按 RFC 建议追加 important=4、disaster=5，显式比较等级。逐源复核旧别名与指定渠道、默认渠道行为。新增写入暂关闭。
- [ ] **1.2 限制镜像触发的自动动作和旧查询范围。** [RecordFiring](../../../internal/manager/biz/alert/usecase.go)在新建时启动调查，在新建或重开时派发工作流，随后求值器才调用 `MaybeNotify`。抽取可事务化的写入逻辑，在派发之前校验持久化来源策略。覆盖[通知重试](../../../internal/manager/biz/alert/retry.go)、[双调查装配](../../../cmd/nexus-hilbert/bootstrap_automation.go)、手动入口和[启动补查](../../../internal/manager/service/alert/investigator_backfill.go)。[补查查询](../../../internal/manager/data/alert/store/investigation_repo.go)在排序和限量前排除非旧策略记录。核对旧列表、徽标、详情、[定时报表](../../../internal/manager/data/report/store/facts.go)、[外部 MCP](../../../internal/manager/data/externalmcp/store.go)、聊天检索和指标，默认保持原生范围，兼容历史空来源。
- [ ] **1.3 建隔离状态与任务。** 在[模型](../../../internal/manager/model/alert/model.go)和[迁移入口](../../../internal/manager/data/alert/store/migrate.go)增设 RFC 第 6.1 节的 `alert_signal_heads`、`alert_episodes`、`alert_control_signals`、`alert_processing_state`、`alert_tasks`。唯一键带模式和授权域。逻辑来源、集群与完整排序标签标识信号，叠加 UTC 起点秒和纳秒标识轮次。用 [dbx.Transaction](../../../internal/pkg/dbx/transaction.go)逐项提交水位、终态、重投计数和任务。只在提交后唤醒，进程中断可按持久状态继续。影子不写正式实例、时间线、工单或报告。
- [ ] **1.4 接收与健康检查。** 在 [HTTP 装配](../../../cmd/nexus-hilbert/http.go)为 `POST /api/v1/alerts/webhook/alertmanager` 单独注册机器鉴权，由 server 解析、service 校验、biz 调用消费方定义的 Repo 接口，data 实现接口，在 [Manager 启动入口](../../../cmd/nexus-hilbert/bootstrap_alerts.go)装配。来源由服务端配置绑定。补[配置](../../../internal/pkg/config/config.go)、[云端 Chart](../../../deploy/kubernetes/nexus-hilbert/) 的可选 Secret、轮换流程、限流和脱敏审计。独立展示控制健康与接入缺口。业务、控制、隔离三路互斥。CMDB、Morse、模型查询均在应答路径之外。
- [ ] **1.5 灰度影子流量。** 所有 Manager 副本及相关读写端升级兼容版本。用真实最终标签离线比对新增同级分支前后命中集，包含父级兜底、嵌套、静默、抑制和恢复。先在接收端为试点来源启用 `shadow` 并核验健康，再增设业务与控制接收器及同级路由，分别启用 `send_resolved` 和 `continue`。保留原 Morse、Watchdog 和 InfoInhibitor 路径。

> **M1 执行记录（2026-12-30，进行中，未验收）**：1.1–1.4 的代码与本地测试已落地：五级共享契约（含 Proto 枚举追加与前端筛选/徽标/规则编辑/仪表盘深链）、来源策略与旧查询原生范围、五张隔离表与状态机/租约、默认关闭的 v4 webhook、限流/指标/脱敏审计、管理端 `GET /api/v1/alerts/control-signals` 控制健康与接入缺口查询、Chart 可选 Secret 及[影子入口说明](../../install/alertmanager-shadow-webhook.md)。本地通过受影响包 `go test -race`、`go test ./...`（仅 `internal/manager/server/externalmcp` 的既有无关 `PUT /v1/cmdb/ci-types/{ref}/attribute-groups/order` 归类失败）、`go build ./...`、`go vet ./...`、`helm template`、前端定向测试/`npm run build`/`npm run lint` 与真实浏览器截图（390/768/1280/1920px、中英文、深浅主题）。未通过或未执行项：M0 阻塞项仍未关闭；`make proto` / `make lint-proto` 因本机缺少 `buf`/`protoc-gen-go` 未运行；`make arch-lint` 因缺少 `go-arch-lint` 未运行；1.4 已通过 2026-12-30 用户授权的线上影子接收激活验证（记录 `docs/superpowers/evidence/m1.5/g-m15-shadow-activation-2026-12-30.json`，发现并修复 Alertmanager v0.35 信封字段和 MySQL strict NO_ZERO_DATE control 种子问题）；1.5 线上影子路由已按用户明确授权启用（M0 门禁仍未签核，工作项保持未勾选，仍需对账与签核）。2026-12-30 另补充 M1.5 离线准备：当前生产实际使用的原生清单默认关闭配置、定向 Secret 补发/轮换助手、仅配置 previous token 不启用入口的回归修复、离线 Alertmanager 路由比对工具（M0 合成回放 440 检查、189 行路由真值网格、静默/抑制/恢复场景）及门禁/证据模板，见[准备说明](../specs/2026-12-30-aiops-m1.5-shadow-rollout-prep.md)与[证据清单](../evidence/m1.5/README.md)；均未改变线上配置，M0 硬门禁关闭并获单独授权前不启动 M1.5。以上工作项保持未勾选，不视为 M1 验收通过。

### M1 验收

| 验证 | 通过标准及证据 |
| --- | --- |
| 契约与路由 | 固定回放五级业务 217 条、控制 2 条，交集为 0。缺失或未知 severity 单独测直投隔离和路由对账。保留 `level="0"`，不推断缺失数字。同名规则仅在完整身份相同时去重。旧渠道、原生工作流命中差异为 0 |
| 接收与幂等 | 未启用 404，凭据错误 401，非法信封 400，非 JSON 415，超过 1 MiB 或 500 项 413。混合批逐项计数，合法项及隔离记录持久化后 200。模拟半批提交后失败返回 503，整批重放额外转换为 0。恢复先到不复活，旧恢复误关新轮为 0 |
| 控制信号 | `Watchdog` 持续 firing 时健康，超过已确认重发间隔和宽限期后提示链路缺口。`InfoInhibitor` 仅记录触发与恢复，不重复抑制。其他 none 单列待识别，三者均无业务处置 |
| 隔离与兼容 | MySQL 多副本竞争、SQLite 旧库重复迁移、重启和租约过期均无重复有效任务。用正式镜像模拟数据覆盖启动补查最近 24 小时、上限 100 条的边界，原生候选不被挤出。影子写正式实例、徽标、报告和镜像额外投递、工单、执行均为 0 |
| 原链路 | 隔离环境模拟 Hilbert 超时、拒绝、断网和重启。对照 M0 原接收人、Morse 记录、发送、宜搭、恢复差异为 0。现场观察覆盖一次约定重发和可核对的恢复，提交两端脱敏对账记录及缺口。禁止用生产表单测试发送做压测 |

**撤回**时先移除新增分支和接收器，复核原命中集，再停用该来源和凭据。保留隔离记录与中断区间。

## 4. M2　正式接入系统告警并关联资源

**M1 对账通过后启动。** 2.1 和 2.2 共享轮次契约，可并行。2.3、2.4 可先用样本验证，再接入已提交轮次。2.5 是切换前的必经步骤。资源质量单独验收，不因外部查询失败阻塞系统告警可见。

- [ ] **2.1 完成正式镜像写入。** 沿用 [`alert_incidents` 存储](../../../internal/manager/data/alert/store/repo.go)和预留来源 `prometheus_external`。按 RFC 第 2.2 节将实例、轮次、水位、必要时间线、审计与异步任务同事务写入。给 `alert_events` 增可空轮次引用，先评估大表锁，超出窗口采用独立引用表。重投只更新观测与计数。先恢复只留终态。新轮复用实例 ID，清空旧本地处置。旧轮缺恢复保留待核验。限制规则名 128、去重键 191 字符，避免截断碰撞。
- [ ] **2.2 纳入原生告警。** 保留现有求值键、采样和通知。按提交后首次 firing 或 reopened 事件 ID 建轮次，异步扫描原生事件，游标与处理记录同事务推进。回看提交乱序、重启和时间线漏写，缺证据标 `partial_history`。区分人工 `transition` 和 `SystemResolveIncident`，后者在已本地解决时仍需登记确切清除观测。镜像不得被原生扫描再次处理。
- [ ] **2.3 实现 CMDB 异步解析。** 新增 `alert_resource_matches`。复用[基础设施标识](../../../internal/manager/biz/infrasync/usecase.go)、[现有 HTTP 装配](../../../cmd/nexus-hilbert/cmdb_wiring.go)和 [CMDB 解析契约](../../../internal/cmdb/server/projection/http.go)。先做设备指纹、集群及节点 UID，保留目标、宿主、集群和服务角色及证据时间。名称、IP 和当前快照仅为候选。Manager 运行拓扑与 CMDB 关系分别验方向、时效和授权。后台只读身份须显式启用且限 default 域，前台按当前用户重验。保留[从 CI 查询活动告警](../../../internal/manager/biz/ciobs/usecase.go)的原有能力。
- [ ] **2.4 打通值班视图和外部记录。** [服务层](../../../internal/manager/service/alert/service.go)现有列表、总数和详情未按 Caller 限域。补齐授权与一致筛选，旧调用默认原生。扩展[系统告警](../../../web/src/pages/alerts/NativeAlerts.tsx)、[实例详情](../../../web/src/pages/IncidentDetail.tsx)和[外部告警](../../../web/src/pages/alerts/ExternalAlertsPanel.tsx)。为 2.5 准备五级规则编辑与筛选、上游状态和本地处置、控制只读入口及待映射原因。镜像确认、解决校验轮次，服务端拒绝旧静默和逐条调查。通过 `/alerts/episodes/{id}/external-records` 按用户授权查询 Morse，来源、完整标签摘要、精确起点均一致才标精确关联。仅程序入库或证据不足时保留外部记录，不补建实例。
- [ ] **2.5 按来源切换。** 先在旧库副本演练提升和撤回。确认试点属于所有获权人可共享摘要的单一 default 域。暂停该来源写入，记录切换点，短时返回 503。只带入已核实的活动轮次和防重水位，核对终态后切到 `active` 并对账。历史记录不触发外发、工作流、故障批量创建或补调查。所有副本兼容且对账无差异后，单独启用五级写入及相应值班视图。混部时保持关闭。

> **M2 执行记录（2026-12-30，进行中，未验收）**：2.1 默认关闭代码路径已落地：`MODE=active` 且显式 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES=true` 时，在现有轮次事务内写入正式 `alert_incidents`、带可空 `episode_id` 的 `alert_events`，创建 `mirror_resolve` 持久任务，复用实例 ID 处理新轮并清理上一轮本地处置；`shadow` 仍不写正式实例，默认 `ACTIVE_WRITES=false` 保持入口 404。2.2 默认关闭扫描器已落地：`NEXUS_HILBERT_ALERT_NATIVE_EPISODES_ENABLED=true` 时异步扫描原生 firing/reopened/resolved 系统事件，按事件 ID 建/复用 `alert_episodes`、关联 `episode_id`、同事务推进 `native_event_scan` 游标；人工 resolved 不冒充源恢复，缺失起点的恢复标 `partial_history`，镜像事件被排除；原生求值、通知和人工/系统语义保持独立。2.3 默认关闭资源解析已落地：新增 `alert_resource_matches` 与异步扫描器，基于可信集群/节点/设备指纹调用既有 CMDB `/identities/resolve` 契约（`source_system=manager`），名称/IP/service 等弱标签只记 `candidate`；无 resolver 或未启用 `NEXUS_HILBERT_CMDB_SERVICE_READ` 时 fail-closed 记录 `unavailable`，不阻塞告警展示。2.4 部分落地：系统告警列表/总数支持 `source_type`（默认原生，显式 `prometheus_external` 才列出镜像），详情与时间线可读镜像并返回 `current_episode_id`；镜像 ack/resolve 必须携带当前 `expected_episode_id`，旧轮返回 409，事件带 `episode_id`；旧静默和逐条调查继续拒绝。前端系统告警页新增来源筛选、镜像提示并传 `expected_episode_id`。外部只读记录入口已实现：`GET /v1/alerts/episodes/{id}/external-records` 通过 federation `external_alert` 只读查询候选，来源标签全集与精确 UTC 起点同时一致才标 `exact`，否则 `candidate`/`external_only`/`partial`，只返回脱敏字段与标签摘要，不补建实例。2.5 提升代码路径已落地：`PromoteShadowToActive` 仅允许 default 域，把 shadow 中已核实的 firing 轮次复制为 active 轮次、复用/创建正式镜像实例与 firing 事件、迁移去重水位并创建 `mirror_resolve` 任务；已 resolved 轮次只迁移水位，不复制历史、不触发通知/工单/工作流。暂停来源写入、现场 503 切换、对账和回滚演练仍需按计划执行。M3 默认关闭代码路径已落地：新增 `alert_cases`、`alert_case_events`，案例构建器按同 scope/环境/集群分区、设备/集群 anchor 与规则族在 ±5 分钟窗口寻找 open/ack 候选；唯一且未超 200 成员时合入，否则独立建案并记录候选/歧义；根据五级严重度给出 P2/P3/P4 初始优先级和待复核标记，事件追加创建/加入/调级记录；`NEXUS_HILBERT_ALERT_CASES_ENABLED=false` 默认关闭。M3 管理接口代码已落地：`GET /v1/alert-cases`、`GET /v1/alert-cases/{id}`、`POST /v1/alert-cases/{id}/claim`、`POST /v1/alert-cases/{id}/priority`、`POST /v1/alert-cases/{id}/close`；认领/调级/结案有版本校验和审计事件，结案要求全部成员轮次不再 firing/unverified，并记录成员与时间线。M3 故障事件页签 UI 已落地：`/alerts?source=cases` 列表按状态/优先级筛选，详情展示成员/时间线，支持认领、调级、结案和待复核优先级提示。M3 合并/拆分/观察/待关闭代码路径已落地：提供合并与拆分预览、成员迁移、原案 merged 标记、拆分新案、成员恢复后开始 5 分钟观察窗口、到期转 pending_close，结案前强制校验 pending_close 与成员终态；追加跨案/拆分/状态事件，不触发通知或工作流。M3 复盘已落地；M4 AI 事件级 RCA 与 M5 手册/指标已落地。M3 完整业务 P0～P4 证据判定已落地：新增 `alert_case_priority_assessments` 与 `POST /v1/alert-cases/{id}/priority/evaluate`，按 RFC-014 §4.3 有序命中核心业务全部关键路径中断、重要生产功能中断/核心服务严重降级、重要服务降级/关键冗余丧失、影响证据缺失或冲突、已核实低风险和局部异常六类规则；校验策略版本、业务一致性、证据时间和有效期，缺失/冲突/过期只按高等级或关键生产目标暂定 P2、其余 P3 并标记待复核；升级立即生效，自动降级要求有效低风险证据稳定 5 分钟，P0/P1 还需显式确认；人工调级记录原因、证据、操作者和默认 4 小时（可指定）期限，有效期内提高优先级作为下限，到期重算并沿用降级保护，低于最近证据的降级必须先完成冲突复核；每次判定追加输入摘要、规则版本、命中行、建议值/实际值和证据引用审计记录。case 写接口按角色校验：`viewer` 只读，认领/调级/证据判定/观察/待关闭/结案/复盘/报告仅非只读用户，合并/拆分及其预览仅管理员；前端 API 类型与客户端已同步该判定入口。case 写接口要求 `Idempotency-Key`（1～128 字符），新增 `alert_case_idempotency_keys`，按用户、方法和路径、键唯一保留 30 天：同键同内容（JSON 规范化后）重放缓存成功响应并带 `Idempotency-Replayed: true`，同键不同内容或仍在处理中返回 409，非 2xx 响应释放键；前端写操作客户端自动生成该头。M4 事件报告冻结与证据权限已落地：`alert_case_reports` 保存 `case_version`、`frozen_context_json`（案版本、锚点、成员轮次、发生窗口、资源匹配及传播边状态）和 `frozen_permissions_json`（数据范围、租户、读取/证据角色矩阵）；报告生成与读取按当前租户、角色和范围重检，跨租户默认拒绝、超级管理员可显式跨租户，旧报告无快照时仅按自身范围默认租户和只读角色矩阵处理；M3 case 增加 `analysis_version`，复发/合并/拆分递增版本并将旧报告标为历史，待执行 pending 报告在拆并/复发时取消；AI 报告结果复用 investigator 证据收集与引用校验，保存工具调用来源并在无有效来源时拒绝把引用当已证实根因；新增 `GET /v1/alert-cases/{id}/reports/{reportID}/evidence/{sourceID}`，在报告权限、证据角色和会话所有权校验后按需读取脱敏原始观测并返回 `Cache-Control: no-store`。M4 §4.3 部署级调查策略与自动调度已落地：新增默认 `legacy` 的 `NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY`（`legacy` 保留原生逐条自动调查和启动补查，`observe` 暂停两类自动调查，`case` 仅启用案例自动调度）；`case` 模式下调度器按优先级等待窗口（P0/P1 立即、P2 首次入案 30 秒、P3 持续 15 分钟且仍有 firing 成员才调度，P4 仅手动）、每案每小时最多 2 次自动报告、按 `(case, analysis_version, run_no=0)` 唯一去重、自动报告标记 `trigger_kind=automatic`，告警自愈、优先级降为 P4、分析版本过期或案件非活动时取消待执行自动报告；手动报告序号从 1 开始，0 保留给自动报告。新增 `NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES`（`family=strategy` CSV，如 `disk=case,network=observe`）覆盖全局策略；案例创建时按规则族故障族固定 `investigation_strategy`，复发/合并不改策略、拆分继承；原生自动调查/补查通过过滤器按故障族放行，手动调查不受影响；自动调度器按案件固定策略只调度 `case` 范围。新增 `alert_investigation_slots`/`alert_investigation_budget_locks` 与 `NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT`（默认 5）：原生结构化和案例 AI 报告在启动前通过数据库事务锁申请共享并发槽，跨副本和两类调查统一计数，租约过期自动回收，任务结束或创建/领取失败时释放；超限记录 `shared_concurrency_limit` 或 `shared_concurrency_unavailable`。M5 现场扩量演练与具名签核仍待执行；M0/M1 门禁未关闭前不得开启这些门禁，工作项保持未勾选。

> **2026-12-31 架构补齐记录（代码已落地，门禁保持关闭）**：1）报告上下文传播边冻结已接入 Manager 运行拓扑与 CMDB 显式 `manager/topology_node/<node_id>` 映射：按关系类型的 `direction` 与 `propagates_failure` 做 2 跳、100 节点、200 边有界遍历并去环，保留节点 ID、CI ID、关系类型、语义、跳数、方向与证据状态；映射歧义、未映射邻居、节点/关系截断、窗口后更新和解析不可用均显式标记，外部解析失败不阻塞报告生成。2）告警实例新增 `domain_id`（默认 `default`，镜像按 binding 域写入），实例列表/计数/详情/时间线/确认/解决/静默与案例列表/计数/详情/写操作统一按调用者租户域校验，跨域默认拒绝或不可见，超级管理员显式放行；案例列表分页与总数使用同域过滤。3）恢复验证闭环已落地：新增 `alert_case_recovery_policies`（按域与服务键/通配 `*` 配置可用性探测、关键交易、错误率/时延阈值、证据窗口与策略版本）和 `alert_case_recovery_checks`（追加式探测/关键交易/关键指标结果）；新增策略与检查 API，后台 worker 仅对带启用策略的 `observing` 案例执行验证：观察窗口内探测失败立即回退到原处理状态（保留责任人、递增分析版本、旧报告标历史），全部必需检查在窗口内通过且观察期已满才转 `pending_close`；无策略、缺证据、未知或过期证据保持观察并需人工验证。4）案例报告前端新增原始证据按钮，复用报告证据接口按需查看参数与脱敏结果并区分 403/404/重试。5）CMDB 关系图已通过 `/impact` 按 `as_of=发生窗口末尾` 接入传播边冻结，只接受 `propagates=true`、有效期覆盖窗口且受 ACL 约束的边，显式标记 `cmdb_acl_filtered`/截断/不可用/`snapshot_only`；报告列表与原始证据读取已按当前调用者重检冻结目标 CI 的 CMDB 读取权限，任一目标不可读则隐藏报告或返回 403。6）案例详情前端新增恢复验证记录展示与人工验证提交（可用性探测/关键交易）；管理员控制台新增恢复策略管理入口。7）恢复策略新增可选 Prometheus 查询（可用性、错误率、时延）及后台 `RecoveryCollector`：按服务策略对 `observing` 案例发起即时 PromQL，单序列校验、25 秒去重、证据有效期上限 5 分钟，空结果/多序列/失败记 `unknown`，成功结果追加 `source=prometheus_probe` 的检查并经恢复 worker 进入自动转待关闭或回退流程；非管理员策略读取隐藏查询文本。8）报告级人工反馈已落地：新增 `alert_case_report_feedbacks`（追加式，记录报告版本、`accepted/rejected/partial/unknown`、理由、操作者），提供 `GET/POST /v1/alert-cases/{id}/feedback` 并在写入前重检案例/报告权限与目标 CI ACL，控制台报告卡片支持查看与提交反馈；反馈不改变任何告警/案例/报告状态。9）新增非 Prometheus 采集器 `cmd/nexus-hilbert-alert-collector` 与 [使用说明](../install/alert-recovery-collector.md)：从 stdin/文件读取 NDJSON 拨测/关键交易/关键指标结果，逐行严格校验，对网络错误/429/5xx 做有界退避重试，按记录哈希生成幂等键提交 `POST /api/v1/alert-cases/{id}/recovery-checks`；token 支持环境变量或 `-token-file`，不打印 token、摘要或响应正文。10）前端恢复验证/策略/反馈界面已用真实 Chrome（Playwright，mock API）完成浅色/深色截图和 390/768/1280/1920px × 中英文 × 浅/深色矩阵检查，17 项通过，无页面/弹窗横向溢出；截图与验收记录见 `docs/test/artifacts/alert-cases-20261231/acceptance.json`。11）已增加 M5 生产预演清单 [aiops-alert-m5-rehearsal.md](../runbooks/aiops-alert-m5-rehearsal.md) 与本地隔离提升/幂等回滚预演证据 `docs/superpowers/evidence/m5/local-rehearsal-2026-12-31.json`（180 heads，120 active + 60 watermark-only，无投递）；M5 现场扩量/压测/回滚演练与具名签核仍需生产环境操作及单独授权，未在生产执行。

### M2 验收

| 验证 | 通过标准及证据 |
| --- | --- |
| 生命周期 | 同轮并发重投的额外实例、轮次、时间线和任务均为 0。本地解决后仍能看见上游 firing，旧轮操作返回 409，断流、截断和静默不生成恢复。原生反复采样只生成一轮，重开另起一轮。切换前后活动轮次与防重水位逐项对账 |
| 可见性与权限 | 声明试点负载后，自接收至系统可见 P95 ≤ 10 秒。列表、总数、徽标、直达详情、导出、报表与工具按同一授权矩阵核对，越权可见为 0。控制信号产生的业务实例、故障、工作流和调查为 0 |
| 资源质量 | 至少人工复核 100 个自动命中，正确数 / 已复核命中数 ≥ 99%。另报各类型确定命中数 / 全部试点轮次，区分歧义、过期、未命中、拒绝、不可用和冲突。IP 复用、同名节点、Pod 迁移、授权撤销回放中跨范围误关联为 0 |
| 外部依赖 | 关闭 CMDB 或 Morse 后本地接收、查看、确认和解决仍可用。重复发送行不增加发生数。时间精度不足仅显示候选，查询未完成标明部分结果。原有表单绑定、预览、外部深链及权限回归通过 |

**撤回**时关闭受影响的关联或读入口，停正式提升，冻结相关任务并保留水位。若继续影子接收须单独记录差异，重新启用前逐轮核对。已有正式数据保留兼容读端。

## 5. M3　从告警轮次形成可处置的故障事件

**M2 通过后，值班人员独立标注应合并与不应合并的告警对，业务负责人确认影响阈值。** 3.1、3.2 先隔离试算，3.3 可用固定样本并行开发，三项共同通过后才启用正式归并。

- [ ] **3.1 归并与解释。** 增加 `alert_cases`、`alert_case_events`，每轮最多一个当前主归属。按域、环境、集群或基础设施范围分区，用带代次的租约串行提交。以首个成员前后 5 分钟为候选窗口，同资源同故障族优先，其次为有方向及时效证据的依赖症状，再次为同一服务实例的规则组合。限制 50 个候选、200 个成员，歧义、超限或缺少强证据时单独成案并列候选。`info` 与 `actionable=false` 仅作上下文，不独立成案或阻塞恢复。保留匹配前提和策略版本。
- [ ] **3.2 判定 P0～P4。** 按 RFC 第 4.3 节有序判定，保存业务探测、冗余、范围、证据时间和命中条件。分别记录当前和峰值的事件优先级、成员最高等级。影响未知时 disaster、critical 或关键生产目标暂定 P2，其他暂定 P3，保留更紧急原值并提示核验。升级立即生效。降级要求有效证据持续 5 分钟，P0/P1 另需授权确认。人工调级记录理由、证据、期限和版本。
- [ ] **3.3 处置与闭环。** 在[告警中心](../../../web/src/pages/Alerts.tsx)新增 `?source=cases` 和 `/alerts/cases/:id`，保持旧默认页及外部深链。实现 RFC 第 6.3 节列表、成员、时间线、认领、转派、调级、拆并预览、核验与结案。写操作校验权限、`Idempotency-Key` 和 `expected_version`。拆分后保留排除关系。确认成员全部恢复或已人工核验、无未解释缺口，观察 5 分钟并验证业务后转待关闭，由值班员关闭。观察期同类复发重回处理，已关闭后复发另建关联案。P0/P1 恢复后记录无责复盘。

### M3 验收

- **准确性**。至少 50 起独立故障，含并发反例和共享依赖。按人工标注对计算，正确合并对 / 自动合并对 ≥ 95%，正确合并对 / 应合并对 ≥ 80%。跨权限误聚合、一个轮次同时归属多个主案均为 0。自接收至初次分案 P95 ≤ 60 秒。
- **业务影响**。固定 `MySQLInstanceDown` 为 disaster，核心交易全面失败且有独立证据判 P0，失去关键冗余判 P2，隔离测试库中断判 P3。多条 warning 伴随已证实的核心交易严重下降判 P1，已确认低风险的 `DiskCapacityWarning` 判 P4。固定 P0/P1 样例低估为 0。证据超时、单项恢复、人工认领均不触发自动降级。
- **并发与处置**。并发认领只成功一次，过期版本或同键不同内容返回 409，同键同内容重试返回原结果。取消预览无写入。拆分后重投不自动重合，旧链接可追溯。部分恢复、观察期复发、核验失败与正式关闭逐条回放，消息和工单差异为 0。

**撤回**时停止自动归并与调级，冻结未处理任务，保留已认领事件、人工纠正和历史只读访问。值班回到 M2 的系统告警和原发送路径。

## 6. M4　先手动验证根因分析，再切换自动调查

**M3 验收通过后，确认模型和运行时可用，核实证据访问、每日用量与跨副本并发预算。** 4.1 可用固定案例离线开发。4.2 通过证据验收后才能执行 4.3。

- [ ] **4.1 建事件报告与只读取证。** [原报告](../../../internal/manager/model/alert/investigation.go)按 `incident_id` 唯一，保留原生手动调查和历史。新增 `alert_case_reports`，按范围、事件、`analysis_version` 和运行序号唯一，自动固定序号 0。区分展示行版本和分析版本。冻结本轮成员、锚点、发生窗口、传播边和权限。复用[调查运行时](../../../internal/manager/biz/alert/investigator/usecase.go)与[证据校验](../../../internal/manager/biz/alert/investigator/evidence.go)。[现有单告警工具](../../../internal/manager/biz/aiops/tools/correlate_incident.go)依据首次触发时间查询，重开轮次须按本轮时间重新选窗。指标、日志、链路和变更均限定到获权目标，标明可验证观测与未核实上下文。
- [ ] **4.2 先开放手动调查。** 实现调查提交、版本列表、证据读取和反馈。逐条展示事实、假设、反证、影响、缺口与建议，按 [RFC-010](../../rfc/RFC-010-rca-evidence-provenance.md)复核会话、工具执行、时间和引用归属。报告与原始证据分别授权。失去权限、来源删除、采集为空、模型不可用时保留规则结果和人工处置。禁止由注解或模型指令发起命令、改级、修复和工单写入。
- [ ] **4.3 单一调查入口。** 先在隔离环境演练三种策略。`legacy` 保留原生逐条调查，`observe` 暂停两类自动调查，`case` 只启用事件自动调查。按完整规则族在新轮次发生时固定策略。切换范围同时覆盖原生轻量初查、结构化调查、启动补查和重试，原生通知与原定工作流不变。混入已有单条报告的旧成员先引用并人工复核。P0/P1 立即排队，P2 首次入案满 30 秒，P3 持续 15 分钟，P4 默认仅手动。未启动即自愈时取消。调级调整队列，重大影响变化或复发生成新分析版本，人工拆并只使旧报告过期。

### M4 验收

| 验证 | 通过标准及证据 |
| --- | --- |
| 调度与预算 | 用可控时钟验证五级优先级、P3 升 P1 取消等待、warning 形成 P1 不受旧门槛阻挡。建议单案每小时最多 2 次自动调查，单次最多 5 分钟、10 次工具调用、1 次结构化提取。跨副本与原生共享并发上限初值 5，来源日预算达到上限时可见排队或跳过原因 |
| 幂等与切换 | 重投、认领、重启、租约到期和超时重试后，同案同分析版本有效自动报告 ≤ 1。重启核对 worker 和会话，结果不明不盲目重派。切换范围额外逐条自动调查为 0，旧报告晚到不覆盖新版本，历史手动报告仍可查 |
| 证据与权限 | 固定集覆盖错误引用、空结果、采集链路故障、证据删除、权限撤销、注解含指令。伪造引用、把空结果当恢复、相关性冒充已确认根因、越权读取或执行均为 0。逐案记录工具耗时、模型用量、结论复核和失败原因 |

**撤回**时停新事件调查、取消未开始任务，在途任务核对执行状态。仅对后续新发生的原生告警恢复原调查策略，镜像仍禁逐条调查，不补跑历史。

## 7. M5　分批扩展与运行交接

**M4 试点完成且有同范围对照结果后再扩展。** 新批次重新核对 M0，不继承其他集群的权限、容量或通过结论。

- [ ] **5.1 扩充规则族。** 建议按节点与主机、网络设备、数据库、应用服务逐批扩大，优先选择身份和业务证据最完整的范围。每批固定来源、规则族、策略版本和上一稳定版本。新增关系须验证方向和有效期。若范围不能共享可见，先单独完成全链路隔离改造及越权测试。程序直写 Morse 的实时接入另行评审。
- [ ] **5.2 压测和故障演练。** 以 M0 实测基线、峰值、两倍峰值分别跑隔离测试，记录部署资源、数据库等待、各副本连接预算、队列年龄和失败数。按 RFC 第 7 节验证积压 80% 暂停低优先级补查，满载拒绝新增工作且保留恢复配额，临时失败最多重试 5 次并退避。演练来源停用、租约接管、凭据轮换、按引用顺序清理及从上一稳定版本恢复。
- [ ] **5.3 交接和复盘。** 在 [运行手册目录](../../runbooks/)补投递缺口、重复发送、控制心跳异常、权限冲突、错误归并、积压和模型超限的处置步骤，附低基数监控指标及验证方法。按相同来源与时间窗口比较每起故障轮次数、调查次数、模型用量、人工拆分率、认领和恢复耗时中位数及 P95。通知量只取各发送方实际记录。

**每批独立验收。** 提供 M1～M4 适用项的独立报告和回滚记录。在申报运行负载下满足 M2、M3 时延目标，超载时拒绝和缺口可对账，恢复后无重复处置，CMDB 或模型失效不影响 Manager 基本就绪。没有峰值观测时仅报告实测负载上限。未达标时停止该批扩展，切回上一策略，保留人工确认与报告历史。

## 8. 跨阶段验证与发布决策

### 8.1 用同一条节点故障贯穿验收

以 [HLD 第 3.1 节](../../design/HLD-004-aiops-alert-center.md)为固定样例。模拟生产集群 A 丧失关键冗余、业务探测正常，另设同名节点所在的测试集群 B。每阶段验证下表新增结果，并复跑前面已通过的断言。

| 阶段 | 输入与动作 | 必须观察到的结果 |
| --- | --- | --- |
| M0 | 记录 `KubeNodeNotReady`、原生 `device_offline` 及 Pod 异常的触发和恢复 | 三个信号各有身份、责任链及预期接收人，保留发生时的节点与 Pod 关系证据 |
| M1 | 同一节点通知重投两次，再使 Hilbert 不可达 | 影子中该通知 1 个轮次、2 次重投。原路径命中与发送不受影响 |
| M2 | 在隔离环境以正式写入模式重放三个信号，再本地确认并重投 | A 内 3 个实例、3 个轮次，节点身份一致，Pod 宿主关系可查，本地确认保留。测试集群独立 |
| M3 | 加入 B 的同名节点，依次恢复 A 的节点和其余成员 | A 内 1 个 P2 故障，B 不加入。Pod 未恢复不能结案。移除调度证据再回放，Pod 独立成案 |
| M4 | A 三条均在首次入案 30 秒内到达，异常持续，预算充足 | 等待期后 1 次事件自动调查，0 次额外单条自动调查。缺底层证据时不认定具体根因 |
| M5 | A 观察通过并人工关闭，超窗后再触发，迟到的旧恢复随后到达 | 原实例新轮次、新故障，旧恢复不能误关。撤回新增范围后既有事件及原始记录可核对 |

### 8.2 每个实现 PR 的检查入口

以下检查供后续实施使用，按实际变更选择。当前仅编写计划。

| 范围 | 检查 |
| --- | --- |
| Manager 与存储 | 按改动选择受影响包。告警链路可先运行 `go test -race ./internal/manager/biz/alert/... ./internal/manager/data/alert/store ./internal/manager/service/alert ./internal/manager/server/alert ./cmd/nexus-hilbert`，再补相关扩展包。再执行 `go test ./...`、`make test-race`、`go build ./...`、`go vet ./...`。按影响执行 `make arch-lint`、`make test-arch-policy`、`make test-integration` 和 `make test-e2e`。另留 MySQL 多副本和 SQLite 旧库实测记录 |
| 数据与接口 | 仅走 GORM AutoMigrate、模块 Migrate 与 [dbx.RunMigrations](../../../internal/pkg/dbx/migrate.go)。记录双次升级、混部、索引和锁等待。所有 API 同步 HTTP DTO、Proto、权限、[API 清单](../../../internal/pkg/apiscope/api_catalog.json)和客户端。Webhook 以独立 v4 样例验收。执行 `make proto`、`make lint-proto`，按 [Makefile](../../../Makefile) 相同 Buf 配置补检 `--path manager/alert/v1/alert.proto` |
| UI | 在 `web` 运行 `npm test -- src/pages/Alerts.header.test.tsx src/pages/Alerts.external.test.tsx src/pages/AlertRules.test.tsx` 及本阶段新增用例，再执行 `npm run build`、`npm run lint`。按[前端设计规范](../../design/frontend-design-language.md)实看中英文、深浅主题和 390、768、1280、1920px，保留真实浏览器布局断言和截图。检查旧深链、操作权限、长名称、空态和失败重试 |
| 接入与调查 | 云端 Chart 执行 `make test-k8s-cloud-chart`，另用实际部署版本校验 Alertmanager 路由和恢复。RCA 执行 `make test-rca-eval` 并补事件级回放，旧单告警用例不能替代事件验收。生产试验另行确认环境与授权 |

**构建检查以当前 [Makefile](../../../Makefile) 为准。** 与项目说明的旧描述有两处差异。架构检查工具缺失时目标返回失败，`lint-proto` 还覆盖 agenttrace，但未覆盖 alert。[GitHub 工作流](../../../.github/workflows/)未见 `govulncheck`、依赖和镜像漏洞扫描的明确步骤。实施 PR 需核实其他流水线并记录缺口，不能将未运行项标为通过。

### 8.3 放量与止损

每阶段记录版本、范围、配置差异、样本与分母、预期和实测结果、失败样本、对应日志或报告、复核角色、撤回版本及最终决定。固定样本全通过才进入现场试验。现场样本不足、分母为零、来源未覆盖或数据缺失时标记“未评估”，保留本阶段试算或上个稳定阶段。所有现场变更遵循授权范围。

- **原路径漏发、重复建单或镜像产生执行**时立即撤新增路由，停止受影响消费，核对 M0 记录，不自动补发。发现越权可见时先关闭受影响读写入口，按[安全政策](../../../SECURITY.md)私密处理。
- **常规回退**依次停止自动调查、归并和正式写入，冻结或排空任务，再撤副本路由和接收凭据。保留水位、告警历史、人工决定与待核验记录。写入新等级或镜像后不得直接回退到只识别三级的旧二进制。快照恢复前核对切点后的本地变更和数据损失范围。
