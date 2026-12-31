# Windows Legacy OS Support Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 Nexus Hilbert Edge 的 legacy 线覆盖 Windows Server 2008 R2 SP1、2012、2012 R2（amd64），并让 legacy 主机具备与 modern Windows 相同的插件集合（hostmetrics、logs、traces、databasemetrics 及进程内 metrics/custommetrics）。

**Architecture:** 复用现有 Go 1.20.14 隔离构建（`tools/build-legacy-windows.sh`）与 manifest/variant 机制；legacy 专用插件由仓库内固定源码版本的 Go 1.20 构建（含 OCB v0.94.0 最小 otelcol 发行版）；插件配置差异通过显式 `plugins.Profile` 参数与 `edge_legacy` 构建标签隔离；安装器与 Manager 的 NT 版本判定同步扩展。

**Tech Stack:** Go 1.20.14 / 1.25、Bash、OpenTelemetry Collector Builder v0.94.0、Prometheus exporters、Windows PE。

**Spec:** `docs/superpowers/specs/2026-12-31-windows-legacy-os-support-design.md`

## Global Constraints

- Legacy 二进制（edge supervisor/worker 与所有 legacy 插件）必须由真实 `GOTOOLCHAIN=go1.20.14` 构建，PE 子系统 6.01（Major 6 / Minor 1）。
- OS 判定：modern `Major >= 10 && Build >= 14393`；legacy 接受 `6.1 build >= 7601`、`6.2 build >= 9200`、`6.3 build >= 9600`；`6.0` 与低于阈值的版本拒绝。
- Legacy 插件固定源码版本：`windows_exporter v0.24.0`、`otelcol-contrib v0.94.0`（OCB 最小发行版）、`mysqld_exporter v0.15.1`、`postgres_exporter v0.15.0`、`redis_exporter v1.66.0`。
- Modern 插件版本不变：`windows_exporter 0.29.2`、`otelcol 0.157.0`、`mysqld_exporter 0.19.0`、`postgres_exporter 0.19.1`、`redis_exporter 1.86.0`。
- Non-Windows modern 行为不变；Windows 上（modern 与 legacy）logs 不渲染 journald，必须显式提供文件源。
- Legacy 插件附件命名：`nexus-hilbert-edge-legacy-windows-amd64-<VERSION>-<plugin>.exe`；staging 文件名：`<plugin>-legacy-windows-amd64.exe`；`install_as` 仍为 `<plugin>.exe`。
- 不要提交工作区中用户已有的无关未提交改动；所有 commit 只 `git add` 本任务涉及文件；commit 标题使用 Conventional Commits 英文。

## Review Focus

1. **Windows 默认 logs spec 没有文件源**：应返回清晰的“需要至少一个日志文件源”校验错误，而不是生成空 receivers、渲染 journald 或回退到 `/var/log/syslog`。由 Task 2 的失败用例覆盖。
2. **旧版 v0.94 collector 拒绝未知配置字段**：`flatten_data`、`tls.curve_preferences`、`create_directory`/`recreate`/`max_size`、`sizer`/`block_on_overflow`、`retry.max_retries`/`retry_on_status`、`mapping.allowed_modes` 等必须只出现在 modern 输出中。由 Task 2/3 的结构断言与 Task 5/6 的 legacy validate 门禁覆盖。
3. **Go 1.21+ 静默混入 legacy 产物**：任何 legacy 产物如果由现代工具链构建，会在 6.1–6.3 无法加载；构建脚本与 CI 必须对每个产物断言 `go1.20.14` + PE 6.01。由 Task 5/6 覆盖。
4. **manifest/附件不一致**：legacy variant 仍列出 modern 插件文件名、或 release/staging 缺少 legacy 插件附件，会导致安装器下载/校验失败。由 Task 7 的 shell 测试覆盖。
5. **两端版本判定漂移**：安装器接受 2012/2012 R2 但 Manager 的 `bundleArchForDevice` 拒绝（或反之），或 6.0 被误接受。由 Task 1 的同一版本矩阵测试覆盖。

---

### Task 1: 版本判定矩阵（安装器 + Manager）

**Files:**
- Modify: `tools/windows-installer/manifest.go`（`autoVariantID` 约 221-235 行）
- Test: `tools/windows-installer/manifest_test.go`
- Modify: `internal/manager/server/edge/http.go`（`bundleArchForDevice` 约 765-805 行）
- Test: `internal/manager/server/edge/package_arch_test.go`
- Modify: `internal/manager/server/edge/bundle.go:174-176`（注释）

**Interfaces:**
- Consumes: `OSVersion{Major, Minor, Build uint32}`（installer）、`parseOSBuild(raw string)`（Manager，已存在）。
- Produces: `autoVariantID(version OSVersion) (string, error)`、`bundleArchForDevice(device *devicemodel.Device) (string, error)` 的新版本矩阵。

- [ ] **Step 1: 写安装器失败测试**

在 `tools/windows-installer/manifest_test.go` 的版本选择测试表中加入以下用例（沿用现有表结构与 `SelectVariant`/`autoVariantID` 调用方式）：

```go
{name: "2008 r2 sp1", version: OSVersion{Major: 6, Minor: 1, Build: 7601}, want: "legacy-windows-amd64"},
{name: "2008 r2 without sp1", version: OSVersion{Major: 6, Minor: 1, Build: 7600}, wantErr: true},
{name: "2012", version: OSVersion{Major: 6, Minor: 2, Build: 9200}, want: "legacy-windows-amd64"},
{name: "2012 pre-rtm", version: OSVersion{Major: 6, Minor: 2, Build: 9199}, wantErr: true},
{name: "2012 r2", version: OSVersion{Major: 6, Minor: 3, Build: 9600}, want: "legacy-windows-amd64"},
{name: "2012 r2 pre-rtm", version: OSVersion{Major: 6, Minor: 3, Build: 9599}, wantErr: true},
{name: "2008 non-r2", version: OSVersion{Major: 6, Minor: 0, Build: 6002}, wantErr: true},
{name: "windows 10 1507", version: OSVersion{Major: 10, Minor: 0, Build: 10240}, wantErr: true},
{name: "server 2016", version: OSVersion{Major: 10, Minor: 0, Build: 14393}, want: "windows-amd64"},
```

错误用例额外断言 `strings.Contains(err.Error(), "6.1.7601")`、`"6.2.9200"`、`"6.3.9600"` 且包含“2008 non-R2/unsupported”说明（按实际文案断言关键子串）。

