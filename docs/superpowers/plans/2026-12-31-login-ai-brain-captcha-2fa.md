# 登录页 AI Brain + 滑块验证码 + TOTP 双因子 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 新增可配置的 AI Brain 登录页（保留经典模式），并接入落库的滑块验证码与 TOTP 双因子认证。

**Architecture:** `internal/pkg/loginpolicy` 统一定义 `auth` 配置键/默认值/校验；`iam` BC 新增 `auth_*` 表与 `biz/captcha`、`biz/totp` 用例，`server` 暴露公开/受保护接口与 `{error, code}` 错误；`cmd` 注入 manager `settingSvc` 实现的策略读取器并运行过期清理。`web` 新增 AI Brain 场景、共享登录状态机、验证码弹窗、2FA/绑定步骤、管理员「登录与安全」设置页与用户「账号安全」页。

**Tech Stack:** Go（chi、gorm、stdlib image/hmac/AES-GCM/argon2id）、React + TypeScript + Tailwind 3、vitest、`qrcode`。

**Spec:** `docs/superpowers/specs/2026-12-31-login-ai-brain-captcha-2fa-design.md`

## Global Constraints

- iam / manager / edgeagent 之间禁止互相 import；`iam_service` 不 import `iam_data`；共享代码放 `internal/pkg`。
- 错误响应 `{"error": "...", "code": "..."}`，不引入 `{code,message,data}` 包装；成功响应结构保持不变。
- 数据库只能通过 AutoMigrate（`Migrate(db)` + `dbx.RunMigrationsLocked`），兼容 MySQL 与 SQLite。
- 不新增 Go 第三方依赖；前端仅新增 `qrcode`。
- 文案全部 `tr('中文', 'English')`；`pending_ticket` 永不写入 `useAuth` 持久化 store。
- 任何新增 goroutine 必须有 ctx 退出条件；写测试使用 sqlite 临时库与 `go test -race`。
- 默认 `login_page=ai_brain`、`captcha_mode=off`、`totp_mode=off`。

## Review Focus

- 锁定解锁维度：仅按邮箱解锁必须同时清掉该邮箱的所有 `pair:*` 锁定，否则用户仍被拒。
- 登录半状态：验证码/2FA 未完成前不得把任何 token 写入 `useAuth`；刷新页面后状态干净。
- 验证码并发重放：同一 challenge/ticket 仅能消费一次（条件更新），并发请求只有一个成功。
- TOTP 重放与并发：同一时间步码不能被使用两次；恢复码只能消费一次。
- 强制策略/枚举边界：`totp_mode=role` 空角色列表；非法/越界配置回落默认而不会让登录不可用。
- 密钥不可解密：已绑定用户遇到密钥不可读时不能绕过第二因子。

---

### Task 1: `loginpolicy` 配置包与 manager 校验

**Files:**
- Create: `internal/pkg/loginpolicy/loginpolicy.go`, `internal/pkg/loginpolicy/loginpolicy_test.go`
- Modify: `internal/manager/model/setting/model.go`（加 `CategoryAuth`）
- Modify: `internal/manager/biz/setting/service.go`（`validateSetting` 增加 `case model.CategoryAuth`）

**Interfaces:**
- Produces:
  ```go
  const Category = "auth"
  const (KeyLoginPage="login_page"; KeyCaptchaMode="captcha_mode"; KeyCaptchaFailThreshold="captcha_fail_threshold"; KeyCaptchaTolerance="captcha_tolerance"; KeyCaptchaTTL="captcha_ttl"; KeyCaptchaPieceSize="captcha_piece_size"; KeyLockoutThreshold="captcha_lockout_threshold"; KeyLockoutTTL="captcha_lockout_ttl"; KeyIPFailThreshold="captcha_ip_fail_threshold"; KeyIPLockoutTTL="captcha_ip_lockout_ttl"; KeyUserFailThreshold="captcha_user_fail_threshold"; KeyUserLockoutTTL="captcha_user_lockout_ttl"; KeyChallengeRateLimit="captcha_challenge_rate_limit"; KeyTotpMode="totp_mode"; KeyTotpEnforcedRoles="totp_enforced_roles"; KeyTotpIssuer="totp_issuer"; KeyTotpWindow="totp_window"; KeyTotpPendingTTL="totp_pending_ttl"; KeyTotpMaxTries="totp_max_tries"; KeyTotpRecoveryCodeCount="totp_recovery_code_count")
  const (LoginPageAiBrain="ai_brain"; LoginPageClassic="classic"; CaptchaModeOff="off"; CaptchaModeAfterFail="after_fail"; CaptchaModeAlways="always"; TotpModeOff="off"; TotpModeAll="all"; TotpModeRole="role")
  type Config struct { LoginPage, CaptchaMode string; CaptchaFailThreshold, CaptchaTolerance, CaptchaTTL, CaptchaPieceSize int; LockoutThreshold, LockoutTTL, IPFailThreshold, IPLockoutTTL, UserFailThreshold, UserLockoutTTL, ChallengeRateLimit int; TotpMode string; TotpEnforcedRoles []string; TotpIssuer string; TotpWindow, TotpPendingTTL, TotpMaxTries, TotpRecoveryCodeCount int }
  func Default() Config
  func Validate(key, value string) error
  func Resolve(get func(key string) (string, bool)) Config
  func (c Config) TotpEnforcedFor(role string) bool
  ```
