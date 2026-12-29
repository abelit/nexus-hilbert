# CMDB 模型清单与关系字典

[合并方案](model-plan.md) · [场景与路径](architecture-checks.md) · [结构化字典](model-relations.json)

代码 4672f605，2026-12-24 11:17 离线备份。存量模型 101 个，建议对象 14 个，目标关系 166 项，场景 26 个。
数量按同一时点的存活记录统计，不代表独立资产数。建议键、基数、阶段和影响判断供设计评审。
每层先列存量及处理方式，再列模型定义与描述。第 2 节为新对象，第 3 节为关系词和方向，第 4 节为原规则对照。

## 1. 现有模型

当前键按备份模型定义。新库的内置键可能不同，保留旧 ID、来源身份、引用与继承关系。
建议指拟定口径，待确认对象不参加推理。均不代表生产审批状态。


### L1　业务与产品（7 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 83 | biz | 业务域 | 7 | uuid | 复用 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 135 | business_service | 业务服务 | 89 | business_service_code | 增强 | 服务代码、能力范围、关键操作、责任团队、服务时间与 SLO。 |
| 2 | product | 产品 | 80 | uuid | 复用 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 84 | product_line | 产品线 | 17 | uuid | 复用 | 保留业务域、产品线、产品层级。建立到业务服务的归属。 |
| 125 | resource_category | 资源分类 | 9 | uuid | 复用 | 服务申请目录及分类，不自动参与故障传播。 |
| 85 | service | 业务服务 | 149 | uuid | 映射 | 保留旧 ID 和 SLA。按业务能力、技术服务、台账分别认领。 |
| 88 | service_catalog | 服务目录 | 173 | uuid | 复用 | 服务申请目录及分类，不自动参与故障传播。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| biz | 一条记录代表按业务能力划分的管理范围。 | 用业务目录核对边界，按域汇总产品线。域内产品可以使用其他域提供的服务。 | 建议 |
| business_service | 一项能对业务用户承诺服务质量的能力。 | 记录业务对象、关键操作与服务时段。通过业务依赖确认实际使用的应用服务，按操作 SLI 判断是否受损。 | 建议 |
| product | 一个独立管理和交付的业务产品。 | 按产品代码关联业务服务。不同产品共享能力时保留多项使用关系。 | 建议 |
| product_line | 按产品战略或职责组织的一组产品。 | 由产品目录确定归属。用于汇总业务覆盖面，不作为部署边界。 | 建议 |
| resource_category | 服务目录中的一个资源分类。 | 用于查找申请项目，分类变更不改变底层资产身份。 | 建议 |
| service | 旧服务台账中的一项服务记录。 | 核实其承诺对象、SLA 和提供方后，再映射到业务服务、应用服务或申请目录。 | 建议 |
| service_catalog | 一项可以申请或交付的目录条目。 | 由服务目录维护申请条件和交付范围，运行实例另行登记。 | 建议 |


### L2　应用与逻辑服务（4 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 82 | application | 业务应用 | 172 | uuid | 增强 | 资产与研发归属，允许一应用提供多个技术服务。 |
| 136 | application_service | 应用服务 | 172 | application_service_code | 增强 | 保持服务代码，补命名空间、服务类型、环境策略、依赖与团队。外部服务使用 external。 |
| 86 | module | 应用模块 | 0 | uuid | 复用 | 按需表达应用模块，静态代码模块不代表可部署服务。 |
| 108 | service_link | 服务连接 | 0 | uuid | 证据 | 作为调用证据入口，校验端点后形成 CALLS，禁止按名称自动绑定。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| application | 一个由研发或运维团队管理的软件应用资产。 | 按应用登记号认领。同一应用可提供多个独立部署的逻辑服务。 | 建议 |
| application_service | 由应用或外部提供方独立提供的一项逻辑技术能力。 | 以服务代码和命名空间区分服务。多站点部署沿用服务身份，部署组承载运行差异。 | 建议 |
| module | 应用内一个有明确边界的软件模块。 | 以研发目录为准。只有具备独立运行和调用证据的模块才映射为应用服务。 | 建议 |
| service_link | 一次归集后可追溯来源的服务连接线索。 | 以采集来源和时间窗复核两端。只有连接信息时保留线索，不推断调用方向。 | 建议 |


### L3　访问入口与路由（7 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 119 | api_gateway_cluster | API网关集群 | 0 | uuid | 增强 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 120 | api_gateway_instance | API网关实例 | 0 | uuid | 增强 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 51 | certificate | 证书 | 10 | uuid | 增强 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 62 | dns_record | DNS | 2 | uuid | 增强 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 61 | domain | 域名 | 18 | uuid | 增强 | 保留解析链、有效期、证书指纹与实际挂载点。私钥不入图。 |
| 111 | lb_cluster | 负载均衡集群 | 5 | uuid | 增强 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |
| 112 | lb_instance | 负载均衡实例 | 9 | uuid | 增强 | 保留集群与成员。监听器、虚拟地址、规则和有效后端由端点投影表达。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| api_gateway_cluster | 协同处理 API 请求的一组网关实例。 | 用网关控制面确认成员与转发规则，面向调用方的路径由端点表示。 | 建议 |
| api_gateway_instance | 一个可独立观测和处置的网关运行成员。 | 核对运行代次、实际宿主和接流状态，按集群有效成员聚合。 | 建议 |
| certificate | 一个可独立轮换的证书版本。 | 通过指纹、有效期和监听器绑定定位使用范围。仅保存公开元数据和受控引用。 | 建议 |
| dns_record | 某个 DNS 视图内由名称、类型和记录集身份确定的解析条目。 | 记录目标、权重、TTL 和生效范围。区分内外网视图，解析结果不能证明实际接流。 | 建议 |
| domain | 由责任方管理的一个域名。 | 规范化域名后关联解析记录，区分域名归属、解析和入口路由。 | 建议 |
| lb_cluster | 共同提供流量分配能力的一组负载均衡成员。 | 按实际成员和高可用策略判断剩余能力。虚拟地址与端口组合归访问端点。 | 建议 |
| lb_instance | 负载均衡资源中的一个独立运行成员。 | 用管理清单和健康检查确认活动角色，主备切换后保留历史。 | 建议 |


### L4　部署与运行实例（8 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 106 | app_cluster | 应用集群 | 172 | uuid | 映射 | 按服务、环境、站点和路由核准后映射 deployment_group，混合组拆分。 |
| 102 | app_instance | 应用实例 | 227 | uuid | 映射 | 使用分层映射对齐 service_instance，保留原始承载与依赖证据。 |
| 113 | app_mw_cluster | 应用容器集群 | 0 | uuid | 增强 | JVM 等共享应用运行时独立成组。核实服务实例到中间件的直接承载。 |
| 114 | app_mw_instance | 应用容器实例 | 0 | uuid | 增强 | JVM 等共享应用运行时独立成组。核实服务实例到中间件的直接承载。 |
| 110 | container | 容器实例 | 11 | uuid | 增强 | 独立容器按运行时 ID 与宿主确认。K8s 容器作短期明细。 |
| 98 | docker | Docker | 11 | uuid | 映射 | 按运行时和容器 ID 与 container 对齐，同名禁止合并。 |
| 144 | k8s_workload | K8s 工作负载 | 0 | workload_uid | 增强 | 按集群 UID、工作负载 UID 和控制器树定位部署组及工作副本。 |
| 137 | service_instance | 服务实例 | 227 | service_instance_code | 增强 | 明确一个运行副本的代次。新增运行类型、原生 ID、起止时间、发布引用和观测时间。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| app_cluster | 旧应用台账中登记的一组部署实例。 | 按环境、站点、发布单元复核成员。混合部署需拆分到多个部署组。 | 建议 |
| app_instance | 旧应用台账中标记的一份应用运行记录。 | 通过历史映射核实新服务实例，保留原容器、宿主和数据库依赖作为证据。 | 建议 |
| app_mw_cluster | 共同承载业务应用的一组应用服务器运行时。 | 用于共享应用容器或 JVM 集群。与操作系统容器分开取证。 | 建议 |
| app_mw_instance | 一个能够承载多个应用组件的应用服务器运行时。 | 用运行时登记和进程定位宿主，按应用实际部署关系追踪业务副本。 | 建议 |
| container | 容器运行时创建的一个隔离执行单元。 | 以运行时 ID、宿主和代次认领。独立容器可建档，短寿命 Pod 内的容器优先保留运行明细。 | 建议 |
| docker | 旧 Docker 台账中的一条运行对象记录。 | 先判断来源代表容器、运行时还是宿主。仅将已确认的容器映射到 container。 | 建议 |
| k8s_workload | Kubernetes 集群中负责创建或管理业务副本的工作负载对象。 | 用集群、命名空间和控制器 UID 识别。沿控制器引用查 Pod，副本以 Pod UID 与组件区分。 | 建议 |
| service_instance | 某个应用服务的一份可独立定位的运行副本。 | 按来源、组件和运行代次区分重建。直接承载只选进程宿主、节点、容器或应用运行时之一。 | 建议 |


