# Nexus-Hilbert CMDB 评审与 AI 迁移准备包

## 集群、主备与故障影响 · 当前实施入口

打开[集群与主备架构图谱](../aiops-model-altas-cluster-best-practice.html)或读取[同版统一 JSON](../aiops-model-altas-cluster-best-practice.json)。HTML 支持离线使用，内嵌的 `script#atlas-data` 与独立 JSON 逐字节一致。版本为 `cmdb.cluster.design/1.0`。涉及集群、角色、复制、路由及本次现场口径时优先使用这一版。之前的字典保留给历史复核与既有导入流程。

- 现场核验来自 2026-12-29 的只读快照，覆盖 109 个有效模型、2,101 项直接属性绑定、568 个绑定属性定义和 191 条实体规则。关系实例数为跨场景汇总，可能含示例与推断。按每个场景下方的“与现场对照”查看规则覆盖，不能据此认定某条生产链路已打通。
- `models`、`attributes` 和 `rules` 提供核对基准。仅 `channel=实体` 代表已配置的模型关系。`plan` 提出 3 个新模型与 18 个存量模型的处理方案。`strategy` 记录取证、切换、故障判断、代码入口、验收与回退。`delta` 记录旧图谱差异，不能按清单删除对象。
- 21 个合成案例覆盖 MySQL、Oracle RAC 与 Data Guard、NDB、TiDB、分片缓存、消息分区、容器与虚拟化等场景。S01 的“故障演练”可分六步回放切主与回切。S06、S07、S08 和 S10 展示分区级角色。S21 展示代理跨容器与 Kubernetes 的数据库分片路由。30 项故障判断包含各自的证据、业务影响、处置建议和反例。案例键只在各自场景内有效。此字典不能交给旧版实例导入工具。

在本目录执行 `python3 -B cluster_practice.py` 校验示例、字典与 HTML。同版更新通过 [cluster_examples.py](cluster_examples.py) 和 [cluster_practice.py](cluster_practice.py) 维护案例与方案，运行 `python3 -B cluster_practice.py --render` 复用已有快照并同步两份文件。HTML 的非数据部分直接维护。使用项目 web 依赖执行 `node test_cluster_practice.cjs` 检查离线交互、下载、模型目录、深浅主题和四档宽度。可通过 `CHROMIUM_PATH` 指定浏览器。

刷新现场前先核实目标环境和读取授权。`python3 -B cluster_practice.py --sql` 仅打印只读 MySQL 查询。在同一连接上完成采集，将无表头的制表符结果经标准输入交给 `python3 -B cluster_practice.py --refresh`，再核对字段、技术枚举、规则与现场差异。不要提交临时采集文件。该流程只更新设计产物，不执行生产写入或故障演练。

## 上一版综合图谱 · 架构、实例与 AI 实施

直接打开 [CMDB 架构与实例图谱](../aiops-model-altas-best-practice.html)。页面可离线运行，内嵌的 `script#atlas-data` 与[上一版 JSON](../aiops-model-altas-best-practice.json)字节一致。[原目标图](aiops-model-atlas.html)、[原模型图](cmdb-atlas.html)和[录入手册](entry-examples.html)保留在本目录作为迁移来源。历史编号及通道差异见页面的“AI 实施”。

- “架构链路”提供 4 个业务场景、5 个数据与高可用场景、26 个部署场景。切换路径可查看其他副本、数据、调用、平台及灾备分支。点击节点查相邻关系和字段，点击箭头查证据。C00 逐项举例，不能将其合并成同一个部署。
- “模型与属性”列出 118 个模型、1,595 项直接绑定、继承字段及样例涉及的 15 个技术枚举。其余枚举需从目标环境读取。“关系字典”分列 130 条主图、55 条存量规则和 62 项查询投影。投影不作实体关系写入。27 项主图业务基数与当前存储约束不一致，两者同时保留。
- “现场核验”使用 2026-12-25 19:06（UTC+8）只读快照的结构与汇总。35 个合成场景通过 1,818 项路径检查。该快照中现场缺少部署组、端点及独立投影输入，完整匹配 0/35。合成记录默认禁止导入生产；需要填充演示环境时使用显式命令按场景导入，投影边不落表，记录见[示例数据导入](examples-import.md)。

