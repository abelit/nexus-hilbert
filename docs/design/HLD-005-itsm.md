# HLD-005 Nexus Hilbert 工单系统与 AIOps 集成方案

**草稿 · 2026-12-29 · Codex**　基线 `52c6967d`，另核对了 `feat/aiops-m1-compat-shadow` 工作区中的告警中心设计与影子接入改动。下文的 ITSM 服务、接口和联动均为拟建能力。

**建议把工单作为独立服务，通知只负责送达，自动化只负责执行。** 用户在一个工作台处理本地 ITSM、查阅外部工单，并能从资源、告警和 AI 对话进入同一张单。先交付事件单和服务请求的完整人工流程，再开放外部协作及自动化。无需等待告警中心完成，也无需迁移现在的宜搭工单。

| 阅读目的 | 入口 |
| --- | --- |
| 评审独立部署、外部写入和审批边界 | [ADR-043 关键决策与备选](ADR-043-itsm-ownership.md) |
| 核对五类流程、工作台、服务承诺和验收 | [PRD-014 产品与场景](../requirements/PRD-014-itsm.md) |
| 设计数据、权限、节点、API、回调和 Agent | [RFC-015 实施协议](../rfc/RFC-015-itsm.md) |
| 交给 AI 分批实施 | [任务顺序、测试与可复制指令](../superpowers/plans/2026-12-29-itsm.md) · [服务请求流程与回放样例](../superpowers/specs/2026-12-29-itsm-request.json) |

## 1. 先分清已有的四条链路

| 仓库现状 | 对方案的影响 |
| --- | --- |
| [事件中心](../../web/src/pages/tickets/TicketsPanel.tsx) → [前端 API](../../web/src/api/federation.ts) → [联邦 Handler](../../internal/manager/server/federation/http_center.go) → [联邦用例](../../internal/manager/biz/federation/usecase_center.go)。`itsm_ticket` 读取上游表单，包含“我的”、统计和 [CI 查询](../../internal/manager/server/federation/http_ci.go) | 保留 `/tickets` 和 `/api/v1/federation/tickets*`。原始记录按需查，原有“我的”筛选不能用于授予本地工单权限。[ADR-038](../adr/ADR-038-external-observability-sources.md) |
| [告警表单映射](../install/federation-sources.md)由 Hilbert 发布版本，Morse 拉取并负责宜搭流程。[测试发送](../../internal/manager/biz/alertbinding/test_send.go)会经 [转发器](../../internal/manager/biz/alertbinding/hilbert_forwarder.go)发出真实请求 | 不改已有绑定、接收器或恢复动作。新系统离线预览和回放永远不能复用测试发送 |
| [通知路由](../../internal/manager/biz/alert/router.go) → [告警用例](../../internal/manager/biz/alert/usecase.go) → [共享发送器](../../internal/pkg/notify/notify.go)。[Flow](../../internal/manager/service/flow/runners.go)和 [Agent](../../internal/manager/service/aiops/notification_adapters.go)已经复用渠道 | 沿用渠道管理与发送器。工单的责任组、升级对象、订阅和时限独立确定 |
| [Flow 执行引擎](../../internal/manager/biz/flow/engine.go)采用 DAG、首个到达分支触发下游、每节点执行一次。[Agent 审批代理](../../internal/manager/service/aiops/human_approval.go)的执行回调保存在内存中 | 工单必须持久化每轮任务、表决、时钟及等待条件。把已发布的自动化作为可选节点，审批等待不占用 Flow 或聊天进程 |

工作区的 HLD-004、PRD-013、RFC-014 描述了告警发生轮次（episode）和故障事件（case）的目标模型。当前仅可依赖已落地且能验证的接口。**告警实例、故障事件、ITSM 事件单、外部工单分别编号。** 代码用 `ticket_id` 和 `kind=incident` 表达事件单，保留 `incident_id` 表示原生告警实例。服务中断可以由用户直接报告，无需先构造告警。

## 2. 部署与数据流

