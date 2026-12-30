# 登录页 AI Brain 风格 + 滑块验证码 + TOTP 双因子 — 设计文档

> **状态：** 待评审（2026-12-31）
> **分支：** `feat/login-ai-brain-captcha-2fa`（基于 `main` 的独立 worktree）
> **涉及模块：** `internal/iam`、`internal/pkg`、`internal/manager`（设置项校验/页面）、`web`、`cmd/nexus-hilbert`
> **参考实现：** nexus-cantor（`cmdb-ui/src/features/auth/sign-in/**`、`cmdb-api/api/lib/{captcha,totp}/**` 及对应设计文档）

## 目标

1. **登录页新增 AI Brain 风格**：移植 cantor 的 `ai-brain-scene` 动态场景，采用原型方案 A（左侧品牌叙事 + 右侧毛玻璃登录面板，见 `docs/design/login/variant-a-ai-brain-split.html`）；保留当前登录页为 **经典模式（`classic`）**。
2. **登录页风格可配置**：仅管理员可改，存 `system_settings`（category `auth`），**默认 `ai_brain`**。
3. **滑块拼图验证码**：参考 cantor，后端真实校验，模式 `off / after_fail / always`（默认 `off`），并配套失败锁定与限流。
4. **TOTP 双因子认证（RFC 6238）**：参考 cantor，支持自助绑定、恢复码、强制策略（`off / all / role`，默认 `off`）、管理员重置；登录页密码通过后走第二因子。
5. **验证码与 2FA 会话/票据状态落库**（SQLite/MySQL，沿用 GORM AutoMigrate），不引入 Redis 依赖。
6. 遵循项目分层、i18n、设计规范与测试要求。

## 非目标

- 不引入 Redis 或新的 Go 第三方依赖（TOTP / 加密 / 验证码图像均用 Go 标准库实现）。
- 不做自定义验证码背景图上传与图库管理（仅程序化背景）。
- 不做 SMS / 邮件验证码、WebAuthn、SSO/LDAP。
- 不修改机器凭证（AK/SK、MCP token）与 refresh token 流程；2FA 与验证码只作用于交互式 `/auth/login`。
- 不改动经典模式登录页的视觉样式（仅复用新的登录流程状态机）。

## 已确认决策

| # | 决策 |
|---|---|
| 1 | 登录页视觉采用原型 **方案 A**（AI Brain 分栏）。 |
| 2 | 登录页风格仅管理员在设置页配置，**默认 `ai_brain`**；无浏览器本地覆盖。 |
| 3 | 验证码 challenge / ticket / 失败计数 / 锁定 / 2FA pending ticket 全部 **落库**。 |
| 4 | 2FA 自助绑定放在新页面「账号安全」（所有登录用户可见，不放进仅 admin 的 `/settings`）。 |
| 5 | 验证码与 2FA 默认值照搬 cantor：`captcha_mode=off`、`totp_mode=off`，默认不改变现有登录体验。 |

## 约束与现状

- **BC 边界**：`.go-arch-lint.yml` 禁止 `iam` 与 `manager` 互相 import；`iam_service` 不得 import `iam_data`。配置读取通过消费方接口 + `cmd` 装配注入；共享常量放 `internal/pkg`。
- **配置存储**：已有 `system_settings` 键值表与 `manager/biz/setting.Service`（含缓存、管理员写权限、审计）；管理 UI 复用 `/v1/system-settings`。
- **数据库**：无独立 SQL 迁移文件，由 `dbx.RunMigrationsLocked` + 各 data 包 `Migrate(db)` 做 AutoMigrate；须同时兼容 MySQL 与 SQLite。
- **HTTP 错误结构**：现有 `writeErr` 使用 `http.Error` 纯文本；前端 `ApiError` 已支持解析 `{error, code}`。新认证错误统一返回 `{"error": "...", "code": "..."}`（与 `internal/manager/server/setting` 的 `errorBody` 一致），不引入 `{code,message,data}` 包装。成功响应结构不变。
- **前端认证边界**：`useAuth` 的 `token` 存在即视为已登录（`RequireAuth` / `PublicOnly` 纯布尔判断），半登录状态（`pending_ticket`）绝不能写入 `useAuth`。
- **前端组件**：复用 `components/ui`（`Input`、`Button`、`Label`、`Modal`、`Select`、`Radio`、`Card`、`Switch`）；无 OTP 输入组件、无二维码库 → 6 位码用 `Input` + `autoComplete="one-time-code"` 实现；二维码在 `web` 新增 `qrcode` 依赖（与 cantor 一致）。
- **样式**：Tailwind 3 + 语义主题变量；AI Brain 页面自包含在 `login.css`（仿 cantor），跟随 `<html>` 的 `.dark` 类；文案全部 `tr('中文', 'English')`。
- **i18n / 审计**：沿用 `useI18n`、`auditctx`（`auth_login_failed` 等）。

