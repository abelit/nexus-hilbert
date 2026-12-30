package cases

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

const (
	defaultBatch = 50
	defaultTick  = 15 * time.Second
	maxMembers   = 200
)

// Repo is the persistence contract for the M3 case builder.
type Repo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	ListEpisodesPendingCase(ctx context.Context, afterID uint64, limit int) ([]model.Episode, error)
	GetEpisodeForCase(ctx context.Context, id uint64) (*model.Episode, error)
	GetIncidentForCase(ctx context.Context, id uint64) (*model.Incident, error)
	ListCandidateCases(ctx context.Context, scope, partitionKey, anchor, family string, at time.Time, limit int) ([]model.Case, error)
	FindRecurringCase(ctx context.Context, scope, partitionKey, anchor, family string, since time.Time) (*model.Case, error)
	CreateCase(ctx context.Context, c *model.Case) error
	GetCaseByID(ctx context.Context, id uint64) (*model.Case, error)
	UpdateCase(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	AssignEpisodeCase(ctx context.Context, episodeID, caseID uint64) error
	SupersedeCaseReports(ctx context.Context, caseID uint64, at time.Time, reason string) error
	NextCaseEventSeq(ctx context.Context, caseID uint64) (int, error)
	CreateCaseEvent(ctx context.Context, ev *model.CaseEvent) error
}

// BuilderOptions configures the default-off case builder.
type BuilderOptions struct {
	BatchSize int
	Tick      time.Duration
	Log       *slog.Logger
	// StrategyResolver fixes the M4 investigation strategy when a case is
	// first created. Nil defaults to legacy.
	StrategyResolver func(family string) string
}

// Builder creates/extends fault cases from eligible firing episodes. It is
// deliberately conservative: ambiguous candidate sets create an independent
// case rather than guessing, and unsupported anchors stay independent.
type Builder struct {
	repo             Repo
	batchSize        int
	tick             time.Duration
	log              *slog.Logger
	strategyResolver func(string) string
}

func NewBuilder(repo Repo, opts BuilderOptions) *Builder {
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultBatch
	}
	if opts.Tick <= 0 {
		opts.Tick = defaultTick
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Builder{repo: repo, batchSize: opts.BatchSize, tick: opts.Tick, log: opts.Log, strategyResolver: opts.StrategyResolver}
}

func (b *Builder) Loop(ctx context.Context) error {
	if b == nil || b.repo == nil {
		return nil
	}
	ticker := time.NewTicker(b.tick)
	defer ticker.Stop()
	if _, err := b.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		b.log.Warn("case builder scan failed", slog.Any("err", err))
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := b.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				b.log.Warn("case builder scan failed", slog.Any("err", err))
			}
		}
	}
}

func (b *Builder) RunOnce(ctx context.Context) (int, error) {
	if b == nil || b.repo == nil {
		return 0, nil
	}
	processed := 0
	for processed < b.batchSize {
		eps, err := b.repo.ListEpisodesPendingCase(ctx, 0, b.batchSize-processed)
		if err != nil {
			return processed, err
		}
		if len(eps) == 0 {
			break
		}
		progressed := 0
		for i := range eps {
			ok, err := b.assignEpisode(ctx, &eps[i])
			if err != nil {
				return processed, err
			}
			if ok {
				processed++
				progressed++
			}
		}
		if progressed == 0 {
			break
		}
	}
	return processed, nil
}

