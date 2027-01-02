# skills.sh 粘贴安装 + 手动 / AI 创建技能 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 支持粘贴 skills.sh 链接只安装选中的技能；支持 admin 在技能页手动创建 / 编辑 / 删除自定义技能；支持 AI 在对话中生成 `SKILL.md` 经审批后落盘。

**Architecture:** skills.sh URL 在 marketplace 层统一规范化，git 克隆后按 slug 提取单个技能目录作为根级 `SKILL.md` 的 bare pack。自定义技能复用 marketplace 的 `SystemSkillsRoot`、`installed_skills` 表和热重载链路，文件写为 `<SKILLS_ROOT>/<name>/SKILL.md`。AI 创建复用 approval 提案—确认—执行器，审批通过后调用同一个自定义技能创建服务。

**Tech Stack:** Go（chi、GORM、yaml.v3、chatruntime）、React/TypeScript（现有 shadcn 派生组件、Tabs/Modal/Textarea、Vitest/Playwright）。

**Spec:** `docs/superpowers/specs/2027-01-02-skills-sh-and-custom-skill-creation-design.md`

## Global Constraints

- 两张新增写入口（skills.sh 安装、自定义技能 CRUD、AI 创建）均要求 admin 权限或人工审批；不得绕过 `requireAdmin` / approval inbox。
- 自定义技能名只允许 `^[a-z0-9][a-z0-9_]{0,63}$`；所有文件路径必须位于配置的 skills 根目录内，拒绝 `..`、符号链接逃逸。
- Agent 写操作开关（`AgentWriteEnabled`）必须继续约束 `create_skill`（工具为非读类）。
- 前端文案统一 `tr('中文', 'English')`；复用现有组件与 `.og-*` 样式；不新增组件库或主题。
- 不改变现有 git / tarball / local / upload 安装行为与第三方 pack 的既有来源标签行为。
- Go 改动运行受影响包 `go test -race`；PR 前 `go test ./...` 与 `make arch-lint`；前端运行 `npm test -- <相关测试>`、`npm run build`、`npm run lint`；视觉变更需真实浏览器截图（390 / 768 / 1280 / 1920、中英文、深浅主题）。
- 保留工作区已有无关改动；在独立分支 `feat/skills-sh-and-custom-skills` 上工作。

## Review Focus

- skills.sh 链接带尾斜杠、query、hash 或 `www.` 时仍应识别；畸形路径返回 `ErrInvalid`（Task 1 测试覆盖）。
- 选中技能目录内带附属文件（如脚本 / 参考文档）时必须一并安装，且仓库其它技能不能被装入（Task 1 测试覆盖）。
- 仓库中多个 `SKILL.md` 同时匹配 slug（含连字符 / 下划线等价）时必须报歧义错误，不能猜测（Task 1 测试覆盖）。
- 结构化表单更新自定义技能时不得丢失手写高级模式里的 `version`、`tools`、`metadata.requires` 等未受管 frontmatter 字段（Task 2 测试覆盖）。
- 原始 `content` 的 frontmatter `name` 与请求路径 / 工具参数不一致时必须拒绝（Task 2、Task 4 测试覆盖）。
- 自定义接口不得修改或删除第三方已安装 pack，也不得删除根目录之外的路径（Task 2、Task 3 测试覆盖）。
- AI 创建的审批 payload 必须携带可预览的完整 `SKILL.md`（`summary` + `command`），批准后才落盘（Task 4 测试覆盖）。

---

### Task 1: skills.sh 链接规范化与单技能提取

**Files:**
- Modify: `internal/manager/biz/marketplace/source.go`
- Modify: `internal/manager/biz/marketplace/usecase.go`
- Test: `internal/manager/biz/marketplace/skills_sh_test.go`