- [ ] **Step 2: 运行测试确认失败**

Run: `cd tools/windows-installer && GOTOOLCHAIN=go1.20.14 go test -run TestSelectVariant -v ./...`
Expected: 6.2/6.3 用例 FAIL（返回 unsupported）。

- [ ] **Step 3: 实现安装器版本矩阵**

`autoVariantID` 改为：

```go
switch {
case version.Major >= 10 && version.Build >= 14393:
    return variantWindowsAMD64, nil
case version.Major == 6 && version.Minor == 1 && version.Build >= 7601,
    version.Major == 6 && version.Minor == 2 && version.Build >= 9200,
    version.Major == 6 && version.Minor == 3 && version.Build >= 9600:
    return variantLegacyWindowsAMD64, nil
}
```

错误文案列出 `10.0.14393`（modern）与 `6.1.7601 / 6.2.9200 / 6.3.9600`（legacy），并明确 `Windows Server 2008 (non-R2, 6.0) is not supported`。

- [ ] **Step 4: 运行安装器测试通过**

Run: `cd tools/windows-installer && GOTOOLCHAIN=go1.20.14 go test ./...`
Expected: PASS。

- [ ] **Step 5: 写 Manager 失败测试**

在 `internal/manager/server/edge/package_arch_test.go` 的 `TestBundleArchForDevice` 表加入：

```go
{"windows 2012", "windows", "amd64", "6.2.9200.0", "", "legacy-windows-amd64", false},
{"windows 2012 r2", "windows", "amd64", "6.3.9600.0", "", "legacy-windows-amd64", false},
{"windows 2012 pre-rtm", "windows", "amd64", "6.2.9199.0", "", "", true},
{"windows 2012 r2 pre-rtm", "windows", "amd64", "6.3.9599.0", "", "", true},
{"windows 2008 non-r2", "windows", "amd64", "6.0.6002.0", "", "", true},
{"windows 10 1507", "windows", "amd64", "10.0.10240.0", "", "", true},
```

Run: `go test ./internal/manager/server/edge -run TestBundleArchForDevice -v`
Expected: 2012/2012 R2 用例 FAIL。

- [ ] **Step 6: 修改 Manager 判定与注释**

`bundleArchForDevice` 的 Windows switch 增加：

```go
case major == 6 && minor == 2 && build >= 9200:
    return "legacy-windows-amd64", nil
case major == 6 && minor == 3 && build >= 9600:
    return "legacy-windows-amd64", nil
```

`bundle.go` 注释更新为 `legacy-windows-amd64 for Server 2008 R2 SP1 / Server 2012 / Server 2012 R2`。

- [ ] **Step 7: 运行测试通过并提交**

Run: `go test ./internal/manager/server/edge -run TestBundleArchForDevice -v && cd tools/windows-installer && GOTOOLCHAIN=go1.20.14 go test ./...`
Expected: PASS。

```bash
git add tools/windows-installer/manifest.go tools/windows-installer/manifest_test.go \
  internal/manager/server/edge/http.go internal/manager/server/edge/package_arch_test.go \
  internal/manager/server/edge/bundle.go
git commit -m "feat(windows): accept Server 2012 and 2012 R2 in legacy variant selection"
```

---

### Task 2: Plugin profile 基础 + logs 渲染（Windows journald / legacy OTTL / 旧版 schema）

**Files:**
- Create: `internal/edgeagent/plugins/profile.go`、`profile_default.go`、`profile_legacy.go`
- Test: `internal/edgeagent/plugins/profile_test.go`、`profile_legacy_test.go`
- Modify: `internal/edgeagent/plugins/logs/render.go`、`internal/edgeagent/plugins/logs/plugin.go`
- Test: `internal/edgeagent/plugins/logs/render_profile_test.go`、`internal/edgeagent/plugins/logs/plugin_profile_test.go`

**Interfaces:**
- Produces: `plugins.Profile{Legacy bool; GOOS string}`、`plugins.ActiveProfile() Profile`。
- Produces: `logs.renderWithProfile(cfg plugins.PluginConfig, profile plugins.Profile, workDir string) ([]byte, error)`（`render(cfg)` 调用 `renderWithProfile(cfg, plugins.ActiveProfile(), "")` 或按需传入）。
- Produces: `logs.collectorExtraArgs(profile plugins.Profile) []string`（legacy 返回 `nil`，modern 返回 `[]string{"--feature-gates=transform.flatten.logs"}`）。

- [ ] **Step 1: 写 profile 失败测试与实现**

创建测试：

```go
// profile_test.go (无标签)
func TestActiveProfileDefaultIsModern(t *testing.T) {
    p := plugins.ActiveProfile()
    if p.Legacy { t.Fatal("default build must select modern plugin profile") }
    if p.GOOS == "" { t.Fatal("GOOS must be populated") }
}
```

`profile_legacy_test.go`：

```go
//go:build edge_legacy
package plugins_test
func TestActiveProfileLegacyTag(t *testing.T) {
    if !plugins.ActiveProfile().Legacy { t.Fatal("edge_legacy build must select legacy profile") }
}
```

创建 `profile_default.go`（`//go:build !edge_legacy`：`const activeLegacyProfile = false`）、`profile_legacy.go`（`//go:build edge_legacy`：`const activeLegacyProfile = true`）、`profile.go`：

```go
package plugins
import "runtime"
type Profile struct {
    Legacy bool
    GOOS   string
}
func ActiveProfile() Profile {
    return Profile{Legacy: activeLegacyProfile, GOOS: runtime.GOOS}
}
```

Run: `go test ./internal/edgeagent/plugins -run TestActiveProfile`
然后 Run: `go test -tags edge_legacy ./internal/edgeagent/plugins -run TestActiveProfile`
Expected: 均 PASS。

- [ ] **Step 2: 写 logs Windows/legacy 失败测试**

新增 `logs/render_profile_test.go`，表驱动调用 `renderWithProfile`：

