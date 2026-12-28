# CMDB 主机、平台与 AIOps 拓扑模型设计

日期：2026-12-23
状态：草案（待评审）
修订：2026-12-23 补充主机种类判定顺序、`tenancy` 与分类证据、`hypervisor_type` 与 `platform` 关系、私有云/嵌套虚拟化边界及只读摘要字段约束；补充集群/Kubernetes、服务与依赖层模型、完整关系清单、强约束及禁止建模边界；补充可观测性身份解析、影响面查询契约、时效与生命周期、故障域、双图融合及数据质量/权限/容量要求
范围：`internal/cmdb` 模型/属性/关系、AIOps 消费语义与监控关联设计
关联：[RFC-011](../rfc/RFC-011-cmdb-service-layer-model.md)、[RFC-012](../rfc/RFC-012-infra-cmdb-controlled-projection.md)、[M0 契约决策](cmdb-host-platform-m0-decisions.md)、[关系来源与证据](cmdb-relation-provenance.md)、[关系方向映射](cmdb-relation-direction-mapping.md)、[AIOps 拓扑入口](aiops-topology-entries.md)

## 背景与问题

AIOps 需要把主机、虚拟化平台、宿主物理机、机柜/IDC、业务服务连成一张可遍历、可解释的图。当前 CMDB 已具备关系词表和部分基础设施模型，但生产只读盘点（2026-12-23）显示主机语义仍然分散：

- 生产有 95 个 CI 模型，`server`（物理机）78 条、`vserver`（虚拟机）303 条、`host`（主机）仅 1 条；
- `host` 是 RFC-012 的投影锚点，14 个属性全部为 `source_owned`，没有 `host_kind`、负责人、关键级别等治理字段，且没有关系规则；
- `server` 61 个属性、`vserver` 59 个属性，二者均未继承 `base_model`，唯一键均为 `uuid`，字段命名和类型不一致；
- `vserver` 的 `host_ip` 填充 0/303、`host_name` 1/303、`vserver_type` 0/303，模型规则中也没有 `vserver -> server` 的 `RUNS_ON`；物理宿主故障无法推导虚拟机影响面；
- `virtual_platform` 7 条、`vmware` 1 条，缺少统一的平台模型与主机—平台关系；
- `k8s_cluster`/`k8s_node` 均 0 实例；新三层服务模型已生成但治理字段大量为空；
- 现有服务层关系只声明了 `CONTAINS`、`HAS_INSTANCE`、`CALLS`，`RUNS_ON`、`DEPLOYED_TO` 以及集群/Kubernetes、数据库/缓存/消息队列依赖关系尚未形成闭环。

因此需要设计统一的 **host 模型**、**platform 模型**，以及与之配套的 **cluster/Kubernetes、服务与依赖层模型和关系**，明确：

1. 主机是物理机、虚拟机还是云主机；
2. 主机来自哪个平台（公有云、私有云、虚拟化、超融合或物理机）；
3. 虚拟机的具体物理宿主是谁，以及该关系如何参与 AIOps 影响传播；
4. 集群、Kubernetes 节点和服务实例如何挂接到主机与平台；
5. 应用服务如何通过调用、部署、实例和依赖关系形成可解释的 RCA 和业务影响上卷链路。

## 目标

- 用单一 `host` 模型统一表达物理机、虚拟机和云主机，保留子类差异；
- 用 `platform` 模型统一表达公有云、私有云、虚拟化平台、超融合平台；物理机通过位置和属性表达，不强行伪造平台；
- 统一集群/Kubernetes 模型和层级，保持 `k8s_node` 等独立 CI 通过关系挂接到 `host`；
- 复用三层服务模型，补齐实例、应用、业务和数据库/缓存/消息队列依赖关系；
- 通过类型化关系表达主机与平台、集群、虚拟宿主、K8s 节点、机柜/IDC 和服务依赖拓扑；
- 通过外部身份映射确定“来自哪个平台/来源系统”，禁止用主机名、IP、模型名猜测；
- 为 AIOps 影响面、告警定位、监控路由和 RCA 提供稳定字段与遍历语义；
- 定义所有 AIOps 核心模型的公共属性契约、数据质量指标和禁止建模边界；
- 定义可观测性身份解析和监控/告警/日志/Trace 绑定契约；
- 定义影响面查询与推理契约，明确多跳、排序、去重、置信度、截断和性能边界；
- 定义证据优先级、数据时效、stale/TTL 生命周期和冲突处理规则；
- 定义故障域模型以及 CMDB 图与 manager 拓扑的映射和融合边界；
- 补充数据质量、权限/多租户、容量和 schema 演进的非功能要求；
- 所有模型字段带明确所有权（curated / source_owned / observed / system）与证据。

## 非目标

- 不把集群、机柜、RAM/硬盘/网卡组件模型、服务实例、运行态指标并入 `host`；
- 不把 K8s 节点、Pod、容器和主机合成一个模型；
- 不把告警、事件、指标、Pod Event、维护窗口或变更记录建成 CMDB CI 模型；
- 不用主机名、IP、实例名等模糊匹配替代确定性外部身份解析；
- 不把 RDS、Redis、MQ 等托管服务伪装成 `host`；
- 不给每种云厂商、虚拟化产品、HCI 产品各建一个主机模型；
- 不把公有云主机强行关联到未知的物理宿主；
- 不在本设计中引入图数据库、运行时监控数据或新的同步框架；
- 不把 `server`/`vserver` 原地重命名或直接硬删除；
- 不改变现有关系类型的方向约定；如需扩展词表语义，先走 topocortex/关系词表评审。

## 核心设计

### 两个维度，一条来源链

主机归属必须区分两个正交维度：

| 维度 | 承载位置 | 取值 | 回答的问题 |
|---|---|---|---|
| 主机种类 | `host.host_kind`（必填枚举） | `physical_server` / `virtual_machine` / `cloud_instance` | 它是物理机、虚拟机还是云主机 |
| 平台类型 | `platform.platform_type`（必填枚举） | `bare_metal` / `virtualization` / `hci` / `private_cloud` / `public_cloud` / `other` | 它来自哪类平台/部署形态 |

`cloud_instance` 属于虚拟类别，但保留云厂商、账号、地域和实例 ID 语义；AIOps 判断“虚拟主机”时使用 `host_kind IN ('virtual_machine','cloud_instance')`。物理机可以是虚拟化/HCI 平台中的物理节点，此时它仍是 `physical_server`，同时通过平台成员关系关联平台。

来源链统一表达为：

```text
云主机（cloud_instance）        --DEPLOYED_TO--> 平台（public_cloud/private_cloud）
虚拟机（virtual_machine）        --DEPLOYED_TO--> 平台（virtualization/hci/private_cloud）
虚拟机（virtual_machine）        --RUNS_ON-->     物理机（physical_server）
平台 / 集群                      <--DEPLOYED_TO-- 主机（成员按入边读取；传播关系）
机柜                             --HAS_LOCATION--> 物理机（不传播）
```

根因/影响传播方向由关系类型语义决定，不由调用方自行判断：`DEPLOYED_TO` 和 `RUNS_ON` 为 `dst_to_src` 传播关系，结构关系不参与故障传播。

主机来源拆成两个独立问题，各由一条关系回答，不合并成一个属性：

- **具体物理宿主**：`RUNS_ON` 指向某台 `host(physical_server)`，只有平台/云 API 返回放置关系时才创建；
- **平台归属**：`DEPLOYED_TO` 指向 `platform`，表达由哪个平台提供/管理，平台类别由 `platform.platform_type` 表达。

两者可以独立存在：标准共享公有云 ECS 通常只有 `DEPLOYED_TO`，没有 `RUNS_ON`；虚拟化/HCI 虚拟机两者都可能存在。关系是拓扑唯一真相源，主机上不要保存可人工编辑的 `platform_id`、`platform_type`、`hypervisor_host` 之类副本；如为检索保留摘要字段，只能由关系同步生成且只读，写入时须校验与关系一致。

`hypervisor_type` 只描述虚拟化产品类型（`kvm` / `vmware` / `hyperv` / `xen` / `hci` / `other`），**不得填写 `cloud`**；公有云、私有云、虚拟化、超融合等平台类别和平台身份统一由 `platform` 模型表达。

### Host 模型

模型名建议 `host`（显示名“主机”），由管理员显式 bootstrap 创建，不隐式猜测部署方模型。

#### 身份

| 字段 | 约束 | 所有权 | 说明 |
|---|---|---|---|
| `host_uuid` | 必填、唯一、不可变 | `system` | 内部 canonical 身份；不从主机名/IP 生成 |
| `external_id` | 可空/兼容字段 | `source_owned` | 保留现有投影与来源标识；长期由外部身份映射表承担多来源别名 |
| `name` / `hostname` | 可索引 | `curated` / `source_owned` | 展示名与主机名分离；改名不改变身份 |
| `ip_addresses` | 列表、索引 | `source_owned` | 一个主机可多地址；不作为身份 |

外部身份通过 `c_ci_external_identities` 建立 `(source_system, source_entity_type, source_id) -> host CI` 映射，一台主机可有多条活跃/别名身份。`server`/`vserver` 存量 `uuid`、manager 设备指纹、vCenter moId、HCI VM UUID、云实例 ID 均作为外部身份进入映射；冲突进入 review，不静默合并。

#### 公共属性

