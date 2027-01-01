# 多智能体后台协作与 Agent Map Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 coordinator 可并行/后台派发专家任务、完成任务收口与续跑，并在聊天输入框与 Agent Map 弹窗中实时展示当前会话的主助理与所有 worker 任务状态和进度。

**Architecture:** 新增 `agent_tasks` 持久化表作为单一事实来源；保留同步 `AgentTool`，新增显式后台工具 `AgentTask` 与查询/等待工具 `TaskOutput`；v2/v3 runtime 记录任务生命周期、进度和事件，Service 负责 Agent Map 查询、任务停止、后台完成收口与用户回合抢占；HTTP/proto 暴露查询/停止接口与 `task_update` SSE；前端新增 `N tasks` 芯片、Agent Map 弹窗与会话级轮询。

**Tech Stack:** Go（chi、gorm AutoMigrate、Eino、protobuf/buf）、React + TypeScript + Tailwind 3、Vitest、Playwright。

**Spec:** `docs/superpowers/specs/2027-01-01-multi-agent-tasks-agent-map-design.md`

## Global Constraints

- v3 默认启用，v2 同步实现同一契约；v1 为归档源码，不修改、不新增能力；v2/v3 互不 import（只允许共享 `runtime/contract`）。
- worker 保持单层星型协作：worker 永不获得 `AgentTool` / `AgentTask` / `TaskOutput` / `SendMessage` / `TaskStop`；`can_delegate` 保留解析以兼容文件，但不再授予委派。
- 只有聊天委派 `Source=agent_tool|agent_task` 写 `agent_tasks`；`reviewer` / `investigation` / `flow` / `case` 等系统 spawn 不写任务行。
- 状态集合固定：`pending|running|completed|failed|killed|interrupted`；`notified_at IS NULL` 是自动收口/通知的唯一幂等条件；`acknowledged` 只用于跳过当前回合已消费的结果。
- 同一会话最多 4 个活动后台任务；每个 worker 运行中续跑队列最多 4 条；`TaskOutput` 等待 0–60 秒；收口去抖 1 秒、全局收口并发上限 4；自动收口必须等待该会话所有后台任务离开 `pending/running`。
- 数据库只用 GORM AutoMigrate，不新增 SQL 迁移文件，兼容 MySQL 与 SQLite；不新增 Go 第三方依赖或 Redis/MQ。
- 保留既有认证、租户、会话归属检查（非 owner/admin 返回 `ErrNotFound`）；HTTP 不引入 `{code,message,data}` 包装。
- 修改 API 同步 `api/manager/aiops/v1/aiops.proto`、HTTP DTO、前端调用与测试；生成代码只用 `make proto` 更新。
- 前端文案全部 `tr('中文', 'English')`；复用 `components/ui` 的 `Modal`/`Button` 与语义主题变量；按设计规范验收 light/dark、中英文、390/768/1280/1920px 与键盘操作。
- Commit 标题/正文使用英文 Conventional Commits；每个任务结束运行对应测试并提交；PR 前运行 `go test ./...`、`make arch-lint`、`npm test`、`npm run build`、`npm run lint`。

## Review Focus

- 跨会话/跨用户停止任务：用 A 会话路径停止 B 会话的任务必须返回 404 且不能取消 worker（Task 6/8 测试）。
- 运行中有排队续跑：当前代次结束不得写终态/通知/收口，只有队列清空后的最终终态才通知（Task 3/4 测试）。
- 并发收口与用户抢占：任务在去抖窗口完成时用户发消息，通知必须已落库进用户回合历史，且之后不再自动收口；同一任务只追加一次通知（Task 7 测试）。
- Provider 历史兼容：`task_notice` 以 `role=system` 落库，但回放模型时按 user 消息处理，且合成回合不新增 user 消息（Task 5 测试）。
- 任务进度/刷新竞态与布局：慢响应不得覆盖较新的 Agent Map/停止结果；长标题/长错误在窄屏与弹窗内不溢出；刷新后终态任务仍可查看（Task 10/11/12 测试与浏览器验收）。

---

### Task 1: `agent_tasks` 持久化、迁移与重启收尾

**Files:**
- Create: `internal/manager/model/aiops/agent_task.go`
- Modify: `internal/manager/model/aiops/model.go`（`Message.Kind` 与 `MessageKindTaskNotice`）
- Modify: `internal/manager/biz/aiops/repo.go`（`AgentTaskRepo` 接口）
- Create: `internal/manager/data/aiops/store/agent_task.go`、`agent_task_test.go`
- Modify: `internal/manager/data/aiops/store/migrate.go`、`session.go`（`DeleteSession` 级联）、`session_recovery.go`、`session_recovery_test.go`

**Interfaces:**
- Produces:
  ```go
  // model
  const (
    AgentTaskStatusPending = "pending"; AgentTaskStatusRunning = "running"
    AgentTaskStatusCompleted = "completed"; AgentTaskStatusFailed = "failed"
    AgentTaskStatusKilled = "killed"; AgentTaskStatusInterrupted = "interrupted"
    AgentTaskSourceAgentTool = "agent_tool"; AgentTaskSourceAgentTask = "agent_task"
    MessageKindTaskNotice = "task_notice"
  )
  type AgentTask struct {
    ID string; ParentSessionID *string; WorkerSessionID string; RootSessionID *string
    UserID uint64; CallerRole, Locale, AgentName, Description, Source, Status string
    Background bool; Provider, Model, Error, ResultPreview, CurrentTool string
    ToolCalls int; Acknowledged bool; NotifiedAt, StartedAt, EndedAt *time.Time
    CreatedAt, UpdatedAt time.Time
  }
  // biz.AgentTaskRepo
  CreateAgentTask(ctx, *model.AgentTask) error
  GetAgentTask(ctx, id string) (*model.AgentTask, error)
  ListAgentTasksByParent(ctx, parentSessionID string, limit int) ([]*model.AgentTask, error)
  CountActiveBackgroundAgentTasks(ctx, parentSessionID string) (int64, error)
  ListPendingTaskNotices(ctx, parentSessionID string) ([]*model.AgentTask, error)
  UpdateAgentTaskRunning(ctx, id string, startedAt time.Time) error
  UpdateAgentTaskProgress(ctx, id, currentTool string, toolCalls int, at time.Time) error
  FinishAgentTask(ctx, id, status, errMsg, resultPreview string, endedAt time.Time) error
  AcknowledgeAgentTask(ctx, id string) error
  MarkAgentTaskNotified(ctx, id string, at time.Time) (bool, error)
  ResetAgentTaskForFollowup(ctx, id string, at time.Time) error
  ```
  - `ListAgentTasksByParent`：返回按创建时间升序的最近 `limit` 条（`limit<=0` 返回全部）；`CountActiveBackgroundAgentTasks` 统计 `background=true AND status IN ('pending','running')`；`ListPendingTaskNotices` 返回 `background=true AND status IN ('completed','failed') AND acknowledged=false AND notified_at IS NULL ORDER BY created_at ASC`；`AcknowledgeAgentTask` 只在 `notified_at IS NULL` 时置 `acknowledged=true`；`MarkAgentTaskNotified` 条件更新返回是否抢到幂等位；`ResetAgentTaskForFollowup` 置 `status=running`，清空 `ended_at/error/result_preview/current_tool/tool_calls/acknowledged/notified_at`，保留首次 `started_at`。
