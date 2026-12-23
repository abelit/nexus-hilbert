# CMDB 主机模型与平台模型设计

日期：2026-12-23
状态：草案（待评审）
范围：`internal/cmdb` 模型/属性/关系、AIOps 消费语义、监控关联与存量迁移设计
关联：[RFC-011](../rfc/RFC-011-cmdb-service-layer-model.md)、[RFC-012](../rfc/RFC-012-infra-cmdb-controlled-projection.md)、[关系来源与证据](cmdb-relation-provenance.md)、[关系方向映射](cmdb-relation-direction-mapping.md)、[AIOps 拓扑入口](aiops-topology-entries.md)

## 背景与问题

AIOps 需要把主机、虚拟化平台、宿主物理机、机柜/IDC、业务服务连成一张可遍历、可解释的图。当前 CMDB 已具备关系词表和部分基础设施模型，但生产只读盘点（2026-12-23）显示主机语义仍然分散：

- 生产有 95 个 CI 模型，`server`（物理机）78 条、`vserver`（虚拟机）303 条、`host`（主机）仅 1 条；
- `host` 是 RFC-012 的投影锚点，14 个属性全部为 `source_owned`，没有 `host_kind`、负责人、关键级别等治理字段，且没有关系规则；
- `server` 61 个属性、`vserver` 59 个属性，二者均未继承 `base_model`，唯一键均为 `uuid`，字段命名和类型不一致；
- `vserver` 的 `host_ip` 填充 0/303、`host_name` 1/303、`vserver_type` 0/303，模型规则中也没有 `vserver -> server` 的 `RUNS_ON`；物理宿主故障无法推导虚拟机影响面；
- `virtual_platform` 7 条、`vmware` 1 条，缺少统一的平台模型与主机—平台关系；
- `k8s_cluster`/`k8s_node` 均 0 实例；新三层服务模型已生成但治理字段大量为空。

因此需要设计统一的 **host 模型**与 **platform 模型**，明确三件事：

1. 主机是物理机、虚拟机还是云主机；
2. 主机来自哪个平台（公有云、私有云、虚拟化、超融合或物理机）；
3. 虚拟机的具体物理宿主是谁，以及该关系如何参与 AIOps 影响传播。

## 目标

- 用单一 `host` 模型统一表达物理机、虚拟机和云主机，保留子类差异；
- 用 `platform` 模型统一表达公有云、私有云、虚拟化平台、超融合平台；物理机通过位置和属性表达，不强行伪造平台；
- 通过类型化关系表达主机与平台、虚拟宿主、机柜/IDC 的拓扑；
- 通过外部身份映射确定“来自哪个平台/来源系统”，禁止用主机名、IP、模型名猜测；
- 为 AIOps 影响面、告警定位、监控路由和 RCA 提供稳定字段与遍历语义；
- 所有模型字段带明确所有权（curated / source_owned / observed / system）与证据，支持增量迁移和回滚。

## 非目标