```mermaid
flowchart LR
    WEB["控制台 / 自助门户"] -->|"用户 API"| T["ITSM 服务"]
    WEB -->|"现有外部事件中心"| F["Manager 只读联邦"]
    F -->|"按需查询"| UP["外部工单源"]
    AM["Alertmanager"] --> M["Morse"]
    M -->|"既有建单和恢复"| Y["宜搭"]
    AM -.->|"影子副本"| A["Manager 告警 / 故障调查"]
    A -.->|"授权用户确认关联"| T
    G["交互式 Agent"] -->|"受控命令"| T
    T -->|"按调用者权限查询"| C["CMDB / 资源与影响面"]
    T --> DB[("ITSM 数据库")]
    DB -->|"事务内生成的待办"| W["ITSM 后台任务"]
    W -->|"通知请求"| N["Manager 渠道适配或独立发送器"]
    W -->|"限定动作"| X["受控执行器 / Flow / CI-CD"]
    W -->|"显式委托"| P["宜搭 / 钉钉 OA / 飞书服务台与审批"]
    P -->|"回调及查询核对"| T
    X -->|"执行回执与验证证据"| T
```

图中虚线表示影子观察或人工操作。镜像接收函数没有指向建单、通知或执行的调用。Web 入口和 Agent 共用业务用例。工单事务只写自己的数据库，外部请求在提交之后处理。数据库内的待发记录与业务状态同事务写入，消费者处理重复投递，参考 [AWS 事务发件箱模式](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html)。

| 形态 | 必需依赖 | 降级方式 |
| --- | --- | --- |
| 随 Hilbert 安装 | 独立 `nexus-hilbert-itsm` 进程、独立库及账号、Hilbert IAM、原控制台同源路由 | ITSM 停机只影响新入口。Manager、CMDB、原生告警、Morse 和联邦查询继续运行。IAM 停机时不承诺新登录或需要实时复核的动作 |
| 独立安装 | 同一镜像、数据库、独立门户静态资源、组织身份提供方。后台任务可同进程运行 | 无 Manager、CMDB、模型和外部平台时仍可登录、建单、分派、人工审批、计时、查询和审计。依赖缺失的模板不发布，运行中缺依赖的节点等待处理 |
| 多副本 | MySQL、共享附件存储、数据库租约和迁移锁。API 与后台任务可分开扩容 | SQLite 仅供单实例验证。按积压、锁等待和延迟决定是否拆分执行池，首期无额外消息中间件 |

独立部署分两次验收。先验证进程、数据和发布可独立管理，再从空环境验证独立门户与登录。第二次通过前只标注“独立服务，依赖 Hilbert 登录”。

## 3. 通知到底整合到哪一层

**共享渠道配置与投递实现，分开保存工单任务、通知回执和外部流程实例。** 例如工单转派后，处理人立即在待办中看到该单。群机器人被停用时显示“提醒未发送”，时钟继续运行。重启机器人只能补一条仍有意义的提醒，不能重新转派或再建一张宜搭单。

| 业务问题 | 决策方 | 失败后做什么 |
| --- | --- | --- |
| 是否建单、派给哪组、是否已超时 | ITSM 的目录、流程和服务级别策略 | 未匹配责任组进入有人值守的待分派队列。禁止静默丢弃 |
| 哪些人可以看到哪段信息 | ITSM 资源权限和订阅策略 | 无法证明群成员范围时仅发允许公开的提醒及登录链接，必要时仅站内可见 |
| 使用哪个机器人、签名或 Webhook | 集成模式由 Manager 解析明确绑定的渠道 ID。独立模式使用本地发送器 | 渠道停用、映射缺失、超时、业务拒绝分别记录。禁止自动切到默认广播 |
| 点击按钮能否同意或认领 | ITSM 当前任务与身份，受保护工具另由 Manager 审批 | 首期打开登录页后再次确认。GET 和链接预览无副作用。后续原生卡片复用经验证的身份绑定 |
| 创建宜搭流程、发起飞书服务台会话、核对结果 | 各自的连接器与授权规则 | 受理结果不明先查证，不把通知重试当作建单重试 |

