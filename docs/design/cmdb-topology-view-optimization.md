# CMDB 拓扑视图优化设计（方案 A + B）

- 状态：已实现（A+B）
- 适用页面：CMDB / 资源管理 / 拓扑视图（`/cmdb/topology-views`）
- 范围：布局与语义修复（方案 A）+ 分层泳道与增量展开（方案 B）
- 不在范围：通用拓扑页 `/topology` 与 `web/src/components/topology/Graph.tsx` 的重写、方案 C 的 Canvas/WebGL 渲染替换

## 1. 背景

当前拓扑视图链路为 `TopologyViews` → `TopoGraph` → 共享 `Graph.tsx`
（React Flow + dagre）。主要问题：

1. **性能**：每条边在每次渲染时调用 `routeAroundNodes` 做 A* 正交避障；
   `layoutGraph` 依赖 `selectedID`，选中节点会重跑全图 dagre；拖拽/选中触发
   全部节点和边对象重建并重新寻路（见 `Graph.tsx:227-271`、`route.ts:14-66`）。
2. **语义错配**：CMDB 复用为通用拓扑写的画布，关系类型被硬编码为 `'cmdb'` 且
   `relationTypes=[]`，所有边落入 `annotation` 语义（灰色虚线），每对节点首条边
   显示标签 `"cmdb"`；节点着色与列对齐按 `device/service/network_device/cluster`
   英文类型名匹配，CMDB 传的是模型别名，绝大多数节点同色、列对齐失效。
3. **规模与可读性**：一次装配整张图（上限 200 根 / 2000 节点，超出直接报错），
   没有折叠展开、按需加载、聚焦、搜索或缩放级别适配；大视图打开慢且难以阅读。

## 2. 目标与约束

目标：

- 拓扑视图的节点按架构层/模型可区分，边显示真实关系名称与颜色。
- 选中、拖拽、悬停聚焦、搜索不触发重新布局；交互在 300 可见节点内流畅。
- 大视图首屏只加载中心实例与一跳邻居，后续按节点徽标增量展开。
- 支持分层泳道 / 层次树两种布局、聚焦一跳邻居、搜索定位、LOD 隐藏标签、
  居中/缩放/全屏/PNG 导出；沿用现有模型关系拓扑的交互规范与设计语言。

约束与非目标：

- 继续使用 `@xyflow/react` 与 `@dagrejs/dagre`，不新增依赖。
- 不修改 `web/src/components/topology/Graph.tsx` 的现有行为，避免影响通用
  `/topology` 页面；CMDB 使用自己的画布组件（参考已有的
  `ModelRelationsTopology`）。
- 不修改存储 schema、不新增迁移、不改动通用拓扑接口；拓扑视图接口只做
  向后兼容的增量扩展。
- 保留现有视图 CRUD、侧栏分组排序、ACL（`read` / `write` 动作与
  `topology_views` 端点）与 `tenantctx` 隔离。
- 后端上限仍然生效：全量图接口保持现有 `MaxRoots=200` / `MaxNodes=2000` /
  `MaxDepth=5` 与 `ErrGraphTooLarge` 行为；增量展开单独限流。

## 3. 方案对比（已选择 A+B）

| 方案 | 结果 |
| --- | --- |
| A 精准修复包 | 先修语义、布局与交互性能，保留 React Flow 与现有页面结构。**采用** |
| B 分层泳道 + 增量展开 | 在 A 的画布上增加分层布局、折叠展开、聚焦、搜索和按需加载。**采用** |
| C 聚合大图引擎 | 换 Canvas/WebGL 渲染栈与交互，成本和风险高；当前不采用。 |

实施拆分为两个可独立回滚的 PR：

1. **PR1（A）**：后端补关系类型信息、批量图标解析；前端新画布、布局缓存、
   默认曲线边、选中/拖拽解耦、工具栏与详情卡缓存。
2. **PR2（B）**：`depth` 初始图与 `expand` 增量接口；分层泳道布局、徽标展开/折叠、
   悬停/点击聚焦、搜索、LOD、导出与全屏。