func (b *Builder) assignEpisode(ctx context.Context, ep *model.Episode) (bool, error) {
	if ep == nil || ep.ID == 0 || ep.ContextOnly || ep.State != model.EpisodeStateFiring {
		return false, nil
	}
	assigned := false
	err := b.repo.Transaction(ctx, func(txCtx context.Context) error {
		current, err := b.repo.GetEpisodeForCase(txCtx, ep.ID)
		if err != nil {
			return err
		}
		if current.CaseID != nil {
			return nil
		}
		var inc *model.Incident
		if current.InstanceID != nil && *current.InstanceID > 0 {
			inc, err = b.repo.GetIncidentForCase(txCtx, *current.InstanceID)
			if err != nil && !errors.Is(err, errs.ErrNotFound) {
				return err
			}
		}
		partition, anchor := partitionAndAnchor(current, inc)
		family := faultFamily(current.RuleName)
		at := time.Unix(current.StartSec, int64(current.StartNsec)).UTC()
		suggestion := priorityForEpisode(current)

		// Recurrence during observation/pending-close returns to the original
		// case, preserving ownership, and reopens the observation window.
		recurring, recErr := b.repo.FindRecurringCase(txCtx, current.Scope, partition, anchor, family, at.Add(-5*time.Minute))
		if recErr != nil && !errors.Is(recErr, errs.ErrNotFound) {
			return recErr
		}
		if recurring != nil {
			newStatus := model.CaseStatusOpen
			if recurring.OwnerUserID != nil {
				newStatus = model.CaseStatusAcknowledged
			}
			sev := maxSeverity(recurring.PeakSeverity, current.Severity)
			priority := moreUrgent(recurring.Priority, suggestion.priority)
			strategy := recurring.InvestigationStrategy
			if strategy == "" {
				strategy = b.strategyFor(family)
			}
			if err := b.repo.UpdateCase(txCtx, recurring.ID, recurring.RowVersion, map[string]any{
				"status": newStatus, "member_count": recurring.MemberCount + 1,
				"analysis_version":       nextAnalysisVersion(recurring),
				"investigation_strategy": strategy,
				"max_active_severity":    maxSeverity(recurring.MaxActiveSeverity, current.Severity),
				"peak_severity":          sev, "priority": priority,
				"peak_priority":           moreUrgent(recurring.PeakPriority, suggestion.priority),
				"priority_pending_review": recurring.PriorityPendingReview || suggestion.pending,
				"recovered_at":            nil, "observation_until": nil, "last_changed_at": at,
			}); err != nil {
				return err
			}
			if err := b.repo.SupersedeCaseReports(txCtx, recurring.ID, at, "recurrence"); err != nil {
				return err
			}
			if err := b.repo.AssignEpisodeCase(txCtx, current.ID, recurring.ID); err != nil {
				return err
			}
			if err := b.appendEvent(txCtx, current.Scope, recurring.ID, model.CaseEventStatus, map[string]any{
				"from_status": recurring.Status, "to_status": newStatus, "reason": "recurrence_in_observation_window",
			}, at); err != nil {
				return err
			}
			if err := b.appendEvent(txCtx, current.Scope, recurring.ID, model.CaseEventMemberJoined, map[string]any{
				"episode_id": current.ID, "signal_key": current.SignalKey, "rule": current.RuleName,
				"severity": current.Severity, "reason": "recurrence_in_observation_window",
			}, at); err != nil {
				return err
			}
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("recurrence") })
			assigned = true
			return nil
		}

		candidates, err := b.repo.ListCandidateCases(txCtx, current.Scope, partition, anchor, family, at, 50)
		if err != nil {
			return err
		}
		if len(candidates) == 1 && candidates[0].MemberCount < maxMembers {
			c := candidates[0]
			sev := maxSeverity(c.PeakSeverity, current.Severity)
			priority := moreUrgent(c.Priority, suggestion.priority)
			strategy := c.InvestigationStrategy
			if strategy == "" {
				strategy = b.strategyFor(family)
			}
			fields := map[string]any{
				"member_count":            c.MemberCount + 1,
				"investigation_strategy":  strategy,
				"max_active_severity":     maxSeverity(c.MaxActiveSeverity, current.Severity),
				"peak_severity":           sev,
				"priority":                priority,
				"peak_priority":           moreUrgent(c.PeakPriority, suggestion.priority),
				"priority_pending_review": c.PriorityPendingReview || suggestion.pending,
				"last_changed_at":         at,
			}
			if err := b.repo.UpdateCase(txCtx, c.ID, c.RowVersion, fields); err != nil {
				return err
			}
			if err := b.repo.AssignEpisodeCase(txCtx, current.ID, c.ID); err != nil {
				return err
			}
			if err := b.appendEvent(txCtx, current.Scope, c.ID, model.CaseEventMemberJoined, map[string]any{
				"episode_id": current.ID, "signal_key": current.SignalKey, "rule": current.RuleName,
				"severity": current.Severity, "reason": "single_matching_candidate",
			}, at); err != nil {
				return err
			}
			if priority != c.Priority {
				if err := b.appendEvent(txCtx, current.Scope, c.ID, model.CaseEventPriority, map[string]any{
					"from": c.Priority, "to": priority, "reason": "member_severity",
				}, at); err != nil {
					return err
				}
			}
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("joined") })
			assigned = true
			return nil
		}
		decision := map[string]any{
			"strategy": "single_or_independent", "candidate_count": len(candidates),
			"candidate_ids": candidateIDs(candidates), "partition": partition, "anchor": anchor, "fault_family": family,
			"reason": candidateReason(len(candidates)),
		}
		decisionJSON, _ := json.Marshal(decision)
		newCase := &model.Case{
			Scope: current.Scope, PartitionKey: partition, Anchor: anchor, FaultFamily: family, AnalysisVersion: 1,
			InvestigationStrategy: b.strategyFor(family),
			MaxActiveSeverity:     current.Severity, PeakSeverity: current.Severity,
			Priority: suggestion.priority, PeakPriority: suggestion.priority,
			PriorityPendingReview: suggestion.pending || len(candidates) > 1,
			DecisionJSON:          string(decisionJSON), Status: model.CaseStatusOpen, MemberCount: 1,
			StartedAt: at, FirstMemberAt: at, LastChangedAt: at, RowVersion: 1,
		}
		if err := b.repo.CreateCase(txCtx, newCase); err != nil {
			return err
		}
		if err := b.repo.AssignEpisodeCase(txCtx, current.ID, newCase.ID); err != nil {
			return err
		}
		if err := b.appendEvent(txCtx, current.Scope, newCase.ID, model.CaseEventCreated, map[string]any{
			"episode_id": current.ID, "priority": suggestion.priority, "pending_review": newCase.PriorityPendingReview,
		}, at); err != nil {
			return err
		}
		if err := b.appendEvent(txCtx, current.Scope, newCase.ID, model.CaseEventMemberJoined, map[string]any{
			"episode_id": current.ID, "signal_key": current.SignalKey, "rule": current.RuleName, "severity": current.Severity,
		}, at); err != nil {
			return err
		}
		dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("created") })
		assigned = true
		return nil
	})
	return assigned, err
}

