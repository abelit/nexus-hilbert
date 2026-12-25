# CMDB 全量模型与关联逐项审查表

现场只读快照时间为 2026-12-25 13:11:22（UTC+8）。[结论与迁移条件](lineage-review.md) · [JSON 明细](lineage-inventory.json) · [设计字典](model-relations.json)

此表不授权删除。每项应在执行前复核。优先退役评审、隔离复核、待认领、合并评审与待映射均需满足替代和引用检查。

## 模型清单

按模型 ID 排序。实例列是未删除 CI 数，边列计该模型作为任一端的有效关系，同型边计一次。属性列计直接绑定。引用、发现、继承依次计引用本模型的属性、自动发现配置与候选记录及关联配置合计、作为父或子的继承关系。其余偏好、拓扑、服务树、身份、ACL 和分层映射计数见 JSON。身份记录可能仍指向已软删对象，不能用于推算有效实例。

| ID | 层级 | 模型 | 名称 | 实例 | 边 | 属性 | 引用 / 发现 / 继承 | 处置 | 依据或条件 |
| ---: | --- | --- | --- | ---: | ---: | ---: | --- | --- | --- |
| 2 | L1 | `product` | 产品 | 80 | 351 | 18 | 0 / 0 / 0 | 保留 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 4 | L6 | `server` | 物理机 | 78 | 98 | 61 | 0 / 0 / 0 | 待映射 | 沿用旧映射到物理 host。机柜为位置证据。空 kvm_uuids 不提供宿主证明。 |
| 5 | L6 | `vserver` | 虚拟机 | 303 | 552 | 59 | 0 / 3 / 0 | 待映射 | 映射到虚拟 host。沿用旧 uuid 的 vm_uuid 须与管理面核实，保留新旧身份来源。 |
| 6 | L7 | `RAM` | 内存 | 0 | 0 | 5 | 0 / 0 / 0 | 保留 | 保留硬件部件。网卡按设备与原生接口 ID 绑定 IP，磁盘区分本地与共享。 |
| 7 | L7 | `harddisk` | 硬盘 | 0 | 0 | 8 | 0 / 0 / 0 | 保留 | 物理盘按序列号及设备作用域核验。区别本地盘、共享卷和分布式存储池成员。 |
| 8 | L7 | `NIC` | 网卡 | 0 | 0 | 8 | 0 / 0 / 0 | 保留 | 保留硬件部件。网卡按设备与原生接口 ID 绑定 IP，磁盘区分本地与共享。 |
| 28 | L7 | `switch` | 交换机 | 0 | 0 | 23 | 0 / 1 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 29 | L7 | `router` | 路由器 | 0 | 0 | 23 | 0 / 1 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 30 | L7 | `firewall` | 防火墙 | 0 | 0 | 20 | 0 / 1 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 31 | L7 | `load_balance` | 负载均衡 | 0 | 0 | 12 | 0 / 0 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 32 | L5 | `database` | 数据库实例 | 96 | 270 | 57 | 1 / 0 / 6 | 保留主档 | 实际实例兼六类引擎的继承父类。按原生 ID 区分逻辑库。 |
| 39 | L7 | `ipam_subnet` | 子网 | 9 | 478 | 19 | 0 / 0 / 1 | 保留 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 40 | X | `ipam` | IP地址管理 | 0 | 0 | 1 | 0 / 0 / 3 | 保留父类 | 子网、地址、作用域的继承根。 |
| 41 | L7 | `ipam_scope` | 作用范围 | 2 | 7 | 1 | 0 / 0 / 1 | 保留 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 42 | L7 | `ipam_address` | IP地址 | 471 | 471 | 11 | 0 / 0 / 1 | 保留 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 43 | L7 | `bigip` | F5 | 0 | 0 | 3 | 0 / 0 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 44 | L7 | `fc_switch` | 光纤交换机 | 0 | 0 | 12 | 0 / 0 / 0 | 合并评审 | 先验证 network_device 的子类型、专用属性、拓扑和采集目标。 |
| 45 | L7 | `dcim_region` | 区域 | 2 | 17 | 2 | 0 / 0 / 1 | 保留 | 保留现有位置方向，从机柜定位实体设备。 |
| 46 | L7 | `dcim_server_room` | 机房 | 4 | 92 | 7 | 0 / 0 / 1 | 保留 | 保留现有位置方向，从机柜定位实体设备。 |
| 47 | L7 | `dcim_idc` | 数据中心 | 17 | 20 | 5 | 0 / 0 / 1 | 保留 | 保留现有位置方向，从机柜定位实体设备。 |
| 48 | L7 | `dcim_rack` | 机柜 | 17 | 200 | 12 | 0 / 0 / 1 | 保留 | 保留现有位置方向，从机柜定位实体设备。 |
| 49 | L7 | `circuit` | 带宽线路 | 4 | 4 | 24 | 0 / 0 / 1 | 保留 | 线路与环境采集提供上下文。按真实接入或测点定位。 |
| 50 | X | `datacenter` | 数据中心 | 0 | 0 | 1 | 0 / 0 / 5 | 保留父类 | 保留继承及覆盖来源，排除技术传播。 |
| 51 | L3 | `certificate` | 证书 | 10 | 28 | 26 | 0 / 0 / 0 | 保留 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 52 | G | `department` | 部门 | 30 | 151 | 6 | 0 / 0 / 0 | 保留 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 53 | G | `team` | 小组 | 120 | 158 | 6 | 1 / 0 / 0 | 保留 | 分开记录业务、应用、平台与存储主责。用有效值班安排解析当班人，故障不沿管理边传播。 |
| 54 | G | `members` | 人员 | 44 | 650 | 12 | 16 / 0 / 0 | 保留 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 56 | G | `organization` | 组织 | 1 | 30 | 6 | 0 / 0 / 0 | 保留 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 57 | G | `accounts` | 账号（停用） | 1 | 2 | 25 | 0 / 0 / 0 | 保留 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 58 | G | `apple_profiles` | 苹果概要文件 | 11 | 20 | 22 | 0 / 0 / 0 | 保留 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 60 | L5 | `db_cluster` | 数据库集群 | 60 | 210 | 32 | 1 / 0 / 0 | 保留主档 | 高可用数据库的稳定依赖目标，按 #53 核验成员。 |
| 61 | L3 | `domain` | 域名 | 18 | 2 | 22 | 0 / 0 / 0 | 保留 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 62 | L3 | `dns_record` | DNS | 2 | 2 | 19 | 0 / 0 / 0 | 保留 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 63 | L7 | `power_source` | 电源电路 | 2 | 26 | 14 | 0 / 0 / 0 | 保留 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 64 | L7 | `ups` | UPS | 2 | 102 | 14 | 0 / 0 / 0 | 保留 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 65 | L7 | `pdu` | PDU | 31 | 61 | 15 | 0 / 0 / 0 | 保留 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 66 | L7 | `breaker` | 总控开关 | 68 | 214 | 13 | 0 / 0 / 0 | 保留 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 67 | L5 | `db_config` | 数据库配置 | 3 | 0 | 15 | 0 / 0 / 0 | 保留 | 仅保留参数类型与受控版本引用，避免配置明文。 |
| 68 | X | `base_extend_model_with_monitor` | 基础扩展模型（带监控参数） | 0 | 0 | 19 | 0 / 0 / 5 | 保留父类 | 保留继承及覆盖来源，排除技术传播。 |
| 69 | X | `base_model` | 基础模型 | 0 | 0 | 9 | 0 / 0 / 23 | 保留父类 | 保留继承及覆盖来源，排除技术传播。 |
| 70 | L5 | `oracle` | Oracle | 13 | 0 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 71 | L5 | `mysql` | MySQL | 39 | 0 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 72 | L5 | `postgresql` | PostgreSQL | 4 | 1 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 73 | L5 | `mongo` | Mongo | 8 | 0 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 74 | L5 | `redis` | Redis | 13 | 0 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 75 | L5 | `clickhouse` | ClickHouse | 1 | 0 | 2 | 0 / 0 / 1 | 待映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 82 | L2 | `application` | 业务应用 | 172 | 538 | 6 | 0 / 0 / 1 | 保留主档 | 应用组合与应用服务粒度不同。保留目录和旧集群入口。 |
| 83 | L1 | `biz` | 业务域 | 7 | 17 | 10 | 0 / 0 / 0 | 保留 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 84 | L1 | `product_line` | 产品线 | 17 | 85 | 10 | 0 / 0 / 0 | 保留 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 85 | L1 | `service` | 业务服务 | 149 | 618 | 7 | 2 / 0 / 1 | 待映射 | 保留旧 ID 和 SLA。按业务能力、技术服务、台账分别认领。 |
| 86 | L2 | `module` | 应用模块 | 0 | 0 | 3 | 0 / 0 / 1 | 保留 | 按需表达应用模块，静态代码模块不代表可部署服务。 |
| 87 | L6 | `vmware` | VMware | 1 | 0 | 1 | 0 / 0 / 1 | 待映射 | 已有一条 legacy/vmware 平台身份。对齐管理域，禁止与旧 virtual_platform 按品牌重复创建。 |
| 88 | L1 | `service_catalog` | 服务目录 | 173 | 0 | 14 | 0 / 0 / 1 | 保留 | 服务申请目录及分类，不自动参与故障传播。 |
| 89 | L6 | `virtual_platform` | 虚拟化与私有云平台 | 7 | 0 | 2 | 0 / 0 / 1 | 待映射 | 旧 7 条逐项核对管理域及与 vmware 的重复。按证据拆分平台、集群和独立资源池，保留原 ID。 |
| 92 | G | `duty_members` | 公司值班成员 | 140 | 0 | 7 | 0 / 0 / 0 | 保留 | 按地点、岗位、时段、时区解析当班人。 |
| 93 | G | `duty_schedule` | 公司值班列表 | 31 | 0 | 16 | 0 / 0 / 0 | 保留 | 按地点、岗位、时段、时区解析当班人。 |
| 94 | L7 | `env_monitor` | 环境监控 | 4 | 4 | 6 | 0 / 0 / 1 | 保留 | 线路与环境采集提供上下文。按真实接入或测点定位。 |
| 95 | X | `base_model_with_monitor` | 基础模型（带监控参数） | 0 | 0 | 18 | 0 / 0 / 1 | 保留父类 | 保留继承及覆盖来源，排除技术传播。 |
| 96 | X | `base_extend_model` | 基础扩展模型 | 0 | 0 | 14 | 0 / 0 / 0 | 保留父类 | 保留继承及覆盖来源，排除技术传播。 |
| 97 | G | `sla` | SLA | 6 | 145 | 9 | 1 / 0 / 1 | 保留 | 保留协议，关联业务服务及 SLO，分离目标与实测。 |
| 98 | L4 | `docker` | Docker | 11 | 0 | 11 | 0 / 0 / 1 | 待映射 | 按运行时和容器 ID 与 container 对齐，同名禁止合并。 |
| 99 | G | `opsinfo` | 维保信息 | 17 | 0 | 16 | 0 / 0 / 1 | 保留 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 100 | G | `product_team` | 产品线团队 | 6 | 67 | 6 | 0 / 0 / 1 | 待映射 | 映射 team，保留产品职责。 |
| 102 | L4 | `app_instance` | 应用实例 | 227 | 555 | 2 | 0 / 0 / 1 | 待映射 | 旧成员、数据库依赖和载体证据均需保留。 |
| 106 | L4 | `app_cluster` | 应用集群 | 172 | 383 | 8 | 0 / 0 / 1 | 待映射 | 无部署组可承接。逐个核对服务、环境、站点、发布单元和路由。 |
| 108 | L2 | `service_link` | 服务连接 | 0 | 0 | 5 | 0 / 0 / 1 | 保留证据入口 | 只承载来源线索，未核验双端与时间窗前不作调用事实。 |
| 110 | L4 | `container` | 容器实例 | 11 | 35 | 26 | 0 / 0 / 1 | 保留 | 独立容器按运行时 ID 与宿主确认。K8s 容器作短期明细。 |
| 111 | L3 | `lb_cluster` | 负载均衡集群 | 5 | 9 | 5 | 0 / 0 / 1 | 保留 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 112 | L3 | `lb_instance` | 负载均衡实例 | 9 | 27 | 3 | 0 / 0 / 1 | 保留 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 113 | L4 | `app_mw_cluster` | 应用容器集群 | 0 | 0 | 2 | 0 / 0 / 1 | 保留 | JVM 等共享应用运行时独立成组。核实服务实例到中间件的直接承载。 |
| 114 | L4 | `app_mw_instance` | 应用容器实例 | 0 | 0 | 5 | 0 / 0 / 1 | 保留 | JVM 等共享应用运行时独立成组。核实服务实例到中间件的直接承载。 |
| 115 | L5 | `aps_mw_cluster` | 应用支持集群 | 8 | 18 | 6 | 0 / 0 / 1 | 保留主档 | 应用支持集群。8 个集群有成员记录，不能批量改名为消息队列。 |
| 116 | L5 | `aps_mw_instance` | 应用支持实例 | 18 | 36 | 5 | 0 / 0 / 1 | 保留 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 117 | L5 | `cache_mw_cluster` | 数据缓存集群 | 0 | 0 | 12 | 0 / 0 / 1 | 保留集群 | 自建缓存的集群边界，按 #130 记录成员。 |
| 118 | L5 | `cache_mw_instance` | 数据缓存实例 | 0 | 0 | 6 | 0 / 0 / 1 | 待映射 | 仅在和 cache 为同一运行对象时迁移，成员和服务资源分开。 |
| 119 | L3 | `api_gateway_cluster` | API网关集群 | 0 | 0 | 3 | 0 / 0 / 1 | 保留 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 120 | L3 | `api_gateway_instance` | API网关实例 | 0 | 0 | 3 | 0 / 0 / 1 | 保留 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 121 | L5 | `data_mw_cluster` | 数据集成处理集群 | 0 | 0 | 4 | 0 / 0 / 1 | 保留主档 | 数据集成处理集群，不能替代 db_cluster 或 MQ 集群。 |
| 122 | L5 | `data_mw_instance` | 数据集成处理实例 | 0 | 0 | 3 | 0 / 0 / 1 | 保留 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 123 | L6 | `kubernetes` | Kubernetes | 0 | 0 | 4 | 0 / 0 / 1 | 优先退役评审 | 通用旧类型。核对来源字段和继承，停止新写入后再评审。 |
| 125 | L1 | `resource_category` | 资源分类 | 9 | 0 | 1 | 1 / 0 / 1 | 保留 | 服务申请目录及分类，不自动参与故障传播。 |
| 126 | X | `demo111` | demo111 | 2 | 0 | 3 | 2 / 0 / 0 | 隔离复核 | 疑似样例。先核对所有者、引用、发现任务和历史对象。 |
| 127 | X | `demo` | demo | 2 | 0 | 3 | 0 / 0 / 0 | 隔离复核 | 疑似样例。先核对所有者、引用、发现任务和历史对象。 |
| 128 | X | `hello1111` | hello1111 | 2 | 0 | 2 | 0 / 0 / 0 | 隔离复核 | 疑似样例。先核对所有者、引用、发现任务和历史对象。 |
| 129 | X | `demo111_call_demo111` | demo111_call_demo111 | 1 | 0 | 3 | 0 / 0 / 0 | 隔离复核 | 疑似样例。先核对所有者、引用、发现任务和历史对象。 |
| 130 | X | `myserver` | 我的server | 1 | 0 | 3 | 0 / 6 / 0 | 待认领 | 存在实例或自动发现配置，不按名称认定为测试数据。 |
| 131 | X | `newserver` | 新server | 1 | 0 | 5 | 0 / 2 / 0 | 待认领 | 存在实例或自动发现配置，不按名称认定为测试数据。 |
| 132 | X | `demoserver` | demoserver | 0 | 0 | 3 | 0 / 1 / 0 | 隔离复核 | 疑似样例。先核对所有者、引用、发现任务和历史对象。 |
| 133 | X | `panserver` | panserver | 4 | 0 | 7 | 0 / 4 / 0 | 待认领 | 存在实例或自动发现配置，不按名称认定为测试数据。 |
| 135 | L1 | `business_service` | 业务服务 | 89 | 87 | 8 | 0 / 0 / 0 | 保留 | 服务代码、能力范围、关键操作、责任团队、服务时间与 SLO。 |
| 136 | L2 | `application_service` | 应用服务 | 172 | 87 | 13 | 0 / 0 / 0 | 保留 | 保持服务代码，补命名空间、服务类型、环境策略、依赖与团队。外部服务使用 external。 |
| 137 | L4 | `service_instance` | 服务实例 | 227 | 212 | 22 | 0 / 0 / 0 | 保留 | 明确一个运行副本的代次。新增运行类型、原生 ID、起止时间、发布引用和观测时间。 |
| 138 | L6 | `host` | 主机 | 383 | 395 | 51 | 0 / 0 / 0 | 保留 | 区分 physical_server、virtual_machine、cloud_instance。核实原生 ID、租用类型、放置有效期与迁移记录。HCI 一机多角色只建一次。 |
| 139 | L6 | `k8s_cluster` | K8s 集群 | 0 | 0 | 6 | 0 / 0 / 0 | 保留同步契约 | 默认同步目标。先完成 UID 到 cluster 的适配与来源切换。 |
| 140 | L6 | `k8s_node` | K8s 节点 | 9 | 0 | 24 | 0 / 0 / 0 | 保留 | 按集群 UID、节点 UID 区分重建代次。用 provider_id 或受控映射找 host，禁止仅凭节点名关联。 |
| 141 | L7 | `network_device` | 网络设备 | 0 | 0 | 19 | 0 / 0 / 0 | 保留 | 统一网络设备身份、角色与故障域，连接只作邻接。 |
| 142 | L6 | `platform` | 平台 | 8 | 0 | 26 | 0 / 0 / 0 | 保留 | 一个独立管理域一条。virtualization、private_cloud、hci、public_cloud、bare_metal 分型。厂商、账号、地域与管理范围可追溯。控制面失联单独告警。 |
| 143 | L6 | `cluster` | 集群 | 0 | 0 | 21 | 0 / 0 / 0 | 保留主档 | 资源集群及故障域。K8s 用 cluster_type=kubernetes。旧软删身份必须复核。 |
| 144 | L4 | `k8s_workload` | K8s 工作负载 | 0 | 0 | 18 | 0 / 0 / 0 | 保留 | 按集群 UID、工作负载 UID 和控制器树定位部署组及工作副本。 |
| 145 | L5 | `cache` | 缓存 | 0 | 0 | 20 | 0 / 0 / 0 | 保留主档 | 托管资源或独立缓存实例，避免重复计算旧成员。 |
| 146 | L5 | `message_queue` | 消息队列 | 0 | 0 | 20 | 0 / 0 / 0 | 保留主档 | 托管消息资源或可定位的独立实例。成员按实际粒度另行建模。 |
| 147 | L4 | `deployment_group` | 部署组 | 0 | 0 | 22 | 0 / 0 / 0 | 保留主档 | 区分站点、版本、路由与最小就绪数。禁止将旧集群直接改名。 |
| 148 | L3 | `service_endpoint` | 访问端点 | 0 | 0 | 23 | 0 / 0 / 0 | 保留场景 | 先建关键业务入口和数据库读写入口，稳定逻辑入口与后端分开 |
| 149 | O | `monitor_target` | 监控目标 | 0 | 0 | 20 | 0 / 0 / 0 | 保留场景 | 每个目标只绑定一个被测主对象，采集器单列 |
| 150 | O | `slo` | 服务等级目标 | 0 | 0 | 21 | 0 / 0 / 0 | 保留场景 | 确认业务影响时需要，原始时序留在监控系统 |
| 151 | L7 | `storage_volume` | 存储卷 | 0 | 0 | 18 | 0 / 0 / 0 | 保留场景 | HCI 或共享存储试点必需，核实挂载代次和实际后端池，禁止以盘符认领 |
| 152 | L7 | `storage_pool` | 存储池 | 0 | 0 | 18 | 0 / 0 / 0 | 保留场景 | 共享存储与 HCI 优先。节点、物理盘和卷独立核实，托管不可见时登记边界 |
| 153 | L1 | `business_journey` | 关键业务旅程 | 0 | 0 | 19 | 0 / 0 / 0 | 保留场景 | 同一业务不同功能的依赖或 SLO 不同 |
| 154 | L4 | `k8s_namespace` | 命名空间 | 0 | 0 | 17 | 0 / 0 / 0 | 保留场景 | 独立权限、配额或故障域需要。此前用 workload.namespace |
| 155 | L5 | `logical_database` | 逻辑库 | 0 | 0 | 18 | 0 / 0 / 0 | 保留场景 | 同一引擎多库或多租户，需区分库级故障 |
| 156 | L5 | `message_topic` | 消息主题或队列 | 0 | 0 | 18 | 0 / 0 / 0 | 保留场景 | 需区分生产、消费、积压与死信 |
| 157 | L6 | `availability_zone` | 可用区 | 0 | 0 | 17 | 0 / 0 / 0 | 保留场景 | 多可用区容灾或多服务共因分析。单区先使用 host.zone |
| 158 | L7 | `vpc` | 云网络 | 0 | 0 | 16 | 0 / 0 / 0 | 保留场景 | 多 VPC、地址重叠、跨网互联 |
| 159 | L6 | `cloud_project` | 云项目 | 0 | 0 | 16 | 0 / 0 / 0 | 保留场景 | 独立项目配额或责任范围。平台租户与 CMDB 权限分别校验 |
| 160 | L6 | `resource_pool` | 计算资源池 | 0 | 0 | 17 | 0 / 0 / 0 | 保留场景 | 存在独立调度或资源分配生命周期。与集群完全同一时省略 |

