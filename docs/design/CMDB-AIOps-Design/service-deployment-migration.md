# service 与 app_cluster 迁移记录

日期 2026-12-26（UTC+8） · 目标模型 `business_service` / `application_service` / `service_catalog` / `deployment_group`

## 结果

| 旧模型 | 现场实例 | 迁移结果 |
| --- | ---: | --- |
| `service` | 151（原 149 + 示例 2） | 151/151 已映射：`business_service` 109（原 89 + 新 20）、`application_service` 17、`service_catalog` 25 |
| `app_cluster` | 173（原 172 + 示例 1） | 173/173 映射到 `deployment_group`，目标编码沿用旧 `uuid` |
| `app_instance` | 228（原 227 + 示例 1） | 228/228 已映射到 `service_instance` |
| `application` | 244（原 172 + 示例 72） | 244/244 已映射到 `application_service` |

迁移后有效实例数：`business_service` 147、`application_service` 338、`service_catalog` 199、`service_instance` 310、`deployment_group` 248。旧模型和旧记录均保留。

### service 决策

剩余 62 条未分类 `service` 按 owner 决策文件（`ci_id,target_model`）处理：

- 25 条 `asset_use_type=ledger` 的 IT 支撑/台账条目 → `service_catalog`
- 15 条 `environment=test` 条目 + 2 条多彩门户服务/接口 → `application_service`
- 13 条多应用目标、3 条服务间连接核心服务、2 条缺治理锚点、2 条 C00 示例 → `business_service`

执行命令：

```bash
kubectl -n cgzair-aiops exec -i deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --apply-service-layers --service-decisions - < decisions.csv
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --apply-service-edges
```

服务边投影结果：`business_service CONTAINS application_service` 现有 124 条（原 87 + 新建 37）；48 条因源 service 已映射到 `application_service` / `service_catalog` 跳过；4 条因目标应用服务已被其他业务服务包含而跳过。

### 治理关系补迁

执行 `--plan-service-governance` / `--apply-service-governance`：共 293 条旧治理关系中，补迁 212 条到 `business_service`：

- `product HAS_BELONGING business_service`：106 条（目标规则 R003）。
- `sla COVERS business_service`：106 条（目标规则 R118）。
- 其余 81 条因源 `service` 没有 `business_service` 映射未迁移：product 42 条、sla 39 条（对应映射到 `application_service` 或 `service_catalog` 的服务）。
- 复核：212 条 `inference` 边，二次 plan 为 existing 212 / planned 0 / skipped 81。

### 剩余关系补迁

执行 `--plan-service-residual-relations` / `--apply-service-residual-relations`，补齐 149 条旧关系：

- `members MANAGES service`：146 条全部映射为 `members MANAGES <目标服务模型>`：`business_service` 107、`application_service` 15、`service_catalog` 24。新增目标模型规则 `members MANAGES business_service/application_service/service_catalog`（M:N）。
- `service CONNECTS_TO service`：3 条全部映射：2 条映射为 `business_service CONNECTS_TO business_service`（新增 M:N 规则），1 条映射为现有规则 `application_service CALLS application_service`（模型对只允许一条规则，原 `CALLS` 规则优先，使用 `inference` 证据而不是 APM 观测）。
- 二次 plan：`existing=149 / planned=0 / skipped=0`，`rules_existing=5 / rules_planned=0`，幂等。
- `members MANAGES` 保留个人责任语义，没有推断 `members → team`；`CONNECTS_TO` 只作为邻接关系补迁，未新增 CALLS 观测证据。新增的 4 条模型关系规则可用同一迁移批次核对与回滚。

### 最后 133 条 DEPENDS_ON 与治理边补齐

执行 `--plan-service-relation-completion` / `--apply-service-relation-completion`：

- `service DEPENDS_ON application` 剩余 52 条全部投影：
  - 18 条（源服务已映射 `application_service`）复用现有 `application_service CALLS application_service` 规则（模型对只允许一条规则，现有规则为 CALLS），`evidence_source=inference`，不是 APM 观测。
  - 30 条（源服务映射 `service_catalog`）新增规则 `service_catalog DEPENDS_ON application_service`（M:N）后投影。
  - 4 条跨业务依赖（目标应用服务已归属其他业务服务）映射为 `business_service CONNECTS_TO business_service`（复用已有自对规则），目标端为该应用服务当前所属业务服务，保留原 `service→application` 关系及旧映射。
- 治理边 81 条全部投影：
  - `product HAS_BELONGING service` 剩余 42 条 → `product HAS_BELONGING application_service`（17）与 `product HAS_BELONGING service_catalog`（25），新增两条 M:N 规则。
  - `sla COVERS service` 剩余 39 条 → `sla COVERS application_service`（15）与 `sla COVERS service_catalog`（24），新增两条 M:N 规则。
- 汇总：469 条关系（DEPENDS_ON 176、HAS_BELONGING 148、COVERS 145）中，existing 336、本次新建 133、skipped 0；新建模型关系规则 5 条，复用现有规则 4 条。二次 plan 为 existing 469 / planned 0 / skipped 0 / rules_existing 9，幂等。
- 至此旧 `service` 的 618 条关系均有对应目标关系或保持旧记录可追溯。

### app_cluster → deployment_group

执行命令：

