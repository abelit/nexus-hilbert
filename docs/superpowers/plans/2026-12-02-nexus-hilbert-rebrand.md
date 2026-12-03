# Nexus Hilbert 品牌与技术标识重命名实施计划

> **状态（2026-12-03）：** 代码实现已完成并落在 `feat/nexus-hilbert-rebrand`；兼容层已按严格改名删除，`scripts/check-brand.sh` 已通过并接入 CI。尚未验证：Windows VM 安装/升级、Helm chart（本机无 `helm`）、真实浏览器 light/dark 截图、发布演练。

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `ongrid` 品牌、构建产物、运行标识和源码命名全量迁移为 Nexus Hilbert，同时保证已有 Manager/CMDB/Edge 部署可迁移、混版本可用、Release 可从 GitHub 与客户本地 RustFS 双目标发布。

**Architecture:** 先加兼容基础设施（P0），再改可见品牌（P1），然后重命名 module/构建/发布（P2），接着切换运行时默认值并保留旧值读取（P3），最后在下一个 major 清理别名（P4）。每阶段独立 PR、独立验证；P0 必须先合入。

**Tech Stack:** Go 1.25、React 18 + TypeScript + Vite + Vitest、GORM (MySQL/SQLite)、Docker/Buildx、Helm、GitHub Actions、RustFS (S3 兼容)、Harbor。

**Spec:** `docs/superpowers/specs/2026-11-24-nexus-hilbert-rebrand-design.md`

## Global Constraints

- 展示品牌：`Nexus Hilbert`；机器标识：`nexus-hilbert`；环境变量：`NEXUS_HILBERT_*`；snake：`nexus_hilbert`；Pascal：`NexusHilbert`；proto：`nexus.hilbert.*`。
- Go module：`github.com/abelit/nexus-hilbert`；迁移在 P2 执行，P0/P1 仍使用旧 module 路径。
- 首个改名版本：`v0.23.0`。只保证新 Manager + 旧 Edge；Manager 版本必须 ≥ Edge。
- N-1 兼容：新版本只写新值；读取时新值优先、旧值兜底；新旧同时存在且不同时新值生效并 WARN 一次。
- Edge 跨改名边界：v0.23.0 直接使用新服务名/路径，每台 Edge 必须重跑安装；Manager 按 `agent_version` 拒绝向旧 Edge 下发改名 bundle。
- Release：GitHub Releases 是 CI 标准发布源；每套客户环境把对应 tag 同步到自己的 RustFS `nexus-hilbert-release/edge/<tag>/`；客户间 bucket/key 隔离。
- 镜像/Helm：`harbor.aiops.cgzair.com/nexus-hilbert`；OCI Helm 路径 `nexus-hilbert/charts`。
- 不重命名：`LICENSE`、版权头、`CHANGELOG.md` 历史、`TRADEMARK.md`、真实上游链接、兼容常量、第三方 `-ongrid.` 制品名。
- 分支：`feat/nexus-hilbert-p0`…`p4` 或按任务拆分；所有变更走 PR，不直接推送 `main`。Commit/PR 标题用英文 Conventional Commits。
- 每阶段验证：`go test -race <affected>`、`go test ./...`、`cd web && npm test -- <paths> && npm run build && npm run lint`、`make arch-lint`、必要的 `make proto`、`git diff --check`。
- 安装/升级与集成：按影响运行 `scripts/test-compose-release-package.sh`、`scripts/test-k8s-chart.sh`、edge install/upgrade 脚本测试、`make test-integration`、`make test-e2e`；live 检查先确认目标环境。
- UI 变更必须在真实浏览器看 light/dark、中英文、390/768/1280/1920px 截图；无法执行时如实说明。

## Review Focus

1. **旧配置兜底**：只设置 `ONGRID_*` 或旧目录/旧 DB 名时，新二进制必须正常工作，不能静默落到新默认值。
2. **混版本链路**：旧 Edge + 新 Manager 的注册、shell、VNC/RDP 前置行、指标标签、日志接收不能断。
3. **数据迁移**：MySQL/SQLite/数据目录/Compose 卷/Helm release 迁移必须幂等、可回滚、有备份，不丢 `cmdb-files`。
4. **Release 双目标**：GitHub 与客户本地 RustFS 的 payload/`.sha256` 一致，sync 幂等，客户之间不串桶/串 key。
5. **品牌回流**：UI、文档、日志、错误信息、Agent 提示词中不出现 allowlist 之外的 `ongrid`。

---

## Phase P0：兼容基础设施

### Task 1: `envcompat` 双前缀解析包

**Files:**
- Create: `internal/pkg/envcompat/envcompat.go`
- Test: `internal/pkg/envcompat/envcompat_test.go`

**Interfaces:**
- Produces:
  - `func Get(suffix string) string`
  - `func Lookup(suffix string) (value string, ok bool, source string)`
  - `func Or(suffix, def string) string`
  - `func Bool(suffix string, def bool) bool`
  - `func Int(suffix string, def int) int`
  - `func Int64(suffix string, def int64) int64`
  - `func Duration(suffix string, def time.Duration) time.Duration`
  - `func CSV(suffix string, def []string) []string`
  - `func Suffix(key string) string`（`ONGRID_X` / `NEXUS_HILBERT_X` → `X`）
- Prefixes: `NEXUS_HILBERT_`（new）、`ONGRID_`（legacy）。`source` 取值 `"new"`、`"legacy"`、`"default"`。
- 弃用告警：同一 suffix 只 `slog.Warn` 一次；`TEST_` 前缀不告警；不回显值。

- [ ] **Step 1: Write failing tests**

`internal/pkg/envcompat/envcompat_test.go` 覆盖：
```go
func TestGetPrefersNewOverLegacy(t *testing.T) { /* t.Setenv both; want new */ }
func TestGetFallsBackToLegacy(t *testing.T) { /* only legacy; want legacy */ }
func TestLookupReportsSource(t *testing.T) { /* new/legacy/default */ }
func TestBoolIntInt64DurationCSV(t *testing.T) { /* one assertion each */ }
func TestSuffix(t *testing.T) { /* ONGRID_A, NEXUS_HILBERT_A -> A */ }
func TestLegacyWarningOnce(t *testing.T) { /* capture slog, two calls, one record */ }
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/pkg/envcompat/...`
Expected: FAIL because the package/identifiers do not exist.

- [ ] **Step 3: Implement `envcompat.go`**

从 `os.LookupEnv` 读取 `<prefix><suffix>`；new 非空优先；legacy 非空时返回 `source="legacy"` 并记录一次 WARN；CSV 用 `,`/`;` 分隔并 trim；`Suffix` 去掉两种前缀。

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/pkg/envcompat/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/pkg/envcompat
git commit -m "feat(envcompat): add dual-prefix environment resolver"
```

### Task 2: 接入现有 env helper

**Files:**
- Modify: `internal/pkg/config/config.go:709-728`（`getEnv`、`getEnvBool`、`getEnvCSV`）
- Modify: `internal/edgeagent/config/env.go`
- Test: `internal/pkg/config/config_test.go`、`internal/edgeagent/config/env_test.go`（不存在则创建）

**Interfaces:**
- Consumes: Task 1 的 `envcompat.Or/Lookup/Bool/Int/Duration/CSV/Suffix`.
- Produces: 现有 helper 签名不变；内部把完整 key 的 `ONGRID_`/`NEXUS_HILBERT_` 前缀去掉后交给 envcompat。

- [ ] **Step 1: Write failing tests**

在两个测试文件追加：
```go
func TestEnvHelperReadsNewAndLegacy(t *testing.T)
func TestEnvHelperPrefersNew(t *testing.T)
```
分别覆盖 `getEnv`/`getEnvBool`/`getEnvCSV` 和 edge 的 `EnvOr`/`EnvBool`/`EnvInt`/`EnvDuration`。

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/pkg/config/... ./internal/edgeagent/config/...`
Expected: FAIL（新前缀未被读取）。

