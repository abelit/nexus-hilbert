# M1.5 隔离验收与上线前本地证据报告

- 采集日期（UTC）：2026-12-30
- 数据等级：`code` / `isolation-simulation`（本地隔离测试，不连接生产 DB/Morse/Yida，不读取生产凭据）
- 关联门禁：`M1-isolation`、`G-05` 部分、`G-11` 部分、`G-17` 部分、`G-20` 部分、`G-22` 部分
- 结论：**本地隔离项 1–7 已补齐可复现测试与缺陷修复；现场原链路/真实最终标签/真实 shadow 观察仍需外部授权与具名签核，本报告不能关闭 M0 硬门禁，不改变任何 `[ ]` 状态、`status=blocked` 与 `live_actions_authorized=false`。**

## 本轮代码修复与测试补充

1. **M1 启动补查时间窗上界**：`ListIncidentsWithoutReport` 改为 `[since, until)`，`BackfillUnstartedIncidents` 调用方传入同一 `now`；避免未来时间记录占用 100 条限额。新增测试覆盖未来时间、窗口外、mirror 与原生候选排序。
2. **隔离汇总原子化**：`ApplyBatch` 将 `AppendQuarantine` 与 `RecordIngestGap` 合并到同一事务；注入 gap 写失败时 quarantine 记录回滚，重放只落一次汇总。业务/控制状态机仍保持逐项提交与幂等（见原流测试）。
3. **Manager 迁移加锁**：`cmd/nexus-hilbert/bootstrap_storage.go` 改用 `dbx.RunMigrationsLocked`（60s），与 CMDB 一致，降低多副本启动迁移竞争风险。
4. **MySQL 竞争与租约测试**：新增 `internal/manager/data/alert/store/ingest_mysql_test.go`（仅在设置 `NEXUS_HILBERT_TEST_MYSQL_DSN` 时运行）覆盖：
   - 4 个独立连接/use case 并发提交同一 signal：1 head、1 episode、1 task，聚合 created=1、duplicate=3；
   - 两副本并发 `TaskWorker.RunOnce` 仅一次领取并完成；旧租约过期后 generation+1 接管，旧 owner `FinishTask` 返回 `ErrConflict`；
   - MySQL 重复 `Migrate` 幂等及五张影子表唯一键。
5. **SQLite 旧库文件迁移与重启测试**：`shadow_migration_test.go` 新增文件型旧库（仅旧核心表 + 数据）升级两次/关闭重开/再迁移，旧行保留、五张影子表与五个唯一键生效；`ingest_restart_test.go` 新增关闭重开数据库后的未到期租约拒绝回收、到期 generation+1 接管与旧 worker 完成冲突。
6. **Worker 专项测试**：新增 `internal/manager/biz/alert/ingest/worker_test.go`，覆盖队列排空、disabled binding 不领取、未知任务重试退避与耗尽失败、完成时租约丢失非致命、领取错误返回；`RunOnce` 也检查 `Enabled()`。
7. **真实 Webhook 全栈契约测试**：新增 `internal/manager/server/alert/webhook_integration_test.go`，实际挂载公开路由 `/api/v1/alerts/webhook/alertmanager`，串联 handler → service → ingest usecase → SQLite store：
   - 无当前 token（含仅 previous token）→ `404`；错误 Bearer 在 Content-Type 前 `401`；非 JSON `415`；非法信封 `400`；
   - 混合批（业务 + Watchdog 控制 + 缺 severity 隔离 + truncated）返回逐项计数且 200；
   - 仅五张影子表新增行，`alert_incidents` / `alert_events` / `notification_deliveries` / `alert_silences` / `investigation_reports` / `alert_rules` / `alert_channels` / `flows` / `flow_runs` 保持 0 行；
   - `webhook_test.go` 补充恰好 500 项、恰好 1 MiB 接受与 1 MiB+1 拒绝边界。
8. **生产遗留来源兼容修复**：MySQL 只读聚合发现生产 `alert_rules`/`alert_incidents` 历史行使用 `source_type=ongrid_builtin`（旧品牌值）；M1 原生来源范围、SourcePolicy、内置规则保护与前端规则编辑器已将该值作为原生/内置别名处理，并新增单元测试，避免升级后旧规则/事件被误判为非原生而隐藏或失去保护。
9. **既有边界测试复核**：lease 过期/释放、控制信号状态机、恢复先到不复活、旧恢复不误关新轮、半批失败重放、HTTP 401/404/415/413/503/200、审计脱敏与既有 source gating/scope/retry/inhibitor/report 测试全部通过。

## 本地执行记录（UTC 2026-12-30）

- 临时 MySQL：本机 Docker `mysql:8.0.46`，仅本机 `127.0.0.1:13307`，空密码一次性容器，测试后已删除；未使用生产数据库凭据，未访问生产 DB。本地 `TEST_MYSQL_DSN` 仅指向该临时容器（不写入仓库）。
- 命令与结果：
  - `TEST_MYSQL_DSN=... go test -race ./internal/manager/data/alert/store -run 'TestIngestMySQL|TestMySQLShadow|TestAlertFieldLimits' -count=1` → PASS（含 SQLite/MySQL 方言字段与上限、MySQL 竞争/租约/迁移）
  - `go test -race ./internal/manager/biz/alert/... ./internal/manager/server/alert ./internal/manager/service/alert ./internal/manager/data/alert/store ./internal/manager/biz/aiops/tools ./internal/manager/biz/aiops/investigator ./internal/manager/data/report/store ./cmd/nexus-hilbert` → PASS
  - `TEST_MYSQL_DSN=... go test ./internal/pkg/dbx -run 'TestRunMigrationsLocked_MySQL|TestRunMigrationsLocked_Serializes|TestRunMigrationsLocked_TimesOut' -count=1` → PASS
  - `go test ./tools/aiops-route-compare ./internal/manager/server/alert ./...`（无 MySQL DSN 时 MySQL 用例按设计 skip；全量仅保留既有 `externalmcp` CMDB `PUT /v1/cmdb/ci-types/{ref}/attribute-groups/order` 归类失败）
- 限制：MySQL 并发测试使用本机临时实例，不等于生产 HA/备份恢复演练；HTTP 全栈使用 SQLite；真实 Hilbert 超时/拒绝/断网/重启与 Alertmanager 0.11/0.35 侧的隔离故障注入（`iso-08`）、真实 Morse Mongo/binding/宜搭对账（`iso-10`）、真实最终标签/静默/抑制/恢复快照（`iso-09`）仍需后续本地容器环境或授权现场执行。

## 仍需外部/具名关闭的验收项

- M0：G-01、G-02、G-03、G-04、G-09、G-10、G-14、G-16 备份/连接上限/保留签核、G-17 digest↔git SHA/发布、G-18 安全整改与轮换演练、G-20 真实样本/QA 签核、G-21 4xx 根因确认。
- M1.5：生产真实最终标签/静默/抑制/恢复离线对比、授权隔离/预发环境原链路对账、线上 shadow 观察、`m1.5-gate-signoff.md` 具名签核。
- 本报告仅归档本地隔离证据，不替代真实 live 证据；`m1.5-evidence-manifest.json` 保持 `status=blocked`、`live_actions_authorized=false`。
