# AK/SK 通用 API 认证 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 Nexus Hilbert 增加管理员签发的 AK/SK 凭证，使其可换取短期 JWT，并按固定路由目录授予“只读 + CMDB 实例/关系写”的通用 API 权限。

**Architecture:** 复用 `iam_integration_tokens`（`audience=api`），在 IAM 增加 AK/SK 交换端点与设置页管理 API；JWT 增加 `kind/scopes/token_id`，manager 与 cmdb 在两个受保护路由组上挂同一个 `authscope` 中间件；中间件以从外部 MCP 提升出来的固定路由目录为准，未登记或非 `machine_callable` 的路由对机器 JWT 默认拒绝。

**Tech Stack:** Go（chi、GORM、JWT）、React/TypeScript、Vitest、Tailwind/shadcn 派生组件。

**Spec:** `docs/superpowers/specs/2026-12-11-ak-sk-api-auth-design.md`

## Global Constraints

- 从 `main` 创建分支 `feat/api-access-keys`；不直接推送或 force push `main`。
- 不新增第三方 Go/前端依赖。
- SK 只存 SHA-256，只在创建响应出现一次；不得进入日志、审计 payload、列表响应或错误信息。
- 机器 JWT 的 `role` 必须是 `api`，`is_superuser=false`；不得继承所有者的管理员权限。
- 机器授权面只包含：所有模块中 `machine_callable` 的只读操作 + CMDB 实例/关系写。execute、删除、重启、升级等高危写一律不可用。
- 普通用户 JWT（无 `kind`）不经过 scope 拦截，行为与今天一致。
- 现有 MCP PAT 的 audience 仍是 `external-mcp`；新增凭证 audience 为 `api`，两者不能互相使用。
- 数据库变更只通过 GORM AutoMigrate；新增列必须可空、对旧数据兼容。
- 架构边界以 `.go-arch-lint.yml` 为准；`internal/pkg/**` 不得 import 任何 BC。
- 用户文案使用 `tr('中文', 'English')`；复用 `web/src/components/ui/`，不新建组件库。
- 每个任务结束提交一次；commit 标题用英文 Conventional Commits。

## Review Focus

- **只读 POST**：`POST /v1/cmdb/ci/s`、`POST /v1/cmdb/ci/search`、`POST /v1/cmdb/ci-relations/path/s` 只要求 `cmdb:read`，不能被当成写操作拒绝。
- **CMDB 高危面**：持有 `cmdb:write` 的机器 JWT 仍不能访问 discovery 凭据、模型/属性管理、IPAM/DCIM 写、导入、回滚等路由。
- **普通用户不受影响**：没有 `kind` 的登录 JWT 在 manager 与 cmdb 上都跳过 scope 拦截。
- **audience 隔离**：`external-mcp` PAT 不能用于 `/v1/auth/aksk/token`，`api` AK 不能用于 MCP 入口。
- **凭证生命周期**：过期或已删除的 AK 交换失败；删除后已签发 JWT 在 TTL 内仍有效，这一限制必须写进发布说明。

---

### Task 1: 提升固定路由目录为共享包

**Files:**
- Move: `internal/manager/server/externalmcp/api_catalog.json` → `internal/pkg/apiscope/api_catalog.json`
- Create: `internal/pkg/apiscope/catalog.go`
- Create: `internal/pkg/apiscope/catalog_test.go`
- Modify: `internal/manager/server/externalmcp/api.go:26-34,63`
- Modify: `internal/manager/server/externalmcp/api_test.go:138,211`

**Interfaces:**
- Consumes: 无。
- Produces:
  - `apiscope.ServiceManager = "manager"`、`apiscope.ServiceCMDB = "cmdb"`
  - `apiscope.Operation{ID, Service, Module, Method, Path, Scope, Description, Query, BodySchema, Source}`
  - `apiscope.RawJSON() []byte`
  - `apiscope.Operations() ([]Operation, error)`
  - `apiscope.OperationsFor(service string) []Operation`
  - `apiscope.Lookup(service, method, route string) (Operation, bool)`
  - `apiscope.Operation.Mutation() bool`
  - `apiscope.Operation.RequiredScopes() []string`

- [ ] **Step 1: 写失败测试**

`internal/pkg/apiscope/catalog_test.go`:

```go
package apiscope

import "testing"

func TestCatalogLoadsManagerOperations(t *testing.T) {
	ops, err := Operations()
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if len(ops) < 289 {
		t.Fatalf("operations = %d, want at least 289", len(ops))
	}
	if len(OperationsFor(ServiceManager)) != 289 {
		t.Fatalf("manager operations = %d, want 289", len(OperationsFor(ServiceManager)))
	}
	op, ok := Lookup(ServiceManager, "GET", "/v1/apm/services")
	if !ok || op.Scope != "apm:read" {
		t.Fatalf("lookup = %+v, %v", op, ok)
	}
	if op.Mutation() {
		t.Fatal("GET must not be a mutation")
	}
	op, ok = Lookup(ServiceManager, "POST", "/v1/topology/nodes")
	if !ok || !op.Mutation() {
		t.Fatalf("write lookup = %+v, %v", op, ok)
	}
	required := op.RequiredScopes()
	if len(required) != 2 || required[0] != "topology:read" || required[1] != "topology:write" {
		t.Fatalf("required scopes = %v", required)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/pkg/apiscope -run TestCatalogLoadsManagerOperations -v`
Expected: FAIL — package `internal/pkg/apiscope` 不存在。

