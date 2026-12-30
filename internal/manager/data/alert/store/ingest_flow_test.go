package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func shadowBinding() ingest.SourceBinding {
	return ingest.SourceBinding{
		TokenDigests:           [][32]byte{ingest.TokenDigest("secret-token")},
		CurrentTokenConfigured: true,
		DomainID:               "default", OriginID: "origin-a", Mode: model.RunModeShadow,
		ClusterUID: "cluster-a", PolicyVersion: "m1-shadow-v1", MappingVersion: ingest.MappingVersionAMv1,
	}
}

func newShadowUsecase(t *testing.T, now time.Time) (*ingest.Usecase, *Repo) {
	t.Helper()
	repo := newTestRepo(t)
	uc := ingest.NewUsecase(NewIngestRepo(repo.db), shadowBinding(), nil)
	uc.SetClock(func() time.Time { return now })
	return uc, repo
}

func alertJSON(t *testing.T, labels map[string]string, status, startsAt, endsAt string, annotations map[string]string) json.RawMessage {
	t.Helper()
	obj := map[string]any{"status": status, "labels": labels, "startsAt": startsAt}
	if endsAt != "" {
		obj["endsAt"] = endsAt
	}
	if annotations != nil {
		obj["annotations"] = annotations
	}
	b, err := json.Marshal(obj)
	require.NoError(t, err)
	return b
}

func TestIngestBusinessEpisodeLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	labels := map[string]string{"alertname": "MySQLInstanceDown", "severity": "disaster", "level": "0", "instance": "db-01", "environment": "prod"}
	apply := func(env ingest.Envelope) *ingest.Result {
		res, err := uc.ApplyBatch(ctx, b, env)
		require.NoError(t, err)
		return res
	}
	envelope := func(status string, alerts ...json.RawMessage) ingest.Envelope {
		return ingest.Envelope{Version: "4", Status: status, Alerts: alerts}
	}
	firing := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)
	res := apply(envelope("firing", firing))
	require.Equal(t, 1, res.Created)
	require.Equal(t, 1, res.Received)

	var eps []model.Episode
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Len(t, eps, 1)
	require.Equal(t, model.EpisodeStateFiring, eps[0].State)
	require.Equal(t, "disaster", eps[0].Severity)
	require.NotNil(t, eps[0].RawLevel)
	require.Equal(t, "0", *eps[0].RawLevel)
	var heads []model.SignalHead
	require.NoError(t, repo.db.Find(&heads).Error)
	require.Len(t, heads, 1)
	require.EqualValues(t, eps[0].ID, *heads[0].CurrentEpisodeID)
	var tasks []model.Task
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 1)
	require.Equal(t, model.TaskKindShadowObserve, tasks[0].Kind)

	// Same-round redelivery is duplicate and does not create another task.
	res = apply(envelope("firing", firing))
	require.Equal(t, 1, res.Duplicate)
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Equal(t, uint64(2), eps[0].ObservedCount)
	require.Equal(t, uint64(1), eps[0].DuplicateCount)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 1)

	// Resolve the same episode.
	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	res = apply(envelope("resolved", resolved))
	require.Equal(t, 1, res.Resolved)
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)
	require.NotNil(t, eps[0].EndSec)
	require.Equal(t, time.Date(2026, 12, 29, 8, 4, 0, 0, time.UTC).Unix(), *eps[0].EndSec)

	// Duplicate resolve.
	res = apply(envelope("resolved", resolved))
	require.Equal(t, 1, res.Duplicate)

	// A strictly newer firing opens a new round (reopened) reusing the head.
	labels2 := map[string]string{"alertname": "MySQLInstanceDown", "severity": "disaster", "level": "0", "instance": "db-01", "environment": "prod"}
	newFiring := alertJSON(t, labels2, "firing", "2026-12-29T08:10:00Z", "", nil)
	res = apply(envelope("firing", newFiring))
	require.Equal(t, 1, res.Reopened)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 2)
	require.Equal(t, model.EpisodeStateFiring, eps[1].State)
	require.NoError(t, repo.db.Find(&heads).Error)
	require.Len(t, heads, 1)
	require.EqualValues(t, eps[1].ID, *heads[0].CurrentEpisodeID)
	require.EqualValues(t, time.Date(2026, 12, 29, 8, 10, 0, 0, time.UTC).Unix(), heads[0].LatestStartSec)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 2)

	// Old-round firing is stale and never moves the head.
	res = apply(envelope("firing", firing))
	require.Equal(t, 1, res.Stale)
	require.NoError(t, repo.db.Find(&heads).Error)
	require.EqualValues(t, eps[1].ID, *heads[0].CurrentEpisodeID)
	// Old-round resolve after the new round must not close the new round.
	res = apply(envelope("resolved", resolved))
	require.Equal(t, 1, res.Stale)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Equal(t, model.EpisodeStateFiring, eps[1].State)
}

