# AK/SK 通用 API 认证设计

日期：2026-12-11

## 意图

同步服务（`nexus-laplace-consul`）等机器客户端需要用长期凭证访问 Nexus Hilbert 的
API。现有登录方式要求用户邮箱/密码换 JWT，不适合常驻进程；现有 IntegrationToken
（`ogmcp_<public>.<secret>`）只服务外部 MCP，audience 固定为 `external-mcp`。

本次新增面向 API 的 **Access Key / Secret Key（AK/SK）**：在设置页生成，AK 用于
标识，SK 仅创建时展示一次；客户端用 AK/SK 换取短期 JWT，再以现有 JWT 访问 API。
凭证的存储、吊销、审计复用现有 IntegrationToken 表和 ADR-036 的固定路由目录模式。

首个使用方是 Consul 同步服务，但设计面向通用 API 访问，按 scope 授权。

## 目标

- 管理员可在设置页创建、查看、更新、吊销 AK/SK。
- AK/SK 可换取短期 JWT（默认 15 分钟，复用 `JWT.AccessTTL`），不返回 refresh token。
- 换取出的 JWT 携带 `kind=api` 和签发时授予的 scopes，不能获得所有者之外的权限。
- 机器 JWT 只能访问固定路由目录中、且 scope 允许的接口；未登记路由默认拒绝。
- v1 机器授权面 = 所有模块中经过审阅的只读 API + CMDB 实例/关系写；不授予
  execute、删除、重启、升级等高危写。
- 普通用户登录 JWT 完全不受影响。
- 现有 MCP PAT 的创建、列表、鉴权、scope 语义不受影响。

## 非目标

- 不做 OAuth / OIDC / mTLS。
- 不做每请求 HMAC 签名（方案 C）；SK 只在换取 JWT 时通过 TLS 传输。
- 不做多租户隔离；沿用当前单部署、管理员签发模型。
- 不改 Consul 同步服务的业务逻辑；该服务只消费交换端点和 JWT。
- 不复刻 MCP 的审批、幂等键和 `reason` 流程；v1 用“只读 + CMDB 写”的授权面
  避开需要这些保护的高危操作。

## 反目标

- 不把 SK 明文存库、写日志或回显到列表接口。
- 不让 AK/SK 换取出的 JWT 继承所有者的 `IsSuperuser` 或 `role=admin`。
- 不让机器 JWT 调用 AK/SK 管理、MCP PAT 管理、登录/刷新或审批决定入口。
- 不让机器 JWT 绕过 MCP 的审批、幂等键、`reason` 和 `WritesEnabled` 直接执行
  高危动作（`operator-runs`、`flows run`、删除、重启、升级等）。
- 不为 AK/SK 新建第二套 token 表、第二套 scope 体系或第二套限流框架。

## 约束

- 架构边界：`internal/pkg/**` 不得 import 任何 BC；CMDB 与 IAM 不能互相 import
  （`.go-arch-lint.yml`）。因此 AK/SK 校验只能发生在 IAM，CMDB 只校验 JWT。
- CMDB 是独立二进制，只信任 `auth.Middleware(signer)`；它不访问 IAM 表。
- 现有 JWT secret 由 manager 与 cmdb 共享；新增 claims 必须向后兼容。
- 数据库变更由 GORM AutoMigrate 管理；新增列必须对 MySQL/SQLite 和旧数据兼容。
- 设置页仅管理员可见（`SettingsLayout` 已有 gate）。
- 前端必须复用 `web/src/components/ui/` 与 `.og-*` 样式，文案走 `tr()`。

## 方案取舍

考虑过三种认证流：

- **A. AK/SK 换取短期 JWT（采用）**：IAM 校验 AK/SK，签发带 `kind`/`scopes` 的
  短期 JWT；CMDB 与 manager 继续用现有 JWT 中间件。SK 不随每次请求传输；CMDB
  零 IAM 依赖；限流、审计、吊销集中在 IAM。代价是需要新增交换端点并扩展 claims。
