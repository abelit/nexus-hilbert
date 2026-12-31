package cases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

const (
	defaultRecoveryTick  = 30 * time.Second
	defaultRecoveryBatch = 50
)

// RecoveryCheckInput is the transport-neutral recovery observation payload.
type RecoveryCheckInput struct {
	CheckType     string
	Target        string
	Status        string
	Source        string
	PolicyVersion string
	Summary       string
	EvidenceRef   string
	ErrorRate     *float64
	LatencyMs     *float64
	ObservedAt    time.Time
	ValidUntil    *time.Time
}

func validRecoveryCheckType(v string) bool {
	return v == model.RecoveryCheckTypeAvailability || v == model.RecoveryCheckTypeTransaction ||
		v == model.RecoveryCheckTypeMetric
}

func validRecoveryCheckStatus(v string) bool {
	return v == model.RecoveryCheckPassed || v == model.RecoveryCheckFailed || v == model.RecoveryCheckUnknown
}

// CreateRecoveryCheck records one append-only probe/transaction observation
// against an existing case. It does not change case status.
func (u *Usecase) CreateRecoveryCheck(ctx context.Context, caseID, userID uint64, in RecoveryCheckInput) (*model.CaseRecoveryCheck, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	in.CheckType = strings.TrimSpace(in.CheckType)
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	in.Target = strings.TrimSpace(in.Target)
	in.Source = strings.TrimSpace(in.Source)
	in.PolicyVersion = strings.TrimSpace(in.PolicyVersion)
	in.Summary = strings.TrimSpace(in.Summary)
	in.EvidenceRef = strings.TrimSpace(in.EvidenceRef)
	if !validRecoveryCheckType(in.CheckType) {
		return nil, fmt.Errorf("%w: invalid recovery check type %q", errs.ErrInvalid, in.CheckType)
	}
	if !validRecoveryCheckStatus(in.Status) {
		return nil, fmt.Errorf("%w: invalid recovery check status %q", errs.ErrInvalid, in.Status)
	}
	if len(in.Target) > 255 || len(in.Summary) > 500 || len(in.EvidenceRef) > 255 || len(in.Source) > 64 {
		return nil, fmt.Errorf("%w: recovery check field too long", errs.ErrInvalid)
	}
	if in.ErrorRate != nil && (*in.ErrorRate < 0 || *in.ErrorRate > 1) {
		return nil, fmt.Errorf("%w: error_rate must be between 0 and 1", errs.ErrInvalid)
	}
	if in.LatencyMs != nil && *in.LatencyMs < 0 {
		return nil, fmt.Errorf("%w: latency_ms must be non-negative", errs.ErrInvalid)
	}
	if in.CheckType == model.RecoveryCheckTypeMetric && in.ErrorRate == nil && in.LatencyMs == nil {
		return nil, fmt.Errorf("%w: key_metric check requires error_rate or latency_ms", errs.ErrInvalid)
	}
	now := u.now().UTC()
	if in.ObservedAt.IsZero() {
		in.ObservedAt = now
	} else {
		in.ObservedAt = in.ObservedAt.UTC()
	}
	if in.ObservedAt.After(now.Add(time.Minute)) {
		return nil, fmt.Errorf("%w: observed_at must not be in the future", errs.ErrInvalid)
	}
	if in.ValidUntil != nil {
		t := in.ValidUntil.UTC()
		if !t.After(in.ObservedAt) {
			return nil, fmt.Errorf("%w: valid_until must be after observed_at", errs.ErrInvalid)
		}
		in.ValidUntil = &t
	}
	if in.Source == "" {
		in.Source = "external_probe"
	}
	if in.PolicyVersion == "" {
		in.PolicyVersion = model.RecoveryPolicyDefaultVersion
	}
	c, err := u.repo.GetCaseByID(ctx, caseID)
	if err != nil {
		return nil, err
	}
	if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
		return nil, fmt.Errorf("%w: case is %s", errs.ErrConflict, c.Status)
	}
	uid := userID
	check := &model.CaseRecoveryCheck{
		Scope: c.Scope, CaseID: c.ID, CheckType: in.CheckType, Target: in.Target,
		Status: in.Status, Source: in.Source, PolicyVersion: in.PolicyVersion,
		Summary: in.Summary, EvidenceRef: in.EvidenceRef, ErrorRate: in.ErrorRate,
		LatencyMs: in.LatencyMs, ObservedAt: in.ObservedAt, ValidUntil: in.ValidUntil, CreatedBy: &uid,
	}
	if err := u.repo.CreateCaseRecoveryCheck(ctx, check); err != nil {
		return nil, err
	}
	return check, nil
}

