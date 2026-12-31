package cases

import (
	"context"
	"errors"
	"log/slog"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

const (
	RecoveryCheckSourcePrometheus = "prometheus_probe"
	recoveryCollectMinInterval    = 25 * time.Second
	defaultRecoveryCollectTick    = 30 * time.Second
	defaultRecoveryCollectBatch   = 50
)

// RecoveryQueryRunner evaluates one instant PromQL query. found=false means
// the query returned no samples (unknown), not healthy.
type RecoveryQueryRunner interface {
	QueryScalar(ctx context.Context, expr string, at time.Time) (value float64, found bool, err error)
}

func (u *Usecase) SetRecoveryQueryRunner(runner RecoveryQueryRunner) {
	if u == nil {
		return
	}
	u.recoveryQuery = runner
}

func policyUsesQueries(p *model.CaseRecoveryPolicy) bool {
	return p != nil && (p.AvailabilityQuery != "" || p.ErrorRateQuery != "" || p.LatencyQuery != "")
}

func recoveryCheckValidity(policy *model.CaseRecoveryPolicy, now time.Time) *time.Time {
	validity := 5 * time.Minute
	if policy != nil && policy.WindowSeconds > 0 {
		window := time.Duration(policy.WindowSeconds) * time.Second
		if window < validity {
			validity = window
		}
	}
	until := now.Add(validity)
	return &until
}

func recentlyCollected(checks []model.CaseRecoveryCheck, checkType, policyVersion string, now time.Time) bool {
	for i := range checks {
		ch := &checks[i]
		if ch.Source != RecoveryCheckSourcePrometheus || ch.CheckType != checkType || ch.PolicyVersion != policyVersion {
			continue
		}
		if now.Sub(ch.ObservedAt) < recoveryCollectMinInterval && !ch.ObservedAt.After(now.Add(time.Minute)) {
			return true
		}
	}
	return false
}

// CollectRecoveryOnce evaluates PromQL-based recovery policies for observing
// cases and records append-only probe/metric checks. Query failures and empty
// results are recorded as unknown rather than healthy; they never change case
// status directly.
func (u *Usecase) CollectRecoveryOnce(ctx context.Context, limit int) (int, error) {
	if u == nil || u.repo == nil || u.recoveryQuery == nil {
		return 0, nil
	}
	if limit <= 0 || limit > 200 {
		limit = defaultRecoveryCollectBatch
	}
	now := u.now().UTC()
	rows, err := u.repo.ListObservingCases(ctx, limit)
	if err != nil {
		return 0, err
	}
	created := 0
	for i := range rows {
		c := &rows[i]
		policy, err := u.recoveryPolicyForCase(ctx, c)
		if err != nil {
			return created, err
		}
		if !policyUsesQueries(policy) {
			continue
		}
		checks, err := u.repo.ListCaseRecoveryChecks(ctx, c.ID, 200)
		if err != nil {
			return created, err
		}
		validUntil := recoveryCheckValidity(policy, now)

		if policy.AvailabilityQuery != "" && !recentlyCollected(checks, model.RecoveryCheckTypeAvailability, policy.PolicyVersion, now) {
			status := model.RecoveryCheckUnknown
			summary := "prometheus_query_empty"
			value, found, queryErr := u.recoveryQuery.QueryScalar(ctx, policy.AvailabilityQuery, now)
			if queryErr != nil {
				summary = "prometheus_query_error"
				slog.Default().Warn("recovery availability query failed",
					slog.String("service_key", policy.ServiceKey), slog.Uint64("case_id", c.ID))
			} else if found {
				minValue := 1.0
				if policy.AvailabilityMinValue != nil {
					minValue = *policy.AvailabilityMinValue
				}
				if value >= minValue {
					status = model.RecoveryCheckPassed
					summary = "prometheus_availability_healthy"
				} else {
					status = model.RecoveryCheckFailed
					summary = "prometheus_availability_below_threshold"
				}
			}
			check := &model.CaseRecoveryCheck{
				Scope: c.Scope, CaseID: c.ID, CheckType: model.RecoveryCheckTypeAvailability,
				Target: policy.ServiceKey, Status: status, Source: RecoveryCheckSourcePrometheus,
				PolicyVersion: policy.PolicyVersion, Summary: summary, EvidenceRef: "promql:availability",
				ObservedAt: now, ValidUntil: validUntil,
			}
			if err := u.repo.CreateCaseRecoveryCheck(ctx, check); err != nil {
				return created, err
			}
			created++
		}

		if (policy.ErrorRateQuery != "" || policy.LatencyQuery != "") &&
			!recentlyCollected(checks, model.RecoveryCheckTypeMetric, policy.PolicyVersion, now) {
			var errorRate, latencyMs *float64
			missing := false
			failed := false
			if policy.ErrorRateQuery != "" {
				value, found, queryErr := u.recoveryQuery.QueryScalar(ctx, policy.ErrorRateQuery, now)
				if queryErr != nil {
					missing = true
					slog.Default().Warn("recovery error-rate query failed",
						slog.String("service_key", policy.ServiceKey), slog.Uint64("case_id", c.ID))
				} else if !found {
					missing = true
				} else {
					v := value
					errorRate = &v
					if policy.MaxErrorRate != nil && v > *policy.MaxErrorRate {
						failed = true
					}
				}
			}
			if policy.LatencyQuery != "" {
				value, found, queryErr := u.recoveryQuery.QueryScalar(ctx, policy.LatencyQuery, now)
				if queryErr != nil {
					missing = true
					slog.Default().Warn("recovery latency query failed",
						slog.String("service_key", policy.ServiceKey), slog.Uint64("case_id", c.ID))
				} else if !found {
					missing = true
				} else {
					v := value
					latencyMs = &v
					if policy.MaxLatencyMs != nil && v > *policy.MaxLatencyMs {
						failed = true
					}
				}
			}
			status := model.RecoveryCheckPassed
			summary := "prometheus_metric_healthy"
			switch {
			case failed:
				status = model.RecoveryCheckFailed
				summary = "prometheus_metric_threshold_exceeded"
			case missing:
				status = model.RecoveryCheckUnknown
				summary = "prometheus_metric_missing"
			}
			check := &model.CaseRecoveryCheck{
				Scope: c.Scope, CaseID: c.ID, CheckType: model.RecoveryCheckTypeMetric,
				Target: policy.ServiceKey, Status: status, Source: RecoveryCheckSourcePrometheus,
				PolicyVersion: policy.PolicyVersion, Summary: summary,
				EvidenceRef: "promql:metric", ErrorRate: errorRate, LatencyMs: latencyMs,
				ObservedAt: now, ValidUntil: validUntil,
			}
			if err := u.repo.CreateCaseRecoveryCheck(ctx, check); err != nil {
				return created, err
			}
			created++
		}
	}
	return created, nil
}

// RecoveryCollector periodically evaluates PromQL recovery policies.
type RecoveryCollector struct {
	uc    *Usecase
	tick  time.Duration
	limit int
	log   *slog.Logger
}

func NewRecoveryCollector(uc *Usecase, tick time.Duration, limit int, log *slog.Logger) *RecoveryCollector {
	if tick <= 0 {
		tick = defaultRecoveryCollectTick
	}
	if limit <= 0 {
		limit = defaultRecoveryCollectBatch
	}
	if log == nil {
		log = slog.Default()
	}
	return &RecoveryCollector{uc: uc, tick: tick, limit: limit, log: log}
}

func (w *RecoveryCollector) Loop(ctx context.Context) error {
	if w == nil || w.uc == nil {
		return nil
	}
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()
	run := func() {
		if _, err := w.uc.CollectRecoveryOnce(ctx, w.limit); err != nil &&
			!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			w.log.Warn("recovery Prometheus collection failed", slog.Any("err", err))
		}
	}
	run()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			run()
		}
	}
}