- 测试（`agent_task_test.go`）：`TestAgentTaskPersistenceAndStateTransitions`（CRUD、进度、finish、ack 条件、notify 幂等、reset、list limit 升序、active 计数、pending notices 过滤）；`TestDeleteSessionCascadesTasks`（删除父会话与 worker 会话均删任务）；`TestMessageKindPersists`（`kind=task_notice` 往返保留）；`TestAgentTaskMigrationMySQL`（使用 `newReasoningTestRepo(t, "mysql")` 迁移）。
- 修改 `session_recovery.go`：在同一事务中把 `worker_session_id IN ids` 且 `status IN ('pending','running')` 的任务更新为 `interrupted`、写 `error=reason`、`ended_at=now`；扩展 `session_recovery_test.go` 断言只有被中断的 worker 对应任务被标记，已完成任务不变。

**Steps:**
- [ ] Step 1: 写上述失败测试（先建 `agent_task_test.go` 与 context 断言，引用尚不存在的模型/方法）。
- [ ] Step 2: 运行 `go test ./internal/manager/data/aiops/store -run 'TestAgentTask|TestDeleteSessionCascadesTasks|TestMessageKind' -count=1`，确认编译/断言失败。
- [ ] Step 3: 添加模型、接口、store 实现、AutoMigrate 注册、DeleteSession 级联与 ReconcileInterruptedWorkers 更新。
- [ ] Step 4: 运行 `go test -race ./internal/manager/data/aiops/store -count=1`，全部通过；有 MySQL DSN 时运行 MySQL 子测试。
- [ ] Step 5: `git add internal/manager/model/aiops/agent_task.go internal/manager/model/aiops/model.go internal/manager/biz/aiops/repo.go internal/manager/data/aiops/store/agent_task.go internal/manager/data/aiops/store/agent_task_test.go internal/manager/data/aiops/store/migrate.go internal/manager/data/aiops/store/session.go internal/manager/data/aiops/store/session_recovery.go internal/manager/data/aiops/store/session_recovery_test.go && git commit -m "feat(aiops): persist agent task lifecycle"`

### Task 2: 协调控制工具（`AgentTask` / `TaskOutput` / `SendMessage`）与 WorkerSpawner seam

**Files:**
- Modify: `internal/manager/biz/aiops/tools/agent_tool.go`（seam 与 `Description/Source`、共享 dedupe 缓存）
- Create: `internal/manager/biz/aiops/tools/agent_dedupe.go`、`agent_task_tool.go`、`task_output_tool.go`
- Modify: `internal/manager/biz/aiops/tools/send_message_tool.go`、`registry.go`、`internal/manager/service/flow/catalog.go`
- Modify: `internal/manager/service/aiops/runtime_adapters.go`（`WorkerSpawner` 新方法与字段）
- Modify: `tests/rcaeval/run.go`（`workerAdapter` 实现扩展后的 `WorkerSpawner`，`SpawnWorker` 透传 `Description/Source`，`workerHandle` 复制新字段）
- Tests: `internal/manager/biz/aiops/tools/agent_task_tool_test.go`、`task_output_tool_test.go`、`agent_tool_test.go`、`agent_tool_dedupe_test.go`、`send_message_tool_test.go`（新建）、`registry_test.go`、`internal/manager/service/aiops/runtime_adapters_test.go`（新建或扩展）

**Interfaces:**
- Produces（tools seam）:
  ```go
  type WorkerSpawner interface {
    SpawnWorker(ctx context.Context, req SpawnWorkerRequest) (*WorkerHandle, error)
    SendToWorker(ctx context.Context, workerID, message string) error
    StopWorker(ctx context.Context, workerID string) error
    GetWorker(workerID string) (*WorkerHandle, bool)
    WaitWorker(ctx context.Context, workerID string, timeout time.Duration) (*WorkerHandle, error)
    AcknowledgeWorker(ctx context.Context, workerID string) error
    CountActiveBackgroundTasks(ctx context.Context, parentSession string) (int, error)
  }
  type SpawnWorkerRequest struct { /* existing fields + */ Description, Source string }
  type WorkerHandle struct { /* existing fields + */ Description, Source, CurrentTool string; ToolCalls int; StartedAt, EndedAt *time.Time }
  const AgentTaskToolName = "AgentTask"; const TaskOutputToolName = "TaskOutput"
  const AgentSourceTool = "agent_tool"; const AgentSourceTask = "agent_task" // tools 包内常量，值与 model 常量一致
  ```
  - `AgentTask` schema：`description` / `subagent_type` / `prompt` 必填；校验保留名与 `SubagentRegistry`；`SpawnWorker` 传 `Background=true`、`Source=AgentSourceTask`、`Description`；结果 JSON `{task_id,status,hint}`（`status` 为运行时返回状态，通常 `running`）。`CountActiveBackgroundTasks >= 4` 时返回错误，提示用 `TaskStop`；同父会话 `(subagent_type,prompt)` 90 秒去重返回已有 task id 与提示；`AgentTool` 改用共享 `agentDedupe` 缓存并传 `Source=AgentSourceTool`。
  - `TaskOutput` schema：`task_id` 必填、`wait_seconds` 整数 0–60 默认 0；调用 `WaitWorker(ctx, taskID, time.Duration(waitSeconds)*time.Second)`；结果 `{task_id,status,result,error,current_tool,tool_calls,duration_ms}`；终态（`completed/failed/killed`）后调用 `AcknowledgeWorker`（错误仅记日志）。
  - `SendMessage` 结果增加 `queued bool`：调用前/后取快照；成功返回 `running/pending` 视为入队返 `queued:true`，无排队返回终态时调用 `AcknowledgeWorker`；保留 killed/failed 拒绝逻辑。
  - `service.WorkerSpawner` adapter：新增字段 `Tasks biz.AgentTaskRepo`；`WaitWorker` 轮询 `Runtime.GetWorker`（100ms 间隔，终态立即返回，超时返回最新快照，找不到返回错误）；`AcknowledgeWorker` 调 `Tasks.AcknowledgeAgentTask`（nil 安全）；`CountActiveBackgroundTasks` 调 `Tasks.CountActiveBackgroundAgentTasks`（nil 返回 0）。`WorkerSpawner.SpawnWorker` 映射 `Description/Source`；`workerToHandle` 复制新字段。
  - `registry.go`：spawner 非空时追加 `NewAgentTaskTool` 与 `NewTaskOutputTool`；`flow/catalog.go` 的 `isControlPlaneTool` 加入 `AgentTask`、`TaskOutput`。
- 测试：`TestAgentTaskTool_*`（schema/保留名/registry/参数/上限/去重/透传 Description+Source+Background/结果含 hint）；`TestTaskOutputTool_*`（等待终态、超时返回 running、非法 wait、找不到、终态触发 ack、running 不 ack）；`TestSendMessageTool_QueuedAndAck`；更新 `fakeSpawner` 实现新 seam 并保持既有 AgentTool 测试；registry 测试工具数量/名称更新；adapter 测试 `WaitWorker` 轮询/超时、`CountActiveBackgroundTasks` 与 `AcknowledgeWorker`。

