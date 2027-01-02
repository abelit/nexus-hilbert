# HTML 演示文稿（Agent 生成的 PPT 报告）— 设计文档

> **状态：** 待评审（2027-01-02）
> **分支：** `feat/html-slides-presentation`（基于 `main`）
> **涉及模块：** `internal/manager`（新增 `biz/slides`，改 `biz/aiops/tools`、`data/pages`、`model/pages`、`server/pages`、`biz/flow`、`service/flow`、`service/externalmcp`）、`cmd/nexus-hilbert`、`web`

## 背景与目标

运维/汇报场景里，用户希望让 Agent 把分析结果生成成一份"能像 PPT 一样一页页播放的 HTML 报告"。现有 `serve_page` 已经能把模型生成的静态 HTML 托管到「日常 → 产物」，有列表、预览、全屏打开、30 天分享链接和删除，但它面向的是普通网页报告：服务端和查看器都禁用了脚本，无法提供翻页、全屏、概览这类演示交互。

用户在三个方案中选定 **方案 A：平台模板 + 自包含 HTML 演示稿**。Agent 只提供结构化的每页内容，平台用可信模板和播放运行时渲染出完整、自包含的 HTML 文件；播放脚本由平台提供，不是模型生成。

目标：

1. **Agent 能力 `create_slides`**：在对话与工作流（tool 节点）中可用；接收结构化演示内容，校验后渲染为自包含 HTML 并托管，返回可点击的产物链接。
2. **像 PPT 一样播放**：16:9 舞台，键盘/按钮/触摸翻页、全屏、概览、页码与进度、演讲者备注、URL hash 定位、打印 / 导出 PDF。
3. **归档与入口**：产物页新增「演示」tab（`/pages?tab=slides`），列表缩略图、预览、全屏放映、分享（公开链接直接可播放）、下载 HTML 离线播放、删除。复用现有存储、分享、删除和来源标记。
4. **安全边界**：不改普通 `serve_page` 页面的零脚本安全模型；只有 `kind=slides` 的产物走受控脚本沙箱。模型不提供 HTML/CSS/JS，全部内容经 `html/template` 转义。
5. **质量与一致性**：版式遵循 [前端设计语言与开发规范](../../design/frontend-design-language.md)，图表遵循 dataviz 规范；中英文、深浅主题、窄屏与可访问性都要可用。

## 非目标

- 不支持模型自由编写 HTML / CSS / JS 演示稿，不接受原始 HTML 字段。
- 不在 v1 支持图片、视频、外部字体或外链资源（CSP 禁止外联；图片留待后续评估）。
- 不做 `.pptx` 导入/导出、在线编辑、多人协作、演讲者双屏模式。
- 不改定时报告（`report`）的生成链路；需要时由工作流或任务调用 `create_slides`。
- 不新增侧栏菜单项：入口归属「日常 → 产物 → 演示」。
- v1 不把 `create_slides` 暴露到外部 MCP：外部 MCP 请求体全局上限为 64 KiB（`internal/manager/server/externalmcp/http.go`），与合法 deck 体积冲突，放宽上限影响所有外部 MCP 调用；同时 `ReviewArguments` 会脱敏名为 `value` 的字段，会误伤 KPI 数值。后续若需要，单独评估请求上限与脱敏规则。
- 不要求幻灯片跟随控制台的明暗主题；主题在生成时由 `theme` 固定，保证分享和离线播放一致。

## 已确认决策