| 字段 | 类型/约束 | 所有权 | 说明 |
|---|---|---|---|
| `host_kind` | choice，必填，索引 | `source_owned`（带证据；人工纠正走受控 override） | `physical_server` / `virtual_machine` / `cloud_instance` |
| `tenancy` | choice，受控 | `source_owned`（带证据） | 云主机/公有云裸金属适用：`shared` / `dedicated_host` / `bare_metal`；普通物理机和虚拟化 VM 不填 |
| `kind_evidence_source` / `kind_observed_at` / `kind_confidence` | text/datetime/数值 | `observed`/`system` | `host_kind`（及适用时的 `tenancy`）分类证据；缺失或冲突进入 review |
| `environment` | choice，必填（M1 初版 text+index） | `curated` | 生产/测试/开发等，禁止随意值 |
| `owner_team` / `owner` | `owner_team` text；`owner` text 或已有 `members` reference（现存部署兼容） | `curated` | 优先团队/角色，不存放个人敏感信息；已有 `owner` 引用继续指向 `members` |
| `criticality` | choice，必填（M1 初版 text+index） | `curated` | AIOps 排序与业务影响上卷 |
| `lifecycle_status` | choice（`planned`/`in_use`/`maintenance`/`retired`/`archived`） | `curated` | 规划/在用/维护/退役；与运行态健康区分 |
| `os` / `os_version` | text，校验 | `source_owned` | 统一命名，兼容 server/vserver 的 `os_type`/`os_version` |
| `arch` / `kernel_version` | text | `source_owned` | 统一架构字段 |
| `cpu_count` / `mem_total_bytes` / `disk_total_bytes` | int/数值，统一单位 | `source_owned` | 统一为核与字节，避免 `ram_size` 文本混用 |
| `source_system` / `observed_at` | text/datetime | `observed` | 最近观测来源与时间，支撑新鲜度判断 |

#### 物理机专属属性

仅 `physical_server` 使用：`serial_number`、`vendor`、`model`、`asset_tag`、`idc`、`rack`、`rack_unit_start`、`rack_unit_count`。其中序列号/厂商/型号来自 DCIM、Redfish、SNMP 或设备发现；机柜位置也可由 `dcim_rack --HAS_LOCATION--> host` 表达，属性与关系保持一致。

#### 虚拟机/云主机专属属性

- 虚拟化：`hypervisor_type`（choice：`kvm` / `vmware` / `hyperv` / `xen` / `hci` / `other`；旧部署若已有 `virtualization_platform` 属性可保留兼容别名，但不得填入 `cloud`）、集群/资源池引用、VM UUID；
- 公有云：`cloud_provider`（choice：`aliyun` / `tencentcloud` / `huaweicloud` / `aws` / `azure` / `other`）、`cloud_account`、`region`、`zone`、`instance_type`、`instance_id`、`tenancy`（`shared` / `dedicated_host` / `bare_metal`）、`dedicated_host_id`；
- 私有云：按管理 API 的语义二选一并固定规则：以云实例 API 管理且具备账号/租户/实例 ID 语义的用 `host_kind=cloud_instance` + `platform_type=private_cloud`；仅有 hypervisor/HCI 虚拟机 API、没有云实例语义的用 `host_kind=virtual_machine` + 对应平台类型。同一来源不得按采集器习惯混用，规则和证据须落库；
- 宿主引用优先使用 `RUNS_ON` 关系；属性可作为只读摘要，但不得与关系冲突；关系是唯一可写真相源。

#### 类型约束（服务端校验）

- **判定顺序**：优先使用平台/云 API 与云元数据，其次 DCIM/Redfish/BMC/SNMP 等物理证据，Edge/Agent 只补充 OS/IP/主机名等事实；主机名、IP、模型名、`host_role`、`vserver_type`、是否安装 Agent 均不得作为物理/虚拟/云主机判定依据，Edge 本身可能运行在虚拟机中；
- `physical_server` 不能作为 `RUNS_ON` 的源指向另一台主机；可以是 `RUNS_ON` 的目标；通过 `host --DEPLOYED_TO--> platform/cluster` 表达成员/平台归属（成员按入边读取）；只有 DCIM 或云 API 提供真实位置时才挂机柜位置，不得伪造机柜；不得填写云厂商/云实例字段，但**公有云裸金属 ECS 与专属宿主机**例外：允许 `platform_type=public_cloud` 且 `tenancy=bare_metal`/`dedicated_host`，必须有云 API 证据；普通物理机不强制伪造 `bare_metal` 平台；
- `virtual_machine` 必须有 `hypervisor_type` 或平台归属信息；默认有宿主时必须 `RUNS_ON` 到 `physical_server`；不得挂物理机柜 U 位；若未来支持嵌套虚拟化或虚拟化运行在云主机上，必须显式配置例外（允许逐层 `RUNS_ON`、防环并记录每层证据），默认禁止；
- `cloud_instance` 必须有 `cloud_provider`（至少）、`cloud_account`、`region` 和 `instance_id`，归属 `public_cloud`/`private_cloud` 平台且始终存在 `DEPLOYED_TO`；`tenancy` 默认 `shared`，`dedicated_host` 必须有 `dedicated_host_id` 或云 API 放置证据，标准共享 ECS 的物理宿主未知时不创建虚假关系，专属宿主机场景仅在云 API 返回宿主信息时创建 `RUNS_ON`；`bare_metal` 不用于 `cloud_instance`，公有云裸金属实例的 `host_kind` 必须为 `physical_server`；
- 所有主机必须有非空 `host_kind` 和 `environment`；`host_kind`/`tenancy` 缺失、非法或来源冲突进入 review 队列，不使用默认值掩盖；分类证据字段必须可审计。

### Platform 模型

现有生产已有 `virtual_platform`（7 条）和 `vmware`（1 条）等零散模型。为避免继续增加重叠模型，建议将平台统一为 **`platform`** 模型（或评审后扩展并重命名现有 `virtual_platform`），不再并行维护 `vmware`/`virtual_platform`/云平台专用模型。

| 字段 | 类型/约束 | 说明 |
|---|---|---|
| `platform_code` | 必填、唯一、不可变 | 稳定平台编码 |
| `name` | text | 平台显示名 |
| `platform_type` | choice，必填、索引 | `bare_metal` / `virtualization` / `hci` / `private_cloud` / `public_cloud` / `other` |
| `platform_vendor` | choice/text | VMware、KVM、Hyper-V、Nutanix、深信服、OpenStack、ZStack、阿里云、腾讯云、华为云、AWS 等 |
| `product` / `version` | text | 产品与版本 |
| `scope` / `tenant` / `account` / `region` | text | 云账号、租户、区域或管理域；按平台类型可选 |
| `endpoint` / `console_url` | text | 平台入口（不存凭据、不存密钥） |
| `environment` / `owner_team` / `criticality` / `lifecycle_status` | choice/reference | 治理字段 |
| `source_system` / `observed_at` | text/datetime | 观测来源与新鲜度 |

平台自身也使用外部身份映射，例如 `(source_system=vcenter, entity_type=vcenter_instance, source_id=...)`、`(source_system=aliyun, entity_type=account_region, source_id=...)`。凭据、AK/SK、密码不进入 CI 属性。

#### 平台类型与来源

| 平台类型 | 例子 | 对应 host_kind | 物理宿主可知性 | 主要证据来源 |
|---|---|---|---|---|
| `bare_metal` | 裸金属集群/ DCIM 物理资源池 | `physical_server` | 物理机本身；用机柜/IDC 定位 | DCIM、Redfish、SNMP、序列号 |
| `virtualization` | VMware vCenter、KVM、Hyper-V、Xen | `virtual_machine` | 通常可由平台 API 获取 VM→宿主/集群 | 虚拟化 API、主机 Agent 补充 |
| `hci` | Nutanix、深信服 aCloud、SmartX 等 | `virtual_machine` | 通常可获取 VM→物理节点与节点成员关系 | HCI API、节点 BMC/SNMP |
| `private_cloud` | OpenStack、ZStack、华为云 Stack 等 | `virtual_machine` / `cloud_instance` | 取决于平台是否暴露宿主；不暴露时到集群/区域 | 私有云 API、租户/项目元数据；按 API 语义固定 `host_kind` 规则（见上文） |
| `public_cloud` | 阿里云、腾讯云、华为云、AWS 等 | `cloud_instance`；裸金属/专属宿主机 `physical_server` | 标准 ECS **通常不可知，禁止伪造物理机关系**；专属宿主机/裸金属按云 API 证据 | 云 API/元数据、实例 ID、账号、地域、可用区、专属宿主机 ID |

`platform` 的 `platform_type` 是平台类别的唯一真相源。`host` 上如需 `platform_type`、`platform_id` 或 `hypervisor_host` 做快速检索，只能作为由关系同步生成的只读冗余字段，不能人工双写；写入时若与 `DEPLOYED_TO`/`RUNS_ON` 不一致应拒绝或进入 review。AIOps 以关系与平台 CI 为准。

平台是独立的一等 CI，不只是一个主机字段：需要承载平台自身的治理字段、生命周期、成员关系、外部身份和区域级故障域。`platform_type`、`platform_vendor`、`tenant/account/region` 等平台语义不得用主机上的 `virtualization_platform=cloud` 之类别名代替。

### 公有云 ECS、裸金属与专属宿主机

标准公有云 ECS、裸金属 ECS 和专属宿主机（DDH）按以下方式落到 `host` + `platform`：

| 场景 | host_kind | platform_type | 物理宿主关系 | 关键字段与证据 |
|---|---|---|---|---|
| 标准 ECS（共享租户） | `cloud_instance` | `public_cloud` | 通常不可知，**不创建 `RUNS_ON` 物理机关系** | `cloud_provider`/`cloud_account`/`region`/`zone`/`instance_id`，`tenancy=shared`；外部身份如 `(aliyun, ecs, i-xxx)`；`DEPLOYED_TO` 平台 |
| 专属宿主机（DDH）上的 ECS | `cloud_instance` | `public_cloud` | 仅在云 API 返回专属宿主机 ID/放置关系时，`ECS --RUNS_ON--> 专属宿主机(physical_server)` | `tenancy=dedicated_host`、`dedicated_host_id`；专属宿主机自身使用外部身份 `(source_system=<cloud>, source_entity_type=dedicated_host, source_id=...)` |
| 公有云裸金属 ECS | `physical_server` | `public_cloud` | 实例本身就是物理机，不创建指向其他物理机的 `RUNS_ON` | `tenancy=bare_metal`；保留 `cloud_provider`/`cloud_account`/`region`/`zone`/`instance_id`、序列号/型号（若云 API 提供）；云 API 证据 |
| 非主机型云服务（RDS、Redis 等） | 不作为 `host` | `public_cloud` | 不适用 | 使用 `database` 或对应服务模型；不把托管数据库实例当主机，也不靠猜测建立物理宿主关系 |

