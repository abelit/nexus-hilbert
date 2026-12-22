# RFC-012 CMDB 投影核心 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 实现 RFC-012 的 CMDB 侧最小投影基础：属性所有权、外部身份映射、投影账本、幂等且带 `observed_at` 单调校验的 Projection API，以及仅机器身份可写的 HTTP 入口。

**Architecture:** 在 `internal/cmdb` 内新增投影模型和 `data/ci/store` 的投影仓储；`biz/ci` 负责模型解析、所有权校验、canonical key 和批次幂等；HTTP 层暴露 `POST /v1/cmdb/projection/v1/batches`，通过现有 `auth` + `authscope` 机器 JWT 鉴权。所有 CI 写入仍走现有 EAV/value 事务路径，不新增数据库迁移框架。

**Tech Stack:** Go、chi、GORM（SQLite 测试、MySQL 兼容）、现有 `internal/pkg/auth`/`authscope`/`apiscope`。

**Spec:** `docs/rfc/RFC-012-infra-cmdb-controlled-projection.md`

## Global Constraints

- 数据库 schema 只通过 GORM AutoMigrate 与 `internal/cmdb/data/migrate.go`（`dbx.RunMigrationsLocked`）管理；不得新增独立 SQL 迁移文件或迁移命令。
- manager 不得 import `internal/cmdb`，也不得直接写 `c_*` 表；本轮所有写入只发生在 CMDB 服务内。
- 保持已有 HTTP 路径、状态码和错误结构；新路由只做加法，并同步更新 `routes.golden`、`api_catalog.json`、authscope 与契约测试。
- 投影只能写入 `source_owned` 字段；`curated`、`observed`、`system` 字段及密码/link/file/计算属性必须拒绝或不可被投影写入。
- 不使用 hostname/IP/显示名作为身份；canonical key 必须是确定性、不可变的 `source_system:source_entity_type:source_id`，且长度不超过 `MaxIndexedTextLen`（128）。
- 不得在日志、错误或账本中记录凭据、token、密码等敏感信息。
- 每个任务结束运行对应包的 `go test -race`，提交使用英文 Conventional Commits。
- 本计划只覆盖 RFC-012 的 CMDB 投影核心；manager 同步读模型、connector、关系白名单同步和 AIOps 接入由后续计划实现。

## Review Focus

- 重复提交同一 `batch_id` 必须返回原始逐项结果，不能再次写 CI、身份或账本。
- 旧 `observed_at` 的投影必须整项拒绝，且不得修改 CI、身份或账本中的旧状态。
- `curated` 字段既不能被投影写入，也不能被普通 UI/导入/发现写入 `source_owned` 字段。
- 未知属性、非声明模型、未绑定唯一属性、密码/link/file 属性必须 fail-fast，不能沿用旧 CMDB 的 ignore 行为。
- dry-run 必须返回与真实写入一致的分类结果，但不得创建/修改 CI、身份、批次或账本。

---

### Task 1: 属性所有权元数据

**Files:**
- Modify: `internal/cmdb/model/citype/citype.go`
- Modify: `internal/cmdb/data/citype/store/migrate.go`
- Modify: `internal/cmdb/data/citype/store/binding.go`
- Modify: `internal/cmdb/biz/citype/repo_attr.go`
- Modify: `internal/cmdb/biz/citype/usecase_binding.go`
- Modify: `internal/cmdb/biz/citype/ciadapter.go`
- Modify: `internal/cmdb/biz/ci/attr.go`
- Modify: `internal/cmdb/server/citype/http_attr.go`
- Test: `internal/cmdb/data/citype/store/migrate_test.go`, `internal/cmdb/data/citype/store/binding_test.go`, `internal/cmdb/biz/citype/usecase_binding_test.go`（新建）, `internal/cmdb/biz/citype/ciadapter_test.go`（新建）, `internal/cmdb/server/citype/http_attr_test.go`

**Interfaces:**
- Produces:
  - `citypemodel.OwnershipCurated = "curated"`、`OwnershipSourceOwned = "source_owned"`、`OwnershipObserved = "observed"`、`OwnershipSystem = "system"`、`citypemodel.ValidOwnership(string) bool`
  - `citypemodel.CITypeAttribute.Ownership string`（列 `ownership`，`size:16;not null;default:'curated'`）
  - `citypebiz.TypeAttribute.Ownership string`（JSON `ownership`）
  - `cibiz.AttributeSpec.Ownership string`
  - `citypebiz.BindingsAddSpec.Ownership *string`、`citypebiz.BindingChange.Ownership *string`
  - HTTP `POST/PUT /v1/cmdb/ci-types/{ref}/attributes` 接受可选 `ownership`（仅 admin）

