package ci

import (
	"context"
	"fmt"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// AccessAuditActionCleanup is the audit row written by the explicit retention
// cleanup task so a purge leaves a trace in the audit stream itself.
const AccessAuditActionCleanup = "audit_cleanup"

// DefaultAccessAuditRetentionDays is the RFC-013 P1 default retention window.
const DefaultAccessAuditRetentionDays = 180

// AccessAuditRetentionRepo is the optional persistence port for explicit
// access-audit retention cleanup. It is separate from AccessAuditRepo so
// existing test doubles and read-only stores keep implementing the append and
// query port unchanged.
type AccessAuditRetentionRepo interface {
	CountAccessAuditsBefore(ctx context.Context, before time.Time) (int64, error)
	CleanupAccessAudits(ctx context.Context, before time.Time, audit AccessAuditEvent) (int64, error)
}

// AccessAuditCleanupInput describes one retention run. Cutoff is exclusive:
// rows with occurred_at strictly before it are eligible.
type AccessAuditCleanupInput struct {
	Cutoff time.Time
	DryRun bool
}

// AccessAuditCleanupResult is the JSON report printed by the maintenance
// command. DryRun reports Matched without deleting. A non-dry run records one
// audit_cleanup row in the same transaction when anything was deleted.
type AccessAuditCleanupResult struct {
	Cutoff        time.Time `json:"cutoff"`
	DryRun        bool      `json:"dry_run"`
	Matched       int64     `json:"matched"`
	Deleted       int64     `json:"deleted"`
	AuditRecorded bool      `json:"audit_recorded"`
}

// CleanupAccessAudits deletes access-audit rows older than the cutoff. It is an
// explicit operator action; nothing in the service calls it automatically.
func (u *Usecase) CleanupAccessAudits(ctx context.Context, input AccessAuditCleanupInput) (*AccessAuditCleanupResult, error) {
	if input.Cutoff.IsZero() {
		return nil, fmt.Errorf("%w: cutoff is required", errs.ErrInvalid)
	}
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(AccessAuditRetentionRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	cutoff := input.Cutoff.UTC()
	result := &AccessAuditCleanupResult{Cutoff: cutoff, DryRun: input.DryRun}
	if input.DryRun {
		matched, err := repo.CountAccessAuditsBefore(ctx, cutoff)
		if err != nil {
			return nil, err
		}
		result.Matched = matched
		return result, nil
	}
	audit, err := u.normalizeAccessAuditEvent(AccessAuditEvent{
		TenantID:     tenantctx.ID(ctx),
		Action:       AccessAuditActionCleanup,
		ResourceType: "audit",
		Result:       AccessAuditResultAllow,
		ReasonCode:   "retention_cleanup",
		Detail:       map[string]any{"cutoff": cutoff.Format(time.RFC3339)},
	})
	if err != nil {
		return nil, err
	}
	deleted, err := repo.CleanupAccessAudits(ctx, cutoff, audit)
	if err != nil {
		return nil, err
	}
	result.Matched = deleted
	result.Deleted = deleted
	result.AuditRecorded = deleted > 0
	return result, nil
}