```bash
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --apply-deployment-groups --dry-run
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --apply-deployment-groups
```

结果：创建 173 个 `deployment_group`，写入 173 行 `deployment-groups` 批次映射，镜像 333 条结构关系：

- `application_service DEPLOYED_TO deployment_group`：144 条；23 条因 `application_service` 与旧 `app_cluster` 环境不一致保留在原图，未镜像。
- `deployment_group HAS_MEMBER service_instance`：189 条；27 条因 `service_instance` / 旧 `app_instance` 与 `app_cluster` 环境不一致保留在原图，未镜像。

`--plan-deployment-groups` 复核：173/173 existing mappings，关系 planned 0、existing 333、skipped 50，二次执行幂等。

## 代码与限制

- `--service-decisions` 支持 `service_catalog` 目标，也支持 `-` 从标准输入读取决策 CSV。
- 修正 `MANAGES` 与旧 `manage` 治理锚点识别；服务层普通创建路径跳过目标模型的 `source_owned` / `system` 字段，避免权限拒绝。
- 新增 `--plan-deployment-groups` / `--apply-deployment-groups`；读取旧模型继承字段（如 `base_model` 的 `environment` / `name` / `data_status`），并兼容源 `app_instance` 环境作为成员环境校验。
- 旧 CI、旧关系和旧字段均未修改；新映射记录在 `c_ci_layer_mappings`（批次 `service-layers` / `deployment-groups`），新镜像关系证据为 `inference`。
- 50 条跨环境结构关系已在 2026-12-27 通过 `legacy-relation-completion` 批次补迁（见下文）；4 条应用服务包含冲突、48 条映射到非业务服务的 `service` 边仍需业务负责人复核；旧图可继续用于追溯。
- 回滚基础：按映射批次和旧标识定位新目标（`deployment_group_code = app_cluster.uuid`，服务目标唯一键沿用源 uuid）；先核实新目标的额外引用，再按批次清理目标、映射及对应 `inference` 边，旧数据不受影响。

## 2026-12-27 待迁移旧关系边与证据缺口补迁

部署镜像 `harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-cmdb:legacy-relation-completion-20261227` 后执行：

```bash
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --skip-migrations --plan-legacy-relation-completion
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --skip-migrations --apply-legacy-relation-completion --dry-run
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-cmdb -- \
  /nexus-hilbert-cmdb --apply-legacy-relation-completion
```

（实际 apply 不带 `--skip-migrations`，由启动迁移保持幂等。）

补迁结果：

- `application_service DEPLOYED_TO deployment_group`：新增 23 条跨环境边（原有 144 条 inference）。
- `deployment_group HAS_MEMBER service_instance`：新增 27 条跨环境边（原有 189 条 inference）。
- `service_instance DEPENDS_ON db_cluster`：新增 120 条，来源为旧 `app_instance DEPENDS_ON db_cluster` 直连证据。
- `service_instance RUNS_ON container`：新增 7 条，补齐旧 `app_instance RUNS_ON container` 缺失的容器证据（3 条原已存在）。
- 汇总：total 513、created 177、existing 336、skipped 0；二次 plan 为 planned 0 / existing 513 / skipped 0，幂等。
- 新边写入 `evidence_source=inference`，`props_json` 标记 `migration_batch=legacy-relation-completion`、旧边 ID 与关系标签；旧模型、旧记录和旧边保持不变。
- 跨环境边与旧 `app_instance` 数据库/容器证据仍会在链路检查中按 `environment` 或 `inference` 标记为待确认；`service_instance DEPENDS_ON db_cluster` 为直连投影，未自动汇总 `application_service DEPENDS_ON db_cluster`，需业务负责人核实访问角色及聚合范围。

## 2026-12-27 旧模型停用与删除

部署镜像 `harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-cmdb:legacy-model-retire-20261227`（删除后另发布 `legacy-model-retire-r2-20261227` 修复已退役状态下的幂等 plan）后，先通过 `--plan-legacy-model-retirement` 和 `--apply-legacy-model-retirement --dry-run` 核验，再执行 `--apply-legacy-model-retirement`：

- 验证闸门要求 `service`、`app_cluster`、`app_instance` 的全部活跃实例有目标映射，所有相关迁移 plan 无待处理项，且旧宿主证据在目标侧有对应边；未通过时拒绝删除。
- 停用并软删除 `service`（149）、`app_cluster`（172）、`app_instance`（227），共 548 个旧实例、1340 条旧边、11 条旧模型规则和 3 个旧模型定义；删除写入模型历史。
- 删除阻塞引用处理：
  - `service_link.caller` / `service_link.callee` 的引用模型由 `service` 调整为 `application_service`（当时 `service_link` 无活跃实例）。
  - 服务树“产品服务”由 `product → service` 调整为 `product → business_service`。
- 目标模型 `business_service`、`application_service`、`service_catalog`、`deployment_group`、`service_instance` 及其 167 条 `DEPLOYED_TO`、216 条 `HAS_MEMBER`、120 条 `DEPENDS_ON db_cluster` 和 7 条新增容器边保持有效。
- 限制：`server`、`vserver`、`virtual_platform`、`vmware`、`docker`、`product_team` 等其他旧模型未在本次删除范围；其中 `docker`、`product_team` 尚无目标映射，需另行核实迁移后再处理。