## 4. 后端设计

### 4.1 图数据合同（增量字段）

`internal/cmdb/biz/topology/graph.go`：

```go
type Link struct {
    From           model.ID `json:"from"`
    To             model.ID `json:"to"`
    RelationTypeID model.ID `json:"relation_type_id,omitempty"`
}

type Node struct {
    ID     model.ID   `json:"id"`
    TypeID model.ID   `json:"type_id"`
    Name   string     `json:"name"`
    // 仅在按需加载模式返回：下一层未加载的邻居数量（按视图 path 允许的模型过滤，
    // 排除本次响应已包含的节点与自身）。
    Expand *NodeExpand `json:"expand,omitempty"`
}

type NodeExpand struct {
    Children int `json:"children,omitempty"`
    Parents  int `json:"parents,omitempty"`
}

type RelationTypeMeta struct {
    Name  string `json:"name"`
    Color string `json:"color,omitempty"`
}

type Graph struct {
    Nodes         []Node                      `json:"nodes"`
    Links         []Link                      `json:"links"`
    Type2Meta     map[model.ID]string         `json:"type2meta"`
    RelationTypes map[string]RelationTypeMeta `json:"relation_types,omitempty"`
    Truncated     bool                        `json:"truncated,omitempty"`
    Total         int                         `json:"total,omitempty"`
}
```

- `Link.RelationTypeID` 来自 `c_ci_relations.relation_type_id`；`graphEdges` 查询
  增加该列，`GraphEdge` 带 `RelationTypeID`。
- 边去重键从无序对 `a:b` 改为 `a:b:<relationTypeID>`：同一对实例之间不同类型
  的关系都保留；A→B 与 B→A 同类型仍视为一条边（沿用现有方向取首次遍历方向）。
- `RelationTypes` 由本次图中出现的 id 批量解析（复用
  `RelationRepo.RelationTypesByID`），避免逐边查询；缺失的关系类型不报错，
  前端回退中性色。
- `Icons` 改为一次模型目录查询（复用 `citype.Usecase.Icons(ctx)` 或等价批量
  方法），不再按模型逐个调用 `ResolveForCI`。
- `Names` 保持现有批量实现（按模型分批读值）。

### 4.2 初始图：`GET /v1/cmdb/topology-views/{id}/graph`

新增查询参数 `depth`（可选，默认 `0` 保持旧行为）：

- `depth=0`：与现在一致，遍历视图声明的全部层级，超出上限返回
  `ErrGraphTooLarge`。
- `depth=1`：只遍历每个方向的第一层（正层与负层的 `|level| <= 1`），
  节点/边结构与现有接口一致；对仍有后续层级的可见节点返回 `Expand` 计数：
  - 允许模型集合 = 下一层（正方向或负方向第一个未遍历层）声明的模型 id；
    若视图在该方向没有更深层，则不返回对应计数。
  - 计数统计按锚点分组的、两端均存活的边中目标模型在允许集合内、且不在本次
    响应节点集合内的不同实例数（不含自身）。
  - 需要新增 `GraphQueries.NeighborCounts(ctx, ids, typeIDs, parents bool)`
    （一次分组查询，按锚点返回计数；空 ids 或空 typeIDs 直接返回空）。
- 根实例数量仍以 `MaxRoots+1` 查询；`depth=1` 时超出仍按现有规则报错，
  避免截断中心节点集合造成语义误导。

`preview` 端点保持不变（全量图）；前端预览使用新画布但不显示展开徽标。

### 4.3 增量展开：`POST /v1/cmdb/topology-views/{id}/expand`

请求体：

```json
{
  "node_id": 1042,
  "direction": "children",
  "known_ids": [100, 200, 300]
}
```

- `direction` 只接受 `children` 或 `parents`。
- 解析所加载视图的 `path`：`children` 使用所有正层的模型 id 并集，
  `parents` 使用所有负层的模型 id 并集；并集为空时返回空结果（视图没有声明
  该方向）。
