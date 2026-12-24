# CMDB 访问控制、租户与访问审计

适用：RFC-013 CMDB ACL（`off`/`shadow`/`enforce`）、租户隔离、敏感字段分级与服务端/本地导出审计。访问控制问题通常表现为 403、空搜索结果、导出字段缺失或审计写入失败；排查前先确认版本、部署拓扑、`NEXUS_HILBERT_CMDB_ACL_MODE` 和调用者 JWT 的 `tenant_id`。

## 变更前检查与备份

涉及 CMDB 升级、schema 迁移或切换 `enforce` 前，按顺序完成：

1. 确认当前镜像、ACL 模式、策略版本和健康状态：

   ```bash
   NS=cgzair-aiops
   kubectl -n "$NS" get deployment nexus-hilbert-cmdb -o jsonpath='{.spec.template.spec.containers[0].image}{"\n"}'
   kubectl -n "$NS" get deployment nexus-hilbert-cmdb \
     -o jsonpath='{range .spec.template.spec.containers[0].env[?(@.name=="NEXUS_HILBERT_CMDB_ACL_MODE")]}{.value}{"\n"}{end}'
   kubectl -n "$NS" port-forward svc/nexus-hilbert-cmdb 18082:8082 19102:9102
   # 另一终端：curl -fsS http://127.0.0.1:18082/healthz && curl -fsS http://127.0.0.1:18082/readyz
   ```

2. 保存当前 Deployment 配置（不含 Secret 值），便于回滚对照：

   ```bash
   kubectl -n "$NS" get deployment nexus-hilbert-manager nexus-hilbert-cmdb \
     nexus-hilbert-web nexus-hilbert-infra-connector -o yaml > /tmp/nexus-hilbert-deployments-before-change.yaml
   ```

3. 在 MySQL 执行逻辑备份，并校验压缩包完整性与备份标记。备份文件包含业务数据，必须使用 `0600` 权限保存、按数据保护要求加密/限制访问，禁止提交到仓库、打印内容或粘贴到日志：

   ```bash
   umask 077
   OUT=nexus-hilbert-mysql-$(date +%Y%m%d-%H%M%S).sql.gz
   kubectl -n "$NS" exec deployment/nexus-hilbert-mysql -- sh -c \
     'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump -uroot --single-transaction --quick \
      --routines --triggers --events --databases "$MYSQL_DATABASE"' | gzip -c > "$OUT"
   gzip -t "$OUT"
   zcat "$OUT" | tail -1 | grep -q -- '-- Dump completed'
   sha256sum "$OUT" > "$OUT.sha256"
   ```

   备份完成后确认文件大小非零、`gzip -t` 通过且包含 `-- Dump completed`；升级前还应确认备份存放位置在主机/磁盘故障范围之外，并记录对应镜像版本和回滚负责人。

4. 先以 `shadow` 运行并收集 would-deny 日志与指标，确认没有误拒绝和未评估入口，再切换 `enforce`。切换后检查 `GET /api/v1/cmdb/audit/access`、策略版本和告警没有异常。

## 模式与回滚

| 模式 | 行为 | 建议 |
| --- | --- | --- |
| `off`（默认） | 兼容旧行为，策略与租户边界不做拒绝；仅部分敏感审计仍生效 | 升级/回滚后的兼容态 |
| `shadow` | 正常响应，同时在日志记录逐模型/节点/行/项 would-deny；指标记为 `mode="shadow"` | 切换 `enforce` 前先运行并清理差异 |
| `enforce` | 在已接入入口执行拒绝并写访问审计；`secret`/`sensitive` 字段按分级过滤 | 生产启用目标态 |

### 模式切换（Kubernetes）

```bash
NS=cgzair-aiops
# 例：切换为 shadow；enforce/off 同理
kubectl -n "$NS" set env deployment/nexus-hilbert-cmdb NEXUS_HILBERT_CMDB_ACL_MODE=shadow
kubectl -n "$NS" rollout status deployment/nexus-hilbert-cmdb --timeout=180s
kubectl -n "$NS" logs deployment/nexus-hilbert-cmdb --tail=50 | grep 'cmdb access control mode'
```

重启后必须确认日志中的 `acl_mode` 与预期一致、`/healthz` 和 `/readyz` 返回 200；enforce 下检查 `/metrics` 中 `nexus_hilbert_cmdb_acl_decisions_total` 是否同时出现 allow/deny。

### 回滚

- **仅回滚 ACL 策略行为**：将 `NEXUS_HILBERT_CMDB_ACL_MODE` 调回 `shadow` 或 `off` 并重启 CMDB 服务即可关闭 ACL 拒绝；策略表、版本表、`tenant_id` 列和访问审计保留，无需删列/删表。回滚前确认不会因此重新开放敏感字段或跨租户数据。
- **回滚应用版本或 schema**：新增 `tenant_id` 列、复合唯一索引及相关表由启动 AutoMigrate 管理，当前没有独立的 `TENANT_MODE` kill switch。回滚旧镜像前先确认旧版本能兼容当前 schema；若不兼容，需停止 CMDB 写流量（`kubectl -n "$NS" scale deployment/nexus-hilbert-cmdb --replicas=0`），使用变更前备份恢复 MySQL 后再启动旧镜像。恢复备份会丢弃备份点之后的写入，必须由负责人确认并验证健康检查、迁移日志和关键数据数量。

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
# Docker Compose 部署
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --dry-run --tenant-id default
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --tenant-id default

# Kubernetes 部署（先 dry-run；--skip-migrations 仅允许用于 dry-run）
NS=cgzair-aiops
kubectl -n "$NS" exec deployment/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --cleanup-access-audits --dry-run --skip-migrations --tenant-id default
kubectl -n "$NS" exec deployment/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --cleanup-access-audits --tenant-id default
```

保留窗口默认取 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS=180`，可用 `--audit-retention-days` 覆盖；删除与 `audit_cleanup` 审计行在同一事务；`--tenant-id` 选择清理的租户（多租户需逐租户执行或单独运维流程）。正式清理命令会执行幂等启动迁移并获取迁移锁，建议在维护窗口或单独一次性 Job 中运行；当前 Kubernetes 清单尚未配置自动清理 CronJob。

## 导出

- 服务端导出：`POST /api/v1/cmdb/export`。要求 `export`+`search` 权限；`secret` 永不导出；`sensitive` 在 `enforce` 下需 `read_sensitive`；返回 `omitted_fields`/`truncated`；成功前同步写 `export` 审计。
- 前端派生字段/非 CI 历史等本地导出：先调用 `POST /api/v1/cmdb/export/authorize` 校验 `export` 并写 `export_authorized_local` 审计，再生成文件。


## 变更确认清单

- [ ] 已记录当前镜像、ACL 模式、策略版本和健康检查结果。
- [ ] 已保存变更前 Deployment 配置（不含 Secret 值）。
- [ ] 已完成 MySQL 逻辑备份，校验 `gzip -t`、`-- Dump completed` 和 SHA-256，备份位置与权限符合数据保护要求。
- [ ] 已从 `shadow` 收集并评审 would-deny 日志/指标；切 `enforce` 后已确认没有异常 403 与审计写入失败。
- [ ] 已确认回滚负责人、回滚窗口和恢复备份步骤；知道回滚将丢弃备份点之后的写入。
- [ ] 已确认 Prometheus 的 `nexus-hilbert-cmdb-acl` 告警组已加载到实际运行配置（仅在仓库文件中存在不算完成）。
