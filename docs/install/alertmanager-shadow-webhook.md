# Alertmanager 影子接收入口（M1）

本说明对应 [RFC-014](../rfc/RFC-014-aiops-alert-center.md) 与[Prometheus 接入设计](../superpowers/specs/2026-12-29-prometheus-alertmanager-ingest-design.md)的 M1 范围：接收 Alertmanager v4 webhook 并写入隔离影子表，用于验证五级契约、来源隔离和控制链路健康。**默认关闭，`shadow` 为默认模式**；`shadow` 不写正式 `alert_incidents`、通知、工作流、调查、工单或报表。M2.1 的 `active` 正式镜像写入需额外显式开启 `ACTIVE_WRITES`，仍不产生通知、工单或原生工作流副作用。

> M1.5 的真实影子流量和 Alertmanager 路由变更必须在 M0 阻塞项关闭并取得单独授权后进行。本文不授权修改线上 Alertmanager 配置或路由。

## 入口与鉴权

- 路由：`POST /api/v1/alerts/webhook/alertmanager`
- 鉴权：`Authorization: Bearer <NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN>`，服务端常量时间比较，支持轮换期双 token；与出站查询 Alertmanager 的凭据（`NEXUS_HILBERT_ALERTMANAGER_*`）完全独立。
- 默认关闭：未配置当前 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN`（即使仅配置了旧 token）、模式不是受支持的 `shadow`/`active`，或 `active` 未同时开启 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES` 时返回 `404`。
- 错误契约：凭据错误 `401`；非 `application/json` `415`；非法信封/未知字段/版本不是 `4` `400`；请求体超过 1 MiB 或单批超过 500 项 `413`；限流或内部暂时失败 `503`（带 `Retry-After`）。
- 成功返回逐项计数：`received/created/reopened/resolved/duplicate/stale/control/quarantined`。业务、控制（`severity=none`）和隔离三路互斥，混合批逐项提交。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN` | 空 | 当前 Bearer token；为空即禁用入口 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS` | 空 | 轮换期旧 token，可多个（逗号分隔）；仅在当前 token 存在时有效，单独配置不会启用入口 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_DOMAIN_ID` | `default` | 授权域，进入范围键 `shadow:<domain>` |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ORIGIN_ID` | `alertmanager-default` | 逻辑来源标识 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MODE` | `shadow` | `shadow` 写隔离影子表；`active` 需同时开启显式写入门；其他值入口保持关闭 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES` | `false` | M2 正式镜像写入显式门禁；即使 `MODE=active`，默认仍保持关闭 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_UID` | `default` | 未启用集群映射时的固定集群标识 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_LABEL` | `cluster` | 集群映射使用的标签名 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_MAP` | 空 | 逗号分隔 `labelValue=clusterUID`；空表示使用固定集群 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ALLOWED_ENVIRONMENTS` | 空 | 逗号分隔 `environment` 白名单；空表示不限制 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_EXPECTED_CONTROLS` | `Watchdog` | 期望持续 firing 的控制信号，逗号分隔 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_REPEAT` | `12h` | 已确认的控制信号重发间隔 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_GRACE` | `15m` | 重发间隔后的宽限期；超时未观测到即标记 `stale` |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_REQUEST_TIMEOUT` | `5s` | 单批处理超时 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MAX_INFLIGHT` | `4` | 单来源在途请求上限，超过返回 `503` |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_PER_SECOND` | `50` | 单来源令牌桶速率（请求/秒） |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_BURST` | `100` | 单来源令牌桶突发容量 |

变量样例见仓库根目录 `.env.example`、`deploy/.env.example` 与 `deploy/install/.env.example`。

## 原生 Kubernetes 清单（当前 `cgzair-aiops` 生产路径）

2026-12-30 只读核对显示当前集群的 `nexus-hilbert-manager` 由 `kubectl` 管理的原生清单（`app.kubernetes.io/managed-by=kubectl`），没有 Hilbert Helm release，因此生产接入准备使用 [manifests](../../deploy/kubernetes/nexus-hilbert/manifests/)：

- `manager.yaml` 的 ConfigMap 已声明 M1.4/M1.5 非敏感默认值（`MODE=shadow`、`DOMAIN_ID=default`、`ORIGIN_ID=kps-alertmanager`、集群 UID 候选、控制信号与限流参数）；token 不进入 ConfigMap。
- Deployment 对 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN` 与 `..._TOKEN_PREVIOUS` 使用 `secretKeyRef.optional: true`，引用 `nexus-hilbert-secrets` 同名 key。缺键时环境变量为空，入口保持 `404`，不会阻止 Pod 启动。
- `manifests` 目录不包含 `kind: Secret`。已有 Secret 的生产补发/轮换使用 [shadow-webhook-secret.sh](../../deploy/kubernetes/nexus-hilbert/manifests/shadow-webhook-secret.sh)，只修改这两个 key，不重写数据库、JWT 等其他字段；全新部署可由 `create-secrets.sh` 可选读取同名环境变量/.env 值（不会自动生成）。
- **镜像前置条件**：当前清单中的 manager 镜像仍是 M1 代码之前的版本；只有构建/推送包含 M1.4 的镜像并更新清单镜像引用后，配置才生效。镜像变更、迁移和回滚需遵守 [M1.5 准备与门禁](../superpowers/specs/2026-12-30-aiops-m1.5-shadow-rollout-prep.md)。
- **滚动更新**：原生 ConfigMap/Secret 变更不会自动重启 Pod；Deployment 为单副本 `Recreate`，重启有短暂中断。获得窗口授权后执行：

  ```bash
  kubectl -n cgzair-aiops rollout restart deployment/nexus-hilbert-manager
  kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=180s
  ```

  Secret 补发/轮换示例（token 文件权限建议 `0600`，不要写入 shell 历史或提交仓库）：

  ```bash
  deploy/kubernetes/nexus-hilbert/manifests/shadow-webhook-secret.sh --token-file /run/secrets/hilbert-shadow-token
  kubectl -n cgzair-aiops rollout restart deployment/nexus-hilbert-manager
  ```