- **B. 每请求直传 AK/SK，CMDB 直接校验**：客户端简单，但 CMDB 必须访问 IAM 表或
  回调 IAM，破坏域边界；每请求查库/哈希成本高；SK 暴露面更大。未采用。
- **C. HMAC 签名（类 SigV4）**：SK 永不上线、可防重放，但 CMDB 仍需持有验签能力，
  时钟偏差、调试和客户端实现成本最高；当前收益不足以抵消复杂度。未采用。

scope 的落点也考虑过两种：

- 按方法粗粒度映射（GET=read、POST/PUT=write）：实现简单，但无法区分只读的
  `POST /ci/s` 搜索、`POST /path/s` 等，且难以覆盖 `execute` 类动作。
- **复用固定路由目录（采用）**：ADR-036 已经为外部 MCP 维护了一份经审查的
  方法/路由/scope 清单（`api_catalog.json`，289 个操作）。把它提升为共享包，
  补上 CMDB 操作，作为机器 JWT 的唯一授权目录。未登记路由默认拒绝；新增路由
  必须显式归类。代价是要做一次目录搬迁，收益是授权面可审计、可测试、不漂移。

授权面还考虑过“完全通用”：

- **完全通用**：允许目录内所有 scope，包括 execute 和删除。它最贴近“通用 API”
  的字面意思，但现有 HTTP 路由不经过 MCP 的审批、幂等和 `WritesEnabled` 流程，
  `Role="api"` 可以直接执行 `operator-runs`、`flows run`、删除等动作。未采用。
- **只读 + CMDB 写（采用）**：只读覆盖所有模块中机器可调用的操作；写只开放
  CMDB 实例/关系。execute、删除、重启、升级等高危操作留给后续带审批的通道。

因此目录需要区分“机器可调用”与“仅管理员/高危”两类，设置页也只展示前者。

## 设计

### 1. 凭证模型

复用 `iam_integration_tokens`（[integration_token.go](../../../internal/iam/model/integration_token.go)）：

| 字段 | 用途 |
|---|---|
| `public_id` | AK 主体，32 位十六进制；对外展示为 `ak_<public_id>` |
| `secret_hash` | `SHA-256(SK)`；SK 为 32 字节随机数的十六进制（64 字符） |
| `owner_user_id` | 创建者；沿用 `owner()` 的 admin + active 校验 |
| `name` | 展示名 |
| `audience` | `external-mcp`（现有）或 `api`（新增） |
| `scopes_json` | 授予的 scope 列表 |
| `expires_at` | 可空；默认永久（用户选择），到期后交换失败 |
| `revoked_at` | 兼容旧吊销；删除行即吊销 |
| `last_used_at` | **新增列**，成功交换时更新，便于审计和清理 |

AK/SK 与 MCP PAT 共用表，但 audience 隔离：

- MCP 列表/鉴权只处理 `external-mcp`。
- AK/SK 列表/交换只处理 `api`。
- 两类凭证不能互相使用；MCP 入口拒绝 `api` audience，交换端点拒绝
  `external-mcp`。

SK 使用 SHA-256 而不是 argon2id：SK 是 256 位随机值，不存在字典/暴力空间；
这与 ADR-036 对 PAT 的处理一致，也避免每次交换付出慢哈希成本。

### 2. 交换端点

`POST /api/v1/auth/aksk/token`（public，与 login/refresh 同级）

请求：

```json
{"access_key": "ak_<public_id>", "secret_key": "<64 hex>"}
```

响应：

```json
{"access_token": "<jwt>", "token_type": "Bearer", "expires_in": 900}
```

行为：

1. 按 IP 与 AK 双维度限流（复用 loginThrottle 的模式）；认证失败统一返回 401，
   触发限流返回 429。
2. 去掉 `ak_` 前缀后按 `public_id` 查行；只接受 `audience=api`。
3. 校验 `revoked_at`、`expires_at`、owner 仍为 active admin。
4. `subtle.ConstantTimeCompare` 校验 `SHA-256(secret_key)`。
5. 更新 `last_used_at`（有界上下文，失败只记日志，不影响签发）。
6. 用 `signer.SignAccess` 签发 JWT：`UserID`/`Email` 取 owner，`Role="api"`，
   `IsSuperuser=false`，`Kind="api"`，`Scopes=<token scopes>`，
   `TokenID=<public_id>`，TTL 用 `JWT.AccessTTL`。