- 不把集群、机柜、RAM/硬盘/网卡组件模型、服务实例、运行态指标并入 `host`；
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
平台 / 集群                      --HAS_MEMBER-->  物理节点/主机（结构关系，不传播）
机柜                             --HAS_LOCATION--> 物理机（不传播）
```

根因/影响传播方向由关系类型语义决定，不由调用方自行判断：`DEPLOYED_TO` 和 `RUNS_ON` 为 `dst_to_src` 传播关系，结构关系不参与故障传播。

### Host 模型

模型名建议 `host`（显示名“主机”），由管理员显式 bootstrap 创建，不隐式猜测部署方模型。

#### 身份

| 字段 | 约束 | 所有权 | 说明 |
|---|---|---|---|
| `host_uuid` | 必填、唯一、不可变 | `system` | 内部 canonical 身份；不从主机名/IP 生成 |
| `external_id` | 可空/兼容字段 | `source_owned` | 迁移期保留现有投影与来源标识；长期由外部身份映射表承担多来源别名 |
| `name` / `hostname` | 可索引 | `curated` / `source_owned` | 展示名与主机名分离；改名不改变身份 |
| `ip_addresses` | 列表、索引 | `source_owned` | 一个主机可多地址；不作为身份 |

外部身份通过 `c_ci_external_identities` 建立 `(source_system, source_entity_type, source_id) -> host CI` 映射，一台主机可有多条活跃/别名身份。`server`/`vserver` 存量 `uuid`、manager 设备指纹、vCenter moId、HCI VM UUID、云实例 ID 均作为外部身份进入映射；冲突进入 review，不静默合并。

#### 公共属性

| 字段 | 类型/约束 | 所有权 | 说明 |
|---|---|---|---|
| `host_kind` | choice，必填，索引 | `system`/`curated`（带证据） | `physical_server` / `virtual_machine` / `cloud_instance` |
| `environment` | choice，必填 | `curated` | 生产/测试/开发等，禁止随意值 |
| `owner_team` / `owner` | reference | `curated` | 优先团队/角色，不存放个人敏感信息 |
| `criticality` | choice，必填 | `curated` | AIOps 排序与业务影响上卷 |
| `lifecycle_status` | choice | `curated` | 规划/在用/维护/退役；与运行态健康区分 |
| `os` / `os_version` | text，校验 | `source_owned` | 统一命名，兼容 server/vserver 的 `os_type`/`os_version` |
| `arch` / `kernel_version` | text | `source_owned` | 统一架构字段 |
| `cpu_count` / `mem_total_bytes` / `disk_total_bytes` | int/数值，统一单位 | `source_owned` | 统一为核与字节，避免 `ram_size` 文本混用 |
| `source_system` / `observed_at` | text/datetime | `observed` | 最近观测来源与时间，支撑新鲜度判断 |

#### 物理机专属属性

仅 `physical_server` 使用：`serial_number`、`vendor`、`model`、`asset_tag`、`idc`、`rack`、`rack_unit_start`、`rack_unit_count`。其中序列号/厂商/型号来自 DCIM、Redfish、SNMP 或设备发现；机柜位置也可由 `dcim_rack --HAS_LOCATION--> host` 表达，属性与关系保持一致。

#### 虚拟机/云主机专属属性

- 虚拟化：`virtualization_platform`（choice：`kvm` / `vmware` / `hyperv` / `xen` / `hci` / `other`）、集群/资源池引用、VM UUID；
- 公有云：`cloud_provider`（choice：`aliyun` / `tencentcloud` / `huaweicloud` / `aws` / `azure` / `other`）、`cloud_account`、`region`、`zone`、`instance_type`、`instance_id`、`tenancy`（`shared` / `dedicated_host` / `bare_metal`）、`dedicated_host_id`；
- 宿主引用优先使用 `RUNS_ON` 关系；属性可作为只读摘要，但不得与关系冲突。

#### 类型约束（服务端校验）

- `physical_server` 不能作为 `RUNS_ON` 的源指向另一台主机；可以是 `RUNS_ON` 的目标；可以挂机柜位置；不得填写云厂商/云实例字段，但**公有云裸金属 ECS 与专属宿主机**例外：允许 `platform_type=public_cloud` 且 `tenancy=bare_metal`/`dedicated_host`，必须有云 API 证据；
- `virtual_machine` 必须有虚拟化平台信息；有宿主时必须 `RUNS_ON` 到 `physical_server`；不得挂物理机柜 U 位；
- `cloud_instance` 必须有 `cloud_provider`（至少），归属 `public_cloud`/`private_cloud` 平台；`tenancy` 默认 `shared`，仅 `dedicated_host`/`bare_metal` 需要对应证据；标准共享 ECS 的物理宿主未知时不创建虚假关系，专属宿主机场景仅在云 API 返回宿主信息时创建 `RUNS_ON`；
- 所有主机必须有非空 `host_kind` 和 `environment`；缺少/冲突进入 review 队列，不使用默认值掩盖。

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
| `private_cloud` | OpenStack、ZStack、华为云 Stack 等 | `virtual_machine` / `cloud_instance` | 取决于平台是否暴露宿主；不暴露时到集群/区域 | 私有云 API、租户/项目元数据 |
| `public_cloud` | 阿里云、腾讯云、华为云、AWS 等 | `cloud_instance`；裸金属/专属宿主机 `physical_server` | 标准 ECS **通常不可知，禁止伪造物理机关系**；专属宿主机/裸金属按云 API 证据 | 云 API/元数据、实例 ID、账号、地域、可用区、专属宿主机 ID |

`platform` 的 `platform_type` 是平台类别的唯一真相源。`host` 上如需 `platform_type` 做快速检索，只能作为同步生成的只读冗余字段，不能人工双写；AIOps 以关系与平台 CI 为准。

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

### 关系模型

沿用现有词表的方向与传播语义，不翻转已发布关系，不改变 `RUNS_ON`/`DEPLOYED_TO` 的方向定义：

| 边 | 存储方向 | 语义 | 传播 | 约束 |
|---|---|---|---|---|
| `host(virtual/cloud) --RUNS_ON--> host(physical)` | 源工作负载→目标宿主 | VM/云主机运行在物理宿主上 | 是 | 源 `host_kind` ∈ {virtual_machine, cloud_instance}，目标为 physical_server；`cloud_instance` 仅在 `tenancy=dedicated_host` 且有云 API 放置证据时创建；标准共享 ECS 不创建 |
| `host --DEPLOYED_TO--> platform` | 主机→平台 | 主机由平台提供/部署于平台 | 是 | 平台类型与 host_kind 匹配；`physical_server` 仅允许在公有云裸金属/专属宿主机且 `tenancy=bare_metal`/`dedicated_host` 时关联 `public_cloud` 平台 |
| `platform --HAS_MEMBER--> host(physical)` | 平台/集群→成员节点 | 超融合/私有云/裸金属平台的物理节点成员 | 否 | 仅用于物理节点或平台成员统计；不替代 RUNS_ON |
| `dcim_rack --HAS_LOCATION--> host(physical)` | 机柜→宿主 | 物理机位于机柜 | 否 | 仅 physical_server |
| `service_instance --RUNS_ON--> host` | 服务实例→主机 | 运行实例所在主机（物理/虚拟/云均可） | 是 | 现有服务层关系沿用 |
| `manage` / `MANAGES` | 人员/团队→资源 | 负责人/团队归属 | 否 | 现有语义沿用 |

说明：

- **`RUNS_ON` 与 `DEPLOYED_TO` 都要有**：`RUNS_ON` 回答“具体在哪台物理机器上”，`DEPLOYED_TO` 回答“由哪个平台/环境提供/管理”。平台 API 不暴露宿主时只能写后者。
- **平台集群层级**：如果部署已有独立集群模型（如 `k8s_cluster`、虚拟化集群），继续保持独立 CI；平台与集群、集群与主机之间用 `HAS_MEMBER`/`DEPLOYED_TO` 表达，具体以现有本体确认，不把集群合并到 `host`。
- **故障传播**：平台故障沿 `DEPLOYED_TO` 反向（`dst_to_src`）影响其上主机；物理宿主故障沿 `RUNS_ON` 反向影响其上 VM；结构 `HAS_MEMBER`/`HAS_LOCATION` 不进入故障传播遍历。
- **关系身份**：后续需将边唯一键扩展为 `(first_ci_id, second_ci_id, relation_type_id)`，并写入 `evidence_source`/`observed_at`/`confidence`；本轮设计不改变现有实现，但要求新关系和迁移边都带来源与观测时间。

### 来源判定、证据与冲突

#### 判定顺序

1. 平台 API / 云 API（vCenter、KVM、Hyper-V、HCI、OpenStack、公有云）给出平台归属、集群、宿主和实例 ID；
2. 平台/云元数据（云账号、地域、可用区、实例类型）；
3. 物理侧证据（DCIM、Redfish、SNMP、BMC、序列号/厂商/型号、机柜）；
4. Edge/Agent 只补充 OS/IP/Agent 身份，不单独作为物理/虚拟判定依据（Edge 本身也可能运行在 VM 中）。

#### 外部身份与冲突处理

- 外部身份键 `(source_system, source_entity_type, source_id)` 唯一；同一主机可有多条身份（aliases）。
- `host_kind` 和平台归属属于可审计的分类结果，必须记录来源、观测时间和证据（`evidence_source`/`observed_at`/`confidence`，或等价模型字段）；
- 不同来源冲突时进入 review/冲突队列，不按最后写入者覆盖；
- 公有云无法取得物理宿主时，保留 `DEPLOYED_TO` 平台/区域关系和未知标记，不填写猜测关系。

#### 生产字段与来源映射示例

| 旧模型/字段 | 目标表达 |
|---|---|
| `vserver.uuid` | 外部身份 `uuid` + 迁移为 `host_uuid`；`host_kind=virtual_machine` |
| `vserver.host_ip`/`host_name` | 经审核回填为 `RUNS_ON` 物理宿主；禁止直接当 identity |
| `server.uuid` | 外部身份 `uuid` + `host_uuid`；`host_kind=physical_server` |
| `server.sn`/厂商/机柜/U 位 | 物理机属性 + `HAS_LOCATION` 关系 |
| 当前 `host.external_id` | 外部身份 / 来源标识；迁移到 canonical `host_uuid` |
| `virtual_platform` / `vmware` | 归并为 `platform`（`platform_type=virtualization`/`hci`/等），保留原 ID 映射 |
| 阿里云/腾讯云/华为云/AWS 发现模板（标准 ECS） | `platform`（`public_cloud`，按 provider+account+region）+ `host`（`cloud_instance`，`tenancy=shared`）+ 外部身份实例 ID；不创建物理宿主关系 |
| 专属宿主机（DDH）上的 ECS | `host(cloud_instance)` + `DEPLOYED_TO` 平台；云 API 返回专属宿主机时 `RUNS_ON` 指向专属宿主机（`host_kind=physical_server`） |
| 公有云裸金属 ECS | `host(physical_server, tenancy=bare_metal)` + `DEPLOYED_TO` 平台；本身是物理机，不创建其他物理宿主关系 |

## AIOps 消费语义

- **实体查询**：`_type:host host_kind:virtual_machine`、`_type:host host_kind:physical_server`；平台查询用 `_type:platform platform_type:public_cloud`。
- **告警定位**：告警/指标中的实例 ID、vCenter UUID、设备指纹、云实例 ID 通过外部身份映射定位 `host`，无匹配返回 `unmatched`，多匹配返回 `ambiguous`，不按名称首条猜测。
- **影响面**：
  - 物理宿主故障 → 沿 `RUNS_ON` 找到其上虚拟机 → 再沿 `RUNS_ON` 找到服务实例/应用；
  - 虚拟化/HCI/私有云平台故障 → 沿 `DEPLOYED_TO` 找到平台主机关联的 VM/服务；
  - 公有云账号/区域故障 → 沿 `DEPLOYED_TO`/平台范围定位云主机；
  - 专属宿主机故障 → 沿 `RUNS_ON` 找到其上 ECS；裸金属 ECS 作为物理主机本身，通过 `DEPLOYED_TO` 关联平台，不伪造上级物理机；
  - 机柜/IDC 故障 → 沿 `HAS_LOCATION` 找到物理机，再由 `RUNS_ON` 传播到 VM；
  - 结构关系不传播，需由 `only_propagating` 过滤。
- **监控链接**：使用现有按 CI 类型多链接与条件路由，按 `host_kind`、`platform_type`、`os` 区分物理机/虚拟机/云主机看板，避免模型合并后配置混乱。
- **运行态边界**：在线状态、CPU/内存使用率、Pod/Event、心跳等继续实时查询 manager/监控，不写入 `host`/`platform` 静态属性；`lifecycle_status` 只表达治理状态。

## 兼容与迁移

本次仅产出设计，不执行迁移。目标迁移采用 **新增目标模型 + 旧模型只读保留 + 映射账本关联**，不原地修改 `server`/`vserver` 的类型 ID，不硬删除旧数据。

### 迁移原则

- **只增量、可回滚**：先建模型/属性/规则，再迁实例和关系，最后切引用；旧模型、旧边和历史始终保留，验证通过后只做只读/停用。
- **先身份后数据**：先建立外部身份和 canonical host 映射，再做属性转换和关系回填；禁止按名称/IP 直接合并重复 CI。
- **dry-run 与幂等**：每个批次先只读规划；真实执行按 `(batch_id, item_key)` 幂等，可断点续跑，逐项输出 `applied/unchanged/conflict/rejected` 和稳定原因码。
- **不静默转换或丢弃**：无法解析/单位不确定/类型冲突的值进入 review；密码、运行态数据不迁移为静态属性。
- **先影子后切换**：AIOps 影响面与监控引用在旧/新模型上并行比对，未解释差异归零后再切换引用。
- **禁止跨边界改动**：不将集群、机柜、RAM/硬盘/网卡、服务实例或运行态指标并入 host/platform；不修改历史表原有记录。

### 迁移对象与工具

| 对象 | 来源 | 目标 | 迁移方式 |
|---|---|---|---|
| 模型定义 | `server`、`vserver` | `host` | 新建标准 host；旧模型保留只读并注册别名，不重命名、不原地改 type_id |
| 模型定义 | `virtual_platform`、`vmware` 等平台类模型 | `platform` | 建统一 platform；旧模型保留映射/别名 |
| 属性定义 | `server`/`vserver`/`host` 的 bindings | `host` 标准属性绑定 | 语义/类型一致的共享属性复用现有 attr ID；不一致或新增字段新建属性，不改变旧模型绑定和共享属性标志 |
| 平台属性 | `virtual_platform`、`vmware` 等模型属性 | `platform` 属性 | 字段映射后绑定，缺失字段按证据回填 |
| 实例数据 | `server`/`vserver`/当前投影 `host` | 新 `host` 实例 | 创建新 CI + `c_ci_layer_mappings`/迁移映射表记录 `old_ci_id -> new_ci_id`；旧 CI 保留只读 |
| 实例数据 | `virtual_platform`/`vmware`/云平台发现数据 | 新 `platform` 实例 | 同上，保留外部身份与旧 ID 映射 |
| 关系规则 | 现有 `ci-type-relations` | 新 host/platform 关系规则 | 新增 host 自相关、host→platform、platform→host(physical) 等规则；旧规则保留兼容 |
| 实例边 | `c_ci_relations` | 新 CI 之间的关系边 | 按映射创建新边并写入 provenance；旧边保留，冲突人工审核；不原地改旧边类型 |
| 外部身份 | `server/vserver.uuid`、`host.external_id`、manager 指纹、云实例 ID 等 | `c_ci_external_identities` / 等价映射表 | 多来源别名 + canonical key；冲突进入 review |
| 引用配置 | 监控链接、拓扑视图、发现规则、AIOps/前端配置等 | 新类型/新 CI | 按映射表迁移或双读兼容，见“引用迁移清单” |

**工具入口建议**沿用现有 `nexus-hilbert-cmdb` 命令风格，提供只读规划、应用和回滚：

```bash
# 只读：输出模型/属性/实例/冲突/计划迁移清单，不写任何表
nexus-hilbert-cmdb --plan-host-migration [--out report.json]

