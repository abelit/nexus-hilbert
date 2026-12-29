import type { Lineage, LineageEdge, LineageGap, LineageNode } from '../api/lineage';
import { COLUMN_WIDTH, ROW_HEIGHT, layoutRelationGraph } from './relation-graph';
import { normalizeLayer, sortLayerKeys, type LayerKey } from './ci-layers';

type Translate = (zh: string, en: string) => string;
export type Status = LineageEdge['status'] | 'missing';
export type Direction = 'both' | 'upstream' | 'downstream';
export type LineageLayout = 'direction' | 'layered';
export type LayerPlacement = { id: number; x: number; y: number; layer: LayerKey };
export type LayeredLineage = {
  nodes: LayerPlacement[];
  layers: Array<{ layer: LayerKey; count: number }>;
};

export type TraceLink = {
  key: string;
  status: Status;
  source: number;
  target: number;
  predicate: string;
  edge?: LineageEdge;
  gap?: LineageGap;
};

export function lineageStatus(tr: Translate) {
  return {
    established: tr('已建立', 'Established'),
    pending: tr('待确认', 'Pending'),
    missing: tr('缺失', 'Missing'),
    mapping: tr('同源映射', 'Identity links'),
  };
}

export function lineageReasons(tr: Translate): Record<string, string> {
  return {
    rule: tr('未匹配有效模型规则', 'No matching model rule'),
    inference: tr('历史推断，需业务负责人确认', 'Historical inference requires owner confirmation'),
    source: tr('证据来源需复核', 'Verify the evidence source'),
    stance: tr('证据立场需复核', 'Verify the evidence stance'),
    inactive: tr('端点停用或已退役', 'Inactive or retired endpoint'),
    observation: tr('缺少可核验的调用观测', 'No verified call observation'),
    connection: tr('仅有连接记录，无法证明调用', 'Connectivity alone cannot establish a call'),
    rack: tr('机柜供电仅表明范围', 'Rack power indicates scope only'),
    multiple: tr('存在多个直接运行载体', 'Multiple direct runtime targets'),
    container: tr('旧容器路径与直连宿主并存', 'Legacy container and direct host coexist'),
    environment: tr('端点跨环境', 'Different environments'),
  };
}

export function modelLabel(model: string, tr: Translate): string {
  const labels: Record<string, string> = {
    biz: tr('业务域', 'Business domain'),
    product_line: tr('产品线', 'Product line'),
    product: tr('产品', 'Product'),
    application: tr('应用', 'Application'),
    business_service: tr('业务服务', 'Business service'),
    application_service: tr('应用服务', 'Application service'),
    deployment_group: tr('部署组', 'Deployment group'),
    service_instance: tr('服务实例', 'Service instance'),
    k8s_node: tr('K8s 节点', 'K8s node'),
    k8s_workload: tr('K8s 工作负载', 'K8s workload'),
    cluster: tr('集群', 'Cluster'),
    mq_cluster: tr('消息队列集群', 'MQ cluster'),
    mq_broker: tr('消息服务节点', 'MQ broker'),
    dr_protection_group: tr('灾备保护组', 'DR protection group'),
    message_queue: tr('消息队列', 'Message queue'),
    message_topic: tr('消息主题或队列', 'Topic or queue'),
    db_cluster: tr('数据库集群', 'Database cluster'),
    database: tr('数据库实例', 'Database instance'),
    cache_mw_cluster: tr('缓存集群', 'Cache cluster'),
    cache_mw_instance: tr('缓存实例', 'Cache instance'),
    cache: tr('缓存服务', 'Cache service'),
    container: tr('容器', 'Container'),
    host: tr('主机', 'Host'),
    app_mw_instance: tr('应用中间件实例', 'App middleware'),
    platform: tr('平台', 'Platform'),
    dcim_rack: tr('机柜', 'Rack'),
    dcim_server_room: tr('机房', 'Room'),
    dcim_idc: tr('数据中心', 'Data centre'),
    dcim_region: tr('区域', 'Region'),
    virtual_machine: tr('虚拟机', 'VM'),
    physical_server: tr('物理机', 'Physical server'),
    cloud_instance: tr('云主机', 'Cloud instance'),
  };
  return model.split('|').map((key) => labels[key] || key).join(' / ');
}

export function nodeLabel(node: LineageNode, tr: Translate) {
  return node.host_kind ? modelLabel(node.host_kind, tr) : tr(node.alias || node.model, modelLabel(node.model, tr));
}

// Negative ids are local placeholders. Never open them as CIs or turn
// missing records into actual relations.
export function traceLinks(graph: Lineage, direction: Direction): TraceLink[] {
  const rows: TraceLink[] = [];
  for (const edge of graph.edges) {
    if (direction !== 'both' && !edge[direction]) continue;
    rows.push({
      key: `${edge.status}:${edge.evidence}:${edge.id}`,
      source: edge.source, target: edge.target, predicate: edge.predicate, status: edge.status, edge,
    });
  }
  graph.gaps.forEach((gap, index) => {
    const upstream = gap.incoming !== (gap.predicate === 'HAS_LOCATION');
    if (direction !== 'both' && (direction === 'upstream') !== upstream) return;
    const placeholder = -index - 1;
    rows.push({
      key: `missing:${index}`, status: 'missing', predicate: gap.predicate, gap,
      source: gap.incoming ? placeholder : gap.ci_id, target: gap.incoming ? gap.ci_id : placeholder,
    });
  });
  return rows;
}

// Use the CMDB column layout, orienting placement toward the facility.
// Only layout coordinates are reversed. Arrows always use stored endpoints.
export function placeLineage(rootID: number, rows: TraceLink[]) {
  const ids = new Set([rootID]);
  const edges = rows.map(({ source, target, predicate }) => {
    ids.add(source);
    ids.add(target);
    const swap = predicate === 'HAS_LOCATION';
    return { source: swap ? target : source, target: swap ? source : target, label: predicate };
  });
  const nodes = Array.from(ids, (id) => ({ id, type_id: null, name: '', type_name: '' }));
  return layoutRelationGraph({
    root: nodes[0], nodes, edges, counts: { upstream: 0, downstream: 0 }, truncated: false,
  }).nodes;
}

// Layered placement for the complete lineage: one column per architectural
// layer in atlas order, root first inside its own column. Arrow endpoints are
// untouched, so the stored direction still governs every relation.
export function placeLineageLayered(
  rootID: number,
  rows: TraceLink[],
  layerOf: (id: number) => string | undefined,
): LayeredLineage {
  const ids = new Set<number>([rootID]);
  for (const row of rows) {
    ids.add(row.source);
    ids.add(row.target);
  }
  const groups = new Map<LayerKey, number[]>();
  for (const id of ids) {
    const layer = normalizeLayer(layerOf(id));
    const list = groups.get(layer);
    if (list) list.push(id);
    else groups.set(layer, [id]);
  }
  const keys = sortLayerKeys(groups.keys());
  const nodes: LayerPlacement[] = [];
  const layers: Array<{ layer: LayerKey; count: number }> = [];
  keys.forEach((layer, column) => {
    const columnIDs = [...(groups.get(layer) ?? [])].sort((left, right) => {
      if (left === rootID) return -1;
      if (right === rootID) return 1;
      return left - right;
    });
    columnIDs.forEach((id, index) => {
      nodes.push({
        id,
        layer,
        x: column * COLUMN_WIDTH,
        y: (index - (columnIDs.length - 1) / 2) * ROW_HEIGHT,
      });
    });
    layers.push({ layer, count: columnIDs.length });
  });
  return { nodes, layers };
}
