# 多智能体后台协作与 Agent Map — 设计文档

> **状态：** 待评审（2027-01-01）
> **涉及模块：** `internal/manager/biz/aiops`（tools / runtime v2/v3 / service）、`internal/manager/model/aiops`、`internal/manager/data/aiops/store`、`internal/manager/server/aiops`、`api/manager/aiops`、`cmd/nexus-hilbert`、`web`
> **目标版本：** v3 默认启用；v2 同步实现同一契约。v1 为归档源码，不新增能力。

## 目标

1. **后台、可并行的多智能体协作**：协调者可以同时派出多个专家任务，并在不阻塞当前回合的情况下继续对话；后台任务结束后结果回到协调者，由协调者整合并回复用户。
2. **可选择继续已有 worker**：`SendMessage` 续跑同一 worker 时带上前序任务上下文，而不是只发一条新消息。
3. **Agent Map**：当前会话输入框显示活动任务入口（`N tasks`），点开弹窗展示主助理与各 worker 任务的状态、耗时、当前步骤、结果/错误，并可停止运行中任务。
4. **单一事实来源**：任务状态落库；刷新页面、重连或跨标签页都能恢复；重启后按现有 worker 收尾规则标记中断，不重放工具。
5. 全程保留既有权限、租户、审计、i18n、模型/语言继承和单 Manager 部署约束。

## 非目标

- 不做 worker 之间的点对点消息、共享任务板、对等团队或 `TeamCreate` 式协作拓扑；本轮保持 **coordinator → worker 单层星型**（可并行、可后台）。worker 继续不暴露 `AgentTool`/`AgentTask`（`can_delegate` 字段继续解析以兼容文件，但不授予二级委派）。
- 不把告警自动调查（alert investigator）、工作流 Agent 节点、reviewer 二审纳入聊天 Agent Map 的入口；它们可以写入同一张任务表以便未来扩展，但本轮 API 只按当前聊天会话的 `parent_session_id` 查询。
- 不做全局任务中心页面、跨 Manager 租约/分布式调度、后台任务跨进程自动恢复。
- 不把普通长耗时工具调用（OperationCard / `operations`）改造成 Agent 任务；Agent Map 只展示智能体 worker。
- 不新增运行时依赖（不引入 Redis/MQ）；不改变认证、租户模型与现有 HTTP 响应/错误包装。

## 已确认决策

| # | 决策 |
|---|---|
| 1 | 采用 **方案 A**：持久化 `agent_tasks` + 显式异步工具 + Agent Map，统一任务表作为协作与展示的数据源。 |
| 2 | 保留 `AgentTool` 同步语义；新增独立具名工具 `AgentTask`（后台启动）与 `TaskOutput`（查询/可选等待），避免弱模型把 `background` 误当成可直接结束回合的理由。 |
| 3 | 后台任务完成时，若父会话空闲且结果未被当前回合消费，自动追加一条任务通知并触发协调者收口回复；父会话忙时排队，用户消息优先。用户显式停止（killed）的任务不触发收口。 |
| 4 | 任务状态落库在 `agent_tasks`（AutoMigrate 加法变更）；`chat_sessions` 保持现有 transcript/会话职责，不把任务状态塞进会话表。 |
| 5 | Agent Map 只展示当前聊天会话的 worker 任务；运行时提供 `GET /v1/chat/sessions/{id}/agents` 与 `POST /v1/chat/sessions/{id}/agents/{task_id}/stop`；权限复用会话归属校验。 |
| 6 | 续跑（`SendMessage` 对已完成 worker）加载该 worker 既有会话历史；对运行中 worker 的追加消息进入有界队列，不并发重入。 |
| 7 | 前端任务入口在 `ChatInput` 底部工具栏左侧（`Agent map` 芯片），弹窗复用现有 `Modal`；所有文案 `tr('中文','English')`，支持 light/dark、390/768/1280/1920px 与键盘操作。 |
| 8 | 同一会话的自动收口等待该会话**所有后台任务**离开 `pending/running` 后合并触发一次（不是每个任务完成即收口）。 |
| 9 | 当前会话只要存在任意任务记录（含终态/失败/中断），输入框保留 Agent Map 入口；有活动任务时高亮，无活动任务时展示总数并可回看历史结果。 |

## 约束与现状

