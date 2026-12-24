# CMDB 混合架构模型上线与链路复核

2026-12-25 01:28（UTC+8） · 后端版本 `a93f392b-aiops-1ee650048e` · 部署修订 35

**模型配置已完成。26 类架构均可在设计中表达，现场尚无一个场景具有整套端到端证据。** 适合做只读诊断。缺少调用、当前放置、流量、冗余、监控或目标映射时，不能据此自动判定业务中断、静默告警或自愈。

[执行配置](../../../internal/cmdb/biz/citype/aiops_catalog.json) · [验收明细 JSON](deployment-audit.json) · [原始关系字典](model-relations.json) · [关系清单](catalog.md) · [验收工具](check_deployment.py) · [ADR-042](../../adr/ADR-042-cmdb-aiops-catalog.md)

## 实际变更

| 对象 | 有效记录，变更前 | 有效记录，变更后 | 核对结果 |
| --- | ---: | ---: | --- |
| 模型 | 101 | 115 | 115 项定义与描述非空，14 项逐字核对 |
| 全局属性 | 448 | 548 | 新增 100 项，复用 17 项。排除软删除和历史删除时间不为空的记录 |
| 模型属性绑定 | 1,124 | 1,475 | 新模型 260 项，存量模型 91 项 |
| 模型继承 | 43 | 43 | 保留继承顺序和已有字段所有权 |
| 关系类型 | 17 | 20 | 新增 ROUTES_TO、RESOLVES_TO、USES。沿用 MANAGES |
| 模型关系 | 108 | 167 | 新增 59 条，按方向、谓词和基数核对 |
| 实例 | 3,665 | 3,665 | 新模型均为零实例 |
| 实例关系 | 3,746 | 3,746 | 未推断或写入实例关系 |
| 实例属性值 | 58,710 | 58,710 | 包含历史行共 62,958 行，全量核对 |

数据基线取自 01:26 的最新全库备份，SHA-256 为 `cf1ded986307c06b40a088e35b9300549544416fb5d493da60941aaff449be34`。159 张表全部恢复到隔离的 MySQL 8.0.46。63 张 CMDB 表按原 ID 上限逐行对所有列编码并计算 SHA-256，区分 NULL 与空字符串，排序后复核汇总摘要和行数。恢复库与上线前基线一致，变更后所有原始记录一致，含历史与软删除行。除上表，还追加 2 个模型分组、14 项分组成员和 422 条模型历史。该结论针对变更窗口，后续来源刷新与日常编辑需另行核对。

## 新增模型

全部以 name 显示，使用各自的单值唯一键。字段数含唯一键以及 name、alias、source_system、observed_at、lifecycle_status、environment、owner_team、scope_ref、native_id、valid_from_at、valid_until_at。业务旅程和 SLO 由目录维护，其余新模型的键由系统管理。唯一键为落库必填，其他业务必要条件在来源准入时按[设计](model-plan.md)核准。高频数据留在来源系统。

