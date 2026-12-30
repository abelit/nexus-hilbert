package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
)

// NativeEpisodeScope is the server-managed scope for native Hilbert alert
// episodes. M2.2 keeps native scans separate from webhook shadow/active scopes.
const NativeEpisodeScope = "native:default"

const (
	nativeScanPartition      = "events"
	nativeScanDefaultBatch   = 100
	nativeScanDefaultTick    = 30 * time.Second
	nativeScanDefaultOverlap = 200
)

// NativeRepo is the persistence contract for the M2.2 native-event scanner.
type NativeRepo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	LockProcessingState(ctx context.Context, scope, kind, partitionKey string, seed model.ProcessingState) (*model.ProcessingState, bool, error)
	UpdateProcessingState(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	ListPendingNativeEvents(ctx context.Context, limit int) ([]model.Event, error)
	GetIncidentForIngest(ctx context.Context, id uint64) (*model.Incident, error)
	FindLatestEpisodeByInstance(ctx context.Context, scope string, instanceID uint64) (*model.Episode, error)
	CreateEpisode(ctx context.Context, ep *model.Episode) error
	UpdateEpisode(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	AttachEventEpisode(ctx context.Context, eventID, episodeID uint64) error
}

// NativeScannerOptions configures the native-event scanner.
type NativeScannerOptions struct {
	BatchSize int
	Tick      time.Duration
	Overlap   int
	Log       *slog.Logger
}

// NativeScanner turns committed native firing/reopened/resolved events into
// alert_episodes rows. It never changes native evaluation, notifications, or
// alert_incidents status; it only adds the normalized round record.
type NativeScanner struct {
	repo      NativeRepo
	batchSize int
	tick      time.Duration
	overlap   int
	log       *slog.Logger
}

func NewNativeScanner(repo NativeRepo, opts NativeScannerOptions) *NativeScanner {
	if opts.BatchSize <= 0 {
		opts.BatchSize = nativeScanDefaultBatch
	}
	if opts.Tick <= 0 {
		opts.Tick = nativeScanDefaultTick
	}
	if opts.Overlap <= 0 {
		opts.Overlap = nativeScanDefaultOverlap
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &NativeScanner{repo: repo, batchSize: opts.BatchSize, tick: opts.Tick, overlap: opts.Overlap, log: opts.Log}
}

// Loop runs the scanner until ctx is cancelled. Each pass is idempotent.
func (s *NativeScanner) Loop(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
	if _, err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		s.log.Warn("native alert episode scan failed", slog.Any("err", err))
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				s.log.Warn("native alert episode scan failed", slog.Any("err", err))
			}
		}
	}
}

// RunOnce processes one bounded batch of pending native events in a single
// transaction together with the processing-state watermark.
func (s *NativeScanner) RunOnce(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	processed := 0
	err := s.repo.Transaction(ctx, func(txCtx context.Context) error {
		state, _, err := s.repo.LockProcessingState(txCtx, NativeEpisodeScope, model.ProcessingKindNativeEventScan, nativeScanPartition, model.ProcessingState{
			Scope: NativeEpisodeScope, Kind: model.ProcessingKindNativeEventScan, PartitionKey: nativeScanPartition,
			PayloadJSON: "{}", RowVersion: 1,
		})
		if err != nil {
			return err
		}
		var watermark struct {
			LastEventID uint64 `json:"last_event_id"`
		}
		if state.PayloadJSON != "" {
			_ = json.Unmarshal([]byte(state.PayloadJSON), &watermark)
		}
		events, err := s.repo.ListPendingNativeEvents(txCtx, s.batchSize)
		if err != nil {
			return err
		}
		for i := range events {
			if err := s.processEvent(txCtx, &events[i]); err != nil {
				return err
			}
			processed++
			if events[i].ID > watermark.LastEventID {
				watermark.LastEventID = events[i].ID
			}
		}
		if processed == 0 {
			return nil
		}
		payload, err := json.Marshal(map[string]any{
			"last_event_id": watermark.LastEventID,
			"overlap":       s.overlap,
		})
		if err != nil {
			return err
		}
		return s.repo.UpdateProcessingState(txCtx, state.ID, state.RowVersion, map[string]any{
			"payload_json": string(payload),
		})
	})
	if err != nil {
		return 0, err
	}
	return processed, nil
}