## 可选方案与取舍

### 1. 登录页风格切换
- **A（采用）**：前端移植 cantor canvas 场景为 React 组件，登录页根据 `/auth/login-config` 渲染 `ai_brain` 或 `classic`。与 cantor 一致、视觉一致、可维护。
- B：用 iframe/静态 HTML 嵌入 → 无法共享表单、验证码、2FA 状态机，否决。
- C：纯 CSS 动画 → 观感与“AI 大脑决策束”不符，否决。

### 2. 验证码 / 2FA 状态存储
- **A（采用，用户指定）**：`iam` 自有表（`auth_*`）。
  - 优点：重启不丢、多实例一致、无需新依赖；登录是低频写，DB 压力可忽略。
  - 代价：每次失败/出题多一次 DB 写；需清理过期行（懒删除 + 定时清理 goroutine，带 ctx 退出）。
- B：进程内存（如现有 `loginThrottle`）→ 重启丢票据、多实例不一致，否决。
- C：新增 Redis → 引入基础设施依赖，否决。

### 3. 配置存放与注入
- **A（采用）**：放 `system_settings` category `auth`；共享包 `internal/pkg/loginpolicy` 定义 key、枚举、默认值、解析与校验；`manager/biz/setting` 用其校验；`cmd/nexus-hilbert` 用 manager `settingSvc` 实现 `iam` 侧 `LoginPolicyProvider` 接口注入。复用管理页、审计与即时生效（用 `GetUncached` 读策略，避免多实例缓存延迟）。
- B：`iam` 自建配置表 → 与现有设置体系并存两套，管理页要重做，否决。
- C：纯环境变量 → 不满足“可配置（管理页）”，否决。

### 4. 2FA 中间态承载
- **A（采用，用户指定）**：DB 会话表（`auth_totp_sessions`），一次性 `pending_ticket`、绑定 IP、带 TTL 与尝试次数上限，落库。
- B：分阶段 JWT → hilbert 的鉴权中间件对 `Claims` 做签名/过期校验，任何有效 token 都会放行；改造全局鉴权风险大，否决。
- C：内存票据 → 与决策 3 冲突，否决。

### 5. TOTP 实现与密钥保护
- **A（采用）**：标准库 `crypto/hmac` + `crypto/sha1` + `encoding/base32` 实现 RFC 6238，用 RFC 6238 测试向量验证；密钥 AES-256-GCM 加密存储。
- B：新增第三方 Go OTP 库 → 代码量很小，避免无必要依赖；不采用。

## 总体设计

### 1. 配置项（`system_settings`，category `auth`）

共享包 `internal/pkg/loginpolicy` 为唯一来源（常量、默认值、校验、解析）：

| key | 取值 | 默认 | 说明 |
|---|---|---|---|
| `login_page` | `ai_brain` / `classic` | `ai_brain` | 登录页风格（管理员配置） |
| `captcha_mode` | `off` / `after_fail` / `always` | `off` | 验证码触发模式 |
| `captcha_fail_threshold` | int 1–100 | `3` | `after_fail` 触发阈值（按 ip+email 维度） |
| `captcha_tolerance` | int 1–30 | `6` | 拼图允许误差 px |
| `captcha_ttl` | int 30–600 | `120` | challenge / ticket 有效期秒 |
| `captcha_piece_size` | int 16–144 | `50` | 拼图块边长 px |
| `captcha_lockout_threshold` | int 1–1000 | `10` | (ip+email) 连续失败锁定阈值 |
| `captcha_lockout_ttl` | int 60–86400 | `900` | (ip+email) 锁定时长秒 |
| `captcha_ip_fail_threshold` | int 1–10000 | `50` | 来源聚合阈值 |
| `captcha_ip_lockout_ttl` | int 30–86400 | `300` | 来源锁定时长秒 |
| `captcha_user_fail_threshold` | int 1–10000 | `30` | 账号聚合阈值 |
| `captcha_user_lockout_ttl` | int 30–86400 | `300` | 账号锁定时长秒 |
| `captcha_challenge_rate_limit` | int 1–600 | `60` | 每 IP 每分钟出题上限（固定窗口） |
| `totp_mode` | `off` / `all` / `role` | `off` | 强制绑定策略（已绑定用户在任何模式都要求验证） |
| `totp_enforced_roles` | 逗号分隔角色 | 空 | 仅 `totp_mode=role` 生效 |
| `totp_issuer` | 字符串 ≤ 64 | `Nexus Hilbert` | `otpauth://` 中显示的组织名 |
| `totp_window` | int 0–2 | `1` | ±时间步容错 |
| `totp_pending_ttl` | int 60–600 | `120` | 待验证票据 TTL |
| `totp_max_tries` | int 1–20 | `5` | 单票据验证次数上限 |
| `totp_recovery_code_count` | int 5–20 | `10` | 恢复码枚数 |

