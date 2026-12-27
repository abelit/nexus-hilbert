package topology

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// The bounds on one assembled graph.
//
// THEY ARE THE CONSOLE'S, NOT THE DATABASE'S. A view that would draw more than
// this is not a picture a person can read, and assembling it costs a query per
// level over an unbounded frontier. cantor had no bound and could be asked for
// a million roots; the port refuses with a message that names the limit.
const (
	MaxRoots       = 200
	MaxNodes       = 2000
	MaxDepth       = 5
	MaxExpandNodes = 200
	MaxKnownIDs    = 500
)

// ErrGraphTooLarge is returned when a view exceeds one of the bounds.
var ErrGraphTooLarge = fmt.Errorf("%w: the topology view is too large to draw", errs.ErrInvalid)

// NodeExpand is how many more neighbors an incremental view can load.
type NodeExpand struct {
	Children int `json:"children,omitempty"`
	Parents  int `json:"parents,omitempty"`
}

// Node is one instance in a graph.
type Node struct {
	ID     model.ID    `json:"id"`
	TypeID model.ID    `json:"type_id"`
	Name   string      `json:"name"`
	Expand *NodeExpand `json:"expand,omitempty"`
}

// Link is one edge, directed from parent to child.
type Link struct {
	From           model.ID `json:"from"`
	To             model.ID `json:"to"`
	RelationTypeID model.ID `json:"relation_type_id,omitempty"`
}

// RelationTypeMeta is the display metadata of one relation type.
type RelationTypeMeta struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Graph is one assembled view.
type Graph struct {
	Nodes         []Node                        `json:"nodes"`
	Links         []Link                        `json:"links"`
	Type2Meta     map[model.ID]string           `json:"type2meta"`
	RelationTypes map[model.ID]RelationTypeMeta `json:"relation_types,omitempty"`
	RootIDs       []model.ID                    `json:"root_ids,omitempty"`
	Truncated     bool                          `json:"truncated,omitempty"`
	Total         int                           `json:"total,omitempty"`
}

// GraphEdge is one relation row as the walk sees it.
type GraphEdge struct {
	From           model.ID
	To             model.ID
	FromTypeID     model.ID
	ToTypeID       model.ID
	RelationTypeID model.ID
}

// GraphQueries answers the instance-side questions a graph needs.
type GraphQueries interface {
	// Roots returns the instances matching the view's expression, capped at
	// `limit`. The caller asks for one more than MaxRoots so an overflow can
	// be reported rather than silently truncated.
	Roots(ctx context.Context, typeID model.ID, expr string, limit int) ([]Node, error)

	// Children returns every edge leaving any of the ids.
	Children(ctx context.Context, ids []model.ID) ([]GraphEdge, error)

	// Parents returns every edge arriving at any of the ids.
	Parents(ctx context.Context, ids []model.ID) ([]GraphEdge, error)

	// Names labels a batch of instances.
	Names(ctx context.Context, ids []model.ID) (map[model.ID]string, error)

	// Icons maps a model to its stored icon value.
	Icons(ctx context.Context, typeIDs []model.ID) (map[model.ID]string, error)

	// RelationTypes resolves the display metadata of the relation types a
	// graph's links reference.
	RelationTypes(ctx context.Context, ids []model.ID) (map[model.ID]RelationTypeMeta, error)

	// NeighborCounts returns per-anchor counts of live neighbors of the
	// allowed models, ignoring excluded ids and self.
	NeighborCounts(ctx context.Context, ids, typeIDs, exclude []model.ID, parents bool) (map[model.ID]int, error)
}

// GraphInput is what a saved view or a preview supplies.
type GraphInput struct {
	CentralNodeType      model.ID
	CentralNodeInstances string
	Path                 map[string][]model.ID
	// Depth limits the walk to levels with |level| <= Depth. Zero walks all.
	Depth int
}

// ExpandInput asks for one hop around a node in an incremental view.
type ExpandInput struct {
	NodeID    model.ID
	Direction string
	KnownIDs  []model.ID
	// Offset skips the first N neighbors (sorted by id) so a truncated
	// expansion can be continued.
	Offset int
}