### L5　数据与中间件（17 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 115 | aps_mw_cluster | 应用支持集群 | 8 | uuid | 增强 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 116 | aps_mw_instance | 应用支持实例 | 18 | uuid | 增强 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 145 | cache | 缓存服务 | 0 | cache_code | 增强 | 按服务资源粒度建档。实例、集群与托管入口不可混淆。 |
| 117 | cache_mw_cluster | 缓存集群 | 0 | uuid | 映射 | 核实是否与 cache 重合，集群与成员分开。 |
| 118 | cache_mw_instance | 缓存实例 | 0 | uuid | 映射 | 核实是否与 cache 重合，集群与成员分开。 |
| 75 | clickhouse | ClickHouse | 1 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 121 | data_mw_cluster | 数据集成处理集群 | 0 | uuid | 增强 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 122 | data_mw_instance | 数据集成处理实例 | 0 | uuid | 增强 | 中间件与数据集成保留服务组、成员、端点及消费方式。 |
| 32 | database | 数据库实例 | 96 | uuid | 增强 | 自建实例与托管资源分型。补引擎、原生 ID、部署方式和端点。 |
| 60 | db_cluster | 数据库集群 | 60 | uuid | 增强 | 保留数据库集群语义。补读写入口、角色、路由、选举与切换窗口。 |
| 67 | db_config | 数据库配置 | 3 | uuid | 复用 | 仅保留参数类型与受控版本引用，避免配置明文。 |
| 146 | message_queue | 消息队列 | 0 | mq_code | 增强 | 按服务资源粒度建档。实例、集群与托管入口不可混淆。 |
| 73 | mongo | Mongo | 8 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 71 | mysql | MySQL | 39 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 70 | oracle | Oracle | 13 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 72 | postgresql | PostgreSQL | 4 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |
| 74 | redis | Redis | 13 | uuid | 映射 | 按引擎原生标识对齐 database 或 cache。区分引擎实例、逻辑库和用途。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| aps_mw_cluster | 共同提供应用支持功能的一组中间件成员。 | 核实组件用途及服务发现配置，依据实际访问角色判断应用依赖。 | 建议 |
| aps_mw_instance | 一个独立部署的应用支持中间件成员。 | 通过组件注册记录与宿主核实运行状态，区分同一主机的多个成员。 | 建议 |
| cache | 向应用提供独立访问能力的缓存资源，适用于单机直连、云厂商托管及内部成员不可见的缓存服务。 | 区分托管、自建及容器化部署。记录失效后的回源、降级和共享范围。成员可见的集群和实例分别使用缓存集群与缓存实例建模。 | 建议 |
| cache_mw_cluster | 由一个或多个缓存运行实例组成，通过复制、分片、选举、仲裁或故障转移机制协同提供缓存服务的逻辑资源组。 | 按管理范围、来源和原生集群标识建档。记录引擎、分片、副本、仲裁和部署方式，通过成员关系定位实例。单机直连或成员不可见的托管服务沿用缓存服务，不重复建档。 | 建议 |
| cache_mw_instance | 具有独立运行身份、监听地址、端口、运行状态和角色的缓存运行单元，可作为主节点、副本、分片成员或其他缓存运行成员。 | 按集群、节点或实例原生标识和运行代次识别。记录监听端口、分片、哈希槽、角色与直接运行载体；主从关系按观测窗口核实，禁止实例复制到自身。K8s 部署保留 Pod UID 与工作负载。 | 建议 |
| clickhouse | 按原有 ClickHouse 类型登记的数据库对象。 | 核实集群、分片和副本粒度后关联数据库实例。集群地址不能代替每个副本。 | 建议 |
| data_mw_cluster | 共同执行数据集成或处理任务的一组中间件成员。 | 依据任务分配、处理时限和积压判断故障范围，避免把单个任务失败扩大到整个集群。 | 建议 |
| data_mw_instance | 一个可独立调度或监控的数据处理成员。 | 以运行注册信息确认宿主与任务角色，关联所在处理集群。 | 建议 |
| database | 一个有独立身份和健康状态的数据库实例。 | 以数据库管理面或运行证据区分实例。逻辑库、集群及读写地址分别建模。 | 建议 |
| db_cluster | 按复制、选举、分片或故障切换策略协同的一组数据库实例。 | 核对数据角色、实际路由和切换记录。集群全部成员不一定都接受当前请求。 | 建议 |
| db_config | 与数据库运行有关的一份配置记录。 | 记录配置类型、版本和生效对象的受控引用。避免写入连接密码和配置原文。 | 建议 |
| message_queue | 一个向生产者和消费者提供消息传输能力的服务资源。 | 核实消息平台的服务边界，细分到主题或队列时分别记录生产、订阅及确认语义。 | 建议 |
| mongo | 按旧 Mongo 类型登记的文档数据库对象。 | 核实副本集、分片与进程身份，将访问入口和真实成员分开。 | 建议 |
| mysql | 按旧 MySQL 类型登记的数据库对象。 | 核实实例、集群及库名粒度。按读写入口和切换记录确认影响。 | 建议 |
| oracle | 按旧 Oracle 类型登记的数据库对象。 | 区分实例、数据库服务和逻辑库。保留共享部署与集群成员的关联。 | 建议 |
| postgresql | 按旧 PostgreSQL 类型登记的数据库对象。 | 核对实例身份和复制角色，同一实例中的业务库按需要单独建模。 | 建议 |
| redis | 按旧 Redis 类型登记的服务对象。 | 先确认缓存、数据存储或消息用途，再选择目标模型。保持分片和主从证据。 | 建议 |


### L6　计算与平台（10 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 143 | cluster | 集群 | 0 | cluster_code | 增强 | 按管理域与集群原生 ID 绑定 virtualization、hci、kubernetes。成员分计算、存储、见证角色。数据库优先沿用 db_cluster。 |
| 138 | host | 主机 | 383 | uuid | 增强 | 区分 physical_server、virtual_machine、cloud_instance。核实原生 ID、租用类型、放置有效期与迁移记录。HCI 一机多角色只建一次。 |
| 139 | k8s_cluster | K8s 集群 | 0 | uuid | 增强 | Kubernetes 集群主模型。按集群 UID、来源管理域和来源身份识别；节点与工作负载通过 DEPLOYED_TO 指向本模型。 |
| 140 | k8s_node | K8s 节点 | 0 | uuid | 增强 | 按集群 UID、节点 UID 区分重建代次。用 provider_id 或受控映射找 host，禁止仅凭节点名关联。 |
| 123 | kubernetes | Kubernetes | 0 | uuid | 映射 | 旧类型或同步目标。按集群 UID 桥接到 cluster，保留来源身份。 |
| 142 | platform | 平台 | 1 | platform_code | 增强 | 一个独立管理域一条。virtualization、private_cloud、hci、public_cloud、bare_metal 分型。厂商、账号、地域与管理范围可追溯。控制面失联单独告警。 |
| 4 | server | 物理机 | 78 | uuid | 映射 | 沿用旧映射到物理 host。机柜为位置证据。空 kvm_uuids 不提供宿主证明。 |
| 89 | virtual_platform | 虚拟化与私有云平台 | 7 | uuid | 映射 | 旧 7 条逐项核对管理域及与 vmware 的重复。按证据拆分平台、集群和独立资源池，保留原 ID。 |
| 87 | vmware | VMware | 1 | uuid | 映射 | 已有一条 legacy/vmware 平台身份。对齐管理域，禁止与旧 virtual_platform 按品牌重复创建。 |
| 5 | vserver | 虚拟机 | 303 | uuid | 映射 | 映射到虚拟 host。沿用旧 uuid 的 vm_uuid 须与管理面核实，保留新旧身份来源。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| cluster | 一个拥有独立成员清单和调度或容错边界的资源集合。 | 按管理域、集群原生 ID 与类型识别。虚拟化、HCI 和 K8s 集群可叠加，区分计算、存储和见证角色。 | 建议 |
| host | 一台可独立识别并承载运行负载的物理机、虚拟机或云实例。 | 同一资源可有多个来源身份。按主机类型、租用形式和有效期确认宿主。HCI 节点兼任计算和存储时仍用同一记录。 | 建议 |
| k8s_cluster | Kubernetes 集群对象，作为 K8s 节点与工作负载的归属集群。 | 按集群 UID、来源管理域和来源身份识别。k8s_node 与 k8s_workload 通过 DEPLOYED_TO 指向本模型，成员通过入边反查，不再映射到通用 cluster。 | 建议 |
| k8s_node | Kubernetes 注册的一个节点对象。 | 用集群 UID、节点 UID 识别。通过 provider_id 或已核准的映射找到实际主机。 | 建议 |
| kubernetes | 历史 Kubernetes 技术分类下的管理对象。 | 先核实对象粒度和来源。集群、工作负载与节点分别映射，禁止按名称合并。 | 建议 |
| platform | 一个拥有独立资源标识范围和管理接口的基础设施管理域。 | 按管理域原生 ID 和来源范围识别。私有云可以纳管虚拟化或 HCI 集群。控制面失联时单独核查业务可用性。 | 建议 |
| server | 旧硬件台账中的一台物理服务器。 | 对照序列号、机柜和管理域核准物理主机身份。仅凭机位不能推断虚机放置。 | 建议 |
| virtual_platform | 历史虚拟化、私有云或超融合平台台账中的一个管理对象。 | 核实管理范围、平台原生 ID 及重复登记。区分管理平台、集群和独立资源池。 | 建议 |
| vmware | 旧 VMware 专用台账中的一条管理对象记录。 | 核实对象指向管理域还是节点，沿用已确认的平台映射并保留监控引用。 | 建议 |
| vserver | 旧虚机台账中的一台虚拟服务器。 | 将旧编码与管理面原生身份核对，按调度记录还原历史宿主。 | 建议 |