| # | 决策 |
|---|---|
| 1 | 采用方案 A：平台模板 + 自包含 HTML，播放运行时由平台提供。 |
| 2 | 入口为产物页新增「演示」tab（`/pages?tab=slides`），命令面板增加「演示文稿」直达；不新增侧栏项。 |
| 3 | 复用 `pages` FileStore 与目录布局，元数据新增 `kind`（`page` / `slides`）与 `slide_count`；无数据库变更。 |
| 4 | 新工具名 `create_slides`；`Class=write`、`ConfirmationNotRequired`，与 `serve_page` 一样登记为 core 且绕过只读/写开关过滤（只产生无害产物）。 |
| 5 | 幻灯片响应使用独立 CSP：沙箱允许 `allow-scripts`、**绝不允许** `allow-same-origin`；只允许内联脚本/样式与 `data:` 图片，禁止一切网络访问。 |
| 6 | 工具入参是结构化 slides（版式 + 内容），不接受原始 HTML；v1 版式：`title`、`section`、`bullets`、`kpi`、`table`、`chart`（柱状图）、`columns`；`theme` 取 `light`（默认）或 `dark`。 |
| 7 | 沿用现有 SPA 路由 `/pages/:id`（列表内预览）和 `/pages/:id/view`（新标签全屏查看），按产物 `kind` 分流到普通查看器或演示查看器。 |
| 8 | 下载 HTML 由前端读取正文后以 Blob 保存，不新增后端下载端点。 |
| 9 | 封面不自动插入：第 1 页由 `slides[0]` 提供（通常是 `title` 版式）；该版式省略 `title`/`subtitle` 时回退到 deck 的 `title`/`subtitle`；`slide_count == len(slides)`，页数上限 40 含封面。 |
| 10 | 演示稿 `#N` 深链与 `history.replaceState` 只保证在公开分享与下载文件中生效；应用内 srcdoc 从第 1 页开始，`replaceState` 用 try/catch 降级，v1 不做父窗口↔iframe 的跳页协议。 |
| 11 | 打印保留 deck 所选主题（`print-color-adjust: exact`），不强制切浅色；`light` 是默认主题，也是推荐的打印主题。 |

## 约束与现状

- **已有产物链路**：[serve_page.go](../../../internal/manager/biz/aiops/tools/serve_page.go) 通过 `PageStore.SavePage` 写入 `internal/manager/data/pages/files.go` 的 `pages/<id>/index.html` + `meta.json`；[http.go](../../../internal/manager/server/pages/http.go) 提供列表、删除、鉴权读取 `/api/pages/{id}`、公开分享 `/api/p/{token}` 与 30 天签名 token。
- **现有安全策略**：普通页面响应头为 `sandbox allow-popups allow-downloads`；[HostedPageViewer.tsx](../../../web/src/components/HostedPageViewer.tsx) 的 iframe 带 `allow-same-origin` 且注入 `script-src 'none'`，并用父窗口直接 `print()`。这条链路必须保持不动，现有 `web/e2e/hosted-page-print.spec.ts` 继续覆盖。
- **工具装配顺序**：聊天运行时在 `pageStore` 装配前就编译好了 tool bag，`serve_page` 是在 [bootstrap_extensions.go](../../../cmd/nexus-hilbert/bootstrap_extensions.go) 中后置 `AppendToolBag` 才能被聊天模型调用；`Registry.BuildBaseTools` 负责 fresh bag 与工作流 `ToolInvoker`。新工具必须同时走这两条路径，并补 [toolbag.go](../../../internal/manager/biz/aiops/tools/toolbag.go) 的 `tierByName`、v2/v3 `worker.go` 的 `alwaysAvailableTools`。
- **分层**：`internal/manager/biz/slides` 归 `manager_biz`；工具包与它同 BC，可直接依赖；`data/pages` 只存字节和元数据，不渲染模板。无新增第三方 Go 依赖，模板用标准库 `html/template` + `embed`。
- **前端规范**：复用 `PageHeader`、`Tabs`、`Modal`、`EmptyStateCard`、`Button` 等公共组件；文案全部 `tr('中文', 'English')`；修改涉及真实浏览器视觉验收、截图与响应式检查。
- **无独立 CSP 影响 srcdoc**：控制台 SPA 本身不发送 CSP，`srcdoc` iframe 只受 iframe `sandbox` 和文档内 meta CSP 约束；公开分享是顶层文档，受响应头 CSP 约束。

## 可选方案与取舍