- [ ] **Step 3: Delegate helpers to envcompat**

`getEnv(key, def)` → `envcompat.Or(envcompat.Suffix(key), def)`；`getEnvBool` → `envcompat.Bool`；`getEnvCSV` → `envcompat.CSV`。Edge 的 `EnvOr/EnvBool/EnvInt/EnvDuration` 同样委托。

- [ ] **Step 4: Run tests**

Run: `go test -race ./internal/pkg/config/... ./internal/edgeagent/config/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/pkg/config internal/edgeagent/config
git commit -m "feat(config): resolve NEXUS_HILBERT and legacy ONGRID env names"
```

### Task 3: 迁移剩余 raw `os.Getenv("ONGRID_…")`

**Files:**
- Create: `tools/envcodemod/main.go`
- Test: `tools/envcodemod/main_test.go`
- Modify: 所有 `git grep -l 'os.Getenv("ONGRID_' -- '*.go'` 命中文件。
- Create: `scripts/check-env-prefix.sh`

**Interfaces:**
- Produces: `envcodemod.RewriteFile(path string) (changed bool, err error)`；把 `os.Getenv("ONGRID_X")` → `envcompat.Get("X")`；把 `v, ok := os.LookupEnv("ONGRID_X")` → `v, ok, _ := envcompat.Lookup("X")`（保持赋值变量名与 arity）；并确保 import `internal/pkg/envcompat`。
- `scripts/check-env-prefix.sh`：除 allowlist（`*_test.go` 中专门验证 legacy 的夹具、`internal/pkg/envcompat`、`internal/pkg/protocol`）外，发现 raw `os.Getenv("ONGRID_` 即 exit 1。

- [ ] **Step 1: Write codemod test**

`tools/envcodemod/main_test.go`：临时文件包含 `os.Getenv("ONGRID_FOO")` 与 `os.LookupEnv("ONGRID_BAR")`，断言输出含 `envcompat.Get("FOO")`、`envcompat.Lookup("BAR")`、import 路径，且 `gofmt` 可解析。

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./tools/envcodemod/...`
Expected: FAIL.

- [ ] **Step 3: Implement codemod + check script**

Codemod 读取 `go.mod` 的 module 路径拼接 `internal/pkg/envcompat`；用 `go/parser` 校验、`go/format` 输出。`scripts/check-env-prefix.sh` 用 `git grep -n` 并过滤 allowlist。

- [ ] **Step 4: Run codemod and build**

```bash
go run ./tools/envcodemod ./internal ./cmd ./tests
go build ./...
go test ./internal/... ./cmd/...
./scripts/check-env-prefix.sh
```
Expected: build/test 通过，check 无输出。

- [ ] **Step 5: Commit**

```bash
git add tools/envcodemod scripts/check-env-prefix.sh $(git diff --name-only)
git commit -m "refactor(env): rewrite legacy ONGRID reads through envcompat"
```

### Task 4: 路径兼容与协议双值

**Files:**
- Create: `internal/pkg/pathcompat/pathcompat.go`
- Test: `internal/pkg/pathcompat/pathcompat_test.go`
- Create: `internal/pkg/protocol/protocol.go`
- Test: `internal/pkg/protocol/protocol_test.go`
- Modify: `internal/manager/server/webshell/http.go:110-118,270`
- Modify: `internal/manager/server/webshell/rdp.go:158`
- Modify: `internal/edgeagent/webshell/handler.go:160-171`
- Test: `internal/edgeagent/webshell/handler_test.go`、`internal/manager/server/webshell/*_test.go`

**Interfaces:**
- Produces:
  - `pathcompat.ResolveDir(newPath, legacyPath string) (path string, legacy bool)`
  - `protocol.ShellSubprotocol = "nexus-hilbert.shell.v1"`
  - `protocol.ShellSubprotocolLegacy = "ongrid.shell.v1"`
  - `protocol.TargetPreface = "NEXUS-HILBERT-TARGET "`
  - `protocol.TargetPrefaceLegacy = "ONGRID-TARGET "`
  - `protocol.ShellSubprotocols() []string`
  - `protocol.ParseTargetPreface(line string) (target string, ok bool)`
- P0 行为：Manager 同时 advertise 新旧子协议，但仍写旧前置行；Edge 接受新旧前置行。

- [ ] **Step 1: Write failing tests**

`pathcompat`：只有新目录→new；只有旧目录→legacy=true；都不存在→new。
`protocol`：解析两种前置行；空目标失败；`ShellSubprotocols` 返回 new 在前。
Webshell：Edge handler 接受 `ONGRID-TARGET` 与 `NEXUS-HILBERT-TARGET`；Manager upgrader 的 `Subprotocols` 包含两者。

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/pkg/pathcompat/... ./internal/pkg/protocol/... ./internal/edgeagent/webshell/... ./internal/manager/server/webshell/...`
Expected: FAIL.

- [ ] **Step 3: Implement helpers and wire them**

替换硬编码字符串；`Upgrader.Subprotocols = protocol.ShellSubprotocols()`；`parseTargetPreface` 调用 `protocol.ParseTargetPreface`。

- [ ] **Step 4: Run tests**

Run: `go test -race ./internal/pkg/pathcompat/... ./internal/pkg/protocol/... ./internal/edgeagent/webshell/... ./internal/manager/server/webshell/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/pkg/pathcompat internal/pkg/protocol internal/manager/server/webshell internal/edgeagent/webshell
git commit -m "feat(protocol): add dual-name shell and target preface handling"
```

### Task 5: 品牌检查脚本

**Files:**
- Create: `scripts/check-brand.sh`
- Create: `scripts/brand-allowlist.txt`
- Test: `scripts/test-check-brand.sh`

**Interfaces:**
- `check-brand.sh [--root DIR] [--strict]`；默认扫描 `git ls-files`；命中 allowlist 之外的小写/大写 `ongrid` 时输出 `file:line` 并 exit 1。
- allowlist 至少包含：`LICENSE`、`CHANGELOG.md`、`TRADEMARK.md`、`NOTICE.md`、`docs/superpowers/**`（设计/计划文档必然讨论旧名）、`internal/pkg/envcompat/**`、`internal/pkg/protocol/**`、`api/**/*.proto` 的 provenance 注释、旧路径/旧协议/旧指标/旧标签/旧存储键/旧导入格式/旧 agent 清单键（`min_ongrid_version`、`metadata.ongrid`）/`ongrid-official`/上游 URL 正则、`scripts/sync-builtin-vault.sh`。

- [ ] **Step 1: Write test fixtures**

`scripts/test-check-brand.sh` 在临时目录创建 `bad.txt`（含 `Ongrid`）与 `allowed.md`（含 `github.com/ongridio/ongrid`），断言 `--root` 模式下 bad 命中、allowed 不命中。

- [ ] **Step 2: Run test to verify it fails**

Run: `bash scripts/test-check-brand.sh`
Expected: FAIL（脚本不存在）。

- [ ] **Step 3: Implement script + allowlist**

用 `grep -RInE`/`git grep` 扫描；allowlist 用 `grep -vE` 过滤；输出命中并 exit 1。P0 阶段在仓库上运行预期失败（尚未改名），先不接 CI。

- [ ] **Step 4: Run test**

Run: `bash scripts/test-check-brand.sh`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add scripts/check-brand.sh scripts/brand-allowlist.txt scripts/test-check-brand.sh
git commit -m "chore(brand): add rebrand guard and allowlist"
```