func (u *Usecase) ListRecoveryChecks(ctx context.Context, caseID uint64, limit int) ([]model.CaseRecoveryCheck, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 {
		return nil, fmt.Errorf("%w: case id required", errs.ErrInvalid)
	}
	if _, err := u.repo.GetCaseByID(ctx, caseID); err != nil {
		return nil, err
	}
	return u.repo.ListCaseRecoveryChecks(ctx, caseID, limit)
}

func (u *Usecase) ListRecoveryPolicies(ctx context.Context, domain string) ([]model.CaseRecoveryPolicy, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	return u.repo.ListRecoveryPolicies(ctx, strings.TrimSpace(domain))
}

// UpsertRecoveryPolicy validates and stores a versioned per-service recovery
// policy. Version defaults to m5-recovery-v1 when omitted.
func (u *Usecase) UpsertRecoveryPolicy(ctx context.Context, domain, serviceKey string, in model.CaseRecoveryPolicy, userID uint64) (*model.CaseRecoveryPolicy, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if userID == 0 {
		return nil, fmt.Errorf("%w: user id required", errs.ErrInvalid)
	}
	domain = strings.TrimSpace(domain)
	if domain == "" {
		domain = "default"
	}
	serviceKey = strings.TrimSpace(serviceKey)
	if serviceKey == "" || len(serviceKey) > 191 || len(domain) > 64 {
		return nil, fmt.Errorf("%w: invalid recovery policy key", errs.ErrInvalid)
	}
	in.PolicyVersion = strings.TrimSpace(in.PolicyVersion)
	if in.PolicyVersion == "" {
		in.PolicyVersion = model.RecoveryPolicyDefaultVersion
	}
	if len(in.PolicyVersion) > 64 {
		return nil, fmt.Errorf("%w: policy_version too long", errs.ErrInvalid)
	}
	if in.WindowSeconds <= 0 {
		in.WindowSeconds = 600
	}
	if in.WindowSeconds > 86400 {
		return nil, fmt.Errorf("%w: window_seconds must be <= 86400", errs.ErrInvalid)
	}
	if in.MaxErrorRate != nil && (*in.MaxErrorRate < 0 || *in.MaxErrorRate > 1) {
		return nil, fmt.Errorf("%w: max_error_rate must be between 0 and 1", errs.ErrInvalid)
	}
	if in.MaxLatencyMs != nil && *in.MaxLatencyMs < 0 {
		return nil, fmt.Errorf("%w: max_latency_ms must be non-negative", errs.ErrInvalid)
	}
	in.AvailabilityQuery = strings.TrimSpace(in.AvailabilityQuery)
	in.ErrorRateQuery = strings.TrimSpace(in.ErrorRateQuery)
	in.LatencyQuery = strings.TrimSpace(in.LatencyQuery)
	if len(in.AvailabilityQuery) > 2000 || len(in.ErrorRateQuery) > 2000 || len(in.LatencyQuery) > 2000 {
		return nil, fmt.Errorf("%w: recovery query too long", errs.ErrInvalid)
	}
	if in.AvailabilityMinValue != nil && (math.IsNaN(*in.AvailabilityMinValue) || math.IsInf(*in.AvailabilityMinValue, 0)) {
		return nil, fmt.Errorf("%w: availability_min_value must be finite", errs.ErrInvalid)
	}
	if in.AvailabilityQuery != "" && !in.RequireAvailabilityProbe {
		return nil, fmt.Errorf("%w: availability_query requires require_availability_probe", errs.ErrInvalid)
	}
	if in.ErrorRateQuery != "" && in.MaxErrorRate == nil {
		return nil, fmt.Errorf("%w: error_rate_query requires max_error_rate", errs.ErrInvalid)
	}
	if in.LatencyQuery != "" && in.MaxLatencyMs == nil {
		return nil, fmt.Errorf("%w: latency_query requires max_latency_ms", errs.ErrInvalid)
	}
	if !in.RequireAvailabilityProbe && !in.RequireCriticalTransaction && in.MaxErrorRate == nil && in.MaxLatencyMs == nil {
		return nil, fmt.Errorf("%w: recovery policy requires at least one verification condition", errs.ErrInvalid)
	}
	uid := userID
	policy := &model.CaseRecoveryPolicy{
		DomainID: domain, ServiceKey: serviceKey, PolicyVersion: in.PolicyVersion,
		RequireAvailabilityProbe:   in.RequireAvailabilityProbe,
		RequireCriticalTransaction: in.RequireCriticalTransaction,
		MaxErrorRate:               in.MaxErrorRate, MaxLatencyMs: in.MaxLatencyMs,
		AvailabilityQuery: in.AvailabilityQuery, AvailabilityMinValue: in.AvailabilityMinValue,
		ErrorRateQuery: in.ErrorRateQuery, LatencyQuery: in.LatencyQuery,
		WindowSeconds: in.WindowSeconds, Enabled: in.Enabled, UpdatedBy: &uid,
	}
	if err := u.repo.UpsertRecoveryPolicy(ctx, policy); err != nil {
		return nil, err
	}
	return policy, nil
}