# 应用：默认 dry-run；按批次幂等执行，写入迁移账本与映射
nexus-hilbert-cmdb --apply-host-migration --dry-run
nexus-hilbert-cmdb --apply-host-migration --batch-size 200 --batch-id host-migration-2026-12-23

# 回滚：按批次撤销目标 CI/边与映射；不删除旧模型、旧 CI 和历史
nexus-hilbert-cmdb --rollback-host-migration --batch host-migration-2026-12-23 --dry-run
```

迁移账本参考现有投影账本/映射表模式，至少记录：`batch_id`、`item_key`、来源类型/来源 CI ID、目标 CI ID、动作、状态、原因、字段变更摘要、操作者、`observed_at`、时间戳；目标表创建与映射写入在同一事务中，重复批次返回原始结果。

### 属性映射矩阵

#### 身份与公共属性

| 来源字段 | 目标字段 | 转换规则 | 冲突/缺失处理 |
|---|---|---|---|
| `server.uuid` / `vserver.uuid` | `host_uuid` | 若全局唯一且为合法 UUID 直接复用为 canonical host_uuid；否则生成并建立旧 UUID 外部身份 | 重复/非法 UUID 进入 review；不得覆盖已有 host |
| 当前 `host.external_id` | 外部身份 + 兼容 `external_id` 属性 | 保留 `manager:device:<fingerprint>` 到 host 的映射；canonical 改用 `host_uuid` | 与旧 uuid 冲突时进入 review，不自动合并 |
| `name`、`alias`、`server_name`、`vserver_name` | `name` / `hostname` | `name` 取展示名；`hostname` 取明确主机名字段（`server.host_name`/`vserver.host_name`/`vserver_name`/name），空则保留空并标记 | 名称不作为身份；同名不同 UUID 不合并 |
| `environment` | `environment` | choice 值校验 | 非法/空进入 review |
| `status`、`data_status` | `lifecycle_status` | 受控映射：`active`→`in_use`、`deprecated`→`retired`、`inactive`→`inactive`；`offine` 拼写按 `offline` 修正后审核 | 未知值进入 review，不静默置默认 |
| `data_owner`、`ops_owner` | `owner` / `owner_team` | 引用类型校验；`data_owner`→`owner`；`ops_owner` 在目标引用可解析时→`owner_team` | 引用缺失/类型不匹配时保留旧值并进入 review |
| `os_type`、`os_version`、`os_architecture`/`machine_architecture`、`kernel_version`、`os_family`/`os_distribution` | `os`、`os_version`、`arch`、`kernel_version`、可选 legacy 属性 | 统一 OS 命名；架构枚举归一 | 空值允许；非法值进入 review |
| `cpu_count`、`logic_cpu_count` | `cpu_count`；可选 `logical_cpu_count` | 整数校验；保留原字段为 legacy 属性 | 非数值进入 review |
| `ram_size` | `mem_total_bytes` | 解析数值+单位（GB/MB/GiB/MiB/B），统一换算字节；仅当原文可解析时转换 | 无法解析/单位为空的进 review；不猜默认值 |
| `harddisk`、`hd_size`、`disk_usage` | `disk_total_bytes`（仅静态容量）+ 运行态不迁 | `hd_size` 可解析则转换；`disk_usage` 视为运行态不迁入 host | 无法解析进 review；`disk_usage` 保留旧模型/实时数据源 |
| `ip`、`private_ip`、`public_ip`、`ctc_ip`/`cnc_ip`/`cmc_ip` | `ip_addresses`（列表） | 去重、按 IP 格式校验；可保留 primary/来源信息为可选属性 | 非法 IP 进入 review；`vserver.host_ip` 不映射为自身 IP |
| `sn` / `serial_number`、`manufacturer`、`device_spec`、`model` | `serial_number`、`vendor`、`model` | 物理机属性；保留原值 | 仅 physical_server/裸金属；其他类型带值进入 review |
| `server_room`、`rack`、`u_start`、`u_count`、`idc` | `idc`、`rack`、`rack_unit_start`、`rack_unit_count` + `HAS_LOCATION` | 位置关系与属性一致；通过 DCIM/机柜解析 | 仅 physical_server；解析不到的保持属性值/review |
| `maintype`、`subtype`、`host_role`、`roles` | `roles`/可选 `host_role` | 保留角色语义；`host_role=vm` 视为虚拟化宿主机角色，不改变 physical_server | 存储设备（如 `maintype`/样本为存储）拆出或 review |
| `vserver_type`、`host_ip`、`host_name`、`kvm_uuids` | 不作为 host 自身属性 | `vserver_type` 作为平台/虚拟化证据；`host_ip`/`host_name`/`kvm_uuids` 作为 `RUNS_ON` 候选证据，必须解析到具体 host 并带证据 | 解析不到不创建边，进入 review |
| `platform_provider` 等平台字段 | `platform.platform_type`/`platform_vendor`/`scope` | 按平台类型表映射；`virtual_platform` 映射 virtualization/private_cloud/hci 等 | 未知 provider 进入 review |
| `instance_id`、`cloud_provider`、`cloud_account`、`region`、`zone`、`instance_type`、`tenancy` | cloud 专属属性 + `platform` | 云 API/元数据来源；标准 ECS `tenancy=shared`；DDH/裸金属按证据 | 无来源证据不归类；不伪造物理宿主 |
| `oneagent_id` | `oneagent_id` | 保留索引字段 | — |
| `password` | **不迁移** | 禁止进入 host 普通属性；需要时仅保留秘密引用并经审批 | 进入安全检查/人工处理，不复制明文 |
| `run_status`、`boot_time`、`listen_ports`、`disk_usage`、`status` 运行态、`mon_*` 监控配置、`container status/start_time/restart_count` 等 | 不作为 host 静态属性 | 运行态保持实时查询/旧模型只读；监控配置按 CI monitoring link 迁移/另评 | 不写入 host；监控链接迁移见引用清单 |

### 实例迁移步骤

1. **M0 基线与盘点**：备份数据库并记录 binlog/一致性点；全量盘点 `server`/`vserver`/`host`/平台模型的实例数、属性覆盖、唯一值重复、关系规则与边数、监控/拓扑/发现/告警引用；输出差异报表，不写数据。
2. **M1 模型与属性契约**：创建 `host`、`platform` 模型及属性绑定、关系规则、字段所有权/choice/required/index；旧模型保留只读与别名。属性定义和关系规则变更需幂等，不改变旧模型绑定。
3. **M2 身份与分类**：为 `server`/`vserver`/当前 `host`/平台/manager device/云实例建立外部身份映射；执行 `host_kind` 分类与平台归类；冲突、存储设备、名称/IP 歧义进入 review；不得静默合并。
4. **M3 实例数据迁移**：按映射创建目标 CI 与属性值（含单位换算/类型校验/枚举映射）；写入映射账本与外部身份；已有 `host` 投影实例优先复用或按映射关联，避免重复 CI；每批 dry-run 后执行，失败批次可续跑。
5. **M4 关系与规则迁移**：新增/验证 host/platform 关系规则；根据映射将旧边迁移为新 CI 之间的边（或按批次新建边），补 `evidence_source`/`observed_at`/`confidence`；旧边保留只读；检查自环、重复边、方向/传播语义和基数。
6. **M5 引用切换**：迁移监控链接、拓扑视图、发现目标/规则、保存查询、AIOps 工具/提示词、前端导航、federation/external MCP 等引用；旧模型别名在过渡期聚合查询。
7. **M6 对账与收敛**：数量/字段/身份/关系对账；AIOps 影响面影子比对；差异清零、监控预览通过、保留一个发布周期后，将旧模型设为只读/停用（不删数据），保留旧 ID 映射供历史查询。

### 引用迁移清单

| 引用/数据 | 现有方式 | 迁移策略 |
|---|---|---|
| 监控链接 `ci_monitoring_links` | 按 `ci_type_id` 唯一/多条件链接 | 将 `server`/`vserver` 链接映射到 `host`，用现有多链接条件（`host_kind`/`os`/`platform_type`）合并路由；冲突链接进入 review 并保留旧配置只读；预览测试覆盖 |
| 拓扑视图 `c_topology_views` | `central_node_type`、`path` 存模型 ID | 用模型 ID 映射替换为 `host`/`platform`；旧视图保留只读或复制新视图；布局 `option` 重新保存/校验 |
| 发现规则/目标/发现池 | `type_id` 指向模型；`auto_accept` 写入 | 映射到 `host`/`platform`；过渡期禁止重复采集器并行写入同一 CI；池中待审项按映射处理；`k8s_cluster/k8s_node` 保持独立 |
| 投影/外部身份 | `c_ci_external_identities`、projection 批次/唯一键 | 新 `host` canonical UUID 与外部身份映射；保留旧 `external_id` 兼容属性与批次账本；重放旧批次仍可定位旧/新映射 |
| 历史/审计表 | `c_records`、`c_attribute_histories`、关系/触发历史按旧 type_id/CI ID | 不重写历史；通过映射表解析旧 CI/模型到新 host 展示；保留旧模型查询入口 |
| AIOps 工具/提示词/保存查询 | `_type:server`/`_type:vserver`、模型名/ID 过滤；后台 fail-closed 需服务身份 | 过渡期 alias 展开到 `host`（按 `host_kind` 过滤），提示词/工具测试更新；后台只读身份与解析契约按 RFC-012 P2 实施 |
| 前端模型导航/搜索/列订阅 | 模型 ID/名称、字段订阅 | 映射旧模型入口到 host/platform 或明确禁用；字段订阅按属性名/ID 映射；历史别名显示 |
| 云发现模板/基础设施同步 | 阿里云/腾讯云/华为云/AWS ECS、vSphere/KVM 等目标模型 | 云 ECS → host(cloud_instance, tenancy) + platform(public_cloud)；DDH/裸金属按设计；vSphere/KVM/HCI 平台 → platform + host + RUNS_ON；旧 vserver 目标停写或映射 |
| Federation / external MCP / 告警绑定 | 模型名/类型 ID、CI 引用 | 更新模型映射/接口白名单/契约测试；告警→CI 绑定使用外部身份映射；不直接按旧类型名回退 |

### 对账、验收门槛与回滚

**迁移批次门槛**：

- M0：备份可恢复演练通过；基线报表与冲突清单已归档；
- M1：模型/属性/规则 dry-run 幂等；应用后旧模型/旧 API 无回归；
- M2：身份唯一性检查通过；未分类/冲突数量与责任人清单明确；
- M3：源实例数与映射数一致；重复目标 CI=0；required/choice 非法=0；不可迁移项进入原因队列；
- M4：新关系方向/传播语义测试通过；物理→虚拟非法关系=0；旧边仍可读；
- M5：监控链接预览、拓扑视图、搜索与 AIOps 抽样验证通过；
- M6：AIOps 影响面影子对账未解释差异=0；业务上卷覆盖率达标；旧模型只读后无核心引用；一个发布周期后评审停用。

**对账指标**（建议落库并在迁移报告中输出）：

- 源/目标/映射数量差、按模型/属性/状态分组计数；
- 重复 `host_uuid`/外部身份冲突/未解析引用数；
- `host_kind`/`platform_type` 缺失与非法组合数；
- `RUNS_ON`/`DEPLOYED_TO`/`HAS_MEMBER` 覆盖率与非法方向边数；
- 未解释属性差异数（旧模型只读后不再变化）；
- 迁移前后 AIOps 影响面差异分类（数据、分类、关系缺失、截断）。

**回滚**：

- 每次应用前保留数据库备份和批次账本；按 `batch_id` 撤销：删除本批新建的目标 CI/边/外部身份，保留旧模型、旧 CI、旧边、历史与映射表（可标记 deprecated）；
- 引用切换前回滚只需关闭映射开关/回退引用配置；切换后按映射反向切回旧 type_id；
- 禁止硬删除旧模型/旧实例；密码与敏感属性清理单独走审计流程，不在迁移回滚中恢复明文。

## 验收标准

- 所有 `host` 实例 `host_kind` 非空且受控；`physical_server` 无 `RUNS_ON` 出边；`virtual_machine`/`cloud_instance` 无物理机柜 U 位冲突；
- 平台类型与 host_kind 组合合法；`physical_server` 关联 `public_cloud` 仅限 `tenancy=bare_metal`/`dedicated_host` 且有云 API 证据；
- 标准公有云 ECS 不伪造物理宿主；专属宿主机上的 ECS 仅在云 API 返回放置关系时建立 `RUNS_ON`；裸金属 ECS 不建立指向其他物理机的 `RUNS_ON`；虚拟化/HCI/私有云主机在平台 API 可得范围内的 `RUNS_ON`/`DEPLOYED_TO` 覆盖率达到约定基线，未覆盖项明确进入 review；
- 外部身份映射无静默覆盖；分类冲突/未分类数量、来源与 `observed_at` 可审计；
- AIOps 影响面方向语义测试通过：物理宿主→VM、平台→主机、服务实例→主机、机柜→物理机；结构关系不参与传播；
- 监控链接按 `host_kind`/`os`/`platform_type` 路由验证通过；旧监控链接、拓扑视图、发现规则和 AIOps 查询的兼容映射有回归测试；
- 文档与实现一致：关系词表、`inverse_of`、方向/传播/权重不漂移；纯文档阶段通过链接、路径与 `git diff --check` 检查。

## 开放问题

1. 平台模型命名：新建 `platform` 还是标准化现有 `virtual_platform` 并迁移 `vmware` 等模型？需要评审命名与旧数据兼容方式。
2. 主机唯一键：`host_uuid` 作为内部 canonical 键，是否保留现有 `host.external_id` 作为兼容投影字段；`server/vserver` 的 `uuid` 是否全部可作为 `host_uuid` 直接复用，需基于生产盘点结果决定。
3. 关系词表：`DEPLOYED_TO` 是否正式扩展为“主机/工作负载→平台/环境”的通用语义，还是新增 `PROVIDED_BY`/`HOSTED_ON` 类型？须与 topocortex 语义权威及 connector 映射确认，并修正类似 `HAS_INSTANCE` 的 `inverse_of` 漂移。
4. 公有云平台层级：默认按 `provider + account + region` 建 `platform`；是否再把 account 抽象为独立平台/租户 CI、以及区域/可用区是否作为子级模型，需要结合实际云账号数量与多租户需求确认。私有云/HCI 是否单独建 cluster 模型，以及物理节点与平台、集群的归属层级。
5. 云厂商差异：各公有云是否暴露专属宿主机/裸金属放置关系、宿主序列号或机柜信息，需要按厂商 API 能力逐项确认；不能暴露的字段保持未知，不降低校验要求。
6. `platform` / `host` 治理字段（owner、criticality、environment）的来源和责任人；是否需要新增平台级 ACL/敏感信息隔离。
7. 生产虚拟化/超融合/私有云 API 的实际可达性与分辨率（是否能获得 VM→物理宿主），需在只读盘点中确认后再定回填覆盖率目标。