**Interfaces:**
- Consumes: 现有 `Source`、`SourceTypeGit`、`expandShorthandGitURL`、`fetchToStaging`。
- Produces:
  - `Source` 新增 `Skill string`（JSON `skill,omitempty`）。
  - `func NormalizeSource(src Source) (Source, error)`：把 `https://skills.sh/<owner>/<repo>[/<skill>]` 与 `www.` 变体规范化为 `Source{Type: SourceTypeGit, URL: "https://github.com/<owner>/<repo>.git", Skill: "<skill or empty>"}`；其它来源原样返回；畸形 skills.sh 路径返回 `fmt.Errorf("%w: ...", errs.ErrInvalid)`。
  - `func selectSkillFromClone(cloneDir, stageDir, slug string) (string, error)`：在克隆目录中按目录 basename / frontmatter 原始 name / 规范化 name（连字符与下划线等价）定位唯一技能目录，复制到 `<stageDir>/<slug>/`（保留目录内附属文件），返回该路径；0 个命中返回 not found 错误，>1 个命中返回 ambiguous 错误，非法 slug 返回 `ErrInvalid`，逃逸符号链接拒绝。

- [ ] **Step 1: 写 skills.sh 解析与技能提取的失败测试**

在 `internal/manager/biz/marketplace/skills_sh_test.go` 写表驱动测试 `TestNormalizeSource_SkillsSh`，覆盖：三段页面链接、两段仓库链接、`www.`、尾斜杠 + query + hash、GitHub URL 不变、`owner/repo` 简写不变、一段 / 四段 / `../` 路径返回 `errs.ErrInvalid`。再写 `TestSelectSkillFromClone`：fixture `repo/skills/alpha/{SKILL.md,helper.txt}` 与 `repo/skills/beta/SKILL.md`，断言 `selectSkillFromClone(repo, stage, "alpha")` 返回 `stage/alpha` 且 `SKILL.md`、`helper.txt` 均存在；增加歧义 fixture（两个目录匹配同一 slug）、缺失 fixture、slug `../evil`、指向 clone 外的符号链接四种拒绝断言；增加连字符/下划线等价匹配断言。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/manager/biz/marketplace -run 'TestNormalizeSource_SkillsSh|TestSelectSkillFromClone' -v`
Expected: FAIL（`NormalizeSource` / `selectSkillFromClone` 未定义）。

- [ ] **Step 3: 在 `source.go` 实现 `NormalizeSource`，在 `usecase.go` 接入**

`NormalizeSource` 仅在 `src.URL` 主机为 `skills.sh` 或 `www.skills.sh` 时改写（不依赖 `src.Type` 是否为空；非 skills.sh 来源原样返回）；用 `net/url` 解析路径，忽略末尾 `/`、query、hash；校验 owner/repo/slug 仅含 `[a-z0-9][a-z0-9_-]*`（owner/repo 允许 `.`），否则回 `ErrInvalid`。`Install` 在 `checkSourceAllowed` 之前调用 `NormalizeSource`。`fetchToStaging` 的 `SourceTypeGit` 分支在删除 `.git` 后：`if src.Skill != "" { return selectSkillFromClone(dst, stage, src.Skill) }`。`selectSkillFromClone` 使用 `filepath.WalkDir` 跳过 `.git` 与目录符号链接，匹配候选后要求唯一；复制时遇符号链接指向 clone 根外即报错，保留普通文件内容与可执行位。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/manager/biz/marketplace -run 'TestNormalizeSource_SkillsSh|TestSelectSkillFromClone' -v`
Expected: PASS。

- [ ] **Step 5: 运行 marketplace 包全测并提交**

Run: `go test ./internal/manager/biz/marketplace -race`
Expected: PASS。

```bash
git add internal/manager/biz/marketplace/source.go internal/manager/biz/marketplace/usecase.go internal/manager/biz/marketplace/skills_sh_test.go
git commit -m "feat(marketplace): install a single skill from skills.sh links"
```

---

### Task 2: 自定义技能落盘服务

