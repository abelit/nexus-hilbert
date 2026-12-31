# AIOps M1.5 evidence workspace

本目录用于归档 M1.5 上线前证据与签核；**当前状态为准备中/阻塞，未授权任何线上变更，也不代表 M0 或 M1.5 通过**。

- 准备与门禁说明：[2026-12-30-aiops-m1.5-shadow-rollout-prep.md](../../specs/2026-12-30-aiops-m1.5-shadow-rollout-prep.md)
- 逐项签核表：[m1.5-gate-signoff.md](m1.5-gate-signoff.md)
- 机器可读清单：[m1.5-evidence-manifest.json](m1.5-evidence-manifest.json)
- 现有离线合成报告：`offline-route-compare-replay.json`、`offline-route-compare-grid.json`、`offline-route-scenario-m0.json`（输入 `offline-scenario-synthetic.json`）。
- 2026-12-30 新增只读/本地证据：`g-readonly-k8s-snapshot.json`、`g-08-route-current-sanitized.yaml`、`g-08-route-current-compare.json`、`g-08-current-active-route-labels.jsonl`、`g-08-current-active-compare.json`、`g-mysql-readonly-snapshot.json`、`g-morse-readonly-snapshot.json`、`g-mongo-readonly-snapshot.json`（2026-12-30T03:33:45Z 扩展只读 Mongo 审计：结构/真实样本/标签分布/200 重算，无原始文档/PII/凭据）、`g-mongo-readonly-unreachable-2026-12-30T023420Z.json`（此前 TCP 超时记录）、`g-mongo-readonly-snapshot-2026-12-30T024707Z.json`（02:47:07Z 历史成功快照）、`g-02-morse-bindings-status.json`（03:15:08Z 经授权的 live `/bindings/status` 脱敏状态：`source=synced`、rev11/v6、parity=true，无凭据/PII）、`g-04-normal-state-baseline-24-72h.json`（恢复后 8 样本，受影子上线 rollout 扰动已污染）、`g-04-normal-state-baseline-post-shadow-24-72h.json`（05:12Z 起新基线 7 样本至 2026-12-31T06:07Z，约 24.93h，窗口已满足，失败增量 0，`status=collecting`，未关闭 G-04）、`g-m15-shadow-reconciliation-2026-12-30.json`（05:44Z 影子对账快照）、`g-08-post-shadow-route-diff-2026-12-30.json`（影子上线后原路由形状 exact match 对比）、`g-19-alertmanager-groups-status.json`（03:26:01Z AM 组/active/静默脱敏快照）、`g-05-g-06-prometheus-facts.json`（03:26:57Z Prom 规则健康/标签覆盖/重复来源）、`g-21-manager-http-routes.json`（03:27:30Z manager 路由状态矩阵）、`g-16-g-18-cluster-metadata.json`（03:27:59Z 存储/RBAC/安全上下文/调度元数据）、`g-m15-shadow-activation-2026-12-30.json`（05:12Z 经用户授权的线上影子接收激活与验证记录）、`g-17-image-manifest.json`（03:44:14Z 镜像 tag/digest 清单）、`g-22-engineering-checks.json`（03:44:22Z 本地工程检查）、`m15-isolation-acceptance-report.md`、`m0-gate-evidence-status-2026-12-30.md`；`g-mysql-readonly-snapshot.json` 为 03:41:00Z 更新的经用户授权只读 MySQL 聚合（新增 IAM token/audit_logs 聚合/incident 生命周期/binlog 变量，无 PII/config_json/definition_json 原文）。门禁状态见 [m1.5-gate-signoff.md](m1.5-gate-signoff.md)：shadow-only 例外/决定已记录，G-04/G-20/ENG 仍 pending。

## 归档规则

1. 每份证据写明采集 UTC 时间、采集人/授权来源、对应 G-ID、数据等级（`live-readonly`/`synthetic-offline`/`code`/`signed`）、脱敏校验与 sha256；更新 manifest。
2. 禁止放入 Secret 值、token、DSN/密码、Morse 原始字段、个人 PII 或完整未脱敏告警载荷；原始含敏感信息快照只留受限环境，并在交付前清理本地临时文件。
3. 不得用合成样本替代 `live-readonly` 证据；不得用 `test-send` 或生产压测制造证据；不得在签核前启用 token、添加 Alertmanager receiver/路由或接入生产数据。
4. 签核必须填写真实姓名与备份人，不接受仅填角色名；结论改变后同步本目录与计划状态，未验收项保持 `[ ]`。
