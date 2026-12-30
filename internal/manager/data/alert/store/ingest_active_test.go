package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func activeBinding() ingest.SourceBinding {
	b := shadowBinding()
	b.Mode = model.RunModeActive
	b.ActiveWritesEnabled = true
	b.PolicyVersion = "m2-active-v1"
	return b
}

func newActiveUsecase(t *testing.T, now time.Time) (*ingest.Usecase, *Repo, ingest.SourceBinding) {
	t.Helper()
	repo := newTestRepo(t)
	b := activeBinding()
	uc := ingest.NewUsecase(NewIngestRepo(repo.db), b, nil)
	uc.SetClock(func() time.Time { return now })
	return uc, repo, b
}

func TestIngestActiveFormalMirrorLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo, b := newActiveUsecase(t, now)
	labels := map[string]string{
		"alertname": "MySQLInstanceDown", "severity": "disaster", "level": "0",
		"instance": "db-01", "environment": "prod", "alert_name_cn": "数据库实例不可用(灾难)",
	}
	envelope := func(status string, alerts ...json.RawMessage) ingest.Envelope {
		return ingest.Envelope{Version: "4", Status: status, Alerts: alerts}
	}
	firing := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", map[string]string{"summary": "mysql down"})

	res, err := uc.ApplyBatch(ctx, b, envelope("firing", firing))
	require.NoError(t, err)
	require.Equal(t, 1, res.Created)

	var eps []model.Episode
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 1)
	require.Equal(t, model.EpisodeStateFiring, eps[0].State)
	require.NotNil(t, eps[0].InstanceID)

	var incidents []model.Incident
	require.NoError(t, repo.db.Find(&incidents).Error)
	require.Len(t, incidents, 1)
	inc := incidents[0]
	require.Equal(t, model.IncidentSourceMirror, inc.SourceType)
	require.Equal(t, "prometheus:MySQLInstanceDown", inc.Rule)
	require.Equal(t, "数据库实例不可用(灾难)", inc.RuleName)
	require.Equal(t, "disaster", inc.Severity)
	require.Equal(t, model.StatusOpen, inc.Status)
	require.EqualValues(t, 1, inc.EventCount)
	require.Equal(t, "prometheus:v1:"+eps[0].SignalKey, inc.DedupeKey)
	require.Equal(t, time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), inc.FirstFiredAt)
	require.Equal(t, time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), inc.LastFiredAt)
	require.EqualValues(t, inc.ID, *eps[0].InstanceID)

	var heads []model.SignalHead
	require.NoError(t, repo.db.Find(&heads).Error)
	require.Len(t, heads, 1)
	require.NotNil(t, heads[0].IncidentID)
	require.EqualValues(t, inc.ID, *heads[0].IncidentID)

	var events []struct {
		IncidentID  uint64
		EventType   string
		StatusAfter string
		ActorType   string
		EpisodeID   *uint64
		OccurredAt  time.Time
	}
	require.NoError(t, repo.db.Table("alert_events").
		Select("incident_id, event_type, status_after, actor_type, episode_id, occurred_at").
		Order("id").Scan(&events).Error)
	require.Len(t, events, 1)
	require.EqualValues(t, inc.ID, events[0].IncidentID)
	require.Equal(t, model.EventTypeFiring, events[0].EventType)
	require.Equal(t, model.StatusOpen, events[0].StatusAfter)
	require.Equal(t, model.ActorTypeSystem, events[0].ActorType)
	require.NotNil(t, events[0].EpisodeID)
	require.EqualValues(t, eps[0].ID, *events[0].EpisodeID)

	var tasks []model.Task
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 1)
	require.Equal(t, model.TaskKindMirrorResolve, tasks[0].Kind)

	// Same-round redelivery only updates observation; no new incident/event/task.
	res, err = uc.ApplyBatch(ctx, b, envelope("firing", firing))
	require.NoError(t, err)
	require.Equal(t, 1, res.Duplicate)
	require.NoError(t, repo.db.Find(&incidents).Error)
	require.Len(t, incidents, 1)
	require.EqualValues(t, 1, incidents[0].EventCount)
	var eventCount int64
	require.NoError(t, repo.db.Model(&model.Event{}).Count(&eventCount).Error)
	require.EqualValues(t, 1, eventCount)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 1)

	// Local resolution may precede the upstream recovery; source recovery must
	// still be recorded without changing the local resolution timestamp.
	localResolvedAt := time.Date(2026, 12, 29, 8, 2, 0, 0, time.UTC)
	require.NoError(t, repo.db.Model(&model.Incident{}).Where("id = ?", inc.ID).Updates(map[string]any{
		"status":      model.StatusResolved,
		"resolved_at": localResolvedAt,
	}).Error)
	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	res, err = uc.ApplyBatch(ctx, b, envelope("resolved", resolved))
	require.NoError(t, err)
	require.Equal(t, 1, res.Resolved)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)
	require.NoError(t, repo.db.First(&inc).Error)
	require.Equal(t, model.StatusResolved, inc.Status)
	require.NotNil(t, inc.ResolvedAt)
	require.True(t, inc.ResolvedAt.Equal(localResolvedAt), "source recovery must not overwrite local resolution time")
	require.NoError(t, repo.db.Table("alert_events").
		Select("incident_id, event_type, status_after, actor_type, episode_id, occurred_at").
		Order("id").Scan(&events).Error)
	require.Len(t, events, 2)
	require.Equal(t, model.EventTypeResolved, events[1].EventType)
	require.Equal(t, model.ActorTypeSystem, events[1].ActorType)
	require.NotNil(t, events[1].EpisodeID)
	require.EqualValues(t, eps[0].ID, *events[1].EpisodeID)

	// Strictly newer firing reuses the instance, clears local disposition and
	// writes a reopened event for the new round.
	newFiring := alertJSON(t, labels, "firing", "2026-12-29T08:10:00Z", "", nil)
	res, err = uc.ApplyBatch(ctx, b, envelope("firing", newFiring))
	require.NoError(t, err)
	require.Equal(t, 1, res.Reopened)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 2)
	require.EqualValues(t, eps[0].SignalKey, eps[1].SignalKey)
	require.NotNil(t, eps[1].InstanceID)
	require.EqualValues(t, inc.ID, *eps[1].InstanceID)
	var fresh model.Incident
	require.NoError(t, repo.db.First(&fresh, inc.ID).Error)
	inc = fresh
	require.Equal(t, model.StatusOpen, inc.Status)
	require.EqualValues(t, 2, inc.EventCount)
	require.Nil(t, inc.ResolvedAt)
	require.Nil(t, inc.ResolvedBy)
	require.Nil(t, inc.AcknowledgedAt)
	require.Nil(t, inc.AcknowledgedBy)
	require.Nil(t, inc.SilencedUntil)
	require.Equal(t, time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), inc.FirstFiredAt)
	require.Equal(t, time.Date(2026, 12, 29, 8, 10, 0, 0, time.UTC), inc.LastFiredAt)
	require.NoError(t, repo.db.Table("alert_events").
		Select("incident_id, event_type, status_after, actor_type, episode_id, occurred_at").
		Order("id").Scan(&events).Error)
	require.Len(t, events, 3)
	require.Equal(t, model.EventTypeReopened, events[2].EventType)
	require.Equal(t, model.ActorTypeSystem, events[2].ActorType)
	require.NotNil(t, events[2].EpisodeID)
	require.EqualValues(t, eps[1].ID, *events[2].EpisodeID)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 2)

	// A late resolve for the old round must neither close nor mutate the new round.
	oldResolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	res, err = uc.ApplyBatch(ctx, b, envelope("resolved", oldResolved))
	require.NoError(t, err)
	require.Equal(t, 1, res.Stale)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Equal(t, model.EpisodeStateFiring, eps[1].State)
	require.NoError(t, repo.db.First(&inc, inc.ID).Error)
	require.Equal(t, model.StatusOpen, inc.Status)
	require.EqualValues(t, 2, inc.EventCount)
	require.NoError(t, repo.db.Model(&model.Event{}).Count(&eventCount).Error)
	require.EqualValues(t, 3, eventCount)
}