## 关系规则清单

按数据库规则 ID 排序。设计编号为空表示未列入 104 个主图模式。基数用数据库原值。属性绑定标志只表示规则具有关联属性配置。主图模式的证据条件来自设计字典。

| ID | 设计 | 来源 | 谓词 | 目标 | 基数 | 绑定 | 有效边 | 处置 | 依据或条件 |
| ---: | --- | --- | --- | --- | --- | --- | ---: | --- | --- |
| 22 | — | server | CONTAINS | RAM | 1:N | 有 | 0 | 替换后退役 | host 到 RAM 尚无等价完整替代。 |
| 23 | — | server | CONTAINS | harddisk | 1:N | 有 | 0 | 替换后退役 | 先验证 #234 及部件身份。 |
| 24 | — | server | CONTAINS | NIC | 1:N | 有 | 0 | 替换后退役 | 先验证 #219 及网卡身份。 |
| 25 | R105 | ipam_subnet | ALLOCATES | ipam_address | 1:N | 有 | 471 | 保留主图 | 分配与探测独立 |
| 26 | R104 | ipam_scope | CONTAINS | ipam_subnet | M:N | 有 | 7 | 保留主图 | 保留旧基数 |
| 27 | — | ipam_subnet | CONTAINS | ipam_subnet | 1:N | 有 | 0 | 兼容保留 | 保留既有结构语义，未进入主图不能单独作为清退依据。 |
| 28 | R050 | dcim_idc | HAS_LOCATION | dcim_server_room | 1:N | 有 | 3 | 保留主图 | 位置范围 |
| 29 | R051 | dcim_server_room | HAS_LOCATION | dcim_rack | 1:N | 有 | 17 | 保留主图 | 位置范围 |
| 30 | — | dcim_rack | HAS_LOCATION | server | 1:N | 有 | 76 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 31 | — | dcim_server_room | HAS_LOCATION | circuit | 1:N | 有 | 0 | 上下文保留 | 位置线索，按真实故障域取证。 |
| 32 | — | dcim_rack | HAS_LOCATION | switch | 1:N | 有 | 0 | 替换后退役 | 需先补机柜到 network_device 的位置规则及验证采集。 |
| 33 | — | dcim_rack | HAS_LOCATION | router | 1:N | 有 | 0 | 替换后退役 | 需先补机柜到 network_device 的位置规则及验证采集。 |
| 34 | — | dcim_rack | HAS_LOCATION | firewall | 1:N | 有 | 0 | 替换后退役 | 需先补机柜到 network_device 的位置规则及验证采集。 |
| 35 | — | dcim_rack | HAS_LOCATION | bigip | 1:N | 有 | 0 | 替换后退役 | 需先补机柜到 network_device 的位置规则及验证采集。 |
| 36 | — | dcim_rack | HAS_LOCATION | fc_switch | 1:N | 有 | 0 | 替换后退役 | 需先补机柜到 network_device 的位置规则及验证采集。 |
| 37 | R049 | dcim_region | HAS_LOCATION | dcim_idc | 1:N | 有 | 17 | 保留主图 | 位置范围 |
| 38 | — | database | RUNS_ON | server | M:N | 有 | 3 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 42 | — | organization | HAS_BELONGING | department | 1:N | 有 | 30 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 43 | — | department | HAS_BELONGING | team | 1:N | 有 | 120 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 44 | — | team | HAS_MEMBER | members | 1:N | 有 | 38 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 45 | — | department | HAS_MEMBER | members | 1:N | 有 | 1 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 49 | — | members | MANAGES | apple_profiles | 1:N | 有 | 1 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 50 | — | members | MANAGES | certificate | 1:N | 有 | 9 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 52 | — | members | MANAGES | vserver | M:N | 有 | 227 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 53 | R063 | db_cluster | CONTAINS | database | 1:N | 有 | 90 | 保留主图 | 沿用现有包含规则，按角色、主备和仲裁计算，跨集群关系留在投影 |
| 59 | R019 | domain | HAS_BELONGING | dns_record | 1:N | 有 | 2 | 保留主图 | 域归属 |
| 61 | R057 | ups | POWERED_BY | power_source | M:N | 有 | 4 | 保留主图 | 考虑电池续航和切换 |
| 62 | R055 | breaker | POWERED_BY | ups | M:N | 有 | 96 | 保留主图 | 旁路、断路器状态、支路 |
| 63 | R054 | pdu | POWERED_BY | breaker | 1:1 | 有 | 30 | 保留主图 | 核对现有 1:1 限制，扩展前单独审查 |
| 64 | R056 | breaker | POWERED_BY | power_source | M:N | 有 | 20 | 保留主图 | 旁路、断路器状态、支路 |
| 66 | — | dcim_rack | POWERED_BY | pdu | M:N | 有 | 31 | 范围保留 | 只表示供电范围，不能推断全部设备断电。 |
| 67 | — | dcim_server_room | HAS_LOCATION | power_source | 1:N | 有 | 2 | 上下文保留 | 位置线索，按真实故障域取证。 |
| 68 | — | dcim_server_room | HAS_LOCATION | ups | 1:N | 有 | 2 | 上下文保留 | 位置线索，按真实故障域取证。 |
| 69 | — | dcim_server_room | HAS_LOCATION | breaker | 1:N | 有 | 68 | 上下文保留 | 位置线索，按真实故障域取证。 |
| 78 | — | members | MANAGES | application | M:N | 有 | 148 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 81 | — | members | MANAGES | product | 1:N | 有 | 68 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 83 | R001 | biz | HAS_BELONGING | product_line | 1:N | 有 | 17 | 保留主图 | 业务域归属 |
| 84 | R002 | product_line | HAS_BELONGING | product | 1:N | 有 | 68 | 保留主图 | 按产品层级展示 |
| 85 | — | members | MANAGES | postgresql | M:N | 有 | 1 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 86 | — | product | HAS_BELONGING | service | 1:N | 有 | 148 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 88 | — | application | CONTAINS | module | 1:N | 有 | 0 | 兼容保留 | 保留既有结构语义，未进入主图不能单独作为清退依据。 |
| 89 | — | members | MANAGES | server | 1:N | 有 | 10 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 91 | — | sla | COVERS | service | 1:N | 有 | 145 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 95 | — | members | MANAGES | service | M:N | 有 | 146 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 101 | — | product_team | MANAGES | product | 1:N | 有 | 67 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 105 | — | service | DEPENDS_ON | application | M:N | 有 | 176 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 109 | — | application | CONTAINS | app_cluster | 1:N | 有 | 167 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 110 | — | app_cluster | HAS_MEMBER | app_instance | 1:N | 有 | 216 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 111 | — | app_instance | DEPENDS_ON | db_cluster | M:N | 有 | 120 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 113 | — | database | RUNS_ON | vserver | M:N | 有 | 87 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 116 | — | app_instance | RUNS_ON | vserver | M:N | 有 | 200 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 118 | — | app_instance | RUNS_ON | container | M:N | 有 | 10 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 120 | — | container | RUNS_ON | vserver | M:N | 有 | 11 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 121 | — | container | RUNS_ON | server | M:N | 有 | 0 | 替换后退役 | 旧写入停止后，验收同类型到 host 的 RUNS_ON 及身份再退役。 |
| 122 | — | app_instance | RUNS_ON | server | M:N | 有 | 9 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 124 | — | application | HAS_BELONGING | accounts | M:N | 有 | 1 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 125 | — | application | HAS_BELONGING | certificate | M:N | 有 | 19 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 126 | — | application | HAS_BELONGING | apple_profiles | M:N | 有 | 19 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 127 | R082 | lb_cluster | HAS_MEMBER | lb_instance | 1:N | 有 | 9 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 128 | R086 | app_mw_cluster | HAS_MEMBER | app_mw_instance | 1:N | 有 | 0 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 129 | R088 | aps_mw_cluster | HAS_MEMBER | aps_mw_instance | 1:N | 有 | 18 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 130 | R092 | cache_mw_cluster | HAS_MEMBER | cache_mw_instance | 1:N | 有 | 0 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 131 | R084 | api_gateway_cluster | HAS_MEMBER | api_gateway_instance | 1:N | 有 | 0 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 132 | R090 | data_mw_cluster | HAS_MEMBER | data_mw_instance | 1:N | 有 | 0 | 保留主图 | 按角色与可用成员聚合，不按数量猜主备 |
| 133 | — | lb_instance | RUNS_ON | vserver | M:N | 有 | 9 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 134 | — | app_mw_instance | RUNS_ON | vserver | M:N | 有 | 0 | 替换后退役 | 旧写入停止后，验收同类型到 host 的 RUNS_ON 及身份再退役。 |
| 135 | — | aps_mw_instance | RUNS_ON | vserver | M:N | 有 | 18 | 迁移保留 | 保留旧宿主、职责或机位证据。按同源主机逐条验收。 |
| 136 | — | cache_mw_instance | RUNS_ON | vserver | M:N | 有 | 0 | 替换后退役 | 旧写入停止后，验收同类型到 host 的 RUNS_ON 及身份再退役。 |
| 137 | — | api_gateway_instance | RUNS_ON | vserver | M:N | 有 | 0 | 替换后退役 | 旧写入停止后，验收同类型到 host 的 RUNS_ON 及身份再退役。 |
| 138 | — | data_mw_instance | RUNS_ON | vserver | M:N | 有 | 0 | 替换后退役 | 旧写入停止后，验收同类型到 host 的 RUNS_ON 及身份再退役。 |
| 139 | — | application | HAS_BELONGING | env_monitor | M:N | 有 | 4 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 140 | — | application | HAS_BELONGING | circuit | M:N | 有 | 4 | 上下文保留 | 归属、保障或管理上下文，单独使用不传播技术故障。 |
| 143 | — | service | CONNECTS_TO | service | M:N | 有 | 3 | 迁移保留 | 保留原服务、集群、依赖或连接记录，映射不改变证据语义。 |
| 145 | — | members | POWERED_BY | accounts | M:N | 有 | 0 | 优先纠错 | 人员到账号无供电语义。先处理存量 MANAGES 及属性绑定。 |
| 146 | R005 | business_service | CONTAINS | application_service | 1:N | 有 | 87 | 待确认证据 | 当前推断边需业务核准，保留模型规则。 |
| 147 | R013 | application_service | HAS_INSTANCE | service_instance | 1:N | 有 | 0 | 摘要保留 | 仅作兼容或摘要，缺失部署组时不能替代正式链路。 |
| 148 | R016 | application_service | CALLS | application_service | M:N | 有 | 0 | 保留主图 | 调用方指向被调用方，按部署范围和时间窗核实 |
| 149 | R045 | host | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | VM 或专属云实例 → 物理宿主。专属云需 dedicated_host_id，迁移按生效时间切换。共享云不得写本边 |
| 150 | R047 | host | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | VM 可归属虚拟化、HCI 或私有云，云主机限公私云。普通物理机经集群关联，云物理机例外见主文 |
| 151 | R046 | host | DEPLOYED_TO | cluster | M:N | 无 | 0 | 保留主图 | 区分物理成员和虚机调度归属，记录角色。只从入边反查成员，集群归属不证明物理放置 |
| 152 | R048 | cluster | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 每个主管理域角色最多一处。上层私有云使用底层集群另走 R129。失联不等于业务中断 |
| 153 | R052 | dcim_rack | HAS_LOCATION | host | 1:N | 无 | 76 | 保留主图 | 仅物理设备，反查位置 |
| 154 | R043 | service_instance | RUNS_ON | host | M:N | 无 | 209 | 保留主图 | 直接宿主路径，与节点或容器路径互斥 |
| 155 | R014 | application_service | DEPLOYED_TO | platform | M:N | 无 | 0 | 摘要保留 | 仅作兼容或摘要，缺失部署组时不能替代正式链路。 |
| 156 | R015 | application_service | DEPLOYED_TO | cluster | M:N | 无 | 0 | 摘要保留 | 仅作兼容或摘要，缺失部署组时不能替代正式链路。 |
| 157 | R036 | k8s_node | DEPLOYED_TO | cluster | M:N | 无 | 0 | 保留主图 | cluster_type=kubernetes，区分调度面与数据面 |
| 158 | R038 | k8s_node | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 映射实际计算资源，缺证据时停在节点 |
| 159 | R037 | service_instance | RUNS_ON | k8s_node | M:N | 无 | 0 | 保留主图 | 按 Pod UID 和节点 UID。托管无节点场景登记边界 |
| 160 | R035 | k8s_workload | DEPLOYED_TO | cluster | M:N | 无 | 0 | 保留主图 | cluster_type=kubernetes，区分调度面与数据面 |
| 161 | R034 | k8s_workload | HAS_INSTANCE | service_instance | 1:N | 无 | 0 | 保留主图 | 沿控制器与 Pod UID，区分 sidecar 和业务副本 |
| 162 | R059 | application_service | DEPENDS_ON | database | M:N | 无 | 0 | 保留主图 | 优先实际入口与集群，直连实例只适用于直连场景 |
| 163 | R060 | application_service | DEPENDS_ON | cache | M:N | 无 | 0 | 保留主图 | 优先实际入口与集群，直连实例只适用于直连场景 |
| 164 | R061 | application_service | DEPENDS_ON | message_queue | M:N | 无 | 0 | 保留主图 | 优先实际入口与集群，直连实例只适用于直连场景 |
| 166 | R068 | database | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 托管资源保留平台、区域和服务边界 |
| 168 | R069 | cache | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 托管资源保留平台、区域和服务边界 |
| 170 | R070 | message_queue | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 托管资源保留平台、区域和服务边界 |
| 172 | R065 | database | RUNS_ON | host | M:N | 无 | 90 | 保留主图 | 自管实例采用直接放置，托管服务无此跳 |
| 174 | R066 | cache | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 自管实例采用直接放置，托管服务无此跳 |
| 176 | R067 | message_queue | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 自管实例采用直接放置，托管服务无此跳 |
| 178 | R064 | database | REPLICATES_TO | database | M:N | 无 | 0 | 保留主图 | 源向副本，按同步方式、角色和延迟判断 |
| 180 | R003 | product | HAS_BELONGING | business_service | M:N | 无 | 0 | 保留主图 | 共享业务按职责确认 |
| 181 | R004 | application | CONTAINS | application_service | 1:N | 无 | 0 | 保留主图 | 一个主归属，其他使用者以调用表示 |
| 182 | R008 | business_service | CONTAINS | business_journey | 1:N | 无 | 0 | 保留主图 | 按操作分解 |
| 183 | R011 | application_service | DEPLOYED_TO | deployment_group | 1:N | 无 | 0 | 保留主图 | 按环境、站点、分流及最低就绪数汇总 |
| 184 | R012 | deployment_group | HAS_MEMBER | service_instance | 1:N | 无 | 0 | 保留主图 | 成员按运行代次去重，单一活动组 |
| 185 | R020 | dns_record | RESOLVES_TO | service_endpoint | M:N | 无 | 0 | 保留主图 | 按视图、解析类型、有效期和别名链确认 |
| 186 | R021 | service_endpoint | USES | certificate | M:N | 无 | 0 | 保留主图 | 按 SNI、有效期和实际使用证书确认 |
| 187 | R022 | service_endpoint | ROUTES_TO | service_endpoint | M:N | 无 | 0 | 保留主图 | 仅真实跳转，记录入口规则、后端池、权重，禁止同一端点自指 |
| 188 | R023 | service_endpoint | ROUTES_TO | deployment_group | M:N | 无 | 0 | 保留主图 | 稳定组和实际副本分层，权重为零者不纳入流量影响 |
| 189 | R024 | service_endpoint | ROUTES_TO | service_instance | M:N | 无 | 0 | 保留主图 | 稳定组和实际副本分层，权重为零者不纳入流量影响 |
| 190 | R025 | service_endpoint | RUNS_ON | lb_cluster | M:N | 无 | 0 | 保留主图 | 仅自管入口，按有效成员及健康检查核验 |
| 191 | R026 | service_endpoint | RUNS_ON | api_gateway_cluster | M:N | 无 | 0 | 保留主图 | 仅自管入口，按有效成员及健康检查核验 |
| 192 | R027 | service_endpoint | ROUTES_TO | db_cluster | M:N | 无 | 0 | 保留主图 | 按当时路由与读写角色，成员和集群不可双计 |
| 193 | R028 | service_endpoint | ROUTES_TO | database | M:N | 无 | 0 | 保留主图 | 按当时路由与读写角色，成员和集群不可双计 |
| 194 | R029 | service_endpoint | ROUTES_TO | cache | M:N | 无 | 0 | 保留主图 | 按当时路由与读写角色，成员和集群不可双计 |
| 195 | R030 | service_endpoint | ROUTES_TO | message_queue | M:N | 无 | 0 | 保留主图 | 按当时路由与读写角色，成员和集群不可双计 |
| 196 | R033 | deployment_group | DEPLOYED_TO | k8s_workload | M:N | 无 | 0 | 保留主图 | 控制器 UID 与组件标识。共享工作负载按组件划分 |
| 197 | R041 | service_instance | RUNS_ON | container | M:N | 无 | 3 | 保留主图 | 独立容器使用，容器自身作为实例时省略本跳 |
| 198 | R042 | container | RUNS_ON | host | M:N | 无 | 11 | 保留主图 | 按宿主和容器 ID，原 vserver/server 只作映射 |
| 199 | R044 | service_instance | RUNS_ON | app_mw_instance | M:N | 无 | 0 | 保留主图 | 共享运行时，避免重复直挂 |
| 200 | R053 | host | POWERED_BY | pdu | M:N | 无 | 0 | 保留主图 | 按 A/B 供电与共用上游聚合 |
| 201 | R058 | application_service | DEPENDS_ON | db_cluster | M:N | 无 | 0 | 保留主图 | 优先实际入口与集群，直连实例只适用于直连场景 |
| 202 | R062 | service_instance | DEPENDS_ON | db_cluster | M:N | 无 | 0 | 保留主图 | 由旧 app_instance 映射并核实访问角色，保留多库 |
| 203 | R074 | db_cluster | CONTAINS | logical_database | 1:N | 无 | 0 | 保留主图 | 集群或独立实例择一归属 |
| 204 | R075 | database | CONTAINS | logical_database | 1:N | 无 | 0 | 保留主图 | 集群或独立实例择一归属 |
| 205 | R076 | application_service | DEPENDS_ON | logical_database | M:N | 无 | 0 | 保留主图 | 隔离到具体库 |
| 206 | R077 | message_queue | CONTAINS | message_topic | 1:N | 无 | 0 | 保留主图 | 主题归属 |
| 207 | R083 | lb_instance | RUNS_ON | host | M:N | 无 | 9 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 208 | R085 | api_gateway_instance | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 209 | R087 | app_mw_instance | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 210 | R089 | aps_mw_instance | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 211 | R091 | data_mw_instance | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 212 | R093 | cache_mw_instance | RUNS_ON | host | M:N | 无 | 0 | 保留主图 | 仅自管主机实例，迁移旧虚机边 |
| 213 | R094 | application_service | DEPENDS_ON | aps_mw_cluster | M:N | 无 | 0 | 保留主图 | 按实际调用角色和资源范围 |
| 214 | R095 | application_service | DEPENDS_ON | data_mw_cluster | M:N | 无 | 0 | 保留主图 | 按实际调用角色和资源范围 |
| 215 | R096 | application_service | DEPENDS_ON | app_mw_cluster | M:N | 无 | 0 | 保留主图 | 按实际调用角色和资源范围 |
| 216 | R101 | platform | CONTAINS | availability_zone | 1:N | 无 | 0 | 保留主图 | 账号及地域范围 |
| 217 | R102 | platform | CONTAINS | vpc | 1:N | 无 | 0 | 保留主图 | 账号及地域范围 |
| 218 | R103 | vpc | CONTAINS | ipam_subnet | 1:N | 无 | 0 | 保留主图 | 校验作用域，不重复创建地址 |
| 219 | R108 | host | CONTAINS | NIC | 1:N | 无 | 0 | 保留主图 | 按当时挂载设备 |
| 220 | R110 | host | DEPENDS_ON | storage_volume | M:N | 无 | 0 | 保留主图 | 共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| 221 | R111 | service_instance | DEPENDS_ON | storage_volume | M:N | 无 | 0 | 保留主图 | 共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| 222 | R112 | database | DEPENDS_ON | storage_volume | M:N | 无 | 0 | 保留主图 | 共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| 223 | R113 | team | MANAGES | business_service | M:N | 无 | 0 | 保留主图 | 按角色、时区、值班窗口解析，人员关系不传播 |
| 224 | R114 | team | MANAGES | application_service | M:N | 无 | 0 | 保留主图 | 按角色、时区、值班窗口解析，人员关系不传播 |
| 225 | R115 | team | MANAGES | deployment_group | M:N | 无 | 0 | 保留主图 | 按角色、时区、值班窗口解析，人员关系不传播 |
| 226 | R116 | team | MANAGES | db_cluster | M:N | 无 | 0 | 保留主图 | 按角色、时区、值班窗口解析，人员关系不传播 |
| 227 | R117 | team | MANAGES | host | M:N | 无 | 0 | 保留主图 | 按角色、时区、值班窗口解析，人员关系不传播 |
| 228 | R118 | sla | COVERS | business_service | M:N | 无 | 0 | 保留主图 | 原 service 的协议经确认后沿用 |
| 229 | R130 | platform | CONTAINS | cloud_project | 1:N | 无 | 0 | 保留主图 | 项目归属按管理域和版本核实，租户 ID 不直接继承 |
| 230 | R135 | resource_pool | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 资源池的主管理域，跨平台使用另存授权 |
| 231 | R137 | storage_volume | DEPENDS_ON | storage_pool | M:N | 无 | 0 | 保留主图 | 卷实际后端。记录主从、分层或迁移和有效期，不将备用池故障外推 |
| 232 | R139 | storage_pool | DEPLOYED_TO | cluster | M:N | 无 | 0 | 保留主图 | 原生池所属 HCI 集群。跨集群的外部池走 R140 |
| 233 | R140 | storage_pool | DEPLOYED_TO | platform | M:N | 无 | 0 | 保留主图 | 独立管理域或托管池，缺少管理域时留空 |
| 234 | R141 | host | CONTAINS | harddisk | 1:N | 无 | 0 | 保留主图 | 限已确认的物理机与实际安装盘。热插拔按有效期 |
| 235 | R163 | team | MANAGES | platform | M:N | 无 | 0 | 保留主图 | 主责、协作和代班角色分开，按事件时刻解析 |
| 236 | R164 | team | MANAGES | cluster | M:N | 无 | 0 | 保留主图 | 主责、协作和代班角色分开，按事件时刻解析 |
| 237 | R165 | team | MANAGES | storage_pool | M:N | 无 | 0 | 保留主图 | 主责、协作和代班角色分开，按事件时刻解析 |
| 238 | R166 | application_service | DEPENDS_ON | cache_mw_cluster | M:N | 无 | 0 | 保留集群 | 自建缓存集群级依赖，避免与同资源 #163 相加。 |

