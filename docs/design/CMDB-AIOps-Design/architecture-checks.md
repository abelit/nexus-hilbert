# 混合架构链路核验

[合并方案](model-plan.md) · [模型清单与关系编号](catalog.md) · [结构化用例](model-relations.json)

存量模型 101 个，建议对象 14 个，目标关系 166 项，场景 26 个。以下为静态结构检查与离线备份对照，未接入生产环境。

## 1. 结论与口径

每个用例都为一个受内部客户端调用的业务操作配套同一组测试条件。测试覆盖业务依赖、接流、部署、调用、主责、监控和 SLO。调用方止于已解析的来源副本。若现场没有同步调用，应标记不适用并以真实入口或异步消费证据代替。

检查逐条验证关系编号、存储方向、角色模型、约束、同一角色复用和支路连通。表中的三列计数分别为该用例引用的主图现有规则、拟增规则、投影的不同编号数。多次引用只计一次。现有规则可为零边。

**所有用例在目标字典中可表达。备份未能验证任何用例端到端跑通。** 共同缺口为入口、部署组、真实调用和观测绑定。每行还列出各自的现场核查项。

## 2. 分场景对照

| 编号 | 场景 | 复用 | 拟增 | 投影 | 合法终点 | 备份证据或缺口 | 上线前回放要求 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A01 | IDC 物理机 | 16 | 20 | 18 | 物理机和可核实设施 | 9 条实例路径到 IDC，主机供电未连 | 模拟单路失电，另一供电分支健康时不可判整机中断 |
| A02 | IDC 虚拟化 | 13 | 10 | 16 | 虚拟化控制面和物理宿主 | 200 条实例到 VM，继续到物理机为 0 | 迁移前后分别命中当时宿主，迁移中冲突返回未知 |
| A03 | 独立容器在虚机 | 9 | 12 | 17 | 运行时及宿主 | 10 条旧容器路径指向同一 VM，7 条有捷径 | 重建容器后更换代次，直接和间接路径只计一次 |
| A04 | 独立容器在物理机 | 5 | 10 | 15 | 运行时及 IDC | 旧 container 到 server 无边 | 同名容器在不同宿主不得合并 |
| A05 | 共享公有云 ECS | 3 | 9 | 18 | 云账号、区域与可见卷 | 无云主机实例 | 按云 ID 定位，禁止写共享实例到物理宿主 |
| A06 | 独立容器在 ECS | 2 | 9 | 16 | 云实例及管理域 | 无相关容器放置 | 同 IP 不同账号不能串联 |
| A07 | 专属云宿主 | 4 | 7 | 14 | 可见的专属宿主 | 无专属放置证据 | 缺专属 ID 拒绝确认物理放置 |
| A08 | 云裸金属 | 3 | 7 | 14 | 云物理资源 | 无裸金属放置证据 | 不重复创建物理宿主或推断机柜 |
| A09 | 私有云租户视图 | 5 | 13 | 26 | 云项目及授权可见范围 | 旧私有云候选 1 条，无统一关联 | 项目配额耗尽只影响新增申请，不推断存量副本故障 |
| A10 | 私有云与虚拟化 | 10 | 14 | 22 | 自管 VM、虚拟化域和外部池 | 缺 VM 放置、纳管及卷池映射 | 区分可调度集群与实际宿主。存储多路径失去一路时核对 I/O |
| A11 | HCI 直接管理 | 10 | 15 | 21 | 计算和存储双重故障域 | 旧 HCI 候选 1 条，无统一集群 | 单节点离线时核对 HA、冗余与仲裁，禁止全池传播 |
| A12 | 私有云纳管 HCI | 10 | 17 | 26 | 两个独立管理域 | 纳管、成员及存储边均缺 | 管理面失联时用虚机与卷探测核实数据面 |
| A13 | K8s 在物理机 | 10 | 9 | 19 | 节点和物理宿主 | 无工作负载和节点实例 | 同名 Pod 重建后按 UID 和控制器分代 |
| A14 | K8s 在 IDC 虚机 | 14 | 11 | 18 | 节点、VM 与物理宿主 | 缺节点到 VM、VM 到宿主 | 多个节点同宿主时提示共因风险 |
| A15 | K8s 在公有云 | 7 | 8 | 18 | 节点和 ECS | 无节点和云主机实例 | 按 provider_id 核对云账号，避免同名节点误绑 |
| A16 | 托管 K8s 仅节点可见 | 5 | 8 | 16 | 节点对象可见，底层计算不可见 | 无可验证托管清单 | 已声明不可见时止于节点。实际应采而缺失则返回未知 |
| A17 | 私有云 + HCI + K8s | 14 | 19 | 30 | 私云分配、HCI 放置、PVC 与虚机卷 | 三层缺少联合身份和放置证据 | 核对副本、节点、虚机、卷和存储池，合并跨宿主共享故障 |
| A18 | 共享应用中间件 | 10 | 13 | 16 | 共享运行时及 VM | 缺服务实例到运行时 | 同一 JVM 承载多个服务时按部署清单区分 |
| A19 | 混合多活、蓝绿和灾备 | 14 | 20 | 21 | 云上 K8s 和 IDC 容器共用数据库 | 无生效路由与容量证据 | 把一组权重调到零，核对切流、最低就绪数与用户成功率 |
| A20 | 自建数据库与复制 | 13 | 19 | 19 | 读写入口和复制角色 | 旧库成员可达，220 条候选路径不代表直连 | 切主前后核实读写路由，按角色与卷依赖确定风险 |
| A21 | 直连库与传统中间件 | 11 | 16 | 15 | 单库、支持、集成与缓存组件 | 旧成员存在，新服务访问未证实 | 同库不同逻辑库隔离，旧缓存和统一身份去重 |
| A22 | 托管数据库、缓存与消息 | 9 | 11 | 22 | 供应商资源与可用区 | 缺托管实例和运行访问证据 | 探测区级故障与备用入口，不要求托管物理机 |
| A23 | 异步消息与消费组 | 7 | 9 | 18 | 主题及消费组 | 缺主题生产与消费证据 | 积压超过业务时限才判定受损，禁止将异步边等同调用 |
| A24 | 队列与自管缓存 | 9 | 8 | 16 | 队列与缓存宿主 | 缺队列及缓存角色 | 无主题时保留队列消费方向，一对端点多种角色并存 |
| A25 | K8s 容器化数据服务 | 13 | 15 | 26 | 数据副本与 PVC | 缺数据副本及卷身份 | 重调度前后查卷和挂载，数据实例与宿主摘要不重复计数 |
| A26 | 第三方 API | 10 | 10 | 19 | 外部服务入口及协议范围 | 外部调用证据未入图 | 外部超时结合熔断和降级结果，不补造供应商后端 |

