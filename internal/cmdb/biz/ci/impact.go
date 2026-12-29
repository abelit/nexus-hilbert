package ci

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Bounds for the unified impact query. They are deliberately conservative:
// AIOps callers get an explicit truncation flag instead of an unbounded walk.
const (
	DefaultImpactDepth    = 4
	MaxImpactDepth        = 8
	DefaultImpactMaxNodes = 500
	MaxImpactMaxNodes     = 2000
	DefaultImpactMaxPaths = 50
	MaxImpactMaxPaths     = 500
	maxPathsPerNode       = 3
)

// ImpactGraphRepo is the optional graph read port used by the impact query.
// It is separate from RelationRepo so existing test doubles keep compiling.
type ImpactGraphRepo interface {
	ImpactEdges(ctx context.Context, ciIDs []model.ID) ([]ImpactEdge, error)
}

// ImpactEdge is one relation edge with the vocabulary semantics and
// provenance needed for propagation.
type ImpactEdge struct {
	RelationID model.ID

	FirstCIID  model.ID
	SecondCIID model.ID

	FirstTypeID  model.ID
	SecondTypeID model.ID

	RelationTypeID        model.ID
	RelationTypeName      string
	RelationTypeCategory  string
	RelationTypeDirection string
	Propagates            *bool
	Weight                *float64

	EvidenceSource string
	Confidence     *float64
	ObservedAt     *time.Time
	ValidFrom      *time.Time
	ValidTo        *time.Time
	PropsJSON      *string
}

// ImpactQuery is one unified AIOps impact analysis request.
type ImpactQuery struct {
	StartCIID model.ID `json:"start_ci_id"`

	// Direction is the failure-propagation direction: downstream is the
	// affected side, upstream is the cause side, both follows both.
	Direction string `json:"direction"`

	MaxDepth int `json:"max_depth"`
	MaxNodes int `json:"max_nodes"`
	MaxPaths int `json:"max_paths"`

	// OnlyPropagating defaults to true. Structural/ownership edges are not
	// followed unless the caller explicitly opts out.
	OnlyPropagating *bool `json:"only_propagating,omitempty"`

	// IncludeStructuralStart expands the start failure domain's structural
	// members before propagation (for example a rack's physical hosts).
	IncludeStructuralStart bool `json:"include_structural_start"`

	// IncludeStructuralAncestors lets a structural member climb containment
	// edges upward to its enclosing containers (for example a database
	// instance to its db_cluster) and use them as propagation context. The
	// containers themselves are not reported as affected, only propagation
	// reachable from them is. Defaults to true; set false to disable.
	IncludeStructuralAncestors *bool `json:"include_structural_ancestors,omitempty"`

	AsOf             *time.Time `json:"as_of,omitempty"`
	ConfidenceMin    *float64   `json:"confidence_min,omitempty"`
	IncludeRelations []string   `json:"include_relation_types,omitempty"`
	ExcludeRelations []string   `json:"exclude_relation_types,omitempty"`
	IncludeEvidence  bool       `json:"include_evidence"`
	GroupBy          string     `json:"group_by,omitempty"`
}

// ImpactEdgeEvidence is one traversed edge in a path.
type ImpactEdgeEvidence struct {
	RelationID     model.ID   `json:"relation_id"`
	RelationTypeID model.ID   `json:"relation_type_id"`
	RelationType   string     `json:"relation_type"`
	Category       string     `json:"category,omitempty"`
	Direction      string     `json:"direction"`
	Propagates     bool       `json:"propagates"`
	Weight         float64    `json:"weight"`
	FromCIID       model.ID   `json:"from_ci_id"`
	ToCIID         model.ID   `json:"to_ci_id"`
	EvidenceSource string     `json:"evidence_source,omitempty"`
	Confidence     *float64   `json:"confidence,omitempty"`
	ObservedAt     *time.Time `json:"observed_at,omitempty"`
}

// ImpactPath is one path from start to an affected CI.
type ImpactPath struct {
	Nodes         []model.ID           `json:"nodes"`
	Edges         []ImpactEdgeEvidence `json:"edges,omitempty"`
	Weight        float64              `json:"weight"`
	Confidence    *float64             `json:"confidence,omitempty"`
	LowConfidence bool                 `json:"low_confidence,omitempty"`
}

// ImpactAffected is one affected CI with its best path(s).
type ImpactAffected struct {
	CIID                 model.ID     `json:"ci_id"`
	Model                string       `json:"model,omitempty"`
	Name                 string       `json:"name,omitempty"`
	Criticality          string       `json:"criticality,omitempty"`
	Distance             int          `json:"distance"`
	Weight               float64      `json:"weight"`
	Confidence           *float64     `json:"confidence,omitempty"`
	Paths                []ImpactPath `json:"paths"`
	BusinessServiceCIIDs []model.ID   `json:"business_service_ci_ids,omitempty"`
}

// ImpactNodeSummary is one node referenced by the impact result (start,
// affected object or structural context container). It gives the renderer
// display metadata for intermediate path nodes without another CI lookup.
type ImpactNodeSummary struct {
	CIID        model.ID `json:"ci_id"`
	TypeID      model.ID `json:"type_id,omitempty"`
	Model       string   `json:"model,omitempty"`
	Name        string   `json:"name,omitempty"`
	Criticality string   `json:"criticality,omitempty"`
	Role        string   `json:"role"`
	Distance    int      `json:"distance"`
}