### Task 6: 迁移脚本骨架

**Files:**
- Create: `deploy/install/migrate-brand.sh`
- Test: `scripts/test-migrate-brand.sh`

**Interfaces:**
- `migrate-brand.sh --dry-run [--data-dir DIR] [--db-name NAME] [--compose-file FILE]`；dry-run 只打印计划，不写文件/数据库。
- 退出码：0 计划可执行；2 参数错误；3 前置条件缺失。

- [ ] **Step 1: Write dry-run test**

`scripts/test-migrate-brand.sh` 创建临时目录与假 `.env`，运行 `--dry-run`，断言输出包含旧目录→新目录、旧 DB→新 DB，且临时目录无新增文件。

- [ ] **Step 2: Run test to verify it fails**

Run: `bash scripts/test-migrate-brand.sh`
Expected: FAIL.

- [ ] **Step 3: Implement skeleton**

解析参数；检测 `mysql`/`sqlite3`/`docker` 可选；打印步骤；dry-run 直接退出。

- [ ] **Step 4: Run test**

Run: `bash scripts/test-migrate-brand.sh`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add deploy/install/migrate-brand.sh scripts/test-migrate-brand.sh
git commit -m "feat(install): add brand migration dry-run skeleton"
```

---

## Phase P1：展示品牌

### Task 7: 前端 Logo、标题与静态资产

**Files:**
- Rename: `web/src/components/OngridLogo.tsx` → `web/src/components/NexusHilbertLogo.tsx`
- Rename: `web/src/components/OngridLogo.test.tsx` → `web/src/components/NexusHilbertLogo.test.tsx`
- Modify: `web/src/components/Sidebar.tsx:42,203,304`
- Modify: `web/src/pages/Login.tsx:10,67`
- Modify: `web/src/pages/settings/About.tsx:9,41`
- Rename: `web/public/ongrid-logo.svg` → `web/public/nexus-hilbert-logo.svg`
- Modify: `web/index.html:14`
- Copy from kit: `Nexus-Hilbert_DuoGlow_favicon.svg` → `web/public/favicon.svg`

**Interfaces:**
- Produces: `export function NexusHilbertLogo({ size = 28, className, title = 'Nexus Hilbert' }: Props)`。
- 组件继续按 `.dark` 选择 Duo Glow 浅/深两套渐变，不新增主题依赖。

- [ ] **Step 1: Update tests first**

`NexusHilbertLogo.test.tsx` 断言：默认 `role="img"` 的可访问名为 `Nexus Hilbert`；浅/深 class 下渲染两套 gradient id 且不冲突；`title` 可覆盖。

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- src/components/NexusHilbertLogo.test.tsx`
Expected: FAIL（模块不存在）。

- [ ] **Step 3: Rename component/assets and update imports**

`git mv` 两个组件文件；改函数名、默认 title、注释；更新 Sidebar/Login/About 的 import 与文字（`Ongrid` → `Nexus Hilbert`）；`web/index.html` title 改 `Nexus Hilbert`。

- [ ] **Step 4: Run tests/build/lint**

Run: `cd web && npm test -- src/components/NexusHilbertLogo.test.tsx && npm run build && npm run lint`
Expected: PASS.

- [ ] **Step 5: Visual check**

用真实浏览器截取登录页、侧边栏、About 页的 light/dark 与中英文；宽度 390/768/1280/1920。确认字标不被裁切、深色下浅色版未误用。

- [ ] **Step 6: Commit**

```bash
git add web/src/components web/src/pages web/public web/index.html
git commit -m "feat(web): rebrand logo, title and static assets"
```

### Task 8: 前端文案与存储键迁移

**Files:**
- Create: `web/src/lib/storage.ts`
- Test: `web/src/lib/storage.test.ts`
- Modify: `web/src/main.tsx`（在 `applyThemeOnBoot()` 前调用 `migrateLegacyStorage()`）
- Modify: `web/src/i18n/locale.ts:19-20`
- Modify: `web/src/store/theme.ts:67,90`
- Modify: `web/src/store/mode.ts:19-20`
- Modify: `web/src/lib/useAssistantPosition.ts:5`
- Modify: `web/src/pages/DailyTools.tsx:197`
- Modify: `web/src/cmdb/components/DataTable.tsx` 等 `localStorage` 调用点
- Modify: 所有 `tr('…Ongrid…','…Ongrid…')` 展示文案

**Interfaces:**
- Produces: `migrateLegacyStorage(): void`；映射 `ongrid-locale`→`nexus-hilbert-locale`、`ongrid-theme-preference`→`nexus-hilbert-theme-preference`、`ongrid.theme`→`nexus-hilbert.theme`、`ongrid.assistant.position`→`nexus-hilbert.assistant.position`、`ongrid-daily-tools-runs-v1`→`nexus-hilbert-daily-tools-runs-v1` 等。
- 新代码只写新键；旧键保留一个窗口，迁移后再清理。

- [ ] **Step 1: Write failing test**

