# skills.sh 粘贴安装 + 手动 / AI 创建技能 — 设计文档

> 状态：待确认（2027-01-02，用户已选定：粘贴链接安装、只装选中技能、表单 + 高级 Markdown + AI 对话生成审批保存）
> 分支：`feat/skills-sh-and-custom-skills`（待建）
> 相关：[技能与扩展现有实现](../../../internal/manager/biz/marketplace/usecase.go)、[自定义 Agent 先例](../../../internal/manager/service/aiops/user_agent.go)

## 目标

1. **skills.sh 粘贴链接安装**：在扩展页或对话里粘贴 `https://skills.sh/<owner>/<repo>/<skill>`（或 `owner/repo`）即可安装；页面指向单个技能时只安装该技能及其目录内附属文件，不装整个仓库。
2. **手动创建 / 编辑 / 删除技能**：管理员在技能页通过表单 + 高级 Markdown 创建自定义技能，创建后可编辑、删除，落盘到持久化的 skills 根目录并立即热重载。
3. **AI 创建技能**：对话中描述需求，助手生成完整 `SKILL.md` 并通过新工具发起提案；用户在对话内确认卡片批准后落盘并热重载。

## 关键决策

| # | 决策 |
|---|---|
| 1 | skills.sh 链接在 marketplace 层统一规范化（HTTP 安装与 `install_skill` 审批执行共用同一入口），不依赖前端解析。 |
| 2 | 识别 `https://skills.sh/<owner>/<repo>/<skill>`（含 `www.`）与 `https://skills.sh/<owner>/<repo>`；`owner/repo` 简写继续走现有展开逻辑。 |
| 3 | 单技能安装：`git clone --depth=1` 后按技能 slug 定位技能目录（匹配目录名、frontmatter 原始 `name`、规范化后的 `name`）；只把该技能目录复制到 staging 根作为单技能 pack（根级 `SKILL.md`），pack ID = 技能 slug；目录内附属文件一并保留，不保留仓库其余内容。 |
| 4 | 技能定位要求唯一命中；0 个或多于 1 个命中都返回明确错误，不猜测。技能 slug 只允许 `[a-z0-9][a-z0-9_-]*`，且解析后的路径必须位于 clone 根目录内。 |
| 5 | 手动 / AI 创建的自定义技能落盘为 `<SKILLS_ROOT>/<name>/SKILL.md`（默认 `/var/lib/nexus-hilbert/skills/<name>/`），并在 `installed_skills` 表登记一行：`pack_id = name`、`source = manual`（手动）或 `ai`（AI 创建）、`manifest_sha256 = sha256(SKILL.md)`。这样它同时出现在「已安装」列表，复用现有卸载与热重载链路。 |
| 6 | 自定义技能 `name` 必须匹配 `^[a-z0-9][a-z0-9_]{0,63}$`（与 chatruntime 解析器一致，允许下划线、不允许连字符），创建后名称不可改；与内置技能、已安装 pack、当前注册表技能重名时拒绝。 |
| 7 | 自定义技能 CRUD 接口挂在 `/v1/skills/custom`，admin-only（与扩展安装权限一致）：`GET /v1/skills/custom/{name}` 读取编辑数据，`POST /v1/skills/custom` 创建，`PUT /v1/skills/custom/{name}` 更新，`DELETE /v1/skills/custom/{name}` 删除。只允许修改 / 删除 `source` 为 `manual` 或 `ai` 的技能；第三方已安装 pack 仍走扩展页卸载。 |
| 8 | 创建 / 更新请求二选一：结构化字段（`name`、`description`、`when_to_use`、`activation`、`body`）由服务端渲染 `SKILL.md`；或直接提交原始 `content`。两种方式都先经过 `chatruntime.ParseSkillMd` 校验（必填 `name`/`description`、名称合法），原始 `content` 的 frontmatter `name` 必须与路径 `name` 一致。写入采用临时目录 / 临时文件 + rename 的原子方式，DB 写失败时回滚目录。 |
| 9 | 目录列表接口 `/v1/skills` 的 `SkillSummary` 增加 `editable` 字段；`RuntimeCatalog` 通过注入的来源解析器（基于 `installed_skills` 行）只覆盖 `source` 为 `manual` / `ai` 的自定义技能：标注 `editable = true` 并返回对应 `source`。其他技能（含第三方已安装 pack）保持现有回退行为不变，避免顺带改变既有来源标签。前端只对 `editable` 为 true 的行展示编辑 / 删除操作。 |
| 13 | 结构化表单保存保留现有 `SKILL.md` 中未在表单暴露的 frontmatter 字段（`version`、`tools`、`metadata.requires`、`metadata.nexus_hilbert.*` 等）：读取现有文件，解析 frontmatter，仅覆盖受管字段 `name`、`description`、`when_to_use`、`activation` 与正文；高级 Markdown 模式按原文保存。创建时无既有字段。 |
| 14 | `create_skill` 工具既接受完整 `content`（完整 `SKILL.md`，可携带 `tools` / `requires` / `metadata` 等字段），也接受结构化字段；二者提供其一即可，同时提供时以 `content` 为准并按原始内容校验。 |
| 15 | `create_skill` 审批 payload 写入 `summary`（技能名 + 描述）与 `command`（完整待写入 `SKILL.md` 内容），复用现有内联审批卡（可滚动预览全文）和审批详情页，不新增审批卡片组件。 |
| 10 | 前端入口：技能目录页（管理员）新增「新建技能」按钮与创建 / 编辑弹窗（表单 + 高级 Markdown），自定义技能行内提供编辑 / 删除；扩展页新增「AI 创建技能」入口，打开预置提示的新会话，并在对话中复用 `install_skill` 式的确认卡片。 |
| 11 | AI 创建复用提案 — 确认链路：新增 `create_skill` 工具，参数为技能字段，`Class = mutating`；工具只提交提案（`kind = "create_skill"`，payload 含字段与提议用户），审批执行器以 admin 身份调用同一自定义技能创建服务，`source = ai`。受现有 agent 写操作开关约束。 |
| 12 | 非目标：不做 skills.sh 站点爬取 / 搜索目录 / 推荐列表；不实现 registry 安装；不允许 AI 修改已有技能；手动创建不支持附带二进制或附加文件（仅 `SKILL.md`）；不改变内置 `/skills` 镜像技能与 Edge 侧技能执行模型。 |

