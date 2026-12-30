package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alert"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestIncidentSourceFilterAndCurrentEpisodeLookup(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
	native := &model.Incident{
		Title: "native", Rule: "native_rule", RuleName: "Native", Severity: "warning",
		Status: model.StatusOpen, DedupeKey: "native:1", LabelsJSON: "{}", AnnotationsJSON: "{}",
		FirstFiredAt: now, LastFiredAt: now, SourceType: model.IncidentSourceNative,
	}
	mirror := &model.Incident{
		Title: "mirror", Rule: "prometheus:M", RuleName: "M", Severity: "critical",
		Status: model.StatusOpen, DedupeKey: "prometheus:v1:m", LabelsJSON: "{}", AnnotationsJSON: "{}",
		FirstFiredAt: now, LastFiredAt: now, SourceType: model.IncidentSourceMirror,
	}
	require.NoError(t, repo.CreateIncident(ctx, native))
	require.NoError(t, repo.CreateIncident(ctx, mirror))

	nativeRows, err := repo.ListIncidents(ctx, biz.IncidentFilter{})
	require.NoError(t, err)
	require.Len(t, nativeRows, 1)
	require.EqualValues(t, native.ID, nativeRows[0].ID)
	nativeCount, err := repo.CountIncidents(ctx, biz.IncidentFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, nativeCount)

	mirrorRows, err := repo.ListIncidents(ctx, biz.IncidentFilter{SourceType: model.IncidentSourceMirror})
	require.NoError(t, err)
	require.Len(t, mirrorRows, 1)
	require.EqualValues(t, mirror.ID, mirrorRows[0].ID)
	mirrorCount, err := repo.CountIncidents(ctx, biz.IncidentFilter{SourceType: model.IncidentSourceMirror})
	require.NoError(t, err)
	require.EqualValues(t, 1, mirrorCount)
	unknownRows, err := repo.ListIncidents(ctx, biz.IncidentFilter{SourceType: "unknown_source"})
	require.NoError(t, err)
	require.Empty(t, unknownRows)

	head := &model.SignalHead{
		Scope: "active:default", SignalKey: "sig1", OriginID: "am", IncidentID: &mirror.ID,
		LatestStartSec: now.Unix(), RowVersion: 1,
	}
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "ep1", SignalKey: "sig1", State: model.EpisodeStateFiring, InstanceID: &mirror.ID}
	// Direct inserts keep this test focused on read paths.
	require.NoError(t, repo.db.Create(ep).Error)
	head.CurrentEpisodeID = &ep.ID
	require.NoError(t, repo.db.Create(head).Error)

	ids, err := repo.ListCurrentEpisodeIDs(ctx, []uint64{mirror.ID, native.ID})
	require.NoError(t, err)
	require.Len(t, ids, 1)
	require.EqualValues(t, ep.ID, ids[mirror.ID])
}