**Files:**
- Create: `internal/manager/biz/marketplace/custom_skill.go`
- Modify: `internal/manager/biz/marketplace/repo.go`
- Modify: `internal/manager/data/marketplace/store/repo.go`
- Modify: `internal/manager/biz/marketplace/usecase_test.go`（`fakeRepo` 增加 `Update`）
- Test: `internal/manager/biz/marketplace/custom_skill_test.go`
- Test: `internal/manager/data/marketplace/store/repo_test.go`

**Interfaces:**
- Consumes: `Usecase` 的 `repo`、`cfg.SystemSkillsRoot`、`reloadRegistries()`、`pathHasPrefix`、`copyTree` 所在包；`model.InstalledPack`。
- Produces:
  - `const SourceManual = "manual"`, `const SourceAI = "ai"`。
  - `type CustomSkillActivation struct { Mode string; Keywords []string }`（json tag `mode` / `keywords`）。
  - `type CustomSkillInput struct { Name, Description, WhenToUse string; Activation CustomSkillActivation; Body, Content, Source string }`。
  - `type CustomSkillView struct { Name, Description, WhenToUse string; Activation CustomSkillActivation; Body, Content, Source string }`。
  - `func (uc *Usecase) CreateCustomSkill(ctx context.Context, caller Caller, in CustomSkillInput) (*CustomSkillView, error)`。
  - `func (uc *Usecase) UpdateCustomSkill(ctx context.Context, caller Caller, name string, in CustomSkillInput) (*CustomSkillView, error)`。
  - `func (uc *Usecase) DeleteCustomSkill(ctx context.Context, caller Caller, name string) error`。
  - `func (uc *Usecase) GetCustomSkill(ctx context.Context, caller Caller, name string) (*CustomSkillView, error)`。
  - `func (uc *Usecase) CustomSkillSources(ctx context.Context) (map[string]string, error)`：返回 `pack_id -> source`，仅含 `manual` / `ai` 活跃行。
  - `func RenderCustomSkillContent(in CustomSkillInput, existing map[string]any) (string, error)`：结构化字段渲染完整 `SKILL.md`（保留 `existing` 中其它 frontmatter 键），并走 `chatruntime.ParseSkillMd` 校验。

- [ ] **Step 1: 写失败测试**

