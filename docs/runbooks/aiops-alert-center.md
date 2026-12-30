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
- 撤回或撤销权限后，清理相关缓存，并复核列表、详情、导出、搜索和 AI 工具。

## 5. 错误归并或人工拆分

- 在故障事件详情暂停自动归并/自动调查，记录当前策略版本和错误的成员集合。
- 保留原案例和历史链接，不做硬删除；拆分后保留被排除关系，防止重投再次自动归并。
- 核对锚点、分区、故障族和资源匹配证据；缺少强证据时独立建案，不按名称或 IP 猜测。
- 人工纠正、调级和结案必须记录原因、操作者和版本；不重发 Morse 消息、不改写宜搭优先级、不触发已执行工作流。

## 6. 积压与资源压力

- 查看 `alert_tasks` 的 pending/running 数量、租约过期和失败原因；确认 worker 未停。
- 检查接收端 inflight/限流指标和数据库连接预算；不要按 Pod 数量直接放大连接数。
- 处理积压时优先保障控制信号和恢复流量；禁止生产表单 test-send 或压测。
- 若 Hilbert 过载，先移除副本路由/停用入口，不影响原 Morse 链路。

## 7. 模型和调查异常

- 模型不可用、超时、预算耗尽或证据缺失时保留规则结果和人工处置，不伪造根因。
- 检查证据权限、观测时间、空结果语义和会话引用；将“查询失败”与“没有数据”分开处理。
- 关闭自动调查，保留已生成报告；人工确认后再恢复。任何模型输出不得直接改级、建单或执行修复。

## 8. 回滚与交接

1. 先停止新增来源/扩展范围，记录切换点和当前水位。
2. Alertmanager：移除新增 receiver/route，复核原命中集。
3. 停用 Hilbert 入口需重启 Manager 使环境变量生效；保留隔离表、水位和审计供对账。
4. 不直接回退到只识别三级等级的旧二进制；先停写并保存新等级数据。
5. 每批扩展重新核对 M0 差异、权限、容量、证据和回滚方式；交接时附本次范围、负载、缺口和签核。
