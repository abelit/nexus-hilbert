# ADR-039：API 访问密钥（AK/SK）与固定目录授权

日期：2026-12-11。状态：实施。

## 背景与决定

同步服务等常驻进程需要长期凭证访问 Nexus Hilbert HTTP API。现有登录要求用户邮箱/密码换 JWT，不适合无人值守进程；现有 IntegrationToken（`ogmcp_<public>.<secret>`）的 audience 固定为 `external-mcp`，只服务外部 MCP。

新增管理员签发的 Access Key / Secret Key（AK/SK），保存在现有 `iam_integration_tokens` 表，`audience=api`：AK 标识凭证，SK 只在创建时展示一次。客户端用 `POST /api/v1/auth/aksk/token` 换取短期 JWT（默认 15 分钟，复用 `JWT.AccessTTL`），再以现有 JWT 中间件访问 manager 与 cmdb；不返回 refresh token，过期后重新交换。

采用该方案的理由：

- 复用一张表、一套生命周期和一套审计，不为机器凭证新建 token 表、第二套 scope 或第二套限流框架。
- audience 隔离：MCP 入口只接受 `external-mcp`，交换端点只接受 `api`，两类凭证不能互相使用；现有 MCP PAT 的创建、列表、鉴权和 scope 语义不变。
- 短期 JWT 让 manager 与 cmdb 继续只依赖共享 JWT secret；CMDB 不需要访问 IAM 表或回调 IAM，维持 ADR-035 的独立进程边界。
- 吊销集中在 IAM；SK 只在交换时经 TLS 传输，不随每次请求出现，避免每请求查库和高频哈希。

机器 JWT 的 claims 固定为 `role=api`、`is_superuser=false`、`kind=api`、`scopes=<AK 签发时授予>`、`token_id=<AK public_id>`，不继承所有者的管理员权限。普通登录 JWT 不写 `kind`，不经过机器 scope 拦截，行为与今天一致。

## 授权面

机器 JWT 只能调用固定路由目录（[`internal/pkg/apiscope/api_catalog.json`](../../internal/pkg/apiscope/api_catalog.json)）中由 `apiscope.MachineCallable` 判定为可调用的操作，未登记路由默认拒绝：

- manager 与 CMDB 目录中的只读操作（`*:read`）。manager 只读默认机器可调用，命中下列管理员、凭据和会话拒绝前缀/子串才排除：`/v1/iam/*`、用户、组织、审计、审批、设置、凭据、webshell、MCP server、Edge enrollment、`/v1/im/*`，以及 `credential`、`system-settings`、`/mcp/servers` 等包含秘密或管理员配置的读取路径。`GET /v1/infra-sync/v1/devices`、`/v1/infra-sync/v1/k8s/clusters`、`/v1/infra-sync/v1/k8s/nodes` 提供基础设施同步快照，使用 `infra-sync:read`，handler 额外拒绝普通用户会话（仅接受 `kind=api` 的机器 JWT），且只返回静态字段与墓碑标记。
- CMDB 只额外开放实例与关系的写操作：`POST/PUT/DELETE /v1/cmdb/instances*` 与 `POST/DELETE /v1/cmdb/ci-relations*`（8 条，使用 `cmdb:write`），以及受控投影批次 `POST /v1/cmdb/projection/v1/batches`（1 条，使用独立 `cmdb:projection` scope，要求同时持有 `cmdb:read` 与 `cmdb:projection`）。投影路由只做声明模型/字段的 upsert 与冲突记录，不含 DELETE，且 handler 额外拒绝普通用户会话（仅接受 `kind=api` 的机器 JWT）。CMDB discovery 凭据、模型/属性管理、IPAM/DCIM、导入、回滚、history 等端点保持不可调用。
- execute 与高危删除、重启、升级（`operator-runs`、`flows run`、edge 执行等）一律不可调用，即使 AK 持有匹配的 scope；CMDB 实例/关系的 DELETE 属于上面的白名单例外，与本条的高危删除不同。
- 只读搜索即使使用 `POST`（如 `POST /v1/cmdb/ci/s`、`POST /v1/cmdb/ci-relations/path/s`）也只要求 `cmdb:read`，不按写操作拒绝。

`integrationauth.Scopes()`（manager 外部 MCP 与 API 共享）包含 `infra-sync:read`；`integrationauth.APIScopes()` 在 `cmdb:read`、`cmdb:write` 之外提供 `cmdb:projection`。

目录共 319 条：manager 295、CMDB 24。控制面是 `apiscope.MachineCallable`：manager 只读默认放行，命中拒绝前缀/子串才拦截；CMDB 写只有显式白名单。AST 覆盖测试（`TestAPICatalogAccountsForEveryStaticRoute`）只保证每个受保护路由被归类到目录或豁免清单，**不保证新增只读路由默认拒绝**；新增 manager 只读路由一旦编入目录即自动机器可调用，必须审查并更新拒绝名单。

## 代价与限制

- v1 不复制 MCP 的审批、幂等键和 `reason` 通道。高危操作仍需通过 MCP 审批链路执行，不能借 AK/SK 绕过；后续若要开放，先设计带审批的通道，再调整 `machine_callable`。
- 删除 AK/SK 行即吊销后续交换，但**已经签发的机器 JWT 在 TTL（默认 15 分钟）内仍然有效**。这与 MCP PAT 每次请求重新校验的行为不同；需要立即失效时应缩短 TTL 或轮换 JWT secret。
- 交换端点按 IP 与 AK 双维度限流，失败统一返回 401（限流 429），避免成为“AK 是否存在 / SK 是否正确”的探测 oracle。
- 失败审计只记录 AK 的 12 位十六进制 SHA-256 指纹（`access_key_fingerprint`），不记录完整 AK/SK；成功交换在日志中记录 owner user_id 与同样的指纹。普通 CMDB CI 历史在 v1 仍以 owner 为 actor；受控投影批次以机器 `token_id`（缺失时回退 `email`）记录批次 `actor` 与 CI 的 `created_by`/`updated_by` 审计标签，AK/SK 本身不进入历史 actor 或日志。
- 本地执行 `make arch-lint` 时因 `go-arch-lint` 工具缺失而跳过，未记为通过；依赖边界仍以 `.go-arch-lint.yml` 为准，由 CI 检查。

## 回滚

新增的 `kind`/`scopes`/`token_id` 是追加 claims，旧二进制仍能验签但**不执行 scope 拦截**。回滚到不识别 scope 的二进制前，必须先吊销所有 `audience=api` 凭证，并等待已签发 JWT 过期：

```sql
-- 确认范围
SELECT public_id, owner_user_id, expires_at FROM iam_integration_tokens WHERE audience = 'api';
-- 吊销
DELETE FROM iam_integration_tokens WHERE audience = 'api';
```

否则回滚后机器 JWT 会按普通用户 JWT 放行，获得超出 AK scope 的权限。若某个
`audience=api` 行在回滚后仍然存在，旧二进制不按 audience 过滤，该行可能被当作
MCP PAT 出现在列表并继续可用；上面的 `DELETE` 是必要的补救，不能只依赖回滚。
`last_used_at` 是 AutoMigrate 追加的可空列，旧数据保持 NULL，回滚无需删除该列或回填。

## 关联

- 设计：[AK/SK 通用 API 认证设计](../superpowers/specs/2026-12-11-ak-sk-api-auth-design.md)
- 前置决策：[ADR-036 Manager 内置、PAT 鉴权的外部 MCP](ADR-036-external-mcp-pat.md)
- CMDB 独立部署：[ADR-035](../adr/ADR-035-cmdb-standalone-service.md)