func TestIngestActiveResolvedFirstDoesNotCreateFormalInstance(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo, b := newActiveUsecase(t, now)
	labels := map[string]string{"alertname": "X", "severity": "warning", "instance": "n1"}
	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: []json.RawMessage{resolved}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Resolved)

	var incidentCount, eventCount int64
	require.NoError(t, repo.db.Model(&model.Incident{}).Count(&incidentCount).Error)
	require.NoError(t, repo.db.Model(&model.Event{}).Count(&eventCount).Error)
	require.Zero(t, incidentCount)
	require.Zero(t, eventCount)

	// Same-round firing after a resolved placeholder stays blocked.
	firing := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{firing}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Duplicate)
	require.NoError(t, repo.db.Model(&model.Incident{}).Count(&incidentCount).Error)
	require.Zero(t, incidentCount)
	require.NoError(t, repo.db.Model(&model.Event{}).Count(&eventCount).Error)
	require.Zero(t, eventCount)

	// A strictly newer round creates the instance and a firing event.
	newFiring := alertJSON(t, labels, "firing", "2026-12-29T08:10:00Z", "", nil)
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{newFiring}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Reopened)
	require.NoError(t, repo.db.Model(&model.Incident{}).Count(&incidentCount).Error)
	require.EqualValues(t, 1, incidentCount)
	require.NoError(t, repo.db.Model(&model.Event{}).Count(&eventCount).Error)
	require.EqualValues(t, 1, eventCount)
	var ev model.Event
	require.NoError(t, repo.db.First(&ev).Error)
	require.Equal(t, model.EventTypeFiring, ev.EventType)
}