```go
// 现代 Windows：默认不渲染 journald；有文件源时成功
// Profile{GOOS: "windows"} + spec{"file_paths": []interface{}{"C:\\logs\\app.log"}}
// 断言 receivers 无 "journald/system"，有 filelog/*。
// 现代 Windows 无文件源：spec{} -> error 包含 "at least one log file source" 且包含 "Windows"。
// Legacy Windows：Profile{Legacy: true, GOOS: "windows"} 同上；
//   断言 processors["transform/guard"] 不含 "flatten_data"；
//   断言 log_statements 中无 "IsEmpty("；
//   断言 cache trace_id 语句出现在 attributes trace_id 语句之前；
//   断言 extensions["file_storage/logs"] 不含 create_directory/recreate/max_size；
//   断言 compaction 不含 cleanup_on_start；
//   断言 otlphttp exporter 的 sending_queue 不含 sizer/block_on_overflow；
//   断言使用 ES backend 时 mapping 只有 mode（无 allowed_modes）、retry 含 max_requests 且无 max_retries/retry_on_status、flush 含 bytes/interval、无 compression。
```

测试需准备临时 ES key 文件（`t.TempDir()` 写入，0600）以及 `workDir: t.TempDir()`；断言 legacy 配置中 `file_storage/logs` 的 `directory` 与 `compaction.directory` 为绝对路径（位于传入 workDir 下），且这两个目录在 render 后被创建（`os.Stat` 为目录）。

同时新增 opt-in 校验测试 `TestLegacyRenderedConfigsAcceptedByCollector`：读取 `TEST_LEGACY_OTELCOL_BINARY`（空则 `t.Skip`），用 legacy Windows profile + 临时 workDir 渲染 builtin-loki 与 external-elasticsearch 两种配置并执行 `<binary> validate --config=<file>`，期望退出码 0。

Run: `go test ./internal/edgeagent/plugins/logs -run TestRenderProfile`
Expected: FAIL（函数不存在）。

- [ ] **Step 3: 实现 logs profile 渲染与 args**

修改 `render.go`：
- 增加 `renderWithProfile(cfg plugins.PluginConfig, profile plugins.Profile, workDir string) ([]byte, error)`；`render(cfg)` 保留为 `renderWithProfile(cfg, plugins.ActiveProfile(), "")` 以兼容既有测试与 `ConfigRender`。
- `windows := profile.GOOS == "windows"`；`enableJournald := !windows && boolSpecDefault(spec, "enable_journald", true)`；当 `windows` 且 `len(sources)==0`（且不是 kubernetes 模式）时返回 `errors.New("logs plugin: at least one log file source is required on Windows")`，不再回退 `/var/log/syslog`、`/var/log/messages`。
- `guardStatements` 在 `profile.Legacy` 时：trace/span 语句去掉 `and IsEmpty(log.trace_id)` / `and IsEmpty(log.span_id)`，并把 cache 来源的 `set(log.trace_id, ...)`/`set(log.span_id, ...)` 排在 attributes 来源之前（保持 attribute 优先级）；`transform/guard` 配置在 legacy 时不含 `flatten_data`。
- `file_storage`：legacy 时省略 `create_directory`、`recreate`、`max_size` 与 compaction 的 `cleanup_on_start`；目录与 compaction.directory 使用 `filepath.Join(workDir, "storage")` / `filepath.Join(workDir, "storage", "compaction")` 绝对路径，并在 `renderWithProfile` 中 `os.MkdirAll` 创建 `storage/compaction`（workDir 为空时回退为 `"storage"` 相对路径，但插件运行路径总是传入 workDir）。
- `otlphttp/builtin_loki` 的 `sending_queue`：legacy 只保留 `enabled/storage/num_consumers/queue_size`；modern 保持原样（含 `sizer`、`block_on_overflow`）。
- Elasticsearch exporter：抽取 `elasticsearchExporterConfig(spec, profile, ...)`；legacy 输出 `mapping: {"mode": "ecs"}`、`retry: {"enabled": true, "max_requests": 10, "initial_interval": "100ms", "max_interval": "30s"}`、`flush: {"bytes": 5000000, "interval": "1s"}`，省略 `compression` 与 `sending_queue.batch`/`sizer`/`block_on_overflow`/`retry_on_status`；`sending_queue` 仅 legacy 字段。modern 输出保持现有字段。
- 新增 `collectorExtraArgs(profile plugins.Profile) []string`；`plugin.go` 的 `New` 读取 `profile := plugins.ActiveProfile()` 并用闭包渲染：`ConfigRender: func(cfg plugins.PluginConfig) ([]byte, error) { return renderWithProfile(cfg, profile, filepath.Join(workDir, Name)) }`，`ConfigValidator`/`Args` 使用 `collectorExtraArgs(profile)`。

- [ ] **Step 4: 添加 plugin profile 测试并运行**

`plugin_profile_test.go` 断言 `collectorExtraArgs(plugins.Profile{})` 含 `--feature-gates=transform.flatten.logs`，`collectorExtraArgs(plugins.Profile{Legacy: true})` 为空。
Run: `go test ./internal/edgeagent/plugins/logs -v`
Expected: 新旧测试全部 PASS（既有 modern Linux 测试不受影响）。

- [ ] **Step 5: 提交**

```bash
git add internal/edgeagent/plugins/profile.go internal/edgeagent/plugins/profile_default.go \
  internal/edgeagent/plugins/profile_legacy.go internal/edgeagent/plugins/profile_test.go \
  internal/edgeagent/plugins/profile_legacy_test.go internal/edgeagent/plugins/logs/render.go \
  internal/edgeagent/plugins/logs/plugin.go internal/edgeagent/plugins/logs/render_profile_test.go \
  internal/edgeagent/plugins/logs/plugin_profile_test.go
git commit -m "feat(edge): add plugin profile and Windows/legacy logs rendering"
```

---

### Task 3: Traces legacy profile 渲染与 legacy collector 校验测试

**Files:**
- Modify: `internal/edgeagent/plugins/traces/render.go`、`internal/edgeagent/plugins/traces/plugin.go`
- Test: `internal/edgeagent/plugins/traces/render_profile_test.go`

**Interfaces:**
- Consumes: `plugins.Profile`、`plugins.ActiveProfile()`（Task 2）。
- Produces: `traces.renderWithProfile(cfg plugins.PluginConfig, profile plugins.Profile) ([]byte, error)`；`render(cfg)` 委托 `ActiveProfile()`。

- [ ] **Step 1: 写失败测试**