func TestIngestResolvedBeforeFiringDoesNotRevive(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	labels := map[string]string{"alertname": "X", "severity": "warning", "instance": "n1"}
	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	firing := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)

	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: []json.RawMessage{resolved}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Resolved)
	var eps []model.Episode
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Len(t, eps, 1)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)
	require.False(t, eps[0].FiringSeen)
	var tasks []model.Task
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Empty(t, tasks)

	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{firing}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Duplicate)
	require.Equal(t, 0, res.Created)
	require.Equal(t, 0, res.Reopened)
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Equal(t, model.EpisodeStateResolved, eps[0].State)

	// Strictly newer firing reopens into a fresh round.
	newFiring := alertJSON(t, labels, "firing", "2026-12-29T08:10:00Z", "", nil)
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{newFiring}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Reopened)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 2)
	require.Equal(t, model.EpisodeStateFiring, eps[1].State)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Len(t, tasks, 1)
}

func TestIngestControlSignalStateMachine(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	labels := map[string]string{"alertname": "Watchdog", "severity": "none"}
	watchdog := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)
	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{watchdog}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Control)
	require.Equal(t, 0, res.Created+res.Resolved+res.Duplicate)

	var rows []model.ControlSignal
	require.NoError(t, repo.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, model.ControlTypeWatchdog, rows[0].ControlType)
	require.Equal(t, model.ControlStateFiring, rows[0].State)

	// Heartbeat duplicate refreshes last observed and counts.
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{watchdog}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Control)
	require.NoError(t, repo.db.Find(&rows).Error)
	require.Equal(t, uint64(2), rows[0].ObservedCount)
	require.Equal(t, uint64(1), rows[0].DuplicateCount)

	resolved := alertJSON(t, labels, "resolved", "2026-12-29T08:00:00Z", "2026-12-29T08:04:00Z", nil)
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "resolved", Alerts: []json.RawMessage{resolved}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Control)
	require.NoError(t, repo.db.Find(&rows).Error)
	require.Equal(t, model.ControlStateResolved, rows[0].State)

	// Late firing for an old round must not revive or refresh heartbeat.
	late := alertJSON(t, labels, "firing", "2026-12-29T07:50:00Z", "", nil)
	res, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{late}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Control)
	require.NoError(t, repo.db.Find(&rows).Error)
	require.Equal(t, model.ControlStateResolved, rows[0].State)
	require.Equal(t, uint64(1), rows[0].LateCount)

	var eps []model.Episode
	var tasks []model.Task
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Empty(t, eps)
	require.NoError(t, repo.db.Find(&tasks).Error)
	require.Empty(t, tasks)
}