`storage.test.ts`：预置旧键，调用 `migrateLegacyStorage()`，断言新键存在且值一致；新键已存在时不覆盖；无旧键时不写入。

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- src/lib/storage.test.ts`
Expected: FAIL.

- [ ] **Step 3: Implement storage + replace keys and display strings**

实现迁移 helper；把各文件 key 常量替换为新键；只在迁移 helper 的旧键映射和测试 fixture 中保留旧键；对 `web/src` 中展示型 `Ongrid` 做 `Nexus Hilbert` 替换。

- [ ] **Step 4: Run tests/build/lint**

Run: `cd web && npm test && npm run build && npm run lint`
Expected: PASS；更新受影响的快照/断言。

- [ ] **Step 5: Commit**

```bash
git add web/src
git commit -m "feat(web): migrate storage keys and user-facing brand copy"
```

### Task 9: README、文档与 NOTICE

**Files:**
- Create: `NOTICE.md`
- Modify: `README.md`、`README_{DE,ES,FR,JA,KO,PT,RU,ZH}.md`
- Modify: `docs/**`（104 个命中文件；保留上游链接与历史）
- Modify: `CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、`ROADMAP.md`、`ROADMAP.zh-CN.md`
- Modify: `CHANGELOG.md`（只在顶部追加迁移条目）

**Interfaces:**
- `NOTICE.md` 固定包含：fork 名称、上游 `ongridio/ongrid` 与 AGPLv3 出处、`TRADEMARK.md` 仍适用、非官方声明。

- [ ] **Step 1: Add NOTICE test**

在 `scripts/test-check-brand.sh` 增加断言：`NOTICE.md` 必须包含 `based on`、`AGPLv3`、`ongridio/ongrid`；缺失则失败。

- [ ] **Step 2: Write NOTICE and update README/docs**

保留 badge/上游 release 链接但改为指向 `abelit/nexus-hilbert` 的 fork 链接；正文品牌改 `Nexus Hilbert`；历史迁移说明保留 `Ongrid`。

- [ ] **Step 3: Run doc checks**

```bash
git diff --check
bash scripts/test-check-brand.sh
```
Expected: PASS；`check-brand.sh` 只报告 allowlist 内命中。

- [ ] **Step 4: Commit**

```bash
git add NOTICE.md README*.md docs CHANGELOG.md
git commit -m "docs: rebrand product name and add fork notice"
```

### Task 10: Agents、通知与工具描述

**Files:**
- Modify: `agents/*.md`
- Modify: `internal/manager/biz/aiops/**` 中的系统提示词/工具描述与测试夹具
- Modify: `web/src/api/alerts.ts:321-326`、`web/src/api/skills.ts` 等展示文案
- Test: 相关 `*_test.go`

**Interfaces:**
- Agent 清单键在 P3 切换；P1 只改提示词与展示文案，保留 `min_ongrid_version`/`metadata.ongrid` 可解析。

- [ ] **Step 1: Update failing assertions**

把测试中期望 `ongrid alert` 等文案改为 `Nexus Hilbert alert`；新测试断言提示词包含 `Nexus Hilbert`。

- [ ] **Step 2: Run affected Go tests to verify failure**

Run: `go test ./internal/manager/biz/aiops/...`
Expected: FAIL（文案未改）。

- [ ] **Step 3: Update prompts/descriptions**

替换 `你是 ongrid 的…`、`You are the ongrid …`、工具描述中的 `ongrid`；保留技术键与上游引用。

- [ ] **Step 4: Run tests**

Run: `go test -race ./internal/manager/biz/aiops/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agents internal/manager web/src
git commit -m "feat(aiops): rebrand agent prompts and tool descriptions"
```

---

## Phase P2：构建、发布与模块

### Task 11: Go module、import 与 cmd 目录

**Files:**
- Modify: `go.mod:1`
- Rename: `cmd/ongrid` → `cmd/nexus-hilbert`
- Rename: `cmd/ongrid-cmdb` → `cmd/nexus-hilbert-cmdb`
- Rename: `cmd/ongrid-edge` → `cmd/nexus-hilbert-edge`
- Rename: `cmd/ongrid-edge-supervisor` → `cmd/nexus-hilbert-edge-supervisor`
- Create: `scripts/rename-module.sh`
- Modify: 所有 `github.com/ongridio/ongrid` import（1,393 个 Go 文件）
- Modify: `.go-arch-lint.yml`、`.golangci.yml`、`Makefile` 的 `MODULE`/cmd 路径

**Interfaces:**
- Module path: `github.com/abelit/nexus-hilbert`。
- `scripts/rename-module.sh` 使用 `git grep -l` + `perl -pi -e 's#github\.com/ongridio/ongrid#github.com/abelit/nexus-hilbert#g'`；排除 `api/**/*.proto`（Task 12 单独处理）。

- [ ] **Step 1: Write check script test**

`scripts/test-rename-module.sh` 在临时文件断言旧路径被替换、新路径保留、`github.com/singchia/ongrid` 不被误改。

- [ ] **Step 2: Run test to verify it fails**

Run: `bash scripts/test-rename-module.sh`
Expected: FAIL.

- [ ] **Step 3: Execute rename**

```bash
bash scripts/rename-module.sh
git mv cmd/ongrid cmd/nexus-hilbert
git mv cmd/ongrid-cmdb cmd/nexus-hilbert-cmdb
git mv cmd/ongrid-edge cmd/nexus-hilbert-edge
git mv cmd/ongrid-edge-supervisor cmd/nexus-hilbert-edge-supervisor
go mod edit -module github.com/abelit/nexus-hilbert
```
更新 Makefile 中 `cmd/ongrid*` 路径与 `.go-arch-lint.yml` 的 cmd 目录。

- [ ] **Step 4: Verify**

```bash
go build ./...
go test ./...
make arch-lint
```
Expected: 全部通过；`git grep 'github.com/ongridio/ongrid' -- '*.go'` 只剩 allowlist（若有）。

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -m "refactor: move module and commands to nexus-hilbert"
```

### Task 12: Proto 包与生成配置

**Files:**
- Modify: `api/**/*.proto`（20 个文件）
- Modify: `api/buf.gen.yaml`（如路径需要）
- Test: `make proto` 生成差异 + `make lint-proto`

**Interfaces:**
- Proto package: `nexus.hilbert.<domain>.v1`；`go_package` 指向 `github.com/abelit/nexus-hilbert/api/gen/...`。
- 不改 `internal/cmdb/proto/control/v2/control.proto` 的 `nexus.control.v2`。

- [ ] **Step 1: Add a check**

`scripts/check-proto-brand.sh`：`git grep -n '^package ongrid\.' -- 'api/**/*.proto'` 必须为空；`internal/cmdb/proto` 命中不报错。

- [ ] **Step 2: Run check to verify failure**

Run: `bash scripts/check-proto-brand.sh`
Expected: FAIL.

- [ ] **Step 3: Update proto packages and go_package**

按域名替换 `package ongrid.` → `package nexus.hilbert.`；`go_package` 的 `github.com/ongridio/ongrid` 与 `github.com/singchia/ongrid` 前缀都改为 `github.com/abelit/nexus-hilbert`；`device.proto` 的 `package manager.device.v1` 规范为 `nexus.hilbert.manager.device.v1`。

- [ ] **Step 4: Generate and verify**

```bash
make proto
make lint-proto
buf lint --path <changed-proto-dir>   # make lint-proto 当前只覆盖 k8s/setting
bash scripts/check-proto-brand.sh
```
Expected: 生成成功；lint 通过；check 无输出。

- [ ] **Step 5: Commit**

```bash
git add api scripts/check-proto-brand.sh
git commit -m "refactor(proto): move packages under nexus.hilbert"
```

### Task 13: Makefile、Dockerfile 与镜像命名

**Files:**
- Rename: `deploy/Dockerfile.ongrid` → `deploy/Dockerfile.nexus-hilbert`
- Rename: `deploy/Dockerfile.ongrid-cmdb` → `deploy/Dockerfile.nexus-hilbert-cmdb`
- Rename: `deploy/Dockerfile.ongrid-edge` → `deploy/Dockerfile.nexus-hilbert-edge`
- Modify: `Makefile:4,33-78,106-118,241-...`
- Modify: `deploy/docker-compose.yml`、`deploy/install/docker-compose.yml` 的镜像路径
- Modify: `web/package.json:2` 与 `web/package-lock.json` 的 `name` → `nexus-hilbert-web`

**Interfaces:**
- Defaults: `IMAGE_REGISTRY ?= harbor.aiops.cgzair.com`、`IMAGE_NAMESPACE ?= nexus-hilbert`、`CLOUD_IMAGE_REPO ?= $(IMAGE_REGISTRY)/$(IMAGE_NAMESPACE)`。
- Binaries: `nexus-hilbert`、`nexus-hilbert-cmdb`、`nexus-hilbert-edge`、`nexus-hilbert-edge-supervisor`。

