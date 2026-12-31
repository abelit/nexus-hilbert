# Windows Legacy OS 支持设计（2008 R2 / 2012 / 2012 R2）

> 状态：设计待确认（2026-12-31）
> 关联：[Windows Edge 安装与 Legacy Agent 设计](../../design/windows-edge-installation.md)、[Edge 构建、组件分发与安装布局](../../design/edge-build-and-distribution.md)、[Windows Edge 安装指南](../../install/windows.md)。

## 1. 意图与目标

把 Windows Edge 的 legacy 支持范围从 Windows Server 2008 R2 SP1 扩展到：

- Windows Server 2008 R2 SP1 x64（NT 6.1，build >= 7601）
- Windows Server 2012 x64（NT 6.2，build >= 9200）
- Windows Server 2012 R2 x64（NT 6.3，build >= 9600）

并对齐插件能力：legacy 主机上与 modern 相同的插件集合可用（`metrics`、`custommetrics` 进程内运行；`hostmetrics` → windows_exporter；`logs`/`traces` → otelcol；`databasemetrics` → mysqld/postgres/redis exporter；`mongodb` 在 Windows 上两者都不支持）。

### 非目标

- Windows Server 2008 非 R2（NT 6.0）：Go 1.12+ 的最低 PE 子系统版本为 6.1，Go 1.20 产物无法被 6.0 加载；本项目明确不支持，安装器给出清晰错误。
- x86、Windows 7/8/8.1 客户端、Server 2016+ 的 modern 变体改造。
- 插件版本与 modern 完全一致：legacy 只能停在仍兼容 Go 1.20 的最后版本（见 §5）。
- Manager 触发 Windows 升级包（`edge-upgrade-jobs`）的既有缺口（验收清单 §2.2 已记录），本轮不扩大范围。

### 约束

- Legacy 二进制必须用真实 Go 1.20.14 构建（Go 1.21+ 要求 Server 2016+），PE 子系统 6.01。
- 安装器、edge、插件都必须能被 NT 6.1/6.2/6.3 加载和运行，且不引入 Windows 8/10 专属 API。
- 所有 legacy 产物必须在 CI 中可断言为 `go1.20.14` + PE 6.01，避免静默回退到新工具链。
- modern（Server 2016+）产物、插件版本和行为保持不变。

## 2. 现状与关键技术事实

- 版本选择：[manifest.go](../../../tools/windows-installer/manifest.go) 的 `autoVariantID` 只接受 `10.0 >= 14393` → `windows-amd64` 和 `6.1 >= 7601` → `legacy-windows-amd64`；6.2/6.3 被拒绝。manifest 由 [build-windows-manifest.sh](../../../dist/build-windows-manifest.sh) 生成，legacy `min_os` 为 `6.1.7601`。
- Legacy 插件现状：legacy 与 modern 共用同一组现代插件二进制（Go 1.21–1.26 编译，官方要求 Windows 10/Server 2016），在 6.1–6.3 无法运行（已记录为能力清单 E-01）。
- 已本地验证（Go 1.20.14 交叉编译，PE 6.01）可构建的 legacy 插件源码版本：
  | 插件 | 固定版本 | 源码 go 指令 |
  | --- | --- | --- |
  | windows_exporter | v0.24.0 | go 1.19 |
  | otelcol-contrib | v0.94.0（OCB v0.94.0 最小发行版） | 核心 go 1.20 |
  | mysqld_exporter | v0.15.1 | go 1.18 |
  | postgres_exporter | v0.15.0 | go 1.19 |
  | redis_exporter | v1.66.0 | go 1.20 |