// BuildGraph assembles a view from the current relations.
func BuildGraph(ctx context.Context, q GraphQueries, in GraphInput) (*Graph, error) {
	if q == nil {
		return nil, errs.ErrNotWiredYet
	}
	if in.CentralNodeType <= 0 {
		return nil, fmt.Errorf("%w: central_node_type", errs.ErrInvalid)
	}
	allLevels, err := levelsOf(in.Path)
	if err != nil {
		return nil, err
	}
	posTypes, negTypes := directionTypes(allLevels)
	levels := make([]graphLevel, 0, len(allLevels))
	for _, level := range allLevels {
		if in.Depth > 0 && abs(level.Level) > in.Depth {
			continue
		}
		levels = append(levels, level)
	}
	roots, err := q.Roots(ctx, in.CentralNodeType, in.CentralNodeInstances, MaxRoots+1)
	if err != nil {
		return nil, err
	}
	if len(roots) > MaxRoots {
		return nil, fmt.Errorf("%w: more than %d root instances", ErrGraphTooLarge, MaxRoots)
	}

	graph := &Graph{Nodes: []Node{}, Links: []Link{}, Type2Meta: map[model.ID]string{}}
	if len(roots) == 0 {
		return graph, nil
	}

	visited := make(map[model.ID]bool, len(roots))
	seenLinks := map[string]bool{}
	seenPairs := map[string]bool{}
	relationTypeIDs := map[model.ID]bool{}
	nodes := make(map[model.ID]Node, len(roots))
	frontier := make([]model.ID, 0, len(roots))
	for _, root := range roots {
		root.TypeID = in.CentralNodeType
		nodes[root.ID] = root
		// NOT VISITED: a root may also be a child of another root when the
		// central model relates to itself. cantor seeded only the node map and
		// deduplicated at the end; marking roots visited drops the edge into
		// them and leaves the roots as isolated dots.
		frontier = append(frontier, root.ID)
	}
	// THE TWO DIRECTIONS EACH START AT THE ROOTS. levelsOf puts positive levels
	// first, so by the time the first negative level runs the frontier holds the
	// deepest downward children; walking up from there would draw grandparents
	// of the children instead of the roots' parents. cantor reset its id list to
	// root_ids before the negative loop for the same reason.
	rootFrontier := append([]model.ID(nil), frontier...)
	lastLevel := 0
	var posFrontier, negFrontier []model.ID
	rootIDs := make([]model.ID, 0, len(roots))
	for _, root := range roots {
		rootIDs = append(rootIDs, root.ID)
	}
	sort.Slice(rootIDs, func(i, j int) bool { return rootIDs[i] < rootIDs[j] })
	graph.RootIDs = rootIDs

	for _, level := range levels {
		if level.Level < 0 && lastLevel > 0 {
			frontier = rootFrontier
		}
		if len(frontier) == 0 {
			break
		}
		allowed := make(map[model.ID]bool, len(level.TypeIDs))
		for _, typeID := range level.TypeIDs {
			allowed[typeID] = true
		}

		var edges []GraphEdge
		if level.Level > 0 {
			edges, err = q.Children(ctx, frontier)
		} else {
			edges, err = q.Parents(ctx, frontier)
		}
		if err != nil {
			return nil, err
		}

		next := make([]model.ID, 0, len(edges))
		for _, edge := range edges {
			if edge.From == edge.To {
				// A self-loop is always a mapping mistake; drawing it as an
				// edge from a node to itself is noise no operator asked for.
				continue
			}
			if level.Level > 0 {
				if !allowed[edge.ToTypeID] {
					continue
				}
				pair := pairKey(edge.From, edge.To)
				if visited[edge.To] && !seenPairs[pair] {
					continue
				}
				key := linkKey(edge.From, edge.To, edge.RelationTypeID)
				if seenLinks[key] {
					continue
				}
				seenLinks[key] = true
				seenPairs[pair] = true
				graph.Links = append(graph.Links, Link{From: edge.From, To: edge.To, RelationTypeID: edge.RelationTypeID})
				if edge.RelationTypeID != 0 {
					relationTypeIDs[edge.RelationTypeID] = true
				}
				if visited[edge.To] {
					continue
				}
				nodes[edge.To] = Node{ID: edge.To, TypeID: edge.ToTypeID}
				visited[edge.To] = true
				next = append(next, edge.To)
			} else {
				if !allowed[edge.FromTypeID] {
					continue
				}
				pair := pairKey(edge.From, edge.To)
				if visited[edge.From] && !seenPairs[pair] {
					continue
				}
				key := linkKey(edge.From, edge.To, edge.RelationTypeID)
				if seenLinks[key] {
					continue
				}
				seenLinks[key] = true
				seenPairs[pair] = true
				graph.Links = append(graph.Links, Link{From: edge.From, To: edge.To, RelationTypeID: edge.RelationTypeID})
				if edge.RelationTypeID != 0 {
					relationTypeIDs[edge.RelationTypeID] = true
				}
				if visited[edge.From] {
					continue
				}
				nodes[edge.From] = Node{ID: edge.From, TypeID: edge.FromTypeID}
				visited[edge.From] = true
				next = append(next, edge.From)
			}
			if len(nodes) > MaxNodes {
				return nil, fmt.Errorf("%w: more than %d instances", ErrGraphTooLarge, MaxNodes)
			}
		}
		frontier = next
		lastLevel = level.Level
		if level.Level > 0 {
			posFrontier = next
		} else {
			negFrontier = next
		}
	}

	ids := make([]model.ID, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	names, err := q.Names(ctx, ids)
	if err != nil {
		return nil, err
	}
	typeIDs := map[model.ID]bool{}
	for _, id := range ids {
		node := nodes[id]
		if name, ok := names[id]; ok && name != "" {
			node.Name = name
		}
		if node.Name == "" {
			node.Name = fmt.Sprintf("#%d", id)
		}
		graph.Nodes = append(graph.Nodes, node)
		typeIDs[node.TypeID] = true
	}
	list := make([]model.ID, 0, len(typeIDs))
	for id := range typeIDs {
		list = append(list, id)
	}
	sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
	icons, err := q.Icons(ctx, list)
	if err != nil {
		return nil, err
	}
	if icons != nil {
		graph.Type2Meta = icons
	}
	if len(relationTypeIDs) > 0 {
		ids := make([]model.ID, 0, len(relationTypeIDs))
		for id := range relationTypeIDs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		metas, err := q.RelationTypes(ctx, ids)
		if err != nil {
			return nil, err
		}
		if len(metas) > 0 {
			graph.RelationTypes = metas
		}
	}
	if in.Depth > 0 {
		index := make(map[model.ID]int, len(graph.Nodes))
		for i, node := range graph.Nodes {
			index[node.ID] = i
		}
		applyExpandCounts := func(frontier, types []model.ID, parents bool) error {
			if len(frontier) == 0 || len(types) == 0 {
				return nil
			}
			counts, err := q.NeighborCounts(ctx, frontier, types, ids, parents)
			if err != nil {
				return err
			}
			for anchor, count := range counts {
				if count <= 0 {
					continue
				}
				i, ok := index[anchor]
				if !ok {
					continue
				}
				if graph.Nodes[i].Expand == nil {
					graph.Nodes[i].Expand = &NodeExpand{}
				}
				if parents {
					graph.Nodes[i].Expand.Parents = count
				} else {
					graph.Nodes[i].Expand.Children = count
				}
			}
			return nil
		}
		if err := applyExpandCounts(posFrontier, posTypes, false); err != nil {
			return nil, err
		}
		if err := applyExpandCounts(negFrontier, negTypes, true); err != nil {
			return nil, err
		}
	}
	return graph, nil
}

// graphLevel is one declared path level.
type graphLevel struct {
	Level   int
	TypeIDs []model.ID
}

// levelsOf parses and orders the path.
//
// THE KEYS ARE STRINGS because they are JSON object keys; the sign is the
// direction and the magnitude is the distance from the roots.
func levelsOf(path map[string][]model.ID) ([]graphLevel, error) {
	out := make([]graphLevel, 0, len(path))
	for key, typeIDs := range path {
		level, err := strconv.Atoi(key)
		if err != nil {
			return nil, fmt.Errorf("%w: path level %q", errs.ErrInvalid, key)
		}
		// ZERO IS CANTOR'S CENTRAL-LEVEL MARKER, not a walk direction. Saved
		// views carry it ({"0":[central], …}); the roots already come from
		// CentralNodeType, so it adds no step and is accepted for compatibility.
		if level == 0 {
			continue
		}
		if level > MaxDepth || level < -MaxDepth {
			return nil, fmt.Errorf("%w: path level %d exceeds %d", ErrGraphTooLarge, level, MaxDepth)
		}
		out = append(out, graphLevel{Level: level, TypeIDs: typeIDs})
	}
	// POSITIVE LEVELS FIRST, THEN NEGATIVE, EACH OUTWARD FROM THE ROOTS.
	// A numeric sort would start at -5 and walk the upward direction before the
	// roots had any downward children to walk back from — the frontier would be
	// the roots for one direction and then empty for the other. cantor's two
	// separate loops did the same thing; this keeps that order explicit.
	sort.Slice(out, func(i, j int) bool {
		left, right := out[i].Level, out[j].Level
		if (left > 0) != (right > 0) {
			return left > 0
		}
		return abs(left) < abs(right)
	})
	return out, nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// linkKey is the undirected identity of an edge per relation type, so A→B and
// B→A of the same type are one link while two relation types between the same
// pair are both kept.
func linkKey(a, b, relationTypeID model.ID) string {
	return fmt.Sprintf("%s:%d", pairKey(a, b), relationTypeID)
}

func pairKey(a, b model.ID) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("%d:%d", a, b)
}

// directionTypes returns the allowed model ids for each walk direction, as a
// union over every declared level. Counts and expansion share this rule so a
// badge and the nodes its click loads always agree.
func directionTypes(levels []graphLevel) (posTypes, negTypes []model.ID) {
	pos := map[model.ID]bool{}
	neg := map[model.ID]bool{}
	for _, level := range levels {
		for _, id := range level.TypeIDs {
			if level.Level > 0 {
				pos[id] = true
			} else {
				neg[id] = true
			}
		}
	}
	for id := range pos {
		posTypes = append(posTypes, id)
	}
	for id := range neg {
		negTypes = append(negTypes, id)
	}
	sort.Slice(posTypes, func(i, j int) bool { return posTypes[i] < posTypes[j] })
	sort.Slice(negTypes, func(i, j int) bool { return negTypes[i] < negTypes[j] })
	return posTypes, negTypes
}

// ExpandGraph returns one hop around a node, filtered by the view's declared
// models for that direction and capped at MaxExpandNodes.
func ExpandGraph(ctx context.Context, q GraphQueries, path map[string][]model.ID, in ExpandInput) (*Graph, error) {
	if q == nil {
		return nil, errs.ErrNotWiredYet
	}
	if in.NodeID <= 0 || (in.Direction != "children" && in.Direction != "parents") || in.Offset < 0 {
		return nil, fmt.Errorf("%w: expand input", errs.ErrInvalid)
	}
	levels, err := levelsOf(path)
	if err != nil {
		return nil, err
	}
	posTypes, negTypes := directionTypes(levels)
	allowedTypes := posTypes
	parents := in.Direction == "parents"
	if parents {
		allowedTypes = negTypes
	}
	graph := &Graph{Nodes: []Node{}, Links: []Link{}, Type2Meta: map[model.ID]string{}}
	if len(allowedTypes) == 0 {
		return graph, nil
	}
	allowed := make(map[model.ID]bool, len(allowedTypes))
	for _, id := range allowedTypes {
		allowed[id] = true
	}
	var edges []GraphEdge
	if parents {
		edges, err = q.Parents(ctx, []model.ID{in.NodeID})
	} else {
		edges, err = q.Children(ctx, []model.ID{in.NodeID})
	}
	if err != nil {
		return nil, err
	}
	neighborTypes := map[model.ID]model.ID{}
	seenLinks := map[string]bool{}
	relationTypeIDs := map[model.ID]bool{}
	var links []Link
	for _, edge := range edges {
		if edge.From == edge.To {
			continue
		}
		var neighbor, neighborType model.ID
		if parents {
			if edge.To != in.NodeID || !allowed[edge.FromTypeID] {
				continue
			}
			neighbor, neighborType = edge.From, edge.FromTypeID
		} else {
			if edge.From != in.NodeID || !allowed[edge.ToTypeID] {
				continue
			}
			neighbor, neighborType = edge.To, edge.ToTypeID
		}
		if neighbor == in.NodeID {
			continue
		}
		key := linkKey(edge.From, edge.To, edge.RelationTypeID)
		if seenLinks[key] {
			continue
		}
		seenLinks[key] = true
		links = append(links, Link{From: edge.From, To: edge.To, RelationTypeID: edge.RelationTypeID})
		if edge.RelationTypeID != 0 {
			relationTypeIDs[edge.RelationTypeID] = true
		}
		neighborTypes[neighbor] = neighborType
	}
	graph.Total = len(neighborTypes)
	ids := make([]model.ID, 0, len(neighborTypes))
	for id := range neighborTypes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if in.Offset >= len(ids) {
		ids = ids[:0]
	} else if in.Offset > 0 {
		ids = ids[in.Offset:]
	}
	graph.Truncated = len(ids) > MaxExpandNodes
	if len(ids) > MaxExpandNodes {
		ids = ids[:MaxExpandNodes]
	}
	kept := make(map[model.ID]bool, len(ids))
	for _, id := range ids {
		kept[id] = true
	}
	for _, link := range links {
		if kept[link.From] || kept[link.To] {
			graph.Links = append(graph.Links, link)
		}
	}
	names, err := q.Names(ctx, ids)
	if err != nil {
		return nil, err
	}
	typeIDs := map[model.ID]bool{}
	for _, id := range ids {
		node := Node{ID: id, TypeID: neighborTypes[id], Name: names[id]}
		if node.Name == "" {
			node.Name = fmt.Sprintf("#%d", id)
		}
		graph.Nodes = append(graph.Nodes, node)
		typeIDs[node.TypeID] = true
	}
	typeList := make([]model.ID, 0, len(typeIDs))
	for id := range typeIDs {
		typeList = append(typeList, id)
	}
	sort.Slice(typeList, func(i, j int) bool { return typeList[i] < typeList[j] })
	icons, err := q.Icons(ctx, typeList)
	if err != nil {
		return nil, err
	}
	if icons != nil {
		graph.Type2Meta = icons
	}
	if len(relationTypeIDs) > 0 {
		rtList := make([]model.ID, 0, len(relationTypeIDs))
		for id := range relationTypeIDs {
			rtList = append(rtList, id)
		}
		sort.Slice(rtList, func(i, j int) bool { return rtList[i] < rtList[j] })
		metas, err := q.RelationTypes(ctx, rtList)
		if err != nil {
			return nil, err
		}
		if len(metas) > 0 {
			graph.RelationTypes = metas
		}
	}
	if len(ids) > 0 {
		known := in.KnownIDs
		if len(known) > MaxKnownIDs {
			known = known[:MaxKnownIDs]
		}
		excluded := map[model.ID]bool{in.NodeID: true}
		for _, id := range known {
			excluded[id] = true
		}
		for _, id := range ids {
			excluded[id] = true
		}
		exclude := make([]model.ID, 0, len(excluded))
		for id := range excluded {
			exclude = append(exclude, id)
		}
		sort.Slice(exclude, func(i, j int) bool { return exclude[i] < exclude[j] })
		index := make(map[model.ID]int, len(graph.Nodes))
		for i, node := range graph.Nodes {
			index[node.ID] = i
		}
		applyCounts := func(types []model.ID, parents bool) error {
			if len(types) == 0 {
				return nil
			}
			counts, err := q.NeighborCounts(ctx, ids, types, exclude, parents)
			if err != nil {
				return err
			}
			for anchor, count := range counts {
				if count <= 0 {
					continue
				}
				i, ok := index[anchor]
				if !ok {
					continue
				}
				if graph.Nodes[i].Expand == nil {
					graph.Nodes[i].Expand = &NodeExpand{}
				}
				if parents {
					graph.Nodes[i].Expand.Parents = count
				} else {
					graph.Nodes[i].Expand.Children = count
				}
			}
			return nil
		}
		if err := applyCounts(posTypes, false); err != nil {
			return nil, err
		}
		if err := applyCounts(negTypes, true); err != nil {
			return nil, err
		}
	}
	return graph, nil
}