- 读取优先级：DB 行 > 内置默认（不引入环境变量兜底，避免第二来源；如后续需要再评估）。`cmd` 适配器逐项读取 `settingSvc.GetUncached`，缺行/非法值回落到默认（读取绝不失败登录）。
- `manager/biz/setting` 在 `validateSetting` 增加 `case model.CategoryAuth`，调用 `loginpolicy.Validate(key, value)`，非法值返回 `errs.ErrInvalid`。
- 新增 `model.CategoryAuth = "auth"`。

### 2. 公共配置接口

`GET /api/v1/auth/login-config`（公开，无鉴权）→
```json
{ "login_page": "ai_brain", "captcha_mode": "off", "totp_mode": "off" }
```
只返回登录页所需的最低信息，不返回阈值与秘密。前端登录页挂载时读取；失败时回落默认（`ai_brain` / `off` / `off`），不阻塞登录。

### 3. 认证错误结构

新错误统一 `{"error": "<可读信息>", "code": "<机器码>"}`，HTTP 状态沿用语义：
- `400`：`captcha_required`、`captcha_failed`、`captcha_expired`、`totp_invalid`、`totp_pending_expired`、`totp_not_enabled`、`totp_already_enabled`、`totp_enroll_expired`、`recovery_code_invalid`、`invalid_argument`
- `401`：`invalid_credentials`（兼容现有 401 语义；消息保持 unauthorized 语义）
- `403`：`totp_enforced`（强制策略下禁用 2FA）
- `429`：`locked_out`、`user_locked_out`、`ip_locked_out`、`challenge_rate_limited`、`too_many_attempts`
- 现有登录 401 由纯文本改为上述 JSON（前端 `ApiError` 已按 `error`/`code` 解析，兼容；E2E 测试同步更新）。

### 4. 数据模型（`internal/iam/model`，AutoMigrate）

新增 `internal/iam/data/authstore`（Repo 实现 + `Migrate(db)`），在 `cmd/nexus-hilbert/bootstrap_storage.go` 的迁移列表注册。

| 表 | 字段 | 说明 |
|---|---|---|
| `auth_captcha_challenges` | `id` PK；`token` char(32) 唯一索引；`ip` varchar(64)；`seed` bigint；`gap_x`,`gap_y`,`piece_x0`,`piece_size`,`width`,`height` int；`expires_at`；`consumed_at` nullable；`created_at` | 出题参数；图片按参数即时渲染，不存二进制 |
| `auth_captcha_tickets` | `id` PK；`ticket` char(32) 唯一索引；`ip` varchar(64)；`expires_at`；`consumed_at` nullable；`created_at` | 通过验证后的一次性通行票据 |
| `auth_login_failures` | `id` PK；`key` varchar(160) 唯一索引；`count` int；`expires_at`；`updated_at` | 三维度失败计数（滚动窗口：每次失败重置 expires_at） |
| `auth_login_lockouts` | `id` PK；`key` varchar(160) 唯一索引；`expires_at`；`created_at` | 锁定期；写入用 `INSERT ... ON CONFLICT DO NOTHING`，不延长 |
| `auth_challenge_rates` | `id` PK；`ip` varchar(64) 唯一索引；`count` int；`expires_at` | 出题限流固定窗口 |
| `auth_user_totp` | `user_id` PK；`secret_enc` text；`enabled_at` datetime；`last_used_step` bigint default 0；`created_at`；`updated_at` | 用户 TOTP 绑定与防重放时间步 |
| `auth_totp_recovery_codes` | `id` PK；`user_id` 索引；`code_hash` varchar(255)；`used_at` nullable；`created_at` | 恢复码（argon2id 哈希，用后置 used_at） |
| `auth_totp_sessions` | `id` PK；`ticket` char(32) 唯一索引；`user_id` 索引；`ip` varchar(64)；`purpose` varchar(16)（`verify`/`enroll`）；`flow` varchar(16)（`login`/`self`）；`tries` int；`expires_at`；`candidate_secret_enc` text nullable；`created_at` | 待验证/待绑定/自助绑定会话 |