func TestIngestQuarantineAndTruncationGap(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	badSev := alertJSON(t, map[string]string{"alertname": "X", "severity": "error"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	missingName := alertJSON(t, map[string]string{"severity": "warning"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	good := alertJSON(t, map[string]string{"alertname": "Y", "severity": "warning"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", TruncatedAlerts: 3, Alerts: []json.RawMessage{badSev, missingName, good}})
	require.NoError(t, err)
	require.Equal(t, 3, res.Received)
	require.Equal(t, 1, res.Created)
	require.Equal(t, 2, res.Quarantined)

	var states []model.ProcessingState
	require.NoError(t, repo.db.Order("kind").Find(&states).Error)
	require.Len(t, states, 2)
	for _, st := range states {
		switch st.Kind {
		case model.ProcessingKindQuarantine:
			var payload struct {
				Entries []ingest.QuarantineEntry `json:"entries"`
				Counts  map[string]uint64        `json:"counts"`
				Total   uint64                   `json:"total"`
			}
			require.NoError(t, json.Unmarshal([]byte(st.PayloadJSON), &payload))
			require.Equal(t, uint64(2), payload.Total)
			require.Len(t, payload.Entries, 2)
			require.Equal(t, uint64(1), payload.Counts["unknown_severity"])
			require.Equal(t, uint64(1), payload.Counts["missing_alertname"])
		case model.ProcessingKindGap:
			var payload struct {
				TruncatedBatches     uint64 `json:"truncated_batches"`
				TruncatedAlertsTotal uint64 `json:"truncated_alerts_total"`
			}
			require.NoError(t, json.Unmarshal([]byte(st.PayloadJSON), &payload))
			require.Equal(t, uint64(1), payload.TruncatedBatches)
			require.Equal(t, uint64(3), payload.TruncatedAlertsTotal)
		default:
			t.Fatalf("unexpected processing state kind %q", st.Kind)
		}
	}
	// Only the valid business item creates state; quarantined items do not.
	var eps []model.Episode
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Len(t, eps, 1)
}

func TestIngestAuthenticationAndEnabled(t *testing.T) {
	repo := newTestRepo(t)
	b := shadowBinding()
	b.TokenDigests = append(b.TokenDigests, ingest.TokenDigest("rotated-old"))
	uc := ingest.NewUsecase(NewIngestRepo(repo.db), b, nil)
	if !uc.Enabled() {
		t.Fatal("shadow binding with tokens should be enabled")
	}
	if !uc.Authenticate("secret-token") || !uc.Authenticate("rotated-old") {
		t.Fatal("configured tokens must authenticate (including rotation)")
	}
	if uc.Authenticate("wrong") || uc.Authenticate("") {
		t.Fatal("wrong/empty token must not authenticate")
	}
	active := b
	active.Mode = model.RunModeActive
	if ingest.NewUsecase(NewIngestRepo(repo.db), active, nil).Enabled() {
		t.Fatal("active mode must stay disabled in M1")
	}
	noToken := b
	noToken.TokenDigests = nil
	noToken.CurrentTokenConfigured = false
	if ingest.NewUsecase(NewIngestRepo(repo.db), noToken, nil).Enabled() {
		t.Fatal("missing token must keep the webhook disabled")
	}
	previousOnly := b
	previousOnly.CurrentTokenConfigured = false
	prevUC := ingest.NewUsecase(NewIngestRepo(repo.db), previousOnly, nil)
	if prevUC.Enabled() {
		t.Fatal("previous token without a current token must keep the webhook disabled")
	}
	if prevUC.Authenticate("secret-token") || prevUC.Authenticate("rotated-old") {
		t.Fatal("previous-only binding must not authenticate")
	}
}

func TestIngestControlHealthAndGaps(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	b := shadowBinding()
	b.ExpectedControls = []string{"Watchdog"}
	b.WatchdogRepeat = 12 * time.Hour
	b.WatchdogGrace = 15 * time.Minute
	uc.SetClock(func() time.Time { return now })

	// Enabled but never seen -> never_seen.
	page, err := uc.ListControlSignals(ctx, ingest.ControlSignalFilter{})
	require.NoError(t, err)
	require.True(t, page.Enabled)
	require.Equal(t, "shadow:default", page.Scope)
	require.Equal(t, ingest.ControlHealthNeverSeen, page.Health.Status)
	require.Len(t, page.Health.Expected, 1)
	require.Equal(t, ingest.ControlHealthNeverSeen, page.Health.Expected[0].Health)
	require.Zero(t, page.Total)

	watchdog := alertJSON(t, map[string]string{"alertname": "Watchdog", "severity": "none"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	infoInhibitor := alertJSON(t, map[string]string{"alertname": "InfoInhibitor", "severity": "none"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	unknownControl := alertJSON(t, map[string]string{"alertname": "OddControl", "severity": "none"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	bad := alertJSON(t, map[string]string{"alertname": "Bad", "severity": "error"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", TruncatedAlerts: 2, Alerts: []json.RawMessage{watchdog, infoInhibitor, unknownControl, bad}})
	require.NoError(t, err)
	require.Equal(t, 3, res.Control)
	require.Equal(t, 1, res.Quarantined)

	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 3, page.Total)
	require.Equal(t, ingest.ControlHealthHealthy, page.Health.Expected[0].Health)
	require.Equal(t, "degraded", page.Health.Status)
	require.Contains(t, page.Health.Reasons, "unrecognized_control_present:1")
	require.NotNil(t, page.Health.Expected[0].LastObservedAt)
	require.NotNil(t, page.Health.Expected[0].GraceUntil)
	require.Equal(t, 1, len(page.Ingest.Gaps))
	require.EqualValues(t, 1, page.Ingest.Gaps[0].TruncatedBatches)
	require.EqualValues(t, 2, page.Ingest.Gaps[0].TruncatedAlertsTotal)
	require.EqualValues(t, 1, page.Ingest.QuarantinedTotal)
	require.EqualValues(t, 1, page.Ingest.Quarantine[0].Counts["unknown_severity"])

	// Filters: health=healthy keeps the two recognized firing controls.
	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{Health: ingest.ControlHealthHealthy})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	for _, item := range page.Items {
		require.Equal(t, ingest.ControlHealthHealthy, item.Health)
	}
	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{Health: ingest.ControlHealthHealthy, RuleName: "Watchdog"})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, "Watchdog", page.Items[0].RuleName)

	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{RuleName: "OddControl"})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, ingest.ControlHealthUnrecognized, page.Items[0].Health)

	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 3, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, 2, page.Page)

	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{OriginID: "other-origin"})
	require.NoError(t, err)
	require.Zero(t, page.Total)

	_, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{Health: "bogus"})
	require.ErrorIs(t, err, errs.ErrInvalid)
	_, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{PageSize: 101})
	require.ErrorIs(t, err, errs.ErrInvalid)

	// Stale after repeat interval + grace.
	later := now.Add(12*time.Hour + 16*time.Minute)
	uc.SetClock(func() time.Time { return later })
	page, err = uc.ListControlSignals(ctx, ingest.ControlSignalFilter{RuleName: "Watchdog"})
	require.NoError(t, err)
	require.Equal(t, ingest.ControlHealthStale, page.Items[0].Health)
	require.Equal(t, "degraded", page.Health.Status)
	require.Equal(t, ingest.ControlHealthStale, page.Health.Expected[0].Health)

	// Disabled binding keeps the read path but reports disabled health.
	b.TokenDigests = nil
	disabled := ingest.NewUsecase(NewIngestRepo(repo.db), b, nil)
	disabled.SetClock(func() time.Time { return now })
	page, err = disabled.ListControlSignals(ctx, ingest.ControlSignalFilter{})
	require.NoError(t, err)
	require.False(t, page.Enabled)
	require.Equal(t, ingest.ControlHealthDisabled, page.Health.Status)
	require.NotEmpty(t, page.Health.Reasons)
}

func TestIngestTaskLeaseAndExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	uc, repo := newShadowUsecase(t, now)
	uc.SetClock(func() time.Time { return now })
	b := shadowBinding()
	labels := map[string]string{"alertname": "LeaseTask", "severity": "critical", "instance": "n1"}
	first := alertJSON(t, labels, "firing", "2026-12-29T08:00:00Z", "", nil)
	_, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{first}})
	require.NoError(t, err)

	worker := ingest.NewTaskWorker(uc, ingest.TaskWorkerOptions{WorkerID: "worker-1", Lease: 30 * time.Second})
	processed, err := worker.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, processed)
	var tasks []model.Task
	require.NoError(t, repo.db.Order("id").Find(&tasks).Error)
	require.Len(t, tasks, 1)
	require.Equal(t, model.TaskStateDone, tasks[0].State)
	require.Equal(t, 1, tasks[0].Attempts)
	require.EqualValues(t, 1, tasks[0].LeaseGeneration)
	require.Empty(t, tasks[0].LeaseOwner)
	require.Nil(t, tasks[0].LeaseUntil)

	// A newer round creates a second pending task; simulate worker A taking
	// it and crashing without finishing.
	second := alertJSON(t, labels, "firing", "2026-12-29T08:10:00Z", "", nil)
	_, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{second}})
	require.NoError(t, err)
	ingRepo := NewIngestRepo(repo.db)
	scope := "shadow:default"
	claimedA, err := ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-a", now, 30*time.Second)
	require.NoError(t, err)
	require.EqualValues(t, 1, claimedA.LeaseGeneration)
	require.Equal(t, 1, claimedA.Attempts)

	// Before lease expiry another worker sees nothing.
	_, err = ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-b", now.Add(10*time.Second), 30*time.Second)
	require.ErrorIs(t, err, errs.ErrNotFound)

	// After lease expiry worker B reclaims the same task with a new generation.
	claimedB, err := ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-b", now.Add(31*time.Second), 30*time.Second)
	require.NoError(t, err)
	require.Equal(t, claimedA.ID, claimedB.ID)
	require.EqualValues(t, 2, claimedB.LeaseGeneration)
	require.Equal(t, 2, claimedB.Attempts)

	// The stale worker cannot renew or complete after losing the lease.
	require.ErrorIs(t, ingRepo.RenewTaskLease(ctx, claimedA.ID, claimedA.LeaseGeneration, "worker-a", now.Add(time.Minute)), errs.ErrConflict)
	require.ErrorIs(t, ingRepo.FinishTask(ctx, claimedA.ID, claimedA.LeaseGeneration, "worker-a", model.TaskStateDone, ""), errs.ErrConflict)
	require.NoError(t, ingRepo.RenewTaskLease(ctx, claimedB.ID, claimedB.LeaseGeneration, "worker-b", now.Add(2*time.Minute)))
	require.NoError(t, ingRepo.FinishTask(ctx, claimedB.ID, claimedB.LeaseGeneration, "worker-b", model.TaskStateDone, ""))
	_, err = ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-c", now.Add(5*time.Minute), 30*time.Second)
	require.ErrorIs(t, err, errs.ErrNotFound)

	// Release returns a task to pending with a retry backoff.
	third := alertJSON(t, labels, "firing", "2026-12-29T08:20:00Z", "", nil)
	_, err = uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{third}})
	require.NoError(t, err)
	claimedC, err := ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-c", now, 30*time.Second)
	require.NoError(t, err)
	require.NoError(t, ingRepo.ReleaseTask(ctx, claimedC.ID, claimedC.LeaseGeneration, "worker-c", now.Add(5*time.Minute), "process_error"))
	_, err = ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-d", now.Add(time.Minute), 30*time.Second)
	require.ErrorIs(t, err, errs.ErrNotFound)
	claimedD, err := ingRepo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, "worker-d", now.Add(6*time.Minute), 30*time.Second)
	require.NoError(t, err)
	require.Equal(t, claimedC.ID, claimedD.ID)
	require.EqualValues(t, 2, claimedD.LeaseGeneration)
}