在本目录使用 `python3 -B best_practice.py` 检查来源、场景、字典与页面；统一 HTML/JSON 写入上级 `docs/design/`。仅更新展示数据时用 `python3 -B best_practice.py --render` 复用现场汇总。若模型、规则、角色或检查路径变化，先复核来源。使用 `python3 -B best_practice.py --sql` 输出只读 MySQL 采集语句，在授权环境按单次事务执行，将无表头制表符结果送入 `python3 -B best_practice.py --refresh`。原始结果含内部标识，只能在受限环境处理，不提交仓库。刷新后复核汇总和枚举范围。

使用项目 web 依赖与 Playwright Chromium 运行 `node test_best_practice.cjs`，可通过 `CHROMIUM_PATH` 指定浏览器。该测试离线运行，覆盖全部场景、模型、规则、路径切换、下载一致性、四档宽度及深浅主题。

## 历史基线 · 118 个模型与实例录入

[上线复核与试点顺序](resilience-report.md) · [交互式录入手册](entry-examples.html) · [全量示例 JSON](entry-examples.json) · [模型、属性与关系字典](model-relations-current.json) · [26 类现场核验结果](resilience-audit.json)

录入手册包含 31 个独立架构示例和逐模型目录，可按层级、模型和规则检索。B01–B05 演示单库、主备、K8s 与消息集群、灾备及组复制。示例不含真实实例。模型规则 #145 已改为人员管理账号，历史评审保留原状态。校验示例使用 `python3 -B verify_entry_examples.py`，更新 JSON 后使用 `--render` 同步 HTML。

## 示例数据导入

统一图谱中的 35 个场景（E01–E04、B01–B05、A01–A26）和 C00 逐模型目录可以通过 `--import-examples` 显式录入 CMDB。导入复用普通创建、受控投影批次和关系写入用例，保留字段归属、唯一键、基数和关系语义校验；不写入 62 条查询投影，C00 的 247 条独立示例边也不落表（只录入目录节点）。默认写入 `--tenant-id` 指定租户，`--dry-run` 在事务中完整运行后回滚，重复执行按投影批次、唯一键和关系对幂等。

```bash
nexus-hilbert-cmdb --import-examples docs/design/aiops-model-altas-best-practice.json --dry-run
nexus-hilbert-cmdb --import-examples docs/design/aiops-model-altas-best-practice.json
```

实例来源使用 `source_system=example` 的受控投影身份；关系写入 `evidence_source=import`、固定观测时间和包含场景编号的证据属性。执行记录、核对结果与清理边界见[示例导入记录](examples-import.md)。

## 缓存集群与实例模型调整