- [ ] **Step 1: 写类型与迁移测试**

在 `citype/store/migrate_test.go` 增加 `TestMigrateBackfillsBindingOwnership`：创建带 `CITypeAttribute` 的旧行（ownership 为空字符串或先不写该列再 AutoMigrate 模拟旧库），执行 `Migrate` 后断言 `ownership == "curated"`。

在 `citype/store/binding_test.go` 增加 `TestUpdateBindingsPersistsOwnership`：调用 `UpdateBindings(ctx, BindingsUpdateSpec{Changes: []BindingChange{{AttrID: id, Ownership: ptr("source_owned")}}})` 后，重新读取绑定断言 `Ownership == "source_owned"`。在 `biz/citype/usecase_binding_test.go` 增加 `TestUpdateBindingsRejectsUnknownOwnership`：usecase 传入 `"bogus"` 返回错误且不调用仓储写入。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/data/citype/store -run 'TestMigrateBackfillsBindingOwnership|TestUpdateBindingsPersistsOwnership' -count=1`
Expected: FAIL（`Ownership` 字段/校验不存在）。

- [ ] **Step 3: 实现模型、校验与迁移回填**

- 在 `citypemodel.CITypeAttribute` 增加 `Ownership string` 字段及常量/`ValidOwnership`；空值统一视为 `curated`。
- `citypestore.Migrate` 在 AutoMigrate 后增加幂等回填：`UPDATE c_ci_type_attributes SET ownership = 'curated' WHERE ownership = '' OR ownership IS NULL`。
- `citypebiz.BindingChange`、`BindingsAddSpec` 增加 `Ownership *string`；`Usecase.UpdateBindings`/`BindAttributes` 校验非 nil 值必须合法，未提供时保持原值/默认 `curated`。
- `citypebiz.TypeAttribute` 增加 `Ownership string`，`composeAttributes` 从最后一个 binding 复制（空值回退 `curated`），`renderBinding` 加入 `ownership`。
- `CIResolver.setFromView` 把 `item.Ownership` 写入 `cibiz.AttributeSpec.Ownership`（空值回退 `curated`）。
- `server/citype/http_attr.go` 的 `bindRequest` 与 `bindingChangeDTO` 增加 `Ownership *string`，透传到 usecase。
- `UpdateBindings` 的 store 更新逻辑把 `ownership` 纳入 `cols` 与历史记录。

- [ ] **Step 4: 运行测试**

Run: `go test ./internal/cmdb/data/citype/store ./internal/cmdb/biz/citype ./internal/cmdb/server/citype -run 'Ownership|Binding' -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/model/citype internal/cmdb/data/citype/store internal/cmdb/biz/citype internal/cmdb/biz/ci/attr.go internal/cmdb/server/citype
git commit -m "feat(cmdb): add per-binding attribute ownership metadata"
```

---

### Task 2: 投影数据模型与迁移

**Files:**
- Create: `internal/cmdb/model/projection/projection.go`
- Modify: `internal/cmdb/data/ci/store/migrate.go`
- Test: `internal/cmdb/data/ci/store/migrate_test.go`, `internal/cmdb/data/ci/store/projection_model_test.go`（新建）

**Interfaces:**
- Produces:
  - `projectionmodel.ExternalIdentity`（表 `c_ci_external_identities`，字段：`Base`、`SourceSystem`、`SourceEntityType`、`SourceID`、`CIID`、`CanonicalKey`、`IdentityKind`、`IdentityState`、`ObservedAt *time.Time`、`LastSeenAt *time.Time`、`StaleAt *time.Time`）
  - `projectionmodel.Batch`（表 `c_ci_projection_batches`，字段：`AppendOnlyBase`、`BatchID`、`SourceSystem`、`SourceRevision`、`RequestedCount`、`Actor`）
  - `projectionmodel.Item`（表 `c_ci_projection_items`，字段：`AppendOnlyBase`、`BatchID`、`ItemKey`、`SourceEntityType`、`SourceID`、`CIID *cmdbmodel.ID`、`Status`、`Reason`、`ChangesJSON`、`ObservedAt *time.Time`）
  - 状态常量：`IdentityStateActive/Aliased/Replaced/Retired/Merged/Suppressed`；`ItemStatusApplied/Unchanged/Conflict/Rejected`
  - 索引：外部身份 `(source_system, source_entity_type, source_id)` 唯一；批次 `batch_id` 唯一；条目 `(batch_id, item_key)` 唯一；`ci_id`、`canonical_key` 普通索引

- [ ] **Step 1: 写迁移测试**

在 `internal/cmdb/data/ci/store/migrate_test.go` 的 `TestMigrateCreatesTheCMDBTableSet` 增加三张投影表。新建 `projection_model_test.go`：
- `TestProjectionTablesAndUniqueIndexes`：`Migrate` 后三张表存在，插入两条相同 `(source_system, source_entity_type, source_id)` 的第二条失败；重复 `batch_id` 失败；重复 `(batch_id, item_key)` 失败。
- `TestExternalIdentityRoundTrip`：写入 `ObservedAt/LastSeenAt/StaleAt` 与状态，读回一致。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/data/ci/store -run 'TestMigrateCreatesTheCMDBTableSet|Projection' -count=1`
Expected: FAIL（模型/表不存在）。