### L7　网络、存储与物理设施（23 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 8 | NIC | 网卡 | 0 | nic_mac | 复用 | 保留硬件部件。网卡按设备与原生接口 ID 绑定 IP，磁盘区分本地与共享。 |
| 6 | RAM | 内存 | 0 | ram_sn | 复用 | 保留硬件部件。网卡按设备与原生接口 ID 绑定 IP，磁盘区分本地与共享。 |
| 43 | bigip | F5 | 0 | app_id | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 66 | breaker | 总控开关 | 68 | uuid | 增强 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 49 | circuit | 带宽线路 | 4 | uuid | 复用 | 线路与环境采集提供上下文。按真实接入或测点定位。 |
| 47 | dcim_idc | 数据中心 | 17 | name | 复用 | 保留现有位置方向，从机柜定位实体设备。 |
| 48 | dcim_rack | 机柜 | 17 | name | 复用 | 保留现有位置方向，从机柜定位实体设备。 |
| 45 | dcim_region | 区域 | 2 | name | 复用 | 保留现有位置方向，从机柜定位实体设备。 |
| 46 | dcim_server_room | 机房 | 4 | name | 复用 | 保留现有位置方向，从机柜定位实体设备。 |
| 94 | env_monitor | 环境监控 | 4 | uuid | 复用 | 线路与环境采集提供上下文。按真实接入或测点定位。 |
| 44 | fc_switch | 光纤交换机 | 0 | sn | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 30 | firewall | 防火墙 | 0 | sn | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 7 | harddisk | 硬盘 | 0 | hd_sn | 复用 | 物理盘按序列号及设备作用域核验。区别本地盘、共享卷和分布式存储池成员。 |
| 42 | ipam_address | IP地址 | 471 | ipam_address_id | 增强 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 41 | ipam_scope | 作用范围 | 2 | name | 增强 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 39 | ipam_subnet | 子网 | 9 | name | 增强 | 保留地址空间、子网与 IP。按 VRF、作用域、分配有效期和接口标识定位。 |
| 31 | load_balance | 负载均衡 | 0 | load_balance_sn | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 141 | network_device | 网络设备 | 0 | uuid | 增强 | 统一网络设备身份、角色与故障域，连接只作邻接。 |
| 65 | pdu | PDU | 31 | uuid | 增强 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 63 | power_source | 电源电路 | 2 | uuid | 增强 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |
| 29 | router | 路由器 | 0 | sn | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 28 | switch | 交换机 | 0 | sn | 映射 | 对齐 network_device，按设备种类保留专用字段。虚拟服务归入口层。 |
| 64 | ups | UPS | 2 | uuid | 增强 | 核实 A/B 供电路径、上游共因、剩余支撑和切换状态。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| NIC | 一块由设备或虚拟化平台识别的网络接口。 | 按设备范围和接口 ID 核准挂载及地址窗口。MAC 地址复用时保留来源范围。 | 建议 |
| RAM | 一个可独立盘点的内存部件。 | 使用硬件清单和插槽记录定位。容量总量仍保留在主机上。 | 建议 |
| bigip | 旧 F5 台账中的一个设备或管理对象。 | 核实物理或虚拟设备身份，另行关联虚拟服务、监听器与后端池。 | 建议 |
| breaker | 配电链路中一个可独立控制的开关。 | 根据配电图和现场回路确认上下游，核实旁路和双路供电。 | 建议 |
| circuit | 一条可独立交付和监测的通信线路。 | 按运营商线路号和两端交付点识别，确认主备路由后再估算影响。 | 建议 |
| dcim_idc | 一个具有明确物理边界的数据中心站点。 | 通过设施目录关联机房。与云平台区域或可用区分别管理。 | 建议 |
| dcim_rack | 机房内一个具有独立标识的机柜。 | 按机房和柜号核准实际上架设备及供电。虚机位置从宿主反查。 | 建议 |
| dcim_region | 设施管理目录中的一个地理区域。 | 用于按区域汇总数据中心。不能据此推断所有机房共用网络或电源。 | 建议 |
| dcim_server_room | 数据中心内一个可独立定位的设备房间。 | 核对站点、房间编号、机柜和环境测点，保留物理位置边界。 | 建议 |
| env_monitor | 一个监测机房环境状态的测点或监控设备。 | 登记实际覆盖的空间与指标来源，区分传感器失联和环境异常。 | 建议 |
| fc_switch | 存储网络中的一台光纤通道交换设备。 | 核实交换域、端口及多路径状态。单条链路告警需与存储 I/O 对照。 | 建议 |
| firewall | 一台或一个可独立运维的防火墙设备。 | 按管理域核对设备和高可用成员。只有生效策略与实际路径能证明流量受阻。 | 建议 |
| harddisk | 一块可独立定位的物理磁盘。 | 用序列号、槽位和设备清单确认所属主机及存储池角色，逻辑卷单独记录。 | 建议 |
| ipam_address | 某个地址作用域内的一条 IP 地址记录。 | 按地址空间和有效期追踪分配历史。重叠地址或漂移 VIP 不能单独标识主机。 | 建议 |
| ipam_scope | 定义地址唯一性范围的一个 IPAM 地址空间。 | 用于区分网络域中的重叠地址，按已确认映射关联云网络。 | 建议 |
| ipam_subnet | 一个地址空间内可管理的网络前缀。 | 以网络作用域和前缀确定地址分配范围。实际连通性另查路由和策略。 | 建议 |
| load_balance | 旧负载均衡设备台账中的一个对象。 | 核实设备、实例和逻辑入口的层级，设备故障结合活动后端与冗余判断。 | 建议 |
| network_device | 一台可独立管理的物理或虚拟网络设备。 | 记录设备角色、接口、管理域和冗余关系。网络邻接不等于应用调用。 | 建议 |
| pdu | 一台向机柜设备提供电力的配电单元。 | 按插座、供电分支和上游回路定位实际设备，复核同源风险。 | 建议 |
| power_source | 配电图中的一个供电来源。 | 用于追溯供电路径是否独立，切换时结合电源状态和切换记录。 | 建议 |
| router | 一个承担三层转发的路由设备对象。 | 核实路由域和事件时刻的转发路径。仅配置路由不证明命中。 | 建议 |
| switch | 一个承担网络交换功能的设备对象。 | 按设备身份核实接口、堆叠和链路聚合，避免把单端口故障视作整机故障。 | 建议 |
| ups | 一套能独立监测和切换的不间断电源设备。 | 核实负载、供电分支、旁路与续航状态，判断后续设备的断电风险。 | 建议 |


### G　组织与责任（11 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 57 | accounts | 账号 | 1 | uuid | 复用 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 58 | apple_profiles | 苹果概要文件 | 11 | uuid | 复用 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 52 | department | 部门 | 30 | deptid | 增强 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 92 | duty_members | 公司值班成员 | 140 | uuid | 增强 | 按地点、岗位、时段、时区解析当班人。 |
| 93 | duty_schedule | 公司值班列表 | 31 | duty_date | 增强 | 按地点、岗位、时段、时区解析当班人。 |
| 54 | members | 人员 | 44 | userid | 增强 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 99 | opsinfo | 维保信息 | 17 | uuid | 复用 | 合同、账号、凭证资料仅提供治理上下文，禁止故障传播。 |
| 56 | organization | 组织 | 1 | orgid | 增强 | 统一人员与团队引用，分离业务归属、运维职责和代理。 |
| 100 | product_team | 产品线团队 | 6 | uuid | 映射 | 映射 team，保留产品职责。 |
| 97 | sla | SLA | 6 | uuid | 增强 | 保留协议，关联业务服务及 SLO，分离目标与实测。 |
| 53 | team | 小组 | 120 | teamid | 增强 | 分开记录业务、应用、平台与存储主责。用有效值班安排解析当班人，故障不沿管理边传播。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| accounts | 一个按系统作用域登记的运维账号对象。 | 用于责任和权限核查。仅存受控身份引用，禁止将口令纳入模型说明或推理上下文。 | 建议 |
| apple_profiles | 一条与应用签名或分发相关的苹果描述文件记录。 | 核实应用范围、有效期和维护责任。只展示授权元数据。 | 建议 |
| department | 组织内承担正式管理职责的一个部门。 | 来自组织目录，部门归属不能直接代替故障当班安排。 | 建议 |
| duty_members | 一条值班人员及其岗位分配记录。 | 根据班表、替班和生效时间匹配事件时刻的人员，人员主档另行维护。 | 建议 |
| duty_schedule | 一份按时间组织的值班安排。 | 核实时区、岗位、交接和代班规则。多份班表冲突时返回待确认。 | 建议 |
| members | 一个经组织身份确认的人员对象。 | 按授权引用人员目录，区分人员、所属团队和值班角色。 | 建议 |
| opsinfo | 一项资产或服务的维保记录。 | 用于确认合同期限、支持范围和升级渠道，不用于运行依赖传播。 | 建议 |
| organization | 企业目录中的一个组织主体。 | 归集部门与组织职责。资源访问权限按授权体系独立校验。 | 建议 |
| product_team | 旧目录中与产品线关联的一组责任人。 | 核实当前团队及负责的产品范围，映射后保留历史职责。 | 建议 |
| sla | 供需双方约定的一份服务等级协议。 | 定义覆盖时段、服务对象和承诺范围。业务目标由 SLO 量化，实际表现由 SLI 提供。 | 建议 |
| team | 对一组资源或服务承担明确职能的工作团队。 | 按责任目录区分主责、协作和值班角色。由事件时间解析联系人。 | 建议 |


### X　模板与复核区（14 类）

| ID | 代码 | 名称 | CI 数 | 当前键 | 建议 | 处理边界 |
| --- | --- | --- | --- | --- | --- | --- |
| 96 | base_extend_model | 基础扩展模型 | 0 | uuid | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 68 | base_extend_model_with_monitor | 基础扩展模型（带监控参数） | 0 | uuid | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 69 | base_model | 基础模型 | 0 | uuid | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 95 | base_model_with_monitor | 基础模型（带监控参数） | 0 | uuid | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 50 | datacenter | 数据中心 | 0 | name | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 127 | demo | demo | 2 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 126 | demo111 | demo111 | 2 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 129 | demo111_call_demo111 | demo111_call_demo111 | 1 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 132 | demoserver | demoserver | 0 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 128 | hello1111 | hello1111 | 2 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 40 | ipam | IP地址管理 | 0 | name | 模板 | 保留继承及覆盖来源，排除技术传播。 |
| 130 | myserver | 我的server | 1 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 131 | newserver | 新server | 1 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |
| 133 | panserver | panserver | 4 | uuid | 隔离复核 | 待负责人认领，排除自动推理，不删除。 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| base_extend_model | 供多类资产继承通用扩展字段的模板。 | 只传递经过核实的字段约定，实例应使用对应业务类型。 | 建议 |
| base_extend_model_with_monitor | 包含扩展字段和监控参数的继承模板。 | 用于复用监控配置。配置存在不证明采集链路已经生效。 | 建议 |
| base_model | 存放通用基础属性的模型模板。 | 作为字段继承来源，避免把基类当作具体资产计入影响面。 | 建议 |
| base_model_with_monitor | 包含基础属性及监控参数的模型模板。 | 继承监控字段后仍需核实监控目标和对象身份。 | 建议 |
| datacenter | 旧数据中心分类下的基础模型。 | 核实继承关系及实际粒度，真实站点优先沿用 dcim_idc。 | 建议 |
| demo | 用途待确认的 demo 历史记录。 | 先查创建用途和现存引用，经负责人核准后决定是否纳管。 | 待确认 |
| demo111 | 用途待确认的 demo111 历史记录。 | 区分演示对象和实际服务，保留原有 ID 供引用核查。 | 待确认 |
| demo111_call_demo111 | 名称含调用含义、尚待确认来源的历史对象。 | 核查两端身份和调用证据。名称中的 call 不能据以生成 CALLS。 | 待确认 |
| demoserver | 待确认粒度与来源的 demoserver 历史模型。 | 复核是否仅用于演示，未确认时不承担主机身份。 | 待确认 |
| hello1111 | 待确认业务边界的 hello1111 历史记录。 | 确认创建者、数据来源和依赖后再决定类型与保留策略。 | 待确认 |
| ipam | IP 地址管理类对象共享的基础模型。 | 子网、地址和作用域分别按具体模型维护，基类不作为运行端点。 | 建议 |
| myserver | 待确认资源归属的 myserver 历史记录。 | 先核实设备身份和来源，再决定是否与统一主机建立映射。 | 待确认 |
| newserver | 待确认生命周期的 newserver 历史记录。 | 核查是否与旧服务器台账重叠，不通过名称自动绑定。 | 待确认 |
| panserver | 待核实管理范围的 panserver 历史记录。 | 逐项确认对象类型、来源及业务用途，保留复核前的引用。 | 待确认 |

