package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestPromoteShadowToActiveCopiesActiveRoundAndWatermarkOnly(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	firingA := alertJSON(t, map[string]string{"alertname": "A", "severity": "critical", "instance": "a"}, "firing", "2026-12-30T08:00:00Z", "", nil)
	firingB := alertJSON(t, map[string]string{"alertname": "B", "severity": "warning", "instance": "b"}, "firing", "2026-12-30T08:00:00Z", "", nil)
	resolvedB := alertJSON(t, map[string]string{"alertname": "B", "severity": "warning", "instance": "b"}, "resolved", "2026-12-30T08:00:00Z", "2026-12-30T08:04:00Z", nil)

	_, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{firingA, firingB}})
	require.NoError(t, err)
	_, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: []json.RawMessage{resolvedB}})
	require.NoError(t, err)

	result, err := ingest.PromoteShadowToActive(ctx, NewIngestRepo(repo.db), "default")
	require.NoError(t, err)
	require.Equal(t, 2, result.HeadsScanned)
	require.Equal(t, 1, result.ActiveRounds)
	require.Equal(t, 1, result.WatermarksOnly)
	require.Equal(t, 1, result.Incidents)

	var activeHeads []model.SignalHead
	require.NoError(t, repo.db.Where("scope = ?", "active:default").Order("id").Find(&activeHeads).Error)
	require.Len(t, activeHeads, 2)
	activeWithEpisode := 0
	watermarkOnly := 0
	for _, h := range activeHeads {
		if h.CurrentEpisodeID != nil {
			activeWithEpisode++
			require.NotNil(t, h.IncidentID)
		} else {
			watermarkOnly++
		}
	}
	require.Equal(t, 1, activeWithEpisode)
	require.Equal(t, 1, watermarkOnly)

	var activeEpisodes []model.Episode
	require.NoError(t, repo.db.Where("scope = ?", "active:default").Find(&activeEpisodes).Error)
	require.Len(t, activeEpisodes, 1)
	require.Equal(t, model.EpisodeStateFiring, activeEpisodes[0].State)
	require.NotNil(t, activeEpisodes[0].InstanceID)

	var incidents []model.Incident
	require.NoError(t, repo.db.Find(&incidents).Error)
	require.Len(t, incidents, 1)
	require.Equal(t, model.IncidentSourceMirror, incidents[0].SourceType)
	require.EqualValues(t, activeEpisodes[0].InstanceID, &incidents[0].ID)

	var events []model.Event
	require.NoError(t, repo.db.Find(&events).Error)
	require.Len(t, events, 1)
	require.NotNil(t, events[0].EpisodeID)
	require.EqualValues(t, activeEpisodes[0].ID, *events[0].EpisodeID)

	var tasks []model.Task
	require.NoError(t, repo.db.Where("scope = ?", "active:default").Find(&tasks).Error)
	require.Len(t, tasks, 1)
	require.Equal(t, model.TaskKindMirrorResolve, tasks[0].Kind)

	var shadowEpisodes int64
	require.NoError(t, repo.db.Model(&model.Episode{}).Where("scope = ?", "shadow:default").Count(&shadowEpisodes).Error)
	require.EqualValues(t, 2, shadowEpisodes)

	// Promotion is idempotent on a second pass.
	again, err := ingest.PromoteShadowToActive(ctx, NewIngestRepo(repo.db), "default")
	require.NoError(t, err)
	require.Equal(t, 2, again.Skipped)
	require.Zero(t, again.Incidents)
	require.NoError(t, repo.db.Find(&incidents).Error)
	require.Len(t, incidents, 1)

	_, err = ingest.PromoteShadowToActive(ctx, NewIngestRepo(repo.db), "prod")
	require.Error(t, err)
}
