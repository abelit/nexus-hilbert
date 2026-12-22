# 前端工具链升级方案（记录于 2026-12-22，尚未实施）

本方案记录 `web/` 迁移到 pnpm + Vite 8、React 19、Tailwind CSS 4 与 TypeScript 7
的可行性验证结果、阻塞项和实施顺序。所有验证均在 `/tmp` 临时副本中完成，未改动仓库文件。
后续实施时按本文顺序拆分为独立 PR，每个 PR 单独验证。

目标版本（本次验证时）：

- pnpm 9.15.4（通过 `pnpm import` 从现有 `web/package-lock.json` 转换）
- Vite 8.4.5、`@vitejs/plugin-react` 6.3.1
- Vitest 4.1.12（兼容 Vite 8 与 Node 20.x；Vitest 5 要求 Node ≥22.12）
- React / React DOM 19.3.0
- Tailwind CSS 4.3.5、`@tailwindcss/postcss` 4.3.5
- TypeScript 7.1.2（当前被 ESLint 工具链阻塞，暂缓）

## 实施顺序

1. pnpm + Vite 8 + Vitest 4（无视觉变化）
2. React 19.3 + 测试库 / recharts 升级
3. Tailwind CSS 4.3 + codemod + 真实浏览器视觉回归
4. TypeScript 7.1.2：等 `@typescript-eslint` 支持后再做

---

## 1. pnpm + Vite 8 + Vitest 4

### 验证结果

- 先执行 `pnpm import` 转换现有 `package-lock.json`，可保留锁定的依赖版本
  （包括 `@novnc/novnc@1.4.0`），再只升级 Vite/plugin-react/Vitest/`@types/node`。
- 升级后 `tsc -b --noEmit`、`vite build`、`eslint` 均通过。
- 全量测试（218 文件 / 1446 用例）1442 通过，4 个失败均非阻断：
  - `src/components/Sidebar.test.tsx`：3 个 `Agent 观测不再出现在侧栏及菜单管理`
    用例在负载下超过默认 5 秒超时（基线整体约 37 秒，本就接近阈值）。
  - `src/cmdb/components/ChoiceControl.test.tsx`：1 个 `omits the unset option when
    the field is required` 用例暴露潜在测试问题——测试通过 `attribute.is_required`
    表达必填，组件实际读取 `required` prop；Vitest 1 下因渲染时机碰巧通过，
    Vitest 4 下复现。需修正测试或组件约定。
- 若不用 `pnpm import` 全新解析，`@novnc/novnc@^1.4.0` 会升到 `1.7.0`，暴露两个问题：
  - `exports` 不再允许 `@novnc/novnc/core/rfb.js` 子路径导入，需改为导入包根或锁版本；
  - `1.7.0` 含顶层 `await`，与 `build.target: 'es2020'` 冲突，需提升 target 到 `es2022`
    或固定旧版本。

### 需要同步修改

- [web/package.json](../../web/package.json)：新增 `packageManager: "pnpm@9.15.4"`，
  升级 `vite`、`@vitejs/plugin-react`、`vitest`、`@types/node`（Vite 8 的 `engines`
  要求 Node `^20.19.0 || >=22.12.0`）；生成 `web/pnpm-lock.yaml`，删除
  `web/package-lock.json`。
- [web/src/test/fetch-jsdom-environment.ts](../../web/src/test/fetch-jsdom-environment.ts)：
  `vitest/environments` 改为 `vitest/runtime`；`transformMode: 'web'` 改为
  `viteEnvironment: 'client'`（`web` 未在 Vite config 中定义）。