## 2. 新增主档、引用与条件对象

身份范围隐含租户和来源。建议键为不可变的单值字段或外部引用。P0 场景只对运行在 HCI 或共享存储上的试点启用。P1 按独立生命周期和采集能力决定。

| 层 | 阶段 | 对象 | 建议键 | 身份范围 | 核心信息 | 来源及启用条件 |
| --- | --- | --- | --- | --- | --- | --- |
| L4 | P0 主档 | deployment_group 部署组 | deployment_group_code | 服务 ID + 环境 + 站点 + 稳定部署单元 ID | 部署形态、区域、版本引用、路由池、最低就绪数、扩缩容策略、主备角色 | 发布系统、编排器。同一服务有多个部署形态或副本时建立，旧 app_cluster 先映射 |
| L3 | P0 主档 | service_endpoint 访问端点 | service_endpoint_code | 来源作用域 + 原生监听器或服务 UID + 端口名及路由规则 ID | 端点类型、协议、端口、路由模板、访问角色、环境、站点、证书引用 | DNS、网关、LB、K8s Service、数据库管理面。先建关键业务入口和数据库读写入口，稳定逻辑入口与后端分开 |
| O | P0 引用 | monitor_target 监控目标 | monitor_target_ref | 监控来源实例 + 租户范围 + 稳定目标 ID | 主 CI、探测位置、采集器、任务、标签映射、刷新周期、有效期 | 监控发现、ciobs。每个目标只绑定一个被测主对象，采集器单列 |
| O | P0 引用 | slo 服务等级目标 | slo_ref | 服务或操作 ID + 目标编码 + 版本 | SLI 查询引用、阈值、窗口、有效时段、错误预算、负责人 | 服务目录、告警规则。确认业务影响时需要，原始时序留在监控系统 |
| L7 | P0 场景 | storage_volume 存储卷 | storage_volume_code | 存储系统范围 + 原生卷 ID | 卷类型、挂载方式、访问模式、PVC UID、可用区、加密策略引用 | CSI、云盘、存储平台。HCI 或共享存储试点必需，核实挂载代次和实际后端池，禁止以盘符认领 |
| L7 | P0 场景 | storage_pool 存储池 | storage_pool_code | 存储系统或集群作用域 + 原生池 ID | 池类型、故障域、冗余策略、仲裁与健康来源、容量指标引用 | HCI、SDS 或存储控制器。共享存储与 HCI 优先。节点、物理盘和卷独立核实，托管不可见时登记边界 |
| L1 | P1 条件 | business_journey 关键业务旅程 | business_journey_code | 业务服务 ID + 操作代码 | 关键步骤、入口、运行时段、容忍时延、降级与替代路径 | 业务负责人、合成探测。同一业务不同功能的依赖或 SLO 不同 |
| L4 | P1 条件 | k8s_namespace 命名空间 | k8s_namespace_code | 集群 UID + namespace UID | 名称、团队、配额和策略引用、环境 | K8s API。独立权限、配额或故障域需要。此前用 workload.namespace |
| L5 | P1 条件 | logical_database 逻辑库 | logical_database_code | 集群或实例 ID + 原生库 ID + 代次 | 数据库名、租用方、访问角色、配置版本引用 | 数据库目录。同一引擎多库或多租户，需区分库级故障 |
| L5 | P1 条件 | message_topic 消息主题或队列 | message_topic_code | 消息集群 ID + 命名空间 + 主题原生 ID | 类别、分区、服务等级、保留策略，消费组记录在边 | 消息平台。需区分生产、消费、积压与死信 |
| L6 | P1 条件 | availability_zone 可用区 | availability_zone_code | 厂商 + 区域 + 适用账号范围 + 可用区 ID | 区域引用、标准区 ID、别名、故障域 | 云 API。多可用区容灾或多服务共因分析。单区先使用 host.zone |
| L7 | P1 条件 | vpc 云网络 | vpc_code | 云平台范围 + VPC ID | 区域、地址空间、互联及路由策略引用 | 云网络 API、IPAM。多 VPC、地址重叠、跨网互联 |
| L6 | P1 条件 | cloud_project 云项目 | cloud_project_code | 管理域 + 原生项目 ID | 云项目名、责任团队、账号引用、配额与权限范围 | 私有云项目目录。独立项目配额或责任范围。平台租户与 CMDB 权限分别校验 |
| L6 | P1 条件 | resource_pool 计算资源池 | resource_pool_code | 管理域 + 原生池 ID | 调度域、分配策略、预留、限制、资源范围 | 虚拟化或云调度器。存在独立调度或资源分配生命周期。与集群完全同一时省略 |


| 代码 | 模型定义 | 描述 | 口径 |
| --- | --- | --- | --- |
| deployment_group | 同一服务在特定环境和站点内共同承载流量的一组运行副本。 | 按稳定发布单元标识，蓝绿并存或多站点分别建组。版本滚动不改变组身份。 | 建议 |
| service_endpoint | 一个可单独寻址、路由、切换或探测的逻辑访问入口。 | 用来源范围、监听器、端口和路由规则区分入口。记录实际后端与权重，避免按每个请求建档。 | 建议 |
| monitor_target | 监控系统中一个可在指定时刻解析到主对象的检查目标引用。 | 区分采集器、探测位置和被测资源。失联时先判断采集状态再评价资源健康。 | 建议 |
| slo | 一个业务操作、服务或入口在规定窗口内的量化质量目标。 | 保留 SLI 查询引用、目标阈值、版本和适用时段。使用独立观测核实实际影响。 | 建议 |
| storage_volume | 可被主机、数据库或工作负载独立挂载的逻辑存储卷。 | 用存储系统和原生卷 ID 确认实际挂载，区分卷、PVC 与底层池。多路径访问同一卷只计一次。 | 建议 |
| storage_pool | 由存储系统独立分配容量和执行冗余策略的一组存储资源。 | 记录卷后端、贡献节点与故障域。HCI 节点故障后结合仲裁、重建及卷 I/O 判定影响。 | 建议 |
| business_journey | 一个对用户有明确结果、可独立衡量的业务操作或流程。 | 将操作步骤、入口和可降级依赖对应到技术服务，适合区分同一业务内不同功能的影响。 | 建议 |
| k8s_namespace | 某个 Kubernetes 集群中的一个命名空间。 | 用集群和命名空间 UID 区分同名重建。存在独立配额、隔离或责任范围时建档。 | 建议 |
| logical_database | 数据库实例或集群内独立寻址的一个逻辑库。 | 按原生库 ID 和所属范围辨识。适用于区分同一数据库实例上不同业务的影响。 | 建议 |
| message_topic | 消息系统内可独立发布、消费或监测积压的主题或队列。 | 用集群、命名空间和原生 ID 识别。消费组及处理时限附于订阅关系。 | 建议 |
| availability_zone | 云或私有云管理域内可独立标识的资源可用区。 | 核实区域、账号和可用区原生 ID，跨账号同名区需要供应方映射。 | 建议 |
| vpc | 云管理域内一个独立的虚拟网络。 | 核实原生网络 ID、子网和项目授权。跨网络访问还需路由与策略证据。 | 建议 |
| cloud_project | 云平台中拥有独立资源配额、责任或权限边界的项目。 | 核对管理域和项目原生 ID。项目配额关联资源分配，不能代替 CMDB 访问授权。 | 建议 |
| resource_pool | 由调度系统独立管理预留、限制或可用算力的计算资源集合。 | 按管理域与原生池 ID 识别。可用范围与实际放置分开，独立存储容量由存储池表示。 | 建议 |

### 内置类型复用

| 模型 | 分类字段 | 现有枚举 |
| --- | --- | --- |
| platform | platform_type | virtualization, private_cloud, hci, public_cloud, bare_metal, other |
| cluster | cluster_type | virtualization, hci, kubernetes, database, other |
| host | host_kind | physical_server, virtual_machine, cloud_instance |
| host | tenancy | shared, dedicated_host, bare_metal |

## 3. 目标关系清单

R001–R128 保留原有三元组和编号。R129–R144 补纳管、配额和存储，R145–R149 补副本调用、外部入口和操作目标，R150 起补监控、责任与旧缓存路径。

规则列为备份 ID，括号内为去重后的实例边数。基数按源到目标解释。N:1 在主图用 M:N 加源、角色和时间互斥约束。原 #63 仍为 1:1。

主图按有向模型对选择一个默认谓词。投影由授权查询或历史明细提供，不写第二条默认规则。上下文仅定位，条件要求实际证据，聚合先判断健康、角色或冗余。P0 按试点选取。