| 方案 | 说明 | 结论 |
|---|---|---|
| **A（采用）** | 平台模板 + 可信运行时，Agent 只填结构化内容，输出自包含 HTML；专用沙箱播放；可分享、可下载离线播放。 | 最贴合"HTML 格式 PPT"，安全边界清晰（脚本是平台写的），同一份 HTML 在应用内、公开链接、离线三种场景表现一致。 |
| B | 结构化 Deck JSON + 平台 React 原生播放器；公开分享与离线导出需另做独立渲染/导出。 | 平台内体验与一致性最好，但产物不是可带走的 HTML 文件，工作量和分叉更大，放弃。 |
| C | 复用现有 `serve_page` 写纯静态 CSS 幻灯片，查看器外壳翻页。 | 改动最小、零脚本，但公开分享和离线基本失去键盘播放、全屏与概览，不像 PPT，放弃。 |

## 总体设计

### 1. 工具 `create_slides`

文件：`internal/manager/biz/aiops/tools/create_slides.go`。

入参 JSON（`additionalProperties: false`，严格解码并拒绝尾随内容）：

```json
{
  "title": "必填：演示文稿标题",
  "subtitle": "可选：演示文稿副标题（title 版式未写 subtitle 时作为封面副标题回退）",
  "theme": "可选：light（默认）或 dark",
  "slides": [
    {
      "layout": "title | section | bullets | kpi | table | chart | columns",
      "title": "本页标题（title 版式可省略）",
      "subtitle": "可选副标题",
      "bullets": [{ "text": "要点", "detail": "可选补充说明" }],
      "stats": [{ "label": "指标名", "value": "数值", "hint": "可选说明" }],
      "columns": [{ "heading": "分栏标题", "bullets": ["要点"] }],
      "table": {
        "headers": ["列名"],
        "rows": [["单元格"]],
        "caption": "可选表注"
      },
      "chart": {
        "labels": ["类别"],
        "series": [{ "name": "系列", "values": [1.5, 2.3] }],
        "unit": "可选单位",
        "caption": "可选图注"
      },
      "notes": "可选演讲者备注"
    }
  ]
}
```

- `slides` 1–40 页；所有文本字段按 rune 计长度并设置上限，保证单文件有界（目标 < 500 KB）：deck `title` 200、`subtitle` 200；slide `title` 120、`subtitle` 200、`notes` 1000；`bullets` ≤ 8（`text` 300、`detail` 500）；`stats` ≤ 6（`label`/`value` 60、`hint` 120）；`columns` ≤ 3 栏 × 6 条（`heading` 80、要点 200）；`table` ≤ 8 列 × 15 行（表头 60、单元格 120，`headers` 与每行列数必须一致）；`chart` ≤ 4 个系列 × 12 个点（`labels` 数量与每个系列 `values` 数量一致，数值必须为有限数字，禁止 NaN/Inf）；`caption`/`unit` 160。
- 按版式校验必填内容（例如 `table` 必须有 `headers` 与 `rows`，`chart` 必须有 `labels` 与非空 `series`，`kpi` 必须有 `stats`），缺字段或超限时返回可直接修正的错误，不落盘。未使用的字段允许为空，模板忽略即可；不要因多余字段拒绝（但未知顶层/页级字段仍拒绝）。
- 封面与页数：`Render` 不自动插入封面页，第 1 页由 `slides[0]` 提供（通常是 `title` 版式）；`title` 版式未写自己的 `title`/`subtitle` 时分别回退到 deck 的 `title`/`subtitle`。`slide_count == len(slides)`，40 页上限包含封面；deck `title` 同时用于页面 `<title>` 与产物标题，`subtitle` 只在 cover 回退时显示。
- 成功返回 `{ "id", "url": "/pages/<id>", "slide_count", "note" }`，`note` 提醒模型用 Markdown 链接呈现（`[播放演示文稿](/pages/<id>)`），说明可在「产物 → 演示」查看，公开分享和下载不在此处展开。
- `Info`：中文 `WhenToUse` 指向"PPT / 幻灯片 / 演示 / 汇报材料"，普通网页报告仍用 `serve_page`；提示模型基于已有数据生成、不要编造数字、语言跟随用户。`Class: "write"`，`Confirmation: not-required`，无 `Origin`。
- 不接 `toolresult` 表格绑定（v1 不处理大结果行绑定）；需要数据时先通过查询工具拿到内容再组织 slides。