- [ ] **Step 3: 实现模型与注册迁移**

- 新建 `internal/cmdb/model/projection/projection.go`，使用 `cmdbmodel.Base`/`AppendOnlyBase`；外部身份不软删除，生命周期通过 `IdentityState` 表达。
- `cistore.Migrate` 的 AutoMigrate 列表加入 `&projectionmodel.ExternalIdentity{}`、`&projectionmodel.Batch{}`、`&projectionmodel.Item{}`。
- 不新增单独迁移入口，不修改现有表结构。

- [ ] **Step 4: 运行测试**

Run: `go test ./internal/cmdb/data/ci/store -run 'TestMigrateCreatesTheCMDBTableSet|Projection|ExternalIdentity' -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/model/projection internal/cmdb/data/ci/store/migrate.go internal/cmdb/data/ci/store/migrate_test.go internal/cmdb/data/ci/store/projection_model_test.go
git commit -m "feat(cmdb): add projection identity and ledger tables"
```

---

### Task 3: 投影仓储（身份、账本、幂等事务、dry-run）

**Files:**
- Create: `internal/cmdb/biz/ci/projection_types.go`
- Create: `internal/cmdb/data/ci/store/projection.go`
- Test: `internal/cmdb/data/ci/store/projection_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 的 `cibiz.AttributeSpec.Ownership`；Task 2 的 `projectionmodel` 表。
- Produces（`internal/cmdb/biz/ci/projection_types.go`）：
  - `type ProjectionItemStatus string`（值与 `projectionmodel.ItemStatus*` 一致）
  - `type ProjectionBatchRequest struct { SourceSystem, BatchID, SourceRevision string; ObservedAt time.Time; DryRun bool; Actor string; Items []ProjectionItemRequest }`
  - `type ProjectionItemRequest struct { ItemKey, EntityType, SourceID, ModelRef string; Values map[string]any }`
  - `type ProjectionItemResult struct { ItemKey, EntityType, SourceID, Status, Reason string; CIID *model.ID; Changes []Change }`
  - `type ProjectionBatchResult struct { BatchID, SourceSystem, SourceRevision string; DryRun bool; Items []ProjectionItemResult; Counts ProjectionCounts }`
  - `type ProjectionCounts struct { Total, Applied, Unchanged, Conflict, Rejected int }`
  - `type ProjectionBatchState struct { BatchID, SourceSystem, SourceRevision, Actor string; RequestedCount int }`
  - `type ProjectedItemWrite struct { BatchID, ItemKey, SourceSystem, SourceEntityType, SourceID string; TypeID, UniqueAttrID model.ID; CanonicalKey string; Specs map[model.ID]AttributeSpec; Values map[model.ID]any; ObservedAt time.Time; Audit AuditInfo; DryRun bool }`
  - `type ProjectionRepo interface { LoadProjectionBatch(ctx, batchID string) (*ProjectionBatchState, error); CreateProjectionBatch(ctx, state ProjectionBatchState) error; LoadProjectionItems(ctx, batchID string) ([]ProjectionItemResult, error); ApplyProjectedItem(ctx, in ProjectedItemWrite) (*ProjectionItemResult, error) }`

- [ ] **Step 1: 写仓储测试**

新建 `internal/cmdb/data/ci/store/projection_test.go`，用现有 `newTestDB` + `Migrate`，并建一个测试模型（唯一属性 `external_id` 为 `source_owned`、另一个 `hostname` 为 `source_owned`）：
- `TestProjectionApplyCreatesCIIdentityAndLedger`：调用 `ApplyProjectedItem` 后，`c_cis`、`c_ci_external_identities`、`c_ci_projection_items` 各有一行；CI 唯一属性值等于 canonical key；状态为 `applied`。
- `TestProjectionApplyIsIdempotentPerBatchItem`：同 `BatchID`/`ItemKey` 再调用一次返回相同状态且只存在一条 item、CI 未被再次更新。
- `TestProjectionApplyUpdatesExistingIdentity`：第二个批次修改 `hostname`，CI 值更新、身份 `ObservedAt/LastSeenAt` 前进、状态 `applied`；相同值重放为 `unchanged`。
- `TestProjectionRejectsStaleObservation`：`ObservedAt` 早于身份 `ObservedAt` 时状态 `rejected`、原因 `stale_observation`，CI 值和身份均不变。
- `TestProjectionConflictsWhenCanonicalKeyExistsWithoutIdentity`：先手工创建同 canonical key 的 CI，再投影调用得到 `conflict` 且不创建身份/不覆盖 CI。
- `TestProjectionDryRunWritesNothing`：`DryRun=true` 返回 `applied`/`unchanged` 预览，数据库无 batch/item/identity/CI 新行。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/data/ci/store -run 'TestProjection' -count=1`
Expected: FAIL（类型/方法不存在）。