## Kubernetes Chart 配置

`deploy/kubernetes/nexus-hilbert/values.yaml` 默认不创建 token（入口关闭）。启用影子接收时：

```yaml
secrets:
  alertmanagerWebhookToken: "<随机高强度 token>"
  # 轮换期可选：
  # alertmanagerWebhookTokenPrevious: "<旧 token>"
```

Chart 会把这些值写入 chart-managed Secret 并以 `secretKeyRef` 注入 manager，不进入 ConfigMap。若使用 `secrets.existingSecret`，上述 `alertmanagerWebhookToken*` values 会被忽略；请在现有 Secret 中提供 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN`（以及轮换期的 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS`），Chart 以 `optional: true` 引用，缺省键保持入口关闭。其他接收参数可放在 `manager.env` 中。仅修改 Secret 值（如替换当前 token 或使用 `existingSecret` 改键值）不会改变 Pod 模板，需显式 `kubectl -n <namespace> rollout restart deployment/<manager-deployment>`；单副本 `Recreate` 同样存在短暂中断。

## Token 轮换流程

1. 生成新 token，同时配置为新 `TOKEN` 并保留旧 token 在 `TOKEN_PREVIOUS`：原生清单使用 `shadow-webhook-secret.sh --token-file <new> --previous-file <old>`；Helm chart-managed Secret 设置 `alertmanagerWebhookToken` 与 `alertmanagerWebhookTokenPrevious`，或按 `existingSecret` 方式更新现有 Secret。
2. 在受授权的变更窗口内重启 manager 并确认就绪（原生 `kubectl rollout restart` + `rollout status`；Helm 可执行 `helm upgrade` 并在仅改 Secret 值时额外重启）。确认两个 token 均可按预期认证前，不改 Alertmanager。
3. 在受授权的变更窗口内更新 Alertmanager 的 webhook 凭据为新 token。此步骤属于路由/接收器变更，未获授权前不得执行。
4. 确认旧 token 已无流量、入口错误率无异常后，清除旧 token（原生 `--clear-previous`；Helm 清空 `alertmanagerWebhookTokenPrevious` 或从现有 Secret 移除该 key），重启 manager 并确认旧 token 返回 `401`。
5. 清理旧 token 的凭据来源；查询控制健康页时确认 `health.status` 正常。任何只设置或遗留 `TOKEN_PREVIOUS` 的配置都不会单独启用入口，但轮换过程仍应清理旧凭据。

## M1.5 上线前验证与安全顺序