新增 `render_profile_test.go`：
- modern 渲染结果包含 `curve_preferences: [X25519]`；legacy 渲染结果不包含 `curve_preferences`。
- legacy 结果仍包含 `otlphttp/manager`、`logs_endpoint`（enable_logs）、`prometheusremotewrite/manager`（metrics_remote_write_endpoint）与 `health_check`。
- legacy 结果中 `service.telemetry.metrics.readers` 存在（v0.94 支持）。
- 新增 opt-in 校验测试 `TestLegacyRenderedConfigsAcceptedByCollector`：当环境变量 `TEST_LEGACY_OTELCOL_BINARY` 非空时，用 legacy Windows profile 渲染带 enable_logs/enable_metrics/k8sattributes 的配置并执行 `<binary> validate --config=<file>`，期望退出码 0；未设置时 `t.Skip`。

Run: `go test ./internal/edgeagent/plugins/traces -run TestRenderProfile -v`
Expected: FAIL。

- [ ] **Step 2: 实现 traces profile**

`render.go` 增加 `renderWithProfile(cfg, profile)`；模板数据 struct 增加 `Legacy bool`；把 `curve_preferences` 行包在 `{{- if not .Legacy }}` 中。检查模板中其余字段均被 v0.94 支持（prometheusremotewrite `remote_write_queue`/`retry_on_failure`、prometheus `resource_to_telemetry_conversion`、`telemetry.metrics.readers`、transform OTTL `set` 语句、batch/resource/otlphttp 字段）；若 validate 暴露其它 v0.94 不支持的字段，在该字段上加相同的 `if not .Legacy` 分支并在测试中固定。`plugin.go` 的 `ConfigRender: render` 改为按 `plugins.ActiveProfile()` 渲染（或保留 `render` 读取 ActiveProfile）。

- [ ] **Step 3: 运行测试通过并提交**

Run: `go test ./internal/edgeagent/plugins/traces -v`
Expected: PASS（env-gated validate 用例在普通单测中 skip）。

```bash
git add internal/edgeagent/plugins/traces/render.go internal/edgeagent/plugins/traces/plugin.go \
  internal/edgeagent/plugins/traces/render_profile_test.go
git commit -m "feat(edge): render legacy-compatible traces collector config"
```

---

### Task 4: Databasemetrics legacy 白名单 + hostmetrics 核对

**Files:**
- Modify: `internal/edgeagent/plugins/databasemetrics/spec.go`、`internal/edgeagent/plugins/databasemetrics/plugin.go`
- Test: `internal/edgeagent/plugins/databasemetrics/spec_legacy_test.go`
- Test: `internal/edgeagent/plugins/databasemetrics/spec_env_test.go`（env-gated 交叉断言）
- Test: `internal/edgeagent/plugins/hostmetrics/plugin_test.go`（补充 v0.24 参数断言）

**Interfaces:**
- Consumes: `plugins.Profile`（Task 2）。
- Produces: `parseSpecWithProfile(spec map[string]interface{}, profile plugins.Profile) ([]sourceSpec, error)`；`sourceSpec` 增加 `Profile plugins.Profile`（零值为 modern）；`parseSpec(spec)` 委托 `ActiveProfile()`。`Plugin` 保存 `profile plugins.Profile`。

- [ ] **Step 1: 写 legacy 白名单失败测试**

`spec_legacy_test.go` 断言（legacy profile）：
- mysql：`exporter.exporter_enable_lock_wait_timeout`、`exporter.perf_schema_eventsstatements_exclude_schemas`、collector `info_schema.rocksdb_perf_context` 被拒绝；`exporter_log_slow_filter`、collector `perf_schema.eventsstatements` 被接受。
- postgres：`exporter.collector_buffercache_summary`、`collector_roles`、`collector_stat_checkpointer`、`collector_stat_progress_vacuum`、`collector_stat_statements_include_query`、`collection_timeout`、`stat_statements_limit`、`stat_statements_query_length`、`stat_statements_exclude_databases`、`stat_statements_exclude_users` 被拒绝；`exporter.collector_locks`、`metric_prefix` 被接受。
- redis：`exporter.append_instance_role_label`、`cluster_discover_hostnames`、`include_go_runtime_metrics`、`include_metrics_for_empty_databases`、`include_rdb_file_size_metric`、`include_search_indexes_metrics`、`include_sentinel_peer_info`、`lua_script_read_only`、`skip_checkkeys_for_role_master`、`check_search_indexes`、`log_level` 被拒绝；`exporter.include_modules_metrics`、`export_client_port`、`timeout_offset` 等接受；`command()` 生成的 Redis TLS 参数仍包含 `-skip-tls-verification` 等 legacy 支持的参数。
- modern profile 对上述所有 key 仍接受（防回归）。

Run: `go test ./internal/edgeagent/plugins/databasemetrics -run TestParseSpecLegacy -v`
Expected: FAIL。

- [ ] **Step 2: 实现 legacy 白名单与 profile 传递**

在 `spec.go`：
- 新增 legacy 白名单变量（modern 变量保持不变）：
  - `mysqlLegacyBoolExporterFlags` = clone `mysqlBoolExporterFlags` 去掉 `exporter_enable_lock_wait_timeout`；`mysqlLegacyRepeatListExporterFlags` 去掉 `perf_schema_eventsstatements_exclude_schemas`；`mysqlLegacyCollectorFlags` 去掉 `info_schema.rocksdb_perf_context`。
  - `postgresLegacy*` 去掉 Step 1 列出的 keys。
  - `redisLegacy*` 去掉 Step 1 列出的 keys。
- `allowedExporterFields(dbType, profile)`、`databaseCollectorFlags(dbType, profile)` 按 `profile.Legacy` 返回对应 map；`exporterFrom`、`parseSpecWithProfile` 贯穿 profile；`sourceSpec.command` 使用 `s.Profile` 选择 map 渲染 args。
- `Plugin.New` 设置 `profile: plugins.ActiveProfile()`；`Configure`、`run` 调用 `parseSpecWithProfile(cfg.Spec, p.profile)`。

- [ ] **Step 3: 添加 env-gated 标志交叉断言**

`spec_env_test.go`：读取环境变量 `TEST_LEGACY_EXPORTER_FLAGS_DIR`，若为空则 skip；读取其中 `mysql.txt`、`postgres.txt`、`redis.txt`（每行一个 `--flag` 名，去掉 `--`、`--no-` 前缀/方括号形式），断言 legacy 白名单中每个 flag 值都出现在对应文件中。CI 脚本（Task 6）用 Go 1.20.14 构建三个 Linux exporter 的 `--help` 输出生成该目录。

- [ ] **Step 4: hostmetrics 核对测试**