- **Runtime 版本隔离**：v2/v3 互不 import，共享仅限 `runtime/contract` 与业务基础设施；`isolation_test.go` 校验。任务仓库接口放 `internal/manager/biz/aiops`（版本 runtime 已依赖 biz），两个版本的 `chatruntime` 都调用；数据实现放 `internal/manager/data/aiops/store`。
- **现有后台能力**：`SpawnWorker(Background=true)` 已用 detached context 运行、保留 trace/tenant/写权限快照并在终态发 `task_notification`；`chat_sessions` 已有 `parent_session_id` / `root_session_id` / `background`；启动时 `ReconcileInterruptedWorkers` 会关闭中断 worker 会话且不重放工具。
- **现有缺口**：
  - `AgentTool` 强制同步，没有异步派单工具；`SendMessage` 的 `runWorker` 固定 `History: nil`，续跑丢上下文；运行中 worker 的 `SendToWorker` 无队列/并发保护。
  - worker 状态只在 runtime 内存 map；DB 无状态、描述、耗时、错误、结果摘要；`ListByParent` 没有对外 API。
  - 前端 `chat.ts` 未处理 `task_notification`；父消息 SSE 流结束后 `ParentEmit` 已失效，后台任务完成事件无法只靠现有 SSE 送达。
  - `runtime.Handle` 总是把输入持久化为 `role=user`；没有“无用户消息的协调者回合”入口。
- **安全边界**：会话读写沿用 `GetSession`（owner 或 admin）；内部 worker 会话 `audience=internal`，不出现在会话列表，但会话 owner 可通过既有消息接口读取 worker transcript（`WorkerSteps` 已在使用）。任务接口必须先校验父会话归属，停止任务必须校验任务属于该会话。
- **前端规范**：遵循 [frontend-design-language.md](../../../design/frontend-design-language.md)；复用 `components/ui` 的 `Modal`、`Button`、`Popover` 等与语义主题变量，不新建组件库/主题；视觉验收需真实浏览器截图（light/dark、中英文、关键宽度）与浏览器回归断言。
- **数据库**：禁止独立 SQL 迁移文件；在 `store.Migrate` 的 AutoMigrate 中加入新表；同时兼容 MySQL 与 SQLite；表结构变更需兼容滚动发布。

## 可选方案与取舍

### 1. 任务状态来源

- **A（采用）**：新增 `agent_tasks` 表，runtime 在 spawn/状态变化/工具进度/终态时写入，API 从表读取并与内存快照合并；会话表只负责 transcript。
  - 优点：Agent Map、后台通知、续跑、重启收尾和未来任务中心共享一个生命周期模型；查询不依赖从消息反推。
  - 代价：新增表与写路径；需在 v2/v3 两版 worker 接入同一接口。
- B：扩展现有 `chat_sessions` 加状态/描述/错误列 → 会话与执行语义耦合，历史会话、系统 worker、后续多任务复用差，否决。
- C：纯内存/纯前端从 tool_calls 派生 → 刷新、后台完成、失败/停止状态不可靠，否决。

### 2. 异步委派工具形态

- **A（采用）**：`AgentTool` 保持同步；新增 `AgentTask`（后台启动）与 `TaskOutput`（查询/等待结果）。
  - 优点：语义显式，避免此前弱模型选 `background=true` 后把 task_id 当终答的回归；`SendMessage`/`TaskStop` 继续以 worker/task id 操作。
  - 代价：工具目录多两个名字；prompt/catalog 需说明分工。
- B：在 `AgentTool` 恢复 `background` 布尔参数 → 旧问题复现风险高，否决。
- C：只做并行同步（同轮多个 `AgentTool`）→ 无法在任务运行期间继续对话/收口，不满足多智能体协作目标，否决。

### 3. 后台完成事件送达

- **A（采用）**：状态落库 + 任务事件写入父会话 SSE（活动回合内）+ 前端在存在活动任务时轮询 `GET /agents`（无活动流/后台完成时）。消息由既有 5s 轮询/自动收口回合拉取。
  - 优点：不改传输协议；刷新/多标签页一致；后台任务完成后不依赖已关闭的 HTTP 流。
  - 代价：后台运行期间有 2s 级轮询；实时性低于长连接推送，可接受。
- B：新增会话级长连接 SSE/WebSocket 事件流 → 需要新通道、断线重连与多连接管理，复杂度高，否决（后续需要再评估）。
- C：仅依赖 `task_notification` SSE → SSE 流断开后丢失，刷新不可见，否决。

### 4. 自动收口回合

- **A（采用）**：父会话空闲且存在未消费的后台终态任务时，追加任务通知并自动跑一轮协调者收口；忙时排队，用户回合优先；显式停止（killed）不触发。
  - 优点：用户派完后台任务可直接得到整合结论，符合多智能体协作预期。
  - 代价：新增合成回合入口、并发串行化与额外 LLM 调用；需要防止与用户输入互相取消/重复收口。