## 3. 可复查路径

每行叠加公共的 **服务、调用、观测** 三组。每个场景是一张独立示例图。同名角色共用一个示例节点，不同名角色分别建节点。角色名不代表真实资产。每个片段都按字典验证。

| 场景 | 附加路径组 |
| --- | --- |
| A01 IDC 物理机 | 目录、操作、入口、物理进程、机位、供电 |
| A02 IDC 虚拟化 | 虚机进程、宿主、计算域、机位、实例摘要 |
| A03 独立容器在虚机 | 容器、容器虚机、宿主、计算域、机位 |
| A04 独立容器在物理机 | 容器、容器物理、机位 |
| A05 共享公有云 ECS | 云进程、共享云、托管卷 |
| A06 独立容器在 ECS | 容器、容器云、共享云 |
| A07 专属云宿主 | 专属 |
| A08 云裸金属 | 裸金属 |
| A09 私有云租户视图 | 私有云、私云配额、私云网络 |
| A10 私有云与虚拟化 | 虚机进程、宿主、私云自管、机位、共享卷、外部存储 |
| A11 HCI 直接管理 | 虚机进程、宿主、机位、超融合、HCI直管、共享卷、HCI存储 |
| A12 私有云纳管 HCI | 虚机进程、宿主、机位、超融合、HCI纳管、共享卷、HCI存储 |
| A13 K8s 在物理机 | K8s、命名空间、K8s物理、机位 |
| A14 K8s 在 IDC 虚机 | K8s、K8s虚机、宿主、计算域、机位 |
| A15 K8s 在公有云 | K8s、K8s云、共享云 |
| A16 托管 K8s 仅节点可见 | K8s |
| A17 私有云 + HCI + K8s | K8s、命名空间、K8s虚机、宿主、机位、超融合、HCI纳管、共享卷、HCI存储、持久卷 |
| A18 共享应用中间件 | 共享运行时、宿主、计算域、机位 |
| A19 混合多活、蓝绿和灾备 | K8s、K8s云、共享云、多活、机位、自建库 |
| A20 自建数据库与复制 | 虚机进程、宿主、计算域、机位、自建库 |
| A21 直连库与传统中间件 | 物理进程、机位、直连库、旧中间件 |
| A22 托管数据库、缓存与消息 | 云进程、共享云、托管数据 |
| A23 异步消息与消费组 | 物理进程、机位、异步 |
| A24 队列与自管缓存 | 物理进程、机位、队列 |
| A25 K8s 容器化数据服务 | K8s、K8s虚机、宿主、超融合、HCI直管、持久卷、HCI存储、容器数据 |
| A26 第三方 API | 虚机进程、宿主、计算域、机位、外部API |