- 旧版插件与当前 edge 配置存在 schema 差异（需要在 legacy profile 中适配）：
  - OTTL `IsEmpty` 在 v0.94 不存在（v0.157 才加入），日志 render 语句需提供旧版兼容表达式。
  - traces/logs 渲染出的 `tls.curve_preferences`、新式 `sending_queue`/`retry`/`mapping.allowed_modes` 等字段旧版 collector 不支持。
  - 旧版 DB exporter 的 flag 集合小于当前 `databasemetrics` 白名单（部分新 flag 在 v0.15/v0.66 不存在），legacy profile 需要收敛校验白名单。
  - Windows 上 journald receiver 为 Linux-only 构建；logs 插件在 Windows 不应渲染 journald receiver。

## 3. 方案选择

| 方案 | 内容 | 取舍 |
| --- | --- | --- |
| A | 直接下载上游旧版预编译插件 | 构建链轻；但上游 release CI 工具链不可控（如 windows_exporter 0.24.0 实测由 Go 1.21 构建）、版本更旧、仍需配置适配 |
| **B（已选）** | 仓库内固定源码版本，新增 legacy 插件构建脚本，用 Go 1.20.14 自行交叉编译，随 Release 作为 legacy 专用附件 | 工具链/PE/依赖完全可控、CI 可断言；新增构建链（含 OCB 最小发行版）与 legacy 配置 profile |
| C | 为 legacy 在仓库内重写轻量导出器/日志转发 | 工作量和长期维护最大，放弃上游组件，指标语义漂移 |

选 B 的原因：与现有 `tools/build-legacy-windows.sh` 的 Go 1.20 隔离构建模式一致，可把“旧版插件兼容”固化为构建期事实；插件集合与能力对等，具体配置项以固定旧版本的现有能力为准，并在 legacy profile 中明确校验。

## 4. 设计

### 4.1 版本判定与支持矩阵

- `autoVariantID` 规则：
  - `Major >= 10 && Build >= 14393` → `windows-amd64`（不变）
  - `Major == 6 && Minor == 1 && Build >= 7601` → `legacy-windows-amd64`
  - `Major == 6 && Minor == 2 && Build >= 9200` → `legacy-windows-amd64`
  - `Major == 6 && Minor == 3 && Build >= 9600` → `legacy-windows-amd64`
  - 其他（含 6.0 任意 build、低于阈值的 6.x）→ 拒绝，错误信息明确写出支持的 NT 版本范围（6.1.7601 / 6.2.9200 / 6.3.9600 / 10.0.14393）与不支持 2008 非 R2 的说明。
- 显式 `--variant legacy|modern` 仍优先于版本检查（保持现状，供受控环境使用）。
- manifest `legacy-windows-amd64` 的 `min_os` 保持 `6.1.7601`（6.2/6.3 高于该下限；安装器自动选择由 `autoVariantID` 约束）。
- 支持矩阵文档写为：Legacy = Server 2008 R2 SP1 / Server 2012 / Server 2012 R2（amd64）；不承诺 Server 2008 非 R2、x86、客户端 7/8/8.1。

### 4.2 安装器与 manifest

- `tools/windows-installer/manifest.go`：更新 `autoVariantID` 与错误文案；补测试覆盖 6.1.7600/7601、6.2.9000/9200、6.3.9500/9600、6.0.6002、10.0.10240/14393 及显式 variant。
- Manager 侧存在同一规则的副本：`internal/manager/server/edge/http.go` 的 `bundleArchForDevice`（供 `packageArchForEdge` / `POST /api/v1/edges/{id}/upgrade-package` 与批量升级包使用）当前只接受 `6.1.7601` 与 `10.0.14393+`。同步更新为接受 6.1/6.2/6.3 → `legacy-windows-amd64`，补充 `internal/manager/server/edge/package_arch_test.go` 的 2012/2012 R2 与 6.0 拒绝用例，并更新 `bundle.go` 注释。两端是独立 Go module，无法共享函数，测试中用同一组版本矩阵分别断言，防止规则再次漂移。
- `dist/build-windows-manifest.sh`：legacy 变体的 `files` 改为引用 legacy 专用插件文件：
  - `windows_exporter-legacy-windows-amd64.exe`、`otelcol-contrib-legacy-windows-amd64.exe`、`mysqld_exporter-legacy-windows-amd64.exe`、`postgres_exporter-legacy-windows-amd64.exe`、`redis_exporter-legacy-windows-amd64.exe`；
  - `install_as` 仍为 `windows_exporter.exe` 等规范名（安装目录布局不变）；
  - modern 变体文件列表与 digest 生成不变。