2026-12-29 的缓存模型调整由[缓存模型调整目录](../../../internal/cmdb/biz/citype/aiops_cache.json)承载，通过 `nexus-hilbert-cmdb --ensure-aiops-models --with-cache` 作为独立覆盖层显式执行，要求基础与灾备目录已安装，不重放已退役历史模型。`cache`、`cache_mw_cluster`、`cache_mw_instance` 分别定位为缓存服务、缓存集群和缓存实例；为集群和实例补充分片、副本、哨兵、节点标识与哈希槽属性，并新增 R193–R201 复制、运行载体、云托管、路由、依赖和团队管理规则。模型名称、定义和描述仅在仍为旧版默认文本时更新，保留人工编辑。存量 Redis 与数据库记录不自动迁移或合并，`monitor_target MONITORS` 继续使用查询投影。迁移前使用只读命令 `nexus-hilbert-cmdb --plan-cache-migration` 盘点 Redis 分组/实例、角色与槽位证据缺口、重复 UUID、需改挂关系和推断依赖；确认后使用 `--apply-cache-migration --dry-run` 预览、再 `--apply-cache-migration` 增量创建目标缓存对象、批次 `cache-model` 映射并改挂关系，旧数据库对象和关系保留。 需要把已映射的独立缓存改为单成员集群/实例时，使用 `--promote-cache-standalone --dry-run` 预览后再执行。 确认迁移完整后使用 `--delete-cache-legacy --dry-run` 预览、再执行以删除旧 `database`/`db_cluster` Redis 源记录和旧关系。影响分析对单个缓存副本故障按主节点存活和 `min_available_replicas` 判断集群是否仍可用，并以 `suppressed_contexts` 返回被抑制的扩散。AIOps `analyze_database_status` 已加入 Redis 复制链路/延迟、Cluster 槽位与 Sentinel 仲裁/切换指标发现。设计依据见[缓存模型方案](../cmdb-cache/cmdb-model-cache.md)。

## 控制台分层展示

控制台的模型关系（列表、卡片与关系拓扑）、关系视图、实例链路和资源数据实例拓扑均显示模型所属层级，提供“按层级”布局及分层图例：模型关系与关系视图按模型层级排列，实例链路和资源拓扑按对象类型所在层级排列。模型配置列表除默认平铺和“按分组显示”外，还支持“按层级显示”：按后端配置的层级顺序分组，未配置层级的模型归入末尾的“未分层”分组，列表与网格视图及筛选均适用；左侧模型树在模型配置列表和模型详情页均可在“分组 / 层级”导航之间切换，层级模式按同一目录顺序展示并支持搜索与折叠，所选显示方式跨页面保留。模型层级由模型配置接口的 `layer` 字段维护（`GET/POST/PUT /api/v1/cmdb/ci-types`，可填任意已配置的层级编码，空值表示清除）。

架构层级本身是后端字典 `c_ci_type_layers`，通过 `/api/v1/cmdb/ci-type-layers` 维护：`GET` 查询，`POST` 新增（编码、中英文名称、浅色/深色主题颜色），`PUT /{code}` 编辑名称与颜色，`PUT /order` 调整展示顺序，`DELETE /{code}` 删除未被模型引用的层级（仍被模型使用时返回冲突）；写操作与模型配置一样要求管理员权限。首次启动自动初始化内置的 `L1–L7`、`G`、`O`、`X` 十个层级，之后以字典为准，并允许在模型配置页的“架构层级”弹窗中新增、编辑、删除、排序和配置颜色。启动迁移仅按[模型、属性与关系字典](model-relations-current.json)回填历史模型的未设置层级，不覆盖已有配置。未设置层级的模型归入“未分层”，不显示层级徽标；资源拓扑提供入口打开完整分层实例链路。前端 [ci-layers.ts](../../../web/src/cmdb/lib/ci-layers.ts) 订阅后端层级目录，仅保留标签、动态排序和颜色读取，不再维护模型到层级的固定映射。

## 控制台实例链路与清理评审

在 CMDB 的资源管理中打开“实例链路”，按模型（选项来自模型配置）或实例查询当前可见的上下游。实例详情的拓扑页也提供入口。控制台直接读取 CMDB，下面的离线图只用于查看历史快照。

[依赖粒度、主备灾备、K8s 归属与清理条件](lineage-review.md)基于 2026-12-25 13:11（UTC+8）的只读核验。[全量审查表](lineage-inventory.md)和 [JSON 明细](lineage-inventory.json)覆盖 115 个模型、159 条模型规则、20 个关系词汇、继承及设计投影。清理候选需逐项核实，未执行删除。

## 交互式模型关系图