- B：只通知、不自动跑 LLM，下一次用户发言再由协调者处理 → 用户不追问就没有结论，不符合目标但风险更小；不采用。
- C：用阻塞等待工具让协调者回合一直等到后台任务完成 → 用户无法继续对话，退化为同步，不采用。

## 总体设计

### 1. 数据模型

新增 `internal/manager/model/aiops/agent_task.go`（或 `model.go` 同包）并加入 `store.Migrate` 的 AutoMigrate：

| 表 | 字段 | 说明 |
|---|---|---|
| `agent_tasks` | `id` varchar(32) PK | 复用 worker id，格式 `agent-<8hex>`（与 `SendMessage.to` / `TaskStop.task_id` / 前端 worker session 推导一致） |
| | `parent_session_id` char(36) NULL，索引 | 当前聊天会话 id；系统/无父任务为 NULL |
| | `worker_session_id` char(36) NOT NULL，唯一索引 | `worker-<8hex>`，指向 transcript |
| | `root_session_id` char(36) NULL | 继承父会话 root，审计串联 |
| | `user_id` uint64 NOT NULL，索引 | 父会话 owner；系统任务为 0 |
| | `caller_role` varchar(16) NOT NULL default '' | 派发时调用者角色快照，供自动收口构造同权限上下文 |
| | `locale` varchar(16) NOT NULL default '' | worker 与自动收口通知输出语言 |
| | `agent_name` varchar(128) NOT NULL | persona 名 |
| | `description` varchar(256) NOT NULL default '' | AgentTool/AgentTask 的 description；系统任务可为空 |
| | `source` varchar(32) NOT NULL default '' | 本轮只写 `agent_tool` / `agent_task`（聊天委派）；空值表示不纳入任务表（reviewer / investigation / flow / case 等系统 spawn 路径不写行，字段预留供后续扩展） |
| | `status` varchar(16) NOT NULL，索引 | `pending` / `running` / `completed` / `failed` / `killed` / `interrupted` |
| | `background` bool NOT NULL default false | 是否后台派发；仅后台完成参与自动收口 |
| | `provider` / `model` varchar(128/255) NOT NULL default '' | 派发时透传的模型选择（空表示继承会话/默认） |
| | `error` text | 失败/停止/中断原因 |
| | `result_preview` text | 终态结果摘要（截断，例如最多 2000 runes）；完整内容在 worker transcript |
| | `current_tool` varchar(128) NOT NULL default '' | 运行中最近工具名，供进度展示 |
| | `tool_calls` int NOT NULL default 0 | 本任务已执行的工具调用计数 |
| | `acknowledged` bool NOT NULL default false | 协调者在回合内已经消费终态结果（`TaskOutput` 或同步 `SendMessage` 返回终态时置 true）；用于**在补发通知前**跳过已被回合消费的任务。置位后不再自动收口，后续续跑时清空 |
| | `notified_at` datetime NULL | 终态 `task_notice` 已追加到父会话的时间；**自动收口/通知的幂等条件是 `notified_at IS NULL`**，追加后即置位，收口失败或重试不会再次追加/自动触发；续跑时清空 |
| | `started_at` datetime NULL | 首次进入 running |
| | `ended_at` datetime NULL | 当前运行代次终态时间；`SendMessage` 续跑时清空 |
| | `created_at` / `updated_at` | 标准时间戳 |

- 加法迁移，无历史回填：上线前的 worker 会话不生成任务行，Agent Map 只展示新任务；旧 worker transcript 仍可按既有 `WorkerSteps` 访问。
- 删除会话（`DeleteSession`）需同时删除该会话的 `agent_tasks` 行并停止其运行中任务；`ReconcileInterruptedWorkers` 在同一事务内把 `status IN ('pending','running')` 的任务置为 `interrupted`、写入原因与 `ended_at`。
- 仓库接口 `biz.AgentTaskRepo`：
  - `CreateAgentTask(ctx, *model.AgentTask) error`
  - `UpdateAgentTaskRunning(ctx, id, startedAt) error`
  - `UpdateAgentTaskProgress(ctx, id, currentTool string, toolCalls int, at time.Time) error`
  - `FinishAgentTask(ctx, id, status, error, resultPreview string, endedAt time.Time) error`
  - `AcknowledgeAgentTask(ctx, id string) error`
  - `MarkAgentTaskNotified(ctx, id string, at time.Time) error`
  - `ResetAgentTaskForFollowup(ctx, id string, startedAt time.Time) error`（续跑时清空终态字段）
  - `GetAgentTask(ctx, id string) (*model.AgentTask, error)`
  - `ListAgentTasksByParent(ctx, parentSessionID string, limit int) ([]*model.AgentTask, error)`