- 安装器本身已由 Go 1.20 构建，6.1–6.3 均可运行；无需新增运行时分支。PowerShell 安装命令保持 PowerShell 2.0 兼容。

### 4.3 制品命名、构建与发布

- 构建产物：
  - legacy edge：`bin/legacy-windows-amd64/nexus-hilbert-edge-{supervisor,worker}.exe`（不变）；
  - legacy 插件：落到同一目录 `bin/legacy-windows-amd64/{windows_exporter,otelcol-contrib,mysqld_exporter,postgres_exporter,redis_exporter}.exe`；
  - modern 插件仍在 `bin/windows-amd64/`，版本与文件名不变。
- 新增 `tools/build-legacy-windows-plugins.sh <out-dir>`：
  - 使用 `GOTOOLCHAIN=go1.20.14 GOOS=windows GOARCH=amd64 CGO_ENABLED=0`，全程在临时目录构建，不写仓库；
  - 每个 exporter 用独立临时 module `go mod init` + `go get <module>@<pinned version>` + `go build`；
  - otelcol-contrib：构建 OCB v0.94.0 builder，生成最小发行版 builder-config（仅包含 edge 模板实际使用的组件：接收器 `otlp`、`filelog`；处理器 `batch`、`resource`、`transform`、`k8sattributes`（如可在 Windows 编译）；导出器 `otlphttp`、`elasticsearch`、`prometheusremotewrite`、`prometheus`；扩展 `file_storage`、`health_check`；journald 仅 Linux，不进入 Windows 发行版），产物命名为 `otelcol-contrib.exe`；
  - 产物自检：非空、`go version -m` 首行含 `go1.20.14`、PE `MajorSubsystemVersion=6 / MinorSubsystemVersion=1`，任一不满足即失败；
  - 失败时清理临时目录并返回非零。
- Makefile：
  - 新增 legacy 版本变量：`WINDOWS_EXPORTER_LEGACY_VERSION=0.24.0`、`OTELCOL_LEGACY_VERSION=0.94.0`、`MYSQLD_EXPORTER_LEGACY_VERSION=0.15.1`、`POSTGRES_EXPORTER_LEGACY_VERSION=0.15.0`、`REDIS_EXPORTER_LEGACY_VERSION=1.66.0`；
  - 新增目标 `build-edge-windows-legacy-plugins`；`build-edge-version-attachments`、`build-edge-windows-bundles` 依赖它；modern 的 `fetch-edge-plugins-windows` 不变。
- 发布附件命名：legacy 插件新增 `nexus-hilbert-edge-legacy-windows-amd64-<VERSION>-<plugin>.exe`（及 `.sha256`），与 legacy supervisor/worker 命名一致；更新 `EDGE_VERSION_ATTACHMENT_NAMES`、`dist/build-edge-attachments.sh`（legacy target 从 `bin/legacy-windows-amd64/` 取插件并产出附件，不再复用 modern 插件）、发布校验脚本及其测试。
- 整包升级 bundle：`dist/build-edge-bundle-windows.sh` 在 `legacy-windows-amd64` 变体下同时从 `bin/legacy-windows-amd64/` 取 supervisor/worker 和五个插件；modern 不变。
- Manager 静态分发：`deploy/install/edge/fetch-edge-assets.sh` 下载 modern 与 legacy 插件附件，分别落盘为 `<plugin>-windows-amd64.exe` 与 `<plugin>-legacy-windows-amd64.exe` 后再生成 manifest；`scripts/stage-k8s-edge-windows.sh` 同步构建并落盘 legacy 插件；相关 shell 测试全部更新。
- 插件版本固定表与差异说明写入 `docs/design/edge-build-and-distribution.md`、`docs/guides/edge-build-and-packaging.md`。