| 层 | 模型 | 分组 | 唯一键 | 字段数 | 专用字段 |
| --- | --- | --- | --- | ---: | --- |
| L4 | 部署组 `deployment_group` | 服务层-服务配置 | `deployment_group_code` | 22 | service_ref, site_ref, runtime_kind, rollout_slot, region, release_ref, traffic_pool, min_ready, scaling_policy_ref, ha_role |
| L3 | 访问端点 `service_endpoint` | 服务层-服务配置 | `service_endpoint_code` | 23 | endpoint_kind, endpoint_protocol, listen_port, port_name, route_id, route_template, access_role, site_ref, tls_sni, cert_ref, health_check_ref |
| O | 监控目标 `monitor_target` | 可观测性-目标与监控 | `monitor_target_ref` | 20 | tenant, subject_type, subject_ref, probe_location, collector_ref, scrape_job, labels, refresh_seconds |
| O | 服务等级目标 `slo` | 可观测性-目标与监控 | `slo_ref` | 21 | subject_type, subject_ref, objective_version, sli_query_ref, slo_threshold, threshold_unit, window_seconds, error_budget, objective_owner |
| L7 | 存储卷 `storage_volume` | 资源层-存储资源 | `storage_volume_code` | 18 | volume_kind, mount_kind, access_mode, pvc_uid, zone, encryption_policy_ref |
| L7 | 存储池 `storage_pool` | 资源层-存储资源 | `storage_pool_code` | 18 | pool_kind, failure_domain, redundancy_policy, quorum_policy, health_source_ref, capacity_metric_ref |
| L1 | 关键业务旅程 `business_journey` | 业务层-业务资源 | `business_journey_code` | 19 | service_ref, operation_code, journey_steps, entry_ref, active_schedule, latency_limit_ms, fallback_ref |
| L4 | 命名空间 `k8s_namespace` | 平台层-平台与集群 | `k8s_namespace_code` | 17 | cluster_uid, namespace_uid, namespace, quota_ref, policy_ref |
| L5 | 逻辑库 `logical_database` | 软件层-数据库 | `logical_database_code` | 18 | db_scope_ref, logical_db_name, object_generation, tenant, access_role, config_revision |
| L5 | 消息主题或队列 `message_topic` | 软件层-中间件 | `message_topic_code` | 18 | mq_scope_ref, namespace, topic_kind, partition_count, service_tier, retention_policy |
| L6 | 可用区 `availability_zone` | 资源层-云资源 | `availability_zone_code` | 17 | cloud_provider, account, region, standard_zone_id, failure_domain |
| L7 | 云网络 `vpc` | 资源层-网络资源 | `vpc_code` | 16 | region, address_space, interconnect_ref, routing_policy_ref |
| L6 | 云项目 `cloud_project` | 资源层-云资源 | `cloud_project_code` | 16 | account, tenant, quota_ref, permission_scope |
| L6 | 计算资源池 `resource_pool` | 平台层-平台与集群 | `resource_pool_code` | 17 | scheduling_domain, allocation_policy, reservation_ref, resource_limit_ref, resource_scope |

## 现有模型优化

新增字段均为可选且在旧实例表格默认隐藏。不覆盖已有或继承字段，不更换 service_instance_code、host 的唯一键、旧 app_cluster 与 k8s_cluster。平台类型沿用 virtualization、private_cloud、hci 等分类，云项目、调度池、存储池分别建模。端点使用已有整数 listen_port，避免改变旧 port 文本与 protocol 枚举。管理平台、调度集群、实际运行宿主不可相互替代。

| 模型 | 实际新增绑定 | 校验范围，含复用与继承 |
| --- | ---: | --- |
| `platform` | 5 | scope_ref, native_id, platform_arch, mgmt_plane_ref, failure_domain |
| `cluster` | 7 | scope_ref, cluster_uid, native_id, failure_domain, scheduler_ref, ha_policy_ref, quorum_policy |
| `k8s_workload` | 4 | cluster_uid, namespace_uid, desired_replicas, min_ready |
| `k8s_node` | 3 | scope_ref, zone, failure_domain |
| `service_instance` | 14 | environment, owner_team, runtime_kind, scope_ref, native_id, object_generation, pod_uid, container_native_id, cluster_uid, namespace_uid, site_ref, ha_role, valid_from_at, valid_until_at |
| `host` | 4 | scope_ref, failure_domain, placement_evidence_ref, placement_seen_at |
| `container` | 10 | scope_ref, container_native_id, pod_uid, image_digest, object_generation, environment, owner_team, source_system, observed_at, lifecycle_status, valid_until_at |
| `app_cluster` | 2 | deployment_map_ref, environment, owner_team |
| `application_service` | 5 | owner_team, service_tier, service_catalog_ref, source_system, observed_at |
| `business_service` | 3 | owner_team, service_tier, service_catalog_ref |
| `db_cluster` | 8 | scope_ref, native_id, ha_policy_ref, quorum_policy, owner_team, source_system, observed_at, lifecycle_status |
| `database` | 5 | scope_ref, native_id, ha_role, run_mode, region, zone |
| `cache` | 6 | scope_ref, native_id, ha_role, run_mode, region, zone |
| `message_queue` | 6 | scope_ref, native_id, ha_role, run_mode, region, zone |
| `ipam_subnet` | 4 | scope_ref, native_id, region, zone |
| `NIC` | 2 | scope_ref, native_id |
| `harddisk` | 3 | scope_ref, native_id, failure_domain |

## 实例证据与下一步

