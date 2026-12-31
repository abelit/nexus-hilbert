# CMDB 独立服务部署说明

CMDB 从 manager 进程拆出后由 `nexus-hilbert-cmdb` 独立提供服务。manager 继续提供登录、设备、监控、告警等 API；nginx 按路径把 `/api/v1/cmdb/*` 转给 CMDB。

## 服务与端口

| 服务 | 容器端口 | 宿主机端口 | 用途 |
| --- | --- | --- | --- |
| `nexus-hilbert-manager` | 8080 / 9100 | 仅 9100 | manager API 与 metrics |
| `nexus-hilbert-cmdb` | 8082 / 9102 | 仅 `${NEXUS_HILBERT_CMDB_METRICS_PORT:-9102}` | CMDB API 与 metrics |
| `nexus-hilbert-nginx` | 443 / 80 | `${NEXUS_HILBERT_HTTP_PORT:-443}` 等 | TLS、SPA、反代 |

CMDB API 不直接发布到宿主机；外部访问走 `https://<host>/api/v1/cmdb/*`。

## 必需环境变量

| 变量 | 说明 |
| --- | --- |
| `NEXUS_HILBERT_JWT_SECRET` | 与 manager 必须一致；CMDB 只验签。轮换时同时更新两个容器。 |
| `NEXUS_HILBERT_SECRET_KEY` | `secretbox` 的 at-rest key；发现账号与触发器凭据依赖它。未设置时回退到 JWT 派生 key，但仍建议显式设置。 |
| `NEXUS_HILBERT_DB_DSN` | 默认由 install compose 用 `MYSQL_PASSWORD` 拼出，指向同一个 `nexus_hilbert` 库。 |
| `NEXUS_HILBERT_CMDB_HTTP_ADDR` / `NEXUS_HILBERT_CMDB_METRICS_ADDR` | 默认 `:8082` / `:9102`，一般不需要改。 |
| `NEXUS_HILBERT_CMDB_DB_MAX_OPEN_CONNS` / `NEXUS_HILBERT_CMDB_DB_MAX_IDLE_CONNS` | 默认 `20` / `5`；与 manager 的 `50` / `10` 一起计入 MySQL 连接预算。 |
| `NEXUS_HILBERT_CMDB_METRICS_PORT` | 宿主机 metrics 端口，默认 `9102`。 |
| `NEXUS_HILBERT_CMDB_FILE_DIR` | 本地附件目录，容器内默认 `/var/lib/nexus-hilbert/cmdb-files`；compose 会把它 bind-mount 到 `${NEXUS_HILBERT_DATA_DIR}/cmdb-files`。 |
| `NEXUS_HILBERT_CMDB_FILE_BACKEND` | 首次启动的 backend：`local`（默认）或 `s3`。 |
| `NEXUS_HILBERT_CMDB_S3_ENDPOINT_URL` / `_ACCESS_KEY` / `_SECRET_KEY` / `_BUCKET_NAME` / `_REGION` / `_USE_SSL` | S3 首次启动默认值，用于预填管理页；compose 默认指向内置 RustFS。 |
| `NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL` | kkFileView 的浏览器地址；留空时由 `NEXUS_HILBERT_PUBLIC_URL + /file-preview/onlinePreview` 派生。 |
| `NEXUS_HILBERT_CMDB_FILE_FETCH_BASE_URL` | kkFileView 拉取签名附件的 CMDB 地址，默认 `http://nexus-hilbert-cmdb:8082`；可在「设置 → 文件预览 → 文件访问地址」运行时修改。 |
| `NEXUS_HILBERT_CMDB_FILE_PREVIEW_INTERNAL_URL` | CMDB 侧探测 kkFileView 的内部地址，默认 `http://kkfileview:8012`。 |
| `NEXUS_HILBERT_KKFILEVIEW_BASE_URL` | kkFileView 浏览器侧路径前缀，默认 `/file-preview`，必须与 nginx 的 `/file-preview/` 和 `KK_CONTEXT_PATH` 一致；使用相对路径避免代理后生成 `http://host:80` 的 CORS/混合内容地址。 |
| `NEXUS_HILBERT_CMDB_FILE_MAX_MB` | 管理员保存存储设置前的单文件上限，默认 `50`。 |
| `NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL` | 数据质量监控器评估周期，默认 `5m`；`0` 关闭。周期评估会刷新 `/metrics` 并支持可选趋势快照；指标与告警见 [CMDB 数据质量监控与告警](../runbooks/cmdb-data-quality.md)。 |
| `NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL` | 自动记录质量趋势快照的周期，默认 `0`（关闭）。启用后启动时先记录一次，之后按周期写入 `c_quality_snapshots`。 |
| `NEXUS_HILBERT_CMDB_ACL_MODE` | RFC-013 访问控制模式：`off`（默认，兼容当前行为）、`shadow`（评估并记录 would-deny，不拒绝）、`enforce`（对已接入入口执行拒绝）。策略管理见 `GET/POST/DELETE /v1/cmdb/acl/policies`；运维与告警见 [CMDB 访问控制与访问审计](../runbooks/cmdb-access-control.md)。 |
| `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS` | 访问审计保留天数，默认 `180`；仅作为 `--cleanup-access-audits` 维护命令的默认窗口，不会自动删除审计数据。可用 `--audit-retention-days` 覆盖。 |
| `RUSTFS_ACCESS_KEY` / `RUSTFS_SECRET_KEY` | 内置 RustFS 凭据；`install.sh` 会生成 blank 的 secret。 |
| `RUSTFS_REGION` / `NEXUS_HILBERT_RUSTFS_IMAGE` | RustFS 区域（默认 `us-east-1`）与镜像覆盖。 |
| `NEXUS_HILBERT_OTEL_ENDPOINT` / `NEXUS_HILBERT_OTEL_SAMPLING_RATIO` | 可选；默认 `tempo:4318`，采样 `1`。 |