接入点（与 `serve_page` 对齐）：

- `tools/registry.go`：新增 `slidesStore SlidesStore` + `SetSlidesStore`，`BuildBaseTools` 在 store 非 nil 时追加 `NewCreateSlidesTool`。
- `cmd/nexus-hilbert/bootstrap_extensions.go`：同一 `pageStore` 同时 `SetPageStore` / `SetSlidesStore`，并把它 `AppendToolBag` 到 v2/v3 聊天运行时（`quickDeps`，与 `serve_page` 同批），更新日志文案。
- `tools/toolbag.go`：`create_slides` → `core`（小 schema、对话高频目标）。
- v2/v3 `chatruntime/worker.go`：`alwaysAvailableTools["create_slides"] = true`（只产出无害产物，与 `serve_page` 同一理由）。
- `service/flow`：`MergeBag` 自动获得该工具；`catalog.go` 补充中文标签「生成演示文稿」与描述；`flow/generate.go` 的生成提示增加"生成 PPT/演示时：llm 节点输出 slides JSON → tool `create_slides`"的范式与示例。`CoerceArgsToSchema` 已能把 JSON 字符串 `{{nodes.x.output.answer}}` 解析为数组，补一条测试锁定。
- `service/externalmcp`：v1 不暴露 `create_slides`（见非目标），`BuiltinWriteTools` 保持不变。
- 产物来源沿用 `basetool.WithArtifactSource`（聊天 `chat`、工作流 `workflow`）。

### 2. 模板与渲染：`internal/manager/biz/slides`

新包，提供 `Validate(deck)` 与 `Render(deck) (html []byte, slideCount int, err error)`；模板资产用 `//go:embed` 内置：

- `assets/deck.html.tmpl`：整体页面骨架；
- `assets/deck.css`：主题变量、版式、16:9 舞台、打印样式；
- `assets/deck.js`：可信播放运行时。

渲染规则：

- 只用 `html/template`，所有用户内容经转义；不存在跳过转义的字段。图表由 Go 生成内联 SVG（v1 柱状图：1–4 个系列、最多 12 类，带坐标轴/图例/单位，`role="img"` + 可访问标题，并附视觉隐藏的数据表），配色遵循 dataviz 规范，在浅/深主题下保持对比度。
- 页面结构：`<html data-theme>`；`<main class="deck-stage">` 内每页一个 `<section class="slide" data-slide="N">`；**第 1 页服务端直接带 `data-active`**，这样禁用脚本的缩略图和旧版本查看器也能看到封面。控制条、概览层、备注层由模板输出并由运行时控制显隐。
- 固定 1280×720 设计比例；16:9 舞台在任意视口/iframe 中居中留黑并等比缩放，不依赖脚本（CSS 容器相对单位或等价方案由实现选择）；字号和间距使用比例单位，390px 到 1920px 均不溢出。字体为系统 UI 字体栈，不加载外部字体。
- 主题：`light`、`dark` 两套 CSS 变量，沿用控制台 zinc / indigo / 语义色；主题在生成时固定，写入 `<html data-theme>`。
- 文档内 meta CSP（所有场景生效）：

  ```text
  default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline';
  img-src data:; font-src data:; connect-src 'none'; frame-src 'none';
  object-src 'none'; base-uri 'none'; form-action 'none'
  ```

  保证下载到本地离线打开时也不会发起任何网络请求。
