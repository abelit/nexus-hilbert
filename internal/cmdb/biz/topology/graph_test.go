package topology

import (
	"context"
	"errors"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// The graph walk: roots, the declared levels, deduplication and the bounds.
//
// A GRAPH IS A SET OF NODES AND A SET OF EDGES, not a tree. The same instance
// reachable two ways appears once; the same edge seen from both ends appears
// once; a self-loop appears never. cantor's walk kept a `visited` set and a
// `seen_links` set for exactly this, and the port keeps both.

type stubGraph struct {
	roots     []Node
	children  map[model.ID][]GraphEdge
	parents   map[model.ID][]GraphEdge
	names     map[model.ID]string
	icons     map[model.ID]string
	relations map[model.ID]RelationTypeMeta

	rootLimit int
}

func (s *stubGraph) Roots(_ context.Context, _ model.ID, _ string, limit int) ([]Node, error) {
	s.rootLimit = limit
	return s.roots, nil
}

func (s *stubGraph) Children(_ context.Context, ids []model.ID) ([]GraphEdge, error) {
	out := []GraphEdge{}
	for _, id := range ids {
		out = append(out, s.children[id]...)
	}
	return out, nil
}

func (s *stubGraph) Parents(_ context.Context, ids []model.ID) ([]GraphEdge, error) {
	out := []GraphEdge{}
	for _, id := range ids {
		out = append(out, s.parents[id]...)
	}
	return out, nil
}

func (s *stubGraph) Names(_ context.Context, ids []model.ID) (map[model.ID]string, error) {
	out := map[model.ID]string{}
	for _, id := range ids {
		if name, ok := s.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func (s *stubGraph) Icons(_ context.Context, typeIDs []model.ID) (map[model.ID]string, error) {
	out := map[model.ID]string{}
	for _, id := range typeIDs {
		if icon, ok := s.icons[id]; ok {
			out[id] = icon
		}
	}
	return out, nil
}

func (s *stubGraph) RelationTypes(_ context.Context, ids []model.ID) (map[model.ID]RelationTypeMeta, error) {
	out := map[model.ID]RelationTypeMeta{}
	for _, id := range ids {
		if meta, ok := s.relations[id]; ok {
			out[id] = meta
		}
	}
	return out, nil
}

func (s *stubGraph) NeighborCounts(_ context.Context, ids, typeIDs, exclude []model.ID, parents bool) (map[model.ID]int, error) {
	allowed := map[model.ID]bool{}
	for _, id := range typeIDs {
		allowed[id] = true
	}
	excluded := map[model.ID]bool{}
	for _, id := range exclude {
		excluded[id] = true
	}
	out := map[model.ID]int{}
	for _, anchor := range ids {
		seen := map[model.ID]bool{}
		var edges []GraphEdge
		if parents {
			edges = s.parents[anchor]
		} else {
			edges = s.children[anchor]
		}
		for _, edge := range edges {
			if edge.From == edge.To {
				continue
			}
			neighbor, typeID := edge.To, edge.ToTypeID
			if parents {
				neighbor, typeID = edge.From, edge.FromTypeID
			}
			if !allowed[typeID] || excluded[neighbor] || neighbor == anchor {
				continue
			}
			seen[neighbor] = true
		}
		if len(seen) > 0 {
			out[anchor] = len(seen)
		}
	}
	return out, nil
}

func graphFixture() *stubGraph {
	return &stubGraph{
		roots: []Node{
			{ID: 100, TypeID: 1, Name: "web-01"},
			{ID: 101, TypeID: 1, Name: "web-02"},
		},
		children: map[model.ID][]GraphEdge{
			100: {
				{From: 100, To: 200, FromTypeID: 1, ToTypeID: 2},
				{From: 100, To: 100, FromTypeID: 1, ToTypeID: 1}, // self-loop
				{From: 100, To: 300, FromTypeID: 1, ToTypeID: 3}, // undeclared level type
			},
			101: {
				{From: 101, To: 200, FromTypeID: 1, ToTypeID: 2},
			},
		},
		parents: map[model.ID][]GraphEdge{
			// A parent of a root is what the -1 level draws.
			100: {
				{From: 400, To: 100, FromTypeID: 4, ToTypeID: 1},
			},
			// A parent of a downward child is NOT part of an upward level:
			// cantor restarted the upward walk at the roots, not at the last
			// downward frontier.
			200: {
				{From: 500, To: 200, FromTypeID: 4, ToTypeID: 4},
			},
		},
		names: map[model.ID]string{200: "sw-01", 400: "dc-01", 500: "dc-02"},
		icons: map[model.ID]string{1: "icon-host", 2: "icon-switch", 4: "icon-dc"},
	}
}

func TestBuildGraphWalksBothDirectionsAndDeduplicates(t *testing.T) {
	q := graphFixture()
	got, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType:      1,
		CentralNodeInstances: "web",
		Path: map[string][]model.ID{
			"1":  {2},
			"-1": {4},
		},
	})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if q.rootLimit != MaxRoots+1 {
		t.Fatalf("root limit = %d, want %d to detect an overflow", q.rootLimit, MaxRoots+1)
	}
	if len(got.Nodes) != 4 {
		t.Fatalf("nodes = %+v, want 4", got.Nodes)
	}
	byID := map[model.ID]Node{}
	for _, node := range got.Nodes {
		byID[node.ID] = node
	}
	if byID[200].Name != "sw-01" || byID[400].Name != "dc-01" {
		t.Fatalf("names were not filled: %+v", byID)
	}
	if _, ok := byID[500]; ok {
		t.Fatalf("parent of the downward child was drawn: %+v", byID[500])
	}
	if byID[100].Name != "web-01" || byID[101].Name != "web-02" {
		t.Fatalf("root names were lost: %+v", byID)
	}
	if len(got.Links) != 2 {
		t.Fatalf("links = %+v, want the downward and upward edge once each", got.Links)
	}
	if got.Links[0].From != 100 || got.Links[0].To != 200 {
		t.Fatalf("first link = %+v, want 100→200", got.Links[0])
	}
	if got.Links[1].From != 400 || got.Links[1].To != 100 {
		t.Fatalf("second link = %+v, want 400→100, the root's parent", got.Links[1])
	}
	if got.Type2Meta[1] != "icon-host" || got.Type2Meta[2] != "icon-switch" || got.Type2Meta[4] != "icon-dc" {
		t.Fatalf("type2meta = %+v", got.Type2Meta)
	}
}

// Cantor wrote the central model at path level "0". The graph does not walk
// it — CentralNodeType already seeds the roots — but existing views must still
// load rather than fail validation when the console upgrades.
func TestBuildGraphAcceptsTheCentralLevelZero(t *testing.T) {
	q := graphFixture()
	got, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType:      1,
		CentralNodeInstances: "web",
		Path: map[string][]model.ID{
			"0":  {1},
			"1":  {2},
			"-1": {4},
		},
	})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Nodes) != 4 || len(got.Links) != 2 {
		t.Fatalf("graph = %+v, want the same 4 nodes and 2 links as without level 0", got)
	}
}

