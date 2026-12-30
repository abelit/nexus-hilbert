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

func nativeIncident(t *testing.T, r *Repo, suffix string, now time.Time) *model.Incident {
	t.Helper()
	inc := &model.Incident{
		Title:           "native " + suffix,
		Scope:           model.RuleScopeGlobal,
		ScopeType:       model.RuleScopeGlobal,
		Rule:            "rule_" + suffix,
		RuleName:        "Rule " + suffix,
		Severity:        "warning",
		Status:          model.StatusOpen,
		Summary:         "summary " + suffix,
		Description:     "description " + suffix,
		DedupeKey:       "native:dedupe:" + suffix,
		LabelsJSON:      "{}",
		AnnotationsJSON: "{}",
		EventCount:      1,
		FirstFiredAt:    now,
		LastFiredAt:     now,
		SourceType:      model.IncidentSourceNative,
	}
	require.NoError(t, r.CreateIncident(context.Background(), inc))
	return inc
}

func nativeEvent(t *testing.T, r *Repo, incidentID uint64, eventType, actorType string, at time.Time) *model.Event {
	t.Helper()
	ev := &model.Event{
		IncidentID:   incidentID,
		EventType:    eventType,
		StatusAfter:  model.StatusOpen,
		Severity:     "warning",
		Title:        "native event",
		ActorType:    actorType,
		SnapshotJSON: "{}",
		OccurredAt:   at,
	}
	require.NoError(t, r.CreateEvent(context.Background(), ev))
	return ev
}