- 运行时能力（纯原生 JS，无依赖、无网络、无动态求值）：
  - 翻页：`←` / `→` / `PageUp` / `PageDown` / `Space` / `Shift+Space` / `Home` / `End`；屏幕按钮与触摸左右滑动；页码 `当前 / 总数` 与顶部进度条；读取 `location.hash`（`#N`）做初始定位，翻页时 `history.replaceState` 更新 hash，失败（如不透明源沙箱拒绝）用 try/catch 静默降级，不影响翻页。该深链在公开分享与下载文件中生效；应用内 `srcdoc` 总是从第 1 页开始。
  - `F`：对 `document.documentElement` 调 `requestFullscreen()`（失败不报错，全屏新标签页本来已是满视口）；`Esc` 退出全屏由浏览器处理。
  - `O`：概览层（网格显示各页缩略视图或标题+序号，点击跳转；具体实现由实现者决定，需键盘可达）。
  - `N`：演讲者备注层（无备注时提示"本页无备注"）；`?` 可显示快捷键帮助（可选）。
  - 打印：工具条打印按钮与 `Ctrl/Cmd+P`（焦点在 iframe 内时拦截并调 `window.print()`）。`@media print` 隐藏控制条/概览/备注，按页分页，每页一张幻灯片（横向 16:9 `@page`，逐页 `break-after: page`）；打印时所有页可见。打印保留 deck 所选主题并设置 `print-color-adjust: exact`，不强制切换浅色；`light` 是默认主题，也是推荐的打印主题。
  - 尊重 `prefers-reduced-motion`，屏幕切换动画可关闭；所有按钮提供中英双语 `aria-label`/`title`（图标按钮为主），幻灯片带顺序编号与 `aria-roledescription`/标签。
- 第 1 页无需脚本即可渲染出封面，满足缩略图和旧版本降级；其余页 JavaScript 关闭时不可见。

### 3. 存储与 HTTP

**模型**（`internal/manager/model/pages/model.go`）：

```go
type Metadata struct {
    ID         string `json:"id"`
    Title      string `json:"title"`
    CreatedAt  string `json:"created_at"`
    URL        string `json:"url"`
    SizeBytes  int64  `json:"size_bytes,omitempty"`
    Source     string `json:"source,omitempty"`
    Kind       string `json:"kind,omitempty"`        // "page" | "slides"; 旧数据为空按 page 处理
    SlideCount int    `json:"slide_count,omitempty"` // 仅 slides
}
```

常量 `KindPage = "page"`、`KindSlides = "slides"`。

**FileStore**（`internal/manager/data/pages/files.go`）：

- `SavePage` 写入 `kind=page`（保持签名不变）；新增 `SaveSlides(ctx, title, html string, slideCount int) (id, url string, err error)`，同一目录布局与随机 id，写入 `kind=slides`、`slide_count` 和 `Title`，来源仍从 ctx 读取。
- 新增元数据读取（`GetPage(id) (Metadata, error)`，缺 sidecar 时回退 `<title>` 与空 kind）供 HTTP 分流与 `GET /api/v1/pages/{id}` 使用；`List` 返回新字段；`Delete` 不变（删除目录同时使分享失效）。
- 列表不改变排序（按创建时间倒序）；旧页面（无 `kind`）视为 `page`。

**工具侧接口**：在 `create_slides.go` 定义窄接口 `SlidesStore { SaveSlides(ctx, title, html string, slideCount int) (id, url string, err error) }`，由 `pagesdata.FileStore` 实现。

**HTTP**（`internal/manager/server/pages/http.go`）：

- `Store` 接口增加元数据读取；对外路由不变，CSP 按 `kind` 选择：

  | 路由 | kind=page（含旧数据） | kind=slides |
  |---|---|---|
  | 鉴权 `GET /api/pages/{id}` | 保持 `sandbox allow-popups allow-downloads` | `sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'` |
  | 公开 `GET /api/p/{token}` | 同上不变 | 同上 slides 策略 |

  `allow-modals` 供沙箱内的打印对话框使用；`allow-popups` 暂不授予，除非真实浏览器验证打印/全屏必须（记录原因）。两种策略都带 `X-Content-Type-Options: nosniff`。
- 新增鉴权 `GET /api/v1/pages/{id}`：返回单个 `Metadata` JSON（不存在返回 404），供全屏查看页按 kind 分流和取标题。列表 `/api/v1/pages`、删除、分享 mint 不变。
- 分享、删除、鉴权行为沿用现有实现；公开分享 token 30 天 TTL 不变。

**安全模型（必须保持）**：