### 4.4 Legacy profile（profile 参数 + 构建标签 + 配置兼容）

- Legacy/现代行为差异做成显式的 plugin profile 值（例如 `plugins.Profile{Legacy bool}`），而不是散落的全局开关：
  - 渲染与校验函数接收 profile（或由各插件持有 profile 字段），现有单测可直接用两种 profile 做表驱动覆盖，在 Linux 上也能验证 legacy Windows 的渲染结果；
  - 生产默认 profile 由构建标签决定：新增 `edge_legacy` 构建标签（默认文件 `Legacy=false`，标签文件 `Legacy=true`）；`tools/build-legacy-windows.sh` 编译 supervisor/worker 时加 `-tags edge_legacy`；
  - 同一源码在 Go 1.20（legacy 构建）与 Go 1.25（`go test -tags edge_legacy` 仅做编译/默认值断言）均能编译。CI 主测试在无标签模式下运行，并通过显式 profile 参数同时覆盖 modern 与 legacy 渲染；不在 `-tags edge_legacy` 下跑整套原有 modern 断言测试。
- 日志/跟踪配置适配（legacy profile）：
  - logs 的 OTTL 语句避免 `IsEmpty`（提供旧版可解析的等价条件；对 trace/span id 守卫做最小语义调整并在测试中固定行为）；
  - traces 模板在 legacy profile 下去掉 `tls.curve_preferences` 等旧版不支持的字段；
  - logs 的 `otlphttp`/`elasticsearch` 导出器按 v0.94 schema 渲染（`sending_queue`/`retry_on_failure`/`retry`、`mapping` 等字段映射到旧版等价配置；丢弃仅在现代 collector 存在的字段）；
  - 校验：CI 构建 v0.94.0 legacy collector 的 Linux 二进制，对 legacy profile 渲染出的 logs/traces 配置运行 `otelcol validate --config=...`，作为配置兼容的回归门禁。
- Windows 日志平台约束（modern 与 legacy 的 Windows 构建共同修复）：
  - journald receiver 为 Linux-only 组件，Windows 上渲染 logs 配置时一律不生成 journald receiver；这是对现有 Windows 无效配置的修正，非 Windows 的 modern 行为不变；
  - Windows 上不再使用 Linux 的 `/var/log/syslog`、`/var/log/messages` 默认文件源；logs 插件必须由 spec 显式提供文件源，否则返回清晰的“Windows 需要至少一个日志文件源”校验错误；`enable_journald` 在 Windows 上被忽略/视为 false（若显式 true 且无文件源，同样落入上述错误）。legacy profile 在 Linux 测试中按 Windows 语义处理。
- hostmetrics：核对并适配 windows_exporter v0.24.0 的参数（`--collectors.enabled`、`--collector.textfile.directories` 已确认存在）；若参数/默认行为差异，在 profile 中调整 `windowsExporterArgs` 并补测试。
- databasemetrics：按 legacy 固定版本实际 `--help`/源码导出 flag 集合收敛 legacy 白名单；modern 白名单不变；未知 flag 在 `Configure` 阶段返回清晰错误。CI 用 Go 1.20 构建三个 exporter 的 host 二进制并导出 flag 集合，与 profile 白名单做交叉断言（防止白名单包含旧版不认识的 flag）。
- 插件二进制查找与安装名不变，edge 运行时不感知具体插件版本。

### 4.5 Legacy 运行时兼容