- Vitest 4 移除 `--minWorkers`：更新 [Makefile](../../Makefile#L137) 与
  [frontend-design-language.md](frontend-design-language.md#L286) 中的命令。
- [.github/workflows/ci.yml](../../.github/workflows/ci.yml)：
  增加 pnpm 安装（如 `pnpm/action-setup` 或 corepack），`setup-node` 的
  `cache` 改为 `pnpm`，`cache-dependency-path` 改为 `web/pnpm-lock.yaml`，
  `npm ci` 改为 `pnpm install --frozen-lockfile`。
- [deploy/Dockerfile.web](../../deploy/Dockerfile.web)：基础镜像改为
  `node:22-alpine`（或在 `node:20-alpine` 确认 ≥20.19）；启用 pnpm 并复制
  `web/pnpm-lock.yaml`；缓存目录改为 pnpm store；`npm ci` / `npm run build`
  改为 pnpm 命令。
- [Makefile](../../Makefile)、[CONTRIBUTING.md](../../CONTRIBUTING.md)、
  [web/README.md](../../web/README.md)、[AGENTS.md](../../AGENTS.md) 等处的
  `npm ci` / `npm install` / `npm test` 命令改为 pnpm。
- `scripts/test-ci-docs-only.py` 中 `["web/package-lock.json"]` 对应的文档变更
  路径判断需要改为 `web/pnpm-lock.yaml`。
- 可顺手处理 Vite 8 的 `configLoader: 'native'` 警告：`vite.config.ts` 的
  `__dirname` 改为 `import.meta.dirname`，`vitest.config.ts` 的导入补扩展名。
- `rollupOptions.manualChunks` 目前仍可工作（已确认生成 `vendor-charts` /
  `vendor-xterm` chunk），但 Vite 8 推荐迁移到 `rolldownOptions.output.codeSplitting`，
  可作为后续优化。

---

## 2. React 19.3

### 验证结果

- 配合上述 Vite 8 栈，`tsc -b --noEmit` 在完成下列 4 处小改动后通过；`vite build` 通过。
- 类型错误点击：
  - `src/components/MessageBubble.tsx`：`JSX.Element` 改为 `ReactElement`
    （React 19 不再提供全局 `JSX` 命名空间）。
  - `src/components/SavedToolResult.tsx`、
    `src/components/agent-observability/AgentSetup.tsx`：`useRef<AbortController>()`
    需传入初始值（`useRef<AbortController | undefined>(undefined)`）。
  - `src/lib/useAssistantPosition.ts`：参数类型接受
    `RefObject<HTMLButtonElement | null>`。
- 依赖与类型包调整：
  - `react` / `react-dom` → `^19.3.0`
  - `@types/react` → `^19.3.4`、`@types/react-dom` → `^19.3.0`
  - `@testing-library/react` → `^16.3.3`，并新增 `@testing-library/dom ^10.4.2`
    （满足 jest-dom peer）
  - `@testing-library/jest-dom` → `^7.0.1`（兼容 Vitest 4）
  - `recharts@2.13.3` 的 peer 未声明 React 19，升级到 `^2.15.4`
- 注意：尚未运行完整测试回归；实施时按 `web` 全量测试和视觉验收确认。

---

## 3. Tailwind CSS 4.3

### 验证结果

- 安装 `@tailwindcss/postcss@4.3.5`，移除 `autoprefixer`，`postcss.config.js`
  使用 `@tailwindcss/postcss`。
- [web/src/styles/index.css](../../web/src/styles/index.css) 入口改为：

  ```css
  @import "tailwindcss";
  @config "../../tailwind.config.ts";
  ```

- 现有 JS 配置（`darkMode: 'class'`、自定义 RGB token、`animation/keyframes`）、
  `@apply` 和 `/xx` 透明度语法均验证可用；深色变体生成 `:is(.dark *)`；
  `bg-card/30` 等通过 `color-mix()` 输出。
- `vite build` 通过；主 CSS 产物从约 183 KB 增至约 260 KB（color-mix fallback）。

### 风险与验收

- 这是视觉变更，需运行 Tailwind 官方升级 codemod 处理重命名/尺度变化：
  `shadow-*`、`rounded-*`、`blur-*`、`outline-none`、`bg-gradient-to-*`、
  默认边框色 / placeholder 色 / ring 宽度变化等。
- 按 [frontend-design-language.md](frontend-design-language.md) 做真实浏览器
  light/dark、中英文、390/768/1280/1920px 截图验收。
- Tailwind v4 对浏览器版本有更高要求（Safari 16.4+、Chrome 111+、Firefox 128+），
  实施前确认兼容范围是否满足部署要求。

---

## 4. TypeScript 7.1.2（当前阻塞）

- TS 7 本身可通过类型检查，但需要：
  - 移除 `web/tsconfig.json` 的 `compilerOptions.baseUrl`（TS 7 报 TS5102），
    `paths` 改为相对路径 `{"@/*": ["./src/*"]}`；
  - 处理 React 19 类型带来的 4 处错误（见第 2 节）。
- 硬阻塞：ESLint 解析器不兼容 TypeScript 7。
  - 当前 `@typescript-eslint/parser@7.18` 直接崩溃：
    `Failed to load plugin '@typescript-eslint': Cannot read properties of undefined (reading 'Intrinsic')`。
  - 截至记录时最新的 `@typescript-eslint 8.77.0`（含 canary）peer 仍为
    `typescript >=4.8.4 <6.1.0`，不支持 TS 7。
- 建议：暂留 TypeScript 5.9.x（当前 `^5.6.3` 解析到 5.9.3）；若需升级，
  6.0.3 是 typescript-eslint 声明支持范围内的最高版本。等功能支持 TS 7 后再迁移。
