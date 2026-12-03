# Nexus Hilbert 品牌与技术标识全量重命名设计

- 日期：2026-11-24
- 状态：待批准（决策已确认，见 §15）
- 方案：C（全量技术重命名 + N-1 兼容窗口）
- 关联：[AGENTS.md](../../../AGENTS.md)、[Fork 维护与上游同步流程](../../guides/fork-sync-workflow.md)、[TRADEMARK.md](../../../TRADEMARK.md)

## 1. 意图与背景

本仓库是 `ongridio/ongrid` 的二次开发 fork，当前分支 `main`，origin 为
`abelit/nexus-hilbert`。目标是把所有对外的产品品牌、构建产物、运行标识和源码命名
统一改为 **Nexus Hilbert**，同时保证已有部署（Linux Edge、Windows Edge、Manager、
CMDB、Compose 与 Helm 安装）可以平滑升级，不丢数据、不出现混版本断链。

这不是一次 find-replace。仓库中 3,483 个受管文件中 2,148 个命中 `ongrid`
（任意大小写，共 17,339 处），其中一部分是**上游出处、AGPL 署名和兼容契约**，
必须保留。方案 C 的含义是：所有可改的标识都改；不可改的只保留在明确的 allowlist
中；所有对外输入在 N-1 窗口内继续接受旧值。

## 2. 目标 / 非目标 / 反目标

### 目标

1. 用户在 UI、文档、通知、Agent 提示词中只看到 `Nexus Hilbert`。
2. 源码、模块路径、二进制、镜像、Chart、安装包、systemd/Windows 服务、默认目录、
   环境变量、指标、协议常量统一使用 Nexus Hilbert 命名。
3. 已安装的 Manager / CMDB / Edge 可以升级到新版本；升级过程中旧配置、旧数据、
   旧 Edge 二进制仍能工作（N-1 兼容窗口）。
4. 保留 AGPLv3 要求的版权声明、上游出处与 `TRADEMARK.md`，不暗示官方身份。
5. 用自动化检查阻止旧品牌回流。

### 非目标

- 不改业务逻辑、API 语义、数据库表结构（表名本身不带品牌前缀）。
- 不重写 CMDB 数据模型、告警规则逻辑或 AI 运行时。
- 不为品牌重命名引入新的迁移框架或第二个配置系统。
- 不在本设计中处理 Logo 之外的视觉改版（配色、排版仍遵循现有
  [前端设计规范](../../design/frontend-design-language.md)）。

### 反目标

- 为了“看起来干净”删除上游署名、LICENSE、CHANGELOG 历史或 `TRADEMARK.md`。
- 直接切断混版本兼容，导致旧 Edge 无法连新 Manager。
- 用全局隐藏/忽略把旧标识留在仓库里而不在 allowlist 中说明。
- 在同一个 PR 里做与品牌无关的重构。

## 3. 约束

1. **上游同步模式改变**：C 采用 `github.com/abelit/nexus-hilbert` 作为 Go module
   path，并重命名 `cmd/` 目录。此后不再按 release 直接 merge `upstream-main`，
   否则每个上游改动的 import 都会冲突。上游修复改为按需 `cherry-pick -x` 并
   用统一映射重写 import。需同步改写
   [fork-sync-workflow.md](../../guides/fork-sync-workflow.md)。
2. **已有部署**：至少存在 Windows Edge（测试 VM）与本地 Linux 运行环境；所有
   运行时标识必须有旧值 fallback。迁移设计按以下基线假设，若现场不同需在评审时
   修正：MySQL 为主、SQLite 可选；需覆盖从 v0.18.2 / v0.20.0 / v0.22.0 的升级；
   迁移脚本具备数据库管理员权限；Windows enrollment/DPAPI 凭据必须保留。
3. **AGPLv3 + 商标**：`LICENSE` 与版权声明保留；`TRADEMARK.md` 原样保留；
   新增 `NOTICE.md` 说明 fork 独立性。
4. **架构边界**：兼容工具放在 `internal/pkg`，不得让 iam/manager/edgeagent
   互相 import；以 [.go-arch-lint.yml](../../../.go-arch-lint.yml) 为准。
5. **发布入口**：所有构建/发布仍走 [Makefile](../../../Makefile)、
   [web/package.json](../../../web/package.json) 与
   [.github/workflows](../../../.github/workflows)。

## 4. 方案回顾与选择

| 方案 | 内容 | 代价 | 结论 |
| --- | --- | --- | --- |
| A | 只改可见品牌，技术标识不动 | 低 | 不满足“彻底去除 ongrid” |
| B | A + 构建/发布标识，module 与运行时契约不动 | 中 | 运维面仍有 ongrid |
| **C** | **B + module、环境变量、目录、协议、指标等全量重命名 + 兼容层** | **高** | **已选** |
| D | C 但不做兼容层，直接破坏式切换 | 低实现成本、高事故风险 | 已有部署不可接受 |

选择 C 的理由：用户明确要求按名称规范区分 `Nexus Hilbert` /
`nexus-hilbert` / `nexus_hilbert` 等形态，属于完整品牌迁移；同时仓库有真实
运行中的部署，必须保留升级路径。因此 C 的“全量重命名”与“N-1 兼容”缺一不可。

## 5. 命名规范（权威映射）