1. 只有 `kind=slides` 才放开脚本；普通页面永远 `script-src 'none'` / 无 `allow-scripts`。
2. 应用内演示 iframe：`sandbox="allow-scripts allow-modals allow-downloads"`（**不含 `allow-same-origin`**），`allow="fullscreen"` + `allowFullScreen`；`srcDoc` 直接使用存储的 HTML，不注入 `HostedPageViewer` 的 `script-src 'none'` 头。父组件不访问 `contentDocument`（因此打印按钮在演示稿内部）。
3. 公开分享响应头 `sandbox ...`（顶层文档同样得到不透明源），脚本无法读取控制台 localStorage/cookie；meta CSP 与响应头共同禁止所有外联（`connect-src 'none'`、`img-src data:`、`default-src 'none'`）。
4. 模型无法注入脚本或标记：所有输入结构化并经 `html/template` 转义；CSS 由平台模板提供，颜色/主题仅为枚举；图表数据为有限数字；大小与页码有上限。
5. 缩略图仍用 `sandbox=""` 禁脚本渲染，封面第 1 页静态可见。

### 4. 前端

**API 客户端**（`web/src/api/pages.ts`）：`HostedPage` 增加 `kind?: 'page' | 'slides' | ''`、`slide_count?: number`；新增 `getPage(id)` 调 `GET /api/v1/pages/{id}`。

**产物页**（`web/src/pages/Pages.tsx`）：

- Tab 顺序：`页面`（现有普通页面，过滤掉 `slides`）、`演示`（仅 `slides`）、`报告`、`数据包`；`?tab=slides` 深链，默认 `pages`。页头说明相应更新。`useAssistantPage` 跟踪 `tab=slides`、数量、选中项。
- 「演示」列表复用现有卡片网格与搜索栏：16:9 缩略图（`sandbox=""` 禁脚本，取第 1 页）、标题、`N 页`、来源徽标、相对时间；操作：`放映`（新标签打开 `/pages/:id/view`）、`分享`（同现有 30 天链接，提示可用于直接播放）、`下载 HTML`、`删除`（有写权限时）。点击缩略图/标题打开预览弹窗。
- 预览弹窗：`slides` 用新的 `PresentationViewer`，工具栏提供 `全屏放映`（新标签打开 `/pages/:id/view`）、`下载 HTML`、`生成分享链接`（复用现有按钮样式）；打印入口在演示稿内部工具条，避免父窗口访问受限 iframe。普通页面预览与打印行为保持不变。
- 空态/加载/错误按规范：首次空数据用 `EmptyStateCard`（与「页面」一致，仅提示让助理/工作流生成，无创建按钮——数据由 Agent 产生）；搜索无结果提供清除筛选；加载与失败区分，失败保留重试。
- 下载：已取到的 HTML 构造 Blob 触发 `<a download="<清洗后的标题>.html">`；标题为空回退 id；失败在页面展示错误（不静默）；中英文文案走 `tr`。

**演示查看器**（新增 `web/src/components/PresentationViewer.tsx`）：

- 取回 HTML 后在 iframe 中渲染：`sandbox="allow-scripts allow-modals allow-downloads"`、`allow="fullscreen"`、`allowFullScreen`、`srcDoc={html}`；不再前置禁脚本 CSP 头。
- 全屏路由 `/pages/:id/view`（`web/src/pages/PageView.tsx`）：先 `getPage(id)`，`kind=slides` 渲染铺满视口的 `PresentationViewer`（无 SPA 侧栏/工具条，演示稿自身工具条与键盘可用）；否则保持现有 `HostedPageViewer`。加载/失败文案沿用现有。
- 深链 `/pages/:id`：列表加载后命中条目，若为 `slides` 则切到「演示」tab 并打开预览；关闭清理 URL 行为沿用。
- 命令面板（`web/src/lib/routes.ts`）：新增 `/pages?tab=slides`「演示文稿 / Presentations」，分组「日常」，关键词含 `ppt`、`slides`、`presentation`、`幻灯片`。侧栏不改。
- 响应式：演示 tab 卡片网格沿用现有多列断点，操作组换行不撑破；预览弹窗在 390/768/1280/1920 宽度无横向溢出，工具条同排可换行；演示 iframe 预览区域按 16:9 或 `60vh` 容器居中留黑。所有新增 React 文案 `tr('中文', 'English')`，按钮有可访问名称与焦点样式。