在 `hostmetrics/plugin_test.go` 增加用例断言 legacy Windows 参数与 modern 相同（`--web.listen-address=...`、`--collectors.enabled=...`、`--collector.textfile.directories=...`），且全部是 windows_exporter v0.24.0 `--help` 支持的 flag；不修改 `hostmetrics/plugin.go`（v0.24 已支持这些 flag）。

- [ ] **Step 5: 运行测试并提交**

Run: `go test ./internal/edgeagent/plugins/databasemetrics ./internal/edgeagent/plugins/hostmetrics -v`
Expected: PASS。

```bash
git add internal/edgeagent/plugins/databasemetrics/spec.go internal/edgeagent/plugins/databasemetrics/plugin.go \
  internal/edgeagent/plugins/databasemetrics/spec_legacy_test.go \
  internal/edgeagent/plugins/databasemetrics/spec_env_test.go \
  internal/edgeagent/plugins/hostmetrics/plugin_test.go
git commit -m "feat(edge): add legacy plugin profile to databasemetrics and hostmetrics coverage"
```

---

### Task 5: Legacy 插件构建工具（OCB 最小 otelcol + exporters）与 Makefile 固定版本

**Files:**
- Create: `tools/lexcol/builder-config.yaml`（或放在 `tools/legacy-otelcol/`）
- Create: `tools/build-legacy-otelcol.sh`
- Create: `tools/build-legacy-windows-plugins.sh`
- Modify: `Makefile`（version variables、`build-edge-windows-legacy-plugins`、`build-edge-version-attachments`、`build-edge-windows-bundles`）
- Test: `scripts/test-legacy-plugin-build.sh`（可合并进 `scripts/test-legacy-build.sh`，见 Task 6）

**Interfaces:**
- `tools/build-legacy-otelcol.sh <os-arch> <out-file>`：`linux-amd64` 或 `windows-amd64`；使用 Go 1.20.14 与 OCB v0.94.0 构建最小发行版。
- `tools/build-legacy-windows-plugins.sh <out-dir>`：在 `<out-dir>` 产出 `windows_exporter.exe`、`otelcol-contrib.exe`、`mysqld_exporter.exe`、`postgres_exporter.exe`、`redis_exporter.exe`。

- [ ] **Step 1: 创建 OCB builder config 与脚本**

`builder-config.yaml`：

```yaml
dist:
  name: nexus-hilbert-otelcol-legacy
  module: github.com/abelit/nexus-hilbert/tools/legacy-otelcol
  output_path: ./dist
  otelcol_version: 0.94.0
extensions:
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/extension/storage/filestorage v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/extension/healthcheckextension v0.94.0
receivers:
  - gomod: go.opentelemetry.io/collector/receiver/otlpreceiver v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/receiver/filelogreceiver v0.94.0
processors:
  - gomod: go.opentelemetry.io/collector/processor/batchprocessor v0.94.0
  - gomod: go.opentelemetry.io/collector/processor/resourceprocessor v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/processor/transformprocessor v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/processor/k8sattributesprocessor v0.94.0
exporters:
  - gomod: go.opentelemetry.io/collector/exporter/otlphttpexporter v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/exporter/elasticsearchexporter v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/exporter/prometheusremotewriteexporter v0.94.0
  - gomod: github.com/open-telemetry/opentelemetry-collector-contrib/exporter/prometheusexporter v0.94.0
```

若 `k8sattributesprocessor` 无法在 Windows 编译，降级为移除该组件并在 `logs/traces` legacy profile 中拒绝 `enable_k8sattributes`/`mode=kubernetes`（返回清晰错误），并在设计文档/代码注释记录。

`tools/build-legacy-otelcol.sh`：
- 参数校验 `<linux-amd64|windows-amd64> <out-file>`；
- 临时目录内 `go install go.opentelemetry.io/collector/cmd/builder@v0.94.0`（`GOTOOLCHAIN=go1.20.14`）；
- 复制 builder-config.yaml，按目标设置 `GOOS/GOARCH`（linux→linux/amd64，windows→windows/amd64）、`CGO_ENABLED=0`，运行 builder；
- 将 `dist/nexus-hilbert-otelcol-legacy` 或 `.exe` 安装到 `<out-file>`；失败非零退出；清理临时目录。

- [ ] **Step 2: 创建 legacy plugins 构建脚本**

`tools/build-legacy-windows-plugins.sh <out-dir>`：
- 固定版本变量：`WINDOWS_EXPORTER_VERSION=v0.24.0`、`OTELCOL_VERSION=v0.94.0`、`MYSQLD_EXPORTER_VERSION=v0.15.1`、`POSTGRES_EXPORTER_VERSION=v0.15.0`、`REDIS_EXPORTER_VERSION=v1.66.0`；
- 每个 exporter 用独立临时 module：`GOTOOLCHAIN=go1.20.14 go mod init probe && go get <module>@<version> && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o <out-dir>/<name>.exe <package>`：
  - windows_exporter: `github.com/prometheus-community/windows_exporter@v0.24.0`，package 根，输出 `windows_exporter.exe`；
  - mysqld: `github.com/prometheus/mysqld_exporter@v0.15.1`，根 package，`mysqld_exporter.exe`；
  - postgres: `github.com/prometheus-community/postgres_exporter/cmd/postgres_exporter@v0.15.0`，`postgres_exporter.exe`；
  - redis: `github.com/oliver006/redis_exporter@v1.66.0`，根 package，`redis_exporter.exe`；
- otelcol：调用 `bash tools/build-legacy-otelcol.sh windows-amd64 <out-dir>/otelcol-contrib.exe`；
- 产物自检：每个文件非空、`GOTOOLCHAIN=go1.20.14 go version -m` 首行含 `go1.20.14`、PE 头 `MajorSubsystemVersion=6` 且 `MinorSubsystemVersion=1`（用 `objdump -p` 或 `python3` 解析 PE；二选一实现并在脚本内注释）；失败清理并返回非零。

- [ ] **Step 3: Makefile 接线**

- 在 `OTELCOL_VERSION`/`WINDOWS_EXPORTER_VERSION` 附近添加：
  ```make
  WINDOWS_EXPORTER_LEGACY_VERSION ?= 0.24.0
  OTELCOL_LEGACY_VERSION ?= 0.94.0
  MYSQLD_EXPORTER_LEGACY_VERSION ?= 0.15.1
  POSTGRES_EXPORTER_LEGACY_VERSION ?= 0.15.0
  REDIS_EXPORTER_LEGACY_VERSION ?= 1.66.0
  ```