## 文件存储与预览

CMDB 文件属性的附件由 `nexus-hilbert-cmdb` 自己管理；compose 同时提供内置 RustFS（S3 兼容对象存储）和 kkFileView：

- 默认本地存储写在 `${NEXUS_HILBERT_DATA_DIR}/cmdb-files`，容器内 `/var/lib/nexus-hilbert/cmdb-files`，运行用户 uid `65532`。该目录已加入 `install.sh` / `upgrade.sh` 的目录权限初始化，需要纳入备份。
- `rustfs` 使用 `${NEXUS_HILBERT_DATA_DIR}/rustfs`（uid `10001`），S3 API 只在 `127.0.0.1:9000` 暴露，控制台在 `127.0.0.1:9001`；默认镜像为 `harbor.aiops.cgzair.com/aiopsnexusnova/rustfs:latest`，无法拉取时用 `NEXUS_HILBERT_RUSTFS_IMAGE` 指向可访问的 RustFS 镜像。CMDB 通过 compose 网络使用 `http://rustfs:9000`；首次上传/测试会自动创建 `cmdb-files` bucket。
- 在「设置 → 文件存储」切到 S3/MinIO 即可使用 RustFS；S3 字段已由 compose 预填。切换不会迁移旧文件，旧附件仍按上传时记录的 backend 读取。多副本部署应使用共享 S3，而不要依赖单机 RustFS 卷。
- 本地单文件默认上限 50 MB；nginx 对 `/api/v1/cmdb/` 使用 60 MB 的请求上限以容纳 multipart 开销。调大单文件上限时同步调整 nginx 和 `NEXUS_HILBERT_CMDB_FILE_MAX_MB`。
- 预览由内置 kkFileView 提供，nginx 将其挂在同源的 `/file-preview/`；`NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL` 留空时自动使用 `${NEXUS_HILBERT_PUBLIC_URL}/file-preview/onlinePreview`。在「设置 → 文件预览」可选择内置服务（固定同源 `/file-preview/onlinePreview`）、自定义外部 kkFileView 地址或关闭预览；关闭后只保留上传和下载。kkFileView 必须能访问 CMDB 的签名预览 URL：「设置 → 文件预览 → 文件访问地址」控制该地址，内置 compose 默认 `http://nexus-hilbert-cmdb:8082`，留空则回退到前端构建时的 `VITE_FILE_API_BASE_URL` 或浏览器 origin。若前后端分离或 kkFileView 不在 compose 网络内，在这里填写 kkFileView 能访问的 CMDB 地址（如 `http://host.docker.internal:5000`），无需重新构建前端。内置 kkFileView 使用 `KK_BASE_URL=/file-preview` 生成浏览器侧的同源地址；不要改成 `http://...`，否则 xlsx 的 LuckyExcel 会请求 `http://` 地址并被 HTTPS 控制台的同源/混合内容策略拦截。未配置或关闭预览服务时附件仍可下载。

管理接口（`/api/v1/cmdb`，JWT）：

