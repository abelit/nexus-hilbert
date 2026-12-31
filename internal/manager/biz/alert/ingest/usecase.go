package ingest

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

const (
	maxBatchItems     = 500
	defaultMaxRetries = 3
)

// Usecase implements the M1 shadow ingest state machine over the isolated
// five-table store. It never touches alert_incidents/events/deliveries/reports.
type Usecase struct {
	repo    Repo
	binding SourceBinding
	log     *slog.Logger
	now     func() time.Time
	wake    func(scope string)
}

// NewUsecase wires the ingest usecase. The binding is server configuration
// only; tokens are retained as SHA-256 digests.
func NewUsecase(repo Repo, binding SourceBinding, log *slog.Logger) *Usecase {
	if log == nil {
		log = slog.Default()
	}
	if binding.MappingVersion == "" {
		binding.MappingVersion = MappingVersionAMv1
	}
	if binding.PolicyVersion == "" {
		binding.PolicyVersion = "m1-shadow-v1"
	}
	if binding.WatchdogRepeat <= 0 {
		binding.WatchdogRepeat = 12 * time.Hour
	}
	if binding.WatchdogGrace <= 0 {
		binding.WatchdogGrace = 15 * time.Minute
	}
	if len(binding.ExpectedControls) == 0 {
		binding.ExpectedControls = []string{"Watchdog"}
	}
	return &Usecase{repo: repo, binding: binding, log: log, now: func() time.Time { return time.Now().UTC() }}
}

func (u *Usecase) Binding() SourceBinding { return u.binding }

func (u *Usecase) SetClock(now func() time.Time) {
	if now != nil {
		u.now = now
	}
}

func (u *Usecase) SetWaker(fn func(scope string)) { u.wake = fn }

func (u *Usecase) wakeScope(scope string) {
	if u.wake != nil {
		u.wake(scope)
	}
}

// Enabled reports whether the webhook entry may accept traffic. Shadow mode
// is the M1 default. Active mode additionally requires the explicit
// ActiveWritesEnabled gate so changing an environment value alone cannot
// start formal mirror writes before M2 sign-off.
func (u *Usecase) Enabled() bool {
	if u == nil || u.repo == nil || len(u.binding.TokenDigests) == 0 || !u.binding.CurrentTokenConfigured {
		return false
	}
	mode := u.binding.Mode
	if mode == "" {
		mode = model.RunModeShadow
	}
	switch mode {
	case model.RunModeShadow:
		return strings.TrimSpace(u.binding.DomainID) != "" && strings.TrimSpace(u.binding.OriginID) != ""
	case model.RunModeActive:
		return u.binding.ActiveWritesEnabled && strings.TrimSpace(u.binding.DomainID) != "" && strings.TrimSpace(u.binding.OriginID) != ""
	default:
		return false
	}
}

// activeWrites reports whether this binding is allowed to persist formal
// mirror instances. Shadow mode always remains isolated.
func (u *Usecase) activeWrites(binding SourceBinding) bool {
	return binding.Mode == model.RunModeActive && binding.ActiveWritesEnabled
}

// Authenticate compares the bearer token against every configured digest in
// constant time (rotation keeps old+new tokens mapped to one binding).
func (u *Usecase) Authenticate(token string) bool {
	if u == nil || token == "" || len(u.binding.TokenDigests) == 0 || !u.binding.CurrentTokenConfigured {
		return false
	}
	got := TokenDigest(token)
	matched := 0
	for _, want := range u.binding.TokenDigests {
		matched |= subtle.ConstantTimeCompare(got[:], want[:])
	}
	return matched == 1
}