func TestBuildGraphRefusesTooManyRoots(t *testing.T) {
	q := graphFixture()
	q.roots = make([]Node, MaxRoots+1)
	_, err := BuildGraph(context.Background(), q, GraphInput{CentralNodeType: 1})
	if !errors.Is(err, ErrGraphTooLarge) {
		t.Fatalf("err = %v, want ErrGraphTooLarge", err)
	}
}

func TestBuildGraphRefusesATooDeepPath(t *testing.T) {
	q := graphFixture()
	_, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType: 1,
		Path:            map[string][]model.ID{"6": {2}},
	})
	if !errors.Is(err, ErrGraphTooLarge) {
		t.Fatalf("err = %v, want ErrGraphTooLarge", err)
	}
}

func TestBuildGraphRefusesTooManyNodes(t *testing.T) {
	q := graphFixture()
	edges := make([]GraphEdge, 0, MaxNodes+1)
	for i := 0; i <= MaxNodes; i++ {
		edges = append(edges, GraphEdge{
			From: 100, To: model.ID(1000 + i), FromTypeID: 1, ToTypeID: 2,
		})
	}
	q.children = map[model.ID][]GraphEdge{100: edges}
	q.roots = []Node{{ID: 100, TypeID: 1, Name: "web-01"}}
	_, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType: 1,
		Path:            map[string][]model.ID{"1": {2}},
	})
	if !errors.Is(err, ErrGraphTooLarge) {
		t.Fatalf("err = %v, want ErrGraphTooLarge", err)
	}
}