| 场景 | 规范 | 值 |
| --- | --- | --- |
| UI、文档、通知、Agent 提示词品牌名 | 空格分词，首字母大写 | `Nexus Hilbert` |
| 仓库、目录、二进制、镜像、Chart、systemd、K8s、URL、文件名 | kebab-case | `nexus-hilbert` |
| Go module / import path | 小写，可含连字符 | `github.com/abelit/nexus-hilbert` |
| 环境变量 | UPPER_SNAKE | `NEXUS_HILBERT_*` |
| 数据库名、Prometheus 指标/标签、JSON snake 字段 | snake_case | `nexus_hilbert`、`nexus_hilbert_source` |
| Proto package | 点分小写 | `nexus.hilbert.<domain>.v1` |
| React 组件、Go 导出类型 | PascalCase | `NexusHilbertLogo`、`NexusHilbertVersion` |
| Go 非导出变量、TS 变量 | camelCase | `nexusHilbertXxx` |
| Windows 路径 | kebab-case（与 Linux 一致） | `C:\ProgramData\nexus-hilbert` |
| 存储键 / 内部 ID | kebab-case | `nexus-hilbert-locale` |

词形说明：`Hilbert` 是专有名词，任何形态都保持首字母大写（`NexusHilbert`、
`NEXUS_HILBERT`）；不要写成 `Nexushilbert`、`nexus_hilbert_logo` 之外的变体。

## 6. 重命名分类与不重命名清单

### 6.1 必须重命名

- **展示层**：`web/index.html`、i18n 文案、登录/关于/设置页、通知与告警文案、
  `agents/*.md` 系统提示词、AI 工具描述、README 10 个语言版本、`docs/`。
- **模块与源码**：`go.mod`、1,393 个 Go 文件中的 import、`cmd/ongrid*` →
  `cmd/nexus-hilbert*`、`Makefile`、`.go-arch-lint.yml`、`.golangci.yml`。
- **构建发布**：`deploy/Dockerfile.*`、镜像仓库名、Helm Chart、安装包/发布资产名、
  `.github/workflows/release.yml`、安装与升级脚本、systemd/Windows 服务名。
- **运行时标识**：334 个 `ONGRID_*` 环境变量、默认目录/文件、数据库名、
  Compose 服务/容器/卷、K8s 资源名、Prometheus 指标与标签、WebSocket 子协议、
  `ONGRID-TARGET` 前置行、`X-Ongrid-Signature`、CMDB 导入格式、
  前端 localStorage 键、agent 清单扩展键。
- **品牌资产**：`web/public/ongrid-logo.svg`、`OngridLogo` 组件、favicon/appicon；
  使用 `~/Downloads/hilbert-logo/deliverables/Nexus-Hilbert_DuoGlow_LogoKit.zip`
  中的 Duo Glow 母版。

### 6.2 禁止重命名（allowlist）

| 位置 | 原因 |
| --- | --- |
| `LICENSE`、各文件版权头 | AGPLv3 署名义务 |
| `CHANGELOG.md` 已有条目 | 历史事实 |
| `TRADEMARK.md` 全文 | 上游商标政策，仍需遵守 |
| 真实指向上游的链接：`github.com/ongridio/ongrid`、`github.com/ongridio/vault`、上游 release/discussion 链接 | 出处与兼容说明 |
| `api/**/*.proto` 中 `github.com/singchia/ongrid` 的历史出处说明（注释层面） | 上游 provenance；`go_package` 本身改为新 module |
| 兼容常量：旧环境变量名、旧路径、`ongrid.shell.v1`、`ONGRID-TARGET`、`X-Ongrid-Signature`、`ongrid.cmdb.model`、`ongridio/vault`、旧 localStorage 键、`min_ongrid_version`、`metadata.ongrid` | N-1 兼容输入，集中定义并注释 |
| 上游/第三方制品名：`-ongrid.` 后缀的 OBI 版本与 CNB 依赖包（若仍从上游拉取） | 外部制品，无法由本仓库改名 |

所有 allowlist 由 `scripts/check-brand.sh` 维护；新增例外必须在该脚本中写原因。

## 7. 兼容策略（N-1 窗口）

统一原则：**新版本只写新值；读取时新值优先、旧值兜底；新旧同时存在且不同时，
新值生效并记录一次 WARN。** 兼容窗口为一个 minor release，之后在下一个 major
删除旧别名。

### 7.1 环境变量

- 新增 `internal/pkg/envcompat`，提供 `Get/Or/Bool/Int/Int64/Duration/Strings`，
  内部把 suffix 展开为 `NEXUS_HILBERT_<suffix>` 与 `ONGRID_<suffix>`。
- 迁移 145 处 `os.Getenv("ONGRID_…")`、14 处 `EnvOr`、`edgeagent/config` 的
  便捷函数，以及测试中的 380 处 `ONGRID_TEST_*`。
- 弃用日志按 key 只打一次；值本身不回显，避免泄露 secret。
- `.env.example`、systemd `EnvironmentFile`、Compose、Helm values 只写新名；
  旧部署的旧 env 文件继续可读。
- 例外：`ONGRID_EDGE_DEPS_TAG` 若仍指向上游制品，改名后值不变。

### 7.2 默认路径

