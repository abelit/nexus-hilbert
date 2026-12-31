# AIOps 告警中心运行手册（M5 交接）

本手册用于 AIOps 告警中心试点范围的日常值守、故障处置和回滚。默认仍为 `shadow` 模式；任何 `active`、案例聚合或 AI 调查放量都必须先完成对应门禁和值班负责人确认。排查时不得打印 Secret、token、Mongo URI、Bearer 凭据或含 PII 的原始告警/消息正文。

## 1. 快速检查

1. 检查 Manager 健康：`/healthz`、`/readyz`、`/metrics`。
2. 检查接收健康：管理员只读 `GET /api/v1/alerts/control-signals`，确认 `enabled`、`Watchdog` 状态和 `ingest.gaps/quarantine`。
3. 检查指标：
   - `nexus_hilbert_alertmanager_webhook_requests_total`
   - `nexus_hilbert_alertmanager_webhook_auth_failures_total`
   - `nexus_hilbert_alertmanager_webhook_alerts_total`
4. 对照原链路：Morse 存储/发送/宜搭、Alertmanager 原路由和接收器必须保持独立；Hilbert 镜像不负责发送。

## 2. 投递缺口或控制心跳异常

- 现象：`control-signals` 出现 `stale`/`never_seen`，或 Alertmanager 日志出现非 2xx。
- 处置：
  1. 核对 Alertmanager 是否仍在向原 Morse、Watchdog、InfoInhibitor 路由投递；先保证原链路不退化。
  2. 检查 Manager 入口是否启用、当前 token 是否匹配、是否触发限流/并发保护。
  3. 检查网络、TLS CA、接收端时间与时钟偏差；不要通过读取 Secret 明文排障。
  4. 若为 Hilbert 接收故障，按顺序先移除新增 shadow 路由/接收器，再停用入口（先停用入口会导致上游持续重试）。
  5. 记录中断区间和缺口，确认恢复后重放不会产生额外实例、通知、工单或工作流。

## 3. 重复发送或重复建单

- 先确认消息来源：Morse 是原发送方；Hilbert 镜像按设计不得调用通知、建单或原生工作流。
- 检查是否误启用镜像自动动作或重复路由；只保留一个状态权威。
- 检查同一事件是否被多次投递：核对 `alert_episodes`、`alert_signal_heads`、`alert_tasks` 和 `alert_events` 的重复计数。
- 不得通过批量删除正式实例来掩盖问题；先暂停来源写入并保留现场，再按审计记录对账。

## 4. 权限冲突或越权可见

- 立即停止相关来源提升或案例查看入口，保留日志。
- 核对共享可见域仅限已确认的单一 `default` 域；未确认前不得将新来源提升到共享实例表。
- 核对 CMDB 读取/影响面权限，禁止把后台解析结果直接展示给低权限用户。
- 案例接口按角色执行：`viewer` 仅可查询；认领、调级、优先级证据判定、观察、待关闭、结案、复盘和报告需要非只读用户；合并、拆分及其预览仅管理员。出现越权写请求时先核对 JWT 角色与审计记录，不通过放宽接口绕过。
- 撤回或撤销权限后，清理相关缓存，并复核列表、详情、导出、搜索、报告证据接口和 AI 工具。

## 5. 错误归并或人工拆分

- 在故障事件详情暂停自动归并/自动调查，记录当前策略版本和错误的成员集合。
- 保留原案例和历史链接，不做硬删除；拆分后保留被排除关系，防止重投再次自动归并。
- 核对锚点、分区、故障族和资源匹配证据；缺少强证据时独立建案，不按名称或 IP 猜测。
- 人工纠正、调级和结案必须记录原因、操作者和版本；不重发 Morse 消息、不改写宜搭优先级、不触发已执行工作流。
- 写操作重试必须复用相同 `Idempotency-Key`，不要为同一键更换请求内容；`409` 先区分版本冲突、同键异内容还是原请求仍在处理，再刷新详情或重试。成功响应按 30 天保留用于重放，非 2xx 不占用键；排障只查键哈希和状态，不输出响应正文中的敏感内容。
- 优先级判定使用结构化业务证据：缺失、冲突或过期证据不得作为降级依据；自动降级需要有效低风险证据连续稳定 5 分钟，P0/P1 还需显式确认；人工提高的优先级在有效期内作为下限，默认 4 小时到期重算；低于最近已存证据的调级必须先复核冲突并记录依据。