| 关系词 | 方向与用途 | 出现范围 |
| --- | --- | --- |
| CONTAINS | 整体指向组成对象。用于确定范围，不能单独证明故障影响。 | 主图、投影 |
| HAS_BELONGING | 目录或管理范围指向下属条目。以本项目既有存储方向为准。 | 主图 |
| HAS_MEMBER | 组指向成员。先确认有效成员、角色与冗余策略。 | 主图 |
| HAS_INSTANCE | 逻辑服务或工作负载指向实际副本。按代次去重。 | 主图 |
| HAS_LOCATION | 上级位置指向下级位置或上架设备。查设备所在位置时反查。 | 主图 |
| RUNS_ON | 被承载对象指向当时的直接运行载体。跨层捷径只作派生视图。 | 主图、投影 |
| DEPLOYED_TO | 已部署对象指向资源范围。按关系具体角色区分管理范围和运行放置。 | 主图、投影 |
| CALLS | 调用者指向被调用者。按操作、时间及来源记录实际同步请求。 | 主图、投影 |
| DEPENDS_ON | 使用者指向所需能力或资源。考虑强弱、替代、冗余与失效条件。 | 主图、投影 |
| ROUTES_TO | 入口指向下一跳或后端。路由配置和实际接流分别核实。 | 主图、投影 |
| RESOLVES_TO | 解析记录指向入口。关联视图、TTL 与有效时间。 | 主图 |
| USES | 使用方指向实际引用的对象。授权、纳管、入口使用和证书绑定各按对应规则解释。 | 主图、投影 |
| PUBLISHES_TO | 生产者指向主题或消息服务。看写入成功和确认。 | 投影 |
| SUBSCRIBES_TO | 消费者指向主题或消息服务。沿消息方向查消费者时反查。 | 投影 |
| REPLICATES_TO | 复制源指向副本。主备变化按事件时刻判断。 | 主图 |
| CONNECTS_TO | 源接口指向相邻设备。只证明邻接，不推断业务调用。 | 投影 |
| ALLOCATES | 子网指向分配的地址。核对作用域。 | 主图 |
| ASSIGNED_TO | 地址指向网卡或端点。核对租期、漂移及作用域。 | 投影 |
| POWERED_BY | 用电设备指向电源或上游回路。多路按实际供电策略聚合。 | 主图 |
| MANAGES | 团队指向负责的对象。用于通知和责任追溯。 | 主图 |
| COVERS | 协议指向履约对象。结合服务窗口判断。 | 主图 |
| MONITORS | 监控目标指向唯一主对象。采集器健康单列。 | 投影 |
| MEASURES | 服务目标指向业务、操作、应用服务或入口。实际指标在观测系统计算。 | 投影 |

### P0 · 主图 · 72 项

| 编号 | 源模型 | 关系 | 目标模型 | 业务基数 / 主图基数 | 当前规则或建议 | 策略 | 证据与约束 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R001 | biz | HAS_BELONGING | product_line | 1:N / 1:N | 83（17） | 上下文 | 业务目录。业务域归属 |
| R002 | product_line | HAS_BELONGING | product | 1:N / 1:N | 84（68） | 上下文 | 产品目录。按产品层级展示 |
| R003 | product | HAS_BELONGING | business_service | M:N / M:N | 拟增规则 | 上下文 | 服务目录。共享业务按职责确认 |
| R004 | application | CONTAINS | application_service | 1:N / 1:N | 拟增规则 | 上下文 | 应用登记。一个主归属，其他使用者以调用表示 |
| R005 | business_service | CONTAINS | application_service | 1:N / 1:N | 146（87） | 上下文 | 服务目录。当前主归属，核准 87 条推断 |
| R011 | application_service | DEPLOYED_TO | deployment_group | 1:N / 1:N | 拟增规则 | 聚合 | 发布记录。按环境、站点、分流及最低就绪数汇总 |
| R012 | deployment_group | HAS_MEMBER | service_instance | 1:N / 1:N | 拟增规则 | 聚合 | 编排器或发布清单。成员按运行代次去重，单一活动组 |
| R013 | application_service | HAS_INSTANCE | service_instance | 1:N / 1:N | 147（0） | 聚合 | 部署成员。优先由组路径派生，缺组时允许确认直连，不重复传播 |
| R014 | application_service | DEPLOYED_TO | platform | M:N / M:N | 155（0） | 上下文 | 部署清单。摘要或兼容，优先走部署组 |
| R015 | application_service | DEPLOYED_TO | cluster | M:N / M:N | 156（0） | 上下文 | 部署清单。摘要或兼容，优先走部署组 |
| R016 | application_service | CALLS | application_service | M:N / M:N | 148（0） | 条件 | Trace、APM。调用方指向被调用方，按部署范围和时间窗核实 |
| R019 | domain | HAS_BELONGING | dns_record | 1:N / 1:N | 59（2） | 上下文 | DNS。域归属 |
| R020 | dns_record | RESOLVES_TO | service_endpoint | M:N / M:N | 拟增规则 | 条件 | DNS 与监听器。按视图、解析类型、有效期和别名链确认 |
| R021 | service_endpoint | USES | certificate | M:N / M:N | 拟增规则 | 条件 | TLS 绑定。按 SNI、有效期和实际使用证书确认 |
| R022 | service_endpoint | ROUTES_TO | service_endpoint | M:N / M:N | 拟增规则 | 条件 | LB、网关、Ingress。仅真实跳转，记录入口规则、后端池、权重，禁止同一端点自指 |
| R023 | service_endpoint | ROUTES_TO | deployment_group | M:N / M:N | 拟增规则 | 聚合 | 路由表、EndpointSlice。稳定组和实际副本分层，权重为零者不纳入流量影响 |
| R024 | service_endpoint | ROUTES_TO | service_instance | M:N / M:N | 拟增规则 | 聚合 | 路由表、EndpointSlice。稳定组和实际副本分层，权重为零者不纳入流量影响 |
| R025 | service_endpoint | RUNS_ON | lb_cluster | M:N / M:N | 拟增规则 | 聚合 | 监听器和网关配置。仅自管入口，按有效成员及健康检查核验 |
| R026 | service_endpoint | RUNS_ON | api_gateway_cluster | M:N / M:N | 拟增规则 | 聚合 | 监听器和网关配置。仅自管入口，按有效成员及健康检查核验 |
| R027 | service_endpoint | ROUTES_TO | db_cluster | M:N / M:N | 拟增规则 | 条件 | 服务发现与管理面。按当时路由与读写角色，成员和集群不可双计 |
| R028 | service_endpoint | ROUTES_TO | database | M:N / M:N | 拟增规则 | 条件 | 服务发现与管理面。按当时路由与读写角色，成员和集群不可双计 |
| R029 | service_endpoint | ROUTES_TO | cache | M:N / M:N | 拟增规则 | 条件 | 服务发现与管理面。按当时路由与读写角色，成员和集群不可双计 |
| R030 | service_endpoint | ROUTES_TO | message_queue | M:N / M:N | 拟增规则 | 条件 | 服务发现与管理面。按当时路由与读写角色，成员和集群不可双计 |
| R033 | deployment_group | DEPLOYED_TO | k8s_workload | M:N / M:N | 拟增规则 | 上下文 | 发布清单。控制器 UID 与组件标识。共享工作负载按组件划分 |
| R034 | k8s_workload | HAS_INSTANCE | service_instance | 1:N / 1:N | 161（0） | 聚合 | 控制器引用链。沿控制器与 Pod UID，区分 sidecar 和业务副本 |
| R035 | k8s_workload | DEPLOYED_TO | cluster | N:1 / M:N | 160（0） | 条件 | K8s API。cluster_type=kubernetes，区分调度面与数据面 |
| R036 | k8s_node | DEPLOYED_TO | cluster | N:1 / M:N | 157（0） | 条件 | K8s API。cluster_type=kubernetes，区分调度面与数据面 |
| R037 | service_instance | RUNS_ON | k8s_node | N:1 / M:N | 159（0） | 条件 | Pod 调度记录。按 Pod UID 和节点 UID。托管无节点场景登记边界 |
| R038 | k8s_node | RUNS_ON | host | N:1 / M:N | 158（0） | 条件 | provider_id 与主机目录。映射实际计算资源，缺证据时停在节点 |
| R041 | service_instance | RUNS_ON | container | N:1 / M:N | 拟增规则 | 条件 | 容器运行时。独立容器使用，容器自身作为实例时省略本跳 |
| R042 | container | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 容器运行时。按宿主和容器 ID，原 vserver/server 只作映射 |
| R043 | service_instance | RUNS_ON | host | N:1 / M:N | 154（209） | 条件 | 进程和主机注册。直接宿主路径，与节点或容器路径互斥 |
| R045 | host | RUNS_ON | host | N:1 / M:N | 149（0） | 条件 | 虚拟化或云放置事件。VM 或专属云实例 → 物理宿主。专属云需 dedicated_host_id，迁移按生效时间切换。共享云不得写本边 |
| R046 | host | DEPLOYED_TO | cluster | M:N / M:N | 151（0） | 条件 | 平台及调度清单。区分物理成员和虚机调度归属，记录角色。只从入边反查成员，集群归属不证明物理放置 |
| R047 | host | DEPLOYED_TO | platform | N:1 / M:N | 150（0） | 上下文 | 管理域与云 API。VM 可归属虚拟化、HCI 或私有云，云主机限公私云。普通物理机经集群关联，云物理机例外见主文 |
| R048 | cluster | DEPLOYED_TO | platform | N:1 / M:N | 152（0） | 上下文 | 管理域与云 API。每个主管理域角色最多一处。上层私有云使用底层集群另走 R129。失联不等于业务中断 |
| R049 | dcim_region | HAS_LOCATION | dcim_idc | 1:N / 1:N | 37（17） | 上下文 | DCIM。位置范围 |
| R050 | dcim_idc | HAS_LOCATION | dcim_server_room | 1:N / 1:N | 28（3） | 上下文 | DCIM。位置范围 |
| R051 | dcim_server_room | HAS_LOCATION | dcim_rack | 1:N / 1:N | 29（17） | 上下文 | DCIM。位置范围 |
| R052 | dcim_rack | HAS_LOCATION | host | 1:N / 1:N | 153（76） | 上下文 | 上架记录。仅物理设备，反查位置 |
| R058 | application_service | DEPENDS_ON | db_cluster | M:N / M:N | 拟增规则 | 条件 | 配置与访问证据。优先实际入口与集群，直连实例只适用于直连场景 |
| R059 | application_service | DEPENDS_ON | database | M:N / M:N | 162（0） | 条件 | 配置与访问证据。优先实际入口与集群，直连实例只适用于直连场景 |
| R060 | application_service | DEPENDS_ON | cache | M:N / M:N | 163（0） | 条件 | 配置与访问证据。优先实际入口与集群，直连实例只适用于直连场景 |
| R061 | application_service | DEPENDS_ON | message_queue | M:N / M:N | 164, 165（0） | 条件 | 配置与访问证据。优先实际入口与集群，直连实例只适用于直连场景 |
| R062 | service_instance | DEPENDS_ON | db_cluster | M:N / M:N | 拟增规则 | 条件 | 连接观测、配置。由旧 app_instance 映射并核实访问角色，保留多库 |
| R063 | db_cluster | CONTAINS | database | 1:N / 1:N | 53（90） | 聚合 | 数据库管理面。沿用现有包含规则，按角色、主备和仲裁计算，跨集群关系留在投影 |
| R064 | database | REPLICATES_TO | database | M:N / M:N | 178, 179（0） | 条件 | 复制拓扑。源向副本，按同步方式、角色和延迟判断 |
| R065 | database | RUNS_ON | host | N:1 / M:N | 172, 173（90） | 条件 | 平台与进程。自管实例采用直接放置，托管服务无此跳 |
| R066 | cache | RUNS_ON | host | N:1 / M:N | 174, 175（0） | 条件 | 平台与进程。自管实例采用直接放置，托管服务无此跳 |
| R067 | message_queue | RUNS_ON | host | N:1 / M:N | 176, 177（0） | 条件 | 平台与进程。自管实例采用直接放置，托管服务无此跳 |
| R068 | database | DEPLOYED_TO | platform | N:1 / M:N | 166, 167（0） | 条件 | 云服务 API。托管资源保留平台、区域和服务边界 |
| R069 | cache | DEPLOYED_TO | platform | N:1 / M:N | 168, 169（0） | 条件 | 云服务 API。托管资源保留平台、区域和服务边界 |
| R070 | message_queue | DEPLOYED_TO | platform | N:1 / M:N | 170, 171（0） | 条件 | 云服务 API。托管资源保留平台、区域和服务边界 |
| R082 | lb_cluster | HAS_MEMBER | lb_instance | 1:N / 1:N | 127（9） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R083 | lb_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R084 | api_gateway_cluster | HAS_MEMBER | api_gateway_instance | 1:N / 1:N | 131（0） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R085 | api_gateway_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R110 | host | DEPENDS_ON | storage_volume | M:N / M:N | 拟增规则 | 条件 | CSI 与挂载记录。共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| R111 | service_instance | DEPENDS_ON | storage_volume | M:N / M:N | 拟增规则 | 条件 | CSI 与挂载记录。共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| R112 | database | DEPENDS_ON | storage_volume | M:N / M:N | 拟增规则 | 条件 | CSI 与挂载记录。共享存储或 HCI 优先。核对挂载窗口、多路径、PVC 到卷的映射。同一卷只计一次 |
| R113 | team | MANAGES | business_service | M:N / M:N | 拟增规则 | 上下文 | 责任目录。按角色、时区、值班窗口解析，人员关系不传播 |
| R114 | team | MANAGES | application_service | M:N / M:N | 拟增规则 | 上下文 | 责任目录。按角色、时区、值班窗口解析，人员关系不传播 |
| R115 | team | MANAGES | deployment_group | M:N / M:N | 拟增规则 | 上下文 | 责任目录。按角色、时区、值班窗口解析，人员关系不传播 |
| R116 | team | MANAGES | db_cluster | M:N / M:N | 拟增规则 | 上下文 | 责任目录。按角色、时区、值班窗口解析，人员关系不传播 |
| R117 | team | MANAGES | host | M:N / M:N | 拟增规则 | 上下文 | 责任目录。按角色、时区、值班窗口解析，人员关系不传播 |
| R118 | sla | COVERS | business_service | M:N / M:N | 拟增规则 | 上下文 | 服务目录。原 service 的协议经确认后沿用 |
| R137 | storage_volume | DEPENDS_ON | storage_pool | M:N / M:N | 拟增规则 | 条件 | 存储控制器。卷实际后端。记录主从、分层或迁移和有效期，不将备用池故障外推 |
| R139 | storage_pool | DEPLOYED_TO | cluster | N:1 / M:N | 拟增规则 | 上下文 | HCI 管理面。原生池所属 HCI 集群。跨集群的外部池走 R140 |
| R140 | storage_pool | DEPLOYED_TO | platform | N:1 / M:N | 拟增规则 | 上下文 | 存储平台。独立管理域或托管池，缺少管理域时留空 |
| R163 | team | MANAGES | platform | M:N / M:N | 拟增规则 | 上下文 | 值班与资产目录。主责、协作和代班角色分开，按事件时刻解析 |
| R164 | team | MANAGES | cluster | M:N / M:N | 拟增规则 | 上下文 | 值班与资产目录。主责、协作和代班角色分开，按事件时刻解析 |
| R165 | team | MANAGES | storage_pool | M:N / M:N | 拟增规则 | 上下文 | 值班与资产目录。主责、协作和代班角色分开，按事件时刻解析 |