// ApplyBatch processes all alert items in order. Each business/control item is
// committed in its own transaction; quarantine/gap summaries are persisted
// before returning success so the 200 response never hides a missing record.
func (u *Usecase) ApplyBatch(ctx context.Context, binding SourceBinding, env Envelope) (*Result, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if env.Version != "4" {
		return nil, fmt.Errorf("%w: unsupported webhook version", errs.ErrInvalid)
	}
	if env.TruncatedAlerts < 0 {
		return nil, fmt.Errorf("%w: truncatedAlerts must be non-negative", errs.ErrInvalid)
	}
	if len(env.Alerts) > maxBatchItems {
		return nil, fmt.Errorf("%w: batch exceeds %d items", errs.ErrInvalid, maxBatchItems)
	}
	if binding.DomainID == "" || binding.OriginID == "" {
		return nil, errs.ErrInvalid
	}
	now := u.now().UTC()
	partition := "origin:" + binding.OriginID
	res := &Result{}
	var quarantineEntries []QuarantineEntry
	reasonCounts := map[string]uint64{}
	for i, raw := range env.Alerts {
		item := ParseAlert(raw, i, binding, now)
		switch item.Kind {
		case ItemQuarantine:
			res.Received++
			res.Quarantined++
			if item.Quarantine != nil {
				quarantineEntries = append(quarantineEntries, *item.Quarantine)
				reasonCounts[item.Quarantine.Reason]++
			}
		case ItemBusiness:
			outcome, err := u.applyBusinessWithRetry(ctx, binding, item.Business)
			if err != nil {
				return nil, err
			}
			res.Received++
			switch outcome {
			case "created":
				res.Created++
			case "reopened":
				res.Reopened++
			case "resolved":
				res.Resolved++
			case "duplicate":
				res.Duplicate++
			case "stale":
				res.Stale++
			}
		case ItemControl:
			if err := u.applyControlWithRetry(ctx, binding, item.Control); err != nil {
				return nil, err
			}
			res.Received++
			res.Control++
		}
	}
	if len(quarantineEntries) > 0 || env.TruncatedAlerts > 0 {
		scope := binding.Scope()
		if err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
			if len(quarantineEntries) > 0 {
				if err := u.repo.AppendQuarantine(txCtx, scope, partition, quarantineEntries, reasonCounts, 100, now); err != nil {
					return err
				}
			}
			if env.TruncatedAlerts > 0 {
				if err := u.repo.RecordIngestGap(txCtx, scope, partition, env.TruncatedAlerts, now); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (u *Usecase) applyBusinessWithRetry(ctx context.Context, binding SourceBinding, cmd *BusinessCommand) (string, error) {
	var lastErr error
	for attempt := 0; attempt < defaultMaxRetries; attempt++ {
		var outcome string
		err := u.repo.Transaction(ctx, func(ctx context.Context) error {
			o, err := u.applyBusinessTx(ctx, binding, cmd)
			if err == nil {
				outcome = o
			}
			return err
		})
		if err == nil {
			u.wakeScope(binding.Scope())
			return outcome, nil
		}
		if !errors.Is(err, errs.ErrConflict) {
			return "", err
		}
		lastErr = err
	}
	return "", lastErr
}

func (u *Usecase) applyControlWithRetry(ctx context.Context, binding SourceBinding, cmd *ControlCommand) error {
	var lastErr error
	for attempt := 0; attempt < defaultMaxRetries; attempt++ {
		err := u.repo.Transaction(ctx, func(ctx context.Context) error {
			return u.applyControlTx(ctx, binding, cmd)
		})
		if err == nil {
			u.wakeScope(binding.Scope())
			return nil
		}
		if !errors.Is(err, errs.ErrConflict) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

func (u *Usecase) applyBusinessTx(ctx context.Context, binding SourceBinding, cmd *BusinessCommand) (string, error) {
	scope := binding.Scope()
	now := u.now().UTC()
	head, created, err := u.repo.LockSignalHead(ctx, scope, cmd.SignalKey, model.SignalHead{
		Scope: scope, SignalKey: cmd.SignalKey, OriginID: binding.OriginID, ClusterUID: cmd.ClusterUID, RowVersion: 1,
	})
	if err != nil {
		return "", err
	}
	ep, err := u.repo.GetEpisodeByKey(ctx, scope, cmd.EpisodeKey)
	if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return "", err
	}
	if errors.Is(err, errs.ErrNotFound) {
		ep = nil
	}
	startSec := cmd.Start.Unix()
	startNsec := int32(cmd.Start.Nanosecond())

	if cmd.Status == "firing" {
		if ep == nil {
			if created || (head.CurrentEpisodeID == nil && head.LatestStartSec == 0) {
				newEp := buildEpisode(cmd, now, model.EpisodeStateFiring, true, false)
				if err := u.repo.CreateEpisode(ctx, newEp); err != nil {
					return "", err
				}
				if err := u.finishNewFiring(ctx, binding, cmd, newEp, head, startSec, startNsec, now); err != nil {
					return "", err
				}
				return "created", nil
			}
			cmp := compareStart(startSec, startNsec, head.LatestStartSec, head.LatestStartNsec)
			if cmp > 0 {
				if err := u.supersedeCurrent(ctx, head); err != nil {
					return "", err
				}
				newEp := buildEpisode(cmd, now, model.EpisodeStateFiring, true, false)
				if err := u.repo.CreateEpisode(ctx, newEp); err != nil {
					return "", err
				}
				if err := u.finishNewFiring(ctx, binding, cmd, newEp, head, startSec, startNsec, now); err != nil {
					return "", err
				}
				return "reopened", nil
			}
			if cmp == 0 {
				return "duplicate", nil
			}
			return "stale", nil
		}
		isCurrent := head.CurrentEpisodeID != nil && *head.CurrentEpisodeID == ep.ID
		cmp := compareStart(startSec, startNsec, head.LatestStartSec, head.LatestStartNsec)
		if cmp < 0 {
			if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
				"late_count": ep.LateCount + 1,
			}); err != nil {
				return "", err
			}
			return "stale", nil
		}
		if ep.State == model.EpisodeStateResolved || ep.State == model.EpisodeStateSupersededUnverified {
			if isCurrent || cmp == 0 {
				if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
					"observed_count":   ep.ObservedCount + 1,
					"duplicate_count":  ep.DuplicateCount + 1,
					"last_observed_at": now,
				}); err != nil {
					return "", err
				}
				return "duplicate", nil
			}
			if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{"late_count": ep.LateCount + 1}); err != nil {
				return "", err
			}
			return "stale", nil
		}
		if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
			"observed_count":   ep.ObservedCount + 1,
			"duplicate_count":  ep.DuplicateCount + 1,
			"last_observed_at": now,
		}); err != nil {
			return "", err
		}
		return "duplicate", nil
	}

	// resolved
	if ep == nil {
		if created || (head.CurrentEpisodeID == nil && head.LatestStartSec == 0) {
			newEp := buildEpisode(cmd, now, model.EpisodeStateResolved, false, true)
			if err := u.repo.CreateEpisode(ctx, newEp); err != nil {
				return "", err
			}
			if err := u.updateHead(ctx, head, startSec, startNsec, newEp.ID, nil); err != nil {
				return "", err
			}
			return "resolved", nil
		}
		cmp := compareStart(startSec, startNsec, head.LatestStartSec, head.LatestStartNsec)
		if cmp > 0 {
			if err := u.supersedeCurrent(ctx, head); err != nil {
				return "", err
			}
			newEp := buildEpisode(cmd, now, model.EpisodeStateResolved, false, true)
			if err := u.repo.CreateEpisode(ctx, newEp); err != nil {
				return "", err
			}
			if err := u.updateHead(ctx, head, startSec, startNsec, newEp.ID, nil); err != nil {
				return "", err
			}
			return "resolved", nil
		}
		if cmp == 0 {
			return "duplicate", nil
		}
		// Historical resolved placeholder: record it without moving the head.
		newEp := buildEpisode(cmd, now, model.EpisodeStateResolved, false, true)
		if err := u.repo.CreateEpisode(ctx, newEp); err != nil {
			return "", err
		}
		return "resolved", nil
	}
	isCurrent := head.CurrentEpisodeID != nil && *head.CurrentEpisodeID == ep.ID
	cmp := compareStart(startSec, startNsec, head.LatestStartSec, head.LatestStartNsec)
	if cmp < 0 {
		if ep.State == model.EpisodeStateResolved {
			if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{"late_count": ep.LateCount + 1}); err != nil {
				return "", err
			}
			return "stale", nil
		}
		if err := u.resolveEpisode(ctx, ep, cmd, now); err != nil {
			return "", err
		}
		return "resolved", nil
	}
	if ep.State == model.EpisodeStateResolved {
		if isCurrent || cmp == 0 {
			if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
				"observed_count":   ep.ObservedCount + 1,
				"duplicate_count":  ep.DuplicateCount + 1,
				"last_observed_at": now,
			}); err != nil {
				return "", err
			}
			return "duplicate", nil
		}
		if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{"late_count": ep.LateCount + 1}); err != nil {
			return "", err
		}
		return "stale", nil
	}
	if err := u.resolveEpisode(ctx, ep, cmd, now); err != nil {
		return "", err
	}
	if err := u.applyFormalResolve(ctx, binding, cmd, ep, now, isCurrent); err != nil {
		return "", err
	}
	return "resolved", nil
}

