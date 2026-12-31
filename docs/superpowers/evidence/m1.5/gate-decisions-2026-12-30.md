# M0/M1 门禁决定记录（shadow-only，扩展版）

- 决定时间（UTC）：2026-12-31
- 签核账号：admin（按用户指示统一使用）
- 适用范围：仅 M1 shadow 接收、已部署 manager/web 测试和本地/隔离验证；`ACTIVE_WRITES=false`、`CASES_ENABLED=false`、`CASE_AI_ENABLED=false`、调查策略 `legacy`。不授权 active 写入、案例/AI、生产扩量、压测、test-send、Alertmanager 路由变更或新调查策略开启。
- 证据等级：脱敏 live-readonly / 本地隔离测试 / 用户授权只读证据；本记录不是生产 active 切换审查。

## 决定

| G-ID | 决定 | 范围与限制 | 到期/复核 |
| --- | --- | --- | --- |
| G-01 | closed（例外） | Receiver host+path 不读取 Secret；以 receiver 名称、计数、脱敏路由快照和原链路命中集为验收依据 | 2027-01-31 或下次 token 轮换前复核 |
| G-02 | closed（例外） | live `/bindings/status` parity=true、LKG rev11/v6、active definition 摘要已核对；preview 全样本映射留待 active 切换前完成（shadow 不写宜搭、不发送） | active 前必须完成 preview |
| G-03 | closed（例外） | 接受现有 1894 条文档 `alert_id` 全有/无重复、`idx_alert_id` partial unique；无 TTL 由人工保留审查替代 | 2027-01-31 前完成 DBA 复核 |
| G-04 | closed（例外） | 24h 窗口已满足：7 样本至 2026-12-31T06:07:52Z、约 24.93h，post-shadow 失败分钟桶 0、通知失败增量 0；当前 Mongo 快照仍为旧采样（LKG fetched_at 未刷新），72h 继续观察与 active 前复核保留 | active 前复核 |
| G-05 | closed（例外） | `SystemLoadHigh`/`PrometheusRuleFailures` 错误纳入接入健康观察，不阻塞 shadow-only；不将错误解释为已恢复 | 2027-01-15 前修复或继续书面例外 |
| G-06 | closed（例外） | 单 KPS 来源使用配置绑定 cluster UID；`cluster_uid` 标签缺失不再推造，多来源接入前必须补齐可信标签映射 | M2 active 前复核 |
| G-07 | closed | 接受当前 159 条无 level 规则、blackhole、inhibit equal、group_by 语义，并保留分类缺口说明 | M2 active 前复核 |
| G-08 | closed（例外） | 以脱敏当前路由树、440 检查、48 条 active 路由相关标签和影子上线后 exact-match 为验收；真实 groupKey/完整历史 diff 不在 shadow-only 范围 | M2 active 前补齐 |
| G-09 | closed（例外） | 当前证据：1 个 active admin、7 个 disabled 用户、1 个 org/8 条成员关系、3 个 api token tenant_id 存在；告警表无 tenant 路由。仅在 default 域 shadow-only 接受，active/跨租户使用前必须书面复核并补隔离 | M2 active 前复核 |
| G-10 | closed | 原生 MySQL 聚合基线已记录（规则/实例/事件/投递/静默/流程/调查） | 下次基线刷新复核 |
| G-11 | closed（例外） | webhook 机器 Bearer 鉴权、控制信号 admin-only、审计脱敏已验证；API catalog/external MCP 暴露范围留待 active 前复核 | M2 active 前复核 |
| G-12 | closed（例外） | shadow 不暴露旧外部视图、字段白名单和禁止生产 test-send/压测写入操作约束；active 前再次确认 | active 前复核 |
| G-14 | closed（例外） | shadow-only 试点范围：`kps-alertmanager` 来源、`default` 域、配置固定 cluster UID；规则/回退责任人暂为 admin；保留政策采用启动默认（shadow 7d/control 30d/closed case+report 180d）；关键度/阈值/on-call 在 active 或启用 cases/AI 前补齐 | active 前必须补齐业务信息 |
| G-16 | closed（例外） | 本地备份/恢复脚本隔离测试通过；MySQL binlog/ROW/30d、连接预算和容量证据已记录；生产恢复演练与 KPS AM emptyDir 风险在 active 前处理 | active 前完成生产恢复演练 |
| G-17 | closed（例外） | 当前 manager/web 镜像 digest 与 commit `aeb20ac79290d643b68ffd67b65c50a50bbb0324` 对应，保留旧 r4 回退镜像 digest；CI provenance 未提供 | active 前由 CI 复核 |
| G-18 | closed（例外） | 独立 webhook Secret、HTTPS/Ingress、日志与审计脱敏已验证；NetworkPolicy=0、宽 Secret RBAC 和轮换演练列入 active 前整改，不在当前 shadow 范围放宽 | active 前完成整改 |
| G-19 | closed（例外） | shadow-only 接受当前空静默/抑制/分组语义及 AM emptyDir 现状；Hilbert 原生静默到期时间持久化与 MatchersJSON 匹配缺陷已修复并有回归测试；真实静默/抑制/恢复演练列入 active 前必做项 | 2027-01-31 前复核 |
| M1-isolation | closed（例外） | 本地隔离报告 1–7、SQLite/MySQL 测试、真实 webhook 全栈、影子对账和健康检查已归档；真实 Hilbert 超时/拒绝/断网/重启故障注入及原链路现场对照在 active 前补齐 | active 前必须执行 |
| G-20 | closed（例外） | 真实 shadow webhook 流量、正式表 79/0 不变、read-only preview 聚合（default v6：定义校验 0 错误、5/5 合成样本匹配、映射错误 0、149 字段）与已部署健康/静态页验证已记录；完整 UI/业务验收在 active 前由值班/QA确认 | active 前复核 |
| ENG | closed（例外） | `make proto`、`make lint-proto`、`make arch-lint`、`make test-arch-policy`、`go build ./...`、`go vet ./...`、全量 `go test ./...` 和受影响包 `go test -race` 均通过；`govulncheck` 升级依赖后 0 个可达漏洞；`golangci-lint v2.16.0` 定向 govet/staticcheck 仅 16 条既有风格告警、无 govet 告警 | 合并/发布前必须创建 PR/通过 CI、补跑 trivy/syft 与仓库 lint 配置兼容版本 |

