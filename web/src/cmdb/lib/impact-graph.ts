/**
 * Parser and layout for the `cmdb_impact_analysis` tool result.
 *
 * Kept away from React and React Flow so the wire format and the layered
 * layout can be tested directly. The parser is deliberately forgiving about
 * missing optional metadata (older chat history may not carry `nodes`), but
 * rejects payloads that cannot be laid out instead of rendering an empty card.
 */

export type ImpactEdgeEvidence = {
  relation_id?: number
  relation_type: string
  category?: string
  direction?: string
  propagates: boolean
  weight?: number
  confidence?: number
  evidence_source?: string
  observed_at?: string
  from_ci_id?: number
  to_ci_id?: number
}

export type ImpactPath = {
  nodes: number[]
  edges: ImpactEdgeEvidence[]
  weight?: number
  confidence?: number
  low_confidence: boolean
}

export type ImpactAffected = {
  ci_id: number
  model: string
  name: string
  criticality: string
  distance: number
  weight?: number
  confidence?: number
  low_confidence: boolean
  paths: ImpactPath[]
  business_service_ci_ids: number[]
}

export type ImpactNodeRole = 'start' | 'affected' | 'context'

export type ImpactNodeSummary = {
  ci_id: number
  type_id?: number
  model: string
  name: string
  criticality: string
  role: ImpactNodeRole
  distance: number
}

export type ImpactBusinessService = {
  ci_id: number
  name: string
}

export type ImpactGroup = {
  key: string
  count: number
  ci_ids: number[]
}

export type ImpactCounts = {
  affected: number
  paths: number
  truncated_levels: number
  low_confidence: number
  business_services: number
}

export type ImpactResult = {
  start_ci_id: number
  start_model: string
  start_name: string
  direction: string
  depth_used: number
  as_of?: string
  truncated: boolean
  truncated_levels: number[]
  affected: ImpactAffected[]
  nodes: ImpactNodeSummary[]
  business_services: ImpactBusinessService[]
  expanded_from_start: number[]
  groups: ImpactGroup[]
  counts: ImpactCounts
  group_by?: string
  filtered: boolean
  filtered_count: number
}

export type ImpactGraphEdge = {
  key: string
  source: number
  target: number
  relationType: string
  propagates: boolean
  evidenceSource: string
  confidence?: number
  weight?: number
  observedAt?: string
  lowConfidence: boolean
  /** How many affected paths use this traversal edge. */
  count: number
}

export type ImpactPlacedNode = ImpactNodeSummary & {
  x: number
  y: number
  column: number
  affected?: ImpactAffected
}

export type ImpactGraph = {
  nodes: ImpactPlacedNode[]
  edges: ImpactGraphEdge[]
  columns: Array<{ distance: number; count: number }>
}

export const IMPACT_COLUMN_WIDTH = 280
export const IMPACT_ROW_HEIGHT = 88

type Obj = Record<string, unknown>

function asObject(value: unknown): Obj | null {
  let raw = value
  if (typeof raw === 'string') {
    try {
      raw = JSON.parse(raw)
    } catch {
      return null
    }
  }
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  return raw as Obj
}

function numberValue(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined
}

