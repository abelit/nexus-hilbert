# CMDB 只读基线采集

本清单用于在不修改 CMDB 数据/schema 的前提下采集主机模型、数据质量、主机映射和生命周期基线。适用于上线前检查、升级前后对比和定期巡检。

## 前提

- 目标库已经由正常启动或升级流程完成迁移，schema 为当前版本；
- 使用**只读数据库账号或只读副本**，不要在未备份的生产主库上执行写命令；
- 连接配置只从环境变量读取，前缀为 `NEXUS_HILBERT_`（不会自动加载 `.env`）；
- 本地运行采集脚本需要 `python3`（用于校验每个命令的 stdout 是单个 JSON 对象）：

| 变量 | 说明 |
| --- | --- |
| `NEXUS_HILBERT_DB_DIALECT` | `mysql`（默认）或 `sqlite` |
| `NEXUS_HILBERT_DB_DSN` | MySQL DSN，建议包含 `parseTime=true` |
| `NEXUS_HILBERT_DB_PATH` | SQLite 文件路径（仅 `sqlite`） |
| `NEXUS_HILBERT_DB_MAX_OPEN_CONNS` / `_IDLE_CONNS` | 基线采集建议 `2` / `1`，避免占用业务连接预算 |

> 本地二进制读取的是 `NEXUS_HILBERT_DB_*`；Compose 里的 `NEXUS_HILBERT_CMDB_DB_*` 只是宿主机 `.env` 到容器环境的映射变量，直接运行二进制时不会读取这些映射名。

## 严格只读：`--skip-migrations`

CMDB CLI 默认在**所有命令之前**执行 `cmdbdata.Migrate`（AutoMigrate、语义回填、迁移锁），即使命令本身是只读或带 `--dry-run`。这会让只读副本/只读账号在启动阶段失败，也可能修改 schema 或回填数据。

为此新增：

```bash
--skip-migrations
```

- 仅允许与只读命令组合：`--quality-report`、`--quality-findings`、`--check-schema-compatibility`、`--plan-host-mapping`、`--plan-relation-split`、`--plan-service-layers`、`--plan-choice-repair`、`--cleanup-access-audits --dry-run`、`--migrate-host-attribute-types --dry-run`、`--ensure-builtin-choices --dry-run`、`--apply-host-mapping --dry-run`、`--backfill-model-aliases --dry-run`、`--backfill-model-uuids --dry-run`，以及 `--sweep-short-lived --dry-run`；
- 与任何写命令（例如 `--cleanup-relations`、`--ensure-builtin-models`、`--sweep-short-lived` 非 dry-run、`--apply-*`）组合会在启动前被拒绝；
- 跳过迁移意味着脚本**假设 schema 已就绪**；如果库未迁移，命令会直接报缺表/缺列错误，而不是自动升级；
- 未知选项（如拼写错误）现在会直接报错退出，不会静默忽略后启动 HTTP 服务。

SQLite 使用 `--skip-migrations` 可以在只读文件上读取（已验证空库/已迁移库只读文件可读取），但 SQLite 仍会启用 WAL 连接参数；生产基线优先使用 MySQL 只读账号/副本或数据库快照。

## 一键采集脚本

脚本：[`scripts/cmdb-readonly-baseline.sh`](../../scripts/cmdb-readonly-baseline.sh)

```bash
# 1. 构建二进制（或使用已安装的 /nexus-hilbert-cmdb）
make build-nexus-hilbert-cmdb

# 2. 导出数据库连接信息（不要把密码写进命令历史/文档）
export NEXUS_HILBERT_DB_DIALECT=mysql
export NEXUS_HILBERT_DB_DSN='reader:password@tcp(cmdb-ro:3306)/nexus_hilbert?parseTime=true&charset=utf8mb4&loc=Local'
export NEXUS_HILBERT_DB_MAX_OPEN_CONNS=2
export NEXUS_HILBERT_DB_MAX_IDLE_CONNS=1

# 3. 采集到私有目录
scripts/cmdb-readonly-baseline.sh \
  --output-dir /tmp/cmdb-baseline-$(date +%Y%m%d)
```

脚本依次执行以下 5 条命令，全部带 `--skip-migrations`：

```bash
bin/nexus-hilbert-cmdb --check-schema-compatibility --skip-migrations
bin/nexus-hilbert-cmdb --quality-report             --skip-migrations
bin/nexus-hilbert-cmdb --quality-findings           --skip-migrations
bin/nexus-hilbert-cmdb --plan-host-mapping          --skip-migrations
bin/nexus-hilbert-cmdb --sweep-short-lived --dry-run --skip-migrations --older-than 24h
```

