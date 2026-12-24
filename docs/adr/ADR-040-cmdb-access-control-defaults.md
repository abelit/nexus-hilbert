# ADR-040：CMDB 访问控制的默认矩阵、租户键、审计保留与跨租户边界

Status: Accepted — 2026-12-24

## 背景

[RFC-013](../rfc/RFC-013-cmdb-access-control-multitenancy.md) 定义了 CMDB 的模型/CI 级 ACL、敏感字段分级、访问审计和租户隔离方案，并留下 Q1–Q5 五个需要产品/安全确认的问题。实现已经按 RFC 推荐默认值完成 P1–P3（见 [M5 实施记录](../design/cmdb-host-platform-m5-decisions.md) 5.9–5.12），本 ADR 固化这些默认决策，避免实现与后续策略配置继续漂移。

## 决策

1. **Q1 租户标识（字符串 `tenant_id`）**
   - 使用字符串 `tenant_id`，默认保留值 `default`，合法字符集为 `[A-Za-z0-9._:-]{1,64}`。
   - 由 JWT `tenant_id` claim 传入，auth middleware 校验非法 claim 并拒绝；manager 调用 CMDB 透传调用者租户。
   - IAM 登录可显式选择 `default` 或 `org:<id>`：`org:<id>` 校验用户当前成员关系，superuser/admin 可显式跨租户选择；refresh 保留租户并重新校验。
   - API access key 创建时绑定创建者当前租户，exchange 写入 token `tenant_id`；不提供客户端自行指定任意租户的入口。

2. **Q2 默认角色矩阵**
   - `admin`/superuser 全量允许；`user` 保留 read/search/impact/write/delete/export/resolve_identity；`viewer` 仅 read/search/impact/resolve_identity。
   - 机器 token 按 scope：`cmdb:read` 只读、`cmdb:write` 读写删除、`cmdb:projection` 仅 projection_write。
   - `read_sensitive`、`password_read`、`manage_schema`、`manage_acl`、`audit_read` 默认仅 admin/superuser；需要扩权时用显式 `allow`，部署方可用 `deny` 收窄角色。

3. **Q3 审计保留与采样**
   - 访问审计默认保留 180 天，通过 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS` 或 `--audit-retention-days` 调整；清理由显式 `--cleanup-access-audits` 命令执行，删除与 `audit_cleanup` 审计行同事务。
   - 默认只强制写入密码读取、敏感字段读取、导出、策略变更和拒绝审计；不默认对 `public/internal` 普通读取全量审计，采样不在首期实现。
   - 审计 detail 只保留元数据，不写秘密值、请求正文、密码或文件内容。

4. **Q4 字段加密与审批流（后续独立 RFC）**
   - 本阶段只做字段分级、访问控制、导出过滤与审计；数据库层字段加密、密钥轮换和密码读取审批流不在本 ADR 范围内，需按独立 RFC 设计并评估密钥管理/性能/迁移。
   - 现有 `password_read` 管理门禁、显式读取审计和响应 no-store 保持有效。

5. **Q5 跨租户共享**
   - 默认禁止跨租户读取、关系、搜索和影响面共享；不根据关系边、名称或 `owner_team` 推断租户归属。
   - 如未来需要共享平台 CI/外部身份，必须单独定义显式、可审计、带审批的共享策略，不在本阶段隐式放宽。

## 影响

- 现有单租户部署继续使用 `default`，`off` 模式保持兼容；`shadow` 先收集 would-deny，`enforce` 才执行拒绝。
- 策略管理与审计查询保持 admin-only；策略变更、版本递增和 `policy_change` 审计同事务，策略缓存按租户和版本失效。
- 生产启用 `enforce` 前按 [CMDB 访问控制 Runbook](../runbooks/cmdb-access-control.md) 核对 shadow 差异、策略和告警；回滚只需将 `NEXUS_HILBERT_CMDB_ACL_MODE` 调回 `shadow`/`off`，保留表和列。