- 键空间：
  - `pair:<ip>:<sha256(lower(trim(email)))>`、`ip:<validated ip or unknown>`、`user:<sha256(lower(trim(email)))>`；email 统一哈希，限定长度。IP 用 `net.ParseIP` 校验（`X-Forwarded-For` 首项，解析失败记 `unknown`），避免键空间注入。
  - 锁定时长/阈值下限钳制（阈值 ≥ 1）。
- 过期清理：查询命中过期行按“不存在”处理并顺手删除；另起一个 `iam` 后台清理函数（`cmd` 传入 rootCtx，ticker 每 10 分钟删除 expires_at < now 的行与已消费超 1 小时的 challenge/ticket），随 ctx 取消退出。

### 5. 验证码（`internal/iam/biz/captcha`）

**生成**（纯函数、可测试，`generator.go`）：
- 画布 320×160 RGB；`seed` 来自 `crypto/rand`；程序化背景：垂直线性渐变 + 若干随机半透明圆形 + 逐像素噪声（标准库 `image`/`draw`/`png`）。
- 拼图块：`piece_size` 圆角方块 + 右侧圆钮（掩码），从背景裁切并加 1px 亮边；缺口区在背景上压暗（乘 0.55）。
- 参数校验（piece_size 16–144，gap 范围留边距 8）。
- 输出 `background` / `piece` 为 `data:image/png;base64,...`；`need_offset = gap_x - piece_x0` 仅存库，绝不下发。
- **安全定位与 cantor 相同**：滑块是 UX 门槛，主防线是失败锁定 + 限流；不宣称防机器人。

**接口**：
- `GET /api/v1/auth/captcha/mode` → `{mode}`（公开；供前端预取）
- `GET /api/v1/auth/captcha/challenge` → 公开；`mode=off` 返回 `{enabled:false}`；否则先做 per-IP 出题限流（固定窗口，超限 429 `challenge_rate_limited`），生成 challenge 行（TTL `captcha_ttl`，绑定 IP）并返回：
  `{enabled:true, token, background, piece, piece_x:piece_x0, piece_y, width:320, height:160, piece_size, ttl}`
- `POST /api/v1/auth/captcha/verify` `{captcha_token, captcha_x}` → 公开；原子消费 challenge（`UPDATE ... WHERE consumed_at IS NULL`，失败/过期返回 `captcha_required` 或 `captcha_expired`）；校验 IP、`abs(captcha_x - need_offset) <= tolerance`；通过写 ticket 行（TTL 同 challenge）并返回 `{ticket, ttl}`；未通过返回 400 `captcha_failed`（**不计入失败锁定**）。
- 前端提交登录时把 `captcha_ticket` 放进 `POST /api/v1/auth/login` 请求体。登录端原子消费 ticket（IP 匹配、未过期、未消费）；无效一律回 400 `captcha_required`。

**登录闸门**（`guard.go`）：
- 顺序：检查锁定（pair → user → ip，命中 429 `locked_out` / `user_locked_out` / `ip_locked_out`）→ 判定是否需要验证码 → 校验验证码票据 → 校验凭证。
- 需要验证码条件：`mode=always` 必然；`mode=after_fail` 且 pair 失败计数 ≥ `captcha_fail_threshold`；`mode=off` 不要求。缺少或无效票据回 `captcha_required`（400）。
- 凭证失败：pair/ip/user 三个维度 `+1`（滚动窗口 900s，每次失败续期），越过阈值写入 lockout（绝对 TTL，不延长）；写 warning 日志（维度、IP、哈希后账号、TTL）。现有进程内 `loginThrottle` 由该 DB 守卫替换（阈值改用上述可配置默认，属有意行为变化；同步更新现有 429 测试）。
- 成功登录：只清 pair 失败计数；不清 ip/user 聚合与 lockout。
- 验证码校验失败不计数；TOTP/恢复码失败计入同一套失败计数（复用 `guard.RecordFailure`），成功清 pair。

### 6. TOTP 双因子（`internal/iam/biz/totp`）

**核心**（`core.go`，纯函数）：
- `GenerateSecret()`：20 字节随机，base32 无 padding。
- `TOTPAt(secret, t, digits=6, period=30)`：HMAC-SHA1 + 动态截断 + 常量时间比较。
- `Verify(secret, code, now, window) (step int64, ok bool)`：先形状校验 `^[0-9]{6}$`；在 `[-window, +window]` 内命中返回时间步。
- `MakeOTPAuthURI(issuer, account, secret)`：`otpauth://totp/...`（SHA1/6/30）。
- 恢复码：`crypto/rand` 生成 N 枚（如 `XXXX-XXXX` base32 大写），argon2id 哈希（复用 iam 现有 `hashPassword` 参数/函数），比较常量时间；存储前哈希，明文仅返回一次。