## 未匹配现行模型规则的三元组

只列历史或当前实际出现过的三元组。历史列统计已移除的关系行，无须再次删除。当前 1 条有效边须核对 #145。

| 来源 | 谓词 | 目标 | 有效 | 历史 |
| --- | --- | --- | ---: | ---: |
| application | connect | application | 0 | 121 |
| dcim_rack | connect | pdu | 0 | 2 |
| demo111 | connect | demo111_call_demo111 | 0 | 2 |
| docker | deploy | vserver | 0 | 11 |
| hello1111 | connect | hello1111 | 0 | 3 |
| members | MANAGES | accounts | 1 | 0 |
| members | MANAGES | oracle | 0 | 1 |
| power_source | connect | breaker | 0 | 1 |
| service | connect | service | 0 | 149 |

## 关系词汇

按关系类型 ID 排序。有效边包括未匹配模型规则的边。关系词汇与单条模型规则分开治理。

| ID | 谓词 | 类别 | 规则 | 有效边 | 处置 |
| ---: | --- | --- | ---: | ---: | --- |
| 6 | MANAGES | ownership | 17 | 678 | 保留词汇 |
| 12 | RUNS_ON | runtime | 31 | 669 | 保留词汇 |
| 13 | DEPENDS_ON | dependency | 16 | 296 | 保留词汇 |
| 14 | POWERED_BY | failure-domain | 7 | 181 | 保留词汇 |
| 15 | CONNECTS_TO | dependency | 1 | 3 | 保留词汇 |
| 16 | HAS_MEMBER | structure | 10 | 282 | 保留词汇 |
| 17 | HAS_LOCATION | structure | 14 | 261 | 保留词汇 |
| 18 | ALLOCATES | structure | 1 | 471 | 保留词汇 |
| 19 | CONTAINS | structure | 20 | 351 | 保留词汇 |
| 20 | HAS_BELONGING | structure | 12 | 432 | 保留词汇 |
| 21 | COVERS | ownership | 2 | 145 | 保留词汇 |
| 22 | CALLS | dependency | 1 | 0 | 保留词汇 |
| 23 | HAS_INSTANCE | structure | 2 | 0 | 保留词汇 |
| 24 | DEPLOYED_TO | dependency | 15 | 0 | 保留词汇 |
| 26 | REPLICATES_TO | dependency | 1 | 0 | 保留词汇 |
| 27 | PUBLISHES_TO | dependency | 0 | 0 | 保留词汇 |
| 28 | SUBSCRIBES_TO | dependency | 0 | 0 | 保留词汇 |
| 29 | RESOLVES_TO | dependency | 1 | 0 | 保留词汇 |
| 30 | USES | dependency | 1 | 0 | 保留词汇 |
| 31 | ROUTES_TO | dependency | 7 | 0 | 保留词汇 |