- [ ] **Step 1: Add dry-run check**

`scripts/test-make-brand.sh`：`make -n build docker-ongrid 2>/dev/null` 的输出不含 `cmd/ongrid`/`Dockerfile.ongrid`，包含 `nexus-hilbert`。

- [ ] **Step 2: Run check to verify failure**

Run: `bash scripts/test-make-brand.sh`
Expected: FAIL.

- [ ] **Step 3: Update Makefile/Dockerfiles/compose/package name**

重命名 Dockerfile、变量默认值、构建输出、镜像 tag；Compose 服务/容器名同步（服务名改名留到 Task 16 的迁移逻辑）。

- [ ] **Step 4: Verify**

```bash
make -n build
make -n docker
bash scripts/test-make-brand.sh
go build ./...
```
Expected: dry-run 与 build 通过。

- [ ] **Step 5: Commit**

```bash
git add Makefile deploy web/package.json scripts/test-make-brand.sh
git commit -m "build: rename images, binaries and make targets"
```

### Task 14: Helm Chart 与 K8s 资源

**Files:**
- Rename: `deploy/kubernetes/ongrid-edge` → `deploy/kubernetes/nexus-hilbert-edge`
- Rename: `deploy/kubernetes/kind-ongrid-k8s.yaml` → `deploy/kubernetes/kind-nexus-hilbert-k8s.yaml`
- Modify: `Chart.yaml`、`templates/_helpers.tpl`、values 与所有资源名/标签
- Modify: `dist/package-k8s-chart.sh`、`Makefile` chart 变量
- Test: `scripts/test-k8s-chart.sh`、`helm template`

**Interfaces:**
- Chart name: `nexus-hilbert-edge`；helper 前缀 `nexus-hilbert-edge.*`；labels `app.kubernetes.io/name: nexus-hilbert-edge`；namespace 文档默认 `nexus-hilbert`。

- [ ] **Step 1: Update chart test expectations**

`scripts/test-k8s-chart.sh` 断言 chart 名、helper 前缀、SA/Secret 名、镜像仓库变量。

- [ ] **Step 2: Run test to verify failure**

Run: `bash scripts/test-k8s-chart.sh`
Expected: FAIL.

- [ ] **Step 3: Rename chart and resources**

`git mv` 目录与 kind 文件；批量替换 helper/名称/标签；更新 `K8S_CHART_PACKAGE`、`K8S_CHART_REF`、`K8S_CHART_PUSH_TARGET`；在 `deploy/install/README.md` 写明旧 release 的 uninstall/reinstall 或 `nameOverride` 迁移路径。

- [ ] **Step 4: Verify**

```bash
helm lint deploy/kubernetes/nexus-hilbert-edge
helm template test deploy/kubernetes/nexus-hilbert-edge >/tmp/nh-chart.yaml
bash scripts/test-k8s-chart.sh
```
Expected: lint/test 通过；模板输出含 `nexus-hilbert-edge`。

- [ ] **Step 5: Commit**

```bash
git add deploy/kubernetes dist Makefile scripts/test-k8s-chart.sh
git commit -m "helm: rename edge chart and kubernetes resources"
```

### Task 15: Release 双目标脚本与 GitHub workflow

**Files:**
- Create: `scripts/publish-release-assets.sh`
- Create: `scripts/sync-release-assets.sh`
- Create: `scripts/build-release-manifest.sh`
- Test: `scripts/test-publish-release-assets.sh`
- Modify: `.github/workflows/release.yml`
- Modify: `Makefile` 的 release/attachment 目标
- Rename: `scripts/verify-cnb-release-attachments.sh` → `scripts/verify-release-assets.sh`

**Interfaces:**
- `publish-release-assets.sh --target github|rustfs --tag <tag> <file...>`
  - github：`gh release upload <tag> <file>`；缺少 release 时 `gh release create`。
  - rustfs：`aws s3 cp <file> s3://$RELEASE_ASSET_BUCKET/$RELEASE_ASSET_PREFIX/<tag>/`，`--endpoint-url "$RELEASE_S3_ENDPOINT"`；脚本用临时 `AWS_CONFIG_FILE` 设置 `s3.addressing_style = path`，并把 `RELEASE_S3_ACCESS_KEY`/`RELEASE_S3_SECRET_KEY` 映射为 `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`。
- `sync-release-assets.sh --from github --tag <tag> --to rustfs`：从 GitHub Release 下载 `release-manifest.json`，按其列出的文件下载并校验 `.sha256`，再调用 publish rustfs；幂等。
- `build-release-manifest.sh <out-dir>` 生成 `release-manifest.json`（文件名、sha256、大小）。
- Env：`GITHUB_REPOSITORY`、`GH_TOKEN`、`RELEASE_S3_ENDPOINT`、`RELEASE_ASSET_BUCKET`、`RELEASE_ASSET_PREFIX`、`RELEASE_S3_ACCESS_KEY`、`RELEASE_S3_SECRET_KEY`、`EDGE_RELEASE_BASE_URL`。

- [ ] **Step 1: Write fake-CLI tests**

`scripts/test-publish-release-assets.sh` 在临时 PATH 放假的 `gh` 与 `aws`，断言：
- github 目标收到 `release upload` 与每个 payload；
- rustfs 目标收到 `s3 cp` 到 `s3://nexus-hilbert-release/edge/v0.23.0/`；
- sync 跳过已存在且 SHA 相同的文件，SHA 不同时 exit 1；
- 缺少 `.sha256` 时 exit 2。

- [ ] **Step 2: Run test to verify it fails**

Run: `bash scripts/test-publish-release-assets.sh`
Expected: FAIL.

- [ ] **Step 3: Implement scripts and update workflow**

实现三个脚本；`release-manifest.json` 与 payload 一起发布到 GitHub，并作为 sync 的输入；`release.yml` 的 5 处 `docker.cnb.cool` 登录改为 `vars.IMAGE_REGISTRY`/`secrets.REGISTRY_*`；镜像推送用 Harbor；新增 `publish --target github`；移除 CNB 发布步骤，保留旧资产不动。

- [ ] **Step 4: Verify**

```bash
bash scripts/test-publish-release-assets.sh
make -n release-image-refs
gh workflow view release.yml >/dev/null 2>&1 || true
```
Expected: shell 测试通过；workflow 语法可解析。

- [ ] **Step 5: Release rehearsal**

用 `v0.23.0-rc.1` 执行一次：GitHub Release 生成；在两套客户环境 `sync` 到本地 RustFS；`curl -fsSI` 本环境 `<file>` 返回 200；匿名 `PUT` 被拒绝；用 A 客户 key 访问 B 客户 bucket 失败；内网/外网各一台 Edge 从本环境入口完成安装。

- [ ] **Step 6: Commit**

```bash
git add scripts .github/workflows/release.yml Makefile
git commit -m "release: publish to GitHub and per-customer RustFS"
```

### Task 16: 安装、systemd 与 Windows 服务改名