- [ ] **Step 3: 移动 JSON 并实现 catalog.go**

```bash
git mv internal/manager/server/externalmcp/api_catalog.json internal/pkg/apiscope/api_catalog.json
```

`catalog.go` 要点：

- `//go:embed api_catalog.json` 到 `catalogJSON []byte`
- `RawJSON()` 返回原字节
- `Operations()` 用 `sync.Once` 解析并返回 `([]Operation, error)`
- `OperationsFor`：`Service == "" || Service == service` 视为该 service
- `Lookup`：按 `method + " " + route` 精确匹配
- `Mutation()`：`!strings.HasSuffix(op.Scope, ":read")`
- `RequiredScopes()`：mutation 返回 `[]string{op.Module + ":read", op.Scope}`，否则 `[]string{op.Scope}`

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/pkg/apiscope -run TestCatalogLoadsManagerOperations -v`
Expected: PASS。

- [ ] **Step 5: 让外部 MCP 复用共享目录**

- 删除 `internal/manager/server/externalmcp/api.go` 的 `//go:embed api_catalog.json` 与 `apiCatalogJSON` 变量。
- `APITools` 中改为 `json.Unmarshal(apiscope.RawJSON(), &entries)`；导入 `internal/pkg/apiscope`。
- `api_test.go` 两处 `json.Unmarshal(apiCatalogJSON, &ops)` 改为 `json.Unmarshal(apiscope.RawJSON(), &ops)`。

- [ ] **Step 6: 运行外部 MCP 测试**

Run: `go test ./internal/manager/server/externalmcp -count=1`
Expected: PASS（现有 289 条行为不变）。

- [ ] **Step 7: 提交**

```bash
git add internal/pkg/apiscope internal/manager/server/externalmcp
git commit -m "refactor(apiscope): move the fixed API catalog into a shared package"
```

---

### Task 2: 增加 CMDB 目录、API scope 与覆盖测试

**Files:**
- Modify: `internal/pkg/integrationauth/identity.go`
- Create: `internal/pkg/integrationauth/identity_test.go`
- Modify: `internal/pkg/apiscope/api_catalog.json`
- Create: `internal/pkg/apiscope/machine.go`
- Create: `internal/pkg/apiscope/machine_test.go`
- Modify: `internal/manager/server/externalmcp/api.go`（`apiOperation` 增加 `Service` 字段并跳过 CMDB 条目）
- Modify: `internal/manager/server/externalmcp/api_exclusions.json`
- Modify: `internal/manager/server/externalmcp/api_test.go:136-207`

**Interfaces:**
- Consumes: Task 1 的 `apiscope`.
- Produces:
  - `integrationauth.AudienceAPI = "api"`
  - `integrationauth.APIScopes() []string`
  - `integrationauth.ScopesFor(audience string) []string`
  - CMDB catalog entries（`service: "cmdb"`，scope 为 `cmdb:read` / `cmdb:write`）
  - `apiscope.MachineCallable(op Operation) bool`
  - `apiscope.MachineScopes() []string`

- [ ] **Step 1: 写失败测试**

`internal/pkg/integrationauth/identity_test.go`:

```go
package integrationauth

import "testing"

func TestAPIScopesAddsCMDBWithoutChangingMCP(t *testing.T) {
	mcp := Scopes()
	for _, scope := range []string{"cmdb:read", "cmdb:write"} {
		if contains(mcp, scope) {
			t.Fatalf("MCP scopes must not contain %s", scope)
		}
		if !contains(APIScopes(), scope) {
			t.Fatalf("API scopes missing %s", scope)
		}
	}
	if len(ScopesFor(Audience)) != len(mcp) {
		t.Fatal("MCP audience must keep the MCP scope set")
	}
	if !contains(ScopesFor(AudienceAPI), "cmdb:read") {
		t.Fatal("API audience must include CMDB scopes")
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/pkg/integrationauth -run TestAPIScopesAddsCMDBWithoutChangingMCP -v`
Expected: FAIL — `AudienceAPI` / `APIScopes` 未定义。

- [ ] **Step 3: 实现 scope 注册**

在 `identity.go` 增加：

```go
const AudienceAPI = "api"

func ScopesFor(audience string) []string {
	if audience == AudienceAPI {
		return APIScopes()
	}
	return Scopes()
}

func APIScopes() []string {
	out := Scopes()
	return append(out, "cmdb:read", "cmdb:write")
}
```