| 场景 | 新默认 | 旧值（兼容） |
| --- | --- | --- |
| Manager 数据 | `/var/lib/nexus-hilbert` | `/var/lib/ongrid` |
| Manager 扩展/技能 | `/usr/share/nexus-hilbert`、`/var/lib/nexus-hilbert/skills` | `/usr/share/ongrid`、`/var/lib/ongrid/skills` |
| Edge 数据 | `/var/lib/nexus-hilbert-edge` | `/var/lib/ongrid-edge` |
| Edge 配置 | `/etc/nexus-hilbert/nexus-hilbert-edge.env` | `/etc/ongrid-edge/ongrid-edge.env` |
| Windows Edge | `C:\ProgramData\nexus-hilbert` | `C:\ProgramData\ongrid-edge` |

运行时解析规则：新目录存在或可创建时用新目录；仅旧目录存在时用旧目录并 WARN；
不在运行中做破坏性移动。安装/升级脚本负责带备份的目录迁移。

### 7.3 数据库与文件存储

- MySQL 默认库：`nexus_hilbert`；CMDB：`nexus_hilbert_cmdb`。
- 表名不变，因此迁移可逐表 `RENAME TABLE old.t TO new.t`，或 dump/restore。
  新增 `deploy/install/migrate-brand.sh`：备份 → 建新库 → 迁移 → 校验 → 切换。
- SQLite 默认文件：`nexus_hilbert.db`；若新文件不存在且旧 `ongrid.db` 存在，
  启动时使用旧文件并 WARN，安装器负责重命名。
- `DBName` 仍允许环境变量覆盖；旧 `ONGRID_DB_NAME` 走 7.1 fallback。

### 7.4 网络协议与握手

- **WebSocket 子协议**：新 `nexus-hilbert.shell.v1`；Manager 同时接受新旧，
  回显客户端提供的协议，优先新值；Web 客户端使用新值。
- **VNC/RDP 前置行**：新 `NEXUS-HILBERT-TARGET `；Edge 同时接受新旧。
  Manager 默认按 Edge `agent_version` 选择：低于首个新版本时继续发送旧值，
  否则发送新值；提供 `NEXUS_HILBERT_EDGE_PREFACE_POLICY=auto|legacy|new`
  作为运维兜底。
- **Agent 清单**：新增 `min_nexus_hilbert_version` 与 `metadata.nexus_hilbert`，
  解析器同时接受旧 `min_ongrid_version` / `metadata.ongrid`；内置 agents 与
  vault 内容改用新键；旧技能包无需改动。
- **Webhook 签名**：新 `X-Nexus-Hilbert-Signature`；过渡期同时发送旧
  `X-Ongrid-Signature`，验签文档说明两者等价；HMAC 算法不变。
- **CMDB 导入格式**：导出写 `nexus_hilbert.cmdb.model`；导入接受新旧两种
  `format` 值。
- **Knowledge URL**：继续识别 `builtin://vault` 与 legacy `ongridio/vault`。

### 7.5 指标与可观测性

- 新指标前缀 `nexus_hilbert_`，新标签 `nexus_hilbert_source`、
  `nexus_hilbert_instrumentation_source`、`nexus_hilbert_target_id`。
- Manager 在 tunnel 接收路径把旧 Edge 上报的 `ongrid_source` 归一化为新标签；
  旧 Edge 的 `ongrid_apm_*` 指标族在 N-1 窗口内继续被内置看板双匹配查询。
- 同步更新 `deploy/install/grafana/**`、`deploy/grafana/**`、
  `deploy/install/prometheus-rules.yml`、Loki/Tempo/Pyroscope 配置中的
  service/tenant 名称。
- 结构化日志 service 名、OTel `ServiceNamespace`、日志探针 ID、
  autoapm kubeconfig context 名统一为 `nexus-hilbert*`。
- OTel 属性键统一为 `nexus_hilbert.*`（如 `nexus_hilbert.agent.session.id`、
  `nexus_hilbert.probe_id`、`nexus_hilbert.plugin`）；K8s 标签/注解使用
  `nexus-hilbert.io/telemetry-backend`。过渡期
  Edge 双写新旧键，Manager 与看板双读；写入客户工作负载的旧标签保留到 N-1
  窗口结束。
- 已存告警规则/stream selector 中的 `ongrid_source`：由 `migrate-brand.sh`
  改写规则表达式，同时 Manager 在接收路径做旧标签归一化。
- 历史时序数据保留旧名，接受一次性序列断点；文档说明。

### 7.6 前端存储

- 新键 `nexus-hilbert-*`；新增 `web/src/lib/storage.ts` 的启动迁移：读取旧键
  写入新键，旧键保留一个窗口后清理。
- 覆盖 `ongrid-locale`、`ongrid-theme-preference`、`ongrid-daily-tools-runs-v1`、
  `ongrid.k8s-control-plane`、`ongrid.backend_generation` 等业务键；测试夹具同步。

### 7.7 K8s / Helm / Compose

- Chart 目录与名称 `nexus-hilbert-edge`；helper 模板、ServiceAccount、Secret、
  DaemonSet/Deployment 名称全部新名；`kind-ongrid-k8s.yaml` → `kind-nexus-hilbert-k8s.yaml`。