- [ ] **Step 3: 实现投影仓储**

在 `internal/cmdb/data/ci/store/projection.go`：
- `NewProjectionRepo(db *gorm.DB) *ProjectionRepo`，实现 `cibiz.ProjectionRepo`。
- 批次：`CreateProjectionBatch` 用唯一 `batch_id` 插入并容忍已存在（`ON CONFLICT DO NOTHING` 或等价方言安全写法），`LoadProjectionBatch` 读取；`LoadProjectionItems` 按 `id` 返回并重组 `ProjectionItemResult`（`Changes` 为空或从 `ChangesJSON` 占位解析）。
- `ApplyProjectedItem` 在一个事务内：
  1. 先锁 `projectionmodel.Batch` 行（MySQL `FOR UPDATE`，SQLite 写事务）再检查 `(batch_id,item_key)` 条目；存在则直接返回已存结果（幂等优先于一切）；`ChangesJSON` 以 `json.Marshal(changes)` 保存，`LoadProjectionItems` 反序列化回 `Changes`。
  2. `DryRun` 时只读事务：根据身份/CI 是否存在、观测时间、现有值计算 `applied`/`unchanged`/`conflict`/`rejected`，不写任何表。
  3. 实写时：锁模型行（复用 `lockTypeRow`）。
     - 无身份：用 `findCIByUnique(tx, typeID, uniqueAttrID, specs, canonicalKey)` 查冲突；存在返回 `conflict`/`canonical_key_exists`。否则以 `writeCITx`（`Policy: ExistReject`，values 含唯一属性=canonicalKey）创建 CI，写 `ExternalIdentity{IdentityState: active}`，状态 `applied`。
     - 有身份：加载 `CIID`；不存在或 `TypeID` 不匹配返回 `conflict`（`mapped_ci_missing`/`model_mismatch`）；`in.ObservedAt.Before(*identity.ObservedAt)` 返回 `rejected`/`stale_observation`；以 `ValidatingID: ci.ID` 调用 `writeCITx` 更新，比较返回 `Changes` 为空则 `unchanged` 否则 `applied`；同一事务更新身份 `ObservedAt`、`LastSeenAt`、`StaleAt=nil`、`CanonicalKey`、`IdentityState=active`。
  4. 写入 `projectionmodel.Item` 记录状态、原因、CIID、`ObservedAt`；`Applied`/`Unchanged` 必须带 CIID。
- 条目状态、原因使用常量，原因至少包括 `stale_observation`、`mapped_ci_missing`、`model_mismatch`、`canonical_key_exists`。
- 所有写审计使用 `AuditInfo{Origin: "projection", Reason: "batch <id> source <system>"}`；不得把 `Values` 中的敏感值写入 `Reason`/日志。

- [ ] **Step 4: 运行测试**

Run: `go test ./internal/cmdb/data/ci/store -run 'TestProjection' -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/biz/ci/projection_types.go internal/cmdb/data/ci/store/projection.go internal/cmdb/data/ci/store/projection_test.go
git commit -m "feat(cmdb): implement projection identity ledger and transactional apply"
```