### P0 · 投影 · 30 项

| 编号 | 源模型 | 关系 | 目标模型 | 业务基数 / 主图基数 | 当前规则或建议 | 策略 | 证据与约束 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R006 | business_service | DEPENDS_ON | application_service | M:N / 不写主图 | 拟增投影 | 条件 | 业务负责人。每项业务操作标注强弱依赖、替代与时段，保留原 CONTAINS |
| R010 | business_service | USES | service_endpoint | M:N / 不写主图 | 拟增投影 | 条件 | 业务探测。业务入口及可用时段 |
| R017 | application_service | DEPENDS_ON | application_service | M:N / 不写主图 | 拟增投影 | 条件 | 依赖声明。与实际调用分开，角色与强弱按操作记录 |
| R018 | deployment_group | CALLS | deployment_group | M:N / 不写主图 | 拟增投影 | 条件 | Trace 与部署映射。只读明细，解决同服务蓝绿版本和跨站流量 |
| R031 | deployment_group | DEPENDS_ON | service_endpoint | M:N / 不写主图 | 拟增投影 | 条件 | 配置与流量。按消费角色和操作限定，防止反向路由造成模型环 |
| R032 | service_instance | DEPENDS_ON | service_endpoint | M:N / 不写主图 | 拟增投影 | 条件 | 配置与流量。按消费角色和操作限定，防止反向路由造成模型环 |
| R119 | monitor_target | MONITORS | host | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R120 | monitor_target | MONITORS | service_endpoint | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R121 | monitor_target | MONITORS | deployment_group | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R122 | monitor_target | MONITORS | service_instance | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R123 | monitor_target | MONITORS | database | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R124 | monitor_target | MONITORS | k8s_node | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R125 | monitor_target | MONITORS | application_service | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。所有目标类型合计一个主对象，保留采集端 |
| R126 | slo | MEASURES | business_service | N:1 / 不写主图 | 拟增投影 | 上下文 | SLI 规则。每目标一个责任范围，可从多条信号计算 |
| R127 | slo | MEASURES | application_service | N:1 / 不写主图 | 拟增投影 | 上下文 | SLI 规则。每目标一个责任范围，可从多条信号计算 |
| R128 | slo | MEASURES | service_endpoint | N:1 / 不写主图 | 拟增投影 | 上下文 | SLI 规则。每目标一个责任范围，可从多条信号计算 |
| R129 | platform | USES | cluster | M:N / 不写主图 | 拟增投影 | 上下文 | 私有云纳管记录。只读纳管边。底层集群归属见 R048，不能写反向默认规则 |
| R138 | storage_pool | DEPENDS_ON | host | M:N / 不写主图 | 拟增投影 | 聚合 | 存储控制器。仅物理贡献节点。区分存储、见证角色，先判仲裁、冗余和实际卷 I/O。该投影不写回主图 |
| R145 | service_instance | CALLS | service_instance | M:N / 不写主图 | 拟增投影 | 条件 | 双端 Trace 或网格。按源和目标副本代次、操作与时间窗解析。与 R016、R018 合并统计，缺少端点不猜测 |
| R146 | application_service | USES | service_endpoint | M:N / 不写主图 | 拟增投影 | 条件 | 客户端配置与访问日志。调用方使用的入口，区分声明、实际访问和降级路径 |
| R147 | service_endpoint | ROUTES_TO | application_service | M:N / 不写主图 | 拟增投影 | 条件 | 外部路由与探测。限外部或明确托管的逻辑服务。内部走 R023、R024，缺后端不能借该边跳过 |
| R150 | monitor_target | MONITORS | platform | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R151 | monitor_target | MONITORS | cluster | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R152 | monitor_target | MONITORS | storage_pool | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R153 | monitor_target | MONITORS | storage_volume | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R154 | monitor_target | MONITORS | db_cluster | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R155 | monitor_target | MONITORS | cache | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R156 | monitor_target | MONITORS | message_queue | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R157 | monitor_target | MONITORS | container | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R158 | monitor_target | MONITORS | k8s_workload | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |

### P1 · 主图 · 32 项