- 已有 Helm release 不能直接改名升级：文档提供 `helm uninstall ongrid-edge`
  后按新 release 安装，或使用 `nameOverride` 保持资源名；迁移前备份 values。
- Compose 项目名、服务/容器名、卷名改为 `nexus-hilbert*`；MySQL 库名同步。
  已有卷通过 `migrate-brand.sh` 重命名或备份恢复，禁止静默新建空卷。
- Compose 模板对关键变量做双名插值，例如
  `${NEXUS_HILBERT_DATA_DIR:-${ONGRID_DATA_DIR:-/var/lib/nexus-hilbert}}`，
  避免旧 `.env` 被静默忽略；数据库名与卷名无法靠插值安全切换，模板必须显式
  检测旧值并要求先运行 `migrate-brand.sh`。
- Helm values 同样新键优先、旧键兜底；已有 release 的迁移按上一条执行。
- `ONGRID_KKFILEVIEW_WATERMARK` 默认值改为 `Nexus Hilbert`。

### 7.7.1 发布地址与可配置项

当前 CNB 地址：

- 镜像：`docker.cnb.cool/ongridio/ongrid`、`docker.cnb.cool/ongridio/ongrid-edge`
- Edge 附件：`https://cnb.cool/ongridio/ongrid-edge/-/releases/download`
- CNB API：`https://api.cnb.cool`，repo slug `ongridio/ongrid-edge`
- Helm OCI：`oci://helm.cnb.cool/ongridio/ongrid-edge`
- 凭据：`secrets.CNB_TOKEN`

这些地址一部分已是 Makefile 的 `?=` 变量，另一部分硬编码在
`.github/workflows/release.yml` 的 registry/login 和 release 元数据中。
改为由 GitHub Actions 的 repository/environment variables 驱动：
`IMAGE_REGISTRY`、`IMAGE_NAMESPACE`、`EDGE_RELEASE_BASE_URL`、
`EDGE_RELEASE_REPO_SLUG`、`CNB_API_ENDPOINT`、`HELM_OCI_REGISTRY`、
`HELM_OCI_NAMESPACE`。Makefile 同名变量继续支持本地覆盖；CI 用 `vars.*` 赋值。
Edge bundle 地址还需通过构建期 `-ldflags` 或运行时
`NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL` 注入，安装包生成时写入配置。
新构建默认发布到自建制品栈（详见 §15.2）；CNB 仅保留旧资产只读，
供尚未完成迁移的机器和回滚使用。

### 7.8 Edge 升级通道（已确认：首版重跑安装）

现有 `apply-pending-upgrade.sh` 与 systemd/Windows 安装逻辑按旧路径和旧服务名
工作，无法在运行中重命名 unit/service。v0.23.0 直接使用新服务名与新路径，
**每台 Edge 必须重跑安装脚本**跨过改名边界：

- Linux：`sudo ./install.sh` 或 `install-edge.sh`，脚本幂等停止/禁用旧
  `ongrid-edge*` unit，安装 `nexus-hilbert-edge*`，迁移数据目录；
- Windows：重跑新安装器，卸载旧服务并注册 `nexus-hilbert-edge`，保留
  enrollment/DPAPI 凭据与 ProgramData 数据；
- Manager 在推送前按 `agent_version` 拒绝向旧 Edge 下发改名 bundle，返回明确
  错误并提示重跑安装；新安装器负责旧 unit 的幂等替换，避免“升级成功但重启
  仍跑旧二进制”；
- 自动升级在改名点中断一次，之后恢复。

### 7.9 内置 vault 与知识内容

`scripts/sync-builtin-vault.sh` 会从 `ongridio/vault` 重新 clone 并覆盖
`internal/manager/biz/knowledge/builtin_vault`。处理方式：在 sync 脚本 clone
后执行统一映射（品牌文案、`metadata.ongrid`、`min_ongrid_version`），使 vendored
内容与主仓库规则一致；不对整个 vendored 子树加白名单，避免下次同步产生永久
脏 diff。上游仓库 URL 本身保留为出处。

## 8. 分阶段实施

每个阶段独立 PR、独立验证；P0 先合入，保证后续阶段可回滚。

### P0：兼容基础设施（不改任何对外默认值）

- 新增 `internal/pkg/envcompat`，接入所有 env 读取点；行为等价（旧名仍生效）。
- 新增路径兼容解析（`edgedirs` 与 Manager 启动路径）。
- 协议常量改为双值集合（接受新旧），默认仍输出旧值。
- 新增 `scripts/check-brand.sh` 与 allowlist。
- 新增 `deploy/install/migrate-brand.sh` 骨架与文档。

### P1：展示品牌

- UI 文案、Logo、favicon、标题、manifest、i18n。
- README 10 个版本、`docs/`、`agents/*.md`、通知与工具描述。
- 新增 `NOTICE.md`；保留 `TRADEMARK.md`。
- 验收：真实浏览器 light/dark 截图（390/768/1280/1920），中英文与长名称。

### P2：构建与发布标识 + module

- 目标版本 `v0.23.0`；这是首个改名版本，Edge 需重跑安装（见 §7.8）。
- `go.mod` → `github.com/abelit/nexus-hilbert`，全量 import 重写。
- `cmd/ongrid*` 目录与二进制重命名；Makefile、Dockerfile、镜像仓库、
  Helm Chart、发布资产、安装/升级脚本、systemd/Windows 服务。