func (s *NativeScanner) processEvent(ctx context.Context, ev *model.Event) error {
	inc, err := s.repo.GetIncidentForIngest(ctx, ev.IncidentID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil
		}
		return err
	}
	latest, err := s.repo.FindLatestEpisodeByInstance(ctx, NativeEpisodeScope, inc.ID)
	if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return err
	}
	if errors.Is(err, errs.ErrNotFound) {
		latest = nil
	}
	switch ev.EventType {
	case model.EventTypeFiring:
		if latest == nil {
			return s.createAndAttach(ctx, inc, ev, model.EpisodeStateFiring, true, false, false)
		}
		if latest.State == model.EpisodeStateFiring {
			if err := s.repo.UpdateEpisode(ctx, latest.ID, latest.RowVersion, map[string]any{
				"observed_count":   latest.ObservedCount + 1,
				"last_observed_at": episodeObservedAt(ev, latest.LastObservedAt),
			}); err != nil {
				return err
			}
			return s.repo.AttachEventEpisode(ctx, ev.ID, latest.ID)
		}
		// A firing event that occurred before the latest resolved round ended
		// is an out-of-order duplicate from that round, not a new round.
		if latest.EndSec != nil && ev.OccurredAt.Unix() <= *latest.EndSec {
			return s.repo.AttachEventEpisode(ctx, ev.ID, latest.ID)
		}
		return s.createAndAttach(ctx, inc, ev, model.EpisodeStateFiring, true, false, false)
	case model.EventTypeReopened:
		if latest != nil && latest.State == model.EpisodeStateFiring {
			if err := s.repo.UpdateEpisode(ctx, latest.ID, latest.RowVersion, map[string]any{
				"state":      model.EpisodeStateSupersededUnverified,
				"superseded": true,
				"gap_reason": "new_round_without_recovery",
			}); err != nil {
				return err
			}
		}
		return s.createAndAttach(ctx, inc, ev, model.EpisodeStateFiring, true, false, false)
	case model.EventTypeResolved:
		if latest == nil {
			return s.createAndAttach(ctx, inc, ev, model.EpisodeStateResolved, false, true, true)
		}
		if latest.State == model.EpisodeStateFiring {
			endSec := ev.OccurredAt.Unix()
			endNsec := int32(ev.OccurredAt.Nanosecond())
			if err := s.repo.UpdateEpisode(ctx, latest.ID, latest.RowVersion, map[string]any{
				"state":            model.EpisodeStateResolved,
				"resolved_seen":    true,
				"end_sec":          endSec,
				"end_nsec":         endNsec,
				"end_estimated":    false,
				"last_observed_at": episodeObservedAt(ev, latest.LastObservedAt),
				"observed_count":   latest.ObservedCount + 1,
			}); err != nil {
				return err
			}
			return s.repo.AttachEventEpisode(ctx, ev.ID, latest.ID)
		}
		// Duplicate/late system resolve keeps the terminal state and links the
		// observation to the already-resolved round.
		return s.repo.AttachEventEpisode(ctx, ev.ID, latest.ID)
	default:
		return nil
	}
}

func (s *NativeScanner) createAndAttach(ctx context.Context, inc *model.Incident, ev *model.Event, state string, firingSeen, resolvedSeen, partial bool) error {
	ep := buildNativeEpisode(inc, ev, state, firingSeen, resolvedSeen, partial)
	if err := s.repo.CreateEpisode(ctx, ep); err != nil {
		return err
	}
	return s.repo.AttachEventEpisode(ctx, ev.ID, ep.ID)
}

func buildNativeEpisode(inc *model.Incident, ev *model.Event, state string, firingSeen, resolvedSeen, partial bool) *model.Episode {
	at := ev.OccurredAt
	if at.IsZero() {
		at = ev.CreatedAt
	}
	at = at.UTC()
	startSec := at.Unix()
	startNsec := int32(at.Nanosecond())
	rawSeverity := strings.TrimSpace(inc.Severity)
	severity := rawSeverity
	flags := []string{}
	if norm, ok := notify.NormalizeSeverity(rawSeverity); ok {
		severity = string(norm)
	} else if rawSeverity != "" {
		flags = append(flags, "unknown_severity")
		severity = truncateRunes(rawSeverity, 16)
	}
	if partial {
		flags = append(flags, model.EpisodeQualityPartialHistory)
	}
	flagsJSON := "[]"
	if len(flags) > 0 {
		if b, err := json.Marshal(flags); err == nil {
			flagsJSON = string(b)
		}
	}
	signalKey := nativeSignalKey(inc.ID)
	ep := &model.Episode{
		Scope: NativeEpisodeScope, EpisodeKey: nativeEpisodeKey(inc.ID, ev.ID), SignalKey: signalKey,
		OriginID: nativeOriginID(inc.SourceType), ClusterUID: "",
		RuleName:    truncateRunes(firstNonEmpty(inc.RuleName, inc.Rule), 256),
		DisplayName: truncateRunes(inc.Title, 256),
		RawSeverity: rawSeverity, Severity: severity,
		QualityFlagsJSON: flagsJSON,
		Actionable:       "unknown", ContextOnly: severity == string(notify.SeverityInfo),
		Title: truncateRunes(inc.Title, 256), Summary: inc.Summary, Description: inc.Description, RunbookURL: inc.RunbookURL,
		StartSec: startSec, StartNsec: startNsec,
		LastObservedAt: at, ObservedCount: 1,
		State: state, FiringSeen: firingSeen, ResolvedSeen: resolvedSeen,
		MappingVersion: "native-v1", PolicyVersion: "m2-native-v1",
		InstanceID: &inc.ID, RowVersion: 1,
	}
	if resolvedSeen {
		endSec := startSec
		endNsec := startNsec
		ep.EndSec = &endSec
		ep.EndNsec = &endNsec
	}
	return ep
}

func nativeSignalKey(incidentID uint64) string {
	return hashKey("native-signal-v1:" + strconv.FormatUint(incidentID, 10))
}

func nativeEpisodeKey(incidentID, eventID uint64) string {
	return hashKey("native-episode-v1:" + strconv.FormatUint(incidentID, 10) + ":" + strconv.FormatUint(eventID, 10))
}

func hashKey(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func nativeOriginID(source string) string {
	if strings.TrimSpace(source) == "" {
		return model.IncidentSourceNative
	}
	return source
}

func episodeObservedAt(ev *model.Event, previous time.Time) time.Time {
	at := ev.OccurredAt
	if at.IsZero() {
		at = ev.CreatedAt
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if at.Before(previous) {
		return previous
	}
	return at.UTC()
}