| 编号 | 源模型 | 关系 | 目标模型 | 业务基数 / 主图基数 | 当前规则或建议 | 策略 | 证据与约束 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R008 | business_service | CONTAINS | business_journey | 1:N / 1:N | 拟增规则 | 上下文 | 业务目录。按操作分解 |
| R044 | service_instance | RUNS_ON | app_mw_instance | N:1 / M:N | 拟增规则 | 条件 | 应用容器登记。共享运行时，避免重复直挂 |
| R053 | host | POWERED_BY | pdu | M:N / M:N | 拟增规则 | 聚合 | 电源端口记录。按 A/B 供电与共用上游聚合 |
| R054 | pdu | POWERED_BY | breaker | M:N / 1:1 | 63（30） | 聚合 | 配电图。核对现有 1:1 限制，扩展前单独审查 |
| R055 | breaker | POWERED_BY | ups | M:N / M:N | 62（96） | 聚合 | 配电图。旁路、断路器状态、支路 |
| R056 | breaker | POWERED_BY | power_source | M:N / M:N | 64（20） | 聚合 | 配电图。旁路、断路器状态、支路 |
| R057 | ups | POWERED_BY | power_source | M:N / M:N | 61（4） | 聚合 | 配电图。考虑电池续航和切换 |
| R074 | db_cluster | CONTAINS | logical_database | 1:N / 1:N | 拟增规则 | 上下文 | 数据库目录。集群或独立实例择一归属 |
| R075 | database | CONTAINS | logical_database | 1:N / 1:N | 拟增规则 | 上下文 | 数据库目录。集群或独立实例择一归属 |
| R076 | application_service | DEPENDS_ON | logical_database | M:N / M:N | 拟增规则 | 条件 | 数据访问清单。隔离到具体库 |
| R077 | message_queue | CONTAINS | message_topic | 1:N / 1:N | 拟增规则 | 上下文 | 消息平台。主题归属 |
| R086 | app_mw_cluster | HAS_MEMBER | app_mw_instance | 1:N / 1:N | 128（0） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R087 | app_mw_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R088 | aps_mw_cluster | HAS_MEMBER | aps_mw_instance | 1:N / 1:N | 129（18） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R089 | aps_mw_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R090 | data_mw_cluster | HAS_MEMBER | data_mw_instance | 1:N / 1:N | 132（0） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R091 | data_mw_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R092 | cache_mw_cluster | HAS_MEMBER | cache_mw_instance | 1:N / 1:N | 130（0） | 聚合 | 组件注册与探测。按角色与可用成员聚合，不按数量猜主备 |
| R093 | cache_mw_instance | RUNS_ON | host | N:1 / M:N | 拟增规则 | 条件 | 部署记录。仅自管主机实例，迁移旧虚机边 |
| R094 | application_service | DEPENDS_ON | aps_mw_cluster | M:N / M:N | 拟增规则 | 条件 | 配置、Trace。按实际调用角色和资源范围 |
| R095 | application_service | DEPENDS_ON | data_mw_cluster | M:N / M:N | 拟增规则 | 条件 | 配置、Trace。按实际调用角色和资源范围 |
| R096 | application_service | DEPENDS_ON | app_mw_cluster | M:N / M:N | 拟增规则 | 条件 | 配置、Trace。按实际调用角色和资源范围 |
| R101 | platform | CONTAINS | availability_zone | 1:N / 1:N | 拟增规则 | 上下文 | 云目录。账号及地域范围 |
| R102 | platform | CONTAINS | vpc | 1:N / 1:N | 拟增规则 | 上下文 | 云目录。账号及地域范围 |
| R103 | vpc | CONTAINS | ipam_subnet | 1:N / 1:N | 拟增规则 | 上下文 | 云网络与 IPAM。校验作用域，不重复创建地址 |
| R104 | ipam_scope | CONTAINS | ipam_subnet | M:N / M:N | 26（7） | 上下文 | IPAM。保留旧基数 |
| R105 | ipam_subnet | ALLOCATES | ipam_address | 1:N / 1:N | 25（471） | 上下文 | IPAM。分配与探测独立 |
| R108 | host | CONTAINS | NIC | 1:N / 1:N | 拟增规则 | 上下文 | 网卡目录。按当时挂载设备 |
| R130 | platform | CONTAINS | cloud_project | 1:N / 1:N | 拟增规则 | 上下文 | 项目目录。项目归属按管理域和版本核实，租户 ID 不直接继承 |
| R135 | resource_pool | DEPLOYED_TO | platform | N:1 / M:N | 拟增规则 | 上下文 | 管理域目录。资源池的主管理域，跨平台使用另存授权 |
| R141 | host | CONTAINS | harddisk | 1:N / 1:N | 拟增规则 | 上下文 | 硬件清单。限已确认的物理机与实际安装盘。热插拔按有效期 |
| R166 | application_service | DEPENDS_ON | cache_mw_cluster | M:N / M:N | 拟增规则 | 条件 | 缓存目录与访问证据。旧缓存集群路径，和 cache 身份核实后互斥计数 |

### P1 · 投影 · 32 项

| 编号 | 源模型 | 关系 | 目标模型 | 业务基数 / 主图基数 | 当前规则或建议 | 策略 | 证据与约束 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R007 | business_service | DEPENDS_ON | business_service | M:N / 不写主图 | 拟增投影 | 上下文 | 业务负责人。业务协作展示，不混入调用图 |
| R009 | business_journey | DEPENDS_ON | application_service | M:N / 不写主图 | 拟增投影 | 条件 | 业务负责人。步骤、顺序、降级条件 |
| R039 | cluster | CONTAINS | k8s_namespace | 1:N / 不写主图 | 拟增投影 | 上下文 | K8s API。按命名空间 UID |
| R040 | k8s_namespace | CONTAINS | k8s_workload | 1:N / 不写主图 | 拟增投影 | 上下文 | K8s API。通过作用域引用，避免模型环 |
| R071 | database | RUNS_ON | service_instance | M:N / 不写主图 | 拟增投影 | 条件 | 编排器、服务注册。容器化中间件的进程映射，避免模型环和故障重复 |
| R072 | cache | RUNS_ON | service_instance | M:N / 不写主图 | 拟增投影 | 条件 | 编排器、服务注册。容器化中间件的进程映射，避免模型环和故障重复 |
| R073 | message_queue | RUNS_ON | service_instance | M:N / 不写主图 | 拟增投影 | 条件 | 编排器、服务注册。容器化中间件的进程映射，避免模型环和故障重复 |
| R078 | application_service | PUBLISHES_TO | message_topic | M:N / 不写主图 | 拟增投影 | 条件 | 消息平台与埋点。生产确认及写入失败，同一服务可同时生产和消费 |
| R079 | application_service | PUBLISHES_TO | message_queue | M:N / 不写主图 | 拟增投影 | 条件 | 消息平台与埋点。生产确认及写入失败，同一服务可同时生产和消费 |
| R080 | application_service | SUBSCRIBES_TO | message_topic | M:N / 不写主图 | 拟增投影 | 条件 | 消息平台与埋点。消费组、积压与延迟，同一服务可同时生产和消费 |
| R081 | application_service | SUBSCRIBES_TO | message_queue | M:N / 不写主图 | 拟增投影 | 条件 | 消息平台与埋点。消费组、积压与延迟，同一服务可同时生产和消费 |
| R097 | host | DEPLOYED_TO | availability_zone | M:N / 不写主图 | 拟增投影 | 条件 | 资源放置清单。区分单区主机与多区托管资源 |
| R098 | database | DEPLOYED_TO | availability_zone | M:N / 不写主图 | 拟增投影 | 条件 | 资源放置清单。区分单区主机与多区托管资源 |
| R099 | cache | DEPLOYED_TO | availability_zone | M:N / 不写主图 | 拟增投影 | 条件 | 资源放置清单。区分单区主机与多区托管资源 |
| R100 | message_queue | DEPLOYED_TO | availability_zone | M:N / 不写主图 | 拟增投影 | 条件 | 资源放置清单。区分单区主机与多区托管资源 |
| R106 | ipam_address | ASSIGNED_TO | NIC | M:N / 不写主图 | 拟增投影 | 上下文 | 网卡与 VIP 台账。作用域与分配时间窗口 |
| R107 | ipam_address | ASSIGNED_TO | service_endpoint | M:N / 不写主图 | 拟增投影 | 上下文 | 网卡与 VIP 台账。作用域与分配时间窗口 |
| R109 | NIC | CONNECTS_TO | network_device | M:N / 不写主图 | 拟增投影 | 上下文 | LLDP 与端口。只提供邻接，路径冗余另算 |
| R131 | host | DEPLOYED_TO | cloud_project | N:1 / 不写主图 | 拟增投影 | 上下文 | 云项目清单。实际分配到的项目，按授权和生效时间查询 |
| R132 | cloud_project | USES | resource_pool | M:N / 不写主图 | 拟增投影 | 上下文 | 配额目录。允许使用的范围，不推断已分配资源 |
| R133 | resource_pool | USES | cluster | M:N / 不写主图 | 拟增投影 | 上下文 | 调度规则。允许放置的集群，防止与平台归属产生模型环 |
| R134 | host | DEPLOYED_TO | resource_pool | N:1 / 不写主图 | 拟增投影 | 上下文 | 调度与分配事件。按资源池用途和时间记录，只有实际调度才算归属 |
| R136 | cloud_project | USES | vpc | M:N / 不写主图 | 拟增投影 | 上下文 | 项目授权。共享 VPC 不等于网络可达，结合实际网卡与路由 |
| R142 | storage_pool | DEPENDS_ON | harddisk | M:N / 不写主图 | 拟增投影 | 聚合 | 存储成员清单。按介质、重建与冗余状态汇总，和节点角色去重 |
| R143 | storage_volume | DEPLOYED_TO | availability_zone | M:N / 不写主图 | 拟增投影 | 上下文 | 云盘 API。记录可用区和副本角色，区分跨区冗余 |
| R144 | storage_pool | DEPENDS_ON | network_device | M:N / 不写主图 | 拟增投影 | 聚合 | 存储网络路径。仅明确的存储网络路径，多路径合并后判定 |
| R148 | business_journey | USES | service_endpoint | M:N / 不写主图 | 拟增投影 | 条件 | 业务合成探测。操作粒度与入口对应，维护业务时间窗 |
| R149 | slo | MEASURES | business_journey | N:1 / 不写主图 | 拟增投影 | 上下文 | SLI 配置。关键操作单独计算目标与窗口 |
| R159 | monitor_target | MONITORS | network_device | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R160 | monitor_target | MONITORS | resource_pool | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R161 | monitor_target | MONITORS | cloud_project | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |
| R162 | monitor_target | MONITORS | message_topic | N:1 / 不写主图 | 拟增投影 | 上下文 | 监控发现。一个目标一个主对象，按来源与时间解析。控制面、数据面信号分开 |

## 4. 备份规则逐组处理

按源模型、关系词、目标模型合并 108 条规则为 100 组，共 3,745 条去重边。另有 #527（members MANAGES accounts）未匹配 #145 的供电语义，交账号负责人核准。