// ImpactBusinessService is a business service rolled up from affected CIs.
type ImpactBusinessService struct {
	CIID model.ID `json:"ci_id"`
	Name string   `json:"name,omitempty"`
}

// ImpactSuppressedContext records a structural container reached from its
// member that was intentionally not treated as a failed container, for example
// a cache cluster that stays available after one replica fails.
type ImpactSuppressedContext struct {
	CIID     model.ID `json:"ci_id"`
	Model    string   `json:"model,omitempty"`
	Name     string   `json:"name,omitempty"`
	Reason   string   `json:"reason"`
	Distance int      `json:"distance,omitempty"`
}

// ImpactCounts summarizes the traversal.
type ImpactCounts struct {
	Affected         int `json:"affected"`
	Paths            int `json:"paths"`
	TruncatedLevels  int `json:"truncated_levels"`
	LowConfidence    int `json:"low_confidence"`
	BusinessServices int `json:"business_services"`
}

// ImpactGroup is one grouped view of the affected CIs.
type ImpactGroup struct {
	Key   string     `json:"key"`
	Count int        `json:"count"`
	CIIDs []model.ID `json:"ci_ids"`
}

// ImpactResult is the response of one impact query.
type ImpactResult struct {
	StartCIID          model.ID                  `json:"start_ci_id"`
	StartModel         string                    `json:"start_model,omitempty"`
	StartName          string                    `json:"start_name,omitempty"`
	Direction          string                    `json:"direction"`
	DepthUsed          int                       `json:"depth_used"`
	AsOf               *time.Time                `json:"as_of,omitempty"`
	Truncated          bool                      `json:"truncated"`
	TruncatedLevels    []int                     `json:"truncated_levels,omitempty"`
	Affected           []ImpactAffected          `json:"affected"`
	Nodes              []ImpactNodeSummary       `json:"nodes,omitempty"`
	BusinessServices   []ImpactBusinessService   `json:"business_services,omitempty"`
	ExpandedFromStart  []model.ID                `json:"expanded_from_start,omitempty"`
	Groups             []ImpactGroup             `json:"groups,omitempty"`
	SuppressedContexts []ImpactSuppressedContext `json:"suppressed_contexts,omitempty"`
	Counts             ImpactCounts              `json:"counts"`
	GroupBy            string                    `json:"group_by,omitempty"`
	// Filtered marks that ACL filtering removed at least one node or edge
	// from what the traversal could otherwise have reached.
	Filtered      bool `json:"filtered,omitempty"`
	FilteredCount int  `json:"filtered_count,omitempty"`
}

type impactStep struct {
	from model.ID
	to   model.ID
	edge ImpactEdge
}

func impactEdgePropagates(edge ImpactEdge) bool {
	if edge.Propagates != nil {
		return *edge.Propagates
	}
	return true
}

// impactStructuralContainer reports the container/member orientation of a
// non-propagating structural containment edge. CMDB stores structural edges as
// src_to_dst (whole -> part); dst_to_src is accepted defensively.
func impactStructuralContainer(edge ImpactEdge) (container, member model.ID, ok bool) {
	if impactEdgePropagates(edge) {
		return 0, 0, false
	}
	name := strings.ToUpper(strings.TrimSpace(edge.RelationTypeName))
	structural := strings.EqualFold(strings.TrimSpace(edge.RelationTypeCategory), "structure") ||
		name == "CONTAINS" || name == "CONTAIN" || name == "HAS_MEMBER" ||
		name == "HAS_INSTANCE" || name == "HAS_LOCATION" || name == "HAS_BELONGING" ||
		name == "ALLOCATES"
	if !structural {
		return 0, 0, false
	}
	if strings.EqualFold(strings.TrimSpace(edge.RelationTypeDirection), "dst_to_src") {
		container, member = edge.SecondCIID, edge.FirstCIID
	} else {
		container, member = edge.FirstCIID, edge.SecondCIID
	}
	if container == 0 || member == 0 || container == member {
		return 0, 0, false
	}
	return container, member, true
}

// impactEdgeForPropagation returns the edge normalized for the requested
// propagation direction. Structural-only edges return no steps when
// onlyPropagating is true.
func impactEdgeSteps(edge ImpactEdge, direction string, onlyPropagating bool) []impactStep {
	propagates := impactEdgePropagates(edge)
	if onlyPropagating && !propagates {
		return nil
	}
	relDir := strings.TrimSpace(edge.RelationTypeDirection)
	if relDir == "" {
		relDir = "src_to_dst"
	}
	var forward, backward bool
	switch relDir {
	case "dst_to_src":
		// Prop downstream: stored Second -> First.
		forward = edge.SecondCIID != 0 && edge.FirstCIID != 0
		switch direction {
		case "downstream":
			return []impactStep{{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge}}
		case "upstream":
			return []impactStep{{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge}}
		case "both":
			return []impactStep{
				{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge},
				{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge},
			}
		}
	case "bidirectional", "both":
		forward, backward = true, true
	default: // src_to_dst
		forward = edge.FirstCIID != 0 && edge.SecondCIID != 0
	}
	if !forward && !backward {
		return nil
	}
	steps := make([]impactStep, 0, 2)
	switch direction {
	case "downstream":
		if forward {
			steps = append(steps, impactStep{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge})
		}
		if backward {
			steps = append(steps, impactStep{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge})
		}
	case "upstream":
		if forward {
			steps = append(steps, impactStep{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge})
		}
		if backward {
			steps = append(steps, impactStep{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge})
		}
	case "both":
		if forward {
			steps = append(steps,
				impactStep{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge},
				impactStep{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge})
		}
		if backward {
			steps = append(steps,
				impactStep{from: edge.FirstCIID, to: edge.SecondCIID, edge: edge},
				impactStep{from: edge.SecondCIID, to: edge.FirstCIID, edge: edge})
		}
	}
	if len(steps) > 2 {
		steps = dedupeImpactSteps(steps)
	}
	return steps
}