func TestIngestActiveSourceResolveClosesOpenIncident(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo, b := newActiveUsecase(t, now)
	labels := map[string]string{"alertname": "OpenResolve", "severity": "critical", "instance": "n1"}
	firing := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)
	_, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{firing}})
	require.NoError(t, err)

	var inc model.Incident
	require.NoError(t, repo.db.First(&inc).Error)
	require.Equal(t, model.StatusOpen, inc.Status)

	end := time.Date(2026, 12, 29, 8, 4, 0, 0, time.UTC)
	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", end.Format(time.RFC3339), nil)
	_, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: []json.RawMessage{resolved}})
	require.NoError(t, err)

	var fresh model.Incident
	require.NoError(t, repo.db.First(&fresh, inc.ID).Error)
	require.Equal(t, model.StatusResolved, fresh.Status)
	require.NotNil(t, fresh.ResolvedAt)
	require.True(t, fresh.ResolvedAt.Equal(end))
	require.Nil(t, fresh.ResolvedBy)
	var events []model.Event
	require.NoError(t, repo.db.Order("id").Find(&events).Error)
	require.Len(t, events, 2)
	require.Equal(t, model.EventTypeResolved, events[1].EventType)
	require.NotNil(t, events[1].EpisodeID)
}

func TestIngestActiveLongAlertNameRuleKeyStaysBoundedAndDistinct(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo, b := newActiveUsecase(t, now)
	prefix := strings.Repeat("A", 120)
	a := alertJSON(t, map[string]string{"alertname": prefix + "one", "severity": "warning", "instance": "a"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	c := alertJSON(t, map[string]string{"alertname": prefix + "two", "severity": "warning", "instance": "b"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	_, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{a, c}})
	require.NoError(t, err)
	var incidents []model.Incident
	require.NoError(t, repo.db.Order("id").Find(&incidents).Error)
	require.Len(t, incidents, 2)
	require.Len(t, []rune(incidents[0].Rule), 128)
	require.Len(t, []rune(incidents[1].Rule), 128)
	require.True(t, strings.HasPrefix(incidents[0].Rule, "prometheus:"))
	require.NotEqual(t, incidents[0].Rule, incidents[1].Rule, "truncated keys must stay distinct")
}

func TestIngestActiveRequiresExplicitFlag(t *testing.T) {
	repo := newTestRepo(t)
	b := activeBinding()
	b.ActiveWritesEnabled = false
	if ingest.NewUsecase(NewIngestRepo(repo.db), b, nil).Enabled() {
		t.Fatal("active mode without explicit writes flag must stay disabled")
	}
	b.ActiveWritesEnabled = true
	if !ingest.NewUsecase(NewIngestRepo(repo.db), b, nil).Enabled() {
		t.Fatal("active mode with explicit writes flag should be enabled")
	}
	shadow := b
	shadow.Mode = model.RunModeShadow
	shadow.ActiveWritesEnabled = true
	if !ingest.NewUsecase(NewIngestRepo(repo.db), shadow, nil).Enabled() {
		t.Fatal("shadow mode should remain enabled independently of active flag")
	}
}
