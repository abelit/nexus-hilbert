package cases

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

type fakePropagationTopology struct {
	nodes     []PropagationNode
	relations []PropagationRelation
	types     []PropagationRelationType
	err       error
}

func (f *fakePropagationTopology) ListPropagationNodes(context.Context, int) ([]PropagationNode, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.nodes, nil
}

func (f *fakePropagationTopology) ListPropagationRelations(context.Context, int) ([]PropagationRelation, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.relations, nil
}

func (f *fakePropagationTopology) ListPropagationRelationTypes(context.Context) ([]PropagationRelationType, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.types, nil
}

type fakeNodeCIResolver struct {
	mapping map[uint64]uint64
	err     error
	calls   int
}

func (f *fakeNodeCIResolver) ResolveTopologyNodeCIs(_ context.Context, ids []uint64) (map[uint64]uint64, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := map[uint64]uint64{}
	for _, id := range ids {
		if ci, ok := f.mapping[id]; ok {
			out[id] = ci
		}
	}
	return out, nil
}

func propagationFixture() (*fakePropagationTopology, *fakeNodeCIResolver) {
	top := &fakePropagationTopology{
		nodes: []PropagationNode{
			{ID: 1, Type: "service", Name: "order-api"},
			{ID: 2, Type: "device", Name: "db-host"},
			{ID: 3, Type: "cluster", Name: "mysql-cluster"},
			{ID: 4, Type: "service", Name: "observed-only"},
			{ID: 5, Type: "service", Name: "far-service"},
		},
		relations: []PropagationRelation{
			{ID: 11, SrcID: 1, DstID: 2, Type: "depends_on"},
			{ID: 12, SrcID: 2, DstID: 3, Type: "routes_to"},
			{ID: 13, SrcID: 2, DstID: 4, Type: "connected_to"},
			{ID: 14, SrcID: 3, DstID: 5, Type: "depends_on"},
			{ID: 15, SrcID: 3, DstID: 2, Type: "routes_to"},
		},
		types: []PropagationRelationType{
			{Name: "depends_on", Direction: "dst_to_src", PropagatesFailure: true},
			{Name: "routes_to", Direction: "src_to_dst", PropagatesFailure: true},
			{Name: "connected_to", Direction: "bidirectional", PropagatesFailure: false},
		},
	}
	resolver := &fakeNodeCIResolver{mapping: map[uint64]uint64{1: 101, 2: 202, 3: 303, 4: 404, 5: 505}}
	return top, resolver
}

func matchedResource(ci uint64) model.ResourceMatch {
	return model.ResourceMatch{
		Role: model.ResourceRoleTarget, Revision: "v1", Status: model.ResourceMatchMatched,
		EntityType: "device", CIID: &ci, PolicyVersion: "m2-resource-v1", EvidenceJSON: "{}",
	}
}

func TestPropagationSnapshotFollowsDirectedPropagationAndCapsAtTwoHops(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	topology, resolver := propagationFixture()
	uc := NewUsecase(nil)
	uc.SetPropagationProvider(topology, resolver)

	snapshot, err := uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusMatched, snapshot.Status)
	require.Empty(t, snapshot.Issues)
	require.Len(t, snapshot.Edges, 3, "two one-hop neighbors plus one two-hop neighbor")
	require.Equal(t, 1, resolver.calls)

	byTarget := map[uint64]FrozenPropagationEdge{}
	for _, edge := range snapshot.Edges {
		require.NotNil(t, edge.ToCIID)
		byTarget[*edge.ToCIID] = edge
	}
	// db-host depends_on mysql-cluster? Relation is order-api depends_on db-host
	// (dst_to_src): a failure on db-host propagates downstream to order-api.
	require.Equal(t, "downstream", byTarget[101].Direction)
	require.Equal(t, uint64(2), byTarget[101].FromNodeID)
	require.Equal(t, uint64(1), byTarget[101].ToNodeID)
	require.Equal(t, "depends_on", byTarget[101].RelationType)
	require.Equal(t, 1, byTarget[101].Hop)
	// routes_to is src_to_dst: db-host -> mysql-cluster is downstream.
	require.Equal(t, "downstream", byTarget[303].Direction)
	require.Equal(t, 1, byTarget[303].Hop)
	// mysql-cluster depends_on far-service? Src=mysql-cluster Dst=far-service:
	// failure on far-service (dst) reaches mysql-cluster (src), so walking from
	// mysql-cluster to far-service is upstream.
	require.Equal(t, "upstream", byTarget[505].Direction)
	require.Equal(t, 2, byTarget[505].Hop)
	// connected_to does not propagate failure and must be excluded.
	for _, edge := range snapshot.Edges {
		require.NotEqual(t, uint64(404), *edge.ToCIID)
		require.NotEqual(t, "connected_to", edge.RelationType)
	}
}