### 5. 兼容与回滚

- 纯增量，无数据库迁移、无新存储位置（沿用 `PAGES_DIR` 卷）；`meta.json` 新字段对旧版本是未知字段，旧版本继续把演示稿当普通页面列出（「页面」tab），网页可读但脚本被禁，只显示封面第 1 页。
- 回滚只需回退二进制与前端：已生成的演示稿仍留在磁盘并被旧版按普通页面处理，不丢数据；分享链接仍有效（整页静态显示封面）。
- 发布无需特殊顺序：模板嵌入 manager 二进制，前端随 SPA 一起发布；无需静态资源单独部署。

## 测试与验收

**Go（受影响包执行 `go test -race`）**：

- `biz/slides`：校验与上限（逐版式必填、行列表格列数、图表数值有限与长度一致、长度上限）；转义测试（标题/要点/表格含 `<script>`、`<img onerror>` 等不得成为可执行标记）；渲染产物包含 meta CSP、`data-theme`、第 1 页 `data-active`、全部页数、运行时脚本与打印 CSS；柱状图 SVG 输出与可访问标题；空/非法输入返回可修正错误。
- `tools/create_slides`：成功落盘返回 `id`/`url`/`slide_count`/`note`；未知字段、缺 title/slides、越界内容报错且不保存；`Info` 元数据（Class、Confirmation、core tier）；注册到 `BuildBaseTools` 及 chat runtime 测试；v2/v3 `alwaysAvailableTools` / viewer 过滤测试；`toolbag` tier 测试。
- `data/pages`：`SaveSlides` 元数据（kind、slide_count、source）、列表包含旧页面 kind 回退、删除清理、路径校验。
- `server/pages`：按 kind 返回不同 CSP（页面测试保持原断言）；公开分享 slides 带 `allow-scripts` 且不含 `allow-same-origin`；`GET /api/v1/pages/{id}` 鉴权与 404；分享/删除回归。
- `service/flow`：`catalog` 标签/分类，`generate` 提示包含 `create_slides` 范式，`CoerceArgsToSchema` 将 JSON 字符串 `slides` 转数组。
- 依赖边界：`make arch-lint`；PR 前按贡献指南运行 `go test ./...`。

**前端**：

- Vitest：`api/pages` 类型与 `getPage`；`Pages` 演示 tab 过滤/空态/搜索/深链切 tab；`PresentationViewer` 的 iframe `sandbox` 必须含 `allow-scripts`、**不含 `allow-same-origin`**、带 `fullscreen`；`PageView` 按 kind 选择查看器；`routes` 命令面板条目。
- `npm run build`、`npm run lint`。
- Playwright 真实浏览器（新增 `web/e2e/html-slides.spec.ts`，可复用现有 mock API 方式）：演示 tab 列表与筛选、卡片→预览→全屏、键盘翻页/Home/End、概览与备注开关、打印（PDF 页数 = 幻灯片页数，可参考 `hosted-page-print.spec.ts` 检查 PDF 文本/页数）、公开分享路径带正确 CSP 且可播放、下载 HTML；验证帧内脚本无法访问父页面/`localStorage`、`connect-src` 被阻止、`<script>` 内容被转义；390/768/1280/1920 无横向溢出；中英文、light/dark 截图各一张实看。现有 `hosted-page-print.spec.ts` 必须通过（普通页面策略不变）。
- 视觉验收按 AGENTS.md：无法实看截图时在 PR 如实说明。

## 实现者待定事项

- 模板 CSS/JS 的具体组织、舞台缩放实现（CSS 容器单位或等价方案）与概览层呈现方式（缩略克隆或标题索引，只要键盘可达且不依赖网络）。
- 柱状图 SVG 的具体排版与配色细节（遵循 dataviz 规范与两套主题对比度）。
- 存储层元数据读取接口的具体签名，以及 handler 如何读取 kind（一次读取元数据+正文或分开读取）。
- E2E 演示稿 fixture 的生成/校验方式（可提交一份由 Go 渲染器生成并校验的 fixture，或在测试中构造最小 HTML）。
- 工作流生成提示的措辞与示例细节。