- proto package 与 `go_package` 更新；`make proto` 生成验证。
- CI workflow、CODEOWNERS、架构检查配置同步。
- 更新 fork 同步文档为 hard-fork + cherry-pick 端口流程。

### P3：运行时契约切换

- 默认输出切换为新值：env 模板、默认目录、DB 名、指标、协议、Header、
  存储键、agent 清单键；旧值继续可读。
- Compose/Helm/安装脚本迁移逻辑生效。
- 完成旧部署的升级演练。

### P4：清理（下一个 major，可选）

- 删除旧别名与兼容常量；`check-brand.sh` allowlist 收紧。
- 归档/移除仅用于兼容的旧测试夹具。

## 9. 组件级改动清单

### 9.1 Go / 构建

- `go.mod`、`Makefile:MODULE`、`.go-arch-lint.yml`、`.golangci.yml`。
- `cmd/ongrid` → `cmd/nexus-hilbert`；`cmd/ongrid-edge` →
  `cmd/nexus-hilbert-edge`；`cmd/ongrid-cmdb` → `cmd/nexus-hilbert-cmdb`；
  `cmd/ongrid-edge-supervisor` → `cmd/nexus-hilbert-edge-supervisor`。
- `internal/**` 所有 import 前缀；不改包名本身（`internal/pkg` 等无品牌）。
- 日志/OTel service 名、autoapm kubeconfig context、探针 ID。
- `api/**/*.proto`：package 与 go_package；`api/buf.gen.yaml` 输出路径。
  proto 改名范围仅限本仓库 `api/`；`internal/cmdb/proto/control/v2/control.proto`
  的 `nexus.control.v2` 是与 `nexus-euler`、`nexus-riemann` 等兄弟仓库共享的
  wire 协议，保持不动，避免打断仓库外采集器。

### 9.2 前端

- `web/package.json` name、`index.html`、`public/favicon*`、
  `public/nexus-hilbert-logo*.svg`、`site.webmanifest`（新增）。
- `OngridLogo.tsx` → `NexusHilbertLogo.tsx`，按主题选择 Duo Glow 浅/深符号；
  Sidebar 与登录页的字标/尺寸遵循现有设计规范。
- i18n 文案、localStorage 迁移、WebSocket 子协议、示例域名
  `nexus-hilbert.example.com`。
- 测试中的 `ongrid-locale` 等键改为新键，并保留旧键迁移测试。

### 9.3 部署与安装

- `deploy/Dockerfile.ongrid*` → `Dockerfile.nexus-hilbert*`；镜像仓库变量。
- `deploy/docker-compose.yml` 服务/容器/卷/DB；`.env.example`。
- `deploy/kubernetes/nexus-hilbert-edge/**`；kind 集群配置。
- `deploy/install/**`：install/upgrade/uninstall/backup/restore、
  systemd 单元、Windows 安装器与 supervisor、Grafana/Prom/Loki/Tempo 配置。
- `dist/**` 打包脚本与资产命名。
- `.github/workflows/**`：路径过滤、artifact 名、release URL、
  commit-policy marker、PR 模板链接。

### 9.4 文档与协作

- `README*.md`、`ROADMAP*`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、
  `CONTRIBUTING.md`、`CODEOWNERS`、Issue/PR 模板。
- `docs/**` 104 个文件；新增迁移 runbook 与本设计。
- `NOTICE.md` 新增；`TRADEMARK.md` 原样保留。
- `CHANGELOG.md` 追加品牌迁移条目，历史不动。

### 9.5 品牌资产

从 Duo Glow kit 取：
- `svg/Nexus-Hilbert_DuoGlow_symbol_light.svg` / `_dark.svg`（Sidebar、登录页）
- `svg/Nexus-Hilbert_DuoGlow_appicon_light.svg` / `_dark.svg`、`web/favicon.svg`
- `svg/Nexus-Hilbert_DuoGlow_lockup_light.svg` / `_dark.svg`（关于页、文档）
- `brand-guidelines.md` 中的浅/深配对规则；Sidebar 随主题切换，不固定单色。

## 10. 迁移与回滚

### 升级顺序

1. 备份数据库与数据目录（`backup.sh`）。
2. 停旧 Manager/CMDB/Edge（先升级 Manager，再处理 Edge）。
3. 运行 `migrate-brand.sh`：目录、数据库、Compose 卷、Helm release。
4. 部署新版本；旧 Edge 在 N-1 窗口内继续注册与上报。
5. Edge 跨改名边界时重跑安装脚本（见 §7.8）；之后恢复常规滚动升级。

### 回滚

- P1–P3 的输出切换均可用环境变量覆盖回旧值（`NEXUS_HILBERT_*` 与旧名并存）。
- 数据迁移前必须备份；新库/新目录不删除旧副本，至少保留一个发布周期。
- 旧二进制可通过 `ONGRID_*`/显式路径指向旧数据启动。
- P2 的 module/目录重命名不影响运行时回滚，只影响构建。

## 11. 验证矩阵