**Files:**
- Modify: `deploy/install/edge/install.sh:40-46,325-357`
- Modify: `deploy/install/edge/install-edge.sh:29-32`
- Modify: `deploy/install/edge/ongrid-edge.service` → `nexus-hilbert-edge.service`
- Modify: `deploy/install/edge/ongrid-edge-upgrade.service` → `nexus-hilbert-edge-upgrade.service`
- Modify: `deploy/install/edge/ongrid-edge.env.example` → `nexus-hilbert-edge.env.example`
- Modify: `deploy/install/apply-pending-upgrade.sh`
- Modify: `dist/build-edge-bundle.sh:40-50`
- Modify: `internal/edgeagent/edgedirs/edgedirs_linux.go:12-14`、`edgedirs_windows.go:12-22`
- Modify: `internal/edgeagent/k8s/credentials.go`（`ongrid-edge-credentials` secret 名与相关测试）
- Modify: `cmd/nexus-hilbert-edge-supervisor/main.go:31`（`serviceName = "nexus-hilbert-edge"`）
- Modify: `cmd/nexus-hilbert-edge/main.go` 的默认路径/提示
- Test: `scripts/test-edge-root-install.sh`、`scripts/test-apply-pending-upgrade.sh`、Windows VM

**Interfaces:**
- Linux：`/usr/local/bin/nexus-hilbert-edge`、`/usr/local/lib/nexus-hilbert-edge/`、`/etc/nexus-hilbert/nexus-hilbert-edge.env`、`/var/lib/nexus-hilbert-edge`、`nexus-hilbert-edge.service`、`nexus-hilbert-edge-upgrade.service`。
- Windows：`C:\Program Files\nexus-hilbert-edge\bin`、`C:\ProgramData\nexus-hilbert`、service `nexus-hilbert-edge`、worker `nexus-hilbert-edge-worker.exe`。

- [ ] **Step 1: Update install-script tests**

`scripts/test-edge-root-install.sh` 断言新 unit 文件名、EnvironmentFile、ExecStart、数据目录；`test-apply-pending-upgrade.sh` 断言 MANIFEST dest 使用新路径。

- [ ] **Step 2: Run tests to verify failure**

```bash
bash scripts/test-edge-root-install.sh
bash scripts/test-apply-pending-upgrade.sh
```
Expected: FAIL.

- [ ] **Step 3: Rename files/paths/units and add idempotent old-unit cleanup**

安装脚本先 `systemctl disable --now` 旧 `ongrid-edge*`（存在时），再安装新 unit；Windows 安装器先卸载旧 service 再注册新名；保留数据/凭据。

- [ ] **Step 4: Verify**

```bash
bash scripts/test-edge-root-install.sh
bash scripts/test-apply-pending-upgrade.sh
go build ./cmd/nexus-hilbert-edge ./cmd/nexus-hilbert-edge-supervisor
```
Expected: PASS；Windows 在测试 VM 完成一次安装/升级/卸载。

- [ ] **Step 5: Customer-environment rehearsal**

在测试部署验证：`cmdb-files` 与 `nexus-hilbert-release` 分桶分权；Edge 安装只读本环境 release bucket；旧 unit/service 被幂等替换；数据与 enrollment/DPAPI 凭据保留。

- [ ] **Step 6: Commit**

```bash
git add deploy/install dist internal/edgeagent cmd
git commit -m "install: rename edge services, units and paths"
```

### Task 17: CI、架构检查与 fork 文档

**Files:**
- Modify: `.github/workflows/ci.yml`、`ci-windows-cross.yml`、`ci-windows-legacy.yml`
- Modify: `.github/workflows/commit-policy.yml` 的 marker
- Modify: `CODEOWNERS`、`.go-arch-lint.yml`
- Modify: `docs/guides/fork-sync-workflow.md`
- Review/Modify: `patches/**`、`integrations/**`、`tools/**`、`agents/**` 中的非上游引用
- Test: `make arch-lint`、workflow 语法检查

**Interfaces:**
- 新 fork 流程：`upstream-main` 只读；上游修复用 `git cherry-pick -x` + `scripts/rename-module.sh` 重写 import；不再直接 merge release。
- CI 路径过滤使用 `cmd/nexus-hilbert*`、`web/**`、`internal/**`。

- [ ] **Step 1: Update arch-lint / workflow checks**

`scripts/test-ci-brand.sh` 断言 workflow/CODEOWNERS/arch-lint 不含旧 cmd 路径。

- [ ] **Step 2: Run check to verify failure**

Run: `bash scripts/test-ci-brand.sh`
Expected: FAIL.

- [ ] **Step 3: Update CI and docs**

替换路径/artifact 名/marker/链接；fork 文档按 hard-fork + cherry-pick 重写；把 `check-brand.sh` 加入 CI（若 P2 结束时尚有 allowlist 外命中，先加 `--report` 并记录）。

- [ ] **Step 4: Verify**

```bash
make arch-lint
bash scripts/test-ci-brand.sh
git diff --check
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add .github CODEOWNERS .go-arch-lint.yml docs/guides
git commit -m "ci: update paths, ownership and fork workflow for rebrand"
```

---

## Phase P3：运行时契约切换

### Task 18: 默认路径、数据库名与迁移

**Files:**
- Modify: `internal/edgeagent/edgedirs/edgedirs_linux.go`、`edgedirs_windows.go`
- Modify: `cmd/nexus-hilbert/bootstrap_*.go`（`/var/lib/nexus-hilbert`、`/usr/share/nexus-hilbert`）
- Modify: `internal/edgeagent/filetransfer/filetransfer.go`、`internal/edgeagent/k8s/hostruntime/runtime.go`
- Modify: `internal/pkg/config/config.go` 默认 DB 名（MySQL `nexus_hilbert`、CMDB `nexus_hilbert_cmdb`、SQLite `nexus_hilbert.db`）
- Modify: `deploy/install/migrate-brand.sh`（完整实现）
- Test: `scripts/test-migrate-brand.sh`、Go path tests、SQLite integration

**Interfaces:**
- `pathcompat.ResolveDir` 在启动时使用：新目录存在/可创建→new；仅旧目录存在→legacy + WARN；不在运行中移动数据。
- `migrate-brand.sh`：备份 → 目录移动/复制 → MySQL 逐表 `RENAME TABLE` 或 dump/restore → SQLite 文件重命名 → Compose 卷 → Helm 说明；`--dry-run` 无写入；失败可重试。

- [ ] **Step 1: Write failing tests**