补充约束：

- **平台粒度**：公有云平台 CI 默认按 `provider + account + region` 建（如阿里云某账号的 `cn-hangzhou`），`zone` 作为主机属性或区域子级。这样账号/区域级故障才能通过 `DEPLOYED_TO` 准确传播到云主机；单个平台 CI 横跨多个 region 时无法表达区域级故障域。
- **`DEPLOYED_TO` 始终存在**：标准 ECS、裸金属 ECS、专属宿主机上的 ECS 都要关联其 `public_cloud` 平台；平台故障沿该关系影响主机。
- **`tenancy` 受控**：`host_kind=cloud_instance` 默认 `shared`；`dedicated_host` 要求存在 `dedicated_host_id` 或云 API 放置证据；`bare_metal` 仅用于公有云裸金属实例，且 `host_kind` 必须为 `physical_server`。
- **证据要求**：物理宿主关系（`RUNS_ON`）和裸金属/专属宿主机分类必须带 `evidence_source`、`observed_at`、`confidence`；无 API 证据时保持未知，进入 review，不按实例名、规格或地域猜测。
- **位置关系**：如果裸金属/专属宿主机只拿到 provider/region，不伪造机柜；`HAS_LOCATION` 仅在 DCIM 或云平台提供真实机柜/位置时创建。
- **告警解析**：云监控告警中的实例 ID 必须结合平台账号/region 映射到唯一主机；多账号同实例 ID 时返回歧义，不能按实例 ID 单独匹配。

### 集群与 Kubernetes 模型

集群是平台与主机之间的故障域，不并入 `host`：

#### Cluster 模型

建议统一为 `cluster` 模型，或保留现有集群模型名称并按以下字段和关系契约标准化；不要出现两套同义集群模型并存：

| 字段 | 约束 | 说明 |
|---|---|---|
| `cluster_code` | 必填、唯一、不可变 | 稳定集群编码，模型专属属性名 |
| `name` | text | 集群显示名 |
| `cluster_type` | choice，必填、索引 | `virtualization` / `hci` / `kubernetes` / `database` / `other` |
| `platform` 引用或关系 | 关系为准 | 通过 `cluster --DEPLOYED_TO--> platform` 表达管理平台 |
| `version` / `endpoint` | text | 版本和管理入口，不存凭据 |
| `environment` / `owner_team` / `criticality` / `lifecycle_status` | 受控字段 | AIOps 治理字段 |
| `source_system` / `observed_at` | observed | 观测来源和新鲜度 |

关系约定：

- `cluster --DEPLOYED_TO--> platform`：传播，平台故障影响集群；
- `host(virtual_machine/cloud_instance) --DEPLOYED_TO--> cluster`：传播，表达主机属于哪个虚拟化/HCI/K8s 集群；已有集群 CI 时优先挂到最细故障域，再通过集群到平台，避免和直连平台重复传播；
- `host --DEPLOYED_TO--> cluster`：传播，表达主机/节点属于虚拟化/HCI 集群；成员关系按该边入边读取（当前模型图不允许同一模型对并存反向 `HAS_MEMBER` 规则，见 M0 契约决策）；
- 没有集群语义的平台（如标准公有云共享 ECS）使用 `host --DEPLOYED_TO--> platform`，不强行建 cluster。

#### Kubernetes 模型

生产已有 `k8s_cluster`/`k8s_node` 模型名时，保留模型名或提供明确别名，不新建同名并存的模型；统一以下契约：

- 集群使用上述 `cluster_type=kubernetes` 语义，或在 `k8s_cluster` 上绑定等价字段；
- `k8s_node` 保持独立 CI，不并入 `host`；节点身份使用真实 node UID，不以 node name 作为唯一身份；
- `k8s_node` 字段：`node_uid`（唯一）、`name`、`cluster`、`kubelet_version`、cpu/memory capacity、allowlist labels/taints（不存高基数和大体积原始 labels）、`environment`、`owner_team`、`criticality`、`lifecycle_status`、`source_system`、`observed_at`；
- 关系：
  - `cluster(k8s_cluster) --HAS_MEMBER--> k8s_node`（结构，不传播）；
  - `k8s_node --RUNS_ON--> host`（传播，节点运行在物理机/虚拟机/云主机上）；
  - `service_instance --RUNS_ON--> k8s_node`（传播；非 K8s 场景直接 `service_instance --RUNS_ON--> host`）；
- K8s 节点故障沿 `RUNS_ON` 反向影响其上服务实例；节点自身宿主故障沿 `k8s_node --RUNS_ON--> host` 反向影响节点和实例。

工作负载与短生命周期对象：

- 稳定对象与运行态对象分层：K8s 的 Pod/Container 是短生命周期对象，不能无限期作为普通静态 CI 累积；建议将 `service_instance` 作为 Pod/容器实例的运行态 CI，并设置 TTL/`stale` 规则（见“时效、证据优先级与生命周期”）。
- 如有工作负载级 RCA 需求，可增加可选的稳定 CI：
  - `k8s_workload`：`workload_uid`（唯一）、`name`、`workload_kind`（Deployment/StatefulSet/DaemonSet/Job/CronJob）、`namespace`、`cluster` 引用、allowlist labels、`owner_team`、`criticality`、`lifecycle_status`、`source_system`、`observed_at`；
  - `k8s_workload --DEPLOYED_TO--> cluster(k8s_cluster)`（传播，集群故障影响工作负载）；
  - `k8s_workload --HAS_INSTANCE--> service_instance`（结构，不传播，用于工作负载下钻 Pod/容器实例）；
  - 如暂不建立 workload CI，保留 `application_service --HAS_INSTANCE--> service_instance` 路径，不强制先建 workload 模型。
- Pod 身份使用 pod UID/container ID，经外部身份映射关联 `service_instance`；不得用 pod name 或短主机名作为唯一身份；namespace、node、workload 作为关系/受控属性，通过 ownerReferences 或 K8s API 观测并带 `observed_at`。
- Pod/Container 消失后先标记 stale，超过宽限期后进入 retired/清理流程；不把 Pod phase、重启次数、事件等运行态字段写入静态 CI。
- labels、annotations、环境变量、Secret 等不得全量进入 CMDB；如确需检索，只保留明确 allowlist 的低基数标签，并设置大小和基数预算。

### 服务与依赖层模型

复用 RFC-011 的三层服务模型，并按 AIOps 需要补强字段类型和关系。外部服务继续使用 `application_service(service_type=external)`，不单独建外部服务模型。

| 模型 | 身份与关键字段 | 治理要求 |
|---|---|---|
| `business_service` | `business_service_code` 唯一；`name`、`business_domain`、`owner_team`、`criticality`、`environment`、`lifecycle_status` | 业务影响上卷顶层；owner/criticality/environment 使用引用或受控枚举，不使用普通自由文本 |
| `application_service` | `application_service_code` 唯一；`name`、`service_type`（internal/external）、`protocol`、`environment`、`owner_team`、`criticality`、`repo`、`lifecycle_status` | 调用链主节点；同一服务可有多个实例 |
| `service_instance` | `service_instance_code` 或外部实例 ID 映射；`name`、`version`、`lifecycle_status`、`source_system`、`observed_at` | 运行态状态（进程存活、重启次数、Pod phase）不写入静态 CI；实例身份走外部身份映射 |

服务关系补充：

- `business_service --CONTAINS--> application_service`：结构，不传播，用于业务影响上卷；
- `application_service --HAS_INSTANCE--> service_instance`：结构，不传播，用于应用下钻实例；
- `application_service --CALLS--> application_service`：传播，caller→callee，支持 `props_json`（protocol、endpoint、qps、latency、error_rate 等）；
- `application_service --DEPLOYED_TO--> cluster/platform`：传播，权重低于实例级关系；
- `service_instance --RUNS_ON--> host` 或 `service_instance --RUNS_ON--> k8s_node`：传播，用于实例定位到宿主；
- `manage`/`OWNED_BY` 表达负责人/团队；`COVERS`/`UNDER_CONTRACT` 表达 SLA、合同覆盖，均为结构关系不传播。

#### 数据库、缓存与消息队列依赖

应用依赖的托管或自建服务不能当作 `host`；优先复用已有的 `db_cluster`、`database` 等模型，缺失时按需建立最小模型：

| 模型 | 用途 | 关键字段 |
|---|---|---|
| `database` / `database_instance`（或复用现有 `db_cluster`） | 关系型数据库、数据库实例/集群 | `database_code`/`instance_id`、engine、version、environment、owner_team、criticality、lifecycle_status、source_system、observed_at |
| `cache` | Redis/Memcached 等缓存实例 | `cache_code`/`instance_id`、engine、version、environment、owner_team、criticality、lifecycle_status |
| `message_queue` | Kafka/RabbitMQ 等消息队列 | `mq_code`/`instance_id`、engine、version、environment、owner_team、criticality、lifecycle_status |

关系与边界：

- `application_service --DEPENDS_ON--> database/cache/message_queue` 表达技术依赖，应为传播边；`DEPENDS_ON` 与旧 `depend` 的语义和传播属性必须经 topocortex 词表评审确认，禁止用语义模糊的旧 `depend` 充当技术依赖；
- 托管数据库/缓存/MQ 归属云平台时使用 `DEPLOYED_TO --> platform`（传播，账号/区域故障影响服务）；自建实例运行在主机上时使用 `RUNS_ON --> host`（传播）；
- 托管数据库、缓存、MQ 的实例 ID 进入外部身份映射，不建立虚假物理宿主关系；
- 前端、负载均衡、存储、网络设备等模型只有在 AIOps 有明确消费场景时才标准化/建立，不为“模型完整”先建空模型。