- `contract.SpawnRequest` 增加 `Description string`、`Source string`、`CallerRole string`（或从 ctx 取角色并随任务落库）；`contract.Worker` 增加 `Description`。v2/v3 `SpawnWorker` 在 worker 会话创建后写入 `agent_tasks`（可选仓库，测试可 nil），goroutine 启动时置 running。

### 2. 工具语义

所有控制面工具仍为 coordinator-only、`Class="write"`、`ConfirmationNotRequired`；写权限关闭或 viewer 时被现有过滤逻辑移除。

| 工具 | 语义 |
|---|---|
| `AgentTool`（保持） | 同步 spawn（`Background=false`，`source=agent_tool`），阻塞到终态并返回结果 JSON。仍支持同一条 assistant 消息中多个调用由 eino 并行执行；现有 90s 去重缓存与提示语保留。 |
| `AgentTask`（新增） | 后台 spawn（`Background=true`，`source=agent_task`）。参数 `description` / `subagent_type` / `prompt`，校验同 `AgentTool`（保留 `default`/`reviewer`、registry 校验）。立即返回 `{task_id, status:"running", hint}`。按 `(parent session, subagent_type, prompt)` 对活动任务去重：同任务运行中则返回已有 `task_id`；90s 内已完成同任务返回结果摘要与复用提示。每父会话最多 **4** 个活动后台任务，超出返回错误与当前任务列表提示。 |
| `TaskOutput`（新增） | 参数 `task_id`，可选 `wait_seconds`（0–60，默认 0）。无等待返回最新快照；有等待则阻塞直到终态或超时返回 running 快照。返回 `{task_id, status, result, error, current_tool, tool_calls, duration_ms}`。返回终态结果时将该任务标记 `acknowledged=true`（仅在尚未追加终态通知时生效，用于跳过补发通知/自动收口）。 |
| `SendMessage`（增强） | 对已完成 worker：加载其 worker 会话历史后追加新消息并续跑（同步等待本次续跑终态）；续跑开始清空 `ended_at`/`error`/`result_preview`/`current_tool`/`tool_calls`/`acknowledged`/`notified_at` 并重新置 running（`started_at` 保留首次开始时间），返回新终态结果并标记 acknowledged。对运行中 worker：追加到该 worker 的有界内存队列（最多 4 条），立即返回 `{task_id, status:"running", queued:true}`。**只要还有排队消息，当前代次结束时保持 `running`，不写 `ended_at`、不发终态事件、不追加通知、不调度收口**；队列清空且最后一代完成/失败后才进入外部终态并按规则通知。对 killed/failed 的 worker 仍要求重新 spawn。 |
| `TaskStop`（保持） | 取消运行/排队中的 worker，幂等；任务置 `killed`、`ended_at`，写入中断原因；用户/工具显式停止不再触发自动收口。 |

- 工具 `WhenToUse`、`BasePrompt` 与 `buildAgentCatalog` 同步更新：单专家同步委派用 `AgentTool`；需要并行 fan-out、长耗时或在回合结束后继续运行用 `AgentTask`；需要等待结果用 `TaskOutput`；不要把 task_id 当最终答复；并行时一轮可派多个 `AgentTask`。保留 `review`/`investigator` 等专员边界。
- 权限与数据隔离：`AgentTask` 透传 coordinator 的 locale/provider/model/reasoning effort/写权限/tenant/APMSource，沿用 `SpawnWorker` 既有继承与 fail-closed 行为；worker 会话仍为 `internal` audience。

### 3. Runtime 生命周期与事件

- v2/v3 `SpawnWorker`：
  1. 校验 agent、父会话版本/深度（本轮保持一层：父会话已有 `ParentSessionID` 时拒绝）；生成 worker id/session id。
  2. 创建 worker 会话行；仅当 `SpawnRequest.Source != ""`（聊天 `AgentTool` / `AgentTask`）时创建 `agent_tasks` 行（`pending`；`source`、`description`、`background`、`caller_role`、`locale`、provider/model 等写入）。reviewer / investigation / flow / case 等系统 spawn 路径 `Source` 为空，不写任务行，保持现有行为。
  3. goroutine 启动：置 running + `started_at`；`runWorker` 执行；worker 工具 `tool_start/tool_end` 回调更新 `current_tool`/`tool_calls`/`updated_at`（无需每步写 transcript 额外数据；更新失败只记日志）。
  4. 终态：写 `status`/`error`/`result_preview`/`ended_at`；关闭 worker 会话；向前端 emitter 发任务快照事件（若存在），并调用注册的终态回调（带 detached 上下文，保留 tenant/trace/权限快照）供 Service 调度通知。
  5. `SendToWorker` 续跑：先加载 worker 会话历史（`ListMessages` → 转换为 eino 历史，包含之前 user/assistant/tool 行，复用它工人会话自身的历史，不继承 coordinator 上下文；超限时使用现有上下文窗口/摘要机制或截断）→ 再追加新用户消息执行；切换 running/completed 时更新任务行。