- 新增目标：
  ```make
  .PHONY: build-edge-windows-legacy-plugins
  build-edge-windows-legacy-plugins: ## [release] 构建 legacy Windows 插件（Go 1.20）
  	bash tools/build-legacy-windows-plugins.sh $(BIN_DIR)/legacy-windows-amd64
  ```
- `build-edge-windows-bundles` 依赖 `build-edge-windows-legacy-plugins`；`build-edge-version-attachments` 依赖 `build-edge-windows-legacy-plugins`（并把 `WINDOWS_LEGACY_PAYLOAD_SUFFIXES` 改为包含五个插件，见 Task 7）。

- [ ] **Step 4: 本地冒烟验证**

Run: `bash tools/build-legacy-windows-plugins.sh /tmp/legacy-plugins-smoke`
Expected: 五个 `.exe` 均存在且自检通过；`GOTOOLCHAIN=go1.20.14 go version -m /tmp/legacy-plugins-smoke/otelcol-contrib.exe | head -1` 含 `go1.20.14`。

- [ ] **Step 5: 提交**

```bash
git add tools/legacy-otelcol/builder-config.yaml tools/build-legacy-otelcol.sh \
  tools/build-legacy-windows-plugins.sh Makefile
git commit -m "build(edge): add Go 1.20 legacy Windows plugin build pipeline"
```

---

### Task 6: Legacy edge 构建标签、验证脚本与 CI

**Files:**
- Modify: `tools/build-legacy-windows.sh`（go build 加 `-tags edge_legacy`；支持 `-ldflags` 不变）
- Modify: `scripts/test-legacy-build.sh`
- Create: `scripts/check-legacy-plugin-flags.sh`
- Modify: `.github/workflows/ci-windows-legacy.yml`

**Interfaces:**
- Consumes: Task 5 的 `tools/build-legacy-windows-plugins.sh`、`tools/build-legacy-otelcol.sh`。
- Produces: CI 产物证据：`go1.20.14` + PE 6.01、legacy collector validate、legacy exporter flag 交叉断言。

- [ ] **Step 1: 更新 edge 构建脚本**

`tools/build-legacy-windows.sh` 两条 `go build` 均加 `-tags edge_legacy`（放在 `-trimpath` 旁）；注释说明 legacy profile 选择逻辑。

- [ ] **Step 2: 扩展 `scripts/test-legacy-build.sh`**

- 保留原有 supervisor/worker 构建与 `go version -m` 检查；
- 调用 `bash "$repo_root/tools/build-legacy-windows-plugins.sh" "$out_dir"`；
- 对 7 个产物（2 edge + 5 plugin）断言非空、`go version -m` 首行含 `go1.20.14`、PE 6.01（读取 `objdump -p` 的 `MajorSubsystemVersion`/`MinorSubsystemVersion`，或 python 解析）；
- 增加 legacy profile 编译/默认值测试：`GOTOOLCHAIN=go1.20.14` 不适用测试（主模块 Go 1.25）；改为 `go test -tags edge_legacy ./internal/edgeagent/plugins -run TestActiveProfileLegacyTag`（modern 工具链，仅编译与断言）；
- 增加 legacy collector 配置校验：`bash "$repo_root/tools/build-legacy-otelcol.sh" linux-amd64 "$out_dir/otelcol-legacy-linux"`，然后 `TEST_LEGACY_OTELCOL_BINARY="$out_dir/otelcol-legacy-linux" go test ./internal/edgeagent/plugins/logs ./internal/edgeagent/plugins/traces -run 'Test.*Legacy.*AcceptedByCollector' -v`。

- [ ] **Step 3: 新增 flag 交叉断言脚本**

`scripts/check-legacy-plugin-flags.sh <out-dir>`：
- 用 Go 1.20.14 在临时 module 构建 mysqld/postgres/redis 的 **host(linux amd64)** 二进制（版本同 Task 5）；
- 运行各自 `--help` 解析 flag 名（mysqld/postgres 兼容 `--[no-]flag`；redis 兼容 Go `flag` 单/双横线 `-flag`），写入 `$out-dir/{mysql,postgres,redis}.txt`（每行一个 `--flag` 名，已去 `--` 前缀）；
- `TEST_LEGACY_EXPORTER_FLAGS_DIR="$out-dir" go test ./internal/edgeagent/plugins/databasemetrics -run TestLegacyAllowlistsMatchPinnedExporters -v`。

- [ ] **Step 4: 更新 CI workflow**

`.github/workflows/ci-windows-legacy.yml`：
- 保留 Go 1.25 setup（用于驱动测试）与 legacy build；
- 在 `Build and verify legacy Windows binaries` 之后增加：
  - `bash scripts/check-legacy-plugin-flags.sh "$RUNNER_TEMP/legacy-flags"`
  - 安装器测试：`cd tools/windows-installer && GOTOOLCHAIN=go1.20.14 go test ./...`
- 触发路径增加 `scripts/check-legacy-plugin-flags.sh`、`tools/build-legacy-windows-plugins.sh`、`tools/build-legacy-otelcol.sh`、`tools/legacy-otelcol/**`、`internal/edgeagent/plugins/logs/**`、`traces/**`、`databasemetrics/**`。
- 注意：`scripts/test-legacy-build.sh` 不依赖仓库内 `bin/` 已有插件；所有构建在临时目录完成。

- [ ] **Step 5: Windows API 兼容性审计**

Run:
```bash
grep -rnE "ProcessPrng|WaitOnAddress|WakeByAddress|NtCreateWaitCompletionPacket|SetThreadDescription|GetSystemTimePreciseAsFileTime" \
  internal/edgeagent cmd/nexus-hilbert-edge cmd/nexus-hilbert-edge-supervisor internal/pkg internal/skill tools/windows-installer \
  --include='*.go'
```
Expected: 无命中（若发现命中，改用 6.1–6.3 可用 API 或 Go 1.20 兼容路径并补测试）。同时确认 `internal/edgeagent` 使用的 `x/sys/windows` 调用仅涉及 Vista/7+ API（DPAPI、ACL、SCM、文件路径），并把审计结论写入 `docs/design/windows-edge-installation.md`（Task 8 可补）。

- [ ] **Step 6: 本地运行验证并提交**