1. 先用权威发布记录补服务到部署组、部署组到运行副本、应用服务到副本的对应关系。172 个应用服务、172 个旧应用集群的数量相同不代表一一对应。R011、R012、R013 的实例证据均为空。对照环境、站点、稳定单元和代次复核映射。
2. 227 个服务实例中，205 个只连一个直接主机，2 个连两个，20 个没有直接主机。209 对直接放置中 200 对指向虚机，9 对指向物理机。9 个实例可沿机柜、机房到 IDC。R045 虚机到宿主为零，不能用主机名或 IP 猜宿主。优先核对双挂是否属于迁移窗口，再从虚拟化平台按 VM UUID 和观测时间补放置。没有直连的实例还需查容器或 K8s 调度证据。
3. 补 DNS、入口监听器、路由、调用和数据依赖。应用服务之间 R016 CALLS 为零，R058 至 R061 的数据库集群、数据库、缓存和队列依赖也为空。已有 90 对数据库集群到实例、90 对数据库实例到主机。不能据此反推哪个应用在访问。采集调用方与被调方、Trace 证据、环境、协议与窗口，声明依赖独立维护。
4. 核准监控目标、SLI/SLO、业务旅程和责任团队。每个生效的监控目标只映射一个主对象。调用、消息消费、主备切换与冗余策略按独立证据验证。
5. 8 组完全相同的历史模型三元组涉及 R061、R064 至 R070。原模型规则 ID 145 为 members POWERED_BY accounts，实例关系 ID 527 为 members MANAGES accounts，缺少同谓词模型规则。这里的数据库 ID 145 与字典 R145 无关。两者均保留，先由责任人确认语义、映射属性与使用方，再单独迁移，不按重复次数累加影响。

## 逐架构检查

166 项逻辑关系中，45 项复用、59 项新增，可在 167 条现场模型规则中找到全部 104 项主图契约。19 项有同方向、同谓词的实例对。62 项使用独立查询投影，本次未接入外部证据。无证据表示未知。不得把投影写成第二个默认关系，也不得将 104 项匹配解释为 104 条已连通的实例链。

下表按角色、方向、类型、租户及有效期检查每条示例路径。命中数按路径模板计算，包含可独立命中的机位或供电片段。完整场景还要求各分支中同一角色绑定同一实例。主图缺口为缺实例对的规则数，投影缺口为缺外部输入的规则数，均按场景内规则编号去重。各场景的命中路径与缺失编号见[明细](deployment-audit.json)。证据未覆盖的场景不代表现场采用了该架构。

| 场景 | 路径命中 / 模板 | 主图缺口 | 投影缺口 | 优先核实 |
| --- | ---: | ---: | ---: | --- |
| A01 IDC 物理机 | 3 / 36 | 22 | 18 | 物理主机到 PDU、供电冗余 |
| A02 IDC 虚拟化 | 2 / 35 | 18 | 16 | 虚机到物理宿主、计算集群、虚拟化平台 |
| A03 独立容器在虚机 | 1 / 34 | 17 | 17 | 容器到虚机、再到宿主 |
| A04 独立容器在物理机 | 1 / 25 | 11 | 15 | 服务实例到容器、再到物理机 |
| A05 共享公有云 ECS | 0 / 27 | 12 | 18 | 云账号、ECS 与可用区。共享租户止于云边界 |
| A06 独立容器在 ECS | 0 / 25 | 11 | 16 | 容器到云主机、账号与可用区 |
| A07 专属云宿主 | 0 / 22 | 11 | 14 | 专属宿主 ID 和放置证据 |
| A08 云裸金属 | 0 / 21 | 10 | 14 | 裸金属租用类型和管理平台 |
| A09 私有云租户视图 | 1 / 35 | 16 | 26 | 项目、网络、计算池的授权映射 |
| A10 私有云与虚拟化 | 2 / 37 | 19 | 22 | 项目、资源池到虚拟化集群和宿主 |
| A11 HCI 直接管理 | 2 / 42 | 20 | 21 | HCI 集群成员、卷、存储池与仲裁 |
| A12 私有云纳管 HCI | 2 / 46 | 22 | 26 | 私有云调度域与 HCI 计算及存储域 |
| A13 K8s 在物理机 | 1 / 29 | 15 | 19 | 工作负载、Pod 代次、节点到物理机 |
| A14 K8s 在 IDC 虚机 | 1 / 37 | 21 | 18 | 节点到虚机，再到宿主与平台 |
| A15 K8s 在公有云 | 0 / 28 | 15 | 18 | 节点到 ECS，保留云侧不可见边界 |
| A16 托管 K8s 仅节点可见 | 0 / 24 | 13 | 16 | 集群 UID、工作负载与节点调度，止于可见节点 |
| A17 私有云 + HCI + K8s | 1 / 54 | 29 | 30 | 集群、节点、云项目、虚机与卷后端 |
| A18 共享应用中间件 | 1 / 33 | 19 | 16 | 中间件成员、进程及其宿主 |
| A19 混合多活、蓝绿和灾备 | 3 / 48 | 28 | 21 | 部署槽位、路由权重和最低就绪数 |
| A20 自建数据库与复制 | 4 / 44 | 25 | 19 | 主从角色、复制方向、访问端点及实际依赖 |
| A21 直连库与传统中间件 | 2 / 30 | 20 | 15 | 服务到逻辑库、缓存与中间件依赖 |
| A22 托管数据库、缓存与消息 | 0 / 36 | 20 | 22 | 托管端点、数据服务归属与故障域 |
| A23 异步消息与消费组 | 2 / 29 | 11 | 18 | 发送和消费证据分开，消费组绑定到边 |
| A24 队列与自管缓存 | 2 / 26 | 12 | 16 | 队列消费角色与自管缓存宿主 |
| A25 K8s 容器化数据服务 | 0 / 47 | 28 | 26 | 数据服务到运行副本、PVC 及卷后端 |
| A26 第三方 API | 2 / 38 | 15 | 19 | 外部接口调用、超时、降级和探测证据 |