#### 服务调用与依赖采集契约

服务关系不能只靠人工录入，也不能由采集器静默覆盖：

- **CALLS 生产者**：APM、Trace、eBPF、Service Mesh 等采集方把服务名解析为 `application_service` CI 后写入边，必须携带 `evidence_source`（以 `collector:` 开头）、`observed_at`、`confidence` 和观测窗口；
- **CALLS 边属性**：`protocol`、`endpoint`、`method`、`sync`、`qps`、`latency_p95_ms`、`error_rate` 等写入 `props_json`，受 8 KiB 限制；同一对 caller/callee 只保留一条 `CALLS`，不同 endpoint 合并在边属性中；
- **方向与身份**：`CALLS` 永远是 caller→callee，禁止翻转；服务名、实例名不能直接当 CI 身份，必须先经过外部身份解析，解析失败进入 review，不新建猜测服务；
- **冲突与优先级**：人工确认的显式关系 > 平台/APM 采集证据；同一对端点已有其他关系类型时拒绝改写成 `CALLS`；低置信度或冲突关系进入 review，不覆盖已有人工关系；
- **时效**：采集边按观测窗口刷新 `observed_at`；超过 TTL 未再观测的边标记 stale，不立即删除；未观测到调用不等于不存在依赖，人工 curated 依赖可长期保留；
- **异步消息**：`application_service --PUBLISHES_TO--> message_queue`、`application_service --SUBSCRIBES_TO--> message_queue` 用于表达消息生产/消费依赖；方向为服务→消息队列，故障沿 `dst_to_src` 从 MQ 传播到生产/消费方。词表、传播属性、消费组和权重须经 topocortex 评审确认，不能强行复用 `CALLS`；
- **数据库主从/集群**：如需数据库复制或主备切换 RCA，按需增加数据库集群成员/复制关系（如 `database --REPLICATES_TO--> database`），并明确主从方向与传播语义，不作为默认必建关系；
- **业务与技术依赖分离**：业务服务之间的 `DEPENDS_ON` 仅用于业务依赖展示，不参与技术 RCA；应用调用、数据库/缓存/MQ 依赖使用技术传播边，不能混用旧 `depend`；
- **采集边界**：不采集或存储凭据、请求正文、SQL 明细、租户敏感数据和无限高基数标签；边属性只保留 AIOps 排序和 RCA 需要的聚合指标。

### 位置、IPAM 与治理对象

复用已有 DCIM、IPAM 和治理模型，不另建重复模型：

- **DCIM**：复用 `dcim_region` → `dcim_idc` → `dcim_server_room` → `dcim_rack` 层级；通过 `dcim_rack --HAS_LOCATION--> host(physical_server)` 表达物理位置，只在 DCIM 或云平台提供真实位置时创建，不伪造机柜；
- **IPAM**：复用 `ipam_scope` → `ipam_subnet` → `ipam_address`；IP 地址作为主机/实例属性或 IPAM 分配对象存在，不作为主机身份；`ipam_address` 与主机的关联使用既有 IPAM 方式或受控引用，不新建第二套地址模型；
- **团队/负责人与 SLA**：复用现有 `team/member`、`sla`、`contract` 模型，通过 `manage`/`OWNED_BY`、`COVERS`/`UNDER_CONTRACT` 关系挂接到业务服务、应用服务、主机和平台，不把负责人、SLA 复制成多份平行模型；
- **资源边界**：网卡、磁盘、CPU、内存条等组件保留为属性或外部资产系统事实，除非 AIOps 有明确粒度的故障定位需求，不并入 `host` 模型。

### 公共属性契约与禁止建模边界

所有参与 AIOps 拓扑的核心模型（`host`、`platform`、`cluster`、`k8s_node`、`business_service`、`application_service`、`service_instance` 及数据库/缓存/消息队列模型）至少满足：

| 类别 | 要求 |
|---|---|
| 身份 | 稳定唯一标识（`*_code`/`host_uuid`/`platform_code`/`cluster_code`/`node_uid` 等），必填、唯一、可变性受控；模型专属身份属性名，避免共享属性字典的唯一键冲突 |
| 外部身份 | 通过 `c_ci_external_identities` 记录多来源别名，名称/IP/实例名不作为身份 |
| 名称 | `name` 可读展示；改名不改变身份 |
| 治理 | `environment`（必填受控枚举）、`owner_team`/`owner`（引用优先）、`criticality`（必填受控枚举）、`lifecycle_status`（受控枚举） |
| 观测 | `source_system`、`observed_at`；分类/关系带证据来源、观测时间和置信度 |
| 关系 | 拓扑关系是平台/宿主/集群归属唯一真相源，不在模型上人工双写摘要字段 |
| 运行态 | 在线状态、CPU/内存使用率、Pod/Event、心跳、重启次数等不写入静态 CI，继续实时查询 manager/监控 |

禁止建模边界：

- 不给每个云厂商、虚拟化产品、HCI 产品建立独立主机模型；
- 不把告警、事件、指标、Pod Event、进程临时状态建成 CMDB CI；
- 不把 K8s 节点、Pod/容器和主机压缩为一个模型；
- 不把 RDS、Redis、MQ 等托管服务伪装成 `host`；
- 不使用 `is_virtual`、`is_physical` 等互斥布尔字段，统一用 `host_kind`；
- 不把平台、物理宿主、集群成员关系同时写入普通属性和关系形成双重真相。

### 关系模型

沿用现有词表的方向与传播语义，不翻转已发布关系，不改变 `RUNS_ON`/`DEPLOYED_TO` 的方向定义：

| 边 | 存储方向 | 语义 | 传播 | 约束 |
|---|---|---|---|---|
| `host(virtual/cloud) --RUNS_ON--> host(physical)` | 源工作负载→目标宿主 | VM/云主机运行在物理宿主上 | 是 | 源 `host_kind` ∈ {virtual_machine, cloud_instance}，目标为 `physical_server`；`cloud_instance` 仅在 `tenancy=dedicated_host` 或私有云 API 明确给出放置关系时创建；标准共享 ECS 不创建；`virtual_machine` 默认目标必须是 `physical_server`，嵌套虚拟化仅在显式例外配置下允许逐层指向、防环并记录每层证据 |
| `host --DEPLOYED_TO--> platform` | 主机→平台 | 主机由平台提供/部署于平台 | 是 | 平台类型与 host_kind 匹配；云实例始终存在该关系；`physical_server` 仅允许在公有云裸金属/专属宿主机且 `tenancy=bare_metal`/`dedicated_host` 时关联 `public_cloud` 平台；普通物理机不强制关联 `bare_metal` 平台；无集群层时使用本边，有集群层时优先经集群到平台 |
| `host(virtual_machine/cloud_instance) --DEPLOYED_TO--> cluster` | 主机→集群 | 主机属于某个虚拟化/HCI/K8s 故障域 | 是 | 已有集群 CI 时使用；集群再 `DEPLOYED_TO` 平台；避免与 host→platform 同时重复传播 |
| `cluster --DEPLOYED_TO--> platform` | 集群→平台 | 集群由平台提供/管理 | 是 | 平台故障沿 `dst_to_src` 影响集群及其成员主机 |
| `k8s_cluster --HAS_MEMBER--> k8s_node` | K8s 集群→节点 | Kubernetes 集群成员节点 | 否，结构 | 节点通过 `RUNS_ON --> host` 定位实际宿主；平台/集群物理成员通过 host→platform/cluster 的入边读取 |
| `k8s_node --RUNS_ON--> host` | K8s 节点→主机 | 节点运行在物理机/虚拟机/云主机上 | 是 | 目标为 `host`；节点故障影响其上服务实例 |
| `k8s_workload --DEPLOYED_TO--> cluster(k8s_cluster)` | 工作负载→K8s 集群 | 工作负载部署于集群 | 是 | 可选稳定 CI；如启用 workload 模型 |
| `k8s_workload --HAS_INSTANCE--> service_instance` | 工作负载→Pod/实例 | 工作负载包含运行实例 | 否，结构 | 可选；不替代 `application_service --HAS_INSTANCE--> service_instance` |
| `dcim_rack --HAS_LOCATION--> host(physical)` | 机柜→物理机 | 物理机位于机柜 | 否，结构 | 仅 physical_server；仅 DCIM/云 API 提供真实位置时创建 |
| `service_instance --RUNS_ON--> host` | 服务实例→主机 | 运行实例所在主机（物理/虚拟/云均可） | 是 | 非 K8s 场景；实例所在主机必须有身份证据 |
| `service_instance --RUNS_ON--> k8s_node` | 服务实例→K8s 节点 | Pod/容器实例运行在 K8s 节点上 | 是 | K8s 场景；由节点再经 `RUNS_ON` 到 host |
| `application_service --HAS_INSTANCE--> service_instance` | 应用服务→实例 | 应用下钻到运行实例 | 否，结构 | 不在传播路径中直接使用 |
| `application_service --DEPLOYED_TO--> cluster/platform` | 应用服务→部署环境 | 应用部署到集群/平台 | 是 | 权重低于实例级 `RUNS_ON`；目标须存在 |
| `business_service --CONTAINS--> application_service` | 业务服务→应用服务 | 业务包含应用服务 | 否，结构 | 业务影响上卷，不作为技术传播边 |
| `application_service --CALLS--> application_service` | 调用方→被调用方 | 同步调用依赖 | 是，`dst_to_src` | 支持边属性；caller→callee 方向不得翻转 |
| `application_service --DEPENDS_ON--> database/cache/message_queue` | 应用服务→依赖服务 | 技术依赖（DB/缓存/MQ） | 是（需词表确认） | 与旧 `depend` 和业务 `DEPENDS_ON` 语义区分；传播属性须经 topocortex 评审确认 |
| `application_service --PUBLISHES_TO--> message_queue` | 服务→消息队列 | 服务向队列发布消息 | 是（需词表确认） | 异步依赖，不能复用 `CALLS`；方向和权重须评审 |
| `application_service --SUBSCRIBES_TO--> message_queue` | 服务→消息队列（消费） | 服务消费队列消息 | 是（需词表确认） | 存储方向按词表确定；MQ 故障应能传播到消费方 |
| `database --REPLICATES_TO--> database` | 主数据库→副本数据库 | 数据库复制/主备关系 | 是（需词表确认） | 仅在需要数据库级 RCA 时创建，明确主从方向 |
| `database/cache/message_queue --DEPLOYED_TO--> platform` | 依赖服务→平台 | 托管服务归属云平台 | 是 | 托管实例 ID 走外部身份；不伪造物理宿主 |
| `database/cache/message_queue --RUNS_ON--> host` | 依赖服务→主机 | 自建依赖服务运行在主机上 | 是 | 仅自建实例；有宿主证据时创建 |
| `manage` / `OWNED_BY` | 人员/团队→资源 | 负责人/团队归属 | 否 | 现有语义沿用 |
| `COVERS` / `UNDER_CONTRACT` | SLA/合同→资源 | SLA、合同覆盖关系 | 否 | 现有语义沿用 |

