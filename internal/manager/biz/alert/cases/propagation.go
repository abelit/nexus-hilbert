package cases

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

const (
	// PropagationStatusNotIntegrated means no topology provider was wired.
	PropagationStatusNotIntegrated = "not_integrated"
	// PropagationStatusNoMatchedResources means no confirmed resource CI was
	// available as a propagation start point.
	PropagationStatusNoMatchedResources = "no_matched_resources"
	// PropagationStatusNoMappedNodes means the confirmed CIs have no explicit
	// manager topology node mapping.
	PropagationStatusNoMappedNodes = "no_mapped_nodes"
	// PropagationStatusNoPropagation means mapped nodes exist but no
	// propagating edge was reachable within the hop limit.
	PropagationStatusNoPropagation = "no_propagation"
	// PropagationStatusMatched means propagation edges were frozen normally.
	PropagationStatusMatched = "matched"
	// PropagationStatusPartial means some mappings or endpoints were ambiguous
	// or unresolved.
	PropagationStatusPartial = "partial"
	// PropagationStatusTruncated means a node, edge, relation or scan bound was
	// reached.
	PropagationStatusTruncated = "truncated"
	// PropagationStatusReferenceOnly means at least one edge was observed after
	// the occurrence window and is frozen only as a current-snapshot reference.
	PropagationStatusReferenceOnly = "reference_only"
	// PropagationStatusUnavailable means the topology or identity resolver
	// failed closed.
	PropagationStatusUnavailable = "unavailable"

	maxPropagationHops          = 2
	maxPropagationNodes         = 100
	maxPropagationEdges         = 200
	maxPropagationResolveBatch  = 100
	maxPropagationScanNodes     = 5000
	maxPropagationScanRelations = 10000
	maxPropagationCMDBStarts    = 16
)

// PropagationNode is one manager topology node exposed to the alert domain.
type PropagationNode struct {
	ID   uint64
	Type string
	Name string
}