**Steps:**
- [ ] Step 1: 写工具层与 adapter 测试，更新 `fakeSpawner`（编译失败即第一步红灯）。
- [ ] Step 2: 运行 `go test ./internal/manager/biz/aiops/tools -run 'TestAgentTaskTool|TestTaskOutputTool|TestSendMessageTool|TestAgentTool' -count=1` 与 `go test ./internal/manager/service/aiops -run TestWorkerSpawnerAdapter -count=1`，确认失败。
- [ ] Step 3: 实现共享 dedupe、两个新工具、`SendMessage` 增强、registry/flow catalog 与 adapter 新方法。
- [ ] Step 4: 运行 `go test -race ./internal/manager/biz/aiops/tools ./internal/manager/service/aiops ./internal/manager/service/flow -count=1`，通过。
- [ ] Step 5: Commit `feat(aiops): add background agent task tools`。

### Task 3: Contract 与 v3 runtime 任务生命周期、续跑队列、历史续跑

**Files:**
- Modify: `internal/manager/biz/aiops/runtime/contract/types.go`（`SpawnRequest.Description/Source`、`Worker` 新字段、`EventTaskUpdate`、`TaskSnapshot`、`Event.Task`、`TaskTerminalObserver`）
- Modify: `internal/manager/biz/aiops/runtime/v3/chatruntime/runtime.go`（`Config.Tasks`、`SetTaskObserver`、`Handle` 不改语义）
- Modify: `internal/manager/biz/aiops/runtime/v3/chatruntime/worker.go`
- Tests: `internal/manager/biz/aiops/runtime/v3/chatruntime/runtime_worker_test.go`、新 `worker_task_test.go`；`worker_filter_test.go`/既有 filter 测试

**Interfaces:**
- Produces:
  ```go
  // contract
  const EventTaskUpdate EventType = "task_update"
  type TaskSnapshot struct { TaskID, WorkerSessionID, AgentName, Description, Source, Status string; Background bool; Provider, Model string; StartedAt, EndedAt *time.Time; DurationMs int64; CurrentTool string; ToolCalls int; Error, ResultPreview string }
  type TaskTerminalObserver func(ctx context.Context, task TaskSnapshot)
  // Worker adds: Description, Source, CurrentTool string; ToolCalls int
  // SpawnRequest adds: Description, Source string
  // Event adds: Task *TaskSnapshot
  // v3 Config adds: Tasks biz.AgentTaskRepo
  // v3 Runtime adds: SetTaskObserver(contract.TaskTerminalObserver)
  ```
- 行为：
  - 仅当 `req.Source != ""` 且 `cfg.Tasks != nil` 时在 worker 会话创建后写 `agent_tasks`（`Source`、`Description`、`Background`、`Locale`、`Provider/Model`、`CallerRole` 从 `tenantctx.From(ctx)`、继承的 `UserID/Parent/Root`）；任务写失败则 spawn 失败。系统 spawn（Source 空）不写行。
  - worker 状态机：spawn goroutine 开始 `UpdateAgentTaskRunning`；工具 `tool_start` 更新 `current_tool`/递增 `tool_calls` 并 `UpdateAgentTaskProgress`；终态 `FinishAgentTask`（结果截断 ≤2000 runes 写入 `result_preview`）；`StopWorker` 对 pending 直接标记 killed/finish 并关闭 done channel，对 running cancel 后由 goroutine 落 killed；`snapshotWorker` 复制新字段。
  - 续跑队列：workerState 增加 `inbox []string`（上限 4）、`done chan struct{}`、`toolCalls int`。`SendToWorker`：killed/failed 报错；running/pending 时入队并立即返回；completed 时同步续跑。`run` 循环在当前 `runWorker` 结束后检查 inbox：非空则取队首、`ResetAgentTaskForFollowup`、置 running 并继续；**不得写中间终态、不得发终态事件/通知/observer**；队列清空后才终态、close(done)、emit `task_update`（终态）+ `task_notification`（仅 background），并调用 observer（detached ctx）。
  - 续跑历史：`runWorker` 在持久化当前 user prompt 后从 worker 会话 `ListMessages` 加载历史，`buildEinoHistory` 传入 `GraphInput.History`（保留当前 `UserText`，避免重复）；首次运行历史为空，续跑包含之前 user/assistant/tool 行。
  - 事件：父 emitter 存在时在创建/running/进度/终态发 `Event{Type: EventTaskUpdate, Task: &snapshot}`；`workerToolForwarder` 改为始终注册进度回调（即使 parentEmit 为 nil），再按需转发 tool 事件。
  - 工具过滤：`coordinatorOnlyTools` 加入 `AgentTask`、`TaskOutput`；非 coordinator 一律剔除全部 control-plane 工具（移除 `CanDelegate` 例外），更新 `filterToolsForAgentRole` 注释与测试；worker 不再看到 `AgentTool`。
- 测试（`worker_task_test.go` 内存实现 `biz.AgentTaskRepo`）：
  - `TestSpawnWorkerRecordsTaskLifecycle`：Source 非空写行、running 更新、工具调用更新 current_tool/tool_calls、终态 completed/result_preview、observer 调用一次；Source 空不写行。
  - `TestSendToWorkerQueuedFollowupStaysRunningUntilQueueDrains`：用阻塞工具确保 worker 运行中入队；断言任务保持 running、无终态事件/observer；释放后按 FIFO 完成，最终只有一次终态通知；worker session 历史包含首轮 prompt 与结果。
  - `TestSendToWorkerContinuationIncludesPriorHistory`（更新现有 `TestSendToWorker_Continuation`）：第二次 ChatModel 输入包含首轮 prompt/assistant 内容与新消息。
  - `TestStopWorkerMarksTaskKilled`（pending 与 running 两种）。
  - `TestWorkerFilterStripsAllControlPlaneTools`：即使 `Agent{CanDelegate:true}` 也只得普通工具，不含 `AgentTool`/`AgentTask`/`TaskOutput`/`SendMessage`/`TaskStop`。

**Steps:**
- [ ] Step 1: 扩展 contract 类型并写失败测试（含内存 task repo）。
- [ ] Step 2: 运行 `go test ./internal/manager/biz/aiops/runtime/v3/chatruntime -run 'TestSpawnWorkerRecordsTaskLifecycle|TestSendToWorkerQueued|TestStopWorkerMarksTaskKilled' -count=1` 失败。
- [ ] Step 3: 实现 v3 worker/runtime 生命周期、队列循环、历史续跑、事件、过滤与 `SetTaskObserver`。
- [ ] Step 4: `go test -race ./internal/manager/biz/aiops/runtime/v3/chatruntime ./internal/manager/biz/aiops/runtime -count=1` 通过。
- [ ] Step 5: Commit `feat(aiops): track worker tasks and queue follow-ups in v3 runtime`。

### Task 4: v2 runtime 对齐任务生命周期与续跑队列

**Files:**
- Modify: `internal/manager/biz/aiops/runtime/v2/chatruntime/runtime.go`、`worker.go`
- Tests: `internal/manager/biz/aiops/runtime/v2/chatruntime/runtime_worker_test.go`、新 `worker_task_test.go`