func (b *Builder) appendEvent(ctx context.Context, scope string, caseID uint64, eventType string, payload map[string]any, at time.Time) error {
	seq, err := b.repo.NextCaseEventSeq(ctx, caseID)
	if err != nil {
		return err
	}
	blob, _ := json.Marshal(payload)
	return b.repo.CreateCaseEvent(ctx, &model.CaseEvent{
		Scope: scope, CaseID: caseID, Seq: seq, EventType: eventType,
		ActorType: model.ActorTypeSystem, PayloadJSON: string(blob), OccurredAt: at,
	})
}

type priorityDecision struct {
	priority string
	pending  bool
}

func priorityForEpisode(ep *model.Episode) priorityDecision {
	if ep.ContextOnly || ep.Severity == string(notify.SeverityInfo) {
		return priorityDecision{priority: model.CasePriorityP4}
	}
	switch ep.Severity {
	case string(notify.SeverityDisaster), string(notify.SeverityCritical):
		return priorityDecision{priority: model.CasePriorityP2, pending: true}
	case string(notify.SeverityImportant), string(notify.SeverityWarning):
		return priorityDecision{priority: model.CasePriorityP3, pending: true}
	default:
		return priorityDecision{priority: model.CasePriorityP3, pending: true}
	}
}

func priorityRank(p string) int {
	switch p {
	case model.CasePriorityP0:
		return 0
	case model.CasePriorityP1:
		return 1
	case model.CasePriorityP2:
		return 2
	case model.CasePriorityP3:
		return 3
	case model.CasePriorityP4:
		return 4
	default:
		return 3
	}
}

