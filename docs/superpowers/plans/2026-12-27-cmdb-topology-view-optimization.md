# CMDB 拓扑视图优化（A+B）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 CMDB 资源管理拓扑视图中修复关系/模型语义错配与交互性能问题（A），并增加分层泳道布局、聚焦、搜索与按需增量展开（B）。

**Architecture:** 后端只做向后兼容的增量扩展：图链接携带关系类型 id 与关系类型元数据、`Icons` 批量解析、`GET graph?depth=1` 返回一跳子图与可展开计数、新增 `POST /topology-views/{id}/expand` 按视图 `path` 允许模型增量返回一跳邻居。前端不再使用共享 `components/topology/Graph.tsx`，新增 CMDB 专用 React Flow 画布 `TopologyCanvas`（复用 `ModelRelationsTopology` 的交互模式与导出能力），布局与图合并逻辑放在纯函数模块 `topology-view-graph.ts`，选中/聚焦/搜索/拖拽不触发重新布局。

**Tech Stack:** Go (chi, GORM, raw SQL), React 18 + TypeScript + `@xyflow/react` 12 + `@dagrejs/dagre` 3 + Tailwind 3 + vitest/testing-library/msw.

**Spec:** `docs/design/cmdb-topology-view-optimization.md`

## Global Constraints

- 不修改 `web/src/components/topology/Graph.tsx` 行为。
- 不新增依赖、不修改数据库 schema、不新增 SQL 迁移文件。
- 所有用户可见文案使用 `tr('中文', 'English')`，PR/commit 信息使用英文；本轮不自动 commit（等用户要求）。
- 图接口新增字段/端点必须向后兼容；`depth=0`（默认）与现有全量图行为、`ErrGraphTooLarge` 不变。
- 可见节点上限 300；单次 expand 上限 200，`known_ids` 上限 500。
- 测试入口：受影响 Go 包 `go test -race`；前端 `npm test -- <路径>`、`npm run build`、`npm run lint`；不涉及 proto。

## Review Focus

- 同一对实例存在多种关系类型时两条边都保留且各自标签不叠在一起。
- 带自环、已删除端点、跨租户关系不会出现在计数或扩展结果里。
- 视图 `path` 未声明某方向时，该方向不出现展开徽标且 expand 返回空。
- 首屏/展开响应乱序或并发返回时，旧视图/旧展开结果不会污染当前图。
- 折叠一个被多条路径可达的节点时，仍经其他已展开节点可达的节点保持可见。

---

### Task 1: Go 图链接携带关系类型与关系类型元数据

**Files:**
- Modify: `internal/cmdb/biz/ci/relationrepo.go` (`GraphEdge`)
- Modify: `internal/cmdb/data/ci/store/relation.go` (`graphEdges`)
- Modify: `internal/cmdb/biz/ci/topologyadapter.go` (`graphEdges`, `Icons`, new `RelationTypes`)
- Modify: `internal/cmdb/biz/citype/ciadapter.go` (batch `Icons`)
- Modify: `internal/cmdb/biz/topology/graph.go` (`Node`/`Link`/`Graph`, `BuildGraph`, `linkKey`, `GraphQueries`)
- Test: `internal/cmdb/biz/topology/graph_test.go`, `internal/cmdb/data/ci/store/graph_test.go` (add/extend), `internal/cmdb/biz/ci/stubs_test.go` if needed

**Interfaces:**
- `ci.GraphEdge` gains `RelationTypeID model.ID`.
- `ci.Repo.GraphChildren/GraphParents` populate it.
- `topology.GraphQueries` gains `RelationTypes(ctx context.Context, ids []model.ID) (map[model.ID]RelationTypeMeta, error)`.
- `topology.RelationTypeMeta{Name string; Color string}`; `topology.Link{From,To,RelationTypeID}`; `topology.Graph.RelationTypes map[model.ID]RelationTypeMeta`.
- `topology.linkKey` becomes undirected pair + relation type: `min:max:typeID`.