说明：

- **`RUNS_ON` 与 `DEPLOYED_TO` 都要有**：`RUNS_ON` 回答“具体在哪台物理机器上”，`DEPLOYED_TO` 回答“由哪个平台/环境提供/管理”。平台 API 不暴露宿主时只能写后者；如果平台只暴露集群/资源池而不暴露物理机，可关联已存在的集群 CI，否则保留未知标记并进入 review，禁止按主机名、IP 或实例规格猜测物理机。
- **平台集群层级**：如果部署已有独立集群模型（如 `k8s_cluster`、虚拟化集群），继续保持独立 CI；平台与集群、集群与主机之间用 `HAS_MEMBER`/`DEPLOYED_TO` 表达，具体以现有本体确认，不把集群合并到 `host`。`k8s_node` 同样保持独立模型，通过 `RUNS_ON` 关联其所在 `host`（物理机/虚拟机/云主机），不并入 `host`。
- **故障域优先级**：存在 cluster CI 时，按 `host --DEPLOYED_TO--> cluster --DEPLOYED_TO--> platform` 表达部署域，避免 host 同时直连 platform 造成重复传播；只有无集群语义的平台（如标准公有云共享 ECS）才使用 `host --DEPLOYED_TO--> platform`。受当前模型图同对单向限制，平台/集群物理成员通过 `host --DEPLOYED_TO--> platform/cluster` 的入边读取；`HAS_MEMBER` 仅用于无反向传播规则的模型对（如 `k8s_cluster --HAS_MEMBER--> k8s_node`）。
- **服务依赖方向**：`business_service --CONTAINS--> application_service`、`application_service --HAS_INSTANCE--> service_instance` 是结构关系，不传播；`application_service --CALLS--> application_service`、`application_service --DEPENDS_ON--> database/cache/message_queue` 是技术传播边；业务依赖与技术依赖必须区分，不能用旧 `depend` 同时表达两种语义。
- **故障传播**：平台故障沿 `DEPLOYED_TO` 反向（`dst_to_src`）影响其上集群/主机；集群故障沿 `DEPLOYED_TO` 反向影响其上主机；物理宿主/节点故障沿 `RUNS_ON` 反向影响其上 VM/服务实例；结构 `HAS_MEMBER`/`HAS_LOCATION`/`CONTAINS`/`HAS_INSTANCE` 不进入故障传播遍历。
- **AIOps 链路**：应用调用告警沿 `CALLS` 向 caller 传播，并沿 `HAS_INSTANCE` 下钻实例、沿 `RUNS_ON` 定位宿主；业务影响通过 `CONTAINS` 反向上卷到 `business_service`；实例无法定位宿主时返回未知，不按名称猜测。
- **关系身份**：后续需将边唯一键扩展为 `(first_ci_id, second_ci_id, relation_type_id)`，并写入 `evidence_source`/`observed_at`/`confidence`；本轮设计不改变现有实现，但要求新关系都带来源与观测时间。
- **校验落点**：现有 CMDB 模型关系规则只能约束模型对和基数，无法单独表达“`host_kind=physical_server`”“`tenancy=dedicated_host`”等跨字段条件；这些约束必须在 CMDB 业务写入层/Projection API 中强校验，而不是只在文档或前端约束。
- **禁止双写摘要**：`host` 上任何平台/宿主摘要字段（如 `platform_id`、`platform_type`、`hypervisor_host`）只能由关系派生且只读；采集器或人工写入与关系冲突时拒绝或进入 review。

### 来源判定、证据与冲突

#### 判定顺序

1. 平台 API / 云 API（vCenter、KVM、Hyper-V、HCI、OpenStack、公有云）给出平台归属、集群、宿主和实例 ID；
2. 平台/云元数据（云账号、地域、可用区、实例类型）；
3. 物理侧证据（DCIM、Redfish、SNMP、BMC、序列号/厂商/型号、机柜）；
4. Edge/Agent 只补充 OS/IP/Agent 身份，不单独作为物理/虚拟判定依据（Edge 本身也可能运行在 VM 中）。

#### 外部身份与冲突处理

- 外部身份键 `(source_system, source_entity_type, source_id)` 唯一；同一主机可有多条身份（aliases）。
- `host_kind`、`tenancy` 和平台归属属于可审计的分类结果，必须在主机上记录分类来源、观测时间和置信度（`kind_evidence_source`/`kind_observed_at`/`kind_confidence`），关系边记录 `evidence_source`/`observed_at`/`confidence`；
- 禁止用主机名、IP、模型名、`host_role`、`vserver_type` 或是否安装 Agent 推断物理/虚拟/云主机；Edge/Agent 不能证明主机是物理机；
- 不同来源冲突时进入 review/冲突队列，不按最后写入者覆盖；
- 公有云无法取得物理宿主时，保留 `DEPLOYED_TO` 平台/区域关系和未知标记，不填写猜测关系。

#### 存量字段映射示例

| 存量模型/字段 | 目标表达 |
|---|---|
| `vserver.uuid` | 外部身份 `uuid` + 映射为 `host_uuid`；`host_kind=virtual_machine` |
| `vserver.host_ip`/`host_name` | 经审核回填为 `RUNS_ON` 物理宿主；禁止直接当 identity |
| `server.uuid` | 外部身份 `uuid` + `host_uuid`；`host_kind=physical_server` |
| `server.sn`/厂商/机柜/U 位 | 物理机属性 + `HAS_LOCATION` 关系 |
| 当前 `host.external_id` | 外部身份 / 来源标识；映射到 canonical `host_uuid` |
| `virtual_platform` / `vmware` | 归并为 `platform`（`platform_type=virtualization`/`hci`/等），保留原 ID 映射 |
| `virtualization_platform`（主机上的旧属性） | 仅虚拟化产品值映射为 `hypervisor_type`（`kvm`/`vmware`/`hyperv`/`xen`/`hci`/`other`）；若含 `cloud` 等平台类别值，改映射到 `platform.platform_type` 并进入 review，不得写入 `hypervisor_type` |
| 阿里云/腾讯云/华为云/AWS 发现模板（标准 ECS） | `platform`（`public_cloud`，按 provider+account+region）+ `host`（`cloud_instance`，`tenancy=shared`）+ 外部身份实例 ID；不创建物理宿主关系 |
| 专属宿主机（DDH）上的 ECS | `host(cloud_instance)` + `DEPLOYED_TO` 平台；云 API 返回专属宿主机时 `RUNS_ON` 指向专属宿主机（`host_kind=physical_server`） |
| 公有云裸金属 ECS | `host(physical_server, tenancy=bare_metal)` + `DEPLOYED_TO` 平台；本身是物理机，不创建其他物理宿主关系 |

## AIOps 运行契约

### 可观测性身份解析与绑定契约

AIOps 的输入不是只有资产清单，而是告警、指标、Trace、日志、事件和变更信号。所有信号必须先解析为唯一 CI，不能让每个工具各自按名称/IP 猜测。

#### 身份解析覆盖范围

| 信号/来源 | 常见标识 | 解析目标 | 约束 |
|---|---|---|---|
| 云监控告警/指标 | `cloud_provider` + `account` + `region` + `instance_id` | `host` | 多账号同实例 ID 时必须结合账号/区域，禁止仅按实例 ID 匹配 |
| 虚拟化/平台告警 | vCenter moId、VM UUID、HCI 实例 UUID | `host` / `platform` / `cluster` | 以平台外部身份优先；无身份不按虚拟机名称匹配 |
| APM/Trace | service name、service ID、operation、instance ID | `application_service` / `service_instance` | 服务名需经外部身份映射；同名服务不自动合并 |
| Prometheus/指标标签 | `instance`、`job`、`pod`、`namespace`、`node`、`container` | `host` / `service_instance` / `k8s_node` | 仅在标签经 allowlist 且映射唯一时解析；高基数标签不写入 CMDB |
| Kubernetes 对象 | pod UID、container ID、node UID、workload UID | `service_instance` / `k8s_node` / `k8s_workload` | pod name 不是唯一身份；对象消失后按 TTL 处理 |
| 数据库/缓存/MQ 监控 | 云实例 ID、实例名、集群 ID | `database` / `cache` / `message_queue` | 托管实例实例 ID 走外部身份；自建实例需宿主证据 |
| Agent/Edge 设备 | 设备指纹、edge enrollment ID | `host` | Agent 运行在 VM 中时不得据此判为物理机 |
| 日志/事件 source | 日志服务名、source ID、服务实例 ID | `application_service` / `service_instance` | 不按日志路径或主机名模糊匹配 |
| 告警规则/仪表盘 | 规则 UID、dashboard UID、CI 类型/属性条件 | 绑定到 CI 类型或 CI | 通过可观测性绑定配置，不写入 CI 普通属性 |

#### 统一 Resolver 契约

