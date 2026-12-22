# 外部告警 / 工单源与 CI 监控链接

本说明对应 [ADR-038](../adr/ADR-038-external-observability-sources.md)。Nexus Hilbert 只读查询外部
告警库（nexus-morse）与钉钉 ITSM，查询结果不落库、不做写回；CI 监控链接复用全局 Grafana / Prometheus。
「告警表单映射」是配置功能：定义保存在 Hilbert 自己的库中，由 Morse 主动拉取后投递宜搭，Hilbert 仍不直接写上游。

## 前置条件

- manager 能访问上游地址（morse / ITSM）；至少配置一个可用连接。
- 需要 CMDB 页签时，`nexus-hilbert-cmdb` 已部署，且 manager 配置了 `NEXUS_HILBERT_CMDB_API_URL`。
  没有 CMDB 时，外部告警/工单中心仍可用，只有 CI 关联视图降级。
- Grafana / Prometheus 的地址、认证仍在 **设置 → 集成** 配置；CI 监控页面不重复保存这些凭据。
- **凭据加密**：连接中的 token/username/password 由 `secretbox` 加密。生产环境应设置
  `NEXUS_HILBERT_SECRET_KEY`（未设置时回退到已持久化的 `NEXUS_HILBERT_JWT_SECRET`）。使用开发默认密钥时，
  保存凭据会被拒绝（`secret-key-weak`），这是有意的保护。

## 配置步骤

1. **设置 → 外部数据源**
   - 选择「告警源」或「工单源」，新建连接：`base_url`、`api_path`、方法、认证、超时。
   - 「测试连接」验证未保存草稿；保存后健康状态在列表中定期查看。
   - 新建 **CI 映射**：选择 CI 类型与连接；`field` 行把上游字段映射到 CI 属性（用于识别该 CI），
     `fixed` 行用于限定查询范围。可先「扫描字段」再「预览命中」。
   - 配置 **中心过滤器**：AND/OR 规则、用途（筛选/徽标）、按当前用户身份。同一类型只能有一个
     启用徽标的过滤器。
   - 配置 **展示列**：顺序、可见性、自定义字段与渲染方式；至少保留一列可见。
2. **设置 → 外部数据源 → 告警表单映射**
   - 新建 **binding**：`key`（slug，如 `prod-alerts`）、名称、启用、优先级；匹配规则（receiver 与
     label 条件）；目标（宜搭应用、表单 UUID、默认消息模板）；字段映射（字段 ID、标签、类型、取值来源、
     默认值与必填）；恢复事件动作；展示列。应用、模板、字段类型等选项由 Morse capabilities 自动加载。
   - **样例载荷来源**：编辑器「告警数据源」可从已配置来源获取活动告警并填入 Alertmanager 格式样例：
     平台 Prometheus（设置 → 集成）、已启用的外部 Prometheus 连接（设置 → CI 监控）、配置了
     `NEXUS_HILBERT_ALERTMANAGER_URL` 后的 Alertmanager（`/api/v2/alerts`），以及配置了启用的
     `external_alert` 连接后从 Morse 告警库读取的最新告警（取最近 7 天按入库时间倒序的前 50 条）。
     获取由 Hilbert 后端完成，凭据不下发浏览器；`receiver` 使用当前 binding 的 `match.receiver`，
     Prometheus `state/activeAt` 与 Morse 入库告警都会转换为 Alertmanager webhook 的
     `status/startsAt/endsAt/fingerprint`。仍可填入静态示例或手动粘贴。
   - **预览**：粘贴或获取 Alertmanager webhook JSON 样例后点击「预览」，Hilbert 将草稿 definition 与样例载荷
     转发 Morse 计算并返回逐条 `form_data_json` 或字段错误；预览不落库。未配置 Morse 告警源连接时提示
     先在外部数据源配置连接。样例包含多条告警时，左侧「测试告警选择」默认选中最新一条，可勾选指定告警、
     全选或清空；预览和测试发送均只使用选中的告警。
   - **测试发送**：已发布绑定的编辑器在「预览」旁提供「测试发送」，使用当前样例载荷调用
     `POST /v1/alert-bindings/{key}/test-send`，经 Morse 按已发布版本创建真实宜搭流程实例；未发布绑定禁用。
     发送前二次确认，后端会为每条告警生成新的 16 位 `fingerprint`、将 `startsAt` 设为当前时间、
     `status` 设为 `firing`、`endsAt` 置空并给 `annotations.title` 加 `[测试] ` 前缀，避免幂等跳过并便于识别。
     页面展示宜搭实例 ID、告警 ID、绑定版本与投递状态；匹配规则未命中或投递被跳过时给出明确提示。
   - **草稿与发布**：保存草稿只做结构校验；「发布」做全量语义校验并生成不可变版本，支持「版本」查看与
     回滚。只有已发布版本会进入同步快照；删除 binding 保留版本历史。
   - **默认绑定迁移**：Morse 在首次收到 `initialized=true` 的快照前一直使用旧 `fields_mapping.json` 种子
     （`key=default`、匹配规则为空、启用）。发布任意 binding 后即切换为完全以 Hilbert 快照为准（空列表
     表示不建单）。迁移时先创建并发布 `key=default` 的 binding（应用、表单与字段对齐当前种子），再发布
     其他 binding，避免现有告警表单投递中断。
   - **同步展示列**：在编辑器「展示列」中勾选要派生的字段，确认联邦类型（默认 `external_alert`；仅当该
     binding 确实指向 ITSM 事件表单时才选 `itsm_ticket`），列表点击「同步展示列」只合并 `alert_` 前缀的
     列到 `federation_display_columns`，不改内置列或手工列；`display.columns` 为空时按钮禁用，合并超过
     64 列会报错并列出超出的列。