在 `custom_skill_test.go` 使用现有 `newTestUC` 写：`TestCreateCustomSkill_StructuredWritesFileAndReloads`（检查 `<root>/<name>/SKILL.md`、`chatruntime.LoadAll` 能加载该技能、`installed_skills` 行 `source=manual`、`install_path`、hash 非空、fake registry 已重载）；`TestCreateCustomSkill_RawContentVerbatim`；`TestCreateCustomSkill_RejectsBadNameCollisionAndRawNameMismatch`（`Bad`、`a-b`、`../x`、已存在行、raw frontmatter name 不一致）；`TestUpdateCustomSkill_PreservesUnknownFrontmatter`（初始内容含 `version`、`tools`、`metadata.requires.credentials`，结构化更新 description/body 后这些字段仍在，行 hash 更新）；`TestUpdateAndDeleteCustomSkill_RejectThirdPartySource`（`source=git` 返回 `ErrForbidden`）；`TestDeleteCustomSkill_RemovesDirRowAndReloads`；`TestGetCustomSkill_ReturnsRawAndFields`；`TestCustomSkillSources_OnlyManualAndAI`。在 `store/repo_test.go` 增加 `TestRepoUpdate`（更新 `display_name`、`manifest_sha256`、`updated_at` 后再读校验）。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/manager/biz/marketplace ./internal/manager/data/marketplace/store -run 'CustomSkill|TestRepoUpdate' -v`
Expected: FAIL（方法未定义 / `Repo` 缺少 `Update`）。

- [ ] **Step 3: 实现存储与自定义技能服务**

`repo.go` 的 `Repo` 接口增加 `Update(ctx context.Context, p *model.InstalledPack) error`；store 实现 `Where("id = ? AND deleted_at IS NULL").Updates(map[string]any{"display_name": ..., "version": ..., "manifest_sha256": ..., "capabilities_json": ..., "updated_at": p.UpdatedAt})`，找不到返回 `errs.ErrNotFound`；测试 `fakeRepo` 同步实现。

`custom_skill.go` 实现：
- 权限：所有方法先校验 `caller.IsAdmin()`，否则 `errs.ErrForbidden`；创建来源只接受空（→`manual`）或 `ai`。
- 名称校验 `^[a-z0-9][a-z0-9_]{0,63}$`；`installDir = filepath.Join(root, name)` 并用 `pathHasPrefix` 校验；创建时若 DB 行已存在、目录已存在，或注册表（对 `uc.skillReg` 做 `interface{ All() []*chatruntime.Skill }` 类型断言后）存在同名非自定义技能，返回 `errs.ErrConflict`/`errs.ErrInvalid`。
- 内容构建：`Content` 非空时按原文使用，但要求解析出的 frontmatter `name` 与 `name` 完全一致；否则用 `RenderCustomSkillContent`，更新时先读取现有文件 frontmatter map 作为 `existing` 以保留未受管字段；正文为 `input.Body`（更新时替换）。两种路径都写临时文件调用 `chatruntime.ParseSkillMd` 校验必填 `name`/`description`。
- 落盘：创建用 `<root>` 下临时目录写 `SKILL.md` 后 `os.Rename` 到 `installDir`；更新用目标目录内临时文件 rename 覆盖并保留旧内容用于失败回滚；DB 写失败删除 / 恢复文件。`installed_skills` 行字段：`PackID=name`、`DisplayName=name`、`Version=frontmatter.version`、`Source=manual|ai`、`InstallPath=installDir`、`ManifestSHA256=sha256(content)`、`SignatureState=model.SigStateUnsigned`、`CapabilitiesJSON` 为最小 `CapabilityDeclaration{PackID: name}`、`InstalledBy=caller.UserID`、`InstalledAt=uc.cfg.Now()`；更新时调用 `repo.Update` 更新 hash / version / capabilities / UpdatedAt。每次创建 / 更新 / 删除后调用 `uc.reloadRegistries()`。
- 删除：只允许 `manual`/`ai` 行；`pathHasPrefix` 校验后 `os.RemoveAll(installDir)`，`repo.DeleteSoft`，重载；不存在返回 `errs.ErrNotFound`。
- 读取：读取 `SKILL.md` 原文并用同一 frontmatter 解析 helper 返回 `CustomSkillView`（`Body` 为 frontmatter 后正文原文）。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/manager/biz/marketplace ./internal/manager/data/marketplace/store -run 'CustomSkill|TestRepoUpdate' -v`
Expected: PASS。

- [ ] **Step 5: 运行受影响包全测并提交**

Run: `go test ./internal/manager/biz/marketplace ./internal/manager/data/marketplace/store -race`
Expected: PASS。

```bash
git add internal/manager/biz/marketplace/custom_skill.go internal/manager/biz/marketplace/repo.go internal/manager/data/marketplace/store/repo.go internal/manager/biz/marketplace/usecase_test.go internal/manager/biz/marketplace/custom_skill_test.go internal/manager/data/marketplace/store/repo_test.go
git commit -m "feat(marketplace): add custom skill storage and service"
```

---

### Task 3: 自定义技能 HTTP API 与目录可编辑标记

**Files:**
- Modify: `internal/manager/server/marketplace/http.go`
- Modify: `internal/manager/server/marketplace/http_test.go`（stubSvc 补齐新方法）
- Modify: `internal/manager/biz/skill/service.go`
- Modify: `internal/manager/service/skill/runtime_catalog.go`
- Modify: `cmd/nexus-hilbert/bootstrap_extensions.go`
- Test: `internal/manager/server/marketplace/custom_skill_test.go`
- Test: `internal/manager/service/skill/runtime_catalog_test.go`

