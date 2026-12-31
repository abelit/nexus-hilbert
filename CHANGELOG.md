# Changelog

本文件记录 ongrid 各版本的主要变更。最新在上。

## Unreleased

### 品牌迁移

- 产品品牌从 Ongrid 迁移为 Nexus Hilbert（v0.23.0）；旧环境变量、旧路径、旧协议与旧存储键在 N-1 窗口内继续可读。
- 首个改名版本要求 Edge 重跑安装脚本跨过服务名/路径边界；Release 支持 GitHub 与客户本地 RustFS 双目标。

### 修复

- 统一 Host 持久身份与当前 Edge 安装关联；重装保留设备及可观测历史，旧安装不能抢占当前绑定。
- 主机工具统一为 `get_host_summary`、`rank_hosts`、`find_outlier_hosts`，区分 Agent runtime 与 Edge 二进制版本。
- metrics 插件按采集目标分别跟踪 scrape/push 错误，恢复后清除对应 `last_error`。

## v0.30.0 (2026-12-31)

本版本新增 Windows legacy 系统支持，并完善登录认证、告警中心与上游同步修复。

### 新增
- Windows Edge legacy 支持扩展到 Windows Server 2008 R2 SP1 / Server 2012 / Server 2012 R2：安装器与 Manager 按 NT 版本自动选择 legacy 变体（明确拒绝 Server 2008 非 R2）；legacy 插件由 Go 1.20.14 从固定源码构建（windows_exporter 0.24.0、OTel Collector 0.94.0 最小发行版、mysqld_exporter 0.15.1、postgres_exporter 0.15.0、redis_exporter 1.66.0），发布附件、manifest 与分发脚本按变体携带 legacy 插件；Windows 安装提示文案同步更新。6.x 实机验收仍待补充。
- 登录新增 AI Brain 风格登录页、滑块验证码与 TOTP 二次验证；支持系统主题循环切换与语言标记切换。
- 告警中心补齐案例调查策略与自动调度、优先级裁决与幂等、报告证据与恢复隔离、反馈等能力。

### 优化与修复
- 同步上游修复：ToolSearch 授权范围、企业微信双向机器人、创建时保留显式 false 标记、托管页面打印/PDF、告警管线范围保存、Elasticsearch 数值时间戳解析、工具参数引号整数、技能审计与操作结果列宽、Kubernetes ServiceAccount token 轮换、设置缓存失效等。
- 构建镜像对齐 Go 1.26，修复 MySQL TOTP schema。

### 升级注意
- Windows 安装器按系统版本自动选择 modern/legacy 变体；部署 2008 R2 SP1 / 2012 / 2012 R2 时需发布并重新暂存包含 legacy 插件的 Edge 附件，Server 2008 非 R2 不再支持。
- 发布版本元数据已同步至 `VERSION` 与各语言 README 安装示例。

## v0.29.0 (2026-12-26)

本版本围绕 CMDB 模型图谱、架构层级与模型配置体验。

### 新增
- CMDB 架构层级后端可配置：模型 `layer` 字段、层级字典表 `c_ci_type_layers` 与 `/api/v1/cmdb/ci-type-layers` 接口，支持新增、编辑名称、删除（仍被模型引用时拒绝）、排序以及浅色/深色主题颜色配置；首次启动初始化 `L1–L7`、`G`、`O`、`X` 十个内置层级，启动迁移仅回填历史模型未设置的层级。
- 模型配置页新增“架构层级”管理弹窗和动态层级目录；模型关系、关系视图、实例链路与资源拓扑支持按架构层级展示、分层图例和完整分层链路图，模型表单可直接选择已配置层级。
- 模型配置列表支持“按分组显示 / 按层级显示”；模型配置列表与模型详情页左侧模型树支持“分组 / 层级”导航切换，所选模式跨页面持久化。
- 按 AIOps 模型图谱最佳实践统一 CMDB 模型、属性与关系配置，新增示例数据 `--import-examples` 导入与校验；将旧 `service`、`app_cluster`、`app_instance` 数据及 `DEPENDS_ON`、`HAS_BELONGING`、`COVERS`、`MANAGES`、`CONNECTS_TO` 等关系迁移到 `business_service`、`application_service`、`service_catalog`、`deployment_group`、`service_instance`，迁移脚本支持 dry-run、幂等重跑和回归测试，记录见 `docs/design/CMDB-AIOps-Design/service-deployment-migration.md`。
- 新增模型层级配置、层级字典管理、迁移路径及前端展示的单元测试、前端测试和真实浏览器深浅主题截图回归。

