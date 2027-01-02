# 演示稿视觉系统升级实现计划

> **For agentic workers:** 按任务逐步实现并验证。Spec: `docs/superpowers/specs/2027-01-02-slides-visual-system-design.md`

**Goal:** 浅色编辑感 + 深色深空科技双视觉系统、`light/dark/system` 三态主题、新字段/版式、内置 `slides-design` 技能。

**Architecture:** 保留 `html/template` + 内嵌 CSS/JS；模板统一语义标记，`html[data-theme]` 切换两套 token/样式；head 内嵌主题引导脚本；`deck.js` 增加主题模式循环与系统监听；schema 增量字段向后兼容。技能以 `skills/slides-design/SKILL.md` 打包进镜像并默认加载。

---

### Task 1: Schema & 校验扩展
- 修改 `internal/manager/biz/slides/deck.go`：新增 `ThemeSystem`；Deck `Kicker`/`Footer`；Slide `Kicker`/`Lead`/`Tags`/`Stat`/`StatLabel`/`Compare`/`Steps`；`Compare`/`CompareRow`/`Step` 类型；Stat `Tone`/`Spark`；Table `StatusColumn`；新布局 `statement`/`compare`/`steps`/`closing`；全部上限/形状/tone/finite 校验；默认空 theme 为 system。
- 更新/新增 `deck_test.go`：全部版式、边界、错误信息、无效 tone/spark/status_column、默认 system、`closing` 必填 title。

### Task 2: 渲染器 & 模板 & CSS/JS
- 重写 `assets/deck.html.tmpl`：统一语义标记 + 双主题装饰 SVG + 主题引导脚本 + 主题切换按钮；新布局/字段渲染；状态胶囊/数字高亮/隐藏图表数据表。
- 重写 `assets/deck.css`：浅色编辑感 + 深色深空科技两套 token 与组件样式（参考 `docs/design/slides/style-comparison.html`，统一类名）；打印样式兼容两套主题；密集自动适配样式。
- 更新 `assets/deck.js`：主题模式循环（system→light→dark）、`T` 键、`matchMedia` 监听、HTML data-theme/data-theme-mode 维护、按钮 aria 标签；保留并适配既有导航/全屏/概览/备注/打印/自动适配/交互键隔离。
- 修改 `render.go`：Deck/Theme 视图、slideView 新字段、section 自动序号、状态列 tone、数字高亮 HTML（转义安全）、sparkline SVG、图表 SVG 重样式（两套 token 类）、dense 启发式覆盖新布局；更新/新增 `render_test.go`。

### Task 3: 工具 schema、提示词与内置技能
- 更新 `internal/manager/biz/aiops/tools/create_slides.go`：描述/WhenToUse 引导 `load_skill` 读取 `slides-design`；schema 增加新字段/布局/theme system/tone/spark/status_column/limits；更新 `create_slides_test.go`。
- 更新 `internal/manager/biz/flow/generate.go`：提示词列出新布局/字段/theme system 与设计规则；更新 `generate_test.go`。
- 新增 `skills/slides-design/SKILL.md`（完整设计指南）；确保 `chatruntime.LoadAll` 可解析（frontmatter 符合现有规则）；更新 `deploy/Dockerfile.nexus-hilbert` `COPY skills /skills`；把 `cmd/nexus-hilbert/runtime_builder.go`、`runtime_builder_v2.go`、`bootstrap_extensions.go` 内置技能默认根设为 `./skills`（env 覆盖）；补解析/加载测试。

### Task 4: Fixture、E2E、截图与全量验证
- 更新 `e2e_fixture_test.go` 示例 deck 以展示新版视觉（保留既有 e2e 文本标记；可新增覆盖新布局的 fixture/用例）；重生成 `web/e2e/fixtures/*.html`。
- 更新 `web/e2e/html-slides.spec.ts`：主题默认 system（模拟 colorScheme）、按钮/`T` 切换 light/dark/system、两主题下自动适配/不裁切、打印页数、沙箱隔离；既有断言兼容；截取 light/dark 截图。
- 运行受影响 `go test -race`、`go test ./...`、`make arch-lint`、前端 build/lint/tests、Playwright 两套 spec；实看截图并如实记录。