func TestPropagationSnapshotMarksConflictTruncationAndReferenceOnly(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	topology, resolver := propagationFixture()
	// Two topology nodes claim the same CI: this mapping is ambiguous.
	resolver.mapping[3] = 202
	uc := NewUsecase(nil)
	uc.SetPropagationProvider(topology, resolver)
	snapshot, err := uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusPartial, snapshot.Status)
	require.Contains(t, snapshot.Issues, "ambiguous_ci_mapping")

	// A relation updated after the reporting window can only be reference data.
	topology, resolver = propagationFixture()
	updated := now.Add(time.Hour)
	topology.relations[0].UpdatedAt = updated
	uc.SetPropagationProvider(topology, resolver)
	snapshot, err = uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusReferenceOnly, snapshot.Status)
	require.Contains(t, snapshot.Issues, "relation_snapshot_after_window")
	found := false
	for _, edge := range snapshot.Edges {
		if edge.RelationID == 11 {
			require.Equal(t, "snapshot_only", edge.EvidenceStatus)
			found = true
		}
	}
	require.True(t, found)

	topology, resolver = propagationFixture()
	topology.err = errors.New("topology unavailable")
	uc.SetPropagationProvider(topology, resolver)
	snapshot, err = uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err, "propagation failure must never fail report generation")
	require.Equal(t, PropagationStatusUnavailable, snapshot.Status)
	require.Empty(t, snapshot.Edges)
}

func TestBuildFrozenContextIncludesPropagationEdges(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	topology, resolver := propagationFixture()
	uc := NewUsecase(nil)
	uc.SetPropagationProvider(topology, resolver)
	resources := []model.ResourceMatch{matchedResource(202)}
	snapshot, err := uc.propagationSnapshot(context.Background(), resources, now.Add(-time.Minute), now)
	require.NoError(t, err)
	c := &model.Case{ID: 9, Scope: "active:default", Anchor: "device:2", FaultFamily: "disk", Status: model.CaseStatusOpen}
	raw := buildFrozenContext(c, nil, resources, snapshot, now)
	require.Contains(t, raw, `"propagation_edges_status":"matched"`)
	require.Contains(t, raw, `"relation_type":"depends_on"`)
	require.Contains(t, raw, `"to_node_id":3`)
}

type fakeCMDBPropagation struct {
	result CMDBPropagationResult
	err    error
	calls  int
	starts []uint64
	asOf   time.Time
}

func (f *fakeCMDBPropagation) CMDBPropagation(_ context.Context, startCIIDs []uint64, asOf time.Time, _, _, _ int) (CMDBPropagationResult, error) {
	f.calls++
	f.starts = append([]uint64(nil), startCIIDs...)
	f.asOf = asOf
	return f.result, f.err
}