- 新增事件（`runtime/contract` + `chatprotocol` + HTTP SSE 映射）：
  - `task_update`：payload 为任务快照（同 API `AgentTask`），在 created/running/进度变化/终态时发往父会话的活动 SSE 流。前端仅将其作为刷新 Agent Map 的失效信号；不依赖单次帧拼装完整状态。
  - 保留现有 `task_notification` 终态帧（后台 worker 原来即有），前端同样触发刷新；旧客户端忽略未知事件不受影响。
- 任务进度在无活动 SSE 流时由 `agent_tasks` 行驱动，前端轮询读取。
- 自动收口回调接口放 `runtime/contract`（例如 `TaskLifecycleHook`），在 `cmd` 装配时把 `aiops.Service` 的收口处理注册到 v3/v2 runtime（post-construction setter，沿用现有 setter 模式）；runtime 不反向依赖 service。

### 4. 自动收口（后台任务 → 协调者）

由 `internal/manager/service/aiops` 的收口调度器负责；状态只在内存中排队，通知与任务状态落库，单 Manager 假设。

**触发条件**：任务 `background=true`，进入终态 `completed` 或 `failed`，`acknowledged=false`，**`notified_at IS NULL`**，父会话仍存在且属于该任务 `user_id`。`killed` 不触发；`interrupted`（重启收尾）不触发。`notified_at` 是通知/收口的幂等键：追加 `task_notice` 时置位，此后无论收口回合成功或失败都不再追加/自动重试。

**调度规则**：

1. 终态回调到达时先持久化任务终态（runtime 已完成）。若 `acknowledged=true` 直接忽略（协调者已在回合内通过 `TaskOutput`/同步续跑拿到结果）；若父会话正在执行回合（用户回合或收口回合），仅把任务放入内存待处理集合，当前回合结束后再评估。
2. 会话空闲时，短去抖（例如 1s）后检查该父会话是否仍有 `background=true` 且状态为 `pending/running` 的活动后台任务：**若有则继续等待，不触发收口**；直到该会话所有后台任务都进入终态，才把满足条件（`completed/failed`、`acknowledged=false`、`notified_at IS NULL`）的任务合并为一批启动一次收口。若期间新派发后台任务，则等新任务也终态后再评估下一批。具体：
   - 为待处理集合中每个满足触发条件的任务追加一条 `chat_messages` 通知（`role=system`，`kind="task_notice"`，`content` 按任务 locale 生成；含 task_id、agent 名、description、状态、结果摘要，并提示“如需要完整结果可调用 TaskOutput(task_id=...)；请基于已完成任务整合并回复用户，不要重复派发同一任务”），**追加后立即写 `notified_at`**（同一事务/幂等更新；`acknowledged` 不需要置 true）。
   - 通过新增的 runtime 合成回合入口执行协调者回合：不新增 `role=user` 消息，历史加载包含全部通知；`buildEinoHistory` 将 `kind=task_notice` 的 system 行按 user-role 消息回放给模型（避免在消息中段发送 system role 的兼容性风险；system prompt 仍由 assembler 首先注入），`GraphInput.UserText` 为空，不注入普通用户消息；上下文 turn/checkpoint 锚定在最后一条通知消息 id；使用父会话已存储的 provider/model/reasoning effort/context window 与任务 `locale`，权限上下文使用任务记录的 `caller_role` + `user_id` 重建 `tenantctx`，写权限门禁按当前全局设置实时评估。
   - 回合完成后助手回复照常持久化；浏览器通过消息轮询/Agent Map 轮询看到结果（不要求有打开的 HTTP SSE 流）。
3. 用户优先：用户发送消息时，`runChat` 在加载历史/发起用户回合**之前**先把该会话待处理（`notified_at IS NULL` 且未 acknowledged）的任务通知落库为 `task_notice` 并置 `notified_at`，再加载历史，使本次用户回合必然能看到这些结果；取消尚未启动的收口，且不再为这批任务自动收口。若收口回合正在运行，取消该收口回合并启动用户回合（用户输入永远优先，当前 `registerCancel` 的“新回合取消旧回合”语义保留但不取消后台 worker）。
4. `StopSession`（Esc）只取消当前协调者回合（含收口回合）；后台任务继续运行，可在 Agent Map 逐个停止。删除会话会停止其运行中任务并删除任务行。
5. 若收口回合启动失败（模型不可用等）：`notified_at` 已置位，不自动重试，记录日志；通知消息与任务终态保留，下次用户回合仍可看到通知。
6. 限制：每个会话同时最多一个活动回合（用户或收口）；全局收口并发上限 4（信号量，可后续做成配置）；通知/收口不跨 Manager 实例。