## 详细设计

### 1. skills.sh 链接规范化与安装

- 在 `internal/manager/biz/marketplace` 增加解析函数（如 `NormalizeSourceURL`）：
  - `https://skills.sh/<owner>/<repo>` / `https://www.skills.sh/<owner>/<repo>` → `{Type: git, URL: https://github.com/<owner>/<repo>.git}`。
  - `https://skills.sh/<owner>/<repo>/<skill>` → 同上并带 `Skill: <skill>`。
  - 其他 URL 与现有 `owner/repo` 简写保持原行为。
  - 忽略末尾斜杠、query、hash；路径段不符合 owner/repo/skill 形态时返回 `ErrInvalid`。
- `Source` 增加可选 `Skill` 字段（仅内存 / 内部使用，HTTP JSON 可兼容接受）；`install_skill` 工具仍只需传 URL，审批执行器把 URL 交给 `Marketplace.Install` 统一规范化。
- `fetchToStaging` 的 git 分支在 clone 完成后：
  - 未指定 `Skill`：保持现有整仓 pack 行为。
  - 指定 `Skill`：在 clone 根下递归查找 `SKILL.md`（跳过 `.git`、符号链接逃逸），匹配规则：所在目录 basename、frontmatter 原始 `name`、规范化后 `name` 任一等于 slug（slug 与名称统一按连字符/下划线等价比较）；要求唯一命中；把命中技能目录复制到 `<stage>/<skill>/`（保留其内部相对路径），让 `DetectContainer` 将其识别为根级 `SKILL.md` 的单技能 bare pack，pack ID 即技能 slug。
  - 复制时拒绝符号链接指向 clone 根之外的文件，沿用现有 `escapes_root` 检查语义。
- 扩展页「Git URL」输入框的提示补充支持 skills.sh 页面链接；对话安装提示文案同步。安装后仍展示现有 Capability 摘要确认 / 回滚弹窗。

### 2. 自定义技能 CRUD

- 领域层放在 `internal/manager/biz/marketplace`（复用该用例已持有的 `SystemSkillsRoot`、`installed_skills` repo、`reloadRegistries()`）：
  - `CreateCustomSkill(ctx, caller, input{Name, Description, WhenToUse, Activation, Body, RawContent, Source})`：校验名称 / 冲突 / 解析；写 `<root>/<name>/SKILL.md`；写 `installed_skills` 行（source 为 `manual` 或 `ai`）；热重载。
  - `UpdateCustomSkill(ctx, caller, name, input)`：只允许 `manual`/`ai`；名称不可变；结构化更新保留原有 `SKILL.md` 未受管 frontmatter 字段，原始 `content` 更新按原文保存；重写文件并更新行内 `manifest_sha256`、`updated_at`；热重载。
  - `DeleteCustomSkill(ctx, caller, name)`：只允许 `manual`/`ai`；删除目录 + 软删行；热重载。
  - `GetCustomSkill(ctx, caller, name)`：返回原始 `content`、解析后的结构化字段与 pack 信息，供编辑弹窗使用。
  - 若文件系统写成功而 DB 失败，删除刚写入的目录；若更新时 DB 失败，尽量恢复旧文件内容。