func (u *Usecase) recoveryPolicyForCase(ctx context.Context, c *model.Case) (*model.CaseRecoveryPolicy, error) {
	keys := []string{strings.TrimSpace(c.Anchor)}
	if resources, err := u.repo.ListCaseResourceMatches(ctx, c.ID); err == nil {
		for i := range resources {
			r := &resources[i]
			if r.Status != model.ResourceMatchMatched || r.Role != model.ResourceRoleService {
				continue
			}
			if key := strings.TrimSpace(r.CanonicalKey); key != "" {
				keys = append(keys, key)
			}
		}
	}
	keys = append(keys, "*")
	seen := map[string]struct{}{}
	domain := scopeDomain(c.Scope)
	for _, key := range keys {
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		policy, err := u.repo.GetRecoveryPolicy(ctx, domain, key)
		if err == nil {
			if !policy.Enabled {
				return nil, nil
			}
			return policy, nil
		}
		if !errors.Is(err, errs.ErrNotFound) {
			return nil, err
		}
	}
	return nil, nil
}

type recoveryVerdict int

const (
	recoveryWait recoveryVerdict = iota
	recoveryPass
	recoveryFail
)

func evaluateRecovery(policy *model.CaseRecoveryPolicy, c *model.Case, checks []model.CaseRecoveryCheck, now time.Time) recoveryVerdict {
	if policy == nil || c == nil {
		return recoveryWait
	}
	now = now.UTC()
	window := time.Duration(policy.WindowSeconds) * time.Second
	if window <= 0 {
		window = 10 * time.Minute
	}
	start := now.Add(-window)
	if c.RecoveredAt != nil && c.RecoveredAt.After(start) {
		start = c.RecoveredAt.UTC()
	}
	if c.ObservationUntil != nil {
		obsStart := c.ObservationUntil.UTC().Add(-5 * time.Minute)
		if obsStart.After(start) {
			start = obsStart
		}
	}
	latest := map[string]*model.CaseRecoveryCheck{}
	for i := range checks {
		ch := &checks[i]
		if ch.ObservedAt.Before(start) || ch.ObservedAt.After(now.Add(time.Minute)) {
			continue
		}
		if ch.ObservedAt.Before(now.Add(-window)) {
			continue
		}
		cur, ok := latest[ch.CheckType]
		if !ok || ch.ObservedAt.After(cur.ObservedAt) ||
			(ch.ObservedAt.Equal(cur.ObservedAt) && ch.ID > cur.ID) {
			latest[ch.CheckType] = ch
		}
	}
	required := []string{}
	if policy.RequireAvailabilityProbe {
		required = append(required, model.RecoveryCheckTypeAvailability)
	}
	if policy.RequireCriticalTransaction {
		required = append(required, model.RecoveryCheckTypeTransaction)
	}
	if policy.MaxErrorRate != nil || policy.MaxLatencyMs != nil {
		required = append(required, model.RecoveryCheckTypeMetric)
	}
	if len(required) == 0 {
		return recoveryWait
	}
	verdict := recoveryPass
	for _, typ := range required {
		ch := latest[typ]
		if ch == nil {
			return recoveryWait
		}
		if ch.Status == model.RecoveryCheckFailed {
			return recoveryFail
		}
		if ch.Status != model.RecoveryCheckPassed {
			return recoveryWait
		}
		if ch.ValidUntil != nil && !ch.ValidUntil.After(now) {
			return recoveryWait
		}
		if typ == model.RecoveryCheckTypeMetric {
			if policy.MaxErrorRate != nil {
				if ch.ErrorRate == nil {
					return recoveryWait
				}
				if *ch.ErrorRate > *policy.MaxErrorRate {
					return recoveryFail
				}
			}
			if policy.MaxLatencyMs != nil {
				if ch.LatencyMs == nil {
					return recoveryWait
				}
				if *ch.LatencyMs > *policy.MaxLatencyMs {
					return recoveryFail
				}
			}
		}
	}
	return verdict
}