## 6. 积压与资源压力

- 查看 `alert_tasks` 的 pending/running 数量、租约过期和失败原因；确认 worker 未停。
- 检查接收端 inflight/限流指标和数据库连接预算；不要按 Pod 数量直接放大连接数。
- 处理积压时优先保障控制信号和恢复流量；禁止生产表单 test-send 或压测。
- 若 Hilbert 过载，先移除副本路由/停用入口，不影响原 Morse 链路。

## 7. 调查策略切换与模型异常

- `NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY` 默认 `legacy`：保留原生逐条自动调查和启动补查。`observe` 同时暂停原生自动调查和案例自动报告；`case` 关闭逐条自动入口和补查，只允许 P0～P3 达到等待窗口且仍有活动成员时自动生成案例报告，P4 仅手动。
- 可用 `NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES` 按故障族覆盖，例如 `disk=case,network=observe`；案例创建时固定其策略，之后配置变化不回写既有案例。
- 切换策略需重启 Manager；切换前确认 M3 门禁、模型可用、每日预算和并发上限。回滚时切回 `legacy` 并重启，已生成报告和历史水位保留，不补跑历史。
- 自动报告每案每小时最多 2 次且同一分析版本只允许一个自动报告；自愈、降为 P4、拆并或版本变化时待执行任务会被取消或标为历史。
- 原生调查与案例 AI 调查共享 `NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT`（默认 5）跨副本并发配额；出现 `shared_concurrency_limit` 时等待在途任务释放或排查租约/崩溃任务，出现 `shared_concurrency_unavailable` 时先检查数据库可用性，不要绕过预算或放大本地并发。

- 模型不可用、超时、预算耗尽或证据缺失时保留规则结果和人工处置，不伪造根因。
- 检查证据权限、观测时间、空结果语义和会话引用；将“查询失败”与“没有数据”分开处理。
- 案例报告保存生成时的上下文和权限快照，读取时按当前租户/角色重检；跨租户或无权查看的报告不返回明细。原始证据按需通过报告证据接口读取，要求有证据读取角色并校验会话归属（本人或管理员），响应禁止缓存；复发、合并或拆分后旧报告已标记为历史，不能当作当前结论。
- 报告版本可通过 `GET/POST /api/v1/alert-cases/{id}/feedback` 记录人工复盘结论（`accepted`、`rejected`、`partial`、`unknown` 及理由），写操作需 `Idempotency-Key` 且重新校验案例、报告权限和目标 CI ACL；反馈仅作为人工复盘材料追加保存，不修改报告、案例或告警状态。控制台报告卡片支持查看和提交反馈。
- 关闭自动调查，保留已生成报告；人工确认后再恢复。任何模型输出不得直接改级、建单或执行修复。

## 8. 拓扑传播与恢复验证