| 范围 | 验证 |
| --- | --- |
| Go | 受影响包 `go test -race`；`go test ./...`；`make test-race`；`go vet`；`make arch-lint` |
| 前端 | `npm test -- <相关路径>`、`npm run build`、`npm run lint`；light/dark、中英文、390/768/1280/1920 截图 |
| Proto | `make proto` 检查生成差异；`make lint-proto`（覆盖 k8s/setting 之外用同配置补 `--path`） |
| 安装/升级 | `scripts/test-compose-release-package.sh`、`scripts/test-k8s-chart.sh`、edge bundle/install/upgrade 脚本测试 |
| 集成/E2E | `make test-integration`、`make test-e2e` |
| 混版本 | 旧 Edge + 新 Manager（注册、shell、VNC/RDP、指标、日志）；旧 Web 缓存页；旧 env 文件 |
| 升级链 | 从 v0.18.2 / v0.20.0 / v0.22.0 升级到 v0.23.0；MySQL 与 SQLite 各一遍（现场基线待确认） |
| Edge 重装 | 旧 unit/服务被幂等替换；数据与 enrollment/DPAPI 凭据保留；改名 bundle 被旧 apply 流程拒绝时给出明确提示 |
| 双发布 | GitHub Releases 发布成功；在每套客户环境执行 sync 后，本地 RustFS 可回读 `/<tag>/<file>.sha256`；Harbor 能推多架构镜像与 OCI Chart |
| 网络路径 | 每套客户的内网/外网 Edge 都能通过该环境 artifacts 入口完成安装；Harbor 在两种网络都能拉取镜像与 Chart |
| 存储安全 | 每个客户 bucket 匿名只能 GET `nexus-hilbert-release/edge/*`；写入用该环境 key；console/9001 不对外；客户间 key 不互通 |
| 客户环境 | 客户 compose RustFS 同时有 `cmdb-files` 与 `nexus-hilbert-release`，分桶分权；安装/升级读取本环境 release bucket |
| 发布配置 | GitHub token 与各客户 RustFS key 可用；tag 不可覆盖；sync 记录 tag 与 SHA |
| Windows | 测试 VM 安装/升级/卸载；服务名、ProgramData、ACL、DPAPI 路径 |
| 品牌检查 | `scripts/check-brand.sh` 无 allowlist 之外命中；`git diff --check` |
| 文档 | 链接、路径、命令与现有规则一致；10 个 README 的归属声明保留 |

## 12. 风险与缓解

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 混版本 Edge 无法连接 | 中断采集/执行 | 双协议接受 + agent_version 门控 + P0 先行 |
| 数据目录/数据库迁移丢数据 | 不可逆 | 备份、幂等脚本、保留旧副本、升级演练 |
| 上游修复难以移植 | 功能落后 | 记录 import 重写映射；按需 cherry-pick；不在 fork 上追平所有提交 |
| 旧品牌回流 | 品牌不一致 | `check-brand.sh` + CI |
| 商标/署名问题 | 合规 | 保留 LICENSE/TRADEMARK/NOTICE 与真实出处 |
| 指标历史断点 | 看板空窗 | N-1 双匹配查询 + 文档说明 |
| 改名边界自动升级中断 | 需人工重跑安装 | Manager 按 agent_version 拦截 + 明确错误 + 维护窗口 |
| Windows 服务改名失败 | Edge 离线 | 安装器幂等卸载/安装 + VM 实测 |
| GitHub 或某客户 RustFS 不可用 | 安装/升级失败 | GitHub 资产保留；本地 bucket 备份；入口监控；sync 可重试 |
| 客户 RustFS key 泄露 | 单客户制品被篡改 | bucket-scoped key、禁止匿名写/列、定期轮换；key 只存在该环境 |
| 客户间制品版本不一致 | 行为差异 | sync 记录 tag 与 SHA；安装/升级显示来源；定期对账 |
| GitHub Release 资产被删除/覆盖 | 无法复现发布 | tag 保护与不可变资产；本地 bucket 保留镜像 |
| 发布仓库指向错误 | 发布失败 | 镜像/Release 变量集中配置并在 CI 校验 |

## 13. 已由本设计决定的事项

1. Go module path 改为 `github.com/abelit/nexus-hilbert`，接受后续不再直接 merge 上游。
2. 环境变量统一 `NEXUS_HILBERT_*`，不做第三个短前缀。
3. 数据库名用 snake_case `nexus_hilbert`，表名不改。
4. 指标与标签改用 `nexus_hilbert_*`；接受历史序列断点。
5. 协议/签名/格式在 N-1 窗口内双接受；Manager 按 Edge 版本选择旧前置行。
6. 双发布目标：GitHub Releases（CI 发布）与每套客户本地 RustFS 的
   `nexus-hilbert-release` bucket（环境内同步）；镜像/Helm 用
   `harbor.aiops.cgzair.com`；客户间 bucket 与凭据隔离。
7. `TRADEMARK.md` 原样保留，新增 `NOTICE.md`。
8. 品牌资产采用 Duo Glow kit，浅/深主题各自取对应母版。
9. Compose/Helm 模板双名插值；数据库与卷迁移是强制步骤，不允许静默新建空卷。
10. OTel 属性统一 `nexus_hilbert.*`；K8s 标签/注解域为 `nexus-hilbert.io`。
11. CMDB `nexus.control.v2` 及兄弟仓库共享的 wire 协议保持不动。
12. 内置 vault 在 sync 时做统一映射改写，不整目录白名单。
13. 首个改名版本为 `v0.23.0`，只保证新 Manager + 旧 Edge；Edge 跨改名边界
    需要重跑安装脚本。