---

### Task 4: 投影用例、canonical key、所有权与普通写路径保护

**Files:**
- Create: `internal/cmdb/biz/ci/projection.go`
- Modify: `internal/cmdb/biz/ci/usecase.go`
- Test: `internal/cmdb/biz/ci/projection_test.go`（新建）, `internal/cmdb/biz/ci/usecase_ownership_test.go`（新建）

**Interfaces:**
- Consumes: Task 1 的 `AttributeSpec.Ownership`；Task 3 的 `ProjectionRepo` 与请求/结果类型。
- Produces:
  - `func (u *Usecase) WithProjectionRepo(repo ProjectionRepo) *Usecase`
  - `func (u *Usecase) ApplyProjectionBatch(ctx context.Context, in ProjectionBatchRequest) (*ProjectionBatchResult, error)`
  - `func projectionCanonicalKey(sourceSystem, entityType, sourceID string) string`（内部）
  - 错误：`ErrSourceOwnedAttribute`（`errs.ErrForbidden`/`ErrInvalid` 包装，说明属性名）；`ErrProjectionBatchConflict`（`errs.ErrConflict`）

- [ ] **Step 1: 写用例测试**

`projection_test.go` 使用测试用 `TypeResolver` 与 `ProjectionRepo` 假实现，覆盖：
- `TestApplyProjectionBatchValidatesRequest`：空 `batch_id`/`source_system`/`entity_type`/`source_id`/`model`/`observed_at` 零值、超过 1000 项、重复 `item_key` 返回 400 类错误。
- `TestApplyProjectionBatchBuildsCanonicalKey`：断言传给仓储的 `CanonicalKey == "manager:device:fp_123"`，且 `Values` 只包含解析后的属性 id，唯一属性值被写成 canonical key。
- `TestApplyProjectionBatchRejectsCuratedAndSensitiveAttributes`：`curated`/`observed`/`system` 属性、密码/link/file/计算属性、未知属性均被拒绝，且不调用仓储写方法。
- `TestApplyProjectionBatchRequiresSourceOwnedUniqueAttribute`：模型唯一属性 ownership 为 `curated` 时拒绝。
- `TestApplyProjectionBatchReplaysExistingBatch`：先 `LoadProjectionBatch` 返回已有批次时直接返回 `LoadProjectionItems` 结果；source/revision 不一致返回 `ErrProjectionBatchConflict`。
- `TestApplyProjectionBatchCreatesBatchAndAggregatesCounts`：首次批次调用 `CreateProjectionBatch`，逐项调用 `ApplyProjectedItem`，汇总四个计数。
- `TestApplyProjectionBatchDryRunDoesNotCreateBatch`：`DryRun=true` 不调用 `CreateProjectionBatch`，仍调用 `ApplyProjectedItem`（带 `DryRun`）。

`usecase_ownership_test.go`：
- `TestCreateRejectsSourceOwnedAttribute`、`TestUpdateRejectsSourceOwnedAttribute`、`TestWriteWithRelationsRejectsSourceOwnedAttribute`：模型含 `source_owned` 属性，普通写路径返回 `ErrSourceOwnedAttribute`；`curated` 属性仍可写。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/biz/ci -run 'Projection|SourceOwned' -count=1`
Expected: FAIL（方法/错误不存在）。

- [ ] **Step 3: 实现用例与保护**

- 在 `biz/ci/projection.go` 实现 `ApplyProjectionBatch`：
  - 校验批次字段与上限 `MaxProjectionBatchItems = 1000`，校验 `ObservedAt` 非零；`item_key` 为空时用 `entityType + ":" + sourceID`；批内 `item_key` 必须唯一。
  - 按 `ModelRef` 缓存 `ResolveForCI` 结果；解析失败/缺失返回该项 `rejected` 或整批参数错误（模型解析失败作为 `rejected` 项，不中断其他项）。
  - 唯一属性 ownership 必须是 `source_owned`/`system`；提供值中每个键必须解析成功、ownership 为 `source_owned`、且 `!IsPassword && !IsLink && !IsFile && !HasComputeScript`；不得包含唯一属性键；将值 key 转为属性 id 并写入 `Values[uniqueAttrID] = canonicalKey`。
  - canonical key 使用 `sourceSystem + ":" + entityType + ":" + sourceID`；总长超过 128 返回校验错误（不截断、不哈希）。
  - 非 dry-run：先 `LoadProjectionBatch`；不存在时 `CreateProjectionBatch` 并再次加载/校验；存在时 source/revision 不一致返回 `ErrProjectionBatchConflict`，否则返回 `LoadProjectionItems` 原结果。
  - 逐项调用 `projection.ApplyProjectedItem`；单一项返回 `conflict`/`rejected` 不使整批失败；仓储返回错误则整批返回错误（已是部分成功时由幂等重放续跑）。
  - 汇总 `ProjectionCounts`。
- 在 `usecase.go` 的 `write`（含展开路径）与 `Update` 的 `normalizeValues` 之后调用 `rejectNonCuratedWrites(set, values)`：若值的属性 `Ownership` 为 `source_owned`/`observed`/`system`，返回 `ErrSourceOwnedAttribute`（提示属性名和所有权）；空所有权按 `curated` 处理。投影直接走 `ApplyProjectedItem`，不经过该函数。
- `Usecase` 增加字段 `projection ProjectionRepo` 与 `WithProjectionRepo`；未注入时 `ApplyProjectionBatch` 返回 `errs.ErrNotWiredYet`。

- [ ] **Step 4: 运行测试**

Run: `go test ./internal/cmdb/biz/ci -run 'Projection|SourceOwned' -count=1`
Expected: PASS；现有 `go test ./internal/cmdb/biz/ci -count=1` 不回归。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/biz/ci
git commit -m "feat(cmdb): enforce projection ownership and batch validation"
```

