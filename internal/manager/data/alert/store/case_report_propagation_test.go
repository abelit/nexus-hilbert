package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

type reportPropagationTopology struct{}

func (reportPropagationTopology) ListPropagationNodes(context.Context, int) ([]cases.PropagationNode, error) {
	return []cases.PropagationNode{
		{ID: 1, Type: "device", Name: "host-a"},
		{ID: 2, Type: "service", Name: "order-api"},
	}, nil
}

func (reportPropagationTopology) ListPropagationRelations(context.Context, int) ([]cases.PropagationRelation, error) {
	return []cases.PropagationRelation{{ID: 7, SrcID: 2, DstID: 1, Type: "deployed_on"}}, nil
}

func (reportPropagationTopology) ListPropagationRelationTypes(context.Context) ([]cases.PropagationRelationType, error) {
	return []cases.PropagationRelationType{
		{Name: "deployed_on", Direction: "dst_to_src", SemanticsTag: "runtime_dep", PropagatesFailure: true},
	}, nil
}

type reportNodeCIResolver struct{}

func (reportNodeCIResolver) ResolveTopologyNodeCIs(context.Context, []uint64) (map[uint64]uint64, error) {
	return map[uint64]uint64{1: 42, 2: 43}, nil
}

func TestBaselineReportFreezesManagedTopologyPropagation(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	caseRepo := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:7", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		MemberCount: 1, StartedAt: now.Add(-time.Minute), FirstMemberAt: now.Add(-time.Minute),
		LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "prop-ep", SignalKey: "prop-sig", RuleName: "DiskHigh",
		Severity: "critical", State: model.EpisodeStateFiring, StartSec: now.Add(-time.Minute).Unix(),
		ObservedCount: 1, CaseID: &c.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	ci := uint64(42)
	require.NoError(t, NewIngestRepo(repo.db).UpsertResourceMatches(ctx, []model.ResourceMatch{{
		Scope: "active:default", EpisodeID: ep.ID, Role: model.ResourceRoleTarget, Revision: "v1",
		Status: model.ResourceMatchMatched, EntityType: "device", CIID: &ci, EvidenceJSON: "{}",
	}}))
	uc := cases.NewUsecase(caseRepo)
	uc.SetClock(func() time.Time { return now })
	uc.SetPropagationProvider(reportPropagationTopology{}, reportNodeCIResolver{})
	rep, err := uc.GenerateBaselineReportWithActor(ctx, c.ID, cases.ReportActor{UserID: 9, Role: "user", TenantID: "default"})
	require.NoError(t, err)
	var frozen cases.FrozenCaseContext
	require.NoError(t, json.Unmarshal([]byte(rep.FrozenContextJSON), &frozen))
	require.Equal(t, cases.PropagationStatusMatched, frozen.PropagationEdgesStatus)
	require.Len(t, frozen.PropagationEdges, 1)
	edge := frozen.PropagationEdges[0]
	require.Equal(t, "deployed_on", edge.RelationType)
	require.Equal(t, "downstream", edge.Direction)
	require.Equal(t, uint64(1), edge.FromNodeID)
	require.Equal(t, uint64(2), edge.ToNodeID)
	require.NotNil(t, edge.FromCIID)
	require.Equal(t, uint64(42), *edge.FromCIID)
}
