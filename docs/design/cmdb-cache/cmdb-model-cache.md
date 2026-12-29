# 一、分析结论

**建议缓存建立与数据库类似的集群、实例、主备复制及运行宿主关系，并将其作为 CMDB 的标准建模方式。**

结合当前项目实际代码、模型配置和数据库中的实例数据，项目已经具备缓存集群和实例的基础模型，但存在模型职责重叠、实际数据分散、主备复制关系缺失、故障影响分析不完整等问题。

建议优先优化现有模型，暂时不新增同义模型。

# 二、当前项目实际情况

## 2.1 现有缓存相关模型

本次直接对当前 CMDB 数据库进行了只读核验，核验时间为 2026-12-29 09:28（UTC+8）。

| 模型编码 | 模型名称 | 层级 | 实例数量 | 当前定位 |
|---|---|---|---:|---|
| `cache` | 缓存 | L5 | 4 | 独立缓存、托管缓存资源 |
| `cache_mw_cluster` | 缓存中间件集群 | L5 | 0 | 缓存集群 |
| `cache_mw_instance` | 缓存中间件实例 | L5 | 0 | 缓存运行成员 |
| `redis` | Redis | L5 | 13 | 继承 database 的历史模型 |
| `db_cluster` | 数据库集群 | L5 | 64 | 包含 7 个 Redis 类型分组 |
| `database` | 数据库实例 | L5 | 104 | 包含 14 个 Redis 实例 |

进一步核验发现：

- 4 个 `cache` 实例全部来自 `example` 示例数据。
- 13 个 `redis` 实例均能在 `database` 中找到相同 UUID 的记录。
- 14 个 Redis 数据库实例已经建立数据库集群成员关系。
- 15 条服务实例依赖 Redis 数据库集群的关系全部来自推断，尚不能作为已确认依赖。
- 缓存专用集群和实例模型尚未实际使用。

**当前项目真正需要优先解决的是 Redis 数据的模型归属和统一治理。**

## 2.2 实际 Redis 集群数据

| 当前集群类型 | 分组数量 | 成员数量 | 当前角色记录 |
|---|---:|---:|---|
| `red-cluster` | 1 | 7 | 6 个 shard、1 个 secondary |
| `red-sentinel` | 1 | 2 | 1 个 primary、1 个 secondary |
| `red-standalone` | 1 | 1 | 1 个 primary |
| 其他或未明确类型 | 4 | 4 | 4 个 standalone |
| **合计** | **7** | **14** | |

这里有几个值得关注的问题。

1. `shard` 表示分片维度，无法直接说明该成员是主节点还是副本。
2. Sentinel 集群已经记录主从角色，但缺少明确的复制关系和哨兵仲裁拓扑。
3. 单机 Redis 也使用了集群分组，需要核实是否确实存在独立的逻辑集群身份。
4. 相同 UUID 的历史 Redis 和数据库记录存在重复计算风险。

暂时不能仅凭这些记录自动迁移或合并。

# 三、数据库与缓存模型对比

当前项目已经存在以下关系。

| 能力 | 数据库 | 缓存 | 完整性 |
|---|---|---|---|
| 集群模型 | `db_cluster` | `cache_mw_cluster` | 已具备 |
| 实例模型 | `database` | `cache_mw_instance` | 已具备 |
| 集群包含实例 | R063 | R092 | 已具备 |
| 应用服务依赖集群 | R058 | R166 | 已具备 |
| 应用服务依赖单实例 | R059 | R060 → cache | 粒度需统一 |
| 服务实例依赖集群 | R062 | R187 | 已具备 |
| 服务端点路由集群 | R027 | R176 | 已具备 |
| 实例运行于主机 | R065 | R093 | 已具备 |
| 主从复制 | R064 | 缺失 | **需要补充** |
| 集群成员运行于容器 | 部分支持 | 缺失 | **需要补充** |
| 集群成员运行于 K8s | 部分支持 | 缺失 | **需要补充** |
| 集群部署于云平台 | 部分支持 | 缺失 | **需要补充** |
| 灾备保护组关联集群 | R178 | R180 | 已具备 |
| 集群及成员监控 | 部分支持 | 不完整 | **需要补充** |