**Interfaces:**
- Consumes Task 3 的 contract 与行为；v2 `Config.Tasks biz.AgentTaskRepo`、`SetTaskObserver` 与方法签名同 v3；不引用 v3 包（通过 `isolation_test`）。

**Steps:**
- [ ] Step 1: 在 v2 包复制 v3 对应测试（包名/类型 v2），至少覆盖 `TestSpawnWorkerRecordsTaskLifecycle`、`TestSendToWorkerQueuedFollowupStaysRunning`、`TestSendToWorkerContinuationIncludesPriorHistory`、`TestWorkerFilterStripsAllControlPlaneTools`。
- [ ] Step 2: 运行 `go test ./internal/manager/biz/aiops/runtime/v2/chatruntime -run 'Task|Queued|ContinuationIncludesPriorHistory|FilterStripsAll' -count=1` 确认失败。
- [ ] Step 3: 对齐 v2 `worker.go` 的 task 记录、队列循环、历史加载、事件、过滤与 observer。
- [ ] Step 4: `go test -race ./internal/manager/biz/aiops/runtime/v2/chatruntime ./internal/manager/biz/aiops/runtime -count=1` 通过（含隔离测试）。
- [ ] Step 5: Commit `feat(aiops): align v2 worker task lifecycle`。

### Task 5: 合成任务通知回合（无 user 消息）与 `task_notice` 历史回放

**Files:**
- Modify: `internal/manager/biz/aiops/runtime/contract/types.go`（`RequestTrigger`、`Request.Trigger`、`Request.AnchorMessage`）
- Modify: `internal/manager/biz/aiops/runtime/v2/chatruntime/runtime.go`、`v3/chatruntime/runtime.go`（`Handle` 与 `buildEinoHistory`）
- Modify: `internal/manager/data/aiops/store/context.go`（`BeginContextTurn` 锚点识别 `task_notice`）
- Tests: `internal/manager/biz/aiops/runtime/v2/chatruntime/runtime_test.go`、`v3/chatruntime/runtime_test.go`、`internal/manager/data/aiops/store/context_test.go`

**Interfaces:**
- Produces:
  ```go
  type RequestTrigger string
  const TriggerUser RequestTrigger = ""
  const TriggerTaskNotice RequestTrigger = "task_notice"
  // Request adds: Trigger RequestTrigger; AnchorMessage *aiopsmodel.Message
  ```
- `Handle` 行为（v2/v3 一致）：
  - `TriggerTaskNotice` 时要求 `req.AnchorMessage != nil && req.AnchorMessage.ID != ""`，且锚点属于当前会话、`role=system`、`kind=task_notice`，否则返回 invalid 错误；
  - 跳过 mention 解析、`tryApplyConfirmedConfigDraft`、`resolveTurn` 澄清与用户消息持久化；权限/版本/owner 校验保持不变；
  - 历史加载以锚点消息为当前行（`BeginContextTurn`/`ContextHistory` 或 `ListMessages`），`buildEinoHistory` 将 `role=system && kind=task_notice` 转成 `schema.UserMessage`，其他消息规则不变；`GraphInput.UserText` 为空、`History` 包含通知；turnPlan 固定 Act 分支用于动态边界；
  - 上下文 turn/checkpoint/usage 锚点 ID 使用 `AnchorMessage.ID`；助手回复照常持久化，emit 可为 nil。
- `store.ContextHistory`/`BeginContextTurn`：`BeginContextTurn` 的“最新用户回合”查询改为 `role='user' OR (role='system' AND kind='task_notice')`，其余保存逻辑复用 `context_turn`。
- 测试：
  - v3/v2 `TestHandle_TaskNoticeTurnDoesNotPersistUserMessage`：seed 会话 + `task_notice` 行，调用 Handle（TriggerTaskNotice + AnchorMessage），断言消息表没有新增 user 行、只有一条新 assistant 行；ChatModel 输入含 system prompt + 通知以 user-role 回放；若无 Session 历史上下文则正常返回。
  - `TestHandle_TaskNoticeRejectsForeignOrWrongKindAnchor`（跨会话或非 task_notice/非 system 错误）。
  - `TestBuildEinoHistory_MapsTaskNoticeToUserRole`（v3/v2）。
  - store `TestBeginContextTurnAcceptsTaskNoticeAnchor`（普通 system 行不匹配、task_notice 匹配）。

**Steps:**
- [ ] Step 1: 写 contract 字段和上述失败测试。
- [ ] Step 2: 运行 `go test ./internal/manager/biz/aiops/runtime/v3/chatruntime ./internal/manager/biz/aiops/runtime/v2/chatruntime ./internal/manager/data/aiops/store -run 'TaskNotice|BeginContextTurnAccepts' -count=1` 失败。
- [ ] Step 3: 实现 v3/v2 Handle 分支、buildEinoHistory 映射与 BeginContextTurn 查询更新。
- [ ] Step 4: `go test -race ./internal/manager/biz/aiops/runtime/v2/chatruntime ./internal/manager/biz/aiops/runtime/v3/chatruntime ./internal/manager/data/aiops/store -count=1` 通过。
- [ ] Step 5: Commit `feat(aiops): add synthetic task-notice turns`。

### Task 6: Service Agent Map 查询、停止任务与删除会话清理

**Files:**
- Modify: `internal/manager/service/aiops/service.go`（Service 字段/setter、DeleteSession）
- Create: `internal/manager/service/aiops/agent_tasks.go`、`agent_tasks_test.go`
- Tests: 同目录服务测试（fake SessionRepo/AgentTaskRepo/Worker controller）

**Interfaces:**
- Produces:
  ```go
  type AgentWorkerController interface { StopWorker(ctx context.Context, workerID string) error }
  type AgentMap struct { Session *model.Session; Tasks []*model.AgentTask }
  func (s *Service) SetAgentTaskRuntime(rt AgentWorkerController, tasks biz.AgentTaskRepo)
  func (s *Service) GetAgentMap(ctx context.Context, caller Caller, sessionID string) (*AgentMap, error)
  func (s *Service) StopAgentTask(ctx context.Context, caller Caller, sessionID, taskID string) (*model.AgentTask, error)
  ```
  - `GetAgentMap` 先 `GetSession` 校验归属，再 `ListAgentTasksByParent(ctx, sessionID, 100)`；未装配仓库返回 `errs.ErrNotWiredYet`。
  - `StopAgentTask`：先 `GetSession` 校验会话归属；`GetAgentTask` 并要求 `ParentSessionID != nil && *ParentSessionID == sessionID` 否则 `errs.ErrNotFound`；任务终态直接返回；活动任务调用 `rt.StopWorker` 后返回最新任务快照（可能仍 running 直到 worker unwind，客户端轮询）；未装配返回 `ErrNotWiredYet`。
  - `DeleteSession`：删除前停止该会话所有 `pending/running` 任务（controller 非 nil 时）并取消当前回合 `cancels[sessionID]`（若存在）；随后 `sessions.DeleteSession`（store 级联删任务）。停止失败记录日志但继续删除会话。