`Scopes()` 必须返回新切片（已有行为）；`APIScopes()` 不得修改共享切片。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/pkg/integrationauth -count=1`
Expected: PASS。

- [ ] **Step 5: 增加 CMDB 目录条目**

在 `api_catalog.json` 增加以下条目（`service` 为 `"cmdb"`，`id` 唯一，`description`/`source` 简明）：

只读（`scope: "cmdb:read"`）：

```text
GET  /v1/cmdb/health
GET  /v1/cmdb/ci/s
GET  /v1/cmdb/ci/search
POST /v1/cmdb/ci/s
POST /v1/cmdb/ci/search
GET  /v1/cmdb/ci-types
GET  /v1/cmdb/ci-types/{ref}
GET  /v1/cmdb/ci-types/{ref}/instances
GET  /v1/cmdb/instances/{id}
GET  /v1/cmdb/ci-relations/search
GET  /v1/cmdb/ci-relations/search/full
POST /v1/cmdb/ci-relations/path/s
GET  /v1/cmdb/ci-relations/{id}/children
GET  /v1/cmdb/ci-relations/{id}/parents
GET  /v1/cmdb/relation-types
```

写入（`scope: "cmdb:write"`）：

```text
POST   /v1/cmdb/instances
PUT    /v1/cmdb/instances
PUT    /v1/cmdb/instances/{id}
DELETE /v1/cmdb/instances/{id}
POST   /v1/cmdb/ci-relations/batch
POST   /v1/cmdb/ci-relations/{first}/{second}
DELETE /v1/cmdb/ci-relations/{first}/{second}
DELETE /v1/cmdb/ci-relations/{id}
```

其余 CMDB 路由（discovery、IPAM、DCIM、topology views、preferences、files、import、rollback、ci-type/attribute 管理、history 等）加入 `api_exclusions.json`，reason 统一写：
`"CMDB machine surface is limited to CI/relation reads and instance/relation writes."`
若某条路由已由上面的目录覆盖，不要再加入 exclusions。

- [ ] **Step 6: 实现 machine_callable**

`machine_test.go`（先写，确认失败）：

```go
func TestMachineCallable(t *testing.T) {
	cases := []struct{ method, path string; want bool }{
		{"GET", "/v1/cmdb/ci/s", true},
		{"POST", "/v1/cmdb/ci/s", true},              // 只读搜索
		{"POST", "/v1/cmdb/instances", true},         // CMDB 实例写
		{"DELETE", "/v1/cmdb/instances/{id}", true},  // CMDB 实例写（路由模式）
		{"POST", "/v1/cmdb/discovery/rules", false},  // discovery 管理
		{"GET", "/v1/users", false},                  // 管理员读
		{"POST", "/v1/operator-runs", false},         // 高危执行
		{"GET", "/v1/apm/services", true},            // 普通只读
	}
	for _, tc := range cases {
		op, ok := Lookup(ServiceManager, tc.method, tc.path)
		if strings.HasPrefix(tc.path, "/v1/cmdb/") {
			op, ok = Lookup(ServiceCMDB, tc.method, tc.path)
		}
		if !ok {
			t.Fatalf("lookup %s %s", tc.method, tc.path)
		}
		if got := MachineCallable(op); got != tc.want {
			t.Fatalf("%s %s machine_callable = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
```

`machine.go`：

- 管理器只读拒绝前缀：`/v1/iam/`、`/v1/users`、`/v1/orgs`、`/v1/admin/`、
  `/v1/audit`、`/v1/approvals`、`/v1/settings`、`/v1/secrets`、
  `/v1/credentials`、`/v1/webshell`、`/v1/mcp-servers`、
  `/v1/edge-enrollment-profiles`。
- `MachineCallable`：
  - `cmdb`：`scope` 以 `:read` 结尾，或 `method+" "+path` 在
    `cmdbMachineWrites` 白名单（前面列出的 8 条写路由）。
  - manager：`scope` 以 `:read` 结尾且路径不在拒绝前缀中。
- `MachineScopes()`：遍历 `Operations()`，收集 `MachineCallable` 的 scope，排序去重。

Run: `go test ./internal/pkg/apiscope -run TestMachineCallable -v`
Expected: PASS。

- [ ] **Step 7: 扩展 AST 覆盖测试到 CMDB**

在 `api_test.go` 的 `TestAPICatalogAccountsForEveryStaticRoute`：

- 保持 `json.Unmarshal(apiscope.RawJSON(), &ops)` 到本地 `[]apiOperation`；
  不要改成 `apiscope.Operations()`，否则测试里的 `op.mutation()`/`op.lowRisk()` 失效。
- `apiOperation` 增加 `Service string \`json:"service,omitempty"\``；
  `APITools` 在循环开头跳过 `op.Service == apiscope.ServiceCMDB`，避免 CMDB 条目
  被注册成 MCP 工具。
- scope 校验改为 `require.Contains(t, integrationauth.APIScopes(), op.Scope)`。
- 扫描目录列表改为 `[]string{"iam", "manager", "cmdb"}`。
- 对 `cmdb` 目录下以 `/v1/cmdb/` 开头的 route 做 AST 扫描；相对路径（如 `/rules`）不参与，保持现有 `strings.HasPrefix(route, "/")` 规则。

- [ ] **Step 8: 运行覆盖测试，逐条归类**

Run: `go test ./internal/manager/server/externalmcp -run TestAPICatalogAccountsForEveryStaticRoute -v`
Expected: 首次 FAIL 并列出未归类路由；按上一步规则补目录或 exclusions，直到 PASS。

- [ ] **Step 9: 运行相关包测试**

Run: `go test ./internal/pkg/apiscope ./internal/pkg/integrationauth ./internal/manager/server/externalmcp -count=1`
Expected: PASS。

- [ ] **Step 10: 提交**

```bash
git add internal/pkg/apiscope internal/pkg/integrationauth internal/manager/server/externalmcp
git commit -m "feat(apiscope): catalog the CMDB machine surface and API scopes"
```

---

### Task 3: JWT 增加 kind/scopes/token_id 与 claims 上下文

**Files:**
- Modify: `internal/pkg/auth/jwt.go:16-24`
- Modify: `internal/pkg/auth/middleware.go:20-50`
- Create: `internal/pkg/auth/context.go`
- Create: `internal/pkg/auth/context_test.go`
- Create: `internal/pkg/auth/middleware_test.go`

**Interfaces:**
- Consumes: 无。
- Produces:
  - `auth.Claims{Kind, Scopes, TokenID}`
  - `auth.WithClaims(ctx, *Claims) context.Context`
  - `auth.ClaimsFrom(ctx) (*Claims, bool)`

- [ ] **Step 1: 写失败测试**

`context_test.go`:

```go
package auth

import "testing"

func TestClaimsContextRoundTrip(t *testing.T) {
	want := &Claims{Kind: "api", Scopes: []string{"cmdb:read"}, TokenID: "abc"}
	got, ok := ClaimsFrom(WithClaims(t.Context(), want))
	if !ok || got.Kind != "api" || got.TokenID != "abc" || len(got.Scopes) != 1 {
		t.Fatalf("claims = %+v, ok=%v", got, ok)
	}
}
```

`middleware_test.go`：

```go
func TestMiddlewareAttachesClaimsAndKeepsUserTokensLegacy(t *testing.T) {
	signer := NewSigner("test-secret", time.Minute, time.Hour)
	token, err := signer.SignAccess(Claims{UserID: 7, Email: "a@b.c", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFrom(r.Context())
		if !ok || claims.UserID != 7 || claims.Kind != "" {
			t.Fatalf("claims = %+v, ok=%v", claims, ok)
		}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	Middleware(signer)(next).ServeHTTP(httptest.NewRecorder(), req)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/pkg/auth -run 'TestClaimsContextRoundTrip|TestMiddlewareAttachesClaims' -v`
Expected: FAIL — `ClaimsFrom`/`WithClaims` 未定义，`Claims` 无新字段。

- [ ] **Step 3: 实现 claims 与上下文**

`jwt.go` 的 `Claims` 增加：

```go
Kind    string   `json:"kind,omitempty"`
Scopes  []string `json:"scopes,omitempty"`
TokenID string   `json:"token_id,omitempty"`
```

`context.go`：

```go
package auth

import "context"

type claimsKey struct{}

func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, c)
}

func ClaimsFrom(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(*Claims)
	return c, ok
}
```

`middleware.go`：在 `ctx := tenantctx.With(r.Context(), t)` 之后改为
`ctx = WithClaims(ctx, claims)`，再传给 `next`。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/pkg/auth -count=1`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/pkg/auth
git commit -m "feat(auth): carry token kind, scopes and id in JWT claims context"
```

---

### Task 4: IntegrationToken 支持 audience 与 last_used_at

**Files:**
- Modify: `internal/iam/model/integration_token.go`
- Modify: `internal/iam/data/integrationtoken/store.go`
- Modify: `internal/iam/biz/integrationtoken/usecase.go`
- Modify: `internal/iam/server/integration_tokens.go`
- Modify: `internal/iam/biz/integrationtoken/usecase_test.go`

**Interfaces:**
- Consumes: `integrationauth.Audience`、`integrationauth.AudienceAPI`、`integrationauth.ScopesFor`.
- Produces:
  - `model.IntegrationToken.LastUsedAt *time.Time`
  - `Usecase.Create(ctx, ownerID uint64, audience string, in CreateInput) (Token, string, error)`（第二个返回值是原始 SK 十六进制，不含前缀）
  - `Usecase.List(ctx, ownerID uint64, audience string, limit, offset int) ([]Token, int64, error)`
  - `Usecase.Update(ctx, ownerID uint64, audience, publicID string, in CreateInput) (Token, error)`
  - `Usecase.Delete(ctx, ownerID uint64, audience, publicID string) error`
  - `Usecase.Authenticate(ctx, raw, audience string) (integrationauth.Identity, error)`
  - `Usecase.AuthenticateKey(ctx, accessKey, secretKey, audience string) (integrationauth.Identity, error)`
  - `Usecase.TouchLastUsed(ctx, publicID string, at time.Time) error`
  - `Token.LastUsedAt *time.Time`

- [ ] **Step 1: 写失败测试**

在 `usecase_test.go` 增加：

```go
func TestAudienceIsolationAndLastUsed(t *testing.T) {
	// 复用现有 fixture；以下为断言要点：
	// 1. Create(ctx, owner, integrationauth.AudienceAPI, in) 返回 64 位十六进制 secret。
	// 2. List(ctx, owner, integrationauth.Audience, ...) 看不到 api 行，反之亦然。
	// 3. AuthenticateKey(ctx, "ak_"+public, secret, AudienceAPI) 成功；
	//    同一对凭证用 Audience 调用失败。
	// 4. TouchLastUsed 后，List 返回的 LastUsedAt 非空。
	// 5. 过期/删除后 AuthenticateKey 返回 ErrUnauthorized。
}
```

用现有 fixture 的具体 helper（`newFixture`/`memStore` 等）补全，不要新造生产接口。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/iam/biz/integrationtoken -run TestAudienceIsolationAndLastUsed -v`
Expected: FAIL — 方法签名不匹配 / 字段不存在。

- [ ] **Step 3: 修改模型与存储**

- `IntegrationToken` 增加：
  ```go
  LastUsedAt *time.Time `gorm:"column:last_used_at" json:"last_used_at,omitempty"`
  ```
- `Store.List` 增加 `audience` 条件：`owner_user_id = ? AND audience = ? AND revoked_at IS NULL`。
- `Store.Update`/`Store.Delete` 增加 `audience = ?`。
- 新增：
  ```go
  func (s *Store) TouchLastUsed(ctx context.Context, publicID string, at time.Time) error {
      return dbx.WithContext(ctx, s.db).Model(&model.IntegrationToken{}).
          Where("public_id = ? AND revoked_at IS NULL", publicID).
          Update("last_used_at", at).Error
  }
  ```

- [ ] **Step 4: 修改 usecase**

- `normalizeInput(in *CreateInput, audience string, previousExpiry *time.Time)` 用 `integrationauth.ScopesFor(audience)` 校验 scope。
- `Create` 设置 `Audience: audience`；返回值改为原始 `encodedSecret`（不要拼 `ogmcp_`）。
- `validate(ctx, row, audience)` 检查 `row.Audience == audience`；scope 校验用 `ScopesFor(audience)`。
- `Authenticate(ctx, raw, audience)`：保持 `ogmcp_<public>.<secret>` 解析，调用 `validate(ctx, row, audience)`。
- `AuthenticateKey(ctx, accessKey, secretKey, audience)`：`strings.TrimPrefix(accessKey, "ak_")`，查行，恒定时间比较，再 `validate`。
- `TouchLastUsed` 代理到 repo。
- `List`/`Update`/`Delete` 透传 audience。
- `Token` 增加 `LastUsedAt *time.Time`。

- [ ] **Step 5: 更新 MCP handler**

`internal/iam/server/integration_tokens.go`：

- `Create`/`List`/`Update`/`Delete` 传 `integrationauth.Audience`。
- 创建响应改为 `"ogmcp_" + item.PublicID + "." + secret`。
- `list` 的 `scopes` 字段仍是 `integrationauth.Scopes()`。

- [ ] **Step 6: 运行测试**

Run: `go test ./internal/iam/... -count=1`
Expected: PASS。若现有测试直接调用旧签名，按新签名更新断言，不改变行为。

- [ ] **Step 7: 提交**

```bash
git add internal/iam
git commit -m "feat(iam): separate integration-token audiences and track last use"
```

---

### Task 5: AK/SK 管理 API

**Files:**
- Create: `internal/iam/server/access_keys.go`
- Create: `internal/iam/server/access_keys_test.go`
- Modify: `internal/pkg/auditctx/event.go`
- Modify: `internal/manager/model/audit/log.go`（若镜像了 action 常量）
- Modify: `internal/manager/server/externalmcp/api_exclusions.json`

**Interfaces:**
- Consumes: Task 4 的 `Usecase` 方法；Task 2 的 `apiscope.MachineScopes()`；`integrationauth.AudienceAPI`。
- Produces:
  - `iamserver.NewAccessKeyHandler(tokens *integrationtoken.Usecase) *AccessKeyHandler`
  - `(*AccessKeyHandler).Register(r chi.Router)`
  - 路由：`GET/POST /v1/iam/access-keys`，`PUT/DELETE /v1/iam/access-keys/{id}`

- [ ] **Step 1: 写失败测试**

`access_keys_test.go` 用 chi router + 一个假 `Usecase`（或真实 usecase + 内存 store）覆盖：

```go
// 断言：
// POST 返回 201，body 含 item、access_key（"ak_"+public_id）、secret_key（64 hex）。
// GET 不返回 secret_key；scopes 等于 APIScopes()。
// PUT 更新名称/scopes/expires_at，不更换 secret。
// DELETE 返回 204；删除后再 GET 为空。
// 非 admin 归属：handler 依赖 usecase 的 owner() 返回 ErrForbidden，映射为 403。
```

现有 `TokenHandler` 没有单独测试文件；本测试至少覆盖 DTO 形状、状态码与 one-time secret。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/iam/server -run TestAccessKeys -v`
Expected: FAIL — handler 未定义。

- [ ] **Step 3: 实现 handler**

`access_keys.go` 结构：

```go
type AccessKeyHandler struct{ tokens *integrationtoken.Usecase }

func NewAccessKeyHandler(tokens *integrationtoken.Usecase) *AccessKeyHandler

func (h *AccessKeyHandler) Register(r chi.Router) {
    r.Get("/v1/iam/access-keys", h.list)
    r.Post("/v1/iam/access-keys", h.create)
    r.Put("/v1/iam/access-keys/{id}", h.update)
    r.Delete("/v1/iam/access-keys/{id}", h.remove)
}
```

- 使用 `tenantctx.From` 取 owner；`t.Role != "admin" && !t.IsSuperuser` → 403。
- `create`/`update` 先校验 `in.Scopes` 全部在 `apiscope.MachineScopes()` 中，否则 400；再调
  `tokens.Create(ctx, t.UserID, integrationauth.AudienceAPI, in)`。响应
  `access_key = "ak_"+item.PublicID`、`secret_key = secret`。
- `list` 调 `tokens.List(ctx, t.UserID, integrationauth.AudienceAPI, limit, offset)`；响应含 `scopes: apiscope.MachineScopes()`（只展示至少有一个机器可调用操作的 scope）。
- `update`/`remove` 调对应方法。
- 复用同包的 `writeJSON`/`writeErr`/`decode`。

- [ ] **Step 4: 增加审计 action**

`internal/pkg/auditctx/event.go` 增加：

```go
ActionAccessKeyCreate = "access_key_create"
ActionAccessKeyUpdate = "access_key_update"
ActionAccessKeyDelete = "access_key_delete"
ActionAccessKeyExchangeFailed = "access_key_exchange_failed"
```

若 `internal/manager/model/audit/log.go` 逐个别名了 action 常量，同步追加。
`update`/`remove` 通过 `auditctx.SetAuditEvent` 或注入的 auditor 记录；不要在 payload 中放 SK。

- [ ] **Step 5: 加入 AST 排除清单**

`api_exclusions.json` 增加：

```json
{"method":"GET","path":"/v1/iam/access-keys","reason":"Authentication, credential disclosure, and approval decisions stay in the trusted console."},
{"method":"POST","path":"/v1/iam/access-keys","reason":"Authentication, credential disclosure, and approval decisions stay in the trusted console."},
{"method":"PUT","path":"/v1/iam/access-keys/{id}","reason":"Authentication, credential disclosure, and approval decisions stay in the trusted console."},
{"method":"DELETE","path":"/v1/iam/access-keys/{id}","reason":"Authentication, credential disclosure, and approval decisions stay in the trusted console."}
```

- [ ] **Step 6: 运行测试**

Run: `go test ./internal/iam/server ./internal/manager/server/externalmcp -count=1`
Expected: PASS。

- [ ] **Step 7: 提交**

```bash
git add internal/iam/server internal/pkg/auditctx internal/manager/model/audit internal/manager/server/externalmcp/api_exclusions.json
git commit -m "feat(iam): add AK/SK management API"
```

---

### Task 6: AK/SK 交换端点

**Files:**
- Create: `internal/iam/server/exchange.go`
- Create: `internal/iam/server/exchange_test.go`
- Modify: `internal/manager/server/externalmcp/api_exclusions.json`
- Modify: `internal/pkg/auditctx/event.go`（若 Task 5 未加 exchange action）

**Interfaces:**
- Consumes: Task 3 的 `auth.Claims`；Task 4 的 `AuthenticateKey`/`TouchLastUsed`。
- Produces:
  - `iamserver.NewExchangeHandler(tokens *integrationtoken.Usecase, signer *auth.Signer) *ExchangeHandler`
  - `(*ExchangeHandler).RegisterPublic(r chi.Router)`
  - `POST /v1/auth/aksk/token`

- [ ] **Step 1: 写失败测试**

`exchange_test.go` 覆盖：

```go
// 1. 正确 AK/SK → 200，access_token 可被 signer.Verify 解出
//    Kind=="api"、Role=="api"、IsSuperuser==false、TokenID==public_id、
//    Scopes 与创建时一致。
// 2. 错误 SK → 401；不存在的 AK → 401；已过期/已删除 → 401。
// 3. external-mcp PAT 的 public_id/secret 不能换 JWT → 401。
// 4. 响应不含 refresh_token。
// 5. 成功后 last_used_at 被更新。
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/iam/server -run TestExchange -v`
Expected: FAIL — handler 未定义。

- [ ] **Step 3: 实现 handler 与限流**

`exchange.go`：

```go
type ExchangeHandler struct {
    tokens   *integrationtoken.Usecase
    signer   *auth.Signer
    throttle *accessKeyThrottle
}

func NewExchangeHandler(tokens *integrationtoken.Usecase, signer *auth.Signer) *ExchangeHandler

func (h *ExchangeHandler) RegisterPublic(r chi.Router) {
    r.Post("/v1/auth/aksk/token", h.exchange)
}
```

- 请求体上限 8 KiB；字段 `access_key`、`secret_key`，缺失或格式错误 → 401。
- 限流：新增 `accessKeyThrottle`，复用同包的 `throttleSlot`/`bump`/`exceeded`；按 IP 与 AK 双维度，失败返回 429。
- `AuthenticateKey(ctx, ak, sk, integrationauth.AudienceAPI)`；失败统一 401。
- 签发：
  ```go
  claims := auth.Claims{
      UserID: identity.Owner.UserID, Email: identity.Owner.Email,
      Role: "api", IsSuperuser: false, Kind: "api",
      Scopes: identity.Scopes, TokenID: identity.TokenID,
  }
  token, err := h.signer.SignAccess(claims)
  ```
- 响应：`{"access_token": token, "token_type": "Bearer", "expires_in": int64(h.signer.AccessTTL()/time.Second)}`。
- `TouchLastUsed` 用 2 秒有界上下文，失败只记日志。
- 失败时用 `auditctx.SetAuditEvent` 记录 `access_key_exchange_failed`；payload 只含 AK 的短指纹。

- [ ] **Step 4: 加入 AST 排除清单**

```json
{"method":"POST","path":"/v1/auth/aksk/token","reason":"Authentication, credential disclosure, and approval decisions stay in the trusted console."}
```

注意：AST 测试对目录条目有 `/auth/` 禁用路径检查；该路由只进 exclusions，不进目录。

- [ ] **Step 5: 运行测试**

Run: `go test ./internal/iam/server ./internal/manager/server/externalmcp -count=1`
Expected: PASS。

- [ ] **Step 6: 提交**

```bash
git add internal/iam/server internal/pkg/auditctx internal/manager/server/externalmcp/api_exclusions.json
git commit -m "feat(iam): exchange AK/SK for a short-lived scoped JWT"
```

---

### Task 7: authscope 中间件与路由装配

**Files:**
- Create: `internal/pkg/authscope/middleware.go`
- Create: `internal/pkg/authscope/middleware_test.go`
- Modify: `cmd/nexus-hilbert/bootstrap_external_mcp.go:25-34`
- Modify: `cmd/nexus-hilbert/main.go:115`
- Modify: `cmd/nexus-hilbert/http.go:145-170`
- Modify: `cmd/nexus-hilbert-cmdb/app.go:156-163`

**Interfaces:**
- Consumes: Task 1/2 的 `apiscope`（含 `MachineCallable`/`MachineScopes`）；Task 3 的 `auth.ClaimsFrom`；Task 5/6 的 handlers。
- Produces:
  - `authscope.Middleware(service string, log *slog.Logger) func(http.Handler) http.Handler`
  - `externalMCPModule.accessKeys *iamserver.AccessKeyHandler`
  - `externalMCPModule.exchange *iamserver.ExchangeHandler`

- [ ] **Step 1: 写失败测试**

`authscope/middleware_test.go`：

```go
// 1. 机器 claims（Kind=api, Scopes=[cmdb:read]）访问 POST /v1/cmdb/ci/s → 放行。
// 2. 同一 claims 访问 POST /v1/cmdb/instances → 403（缺 cmdb:write）。
// 3. Kind=api, Scopes=[cmdb:read, cmdb:write] 访问 /v1/cmdb/instances → 放行。
// 4. Kind=api 访问未登记路由 → 403。
// 5. 普通 claims（Kind 为空）访问未登记路由 → 放行。
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/pkg/authscope -v`
Expected: FAIL — `Middleware` 未定义。

- [ ] **Step 3: 实现 authscope 中间件**

```go
func Middleware(service string, log *slog.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            claims, ok := auth.ClaimsFrom(r.Context())
            if !ok || claims.Kind != "api" {
                next.ServeHTTP(w, r)
                return
            }
            route := chi.RouteContext(r.Context()).RoutePattern()
            route = strings.TrimPrefix(route, "/api")
            op, ok := apiscope.Lookup(service, r.Method, route)
            if !ok || !apiscope.MachineCallable(op) {
                log.Warn("authscope: denied", "token_id", claims.TokenID, "method", r.Method, "route", route)
                http.Error(w, errs.ErrForbidden.Error(), http.StatusForbidden)
                return
            }
            for _, scope := range op.RequiredScopes() {
                if !slices.Contains(claims.Scopes, scope) {
                    log.Warn("authscope: missing scope", "token_id", claims.TokenID, "route", route)
                    http.Error(w, errs.ErrForbidden.Error(), http.StatusForbidden)
                    return
                }
            }
            next.ServeHTTP(w, r)
        })
    }
}
```

- [ ] **Step 4: 装配 manager**

`bootstrap_external_mcp.go`：

- 增加 `signer *auth.Signer` 参数。
- 在 `if !cfg.ExternalMCP.Enabled` 之前构造：
  ```go
  accessKeys: iamserver.NewAccessKeyHandler(auth),
  exchange:   iamserver.NewExchangeHandler(auth, signer),
  ```
- `externalMCPModule` 增加两个字段。

`main.go` 传 `iam.signer`。

`http.go`：

- `mux.Route("/api", ...)` 内，在 login/refresh 之后：
  `external.exchange.RegisterPublic(api)`
- `protected` group：
  ```go
  protected.Use(auth.Middleware(iam.signer))
  protected.Use(authscope.Middleware(apiscope.ServiceManager, log))
  external.tokens.Register(protected)
  external.accessKeys.Register(protected)
  ```
- 导入 `apiscope`、`authscope`。

- [ ] **Step 5: 装配 CMDB**

`cmd/nexus-hilbert-cmdb/app.go`：

```go
protected.Use(auth.Middleware(signer))
protected.Use(authscope.Middleware(apiscope.ServiceCMDB, log))
cmdbserver.RegisterAll(protected, h)
```

- [ ] **Step 6: 运行测试与边界检查**

Run: `go test ./internal/pkg/apiscope ./internal/pkg/authscope ./internal/manager/server/externalmcp ./internal/iam/... -count=1`
Run: `go test ./cmd/nexus-hilbert-cmdb -count=1`
Run: `make arch-lint`
Expected: PASS；若 arch-lint 工具缺失，记录“跳过”，不得记为通过。

- [ ] **Step 7: 提交**

```bash
git add internal/pkg/apiscope internal/pkg/authscope cmd/nexus-hilbert cmd/nexus-hilbert-cmdb
git commit -m "feat(authscope): enforce scoped machine JWTs against the fixed catalog"
```

---

### Task 8: 设置页“访问密钥”

**Files:**
- Create: `web/src/api/accessKeys.ts`
- Create: `web/src/pages/settings/AccessKeys.tsx`
- Create: `web/src/pages/settings/AccessKeys.test.tsx`
- Modify: `web/src/App.tsx:56-76,215-240`
- Modify: `web/src/pages/SettingsLayout.tsx:50-70`

**Interfaces:**
- Consumes: Task 5 的 `/v1/iam/access-keys`。
- Produces: `/settings/access-keys` 页面与侧栏入口。

- [ ] **Step 1: 写失败测试**

`AccessKeys.test.tsx` 参照 `ExternalAI.test.tsx` 的 mock 方式，覆盖：

```ts
// 1. 列表渲染 AK、名称、scope 摘要、最近使用；不渲染 secret。
// 2. 创建成功后显示 access_key 与 secret_key；关闭后不再显示 secret。
// 3. 默认过期时间为“永久”；选择自定义日期时校验未来时间。
// 4. 删除需要确认，确认后调用 deleteAccessKey。
// 5. 加载失败显示错误；空列表显示 EmptyStateCard 与创建按钮。
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && npm test -- src/pages/settings/AccessKeys.test.tsx`
Expected: FAIL — 文件不存在。

- [ ] **Step 3: 实现 API client**

`accessKeys.ts`：

```ts
export interface AccessKey { public_id: string; name: string; scopes: string[]; created_at: string; expires_at: string | null; last_used_at: string | null }
export interface AccessKeyList { items: AccessKey[]; total: number; scopes: string[] }
export interface CreateAccessKey { name: string; scopes: string[]; expires_at: string | null }
export const listAccessKeys = (page = 0) => request<AccessKeyList>('GET', `/iam/access-keys?limit=20&offset=${page * 20}`);
export const createAccessKey = (input: CreateAccessKey) => request<{ item: AccessKey; access_key: string; secret_key: string }>('POST', '/iam/access-keys', input);
export const updateAccessKey = (id: string, input: CreateAccessKey) => request<{ item: AccessKey }>('PUT', `/iam/access-keys/${encodeURIComponent(id)}`, input);
export const deleteAccessKey = (id: string) => request<void>('DELETE', `/iam/access-keys/${encodeURIComponent(id)}`);
```

- [ ] **Step 4: 实现页面**

- 复用 `Card`/`Button`/`Input`/`Checkbox`/`Chip`/`Modal`/`useDialogs`/`PaginationFooter`/`EmptyStateCard`。
- scope 选择：按资源分组，只展示接口返回的 `scopes`；默认勾选 `cmdb:read`。
- 过期：默认 `never`；支持 30/90/365 天与自定义时间。
- 创建成功：模态框展示 AK/SK，复制按钮与“SK 仅显示一次”提示。
- 列表：AK、名称、scope 摘要、创建时间、过期时间、最近使用、删除。
- 所有文案走 `tr()`。

- [ ] **Step 5: 接入路由与侧栏**

`App.tsx`：

```tsx
const SettingsAccessKeys = lazy(() => import('@/pages/settings/AccessKeys'));
// 在 /settings 子路由中：
<Route path="access-keys" element={<SettingsAccessKeys />} />
```

`SettingsLayout.tsx` 的 `RAIL_ITEMS` 在 `external-ai` 附近加入：

```tsx
{ to: 'access-keys', icon: KeyRound, labelZh: '访问密钥', labelEn: 'Access keys', hintZh: 'AK/SK 机器凭证', hintEn: 'AK/SK machine credentials' },
```

- [ ] **Step 6: 运行前端检查**

Run: `cd web && npm test -- src/pages/settings/AccessKeys.test.tsx`
Run: `cd web && npm run build`
Run: `cd web && npm run lint`
Expected: PASS。

- [ ] **Step 7: 视觉验收**

按设计规范在真实浏览器检查 `/settings/access-keys`：390、768、1280、1920px，
light/dark，中英文；创建弹窗、列表操作列、空态、加载、失败。保留截图或如实说明
无法完成。

- [ ] **Step 8: 提交**

```bash
git add web/src/api/accessKeys.ts web/src/pages/settings/AccessKeys.tsx web/src/pages/settings/AccessKeys.test.tsx web/src/App.tsx web/src/pages/SettingsLayout.tsx
git commit -m "feat(web): add the access-key settings page"
```

---

### Task 9: 文档、ADR 与整体验证

**Files:**
- Create: `docs/design/ADR-037-api-access-keys.md`
- Modify: `docs/superpowers/specs/2026-12-11-ak-sk-api-auth-design.md`（仅补实施差异）
- Optionally: `docs/design/external-mcp.md` / `docs/install/` 中的认证说明

**Interfaces:**
- Consumes: 前 8 个任务的实现。
- Produces: 可发布的变更说明与回滚限制。

- [ ] **Step 1: 写 ADR**

`ADR-037-api-access-keys.md` 至少包含：

- 背景与决定：AK/SK 换短期 JWT；复用 IntegrationToken；audience 隔离。
- 授权面：只读 + CMDB 实例/关系写；固定路由目录；`machine_callable`。
- 代价：高危操作仍需走 MCP 审批通道；删除 AK 后 JWT 在 TTL 内仍有效。
- 回滚：回滚前必须吊销所有 `audience=api` 凭证。

- [ ] **Step 2: 检查文档一致性**

Run: `git diff --check`
检查新增/修改的链接、路径、命令与现有文档一致；不运行构建。

- [ ] **Step 3: 全量 Go 验证**

Run: `go test ./...`
Run: `make test-race`
Run: `make arch-lint`
Expected: PASS；工具缺失或环境限制如实报告，不记为通过。

- [ ] **Step 4: 全量前端验证**

Run: `cd web && npm test`
Run: `cd web && npm run build`
Run: `cd web && npm run lint`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add docs/design/ADR-037-api-access-keys.md docs/superpowers/specs/2026-12-11-ak-sk-api-auth-design.md
git commit -m "docs(auth): document API access keys and their rollback constraint"
```

---

## Self-Review

- **Spec coverage:** 凭证模型/audience（Task 4）、交换端点（Task 6）、claims（Task 3）、
  固定目录/scope（Task 1、2、7）、设置页（Task 8）、兼容与回滚（Task 9）。
- **Step scan:** 每个任务先写失败测试，再实现，再运行；没有“TBD”或“处理边界情况”。
- **Type consistency:** `AuthenticateKey`、`TouchLastUsed`、`MachineCallable`、
  `authscope.Middleware(service, log)` 在定义与调用处一致。
- **Review Focus:** 只读 POST、CMDB 高危面、普通 JWT 放行、audience 隔离、
  过期/撤销均在 Task 2/7、Task 4、Task 6 的测试中覆盖。
- **Proportion:** 计划只固定签名、测试断言和值，未抄写完整实现。