**Interfaces:**
- Consumes: Task 2 的 `CustomSkillView`、`CustomSkillInput`、`CustomSkillSources`；`requireAdmin` / `callerFromRequest` / `writeErr`；`skill.Service.WithExtraSkills`。
- Produces:
  - 路由：`GET /v1/skills/custom/{name}`、`POST /v1/skills/custom`、`PUT /v1/skills/custom/{name}`、`DELETE /v1/skills/custom/{name}`；create 201、get/update 200、delete 204；请求体为 `{name, description, when_to_use, activation:{mode,keywords}, body, content}`，限制 1 MiB；错误沿用 `{error, code}`。
  - `SkillSummary` 增加 `Editable bool \`json:"editable,omitempty"\``。
  - `skill.Service.WithExtraSkills(fn func(context.Context) []SkillSummary)`（extra 回调带 ctx）。
  - `func RuntimeCatalog(registry *chatruntime.SkillRegistry, customSources func(context.Context) map[string]string) func(context.Context) []managerbizskill.SkillSummary`：当 `customSources(ctx)[sk.Name]` 命中时 `source` 取该值且 `editable = true`，否则保持现有回退 `builtin` 且 `editable = false`。

- [ ] **Step 1: 写失败测试**

`server/marketplace/custom_skill_test.go` 断言：非 admin 调四个路由均 403、无认证 401；admin 创建转发字段到 stub 并返回 201；get/update/delete 路径参数与状态码正确；非法 JSON 400。`service/skill/runtime_catalog_test.go` 用 `chatruntime.NewSkillRegistry()` + `Add` 写入技能，构造 `customSources` 返回 `{"my_custom":"manual"}`，断言该条目 `Editable=true`、`Source="manual"`，其它条目 `Editable=false`、`Source="builtin"`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/manager/server/marketplace ./internal/manager/service/skill -run 'CustomSkill|RuntimeCatalog' -v`
Expected: FAIL（路由 / `Editable` / 新签名未实现）。

- [ ] **Step 3: 实现 HTTP 处理与目录接线**

`marketplace/http.go`：`Service` 接口加入 Task 2 四个方法；`Register` 注册四个路由；handlers 复用 `requireAdmin` 与 `writeErr`，POST 请求体解码 `CustomSkillInput`（`Source` 不来自请求体，固定 `manual`），PUT 用 URL 参数覆盖 `name`。`skill/service.go` 与 `runtime_catalog.go` 按上述签名修改；`runtime_catalog.go` 每次调用 `customSources(ctx)` 一次取映射。`bootstrap_extensions.go` 把 `skillSvc.WithExtraSkills(...)` 与 `skillHandler := managerserverskill.NewHandler(skillSvc)` 移到 `mpUC` 创建之后，传入：

```go
managersvcskill.RuntimeCatalog(runtime.bootstrapSkillReg, func(ctx context.Context) map[string]string {
    sources, err := mpUC.CustomSkillSources(ctx)
    if err != nil {
        log.Warn("skill: load custom skill sources", slog.Any("err", err))
        return nil
    }
    return sources
})
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/manager/server/marketplace ./internal/manager/service/skill ./internal/manager/biz/skill -run 'CustomSkill|RuntimeCatalog' -v`
Expected: PASS。

- [ ] **Step 5: 运行受影响包测试与构建并提交**

Run: `go test ./internal/manager/server/marketplace ./internal/manager/service/skill ./internal/manager/biz/skill -race`
Run: `go build ./cmd/nexus-hilbert`
Expected: PASS。

```bash
git add internal/manager/server/marketplace internal/manager/biz/skill/service.go internal/manager/service/skill/runtime_catalog.go internal/manager/service/skill/runtime_catalog_test.go cmd/nexus-hilbert/bootstrap_extensions.go
git commit -m "feat(skill): expose custom skill API and editable catalog entries"
```

---

### Task 4: AI 创建技能工具与审批链路

**Files:**
- Create: `internal/manager/biz/aiops/tools/create_skill.go`
- Test: `internal/manager/biz/aiops/tools/create_skill_test.go`
- Modify: `internal/manager/service/aiops/approval_adapters.go`
- Modify: `internal/manager/service/aiops/approval_executors.go`
- Modify: `cmd/nexus-hilbert/bootstrap_extensions.go`
- Test: `internal/manager/service/aiops/create_skill_approval_test.go`

**Interfaces:**
- Consumes: Task 2 的 `RenderCustomSkillContent`、`CreateCustomSkill`、`SourceAI`；现有 `basetool.BaseTool`/`ConfirmationSelfManaged`；approval `Propose`/`RegisterExecutor`；bootstrap 工具追加点（与 `install_skill` 同一 `AppendToolBag` 调用）。
- Produces:
  - 工具名 `ToolNameCreateSkill = "create_skill"`，`Class: "mutating"`，`Confirmation: basetool.ConfirmationSelfManaged`；参数 schema：`name`（必填）、`description`、`when_to_use`、`body`、`activation_mode`（enum `always`/`keyword`）、`activation_keywords`（字符串数组）、`content`（完整 `SKILL.md`，提供时优先）。
  - `SkillCreateProposer` 接口（定义在 `tools` 包），方法 `ProposeCreate(ctx context.Context, in CreateSkillProposal, sessionID string, userID uint64) (string, error)`；`CreateSkillProposal`（同样在 `tools` 包）含 `Name, Description, WhenToUse, Body, Content, ActivationMode string`、`ActivationKeywords []string`。
  - `create_skill` 审批 payload（JSON）：`name`、`summary`（`"<name> — <description>"`）、`command`（规范化后的完整 `SKILL.md`）、`content`、`user_id`。

- [ ] **Step 1: 写失败测试**

`tools/create_skill_test.go`：用假 proposer 断言 `InvokableRun` 返回 `pending_approval`，结构化字段被传入，提供 `content` 时优先于结构化字段，缺 `name` 或既无 `content` 又缺 `description`/`body` 时返回错误；`Info()` 为 `mutating` + `ConfirmationSelfManaged`。`service/aiops/create_skill_approval_test.go`：用 sqlite + `data/marketplace/store` + `marketplace.NewUsecase`（临时 `SystemSkillsRoot`）+ `approval.NewUsecase` 构造真实链路，注册 `SkillCreateProposer` 与 `ApprovalExecutors{Marketplace: mpUC}.Register(approvalUC)`，提案后检查 `payload` 的 `summary`/`command` 含完整内容且此时磁盘无文件；`approvalUC.RequireAuthorization(approval.AuthorizerFunc(...))` 后 `Approve`，断言 `<root>/<name>/SKILL.md` 生成、行 `source=ai`、raw name 不一致时执行报错且不落盘。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/manager/biz/aiops/tools ./internal/manager/service/aiops -run 'CreateSkill|create_skill' -v`
Expected: FAIL（工具与执行器未实现）。