## 继承清单

删除父类会影响子模型的有效属性。以下为直接继承。

| 父类 | 子类 |
| --- | --- |
| base_extend_model_with_monitor | app_instance、container、env_monitor、opsinfo、vmware |
| base_model | api_gateway_cluster、api_gateway_instance、app_cluster、app_mw_cluster、app_mw_instance、application、aps_mw_cluster、aps_mw_instance、cache_mw_cluster、cache_mw_instance、data_mw_cluster、data_mw_instance、kubernetes、lb_cluster、lb_instance、module、product_team、resource_category、service、service_catalog、service_link、sla、virtual_platform |
| base_model_with_monitor | docker |
| database | clickhouse、mongo、mysql、oracle、postgresql、redis |
| datacenter | circuit、dcim_idc、dcim_rack、dcim_region、dcim_server_room |
| ipam | ipam_address、ipam_scope、ipam_subnet |

## 设计投影

62 个设计投影未计入数据库中的模型规则，不能按无实例边筛选删除。以下是目标语义和使用条件，实际使用前须独立取证。

| 设计 | 来源 | 谓词 | 目标 | 适用条件 |
| --- | --- | --- | --- | --- |
| R006 | business_service | DEPENDS_ON | application_service | 每项业务操作标注强弱依赖、替代与时段，保留原 CONTAINS |
| R007 | business_service | DEPENDS_ON | business_service | 业务协作展示，不混入调用图 |
| R009 | business_journey | DEPENDS_ON | application_service | 步骤、顺序、降级条件 |
| R010 | business_service | USES | service_endpoint | 业务入口及可用时段 |
| R017 | application_service | DEPENDS_ON | application_service | 与实际调用分开，角色与强弱按操作记录 |
| R018 | deployment_group | CALLS | deployment_group | 只读明细，解决同服务蓝绿版本和跨站流量 |
| R031 | deployment_group | DEPENDS_ON | service_endpoint | 按消费角色和操作限定，防止反向路由造成模型环 |
| R032 | service_instance | DEPENDS_ON | service_endpoint | 按消费角色和操作限定，防止反向路由造成模型环 |
| R039 | cluster | CONTAINS | k8s_namespace | 按命名空间 UID |
| R040 | k8s_namespace | CONTAINS | k8s_workload | 通过作用域引用，避免模型环 |
| R071 | database | RUNS_ON | service_instance | 容器化中间件的进程映射，避免模型环和故障重复 |
| R072 | cache | RUNS_ON | service_instance | 容器化中间件的进程映射，避免模型环和故障重复 |
| R073 | message_queue | RUNS_ON | service_instance | 容器化中间件的进程映射，避免模型环和故障重复 |
| R078 | application_service | PUBLISHES_TO | message_topic | 生产确认及写入失败，同一服务可同时生产和消费 |
| R079 | application_service | PUBLISHES_TO | message_queue | 生产确认及写入失败，同一服务可同时生产和消费 |
| R080 | application_service | SUBSCRIBES_TO | message_topic | 消费组、积压与延迟，同一服务可同时生产和消费 |
| R081 | application_service | SUBSCRIBES_TO | message_queue | 消费组、积压与延迟，同一服务可同时生产和消费 |
| R097 | host | DEPLOYED_TO | availability_zone | 区分单区主机与多区托管资源 |
| R098 | database | DEPLOYED_TO | availability_zone | 区分单区主机与多区托管资源 |
| R099 | cache | DEPLOYED_TO | availability_zone | 区分单区主机与多区托管资源 |
| R100 | message_queue | DEPLOYED_TO | availability_zone | 区分单区主机与多区托管资源 |
| R106 | ipam_address | ASSIGNED_TO | NIC | 作用域与分配时间窗口 |
| R107 | ipam_address | ASSIGNED_TO | service_endpoint | 作用域与分配时间窗口 |
| R109 | NIC | CONNECTS_TO | network_device | 只提供邻接，路径冗余另算 |
| R119 | monitor_target | MONITORS | host | 所有目标类型合计一个主对象，保留采集端 |
| R120 | monitor_target | MONITORS | service_endpoint | 所有目标类型合计一个主对象，保留采集端 |
| R121 | monitor_target | MONITORS | deployment_group | 所有目标类型合计一个主对象，保留采集端 |
| R122 | monitor_target | MONITORS | service_instance | 所有目标类型合计一个主对象，保留采集端 |
| R123 | monitor_target | MONITORS | database | 所有目标类型合计一个主对象，保留采集端 |
| R124 | monitor_target | MONITORS | k8s_node | 所有目标类型合计一个主对象，保留采集端 |
| R125 | monitor_target | MONITORS | application_service | 所有目标类型合计一个主对象，保留采集端 |
| R126 | slo | MEASURES | business_service | 每目标一个责任范围，可从多条信号计算 |
| R127 | slo | MEASURES | application_service | 每目标一个责任范围，可从多条信号计算 |
| R128 | slo | MEASURES | service_endpoint | 每目标一个责任范围，可从多条信号计算 |
| R129 | platform | USES | cluster | 只读纳管边。底层集群归属见 R048，不能写反向默认规则 |
| R131 | host | DEPLOYED_TO | cloud_project | 实际分配到的项目，按授权和生效时间查询 |
| R132 | cloud_project | USES | resource_pool | 允许使用的范围，不推断已分配资源 |
| R133 | resource_pool | USES | cluster | 允许放置的集群，防止与平台归属产生模型环 |
| R134 | host | DEPLOYED_TO | resource_pool | 按资源池用途和时间记录，只有实际调度才算归属 |
| R136 | cloud_project | USES | vpc | 共享 VPC 不等于网络可达，结合实际网卡与路由 |
| R138 | storage_pool | DEPENDS_ON | host | 仅物理贡献节点。区分存储、见证角色，先判仲裁、冗余和实际卷 I/O。该投影不写回主图 |
| R142 | storage_pool | DEPENDS_ON | harddisk | 按介质、重建与冗余状态汇总，和节点角色去重 |
| R143 | storage_volume | DEPLOYED_TO | availability_zone | 记录可用区和副本角色，区分跨区冗余 |
| R144 | storage_pool | DEPENDS_ON | network_device | 仅明确的存储网络路径，多路径合并后判定 |
| R145 | service_instance | CALLS | service_instance | 按源和目标副本代次、操作与时间窗解析。与 R016、R018 合并统计，缺少端点不猜测 |
| R146 | application_service | USES | service_endpoint | 调用方使用的入口，区分声明、实际访问和降级路径 |
| R147 | service_endpoint | ROUTES_TO | application_service | 限外部或明确托管的逻辑服务。内部走 R023、R024，缺后端不能借该边跳过 |
| R148 | business_journey | USES | service_endpoint | 操作粒度与入口对应，维护业务时间窗 |
| R149 | slo | MEASURES | business_journey | 关键操作单独计算目标与窗口 |
| R150 | monitor_target | MONITORS | platform | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R151 | monitor_target | MONITORS | cluster | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R152 | monitor_target | MONITORS | storage_pool | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R153 | monitor_target | MONITORS | storage_volume | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R154 | monitor_target | MONITORS | db_cluster | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R155 | monitor_target | MONITORS | cache | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R156 | monitor_target | MONITORS | message_queue | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R157 | monitor_target | MONITORS | container | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R158 | monitor_target | MONITORS | k8s_workload | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R159 | monitor_target | MONITORS | network_device | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R160 | monitor_target | MONITORS | resource_pool | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R161 | monitor_target | MONITORS | cloud_project | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R162 | monitor_target | MONITORS | message_topic | 一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
