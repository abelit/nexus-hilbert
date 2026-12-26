import { cmdbGet } from './http';

export type LineageNode = {
  id: number;
  type_id: number;
  model: string;
  alias: string;
  layer?: string;
  name: string;
  environment?: string;
  host_kind?: string;
  state?: string;
  disabled?: boolean;
};

export type LineageEdge = {
  id: number;
  source: number;
  target: number;
  predicate: string;
  status: 'established' | 'pending' | 'mapping';
  upstream: boolean;
  downstream: boolean;
  evidence: string;
  reasons?: string[];
  observed_at?: string;
  valid_from?: string;
  valid_to?: string;
  stance?: string;
  confidence?: number;
};

export type LineageGap = {
  ci_id: number;
  rule: string;
  predicate: string;
  model: string;
  layer?: string;
  incoming: boolean;
};

export type Lineage = {
  root_id: number;
  as_of: string;
  nodes: LineageNode[];
  edges: LineageEdge[];
  gaps: LineageGap[];
  truncated: boolean;
  filtered: boolean;
};

export function getLineage(id: number, signal?: AbortSignal) {
  return cmdbGet<Lineage>(`/instances/${id}/lineage`, undefined, signal);
}