建议在 CMDB 侧提供统一只读解析契约，AIOps 后台使用专用只读身份调用：

```text
resolve(source_system, entity_type, source_id, hints?)
→ {
    status: matched | unmatched | ambiguous | stale,
    ci_id, canonical_key,
    confidence, evidence_source, observed_at,
    candidates?   // ambiguous 时返回候选，禁止自动取第一条
  }
```

规则：

- 外部身份键 `(source_system, source_entity_type, source_id)` 唯一，别名通过身份状态管理（active/aliased/replaced/retired/merged/suppressed）；
- `unmatched` 不自动创建 CI；`ambiguous` 返回候选并进入 review；`stale` 返回 CI 但标记数据过期，不静默当作当前有效实体；
- 由遥测信号触发的自动发现只能进入发现/review 流程，不能绕过写入边界直接创建或覆盖 CI；
- Resolver 返回的证据、观测时间和置信度要随 AIOps 推理结果透传，便于解释“为什么关联到该 CI”；
- 同一实体跨来源名称/IP 变化时保持 canonical CI 不变；名称、IP 只作为属性或搜索线索。

#### 可观测性绑定

现有 `ci_monitoring_links` 已支持按 `ci_type_id`、条件、优先级绑定 Grafana/Prometheus、变量映射和标签映射，在此基础上补充：

- 条件支持 `host_kind`、`platform_type`、`cluster_type`、`service_type`、`environment`、`os` 等受控属性；
- 支持按 CI 级别覆盖条件（如单个主机/服务的特殊看板），优先级：CI 级覆盖 > 类型条件 > 默认回退；
- 绑定对象包括 dashboard、alert rule、metric source、log source、Trace service、SLO 定义；
- 声明 label/variable 映射（如 `instance`/`pod`/`service` 到 CI 属性的映射），映射冲突进入 review，不按字符串拼接猜测；
- 绑定配置与集成凭据分离：CI 属性和绑定配置不得保存 AK/SK、密码、Token；凭据仍由集成连接器管理；
- 提供绑定预览/测试能力，模型字段或平台类型变化前能验证路由；
- 绑定引用模型/属性时使用稳定模型标识或别名，模型合并/重命名后不得静默失效。

#### 维护窗口与变更上下文

- 维护窗口、计划变更、故障事件不建成 CMDB CI 模型，作为外部上下文通过 Resolver 映射到 CI 列表；
- 外部上下文至少提供 `source_system`、`source_id`、影响 CI/选择器、起止时间、状态、原因和操作者；
- AIOps 可用维护窗口解释告警抑制/影响降级，但 CMDB 中的 `lifecycle_status` 仍只表达治理状态，不能替代维护窗口；
- 变更记录与 CI 的关联通过外部身份/关系映射完成，不把变更记录写入静态 CI 属性。

### 影响面查询与推理契约

关系清单定义了“哪些边可传播”，AIOps 还需要统一的**影响面查询契约**，避免每个工具自行拼图、重复计数或静默截断。

#### 查询请求语义

建议统一影响面查询接口（或对 AIOps 暴露等价内部服务）：

| 参数 | 说明 |
|---|---|
| `start` | 起始 CI ID、CI 集合或选择器（如平台/机柜/集群作为故障域起点） |
| `direction` | `downstream`（影响面）/ `upstream`（原因侧）/ `both` |
| `max_depth` / `max_nodes` / `max_paths` | 建议默认深度 4、硬上限可配置，节点/路径数必须有显式上限；压测后调整 |
| `only_propagating` | 默认 true，只保留声明传播的关系；结构关系不进入传播 |
| `include_structural_start` | 故障域起点（机柜/平台/集群）可沿结构成员展开初始集合，但后续传播仍只走传播边 |
| `include_structural_ancestors` | 默认 true；成员起点可沿结构包含边反向上溯到所属容器（如数据库实例→集群）作为传播上下文；容器本身不计入受影响，仅传播其可达的影响边 |
| `as_of` | 可选时间点；用于查询历史状态或带有效期的边，默认当前有效 |
| `confidence_min` | 最低置信度阈值；低置信度边可返回但标记 low_confidence |
| `relation_types` | 包含/排除关系类型；用于指定分析调用链或基础设施影响面 |
| `include_evidence` | 返回路径上的证据来源、观测时间和权重/置信度信息 |
| `group_by` | 按业务服务、应用服务、主机或故障域聚合 |

#### 遍历与聚合规则

1. **起点展开**：若起点是机柜/平台/集群等故障域，先沿结构成员关系（如 `HAS_LOCATION`、`HAS_MEMBER`）展开直接成员，再从成员沿传播边遍历；成员起点也可通过 `include_structural_ancestors`（默认开启）沿结构包含边反向上溯到所属容器，容器只作为传播上下文且不会向兄弟节点扩散；**结构边本身不参与故障传播**。
2. **传播规则**：只有关系类型声明 `propagates=true` 且方向符合语义时才继续遍历；方向由关系类型的 `direction`（如 `dst_to_src`/`src_to_dst`）决定，不反转存储边。
3. **去重与多路径**：同一 CI 被多条路径到达时只计一次，保留最优/最短路径和可选全部路径；按 CI 去重，不按关系边重复计数。
4. **环路处理**：检测已访问节点，禁止无限循环；环路不能导致重复节点或路径爆炸。
5. **权重与置信度**：边传播权重、关系置信度、证据新鲜度参与排序和结果标注；人工确认关系优先于低置信度推断边；低置信度边不作为高确定性影响结论。
6. **未知语义**：缺失边或解析失败表示“未知”，不等同于“无影响”；结果中显式列出未解析/截断/低置信度项。
7. **排序**：默认按直接/加权影响距离、业务 `criticality`、传播权重、置信度、证据新鲜度排序；返回值附带排序依据，避免黑盒结论。
8. **业务上卷**：受影响 `application_service` 通过 `business_service --CONTAINS--> application_service` 反向上卷；上卷聚合不反向传播到其他业务服务。

#### 返回契约

建议返回结构包含：

```text
{
  start, as_of, direction, depth_used,
  truncated, truncated_levels,
  affected: [
    { ci_id, model, name, distance, severity, confidence,
      paths: [{ ci_id: [...], edges: [{ relation_type, direction, propagates, weight,
                                       confidence, evidence_source, observed_at }] }] }
  ],
  business_services: [...],
  unresolved: [...],
  counts: { affected, paths, truncated_levels, low_confidence }
}
```

要求：

- 所有被截断的分页/深度/路径数量必须显式标记，不允许静默丢弃；
- 支持分页和游标；大结果集按业务服务/主机聚合或分页返回；
- 路径必须可解释到关系类型、方向、证据和观测时间；
- 查询返回 `query_meta`（查询耗时、图版本/数据时间、截断原因），便于 AIOps 记录和复核。

#### 性能与容量约束

- 影响面查询必须有界：深度、节点数、路径数、并发数、超时时间可配置；
- 对高频故障域/热点 CI 结果做缓存或预计算，缓存键必须包含图版本/关系变更或 `observed_at` 水位，关系/CI 变更时失效；
- 异步批量和在线查询分离，批量发现/投影不得拖垮在线影响面查询；
- 对 EAV 查询和关系邻接查询设置索引与压测门槛；不在未验证前引入图数据库，先通过有界遍历、缓存/读模型或物化闭包满足需求；
- 跟踪指标：P50/P95/P99 延迟、遍历节点数、截断率、低置信度比例、未解析比例、缓存命中率。

### 时效、证据优先级与生命周期

#### 证据优先级

同一字段/关系存在多个来源时，不采用最后写入者覆盖，参考以下优先级并保留证据：

| 优先级 | 证据来源 | 说明 |
|---:|---|---|
| 1 | 人工审核/受控 override | 必须有操作者、原因、时间和复核记录 |
| 2 | 平台 API / 云 API | vCenter、HCI、OpenStack、公有云 API 等返回的对象和放置关系 |
| 3 | 云元数据 | 账号、region、zone、instance_type、tenancy 等 |
| 4 | DCIM / Redfish / BMC / SNMP | 物理机序列号、厂商、型号、机柜位置、物理端口等 |
| 5 | Agent / Edge 观测 | 只补充 OS/IP/主机名/架构等，不单独决定物理/虚拟类型 |
| 6 | 推断/推理 | 必须有规则 ID、置信度和证据，低置信度默认不进入强结论 |

关系边额外考虑 `evidence_source`、`confidence`、`observed_at` 和采集窗口；人工 curated 关系优先于采集器关系。同一层级来源冲突时进入 review，不静默选一条。

#### 数据时效、stale 与生命周期

- 每个模型/数据源定义 `observed_at` 最大新鲜度；建议按部署配置，不硬编码到模型常量；
- 服务实例、K8s Pod/Container 等高频易失对象使用较短 TTL；主机/平台/集群使用较长 TTL；人工治理关系不因未观测自动删除；
- 超过新鲜度窗口标记 `stale`，`stale` 实体仍可被查询但必须标明，AIOps 高确定性影响面默认降低权重或标注未知；
- 生命周期建议统一状态：`planned`、`in_use`、`maintenance`、`retired`、`archived`；与运行态健康状态分离；
- 源端消失先标记 `stale`，超过宽限期后进入 `retired`/review；禁止自动硬删除 CI、历史、证据和关系；
- 人工删除可使用 tombstone/suppressed 身份防止同一来源重建，历史仍可追溯；
- `valid_from`/`valid_to` 支撑按时间点查询；关系过期不代表立即删除，按查询 `as_of` 决定是否参与；
- 清理任务必须幂等、可审计、可恢复，并限制单批删除/归档数量；
- 治理字段（`environment`、`owner_team`、`criticality`）的 curated 值与 source-owned 事实冲突时进入 review，不以采集值覆盖人工治理结论，除非有显式 approve override。

### 故障域与传播边界

故障域必须有明确模型/关系，不依赖自由文本属性：