- 调用现有 `GraphChildren` / `GraphParents` 查一跳邻居，过滤允许模型与自身；
  按实例 id 排序去重后应用单次上限 `MaxExpandNodes = 200`；超出时截断并返回
  `truncated: true`、`total` 为截断前总数。
- 对新节点批量解析名称与图标，并返回 `relation_types` 元数据；响应复用
  `Graph` 结构（`nodes` / `links` / `type2meta` / `relation_types` /
  `truncated` / `total`）。
- 对返回节点计算下一层的 `Expand` 计数，排除请求中的 `known_ids`（限制最多
  500 个，超出返回 `ErrInvalid`）以及本次返回节点与自身；用于前端更新徽标。
- ACL 使用与 `GET graph` 相同的 `read` 动作与端点；非法 `node_id` 返回
  `ErrInvalid`，视图不存在返回 `ErrViewNotFound`。

路由注册顺序：`/topology-views/{id}/expand` 与 `/{id}/graph` 一起注册在静态
段之后；补充路由测试和 ACL 用例。

## 5. 前端设计

### 5.1 组件与职责

- `web/src/cmdb/api/topology.ts`：补充 `relation_types`、`expand`、
  `truncated` / `total` 类型；`getTopologyGraph(id, { depth })`；
  `expandTopologyNode(id, { node_id, direction, known_ids })`。
- `web/src/cmdb/lib/topology-view-graph.ts`（纯函数，无 React）：
  - 合并初始图与展开响应（按实例/边/关系类型去重，维护已知节点集合）。
  - 计算可见子图：已展开集合 → 从根节点沿已展开节点的边 BFS，保持根节点始终
    可见；折叠节点隐藏只通过它到达的节点。
  - 一跳邻居集合（聚焦）与搜索匹配（按名称与模型别名，大小写不敏感）。
  - 布局：`layoutLayeredGraph`（按架构层 `sortLayerKeys` 分列，列内按邻居重心的
    中位 y 排序后纵排，固定间距，根节点在该列优先）与 `layoutTreeGraph`
    （dagre `rankdir: LR`）；输出确定、无重叠的坐标；不依赖选中状态。
  - 节点数上限常量（可见节点 300）。
- `web/src/cmdb/components/topology/TopologyCanvas.tsx`（新，取代 `TopoGraph`
  内部的共享画布调用）：
  - React Flow 画布；节点卡片复用模型图标 + 模型别名，按架构层着色
    （`useLayerDefinitions` / `layerColorVar`，深浅主题各自取色）；选中/聚焦环
    使用现有主题强调色。
  - 边直接从链接的 `relation_type_id` 取名称与颜色（回退中性灰），贝塞尔曲线，
    边标签只在链接自身显示一次关系名（不显示 `cmdb` 或内部类型）；同节点对多条
    边错开标签避免重叠。
  - 布局仅在“可见子图 + 布局模式 + 层定义”变化时计算一次并缓存；选中、悬停聚焦、
    搜索、拖拽不重新布局。
  - 拖拽使用 React Flow `applyNodeChanges` 维护节点位置；切换视图或刷新时清空
    手动位置；“重新布局”清除手动位置。
  - 选中状态通过独立状态/store selector 读取，节点只更新自身样式，不重建全部
    `data` 对象；不使用逐边 A* 避障。
  - 工具栏：布局切换（分层泳道 / 层次树）、搜索定位、居中、缩放、重新布局、
    隐藏边标签、全屏（Esc 退出）、导出 PNG（复用现有 `html-to-image` 导出流程）；
    小于 1024px 隐藏迷你地图。
  - 聚焦：悬停/键盘聚焦高亮一跳邻居并把其余节点和边降到 18%；点击固定聚焦，
    点击空白或“重置聚焦”恢复；触屏首次点击聚焦、再次点击打开详情卡。
  - 展开/折叠：节点右上角徽标显示 `expand.children` / `expand.parents` 数量；
    点击调用 `expand` 接口，显示加载态并合并可见子图；已展开节点显示折叠按钮，
    折叠后隐藏其后代；展开接口报错保留当前图并提示重试；`truncated` 时在
    画布内显示“仅显示前 N 个邻居”的提示条。
  - 可见节点超过 300 时提示先折叠分支，不继续渲染（与模型关系拓扑一致）。
  - 节点详情继续复用 `TopologyNodeCard`；在 `TopologyNodeCard` 中对
    `listTypeAttributes(model.name)` 与 `getShowFields(model.name)` 做按模型名的
    会话内缓存（失败不缓存），实例本身每次点击仍读取最新值。