不直接复用 [告警投递表和渠道表](../../internal/manager/model/alert/model.go)作为工单队列。[告警重试](../../internal/manager/biz/alert/retry.go)缺少 `IncidentID` 会跳过，告警已解决时也可终止重试。现有渠道没有工单租户字段，[Router](../../internal/pkg/notify/notify.go)停用时可能返回空错误，[Webhook](../../internal/pkg/notify/webhook.go)按 HTTP 状态判断请求结果。新适配器要明确渠道授权和可证明的送达层级。无需改动既有告警发送语义。

## 4. 从故障到改进的例子

以下为设计场景。编号仅作演示。

1. **发现。** 支付服务错误率上升，值班员在故障 F-23 查到三个告警和一份只读调查。若这次工作已由 Morse 在宜搭受理，展示有权限的外部链接。查询超时也不另建同责单。
2. **受理。** 对已明确归本地的范围，值班员确认创建事件单 INC-81，关联 F-23 和两个 CI。服务台接到第二次报障时可把报告关联到主单，分别控制申请人可见内容。值班员认领故障与服务台承诺响应分别计时。
3. **恢复。** 业务探测与客户验证恢复后，处理人填写恢复时间和证据。告警恢复只补充线索，关单不更改故障状态或宜搭流程。复发时保留原响应、恢复及违约记录。
4. **预防。** 两次同类中断关联问题单 PRB-9，记录临时绕行、根因置信度和防复发责任人。AI 提议知识条目，人工复核后发布。事件恢复无需等待根因彻底消除。
5. **变更与发布。** CHG-24 评估受影响服务、冲突窗口和回退计划。发布单 REL-7 绑定该变更和不可变制品，在一个环境灰度验证。超阈值停止扩批，回退也要有明确授权。执行结果由执行方提供，服务恢复由业务证据验证。
6. **沉淀。** CMDB 变更历史记录短工单号，工单引用操作记录。下一次调查按资源和时间拉取有权查看的近期变更，显示相关性与反证，不把时间接近直接解释成根因。

## 5. 采用顺序与试点决策

| 优先顺序 | 首次可用的成果 | 扩大范围的条件 |
| --- | --- | --- |
| A 人工服务台 | 本地事件、服务请求、责任组、基础 SLA、审计、CMDB 双向入口 | 无外部连接可用，重复受理、权限隔离和回退回放通过 |
| B 可配置流程与独立运行 | 版本化目录与节点、人工审批、升级、站内与渠道提醒、独立身份及门户 | 老实例按旧版本运行，断电可恢复，脱离 Manager 完成业务验收 |
| C ITSM 治理 | 问题、已知错误、变更日历、发布计划、证据与报表 | 五类工单可人工走通，生产执行仍关闭 |
| D 外部协作和交互式 AI | 先查与建议，再按连接器、服务、操作分别启用写入 | 单一责任方清单、身份与权限、外部沙箱、重复和未知结果验证通过 |
| E 受控自动化 | 确定性建单规则、受控执行请求和回执 | 依赖的告警轮次或故障接口已落地，审批、幂等、停止和回退演练通过。可长期保持关闭 |

首批建议一个服务、一组处理人、一项只读报表申请、一类人工报障。实施前记录实际服务范围与责任人、工作日历、数据保留与脱敏规则、外部授权、可接受的故障恢复时间和数据丢失窗口。未知项按最小能力运行，排期、SLA 和容量只在试点数据可用后承诺。

## 6. 实践依据

- 服务台、事件、问题、服务请求、目录和知识的职责参考 [PeopleCert 对 ITSM 工具的说明](https://atv.peoplecert.org/what-is-the-purpose-of-an-itsm-tool/)。本方案按 Hilbert 的职责划分，不声明通过 ITIL 认证。
- 重大事件设置指挥、操作、沟通职责，并跟踪无责复盘的改进项，参考 [Google SRE 事件管理](https://sre.google/sre-book/managing-incidents/)与[复盘实践](https://sre.google/workbook/postmortem-culture/)。
- 变更按风险选择同行评审、预授权模板或专项评审。发布按有限范围与观测结果决定继续或停止，参考 [DORA 变更审批](https://dora.dev/capabilities/streamlining-change-approval/)与 [Google SRE 灰度发布](https://sre.google/workbook/canarying-releases/)。