Go：新/旧路径组合的解析；SQLite 旧文件存在时使用旧文件并 WARN。
Shell：临时 SQLite 文件 + 临时目录，`migrate-brand.sh` 后新路径/新文件名存在，旧副本保留。

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/edgeagent/edgedirs/... ./internal/pkg/config/... && bash scripts/test-migrate-brand.sh`
Expected: FAIL.

- [ ] **Step 3: Implement defaults + migration**

替换默认值；接入 `pathcompat`；补全 `migrate-brand.sh`；MySQL 需要管理员权限，失败时输出回滚提示。

- [ ] **Step 4: Verify**

```bash
go test -race ./internal/edgeagent/... ./internal/pkg/config/...
bash scripts/test-migrate-brand.sh
```
Expected: PASS；MySQL 环境按 `NEXUS_HILBERT_TEST_MYSQL_DSN` 跑一遍迁移测试。

- [ ] **Step 5: Commit**

```bash
git add internal cmd deploy/install scripts/test-migrate-brand.sh
git commit -m "feat(migrate): switch default paths and databases with legacy fallback"
```

### Task 19: Env 模板、Compose 与 Helm 双名插值

**Files:**
- Modify: `deploy/.env.example`、`deploy/install/.env.example`、`deploy/install/edge/nexus-hilbert-edge.env.example`
- Modify: `deploy/docker-compose.yml`、`deploy/install/docker-compose.yml`
- Modify: `deploy/kubernetes/nexus-hilbert-edge/values.yaml`、templates
- Modify: `deploy/install/README.md`、`deploy/install/upgrade.sh`、`backup.sh`、`restore.sh`
- Test: `scripts/test-compose-release-package.sh`、`docker compose config`

**Interfaces:**
- 模板写新名；Compose 关键变量双名插值，例如：
  `${NEXUS_HILBERT_DATA_DIR:-${ONGRID_DATA_DIR:-/var/lib/nexus-hilbert}}`
- 模板显式检测旧 DB 名/旧卷名，提示先运行 `migrate-brand.sh`，不允许静默新建空卷。
- `ONGRID_KKFILEVIEW_WATERMARK` 默认值改为 `Nexus Hilbert`。
- 若目标 Compose 版本不支持嵌套默认值，`migrate-brand.sh` 负责生成同时含新旧变量的兼容 `.env`，模板退回单层默认。

- [ ] **Step 1: Add compose test**

`scripts/test-compose-release-package.sh` 增加用例：只设置旧 `ONGRID_*` 时 `docker compose config` 解析到旧数据目录；设置新变量时优先新值。

- [ ] **Step 2: Run test to verify failure**

Run: `bash scripts/test-compose-release-package.sh`
Expected: FAIL.

- [ ] **Step 3: Update templates and compose files**

替换变量名、默认值、镜像路径、第三方镜像为 Harbor proxy；保留旧变量插值。

- [ ] **Step 4: Verify**

```bash
bash scripts/test-compose-release-package.sh
docker compose -f deploy/install/docker-compose.yml --env-file deploy/install/.env.example config >/dev/null
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add deploy scripts/test-compose-release-package.sh
git commit -m "deploy: add dual-name env interpolation and new defaults"
```

### Task 20: 指标、标签、日志与看板

**Files:**
- Modify: `internal/edgeagent/k8s/metrics_observer.go:46-66`
- Modify: `internal/edgeagent/k8s/remote_write_scraper.go:380`、`internal/edgeagent/k8s/dataplane/pod_metrics.go`
- Modify: `internal/edgeagent/plugins/autoapm/resources.go:52,397`、`plugin.go`、`internal/edgeagent/plugins/metrics/scrape.go`
- Modify: `internal/manager/biz/aiops/runtime/v1|v2|v3/graph/callbacks/metrics.go`、`persistence.go`
- Modify: `internal/manager/biz/agenttrace/**`、`internal/edgeagent/plugins/autoapm/render.go`、`internal/edgeagent/plugins/logs/render.go`
- Modify: `internal/manager/biz/logs/service.go:1414`（`ongrid-log-probe-`）
- Modify: `cmd/nexus-hilbert/bootstrap_tracing.go`（OTel `ServiceNamespace`）
- Modify: `internal/edgeagent/k8s/upgrade_prepare.go`（`ongrid.io/telemetry-backend` → `nexus-hilbert.io/telemetry-backend`）
- Modify: `deploy/install/grafana/provisioning/dashboards/json/*.json`、`deploy/grafana/**`、`deploy/install/prometheus-rules.yml`、`deploy/install/loki-config.yaml`、`deploy/install/tempo-config.yaml`、`deploy/install/pyroscope-config.yaml`
- Modify: 其余由 `git grep -l -E 'ongrid_(edge|apm|source|tool|graph|persist|instrumentation|target)' -- 'internal/**'` 报告的文件
- Test: 相关 Go `_test.go`、grep 校验

**Interfaces:**
- 新指标前缀 `nexus_hilbert_`；新标签 `nexus_hilbert_source`、`nexus_hilbert_instrumentation_source`、`nexus_hilbert_target_id`。
- Manager 在 tunnel 接收路径把旧 `ongrid_source` 归一化为新标签；N-1 窗口看板双匹配旧指标族。
- OTel 属性键统一 `nexus_hilbert.*`（`agent.session.id`、`probe_id`、`plugin` 等）；K8s 标签/注解用 `nexus-hilbert.io/*`；过渡期 Edge 双写、Manager/UI 双读。

- [ ] **Step 1: Write failing tests**

更新 metrics 测试期望新名称；新增测试：旧 `ongrid_source` 样本进入后输出新标签；agenttrace/logs render 输出 `nexus_hilbert.*` 属性并仍能读旧属性；K8s 标签写入 `nexus-hilbert.io/telemetry-backend`；看板 JSON 不再只引用旧名。

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/edgeagent/k8s/... ./internal/edgeagent/plugins/autoapm/... ./internal/manager/biz/aiops/runtime/...`
Expected: FAIL.

- [ ] **Step 3: Rename metrics and update dashboards**

批量替换 Go 中的指标/标签；更新 provisioned dashboards/rules；保留旧系列的双匹配查询一个窗口。

- [ ] **Step 4: Verify**

```bash
go test -race ./internal/edgeagent/k8s/... ./internal/edgeagent/plugins/autoapm/... ./internal/manager/biz/aiops/runtime/...
git grep -n 'ongrid_source' -- deploy | grep -v 'ongrid_source.*or' || true
```
Expected: PASS；看板更新完成。

- [ ] **Step 5: Commit**

```bash
git add internal deploy/install/grafana deploy/grafana deploy/install/prometheus-rules.yml
git commit -m "obs: rename metrics and labels with legacy normalization"
```

### Task 21: 协议输出、Webhook 与 CMDB 格式

**Files:**
- Modify: `internal/manager/server/webshell/http.go:270`、`rdp.go:158`（按 `agent_version` 选择前置行）
- Modify: `web/src/api/webshell.ts:23`（新子协议）
- Modify: `internal/pkg/notify/webhook.go:283`（双 Header）
- Modify: `web/src/cmdb/lib/model-definition.ts:23`、`internal/cmdb/**` 导入校验
- Test: webshell、notify、model-definition 测试

**Interfaces:**
- `NEXUS_HILBERT_EDGE_PREFACE_POLICY=auto|legacy|new`；auto：Edge `agent_version >= v0.23.0` 用新前置行，否则旧。
- Webhook 同时发送 `X-Nexus-Hilbert-Signature` 与 `X-Ongrid-Signature`；验签文档两者等价。
- CMDB 导出写 `nexus_hilbert.cmdb.model`；导入接受旧 `ongrid.cmdb.model`。

- [ ] **Step 1: Write failing tests**

Manager webshell：新 Edge 版本收到新前置行，旧版本收到旧值；Web 客户端发送新子协议时握手成功，旧子协议仍被接受。
Webhook：两个 Header 都存在且 HMAC 相同。
CMDB：导出新格式，导入旧格式仍成功。

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/manager/server/webshell/... ./internal/pkg/notify/... ./internal/cmdb/... && cd web && npm test -- src/cmdb/lib/model-definition.test.ts`
Expected: FAIL.

- [ ] **Step 3: Implement version-gated output and dual readers**

按 `agent_version` 选择前置行；更新 Web 子协议；双 Header；格式双读。

- [ ] **Step 4: Verify**

```bash
go test -race ./internal/manager/server/webshell/... ./internal/pkg/notify/... ./internal/cmdb/...
cd web && npm test -- src/cmdb/lib/model-definition.test.ts && npm run build
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal web/src
git commit -m "feat(protocol): emit new names with legacy compatibility"
```

### Task 22: Edge 重装流程与升级预检

**Files:**
- Modify: `internal/manager/biz/edge/upgrade_job.go`、`internal/manager/server/edge/http.go`（拒绝旧 Edge 的改名 bundle）
- Modify: `deploy/install/edge/install.sh`、`install-edge.sh`、`apply-pending-upgrade.sh`（幂等旧 unit 清理）
- Modify: `cmd/nexus-hilbert-edge-supervisor/install_windows.go`
- Test: `internal/manager/biz/edge/upgrade_job_test.go`、`internal/manager/server/edge/http_test.go`、`scripts/test-apply-pending-upgrade.sh`、Windows VM

**Interfaces:**
- `ResolveBundle` / 升级 job 在目标 Edge `agent_version < v0.23.0` 且 bundle 使用新布局时返回明确错误：`reinstall required: run install.sh`。
- 安装脚本可按旧 unit 存在与否幂等迁移；不删除旧数据目录，直到新目录就绪。

- [ ] **Step 1: Write failing tests**

升级 job：旧 Edge + 新 bundle → 错误包含 `reinstall required`；新 Edge → 正常 URL。
安装脚本：旧 unit 存在时先 disable/stop 再安装新 unit；重复执行不报错。

- [ ] **Step 2: Run tests to verify failure**

```bash
go test ./internal/manager/biz/edge/... ./internal/manager/server/edge/...
bash scripts/test-apply-pending-upgrade.sh
```
Expected: FAIL.

- [ ] **Step 3: Implement preflight and idempotent install**

按版本拦截；安装脚本加旧 unit 清理与数据保留；Windows 安装器同样处理。

- [ ] **Step 4: Verify**

```bash
go test -race ./internal/manager/biz/edge/... ./internal/manager/server/edge/...
bash scripts/test-apply-pending-upgrade.sh
```
Expected: PASS；测试 VM 完成旧→v0.23.0 重装。

- [ ] **Step 5: Commit**

```bash
git add internal/manager deploy/install cmd
git commit -m "edge: require reinstall across rename boundary"
```

### Task 23: Agent 清单键与内置 vault

**Files:**
- Modify: `internal/manager/biz/aiops/runtime/v1|v2|v3/chatruntime/types.go`、`skill_parser.go`
- Modify: `agents/*.md`、`internal/manager/biz/aiops/runtime/*/chatruntime/testdata/**`
- Modify: `internal/manager/biz/knowledge/builtin_vault/**`、`builtin_vault.go`、`usecase.go`、`web/src/api/knowledge.ts`（继续识别 legacy `ongridio/vault`）
- Modify: `internal/manager/biz/marketplace/source.go`、`usecase.go`（`ongrid-official` → `nexus-hilbert-official`，旧名作为 alias）
- Modify: `scripts/sync-builtin-vault.sh`
- Test: `skill_parser_test.go`、`command_parser_test.go`、marketplace/knowledge 测试、`scripts/test-sync-builtin-vault.sh`

**Interfaces:**
- 解析器同时接受 `min_ongrid_version`/`min_nexus_hilbert_version`、`metadata.ongrid`/`metadata.nexus_hilbert`；新清单只写新键。
- `sync-builtin-vault.sh` 在 clone 后执行统一映射（品牌文案、键名），保持 vendored 内容与主仓库规则一致。
- Knowledge URL 继续识别 `builtin://vault` 与 legacy `ongridio/vault`；marketplace 默认 registry 改 `nexus-hilbert-official`，旧名可读一个窗口。

- [ ] **Step 1: Write failing tests**

Parser：旧键仍生效；新键优先；两者同时存在时使用新键并告警。
Vault sync：用 fixture 目录运行 dry-run，断言输出中的新键与品牌文案。

- [ ] **Step 2: Run tests to verify failure**

```bash
go test ./internal/manager/biz/aiops/runtime/... -run 'Skill|Command'
bash scripts/test-sync-builtin-vault.sh
```
Expected: FAIL.

- [ ] **Step 3: Implement dual keys and sync mapping**

改类型/解析器；更新内置 agents 与 testdata；sync 脚本加 `sed`/映射步骤。

- [ ] **Step 4: Verify**

```bash
go test -race ./internal/manager/biz/aiops/runtime/... ./internal/manager/biz/knowledge/...
bash scripts/test-sync-builtin-vault.sh
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager agents scripts
git commit -m "aiops: switch agent manifest keys with legacy parsing"
```

---

## Phase P4：清理（下一个 major）

### Task 24: 移除旧别名并收紧品牌检查

**Files:**
- Modify: `internal/pkg/envcompat/envcompat.go`（删除 legacy 前缀）
- Modify: `internal/pkg/protocol/protocol.go`（删除 legacy 子协议/前置行）
- Modify: `internal/pkg/notify/webhook.go`（删除旧 Header）
- Modify: `web/src/lib/storage.ts`（删除旧键迁移）
- Modify: `scripts/brand-allowlist.txt`（移除旧别名）
- Modify: `.github/workflows/ci.yml`（`check-brand.sh --strict`）
- Test: 全量测试

**Interfaces:**
- 本任务只在确定不再需要 N-1 兼容的下一个 major 执行；执行前确认所有 Edge/Manager 已升级。

- [ ] **Step 1: Run strict brand check to enumerate remaining aliases**

Run: `bash scripts/check-brand.sh --strict`
Expected: 输出待清理项清单。

- [ ] **Step 2: Remove aliases**

删除兼容常量/分支/测试夹具；收紧 allowlist；CI 接 strict。

- [ ] **Step 3: Full verification**

```bash
go test ./...
make test-race
make arch-lint
cd web && npm test && npm run build && npm run lint
bash scripts/check-brand.sh --strict
```
Expected: 全部 PASS；strict 无输出。

- [ ] **Step 4: Commit**

```bash
git add -A
git commit -m "chore: remove rebrand compatibility aliases"
```

---

## Execution Notes

- **PR 拆分**：P0 单独一个 PR 先合；P1、P2（可再拆 module/发布/安装）、P3 各自一个 PR；P4 留到下一个 major。
- **分支**：从未被保护的集成分支创建 `feat/nexus-hilbert-p0` 等；不直接推 `main`。
- **提交粒度**：每任务一个 commit；机械替换单独 commit，便于 review/revert。
- **失败处理**：任何阶段 `go build ./...`、`npm run build`、`make arch-lint` 失败都先修复再进入下一阶段；不能用局部通过替代全量验证。
- **数据迁移演练**：P3 合入前在测试环境从 v0.18.2/v0.20.0/v0.22.0 各升级一次，MySQL 与 SQLite 各一遍。
- **发布演练**：先发一个 `v0.23.0-rc.1`，验证 GitHub Release、客户本地 sync、Edge 内网/外网安装、Harbor 拉取。