**合成回合入口**（`runtime/contract` + v2/v3 `Handle` 扩展）：

- `Request` 增加 `Trigger`（`user` 默认 / `task_notice`）与 `AnchorMessageID`（通知消息 id）。
- `Trigger=task_notice` 时：跳过用户消息持久化；仍执行会话归属、版本校验、历史加载、上下文 turn 初始化与 checkpoint 保存；`buildEinoHistory` 规则如上；不注入 `UserText` 对应消息与普通 system-reminder 之外的用户文本；emit 允许为 noop；其余系统 prompt、技能解析、工具过滤、回调持久化与普通回合一致。
- 通知消息在 `ChatMessage` JSON/proto 中暴露 `kind`；前端将 `kind=task_notice` 渲染为弱化的系统通知行（不是用户气泡），包含文案与任务信息摘要（内容已按 locale 生成）。

### 5. HTTP / Proto API

按项目约定同步修改 `api/manager/aiops/v1/aiops.proto`、`make proto` 生成物、HTTP DTO/处理器、前端 API 与测试。

新增 RPC/消息（HTTP 路由保持现有 chi 手写注册与 JSON 结构）：

- `GET /api/v1/chat/sessions/{id}/agents` → `GetAgentMap`
  - 鉴权：`callerFromCtx` + `GetSession`（owner 或 admin；非 owner 按既有语义返回不存在）。
  - 响应：
    ```json
    {
      "session": { ...现有 ChatSession DTO，含标题、provider/model、context_usage... },
      "tasks": [
        {
          "task_id": "agent-1a2b3c4d",
          "worker_session_id": "worker-1a2b3c4d",
          "agent_name": "specialist-disk",
          "description": "排查磁盘风险",
          "status": "running",
          "background": true,
          "source": "agent_task",
          "started_at": "...",
          "ended_at": null,
          "duration_ms": 0,
          "error": "",
          "result_preview": "",
          "current_tool": "get_host_summary",
          "tool_calls": 3,
          "provider": "",
          "model": ""
        }
      ]
    }
    ```
    按创建时间升序返回该父会话的任务；终态任务 `duration_ms=ended-started`，运行中由前端按 `started_at` 计时。限制返回最近 100 条；不返回完整 prompt（在 worker transcript 中）。`session.context_usage`/`model` 缺失时前端显示继承默认/无上下文数据。
- `POST /api/v1/chat/sessions/{id}/agents/{task_id}/stop` → `StopAgentTask`
  - 校验父会话归属与任务 `parent_session_id` 匹配；调用 `RuntimeRouter.StopWorker`（按实例归属路由）；幂等：任务已终态直接返回快照；运行中取消后置 `killed`；不存在返回既有 `ErrNotFound` 映射。响应 `{ "task": AgentTask }`。
- Proto：新增 `GetAgentMapRequest/Response`、`StopAgentTaskRequest/Response`、`AgentTask` 消息；`ChatMessage` 增加 `string kind = 13`（JSON `kind`）；`AiopsService` 注释标明 HTTP 路由。生成代码由 `make proto` 产出，不手改。
- SSE：`chatprotocol` 增加 `EventTaskUpdate = "task_update"` 与任务快照 payload；`http.go` 的 `eventName/eventPayload` 映射；保留 `task_notification`。`StreamChunk` proto 如无对应结构则仅在 proto 注释/消息中补 `AgentTask`，不改变现有流事件结构。

### 6. 前端设计

**入口（ChatInput）**

- `ChatInput` 新增可选 props：`agentTasks?: { activeCount: number; totalCount: number; onOpen(): void }`（或等价命名）。在底部工具栏 `ChatActionsMenu` 之后、模型选择器之前渲染芯片：
  - 当前会话 `totalCount > 0` 即显示：有活动任务（`pending/running`）时显示运行态圆点 + 活动任务数（如 `1 task` / `1 个任务`）；全部终态后仍保留入口，使用中性状态点并显示任务总数，便于回看结果/错误/中断原因。`totalCount == 0` 时隐藏。
  - 可点击按钮，`aria-haspopup="dialog"`、`aria-label` 含任务数；焦点样式复用现有按钮；390px 窄屏不挤压模型选择器与发送按钮（允许换行/收缩策略与现有工具栏一致）。