- 审计 edge 闭包对 `golang.org/x/sys/windows`/Windows API 的调用，确认无 Windows 8/10 专属依赖；Go 1.20 运行时支持 NT 6.1+（Go 1.20 支持 Windows 7 / Server 2008 R2 / 2012 / 2012 R2）。
- Legacy 插件均为 Go 1.20.14 构建，PE 6.01；旧版 exporter 运行时不再调用 Go 1.21+ 的 Win10 API。
- 2008 R2 前置条件（TLS 1.2、KB3033929/KB4474419、PowerShell 2.0）沿用现有文档；为 2012/2012 R2 补充对应说明（PowerShell 3.0、SHA-2/TLS 1.2 默认可用情况以实测为准）。

### 4.6 文档

更新：
- `docs/install/windows.md`：支持矩阵加入 2012 / 2012 R2，明确 2008 非 R2/x86 不支持；前置条件分 2008 R2 与 2012/R2 段落；
- `docs/design/windows-edge-installation.md`：矩阵、决策与 legacy profile 说明；
- `docs/design/edge-build-and-distribution.md`：编译矩阵、插件版本表、legacy 插件附件、E-01/E-07/E-08 状态（真实 VM 未测前不得写成已验收）；
- `docs/guides/edge-build-and-packaging.md`：legacy 插件构建与落盘；
- `docs/test/windows-edge-acceptance.md`：测试矩阵加入 2012 / 2012 R2，更新 2008 非 R2 说明与插件检查项。

### 4.7 测试与验收

- Go 单元测试：
  - 安装器 `autoVariantID` 边界与显式 variant、错误文案；Manager `bundleArchForDevice` 同一版本矩阵；
  - 显式 profile 表驱动测试同时覆盖 modern 与 legacy：logs/traces render（含 Windows journald 抑制与无文件源报错）、hostmetrics args、databasemetrics flag 白名单；
  - 现有 modern 测试全部通过（无标签构建）；另在 CI 编译并运行 `-tags edge_legacy` 的默认 profile 断言测试。
- Shell/集成测试：
  - manifest、window attachments、bundle、staging、fetch assets 相关脚本测试更新；
  - `scripts/test-legacy-build.sh` 扩展为同时构建 supervisor/worker 与五个 legacy 插件，并断言 Go 1.20.14 + PE 6.01；
  - CI（`.github/workflows/ci-windows-legacy.yml`）增加 legacy 插件构建、PE 校验、otelcol legacy validate、exporter flag 交叉断言、安装器 Go 1.20 测试。
- 真实 VM 验收（发布前必须）：Windows Server 2008 R2 SP1 x64、2012 x64、2012 R2 x64 各跑安装、注册上线、主机指标、日志/trace、DB 指标、升级/卸载；**当前环境只有 Server 2016 VM，无法完成 6.x 实机验收，文档必须保持 PENDING，不得宣称已验收**。
- modern 回归：现有 Go 测试、modern 安装/VM（Server 2016）基本路径不回退。

### 4.8 风险与回滚

- **EOL 系统与旧插件 CVE**：2008 R2/2012/R2 均已 EOL，legacy 插件停在 2023–2024 年版本；沿用隔离网络部署建议，并在文档标注风险与插件版本。选择源码自建 + Go 1.20.14 减少使用更旧工具链构建的暴露。
- **配置 schema 漂移**：旧版 collector 字段差异由 legacy profile + `validate` 门禁覆盖；若某字段无法等价映射则明确报错而不是静默丢弃。
- **构建时间/供应链**：OCB 最小发行版固定组件版本与 checksum，CI 缓存模块；若 OCB 最小发行版无法在 Go 1.20 下编译某组件，降级为上游 otelcol-contrib v0.82.0 预编译包（需 CI 校验 `go version -m` 为 go1.20.x 且 PE 6.01）并在文档记录。
- **回滚**：改动集中在 feature 分支/新 Release；modern 变体与插件保持独立，可单独回退 legacy 插件附件与 manifest 变体条目。manifest schema 不变（1）。