### 优化与修复
- 模型配置操作列的启用/停用按钮改为随主题变化的语义色与播放/暂停图标，悬停增加浅底反馈。
- 模型卡片与模型关系卡片的高饱和蓝紫渐变图标底改为浅色/深色主题自适应玻璃底，关系表格中的模型图标统一为无底样式。
- 补充 CMDB 模型与属性文档路径修复，更新模型层级和分层展示文档。

### 升级注意
- 启动时通过 GORM AutoMigrate 创建 `c_ci_type_layers` 并扩展模型层级字段，无需手工执行 SQL；既有模型层级为空时按字典回填，不覆盖已配置值。
- 仍被模型引用的架构层级不能删除，需先在模型配置中调整模型层级。
- 发布版本元数据已同步至 `VERSION` 与各语言 README 安装示例。

## v0.9.0 (2026-06-27)

大版本：统一任务抽象、MCP 客户端、AI 助理写权限治理，外加一整轮工作流编排与可观测打磨。

### ⚠️ 升级注意（行为变化）
- **AI 助理写操作开关现在默认「关闭」**（fail-safe）。升级后助理出厂为**只读**——写 / 变更 /
  执行类工具（云端命令、应用配置、安装扩展、发送消息、派发子任务、主机命令）都不暴露给模型。
  管理员在 **设置 → 助理** 显式开启才允许写操作；开启后主机命令（host_bash）会以无限制方式
  在边端执行（绕过命令安全策略），界面有醒目警示。**例外**：`serve_page`（托管只读网页）始终
  可用，不受写开关限制。
- 数据库迁移为**纯增量**（新增 `tasks` 表 + `flows`/`mcp_servers`/`approvals`/`secrets` 等新表
  + `reports.task_id`/`run_id` 两列），不破坏存量数据；已实测 v0.8.x → v0.9.0 迁移零报错。

### 新增
- **统一任务抽象**（HLD-022）：「任务」成为生成的统一入口——定时报告（recurring）+ **一次性
  任务**（oneoff，建即生成）同列；产物按 `task_id` 反向归属任务，任务详情总览其全部产物。
  「立即生成 / 新建定时任务」合并为单个「新建任务 ▾」下拉。生成动作全部归任务侧，产物页只读。
- **MCP 客户端**（HLD-018）：ongrid 作为 MCP client 接入外部 MCP server（Streamable HTTP）；
  工具自动发现并进入 chat toolbag + 工作流调色板（`mcp__<server>__<tool>`）。**认证**采用
  「命名凭证 + 请求头模板」静态注入（Bearer / API-Key 等），凭证加密存 secrets 库、运行时进程内
  解密、从不经 API 序列化；`trusted` 标志独立于认证，只决定同步直跑 vs 走审批。
- **Agent 写权限总闸**（设置 → 助理）：一键控制 chat 助理全部写权限；开启后 host_bash 旁路
  边端 cmdpolicy（无限制执行），有审计 WARN 日志。
- **产物中心**：「产物」页标签栏区分**页面** / **报告**；卡片缩略图、来源标记、私有默认 +
  显式 TTL 分享链接、新标签页完整打开。
- **工作流编排**：自然语言一句话生成工作流（AI，且自动给节点命名）、HTTP Request 节点、Agent
  节点 persona 下拉、按字段上游变量选择器、节点抽屉分区、工具参数类型自动纠偏（n8n/Dify 风格）。
- **内置技能**：`serve_page`（HTML → 可分享内网网页）、`send_notification`（发飞书 / 钉钉）。
- **技能页**：以技能为中心重排、合并 MCP、可折叠分组、本地化 Class 徽章与工具名。
- **首页 / 对话**：换行统一 **Shift+Enter**（跨平台）、输入框 `@` 调出设备 / 资源。
- **告警**：`alert_fired` 触发器在事件**重新打开**时也触发（不止新建）。
- **工具**：`get_edge_summary` 省略 `device_ids` 即汇总**全部边端**（最多 16），「巡检所有设备」
  无需先查清单。

### 修复 / 体验
- 工作流运行**失败时把错误顶到顶部横幅**（不再只埋在侧栏节点明细）。
- 运行记录里节点显示**有意义的名字**（name → 工具名 → 类型 兜底），不再是 a/b/c/d；serve_page
  节点直接给出**「打开生成的页面」链接**。
- 边端 traces 上报 TLS 自签证书校验失败（支持 skip-verify）。
- 晚注册的工具重新并入工作流调用器；coordinator 桩去重避免工具重名导致 chat 崩溃；助理遇未知
  工具调用自愈续跑。
- 大量浅色模式 UI 对齐与配色修复；输入框聚焦样式统一。

### 性能 / 内部
- 报告卡缩略图**懒加载**（进视口才拉详情）。
- 清理无用的「页面→任务」关联代码路径。