---

### Task 5: Projection HTTP API 与机器身份鉴权

**Files:**
- Create: `internal/cmdb/server/projection/http.go`
- Create: `internal/cmdb/server/projection/http_test.go`
- Test: `internal/cmdb/server/projection/http_test.go`

**Interfaces:**
- Consumes: Task 4 的 `cibiz.Usecase.ApplyProjectionBatch`。
- Produces:
  - `type Handler struct { uc Service }`，`type Service interface { ApplyProjectionBatch(context.Context, cibiz.ProjectionBatchRequest) (*cibiz.ProjectionBatchResult, error) }`
  - `func NewHandler(uc Service) *Handler`
  - `func (h *Handler) Register(r chi.Router)` 注册 `POST /v1/cmdb/projection/v1/batches`

- [ ] **Step 1: 写 HTTP 测试**

`http_test.go` 用 httptest + fake `Service`：
- `TestApplyBatchRequiresMachineToken`：无 claims、普通用户 claims（`Kind == ""`）返回 403；`Kind == "api"` 放行。
- `TestApplyBatchDecodesRequestAndReturnsResult`：POST 合法 JSON（含 `observed_at` RFC3339、`items[]`）调用 fake，断言传递的 `SourceSystem/BatchID/SourceRevision/ObservedAt/DryRun/Items` 与响应 JSON 结构；断言 `Actor` 为 `claims.TokenID`。
- `TestApplyBatchRejectsMalformedBody`：非法 JSON、非法 `observed_at`、超过 `4 MiB`（可用小请求测试错误路径）返回 400。
- `TestApplyBatchMapsDomainErrors`：fake 返回 `errs.ErrConflict` → 409，`errs.ErrInvalid` → 400。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/server/projection -count=1`
Expected: FAIL（包/处理器不存在）。

- [ ] **Step 3: 实现 handler**

- `http.go`：请求结构 `batchRequest{BatchID, SourceSystem, SourceRevision string; ObservedAt string; DryRun bool; Items []itemRequest}`，`itemRequest{ItemKey, EntityType, SourceID, Model string; Values map[string]any}`。
- 使用 `http.MaxBytesReader` 上限 `4 << 20`，`json.Decoder.UseNumber()`；`observed_at` 用 `time.Parse(time.RFC3339, ...)`，解析后 `UTC()`。
- 鉴权：`claims, ok := auth.ClaimsFrom(r.Context())`；`!ok || claims == nil || claims.Kind != "api"` 返回 403（JSON 错误体沿用 CMDB 的 `{error, code}` 形状，可用本地 `writeJSON`/`writeErr` 实现，与 `server/ci/http.go` 一致）。
- `Actor` 取 `claims.TokenID`（空则 `claims.Email`）。
- 调用 `h.uc.ApplyProjectionBatch`；错误使用 `writeErr`（`errs.HTTPStatus` + `errs` 分类）。响应 200 JSON `ProjectionBatchResult`。
- 不注册公开路由、不放进 discovery agent realm；依赖 `auth.Middleware` + `authscope.Middleware(ServiceCMDB)` 已在 `cmd/nexus-hilbert-cmdb/app.go` 的保护组。

- [ ] **Step 4: 运行测试**

Run: `go test ./internal/cmdb/server/projection -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/server/projection
git commit -m "feat(cmdb): add machine-only projection HTTP endpoint"
```

---

### Task 6: 路由、API Catalog、权限范围、装配与文档

**Files:**
- Modify: `internal/cmdb/server/register.go`
- Modify: `internal/cmdb/server/register_test.go`
- Modify: `internal/cmdb/server/testdata/routes.golden`（通过 `UPDATE_ROUTES_GOLDEN=1` 生成）
- Modify: `cmd/nexus-hilbert-cmdb/app.go`
- Modify: `internal/pkg/apiscope/api_catalog.json`
- Modify: `internal/pkg/apiscope/machine.go`
- Modify: `internal/pkg/apiscope/catalog_test.go` / `machine_test.go`（按需断言新 scope）
- Modify: `internal/pkg/integrationauth/identity.go`、`internal/pkg/integrationauth/identity_test.go`
- Modify: `docs/design/ADR-039-api-access-keys.md`（记录 `cmdb:projection` 与路由数/新机器写面）

**Interfaces:**
- Consumes: Task 2 的迁移、Task 3 的 `NewProjectionRepo`、Task 4 的 `WithProjectionRepo`、Task 5 的 `projection.NewHandler`。
- Produces:
  - `cmdbserver.Handlers` 增加 `Projection *projection.Handler`
  - `RegisterAll` 挂载 `h.Projection.Register(r)`
  - `cmd/nexus-hilbert-cmdb` 装配 `ciUC.WithProjectionRepo(cmdbcistore.NewProjectionRepo(db))` 与 `Projection: projection.NewHandler(ciUC)`
  - catalog 条目 `POST /v1/cmdb/projection/v1/batches`，`service:"cmdb"`、`module:"cmdb"`、`scope:"cmdb:projection"`；`cmdbMachineWrites` 加入该路由；`integrationauth.APIScopes()` 加入 `"cmdb:projection"`

- [ ] **Step 1: 更新路由与装配测试**

- `register_test.go` 的 `allHandlers` 加入 `Projection: projection.NewHandler(nil)`，`TestRegisterAllMountsRepresentativeRoutes` 增加 `POST /v1/cmdb/projection/v1/batches`。
- 运行 `UPDATE_ROUTES_GOLDEN=1 go test ./internal/cmdb/server -run TestRegisterAllRouteSetMatchesGolden -count=1` 生成 golden，再跑普通测试确认。
- `cmd/nexus-hilbert-cmdb/app_test.go` 增加 `TestProjectionRouteIsMachineOnly`：调用 `newTestApp`，用普通用户 token POST `/api/v1/cmdb/projection/v1/batches` 断言 403；用 `signer.SignAccess(auth.Claims{Kind: "api", Role: "api", TokenID: "tok_1", Scopes: []string{"cmdb:read", "cmdb:projection"}})` 的 token POST `{}` 断言 400（证明路由已挂载、authscope 放行、请求校验生效）；无 token 断言 401。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cmdb/server ./cmd/nexus-hilbert-cmdb -run 'Register|Projection|Route' -count=1`
Expected: FAIL（Handlers 缺字段/路由未挂载）。

