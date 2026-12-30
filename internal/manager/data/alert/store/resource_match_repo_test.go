package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestResourceMatchUpsertAndEpisodeListing(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	ir := NewIngestRepo(repo.db)
	episodes := []model.Episode{
		{Scope: "native:default", EpisodeKey: "native-ep", SignalKey: "s1", State: model.EpisodeStateFiring},
		{Scope: "active:default", EpisodeKey: "active-ep", SignalKey: "s2", State: model.EpisodeStateFiring},
		{Scope: "shadow:default", EpisodeKey: "shadow-ep", SignalKey: "s3", State: model.EpisodeStateFiring},
	}
	for i := range episodes {
		require.NoError(t, ir.CreateEpisode(ctx, &episodes[i]))
	}
	got, err := ir.ListEpisodesForResourceResolve(ctx, 0, 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	for _, ep := range got {
		require.NotEqual(t, "shadow:default", ep.Scope)
	}

	ci := uint64(42)
	m := model.ResourceMatch{
		Scope: "active:default", EpisodeID: episodes[1].ID, Role: model.ResourceRoleCluster,
		Revision: "v1", Status: model.ResourceMatchMatched, EntityType: "k8s_cluster",
		SourceSystem: "manager", SourceID: "cluster-a", CIID: &ci, CanonicalKey: "cluster:a",
		PolicyVersion: "m2-resource-v1", EvidenceJSON: `{"basis":"cluster_uid"}`,
	}
	require.NoError(t, ir.UpsertResourceMatches(ctx, []model.ResourceMatch{m}))
	m.Status = model.ResourceMatchStale
	require.NoError(t, ir.UpsertResourceMatches(ctx, []model.ResourceMatch{m}))

	var rows []model.ResourceMatch
	require.NoError(t, repo.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, model.ResourceMatchStale, rows[0].Status)
	require.EqualValues(t, 42, *rows[0].CIID)
}