**加密**（`crypto.go`）：
- AES-256-GCM；密钥由 `SHA-256("nexus-hilbert/totp/v1|" + NEXUS_HILBERT_JWT_SECRET)` 派生（不新增环境变量/密钥生命周期管理）。
- 存储格式 `base64(nonce || ciphertext)`；解密失败返回 `totp_secret_unreadable`（不致命，可管理员重置）。
- 文档与 UI 不把“已加密”作为强安全承诺；轮换 JWT 密钥会导致已有 TOTP 不可解密（`totp_secret_unreadable`），需管理员重置。

**策略**：
- `isRequired(user)`：已绑定 → `true`；未绑定且 `mode=all` 或 `mode=role && role ∈ enforced_roles` → 需要强制绑定（`totp_enrollment_required`）；否则不需要。
- `isEnforced(user)`：只看 mode/role，不看是否已绑定；用于禁止解绑与状态接口 `enforced` 字段。

**登录流程**：
1. `POST /api/v1/auth/login` 密码校验通过（且验证码通过）后：
   - 不需第二因子 → 返回现有 `loginResp`（结构不变）。
   - 已绑定 → 创建 `purpose=verify, flow=login` 会话（TTL `totp_pending_ttl`，绑定 IP，ticket 为 32 位 hex），返回 200 `{totp_required:true, pending_ticket, ttl}`。
   - 未绑定但被强制 → 创建 `purpose=enroll, flow=login` 会话，返回 200 `{totp_enrollment_required:true, pending_ticket, ttl}`。
   - 此时不签发 token，不记录成功登录。
2. `POST /api/v1/auth/totp/verify`（公开）`{pending_ticket, code, method:"totp"|"recovery"}`：
   - 先按票据找到用户做锁定检查（命中 429）；校验票据存在、IP、未过期、purpose=verify；tries 达上限删除会话回 400 `totp_pending_expired`；失败递增 tries。
   - totp：解密 secret，Verify 命中时间步 `step`；防重放：`UPDATE auth_user_totp SET last_used_step=? WHERE user_id=? AND last_used_step < ?`，未影响行则视为 `totp_invalid`。
   - recovery：查找未使用恢复码逐枚 argon2id 比对；命中后 `UPDATE ... SET used_at=now WHERE id=? AND used_at IS NULL` 原子消费。
   - 失败：`guard.RecordFailure`（pair/ip/user）→ 401 `totp_invalid` / `recovery_code_invalid`；不消费会话（允许重试，受 tries 与 TTL 限制）。
   - 成功：删除该用户所有 `purpose=verify` 会话；清 pair 失败；签发并返回与 loginResp 完全相同的 token 结构。
3. 强制绑定流程（登录中）：
   - `POST /api/v1/auth/totp/enroll`（公开）`{pending_ticket}`：校验 purpose=enroll、flow=login、IP、TTL；若用户已绑定 → 400 `totp_already_enabled`；生成候选 secret，加密存入会话行；返回 `{secret, otpauth_url, issuer, account, digits:6, period:30, algorithm:"SHA1", ttl}`。
   - `POST /api/v1/auth/totp/activate`（公开）`{pending_ticket, code}`：校验候选 secret 与 code；通过则写入 `auth_user_totp`（加密 secret、enabled_at）、生成恢复码（存哈希）、删除该用户所有 `enroll` 会话、清 pair 失败；若 `flow=login` 同时签发 token 并返回 `{...loginResp, recovery_codes:[...]}`（前端先展示恢复码，确认后再进入系统）；`flow=self` 仅返回 `{recovery_codes}`。

**已登录用户自助接口**（受 Bearer 鉴权，路由在 `RegisterProtected`）：
- `GET /api/v1/auth/totp/status` → `{enabled, enforced, remaining_recovery_codes}`
- `POST /api/v1/auth/totp/setup` → 新建 `purpose=enroll, flow=self` 会话并返回 `{ticket, secret, otpauth_url, account, digits, period, algorithm, ttl}`（已绑定返回 `totp_already_enabled`）
- `POST /api/v1/auth/totp/setup/confirm` `{ticket, code}` → 校验并绑定，返回 `{recovery_codes}`（ticket 必须属于当前用户）
- `POST /api/v1/auth/totp/disable` `{password, code}` → 需当前密码 + 有效 TOTP 或恢复码；`isEnforced` 时 403 `totp_enforced`；失败计入登录失败守卫（先做锁定检查）；删除绑定与恢复码并写审计
- `POST /api/v1/auth/totp/recovery-codes` `{password, code}` → 需当前密码 + 有效 TOTP 码（不接受恢复码）后重新生成，旧码全部作废，返回新码
- `POST /api/v1/users/{id}/totp/reset`（admin）→ 清空该用户 TOTP 与恢复码，返回 `{status:"reset"}`，写审计