// PropagationRelation is one manager topology relation.
type PropagationRelation struct {
	ID        uint64
	SrcID     uint64
	DstID     uint64
	Type      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PropagationRelationType is the AIOps semantics of a relation type.
type PropagationRelationType struct {
	Name              string
	Direction         string
	SemanticsTag      string
	PropagatesFailure bool
}

// PropagationTopology is the read-only manager topology seam consumed by case
// report context freezing.
type PropagationTopology interface {
	ListPropagationNodes(ctx context.Context, limit int) ([]PropagationNode, error)
	ListPropagationRelations(ctx context.Context, limit int) ([]PropagationRelation, error)
	ListPropagationRelationTypes(ctx context.Context) ([]PropagationRelationType, error)
}

// TopologyNodeCIResolver resolves explicit manager topology node bindings to
// CMDB CI IDs. It must never infer a mapping from names or numeric equality.
type TopologyNodeCIResolver interface {
	ResolveTopologyNodeCIs(ctx context.Context, nodeIDs []uint64) (map[uint64]uint64, error)
}

// PropagationCMDBEdge is one CMDB relation edge returned by the propagation
// aware impact API. FromCIID/ToCIID are the traversal step endpoints, while
// RelationDirection is the registered relation type direction.
type PropagationCMDBEdge struct {
	RelationID        uint64
	RelationType      string
	RelationDirection string
	FromCIID          uint64
	ToCIID            uint64
	FromName          string
	ToName            string
	Direction         string
	Hop               int
	Propagates        bool
	EvidenceSource    string
	Confidence        *float64
	ObservedAt        *time.Time
}

// CMDBPropagationResult is the bounded CMDB relation-graph traversal result.
type CMDBPropagationResult struct {
	Edges     []PropagationCMDBEdge
	Truncated bool
	Filtered  bool
}

// CMDBPropagationProvider reads the CMDB relation graph with propagation
// direction, relation validity and ACL filtering applied by CMDB.
type CMDBPropagationProvider interface {
	CMDBPropagation(ctx context.Context, startCIIDs []uint64, asOf time.Time, maxDepth, maxNodes, maxPaths int) (CMDBPropagationResult, error)
}

// PropagationSnapshot is the bounded, versioned propagation result frozen into
// a case report context.
type PropagationSnapshot struct {
	Edges  []FrozenPropagationEdge
	Status string
	Issues []string
}

// SetPropagationProvider wires the read-only manager topology graph and the
// explicit node->CI identity resolver. Leaving either nil keeps reports
// working with propagation_edges_status=not_integrated.
func (u *Usecase) SetPropagationProvider(topology PropagationTopology, resolver TopologyNodeCIResolver) {
	if u == nil {
		return
	}
	u.propagationTopology = topology
	u.propagationResolver = resolver
}

// SetCMDBPropagationProvider wires the CMDB relation-graph propagation seam.
// The adapter must enforce CMDB ACL, relation direction and validity.
func (u *Usecase) SetCMDBPropagationProvider(provider CMDBPropagationProvider) {
	if u == nil {
		return
	}
	u.cmdbPropagation = provider
}

func (u *Usecase) propagationSnapshot(ctx context.Context, resources []model.ResourceMatch, windowStart, windowEnd time.Time) (PropagationSnapshot, error) {
	out := PropagationSnapshot{Edges: []FrozenPropagationEdge{}, Status: PropagationStatusNotIntegrated}
	managerConfigured := u != nil && u.propagationTopology != nil && u.propagationResolver != nil
	cmdbConfigured := u != nil && u.cmdbPropagation != nil
	if !managerConfigured && !cmdbConfigured {
		return out, nil
	}
	matchedCIs := map[uint64]struct{}{}
	for i := range resources {
		r := &resources[i]
		if r.Status != model.ResourceMatchMatched || r.CIID == nil || *r.CIID == 0 {
			continue
		}
		matchedCIs[*r.CIID] = struct{}{}
	}
	if len(matchedCIs) == 0 {
		out.Status = PropagationStatusNoMatchedResources
		return out, nil
	}

	managerPart := PropagationSnapshot{Edges: []FrozenPropagationEdge{}, Status: PropagationStatusNotIntegrated}
	if managerConfigured {
		managerPart = u.managerPropagationSnapshot(ctx, matchedCIs, windowEnd)
	}
	cmdbPart := PropagationSnapshot{Edges: []FrozenPropagationEdge{}, Status: PropagationStatusNotIntegrated}
	if cmdbConfigured {
		cmdbPart = u.cmdbPropagationSnapshot(ctx, matchedCIs, windowEnd)
	}
	return mergePropagationSnapshots(managerPart, cmdbPart), nil
}

func (u *Usecase) managerPropagationSnapshot(ctx context.Context, matchedCIs map[uint64]struct{}, windowEnd time.Time) PropagationSnapshot {
	out := PropagationSnapshot{Edges: []FrozenPropagationEdge{}, Status: PropagationStatusNotIntegrated}
	issues := map[string]struct{}{}
	addIssue := func(issue string) { issues[issue] = struct{}{} }
	truncated := false
	referenceOnly := false

	nodes, err := u.propagationTopology.ListPropagationNodes(ctx, maxPropagationScanNodes+1)
	if err != nil {
		return propagationUnavailable(out, "topology_nodes_unavailable")
	}
	if len(nodes) > maxPropagationScanNodes {
		nodes = nodes[:maxPropagationScanNodes]
		truncated = true
		addIssue("nodes_truncated")
	}
	nodeByID := make(map[uint64]PropagationNode, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	nodeIDs := make([]uint64, 0, len(nodes))
	for _, n := range nodes {
		if n.ID != 0 {
			nodeIDs = append(nodeIDs, n.ID)
		}
	}
	ciByNode := make(map[uint64]uint64, len(nodeIDs))
	for start := 0; start < len(nodeIDs); start += maxPropagationResolveBatch {
		end := start + maxPropagationResolveBatch
		if end > len(nodeIDs) {
			end = len(nodeIDs)
		}
		resolved, err := u.propagationResolver.ResolveTopologyNodeCIs(ctx, nodeIDs[start:end])
		if err != nil {
			return propagationUnavailable(out, "node_ci_resolver_unavailable")
		}
		for nodeID, ciID := range resolved {
			if nodeID != 0 && ciID != 0 {
				ciByNode[nodeID] = ciID
			}
		}
	}

	nodesByCI := map[uint64][]uint64{}
	for nodeID, ciID := range ciByNode {
		nodesByCI[ciID] = append(nodesByCI[ciID], nodeID)
	}
	starts := []uint64{}
	for ciID := range matchedCIs {
		ids := nodesByCI[ciID]
		switch len(ids) {
		case 0:
			continue
		case 1:
			starts = append(starts, ids[0])
		default:
			addIssue("ambiguous_ci_mapping")
		}
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	if len(starts) == 0 {
		out.Issues = sortedIssueList(issues)
		if hasIssue(out.Issues, "ambiguous_ci_mapping") {
			out.Status = PropagationStatusPartial
		} else {
			out.Status = PropagationStatusNoMappedNodes
		}
		return out
	}

	relationTypes, err := u.propagationTopology.ListPropagationRelationTypes(ctx)
	if err != nil {
		return propagationUnavailable(out, "relation_types_unavailable")
	}
	typeByID := make(map[string]PropagationRelationType, len(relationTypes))
	for _, rt := range relationTypes {
		if rt.Name == "" || !rt.PropagatesFailure {
			continue
		}
		if rt.Direction == "" {
			rt.Direction = "src_to_dst"
		}
		typeByID[rt.Name] = rt
	}

	relations, err := u.propagationTopology.ListPropagationRelations(ctx, maxPropagationScanRelations+1)
	if err != nil {
		return propagationUnavailable(out, "topology_relations_unavailable")
	}
	if len(relations) > maxPropagationScanRelations {
		relations = relations[:maxPropagationScanRelations]
		truncated = true
		addIssue("relations_truncated")
	}

	type adjacency struct {
		next          uint64
		relation      PropagationRelation
		relationType  PropagationRelationType
		direction     string
		evidenceState string
	}
	edgesByNode := map[uint64][]adjacency{}
	for _, rel := range relations {
		if rel.SrcID == 0 || rel.DstID == 0 || rel.SrcID == rel.DstID {
			continue
		}
		rt, ok := typeByID[rel.Type]
		if !ok {
			continue
		}
		// A relation observed after the occurrence window cannot prove the
		// historical propagation path. Freeze it, but mark it reference-only.
		if !rel.UpdatedAt.IsZero() && rel.UpdatedAt.After(windowEnd) {
			referenceOnly = true
			addIssue("relation_snapshot_after_window")
		}
		if !rel.CreatedAt.IsZero() && rel.CreatedAt.After(windowEnd) {
			continue
		}
		evidenceState := "observed_in_window"
		if !rel.UpdatedAt.IsZero() && rel.UpdatedAt.After(windowEnd) {
			evidenceState = "snapshot_only"
		}
		addEdge := func(from, next uint64, direction string) {
			edgesByNode[from] = append(edgesByNode[from], adjacency{
				next: next, relation: rel, relationType: rt, direction: direction, evidenceState: evidenceState,
			})
		}
		switch rt.Direction {
		case "bidirectional":
			addEdge(rel.SrcID, rel.DstID, "bidirectional")
			addEdge(rel.DstID, rel.SrcID, "bidirectional")
		case "dst_to_src":
			// Failure on Dst propagates to Src: Dst->Src is downstream,
			// Src->Dst is the upstream cause direction.
			addEdge(rel.DstID, rel.SrcID, "downstream")
			addEdge(rel.SrcID, rel.DstID, "upstream")
		default:
			addEdge(rel.SrcID, rel.DstID, "downstream")
			addEdge(rel.DstID, rel.SrcID, "upstream")
		}
	}

	type queueItem struct {
		nodeID uint64
		hop    int
	}
	visited := map[uint64]bool{}
	queue := make([]queueItem, 0, len(starts))
	for _, id := range starts {
		if len(visited) >= maxPropagationNodes {
			truncated = true
			addIssue("nodes_truncated")
			break
		}
		if !visited[id] {
			visited[id] = true
			queue = append(queue, queueItem{nodeID: id, hop: 0})
		}
	}
	edges := []FrozenPropagationEdge{}
	unresolved := map[uint64]struct{}{}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		if cur.hop >= maxPropagationHops {
			continue
		}
		for _, adj := range edgesByNode[cur.nodeID] {
			nextCI, mapped := ciByNode[adj.next]
			if !mapped {
				unresolved[adj.next] = struct{}{}
				continue
			}
			if visited[adj.next] {
				continue // de-cycle: each node is frozen once at its nearest hop
			}
			if len(edges) >= maxPropagationEdges {
				truncated = true
				addIssue("edges_truncated")
				break
			}
			if len(visited) >= maxPropagationNodes {
				truncated = true
				addIssue("nodes_truncated")
				break
			}
			from := nodeByID[cur.nodeID]
			to := nodeByID[adj.next]
			fromCI, fromMapped := ciByNode[cur.nodeID]
			if !fromMapped || from.ID == 0 {
				from.ID = cur.nodeID
			}
			if to.ID == 0 {
				to.ID = adj.next
			}
			fromCIVal := fromCI
			toCIVal := nextCI
			edges = append(edges, FrozenPropagationEdge{
				From: toEdgeNodeName(from), To: toEdgeNodeName(to),
				Direction: adj.direction, Source: "manager_topology",
				RelationID: adj.relation.ID, FromNodeID: cur.nodeID, ToNodeID: adj.next,
				FromCIID: &fromCIVal, ToCIID: &toCIVal,
				RelationType: adj.relation.Type, SemanticsTag: adj.relationType.SemanticsTag,
				Hop: cur.hop + 1, EvidenceStatus: adj.evidenceState,
			})
			visited[adj.next] = true
			queue = append(queue, queueItem{nodeID: adj.next, hop: cur.hop + 1})
		}
	}
	if len(unresolved) > 0 {
		addIssue("unmapped_neighbor")
	}
	sort.SliceStable(edges, func(i, j int) bool { return comparePropagationEdges(edges[i], edges[j]) < 0 })

	out.Edges = edges
	out.Issues = sortedIssueList(issues)
	switch {
	case truncated:
		out.Status = PropagationStatusTruncated
	case len(unresolved) > 0 || hasIssue(out.Issues, "ambiguous_ci_mapping"):
		out.Status = PropagationStatusPartial
	case referenceOnly:
		out.Status = PropagationStatusReferenceOnly
	case len(edges) == 0:
		out.Status = PropagationStatusNoPropagation
	default:
		out.Status = PropagationStatusMatched
	}
	return out
}

func (u *Usecase) cmdbPropagationSnapshot(ctx context.Context, matchedCIs map[uint64]struct{}, windowEnd time.Time) PropagationSnapshot {
	out := PropagationSnapshot{Edges: []FrozenPropagationEdge{}, Status: PropagationStatusNotIntegrated}
	starts := make([]uint64, 0, len(matchedCIs))
	for ciID := range matchedCIs {
		starts = append(starts, ciID)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	issues := map[string]struct{}{}
	addIssue := func(issue string) { issues[issue] = struct{}{} }
	truncated := false
	if len(starts) > maxPropagationCMDBStarts {
		starts = starts[:maxPropagationCMDBStarts]
		truncated = true
		addIssue("cmdb_starts_truncated")
	}

	result, err := u.cmdbPropagation.CMDBPropagation(ctx, starts, windowEnd, maxPropagationHops, maxPropagationNodes, maxPropagationEdges)
	if err != nil {
		addIssue("cmdb_relation_graph_unavailable")
	}
	if result.Truncated {
		truncated = true
		addIssue("cmdb_edges_truncated")
	}
	if result.Filtered {
		addIssue("cmdb_acl_filtered")
	}
	referenceOnly := false
	edges := []FrozenPropagationEdge{}
	nodes := map[uint64]struct{}{}
	for _, id := range starts {
		nodes[id] = struct{}{}
	}
	seenEdges := map[string]struct{}{}
	for _, edge := range result.Edges {
		if !edge.Propagates || edge.FromCIID == 0 || edge.ToCIID == 0 || edge.FromCIID == edge.ToCIID {
			continue
		}
		key := cmdbEdgeKey(edge)
		if _, dup := seenEdges[key]; dup {
			continue
		}
		seenEdges[key] = struct{}{}
		if len(edges) >= maxPropagationEdges {
			truncated = true
			addIssue("cmdb_edges_truncated")
			break
		}
		nextNodes := map[uint64]struct{}{}
		for id := range nodes {
			nextNodes[id] = struct{}{}
		}
		nextNodes[edge.FromCIID] = struct{}{}
		nextNodes[edge.ToCIID] = struct{}{}
		if len(nextNodes) > maxPropagationNodes {
			truncated = true
			addIssue("cmdb_nodes_truncated")
			break
		}
		nodes = nextNodes
		evidenceState := "observed_in_window"
		if edge.ObservedAt == nil || edge.ObservedAt.After(windowEnd) {
			evidenceState = "snapshot_only"
			if !referenceOnly {
				referenceOnly = true
			}
			addIssue("relation_snapshot_after_window")
		}
		fromCI := edge.FromCIID
		toCI := edge.ToCIID
		hop := edge.Hop
		if hop <= 0 {
			hop = 1
		}
		edges = append(edges, FrozenPropagationEdge{
			From: cmdbEdgeName(edge.FromName, edge.FromCIID), To: cmdbEdgeName(edge.ToName, edge.ToCIID),
			Direction: edge.Direction, Source: "cmdb_relation_graph",
			RelationID: edge.RelationID, FromCIID: &fromCI, ToCIID: &toCI,
			RelationType: edge.RelationType, Hop: hop, EvidenceStatus: evidenceState,
			EvidenceSource: edge.EvidenceSource, Confidence: edge.Confidence, ObservedAt: edge.ObservedAt,
		})
	}
	sort.SliceStable(edges, func(i, j int) bool { return comparePropagationEdges(edges[i], edges[j]) < 0 })
	out.Edges = edges
	out.Issues = sortedIssueList(issues)
	switch {
	case truncated:
		out.Status = PropagationStatusTruncated
	case result.Filtered || (err != nil && len(edges) > 0):
		out.Status = PropagationStatusPartial
	case err != nil:
		out.Status = PropagationStatusUnavailable
	case referenceOnly:
		out.Status = PropagationStatusReferenceOnly
	case len(edges) == 0:
		out.Status = PropagationStatusNoPropagation
	default:
		out.Status = PropagationStatusMatched
	}
	return out
}

func mergePropagationSnapshots(manager, cmdb PropagationSnapshot) PropagationSnapshot {
	issueSet := map[string]struct{}{}
	for _, issue := range manager.Issues {
		issueSet[issue] = struct{}{}
	}
	for _, issue := range cmdb.Issues {
		issueSet[issue] = struct{}{}
	}
	if manager.Status == PropagationStatusUnavailable {
		issueSet["manager_topology_unavailable"] = struct{}{}
	}
	if cmdb.Status == PropagationStatusUnavailable {
		issueSet["cmdb_relation_graph_unavailable"] = struct{}{}
	}
	edges := append([]FrozenPropagationEdge{}, manager.Edges...)
	truncated := manager.Status == PropagationStatusTruncated || cmdb.Status == PropagationStatusTruncated
	if len(edges)+len(cmdb.Edges) > maxPropagationEdges {
		truncated = true
		issueSet["edges_truncated"] = struct{}{}
		remaining := maxPropagationEdges - len(edges)
		if remaining > 0 {
			edges = append(edges, cmdb.Edges[:remaining]...)
		}
	} else {
		edges = append(edges, cmdb.Edges...)
	}
	sort.SliceStable(edges, func(i, j int) bool { return comparePropagationEdges(edges[i], edges[j]) < 0 })

	unavailable := func(status string) bool {
		return status == PropagationStatusUnavailable || status == PropagationStatusNotIntegrated
	}
	usable := func(status string) bool {
		return !unavailable(status)
	}
	partial := manager.Status == PropagationStatusPartial || cmdb.Status == PropagationStatusPartial ||
		(manager.Status == PropagationStatusUnavailable && usable(cmdb.Status)) ||
		(cmdb.Status == PropagationStatusUnavailable && usable(manager.Status))
	referenceOnly := manager.Status == PropagationStatusReferenceOnly || cmdb.Status == PropagationStatusReferenceOnly
	for _, edge := range edges {
		if edge.EvidenceStatus == "snapshot_only" {
			referenceOnly = true
		}
	}

	status := PropagationStatusMatched
	switch {
	case unavailable(manager.Status) && unavailable(cmdb.Status):
		status = PropagationStatusUnavailable
		if manager.Status == PropagationStatusNotIntegrated && cmdb.Status == PropagationStatusNotIntegrated {
			status = PropagationStatusNotIntegrated
		}
	case truncated:
		status = PropagationStatusTruncated
	case partial || hasIssue(sortedIssueList(issueSet), "cmdb_acl_filtered"):
		status = PropagationStatusPartial
	case (manager.Status == PropagationStatusUnavailable || cmdb.Status == PropagationStatusUnavailable) && len(edges) == 0:
		status = PropagationStatusUnavailable
	case referenceOnly:
		status = PropagationStatusReferenceOnly
	case len(edges) == 0:
		status = PropagationStatusNoPropagation
	}
	return PropagationSnapshot{Edges: edges, Status: status, Issues: sortedIssueList(issueSet)}
}

func cmdbEdgeKey(edge PropagationCMDBEdge) string {
	return strings.Join([]string{
		strings.TrimSpace(edge.RelationType), string(rune(0)),
		strings.TrimSpace(edge.Direction),
		uintString(edge.RelationID), uintString(edge.FromCIID), uintString(edge.ToCIID),
	}, ":")
}

func cmdbEdgeName(name string, ciID uint64) string {
	name = strings.TrimSpace(name)
	if name != "" {
		return name
	}
	return "ci:" + uintString(ciID)
}

func comparePropagationEdges(a, b FrozenPropagationEdge) int {
	if a.Hop != b.Hop {
		if a.Hop < b.Hop {
			return -1
		}
		return 1
	}
	if a.Source != b.Source {
		return strings.Compare(a.Source, b.Source)
	}
	if a.FromNodeID != b.FromNodeID {
		if a.FromNodeID < b.FromNodeID {
			return -1
		}
		return 1
	}
	if a.ToNodeID != b.ToNodeID {
		if a.ToNodeID < b.ToNodeID {
			return -1
		}
		return 1
	}
	if a.From != b.From {
		return strings.Compare(a.From, b.From)
	}
	if a.To != b.To {
		return strings.Compare(a.To, b.To)
	}
	if a.RelationID < b.RelationID {
		return -1
	}
	if a.RelationID > b.RelationID {
		return 1
	}
	return 0
}

func toEdgeNodeName(n PropagationNode) string {
	if n.Name != "" {
		return n.Name
	}
	return n.Type
}

func propagationUnavailable(out PropagationSnapshot, issue string) PropagationSnapshot {
	out.Edges = []FrozenPropagationEdge{}
	out.Status = PropagationStatusUnavailable
	out.Issues = []string{issue}
	return out
}

func sortedIssueList(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for issue := range set {
		out = append(out, issue)
	}
	sort.Strings(out)
	return out
}

func hasIssue(issues []string, want string) bool {
	for _, issue := range issues {
		if issue == want {
			return true
		}
	}
	return false
}

func logPropagationFailure(err error) {
	if err != nil {
		slog.Default().Warn("case propagation snapshot failed", slog.Any("err", err))
	}
}