// A SELF-REFERENCING CENTRAL MODEL CAN REACH A ROOT AS A CHILD. Roots are
// seeded as nodes, but not as visited: marking them visited would drop every
// edge into them and render the root set as isolated dots.
func TestBuildGraphKeepsEdgesIntoRoots(t *testing.T) {
	q := &stubGraph{
		roots: []Node{
			{ID: 100, TypeID: 1, Name: "web-01"},
			{ID: 101, TypeID: 1, Name: "web-02"},
		},
		children: map[model.ID][]GraphEdge{
			100: {{From: 100, To: 101, FromTypeID: 1, ToTypeID: 1}},
		},
		parents: map[model.ID][]GraphEdge{},
		names:   map[model.ID]string{100: "web-01", 101: "web-02"},
	}
	got, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType: 1,
		Path:            map[string][]model.ID{"1": {1}},
	})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Links) != 1 || got.Links[0].From != 100 || got.Links[0].To != 101 {
		t.Fatalf("links = %+v, want 100→101", got.Links)
	}
	if len(got.Nodes) != 2 {
		t.Fatalf("nodes = %+v, want the two roots once each", got.Nodes)
	}
}

func TestBuildGraphKeepsRelationTypesAndParallelEdges(t *testing.T) {
	q := &stubGraph{
		roots: []Node{{ID: 100, TypeID: 1, Name: "web-01"}},
		children: map[model.ID][]GraphEdge{
			100: {
				{From: 100, To: 200, FromTypeID: 1, ToTypeID: 2, RelationTypeID: 10},
				{From: 100, To: 200, FromTypeID: 1, ToTypeID: 2, RelationTypeID: 11},
				{From: 100, To: 200, FromTypeID: 1, ToTypeID: 2, RelationTypeID: 10}, // duplicate type
			},
		},
		parents: map[model.ID][]GraphEdge{},
		names:   map[model.ID]string{200: "sw-01"},
		relations: map[model.ID]RelationTypeMeta{
			10: {Name: "depends_on", Color: "#f87171"},
			11: {Name: "member_of", Color: "#a78bfa"},
		},
	}
	got, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType: 1,
		Path:            map[string][]model.ID{"1": {2}},
	})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Links) != 2 {
		t.Fatalf("links = %+v, want one per relation type between 100→200", got.Links)
	}
	types := []model.ID{got.Links[0].RelationTypeID, got.Links[1].RelationTypeID}
	if !((types[0] == 10 && types[1] == 11) || (types[0] == 11 && types[1] == 10)) {
		t.Fatalf("relation type ids = %v, want 10 and 11", types)
	}
	if got.RelationTypes[10].Name != "depends_on" || got.RelationTypes[11].Color != "#a78bfa" {
		t.Fatalf("relation types = %+v", got.RelationTypes)
	}
}