Run: `bash scripts/test-legacy-build.sh`（需要网络下载 Go 1.20 和模块；预期 PASS，耗时较长）。
Run: `bash scripts/check-legacy-plugin-flags.sh /tmp/legacy-flags-smoke`（预期 PASS）。

```bash
git add tools/build-legacy-windows.sh scripts/test-legacy-build.sh \
  scripts/check-legacy-plugin-flags.sh .github/workflows/ci-windows-legacy.yml
git commit -m "ci(edge): build and verify Go 1.20 legacy Windows plugins"
```

---

### Task 7: Manifest、附件、bundle、fetch 与 staging 脚本

**Files:**
- Modify: `dist/build-windows-manifest.sh`
- Modify: `dist/build-edge-attachments.sh`
- Modify: `dist/build-edge-bundle-windows.sh`
- Modify: `Makefile`（`WINDOWS_LEGACY_PAYLOAD_SUFFIXES`、`build-edge-version-attachments` 依赖、注释）
- Modify: `deploy/install/edge/fetch-edge-assets.sh`
- Modify: `scripts/stage-k8s-edge-windows.sh`
- Modify: `deploy/install/edge/edge-assets-lib.sh`（Embedded 校验文件列表）
- Tests: `scripts/test-windows-manifest.sh`、`scripts/test-windows-attachments.sh`、`scripts/test-windows-plugin-assets.sh`、`scripts/test-windows-staging-upgrade.sh`、`scripts/test-edge-assets.sh`、`scripts/test-edge-bundle.sh`（如涉及）、`scripts/test-stage-k8s-edge-windows.sh`

**Interfaces:**
- Consumes: legacy 插件产物位于 `bin/legacy-windows-amd64/<plugin>.exe`（Task 5）；附件名 `<plugin>-legacy-windows-amd64.exe`。
- Produces: manifest `legacy-windows-amd64` variant 的 `files` 包含 legacy 插件文件；各分发脚本一致。

- [ ] **Step 1: 写 manifest/attachment 测试更新（先失败）**

- `scripts/test-windows-manifest.sh`：`make_layout` 创建 `<plugin>-legacy-windows-amd64.exe` 占位文件；Python 断言 legacy variant 的 files 列表包含这五个 legacy 插件，且 `install_as` 为规范名 `<plugin>.exe`；modern variant 仍引用 `<plugin>-windows-amd64.exe`。
- `scripts/test-windows-attachments.sh`：fixture 增加 `legacy-windows-amd64/{plugin}.exe`；断言输出包含 `nexus-hilbert-edge-legacy-windows-amd64-vtest-<plugin>.exe` 及其 `.sha256`，内容与 legacy fixture 一致；legacy 缺任一插件时失败。
- `scripts/test-windows-plugin-assets.sh`：断言 Makefile 中存在五个 `*_LEGACY_VERSION` pins 与 `build-edge-windows-legacy-plugins` 目标；fixture 为 legacy 目录准备插件；断言 legacy 附件打包 legacy 插件（不是 modern fixture 内容）。
- `scripts/test-stage-k8s-edge-windows`（如有，实际为 `scripts/test-stage-k8s-edge-windows.sh`）：期望 staging 目录含 `*-legacy-windows-amd64.exe` 插件并传入 manifest。
- `scripts/test-windows-staging-upgrade.sh` / `scripts/test-edge-assets.sh`：检查 `fetch-edge-assets.sh` 下载列表/落盘文件包含 legacy 插件（改用 fixture 中的 `download_verified` 桩或检查脚本内容；按现有测试方式扩展）。

Run: `bash scripts/test-windows-manifest.sh` 等
Expected: FAIL（legacy 插件缺失）。

- [ ] **Step 2: 实现 manifest 与打包脚本**

- `dist/build-windows-manifest.sh`：
  - 文档头注释增加 legacy 插件文件名；
  - `legacy_files` 改为引用 `${plugin}-legacy-windows-amd64.exe:plugins:${plugin}.exe` 五个条目；
  - required-file 校验改用各 variant 的文件列表（一个 helper `required_files_for variant`），确保 legacy 插件文件存在。
- `dist/build-edge-attachments.sh`：
  - `windows-amd64` 分支保持不变（插件从 `$BIN_ROOT/windows-amd64`）；
  - `legacy-windows-amd64` 分支增加五个插件：从 `$BIN_ROOT/legacy-windows-amd64/$plugin.exe` 取文件，输出 `nexus-hilbert-edge-legacy-windows-amd64-$IDENTIFIER-$plugin.exe` 与 `.sha256`，加入 outputs；缺失即失败并报具体文件名；更新注释（legacy 使用 Go 1.20 legacy 插件）。
- `dist/build-edge-bundle-windows.sh`：`PLUGIN_SRC="$ROOT/bin/windows-amd64"` 改为按 `VARIANT` 选择：modern 用 `bin/windows-amd64`，legacy 用 `bin/legacy-windows-amd64`；校验/打包循环使用该目录。
- `Makefile`：`WINDOWS_LEGACY_PAYLOAD_SUFFIXES := supervisor.exe worker.exe $(addsuffix .exe,$(WINDOWS_PLUGIN_PAYLOADS))`；更新顶部注释；`build-edge-version-attachments` 依赖 `build-edge-windows-legacy-plugins`。
- `deploy/install/edge/fetch-edge-assets.sh`：
  - 在 `windows-amd64` 分支的插件循环中，对每个 plugin 额外下载 `nexus-hilbert-edge-legacy-windows-amd64-${VERSION}-${plugin}.exe` 并安装为 `$windows_dir/${plugin}-legacy-windows-amd64.exe`；更新注释；
- `scripts/stage-k8s-edge-windows.sh`：make 目标增加 `build-edge-windows-legacy-plugins`（或 build 目标依赖自动触发）；`required` 增加 `$bin_dir/legacy-windows-amd64/$plugin.exe`；staging 循环安装为 `$windows_dir/$plugin-legacy-windows-amd64.exe`；错误提示更新。
- `deploy/install/edge/edge-assets-lib.sh`：`windows_files` 增加五个 `*-legacy-windows-amd64.exe` 插件文件（embedded staging 校验）。

- [ ] **Step 3: 运行 shell 测试通过**