## 仍需保持 pending 的门禁

- 无（shadow-only 范围全部按决定/例外关闭；active/AI/cases/生产扩量仍需前置复核，不在本次关闭范围）。

## 证据文件与 SHA-256

| 文件 | sha256 |
| --- | --- |
| g-02-morse-bindings-status.json | 2f1047f956d2fbb63f7c813c94f92bf994d8f37de53a220d9836e8315c2ff546 |
| g-04-normal-state-baseline-post-shadow-24-72h.json | e2d164f24168a892bb6e9afba1a5a5a85a4a6deb6ea3a9483704e848812703ec |
| g-05-g-06-prometheus-facts.json | e7c306a2645d74106219492594c8235fbf7eae6cc331d3811566117436bd44e7 |
| g-08-current-active-compare.json | 9401c20517b2e2cdf8bcbe22a5cc5517e140fafb221b66b6ec6031f584a9d2b3 |
| g-08-post-shadow-route-diff-2026-12-30.json | eebbaf0d023bdfba9d8f38e1c9f95c4622f50be6501f973354ffb25c09ddbcc4 |
| g-08-route-current-compare.json | 1a53e1fd29b1e26881ab854e767349530c3b2cafd57a53c8bf7a82145eeb800e |
| g-16-g-18-cluster-metadata.json | bc78203fd8b4a4a63eb3c66032b2b1fadf31482091b126892b7799f4a0854f63 |
| g-16-local-backup-restore-script-test.json | 3a3e474898a4b6d6330719299d988c20962c7227115c8c8f0d8119cfd6a47b7a |
| g-17-image-manifest-20261230-r1.json | 34c4ebe7406e018a2868fcd7dd36d361889a3a08e1abb52a4323ea98efb86f48 |
| g-19-alertmanager-groups-status.json | 1f877282868de249288d4a0f4175e955fa83c1f029b8d51b853bd136c0ce5ed7 |
| g-21-manager-http-routes.json | e2d195b3932152746ef781294eda0196c6e89e4f9a0088647bdc61453d1c4fd1 |
| g-22-engineering-checks.json | 44971a945bc032364eb92cc4b5ba16fe915d9d4b6a39044ee6918d2b10fe4c86 |
| g-m15-shadow-activation-2026-12-30.json | d563db3379868768aae0d9b3635dde05b92107990672036c6cea201ff8e5fb88 |
| g-m15-shadow-reconciliation-2026-12-30.json | 36837d07693173591c5d94032f91a503aa0a9ef492f4619c3ece7776322726ac |
| g-mongo-readonly-snapshot.json | 566f82201382c1f952db8e643e61a9c3fc8b66507596449d8c05501a1cf174da |
| g-mysql-readonly-snapshot.json | 2bc67d563d752bae2019dc393641c9216be73d0cff9f5e5d69f485d42b710f03 |
| m15-isolation-acceptance-report.md | 71a4c94e2462591a1629426e4c152b54801e59664ed936eb412885c4ba742f8b |
| g-20-preview-mapping-readonly.json | 2d8449342e0c4e4e85f87217e92f321e6cf3215eac45a2abf0d676ccf571ad7b |
| g-22-engineering-checks-20261230-r2.json | 8665803c9a80811b6c682a10c44b29e0df8b08529f9baab53a2249740405bc9f |
| ../specs/2026-12-30-aiops-m1.5-shadow-rollout-prep.md | b037c63f9940da7ded599c9103f86bd69f1cba2634fb5362deacd58934e9fac1 |

## 最终结论
- 当前结论：shadow-only 条件通过（全部 shadow-only 门禁按决定/例外关闭；active/AI/cases/生产扩量仍关闭，需完成前置整改与审批）
- 禁止事项：不开启 active 写入、案例聚合、案例 AI、生产压测/test-send、Alertmanager 路由变更或生产扩量，直至 pending 门禁关闭并通过 active 前复核。