- 测试：默认值、合法/非法枚举、阈值越界、`Resolve` 对缺行/脏值回落默认、角色解析去重、`TotpEnforcedFor`。

### Task 2: 认证安全数据模型与存储

**Files:**
- Create: `internal/iam/model/auth_security.go`（8 张表模型，见 spec）
- Create: `internal/iam/data/authstore/repo.go`, `migrate.go`, `cleanup.go`, `repo_test.go`

**Interfaces:**
- 方法（sqlite 与 mysql 通用）：挑战/票据创建与条件消费、失败计数/锁定（事务 upsert + 阈值写入 `OnConflict DoNothing`）、`Unlock(email, ip)` 按前缀/LIKE 清理、出题固定窗口限流、TOTP 绑定与 `last_used_step` 条件更新、恢复码批量创建/未用列表/条件消费/计数、会话创建/读取/递增 tries/删除/按用户清理。
- `Migrate(db)`、`Cleanup(ctx, db, log)`（每 10 分钟清理过期行，ctx 取消退出；提供 `CleanupOnce(ctx, db, now)` 便于测试）。

### Task 3: 滑块拼图生成器（Go 标准库）

**Files:**
- Create: `internal/iam/biz/captcha/generator.go`, `generator_test.go`

**Interfaces:**
```go
const (CanvasWidth=320; CanvasHeight=160; PieceX0=8; Margin=8)
type Generated struct { Background, Piece string; GapX, GapY, PieceX0, PieceSize, Width, Height int; NeedOffset int }
func Generate(seed int64, pieceSize int) (Generated, error)
func InTolerance(offset, needOffset, tolerance int) bool
```
- 测试：确定性、尺寸、PNG 解码、边界/非法 pieceSize、容差边界。

### Task 4: 验证码与登录守卫用例

**Files:**
- Create: `internal/iam/biz/captcha/guard.go`, `usecase.go`, tests

**Interfaces:**
- 哨兵错误：`ErrCaptchaRequired`, `ErrCaptchaFailed`, `ErrCaptchaExpired`, `ErrChallengeRateLimited`, `ErrLockedOut`, `ErrUserLockedOut`, `ErrIPLockedOut`。
- `ClientIP(r)`, `EmailHash(email)`, `PairKey/UserKey/IPKey`。
- `Usecase`：`CheckLockout`, `RecordCredentialFailure`, `ClearPairOnSuccess`, `CreateChallenge(ctx,cfg,ip)`, `Verify(ctx,ip,token,x) (ticket string, ttl int, err error)`, `Guard(ctx,cfg,ip,email,ticket)`, `Unlock(ctx,email,ip) (int, error)`。
- 测试覆盖 Review Focus 中的并发消费、三维度锁定、解锁按邮箱清 pair、限流固定窗口、验证码失败不计数。

### Task 5: TOTP 核心、加密与恢复码

**Files:**
- Create: `internal/iam/biz/totp/core.go`, `crypto.go`, `recovery.go`, tests

**Interfaces:**
```go
func GenerateSecret() (string, error)
func CodeAt(secret string, t time.Time) (string, error)
func Verify(secret, code string, now time.Time, window int) (int64, bool)
func MakeOTPAuthURI(issuer, account, secret string) string
func EncryptSecret(key []byte, secret string) (string, error)
func DecryptSecret(key []byte, enc string) (string, error)
func DeriveKey(jwtSecret string) []byte  // sha256("nexus-hilbert/totp/v1|" + jwtSecret)
func GenerateRecoveryCodes(n int) ([]string, error)
func HashRecoveryCode(code string) (string, error) // passwd.Hash
func VerifyRecoveryCode(code, hash string) bool   // passwd.Verify
```
- 测试：RFC 6238 向量、窗口、重放步长、加解密、恢复码哈希。

### Task 6: TOTP 用例（登录/绑定/自助/重置）

**Files:**
- Create: `internal/iam/biz/totp/usecase.go`, `repo.go`, `usecase_test.go`