- HTTP：在 marketplace handler 或 skill handler 注册 `/v1/skills/custom` 路由，复用 `requireAdmin`；响应与错误结构沿用现有 `{error, code}`。更新已有 `SkillSummary` DTO（`editable`）及测试。
- Catalog 标注：
  - `RuntimeCatalog` 接受一个可选的来源解析器；cmd 装配时注入基于 marketplace repo 的查询：按技能名查 `pack_id = name` 的活跃行，`source` 为 `manual`/`ai` 时 `editable = true` 且 `source` 取该值；否则保持原逻辑。
  - 保证 `/v1/skills` 列表在创建 / 更新 / 删除后能反映新状态（重新拉取或复用热重载后的注册表）。
- 前端技能目录页：
  - 管理员在工具栏看到「新建技能」；弹窗含表单（名称、描述、适用场景、激活模式 / 关键词、正文 Markdown）与「高级 Markdown」模式（直接编辑完整 `SKILL.md`）；编辑时回填。
  - `editable` 的行显示编辑 / 删除操作，删除需二次确认；保存 / 删除后刷新目录并提示结果；非管理员和内置 / 第三方技能不显示这些操作。
  - 遵守前端设计规范：复用现有 `Modal`、`Input`、`Button`、`EmptyState` 等组件与 `.og-*` 样式，所有文案 `tr('中文', 'English')`，覆盖窄屏、中间标题与常见宽度、深 / 浅主题，并保留真实浏览器截图。

### 3. AI 创建技能

- 新工具 `internal/manager/biz/aiops/tools/create_skill.go`：
  - 名称 `create_skill`，参数 JSON Schema：可选 `content`（完整 `SKILL.md` 原文）；或结构化字段 `name`、`description`、`when_to_use`、`body`（markdown）、`activation_mode` / `activation_keywords`。二者至少提供一个；同时提供时以 `content` 为准。
  - `Class: "mutating"`，`ConfirmationSelfManaged`；`InvokableRun` 只调用 proposer 提交通知审批，不直接落盘，返回 `pending_approval` 与简短回复指引。
- `internal/manager/service/aiops`：
  - `approval_adapters.go`：`SkillCreateProposer`，提案 `kind = "create_skill"`，标题 `create skill: <name>`，payload 含字段、规范化后的完整内容、`summary`（名称 + 描述）、`command`（完整待写入内容，供现有内联审批卡滚动预览）与 `user_id`。
  - `approval_executors.go`：注册 `create_skill` 执行器，以 `Role: "admin"` 调用 `Marketplace.CreateCustomSkill`（`Source: "ai"`），返回技能名、版本 / 描述与 warnings。
- 装配：`cmd/nexus-hilbert/bootstrap_extensions.go` 与 `install_skill` 一起追加到运行时工具包（受现有 agent 写操作开关约束）。
- 前端入口：扩展页 / 技能目录页（管理员）增加「AI 创建」按钮，新建会话并预置提示（类似 `InstallChatBar`），引导助手生成 `SKILL.md` 并调用 `create_skill`；确认卡片复用现有审批 UI。
- `installed_skills.source` 对 AI 创建记录为 `ai`，同样出现在已安装列表并可在自定义技能入口编辑 / 删除。

## 风险与兼容

- 现有 `install_skill` 与 marketplace 安装行为对普通 git / tarball / local / upload 不变。
- 旧数据兼容：`installed_skills` 新增 `manual`/`ai` 来源值无需迁移；`SkillSummary` 新增字段对旧前端兼容（可选字段）。
- 并发：同一技能名的创建 / 更新 / 删除需防止并发竞争；写入使用临时目录与 rename，并在用例层串行化同一根目录的变更或依赖 rename 原子性 + 冲突校验。
- 安全：两处入口均要求 admin 或人工审批；技能名与路径严格白名单；禁止路径穿越和逃逸符号链接；AI 生成内容仍通过同一解析校验；避免误改 / 误删第三方 pack。

## 验证要点

- Go：skills.sh URL 解析（2 / 3 段、www、尾斜杠、非法形态）；多技能仓库只装选中技能及附属文件、歧义 / 缺失报错；自定义技能创建 / 更新 / 删除 / 冲突 / 非法名 / 路径安全 / DB 回滚；`ParseSkillMd` 校验；热重载后注册表可见；`create_skill` 提案与审批执行器；HTTP 权限 admin-only；对受影响包 `go test -race`。
- 前端：技能页创建 / 编辑 / 删除与高级 Markdown 切换、错误与加载态、`editable` 控制；扩展页 skills.sh 输入与 AI 创建入口；`npm test -- <相关测试路径>`、`npm run build`、`npm run lint`；真实浏览器在 390 / 768 / 1280 / 1920 宽度、中英文、深浅主题截图检查。
- 依赖边界 `make arch-lint`；PR 前按贡献指南运行 `go test ./...`。