- `web/src/cmdb/components/topology/TopoGraph.tsx`：改为薄适配层，转换为
  `TopologyCanvas` 需要的模型/层/关系类型输入并映射选择事件；不再映射到
  `components/topology/Graph.tsx` 的 `TopologyNode`/`TopologyRelation` 形状。
- `web/src/cmdb/pages/TopologyViews.tsx`：
  - 打开已保存视图调用 `getTopologyGraph(id, { depth: 1 })`；刷新按钮清空展开
    缓存并重新拉取；视图切换仍以请求序号防止过期响应覆盖。
  - 图数据、展开缓存和展开请求状态放入画布组件的受控/内部状态，页面只保留
    “当前图 + 所选节点”与错误/加载/空态分支；空态、错误重试、加载文案沿用
    现有页面。
  - 标题栏显示可见节点/边数量；`truncated` 提示放在画布内而非全局 toast。

### 5.2 性能要求（可验证）

- 选中节点、悬停/聚焦、搜索、拖拽不调用布局函数（用单元测试 spy 或布局调用
  计数断言）。
- 边渲染不包含网格寻路或遍历全部节点的计算；单次渲染代价与可见边数线性相关。
- `layout*` 为纯函数；对 300 节点 / 400 边 fixture 的单元测试断言坐标唯一、
  同层列 x 相同、无重叠，并可在本地基准中记录耗时（不在 CI 设置绝对时间阈值
  以免抖动）。
- 首屏请求只取一跳（`depth=1`）；单次展开最多合并 200 个节点；可见图上限 300。
- 节点详情卡的模型属性/展示字段请求按模型缓存，同一视图内切换节点不重复请求。

## 6. 交互与视觉规范

沿用 `docs/design/frontend-design-language.md` 与 `ModelRelationsTopology`：

- 节点卡片为玻璃/实色主题卡片，左侧模型图标、主行名称、副行模型别名；选中环与
  聚焦态沿用主题强调色；架构层颜色从层定义读取，深浅主题分别取 `color` /
  `dark_color`（通过 `layerColorVar` 或等价变量）。
- 边标签：关系名居中，颜色与关系类型颜色一致；聚焦时只保留聚焦路径标签，小于
  640px 或缩放低于阈值时隐藏非聚焦标签；边样式为贝塞尔曲线，不绘制避障折线。
- 工具栏提供可访问名称、`title`、键盘焦点态；图标按钮配 `aria-label`；节点
  展开徽标为真实 `<button>`，带 `aria-expanded` 与“展开/折叠 N 个下游节点”的
  可访问名称。
- 所有文案使用 `tr('中文', 'English')`，包括工具栏、提示条、空态、错误与
  可访问名称。
- 中英文、light/dark、390 / 768 / 1280 / 1920px 宽度验收；画布只在自身容器
  横向滚动，页面不横向溢出；长名称节点与边标签不溢出容器。

## 7. 测试与验收

- Go：
  - `internal/cmdb/biz/topology/graph_test.go`：链接携带关系类型、同对多关系
    类型保留、`depth=1` 过滤与 `Expand` 计数、无声明方向不返回计数。
  - `internal/cmdb/biz/topology/usecase_test.go`：`Expand` 的模型过滤、截断、
    `known_ids` 排除、无路径方向为空、视图不存在。
  - `internal/cmdb/data/ci/store` 相关测试：`GraphChildren/Parents` 返回关系
    类型 id；`NeighborCounts` 的模型过滤、存活端点过滤与分组计数。
  - `internal/cmdb/server/topology/http_test.go`：新路由匹配、`expand` 的 ACL
    读取权限、`depth` 参数解析与非法参数拒绝。
  - 对受影响包执行 `go test -race`，PR 前执行 `go test ./...` 与
    `make arch-lint`（工具缺失时如实报告）。
