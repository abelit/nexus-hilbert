# Nexus-Hilbert CMDB 评审与 AI 迁移准备包

## 控制台实例链路与清理评审

在 CMDB 的资源管理中打开“实例链路”，按业务域、应用服务或实例查询当前可见的上下游。实例详情的拓扑页也提供入口。控制台直接读取 CMDB，下面的离线图只用于查看历史快照。

[依赖粒度、主备灾备、K8s 归属与清理条件](lineage-review.md)基于 2026-12-25 13:11（UTC+8）的只读核验。[全量审查表](lineage-inventory.md)和 [JSON 明细](lineage-inventory.json)覆盖 115 个模型、159 条模型规则、20 个关系词汇、继承及设计投影。清理候选需逐项核实，未执行删除。

## 交互式模型关系图

用浏览器打开[CMDB 模型关系图](cmdb-atlas.html)，可离线查看。部署全景从业务域展开六条典型分支。分层模型列出 115 个模型，点选模型查看入向、出向、同型关系与证据条件。架构场景按角色展开 26 个示例。关系索引支持按编号、端点、谓词和通道查找。按 `/` 搜索，按 Esc 返回。

图中 104 条主图关系与 55 条其他存量规则合计 159 条数据库规则，另有 62 条需要独立证据的投影。实例对和片段统计来自 2026-12-25 07:34（UTC+8）的备份核验，只嵌入汇总数据。某一段有记录不能证明整个场景已接通。未为没有直接关系的模型补造连线。

在本目录运行 `python3 -B sync_atlas.py` 核对图谱和[字典](model-relations.json)。只更新模型文案时加 `--render`。关系或场景变更时，先用 [check_deployment.py](check_deployment.py) 生成匹配的只读核验报告，再运行 `python3 -B sync_atlas.py --render --audit <核验报告路径> --stamp '<备份时间与时区>'` 并核对展示路径。安装项目 web 依赖和 Playwright Chromium 后，运行 `node test_atlas.cjs` 验证浏览器交互和多宽度布局，可用 `CHROMIUM_PATH` 指定已有浏览器。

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

## 上线结果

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