- [ ] **Step 3: 实现工具、适配器与执行器**

工具 `InvokableRun` 只校验参数并调用 proposer，不写文件；返回 `{"status":"pending_approval","approval_id":...}` 与简短提示（参考 `install_skill` 的 LLM-facing message，不引导用户去其它页面）。`approval_adapters.go` 的 `SkillCreateProposer.ProposeCreate`：若 `Content` 为空调用 `managerbizmarketplace.RenderCustomSkillContent(CustomSkillInput{...}, nil)` 生成内容并校验，构造 payload（`Summary` 与 `Command=content`）调用 `Propose`，`Kind: "create_skill"`，标题 `"create skill: " + name`。`approval_executors.go` 在 `register(...)` 中加 `create_skill`：解码 payload，调用 `e.Marketplace.CreateCustomSkill(ctx, Caller{UserID: p.UserID, Role: "admin"}, CustomSkillInput{Name: p.Name, Content: p.Content, Source: managerbizmarketplace.SourceAI})`，返回 `{"created": ..., "warnings": ...}` JSON。`bootstrap_extensions.go` 在追加 `install_skill` 的同一 `AppendToolBag` 列表中加入 `aiopstoolsdec.Wrap(aiopstools.NewCreateSkillTool(managersvcaiops.SkillCreateProposer{Usecase: approvalUC}, log), cbDeps)`。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/manager/biz/aiops/tools ./internal/manager/service/aiops -run 'CreateSkill|create_skill' -v`
Expected: PASS。

- [ ] **Step 5: 运行受影响包测试并提交**

Run: `go test ./internal/manager/biz/aiops/tools ./internal/manager/service/aiops -race`
Expected: PASS。

```bash
git add internal/manager/biz/aiops/tools/create_skill.go internal/manager/biz/aiops/tools/create_skill_test.go internal/manager/service/aiops/approval_adapters.go internal/manager/service/aiops/approval_executors.go internal/manager/service/aiops/create_skill_approval_test.go cmd/nexus-hilbert/bootstrap_extensions.go
git commit -m "feat(aiops): let the assistant propose custom skills for approval"
```

---

### Task 5: 前端自定义技能 CRUD 与 AI 创建入口

**Files:**
- Modify: `web/src/api/skills.ts`
- Create: `web/src/components/skills/CustomSkillModal.tsx`
- Modify: `web/src/pages/Skills.tsx`
- Test: `web/src/pages/Skills.test.tsx`
- Test: `web/src/api/skills.test.ts`（若现有测试覆盖 API 客户端，则追加；否则跳过该文件）

**Interfaces:**
- Consumes: Task 3 的 `/v1/skills/custom` API 与 `SkillSummary.editable`；现有 `Modal`、`Tabs`、`Input`、`Textarea`、`Label`、`Button`、`useDialogs`、`useAuth`、`useI18n`、`createSession`。
- Produces:
  - `web/src/api/skills.ts`：`SkillSummary.editable?: boolean`；`CustomSkillActivation`、`CustomSkillInput`、`CustomSkillView` 类型；`getCustomSkill(name)`、`createCustomSkill(input)`、`updateCustomSkill(name, input)`、`deleteCustomSkill(name)`。
  - `CustomSkillModal` props：`{ open: boolean; mode: 'create' | 'edit'; name?: string; onClose(): void; onSaved(): void }`。

- [ ] **Step 1: 写失败测试**

在 `web/src/pages/Skills.test.tsx` 增加（沿用现有 `fetch` mock 方式）：admin 在目录页看到「新建技能」「AI 创建」按钮，非 admin 看不到；点击「新建技能」填写名称 / 描述 / 正文并保存时向 `POST /api/v1/skills/custom`（与现有请求前缀一致）发送结构化字段且成功后刷新列表；切到「高级 Markdown」保存时发送 `content`；`editable: true` 的行显示「编辑」「删除」，点击删除确认后发 `DELETE /v1/skills/custom/<name>`；点击「AI 创建」调用 `createSession` 并导航到 `/chat/<id>`。

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && npm test -- src/pages/Skills.test.tsx`
Expected: FAIL（按钮 / API 函数 / 弹窗不存在）。