项目代码中已经明确检查 R092 缓存集群成员关系。

- [缓存模型定义]( /home/abelit/Documents/code/github/nexus-hilbert/internal/cmdb/biz/citype/model_text_gen.go#L52)
- [缓存集群属性及关系配置](/home/abelit/Documents/code/github/nexus-hilbert/internal/cmdb/biz/citype/aiops_resilience.json#L41)
- [实例链路完整性检查](/home/abelit/Documents/code/github/nexus-hilbert/internal/cmdb/biz/ci/lineage_checks.go#L174)
- [数据库复制关系实现](/home/abelit/Documents/code/github/nexus-hilbert/internal/cmdb/biz/ci/builtin.go#L1117)

# 四、推荐的最终缓存模型方案

## 4.1 模型调整

建议保留现有模型编码，调整模型名称、定义和职责。

| 模型编码 | 建议名称 | 定位 | 优化建议 |
|---|---|---|---|
| `cache` | 缓存服务 | 独立服务及成员不可见的托管资源 | 保留并优化 |
| `cache_mw_cluster` | 缓存集群 | 具有统一管理、分片、复制或故障切换能力的缓存资源组 | 升级为正式标准模型 |
| `cache_mw_instance` | 缓存实例 | 可独立识别和监控的缓存运行成员 | 升级为正式标准模型 |
| `redis` | Redis 历史模型 | 存量数据兼容 | 保留，逐步治理 |
| `db_cluster` | 数据库集群 | 数据库集群资源 | 逐步治理其中的缓存用途 Redis |
| `database` | 数据库实例 | 数据库运行实例 | 保留原有数据 |

暂不建议额外创建 `cache_cluster` 和 `cache_instance`，否则会出现两套含义相同的模型。

### 缓存集群定义

由一个或多个缓存运行实例组成，通过复制、分片、选举、仲裁或故障转移机制协同提供缓存服务的逻辑资源组。

### 缓存实例定义

具有独立运行身份、监听地址、端口、运行状态和角色的缓存运行单元，可作为主节点、副本、分片成员或其他缓存运行成员。

### 缓存服务定义

向应用提供独立访问能力的缓存资源，适用于单机直连、云厂商托管及内部成员不可见的缓存服务。

# 五、推荐模型关系图

```mermaid
flowchart TD
    A[业务域] --> B[产品线]
    B --> C[产品]
    C --> D[业务服务]
    D --> E[应用服务]

    E -->|DEPLOYED_TO| F[部署组]
    F -->|HAS_MEMBER| G[服务实例]

    E -->|DEPENDS_ON| H[缓存集群]
    G -->|DEPENDS_ON| H

    E -->|USES| I[缓存访问端点]
    I -->|ROUTES_TO| H

    H -->|HAS_MEMBER| J[缓存实例 Primary]
    H -->|HAS_MEMBER| K[缓存实例 Replica]
    H -->|HAS_MEMBER| L[缓存实例 Replica]

    J -.->|REPLICATES_TO| K
    J -.->|REPLICATES_TO| L

    J -->|RUNS_ON| M[虚拟机]
    K -.->|RUNS_ON| N[容器]
    L -.->|RUNS_ON| O[K8s节点]

    N -->|RUNS_ON| P[宿主机]
    O -->|RUNS_ON| Q[云主机]
    M -->|RUNS_ON| R[物理机]

    Q -->|DEPLOYED_TO| S[公有云平台]
    M -->|DEPLOYED_TO| T[虚拟化或私有云平台]

    E -->|DEPENDS_ON| U[独立缓存服务]
    U -->|DEPLOYED_TO| V[托管云平台]

    W[灾备保护组] -->|HAS_MEMBER| H
    X[监控目标] -.->|MONITORS| H
    Y[监控目标] -.->|MONITORS| J
```

实线表示主要现有关系，虚线表示建议补充的关系或查询投影。图中不同宿主展示可选部署路径。

# 六、建议补充的关系字典

## 6.1 应保留的现有关系

| 规则 | 起点模型 | 关系 | 终点模型 |
|---|---|---|---|
| R060 | application_service | DEPENDS_ON | cache |
| R166 | application_service | DEPENDS_ON | cache_mw_cluster |
| R187 | service_instance | DEPENDS_ON | cache_mw_cluster |
| R189 | service_instance | DEPENDS_ON | cache |
| R176 | service_endpoint | ROUTES_TO | cache_mw_cluster |
| R029 | service_endpoint | ROUTES_TO | cache |
| R092 | cache_mw_cluster | HAS_MEMBER | cache_mw_instance |
| R093 | cache_mw_instance | RUNS_ON | host |
| R180 | dr_protection_group | HAS_MEMBER | cache_mw_cluster |
| R181 | dr_protection_group | HAS_MEMBER | cache |

## 6.2 建议新增的关系

以下均为建议项，正式编号应在实施时统一分配。

| 优先级 | 起点模型 | 关系 | 终点模型 | 用途 |
|---|---|---|---|---|
| P0 | cache_mw_instance | REPLICATES_TO | cache_mw_instance | 主从复制 |
| P0 | cache_mw_instance | RUNS_ON | container | 独立容器部署 |
| P0 | cache_mw_instance | RUNS_ON | k8s_node | K8s 节点放置 |
| P0 | cache_mw_cluster | DEPLOYED_TO | platform | 云托管集群 |
| P0 | service_endpoint | ROUTES_TO | cache_mw_instance | 实际读写路由 |
| P1 | application_service | DEPENDS_ON | cache_mw_instance | 明确直连成员 |
| P1 | service_instance | DEPENDS_ON | cache_mw_instance | 已核实的实例级依赖 |
| P1 | monitor_target | MONITORS | cache_mw_cluster | 集群健康监控投影 |
| P1 | monitor_target | MONITORS | cache_mw_instance | 成员健康监控投影 |
| P1 | cache_mw_instance | DEPENDS_ON | storage_volume | 持久化存储依赖 |
| P1 | team | MANAGES | cache_mw_cluster | 运维责任归属 |

其中实例复制关系建议复用数据库 `REPLICATES_TO` 谓词及同类型模型关系机制，禁止实例自身复制到自身。

K8s 部署需要保留 Pod UID、工作负载和实例代次，避免仅凭节点归属判断运行实例身份。

# 七、缓存模型建议补充的属性

## 7.1 缓存集群

现有 `cluster_type`、`cluster_mode`、`replicas`、`quorum_policy`、`ha_policy_ref` 等属性可以继续复用。

建议补充以下属性。

| 属性编码 | 中文名称 | 用途 |
|---|---|---|
| `engine` | 缓存引擎 | Redis、Valkey、Memcached 等 |
| `native_id` | 原生资源标识 | 采集和去重 |
| `source_system` | 来源系统 | 云平台、发现系统 |
| `scope_ref` | 管理范围 | 身份隔离 |
| `shard_count` | 分片数量 | 分片拓扑 |
| `replication_factor` | 副本因子 | 冗余分析 |
| `desired_replicas` | 期望成员数 | 容量及健康判定 |
| `min_available_replicas` | 最低可用成员数 | 可用性判断 |
| `sentinel_master_name` | 哨兵主组名称 | Sentinel 识别 |
| `run_mode` | 部署方式 | 主机、容器、K8s、托管 |
| `health_source_ref` | 健康数据来源 | AIOps 关联 |
| `observed_at` | 观测时间 | 数据时效性 |

## 7.2 缓存实例

当前已经具有 `ha_role`、`shard_scope`、`role_epoch`、`role_observed_at`、`replication_mode` 等重要属性。

建议补充：

| 属性编码 | 中文名称 |
|---|---|
| `native_id` | 原生实例 ID |
| `node_id` | 缓存节点 ID |
| `engine` | 缓存引擎 |
| `version` | 引擎版本 |
| `runtime_kind` | 运行方式 |
| `shard_id` | 分片 ID |
| `slot_ranges` | 哈希槽范围 |
| `pod_uid` | Pod 唯一标识 |
| `container_native_id` | 容器原生 ID |
| `health_source_ref` | 健康指标来源 |
| `source_system` | 数据来源 |
| `observed_at` | 观测时间 |

复制延迟、内存使用率、命中率、连接数、QPS 等高频指标建议存放在监控系统，CMDB 保存指标关联和必要的状态摘要。

# 八、不同缓存架构如何录入

| 架构类型 | 推荐模型链路 |
|---|---|
| Redis 单机 | 应用服务 → cache → host |
| Redis 主从 | 应用服务 → 缓存集群 → 主实例、从实例 → host |
| Redis Sentinel | 应用服务 → 缓存集群 → 主从实例，另行记录哨兵仲裁 |
| Redis Cluster | 应用服务 → 缓存集群 → 各分片主节点及副本 |
| Docker Redis | 缓存实例 → container → host |
| K8s Redis | 缓存实例 → K8s 节点 → host，关联对应工作负载 |
| 公有云托管 Redis | 应用服务 → cache → platform |
| 可见成员的云缓存集群 | 应用服务 → 缓存集群 → 可见成员，集群关联云平台 |
| 跨机房灾备 | 灾备保护组 → 主站缓存集群、灾备缓存集群 |
| Memcached 集群 | 应用服务 → 缓存集群 → 各缓存实例 |

不同引擎根据实际能力配置复制、仲裁和故障切换关系。

Redis Cluster 应按分片记录主节点、副本与哈希槽归属。Redis Sentinel 需要区分数据节点和负责故障检测、选举的哨兵节点。[Redis Cluster 官方文档](https://redis.io/docs/latest/commands/cluster-shards/) · [Redis Sentinel 官方文档](https://redis.io/docs/latest/operate/oss_and_stack/management/sentinel/)

# 九、AIOps 为什么需要缓存集群与实例关系

这是本次优化最重要的价值。

| 故障场景 | 仅有缓存服务模型 | 建立集群与实例关系后 |
|---|---|---|
| 一个副本宕机 | 难以判断影响范围 | 可以识别冗余下降 |
| 主节点宕机 | 容易误判整个服务中断 | 可以结合切换结果判断 |
| 某个分片异常 | 无法定位具体分片 | 可以定位受影响的槽位范围 |
| 物理宿主机故障 | 难以判断缓存影响 | 可以识别同一宿主上的多个成员 |
| 复制延迟升高 | 无法定位复制路径 | 可以定位主从链路 |
| 机房故障 | 缺少跨站点分析依据 | 可以核对故障域和灾备能力 |
| 缓存大量失效 | 无法分析连锁反应 | 可以结合回源策略分析数据库压力 |

当前数据库中的 `HAS_MEMBER` 关系默认不传播故障影响，这个设计建议保留。

需要在 AIOps 分析层增加集群可用性判断逻辑，综合考虑：

- 主节点及副本健康状态。
- 分片及槽位覆盖情况。
- 复制延迟。
- 仲裁和故障切换能力。
- 实际访问入口及读写角色。
- 应用降级、回源和缓存穿透风险。
- 业务请求成功率及 SLO。

避免单个缓存副本异常引发整个业务系统的错误告警。

# 十、建议实施顺序

| 阶段 | 工作内容 | 优先级 |
|---|---|---|
| 第一阶段 | 明确 cache、缓存集群、缓存实例、Redis 历史模型职责 | P0 |
| 第二阶段 | 优化现有模型定义、描述和属性，补齐复制、运行载体及路由关系 | P0 |
| 第三阶段 | 核实 7 个 Redis 分组、14 个数据库实例以及 13 个历史 Redis 实例 | P0 |
| 第四阶段 | 核实 15 条推断依赖，建立权威身份映射 | P0 |
| 第五阶段 | 优化实例链路图、主从拓扑及集群健康分析 | P1 |
| 第六阶段 | 接入 Redis 自动发现、故障切换和分片监控数据 | P1 |
| 第七阶段 | 更新最佳实践 HTML、统一 JSON 字典及实例录入手册 | P1 |

## 最终建议

**缓存应该与数据库、消息队列采用统一的资源分层设计。**

| 资源类型 | 集群模型 | 成员实例模型 |
|---|---|---|
| 数据库 | `db_cluster` | `database` |
| 缓存 | `cache_mw_cluster` | `cache_mw_instance` |
| 消息队列 | `mq_cluster` | `mq_broker` |

独立缓存和内部成员不可见的托管缓存继续使用 `cache`。