**Interfaces:**
- 哨兵错误：`ErrInvalid`, `ErrRecoveryInvalid`, `ErrPendingExpired`, `ErrEnrollExpired`, `ErrAlreadyEnabled`, `ErrNotEnabled`, `ErrEnforced`, `ErrSecretUnreadable`。
- 方法：`BeginVerify(ctx,cfg,user,ip,tenantID)`, `VerifyLogin(ctx,cfg,ticket,ip,code,method)`, `BeginLoginEnroll(ctx,cfg,ticket,ip)`, `ActivateLoginEnroll(ctx,cfg,ticket,ip,code)`, `Status`, `BeginSelfSetup`, `ConfirmSelfSetup`, `Disable(password,code)`, `RegenerateRecoveryCodes(password,code)`, `ResetByAdmin(userID)`。
- 自助敏感操作（disable/regenerate）要求当前密码 + 有效 TOTP 码；失败计入登录失败守卫并先做锁定检查。
- 测试覆盖 verify 成功/失败/过期/IP 错/尝试上限/重放/恢复码单次、强制绑定、自助流程、admin reset。

### Task 7: iam service 编排与 cmd 装配

**Files:**
- Modify: `internal/iam/service/service.go`（`AttemptLogin` 结果类型、TOTP 委托、配置 provider、加密 key）
- Modify: `internal/iam/biz/user/usecase.go`（导出按用户+租户签发方法：`IssuePair(ctx,userID,tenantID)`）
- Modify: `cmd/nexus-hilbert/main.go`（先 `bootstrapSettings` 后 `bootstrapIAM`）、`bootstrap_iam.go`、`bootstrap_storage.go`（注册 `authstore.Migrate` + `Cleanup`）、`internal/pkg/config`（无新字段；确认无需 TOTP 专用密钥）
- 测试：service 层登录分支（无 2FA / verify / enroll）、租户校验。

### Task 8: iam HTTP 接口与错误结构

**Files:**
- Modify: `internal/iam/server/http.go`
- Create: `internal/iam/server/auth_security.go`（新 handler）
- Tests: `internal/iam/server/auth_security_test.go`、更新现有登录测试

- 公开：`GET /v1/auth/login-config`、`GET /v1/auth/captcha/mode`、`GET /v1/auth/captcha/challenge`、`POST /v1/auth/captcha/verify`、`POST /v1/auth/totp/verify|enroll|activate`。
- 受保护：`GET/POST /v1/auth/totp/status|setup|setup/confirm|disable|recovery-codes`、`DELETE /v1/auth/lockouts`（admin）、`POST /v1/users/{id}/totp/reset`（admin）。
- `login` 请求增加 `captcha_ticket`；错误统一 `{error, code}`；保留 401 语义与成功结构；写审计事件。

### Task 9: 前端 API 与登录状态机

**Files:**
- Modify: `web/src/api/auth.ts`、`web/package.json`（`qrcode` + `@types/qrcode`）
- Create: `web/src/pages/login/LoginFlow.tsx`（共享状态机）、`GapCaptcha.tsx`、`CaptchaDialog.tsx`、`TwoFactorStep.tsx`、`EnrollStep.tsx`、`loginFlow.test.tsx` 等
- Modify: `web/src/pages/Login.tsx`（入口按 `login-config` 切换风格）

### Task 10: AI Brain 登录页与经典页拆分

**Files:**
- Create: `web/src/pages/login/LoginAiBrain.tsx`、`LoginClassic.tsx`、`AiBrainScene.tsx`、`login.css`、测试
- 按 `docs/design/login/variant-a-ai-brain-split.html` 实现；经典视觉保持不变。

### Task 11: 管理端「登录与安全」设置页

**Files:**
- Create: `web/src/pages/settings/LoginSecurity.tsx`、测试
- Modify: `web/src/App.tsx`（路由 `/settings/login-security`）、`web/src/pages/SettingsLayout.tsx`（rail 项）

### Task 12: 用户「账号安全」页

**Files:**
- Create: `web/src/pages/AccountSecurity.tsx`、测试
- Modify: `web/src/App.tsx`（`/account/security`）、`web/src/components/Sidebar.tsx`（用户菜单入口）

### Task 13: 文档、示例与全量验证

- 更新 `.env.example`（如无新增变量则不改）、检查 `git diff --check`。
- 运行 `go test -race ./internal/iam/... ./internal/pkg/loginpolicy/... ./internal/manager/biz/setting/...`、`go test ./...`、`make arch-lint`（若缺工具如实说明）、`cd web && npm test -- <相关>`、`npm run build`、`npm run lint`；浏览器截图验收（light/dark、中英文、390/768/1280/1920）。