- [ ] **Step 3: 实现路由、catalog、scope 与装配**

- `register.go`：`Handlers` 增加 `Projection`；`RegisterAll` 完整性检查和注册调用增加该 handler。
- `cmd/nexus-hilbert-cmdb/app.go`：导入 `internal/cmdb/server/projection`；`ciUC.WithProjectionRepo(cmdbcistore.NewProjectionRepo(db))`；Handlers 填 `Projection: projection.NewHandler(ciUC)`。
- `api_catalog.json` 增加条目（id `post_cmdb_projection_v1_batches`，body_schema 至少列出 `batch_id`、`source_system`、`source_revision`、`observed_at`、`dry_run`、`items`，`source` 为 `internal/cmdb/server/projection/http.go`）。
- `apiscope/machine.go` 的 `cmdbMachineWrites` 增加 `"POST /v1/cmdb/projection/v1/batches": true`；`machine_test.go` 允许 `cmdb:projection` 在 `MachineScopes` 中，并增加机器可调用/普通用户 token 拒绝的用例。
- `integrationauth/identity.go` 的 `APIScopes()` 追加 `"cmdb:projection"`；更新 `identity_test.go` 断言。
- 更新 `docs/design/ADR-039-api-access-keys.md` 的机器写面/scope/计数说明（以实际 catalog 条目数为准，不保留 314 的旧数字）。