- [ ] **Step 3: 实现 API 与页面**

`api/skills.ts` 增补类型与四个请求函数（`request('GET', '/skills/custom/'+encodeURIComponent(name))` 等，路径与现有 `/skills` 一致）。`CustomSkillModal.tsx`：使用 `Modal size="xl"`；顶部 Tabs 切换「表单 / 高级 Markdown」；表单字段为名称（编辑时禁用）、描述、适用场景、激活模式（always / keyword）、关键词（换行或逗号分隔）、正文；高级模式为完整 `SKILL.md` 文本域，编辑时用 `getCustomSkill` 返回的 `content` 初始化，创建时用当前表单生成模板；保存按当前 Tab 发送字段或 `content`；展示服务端错误并禁用重复提交，保存成功后调用 `onSaved`。`Skills.tsx`：`PageHeader` 的 `actions` 在 admin 时渲染「AI 创建」（新建会话后 `navigate('/chat/'+id, { state: { initialPrompt: tr('帮我创建一个技能。需求：', 'Help me create a skill. Requirements: ') } })`，与 `InstallChatBar` 同款模型选择可省略）和「新建技能」；管理 `editing` 状态挂载弹窗；`CatalogTab` 透传 `isAdmin` / `onEdit` / `onDelete`，`SkillRow` 在 `isAdmin && skill.editable` 时在操作列提供编辑 / 删除按钮（`stopPropagation`），删除使用 `useDialogs().confirmAction` 后调用 `deleteCustomSkill` 并刷新；`SkillDetailModal` 对 `editable` 技能把底部提示改为可编辑并展示编辑入口，非可编辑保持原文案。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd web && npm test -- src/pages/Skills.test.tsx`
Expected: PASS。

- [ ] **Step 5: 前端构建检查并提交**

Run: `cd web && npm run lint && npm run build`
Expected: PASS。

```bash
git add web/src/api/skills.ts web/src/components/skills/CustomSkillModal.tsx web/src/pages/Skills.tsx web/src/pages/Skills.test.tsx
git commit -m "feat(web): create and manage custom skills from the skills page"
```

---

### Task 6: skills.sh 输入提示、全量验证与视觉验收

**Files:**
- Modify: `web/src/pages/settings/Marketplace.tsx`
- Test: `web/src/pages/settings/Marketplace.test.tsx`
- Optional docs: 如发现 README/帮助文案列出安装源，保留最小同步（不新增文档结构）。

**Interfaces:**
- Consumes: Task 1 后端 skills.sh URL 支持；现有 `InstallCard` Git URL 输入。
- Produces: Git URL 页签提示与占位符说明支持 skills.sh 页面链接（原文不改写 URL，原样提交 `Source{type:'git', url, ref}`）。

- [ ] **Step 1: 写 UI 提示测试**

在 `Marketplace.test.tsx` 增加断言：Git URL 页签文案包含 skills.sh 页面链接提示；输入 `https://skills.sh/anthropics/skills/pdf` 提交时 `installPack` 收到 `{type:'git', url:'https://skills.sh/anthropics/skills/pdf'}`（不要求前端解析）。

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && npm test -- src/pages/settings/Marketplace.test.tsx`
Expected: FAIL（提示文案不存在）。

- [ ] **Step 3: 更新 `Marketplace.tsx` 文案**

Git URL 页签：`label={tr('Git / skills.sh 链接', 'Git / skills.sh URL')}`，`hint={tr('git clone --depth=1；支持 https / git+ssh 与 https://skills.sh/<owner>/<repo>/<skill> 页面链接（只安装选中的技能）', 'git clone --depth=1; supports https / git+ssh and https://skills.sh/<owner>/<repo>/<skill> page links (installs only the selected skill)')}`，placeholder 保持 GitHub 示例，不改提交逻辑。安装说明段落可在「4 种安装源」后补充 skills.sh 支持（中英文 `tr`）。

- [ ] **Step 4: 运行前端相关测试**

Run: `cd web && npm test -- src/pages/settings/Marketplace.test.tsx src/pages/Skills.test.tsx`
Expected: PASS。

- [ ] **Step 5: 全量验证与真实浏览器截图**

Run:
- `go test -race ./internal/manager/biz/marketplace ./internal/manager/data/marketplace/store ./internal/manager/server/marketplace ./internal/manager/biz/skill ./internal/manager/service/skill ./internal/manager/biz/aiops/tools ./internal/manager/service/aiops`
- `go test ./...`
- `make arch-lint`（工具缺失时如实说明未执行）
- `cd web && npm run lint && npm run build`
- 启动本地服务（或现有 dev 栈）在真实浏览器检查技能页新建 / 编辑 / 高级 Markdown / 删除 / AI 创建入口，以及扩展页 skills.sh 提示；覆盖 390、768、1280、1920 宽度、中英文与深浅主题，保存截图并实看布局 / 字号 / 颜色一致性；无法启动时如实记录。

- [ ] **Step 6: 提交**

```bash
git add web/src/pages/settings/Marketplace.tsx web/src/pages/settings/Marketplace.test.tsx
git commit -m "feat(web): document skills.sh link install support"
```