func TestPropagationSnapshotMergesCMDBRelationGraphEdges(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	topology, resolver := propagationFixture()
	observed := now.Add(-time.Minute)
	cmdb := &fakeCMDBPropagation{result: CMDBPropagationResult{
		Edges: []PropagationCMDBEdge{{
			RelationID: 77, RelationType: "DEPENDS_ON", RelationDirection: "dst_to_src",
			FromCIID: 202, ToCIID: 303, FromName: "db-host", ToName: "order-api",
			Direction: "downstream", Propagates: true, EvidenceSource: "cmdb", ObservedAt: &observed,
		}},
	}}
	uc := NewUsecase(nil)
	uc.SetPropagationProvider(topology, resolver)
	uc.SetCMDBPropagationProvider(cmdb)

	snapshot, err := uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusMatched, snapshot.Status)
	require.Equal(t, 1, cmdb.calls)
	require.Equal(t, []uint64{202}, cmdb.starts)
	require.True(t, cmdb.asOf.Equal(now))
	var cmdbEdge *FrozenPropagationEdge
	for i := range snapshot.Edges {
		if snapshot.Edges[i].Source == "cmdb_relation_graph" {
			cmdbEdge = &snapshot.Edges[i]
		}
	}
	require.NotNil(t, cmdbEdge)
	require.Equal(t, "downstream", cmdbEdge.Direction)
	require.NotNil(t, cmdbEdge.FromCIID)
	require.NotNil(t, cmdbEdge.ToCIID)
	require.Equal(t, uint64(202), *cmdbEdge.FromCIID)
	require.Equal(t, uint64(303), *cmdbEdge.ToCIID)
	require.Equal(t, "observed_in_window", cmdbEdge.EvidenceStatus)
	require.Equal(t, "DEPENDS_ON", cmdbEdge.RelationType)
}

func TestPropagationSnapshotMarksCMDBFilteringTruncationAndReferenceOnly(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	uc := NewUsecase(nil)
	cmdb := &fakeCMDBPropagation{result: CMDBPropagationResult{
		Edges: []PropagationCMDBEdge{{
			RelationID: 77, RelationType: "DEPENDS_ON", RelationDirection: "dst_to_src",
			FromCIID: 202, ToCIID: 303, Direction: "downstream", Propagates: true,
		}},
		Filtered: true, Truncated: true,
	}}
	uc.SetCMDBPropagationProvider(cmdb)
	snapshot, err := uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusTruncated, snapshot.Status)
	require.Contains(t, snapshot.Issues, "cmdb_acl_filtered")
	require.Contains(t, snapshot.Issues, "cmdb_edges_truncated")
	require.Contains(t, snapshot.Issues, "relation_snapshot_after_window")
	require.Len(t, snapshot.Edges, 1)
	require.Equal(t, "snapshot_only", snapshot.Edges[0].EvidenceStatus)

	// Without truncation, filtering alone is partial; with only a stale edge,
	// reference-only is reported when ACL filtering/ambiguous state is absent.
	cmdb.result.Truncated = false
	cmdb.result.Filtered = false
	snapshot, err = uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusReferenceOnly, snapshot.Status)
}

func TestPropagationSnapshotCombinesCMDBWhenManagerUnavailable(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	topology, resolver := propagationFixture()
	topology.err = errors.New("topology down")
	observed := now.Add(-time.Minute)
	cmdb := &fakeCMDBPropagation{result: CMDBPropagationResult{
		Edges: []PropagationCMDBEdge{{
			RelationID: 77, RelationType: "DEPENDS_ON", RelationDirection: "dst_to_src",
			FromCIID: 202, ToCIID: 303, Direction: "downstream", Propagates: true, ObservedAt: &observed,
		}},
	}}
	uc := NewUsecase(nil)
	uc.SetPropagationProvider(topology, resolver)
	uc.SetCMDBPropagationProvider(cmdb)
	snapshot, err := uc.propagationSnapshot(context.Background(), []model.ResourceMatch{matchedResource(202)}, now.Add(-time.Minute), now)
	require.NoError(t, err)
	require.Equal(t, PropagationStatusPartial, snapshot.Status)
	require.Contains(t, snapshot.Issues, "manager_topology_unavailable")
	require.Len(t, snapshot.Edges, 1)
	require.Equal(t, "cmdb_relation_graph", snapshot.Edges[0].Source)
}
