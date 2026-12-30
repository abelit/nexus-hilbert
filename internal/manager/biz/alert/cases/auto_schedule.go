package cases

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	autoP2Delay      = 30 * time.Second
	autoP3Delay      = 15 * time.Minute
	autoHourlyLimit  = 2
	defaultAutoBatch = 20
	defaultAutoTick  = 30 * time.Second
)

func autoInvestigationDueAt(c *model.Case) (time.Time, bool) {
	if c == nil {
		return time.Time{}, false
	}
	base := c.FirstMemberAt
	if base.IsZero() {
		base = c.StartedAt
	}
	switch c.Priority {
	case model.CasePriorityP0, model.CasePriorityP1:
		return base, true
	case model.CasePriorityP2:
		return base.Add(autoP2Delay), true
	case model.CasePriorityP3:
		return base.Add(autoP3Delay), true
	default:
		// P4 is manual-only.
		return time.Time{}, false
	}
}

// AutoInvestigateOnce queues due automatic case investigations. It relies on
// the (case, analysis_version, run_no=0) unique constraint for cross-replica
// single-flight and enforces the per-case hourly cap.
func (u *Usecase) AutoInvestigateOnce(ctx context.Context, limit int) (int, error) {
	if u == nil || u.repo == nil || u.aiWorker == nil || !u.autoInvestigationEnabled {
		return 0, nil
	}
	if limit <= 0 || limit > defaultAutoBatch {
		limit = defaultAutoBatch
	}
	now := u.now().UTC()
	cases, err := u.repo.ListAutoInvestigationCandidates(ctx, limit*4)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	for i := range cases {
		c := &cases[i]
		if u.autoStrategyResolver != nil && strings.ToLower(strings.TrimSpace(u.autoStrategyResolver(c))) != "case" {
			continue
		}
		due, ok := autoInvestigationDueAt(c)
		if !ok || now.Before(due) {
			continue
		}
		members, err := u.repo.ListCaseMembers(ctx, c.ID)
		if err != nil {
			return dispatched, err
		}
		stillActive := false
		for j := range members {
			if members[j].State == model.EpisodeStateFiring {
				stillActive = true
				break
			}
		}
		if !stillActive {
			continue
		}
		count, err := u.repo.CountCaseAutoReportsSince(ctx, c.ID, now.Add(-time.Hour))
		if err != nil {
			return dispatched, err
		}
		if count >= autoHourlyLimit {
			continue
		}
		events, err := u.repo.ListCaseEvents(ctx, c.ID)
		if err != nil {
			return dispatched, err
		}
		resources, err := u.repo.ListCaseResourceMatches(ctx, c.ID)
		if err != nil {
			return dispatched, err
		}
		actor := ReportActor{Role: model.ActorTypeSystem, TenantID: scopeDomain(c.Scope)}
		_, err = u.queueAIReport(ctx, c, members, events, resources, actor, 0, model.CaseReportTriggerAutomatic, analysisVersionOf(c))
		if err != nil {
			if errors.Is(err, errs.ErrConflict) {
				continue
			}
			return dispatched, err
		}
		dispatched++
		if dispatched >= limit {
			break
		}
	}
	return dispatched, nil
}

// AutoScheduler periodically queues due automatic case investigations.
type AutoScheduler struct {
	uc    *Usecase
	tick  time.Duration
	limit int
	log   *slog.Logger
}

func NewAutoScheduler(uc *Usecase, tick time.Duration, limit int, log *slog.Logger) *AutoScheduler {
	if tick <= 0 {
		tick = defaultAutoTick
	}
	if limit <= 0 {
		limit = defaultAutoBatch
	}
	if log == nil {
		log = slog.Default()
	}
	return &AutoScheduler{uc: uc, tick: tick, limit: limit, log: log}
}

func (s *AutoScheduler) Loop(ctx context.Context) error {
	if s == nil || s.uc == nil {
		return nil
	}
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
	if _, err := s.uc.AutoInvestigateOnce(ctx, s.limit); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		s.log.Warn("case auto investigation scan failed", slog.Any("err", err))
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := s.uc.AutoInvestigateOnce(ctx, s.limit); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				s.log.Warn("case auto investigation scan failed", slog.Any("err", err))
			}
		}
	}
}