- 视觉参考截图但沿用本项目 token/组件：不使用截图的橙色边框，遵循现有主题语义色与 `.og-*` 规范。

**Agent Map 弹窗**

- 复用 `Modal`（`md`，窄屏全宽留边，内容区滚动）；标题 `Agent map` / `智能体协作`；右上角关闭按钮可键盘操作。
- 顶部“主助理”卡片：状态点、会话标题（`session.title`，空则默认）、模型（`session.provider/model`，空则显示当前目录默认/“继承默认”）、上下文用量（基于 `session.context_usage` 显示已用 token 或估算值；复用现有格式化，不内嵌可交互下拉）。运行中收口状态可选显示（不新增服务端字段时不强求）。
- 任务区：`N agents · click an agent for details` / `N 个智能体 · 点击查看详情`。任务卡片按活动优先、同状态按创建时间排序：
  - 状态点（运行中绿色/呼吸样式遵循 reduce-motion，完成中性，失败红，停止/中断灰/橙）。
  - 标题：`description`，空则 `agent_name`；次行：persona 名、状态文案、耗时（运行中每秒本地更新）、后台/同步标记、`current_tool` 或工具调用次数。
  - 点击卡片展开详情（窄屏同列、宽屏可在弹窗内双栏或手风琴，保持布局稳定）：
    - 拉取 `getMessages(worker_session_id)` 展示执行步骤（复用既有 `workerStep`/`ToolCallSummaryBlock` 渲染，不重复造工具卡片）；
    - 显示结果摘要或错误；失败/中断显示原因；
    - 运行中显示“停止任务”按钮，调用停止 API，请求期间禁用并显示加载，失败就地提示且不丢失当前展开状态；终态不显示或禁用；
    - 提供“在对话中查看”入口，滚动/展开父消息中对应 `AgentTool`/`AgentTask`/`SendMessage` 工具卡片（若存在）。
- 数据与刷新：
  - 新增 `web/src/api/chat.ts`：`AgentTask`、`AgentMap` 类型，`getAgentMap(sessionId, signal?)`、`stopAgentTask(sessionId, taskId)`；`listMessages` 类型补 `kind?: string`。
  - `ChatThread`：会话加载/切换、消息变化、SSE `task_update`/`task_notification` 到达时刷新 Agent Map（去抖）；存在活动任务或弹窗打开时每 2s 轮询（仅页面可见时；请求可取消，避免竞态覆盖）；仅存在终态任务且弹窗关闭时不轮询，仅在加载/切换/消息刷新时拉取一次，芯片仍保留显示任务总数。
  - `streamMessage` 回调新增 `onTaskUpdate`（处理 `task_update` 与 `task_notification`，payload 仅作刷新信号，可靠状态来自 GET）；`task_notice` 消息在 `MessageBubble` 渲染为系统通知样式（不显示为用户消息气泡），支持中英文已由服务端按 locale 生成。
- 空/错误态：无任务时芯片不显示（弹窗内若强制打开显示 `EmptyState` 文案如“当前会话没有智能体任务”）；接口失败保留上次数据并显示可重试提示，不阻塞聊天发送。
- 可访问性：弹窗 focus trap/返回触发按钮、Esc 关闭、任务卡片可键盘展开、停止按钮可访问名称、状态不只依赖颜色（提供文字/图标）、计时更新不触发 aria-live 刷屏。
- 响应式：390 / 768 / 1280 / 1920px、长标题/长 persona/长错误文本、中英文、light/dark 下检查芯片与弹窗不溢出；按 AGENTS.md 验收整个受影响页面而非只新增控件。

### 7. 权限、安全与审计

- 新路由复用 `tenantctx`/`callerFromCtx` 和 `GetSession` 归属检查；`StopAgentTask` 双重校验 `session_id` 与 `task.parent_session_id`，禁止跨会话/跨用户停止任务。
- 任务接口不返回完整 prompt 与其他用户数据；worker transcript 仍走既有消息接口鉴权。
- 自动收口使用任务记录的 `user_id`/`caller_role` 构造权限上下文，不提升权限；写权限门禁实时读取；租户与 APMSource 继承父会话。
- 任务生命周期（创建/状态/耗时/错误）落库供审计；自动收口通知作为 `task_notice` 消息可追溯；不新增 PII 字段。

### 8. 迁移、兼容与回滚