用浏览器打开[CMDB 模型关系图](cmdb-atlas.html)，可离线查看。部署全景从业务域展开六条典型分支。分层模型列出 118 个模型，点选模型查看入向、出向、同型关系与证据条件。架构场景按角色展开 26 个示例。关系索引支持按编号、端点、谓词和通道查找。按 `/` 搜索，按 Esc 返回。

图中 130 条主图关系与 55 条其他存量规则合计 185 条数据库规则，另有 62 条需要独立证据的投影。实例对和片段统计来自 2026-12-25 14:22（UTC+8）的现场核验，只嵌入汇总数据。某一段有记录不能证明整个场景已接通。未为没有直接关系的模型补造连线。

在本目录运行 `python3 -B sync_atlas.py` 核对图谱、[基线字典](model-relations.json)和[增量配置](../../../internal/cmdb/biz/citype/aiops_resilience.json)。只更新模型文案时加 `--render`。关系或场景变更时，先用 [check_deployment.py](check_deployment.py) 生成匹配的只读核验报告，再运行 `python3 -B sync_atlas.py --render --audit <核验报告路径> --stamp '<备份时间与时区>'` 并核对展示路径。安装项目 web 依赖和 Playwright Chromium 后，运行 `node test_atlas.cjs` 验证浏览器交互和多宽度布局，可用 `CHROMIUM_PATH` 指定已有浏览器。

## 当前实例图（仅供授权环境使用）

本机用浏览器打开[实例图入口](instance_atlas.template.html)。以 `file://` 打开时，入口会检查本地快捷方式，确认图谱已加载后自动转到当前快照。通过网站预览文档时不会读取私有文件。若未设置快捷方式，可直接打开导出目录中的 `cmdb-instance-atlas.html`。

[只读生成器](instance_atlas.py)使用单个 MySQL 一致性事务，读取 `default` 租户未删除、有效时间包含快照时刻的关系。只取指定业务和技术模型的显示字段。其余模型只保留类型和 CI 编号。仓库里的[页面模板](instance_atlas.template.html)不含数据，生成的 HTML 自带实例名称与内部拓扑，必须保存在受限目录，不提交仓库或公开发布。

从本目录执行，使用已配置的 MySQL 只读登录环境。若服务运行在集群内，可用项目已有的容器内 MySQL 客户端替换中间的 mysql 命令。命令不传明文密码。

```bash
set -eo pipefail
umask 077
mkdir -p ../../../local/backups/nexus-hilbert
out=$(mktemp -d ../../../local/backups/nexus-hilbert/instance-atlas.XXXXXXXX)
python3 -B instance_atlas.py --sql |
  mysql --default-character-set=utf8mb4 --batch --skip-column-names nexus_hilbert |
  python3 -B instance_atlas.py --output "$out/cmdb-instance-atlas.html" --current
node test_instance_atlas.cjs "$out/cmdb-instance-atlas.html"
```

可选参数 `--current` 将 `local/backups/nexus-hilbert/cmdb-instance-atlas.html` 这个本地符号链接指向新生成的实例图。只在该备份目录下使用。历史快照保持不变，不加该参数时仅生成单独文件。

浏览器测试依赖同上。生成器只新建文件，旧快照不会被覆盖。此查询按项目当前的模型标识、属性 ID 和存量规则 ID 编排，其他环境须先核对配置。实例图的“逐条追溯”使用相同 CI 编号衔接上下游。旧服务到业务应用的依赖、旧应用集群到实例的成员关系和分层身份均保留原始语义。业务服务归属推断、跨环境、状态异常、重复放置等记录单列待确认。图中缺失代表未发现适用证据，不能据此推断资源不存在。实例图不读外部 Trace、SLI、发布或路由数据，也不修改数据库。

## 早期上线结果

2026-12-25 第二次复核见[P0 实例关联治理与 26 类架构复核](p0-governance.md)。新增 32 条有来源的实例关系，软删除 8 条重复规则，缺证据的成员及宿主关系继续待核实。