func (u *Usecase) resolveEpisode(ctx context.Context, ep *model.Episode, cmd *BusinessCommand, now time.Time) error {
	endSec := cmd.End.Unix()
	endNsec := int32(cmd.End.Nanosecond())
	return u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
		"state":            model.EpisodeStateResolved,
		"resolved_seen":    true,
		"end_sec":          endSec,
		"end_nsec":         endNsec,
		"end_estimated":    cmd.EndEstimated,
		"last_observed_at": now,
		"observed_count":   ep.ObservedCount + 1,
	})
}

func (u *Usecase) supersedeCurrent(ctx context.Context, head *model.SignalHead) error {
	if head.CurrentEpisodeID == nil {
		return nil
	}
	old, err := u.repo.GetEpisodeByID(ctx, *head.CurrentEpisodeID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil
		}
		return err
	}
	if old.State == model.EpisodeStateResolved || old.State == model.EpisodeStateSupersededUnverified {
		return nil
	}
	return u.repo.UpdateEpisode(ctx, old.ID, old.RowVersion, map[string]any{
		"state":      model.EpisodeStateSupersededUnverified,
		"superseded": true,
		"gap_reason": "new_round_without_recovery",
	})
}

func (u *Usecase) finishNewFiring(ctx context.Context, binding SourceBinding, cmd *BusinessCommand, ep *model.Episode, head *model.SignalHead, startSec int64, startNsec int32, now time.Time) error {
	var incidentID *uint64
	if u.activeWrites(binding) {
		inc, err := u.syncMirrorIncident(ctx, binding, cmd, ep, now)
		if err != nil {
			return err
		}
		if err := u.repo.UpdateEpisode(ctx, ep.ID, ep.RowVersion, map[string]any{
			"instance_id": inc.ID,
		}); err != nil {
			return err
		}
		ep.InstanceID = &inc.ID
		id := inc.ID
		incidentID = &id
	}
	if err := u.updateHead(ctx, head, startSec, startNsec, ep.ID, incidentID); err != nil {
		return err
	}
	return u.createObserveTask(ctx, binding, ep, now)
}