路径中 R 编号表示按字典方向读取，负号表示反查入边。例如 h -R052 rack 是从物理主机查所属机柜，落库方向仍为机柜指向主机。每条竖排路径独立检查，在同名角色处汇合。

| 路径组 | 含义 | 角色与关系编号 |
| --- | --- | --- |
| 服务 | 业务使用、实际路由、部署成员与责任 | `biz R006 svc R011 dg R012 si`<br>`biz R010 entry R023 dg`<br>`entry R024 si`<br>`team R113 biz`<br>`team R114 svc`<br>`team R115 dg` |
| 调用 | 来自另一个内部服务的一次同步调用，三种粒度共用一次观测 | `caller R016 svc`<br>`caller R017 svc`<br>`caller R011 cg R012 ci`<br>`cg R018 dg`<br>`ci R145 si`<br>`ci R032 entry` |
| 观测 | 告警定位、服务目标与端点探测 | `target R122 si`<br>`probe R120 entry`<br>`appProbe R125 svc`<br>`groupProbe R121 dg`<br>`slo R126 biz`<br>`appSlo R127 svc`<br>`entrySlo R128 entry` |
| 目录 | 产品、应用归属与协议。包含不替代使用 | `domainBiz R001 line R002 product R003 biz R005 svc`<br>`app R004 svc`<br>`sla R118 biz`<br>`biz R007 partner` |
| 操作 | 关键操作和独立目标 | `biz R008 journey R009 svc`<br>`journey R148 entry`<br>`journeySlo R149 journey` |
| 入口 | DNS、证书、负载均衡和网关。入口链按实际转发记录 | `dnsZone R019 dns R020 vip R022 entry`<br>`vip R021 cert`<br>`vip R025 lb R082 lbi R083 edgeH`<br>`entry R026 gw R084 gwi R085 edgeH` |
| 物理进程 | 独立进程直接落在 IDC 主机 | `si R043 h` |
| 机位 | 机柜、机房、数据中心，按入边反查 | `h -R052 rack -R051 room -R050 idc -R049 region`<br>`hProbe R119 h`<br>`ops R117 h` |
| 供电 | 一条已确认电路，双路需分别实例化 | `h R053 pdu R054 breaker R055 ups R057 power`<br>`breaker R056 bypass` |
| 虚机进程 | 直接运行于自管虚机 | `si R043 vm` |
| 宿主 | 虚机物理放置 | `vm R045 h`<br>`vmProbe R119 vm` |
| 计算域 | 虚拟化集群及主管理域 | `h R046 vc R048 virt`<br>`vm R046 vc`<br>`vm R047 virt`<br>`vcProbe R151 vc`<br>`virtProbe R150 virt`<br>`ops R163 virt`<br>`ops R164 vc` |
| 容器 | 独立容器及运行时观测 | `si R041 box`<br>`boxProbe R157 box` |
| 容器虚机 | 容器落在 VM | `box R042 vm` |
| 容器物理 | 容器落在物理机 | `box R042 h` |
| 容器云 | 容器落在公有云 | `box R042 ecs` |
| 共享云 | 共享云主机的可见终点 | `ecs R047 pub`<br>`ecsProbe R119 ecs`<br>`pubProbe R150 pub` |
| 云进程 | 共享 ECS 上运行进程 | `si R043 ecs` |
| 专属 | 云 API 提供实例和专属宿主身份 | `si R043 dedicated R045 dh R047 pub`<br>`dedicated R047 pub`<br>`dhProbe R119 dh` |
| 裸金属 | 云裸金属本身就是物理机 | `si R043 metal R047 pub`<br>`metalProbe R119 metal` |
| K8s | 控制器、副本、节点在同一集群，副本与部署成员复用同一身份 | `dg R033 work R034 si R037 node R036 kc`<br>`work R035 kc`<br>`nodeProbe R124 node`<br>`workProbe R158 work`<br>`kcProbe R151 kc` |
| 命名空间 | 有独立治理需要时核对 namespace UID | `kc R039 ns R040 work` |
| K8s云 | 节点落在云实例 | `node R038 ecs` |
| K8s虚机 | 节点落在自管虚机 | `node R038 vm` |
| K8s物理 | 节点直接落在物理机 | `node R038 h` |
| 私有云 | 仅取得租户视图 | `si R043 tenantVM R047 priv`<br>`tenantProbe R119 tenantVM`<br>`privProbe R150 priv` |
| 私云配额 | 云项目和调度范围，授权与实际放置单独核实 | `priv R130 project R132 rp R135 priv`<br>`tenantVM R131 project`<br>`tenantVM R134 rp`<br>`project R136 vpc`<br>`rpProbe R160 rp`<br>`projectProbe R161 project` |
| 私云网络 | 云网络、地址、接口和接入设备，邻接不可推断调用 | `priv R101 az`<br>`tenantVM R097 az`<br>`priv R102 vpc R103 subnet R105 ip R106 nic`<br>`scope R104 subnet`<br>`tenantVM R108 nic R109 sw`<br>`vipIp R107 entry`<br>`swProbe R159 sw` |
| 私云自管 | 自管 VM 同一身份，私有云管理，虚拟化集群承载 | `vm R047 priv R129 vc`<br>`vm R046 vc R048 virt`<br>`h R046 vc`<br>`priv R130 project R132 rp R133 vc`<br>`vm R131 project`<br>`vm R134 rp R135 priv` |
| 超融合 | HCI 计算集群与平台，物理机兼任成员 | `h R046 hc R048 hci`<br>`vm R046 hc`<br>`ops R164 hc`<br>`ops R163 hci`<br>`hcProbe R151 hc`<br>`hciProbe R150 hci` |
| HCI直管 | 虚机由 HCI 直接管理 | `vm R047 hci` |
| HCI纳管 | 私有云纳管，与 HCI 主管理域同时存在 | `vm R047 priv R129 hc`<br>`priv R130 project R132 rp R133 hc`<br>`vm R131 project`<br>`vm R134 rp R135 priv`<br>`privProbe R150 priv` |
| 共享卷 | 虚机挂载的卷及实际存储池 | `vm R110 vol R137 pool`<br>`volProbe R153 vol`<br>`poolProbe R152 pool`<br>`ops R165 pool` |
| HCI存储 | 节点兼任存储角色。依赖须先按策略汇总 | `pool R139 hc`<br>`pool R138 h`<br>`pool R138 storageH R046 hc`<br>`h R141 disk`<br>`pool R142 disk`<br>`pool R144 storageSwitch` |
| 外部存储 | 独立存储平台，后台节点不可见 | `pool R140 storagePlatform`<br>`pool R144 storageSwitch` |
| 持久卷 | 应用实际挂载与计算路径分开 | `si R111 pvc R137 pool`<br>`pvcProbe R153 pvc` |
| 托管卷 | 云盘后端在托管边界内 | `ecs R110 cloudVol R143 az`<br>`ecs R097 az`<br>`pub R101 az`<br>`cloudVolProbe R153 cloudVol` |
| 共享运行时 | 多个应用共享中间件 | `si R044 runtime R087 vm`<br>`svc R096 runtimeCluster R086 runtime` |
| 多活 | 第二个部署组使用另一底座。假设该时段两组均接流 | `svc R011 backup R012 replica R041 standbyBox R042 h`<br>`entry R023 backup`<br>`entry R024 replica`<br>`backupProbe R122 replica`<br>`backup R031 dbEntry` |
| 实例摘要 | 仅派生视图，不和实际放置重复计数 | `svc R013 si`<br>`svc R014 virt`<br>`svc R015 vc` |
| 自建库 | 逻辑集群与实际读入口、复制和数据卷 | `svc R058 dbs R063 primary R064 secondary`<br>`dbs R063 secondary`<br>`dg R031 dbEntry R027 dbs`<br>`dbEntry R028 secondary R065 dbH`<br>`primary R065 primaryH`<br>`si R062 dbs`<br>`dbs R074 logical`<br>`svc R076 logical`<br>`secondary R112 dbVol R137 dbPool`<br>`dba R116 dbs`<br>`dbProbe R123 secondary`<br>`dbsProbe R154 dbs` |
| 直连库 | 无集群的单库直连 | `svc R059 db R065 dbH`<br>`db R075 logical`<br>`svc R076 logical`<br>`dbProbe R123 db` |
| 托管数据 | 托管数据库、缓存和消息服务在云边界停止 | `si R032 dbEntry R028 db R068 pub`<br>`svc R059 db`<br>`svc R060 cache R069 pub`<br>`svc R061 mq R070 pub`<br>`dg R031 cacheEntry R029 cache`<br>`dg R031 mqEntry R030 mq`<br>`pub R101 az`<br>`db R098 az`<br>`cache R099 az`<br>`mq R100 az`<br>`dbProbe R123 db`<br>`cacheProbe R155 cache`<br>`mqProbe R156 mq` |
| 异步 | 两个服务分别向同一主题生产和订阅 | `svc R078 topic -R080 worker`<br>`mq R077 topic`<br>`mq R067 brokerH`<br>`topicProbe R162 topic`<br>`mqProbe R156 mq`<br>`worker R011 consumerGroup R012 consumer R043 workerH` |
| 队列 | 没有主题粒度时按队列跟踪 | `svc R079 mq -R081 worker`<br>`mq R067 brokerH`<br>`svc R060 cache R066 dbH` |
| 容器数据 | 容器化数据库、缓存和消息服务复用各自实例 | `svc R059 db R071 dbSi R037 node`<br>`svc R060 cache R072 cacheSi R037 node`<br>`svc R061 mq R073 mqSi R037 node`<br>`db R112 pvc`<br>`dbProbe R123 db` |
| 外部API | 外部被调方只有逻辑入口，不虚构实例 | `svc R016 external`<br>`svc R017 external`<br>`svc R146 extEntry R147 external`<br>`dg R031 extEntry`<br>`extProbe R120 extEntry`<br>`extSlo R127 external` |
| 旧中间件 | 已核实的旧中间件集群，自管运行 | `svc R094 support R088 supportI R089 dbH`<br>`svc R095 data R090 dataI R091 dbH`<br>`svc R166 cPool R092 cacheI R093 dbH` |