func TestBuildGraphDepthOneStopsAtFirstLevelAndCountsExpansion(t *testing.T) {
	q := &stubGraph{
		roots: []Node{{ID: 100, TypeID: 1, Name: "web-01"}},
		children: map[model.ID][]GraphEdge{
			100: {{From: 100, To: 200, FromTypeID: 1, ToTypeID: 2, RelationTypeID: 10}},
			200: {{From: 200, To: 201, FromTypeID: 2, ToTypeID: 3, RelationTypeID: 10}},
		},
		parents:   map[model.ID][]GraphEdge{},
		names:     map[model.ID]string{200: "sw-01", 201: "leaf-01"},
		relations: map[model.ID]RelationTypeMeta{10: {Name: "depends_on", Color: "#f87171"}},
	}
	got, err := BuildGraph(context.Background(), q, GraphInput{
		CentralNodeType: 1,
		Path:            map[string][]model.ID{"1": {2}, "2": {3}},
		Depth:           1,
	})
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if len(got.Nodes) != 2 {
		t.Fatalf("nodes = %+v, want root and first level only", got.Nodes)
	}
	if len(got.RootIDs) != 1 || got.RootIDs[0] != 100 {
		t.Fatalf("root ids = %v, want [100]", got.RootIDs)
	}
	byID := map[model.ID]Node{}
	for _, node := range got.Nodes {
		byID[node.ID] = node
	}
	if byID[100].Expand != nil {
		t.Fatalf("root expand = %+v, want nil (its first level is already loaded)", byID[100].Expand)
	}
	if byID[200].Expand == nil || byID[200].Expand.Children != 1 {
		t.Fatalf("frontier expand = %+v, want 1 child", byID[200].Expand)
	}
	if byID[200].Expand.Parents != 0 {
		t.Fatalf("frontier parents = %d, want 0 (no negative level declared)", byID[200].Expand.Parents)
	}
}

func TestExpandFiltersByAllowedModelsAndBuildsExpandCounts(t *testing.T) {
	q := &stubGraph{
		roots: []Node{},
		children: map[model.ID][]GraphEdge{
			200: {
				{From: 200, To: 201, FromTypeID: 2, ToTypeID: 3, RelationTypeID: 10}, // undeclared type
				{From: 200, To: 202, FromTypeID: 2, ToTypeID: 2, RelationTypeID: 10},
				{From: 200, To: 203, FromTypeID: 2, ToTypeID: 2, RelationTypeID: 11},
				{From: 200, To: 200, FromTypeID: 2, ToTypeID: 2, RelationTypeID: 10}, // self loop
			},
			202: {{From: 202, To: 300, FromTypeID: 2, ToTypeID: 2, RelationTypeID: 10}},
			203: {{From: 203, To: 301, FromTypeID: 2, ToTypeID: 2, RelationTypeID: 10}},
		},
		parents: map[model.ID][]GraphEdge{},
		names:   map[model.ID]string{202: "sw-a", 203: "sw-b", 300: "leaf-a", 301: "leaf-b"},
		relations: map[model.ID]RelationTypeMeta{
			10: {Name: "depends_on", Color: "#f87171"},
			11: {Name: "member_of", Color: "#a78bfa"},
		},
	}
	path := map[string][]model.ID{"1": {2}, "2": {2}, "-1": {4}}
	got, err := ExpandGraph(context.Background(), q, path, ExpandInput{NodeID: 200, Direction: "children", KnownIDs: []model.ID{300}})
	if err != nil {
		t.Fatalf("ExpandGraph: %v", err)
	}
	if got.Total != 2 || got.Truncated {
		t.Fatalf("total=%d truncated=%v, want 2/false", got.Total, got.Truncated)
	}
	if len(got.Nodes) != 2 || len(got.Links) != 2 {
		t.Fatalf("nodes=%+v links=%+v", got.Nodes, got.Links)
	}
	if len(got.RelationTypes) != 2 {
		t.Fatalf("relation types = %+v, want both", got.RelationTypes)
	}
	byID := map[model.ID]Node{}
	for _, node := range got.Nodes {
		byID[node.ID] = node
	}
	if byID[201].ID != 0 {
		t.Fatalf("undeclared model type leaked into expansion: %+v", got.Nodes)
	}
	if byID[202].Expand != nil && byID[202].Expand.Children != 0 {
		t.Fatalf("known child was not excluded from counts: %+v", byID[202].Expand)
	}
	if byID[203].Expand == nil || byID[203].Expand.Children != 1 {
		t.Fatalf("unknown child should be counted: %+v", byID[203].Expand)
	}
}