function stringValue(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function numberArray(value: unknown): number[] {
  if (!Array.isArray(value)) return []
  return value.filter((item): item is number => typeof item === 'number' && Number.isFinite(item))
}

function parseEdge(value: unknown): ImpactEdgeEvidence | null {
  const edge = asObject(value)
  if (!edge) return null
  return {
    relation_id: numberValue(edge.relation_id),
    relation_type: stringValue(edge.relation_type),
    category: stringValue(edge.category) || undefined,
    direction: stringValue(edge.direction) || undefined,
    propagates: edge.propagates !== false,
    weight: numberValue(edge.weight),
    confidence: numberValue(edge.confidence),
    evidence_source: stringValue(edge.evidence_source) || undefined,
    observed_at: stringValue(edge.observed_at) || undefined,
    from_ci_id: numberValue(edge.from_ci_id),
    to_ci_id: numberValue(edge.to_ci_id),
  }
}

function parsePath(value: unknown): ImpactPath | null {
  const path = asObject(value)
  if (!path) return null
  const edges = Array.isArray(path.edges)
    ? path.edges.map(parseEdge).filter((edge): edge is ImpactEdgeEvidence => edge !== null)
    : []
  return {
    nodes: numberArray(path.nodes),
    edges,
    weight: numberValue(path.weight),
    confidence: numberValue(path.confidence),
    low_confidence: path.low_confidence === true,
  }
}

const ROLE_RANK: Record<ImpactNodeRole, number> = { context: 1, affected: 2, start: 3 }

function parseRole(value: unknown): ImpactNodeRole | null {
  return value === 'start' || value === 'affected' || value === 'context' ? value : null
}

/**
 * Parse a tool result into an ImpactResult, or `null` when it is not one.
 *
 * Accepts an object or a JSON string (history replay stores `result_raw` for
 * rows the server could not parse). Every node referenced by a path receives a
 * summary: older results without `nodes` fall back to start/affected metadata
 * and anonymous context nodes so the chain still renders.
 */
export function parseImpactAnalysis(value: unknown): ImpactResult | null {
  const payload = asObject(value)
  if (!payload) return null
  const startCIID = numberValue(payload.start_ci_id)
  if (startCIID === undefined || startCIID <= 0) return null
  if (!Array.isArray(payload.affected)) return null

  const affected: ImpactAffected[] = []
  for (const raw of payload.affected) {
    const item = asObject(raw)
    const ciID = item ? numberValue(item.ci_id) : undefined
    if (!item || ciID === undefined || ciID <= 0) continue
    const paths = Array.isArray(item.paths)
      ? item.paths.map(parsePath).filter((path): path is ImpactPath => path !== null)
      : []
    const primary = paths[0]
    const lowConfidence = typeof item.low_confidence === 'boolean'
      ? item.low_confidence
      : primary?.low_confidence === true
    affected.push({
      ci_id: ciID,
      model: stringValue(item.model),
      name: stringValue(item.name),
      criticality: stringValue(item.criticality),
      distance: numberValue(item.distance) ?? 0,
      weight: numberValue(item.weight),
      confidence: numberValue(item.confidence) ?? primary?.confidence,
      low_confidence: lowConfidence,
      paths,
      business_service_ci_ids: numberArray(item.business_service_ci_ids),
    })
  }

  const businessServices: ImpactBusinessService[] = []
  if (Array.isArray(payload.business_services)) {
    for (const raw of payload.business_services) {
      const item = asObject(raw)
      const ciID = item ? numberValue(item.ci_id) : undefined
      if (!item || ciID === undefined) continue
      businessServices.push({ ci_id: ciID, name: stringValue(item.name) })
    }
  }

  const groups: ImpactGroup[] = []
  if (Array.isArray(payload.groups)) {
    for (const raw of payload.groups) {
      const item = asObject(raw)
      if (!item) continue
      groups.push({
        key: stringValue(item.key),
        count: numberValue(item.count) ?? 0,
        ci_ids: numberArray(item.ci_ids),
      })
    }
  }

  const summaries = new Map<number, ImpactNodeSummary>()
  const upsert = (patch: ImpactNodeSummary) => {
    const existing = summaries.get(patch.ci_id)
    if (!existing) {
      summaries.set(patch.ci_id, patch)
      return
    }
    const role = ROLE_RANK[patch.role] > ROLE_RANK[existing.role] ? patch.role : existing.role
    summaries.set(patch.ci_id, {
      ci_id: patch.ci_id,
      type_id: patch.type_id ?? existing.type_id,
      model: patch.model || existing.model,
      name: patch.name || existing.name,
      criticality: patch.criticality || existing.criticality,
      role,
      distance: role === 'start' ? 0 : patch.distance || existing.distance,
    })
  }

  upsert({
    ci_id: startCIID,
    model: stringValue(payload.start_model),
    name: stringValue(payload.start_name),
    criticality: '',
    role: 'start',
    distance: 0,
  })

  if (Array.isArray(payload.nodes)) {
    for (const raw of payload.nodes) {
      const item = asObject(raw)
      const ciID = item ? numberValue(item.ci_id) : undefined
      if (!item || ciID === undefined || ciID <= 0) continue
      const role = parseRole(item.role) ?? (ciID === startCIID ? 'start' : 'affected')
      upsert({
        ci_id: ciID,
        type_id: numberValue(item.type_id),
        model: stringValue(item.model),
        name: stringValue(item.name),
        criticality: stringValue(item.criticality),
        role,
        distance: numberValue(item.distance) ?? 0,
      })
    }
  }

  for (const item of affected) {
    upsert({
      ci_id: item.ci_id,
      model: item.model,
      name: item.name,
      criticality: item.criticality,
      role: 'affected',
      distance: item.distance,
    })
    for (const path of item.paths) {
      path.nodes.forEach((ciID, index) => {
        if (ciID <= 0) return
        if (!summaries.has(ciID)) {
          upsert({
            ci_id: ciID,
            model: '',
            name: '',
            criticality: '',
            role: 'context',
            distance: index,
          })
        }
      })
    }
  }

  const truncatedLevels = numberArray(payload.truncated_levels)
  const countsRaw = asObject(payload.counts) ?? {}
  const counts: ImpactCounts = {
    affected: numberValue(countsRaw.affected) ?? affected.length,
    paths: numberValue(countsRaw.paths) ?? affected.reduce((sum, item) => sum + item.paths.length, 0),
    truncated_levels: numberValue(countsRaw.truncated_levels) ?? truncatedLevels.length,
    low_confidence: numberValue(countsRaw.low_confidence) ?? affected.filter((item) => item.low_confidence).length,
    business_services: numberValue(countsRaw.business_services) ?? businessServices.length,
  }

  return {
    start_ci_id: startCIID,
    start_model: stringValue(payload.start_model),
    start_name: stringValue(payload.start_name),
    direction: stringValue(payload.direction) || 'downstream',
    depth_used: numberValue(payload.depth_used) ?? 0,
    as_of: stringValue(payload.as_of) || undefined,
    truncated: payload.truncated === true,
    truncated_levels: truncatedLevels,
    affected,
    nodes: [...summaries.values()],
    business_services: businessServices,
    expanded_from_start: numberArray(payload.expanded_from_start),
    groups,
    counts,
    group_by: stringValue(payload.group_by) || undefined,
    filtered: payload.filtered === true,
    filtered_count: numberValue(payload.filtered_count) ?? 0,
  }
}

function criticalityRank(value: string): number {
  switch (value.trim().toLowerCase()) {
    case 'critical':
      return 4
    case 'high':
      return 3
    case 'medium':
      return 2
    case 'low':
      return 1
    default:
      return 0
  }
}

/**
 * Build the layered AIOps chain from an ImpactResult.
 *
 * Nodes are grouped by hop distance from the start CI along the failure
 * traversal paths. Structural context containers stay in the chain (dashed in
 * the card) but are not part of the affected list; traversal edges are
 * deduplicated across paths while keeping evidence from the first path.
 */
export function buildImpactGraph(result: ImpactResult): ImpactGraph {
  const affectedByID = new Map(result.affected.map((item) => [item.ci_id, item]))
  const nodeByID = new Map<number, ImpactNodeSummary>(
    result.nodes.map((node) => [node.ci_id, node]),
  )
  if (!nodeByID.has(result.start_ci_id)) {
    nodeByID.set(result.start_ci_id, {
      ci_id: result.start_ci_id,
      model: result.start_model,
      name: result.start_name,
      criticality: '',
      role: 'start',
      distance: 0,
    })
  }

  const edgesByKey = new Map<string, ImpactGraphEdge>()
  for (const affected of result.affected) {
    for (const path of affected.paths) {
      for (let index = 1; index < path.nodes.length; index++) {
        const source = path.nodes[index - 1]
        const target = path.nodes[index]
        if (source <= 0 || target <= 0 || source === target) continue
        const evidence = path.edges[index - 1]
        const propagates = evidence ? evidence.propagates : true
        const relationType = evidence?.relation_type ?? ''
        const key = `${source}>${target}|${relationType}|${evidence?.relation_id ?? ''}|${propagates ? 'p' : 's'}`
        const existing = edgesByKey.get(key)
        if (existing) {
          existing.count += 1
          existing.lowConfidence = existing.lowConfidence || path.low_confidence
          existing.confidence ??= evidence?.confidence
          existing.evidenceSource ||= evidence?.evidence_source ?? ''
          existing.observedAt ||= evidence?.observed_at
          continue
        }
        edgesByKey.set(key, {
          key,
          source,
          target,
          relationType,
          propagates,
          evidenceSource: evidence?.evidence_source ?? '',
          confidence: evidence?.confidence,
          weight: evidence?.weight,
          observedAt: evidence?.observed_at,
          lowConfidence: path.low_confidence,
          count: 1,
        })
      }
    }
  }
  const edges = [...edgesByKey.values()]

  const adjacency = new Map<number, number[]>()
  for (const edge of edges) {
    const next = adjacency.get(edge.source) ?? []
    next.push(edge.target)
    adjacency.set(edge.source, next)
  }
  const hop = new Map<number, number>([[result.start_ci_id, 0]])
  const queue = [result.start_ci_id]
  while (queue.length > 0) {
    const current = queue.shift() as number
    const depth = hop.get(current) ?? 0
    for (const next of adjacency.get(current) ?? []) {
      if (hop.has(next)) continue
      hop.set(next, depth + 1)
      queue.push(next)
    }
  }

  const referenced = new Set<number>([result.start_ci_id, ...affectedByID.keys()])
  for (const affected of result.affected) {
    for (const path of affected.paths) {
      for (const id of path.nodes) referenced.add(id)
    }
  }
  const columns = new Map<number, ImpactNodeSummary[]>()
  const resolvedDistance = new Map<number, number>()
  for (const node of nodeByID.values()) {
    if (!referenced.has(node.ci_id)) continue
    const affected = affectedByID.get(node.ci_id)
    const distance = node.role === 'start'
      ? 0
      : hop.get(node.ci_id) ?? affected?.distance ?? node.distance
    resolvedDistance.set(node.ci_id, distance)
    const column = columns.get(distance) ?? []
    column.push(node)
    columns.set(distance, column)
  }

  const placed: ImpactPlacedNode[] = []
  const columnSummary: Array<{ distance: number; count: number }> = []
  for (const distance of [...columns.keys()].sort((a, b) => a - b)) {
    const column = columns.get(distance) ?? []
    column.sort((left, right) => {
      if (left.role === 'start' && right.role !== 'start') return -1
      if (right.role === 'start' && left.role !== 'start') return 1
      const rank = criticalityRank(right.criticality) - criticalityRank(left.criticality)
      if (rank !== 0) return rank
      if (left.role !== right.role) return left.role === 'affected' ? -1 : 1
      return left.ci_id - right.ci_id
    })
    column.forEach((node, index) => {
      const offset = index - (column.length - 1) / 2
      placed.push({
        ...node,
        distance: resolvedDistance.get(node.ci_id) ?? distance,
        column: distance,
        x: distance * IMPACT_COLUMN_WIDTH,
        y: offset * IMPACT_ROW_HEIGHT,
        affected: affectedByID.get(node.ci_id),
      })
    })
    columnSummary.push({ distance, count: column.length })
  }

  return { nodes: placed, edges, columns: columnSummary }
}