| 故障域 | 承载方式 | 起点展开/传播 | 说明 |
|---|---|---|---|
| 公有云账号/区域 | `platform(platform_type=public_cloud, account, region)` | `host --DEPLOYED_TO--> platform` 反向传播 | 平台默认按 provider+account+region 建 |
| 私有云/虚拟化/HCI 平台 | `platform` | `host/cluster --DEPLOYED_TO--> platform` 反向传播 | 集群作为更细故障域时优先经集群 |
| 集群 | `cluster` | `host/application_service --DEPLOYED_TO--> cluster` 反向传播 | 平台→集群→主机链路去重 |
| 可用区/zone | `host.zone` 属性用于查询/筛选；如需逐级传播则建显式 zone 故障域 CI/子平台并建立 `DEPLOYED_TO` | 关系驱动 | 属性不自动传播；是否为 zone 单独建模型在开放问题确认 |
| IDC/机房/机柜 | DCIM `dcim_idc`/`dcim_server_room`/`dcim_rack` | 起点沿 `HAS_LOCATION` 展开物理机，再由 `RUNS_ON` 传播 | 结构边只做起点展开，不参与后续传播 |
| 物理机 | `host(physical_server)` | `RUNS_ON` 反向传播到 VM/服务实例 | 无物理宿主证据不猜 |
| K8s 节点 | `k8s_node` | `service_instance --RUNS_ON--> k8s_node` 反向传播；`k8s_node --RUNS_ON--> host` 向上关联物理故障 | 节点故障影响其上 Pod/实例 |
| 应用/服务 | `application_service` / `service_instance` | `CALLS`、`DEPENDS_ON`、`RUNS_ON` 传播；`CONTAINS` 上卷 | 业务上卷不作为传播边 |

去重与边界：

- 同一主机可能同时通过 `platform` 和 `cluster` 到达，结果按 CI 去重；优先记录最细故障域路径（如平台→集群→主机），同时保留其他路径的解释但不得重复计数；
- 起点是故障域时，允许沿结构成员边展开初始成员；这不是故障传播，返回值需标注 `expanded_from_start`；
- 区域/可用区/机房/机柜等故障域只影响其真实成员；没有位置证据的云主机或物理机不伪造归属；
- 查询结果必须区分“确定性影响”“低置信度可能影响”“未知/数据缺失”。

### AIOps 双拓扑与节点映射

当前 AIOps 同时存在 manager 拓扑（`nodes.id`/`node_id`）和 CMDB 关系图（`ci_id`），数值相同不代表同一实体。方案要求：

- 建立确定性 CI ↔ manager Node 映射，使用外部身份映射表或专用映射表，键为 `(source_system, source_entity_type, source_id)`，例如设备指纹、节点 UID、APM 服务 ID、Edge enrollment ID；禁止按名称启发式映射；
- 映射状态支持 `active`/`aliased`/`replaced`/`retired`/`suppressed`，冲突和歧义进入 review；
- 工具按 ID 域使用：CMDB 工具使用 `ci_id`，manager 拓扑工具使用 `node_id`；需要跨图查询时通过 Resolver 获取映射，不把一个 ID 当另一个使用；
- 在映射和影子对账完成前，不把两张图合并成一个入口；对同一故障的影响面输出支持影子比对，记录差异（数据缺失、分类差异、关系缺失、截断）；
- 图中关系以 CMDB 的资产/关系语义为准，manager 的实时拓扑/运行态仍由 manager 提供；跨图结果需标注来源图、查询时间和置信度；
- 未映射实体返回 `unmatched`/`ambiguous`，AIOps 不得静默回退到名称匹配。

### 数据质量、权限、容量与治理

#### 数据质量指标

持续输出并告警以下指标（按模型/来源/环境分组）：

- 覆盖率：`host_kind`、`platform_type`、`DEPLOYED_TO`、`RUNS_ON`、`k8s_node --RUNS_ON--> host`、`service_instance --RUNS_ON--> host/k8s_node`、`CALLS`、`owner_team`、`criticality`、`environment`、`lifecycle_status`；
- 完整性：重复 CI、唯一键冲突、孤儿边、自环、非法方向/模型组合、缺少证据的边、未解析身份数；
- 新鲜度：`observed_at` 延迟分布、stale 比例、超过 TTL 未清理数量；
- 解析质量：Resolver `unmatched`/`ambiguous`/`stale` 比例、人工 review 队列年龄；
- 查询质量：影响面查询截断率、未解析路径比例、P95/P99 延迟、缓存命中率；
- 变更质量：无法解释的漂移数、source-owned 与 curated 冲突数、证据来源分布。

#### 权限、多租户与安全

- 模型级和 CI 行级访问控制，至少区分读、写、管理权限；AIOps 后台使用专用只读服务身份，无用户上下文时 fail-closed，不回退管理员；
- 明确租户/业务域隔离模型；当前 `tenantctx` 只代表调用者身份，不代表所有 CI 表天然有 `tenant_id`，新增多租户隔离必须单独评审并验证越权路径；
- 字段级敏感分级：PII、凭据、连接串、Token 不得进入普通属性、索引表或 `PropsJSON`；需要时只存秘密引用并按审批读取；
- 写入边界统一校验所有权：`source_owned` 只能由 Projection/受控采集写入，`curated` 只能由治理操作写入，冲突进入 review；覆盖页面前端/导入/通用 API/发现池/连接器所有路径；
- 操作审计记录操作者、来源、时间、旧值/新值和原因；敏感字段访问审计；
- 数据导出、MCP/API 返回和日志输出按权限和脱敏策略处理，不泄露凭据和高敏字段。

#### 容量与性能

- 在实施前明确容量基线：主机/平台/集群/节点数量、Pod 与短生命周期实例吞吐、CI 总数、关系总数、每日变更量、影响面查询 QPS 和最大深度；
- EAV 值表与关系表建立必要索引，关系边按 `(first_ci_id, second_ci_id, relation_type_id)` 保证唯一性/去重；`props_json` 不承担高频查询条件；
- 大批量采集/投影必须分批、限流、可续跑、带背压，不能触发全表扫描或长时间锁表；单批大小和并发可配置；
- 关系/邻接查询、有界多跳、缓存或读模型按压测结果选型；只有在基准证明关系模型不足时才评估图数据库；
- 历史表、证据、审计和 stale 数据有保留/归档策略，避免无限增长；
- 监控查询延迟、失败率、截断率、队列积压、数据库连接池和存储增长，并准备降级策略（缓存结果、限制深度、返回部分结果并标记）。

#### Schema 演进与治理

- 模型、属性、关系类型变更具备版本记录和变更审计；破坏性变更需兼容方案，不能静默改变枚举、唯一键、方向或传播语义；
- 模型/属性/关系词表有明确 owner/steward、审批和 review 流程；topocortex 语义变更需同步映射和回归测试；
- 发现/投影/人工录入产生的漂移通过对账报告和 review 队列处理；禁止无审查的 last-write-wins；
- 监控链接、拓扑视图、保存查询、AIOps 工具/提示词依赖稳定模型/属性标识，变更前提供别名或兼容读取；
- 定期执行只读数据巡检（覆盖率和一致性报表），作为发布和治理门槛。

## AIOps 消费语义

- **实体查询**：`_type:host host_kind:virtual_machine`、`_type:host host_kind:physical_server`；平台查询用 `_type:platform platform_type:public_cloud`。
- **告警定位**：告警/指标中的实例 ID、vCenter UUID、设备指纹、云实例 ID 通过外部身份映射定位 `host`，无匹配返回 `unmatched`，多匹配返回 `ambiguous`，不按名称首条猜测。
- **影响面**：
  - 物理宿主故障 → 沿 `RUNS_ON` 找到其上虚拟机 → 再沿 `RUNS_ON` 找到服务实例/应用；
  - 虚拟化/HCI/私有云平台故障 → 沿 `DEPLOYED_TO` 找到平台主机关联的 VM/服务；
  - 集群故障 → 沿 `DEPLOYED_TO` 反向找到集群内主机，再沿 `RUNS_ON`/`HAS_INSTANCE` 找到服务实例与应用；
  - K8s 节点故障 → 沿 `service_instance --RUNS_ON--> k8s_node` 反向找到 Pod/服务实例，再上卷应用服务；节点宿主故障经 `k8s_node --RUNS_ON--> host` 传播；
  - 应用/数据库/缓存/MQ 故障 → 沿 `CALLS` 反向找到调用方应用，沿 `DEPENDS_ON` 反向找到依赖该服务的应用，再沿 `HAS_INSTANCE`/`RUNS_ON` 定位实例与宿主，经 `CONTAINS` 上卷业务服务；
  - 公有云账号/区域故障 → 沿 `DEPLOYED_TO`/平台范围定位云主机；
  - 专属宿主机故障 → 沿 `RUNS_ON` 找到其上 ECS；裸金属 ECS 作为物理主机本身，通过 `DEPLOYED_TO` 关联平台，不伪造上级物理机；
  - 机柜/IDC 故障 → 沿 `HAS_LOCATION` 找到物理机，再由 `RUNS_ON` 传播到 VM；
  - 结构关系（`HAS_MEMBER`、`HAS_LOCATION`、`CONTAINS`、`HAS_INSTANCE`、`manage`、`COVERS`）不传播，需由 `only_propagating` 过滤。
- **监控链接**：使用现有按 CI 类型多链接与条件路由，按 `host_kind`、`platform_type`、`os` 区分物理机/虚拟机/云主机看板，避免模型合并后配置混乱。
- **业务上卷与实例下钻**：受影响应用通过 `business_service --CONTAINS--> application_service` 反向上卷业务服务；通过 `application_service --HAS_INSTANCE--> service_instance` 下钻实例；两类结构关系只用于展示和汇总，不作为故障传播边。
- **告警与运行态边界**：告警、事件、指标、Pod/Event、心跳、CPU/内存使用率等不建成 CMDB CI，也不写入 `host`/`platform`/`service_instance` 静态属性；告警通过外部身份映射解析到 CI，运行态继续实时查询 manager/监控。`lifecycle_status` 只表达治理状态，不表达当前健康状态。

