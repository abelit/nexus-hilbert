# CMDB 访问控制、租户与访问审计

适用：RFC-013 CMDB ACL（`off`/`shadow`/`enforce`）、租户隔离、敏感字段分级与服务端/本地导出审计。访问控制问题通常表现为 403、空搜索结果、导出字段缺失或审计写入失败；排查前先确认版本、部署拓扑、`NEXUS_HILBERT_CMDB_ACL_MODE` 和调用者 JWT 的 `tenant_id`。

## 模式与回滚

| 模式 | 行为 | 建议 |
| --- | --- | --- |
| `off`（默认） | 兼容旧行为，策略与租户边界不做拒绝；仅部分敏感审计仍生效 | 升级/回滚后的兼容态 |
| `shadow` | 正常响应，同时在日志记录逐模型/节点/行/项 would-deny；指标记为 `mode="shadow"` | 切换 `enforce` 前先运行并清理差异 |
| `enforce` | 在已接入入口执行拒绝并写访问审计；`secret`/`sensitive` 字段按分级过滤 | 生产启用目标态 |

回滚：将 `NEXUS_HILBERT_CMDB_ACL_MODE` 调回 `shadow` 或 `off` 并重启 CMDB 服务即可关闭 ACL 拒绝；策略表、版本表、`tenant_id` 列和访问审计保留，无需删列/删表。回滚前确认不会因此重新开放敏感字段或跨租户数据。

## 指标与告警

指标暴露在 CMDB `/metrics`（默认 `:9102`）：

| 指标 | 类型 | 标签 | 说明 |
| --- | --- | --- | --- |
| `nexus_hilbert_cmdb_acl_decisions_total` | counter | `mode`, `action`, `result` | ACL 决策次数；标签为固定闭集，不含 user/email/CI/model |
| `nexus_hilbert_cmdb_acl_policy_version` | gauge | — | 最近观测到的 ACL 策略版本号 |
| `nexus_hilbert_cmdb_audit_write_errors_total` | counter | — | 访问审计写入失败次数 |

告警（`prometheus-rules.yml`，组 `nexus-hilbert-cmdb-acl`）：

- `NexusHilbertCMDBAccessAuditWriteErrors`（critical）：5 分钟内出现访问审计写入失败。敏感读取/导出会在审计失败时 fail-closed；检查数据库连接、`c_access_audits` 容量与 CMDB 日志。
- `NexusHilbertCMDBACLDenySpike`（warning）：enforce 拒绝速率持续 10 分钟升高。查看 `GET /api/v1/cmdb/audit/access?action=...`、策略列表和调用者角色/scope 变化，判断误配或探测。
- `NexusHilbertCMDBACLShadowWouldDeny`（warning）：shadow 仍有 would-deny。核对日志中的 `cmdb: acl shadow would deny` / 逐模型/节点/行/项日志，补显式策略或调整角色后再切 `enforce`。
- `NexusHilbertCMDBACLPolicyVersionChanged`（warning）：15 分钟内策略版本变化。确认变更为管理员预期操作，并核对 `policy_change` 审计。

## 策略管理与排障

- 策略管理（admin-only，机器 token 不可调用）：
  - `GET /api/v1/cmdb/acl/policies`
  - `POST /api/v1/cmdb/acl/policies`（幂等 upsert，`allow` 校验资源存在，`deny` 可预创建）
  - `DELETE /api/v1/cmdb/acl/policies/{id}`
- 策略变更、版本递增和 `policy_change` 审计在同一事务；策略列表缓存按租户和版本失效。
- 常见 403：
  1. 角色默认矩阵：`viewer` 只读、`user` 读写删导出、`admin`/superuser 全量；`read_sensitive`/`password_read` 默认仅 admin。
  2. 显式 `deny` 优先于 `allow`；模型级规则会被 CI 继承。
  3. 搜索/导出为空：可能模型或 CI 被显式 deny；检查策略列表与 `omitted_fields`。
  4. 跨租户 404/空结果：确认 JWT `tenant_id`（登录可选 `org:<id>`，API key 绑定创建租户）与数据 `tenant_id`。
- 访问审计查询：admin-only `GET /api/v1/cmdb/audit/access`（支持 `from/to/actor_user_id/action/resource_type/resource_id/tenant_id/limit`）。审计 detail 不含秘密值、请求正文或密码。

## 审计保留清理

`c_access_audits` 不自动清理，由显式维护命令执行：

```bash
# 先统计
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --dry-run --tenant-id default

# 按保留窗口删除（默认取 NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS=180）
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --tenant-id default
```

删除与 `audit_cleanup` 审计行在同一事务；`--tenant-id` 选择清理的租户（多租户需逐租户执行或单独运维流程）。

## 导出

- 服务端导出：`POST /api/v1/cmdb/export`。要求 `export`+`search` 权限；`secret` 永不导出；`sensitive` 在 `enforce` 下需 `read_sensitive`；返回 `omitted_fields`/`truncated`；成功前同步写 `export` 审计。
- 前端派生字段/非 CI 历史等本地导出：先调用 `POST /api/v1/cmdb/export/authorize` 校验 `export` 并写 `export_authorized_local` 审计，再生成文件。