## 复验与回退

后端通过 `nexus-hilbert-cmdb --ensure-aiops-models` 操作已存在的 CMDB。此命令会写入，建议先在新备份的隔离副本预演。部署时单独更新 CMDB 镜像，保留同一环境中的 Web、MySQL 和文件预览配置。此次隔离副本第二次执行新增量均为 0。`--check-schema-compatibility --skip-migrations` 检查 18 个内置模型、32 项内置关系、20 个关系词，0 错误、0 警告。115 个模型和 104 条主图契约由下面的独立检查核实。

在仓库根目录使用 Python 3.10 及以上版本。最后一个管道使用已授权的 MySQL 8 只读连接。命令示例中的 cmdb-read 是本地已配置的登录配置名。数据库中间输出含实例 ID，仅在授权环境用管道传递。输出报告只包含聚合结果和模板编码。

~~~bash
set -o pipefail
design=docs/design/CMDB-AIOps-Design
python3 -B "$design/verify_design.py"
python3 -B "$design/check_examples.py"
python3 -B "$design/check_deployment.py" --static
python3 -B "$design/test_check_deployment.py"
python3 -B "$design/check_deployment.py" --sql |
  mysql --login-path=cmdb-read -BN --default-character-set=utf8mb4 nexus_hilbert |
  python3 -B "$design/check_deployment.py"
~~~

可在管道最后一行追加 `--evidence 已核准的证据.jsonl`。每行提供 rule、src_ci_id、dst_ci_id、tenant_id、source、evidence_id、observed_at、valid_from、valid_to。时间使用带时区的 ISO 8601 格式，生效区间左闭右开，订阅另需 consumer_group。证据必须先经源系统授权和核实。工具不写库、不从名称推断关系，不代替原始 Trace 的关联校验。connected 为 true 代表所有必需分支存在一致的实例组合，false 代表当前输入无法闭合，null 代表搜索预算不足。结构闭合仍需业务验证。

回退时保留当前环境变量，仅将 CMDB 镜像标签切回 `4672f605-modeltext-104c3163b4`。镜像回退不会撤销已提交的目录，切回前停止新规则写入，避免失去新版保护。数据库级恢复限制见 [ADR-042](../../adr/ADR-042-cmdb-aiops-catalog.md)。

### 代码与环境检查

- 通过 CMDB 及其命令入口的 `go test -race` 和 `go vet`、`go test ./...`、架构检查、`make test-integration` 和 Kubernetes Chart 校验。设计核验覆盖 26 类架构与 166 项关系，17 个预期反例均已识别。4 组部署核验测试覆盖投影、租户与时间边界、反向链路和跨分支身份一致性。
- `make test-e2e` 首次拉取 Docker Hub 超时。使用本机 MySQL 8.0.46 临时提供测试标签并重跑，12 组助手、页面上下文、动态工具和运行版本用例失败，出现模拟语言模型返回默认 PONG、预期工具调用未触发等情况。临时标签已移除。测试构建的 Manager 依赖树未包含本次修改的 internal/cmdb 包。
- `make test-race` 在 internal/manager/biz/toolresult 的分析子进程报 ThreadSanitizer 内存分配失败，errno 12。保留原有资源限制。全仓 race 与模拟 E2E 不计作通过。