type failingTxRepo struct {
	*IngestRepo
	failAfter int
	calls     int
	failErr   error
}

func (r *failingTxRepo) Transaction(ctx context.Context, fn func(context.Context) error) error {
	r.calls++
	if r.failAfter > 0 && r.calls > r.failAfter {
		return r.failErr
	}
	return r.IngestRepo.Transaction(ctx, fn)
}

func TestIngestPartialFailureReplayProducesNoExtraTransitions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 8, 20, 0, 0, time.UTC)
	repo := newTestRepo(t)
	b := shadowBinding()
	base := NewIngestRepo(repo.db)
	failing := &failingTxRepo{IngestRepo: base, failAfter: 1, failErr: errors.New("injected database failure")}
	uc := ingest.NewUsecase(failing, b, nil)
	uc.SetClock(func() time.Time { return now })
	first := alertJSON(t, map[string]string{"alertname": "A", "severity": "critical", "instance": "a"}, "firing", "2026-12-29T08:00:00Z", "", nil)
	second := alertJSON(t, map[string]string{"alertname": "B", "severity": "warning", "instance": "b"}, "firing", "2026-12-29T08:01:00Z", "", nil)
	env := ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{first, second}}

	res, err := uc.ApplyBatch(ctx, b, env)
	require.Error(t, err)
	require.Nil(t, res)
	var eps []model.Episode
	require.NoError(t, repo.db.Find(&eps).Error)
	require.Len(t, eps, 1, "first item committed before failure")

	// Replay the whole batch after the transient failure: the committed item
	// is a duplicate and only the missing item creates state.
	failing.failAfter = 0
	res, err = uc.ApplyBatch(ctx, b, env)
	require.NoError(t, err)
	require.Equal(t, 1, res.Duplicate)
	require.Equal(t, 1, res.Created)
	require.Equal(t, 0, res.Reopened+res.Resolved)
	require.NoError(t, repo.db.Order("id").Find(&eps).Error)
	require.Len(t, eps, 2)

	// A full replay changes no row state and creates no extra tasks.
	var tasksBefore int64
	require.NoError(t, repo.db.Model(&model.Task{}).Count(&tasksBefore).Error)
	res, err = uc.ApplyBatch(ctx, b, env)
	require.NoError(t, err)
	require.Equal(t, 2, res.Duplicate)
	require.Equal(t, 0, res.Created+res.Reopened+res.Resolved)
	var tasksAfter int64
	require.NoError(t, repo.db.Model(&model.Task{}).Count(&tasksAfter).Error)
	require.Equal(t, tasksBefore, tasksAfter)
}

