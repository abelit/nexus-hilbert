package ci

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type retentionFakeRepo struct {
	accessAuditFakeRepo
	countBefore   int64
	deleted       int64
	countErr      error
	cleanupErr    error
	gotBefore     time.Time
	gotAudit      AccessAuditEvent
	countCalled   bool
	cleanupCalled bool
}

func (r *retentionFakeRepo) CountAccessAuditsBefore(_ context.Context, before time.Time) (int64, error) {
	r.countCalled = true
	r.gotBefore = before
	return r.countBefore, r.countErr
}

func (r *retentionFakeRepo) CleanupAccessAudits(_ context.Context, before time.Time, audit AccessAuditEvent) (int64, error) {
	r.cleanupCalled = true
	r.gotBefore = before
	r.gotAudit = audit
	return r.deleted, r.cleanupErr
}

func TestCleanupAccessAuditsDryRunAndActual(t *testing.T) {
	ctx := context.Background()
	cutoff := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	repo := &retentionFakeRepo{countBefore: 3, deleted: 2}
	uc := NewUsecase(repo, nil, nil)
	uc.Now = func() time.Time { return time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC) }

	dry, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff, DryRun: true})
	if err != nil || !dry.DryRun || dry.Matched != 3 || dry.Deleted != 0 || dry.AuditRecorded || !repo.countCalled || repo.cleanupCalled {
		t.Fatalf("dry run = %+v, repo=%+v, err=%v", dry, repo, err)
	}
	got, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff})
	if err != nil || got.DryRun || got.Matched != 2 || got.Deleted != 2 || !got.AuditRecorded || !repo.cleanupCalled {
		t.Fatalf("cleanup = %+v, repo=%+v, err=%v", got, repo, err)
	}
	if !repo.gotBefore.Equal(cutoff) {
		t.Fatalf("cutoff = %s, want %s", repo.gotBefore, cutoff)
	}
	if repo.gotAudit.Action != AccessAuditActionCleanup || repo.gotAudit.ResourceType != "audit" ||
		repo.gotAudit.Result != AccessAuditResultAllow || repo.gotAudit.TenantID != DefaultAccessAuditTenantID ||
		repo.gotAudit.ReasonCode != "retention_cleanup" || repo.gotAudit.Detail["cutoff"] != cutoff.Format(time.RFC3339) {
		t.Fatalf("cleanup audit = %+v", repo.gotAudit)
	}

	// Nothing matched: no audit row is claimed.
	repo.deleted = 0
	zero, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff})
	if err != nil || zero.Deleted != 0 || zero.AuditRecorded {
		t.Fatalf("zero cleanup = %+v, err = %v", zero, err)
	}

	if _, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("zero cutoff error = %v, want ErrInvalid", err)
	}
	if _, err := NewUsecase(&readRepoStub{}, nil, nil).CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff}); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("unwired cleanup error = %v, want ErrNotWiredYet", err)
	}

	repo.countErr = errors.New("count failed")
	if _, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff, DryRun: true}); err == nil {
		t.Fatal("dry-run count error was swallowed")
	}
	repo.cleanupErr = errors.New("cleanup failed")
	if _, err := uc.CleanupAccessAudits(ctx, AccessAuditCleanupInput{Cutoff: cutoff}); err == nil {
		t.Fatal("cleanup error was swallowed")
	}
}