7. 审计成功/失败；成功记 info 日志，失败审计 payload 只含 AK 的 12 位十六进制
   SHA-256 指纹（`access_key_fingerprint`），不记完整 AK/SK。

不返回 refresh token：客户端在过期后重新用 AK/SK 交换即可；这样长期凭证只有
AK/SK 一份，不会在客户端落第二个可续期秘密。

### 3. JWT claims 与上下文

扩展 [jwt.go](../../../internal/pkg/auth/jwt.go) 的 `Claims`：

```go
Kind    string   `json:"kind,omitempty"`     // 空=用户登录；api=机器凭证
Scopes  []string `json:"scopes,omitempty"`   // 仅 kind=api 使用
TokenID string   `json:"token_id,omitempty"` // 仅 kind=api：AK 的 public_id
```

`auth.Middleware` 在写入 `tenantctx.Tenant` 的同时，把完整 claims 放入请求
上下文（新增 `auth.WithClaims` / `auth.ClaimsFrom`）。不把 `Scopes` 放进
`tenantctx.Tenant`，因为它是可比较结构，加入切片会破坏现有测试和用法。

`TokenID` 只用于审计归因：`authscope` 拒绝日志带 AK 的 public_id，便于区分
“管理员本人”与“该管理员的 AK”。交换成功/失败日志不写 public_id，只写 AK 的
12 位 SHA-256 指纹（见 §7）。CMDB 的 CI 历史在 v1 仍以 owner 为 actor；把 AK
写进历史 actor 需要单独的语义设计，不在本次范围。

普通登录令牌不设置 `kind`/`scopes`，行为与今天完全一致。

### 4. 路由目录与拦截

把 `internal/manager/server/externalmcp/api_catalog.json` 提升为
`internal/pkg/apiscope/api_catalog.json`，由 `internal/pkg/apiscope` 提供：

共享包保留目录的**完整记录**（含外部 MCP 需要的 `description`、`query`、
`body_schema`、`source`），对外提供 slim 视图：

```go
type Operation struct {
    ID, Service, Module, Method, Path, Scope string
    // description/query/body_schema/source 等完整记录也保留在 Operation 上
}
func Lookup(service, method, routePattern string) (Operation, bool)
func MachineCallable(op Operation) bool
func MachineScopes() []string // 只返回至少有一个 MachineCallable 操作的 scope
```

- `service` 区分 `manager` 与 `cmdb`；`manager` 条目沿用现有 289 个操作，
  `cmdb` 条目新增 23 条（CI 搜索/实例/关系/类型等）。CMDB 的 history 等不开放
  路由记录在 `api_exclusions.json`，不进入目录。
- 外部 MCP 继续使用同一份目录里的完整记录（只取 `manager` 且路由存在的条目），
  不复制第二份 JSON。
- `machine_callable` 不是目录字段，而是 `apiscope.MachineCallable(op)` 的判定：
  - `manager`：`*:read` 操作默认可调用，除非路径命中管理员/凭据拒绝前缀或子串；
  - `cmdb`：所有 `cmdb:read` 操作可调用；`cmdb:write` 仅在 `cmdbMachineWrites`
    显式白名单内的 8 条实例/关系写可调用。
  execute、删除、重启、升级等高危写，以及 discovery 凭据、模型/属性管理等
  管理员端点，因不在上述范围而不可调用。
- 新增 `cmdb:read` / `cmdb:write` 到 `integrationauth.APIScopes()`；
  `integrationauth.Scopes()`（MCP）保持不变，避免 MCP UI 出现无法使用的 CMDB 权限。
  `cmdb:write` 的机器可调用面仅限实例与关系写。
- 新增 `internal/pkg/authscope` 中间件：

```go
func Middleware(service string, log *slog.Logger) func(http.Handler) http.Handler
```

规则：