## 14. 留给实施者的决定

- P0–P4 的具体 PR 拆分与提交顺序（建议每个阶段一个 PR，P0 单独先合）。
- 兼容别名删除的具体 major 版本号。
- 现有 Helm release / Compose 卷的迁移采用“重命名”还是“备份后新建”，按现场环境选择。
- `-ongrid.` 第三方 OBI 制品是否改为自建发布；若改，需同步 `EDGE_DEPS` 发布地址。
- 每个阶段实际浏览器截图的页面清单。

## 15. 决策记录（2026-12-02 已确认）

| # | 决策 | 结论 |
| --- | --- | --- |
| 1 | Edge 改名后的升级通道 | 首个改名版本直接使用新服务名/路径，**每台 Edge 重跑安装**；apply 流程拒绝跨边界的旧布局并提示 |
| 2 | 首个改名版本与兼容方向 | `v0.23.0`，单向兼容：新 Manager + 旧 Edge，Manager ≥ Edge，回滚先回 Edge |
| 3 | 发布与制品通道 | 双目标：GitHub Releases（CI 发布）+ 每套客户本地 RustFS 的 `nexus-hilbert-release` bucket（环境内同步）；镜像/Helm 用 `harbor.aiops.cgzair.com`；CNB 只读 |
| 4 | K8s 标签与 OTel 属性域 | `nexus-hilbert.io/<name>` 与 `nexus_hilbert.*`；过渡期双写双读并归一化旧规则 |

### 15.1 CNB 旧地址与自建配置

| 用途 | CNB 旧地址（迁移期只读） | 新默认 | 可配置变量 |
| --- | --- | --- | --- |
| Manager/Web/CMDB 镜像 | `docker.cnb.cool/ongridio/ongrid` | `harbor.aiops.cgzair.com/nexus-hilbert` | `IMAGE_REGISTRY`、`IMAGE_NAMESPACE` |
| Edge 镜像 | `docker.cnb.cool/ongridio/ongrid-edge` | `harbor.aiops.cgzair.com/nexus-hilbert` | `IMAGE_REGISTRY`、`IMAGE_NAMESPACE` |
| Edge Release（GitHub） | `https://cnb.cool/ongridio/ongrid-edge/-/releases/download` | `https://github.com/abelit/nexus-hilbert/releases/download` | `GITHUB_REPOSITORY` |
| Edge Release（本客户 RustFS） | 无 | `https://<artifacts-host>/nexus-hilbert-edge/releases/download` | `EDGE_RELEASE_BASE_URL`、`ARTIFACT_HOST` |
| CNB API | `https://api.cnb.cool` | 不再使用 | `CNB_API_ENDPOINT` |
| Helm OCI | `oci://helm.cnb.cool/ongridio/ongrid-edge` | `oci://harbor.aiops.cgzair.com/nexus-hilbert/charts` | `HELM_OCI_REGISTRY`、`HELM_OCI_NAMESPACE` |
| 本地 Release 桶 | 无 | `s3://nexus-hilbert-release/edge`（每套客户自己的 RustFS） | `RELEASE_S3_ENDPOINT`、`RELEASE_ASSET_BUCKET`、`RELEASE_ASSET_PREFIX` |
| 凭据 | `secrets.CNB_TOKEN` | GitHub token（CI）+ 各客户 RustFS key（本环境） | `secrets.*` |

每套客户环境的 Nginx：`https://<artifacts-host>/nexus-hilbert-edge/releases/download/`
重写到本环境 RustFS 的 `/nexus-hilbert-release/edge/`；只开放 GET/HEAD，
RustFS console（9001）与管理面保持内网/loopback。`<artifacts-host>` 默认
`artifacts.aiops.cgzair.com`，由该环境 DNS 解析到本环境入口；每个安装也可用
`NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL` 指定 GitHub 或其他可达入口。

这些值写入 GitHub Actions 的 repository/environment variables 后，release
workflow 与 Makefile 从同一组变量读取；本地可继续用同名环境变量覆盖。Edge
bundle 地址通过构建期 `-ldflags` 或运行时
`NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL` 注入。

**已确认采用双发布目标**：GitHub Releases 作为 CI 可写的标准发布源；每套
客户环境再把对应版本同步到自己的 RustFS release bucket。CNB 仅保留旧版本
只读，供尚未完成迁移的机器和回滚使用。

### 15.2 双发布目标：本地 RustFS 与 GitHub（已确认）

每套客户部署的 Release 制品放在该客户自己的 RustFS `nexus-hilbert-release`
bucket；release 工具同时支持发布到 GitHub Releases。GitHub-hosted CI 负责
GitHub Releases 与 Harbor 镜像/Chart；本地 RustFS 目标在客户环境内执行，
不依赖 self-hosted runner。