func dedupeImpactSteps(steps []impactStep) []impactStep {
	seen := make(map[string]bool, len(steps))
	out := steps[:0]
	for _, s := range steps {
		key := fmt.Sprintf("%d>%d>%d", s.from, s.to, s.edge.RelationID)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

// ImpactAnalysis runs a bounded, deduplicated impact traversal. It never
// mutates CMDB state.
func (u *Usecase) ImpactAnalysis(ctx context.Context, query ImpactQuery) (*ImpactResult, error) {
	return u.impactAnalysis(ctx, query, nil)
}

func (u *Usecase) impactAnalysis(ctx context.Context, query ImpactQuery, visibility *impactVisibility) (*ImpactResult, error) {
	if u.repo == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	graph, ok := u.repo.(ImpactGraphRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	query, err := normalizeImpactQuery(query)
	if err != nil {
		return nil, err
	}
	// An authorization-scoped result must never reuse or populate the
	// unscoped cache: a cached result computed for one visibility may include
	// nodes another caller is not allowed to see.
	cacheKey, cacheable := "", false
	if visibility == nil {
		cacheKey, cacheable = impactCacheKey(query)
	}
	if cacheable {
		if cached, ok := u.impactCacheGet(cacheKey, u.Now()); ok {
			return cached, nil
		}
	}
	startCI, err := u.loadInstance(ctx, query.StartCIID)
	if err != nil {
		return nil, err
	}
	startSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(startCI.TypeID))
	if err != nil {
		return nil, err
	}
	startName := ""
	startModel := ""
	if startSet != nil {
		startModel = startSet.Type.Name
		startName = u.impactNodeName(ctx, []*cimodel.CI{startCI}, map[model.ID]*AttributeSet{startSet.Type.ID: startSet})[startCI.ID]
	}

	onlyPropagating := true
	if query.OnlyPropagating != nil {
		onlyPropagating = *query.OnlyPropagating
	}
	includeStructuralAncestors := true
	if query.IncludeStructuralAncestors != nil {
		includeStructuralAncestors = *query.IncludeStructuralAncestors
	}
	climbStructural := includeStructuralAncestors && (query.Direction == "downstream" || query.Direction == "both")
	includeSet := relationFilterSet(query.IncludeRelations)
	excludeSet := relationFilterSet(query.ExcludeRelations)
	now := u.Now()
	asOf := query.AsOf
	if asOf == nil {
		asOf = &now
	}

	type state struct {
		ciID     model.ID
		distance int
		path     ImpactPath
		// climbed marks a structural container reached by walking a
		// member -> container edge. It is traversal context, not an
		// affected CI, and must not fan out through structural edges again.
		climbed bool
	}
	type nodeState struct {
		distance int
		paths    []ImpactPath
		order    int
	}
	res := &ImpactResult{
		StartCIID: query.StartCIID, StartModel: startModel, StartName: startName,
		Direction: query.Direction, AsOf: query.AsOf, Affected: []ImpactAffected{},
	}
	nodes := map[model.ID]*nodeState{}
	contexts := map[model.ID]int{}
	type suppressedCacheContext struct {
		reason   string
		distance int
	}
	suppressed := map[model.ID]suppressedCacheContext{}
	nextOrder := 0
	totalPaths := 0
	truncated := false
	truncatedLevels := map[int]bool{}
	lowConfidence := 0
	expandedSet := map[model.ID]bool{}

	addPath := func(target model.ID, distance int, path ImpactPath, level int) {
		if existing, ok := nodes[target]; ok {
			if distance < existing.distance {
				existing.distance = distance
				existing.paths = []ImpactPath{path}
				totalPaths++
			} else if distance == existing.distance && len(existing.paths) < maxPathsPerNode && totalPaths < query.MaxPaths {
				existing.paths = append(existing.paths, path)
				totalPaths++
			} else if distance == existing.distance && totalPaths >= query.MaxPaths {
				truncated = true
				truncatedLevels[level] = true
			}
			return
		}
		if len(nodes) >= query.MaxNodes || totalPaths >= query.MaxPaths {
			truncated = true
			truncatedLevels[level] = true
			return
		}
		nodes[target] = &nodeState{distance: distance, paths: []ImpactPath{path}, order: nextOrder}
		nextOrder++
		totalPaths++
	}

	extendPath := func(item state, to model.ID, edge ImpactEdge) ImpactPath {
		ev := impactEvidence(edge, query.IncludeEvidence)
		edgeWeight := impactEdgeWeight(edge)
		path := ImpactPath{
			Nodes:         append(append([]model.ID{}, item.path.Nodes...), to),
			Edges:         append(append([]ImpactEdgeEvidence{}, item.path.Edges...), ev),
			Weight:        item.path.Weight + edgeWeight,
			LowConfidence: item.path.LowConfidence || impactEdgeLowConfidence(edge, query.ConfidenceMin),
		}
		path.Confidence = impactPathConfidence(path.Edges)
		if len(path.Nodes) == 1 {
			path.Nodes = []model.ID{query.StartCIID, to}
		}
		return path
	}

	// Expand the start failure domain over structure/containment edges only.
	if query.IncludeStructuralStart {
		edges, err := graph.ImpactEdges(ctx, []model.ID{query.StartCIID})
		if err != nil {
			return nil, err
		}
		if visibility != nil {
			edges = visibility.filterEdges(edges)
		}
		for _, edge := range edges {
			if edge.FirstCIID != query.StartCIID || edge.SecondCIID == 0 || edge.SecondCIID == query.StartCIID {
				continue
			}
			propagates := true
			if edge.Propagates != nil {
				propagates = *edge.Propagates
			}
			if propagates || edge.RelationTypeName != "HAS_LOCATION" && edge.RelationTypeName != "HAS_MEMBER" && edge.RelationTypeName != "CONTAINS" {
				continue
			}
			if !impactEdgeAllowed(edge, includeSet, excludeSet, asOf, query.ConfidenceMin) {
				continue
			}
			ev := impactEvidence(edge, query.IncludeEvidence)
			path := ImpactPath{
				Nodes:         []model.ID{query.StartCIID, edge.SecondCIID},
				Edges:         []ImpactEdgeEvidence{ev},
				Weight:        impactEdgeWeight(edge),
				LowConfidence: impactEdgeLowConfidence(edge, query.ConfidenceMin),
			}
			path.Confidence = impactPathConfidence(path.Edges)
			addPath(edge.SecondCIID, 1, path, 1)
			if _, ok := nodes[edge.SecondCIID]; ok {
				expandedSet[edge.SecondCIID] = true
			}
		}
		res.ExpandedFromStart = make([]model.ID, 0, len(expandedSet))
		for id := range expandedSet {
			res.ExpandedFromStart = append(res.ExpandedFromStart, id)
		}
		sort.Slice(res.ExpandedFromStart, func(i, j int) bool { return res.ExpandedFromStart[i] < res.ExpandedFromStart[j] })
	}

	// Build frontier level by level. Start at distance 0; expanded structural
	// members are merged at distance 1.
	frontier := []state{{ciID: query.StartCIID, distance: 0}}
	queued := map[model.ID]bool{query.StartCIID: true}
	if query.IncludeStructuralStart && len(res.ExpandedFromStart) > 0 {
		for _, id := range res.ExpandedFromStart {
			if n := nodes[id]; n != nil && len(n.paths) > 0 {
				frontier = append(frontier, state{ciID: id, distance: 1, path: n.paths[0]})
				queued[id] = true
			}
		}
	}
	for len(frontier) > 0 {
		expandable := make([]state, 0, len(frontier))
		frontierIDs := make([]model.ID, 0, len(frontier))
		seenID := make(map[model.ID]bool, len(frontier))
		for _, item := range frontier {
			if item.distance >= query.MaxDepth {
				continue
			}
			expandable = append(expandable, item)
			if !seenID[item.ciID] {
				seenID[item.ciID] = true
				frontierIDs = append(frontierIDs, item.ciID)
			}
		}
		if len(expandable) == 0 {
			break
		}
		levelEdges, err := graph.ImpactEdges(ctx, frontierIDs)
		if err != nil {
			return nil, err
		}
		if visibility != nil {
			levelEdges = visibility.filterEdges(levelEdges)
		}
		// Index this level's edges by endpoint so the traversal issues one
		// graph read per level rather than one per node.
		edgesByNode := make(map[model.ID][]ImpactEdge, len(frontierIDs))
		for _, edge := range levelEdges {
			edgesByNode[edge.FirstCIID] = append(edgesByNode[edge.FirstCIID], edge)
			if edge.SecondCIID != edge.FirstCIID {
				edgesByNode[edge.SecondCIID] = append(edgesByNode[edge.SecondCIID], edge)
			}
		}
		next := make([]state, 0)
		for _, item := range expandable {
			edges := edgesByNode[item.ciID]
			level := item.distance + 1
			for _, edge := range edges {
				if !impactEdgeAllowed(edge, includeSet, excludeSet, asOf, query.ConfidenceMin) {
					continue
				}
				propagates := impactEdgePropagates(edge)
				// Climbed containers are context for their members; do not
				// let them fan out over structural/ownership edges to
				// unrelated siblings.
				if !item.climbed || propagates {
					for _, step := range impactEdgeSteps(edge, query.Direction, onlyPropagating) {
						if step.from != item.ciID || step.to == 0 || step.to == query.StartCIID {
							continue
						}
						path := extendPath(item, step.to, step.edge)
						addPath(step.to, level, path, level)
						if _, seen := nodes[step.to]; seen && !queued[step.to] && nodes[step.to].distance == level {
							queued[step.to] = true
							next = append(next, state{ciID: step.to, distance: level, path: path})
						}
					}
				}
				if !climbStructural {
					continue
				}
				container, member, ok := impactStructuralContainer(edge)
				if !ok || member != item.ciID || container == item.ciID || container == query.StartCIID {
					continue
				}
				if _, affected := nodes[container]; affected {
					continue
				}
				if _, seen := contexts[container]; seen {
					continue
				}
				if len(contexts) >= query.MaxNodes {
					truncated = true
					truncatedLevels[level] = true
					continue
				}
				if suppressedOK, reason, err := u.impactCacheClusterSuppressesMemberFailure(
					ctx, graph, visibility, member, container, includeSet, excludeSet, asOf, query.ConfidenceMin); err != nil {
					return nil, err
				} else if suppressedOK {
					suppressed[container] = suppressedCacheContext{reason: reason, distance: level}
					continue
				}
				path := extendPath(item, container, edge)
				contexts[container] = level
				if !queued[container] {
					queued[container] = true
					next = append(next, state{ciID: container, distance: level, path: path, climbed: true})
				}
			}
		}
		frontier = next
	}
	depthUsed := 0
	for _, n := range nodes {
		if n.distance > depthUsed {
			depthUsed = n.distance
		}
	}
	res.DepthUsed = depthUsed
	res.Truncated = truncated
	if len(truncatedLevels) > 0 {
		levels := make([]int, 0, len(truncatedLevels))
		for level := range truncatedLevels {
			levels = append(levels, level)
		}
		sort.Ints(levels)
		res.TruncatedLevels = levels
	}

	referenced := map[model.ID]bool{query.StartCIID: true}
	for id := range nodes {
		referenced[id] = true
	}
	for id := range suppressed {
		referenced[id] = true
	}
	for _, item := range nodes {
		for _, path := range item.paths {
			for _, id := range path.Nodes {
				referenced[id] = true
			}
		}
	}
	// Load node metadata (model names, display names, criticality). Structural
	// context nodes appear in paths too, so load their labels as well; dead-end
	// context nodes that no affected path uses are not returned.
	ids := make([]model.ID, 0, len(referenced))
	for id := range referenced {
		ids = append(ids, id)
	}
	cis, err := u.repo.LoadCIs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("cmdb ci: impact load CIs: %w", err)
	}
	typeSets := map[model.ID]*AttributeSet{}
	for _, ci := range cis {
		if ci == nil {
			continue
		}
		if _, ok := typeSets[ci.TypeID]; ok {
			continue
		}
		set, err := u.types.ResolveForCI(ctx, fmt.Sprint(ci.TypeID))
		if err != nil {
			return nil, err
		}
		typeSets[ci.TypeID] = set
	}
	names := u.impactNodeNames(ctx, cis, typeSets)
	criticalities := u.impactNodeCriticalities(ctx, cis, typeSets)
	models := map[model.ID]string{}
	typeIDs := map[model.ID]model.ID{}
	for id, ci := range cis {
		if ci == nil {
			continue
		}
		typeIDs[id] = ci.TypeID
		if set := typeSets[ci.TypeID]; set != nil {
			models[id] = set.Type.Name
		}
	}

	affected := make([]ImpactAffected, 0, len(nodes))
	for id, n := range nodes {
		affected = append(affected, ImpactAffected{
			CIID: id, Model: models[id], Name: names[id], Criticality: criticalities[id],
			Distance: n.distance, Paths: n.paths,
		})
	}
	// Derive aggregate weight/confidence from the primary path.
	for i := range affected {
		if len(affected[i].Paths) > 0 {
			affected[i].Weight = affected[i].Paths[0].Weight
			affected[i].Confidence = affected[i].Paths[0].Confidence
			if affected[i].Paths[0].LowConfidence {
				lowConfidence++
			}
		}
	}
	sortImpactAffected(affected)

	// Business rollup through structural CONTAINS edges (business_service ->
	// application_service) is a one-hop roll-up, not a propagation step.
	var allowNode func(model.ID, model.ID) bool
	if visibility != nil {
		allowNode = visibility.allow
	}
	business, businessByAffected, err := u.impactBusinessServices(ctx, graph, affected, typeSets, allowNode)
	if err != nil {
		return nil, err
	}
	for i := range affected {
		if ids := businessByAffected[affected[i].CIID]; len(ids) > 0 {
			affected[i].BusinessServiceCIIDs = ids
		}
	}
	res.BusinessServices = business
	res.Affected = affected
	nodeSummaries := make([]ImpactNodeSummary, 0, len(affected)+len(contexts)+1)
	nodeSummaries = append(nodeSummaries, ImpactNodeSummary{
		CIID: query.StartCIID, TypeID: typeIDs[query.StartCIID], Model: startModel, Name: startName,
		Criticality: criticalities[query.StartCIID], Role: "start", Distance: 0,
	})
	for _, item := range affected {
		nodeSummaries = append(nodeSummaries, ImpactNodeSummary{
			CIID: item.CIID, TypeID: typeIDs[item.CIID], Model: item.Model, Name: item.Name,
			Criticality: item.Criticality, Role: "affected", Distance: item.Distance,
		})
	}
	contextIDs := make([]model.ID, 0, len(contexts))
	for id := range contexts {
		if id == query.StartCIID || !referenced[id] {
			continue
		}
		if _, isAffected := nodes[id]; isAffected {
			continue
		}
		contextIDs = append(contextIDs, id)
	}
	sort.Slice(contextIDs, func(i, j int) bool { return contextIDs[i] < contextIDs[j] })
	for _, id := range contextIDs {
		nodeSummaries = append(nodeSummaries, ImpactNodeSummary{
			CIID: id, TypeID: typeIDs[id], Model: models[id], Name: names[id],
			Criticality: criticalities[id], Role: "context", Distance: contexts[id],
		})
	}
	suppressedIDs := make([]model.ID, 0, len(suppressed))
	for id := range suppressed {
		if id == query.StartCIID {
			continue
		}
		if _, affected := nodes[id]; affected {
			continue
		}
		suppressedIDs = append(suppressedIDs, id)
	}
	sort.Slice(suppressedIDs, func(i, j int) bool { return suppressedIDs[i] < suppressedIDs[j] })
	for _, id := range suppressedIDs {
		nodeSummaries = append(nodeSummaries, ImpactNodeSummary{
			CIID: id, TypeID: typeIDs[id], Model: models[id], Name: names[id],
			Criticality: criticalities[id], Role: "context", Distance: suppressed[id].distance,
		})
		res.SuppressedContexts = append(res.SuppressedContexts, ImpactSuppressedContext{
			CIID: id, Model: models[id], Name: names[id],
			Reason: suppressed[id].reason, Distance: suppressed[id].distance,
		})
	}
	res.Nodes = nodeSummaries
	res.Counts = ImpactCounts{
		Affected: len(affected), Paths: totalPaths, TruncatedLevels: len(res.TruncatedLevels),
		LowConfidence: lowConfidence, BusinessServices: len(business),
	}
	res.GroupBy = query.GroupBy
	if query.GroupBy != "" {
		res.Groups = groupImpactAffected(query.GroupBy, affected, business)
	}
	if visibility != nil {
		res.Filtered, res.FilteredCount = visibility.summary()
	}
	if cacheable {
		u.impactCachePut(cacheKey, res, u.Now())
	}
	return res, nil
}

func normalizeImpactQuery(q ImpactQuery) (ImpactQuery, error) {
	if q.StartCIID <= 0 {
		return q, fmt.Errorf("%w: start_ci_id is required", errs.ErrInvalid)
	}
	direction := strings.ToLower(strings.TrimSpace(q.Direction))
	if direction == "" {
		direction = "downstream"
	}
	switch direction {
	case "downstream", "upstream", "both":
	default:
		return q, fmt.Errorf("%w: direction must be downstream, upstream or both", errs.ErrInvalid)
	}
	q.Direction = direction
	if q.MaxDepth <= 0 {
		q.MaxDepth = DefaultImpactDepth
	}
	if q.MaxDepth > MaxImpactDepth {
		q.MaxDepth = MaxImpactDepth
	}
	if q.MaxNodes <= 0 {
		q.MaxNodes = DefaultImpactMaxNodes
	}
	if q.MaxNodes > MaxImpactMaxNodes {
		q.MaxNodes = MaxImpactMaxNodes
	}
	if q.MaxPaths <= 0 {
		q.MaxPaths = DefaultImpactMaxPaths
	}
	if q.MaxPaths > MaxImpactMaxPaths {
		q.MaxPaths = MaxImpactMaxPaths
	}
	if q.ConfidenceMin != nil && (*q.ConfidenceMin < 0 || *q.ConfidenceMin > 1) {
		return q, fmt.Errorf("%w: confidence_min must be in [0,1]", errs.ErrInvalid)
	}
	q.GroupBy = strings.ToLower(strings.TrimSpace(q.GroupBy))
	switch q.GroupBy {
	case "", "model", "criticality", "business_service":
	default:
		return q, fmt.Errorf("%w: group_by must be model, criticality or business_service", errs.ErrInvalid)
	}
	return q, nil
}

func relationFilterSet(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]bool, len(names))
	for _, name := range names {
		if n := strings.ToUpper(strings.TrimSpace(name)); n != "" {
			out[n] = true
		}
	}
	return out
}