### 7. 管理端接口与页面

- **管理员解锁**：`DELETE /api/v1/auth/lockouts`（protected + admin），请求 `{email?, ip?}`（至少其一），返回 `{cleared: n}`，写审计。语义：传邮箱清除 `user:<hash>` 及该邮箱全部 `pair:%:<hash>` 行；传 IP 清除 `ip:<ip>` 及 `pair:<ip>:%` 行；两者都传则全部清除。键由校验过的哈希/IP 构造，使用参数化 LIKE，无注入风险。
- **设置页**：`web` 设置侧栏新增「登录与安全 / Login & security」（路由 `/settings/login-security`，`SettingsLayout` 本身仅 admin），`web/src/pages/settings/LoginSecurity.tsx`：
  1. 登录页风格：`ai_brain` / `classic` 单选卡片（带简短示意说明），保存即写 `auth/login_page`。
  2. 滑块验证码：模式（关闭 / 失败后 / 始终）、触发阈值、锁定阈值与时长、解除锁定（输入邮箱或 IP 调用解锁接口）；显著提示“失败锁定与验证码模式无关，始终生效”。
  3. 双因子认证：模式（关闭 / 全部强制 / 按角色强制）、强制角色多选（admin/user/viewer）、Issuer、备用恢复码数量等。
  4. 全部通过 `listSettings('auth')` / `setSetting` 读写；未设置行展示默认值并提供「恢复默认」（`deleteSetting`）。
- 默认值渲染需与 `loginpolicy` 一致：前端维护同名字符串常量（api 文件），加单元测试核对。

### 8. 前端登录页

目录 `web/src/pages/login/`：
- `Login.tsx`（路由入口）：读取 `login-config` → 选择 `LoginAiBrain` 或 `LoginClassic`；两者共用 `useLoginFlow`。
- `LoginClassic.tsx`：从现 `web/src/pages/Login.tsx` 抽取现有视觉（保持不变），表单替换为共享状态机组件。
- `LoginAiBrain.tsx` + `login.css`：按 `docs/design/login/variant-a-ai-brain-split.html` 实现方案 A：
  - 全屏 canvas 场景 `AiBrainScene.tsx`（移植 cantor：拓扑节点、数据流标签、AI 大脑核心、决策束、自愈波；light/dark 调色板跟随 `.dark`；`aria-hidden`；`prefers-reduced-motion` 下停止动画渲染静态帧；卸载时取消 rAF、断开 ResizeObserver、移除监听）。
  - 大脑锚定 `.login-logo` 中心（保留 cantor `computeBrainAnchor` 逻辑）。
  - 左侧品牌区（Logo、标题、渐变标题、描述、4 个能力标签）、右侧毛玻璃登录面板；右上角语言/主题切换（复用 `useI18n`、`setThemePreference/useThemeMode`）。
  - 面板内承载共享登录流程：密码表单、验证码弹窗、2FA 步骤、强制绑定步骤。
- `useLoginFlow.ts`（或 `LoginFlow.tsx`）：状态机：
  - 状态：`step: 'password' | 'totp' | 'enroll'`、`pendingTicket`（仅组件 state）、`captchaMode`、`captchaOpen`、表单错误/提示。
  - 挂载时并行读取 `login-config`（决定风格与控制 `captchaMode`）。
  - 提交：`captchaMode === 'always'` → 直接开验证码弹窗（不发注定被拒的请求）；否则直接 `POST /auth/login`。
  - 错误映射：`captcha_required` → 开弹窗；`captcha_failed`/`captcha_expired` → 开弹窗并提示；`locked_out`/`user_locked_out`/`ip_locked_out` → 表单提示并关闭弹窗；`challenge_rate_limited` → 提示，不自动重开；其它回表单错误（401 显示邮箱或密码错误）。
  - 验证码弹窗：复用 `Modal size="sm"`；`GapCaptcha.tsx` 移植 cantor 拖拽（canvas 绘制背景/拼块/缺口、pointer 事件、按 `clientWidth` 计算 scale、松手调用 `/auth/captcha/verify`）；每次打开用递增 `key` 保证全新题目；通过后关闭弹窗并带 `captcha_ticket` 自动重提登录；关闭视为放弃本次提交，保留输入。
  - 2FA 步骤：6 位 TOTP 输入（`<Input inputMode="numeric" autoComplete="one-time-code" maxLength={6}>`，过滤非数字）+ 切换「使用恢复码」；展示尝试剩余/过期提示；`totp_pending_expired` 回到密码步骤并清空密码；成功调用 `setSession`（沿用现有 `safeLoginReturn` 跳转）。
  - 强制绑定步骤：显示二维码（`qrcode` 渲染 `otpauth_url` 为 data URL）、密钥复制、验证码输入、`activate` 后展示恢复码（可复制/下载，确认后才 `setSession` 进入系统）。
  - 所有文案 `tr()` 中英双语；错误 `role="alert"`，按钮 pending 禁用防重复提交，输入 `Label` 关联。
