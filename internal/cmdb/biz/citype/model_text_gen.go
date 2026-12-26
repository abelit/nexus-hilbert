// Code generated from model-relations.json by verify_design.py. DO NOT EDIT.

package citype

// ModelTextDefaults returns the catalog text for an exact, case-sensitive model code.
func ModelTextDefaults(name string) (definition, description string) {
	switch name {
	case "NIC":
		return "一块由设备或虚拟化平台识别的网络接口。", "按设备范围和接口 ID 核准挂载及地址窗口。MAC 地址复用时保留来源范围。"
	case "RAM":
		return "一个可独立盘点的内存部件。", "使用硬件清单和插槽记录定位。容量总量仍保留在主机上。"
	case "accounts":
		return "一个按系统作用域登记的运维账号对象。", "用于责任和权限核查。仅存受控身份引用，禁止将口令纳入模型说明或推理上下文。"
	case "api_gateway_cluster":
		return "协同处理 API 请求的一组网关实例。", "用网关控制面确认成员与转发规则，面向调用方的路径由端点表示。"
	case "api_gateway_instance":
		return "一个可独立观测和处置的网关运行成员。", "核对运行代次、实际宿主和接流状态，按集群有效成员聚合。"
	case "app_cluster":
		return "旧应用台账中登记的一组部署实例。", "按环境、站点、发布单元复核成员。混合部署需拆分到多个部署组。"
	case "app_instance":
		return "旧应用台账中标记的一份应用运行记录。", "通过历史映射核实新服务实例，保留原容器、宿主和数据库依赖作为证据。"
	case "app_mw_cluster":
		return "共同承载业务应用的一组应用服务器运行时。", "用于共享应用容器或 JVM 集群。与操作系统容器分开取证。"
	case "app_mw_instance":
		return "一个能够承载多个应用组件的应用服务器运行时。", "用运行时登记和进程定位宿主，按应用实际部署关系追踪业务副本。"
	case "apple_profiles":
		return "一条与应用签名或分发相关的苹果描述文件记录。", "核实应用范围、有效期和维护责任。只展示授权元数据。"
	case "application":
		return "一个由研发或运维团队管理的软件应用资产。", "按应用登记号认领。同一应用可提供多个独立部署的逻辑服务。"
	case "application_service":
		return "由应用或外部提供方独立提供的一项逻辑技术能力。", "以服务代码和命名空间区分服务。多站点部署沿用服务身份，部署组承载运行差异。"
	case "aps_mw_cluster":
		return "共同提供应用支持功能的一组中间件成员。", "核实组件用途及服务发现配置，依据实际访问角色判断应用依赖。"
	case "aps_mw_instance":
		return "一个独立部署的应用支持中间件成员。", "通过组件注册记录与宿主核实运行状态，区分同一主机的多个成员。"
	case "base_extend_model":
		return "供多类资产继承通用扩展字段的模板。", "只传递经过核实的字段约定，实例应使用对应业务类型。"
	case "base_extend_model_with_monitor":
		return "包含扩展字段和监控参数的继承模板。", "用于复用监控配置。配置存在不证明采集链路已经生效。"
	case "base_model":
		return "存放通用基础属性的模型模板。", "作为字段继承来源，避免把基类当作具体资产计入影响面。"
	case "base_model_with_monitor":
		return "包含基础属性及监控参数的模型模板。", "继承监控字段后仍需核实监控目标和对象身份。"
	case "bigip":
		return "旧 F5 台账中的一个设备或管理对象。", "核实物理或虚拟设备身份，另行关联虚拟服务、监听器与后端池。"
	case "biz":
		return "一条记录代表按业务能力划分的管理范围。", "用业务目录核对边界，按域汇总产品线。域内产品可以使用其他域提供的服务。"
	case "breaker":
		return "配电链路中一个可独立控制的开关。", "根据配电图和现场回路确认上下游，核实旁路和双路供电。"
	case "business_service":
		return "一项能对业务用户承诺服务质量的能力。", "记录业务对象、关键操作与服务时段。通过业务依赖确认实际使用的应用服务，按操作 SLI 判断是否受损。"
	case "cache":
		return "一个具有独立服务身份的缓存资源。", "区分托管、自建及容器化部署。记录失效后的回源、降级和共享范围。"
	case "cache_mw_cluster":
		return "旧平台中的一组缓存中间件成员。", "核实对外地址、键空间和管理域。映射统一缓存资源后只计算一次影响。"
	case "cache_mw_instance":
		return "旧缓存集群中的一个运行成员。", "按实例 ID、分片和角色核对故障转移，保留旧接入来源。"
	case "certificate":
		return "一个可独立轮换的证书版本。", "通过指纹、有效期和监听器绑定定位使用范围。仅保存公开元数据和受控引用。"
	case "circuit":
		return "一条可独立交付和监测的通信线路。", "按运营商线路号和两端交付点识别，确认主备路由后再估算影响。"
	case "clickhouse":
		return "按原有 ClickHouse 类型登记的数据库对象。", "核实集群、分片和副本粒度后关联数据库实例。集群地址不能代替每个副本。"
	case "cluster":
		return "一个拥有独立成员清单和调度或容错边界的资源集合。", "按管理域、集群原生 ID 与类型识别。虚拟化、HCI 和 K8s 集群可叠加，区分计算、存储和见证角色。"
	case "container":
		return "容器运行时创建的一个隔离执行单元。", "以运行时 ID、宿主和代次认领。独立容器可建档，短寿命 Pod 内的容器优先保留运行明细。"
	case "data_mw_cluster":
		return "共同执行数据集成或处理任务的一组中间件成员。", "依据任务分配、处理时限和积压判断故障范围，避免把单个任务失败扩大到整个集群。"
	case "data_mw_instance":
		return "一个可独立调度或监控的数据处理成员。", "以运行注册信息确认宿主与任务角色，关联所在处理集群。"
	case "database":
		return "一个有独立身份和健康状态的数据库实例。", "以数据库管理面或运行证据区分实例。逻辑库、集群及读写地址分别建模。"
	case "datacenter":
		return "旧数据中心分类下的基础模型。", "核实继承关系及实际粒度，真实站点优先沿用 dcim_idc。"
	case "db_cluster":
		return "按复制、选举、分片或故障切换策略协同的一组数据库实例。", "核对数据角色、实际路由和切换记录。集群全部成员不一定都接受当前请求。"
	case "db_config":
		return "与数据库运行有关的一份配置记录。", "记录配置类型、版本和生效对象的受控引用。避免写入连接密码和配置原文。"
	case "dcim_idc":
		return "一个具有明确物理边界的数据中心站点。", "通过设施目录关联机房。与云平台区域或可用区分别管理。"
	case "dcim_rack":
		return "机房内一个具有独立标识的机柜。", "按机房和柜号核准实际上架设备及供电。虚机位置从宿主反查。"
	case "dcim_region":
		return "设施管理目录中的一个地理区域。", "用于按区域汇总数据中心。不能据此推断所有机房共用网络或电源。"
	case "dcim_server_room":
		return "数据中心内一个可独立定位的设备房间。", "核对站点、房间编号、机柜和环境测点，保留物理位置边界。"
	case "demo":
		return "用途待确认的 demo 历史记录。", "先查创建用途和现存引用，经负责人核准后决定是否纳管。"
	case "demo111":
		return "用途待确认的 demo111 历史记录。", "区分演示对象和实际服务，保留原有 ID 供引用核查。"
	case "demo111_call_demo111":
		return "名称含调用含义、尚待确认来源的历史对象。", "核查两端身份和调用证据。名称中的 call 不能据以生成 CALLS。"
	case "demoserver":
		return "待确认粒度与来源的 demoserver 历史模型。", "复核是否仅用于演示，未确认时不承担主机身份。"
	case "department":
		return "组织内承担正式管理职责的一个部门。", "来自组织目录，部门归属不能直接代替故障当班安排。"
	case "dns_record":
		return "某个 DNS 视图内由名称、类型和记录集身份确定的解析条目。", "记录目标、权重、TTL 和生效范围。区分内外网视图，解析结果不能证明实际接流。"
	case "docker":
		return "旧 Docker 台账中的一条运行对象记录。", "先判断来源代表容器、运行时还是宿主。仅将已确认的容器映射到 container。"
	case "domain":
		return "由责任方管理的一个域名。", "规范化域名后关联解析记录，区分域名归属、解析和入口路由。"
	case "duty_members":
		return "一条值班人员及其岗位分配记录。", "根据班表、替班和生效时间匹配事件时刻的人员，人员主档另行维护。"
	case "duty_schedule":
		return "一份按时间组织的值班安排。", "核实时区、岗位、交接和代班规则。多份班表冲突时返回待确认。"
	case "env_monitor":
		return "一个监测机房环境状态的测点或监控设备。", "登记实际覆盖的空间与指标来源，区分传感器失联和环境异常。"
	case "fc_switch":
		return "存储网络中的一台光纤通道交换设备。", "核实交换域、端口及多路径状态。单条链路告警需与存储 I/O 对照。"
	case "firewall":
		return "一台或一个可独立运维的防火墙设备。", "按管理域核对设备和高可用成员。只有生效策略与实际路径能证明流量受阻。"
	case "harddisk":
		return "一块可独立定位的物理磁盘。", "用序列号、槽位和设备清单确认所属主机及存储池角色，逻辑卷单独记录。"
	case "hello1111":
		return "待确认业务边界的 hello1111 历史记录。", "确认创建者、数据来源和依赖后再决定类型与保留策略。"
	case "host":
		return "一台可独立识别并承载运行负载的物理机、虚拟机或云实例。", "同一资源可有多个来源身份。按主机类型、租用形式和有效期确认宿主。HCI 节点兼任计算和存储时仍用同一记录。"
	case "ipam":
		return "IP 地址管理类对象共享的基础模型。", "子网、地址和作用域分别按具体模型维护，基类不作为运行端点。"
	case "ipam_address":
		return "某个地址作用域内的一条 IP 地址记录。", "按地址空间和有效期追踪分配历史。重叠地址或漂移 VIP 不能单独标识主机。"
	case "ipam_scope":
		return "定义地址唯一性范围的一个 IPAM 地址空间。", "用于区分网络域中的重叠地址，按已确认映射关联云网络。"
	case "ipam_subnet":
		return "一个地址空间内可管理的网络前缀。", "以网络作用域和前缀确定地址分配范围。实际连通性另查路由和策略。"
	case "k8s_cluster":
		return "Kubernetes 集群对象，作为 K8s 节点与工作负载的归属集群。", "按集群 UID、来源管理域和来源身份识别。k8s_node 与 k8s_workload 通过 DEPLOYED_TO 指向本模型，成员通过入边反查，不再映射到通用 cluster。"
	case "k8s_node":
		return "Kubernetes 注册的一个节点对象。", "用集群 UID、节点 UID 识别。通过 provider_id 或已核准的映射找到实际主机。"
	case "k8s_workload":
		return "Kubernetes 集群中负责创建或管理业务副本的工作负载对象。", "用集群、命名空间和控制器 UID 识别。沿控制器引用查 Pod，副本以 Pod UID 与组件区分。"
	case "kubernetes":
		return "历史 Kubernetes 技术分类下的管理对象。", "先核实对象粒度和来源。集群、工作负载与节点分别映射，禁止按名称合并。"
	case "lb_cluster":
		return "共同提供流量分配能力的一组负载均衡成员。", "按实际成员和高可用策略判断剩余能力。虚拟地址与端口组合归访问端点。"
	case "lb_instance":
		return "负载均衡资源中的一个独立运行成员。", "用管理清单和健康检查确认活动角色，主备切换后保留历史。"
	case "load_balance":
		return "旧负载均衡设备台账中的一个对象。", "核实设备、实例和逻辑入口的层级，设备故障结合活动后端与冗余判断。"
	case "members":
		return "一个经组织身份确认的人员对象。", "按授权引用人员目录，区分人员、所属团队和值班角色。"
	case "message_queue":
		return "一个向生产者和消费者提供消息传输能力的服务资源。", "核实消息平台的服务边界，细分到主题或队列时分别记录生产、订阅及确认语义。"
	case "module":
		return "应用内一个有明确边界的软件模块。", "以研发目录为准。只有具备独立运行和调用证据的模块才映射为应用服务。"
	case "mongo":
		return "按旧 Mongo 类型登记的文档数据库对象。", "核实副本集、分片与进程身份，将访问入口和真实成员分开。"
	case "myserver":
		return "待确认资源归属的 myserver 历史记录。", "先核实设备身份和来源，再决定是否与统一主机建立映射。"
	case "mysql":
		return "按旧 MySQL 类型登记的数据库对象。", "核实实例、集群及库名粒度。按读写入口和切换记录确认影响。"
	case "network_device":
		return "一台可独立管理的物理或虚拟网络设备。", "记录设备角色、接口、管理域和冗余关系。网络邻接不等于应用调用。"
	case "newserver":
		return "待确认生命周期的 newserver 历史记录。", "核查是否与旧服务器台账重叠，不通过名称自动绑定。"
	case "opsinfo":
		return "一项资产或服务的维保记录。", "用于确认合同期限、支持范围和升级渠道，不用于运行依赖传播。"
	case "oracle":
		return "按旧 Oracle 类型登记的数据库对象。", "区分实例、数据库服务和逻辑库。保留共享部署与集群成员的关联。"
	case "organization":
		return "企业目录中的一个组织主体。", "归集部门与组织职责。资源访问权限按授权体系独立校验。"
	case "panserver":
		return "待核实管理范围的 panserver 历史记录。", "逐项确认对象类型、来源及业务用途，保留复核前的引用。"
	case "pdu":
		return "一台向机柜设备提供电力的配电单元。", "按插座、供电分支和上游回路定位实际设备，复核同源风险。"
	case "platform":
		return "一个拥有独立资源标识范围和管理接口的基础设施管理域。", "按管理域原生 ID 和来源范围识别。私有云可以纳管虚拟化或 HCI 集群。控制面失联时单独核查业务可用性。"
	case "postgresql":
		return "按旧 PostgreSQL 类型登记的数据库对象。", "核对实例身份和复制角色，同一实例中的业务库按需要单独建模。"
	case "power_source":
		return "配电图中的一个供电来源。", "用于追溯供电路径是否独立，切换时结合电源状态和切换记录。"
	case "product":
		return "一个独立管理和交付的业务产品。", "按产品代码关联业务服务。不同产品共享能力时保留多项使用关系。"
	case "product_line":
		return "按产品战略或职责组织的一组产品。", "由产品目录确定归属。用于汇总业务覆盖面，不作为部署边界。"
	case "product_team":
		return "旧目录中与产品线关联的一组责任人。", "核实当前团队及负责的产品范围，映射后保留历史职责。"
	case "redis":
		return "按旧 Redis 类型登记的服务对象。", "先确认缓存、数据存储或消息用途，再选择目标模型。保持分片和主从证据。"
	case "resource_category":
		return "服务目录中的一个资源分类。", "用于查找申请项目，分类变更不改变底层资产身份。"
	case "router":
		return "一个承担三层转发的路由设备对象。", "核实路由域和事件时刻的转发路径。仅配置路由不证明命中。"
	case "server":
		return "旧硬件台账中的一台物理服务器。", "对照序列号、机柜和管理域核准物理主机身份。仅凭机位不能推断虚机放置。"
	case "service":
		return "旧服务台账中的一项服务记录。", "核实其承诺对象、SLA 和提供方后，再映射到业务服务、应用服务或申请目录。"
	case "service_catalog":
		return "一项可以申请或交付的目录条目。", "由服务目录维护申请条件和交付范围，运行实例另行登记。"
	case "service_instance":
		return "某个应用服务的一份可独立定位的运行副本。", "按来源、组件和运行代次区分重建。直接承载只选进程宿主、节点、容器或应用运行时之一。"
	case "service_link":
		return "一次归集后可追溯来源的服务连接线索。", "以采集来源和时间窗复核两端。只有连接信息时保留线索，不推断调用方向。"
	case "sla":
		return "供需双方约定的一份服务等级协议。", "定义覆盖时段、服务对象和承诺范围。业务目标由 SLO 量化，实际表现由 SLI 提供。"
	case "switch":
		return "一个承担网络交换功能的设备对象。", "按设备身份核实接口、堆叠和链路聚合，避免把单端口故障视作整机故障。"
	case "team":
		return "对一组资源或服务承担明确职能的工作团队。", "按责任目录区分主责、协作和值班角色。由事件时间解析联系人。"
	case "ups":
		return "一套能独立监测和切换的不间断电源设备。", "核实负载、供电分支、旁路与续航状态，判断后续设备的断电风险。"
	case "virtual_platform":
		return "历史虚拟化、私有云或超融合平台台账中的一个管理对象。", "核实管理范围、平台原生 ID 及重复登记。区分管理平台、集群和独立资源池。"
	case "vmware":
		return "旧 VMware 专用台账中的一条管理对象记录。", "核实对象指向管理域还是节点，沿用已确认的平台映射并保留监控引用。"
	case "vserver":
		return "旧虚机台账中的一台虚拟服务器。", "将旧编码与管理面原生身份核对，按调度记录还原历史宿主。"
	}
	return "", ""
}