func impactEdgeAllowed(edge ImpactEdge, include, exclude map[string]bool, asOf *time.Time, confidenceMin *float64) bool {
	name := strings.ToUpper(strings.TrimSpace(edge.RelationTypeName))
	if len(include) > 0 && !include[name] {
		return false
	}
	if len(exclude) > 0 && exclude[name] {
		return false
	}
	if !impactEdgeWithinValidity(edge, asOf) {
		return false
	}
	if confidenceMin != nil && edge.Confidence != nil && *edge.Confidence < *confidenceMin {
		return false
	}
	return true
}

func impactEdgeWithinValidity(edge ImpactEdge, asOf *time.Time) bool {
	if asOf == nil {
		return true
	}
	if edge.ValidFrom != nil && edge.ValidFrom.After(*asOf) {
		return false
	}
	if edge.ValidTo != nil && edge.ValidTo.Before(*asOf) {
		return false
	}
	return true
}

func impactEdgeWeight(edge ImpactEdge) float64 {
	if edge.Weight != nil {
		return *edge.Weight
	}
	return 1
}

func impactEdgeLowConfidence(edge ImpactEdge, confidenceMin *float64) bool {
	if edge.Confidence == nil {
		return true
	}
	if confidenceMin != nil && *edge.Confidence < *confidenceMin {
		return true
	}
	return false
}