3. **机器同步（Morse 拉取）**
   - 在 **设置 → 访问密钥** 新建 AK/SK，scope 勾选 `alert-bindings:read`，保存时一次性复制 Secret Key。
   - 在 Morse 配置 `service.alert_bindings`：`hilbert_base_url`、`access_key`、`secret_key`、
     `sync_enabled`、`sync_interval_seconds`。Morse 用 AK/SK 调 `POST /api/v1/auth/aksk/token` 换取短期
     Bearer JWT（默认 15 分钟），再携带 `Authorization: Bearer <jwt>` 轮询
     `GET /v1/alert-bindings/sync`，可用 `If-None-Match: "<revision>"` 在未变更时得到 304。快照包含所有
     已发布 binding（停用的仍返回 `enabled:false`）、`revision` 与 `initialized`，不含宜搭凭据。
   - 删除访问密钥会立即阻止后续交换，已签发的机器 JWT 在过期前仍有效；管理 API 仍需管理员登录。
4. **设置 → CI 监控**
   - 连接管理：**平台内部**连接可在本页配置并启用/停用，配置保存后写回 Settings → 集成 的全局值
     （不新增连接记录）；停用后使用平台连接的链接不再返回仪表盘或活动告警。也可新建 **外部**
     Grafana / Prometheus 连接（地址、认证、TLS），支持测试与健康检查。
     外部凭据由 `secretbox` 加密；被 CI 链接引用的连接不能删除（返回 409）。
   - Grafana 与 Prometheus 各有一张完整卡片：连接、平台内部配置和监控链接在同一张卡片内完成。
   - 链接对话框选择「平台内部」或某个已启用的外部连接。
   - 每个 CI 类型可配置多条链接，按「匹配条件」（CI 实例属性 `eq`/`ne`/`regex`，多条全部满足）和
     优先级（数字越小越先）路由，命中第一条启用的链接；未填条件的链接作为该类型默认兜底，每个
     CI 类型每种 provider 最多一条默认链接。实例未命中任何规则时返回 `no_matching_link`。
   - Grafana：链接 → Dashboard UID / slug / 变量映射 / 原生查询参数；变量映射的来源可选 CI 属性或
     固定值，目标可从所选连接对应看板的变量名中选择，也可手输。深链由浏览器用所选连接的根地址
     组合，变量映射以 `var-<name>=<value>` 传入。原生查询参数直接拼到 URL（如 `theme=dark`、
     `kiosk=1`），来源同样可选 CI 属性或固定值；未配置 `theme` 时监控页签自动传入 Hilbert 当前
     解析后的主题（`light`/`dark`）。`open_mode=embed` 时，CMDB 实例详情一级「监控」页签通过 iframe
     内嵌仪表盘；外部 Grafana 需开启 `allow_embedding=true`，且浏览器需已登录 Grafana 或该
     Grafana 配置匿名 Viewer 只读访问。Grafana 和 Prometheus 链接分别对应实例详情顶部的「监控」和
     「告警」页签，各自独立显示并分别出现在拓扑页签之后。
   - Grafana 内嵌时常用的原生查询参数（在链接「原生查询参数」中按固定值配置即可）：`kiosk=1`
     隐藏顶部导航/侧栏，`_dash.hideVariables=true` 隐藏模板变量行，`_dash.hideTimePicker=true`
     隐藏时间选择与刷新工具条，`_dash.hideLinks=true` 隐藏 dashboard links。Grafana 11.3+ 的
     Scenes Dashboard 中 `kiosk=1` 不再自动隐藏变量和时间工具条，需要同时配置对应的 `_dash.*`
     参数；例如 vserver 可同时配置这四个参数。
   - Prometheus：链接 → 标签映射 + 额外 matcher；标签来源可从 CI 类型属性中选择，目标可从
     Prometheus 标签列表中选择；只展示所选连接匹配的活动告警。固定标签过滤用额外 matcher。
   - 「预览」需要一个真实 CI ID，并返回条件是否命中；CMDB 不可达时允许直接填写数字 CI 类型 ID。