- 测试：
  - `TestGetAgentMapOwnershipAndLimit`（owner 成功、非 owner/不存在 ErrNotFound、传 limit=100、未装配 ErrNotWiredYet）。
  - `TestStopAgentTaskRejectsForeignSessionAndUser`（错误会话 id/不存在/其他用户均 ErrNotFound，controller 不被调用）。
  - `TestStopAgentTaskActiveVsTerminal`（active 调 controller 并返回刷新；terminal 不调 controller）。
  - `TestDeleteSessionStopsActiveTasks`（活跃任务被停止、取消当前回合、调用 DeleteSession；不影响其他会话任务）。

**Steps:**
- [ ] Step 1: 写失败测试与 fake controller/task repo。
- [ ] Step 2: 运行 `go test ./internal/manager/service/aiops -run 'TestGetAgentMap|TestStopAgentTask|TestDeleteSessionStopsActiveTasks' -count=1` 失败。
- [ ] Step 3: 实现服务方法、setter 与 DeleteSession 清理。
- [ ] Step 4: `go test -race ./internal/manager/service/aiops -count=1` 通过。
- [ ] Step 5: Commit `feat(aiops): expose agent task map and stop service`。

### Task 7: 后台任务完成收口调度与用户回合抢占

**Files:**
- Create: `internal/manager/service/aiops/task_wake.go`、`task_wake_test.go`
- Modify: `internal/manager/service/aiops/service.go`（runChat 入口 flush/defer、Cancel 处理、新增 `OnTaskTerminal`、wake 状态字段）
- Modify: `internal/manager/biz/aiops/runtime/v3/chatruntime/runtime.go`、`v2/chatruntime/runtime.go`（仅确保 observer 可设置；正式挂线在 Task 9）

**Interfaces:**
- Produces:
  ```go
  // Service adds:
  func (s *Service) OnTaskTerminal(ctx context.Context, task contract.TaskSnapshot)
  // internals used by tests (same package):
  var taskWakeDebounce = time.Second // tests override
  func (s *Service) flushTaskNotices(ctx context.Context, sessionID string, at time.Time) ([]*model.Message, error)
  func (s *Service) scheduleTaskWake(sessionID string)
  func (s *Service) tryWakeTaskSession(sessionID string)
  func (s *Service) runTaskNoticeTurn(ctx context.Context, sessionID string) error
  ```
- 行为（按 spec §4）：
  - `OnTaskTerminal` 重新加载任务行；仅在 `background && parent_session_id != nil && status IN ('completed','failed') && !acknowledged && notified_at == nil` 时置 session 待唤醒并 `scheduleTaskWake`；`killed`/`interrupted`/已消费/无父会话忽略。
  - `tryWakeTaskSession`：若本会话有活动回合（`cancels` 中有）则保留待唤醒并返回（回合结束触发）；若 `CountActiveBackgroundAgentTasks > 0` 则等待（不通知、不唤醒，由最后一个终态回调再次触发）；获取全局 wake 信号量（cap 4，拿不到则短延迟重排）；`flushTaskNotices` 为 `ListPendingTaskNotices` 中每个任务追加 `chat_messages`：仅设置 `SessionID`、`Role=system`、`Kind=task_notice`、`Content`、`CreatedAt`；`Content` 按 `task.Locale`（`en` 前缀用英文，其余中文）包含 task_id、agent_name、description、status、result_preview 以及“调用 TaskOutput(task_id=...) 获取完整结果，整合后回复用户，不要重复派发”；追加后调用 `MarkAgentTaskNotified`（幂等，返回 false 跳过并记录日志）；无新通知则返回；取最后一条通知作为 anchor，构造 `tenantctx.Tenant{UserID: sess.UserID, Role: role}`，`role`/`locale` 取最近任务行 `CallerRole`/`Locale`（为空回落 `user`/空）；使用父会话存储的 `Provider/Model/ReasoningEffort`（为空时回落任务值），调用 `s.runtime.Handle`，Request：`Trigger=contract.TriggerTaskNotice`、`AnchorMessage=anchor`、`SessionID`、`UserID`、`Role`、`Provider`、`Model`、`ReasoningEffort`、`Locale`、`Emit=nil`；注册/注销 `cancels[sessionID]` 使其可被 StopSession/用户抢占取消；失败只记录日志，不重试（`notified_at` 已置位）。
  - 用户优先：`runChat` 在加载历史/启动用户回合前调用 `flushTaskNotices`（若有待处理任务则先落库通知并置 `notified_at`），并清除待唤醒标记；若收口回合正在运行，沿用 `registerCancel` 取消它再启动用户回合；`runChat` 的 defer 调用 `scheduleTaskWake` 处理回合期间新完成的终态任务。
  - 全局收口并发上限 4；所有 goroutine 有退出/超时路径；不使用每会话之外的共享可变状态，`wakeMu` 保护 map。
- 测试（fake `contextStore` 可记录消息、fake RuntimeHandler 记录 Request、fake controller/repo；测试中 `taskWakeDebounce = 10 * time.Millisecond`）：
  - `TestOnTaskTerminalWaitsForAllBackgroundTasks`：一个任务 terminal 且 `CountActive=1` 时不产生通知/回合；第二个 terminal 且 `CountActive=0` 后一次回合，通知覆盖两任务（按创建顺序）。
  - `TestTaskWakeCoalescesAndIsIdempotent`：多任务同批终态只跑一个回合；重放同一终态回调不新增通知/回合。
  - `TestUserTurnPreemptsPendingWakeAndFlushesNotices`：去抖窗口内启动用户 `runChat`，断言通知先于用户消息落库且历史包含，用户回合后不再自动收口；收口回合运行中用户发消息取消收口回合。
  - `TestTaskWakeSkipsKilledInterruptedAndAcknowledged`：三类任务均不通知/不唤醒。
  - `TestTaskWakeFailureDoesNotRetry`：runtime.Handle 报错后 `notified_at` 保留、再次触发不重试。
  - `TestTaskWakeTurnRequestShape`：Request Trigger/Anchor/Role/UserID/Provider/Model/ReasoningEffort/Locale 正确，且没有新增 user 消息。
  - `TestTaskWakeGlobalConcurrencyCap`：4 个会话收口占满后第 5 个等待并最终执行（fake Handle 阻塞控制）。

**Steps:**
- [ ] Step 1: 写 fake 与失败测试，确认无法编译/失败。
- [ ] Step 2: 运行 `go test ./internal/manager/service/aiops -run 'TestOnTaskTerminal|TestTaskWake|TestUserTurnPreempts' -count=1` 失败。
- [ ] Step 3: 实现 wake 调度、通知落库、runChat 抢占与合成回合调用。
- [ ] Step 4: `go test -race ./internal/manager/service/aiops -count=1` 通过（避免数据竞争，重点检查 `wakeMu`）。
- [ ] Step 5: Commit `feat(aiops): wake coordinator when background tasks settle`。

### Task 8: HTTP / Proto / SSE 契约

**Files:**
- Modify: `api/manager/aiops/v1/aiops.proto`（RPC、AgentTask/GetAgentMap/StopAgentTask 消息、`ChatMessage.kind`）
- Generated: `api/gen/manager/aiops/v1/*`（仅通过 `make proto`）
- Modify: `internal/manager/biz/aiops/chatprotocol/types.go`（`EventTaskUpdate`、`AgentTaskEvent`、`Event.Task`）
- Modify: `internal/manager/service/aiops/service.go`（`translateRuntimeEvent` 映射 ev.Task，`runGraph` 不涉及；`ListMessages` 不需改）
- Modify: `internal/manager/server/aiops/http.go`（路由、`AIOpsService` 接口、`messageDTO.Kind`、SSE 映射）
- Create: `internal/manager/server/aiops/agent_map.go`、`agent_map_test.go`
- Modify: `internal/manager/server/aiops/http_test.go`（fakeService 新方法、SSE 测试）