func impactEvidence(edge ImpactEdge, includeEvidence bool) ImpactEdgeEvidence {
	propagates := true
	if edge.Propagates != nil {
		propagates = *edge.Propagates
	}
	weight := impactEdgeWeight(edge)
	ev := ImpactEdgeEvidence{
		RelationID: edge.RelationID, RelationTypeID: edge.RelationTypeID,
		RelationType: edge.RelationTypeName, Category: edge.RelationTypeCategory,
		Direction: edge.RelationTypeDirection, Propagates: propagates, Weight: weight,
		FromCIID: edge.FirstCIID, ToCIID: edge.SecondCIID,
	}
	if includeEvidence {
		ev.EvidenceSource = edge.EvidenceSource
		ev.Confidence = edge.Confidence
		ev.ObservedAt = edge.ObservedAt
	}
	return ev
}

func impactPathConfidence(edges []ImpactEdgeEvidence) *float64 {
	var min *float64
	for _, edge := range edges {
		if edge.Confidence == nil {
			continue
		}
		if min == nil || *edge.Confidence < *min {
			v := *edge.Confidence
			min = &v
		}
	}
	return min
}

func sortImpactAffected(affected []ImpactAffected) {
	critRank := func(s string) int {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "critical":
			return 4
		case "high":
			return 3
		case "medium":
			return 2
		case "low":
			return 1
		default:
			return 0
		}
	}
	sort.SliceStable(affected, func(i, j int) bool {
		a, b := affected[i], affected[j]
		if a.Distance != b.Distance {
			return a.Distance < b.Distance
		}
		if ra, rb := critRank(a.Criticality), critRank(b.Criticality); ra != rb {
			return ra > rb
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		ca, cb := 0.0, 0.0
		if a.Confidence != nil {
			ca = *a.Confidence
		}
		if b.Confidence != nil {
			cb = *b.Confidence
		}
		if ca != cb {
			return ca > cb
		}
		return a.CIID < b.CIID
	})
}