```text
GitHub-hosted Actions
  ├─ docker buildx push ──► harbor.aiops.cgzair.com/nexus-hilbert/*
  ├─ helm push ───────────► oci://harbor.aiops.cgzair.com/nexus-hilbert/charts
  └─ release publish --target github
       └─► github.com/abelit/nexus-hilbert/releases/download/<tag>/<file>

每套客户环境
  ├─ release sync --from github --to rustfs
  │    └─► rustfs:9000/nexus-hilbert-release/edge/<tag>/<file>
  ├─ Nginx: https://<artifacts-host>/nexus-hilbert-edge/releases/download/<tag>/<file>
  │    └─► 该客户 RustFS 只读
  └─ Edge 安装/升级：默认本客户 artifacts 入口，可按配置改用 GitHub
```

发布目标：

| 目标 | 执行位置 | 凭据 | URL 布局 |
| --- | --- | --- | --- |
| GitHub Releases | GitHub-hosted runner | `GITHUB_TOKEN`（`contents: write`） | `.../releases/download/<tag>/<file>` 与 `.sha256` |
| 本地 RustFS | 客户环境/部署主机（compose 网络内） | 该客户 bucket-scoped key | Nginx `.../nexus-hilbert-edge/releases/download/<tag>/<file>` |

**已确认发布模式 A**：GitHub 标准发布 + 各环境内同步；CI 不直接写客户
RustFS（除非该环境另行提供受控通道）。

**来源选择**：每个部署用 `NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL` 指定默认来源；
未配置时优先本客户 artifacts 入口，失败时可回退 GitHub（可选策略）。安装器
接受 `--artifact-base-url`，不自动跨客户访问。

发布/同步流程：

- `scripts/publish-release-assets.sh --target github|rustfs`：
  - `github`：`gh release upload` 或 Releases API，上传 payload 与 `.sha256`。
  - `rustfs`：连接 `http://rustfs:9000`（或该客户的 S3 端点），写入
    `nexus-hilbert-release/edge/<tag>/`，上传后回读校验。
- `scripts/sync-release-assets.sh --from github --tag <tag> --to rustfs`：
  从 GitHub 下载并校验 `.sha256`，再写入本地 bucket；幂等，已存在且 SHA 相同
  跳过，不同则失败。可由部署主机的 systemd timer、安装/升级脚本或手动执行。
- 不可变：本地 bucket 禁止覆盖同 tag 同名文件；GitHub Release 资产不覆盖。
- 每套环境用独立的 bucket 和 access key；同步任务只访问本环境 RustFS。
- 镜像仍推 Harbor；Helm 推 Harbor OCI。

URL 布局与变量：

- 镜像：`harbor.aiops.cgzair.com/nexus-hilbert/nexus-hilbert`、
  `.../nexus-hilbert-cmdb`、`.../nexus-hilbert-web`、`.../nexus-hilbert-edge`
- GitHub Release：
  `https://github.com/abelit/nexus-hilbert/releases/download/<tag>/<file>`
- 本客户 Release：
  `https://<artifacts-host>/nexus-hilbert-edge/releases/download/<tag>/<file>`
  与 `<file>.sha256`；`<artifacts-host>` 默认 `artifacts.aiops.cgzair.com`，
  可按客户覆盖
- Helm OCI：`oci://harbor.aiops.cgzair.com/nexus-hilbert/charts/nexus-hilbert-edge`
- 本地桶/前缀：`s3://nexus-hilbert-release/edge/<tag>/<file>`；独立 key，
  不复用 `cmdb-files` 凭据
- 变量：`RELEASE_S3_ENDPOINT`、`RELEASE_ASSET_BUCKET`、`RELEASE_ASSET_PREFIX`、
  `EDGE_RELEASE_BASE_URL`、`GITHUB_REPOSITORY`

运行期访问：

- Edge 默认从本客户 artifacts 入口下载；`NEXUS_HILBERT_EDGE_ARTIFACT_BASE_URL`
  可指向 GitHub 或其他可达入口。内外网由该环境的 DNS/入口决定。
- 本地 bucket 匿名只读 `edge/*`；需要收紧时脚本支持
  `NEXUS_HILBERT_EDGE_ARTIFACT_AUTH_TOKEN`。
- 客户 RustFS 的 console/9001 与管理面保持内网/loopback；Nginx 只开放
  GET/HEAD。
- Harbor 需对客户网络可达；K8s 用 imagePullSecret，隔离网络用镜像代理。
- Manager 推送的升级包仍由本地 `edge-bundles` + 自身 `/edge/` 提供。

第三方镜像：

- Compose 基础镜像改从 Harbor proxy cache
  （`harbor.aiops.cgzair.com`）拉取，或直接引用上游；隔离网络必须用代理缓存。

迁移与回滚：

1. 先把新版本发布到 GitHub Releases；在每套客户环境执行一次
   `sync-release-assets.sh`，验证本客户 artifacts 入口可安装。
2. CNB 旧资产保留只读，直到所有环境完成迁移。
3. 回滚时使用上一 tag：GitHub 与本客户 bucket 都保留对应版本。
4. 每套环境的 bucket 独立，互不影响。

容量与保留：

- 每个客户按架构保存 Edge bundle、安装器和依赖包，保留最近 N 个版本
  （建议 N≥5）；Harbor 对 `nexus-hilbert/*` 项目设置 retention policy。
- 本地 RustFS 的 release bucket 与 `cmdb-files` 分桶、分凭据；纳入该环境的
  `backup.sh`。
- 记录每个客户的存储与带宽预算；Edge 规模大时在入口加缓存。