func (u *Usecase) syncMirrorIncident(ctx context.Context, binding SourceBinding, cmd *BusinessCommand, ep *model.Episode, now time.Time) (*model.Incident, error) {
	existing, err := u.repo.GetMirrorIncidentByDedupeKey(ctx, cmd.DedupeKey())
	if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return nil, err
	}
	if existing != nil {
		if existing.SourceType != model.IncidentSourceMirror {
			return nil, fmt.Errorf("%w: dedupe key belongs to source %q", errs.ErrForbidden, existing.SourceType)
		}
		wasResolved := existing.Status == model.IncidentStatusResolved
		refresh := MirrorIncidentRefresh{
			Title: cmd.Title, Rule: mirrorRuleKey(cmd.RuleName), RuleName: mirrorRuleName(cmd.DisplayName, cmd.RuleName),
			Severity: cmd.Severity, Summary: cmd.Summary, Description: cmd.Description,
			LabelsJSON: encodeMapJSON(cmd.FullLabels), AnnotationsJSON: encodeMapJSON(cmd.FullAnnotations),
			RunbookURL: cmd.RunbookURL, FiredAt: cmd.Start,
		}
		if err := u.repo.ReopenMirrorIncident(ctx, existing.ID, refresh, now); err != nil {
			return nil, err
		}
		eventType := model.EventTypeFiring
		if wasResolved {
			eventType = model.EventTypeReopened
		}
		if err := u.createMirrorEvent(ctx, existing.ID, ep, eventType, model.StatusOpen, cmd.Start, cmd.Title, cmd.Severity, cmd, now); err != nil {
			return nil, err
		}
		existing.Status = model.StatusOpen
		existing.AcknowledgedAt = nil
		existing.AcknowledgedBy = nil
		existing.SilencedUntil = nil
		existing.ResolvedAt = nil
		existing.ResolvedBy = nil
		existing.LastFiredAt = cmd.Start
		existing.EventCount++
		return existing, nil
	}
	domainID := strings.TrimSpace(binding.DomainID)
	if domainID == "" {
		domainID = "default"
	}
	inc := &model.Incident{
		Title:           cmd.Title,
		Scope:           model.RuleScopeGlobal,
		ScopeType:       model.RuleScopeGlobal,
		DomainID:        domainID,
		Rule:            mirrorRuleKey(cmd.RuleName),
		RuleName:        mirrorRuleName(cmd.DisplayName, cmd.RuleName),
		Severity:        cmd.Severity,
		Status:          model.StatusOpen,
		Summary:         cmd.Summary,
		Description:     cmd.Description,
		DedupeKey:       cmd.DedupeKey(),
		LabelsJSON:      encodeMapJSON(cmd.FullLabels),
		AnnotationsJSON: encodeMapJSON(cmd.FullAnnotations),
		RunbookURL:      cmd.RunbookURL,
		EventCount:      1,
		FirstFiredAt:    cmd.Start,
		LastFiredAt:     cmd.Start,
		SourceType:      model.IncidentSourceMirror,
	}
	if err := u.repo.CreateMirrorIncident(ctx, inc); err != nil {
		return nil, err
	}
	if err := u.createMirrorEvent(ctx, inc.ID, ep, model.EventTypeFiring, model.StatusOpen, cmd.Start, cmd.Title, cmd.Severity, cmd, now); err != nil {
		return nil, err
	}
	return inc, nil
}

