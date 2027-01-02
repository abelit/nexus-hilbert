# 演示稿视觉系统升级（编辑感浅色 + 深空科技深色 + 三态主题）— 设计文档

> 状态：已确认方向（2027-01-02，用户选定「编辑感浅色为主，深空科技作为深色主题」）
> 分支：`feat/slides-editorial-midnight`
> 相关：[基础设计](2027-01-02-html-slides-presentation-design.md)、样张 [style-comparison.html](../../design/slides/style-comparison.html)

## 目标

1. 重做平台模板视觉系统：**浅色 = 编辑感（Editorial）**，**深色 = 深空科技（Midnight）**；切换主题时结构/排版/配色一起切换，而不是简单反色。
2. 演示稿本身支持 `light`、`dark`、`system` 三种主题模式：`system` 跟随 `prefers-color-scheme` 并监听系统变化；播放器工具条提供主题切换（跟随系统 / 浅色 / 深色），键盘 `T` 循环切换；打印跟随当前解析主题。
3. 扩展结构化内容以支撑更有表现力的页面：新增 `statement`、`compare`、`steps`、`closing` 版式；新增 `kicker`/`lead`/`tags`/`stat`/`stat_label`/`footer` 及 KPI `tone`/`spark`、表格 `status_column` 等可选字段。保持旧版式与旧输入兼容。
4. 让产品智能体真正用上设计技能：新增内置 `slides_design` SKILL.md（目录 `skills/slides-design/`），打包进 manager 镜像并默认可被 `load_skill` 发现；`create_slides` 说明与工作流生成提示引导加载/遵循它。
5. 继续遵守安全模型：结构化内容、`html/template` 转义、无 raw HTML/CSS/JS 输入、无外链资源、自包含单文件、字体仅系统字体。

## 关键决策

| # | 决策 |
|---|---|
| 1 | 一个模板、一套语义化标记，通过 `html[data-theme="light"]` / `[data-theme="dark"]` 切换两套视觉系统（编辑感 / 深空科技）；装饰艺术图两套都内嵌，按主题显示。 |
| 2 | `theme` 取值 `light\|dark\|system`，空值默认 `system`（旧 HTML 不受影响；新生成默认跟随观看者系统）。 |
| 3 | 模板 head 内嵌极小可信主题引导脚本，首屏绘制前解析 `system` 并设置 `data-theme`；无脚本环境（缩略图）回落浅色编辑感封面。 |
| 4 | 新增布局：`statement`（观点页：`title` 为观点，`lead` 支撑，`tags` 标签）、`compare`（`compare` 对象）、`steps`（`steps` 1–4 项，确实有顺序时用）、`closing`（结束页，浅色主题下用墨色反白版面）。 |
| 5 | 新增可选字段（rune 上限）：deck `kicker` 60、`footer` 120；slide `kicker` 60、`lead` 400、`tags` ≤4 ×60、`stat` 60、`stat_label` 60；`compare.left_title/right_title` 80、`rows` ≤6（`label`/`before`/`after` 60、`delta` 24）；`steps` ≤4（`title` 80、`detail` 200、`meta` 60）；`stats[].tone` 取 `good\|warn\|bad\|neutral`（默认 neutral），`stats[].spark` 2–12 个有限数字；`table.status_column` 为 1-based 列号（0 表示无），该列按关键词映射 good/warn/bad/neutral 状态胶囊。 |
| 6 | 旧布局 `title`/`section`/`bullets`/`kpi`/`columns`/`table`/`chart` 全部保留并重绘；`section` 自动生成 `01`/`02` 序号；`chart` 继续用服务端 SVG 柱状图，配色按两套主题各自经过 dataviz 校验（浅色蓝/橙/青/黄，深色对应深色步进）。 |
| 7 | 图表/卡片/状态/KPI 颜色使用 CSS 变量 token；浅色系列色以验证过的分类色序在 `#ffffff` 表面通过，深色在 `--panel` 等效表面 `#0b1324` 通过。 |
| 8 | 内置技能：仓库根新增 `skills/slides-design/SKILL.md`；镜像 `COPY /app/skills /skills` 并设置 `NEXUS_HILBERT_BUILTIN_SKILLS_ROOT=/skills`，仍可用环境变量覆盖；内容覆盖叙事结构、版式选择、主题选择、写作长度、图表与表格用法。 |
| 9 | `create_slides` 的 schema/说明补齐新字段并提示"PPT/演示前先调用 load_skill 读取 slides_design"；工作流生成提示同步列出新布局/字段与默认 theme=system。 |

## 非目标

- 不引入 Minimal 第三风格（保留为后续可能）。
- 不引入外部字体/图片/JS 库；不接受任意 HTML/CSS。
- 不改页面产物列表/分享/权限模型，不改演示稿安全沙箱与 CSP 文案。
- 不做主题偏好跨设备持久化；deck 内切换为当前文档状态（重新打开回到 deck 指定模式）。

## 验证要点

- Go：schema/校验边界、转义（含 statement 数字高亮、状态列、kicker/footer）、渲染两套主题标记、主题引导脚本、fixture 重生成；`go test -race` 受影响包 + `go test ./...`。
- 前端/E2E：重新生成 fixture；Playwright 断言默认 `system` 跟随 `prefers-color-scheme`、主题按钮/`T` 循环切换 light/dark/system、两套主题下近限内容不裁切、打印页数、沙箱隔离；更新既有断言。
- 技能：`skills/slides-design/SKILL.md` 可被 `LoadAll` 解析；镜像包含该目录；`load_skill` 目录可见。
- 真实浏览器截图对比 light/dark 与 390–1920 宽度；`make arch-lint`（若可用）。