5. **使用**
   - `/alerts` →「外部告警」tab：范围、时间窗、状态/级别/关键字、统计、CSV/JSON 导出。
   - `/tickets`：工单管理 → 事件中心；ITSM 状态按 `form_data.instanceStatus` 过滤。
   - CMDB 实例详情：有外部告警/工单映射时出现「外部告警 / 事件」页签；有 Grafana 链接时出现「监控」
     页签，有 Prometheus 链接时出现「告警」页签。
   - 告警表单映射发布后，Morse 定时同步；展示列同步后在外部告警/工单列表中按所配置的 `alert_` 列展示。

## 只读与降级语义

- 上游错误返回可读错误（502 `upstream`），不会伪装成空列表。
- `cmdb_unavailable` / `not_configured` / `no_mapping` / `no_ci_value` /
  `connection_unreachable` / `unbound` 在界面分别渲染；统计中单个分面超时显示 `—`，不是 0。
- 「我的告警/工单」会把当前账号的 IAM 身份值发给上游作为过滤条件；它是便利视图，不是访问控制。
- 告警表单映射的预览/能力复用默认启用的 `external_alert`（Morse）连接：无连接返回 409
  `morse_connection_not_configured`，上游错误 502 `morse_upstream_error`，超时 504 `morse_timeout`，
  预览字段错误 400 原样透传；能力列表缓存 60 秒，刷新失败回退上次结果。

## 验证

- `GET /healthz`、`/readyz`、`/metrics` 由 manager/CMDB 现有端点提供；新增指标
  `federation_upstream_requests_total{kind,outcome}` 与
  `federation_upstream_query_duration_seconds{kind}`。
- 连接健康：设置页的健康列，或 `GET /v1/federation/connections/health?kind=...`。
- 上游不可达时，删除/停用连接可立即让中心返回 `not_configured`。
- 告警表单映射：`GET /v1/alert-bindings/sync` 应返回 200（带 `ETag`）或 304；管理路由仅管理员可调用，
  机器凭证无 `alert-bindings:read` scope 时返回 403。

## 不包含

- 不导入 Cantor 的 `common_data` 配置；需要重新录入。
- 不提供 Grafana 反向代理或多连接；`open_mode=embed` 只通过前端 iframe 直接加载所选连接的地址，
  不代管 Grafana 登录态。
- 不回写上游（无 ack/关闭），不做本地告警/工单同步；这些需要单独的 ADR。
- 不在 Hilbert 保存宜搭凭据；binding 只引用 Morse 配置中的 `target.app` 名称。