type failingGapRepo struct {
	*IngestRepo
	failRecordGap bool
}

func (r *failingGapRepo) RecordIngestGap(ctx context.Context, scope, partitionKey string, truncatedAlerts int, now time.Time) error {
	if r.failRecordGap {
		return errors.New("injected gap failure")
	}
	return r.IngestRepo.RecordIngestGap(ctx, scope, partitionKey, truncatedAlerts, now)
}

func TestIngestQuarantineAndGapCommitAtomically(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	repo := newTestRepo(t)
	b := shadowBinding()
	base := NewIngestRepo(repo.db)
	wrapped := &failingGapRepo{IngestRepo: base, failRecordGap: true}
	uc := ingest.NewUsecase(wrapped, b, nil)
	uc.SetClock(func() time.Time { return now })
	bad := alertJSON(t, map[string]string{"alertname": "Bad", "severity": "error"}, "firing", "2026-12-30T07:59:00Z", "", nil)
	env := ingest.Envelope{Version: "4", Status: "firing", TruncatedAlerts: 2, Alerts: []json.RawMessage{bad}}

	_, err := uc.ApplyBatch(ctx, b, env)
	require.Error(t, err)
	var states []model.ProcessingState
	require.NoError(t, repo.db.Find(&states).Error)
	require.Empty(t, states, "quarantine write must roll back when the gap write fails")

	wrapped.failRecordGap = false
	res, err := uc.ApplyBatch(ctx, b, env)
	require.NoError(t, err)
	require.Equal(t, 1, res.Quarantined)
	require.NoError(t, repo.db.Order("kind").Find(&states).Error)
	require.Len(t, states, 2)
	for _, st := range states {
		switch st.Kind {
		case model.ProcessingKindQuarantine:
			var payload struct {
				Total  uint64            `json:"total"`
				Counts map[string]uint64 `json:"counts"`
			}
			require.NoError(t, json.Unmarshal([]byte(st.PayloadJSON), &payload))
			require.Equal(t, uint64(1), payload.Total)
			require.Equal(t, uint64(1), payload.Counts["unknown_severity"])
		case model.ProcessingKindGap:
			var payload struct {
				TruncatedBatches     uint64 `json:"truncated_batches"`
				TruncatedAlertsTotal uint64 `json:"truncated_alerts_total"`
			}
			require.NoError(t, json.Unmarshal([]byte(st.PayloadJSON), &payload))
			require.Equal(t, uint64(1), payload.TruncatedBatches)
			require.Equal(t, uint64(2), payload.TruncatedAlertsTotal)
		default:
			t.Fatalf("unexpected processing state %q", st.Kind)
		}
	}
}