func (u *Usecase) impactNodeNames(ctx context.Context, cis map[model.ID]*cimodel.CI, sets map[model.ID]*AttributeSet) map[model.ID]string {
	out := map[model.ID]string{}
	if len(cis) == 0 {
		return out
	}
	ids := make([]model.ID, 0, len(cis))
	for id := range cis {
		ids = append(ids, id)
	}
	rows, err := u.repo.ValueRowsForCIs(ctx, ids)
	if err != nil {
		if u.log != nil {
			u.log.Warn("cmdb ci: impact node names unavailable", "error", err)
		}
		return out
	}
	for id, ci := range cis {
		if ci == nil {
			continue
		}
		set := sets[ci.TypeID]
		if set == nil {
			continue
		}
		for _, attrName := range []string{"hostname", "name", "host_name", "business_service_code", "application_service_code", "service_instance_code"} {
			attrID, ok := set.ByName[attrName]
			if !ok {
				continue
			}
			for _, row := range rows[id] {
				if row.AttrID == attrID {
					if label := valueLabel(row); strings.TrimSpace(label) != "" {
						out[id] = label
						break
					}
				}
			}
			if out[id] != "" {
				break
			}
		}
	}
	return out
}

// impactNodeName is the single-CI view used for the start node before the
// affected set is known.
func (u *Usecase) impactNodeName(ctx context.Context, cis []*cimodel.CI, sets map[model.ID]*AttributeSet) map[model.ID]string {
	byID := map[model.ID]*cimodel.CI{}
	for _, ci := range cis {
		if ci != nil {
			byID[ci.ID] = ci
		}
	}
	return u.impactNodeNames(ctx, byID, sets)
}

