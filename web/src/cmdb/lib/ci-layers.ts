// Architectural layers used by the unified AIOps atlas.
//
// The design dictionary is the source of truth for the layer names and the
// model-to-layer mapping. The mapping covers the 118 models in
// docs/design/CMDB-AIOps-Design/model-relations-current.json; a model added
// later falls back to U (unclassified) until the dictionary and this map
// are updated together. ci-layers.test.ts keeps the two in sync.

export type LayerKey = 'L1' | 'L2' | 'L3' | 'L4' | 'L5' | 'L6' | 'L7' | 'G' | 'O' | 'X' | 'U';

export const LAYER_ORDER: readonly LayerKey[] = ['L1', 'L2', 'L3', 'L4', 'L5', 'L6', 'L7', 'G', 'O', 'X', 'U'];

const LAYER_TEXT: Record<LayerKey, { zh: string; en: string }> = {
  L1: { zh: "业务与产品", en: "Business & products" },
  L2: { zh: "应用与逻辑服务", en: "Applications & logical services" },
  L3: { zh: "访问入口与路由", en: "Access & routing" },
  L4: { zh: "部署与运行实例", en: "Deployment & runtime instances" },
  L5: { zh: "数据与中间件", en: "Data & middleware" },
  L6: { zh: "计算与平台", en: "Compute & platform" },
  L7: { zh: "网络、存储与物理设施", en: "Network, storage & facilities" },
  G: { zh: "组织与责任", en: "Organization & ownership" },
  O: { zh: "可观测性与目标", en: "Observability & objectives" },
  X: { zh: "模板与复核区", en: "Templates & review" },
  U: { zh: "未分层", en: "Unclassified" },
};

export const MODEL_LAYER: Readonly<Record<string, LayerKey>> = {
  "NIC": "L7",
  "RAM": "L7",
  "accounts": "G",
  "api_gateway_cluster": "L3",
  "api_gateway_instance": "L3",
  "app_cluster": "L4",
  "app_instance": "L4",
  "app_mw_cluster": "L4",
  "app_mw_instance": "L4",
  "apple_profiles": "G",
  "application": "L2",
  "application_service": "L2",
  "aps_mw_cluster": "L5",
  "aps_mw_instance": "L5",
  "availability_zone": "L6",
  "base_extend_model": "X",
  "base_extend_model_with_monitor": "X",
  "base_model": "X",
  "base_model_with_monitor": "X",
  "bigip": "L7",
  "biz": "L1",
  "breaker": "L7",
  "business_journey": "L1",
  "business_service": "L1",
  "cache": "L5",
  "cache_mw_cluster": "L5",
  "cache_mw_instance": "L5",
  "certificate": "L3",
  "circuit": "L7",
  "clickhouse": "L5",
  "cloud_project": "L6",
  "cluster": "L6",
  "container": "L4",
  "data_mw_cluster": "L5",
  "data_mw_instance": "L5",
  "database": "L5",
  "datacenter": "X",
  "db_cluster": "L5",
  "db_config": "L5",
  "dcim_idc": "L7",
  "dcim_rack": "L7",
  "dcim_region": "L7",
  "dcim_server_room": "L7",
  "demo": "X",
  "demo111": "X",
  "demo111_call_demo111": "X",
  "demoserver": "X",
  "department": "G",
  "deployment_group": "L4",
  "dns_record": "L3",
  "docker": "L4",
  "domain": "L3",
  "dr_protection_group": "L4",
  "duty_members": "G",
  "duty_schedule": "G",
  "env_monitor": "L7",
  "fc_switch": "L7",
  "firewall": "L7",
  "harddisk": "L7",
  "hello1111": "X",
  "host": "L6",
  "ipam": "X",
  "ipam_address": "L7",
  "ipam_scope": "L7",
  "ipam_subnet": "L7",
  "k8s_cluster": "L6",
  "k8s_namespace": "L4",
  "k8s_node": "L6",
  "k8s_workload": "L4",
  "kubernetes": "L6",
  "lb_cluster": "L3",
  "lb_instance": "L3",
  "load_balance": "L7",
  "logical_database": "L5",
  "members": "G",
  "message_queue": "L5",
  "message_topic": "L5",
  "module": "L2",
  "mongo": "L5",
  "monitor_target": "O",
  "mq_broker": "L5",
  "mq_cluster": "L5",
  "myserver": "X",
  "mysql": "L5",
  "network_device": "L7",
  "newserver": "X",
  "opsinfo": "G",
  "oracle": "L5",
  "organization": "G",
  "panserver": "X",
  "pdu": "L7",
  "platform": "L6",
  "postgresql": "L5",
  "power_source": "L7",
  "product": "L1",
  "product_line": "L1",
  "product_team": "G",
  "redis": "L5",
  "resource_category": "L1",
  "resource_pool": "L6",
  "router": "L7",
  "server": "L6",
  "service": "L1",
  "service_catalog": "L1",
  "service_endpoint": "L3",
  "service_instance": "L4",
  "service_link": "L2",
  "sla": "G",
  "slo": "O",
  "storage_pool": "L7",
  "storage_volume": "L7",
  "switch": "L7",
  "team": "G",
  "ups": "L7",
  "virtual_platform": "L6",
  "vmware": "L6",
  "vpc": "L7",
  "vserver": "L6",
};

/** Translate a layer key for use in labels, titles and accessible names. */
export function layerLabel(layer: LayerKey, tr: (zh: string, en: string) => string): string {
  const text = LAYER_TEXT[layer];
  return tr(text.zh, text.en);
}

/** The layer of a model name, including the `a|b` host-kind syntax. */
export function modelLayer(model?: string | null): LayerKey {
  if (!model) return 'U';
  const direct = MODEL_LAYER[model];
  if (direct) return direct;
  for (const part of model.split('|')) {
    const found = MODEL_LAYER[part.trim()];
    if (found) return found;
  }
  return 'U';
}

/** Present layers in atlas reading order; deduplicates and drops empty keys. */
export function sortLayerKeys(keys: Iterable<LayerKey>): LayerKey[] {
  const present = new Set(keys);
  return LAYER_ORDER.filter((key) => present.has(key));
}

/** CSS custom property carrying this layer's light/dark colour. */
export function layerColorVar(layer: LayerKey): string {
  return `var(--cmdb-layer-${layer.toLowerCase()})`;
}