func TestExpandTruncatesAtTheNodeCap(t *testing.T) {
	q := &stubGraph{
		children: map[model.ID][]GraphEdge{},
		parents:  map[model.ID][]GraphEdge{},
		names:    map[model.ID]string{},
	}
	edges := make([]GraphEdge, 0, MaxExpandNodes+1)
	for i := 0; i <= MaxExpandNodes; i++ {
		edges = append(edges, GraphEdge{From: 200, To: model.ID(1000 + i), FromTypeID: 2, ToTypeID: 2})
	}
	q.children[200] = edges
	got, err := ExpandGraph(context.Background(), q, map[string][]model.ID{"1": {2}}, ExpandInput{NodeID: 200, Direction: "children"})
	if err != nil {
		t.Fatalf("ExpandGraph: %v", err)
	}
	if !got.Truncated || got.Total != MaxExpandNodes+1 || len(got.Nodes) != MaxExpandNodes {
		t.Fatalf("truncated=%v total=%d nodes=%d, want true/%d/%d", got.Truncated, got.Total, len(got.Nodes), MaxExpandNodes+1, MaxExpandNodes)
	}
	rest, err := ExpandGraph(context.Background(), q, map[string][]model.ID{"1": {2}}, ExpandInput{
		NodeID: 200, Direction: "children", Offset: MaxExpandNodes,
	})
	if err != nil {
		t.Fatalf("ExpandGraph offset: %v", err)
	}
	if rest.Truncated || len(rest.Nodes) != 1 || rest.Nodes[0].ID != model.ID(1000+MaxExpandNodes) {
		t.Fatalf("offset page = %+v, want the single remaining neighbor", rest.Nodes)
	}
}

func TestExpandWithoutDeclaredDirectionReturnsEmpty(t *testing.T) {
	q := &stubGraph{children: map[model.ID][]GraphEdge{200: {{From: 200, To: 201, FromTypeID: 2, ToTypeID: 4}}}}
	got, err := ExpandGraph(context.Background(), q, map[string][]model.ID{"1": {2}}, ExpandInput{NodeID: 200, Direction: "parents"})
	if err != nil {
		t.Fatalf("ExpandGraph: %v", err)
	}
	if len(got.Nodes) != 0 || len(got.Links) != 0 {
		t.Fatalf("graph = %+v, want empty", got)
	}
}

func TestExpandTruncatesKnownIDsInsteadOfRejecting(t *testing.T) {
	q := &stubGraph{
		children: map[model.ID][]GraphEdge{
			200: {{From: 200, To: 201, FromTypeID: 2, ToTypeID: 2}},
			201: {{From: 201, To: 300, FromTypeID: 2, ToTypeID: 2}},
		},
		parents: map[model.ID][]GraphEdge{},
		names:   map[model.ID]string{201: "sw-01", 300: "leaf"},
	}
	known := make([]model.ID, 0, MaxKnownIDs+10)
	for i := 0; i < MaxKnownIDs; i++ {
		known = append(known, model.ID(9000+i))
	}
	known = append(known, 300)
	got, err := ExpandGraph(context.Background(), q, map[string][]model.ID{"1": {2}}, ExpandInput{
		NodeID: 200, Direction: "children", KnownIDs: known,
	})
	if err != nil {
		t.Fatalf("ExpandGraph: %v", err)
	}
	if len(got.Nodes) != 1 {
		t.Fatalf("nodes = %+v", got.Nodes)
	}
	// 300 fell outside the first 500 known ids, so it was not excluded from counts.
	if got.Nodes[0].Expand == nil || got.Nodes[0].Expand.Children != 1 {
		t.Fatalf("expand counts = %+v, want 1", got.Nodes[0].Expand)
	}
}