## 建设优先级

- **P0**：`host`、`platform` 模型与外部身份；统一 Resolver 基础契约；`RUNS_ON`、`DEPLOYED_TO`、`HAS_MEMBER`、`HAS_LOCATION`；业务写入层/Projection API 的跨字段强约束；主机分类证据、证据优先级与基础 stale/TTL 规则。
- **P1**：`cluster`/Kubernetes 模型及工作负载层；服务层 `application_service --DEPLOYED_TO--> cluster/platform`、`service_instance --RUNS_ON--> host/k8s_node`、`k8s_node --RUNS_ON--> host`、`k8s_workload --HAS_INSTANCE--> service_instance`；`CALLS` 持续写入与采集契约；可观测性绑定、影响面查询与推理契约；治理字段类型升级（引用/受控枚举）；生命周期状态机和 K8s 短生命周期对象 TTL。
- **P2**：数据库/缓存/消息队列依赖模型与 `DEPENDS_ON`/`PUBLISHES_TO`/`SUBSCRIBES_TO` 词表评审；DCIM/IPAM/团队/SLA 关系补强；AIOps 双拓扑确定性映射与影子对账；数据质量看板、漂移检测、权限/多租户隔离、容量与性能验证、schema 演进和查询缓存/读模型。

## 验收标准

- 所有 `host` 实例 `host_kind` 非空且受控，分类证据（来源、观测时间、置信度）可审计；`tenancy` 合法且与 `host_kind` 匹配；`physical_server` 无 `RUNS_ON` 出边；`virtual_machine`/`cloud_instance` 无物理机柜 U 位冲突；
- 平台类型与 host_kind 组合合法；`physical_server` 关联 `public_cloud` 仅限 `tenancy=bare_metal`/`dedicated_host` 且有云 API 证据；云实例始终存在 `DEPLOYED_TO` 平台关系；`host` 上不存在与 `DEPLOYED_TO`/`RUNS_ON` 冲突的可写平台/宿主摘要字段；
- 标准公有云 ECS 不伪造物理宿主；专属宿主机上的 ECS 仅在云 API 返回放置关系时建立 `RUNS_ON`；裸金属 ECS 不建立指向其他物理机的 `RUNS_ON`；虚拟化/HCI/私有云主机在平台 API 可得范围内的 `RUNS_ON`/`DEPLOYED_TO` 覆盖率达到约定基线，未覆盖项明确进入 review；
- `cluster`/Kubernetes 模型字段和关系契约可验证：`cluster --DEPLOYED_TO--> platform`、`host --DEPLOYED_TO--> cluster`、`k8s_cluster --HAS_MEMBER--> k8s_node`、`k8s_node --RUNS_ON--> host` 存在且方向合法；`k8s_node` 不并入 `host`，节点身份不使用 node name 作为唯一键；
- 服务层关系完整可用：`business_service --CONTAINS--> application_service`、`application_service --HAS_INSTANCE--> service_instance`、`application_service --CALLS--> application_service`、`application_service --DEPLOYED_TO--> cluster/platform`、`service_instance --RUNS_ON--> host/k8s_node` 均可查询；
- 数据库、缓存、消息队列不被建成 `host`；托管实例实例 ID 走外部身份映射，自建实例有宿主证据才建 `RUNS_ON`；技术依赖边使用经评审的 `DEPENDS_ON` 语义并与旧 `depend` 区分；
- 所有核心模型具备公共属性契约：稳定身份、`environment`、`owner_team`/`owner`、`criticality`、`lifecycle_status`、`source_system`/`observed_at`；分类与关系证据可审计；
- 数据质量指标可用：至少统计 `host_kind`/`platform_type` 覆盖率、`DEPLOYED_TO`/`RUNS_ON`/`RUNS_ON(service_instance)`/`CALLS` 覆盖率、缺失证据数、重复 CI 数、孤儿边数、冲突/未分类数量；
- 禁止建模边界有回归检查：告警、事件、指标、Pod Event、运行态状态不进入 CMDB CI；不存在按云厂商/虚拟化产品拆分的并行主机模型；不存在 `is_virtual`/`is_physical` 互斥判断字段；
- 外部身份映射无静默覆盖；分类冲突/未分类数量、来源与 `observed_at` 可审计；
- AIOps 影响面方向语义测试通过：物理宿主→VM、平台→集群/主机、集群→主机、K8s 节点→服务实例、应用/数据依赖→调用方、服务实例→主机、机柜→物理机；业务上卷和实例下钻可用；结构关系不参与传播；
- 监控链接按 `host_kind`/`os`/`platform_type` 路由验证通过，支持变量/标签映射、CI 级覆盖和绑定预览；CI 属性不含凭据；
- 可观测性解析契约验证通过：`matched`/`unmatched`/`ambiguous`/`stale` 四种状态明确返回，告警/指标/Trace/日志来源可解析到唯一 CI，未匹配与歧义不自动创建或按名称首条匹配；
- 影响面查询契约验证通过：有界深度/节点/路径、去重、环路防护、按 CI 排序、结构起点展开、截断显式标记、路径证据可追溯；结构化结果与性能压测报告齐备；
- 时效与生命周期验证通过：各模型/来源有 `observed_at` 新鲜度与 TTL 策略，stale/retired/archived 状态转换可审计，Pod/服务实例有清理策略，禁止自动硬删除；
- AIOps 双拓扑映射验证通过：CI↔Node 映射确定性可查，未映射返回 `unmatched`/`ambiguous`，影子对账差异可分类并归零后按约定切换工具入口；
- 数据质量与治理验证通过：覆盖率和一致性指标有基线；AIOps 后台只读服务身份 fail-closed；字段所有权、敏感字段脱敏、操作审计和 schema/词表版本记录可用；
- 容量与性能验证通过：明确容量基线，关键索引/批量限流/查询超时/缓存失效策略和降级方案经压测验证；
- 文档与实现一致：关系词表、`inverse_of`、方向/传播/权重不漂移；纯文档阶段通过链接、路径与 `git diff --check` 检查。

## 开放问题

1. 平台模型命名：新建 `platform` 还是标准化现有 `virtual_platform` 并归并 `vmware` 等模型？需要评审命名与旧数据兼容方式。
2. 主机唯一键：`host_uuid` 作为内部 canonical 键，是否保留现有 `host.external_id` 作为兼容投影字段；`server/vserver` 的 `uuid` 是否全部可作为 `host_uuid` 直接复用，需基于生产盘点结果决定。
3. 关系词表：`DEPLOYED_TO` 是否正式扩展为“主机/工作负载→平台/环境”的通用语义，还是新增 `PROVIDED_BY`/`HOSTED_ON` 类型？须与 topocortex 语义权威及 connector 映射确认，并修正类似 `HAS_INSTANCE` 的 `inverse_of` 漂移。
4. 公有云平台层级：默认按 `provider + account + region` 建 `platform`；是否再把 account 抽象为独立平台/租户 CI、以及区域/可用区是否作为子级模型，需要结合实际云账号数量与多租户需求确认。私有云/HCI 是否单独建 cluster 模型，以及物理节点与平台、集群的归属层级。
5. 云厂商差异：各公有云是否暴露专属宿主机/裸金属放置关系、宿主序列号或机柜信息，需要按厂商 API 能力逐项确认；不能暴露的字段保持未知，不降低校验要求。
6. `platform` / `host` 治理字段（owner、criticality、environment）的来源和责任人；是否需要新增平台级 ACL/敏感信息隔离。
7. 生产虚拟化/超融合/私有云 API 的实际可达性与分辨率（是否能获得 VM→物理宿主），需在只读盘点中确认后再定回填覆盖率目标。
8. 私有云 `cloud_instance` 与 `virtual_machine` 的固定划分规则需按各平台实际 API 语义确认；嵌套虚拟化（虚拟机/云主机上再运行 VM）是否纳入模型，还是默认禁止并在遇到时进入 review，需评审后确定。
9. 集群模型命名与标准化：新建统一 `cluster`，还是标准化现有 `k8s_cluster` 并增加 `cluster_type`？虚拟化/HCI 集群与 Kubernetes 集群是否共用模型；`host --DEPLOYED_TO--> cluster` 已在 M0 冻结为传播方向，`HAS_MEMBER` 仅用于无反向传播规则的模型对（如 `k8s_cluster -> k8s_node`）。
10. 技术依赖词表：`application_service -> database/cache/message_queue` 使用 `DEPENDS_ON` 还是新增 `USES` 等词表？传播属性、权重、边属性及与业务 `DEPENDS_ON`/旧 `depend` 的区分需由 topocortex 评审确认。
11. 依赖对象模型复用：生产已有的 `db_cluster`/`database`/`cache`/消息队列模型如何标准化，数据库/缓存/MQ 字段和外部身份契约，以及网络设备、负载均衡、存储模型纳入 AIOps 的优先级。
12. 可用区/zone 故障域：使用 `host.zone` 属性做检索和影响面筛选，还是建立显式 zone 故障域 CI/子平台并参与传播？取决于多云多可用区故障域是否需要作为独立传播源。
13. Kubernetes 工作负载层：`k8s_workload` 是否需要作为独立稳定 CI，`k8s_workload --HAS_INSTANCE--> service_instance` 与现有 `application_service --HAS_INSTANCE--> service_instance` 的边界，以及 Pod/Container 的 TTL、清理宽限期和标签 allowlist 配置。
14. 异步与数据库关系词表：`PUBLISHES_TO`、`SUBSCRIBES_TO`、`REPLICATES_TO` 的命名、方向、传播属性和权重需与 topocortex 评审；主从数据库和消息队列故障是否默认进入主传播图。
15. 双拓扑映射归属：CI↔manager Node 映射使用现有外部身份表还是独立映射表，字段/状态机/owner 如何定义，以及影子对账差异达到什么门槛后才允许切换工具入口。