func (u *Usecase) impactNodeCriticalities(ctx context.Context, cis map[model.ID]*cimodel.CI, sets map[model.ID]*AttributeSet) map[model.ID]string {
	out := map[model.ID]string{}
	if len(cis) == 0 {
		return out
	}
	ids := make([]model.ID, 0, len(cis))
	for id := range cis {
		ids = append(ids, id)
	}
	rows, err := u.repo.ValueRowsForCIs(ctx, ids)
	if err != nil {
		if u.log != nil {
			u.log.Warn("cmdb ci: impact criticalities unavailable", "error", err)
		}
		return out
	}
	for id, ci := range cis {
		if ci == nil {
			continue
		}
		set := sets[ci.TypeID]
		if set == nil {
			continue
		}
		attrID, ok := set.ByName["criticality"]
		if !ok {
			continue
		}
		for _, row := range rows[id] {
			if row.AttrID == attrID {
				out[id] = valueLabel(row)
				break
			}
		}
	}
	return out
}

func (u *Usecase) impactBusinessServices(ctx context.Context, graph ImpactGraphRepo, affected []ImpactAffected, typeSets map[model.ID]*AttributeSet, allow func(model.ID, model.ID) bool) ([]ImpactBusinessService, map[model.ID][]model.ID, error) {
	if len(affected) == 0 {
		return nil, nil, nil
	}
	ids := make([]model.ID, 0, len(affected))
	inAffected := make(map[model.ID]bool, len(affected))
	for _, item := range affected {
		ids = append(ids, item.CIID)
		inAffected[item.CIID] = true
	}
	edges, err := graph.ImpactEdges(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	sourceIDs := map[model.ID]bool{}
	byAffected := map[model.ID]map[model.ID]bool{}
	for _, edge := range edges {
		if !strings.EqualFold(edge.RelationTypeName, "CONTAINS") || (edge.Propagates != nil && *edge.Propagates) {
			continue
		}
		if !inAffected[edge.SecondCIID] {
			continue
		}
		sourceIDs[edge.FirstCIID] = true
		if byAffected[edge.SecondCIID] == nil {
			byAffected[edge.SecondCIID] = map[model.ID]bool{}
		}
		byAffected[edge.SecondCIID][edge.FirstCIID] = true
	}
	if len(sourceIDs) == 0 {
		return nil, nil, nil
	}
	// Only business_service sources count for business roll-up.
	cis, err := u.repo.LoadCIs(ctx, mapKeysIDs(sourceIDs))
	if err != nil {
		return nil, nil, err
	}
	validBusiness := map[model.ID]bool{}
	var out []ImpactBusinessService
	for id, ci := range cis {
		if ci == nil {
			continue
		}
		set := typeSets[ci.TypeID]
		if set == nil {
			set, _ = u.types.ResolveForCI(ctx, fmt.Sprint(ci.TypeID))
			if set != nil {
				typeSets[ci.TypeID] = set
			}
		}
		if set == nil || set.Type.Name != "business_service" {
			continue
		}
		if allow != nil && !allow(id, ci.TypeID) {
			continue
		}
		validBusiness[id] = true
	}
	localNames := u.impactNodeNames(ctx, cis, typeSets)
	for id := range validBusiness {
		out = append(out, ImpactBusinessService{CIID: id, Name: localNames[id]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CIID < out[j].CIID })
	// Restrict the per-affected mapping to real business_service CIs and keep
	// deterministic ordering.
	for affectedID, sources := range byAffected {
		kept := make([]model.ID, 0, len(sources))
		for id := range sources {
			if validBusiness[id] {
				kept = append(kept, id)
			}
		}
		sort.Slice(kept, func(i, j int) bool { return kept[i] < kept[j] })
		if len(kept) == 0 {
			delete(byAffected, affectedID)
		} else {
			byAffected[affectedID] = map[model.ID]bool{}
			for _, id := range kept {
				byAffected[affectedID][id] = true
			}
		}
	}
	outMap := map[model.ID][]model.ID{}
	for affectedID, sources := range byAffected {
		for id := range sources {
			outMap[affectedID] = append(outMap[affectedID], id)
		}
		sort.Slice(outMap[affectedID], func(i, j int) bool { return outMap[affectedID][i] < outMap[affectedID][j] })
	}
	return out, outMap, nil
}

func mapKeysIDs(m map[model.ID]bool) []model.ID {
	out := make([]model.ID, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func groupImpactAffected(groupBy string, affected []ImpactAffected, business []ImpactBusinessService) []ImpactGroup {
	groups := map[string]*ImpactGroup{}
	bsName := map[model.ID]string{}
	for _, bs := range business {
		bsName[bs.CIID] = bs.Name
	}
	add := func(key string, id model.ID) {
		g := groups[key]
		if g == nil {
			g = &ImpactGroup{Key: key}
			groups[key] = g
		}
		g.Count++
		g.CIIDs = append(g.CIIDs, id)
	}
	switch groupBy {
	case "criticality":
		for _, item := range affected {
			key := strings.TrimSpace(item.Criticality)
			if key == "" {
				key = "unknown"
			}
			add(key, item.CIID)
		}
	case "business_service":
		for _, item := range affected {
			if len(item.BusinessServiceCIIDs) == 0 {
				add("unassigned", item.CIID)
				continue
			}
			for _, id := range item.BusinessServiceCIIDs {
				key := bsName[id]
				if key == "" {
					key = fmt.Sprint(id)
				}
				add(key, item.CIID)
			}
		}
	default:
		for _, item := range affected {
			key := item.Model
			if key == "" {
				key = "unknown"
			}
			add(key, item.CIID)
		}
	}
	out := make([]ImpactGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// RequiresImpactAggregation keeps deployment, routing and redundant power
// relationships visible without treating reachability as loss of service.
// The existing vocabulary defaults still apply to other model pairs.
func RequiresImpactAggregation(relation, src, dst string) bool {
	switch relation {
	case "DEPLOYED_TO":
		return src == "application_service" && dst == "deployment_group" ||
			src == "deployment_group" && dst == "k8s_workload" ||
			src == "resource_pool" && dst == "platform" ||
			src == "storage_pool" && (dst == "cluster" || dst == "platform")
	case "RUNS_ON":
		return src == "service_endpoint" && (dst == "lb_cluster" || dst == "api_gateway_cluster")
	case "POWERED_BY":
		return src == "host" && dst == "pdu"
	}
	return false
}