- [ ] **Step 4: 运行测试与契约检查**

Run: `go test ./internal/cmdb/server ./internal/pkg/apiscope ./internal/pkg/authscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp ./cmd/nexus-hilbert-cmdb -count=1`
Expected: PASS；`TestAPICatalogAccountsForEveryStaticRoute` 通过，新增路由被 catalog 覆盖，外部 MCP 不暴露 CMDB 条目。

- [ ] **Step 5: Commit**

```bash
git add internal/cmdb/server internal/pkg/apiscope internal/pkg/integrationauth cmd/nexus-hilbert-cmdb docs/design/ADR-039-api-access-keys.md
git commit -m "feat(cmdb): wire projection API routes and machine scope"
```

---

### Task 7: 全量验证与收尾

**Files:**
- No source changes expected unless verification exposes issues.

- [ ] **Step 1: 运行受影响测试（含 race）**

Run: `go test -race ./internal/cmdb/... ./internal/pkg/apiscope ./internal/pkg/authscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp ./cmd/nexus-hilbert-cmdb -count=1`
Expected: PASS。

- [ ] **Step 2: 运行静态与契约检查**

Run: `make arch-lint`（若工具缺失，记录未执行，不记为通过）；`go vet ./internal/cmdb/... ./internal/pkg/apiscope ./internal/pkg/authscope ./internal/pkg/integrationauth ./cmd/nexus-hilbert-cmdb`；`git diff --check`。
Expected: 无错误；记录工具缺失。

- [ ] **Step 3: 检查差异与自审**

确认没有新增 SQL 迁移文件、manager 未 import CMDB、没有把凭据写入日志/错误、routes.golden 与 api_catalog 同步、所有新测试覆盖 Review Focus 中的五类输入。

- [ ] **Step 4: 最终提交（如有修复）**

```bash
git add -A
git commit -m "test(cmdb): verify projection ownership and idempotency"
```

## 最终评审修订（2026-12-23）

- 批次账本与重放：所有非 dry-run 批次（含全部拒绝和空批次）都创建批次头并持久化有序 item manifest；用例在 store 之前拒绝的项也写入条目账本。仅完整批次走账本快路径；不完整批次必须按原批次重提并只续跑缺失 item key，请求项与 manifest 不一致返回冲突，不返回成功的部分结果。
- 值校验与 dry-run：用例与 store 事务内复用同一值规划/必填校验；类型、choice、必填字段缺失/清空按项返回稳定拒绝原因（`invalid_value`、`required_attribute_missing`、`required_attribute_empty`），不返回 500。create dry-run 与真实创建执行相同的校验和变更规划。
- 边界宽度：用例入口按 schema 列宽校验 `batch_id`(128)、`source_system`(64)、`source_revision`(128)、`source_entity_type`(32)、`source_id`(128)、`item_key`(191)、`actor`(128) 与 canonical key(128)；`canonical_key` 列宽对齐为 128。标识符统一 trim。
- 导入默认值：默认值物化后再次执行所有权校验，非 curated 默认值不能经预览或提交写入；choice repair 维护路径同样经过所有权校验。
- 自动创建语义（评审裁定）：显式 `model` + 确定性 `(source_system, source_entity_type, source_id)` canonical key 视为可解析映射，MVP 允许创建 canonical CI；模型缺失/不匹配、canonical key 冲突、模型配置不合法、字段不支持/敏感或来源身份不可解析时拒绝/冲突，不引入 review 门禁。
- 文档漂移：实际机器 scope 为 `cmdb:projection`，请求字段为 `source_system`；投影账本表为 `c_ci_projection_batches` / `c_ci_projection_items`。

## 后续计划（不在本计划内）

1. **Plan 2**：manager 同步读模型（`infra-sync` 机器端点、fingerprint/revision/墓碑/一致分页）与独立 connector（读取 manager、调用 Projection API、stale 宽限期、对账报告）。
2. **Plan 3**：关系投影与关系写路径修复（`relation_type` 身份、`observed_at` 单调、`collector:manager`、白名单 K8s 成员关系、自有边回收）。
3. **Plan 4**：AIOps 后台只读服务身份、告警→CI 解析、Incident 上下文和 RCA 证据接入。