1. `auth.ClaimsFrom` 无 claims 或 `Kind != "api"` → 放行（普通用户 JWT）。
2. 取 `chi.RouteContext(ctx).RoutePattern()`（必要时去掉 `/api` 前缀），
   在 `apiscope` 中查找 `method + route`。
3. 未登记，或 `apiscope.MachineCallable(op)` 为 false → 403。这天然挡住 AK/SK 管理、
   MCP PAT 管理、`/v1/auth/*`、审批决定和所有高危写入口。
4. 只读操作要求 `module:read`；写入/删除/执行操作要求 `module:read` +
   `module:<action>`（与现有 `apiOperation.scopes()` 一致）。
5. 缺少 scope → 403；拒绝原因只记日志，不回显 scope 细节。

挂载点：

- manager：`cmd/nexus-hilbert/http.go` 的 `protected` group，紧跟
  `auth.Middleware(signer)` 之后。
- cmdb：`cmd/nexus-hilbert-cmdb/app.go` 的 `protected` group，同样紧跟
  `auth.Middleware(signer)` 之后。

由于 `manager` 只读默认放行，**新增 manager 只读路由一旦编入目录就会自动成为
机器可调用**；真正的控制面是 `apiscope.MachineCallable` 中的拒绝前缀/子串，以及
CMDB 写白名单，新增路由必须审查并更新这些名单。覆盖测试扩展现有的 AST 静态扫描
（`TestAPICatalogAccountsForEveryStaticRoute`）到 CMDB 路由，断言每个受保护路由
要么在目录中、要么在显式豁免清单中；它保证路由被归类，**不保证新增只读路由默认
拒绝**。不重构 manager 的运行时装配。

### 5. 设置页与管理 API

新增 IAM 管理 API（protected，沿用 `TokenHandler` 的 admin 归属校验）：

| 方法 | 路由 | 说明 |
|---|---|---|
| GET | `/v1/iam/access-keys` | 列出当前管理员的 AK（不返回 SK） |
| POST | `/v1/iam/access-keys` | 创建，返回 `{item, access_key, secret_key}` |
| PUT | `/v1/iam/access-keys/{id}` | 更新名称、scopes、过期时间 |
| DELETE | `/v1/iam/access-keys/{id}` | 吊销 |

- scopes 校验分两层：handler 用 `apiscope.MachineScopes()` 收窄到至少有一个
  机器可调用操作的 scope（否则 400），usecase 再用 `integrationauth.APIScopes()`
  校验 audience 契约；设置页只展示 `apiscope.MachineScopes()`，避免展示
  “授了也永远 403”的权限。
- 创建响应中的 `secret_key` 仅此一次；列表永不返回。
- 默认 `expires_at=null`（永久，用户选择）；可指定未来时间。
- 默认勾选 `cmdb:read`，与首个使用方（Consul 同步）对齐。
- 复用 `integrationtoken.Usecase`，按 audience 参数化；新增
  `AuthenticateKey(ctx, ak, sk, audience)` 与 `TouchLastUsed`。

前端新增独立设置页：

- `web/src/pages/settings/AccessKeys.tsx`
- `web/src/api/accessKeys.ts`
- `SettingsLayout` 侧栏新增“访问密钥 / Access keys”项
- `App.tsx` 新增 `/settings/access-keys` 路由
- 创建弹窗：名称、scope（按资源 × 动作勾选，默认 `cmdb:read`）、过期时间
  （默认永久）；创建成功后展示 AK/SK 与复制按钮，提示 SK 只显示一次
- 列表：AK、名称、scopes 摘要、创建时间、过期时间、最近使用、吊销
- 复用 `Card`/`Modal`/`Input`/`Checkbox`/`Chip`/`PaginationFooter` 和 `tr()`

### 6. 兼容、迁移与回滚

- `last_used_at` 由 AutoMigrate 增加，可空，不要求回填；旧数据保持 NULL。
- 现有行 `audience=external-mcp`；新行 `audience=api`。MCP 列表与鉴权按
  audience 过滤，旧行行为不变。
- 旧二进制不认识 `kind`/`scopes` claims：JWT 仍可验签；旧 manager/cmdb
  不执行 scope 拦截。因此**回滚前必须吊销已签发的机器 AK/SK**，避免回滚后
  机器 JWT 获得普通用户权限。设计文档和发布说明都要写明这一点。