- 案例报告冻结传播边来自两套图并分别标注来源：Manager 运行拓扑只使用 CMDB 中显式存在的 `manager/topology_node/<node_id>` 身份映射；不得按名称、IP 或“node_id 等于 ci_id”猜测。遍历只走声明 `propagates_failure=true` 的关系，按关系方向区分上游原因与下游影响，最多 2 跳、100 节点、200 边并去环；`ambiguous_ci_mapping`、`unmapped_neighbor`、`nodes_truncated`、`edges_truncated`、`relation_snapshot_after_window`、`node_ci_resolver_unavailable` 等状态会写入报告上下文，解析失败不阻塞报告。
- CMDB 关系图通过 `POST /api/v1/cmdb/impact` 读取，使用调用者或显式启用的只读服务身份，按 `as_of` 截止到本次发生窗口末尾，只接受 `propagates=true`、有效期覆盖窗口且当前目标 ACL 允许的边；`cmdb_acl_filtered`、`cmdb_edges_truncated`、`cmdb_relation_graph_unavailable` 会显式标记，输出边带 `source=cmdb_relation_graph`、关系方向、置信度和证据时间。CMDB 当前快照没有可证明历史时间的边标为 `snapshot_only`，报告状态降为 `reference_only`。
- 恢复验证策略仅由管理员通过 `GET/PUT /api/v1/alert-cases/recovery-policies` 或控制台“恢复策略”维护；服务键默认匹配案例锚点，也支持匹配已确认服务资源的 canonical key 或以 `*` 作为域内兜底。策略必须至少包含可用性探测、关键交易或关键指标阈值之一，阈值、窗口和策略版本随检查结果保存。非管理员读取策略时不返回 PromQL 查询文本。
- 策略可选配置 Prometheus 查询：`availability_query`（配合 `require_availability_probe`，健康值默认 >= 1，可用 `availability_min_value` 调整）、`error_rate_query`（配合 `max_error_rate`）和 `latency_query`（配合 `max_latency_ms`）。后台采集 worker 仅对带启用的查询策略的 `observing` 案例进行即时查询并追加 `source=prometheus_probe` 检查；同一检查类型/策略版本 25 秒内去重，结果有效期最长 5 分钟。查询返回空结果、多序列或查询失败均记录为 `unknown`，不会当作健康；记录只保存通用原因码和数值，不保存原始查询错误正文或查询文本。
- 外部探测/关键交易/指标采集器也可通过 `POST /api/v1/alert-cases/{id}/recovery-checks` 追加结果，写操作需 `Idempotency-Key`（控制台自动生成）；`GET` 同路径可查看历史，控制台案例详情也支持查看并记录人工验证。结果不会直接改变案例状态，必须由后台 worker 按策略评估。非 Prometheus 场景可使用标准采集器 [alert-recovery-collector.md](../install/alert-recovery-collector.md)（`cmd/nexus-hilbert-alert-collector`）从拨测/关键交易脚本读取 NDJSON，校验后以幂等键提交，支持 dry-run、有界重试和 token 文件。
- 观察期间任一必需检查失败会立即把案例退回 `open`/`acknowledged`（保留责任人、递增分析版本、旧报告标历史）；观察窗口到期且全部必需检查为通过、证据未过期时自动转 `pending_close`。无策略、缺少必需检查、结果为 `unknown` 或证据过期时保持 `observing`，需人工补充验证或继续观察，不得手工伪造通过。
- 案例报告列表和报告原始证据读取除报告权限、角色和租户外，还按当前调用者重新校验冻结上下文中的目标 CI 读取权限；目标 CI 任一不可读时列表隐藏该报告、原始证据返回 403，不依赖生成报告时的后台读取结果。

## 9. M2.5 影子提升

1. 确认已获得本批 shadow→active 的单独授权，所有 Manager 副本已升级；先暂停来源写入并记录切换点，允许短时返回 503。
2. 管理员调用 `POST /api/v1/alerts/ingest/promote-shadow`，请求体使用 `{"domain_id":"default"}`。入口仅允许管理员和 `default` 域，重复执行对已提升水位幂等跳过。
3. 核对提升结果（`heads_scanned`、`active_rounds`、`watermarks_only`、`incidents`、`skipped`），确认只带入了已核实活动轮次与水位；正式实例的时间线带 `episode_id`，并创建 `mirror_resolve` 任务。
4. 再切换 `MODE=active` 和 `ACTIVE_WRITES=true` 并重启 Manager；观察窗口内核对无重复通知/建单/工作流。回滚时先降回 shadow/ACTIVE_WRITES=false，保留 active 隔离数据并记录差异。
5. 生产扩量、压测、故障注入与回滚演练的授权、前置条件、步骤和签核表见 [M5 现场扩量、压测与回滚演练](aiops-alert-m5-rehearsal.md)；本地隔离预演证据见 `docs/superpowers/evidence/m5/local-rehearsal-2026-12-31.json`，不得替代生产签核。

## 10. 回滚与交接

1. 先停止新增来源/扩展范围，记录切换点和当前水位。
2. Alertmanager：移除新增 receiver/route，复核原命中集。
3. 停用 Hilbert 入口需重启 Manager 使环境变量生效；保留隔离表、水位和审计供对账。
4. 不直接回退到只识别三级等级的旧二进制；先停写并保存新等级数据。
5. 每批扩展重新核对 M0 差异、权限、容量、证据和回滚方式；交接时附本次范围、负载、缺口和签核。