**Interfaces:**
- Proto（字段名/JSON 名与 spec 一致）：
  ```proto
  rpc GetAgentMap(GetAgentMapRequest) returns (GetAgentMapResponse);
  rpc StopAgentTask(StopAgentTaskRequest) returns (StopAgentTaskResponse);
  message AgentTask { string task_id=1; string worker_session_id=2; string agent_name=3; string description=4; string status=5; bool background=6; string source=7; google.protobuf.Timestamp started_at=8; google.protobuf.Timestamp ended_at=9; int64 duration_ms=10; string error=11; string result_preview=12; string current_tool=13; uint32 tool_calls=14; string provider=15; string model=16; }
  message GetAgentMapRequest { string session_id=1 [json_name="session_id"]; }
  message GetAgentMapResponse { ChatSession session=1 [json_name="session"]; repeated AgentTask tasks=2 [json_name="tasks"]; }
  message StopAgentTaskRequest { string session_id=1 [json_name="session_id"]; string task_id=2 [json_name="task_id"]; }
  message StopAgentTaskResponse { AgentTask task=1 [json_name="task"]; }
  // ChatMessage add: string kind = 13 [json_name="kind"];
  ```
- HTTP：`GET /v1/chat/sessions/{id}/agents` 返回 `{session: sessionDTO, tasks: []agentTaskDTO}`；`POST /v1/chat/sessions/{id}/agents/{taskID}/stop` 返回 `{task: agentTaskDTO}`；DTO 字段同 proto，`duration_ms` 由 `started_at/ended_at` 计算（无终态为 0），`tasks` 按服务返回顺序。`messageDTO` 增加 `kind` 并映射 `model.Message.Kind`。`AIOpsService` 接口增加 `GetAgentMap`、`StopAgentTask`。
- SSE：`chatprotocol.EventTaskUpdate = "task_update"`；`AgentTaskEvent` 字段同 API 快照；`translateRuntimeEvent` 复制 `ev.Task`；`eventName` 映射 `task_update`；`eventPayload` 序列化 task 字段；`task_notification` 保持原样。
- 测试：
  - `TestGetAgentMapHTTPShapeAndAuth`：owner 200 字段断言/任务排序/时区；非 owner 404；未装配 503？按 errs 映射。
  - `TestStopAgentTaskHTTP`：200 返回 task；跨会话/不存在 404。
  - `TestMessageDTOIncludesKind`（`task_notice` 在 `GET /messages` 返回）。
  - `TestSSEEventTaskUpdateMapping`（eventName/eventPayload）与 handler SSE 流事件透传（若现有 http_test 有 SSE harness）。
  - `TestProtoGeneratedAgentMapMessages`：编译期/生成字段断言或使用 `buf lint` 步骤替代。

**Steps:**
- [ ] Step 1: 修改 proto，写 handler/DTO/SSE 失败测试（fakeService 增方法）。
- [ ] Step 2: 运行 `go test ./internal/manager/server/aiops -run 'TestGetAgentMap|TestStopAgentTask|TestMessageDTOIncludesKind|TestSSEEventTaskUpdate' -count=1` 失败。
- [ ] Step 3: 实现 chatprotocol 事件、service 翻译、handler 路由/DTO、message kind 映射与 SSE 映射。
- [ ] Step 4: 运行 `make proto`，检查生成差异；运行 `cd api && buf lint --config '{"version":"v2","lint":{"use":["STANDARD"],"except":["PACKAGE_DIRECTORY_MATCH"]}}' --path manager/aiops/v1/aiops.proto`；运行 `go test -race ./internal/manager/server/aiops ./internal/manager/service/aiops -count=1` 通过。
- [ ] Step 5: Commit `feat(aiops): expose agent map APIs and task events`（包含生成代码）。

### Task 9: 装配接线、提示词与 worker 快照对齐

**Files:**
- Modify: `cmd/nexus-hilbert/bootstrap_runtime.go`、`runtime_builder.go`、`runtime_builder_v2.go`
- Modify: `internal/manager/service/aiops/runtime_adapters.go`、`runtime_v2_adapter.go`
- Modify: `internal/manager/service/aiops/prompt.go`、`internal/manager/biz/aiops/runtime/v3/chatruntime/system_prompt.go`、`v2/chatruntime/system_prompt.go`
- Tests: `internal/manager/service/aiops/coordinator_tools_test.go`、`internal/manager/biz/aiops/runtime/v3/chatruntime/system_prompt_test.go`（v2 对应测试）、`cmd/nexus-hilbert` 相关编译/测试

**Interfaces:**
- `buildAIOpsRuntime` 与 `buildV2AIOpsRuntime` 增加参数 `tasks managerbizaiops.AgentTaskRepo`，Config 传 `Tasks: tasks`；`bootstrap_runtime.go` 两处调用传 `aiops.aiopsRepo`。
- `bootstrap_runtime.go`：
  - `SetWorkerSpawner(managersvcaiops.WorkerSpawner{Runtime: aiopsRuntime, Tasks: aiops.aiopsRepo}, ...)`；
  - `wrappedCoord` 与 `v2Coord` 增加 `NewAgentTaskTool(...)`（`coordDepsFast`）与 `NewTaskOutputTool(...)`（`coordDepsDispatch`，覆盖最长 60s 等待）；
  - `aiopsSvc := New(...)` 后调用 `aiopsSvc.SetAgentTaskRuntime(aiopsRuntime, aiops.aiopsRepo)`；通过外层已保存的 runtime 指针挂 observer：`if chatRT != nil { chatRT.SetTaskObserver(aiopsSvc.OnTaskTerminal) }`、`if chatV2 != nil { chatV2.SetTaskObserver(aiopsSvc.OnTaskTerminal) }`（`rt` 是块内局部变量，离开构建块后不可用）。
- `runtime_v2_adapter.go` 的 `v2WorkerSnapshot` 与 `runtime_adapters.go` 的 `workerToHandle` 复制 `Description/Source/CurrentTool/ToolCalls/StartedAt/EndedAt`。
- 提示词：`BasePrompt` 说明 `AgentTool` 同步单专家、`AgentTask` 后台/并行派发（一轮可发多个）、`TaskOutput` 等待/查询、`SendMessage` 续跑、`TaskStop` 取消、不要把 task_id 当终答；`buildAgentCatalog` 文案同步提到 `AgentTask`/并行分析；保留既有“简单问题不派专家”约束。
- 测试：`coordinator_tools_test.go` 断言新提示词包含 `AgentTask`/`TaskOutput` 且不要求所有工具都走 `AgentTool`；system_prompt 测试断言 catalog 文案；`go test ./cmd/nexus-hilbert ./internal/manager/service/aiops ./internal/manager/biz/aiops/runtime/... -run 'Prompt|Catalog|Coordinator|Build|Wiring' -count=1` 与编译 `go build ./cmd/nexus-hilbert`。