[2026-12-25 模型上线与链路复核](deployment-report.md)记录 115 个模型、17 个存量模型扩展、59 项新增主图规则和 26 类架构的实例断点。[执行目录](../../../internal/cmdb/biz/citype/aiops_catalog.json)随后端编译，[核验明细](deployment-audit.json)记录本次快照。下方评审稿保留原始基线。

## 混合架构合并版

基于 `main@4672f605` 和 2026-12-24 11:17 离线备份，覆盖虚拟化、私有云、超融合、Kubernetes、容器、公有云与 IDC。先读[最终设计方案](model-plan.md)，再按[模型定义、描述与关系清单](catalog.md)和[架构链路核验表](architecture-checks.md)审阅各场景。配套 [model-relations.json](model-relations.json) 供评审与校验，不可直接导入。

在仓库根目录执行 `python3 -B docs/design/CMDB-AIOps-Design/verify_design.py`，可离线检查字典、示例路径和两张清单是否一致。更新字典后使用 `--render` 重建两张清单。静态检查不能证明生产数据已经接通。

修改存量模型的定义或描述后，在仓库根目录运行 `go generate ./internal/cmdb/biz/citype` 生成编译期默认值，再运行 `go test ./internal/cmdb/data/citype/store -run TestModelText` 核对回填与人工编辑。运行中的 CMDB 无需读取设计文件。发布顺序与回退方式见[模型配置与兼容决策](model-plan.md#模型配置与兼容决策)。

## 早期导出与候选设计

以下资料保留原始快照口径，供对账和回溯。原 HTML、提示词和 `cmdb-v2.json` 均对应早期方案。评审混合架构时以本页上方的合并版为准。

适用 2026-12-24 00:50:07 的导出。工具包没有拷入原始 CI 值表，目录、枚举、样例定位号仍属内部资料。请在授权环境中使用。

1. 浏览器打开 CMDB-Review.html 查看方案与字典。每个标签页的筛选框支持用空格组合关键词，例如 k8s_cluster mode、145 powered_by、database_instance RUNS_ON。移动端可横向滚动导航与宽表。纯文本报告在方案.md。
2. cmdb-v2.json 是候选设计字典，不能直接导入现有 CMDB。model_map、rule_map、bindings、choice_map 从原结构映射；models、relation_types、rules、common_schemas、enums 给出目标。模型绑定覆盖字段默认规则，旧键冲突、条件不明一律待复核。模型优先级表示推荐建设顺序，规则按实际依赖启用。
3. audit-result.json 存当前样例的复算统计及复核项。audit.py 只读解析相同格式的本地整包，使用 Python 3.10+ 标准库，无网络、无数据库操作。脚本检查原始字符串 UUID 重复、必填、原静态枚举、引用范围、规则匹配字段、端点及样例基数等，不执行迁移，不验证生产行为。它假设模型名、规则三元组、样例 CI 与边 ID 各自唯一，前提不成立会中止以避免覆盖记录。若把原始整包放在当前目录，可执行以下命令并另存到全新文件。
4. 阅读 AI-Prompts.md。先将第一轮提示词、原始整包、cmdb-v2.json、audit-result.json 和可选 audit.py 交给可在本地运行脚本的 AI。后续两轮分别需全量明细、真实接口及获批的映射。不得将草案中示意的字段名直接当成数据库列。

~~~sh
python3 audit.py 'cmdb-export(2).json' > local-review.json
~~~

### 早期核验记录

对本次上传的五份资料核对了整包与拆分文件的业务段。审计脚本已执行并复跑比对。验证了所有模型、规则、属性绑定和选项的映射覆盖，关系目标和方向一致性，以及 HTML 表格行数、JavaScript 语法、基于提取表格数据的选项卡与筛选逻辑。未做浏览器视觉验收、生产数据回放或写入。统计只描述给定快照。