- 新增 claims 是追加字段，旧客户端无感。
- 删除 AK/SK 行即吊销；已签发 JWT 在 TTL（默认 15 分钟）内仍有效，
  与现有 PAT 的“删除后重新校验”行为差异需在文档中说明。

### 7. 安全与可观测性

- 交换端点：IP + AK 限流、通用错误、恒定时间比较、TLS。
- 审计事件：`access_key_create` / `access_key_update` / `access_key_delete`
  / `access_key_exchange_failed`；成功交换记 info 日志。`access_key_*` 生命周期
  事件带 AK 的 public_id；`access_key_exchange_failed` 的 payload 只带 12 位
  SHA-256 指纹（`access_key_fingerprint`），日志同样只记该指纹，不记完整 AK/SK。
- 机器 JWT 访问未登记或 `apiscope.MachineCallable(op)` 为 false 的路由时返回 403，并记录
  `token_id`、`method`、`route`；不记录 scope 明细。
- `last_used_at` 用于识别长期未用凭证；设置页展示，便于清理。
- SK 不进入日志、审计 payload、错误信息或列表响应。
- 机器 JWT 的 `Role="api"` 使现有 `requireAdmin` 自动拒绝；scope 中间件
  再按目录限制。未登记路由对机器 JWT 默认拒绝。
- Prometheus 不新增高基数 label；本次未新增专用交换计数指标，交换结果通过审计
  事件与 info/warn 日志观测。

## 验证

- `integrationtoken`：audience 隔离、创建/列表/更新/删除、正确 SK、错误 SK、
  过期、吊销、`last_used_at`、MCP 与 API 凭证互不通用。
- `auth`：claims 上下文、旧 JWT 无 kind 的行为、机器 JWT 的 kind/scopes 传递。
- `apiscope`：目录查找、读写 scope 组合、只读 POST 搜索、`machine_callable`
  过滤、未登记默认拒绝；扩展现有 AST 覆盖测试到 CMDB。
- `authscope`：机器 JWT 只读允许、CMDB 实例/关系写允许、缺少 scope 拒绝、
  `MachineCallable` 判 false 拒绝、execute/删除/高危写即使 scope 匹配也拒绝、
  普通 JWT 放行。
- 交换端点：成功、401、限流、过期、吊销、owner 被禁用、audience 错误；
  签发 JWT 带正确 `kind`/`scopes`/`token_id`。
- CMDB：`cmdb:read` 可搜索/读实例；`cmdb:write` 可写实例/关系，但仍不能
  访问 discovery 凭据和模型管理；普通用户 JWT 不受影响。
- Web：创建显示 SK 一次、复制、校验、吊销确认、加载/空态/失败；`npm test`、
  `npm run build`、`npm run lint`；视觉验收按设计规范在 390/768/1280/1920px
  和 light/dark 下截图。
- 依赖边界：`make arch-lint`。
- 文档：更新 ADR/设计说明，写明回滚前吊销 AK/SK 的限制。

## 留给实施

- `machine_callable` 由 `apiscope.MachineCallable(op)` 按函数规则判定，而不是目录里的
  逐条标注字段：manager 的 `*:read` 默认机器可调用，命中管理员/凭据拒绝前缀或子串才
  拒绝；CMDB 的 `cmdb:read` 可调用；`cmdb:write` 仅限 `cmdbMachineWrites` 显式白名单内
  的实例/关系写。未登记到目录的路由默认拒绝，只读 POST 必须归为 `:read`。
- 该函数规则意味着新增 manager 只读路由一旦编入目录就会自动成为机器可调用；新增路由
  必须审查并更新拒绝前缀/子串与 CMDB 写白名单，不能依赖“未标记即拒绝”。
- 交换端点的具体限流参数（参考 loginThrottle）。
- 设置页 scope 分组与默认勾选的最终呈现。
- 后续若要开放 execute/高危写，先设计审批与幂等通道，再调整
  `machine_callable`；不在本次变更中预留例外。