- [ ] **Step 1: Write failing tests** in `internal/cmdb/biz/topology/graph_test.go`: fixture children include two different `RelationTypeID` between same pair; assert both `Links` present with relation type ids, `Graph.RelationTypes` contains meta, A→B and B→A still dedupe per type; stub implements `RelationTypes`.
- [ ] **Step 2: Run `go test ./internal/cmdb/biz/topology/ -run TestBuildGraph -count=1`** — fails to compile / assertion fails.
- [ ] **Step 3: Implement backend changes** listed above; `Icons` uses optional batch interface if `TypeResolver` exposes `Icons(ctx)`, otherwise fallback loop; `CIResolver.Icons(ctx)` delegates to `r.uc.Icons(ctx)`.
- [ ] **Step 4: Update store test** for `relation_type_id` scan; run `go test -race ./internal/cmdb/biz/topology/ ./internal/cmdb/data/ci/store/ ./internal/cmdb/biz/ci/ ./internal/cmdb/biz/citype/` — PASS.

### Task 2: Go `depth=1` 初始图、可展开计数与 `expand` 接口

**Files:**
- Modify: `internal/cmdb/biz/ci/relationrepo.go` (new `GraphNeighborCounts`)
- Modify: `internal/cmdb/data/ci/store/relation.go` (implement count query)
- Modify: `internal/cmdb/biz/ci/topologyadapter.go` (implement `NeighborCounts`)
- Modify: `internal/cmdb/biz/topology/graph.go` (depth, `Node.Expand`, `ExpandInput`/`Expand`, `Truncated`/`Total`)
- Modify: `internal/cmdb/biz/topology/usecase.go` (new `Expand` wrapper if not in graph.go)
- Modify: `internal/cmdb/server/topology/http.go` (query `depth`, route + handler `POST /{id}/expand`)
- Test: `internal/cmdb/biz/topology/graph_test.go`, `internal/cmdb/biz/topology/usecase_test.go`, `internal/cmdb/data/ci/store/graph_test.go`, `internal/cmdb/server/topology/http_test.go`

**Interfaces:**
- `topology.NodeExpand{Children int; Parents int}`; `Node.Expand *NodeExpand`.
- `topology.Graph.Truncated bool; Total int`.
- `topology.GraphInput.Depth int` (0 = existing full walk).
- `topology.GraphQueries.NeighborCounts(ctx context.Context, ids, typeIDs, exclude []model.ID, parents bool) (map[model.ID]int, error)`.
- `topology.ExpandInput{NodeID model.ID; Direction string; KnownIDs []model.ID}`; `Usecase.Expand(ctx, viewID, in) (*Graph, error)`; `MaxExpandNodes = 200`, `MaxKnownIDs = 500`.
- `GET /v1/cmdb/topology-views/{id}/graph?depth=1`; `POST /v1/cmdb/topology-views/{id}/expand` body `{"node_id":number,"direction":"children"|"parents","known_ids":[]}`; read ACL.
- Expand returns `Graph` with `truncated`, `total`, and `Node.Expand` counts excluding `known_ids` + returned nodes + self.

- [ ] **Step 1: Write failing tests** for depth=1 level filtering + counts, expand model-type filtering/truncation/known_ids exclusion/empty direction/unknown view, count query filtering deleted endpoints and other tenants, route match + ACL + invalid body.
- [ ] **Step 2: Run tests** — fail.
- [ ] **Step 3: Implement** with SQL parameterization/placeholders; keep `depth=0` behavior unchanged; register route after static segments; handler validates direction and known_ids cap.
- [ ] **Step 4: Run `go test -race ./internal/cmdb/...`** — PASS; run `make arch-lint` (report skip if tool missing).

### Task 3: 前端 API 与纯函数图模型

**Files:**
- Modify: `web/src/cmdb/api/topology.ts`
- Create: `web/src/cmdb/lib/topology-view-graph.ts`
- Create: `web/src/cmdb/lib/topology-view-graph.test.ts`