| 方法 | 路径 | 权限 |
| --- | --- | --- |
| GET/PUT/POST | `/file-storage`, `/file-storage/test` | admin |
| GET | `/file-preview` | 任意已认证用户（预览组件需要） |
| PUT/POST | `/file-preview`, `/file-preview/test` | admin |
| POST/GET/DELETE | `/ci/files` | 任意已认证用户 |
| POST | `/ci/files/preview-url` | 任意已认证用户 |
| GET | `/ci/files/public/{capability}` | 无 Bearer；短期 HMAC capability |

## 访问审计保留清理

`c_access_audits` 不会自动删除旧行；由运维显式执行保留清理（默认 180 天，可用 `--audit-retention-days` 或 `NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS` 调整）：

```bash
# 仅统计将被清理的旧审计行
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --dry-run

# 删除截止时间之前的审计行；有删除时在同一事务写入 audit_cleanup 审计行
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --cleanup-access-audits --audit-retention-days 180
```

清理输出 JSON 统计（`cutoff`、`dry_run`、`matched`、`deleted`、`audit_recorded`），不包含审计行内容或任何字段值。多租户部署可用 `--tenant-id <id>` 为任何维护命令指定租户；JWT 中的 `tenant_id` claim 必须符合 `[A-Za-z0-9._:-]{1,64}`，缺省未携带时为 `default`。

## 主机属性类型迁移

历史库中的 `host.mem_total_bytes` / `host.disk_total_bytes` 可能以 TEXT 存储，而模型契约要求 FLOAT。使用显式维护命令校验并转换（先备份数据库，写入期间建议停止写入或使用维护窗口）：

```bash
# 仅校验和统计，不写入
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --migrate-host-attribute-types --dry-run

# 事务内将文本值迁移到 FLOAT 表并更新属性类型；重复执行幂等
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --migrate-host-attribute-types
```

命令输出每个属性的行数与迁移结果；遇到空值、非数字或负值会整体失败并回滚。`--skip-migrations` 仅允许与 `--migrate-host-attribute-types --dry-run` 组合。

## 内置属性 Choice 值补齐

模型契约声明了静态 choice 值，但历史共享属性可能已有其他业务的值（例如 `cluster_type` 同时被 `db_cluster`/`cache` 使用）。使用显式修复命令只追加缺失值，不删除、不重写已有值：

```bash
# 预览将追加的 choice 值
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --ensure-builtin-choices --dry-run

# 追加缺失值（幂等，保留既有值与 label）
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --ensure-builtin-choices
```

`--skip-migrations` 仅允许与 `--ensure-builtin-choices --dry-run` 组合。

## 存量主机/平台映射回填

在 review 项评审后，将可映射的 legacy `server` / `vserver` / `vmware` CI 回填为 `host` / `platform` CI，并写入 `(legacy, source_model, source_id)` 外部身份、镜像目标关系、按 `app_instance.uuid == service_instance_code` 补齐 `service_instance` 生命周期和宿主关系。legacy CI 与关系保留不删除。

```bash
# 在事务中模拟完整回填并回滚，检查计数和错误
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --apply-host-mapping --dry-run

# 执行回填（幂等，可重复执行）
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --apply-host-mapping
```

`virtual_platform` 的 `platform_type` 会按 `platform_provider`/名称中的明确厂商语义自动分类（VMware/KVM → virtualization，深信服/超融合 → hci，私有云/OpenStack → private_cloud）；仍无法判断的 review 项可通过显式覆盖参数处理：

```bash
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --apply-host-mapping \
  --host-kind-overrides '4971=physical_server,4976=virtual_machine' \
  --platform-type-overrides '1817=private_cloud'
```

覆盖参数只接受合法的 `host_kind`/`platform_type` 值，并且仅对 `--apply-host-mapping` 生效。

`--skip-migrations` 仅允许与 `--apply-host-mapping --dry-run` 组合。

## 新模型标准字段（uuid/name/alias）

`host`、`platform`、`cluster`、`k8s_node`、`k8s_workload`、`database`、`cache`、`message_queue` 均包含 `uuid`、`name`、`alias` 标准属性；`business_service`、`application_service`、`service_instance` 同样包含 `name`、`alias`。`uuid` 沿用 vserver 的 ID 字段约定：text、唯一、必填、system 所有权；CI 响应顶层 `id` 仍为数据库主键（`id` 是搜索 DSL 保留字段，不能作为属性名）。模型专属业务编码继续作为领域属性保留用于查找。新建和引导的内置模型统一以 `uuid` 为标识属性、`name` 为显示属性。

升级后先执行 bootstrap 补齐 `uuid`/`alias` 属性和绑定，再回填已有 CI：

