# Nexus-Hilbert CMDB 评审与 AI 迁移准备包

适用 2026-12-24 00:50:07 的导出。工具包没有拷入原始 CI 值表，目录、枚举、样例定位号仍属内部资料。请在授权环境中使用。

1. 浏览器打开 CMDB-Review.html 查看方案与字典。每个标签页的筛选框支持用空格组合关键词，例如 k8s_cluster mode、145 powered_by、database_instance RUNS_ON。移动端可横向滚动导航与宽表。纯文本报告在方案.md。
2. cmdb-v2.json 是候选设计字典，不能直接导入现有 CMDB。model_map、rule_map、bindings、choice_map 从原结构映射；models、relation_types、rules、common_schemas、enums 给出目标。模型绑定覆盖字段默认规则，旧键冲突、条件不明一律待复核。模型优先级表示推荐建设顺序，规则按实际依赖启用。
3. audit-result.json 存当前样例的复算统计及复核项。audit.py 只读解析相同格式的本地整包，使用 Python 3.10+ 标准库，无网络、无数据库操作。脚本检查原始字符串 UUID 重复、必填、原静态枚举、引用范围、规则匹配字段、端点及样例基数等，不执行迁移，不验证生产行为。它假设模型名、规则三元组、样例 CI 与边 ID 各自唯一，前提不成立会中止以避免覆盖记录。若把原始整包放在当前目录，可执行以下命令并另存到全新文件。
4. 阅读 AI-Prompts.md。先将第一轮提示词、原始整包、cmdb-v2.json、audit-result.json 和可选 audit.py 交给可在本地运行脚本的 AI。后续两轮分别需全量明细、真实接口及获批的映射。不得将草案中示意的字段名直接当成数据库列。

~~~sh
python3 audit.py 'cmdb-export(2).json' > local-review.json
~~~

## 核验记录

对本次上传的五份资料核对了整包与拆分文件的业务段。审计脚本已执行并复跑比对。验证了所有模型、规则、属性绑定和选项的映射覆盖，关系目标和方向一致性，以及 HTML 表格行数、JavaScript 语法、基于提取表格数据的选项卡与筛选逻辑。未做浏览器视觉验收、生产数据回放或写入。统计只描述给定快照。