- **账号安全页**（普通用户）：`web/src/pages/AccountSecurity.tsx`，路由 `/account/security`（`RequireAuth` 内），在 `Sidebar` 用户菜单/头像菜单加入「账号安全 / Account security」入口：
  - 展示状态（已启用/未启用、是否强制、剩余恢复码）。
  - 启用向导：获取 setup → 二维码 + 手动密钥 → 输入 6 位码确认 → 一次性展示恢复码（复制/下载）→ 主动确认已保存。
  - 已启用：重新生成恢复码（需当前验证码）、关闭双因子（需当前验证码；强制时禁用并说明原因）。
  - 复用 `Card`、`Button`、`Input`、`Modal`，遵循设计规范与 i18n。
- **API 文件**：扩展 `web/src/api/auth.ts`（`getLoginConfig`、`getCaptchaMode`、`getCaptchaChallenge`、`verifyCaptcha`、`verifyTotp`、`enrollTotp`、`activateTotp`、自救接口）与 `web/src/api/users.ts`（admin reset）。`LoginResponse` 增加可选字段 `totp_required`、`totp_enrollment_required`、`pending_ticket`、`ttl`、`recovery_codes`。
- **依赖**：`web/package.json` 增加 `qrcode` 与 `@types/qrcode`（dev）。

### 9. 后端结构（遵循分层）

- `internal/pkg/loginpolicy/`：配置 key/枚举/默认值/`Validate`/`Parse`（无 BC 依赖）。
- `internal/iam/model/`：`auth_security.go` 定义上述 GORM 模型（TableName 固定）。
- `internal/iam/biz/captcha/`：`generator.go`（图像生成纯函数）、`guard.go`（失败计数/锁定/限流，Repo 接口）、`usecase.go`（出题/校验/票据）。
- `internal/iam/biz/totp/`：`core.go`、`crypto.go`、`recovery.go`、`usecase.go`、`repo.go`（消费方接口）。
- `internal/iam/data/authstore/`：`repo.go` 实现所有存储操作 + `migrate.go`。
  - 原子操作使用事务 + 条件更新（`WHERE consumed_at IS NULL`、`WHERE last_used_step < ?`、`WHERE used_at IS NULL`）；MySQL/SQLite 通吃，不使用方言特定语法（`ON CONFLICT` 用 GORM `clause.OnConflict{DoNothing:true}`）。
- `internal/iam/service/service.go`：`LoginWithTenant` 保持现状；新增登录编排方法（`AttemptLogin` 返回 `LoginOutcome`：token / totp challenge / enroll challenge），供 server 调用；暴露 `SetLoginPolicyProvider`。captcha/totp 操作封装为 service 方法，server 只做解析/映射。
- `internal/iam/server/http.go`：
  - 公开路由新增 `login-config`、`captcha/*`、`totp/verify|enroll|activate`。
  - 保护路由新增 `auth/totp/*`、`auth/lockouts`、`users/{id}/totp/reset`。
  - `loginReq` 增加 `captcha_ticket`；成功响应扩展为联合结构（`omitempty`，不破坏原字段）。
  - 错误写出：新增 `writeAuthErr(w, status, code, msg)` 输出 `{error, code}`；哨兵错误映射处补齐新 code。`clientIP` 增加 `net.ParseIP` 校验，非法回落 `unknown`。
  - 锁定/限流时记 `warning` 日志；不记录 TOTP/恢复码明文与 secret。