## 4. 角色索引

相同类型的角色按用途分名，如 vm 是自管虚机，tenantVM 是租户视角的云实例。K8s 节点与计算主机共享放置证据，仍有各自的身份。

| 模型 | 场景条件 | 角色 |
| --- | --- | --- |
| NIC | 通用 | nic |
| api_gateway_cluster | 通用 | gw |
| api_gateway_instance | 通用 | gwi |
| app_mw_cluster | 通用 | runtimeCluster |
| app_mw_instance | 通用 | runtime |
| application | 通用 | app |
| application_service | service_type=external | external |
| application_service | 通用 | svc, caller, worker |
| aps_mw_cluster | 通用 | support |
| aps_mw_instance | 通用 | supportI |
| availability_zone | 通用 | az |
| biz | 通用 | domainBiz |
| breaker | 通用 | breaker |
| business_journey | 通用 | journey |
| business_service | 通用 | biz, partner |
| cache | 通用 | cache |
| cache_mw_cluster | 通用 | cPool |
| cache_mw_instance | 通用 | cacheI |
| certificate | 通用 | cert |
| cloud_project | 通用 | project |
| cluster | cluster_type=hci | hc |
| cluster | cluster_type=kubernetes | kc |
| cluster | cluster_type=virtualization | vc |
| container | 通用 | box, standbyBox |
| data_mw_cluster | 通用 | data |
| data_mw_instance | 通用 | dataI |
| database | 通用 | primary, secondary, db |
| db_cluster | 通用 | dbs |
| dcim_idc | 通用 | idc |
| dcim_rack | 通用 | rack |
| dcim_region | 通用 | region |
| dcim_server_room | 通用 | room |
| deployment_group | 通用 | dg, cg, backup, consumerGroup |
| dns_record | 通用 | dns |
| domain | 通用 | dnsZone |
| harddisk | 通用 | disk |
| host | host_kind=cloud_instance, tenancy=dedicated_host | dedicated |
| host | host_kind=cloud_instance, tenancy=shared | ecs, tenantVM |
| host | host_kind=physical_server | edgeH, h, storageH, dbH, primaryH, brokerH, workerH |
| host | host_kind=physical_server, tenancy=bare_metal | metal |
| host | host_kind=physical_server, tenancy=dedicated_host | dh |
| host | host_kind=virtual_machine | vm |
| ipam_address | 通用 | ip, vipIp |
| ipam_scope | 通用 | scope |
| ipam_subnet | 通用 | subnet |
| k8s_namespace | 通用 | ns |
| k8s_node | 通用 | node |
| k8s_workload | 通用 | work |
| lb_cluster | 通用 | lb |
| lb_instance | 通用 | lbi |
| logical_database | 通用 | logical |
| message_queue | 通用 | mq |
| message_topic | 通用 | topic |
| monitor_target | 通用 | target, probe, appProbe, groupProbe, hProbe, vmProbe, vcProbe, virtProbe, boxProbe, ecsProbe, pubProbe, dhProbe, metalProbe, nodeProbe, workProbe, kcProbe, tenantProbe, privProbe, rpProbe, projectProbe, swProbe, hcProbe, hciProbe, volProbe, poolProbe, pvcProbe, cloudVolProbe, backupProbe, dbProbe, dbsProbe, cacheProbe, mqProbe, topicProbe, extProbe |
| network_device | 通用 | sw, storageSwitch |
| pdu | 通用 | pdu |
| platform | platform_type=hci | hci |
| platform | platform_type=other | storagePlatform |
| platform | platform_type=private_cloud | priv |
| platform | platform_type=public_cloud | pub |
| platform | platform_type=virtualization | virt |
| power_source | 通用 | power, bypass |
| product | 通用 | product |
| product_line | 通用 | line |
| resource_pool | 通用 | rp |
| service_endpoint | 通用 | entry, vip, dbEntry, cacheEntry, mqEntry, extEntry |
| service_instance | 通用 | si, ci, replica, consumer, dbSi, cacheSi, mqSi |
| sla | 通用 | sla |
| slo | 通用 | slo, appSlo, entrySlo, journeySlo, extSlo |
| storage_pool | 通用 | pool, dbPool |
| storage_volume | 通用 | vol, pvc, cloudVol, dbVol |
| team | 通用 | team, ops, dba |
| ups | 通用 | ups |
| vpc | 通用 | vpc |
