package ingest

import (
	"context"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

// Repo is the isolated persistence contract consumed by the ingest usecase.
// It intentionally exposes only the five RFC-014 §6.1 shadow tables and never
// the legacy alert_incidents/events/delivery/report surfaces.
type Repo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error

	LockSignalHead(ctx context.Context, scope, signalKey string, seed model.SignalHead) (*model.SignalHead, bool, error)
	UpdateSignalHead(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	GetEpisodeByKey(ctx context.Context, scope, episodeKey string) (*model.Episode, error)
	GetEpisodeByID(ctx context.Context, id uint64) (*model.Episode, error)
	CreateEpisode(ctx context.Context, ep *model.Episode) error
	UpdateEpisode(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	CreateTaskIfAbsent(ctx context.Context, task *model.Task) (bool, error)

	// Formal mirror writes used only when the binding is in active mode and
	// ActiveWritesEnabled is explicitly true. Shadow mode never calls these.
	GetMirrorIncidentByDedupeKey(ctx context.Context, dedupeKey string) (*model.Incident, error)
	CreateMirrorIncident(ctx context.Context, inc *model.Incident) error
	ReopenMirrorIncident(ctx context.Context, id uint64, update MirrorIncidentRefresh, now time.Time) error
	ResolveMirrorIncident(ctx context.Context, id uint64, resolvedAt, now time.Time) error
	CreateMirrorEvent(ctx context.Context, ev *model.Event) error

	LockControlSignal(ctx context.Context, scope, originID, signalKey string, seed model.ControlSignal) (*model.ControlSignal, bool, error)
	UpdateControlSignal(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error

	AppendQuarantine(ctx context.Context, scope, partitionKey string, entries []QuarantineEntry, reasonCounts map[string]uint64, maxEntries int, now time.Time) error
	RecordIngestGap(ctx context.Context, scope, partitionKey string, truncatedAlerts int, now time.Time) error

	// Read-only health surfaces (control signals and bounded ingest gaps).
	ListControlSignals(ctx context.Context, scope, originID, clusterUID, ruleName string) ([]model.ControlSignal, error)
	ListProcessingStates(ctx context.Context, scope string, kinds []string) ([]model.ProcessingState, error)

	// Durable task leases. ClaimTask atomically takes the next pending task or
	// an expired running lease; generation/owner guards renew/finish/release.
	ClaimTask(ctx context.Context, scope string, kinds []string, workerID string, now time.Time, lease time.Duration) (*model.Task, error)
	RenewTaskLease(ctx context.Context, taskID, generation uint64, owner string, until time.Time) error
	FinishTask(ctx context.Context, taskID, generation uint64, owner, state, errorClass string) error
	ReleaseTask(ctx context.Context, taskID, generation uint64, owner string, notBefore time.Time, errorClass string) error
}