**Steps:**
- [ ] Step 1: 更新测试断言新提示词/快照字段，写失败断言。
- [ ] Step 2: 运行对应测试确认失败。
- [ ] Step 3: 实现 builder 参数/Config.Tasks、bootstrap 工具注册与 observer 挂线、adapter 字段复制、提示词与 catalog 更新。
- [ ] Step 4: 运行 `go test -race ./internal/manager/service/aiops ./internal/manager/biz/aiops/runtime/v2/chatruntime ./internal/manager/biz/aiops/runtime/v3/chatruntime ./cmd/nexus-hilbert -count=1` 与 `go build ./cmd/nexus-hilbert` 通过。
- [ ] Step 5: Commit `feat(aiops): wire background tasks and agent map`。

### Task 10: 前端 API 类型、请求函数与 SSE 任务事件

**Files:**
- Modify: `web/src/api/chat.ts`
- Tests: `web/src/api/chat.test.ts`（扩展）

**Interfaces:**
- Produces:
  ```ts
  export type AgentTaskStatus = 'pending' | 'running' | 'completed' | 'failed' | 'killed' | 'interrupted';
  export type AgentTask = { task_id: string; worker_session_id: string; agent_name: string; description: string; status: AgentTaskStatus; background: boolean; source: string; started_at?: string; ended_at?: string; duration_ms: number; error?: string; result_preview?: string; current_tool?: string; tool_calls: number; provider?: string; model?: string; };
  export type AgentMap = { session: ChatSession; tasks: AgentTask[] };
  export function getAgentMap(sessionId: string | number, signal?: AbortSignal): Promise<AgentMap>;
  export function stopAgentTask(sessionId: string | number, taskId: string): Promise<{ task: AgentTask }>;
  // ChatMessage.kind: 'tool_card' | 'task_notice'（保留可选）
  // StreamCallbacks add: onTaskEvent?: (event: TaskStreamEvent) => void;
  export type TaskStreamEvent = { type: 'task_update'; task: AgentTask } | { type: 'task_notification'; task_id: string; status: string };
  ```
- `dispatchFrame` 处理 `task_update` 与 `task_notification`：均调用 `onTaskEvent`（payload 原样/最小字段），其余事件回调不变。
- 测试：`chat.test.ts` 断言 `getAgentMap` 路径/编码与 `stopAgentTask` 路径；`streamMessage` 用 mock fetch 的 ReadableStream 分别发送 `event: task_update` 与 `event: task_notification` 帧触发 `onTaskEvent` 而不破坏现有 `tool_start`/`done`；`ChatMessage` 类型接受 `kind:'task_notice'` 编译通过。

**Steps:**
- [ ] Step 1: 写失败测试（`cd web && npm test -- src/api/chat.test.ts` 预期失败）。
- [ ] Step 2: 实现类型、API 函数与 SSE 分发。
- [ ] Step 3: 运行 `cd web && npm test -- src/api/chat.test.ts` 通过。
- [ ] Step 4: `cd web && npm run typecheck` 通过（若全局类型暂未接入，先只验证新增类型）。
- [ ] Step 5: Commit `feat(web): add agent task API and stream events`。

### Task 11: 前端 `ChatInput` 任务芯片与 `AgentMapModal`

**Files:**
- Create: `web/src/components/AgentMapModal.tsx`、`AgentMapModal.test.tsx`
- Modify: `web/src/components/ChatInput.tsx`、`ChatInput.test.tsx`
- Modify: `docs/design/frontend-design-language.md`（仅当新增公共规则时；否则不改）

**Interfaces:**
- `ChatInput` Props 增加：
  ```ts
  agentTasks?: { activeCount: number; totalCount: number; onOpen(): void };
  ```
  在 `ChatActionsMenu` 之后、模型选择器之前渲染按钮；`totalCount <= 0` 不渲染；`activeCount > 0` 显示活动状态点 + `activeCount`（`N tasks` / `N 个任务`），否则中性状态点 + `totalCount`；`aria-haspopup="dialog"`、`aria-label` 含任务数、复用 `Button` 样式与焦点环。
- `AgentMapModal` Props：
  ```ts
  export type AgentMapModalProps = {
    open: boolean; onClose(): void; sessionId: string;
    session?: ChatSession | null; map?: AgentMap | null;
    loading?: boolean; error?: string; onRetry?(): void;
    onStop?(taskId: string): Promise<void>;
    onLocate?(task: AgentTask): void;
  };
  ```
  使用 `Modal size="md"`；主助理卡片显示 `session.title`、`provider/model`（空显示“继承默认/默认模型”，复用现有 i18n/模型标签）、`context_usage` 已用 token（无数据不展示）；任务列表按“活动优先，其次创建时间”排序；卡片显示状态点+状态文案、`description || agent_name`、persona、运行中每秒本地计时、`current_tool`/`tool_calls`、后台/同步标记；点击展开：调用 `getMessages(worker_session_id)` 展示步骤（复用 `workerStep` 渲染样式或现有工具摘要组件）、`result_preview`/`error`、运行中 `停止任务` 按钮（调用 `onStop`，请求中禁用，失败保留展开并显示错误）、可选“在对话中查看”调用 `onLocate`。空态 `当前会话没有智能体任务`/`No agent tasks in this session`；错误态显示 `onRetry`。
- 测试：
  - `ChatInput.test.tsx`：无任务隐藏；活动任务显示活动数与点击回调；终态任务显示总数与中性状态；可访问名称；窄屏结构不溢出（className 仅辅助，真实布局在 Task 13 浏览器验收）。
  - `AgentMapModal.test.tsx`：主/任务卡片信息与排序；展开后 `getMessages` 调用与步骤渲染；运行中计时（fake timers）；停止按钮调用/禁用/失败提示；空态、错误重试；中英文 `setLocale`；长文本不丢失。

**Steps:**
- [ ] Step 1: 写两个组件测试，运行 `cd web && npm test -- src/components/ChatInput.test.tsx src/components/AgentMapModal.test.tsx` 确认失败。
- [ ] Step 2: 实现芯片与弹窗组件。
- [ ] Step 3: 运行上述测试通过。
- [ ] Step 4: Commit `feat(web): add agent map modal and task chip`。

### Task 12: ChatThread 接入、轮询 Hook、`task_notice` 渲染与任务定位

**Files:**
- Create: `web/src/hooks/useAgentMap.ts`、`web/src/hooks/useAgentMap.test.ts`
- Modify: `web/src/pages/ChatThread.tsx`
- Modify: `web/src/components/MessageBubble.tsx`、`MessageBubble.test.tsx`（`task_notice` 渲染与工具卡片定位）
- Create: `web/src/pages/ChatThread.agentMap.test.tsx`（若渲染整页成本高，至少测试 `useAgentMap` + 关键子组件；ChatThread 集成断言通过 hook spy/mock 子组件）
- Modify: `web/src/api/chat.ts` 的 `ChatMessage.kind`（Task 10 已加）