**Interfaces:**
- API types: `GraphLink{from,to,relation_type_id?}`, `GraphNode{id,type_id,name,expand?:{children?,parents?}}`, `TopologyGraph{nodes,links,type2meta,relation_types?:Record<string,{name,color?}>,truncated?,total?}`; `getTopologyGraph(id, opts?:{depth?:number})`; `expandTopologyNode(id, input:{node_id,direction,known_ids?})`.
- Lib types/functions:
  - `ViewGraphNode{id,typeID,name,modelName,modelAlias,layer,icon,expand?}`
  - `ViewGraphLink{key,from,to,relationTypeID,relationName,relationColor}`
  - `mergeGraphs(current, incoming): {nodes: Map<number,ViewGraphNode>; links: ViewGraphLink[]; truncated: boolean; total: number}`
  - `visibleSubgraph(graph, expanded: Set<string>, rootIDs: number[]): {nodes: Map<number,ViewGraphNode>; links: ViewGraphLink[]}` where expansion keys are `${nodeID}:${direction}`; roots always visible and initial links visible; collapsed keys hide branches reachable only through them.
  - `neighborSet(links, nodeID): Set<number>`; `matchNodes(nodes, query): Set<number>`.
  - `layoutLayeredGraph(nodes, links): Map<number,{x,y,width,height}>` (columns by `sortLayerKeys`/`normalizeLayer`, within column sorted by neighbor barycenter then name then id); `layoutTreeGraph(nodes, links): Map<...>` (dagre LR); `NODE_WIDTH=176`, `NODE_HEIGHT=52`.
  - `MAX_VISIBLE_NODES=300`.

- [ ] **Step 1: Write failing tests** covering merge dedupe by node id and `(from,to,relationTypeID)` (both directions same pair+type dedupe), truncation flags; visibleSubgraph collapse with diamond reachability; neighborSet; matchNodes case-insensitive by name/model alias; both layouts deterministic, same-layer same x, no overlapping points, respects name ordering tie-break.
- [ ] **Step 2: Run `cd web && npm test -- src/cmdb/lib/topology-view-graph.test.ts`** — fail.
- [ ] **Step 3: Implement API additions and pure functions.**
- [ ] **Step 4: Re-run test** — PASS.

### Task 4: CMDB 专用画布（A 的性能与视觉，B 的交互）

**Files:**
- Create: `web/src/cmdb/components/topology/TopologyViewNode.tsx`
- Create: `web/src/cmdb/components/topology/TopologyViewEdge.tsx`
- Create: `web/src/cmdb/components/topology/TopologyCanvas.tsx`
- Modify: `web/src/cmdb/components/topology/TopoGraph.tsx`
- Modify: `web/src/cmdb/components/topology/TopologyNodeCard.tsx` (cache attributes/show fields per model)
- Test: `web/src/cmdb/components/topology/TopologyCanvas.test.tsx`, `web/src/cmdb/components/topology/TopologyNodeCard.test.tsx` (extend)

**Interfaces:**
- `TopologyCanvas` props: `{ graph: CMDBGraph; models: CIType[]; selectedID: number|null; onSelect(node: TopoSelectedNode): void; onExpand(nodeID: number, direction: 'children'|'parents'): Promise<void>; expandingKeys?: Set<string>; truncated?: boolean; layoutMode?: 'layered'|'tree'; onLayoutModeChange?(mode): void }` (finalize exact props during implementation; page owns data fetching/expand calls, canvas owns focus/search/drag/viewport/toolbar/positions/export).
- `TopoGraph` becomes adapter to `TopologyCanvas`.
- Node card renders icon+name+model alias; layer color via `useLayerDefinitions`/`layerColor` or `layerColorVar`; edges use `getBezierPath` + `RelationEdgeChip`, color/name from link relation type; no per-edge obstacle routing.
- Layout memo depends only on visible graph + layer definitions + layout mode; selection/focus/search/drag/zoom do not recompute. Node components memoized; selection/dim passed as data but only changed nodes re-render where practical.
- Toolbar (accessible names, `tr`): layout toggle (分层泳道/层次树), search input with match highlight + Esc clear, fit view, zoom in/out, reset layout, toggle labels, fullscreen (Esc), export PNG via `downloadTopologyPng`; minimap hidden <1024px.
- Focus: hover/keyboard focus highlights 1-hop neighbors (others 18% opacity); click pins; touch first tap focus second opens node card; click blank resets. Expand badge on node (`expand.children` / `expand.parents`) calls `onExpand`; expanded keys show collapse; loading spinner; errors toast; collapse hides descendants via visibleSubgraph.
- Visible node cap 300 with toast.
- `TopologyNodeCard` caches `listTypeAttributes(model.name)` and `getShowFields(model.name)` per model in module-level Map; failures not cached; `getInstance` still fetched each selection.