- 前端：
  - `web/src/cmdb/lib/topology-view-graph.test.ts`：合并去重、可见子图折叠、
    一跳邻居、搜索、两种布局的确定性与无重叠。
  - `web/src/cmdb/components/topology/TopologyCanvas.test.tsx`：首屏/展开/折叠/
    截断提示/聚焦/搜索/LOD/工具栏交互；选中与拖拽不触发布局（mock 布局函数）。
  - `TopologyViews.test.tsx`：打开视图请求 `depth=1`、展开请求携带 `known_ids`、
    刷新清空展开、错误重试与空态保留。
  - `TopologyNodeCard.test.tsx`：模型属性与展示字段缓存的请求次数。
  - 在 `web` 目录运行相关 `npm test -- <路径>`、`npm run build`、`npm run lint`；
    真实浏览器截图验收 light/dark、中英文与 390/768/1280/1920px。
- 不涉及 proto、数据库迁移或部署脚本；`git diff --check`。

## 8. 交付与回滚

- 分支：从 `main` 新建 `feat/cmdb-topology-view-canvas`；PR1（A）、PR2（B）
  分开提交，各自可独立回退。
- 回滚：接口变更为增量字段/新端点，旧前端忽略未知字段可正常工作；回退对应 PR
  即恢复旧画布与全量图请求。无数据迁移与回滚限制。
- 上线后如遇性能问题，可先回退 PR2（恢复全量图与旧交互），保留 PR1 的语义与
  性能修复。

## 9. 评审补充决定（2026-12-27）

- **根节点标识**：`Graph` 增加 `root_ids`（本次装配的根实例 id）。前端可见子图 BFS 以
  `root_ids` 为种子，布局列内根节点优先；不通过 `type_id == central_node_type` 推断。
- **允许模型集合统一**：`depth=1` 的 `Expand` 计数与 `expand` 接口都按方向使用视图
  `path` 的并集（正层并集 / 负层并集），不按节点深度区分；图链接不携带层深。
- **计数排除集合**：`NeighborCounts` 接受 `exclude` 参数；`known_ids` 超过 500 时
  后端截断前 500 个而不是报错；前端优先发送可见节点再接其余已知节点。
- **首屏上限**：`depth=1` 仍遵守 `MaxNodes=2000`，超出返回 `ErrGraphTooLarge`。
  前端可见子图超过 `MAX_VISIBLE_NODES=300` 时不渲染画布，显示提示要求缩小根查询或
  减少路径层级；展开后超限则保留当前图并提示先折叠分支。
- **展开方向与折叠**：展开状态键为 `${nodeID}:${direction}`；链接记录来源键
  `via`（初始图链接为 `null`，展开链接为展开键）。可见子图从 `root_ids` 出发，只沿
  `via === null` 或位于已展开集合中的链接可达；折叠某个键只隐藏经它引入的分支，
  仍经其他路径可达的节点保持可见。
- **预览**：`TopologyViewDrawer` 的预览保持现状（仅显示数量，不新增画布）。
- **可见上限提示**：不静默截断；超限时显示明确文案并保留重试/编辑视图入口。

## 10. 实施补充（2026-12-27）

- `expand` 请求支持 `offset`（按邻居 id 排序跳过前 N 个），截断响应后折叠再点击徽标会带
  `offset` 续载剩余邻居；单页上限仍为 `MaxExpandNodes=200`，`total` 返回全部邻居数。
- 并发展开使用最新已提交图与展开集合合并响应；折叠、选择、搜索与父组件重渲染不会重置
  拖拽位置，只有切换视图、刷新或“重新布局”会清除手动位置。
- 聚焦或搜索时非聚焦边标签隐藏；缩放到阈值以下时仅保留聚焦路径标签；徽标提供
  `aria-expanded`。
- 已知限制：同一条边同时由多个展开方向引入时只记录首个来源 key（见台账 Minor 记录）。