**Interfaces:**
- Produces:
  ```ts
  // web/src/hooks/useAgentMap.ts
  export function useAgentMap(
    sessionId: string | undefined,
    opts?: { enabled?: boolean; pollOpen?: boolean; refreshKey?: string | number },
  ): {
    map?: AgentMap; loading: boolean; error?: string;
    activeCount: number; totalCount: number;
    refresh(): void;
    stopTask(taskId: string): Promise<void>;
  };
  ```
  - 初始/会话切换/`refreshKey` 变化时拉取；存在 `activeCount > 0` 或 `pollOpen` 且页面可见时每 2s 轮询；无活动且弹窗关闭时停止轮询；请求使用 AbortController + 请求序号忽略过期响应；`stopTask` 调 `stopAgentTask` 后立即 refresh，失败抛出并保留当前数据。
- `ChatThread`：
  - 用 `useAgentMap(sessionId, { pollOpen: agentMapOpen, refreshKey: messageRefreshKey })`；`streamMessage` 传入 `onTaskEvent: () => agentMap.refresh()`（去抖），`onDone`/消息刷新后执行一次 refresh；`ChatInput` 传 `agentTasks={ totalCount>0 ? { activeCount, totalCount, onOpen: () => setAgentMapOpen(true) } : undefined }`；渲染 `AgentMapModal`，`onStop={agentMap.stopTask}`，`onRetry={agentMap.refresh}`。
  - 任务定位：ChatThread 维护 `focusTaskId`，`onLocate(task)` 查找当前消息中 `AgentTool`/`AgentTask`/`SendMessage` 工具调用关联的 task id（helper 放 `web/src/lib/workerTurn.ts` 或新 `agentTaskId` helper），滚动到对应消息并传给 `MessageBubble.focusTaskId`；`ToolCallSummaryBlock` 对匹配 task id 的卡片自动展开（增加 prop `focusTaskId?` 与 `useEffect` 展开，不改变其他卡片交互）。
  - `task_notice` 消息：`MessageBubble` 在 `role==='system' && kind==='task_notice'` 时渲染中性/弱化系统通知行（不渲染为用户气泡或工具卡；保留内容与本地化文案），不破坏工具/审批/Operation 分支。
- 测试：
  - `useAgentMap.test.ts`：初始加载、错误态保留旧数据、活动任务 2s 轮询、终态且弹窗关闭停止轮询、弹窗打开时终态继续轮询、页面不可见暂停、过期响应丢弃、stopTask 成功后 refresh 且失败透传。
  - `MessageBubble.test.tsx`：`task_notice` 渲染为系统通知而非 `task_completed`/用户气泡；`focusTaskId` 自动展开匹配的 `AgentTool`/`AgentTask` 工具卡。
  - `ChatThread.agentMap.test.tsx`：用 mock hook/API 验证 `ChatInput` 收到任务计数、打开弹窗、`onTaskEvent` 触发 refresh、停止任务后刷新；如整页依赖过多可 mock `ChatLayout` 所需 hooks，但不使用 JSDOM/className 证明自适应（自适应由 Task 13 浏览器测试证明）。

**Steps:**
- [ ] Step 1: 写 hook、MessageBubble 与 ChatThread 集成失败测试；`cd web && npm test -- src/hooks/useAgentMap.test.ts src/components/MessageBubble.test.tsx src/pages/ChatThread.agentMap.test.tsx` 失败。
- [ ] Step 2: 实现 hook、ChatThread 接入、`task_notice` 渲染与定位 props。
- [ ] Step 3: 运行上述测试通过；`npm run typecheck` 通过。
- [ ] Step 4: Commit `feat(web): integrate agent map into chat`。

### Task 13: 端到端/浏览器验收与全量验证

**Files:**
- Create/Modify: `tests/e2e/agent_tasks_test.go`
- Create: `web/e2e/agent-map.spec.ts`（可用路由 mock 保证视觉/响应式可重复）
- Modify (if needed): `web/e2e/README.md` 或输出说明

**测试与验收：**
- E2E（FakeLLM，`tests/e2e/agent_tasks_test.go`）：
  - `TestAgentTasks_BackgroundFanoutAndWake`：协调者同轮调用两个 `AgentTask`（或一个同步 `AgentTool` + 一个 `AgentTask`）→ 返回后 `/api/v1/chat/sessions/{id}/agents` 可见任务状态 → 等待所有完成 → 通知写入历史并自动触发一轮协调者收口回复；断言 `/messages` 无额外伪 user 消息、通知 kind 存在、助手最终回复包含整合结果。
  - `TestAgentTasks_StopSkipsWake`：运行中任务调用 `POST .../agents/{task_id}/stop` → 状态 `killed`、不触发自动收口。
  - `TestAgentTasks_AuthAndIsolation`：另一普通用户访问/停止返回 404；不存在会话 404。
  - `TestAgentTasks_DeleteSessionStopsWorkers`：删除会话后任务行清理、运行中 worker 停止、不再产生收口通知。
- 真实浏览器（Playwright，`web/e2e/agent-map.spec.ts`）：使用路由 mock 或测试环境，覆盖芯片三态（无任务隐藏、活动高亮计数、终态保留总数）、弹窗主卡片/任务列表/展开步骤/停止按钮/`task_notice` 行；在 390/768/1280/1920px、light/dark、中英文下断言无横向溢出、长标题/长错误不破版、键盘可打开/关闭/展开/停止；保存截图到 `output/playwright/agent-map/`。若当前环境无法启动完整应用或 Playwright 依赖不可用，必须在交付说明中如实写明未完成项，不能声称已验收。
- 全量命令（按 AGENTS.md 验证入口，影响面扩大时执行）：
  - `go test -race ./internal/manager/data/aiops/store ./internal/manager/biz/aiops/... ./internal/manager/service/aiops ./internal/manager/server/aiops ./internal/manager/service/flow -count=1`
  - `go test ./...`
  - `make arch-lint`
  - `make proto`（确认无额外差异）与 `cd api && buf lint --config '{"version":"v2","lint":{"use":["STANDARD"],"except":["PACKAGE_DIRECTORY_MATCH"]}}' --path manager/aiops/v1/aiops.proto`
  - `cd web && npm test -- src/api/chat.test.ts src/components/ChatInput.test.tsx src/components/AgentMapModal.test.tsx src/components/MessageBubble.test.tsx src/hooks/useAgentMap.test.ts src/pages/ChatThread.agentMap.test.tsx`
  - `cd web && npm run build && npm run lint`
  - `go test ./tests/e2e -run TestAgentTasks -count=1`（按仓库 E2E 入口/环境要求；使用隔离数据并清理）
  - `cd web && npx playwright test e2e/agent-map.spec.ts`
- 交付前检查 `git diff --check`；按贡献指南整理验证结果，未覆盖的平台/环境如实说明。

**Steps:**
- [ ] Step 1: 编写 E2E 与 Playwright 测试，先运行确认缺少实现/断言失败（若实现已完成，至少确认测试有效）。
- [ ] Step 2: 运行全部上述验证命令，修复失败并重复运行至通过。
- [ ] Step 3: 人工/自动化查看 light/dark 截图，检查芯片/弹窗与受影响聊天页面（长名称、多任务、窄屏、键盘）。
- [ ] Step 4: `git add tests/e2e/agent_tasks_test.go web/e2e/agent-map.spec.ts`（及必要修复文件）并提交 `test(aiops): cover background agent tasks and agent map`；确认 `git status` 干净。