```bash
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --ensure-builtin-models

# 预览：uuid 优先沿用合法唯一键 UUID，否则生成确定性 UUIDv5；alias 缺失取 name
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --backfill-model-uuids --dry-run
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --backfill-model-aliases --dry-run

docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --backfill-model-uuids
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --backfill-model-aliases
```

`--skip-migrations` 仅允许与对应 `--dry-run` 组合。

## 模型标识与显示属性归一（uuid/name）

`--normalize-model-identity` 将全部未删除模型的标识属性切换为 `uuid`、显示属性切换为 `name`。切换前会为缺少 `uuid` 的已有 CI 按原标识值生成确定性 UUIDv5（原值已是 UUID 则沿用），并为缺少 `name` 的 CI 从原显示属性或原标识值回填名称；已有非空值不覆盖，重复执行无变更。命令在单个事务内执行，建议先备份：

```bash
# 预览变更、回填数量和跳过项
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --normalize-model-identity --dry-run

# 应用模型标识/显示属性和 CI 值回填
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --normalize-model-identity
```

`--skip-migrations` 仅允许与 `--normalize-model-identity --dry-run` 组合。

## 健康检查

```bash
# 容器内 liveness
docker exec nexus-hilbert-cmdb /nexus-hilbert-cmdb --healthcheck

# compose healthcheck 状态
docker inspect --format '{{.State.Health.Status}}' nexus-hilbert-cmdb

# 通过 nginx 的 readiness（安装/升级也用它）
curl -fsSk https://localhost/cmdb-readyz

# 业务健康（需要 bearer token）
curl -fsSk -H "Authorization: Bearer $TOKEN" https://localhost/api/v1/cmdb/health
```

`/healthz` 只表示进程存活；`/readyz` 还要求数据库可达且 `c_schema_meta` 存在。首次启动或升级时 CMDB 需要先跑完 AutoMigrate，ready 之前 nginx 会返回 502。

## 只读基线采集

升级前后或定期巡检可通过 `--skip-migrations` 采集 schema 兼容性、数据质量、主机映射和生命周期基线，不会触发迁移或写 CI。脚本与完整清单见 [CMDB 只读基线采集](cmdb-readonly-baseline.md)。

```bash
scripts/cmdb-readonly-baseline.sh --output-dir /tmp/cmdb-baseline-$(date +%Y%m%d)
```

## 升级顺序

1. 拉取新镜像（install/upgrade 脚本用 `docker compose config --images` 自动包含 `nexus-hilbert-cmdb`）。
2. 同时 recreate `nexus-hilbert` 与 `nexus-hilbert-cmdb`。**不要**只升级 CMDB 而保留旧 manager：旧 manager 仍挂载 CMDB 路由，两个进程会竞争同一批表。
3. 等待 `/healthz` 与 `/cmdb-readyz` 同时通过。`upgrade.sh` 在任一失败时退出 1，并保留上一版 Edge 资产以便诊断。

CMDB 的迁移锁是 MySQL advisory lock `nexus_hilbert_cmdb_schema`。多副本启动时只有一个实例执行 AutoMigrate，其余等待；SQLite 本地模式使用数据库文件旁的 `.migrate.lock`。

## 回滚

- 恢复上一版 `deploy/install/docker-compose.yml`、`nginx.conf` 和 `NEXUS_HILBERT_VERSION`，重新 `up -d`。上一版 manager 会重新挂载 `/v1/cmdb`。
- CMDB 表只做增量变更，旧版本可忽略新增表；若新版本已写入旧代码不认识的数据，回滚前先备份数据库。
- 只回滚 `nexus-hilbert-cmdb` 服务时，`/api/v1/cmdb/*` 返回 502，manager 其它 API 不受影响；这适合先隔离 CMDB 故障。

## 排障

```bash
docker compose -f /opt/nexus-hilbert/docker-compose.yml logs --tail=200 nexus-hilbert-cmdb
docker compose -f /opt/nexus-hilbert/docker-compose.yml logs --tail=200 nginx
curl -fsSk https://localhost/api/v1/cmdb/health -H "Authorization: Bearer $TOKEN"
```

- `readyz` 503 且日志有 `cmdb schema missing`：迁移未完成或数据库连错。
- 502 且 `nexus-hilbert-cmdb` 容器在重启：看日志中的 `run cmdb migrations` 或 DSN 错误。
- 401：确认两个容器的 `NEXUS_HILBERT_JWT_SECRET` 一致，且浏览器 token 未过期。
- 403：CMDB 的写接口按 admin gate 拒绝；用管理员账号或检查 JWT 的 `role`/`is_superuser`。