- `agent_tasks` 通过 AutoMigrate 加法创建，不改旧列；MySQL/SQLite 均兼容。MySQL 建表/索引按 InnoDB 在线 DDL 评估，表初始为空无锁表风险。
- 滚动发布：旧实例不注册新工具、不识别新路由；新实例创建的任务行对旧实例无影响；工作进程仍在单 Manager 内，跨实例后台任务不在本轮范围。
- 回滚：回退镜像后 `AgentTask`/`TaskOutput` 不再暴露，Agent Map 入口消失；`agent_tasks` 表可保留（旧代码忽略）；新实例已派发的后台 worker 随进程重启被现有收尾逻辑中断；`chat_messages.kind` 列保留且旧代码忽略/未知 role 处理按既有兼容策略（仅写入 system 行，旧前端/模型处理见兼容性验证）。
- 前端回滚同理，后端新增 SSE 事件名会被旧前端忽略。

### 9. 验证方案

**Go（受影响包 `go test -race`）**

- 数据层：任务 CRUD/状态迁移/续跑重置/中断收尾/删除会话级联（SQLite；共享查询检查 MySQL 方言兼容）。
- tools：`AgentTask` 参数校验、registry、保留名、去重、活动任务上限、`TaskOutput` 等待/超时/acknowledged、`SendMessage` 历史加载与运行中排队、`TaskStop` 幂等。
- runtime v2/v3：后台 spawn 写任务行与状态流转、工具进度更新、终态回调与事件、`WaitWorker`、合成回合（无 user 消息、通知按 user-role 回放、上下文锚点、权限/写门禁、会话归属）。
- service：收口调度（等待全部后台任务结束再合并触发、空闲触发、忙时排队、去抖、用户优先落库通知并取消收口、acknowledged/killed/interrupted 不触发、`notified_at` 幂等防重）、`GetAgentMap`/`StopAgentTask` HTTP 鉴权与序列化、删除会话停止任务。
- 回归：既有 `AgentTool` 同步、去重、worker 隔离、runtime 版本隔离、ReconcileInterruptedWorkers、E2E `TestAssistantChat` 场景。
- `go test ./...`、`make test-race`（按贡献指南）、`make arch-lint`、`make proto` 差异检查；proto lint 对变更文件按 AGENTS.md 补充检查。

**前端**

- 单测/组件测试：芯片在“无任务隐藏 / 活动任务高亮计数 / 全部终态保留总数”三种状态的显隐与计数、弹窗主卡片/任务卡片/展开详情/停止按钮加载与失败、运行中计时、i18n、空态/错误态、`task_update/task_notification` 刷新、`task_notice` 渲染、轮询启停与页面不可见行为。
- `npm test -- <相关测试路径>`、`npm run build`、`npm run lint`。
- 真实浏览器验收：mock/真实后端，light/dark、中英文、390/768/1280/1920px，含长名称、多任务并行、失败/停止/中断状态与键盘操作；保留尺寸/滚动/无溢出回归断言；按规范执行截图验收。

**集成/E2E**

- FakeLLM E2E：协调者同轮/后台派发多个专家 → 任务表与 `/agents` 状态流转 → 用户继续发消息不受阻塞 → 后台完成触发通知与自动收口 → 助手回复包含整合结果；停止任务不触发收口；刷新后 Agent Map 恢复；重启后中断任务显示 `interrupted` 且不重放。
- 运行前核对受影响部署/环境授权；不修改生产数据。

## 实现边界与遗留问题

- 收口调度的幂等与用户抢占语义按 §4 执行：`notified_at` 是唯一防重复通知/自动收口条件，`acknowledged` 仅用于跳过已被当前回合消费的结果；用户回合开始前先把待处理通知落库并置 `notified_at`，确保用户回合历史可见。
- 运行中 worker 有排队续跑消息时保持 `running`，不进入中间终态、不通知；只有队列清空后的最终终态才通知。续跑重置清空 `ended_at`/`error`/`result_preview`/`current_tool`/`tool_calls`/`acknowledged`/`notified_at`，保留首次 `started_at`。
- 任务表本轮只记录聊天委派（`AgentTool`/`AgentTask`，`Source` 非空）；reviewer/investigation/flow/case 不写任务行，后续统一任务中心再扩展 `Source` 透传与清理。
- 评审已确认：自动收口等待同一会话全部后台任务结束后合并触发一次；Agent Map 入口在会话存在任意任务记录时保留（有活动任务高亮，无活动任务显示总数并可回看）。
- 收口回合的并发/排队在单 Manager 内存中实现；多实例部署仍沿用现有“单 Manager + 重启中断不重放”假设。
- 是否在后续版本把 alert investigation / workflow agent 节点接入 Agent Map 或统一任务中心，待任务表稳定后另行评估。
- `can_delegate` 与单层星型策略的偏差在本轮一并对齐：worker 不再暴露 `AgentTool`/`AgentTask`，清理相关过时注释/测试预期；如未来要支持二级委派，另行设计预算与深度策略。
