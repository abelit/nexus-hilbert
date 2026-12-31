package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

// TestM2PromotionLocalRehearsalVolumeAndIdempotentRollback rehearses the
// shadow->active promotion on an isolated SQLite database. It is evidence for
// local preparation only and does not replace production load/rollback drills.
func TestM2PromotionLocalRehearsalVolumeAndIdempotentRollback(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	const (
		activeHeads    = 120
		watermarkHeads = 60
		startedAt      = "2026-12-31T09:00:00Z"
		resolvedAt     = "2026-12-31T09:04:00Z"
	)
	firingAlerts := make([]json.RawMessage, 0, activeHeads+watermarkHeads)
	resolvedAlerts := make([]json.RawMessage, 0, watermarkHeads)
	for i := 0; i < activeHeads+watermarkHeads; i++ {
		labels := map[string]string{
			"alertname": fmt.Sprintf("RehearsalAlert%03d", i), "severity": "critical",
			"instance": fmt.Sprintf("node-%03d", i), "environment": "prod",
		}
		firingAlerts = append(firingAlerts, alertJSON(t, labels, "firing", startedAt, "", nil))
		if i >= activeHeads {
			resolvedAlerts = append(resolvedAlerts, alertJSON(t, labels, "resolved", startedAt, resolvedAt, nil))
		}
	}
	_, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: firingAlerts})
	require.NoError(t, err)
	_, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: resolvedAlerts})
	require.NoError(t, err)

	begin := time.Now()
	result, err := ingest.PromoteShadowToActive(ctx, NewIngestRepo(repo.db), "default")
	elapsed := time.Since(begin)
	require.NoError(t, err)
	require.Equal(t, activeHeads+watermarkHeads, result.HeadsScanned)
	require.Equal(t, activeHeads, result.ActiveRounds)
	require.Equal(t, watermarkHeads, result.WatermarksOnly)
	require.Equal(t, activeHeads, result.Incidents)
	require.Zero(t, result.Skipped)

	count := func(m any, query string, args ...any) int64 {
		var n int64
		require.NoError(t, repo.db.Model(m).Where(query, args...).Count(&n).Error)
		return n
	}
	require.EqualValues(t, activeHeads, count(&model.Episode{}, "scope = ?", "active:default"))
	require.EqualValues(t, activeHeads+watermarkHeads, count(&model.Episode{}, "scope = ?", "shadow:default"))
	require.EqualValues(t, activeHeads, count(&model.Incident{}, "source_type = ?", model.IncidentSourceMirror))
	require.EqualValues(t, activeHeads, count(&model.Event{}, ""))
	require.EqualValues(t, activeHeads, count(&model.Task{}, "scope = ? AND kind = ?", "active:default", model.TaskKindMirrorResolve))
	require.EqualValues(t, 0, count(&model.Delivery{}, ""))

	// Rollback rehearsal: source rows remain intact; a second promotion is a
	// pure skip with no duplicate active episodes/incidents/events/tasks.
	again, err := ingest.PromoteShadowToActive(ctx, NewIngestRepo(repo.db), "default")
	require.NoError(t, err)
	require.Equal(t, activeHeads+watermarkHeads, again.HeadsScanned)
	require.Zero(t, again.ActiveRounds)
	require.Zero(t, again.WatermarksOnly)
	require.Zero(t, again.Incidents)
	require.Equal(t, activeHeads+watermarkHeads, again.Skipped)
	require.EqualValues(t, activeHeads, count(&model.Episode{}, "scope = ?", "active:default"))
	require.EqualValues(t, activeHeads, count(&model.Incident{}, "source_type = ?", model.IncidentSourceMirror))
	require.EqualValues(t, activeHeads, count(&model.Event{}, ""))
	require.EqualValues(t, activeHeads, count(&model.Task{}, "scope = ? AND kind = ?", "active:default", model.TaskKindMirrorResolve))
	t.Logf("local rehearsal: heads=%d active=%d watermark_only=%d duration=%s", result.HeadsScanned, result.ActiveRounds, result.WatermarksOnly, elapsed)
}