func (u *Usecase) createMirrorEvent(ctx context.Context, incidentID uint64, ep *model.Episode, eventType, statusAfter string, occurredAt time.Time, title, severity string, cmd *BusinessCommand, now time.Time) error {
	if occurredAt.IsZero() {
		occurredAt = now
	}
	snapshot, err := json.Marshal(map[string]any{
		"source": "prometheus_external", "episode_key": ep.EpisodeKey,
		"labels": cmd.FullLabels,
	})
	if err != nil {
		snapshot = []byte("{}")
	}
	episodeID := ep.ID
	ev := &model.Event{
		IncidentID:   incidentID,
		EpisodeID:    &episodeID,
		EventType:    eventType,
		StatusAfter:  statusAfter,
		Severity:     severity,
		Title:        title,
		ActorType:    model.ActorTypeSystem,
		SnapshotJSON: string(snapshot),
		OccurredAt:   occurredAt,
	}
	if err := u.repo.CreateMirrorEvent(ctx, ev); err != nil {
		return err
	}
	dbx.AfterCommit(ctx, func() {
		prom.IncAlertEvent(ev.EventType, ev.Severity, model.IncidentSourceMirror)
	})
	return nil
}

func (u *Usecase) applyFormalResolve(ctx context.Context, binding SourceBinding, cmd *BusinessCommand, ep *model.Episode, now time.Time, isCurrent bool) error {
	if !u.activeWrites(binding) || !isCurrent || ep.InstanceID == nil {
		return nil
	}
	if err := u.repo.ResolveMirrorIncident(ctx, *ep.InstanceID, cmd.End, now); err != nil {
		return err
	}
	return u.createMirrorEvent(ctx, *ep.InstanceID, ep, model.EventTypeResolved, model.StatusResolved, cmd.End, cmd.Title, cmd.Severity, cmd, now)
}

