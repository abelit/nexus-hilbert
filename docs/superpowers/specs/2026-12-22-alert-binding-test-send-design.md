# 告警表单映射页面测试发送设计

## 目标

在「告警表单映射」编辑器中提供一个从页面直接验证真实宜搭写入的测试功能：使用当前样例载荷，通过已发布绑定调用 Morse 创建真实宜搭流程实例，并展示实例 ID 与投递状态。现有「预览」保持不变（只计算映射，不写宜搭）。

## 方案

### 方案 A：Hilbert 代理调用 Morse 现有绑定建单接口（采用）

- Hilbert 新增管理员接口 `POST /v1/alert-bindings/{key}/test-send`，复用已配置的 `external_alert`（Morse）连接调用
  `POST /api/v1/webhook/dingtalk/yidaflow/instances/{key}`。
- 后端校验绑定存在且有已发布版本（`active_version > 0`），否则返回明确错误；测试使用 Morse 已同步的已发布版本，不测试未发布草稿。
- 后端将样例载荷转换为带测试标识的告警后再发送：每条告警生成新的 16 位十六进制 `fingerprint`、`startsAt` 改为当前时间、`status` 改为 `firing`、`endsAt` 置为哨兵值、`annotations.title` 加 `[测试] ` 前缀（载荷顶层 `status=firing`），避免真实告警被 Morse 幂等跳过，并让宜搭单据可识别。
- 校验载荷为合法 Alertmanager webhook JSON 对象且包含至少一条告警；返回 Morse 投递结果（`alert_id`、`form_instance_id`、`notify_status`、`binding_key`、`binding_version`）。记录审计事件。
- 前端在「预览」旁增加「测试发送」按钮，点击后二次确认，说明会创建真实宜搭测试单及测试标识处理；确认后调用新接口并展示实例 ID/状态/错误。未保存或未发布时禁用并提示先保存/发布。

### 方案 B：Morse 新增草稿测试接口（未采用）

- 由 Morse 接受内联 definition + payload 直接建单，可测试未发布草稿；但需要修改并部署 Morse、扩大协议和外部写入风险，不适合本轮小功能。

## 接口

`POST /v1/alert-bindings/{key}/test-send`（管理员）

请求：`{"payload": <Alertmanager webhook JSON>}`

响应：`{"binding_key": "...", "binding_version": N, "results": [{"alert_id": "...", "form_instance_id": "...", "notify_status": "success|failed", ...}]}`

错误沿用现有 Morse 错误映射（409 未配置/未发布、502 上游失败、504 超时、400 请求或映射错误）。

## 非目标

- 不测试未发布草稿；不修改 Morse 协议。
- 不自动删除宜搭测试单；测试单在宜搭中保留，标题带 `[测试]`。
- 不改变现有预览逻辑和绑定同步协议。

## 验证

- Go 单元测试：测试载荷转换（新 fingerprint、startsAt、firing、[测试] 标题）、未发布拒绝、转发路径与响应解析、HTTP 路由错误映射。
- 前端测试：按钮启用条件、二次确认、请求体、成功展示实例 ID、失败展示错误。
- 文档更新 `docs/install/federation-sources.md`；前端构建与 lint；按要求完成真实浏览器浅/深主题截图验收。