func TestNativeEpisodeScannerFiringAndSystemResolve(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	r := newTestRepo(t)
	inc := nativeIncident(t, r, "one", now)
	firing := nativeEvent(t, r, inc.ID, model.EventTypeFiring, model.ActorTypeSystem, now)
	end := now.Add(4 * time.Minute)
	resolved := nativeEvent(t, r, inc.ID, model.EventTypeResolved, model.ActorTypeSystem, end)

	scanner := ingest.NewNativeScanner(NewIngestRepo(r.db), ingest.NativeScannerOptions{BatchSize: 50})
	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, n)

	var eps []model.Episode
	require.NoError(t, r.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 1)
	ep := eps[0]
	require.Equal(t, ingest.NativeEpisodeScope, ep.Scope)
	require.Equal(t, model.EpisodeStateResolved, ep.State)
	require.True(t, ep.FiringSeen)
	require.True(t, ep.ResolvedSeen)
	require.NotNil(t, ep.InstanceID)
	require.EqualValues(t, inc.ID, *ep.InstanceID)
	require.Equal(t, now.Unix(), ep.StartSec)
	require.NotNil(t, ep.EndSec)
	require.Equal(t, end.Unix(), *ep.EndSec)
	require.Equal(t, "Rule one", ep.RuleName)
	require.Equal(t, "native one", ep.DisplayName)
	require.Equal(t, "warning", ep.Severity)

	var stored []model.Event
	require.NoError(t, r.db.Order("id").Find(&stored).Error)
	require.Len(t, stored, 2)
	for _, ev := range stored {
		require.NotNil(t, ev.EpisodeID)
		require.EqualValues(t, ep.ID, *ev.EpisodeID)
	}
	require.EqualValues(t, firing.ID, stored[0].ID)
	require.EqualValues(t, resolved.ID, stored[1].ID)

	// A second pass is idempotent.
	n, err = scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, r.db.Find(&eps).Error)
	require.Len(t, eps, 1)

	var states []model.ProcessingState
	require.NoError(t, r.db.Where("scope = ? AND kind = ?", ingest.NativeEpisodeScope, model.ProcessingKindNativeEventScan).Find(&states).Error)
	require.Len(t, states, 1)
	var payload struct {
		LastEventID uint64 `json:"last_event_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(states[0].PayloadJSON), &payload))
	require.EqualValues(t, resolved.ID, payload.LastEventID)
}

func TestNativeEpisodeScannerGroupsRepeatedFiringAndReopen(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	r := newTestRepo(t)
	inc := nativeIncident(t, r, "two", now)
	nativeEvent(t, r, inc.ID, model.EventTypeFiring, model.ActorTypeSystem, now)
	nativeEvent(t, r, inc.ID, model.EventTypeFiring, model.ActorTypeSystem, now.Add(time.Minute))
	nativeEvent(t, r, inc.ID, model.EventTypeResolved, model.ActorTypeSystem, now.Add(2*time.Minute))
	nativeEvent(t, r, inc.ID, model.EventTypeReopened, model.ActorTypeSystem, now.Add(5*time.Minute))
	nativeEvent(t, r, inc.ID, model.EventTypeFiring, model.ActorTypeSystem, now.Add(6*time.Minute))

	scanner := ingest.NewNativeScanner(NewIngestRepo(r.db), ingest.NativeScannerOptions{BatchSize: 50})
	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 5, n)

	var eps []model.Episode
	require.NoError(t, r.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 2)
	require.Equal(t, eps[0].SignalKey, eps[1].SignalKey)
	require.NotEqual(t, eps[0].EpisodeKey, eps[1].EpisodeKey)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)
	require.Equal(t, model.EpisodeStateFiring, eps[1].State)
	require.True(t, eps[1].FiringSeen)
	require.Equal(t, uint64(3), eps[0].ObservedCount)
	require.Equal(t, uint64(2), eps[1].ObservedCount)

	var stored []model.Event
	require.NoError(t, r.db.Order("id").Find(&stored).Error)
	require.Len(t, stored, 5)
	for _, ev := range stored {
		require.NotNil(t, ev.EpisodeID)
	}
	require.EqualValues(t, eps[0].ID, *stored[0].EpisodeID)
	require.EqualValues(t, eps[0].ID, *stored[1].EpisodeID)
	require.EqualValues(t, eps[0].ID, *stored[2].EpisodeID)
	require.EqualValues(t, eps[1].ID, *stored[3].EpisodeID)
	require.EqualValues(t, eps[1].ID, *stored[4].EpisodeID)
}

func TestNativeEpisodeScannerIgnoresManualResolveAndMirrorEvents(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	r := newTestRepo(t)
	inc := nativeIncident(t, r, "three", now)
	nativeEvent(t, r, inc.ID, model.EventTypeFiring, model.ActorTypeSystem, now)
	manual := nativeEvent(t, r, inc.ID, model.EventTypeResolved, model.ActorTypeUser, now.Add(time.Minute))

	mirror := &model.Incident{
		Title: "mirror", Scope: model.RuleScopeGlobal, ScopeType: model.RuleScopeGlobal,
		Rule: "prometheus:Mirror", RuleName: "Mirror", Severity: "warning", Status: model.StatusOpen,
		DedupeKey: "prometheus:v1:mirror-episode-test", LabelsJSON: "{}", AnnotationsJSON: "{}",
		EventCount: 1, FirstFiredAt: now, LastFiredAt: now, SourceType: model.IncidentSourceMirror,
	}
	require.NoError(t, r.CreateIncident(ctx, mirror))
	nativeEvent(t, r, mirror.ID, model.EventTypeFiring, model.ActorTypeSystem, now)

	scanner := ingest.NewNativeScanner(NewIngestRepo(r.db), ingest.NativeScannerOptions{BatchSize: 50})
	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n, "only the native firing event is processed")

	var eps []model.Episode
	require.NoError(t, r.db.Find(&eps).Error)
	require.Len(t, eps, 1)
	require.Equal(t, model.EpisodeStateFiring, eps[0].State, "manual resolve must not close the source episode")
	require.EqualValues(t, inc.ID, *eps[0].InstanceID)

	var evs []model.Event
	require.NoError(t, r.db.Order("id").Find(&evs).Error)
	require.NotNil(t, evs[0].EpisodeID)
	require.Nil(t, evs[1].EpisodeID, "manual resolve is not a source recovery event")
	require.Nil(t, evs[2].EpisodeID, "mirror events are excluded from native scan")
	_ = manual
}

func TestNativeEpisodeScannerResolvedWithoutFiringMarksPartialHistory(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	r := newTestRepo(t)
	inc := nativeIncident(t, r, "four", now)
	nativeEvent(t, r, inc.ID, model.EventTypeResolved, model.ActorTypeSystem, now)

	scanner := ingest.NewNativeScanner(NewIngestRepo(r.db), ingest.NativeScannerOptions{BatchSize: 50})
	n, err := scanner.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	var eps []model.Episode
	require.NoError(t, r.db.Find(&eps).Error)
	require.Len(t, eps, 1)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)
	require.False(t, eps[0].FiringSeen)
	require.True(t, eps[0].ResolvedSeen)
	require.Contains(t, eps[0].QualityFlagsJSON, "partial_history")
}