- `cmd/nexus-hilbert/`：
  - 调整 `main.go` 启动顺序：先 `bootstrapSettings` 再 `bootstrapIAM`（两者仅依赖 storage，无相互依赖），或通过 setter 注入；设计采用**先 settings 后 iam**，把 `loginpolicy` 适配器（`loginPolicyAdapter{setter settingSvc}`）传入 `bootstrapIAM` → `iamservice.Service.SetLoginPolicy`。同时实现 `LoginPolicyProvider` 接口定义在 `iam/biz` 或 `iam/service`（消费方）。
  - `bootstrap_storage.go` 注册 `authstore.Migrate`。
  - `http.go` 无需额外调整（新路由在 iam handler 内）。
  - 启动一个 `authstore.Cleanup(rootCtx, db, log)` goroutine（ticker 10min，ctx 取消退出）。
  - 新配置项 `NEXUS_HILBERT_TOTP_ENCRYPTION_KEY`（可选）加入 `internal/pkg/config` 与 `.env.example`、`deploy/.env.example`、`deploy/install/.env.example`、k8s secret/manifests（如现有配置项一样同步）；未设置时派生。

### 10. 审计与可观测性

- 沿用 `auditctx.SetAuditEvent`：登录失败（已有）、锁定触发 warning、管理员重置 2FA、解锁、关闭/重开 2FA、恢复码使用写审计或结构化日志（不改审计表结构）。
- 不记录密码、TOTP 码、恢复码明文、TOTP secret；邮箱在日志中沿用现有做法（ip + email 在失败日志中已有先例）。

## 测试与验收

### Go
- `loginpolicy`：默认值、枚举、边界校验。
- `captcha/generator`：尺寸、容差边界、piece_size 范围、同 seed 元数据一致、生成 PNG 合法；验证 `need_offset` 不出现在响应结构。
- `captcha/guard`：三维度计数、滚动窗口、锁定绝对 TTL 不延长、成功只清 pair、阈值钳制；sqlite（`go test -race`）跑通。
- `totp/core`：RFC 6238 官方测试向量（SHA1/6 位/30s）、±window、形状校验、防重放时间步；`recovery` 哈希/单次消费；`crypto` 往返与错误密文。
- `server` handler 测试（内存 sqlite + httptest）：公开配置、验证码 issue/verify/过期/限流、登录 `always`/`after_fail`/`off`、锁定 429 码、2FA 登录两种分支、verify/enroll/activate 全流程、恢复码、自助 setup/disable/regenerate、admin reset、错误 JSON 结构、IP 绑定。
- 现有认证/登录测试改造（429 行为、错误结构）；`go test -race ./internal/iam/... ./internal/pkg/...`；`make arch-lint`；`go test ./...`。
- MySQL 方言验证（按现有集成测试方式或至少检查 GORM 语句）。

### 前端
- `web` vitest：
  - `Login` 流程测试：`always` 先弹验证码不发登录；`captcha_required` 弹窗；通过后自动重提；锁定提示；2FA verify 成功/过期回退；强制绑定展示恢复码后确认才 setSession；`pending_ticket` 不写入 `useAuth`。
  - `AiBrainScene` 渲染/卸载清理冒烟测试；`GapCaptcha` 拖拽与缩放测量（clientWidth）。
  - `SettingsLoginSecurity`：读取/保存/恢复默认、解锁调用。
  - `AccountSecurity`：启用、恢复码、关闭/强制禁用。
- `npm test -- <files>`、`npm run build`、`npm run lint`。
- 真实浏览器视觉验收（light/dark 各一张，390/768/1280/1920 宽度，中英文）覆盖 AI Brain 登录页、验证码弹窗、2FA 步骤、设置页、账号安全页；检查表格/表单在窄屏不溢出。无法截图时如实说明。

### 文档
- 更新 `.env.example` 等环境变量示例（如新增 TOTP 加密密钥）。
- 设置页内说明验证码锁定与模式的独立关系、TOTP 密钥轮换限制。

## 发布与回滚

- 新表均为增量 AutoMigrate，无破坏性变更；旧版本代码忽略多余表。
- 功能默认关闭（captcha/2FA `off`），登录页默认切到 `ai_brain`（管理员可改回 `classic` 或删除该设置行）。
- 回滚：设置 `login_page=classic`、`captcha_mode=off`、`totp_mode=off` 即可即时退回行为；代码回滚后已绑定用户的 TOTP 数据保留在新表中（不影响登录）。注意：登录错误响应从纯文本改为 JSON，回滚需同步回退前端；本仓库前后端同包发布，无需兼容旧前端（但错误结构对第三方脚本是兼容性改进，状态码未变）。

## 留给实现者的决定

- `useLoginFlow` 拆分粒度（hook vs context）保持与仓库现有页面一致即可。
- 登录页 `ai_brain` 加载前默认占位：直接按默认 `ai_brain` 渲染，配置返回 `classic` 时切换（避免等待感）；实现时确认无闪烁感。
- 后台清理间隔、恢复码展示格式细节。
- 测试文件组织与现有 `*_test.go` / `*.test.tsx` 惯例一致。