| 规则 ID | 源模型 | 类型 | 目标模型 | 基数 | 实例边 | 处理 |
| --- | --- | --- | --- | --- | --- | --- |
| 22 | server | CONTAINS | RAM | 1:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 23 | server | CONTAINS | harddisk | 1:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 24 | server | CONTAINS | NIC | 1:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 25 | ipam_subnet | ALLOCATES | ipam_address | 1:N | 471 | 见 R105 |
| 26 | ipam_scope | CONTAINS | ipam_subnet | M:N | 7 | 见 R104 |
| 27 | ipam_subnet | CONTAINS | ipam_subnet | 1:N | 0 | 保留专用关系，不自动传播 |
| 28 | dcim_idc | HAS_LOCATION | dcim_server_room | 1:N | 3 | 见 R050 |
| 29 | dcim_server_room | HAS_LOCATION | dcim_rack | 1:N | 17 | 见 R051 |
| 30 | dcim_rack | HAS_LOCATION | server | 1:N | 76 | 兼容旧链，按确认映射投影，保留证据 |
| 31 | dcim_server_room | HAS_LOCATION | circuit | 1:N | 0 | 保留专用关系，不自动传播 |
| 32 | dcim_rack | HAS_LOCATION | switch | 1:N | 0 | 保留专用关系，不自动传播 |
| 33 | dcim_rack | HAS_LOCATION | router | 1:N | 0 | 保留专用关系，不自动传播 |
| 34 | dcim_rack | HAS_LOCATION | firewall | 1:N | 0 | 保留专用关系，不自动传播 |
| 35 | dcim_rack | HAS_LOCATION | bigip | 1:N | 0 | 保留专用关系，不自动传播 |
| 36 | dcim_rack | HAS_LOCATION | fc_switch | 1:N | 0 | 保留专用关系，不自动传播 |
| 37 | dcim_region | HAS_LOCATION | dcim_idc | 1:N | 17 | 见 R049 |
| 38 | database | RUNS_ON | server | M:N | 3 | 兼容旧链，按确认映射投影，保留证据 |
| 42 | organization | HAS_BELONGING | department | 1:N | 30 | 保留专用关系，不自动传播 |
| 43 | department | HAS_BELONGING | team | 1:N | 120 | 绑定属性异常，保留原边并查来源 |
| 44 | team | HAS_MEMBER | members | 1:N | 38 | 绑定属性异常，保留原边并查来源 |
| 45 | department | HAS_MEMBER | members | 1:N | 1 | 保留专用关系，不自动传播 |
| 49 | members | MANAGES | apple_profiles | 1:N | 1 | 保留专用关系，不自动传播 |
| 50 | members | MANAGES | certificate | 1:N | 9 | 保留专用关系，不自动传播 |
| 52 | members | MANAGES | vserver | M:N | 227 | 绑定属性异常，保留原边并查来源 |
| 53 | db_cluster | CONTAINS | database | 1:N | 90 | 见 R063 |
| 59 | domain | HAS_BELONGING | dns_record | 1:N | 2 | 见 R019 |
| 61 | ups | POWERED_BY | power_source | M:N | 4 | 见 R057 |
| 62 | breaker | POWERED_BY | ups | M:N | 96 | 见 R055 |
| 63 | pdu | POWERED_BY | breaker | 1:1 | 30 | 见 R054 |
| 64 | breaker | POWERED_BY | power_source | M:N | 20 | 见 R056 |
| 66 | dcim_rack | POWERED_BY | pdu | M:N | 31 | 机柜供电作为候选范围，追补设备端口 |
| 67 | dcim_server_room | HAS_LOCATION | power_source | 1:N | 2 | 保留专用关系，不自动传播 |
| 68 | dcim_server_room | HAS_LOCATION | ups | 1:N | 2 | 保留专用关系，不自动传播 |
| 69 | dcim_server_room | HAS_LOCATION | breaker | 1:N | 68 | 保留专用关系，不自动传播 |
| 78 | members | MANAGES | application | M:N | 148 | 兼容旧链，按确认映射投影，保留证据 |
| 81 | members | MANAGES | product | 1:N | 68 | 保留专用关系，不自动传播 |
| 83 | biz | HAS_BELONGING | product_line | 1:N | 17 | 见 R001 |
| 84 | product_line | HAS_BELONGING | product | 1:N | 68 | 见 R002 |
| 85 | members | MANAGES | postgresql | M:N | 1 | 保留专用关系，不自动传播 |
| 86 | product | HAS_BELONGING | service | 1:N | 148 | 兼容旧链，按确认映射投影，保留证据 |
| 88 | application | CONTAINS | module | 1:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 89 | members | MANAGES | server | 1:N | 10 | 兼容旧链，按确认映射投影，保留证据 |
| 91 | sla | COVERS | service | 1:N | 145 | 兼容旧链，按确认映射投影，保留证据 |
| 95 | members | MANAGES | service | M:N | 146 | 兼容旧链，按确认映射投影，保留证据 |
| 101 | product_team | MANAGES | product | 1:N | 67 | 保留专用关系，不自动传播 |
| 105 | service | DEPENDS_ON | application | M:N | 176 | 兼容旧链，按确认映射投影，保留证据 |
| 109 | application | CONTAINS | app_cluster | 1:N | 167 | 兼容旧链，按确认映射投影，保留证据 |
| 110 | app_cluster | HAS_MEMBER | app_instance | 1:N | 216 | 兼容旧链，按确认映射投影，保留证据 |
| 111 | app_instance | DEPENDS_ON | db_cluster | M:N | 120 | 兼容旧链，按确认映射投影，保留证据 |
| 113 | database | RUNS_ON | vserver | M:N | 87 | 兼容旧链，按确认映射投影，保留证据 |
| 116 | app_instance | RUNS_ON | vserver | M:N | 200 | 兼容旧链，按确认映射投影，保留证据 |
| 118 | app_instance | RUNS_ON | container | M:N | 10 | 兼容旧链，按确认映射投影，保留证据 |
| 120 | container | RUNS_ON | vserver | M:N | 11 | 兼容旧链，按确认映射投影，保留证据 |
| 121 | container | RUNS_ON | server | M:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 122 | app_instance | RUNS_ON | server | M:N | 9 | 兼容旧链，按确认映射投影，保留证据 |
| 124 | application | HAS_BELONGING | accounts | M:N | 1 | 兼容旧链，按确认映射投影，保留证据 |
| 125 | application | HAS_BELONGING | certificate | M:N | 19 | 兼容旧链，按确认映射投影，保留证据 |
| 126 | application | HAS_BELONGING | apple_profiles | M:N | 19 | 兼容旧链，按确认映射投影，保留证据 |
| 127 | lb_cluster | HAS_MEMBER | lb_instance | 1:N | 9 | 见 R082 |
| 128 | app_mw_cluster | HAS_MEMBER | app_mw_instance | 1:N | 0 | 见 R086 |
| 129 | aps_mw_cluster | HAS_MEMBER | aps_mw_instance | 1:N | 18 | 见 R088 |
| 130 | cache_mw_cluster | HAS_MEMBER | cache_mw_instance | 1:N | 0 | 见 R092 |
| 131 | api_gateway_cluster | HAS_MEMBER | api_gateway_instance | 1:N | 0 | 见 R084 |
| 132 | data_mw_cluster | HAS_MEMBER | data_mw_instance | 1:N | 0 | 见 R090 |
| 133 | lb_instance | RUNS_ON | vserver | M:N | 9 | 兼容旧链，按确认映射投影，保留证据 |
| 134 | app_mw_instance | RUNS_ON | vserver | M:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 135 | aps_mw_instance | RUNS_ON | vserver | M:N | 18 | 兼容旧链，按确认映射投影，保留证据 |
| 136 | cache_mw_instance | RUNS_ON | vserver | M:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 137 | api_gateway_instance | RUNS_ON | vserver | M:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 138 | data_mw_instance | RUNS_ON | vserver | M:N | 0 | 兼容旧链，按确认映射投影，保留证据 |
| 139 | application | HAS_BELONGING | env_monitor | M:N | 4 | 兼容旧链，按确认映射投影，保留证据 |
| 140 | application | HAS_BELONGING | circuit | M:N | 4 | 兼容旧链，按确认映射投影，保留证据 |
| 143 | service | CONNECTS_TO | service | M:N | 3 | 仅作邻接，不作为调用或确定故障证据 |
| 145 | members | POWERED_BY | accounts | M:N | 0 | 停用错误供电语义，保全边 #527 并单独核定 MANAGES |
| 146 | business_service | CONTAINS | application_service | 1:N | 87 | 见 R005 |
| 147 | application_service | HAS_INSTANCE | service_instance | 1:N | 0 | 见 R013 |
| 148 | application_service | CALLS | application_service | M:N | 0 | 见 R016 |
| 149 | host | RUNS_ON | host | M:N | 0 | 见 R045 |
| 150 | host | DEPLOYED_TO | platform | M:N | 0 | 见 R047 |
| 151 | host | DEPLOYED_TO | cluster | M:N | 0 | 见 R046 |
| 152 | cluster | DEPLOYED_TO | platform | M:N | 0 | 见 R048 |
| 153 | dcim_rack | HAS_LOCATION | host | 1:N | 76 | 见 R052 |
| 154 | service_instance | RUNS_ON | host | M:N | 209 | 见 R043 |
| 155 | application_service | DEPLOYED_TO | platform | M:N | 0 | 见 R014 |
| 156 | application_service | DEPLOYED_TO | cluster | M:N | 0 | 见 R015 |
| 157 | k8s_node | DEPLOYED_TO | cluster | M:N | 0 | 见 R036 |
| 158 | k8s_node | RUNS_ON | host | M:N | 0 | 见 R038 |
| 159 | service_instance | RUNS_ON | k8s_node | M:N | 0 | 见 R037 |
| 160 | k8s_workload | DEPLOYED_TO | cluster | M:N | 0 | 见 R035 |
| 161 | k8s_workload | HAS_INSTANCE | service_instance | 1:N | 0 | 见 R034 |
| 162 | application_service | DEPENDS_ON | database | M:N | 0 | 见 R059 |
| 163 | application_service | DEPENDS_ON | cache | M:N | 0 | 见 R060 |
| 164, 165 | application_service | DEPENDS_ON | message_queue | M:N | 0 | 重复规则先裁决，见 R061 |
| 166, 167 | database | DEPLOYED_TO | platform | M:N | 0 | 重复规则先裁决，见 R068 |
| 168, 169 | cache | DEPLOYED_TO | platform | M:N | 0 | 重复规则先裁决，见 R069 |
| 170, 171 | message_queue | DEPLOYED_TO | platform | M:N | 0 | 重复规则先裁决，见 R070 |
| 172, 173 | database | RUNS_ON | host | M:N | 90 | 重复规则先裁决，见 R065 |
| 174, 175 | cache | RUNS_ON | host | M:N | 0 | 重复规则先裁决，见 R066 |
| 176, 177 | message_queue | RUNS_ON | host | M:N | 0 | 重复规则先裁决，见 R067 |
| 178, 179 | database | REPLICATES_TO | database | M:N | 0 | 重复规则先裁决，见 R064 |