Run: `for t in scripts/test-windows-manifest.sh scripts/test-windows-attachments.sh scripts/test-windows-plugin-assets.sh scripts/test-windows-staging-upgrade.sh scripts/test-edge-assets.sh scripts/test-edge-bundle.sh scripts/test-stage-k8s-edge-windows.sh; do [ -f "$t" ] && bash "$t" || true; done`
Expected: 所有存在的测试 PASS。

- [ ] **Step 4: 提交**

```bash
git add dist/build-windows-manifest.sh dist/build-edge-attachments.sh \
  dist/build-edge-bundle-windows.sh Makefile deploy/install/edge/fetch-edge-assets.sh \
  scripts/stage-k8s-edge-windows.sh deploy/install/edge/edge-assets-lib.sh \
  scripts/test-windows-manifest.sh scripts/test-windows-attachments.sh \
  scripts/test-windows-plugin-assets.sh scripts/test-windows-staging-upgrade.sh \
  scripts/test-edge-assets.sh scripts/test-edge-bundle.sh scripts/test-stage-k8s-edge-windows.sh
git commit -m "feat(edge): distribute legacy Windows plugin payloads"
```

（如果某个测试文件不存在则从 `git add` 列表移除；不要 `git add` 用户无关改动。）

---

### Task 8: 文档更新

**Files:**
- Modify: `docs/install/windows.md`
- Modify: `docs/design/windows-edge-installation.md`
- Modify: `docs/design/edge-build-and-distribution.md`
- Modify: `docs/guides/edge-build-and-packaging.md`
- Modify: `docs/test/windows-edge-acceptance.md`
- Modify: `deploy/install/README.md`

- [ ] **Step 1: 更新支持矩阵与构建/插件说明**

- `docs/install/windows.md`：支持矩阵 Legacy 行改为 `Server 2008 R2 SP1 / Server 2012 / Server 2012 R2`；不承诺行明确 `Server 2008 非 R2（NT 6.0）`；`--variant auto` 说明改为 `6.1 build >= 7601`、`6.2 build >= 9200`、`6.3 build >= 9600` 使用 `legacy-windows-amd64`；前置条件增加 2012/2012 R2（PowerShell 3.0 兼容现有 PS 2.0 命令；TLS 1.2/SHA-2 按实测补充）；说明 Windows logs 需显式文件源、不使用 journald；legacy 插件版本与 modern 差异（ES mapping 旧版 `ecs` 等）写入注意事项。
- `docs/design/windows-edge-installation.md`：矩阵与 3.1/7.2/7.4 更新；增加 legacy 插件版本表与 profile 说明。
- `docs/design/edge-build-and-distribution.md`：编译矩阵增加 `build-edge-windows-legacy-plugins`；插件版本表分 modern/legacy；附件命名加入 legacy 插件；能力清单 E-01 更新为“已提供 Go 1.20 legacy 插件构建，真实 VM 验收仍待 E-07”，E-07/E-08 保持未完成/部分（不得写已验收）；验证状态明确只有 Server 2016 已验证，6.x 待 VM。
- `docs/guides/edge-build-and-packaging.md`：构建命令、构建矩阵、插件落盘说明与 `fetch-edge-assets` 的 legacy 插件下载。
- `docs/test/windows-edge-acceptance.md`：测试矩阵增加 `Server 2012 x64`、`Server 2012 R2 x64`（legacy，必测），2008 R2 保持必测；移除/更新“不在本轮矩阵内：Windows Server 2008 非 R2”说明为明确不支持；插件检查项覆盖 legacy 插件。
- `deploy/install/README.md`：更新 Windows 制品与插件说明（不再共用插件）。
- 在 `docs/design/edge-build-and-distribution.md` 风险/回滚段落记录：EOL 系统与旧插件 CVE 风险、ES mapping 旧版 `ecs` 限制、回滚方式（modern 与 legacy 插件附件独立，manifest schema 不变）、以及 Windows API 审计结论（Task 6 Step 5）。

- [ ] **Step 2: 检查 diff 并提交**

Run: `git diff --check`
Expected: 无输出。

```bash
git add docs/install/windows.md docs/design/windows-edge-installation.md \
  docs/design/edge-build-and-distribution.md docs/guides/edge-build-and-packaging.md \
  docs/test/windows-edge-acceptance.md deploy/install/README.md
git commit -m "docs(windows): document legacy support for Server 2008 R2 and 2012"
```

---

### Task 9: 最终验证与回归

**Files:** 不改代码；运行检查，修复发现的问题（修复时回到对应任务并补测试）。

- [ ] **Step 1: 运行 Go 受影响包测试（现代 profile）**

Run:
```bash
go test -race ./internal/edgeagent/plugins/... ./internal/manager/server/edge -run 'TestBundleArchForDevice|Test.*'
```
Expected: PASS。

- [ ] **Step 2: 运行带标签编译/默认值测试**

Run: `go test -tags edge_legacy ./internal/edgeagent/plugins -run TestActiveProfileLegacyTag -v`
Expected: PASS。

- [ ] **Step 3: 安装器 Go 1.20 测试**

Run: `cd tools/windows-installer && GOTOOLCHAIN=go1.20.14 go test ./...`
Expected: PASS。

- [ ] **Step 4: Shell/构建验证**

Run:
```bash
bash scripts/test-windows-manifest.sh
bash scripts/test-windows-attachments.sh
bash scripts/test-windows-plugin-assets.sh
bash scripts/test-windows-staging-upgrade.sh
bash scripts/test-edge-assets.sh
bash scripts/test-edge-bundle.sh
bash scripts/test-stage-k8s-edge-windows.sh
bash scripts/test-legacy-build.sh
bash scripts/check-legacy-plugin-flags.sh /tmp/legacy-flags-final
git diff --check
```
Expected: 全部 PASS。若 `test-legacy-build.sh`/`check-legacy-plugin-flags.sh` 因网络或耗时无法在本机跑完，必须如实记录未执行项与原因，不得记为通过。

- [ ] **Step 5: 如实报告未覆盖项**

在最终回复中明确：
- 未在真实 Windows Server 2008 R2 / 2012 / 2012 R2 VM 上执行安装/上线/插件验收（当前环境仅 Server 2016 VM），验收清单保持 PENDING；不得宣称已验收。
- 若 OCB 最小发行版某组件构建失败或 validate 暴露未适配字段，记录实际处理与回退（例如移除组件并拒绝对应 spec，或改用上游预编译包并校验 Go 1.20/PE 6.01）。
- 不要推送或创建 PR，除非用户另行要求。