- [ ] **Step 1: Check existing ModelRelationsTopology/ModelNodeCard/ModelTopologyEdge tests for mocking React Flow, then write failing tests** for: layout not called on selection/focus/search (spy on layout module), focus/click/touch behavior, expand badge aria/click calls `onExpand`, truncated banner, search match + Esc reset, LOD label toggle, PNG/export button present, node card request caching.
- [ ] **Step 2: Run `cd web && npm test -- src/cmdb/components/topology/`** — fail.
- [ ] **Step 3: Implement components**, reusing `ModelTopologyNode` visual patterns (`CMDBIcon`, `LayerChip`, `RelationEdgeChip`, `downloadTopologyPng`, CSS variables/classes in `web/src/cmdb/styles.css` if needed).
- [ ] **Step 4: Re-run tests** — PASS.

### Task 5: 拓扑视图页面接入 depth=1、expand 与刷新语义

**Files:**
- Modify: `web/src/cmdb/pages/TopologyViews.tsx`
- Modify: `web/src/cmdb/pages/TopologyViews.test.tsx`
- Modify: `web/src/cmdb/components/topology/TopologyViewDrawer.tsx` if preview needs new canvas props (preview remains full graph, no badges)

**Interfaces:**
- Initial open: `getTopologyGraph(id, { depth: 1 })`; refresh clears local expanded/known state and refetches; view switch resets canvas state + selection; stale responses guarded by request sequence.
- `onExpand(nodeID, direction)`: call `expandTopologyNode(viewID, { node_id, direction, known_ids: visible/known ids })`, merge via `mergeGraphs`, show toast on error and keep current graph; `truncated` banner from initial/expand response; visible count in header reflects visible graph.
- Preview (`previewTopologyGraph`) remains full graph; canvas hides expand badges when nodes have no `expand` counts.

- [ ] **Step 1: Update page tests** to expect `/graph?depth=1`, expand POST body with `known_ids`, merge/render result, refresh resets expansion, error retry preserved.
- [ ] **Step 2: Run `cd web && npm test -- src/cmdb/pages/TopologyViews.test.tsx`** — fail.
- [ ] **Step 3: Implement page wiring** using existing loading/error/empty states and `TopologyNodeCard` flow.
- [ ] **Step 4: Re-run test** — PASS.

### Task 6: 全量验证与文档

- [ ] Run Go: `go test -race ./internal/cmdb/biz/topology/ ./internal/cmdb/biz/ci/ ./internal/cmdb/biz/citype/ ./internal/cmdb/data/ci/store/ ./internal/cmdb/server/topology/`; then `go test ./internal/cmdb/...`; `make arch-lint` (note if skipped).
- [ ] Run web: `cd web && npm test -- src/cmdb/lib/topology-view-graph.test.ts src/cmdb/components/topology/ src/cmdb/pages/TopologyViews.test.tsx && npm run build && npm run lint`.
- [ ] Run `git diff --check`.
- [ ] Real-browser screenshot check at 390/768/1280/1920, zh/en, light/dark if browser tooling is available; otherwise report as not done.
- [ ] Update `docs/design/cmdb-topology-view-optimization.md` status/implementation notes if any decisions changed during build.

## 评审裁定补充（实施时采用）

- `Graph.RootIDs []model.ID json:"root_ids,omitempty"`；`ViewGraphLink.via: string | null`（初始链接 `null`，展开链接 `${nodeID}:${direction}`）。
- `Expand` 与 `NeighborCounts` 的允许模型集合统一为方向并集；`known_ids` >500 截断前 500 个，不报 `ErrInvalid`。
- `depth=1` 仍受 `MaxNodes=2000` 约束；前端初始可见节点 >300 显示提示不渲染；展开超 300 保留当前图并 toast。
- 预览抽屉不新增画布。