// VerifyRecoveryOnce evaluates observing cases with recovery policies. A
// failing probe returns the case to its handling state immediately even
// before the observation window elapses; a fully passing case moves to
// pending_close only after the five-minute observation window.
func (u *Usecase) VerifyRecoveryOnce(ctx context.Context, limit int) (int, error) {
	if u == nil || u.repo == nil {
		return 0, nil
	}
	if limit <= 0 || limit > 200 {
		limit = defaultRecoveryBatch
	}
	now := u.now().UTC()
	rows, err := u.repo.ListObservingCases(ctx, limit)
	if err != nil {
		return 0, err
	}
	changed := 0
	for i := range rows {
		c := &rows[i]
		policy, err := u.recoveryPolicyForCase(ctx, c)
		if err != nil {
			return changed, err
		}
		if policy == nil {
			continue
		}
		checks, err := u.repo.ListCaseRecoveryChecks(ctx, c.ID, 200)
		if err != nil {
			return changed, err
		}
		verdict := evaluateRecovery(policy, c, checks, now)
		switch verdict {
		case recoveryFail:
			ok, err := u.failRecovery(ctx, c, policy, now)
			if err != nil {
				return changed, err
			}
			if ok {
				changed++
			}
		case recoveryPass:
			if c.ObservationUntil != nil && now.Before(*c.ObservationUntil) {
				continue
			}
			ok, err := u.passRecovery(ctx, c, policy, now)
			if err != nil {
				return changed, err
			}
			if ok {
				changed++
			}
		}
	}
	return changed, nil
}

func (u *Usecase) failRecovery(ctx context.Context, c *model.Case, policy *model.CaseRecoveryPolicy, now time.Time) (bool, error) {
	changed := false
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		current, err := u.repo.GetCaseByID(txCtx, c.ID)
		if err != nil {
			return err
		}
		if current.Status != model.CaseStatusObserving {
			return nil
		}
		nextStatus := model.CaseStatusOpen
		if current.OwnerUserID != nil {
			nextStatus = model.CaseStatusAcknowledged
		}
		fields := map[string]any{
			"status": nextStatus, "analysis_version": nextAnalysisVersion(current),
			"observation_until": nil, "recovered_at": nil, "last_changed_at": now,
		}
		if err := u.repo.UpdateCase(txCtx, current.ID, current.RowVersion, fields); err != nil {
			if errors.Is(err, errs.ErrConflict) {
				return nil
			}
			return err
		}
		if err := u.repo.SupersedeCaseReports(txCtx, current.ID, now, "recovery_check_failed"); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, current.Scope, current.ID, "recovery_check_failed", 0, map[string]any{
			"policy_version": policy.PolicyVersion, "service_key": policy.ServiceKey,
			"from_status": model.CaseStatusObserving, "to_status": nextStatus,
		}, now); err != nil {
			return err
		}
		changed = true
		dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("recovery_failed") })
		return nil
	})
	return changed, err
}

func (u *Usecase) passRecovery(ctx context.Context, c *model.Case, policy *model.CaseRecoveryPolicy, now time.Time) (bool, error) {
	changed := false
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		current, err := u.repo.GetCaseByID(txCtx, c.ID)
		if err != nil {
			return err
		}
		if current.Status != model.CaseStatusObserving {
			return nil
		}
		if current.ObservationUntil != nil && now.Before(*current.ObservationUntil) {
			return nil
		}
		if err := u.repo.UpdateCase(txCtx, current.ID, current.RowVersion, map[string]any{
			"status": model.CaseStatusPendingClose, "last_changed_at": now,
		}); err != nil {
			if errors.Is(err, errs.ErrConflict) {
				return nil
			}
			return err
		}
		if err := u.appendEvent(txCtx, current.Scope, current.ID, "recovery_verified", 0, map[string]any{
			"policy_version": policy.PolicyVersion, "service_key": policy.ServiceKey,
			"from_status": model.CaseStatusObserving, "to_status": model.CaseStatusPendingClose,
		}, now); err != nil {
			return err
		}
		changed = true
		dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("pending_close") })
		return nil
	})
	return changed, err
}

// RecoveryVerifier periodically evaluates due recovery checks.
type RecoveryVerifier struct {
	uc    *Usecase
	tick  time.Duration
	limit int
	log   *slog.Logger
}

func NewRecoveryVerifier(uc *Usecase, tick time.Duration, limit int, log *slog.Logger) *RecoveryVerifier {
	if tick <= 0 {
		tick = defaultRecoveryTick
	}
	if limit <= 0 {
		limit = defaultRecoveryBatch
	}
	if log == nil {
		log = slog.Default()
	}
	return &RecoveryVerifier{uc: uc, tick: tick, limit: limit, log: log}
}

func (w *RecoveryVerifier) Loop(ctx context.Context) error {
	if w == nil || w.uc == nil {
		return nil
	}
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()
	run := func() {
		if _, err := w.uc.VerifyRecoveryOnce(ctx, w.limit); err != nil &&
			!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			w.log.Warn("case recovery verification scan failed", slog.Any("err", err))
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