func (u *Usecase) updateHead(ctx context.Context, head *model.SignalHead, startSec int64, startNsec int32, episodeID uint64, incidentID *uint64) error {
	fields := map[string]any{
		"latest_start_sec":   startSec,
		"latest_start_nsec":  startNsec,
		"current_episode_id": episodeID,
	}
	if incidentID != nil {
		fields["incident_id"] = *incidentID
	}
	return u.repo.UpdateSignalHead(ctx, head.ID, head.RowVersion, fields)
}

func (u *Usecase) createObserveTask(ctx context.Context, binding SourceBinding, ep *model.Episode, now time.Time) error {
	payload, _ := json.Marshal(map[string]any{"episode_id": ep.ID, "signal_key": ep.SignalKey})
	kind := model.TaskKindShadowObserve
	if u.activeWrites(binding) {
		kind = model.TaskKindMirrorResolve
	}
	_, err := u.repo.CreateTaskIfAbsent(ctx, &model.Task{
		Scope: ep.Scope, Kind: kind,
		OperationKey: "episode:" + ep.EpisodeKey,
		PayloadJSON:  string(payload),
		State:        model.TaskStatePending,
		NotBefore:    now,
	})
	return err
}

func mirrorRuleKey(alertName string) string {
	const prefix = "prometheus:"
	name := alertName
	if truncateRunes(prefix+name, 128) == prefix+name {
		return prefix + name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := ":" + hex.EncodeToString(sum[:8])
	keep := 128 - len(prefix) - len(suffix)
	if keep < 1 {
		keep = 1
	}
	return prefix + truncateRunes(name, keep) + suffix
}

func mirrorRuleName(displayName, alertName string) string {
	name := firstNonEmpty(displayName, alertName)
	return truncateRunes(name, 128)
}

func encodeMapJSON(values map[string]string) string {
	if values == nil {
		return "{}"
	}
	b, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func buildEpisode(cmd *BusinessCommand, now time.Time, state string, firingSeen, resolvedSeen bool) *model.Episode {
	flags := cmd.QualityFlags
	flagsJSON := "[]"
	if len(flags) > 0 {
		if b, err := json.Marshal(flags); err == nil {
			flagsJSON = string(b)
		}
	}
	ep := &model.Episode{
		Scope: cmd.Scope, EpisodeKey: cmd.EpisodeKey, SignalKey: cmd.SignalKey,
		OriginID: cmd.OriginID, ClusterUID: cmd.ClusterUID,
		RuleName: cmd.RuleName, DisplayName: cmd.DisplayName,
		RawSeverity: cmd.RawSeverity, Severity: cmd.Severity, RawLevel: cmd.RawLevel,
		LevelConflict: cmd.LevelConflict, QualityFlagsJSON: flagsJSON,
		Actionable: cmd.Actionable, ContextOnly: cmd.ContextOnly,
		Category: cmd.Category, SignalDim: cmd.SignalDim,
		Title: cmd.Title, Summary: cmd.Summary, Description: cmd.Description, RunbookURL: cmd.RunbookURL,
		StartSec: cmd.Start.Unix(), StartNsec: int32(cmd.Start.Nanosecond()),
		EndEstimated:   cmd.EndEstimated,
		LastObservedAt: now.UTC(), ObservedCount: 1,
		State: state, FiringSeen: firingSeen, ResolvedSeen: resolvedSeen,
		MappingVersion: cmd.MappingVersion, PolicyVersion: cmd.PolicyVersion,
		RowVersion: 1,
	}
	if resolvedSeen {
		endSec := cmd.End.Unix()
		endNsec := int32(cmd.End.Nanosecond())
		ep.EndSec = &endSec
		ep.EndNsec = &endNsec
	}
	return ep
}

func (u *Usecase) applyControlTx(ctx context.Context, binding SourceBinding, cmd *ControlCommand) error {
	scope := binding.Scope()
	now := u.now().UTC()
	row, created, err := u.repo.LockControlSignal(ctx, scope, binding.OriginID, cmd.SignalKey, model.ControlSignal{
		Scope: scope, OriginID: binding.OriginID, SignalKey: cmd.SignalKey,
		ClusterUID: cmd.ClusterUID, RuleName: cmd.RuleName, ControlType: cmd.ControlType,
		FirstObservedAt: now, LastObservedAt: now, ObservedCount: 1,
		MappingVersion: cmd.MappingVersion, RawLevel: cmd.RawLevel,
		QualityFlagsJSON: flagsJSON(cmd.QualityFlags), RowVersion: 1,
	})
	if err != nil {
		return err
	}
	startSec := cmd.Start.Unix()
	startNsec := int32(cmd.Start.Nanosecond())
	base := map[string]any{
		"cluster_uid": cmd.ClusterUID, "rule_name": cmd.RuleName, "control_type": cmd.ControlType,
		"mapping_version": cmd.MappingVersion, "raw_level": cmd.RawLevel,
		"quality_flags_json": flagsJSON(cmd.QualityFlags),
	}
	if created {
		fields := cloneMap(base)
		fields["state"] = cmd.Status
		fields["current_episode_key"] = cmd.EpisodeKey
		fields["current_start_sec"] = startSec
		fields["current_start_nsec"] = startNsec
		if cmd.Status == model.ControlStateResolved {
			fields["current_end_sec"] = cmd.End.Unix()
			fields["current_end_nsec"] = int32(cmd.End.Nanosecond())
			fields["end_estimated"] = cmd.EndEstimated
		}
		fields["first_observed_at"] = now
		fields["last_observed_at"] = now
		fields["observed_count"] = uint64(1)
		return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
	}
	cmp := compareStart(startSec, startNsec, row.CurrentStartSec, row.CurrentStartNsec)
	fields := cloneMap(base)
	if cmp > 0 {
		fields["state"] = cmd.Status
		fields["current_episode_key"] = cmd.EpisodeKey
		fields["current_start_sec"] = startSec
		fields["current_start_nsec"] = startNsec
		fields["current_end_sec"] = nil
		fields["current_end_nsec"] = nil
		fields["end_estimated"] = false
		if cmd.Status == model.ControlStateResolved {
			fields["current_end_sec"] = cmd.End.Unix()
			fields["current_end_nsec"] = int32(cmd.End.Nanosecond())
			fields["end_estimated"] = cmd.EndEstimated
		}
		fields["last_observed_at"] = now
		fields["observed_count"] = row.ObservedCount + 1
		return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
	}
	if cmp < 0 {
		fields["late_count"] = row.LateCount + 1
		fields["last_late_at"] = now
		return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
	}
	// Same round as the current control state.
	if cmd.Status == model.ControlStateFiring {
		if row.State == model.ControlStateResolved {
			fields["duplicate_count"] = row.DuplicateCount + 1
		} else {
			fields["observed_count"] = row.ObservedCount + 1
			fields["duplicate_count"] = row.DuplicateCount + 1
			fields["last_observed_at"] = now
		}
		return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
	}
	if row.State == model.ControlStateResolved {
		fields["duplicate_count"] = row.DuplicateCount + 1
		return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
	}
	fields["state"] = model.ControlStateResolved
	fields["current_end_sec"] = cmd.End.Unix()
	fields["current_end_nsec"] = int32(cmd.End.Nanosecond())
	fields["end_estimated"] = cmd.EndEstimated
	fields["last_observed_at"] = now
	fields["observed_count"] = row.ObservedCount + 1
	return u.repo.UpdateControlSignal(ctx, row.ID, row.RowVersion, fields)
}

func compareStart(sec int64, nsec int32, otherSec int64, otherNsec int32) int {
	if sec < otherSec || (sec == otherSec && nsec < otherNsec) {
		return -1
	}
	if sec > otherSec || (sec == otherSec && nsec > otherNsec) {
		return 1
	}
	return 0
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+4)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func flagsJSON(flags []string) string {
	if len(flags) == 0 {
		return "[]"
	}
	b, err := json.Marshal(flags)
	if err != nil {
		return "[]"
	}
	return string(b)
}