func moreUrgent(a, b string) string {
	if priorityRank(a) <= priorityRank(b) {
		return a
	}
	return b
}

func maxSeverity(a, b string) string {
	ra, oka := notify.SeverityRank(a)
	rb, okb := notify.SeverityRank(b)
	if !oka {
		return b
	}
	if !okb {
		return a
	}
	if rb > ra {
		return b
	}
	return a
}

func partitionAndAnchor(ep *model.Episode, inc *model.Incident) (string, string) {
	labels := map[string]string{}
	if inc != nil && strings.TrimSpace(inc.LabelsJSON) != "" {
		_ = json.Unmarshal([]byte(inc.LabelsJSON), &labels)
	}
	env := strings.TrimSpace(labels["environment"])
	cluster := strings.TrimSpace(ep.ClusterUID)
	if cluster == "" {
		cluster = strings.TrimSpace(labels["cluster_uid"])
	}
	if cluster == "" {
		cluster = strings.TrimSpace(labels["cluster"])
	}
	partition := ep.Scope + "|" + env + "|" + cluster
	anchor := ""
	if inc != nil && inc.DeviceID != nil && *inc.DeviceID > 0 {
		anchor = "device:" + uintString(*inc.DeviceID)
	} else if cluster != "" {
		anchor = "cluster:" + cluster
	} else if ep.InstanceID != nil && *ep.InstanceID > 0 {
		anchor = "instance:" + uintString(*ep.InstanceID)
	} else {
		anchor = "signal:" + ep.SignalKey
	}
	return partition, anchor
}

func uintString(v uint64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// FaultFamilyForRule exposes the canonical fault-family mapping for strategy
// routing outside the case builder.
func FaultFamilyForRule(rule string) string { return faultFamily(rule) }

func (b *Builder) strategyFor(family string) string {
	if b != nil && b.strategyResolver != nil {
		if s := strings.ToLower(strings.TrimSpace(b.strategyResolver(family))); s == "legacy" || s == "observe" || s == "case" {
			return s
		}
	}
	return "legacy"
}

func faultFamily(rule string) string {
	r := strings.ToLower(strings.TrimSpace(rule))
	switch {
	case strings.Contains(r, "disk") || strings.Contains(r, "filesystem"):
		return "disk"
	case strings.Contains(r, "cpu") || strings.Contains(r, "load"):
		return "cpu"
	case strings.Contains(r, "mem") || strings.Contains(r, "swap"):
		return "memory"
	case strings.Contains(r, "cert"):
		return "certificate"
	case strings.Contains(r, "network") || strings.Contains(r, "tcp") || strings.Contains(r, "interface"):
		return "network"
	case strings.Contains(r, "pod") || strings.Contains(r, "container"):
		return "pod"
	case strings.Contains(r, "node") || strings.Contains(r, "kube"):
		return "node"
	case strings.Contains(r, "mysql") || strings.Contains(r, "db") || strings.Contains(r, "database"):
		return "database"
	default:
		return "rule:" + r
	}
}

func candidateIDs(candidates []model.Case) []uint64 {
	out := make([]uint64, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.ID)
	}
	return out
}

func candidateReason(n int) string {
	switch {
	case n == 0:
		return "no_candidate"
	case n == 1:
		return "single_candidate"
	default:
		return "ambiguous_candidates"
	}
}