完整门禁、证据清单和部署/回滚顺序见 [M1.5 影子接收准备](../superpowers/specs/2026-12-30-aiops-m1.5-shadow-rollout-prep.md)。在门禁关闭前不得添加线上 token、Alertmanager receiver 或路由。启用后的最小状态验证：

1. 删除 token key 并重启后：无鉴权 `POST /api/v1/alerts/webhook/alertmanager` 返回 `404`。
2. 添加 token 并重启后：无鉴权或错误 Bearer 返回 `401`；管理员 `GET /api/v1/alerts/control-signals` 返回 `enabled=true` 且无流量时 `health.status=never_seen`。
3. 仅在后端接收/影子路径已验证后，才在授权的 Alertmanager 配置中添加业务与控制两个 `continue: true` 同级路由及 `send_resolved: true` 接收器；保留原 Morse、Watchdog、InfoInhibitor 路径。
4. 用脱敏直接 webhook 样例验证 `200` 计数和隔离表写入，确认正式实例、通知、工作流、调查、工单、报表无新增；再观察控制健康、缺口计数、指标与审计（审计只含计数）。

## 控制健康与接入缺口

管理员会话可只读查询 `GET /api/v1/alerts/control-signals`（当前代码库没有独立运维角色，M1 使用 `admin` 权限；响应字段与查询参数如下）：

- 查询参数：`origin_id`、`cluster_uid`、`rule`、`health`（`healthy|stale|resolved|never_seen|unrecognized`）、`page`、`page_size`（最大 100）。
- `health.status`：`healthy`、`degraded`、`never_seen`、`disabled`。`Watchdog` 持续 firing 且最近观测不超过 `WATCHDOG_REPEAT + WATCHDOG_GRACE` 时健康；超时显示 `stale`，持续未见显示 `never_seen`。`InfoInhibitor` 只记录触发/恢复；其他 `none` 规则以 `unrecognized` 单列。
- `ingest.gaps` / `ingest.quarantine`：截断批次计数和隔离原因计数（不返回原始载荷、标签、注解或 token）。
- 控制信号与隔离记录不产生业务实例、通知、工作流或调查；响应带 `Cache-Control: no-store`。

## 指标与审计

低基数 Prometheus 指标：

- `nexus_hilbert_alertmanager_webhook_requests_total{outcome}`
- `nexus_hilbert_alertmanager_webhook_auth_failures_total`
- `nexus_hilbert_alertmanager_webhook_alerts_total{outcome}`

成功处理的批次通过全局审计中间件写入 `alert_ingest_batch` 事件，仅记录计数、版本、上游 status 和截断数，不记录 Bearer 头、完整标签或原始告警正文。认证失败单独计数并按分钟限频写入结构化告警日志。

## 回滚与限制

- 顺序撤回：先从 Alertmanager 移除新增影子 receiver/路由并复核原命中集，再停用 Hilbert 入口。
- 停用入口：原生清单执行 `shadow-webhook-secret.sh --disable` 后必须重启 manager（仅改 Secret 不会影响运行中进程的环境变量），入口恢复 `404`；Helm 移除 token key/value 后同样需要重启。隔离表、水位和任务保留用于对账。
- 未配置当前 token（包括仅设置 previous）时不启动影子任务 worker；已入队的任务会在重新启用后按租约恢复。
- 写入新等级或影子状态后，不应直接回退到只识别三级等级的旧二进制；先停用入口并保留隔离数据，按门禁文档评估回退限制。
- M1 不包含正式实例写入（M2）、归并算法（M3）和事件级 RCA（M4）。
- 当前代码已实现 M2.1 正式镜像写入的默认关闭路径：`MODE=active` 且 `ACTIVE_WRITES=true` 时，在同事务内写入 `alert_incidents`、带 `episode_id` 的 `alert_events`、轮次/水位和 `mirror_resolve` 任务；仍不发送通知、不建单、不触发原生工作流，也不开放旧静默。M2.2–M2.4 默认关闭代码路径和 M2.5 提升逻辑已实现。`POST /api/v1/alerts/ingest/promote-shadow` 是管理员专用的受控提升入口，仅允许 `domain_id=default`，用于暂停来源写入并对账后复制已核实活动轮次与水位；它不发送通知、不建单、不触发工作流。未获单独授权的生产切换仍不得开启该门禁。
