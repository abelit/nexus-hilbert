# AIOps 告警中心 M5 现场扩量、压测与回滚演练

本清单用于 M5 现场扩量前的受控预演。任何生产操作（暂停来源写入、提升 shadow→active、开启 active 写入、调整 Alertmanager/Morse 路由、执行负载或故障演练）都必须取得**明确、具名、限定范围的授权**；未取得授权时保持 `shadow`、`ACTIVE_WRITES=false`、`CASES_ENABLED=false`、`CASE_AI_ENABLED=false`。禁止使用生产表单 test-send 或向生产通知渠道制造压测消息。

## 1. 已完成的本机隔离预演

- 测试：`TestM2PromotionLocalRehearsalVolumeAndIdempotentRollback`
- 证据：`docs/superpowers/evidence/m5/local-rehearsal-2026-12-31.json`
- 内容：180 个来源 head（120 个活动 firing、60 个仅水位）、隔离 SQLite、单次提升、二次幂等跳过、回滚预演（shadow 与 active 行保留且无重复）。
- 结果：通过；本地耗时约 82ms；未产生任何通知/投递记录。
- 限制：不等于生产 MySQL 负载、HA、备份恢复或真实 Alertmanager/Morse 链路验证。

## 2. 生产预演前置条件（全部满足才可开始）

1. 明确授权单：环境/集群、时间窗口、允许的域（仅 `default`）、允许暂停的来源、最大速率与消息量、演练负责人、回滚负责人、业务/值班确认人。
2. 前置门禁状态：M0/M1 active 前置项、G-09 租户/ACL、G-14 业务责任人与阈值、G-16 备份恢复、G-18 安全整改、G-19 静默/抑制/恢复演练、G-20 UI/业务验收均已由具名责任人复核；不得用本清单替代签核。
3. 版本与回滚：记录 Manager/Web/Alertmanager/Morse 当前镜像 digest 与配置快照（不读取 Secret 值）；确认可回退镜像与配置；确认备份完成且 `gzip -t` 通过。
4. 观察能力：Manager `/healthz`、`/readyz`、`/metrics`、接收控制信号、`alert_tasks` 积压、Hilbert 与 Morse 发送/工单计数可读取。
5. 原链路隔离：Morse 存储/发送/宜搭保持独立；准备移除 Hilbert shadow 路由/停用入口的步骤，先保原链路。

## 3. 受控扩量步骤（需授权后执行）

1. **基线冻结**：暂停授权范围内的来源写入，记录切换时间、各来源水位和活动轮次；短时返回 503 可接受。
2. **提升演练**：管理员调用 `POST /api/v1/alerts/ingest/promote-shadow`（`{"domain_id":"default"}`），核对 `heads_scanned`、`active_rounds`、`watermarks_only`、`incidents`、`skipped`；重复调用应为幂等跳过。不得补发历史通知或工作流。
3. **切换 active 写入**：按 Runbook 仅对已授权副本设置 `MODE=active`、`ACTIVE_WRITES=true` 并滚动重启；逐副本确认就绪。
4. **扩量节奏**：以一个非关键试点范围开始，记录每组规则/来源、速率、峰值项数、任务积压、DB 连接与延迟；确认无重复实例、无重复通知/工单后再进入下一批。任何异常立即停止扩量。
5. **自动调查/案例门禁**：只有取得单独授权且对应 M3/M4 门禁通过后才开启 `CASES_ENABLED` / `CASE_AI_ENABLED` / 调查策略；扩量演练本身不得顺带开启。

## 4. 压测与故障注入（优先隔离环境，生产需单独授权）

- 使用离线回放或隔离环境发送合成 Alertmanager v4 载荷，覆盖 firing/repeat/resolved、乱序、重复、跨集群、静默/抑制和来源恢复；生产只允许在明确授权和限速下做小规模影子回放，禁止 test-send、生产通知渠道压测。
- 观测重点：接收 429/503 比例、处理时延、`alert_tasks` pending/running 与租约过期、DB 连接池、事件/实例重复计数、通知与工单增量（应为 0 的镜像阶段必须为 0）。
- 故障注入：连接中断、Manager 重启、Worker 租约过期、数据库短时不可用；恢复后核对水位、缺口和幂等，不补造历史。

## 5. 回滚演练

1. 停止新增范围/暂停来源写入，记录切换点。
2. 先将 `MODE` 降回 `shadow`、`ACTIVE_WRITES=false` 并滚动重启；必要时移除 Alertmanager 新增 receiver/route，复核原命中集。
3. 保留 `active` 隔离表、水位和审计供对账，不批量删除正式实例。
4. 核对 Morse 存储/发送/宜搭、Hilbert 通知与工单均无重复或遗漏；记录差异与未解决项。
5. 如需回退镜像，先确认旧版本兼容当前 schema；否则按备份恢复流程执行并记录数据丢失窗口与负责人。

## 6. 现场签核记录（待授权责任人填写，不得预勾选）

| 项目 | 结果/证据 | 负责人 | 时间 | 状态 |
| --- | --- | --- | --- | --- |
| 授权单与范围 |  |  |  | 待填 |
| 前置门禁复核 |  |  |  | 待填 |
| shadow→active 提升对账 |  |  |  | 待填 |
| active 小流量扩量观察 |  |  |  | 待填 |
| 隔离压测/故障注入 |  |  |  | 待填 |
| 回滚演练 |  |  |  | 待填 |
| 原 Morse 链路无重复/遗漏 |  |  |  | 待填 |
| 最终投产签核 |  |  |  | 待填 |

在签核完成前，生产状态保持 shadow，不执行生产压测或 active 扩量。