脚本行为：

- 每个命令的 stdout 写入 `<name>.json`，stderr 写入 `<name>.stderr.log`；
- 用 `python3` 校验 stdout 是单个 JSON 对象（防止慢查询日志等非 JSON 文本污染）；
- 输出 `summary.tsv`，逐行记录命令、退出码、JSON 是否合法和文件路径；
- 任一命令退出非零或 stdout 不是合法 JSON 时，脚本仍会继续跑完其余命令，最后以非零退出；
- `umask 077`，输出文件仅当前用户可读；输出可能包含主机名、IP、归属团队等资产信息，请按内部数据要求保存/清理。

### 在容器内手工执行（无需本地拷贝二进制）

Compose：

```bash
docker compose -f /opt/nexus-hilbert/docker-compose.yml exec -T nexus-hilbert-cmdb \
  /nexus-hilbert-cmdb --quality-report --skip-migrations \
  > /tmp/cmdb-quality.json
```

Kubernetes：

```bash
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --quality-report --skip-migrations \
  > /tmp/cmdb-quality.json
```

容器内环境通常使用服务自身的可写 DSN；若要求数据库层面也严格只读，应为基线单独创建只读 Secret 的一次性 Pod/Job，或使用本地二进制连接只读副本。

## HTTP 只读接口（不触发迁移）

运行中的 CMDB 服务已提供只读接口，不会执行启动迁移：

```text
GET /api/v1/cmdb/schema/compatibility
GET /api/v1/cmdb/quality
GET /api/v1/cmdb/quality/findings
GET /api/v1/cmdb/quality/history?limit=20
```

- 需要有效的 Bearer token（登录流程见现有安装文档）；通过 nginx 访问时前缀为 `/api/v1/cmdb`；
- `quality/findings` 支持全部阈值查询参数，未传使用默认值；
- `POST /api/v1/cmdb/quality/snapshots` 仅 admin 可调用，会写入一条趋势快照，不属于只读基线；
- `--plan-host-mapping` 和 `--sweep-short-lived --dry-run` 没有 HTTP 入口，只能用 CLI。

## 每个结果看什么

| 输出文件 | 重点字段 | 通过/处理建议 |
| --- | --- | --- |
| `schema-compatibility.json` | `compatible`、`errors`、`warnings`、`issues[]` | `compatible` 必须为 `true`（`errors=0`）；`warning` 记录运维自定义漂移，不要用 bootstrap 盲目覆盖 |
| `quality-report.json` | `hosts`/`platforms`/`clusters` 覆盖率、`service_instances`、`relation_quality`、`identity`、`lifecycle` | 记录基线；缺失率、孤儿边、缺证据边、stale 身份、生命周期缺失进入治理清单 |
| `quality-findings.json` | `total`、`thresholds`、`findings[]` | 查看 `severity=critical/warning` 的 `code`/`subject`；CLI 可加 `--fail-on-findings` 作为定时任务/CI 门禁（有 finding 即 exit 1） |
| `host-mapping-plan.json` | `total_instances`、`mappable`、`review_count`、`review[]`、`conflicts[]`、`missing_sources`/`missing_targets` | 冲突和 review 项需要人工裁决；只读计划不会写 host/identity |
| `short-lived-sweep-dry-run.json` | `dry_run=true`、`scanned`、`retired[]` | 核对计划退休的短生命周期实例；确认后再另行执行非 dry-run 命令 |

说明：

- `--sweep-short-lived --dry-run` 需要 `service_instance` 模型及 `observed_at`/`lifecycle_status` 属性；模型缺失时该命令会报错并在 summary 中记录失败，其余命令仍会产出结果；
- `--quality-findings` 默认使用 `DefaultQualityThresholds()`；需要自定义阈值时使用 HTTP `GET /quality/findings?...`，或后续在 CLI 增加阈值参数；
- 实际生产基线结果按日期记录到 `docs/test/cmdb-baseline-YYYYMMDD.md`（不要把含真实 IP/主机名的结果直接提交到公开 fork 或其他仓库）。

## 本地验证

```bash
bash scripts/test-cmdb-readonly-baseline.sh
```

测试使用伪二进制校验 5 条命令参数（含 `--skip-migrations`）、JSON 校验、失败继续执行和非法 JSON 拒绝；已接入 `make test-cmdb-baseline` 和 CI 的部署检查。
