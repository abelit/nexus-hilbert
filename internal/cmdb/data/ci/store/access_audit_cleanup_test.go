package store

import (
	"context"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
)

func TestCleanupAccessAuditsDeletesOldRowsAndAuditsAtomically(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := NewRepo(db)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-200 * 24 * time.Hour)
	cutoff := now.Add(-180 * 24 * time.Hour)
	for _, event := range []cibiz.AccessAuditEvent{
		{OccurredAt: old, Action: cibiz.AccessAuditActionReadSensitive, ResourceType: "ci", ResourceID: 1, Result: cibiz.AccessAuditResultAllow},
		{OccurredAt: now, Action: cibiz.AccessAuditActionPasswordRead, ResourceType: "ci", ResourceID: 2, Result: cibiz.AccessAuditResultAllow},
	} {
		if _, err := repo.RecordAccessAudit(ctx, event); err != nil {
			t.Fatalf("RecordAccessAudit: %v", err)
		}
	}
	matched, err := repo.CountAccessAuditsBefore(ctx, cutoff)
	if err != nil || matched != 1 {
		t.Fatalf("CountAccessAuditsBefore = %d, err = %v", matched, err)
	}
	audit := cibiz.AccessAuditEvent{
		OccurredAt: now, TenantID: cibiz.DefaultAccessAuditTenantID,
		Action: cibiz.AccessAuditActionCleanup, ResourceType: "audit",
		Result: cibiz.AccessAuditResultAllow, ReasonCode: "retention_cleanup",
		Detail: map[string]any{"cutoff": cutoff.Format(time.RFC3339)},
	}
	deleted, err := repo.CleanupAccessAudits(ctx, cutoff, audit)
	if err != nil || deleted != 1 {
		t.Fatalf("CleanupAccessAudits = %d, err = %v", deleted, err)
	}
	rows, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{Limit: 10})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("rows after cleanup = %+v total=%d err=%v", rows, total, err)
	}
	var haveNew, haveCleanup bool
	for _, row := range rows {
		switch row.Action {
		case cibiz.AccessAuditActionReadSensitive:
			t.Fatal("old audit row was not deleted")
		case cibiz.AccessAuditActionPasswordRead:
			haveNew = true
		case cibiz.AccessAuditActionCleanup:
			haveCleanup = true
			if row.Detail["deleted"] != float64(1) || row.Detail["cutoff"] != cutoff.Format(time.RFC3339) {
				t.Fatalf("cleanup audit detail = %+v", row.Detail)
			}
		}
	}
	if !haveNew || !haveCleanup {
		t.Fatalf("missing expected audit rows: %+v", rows)
	}
	// A second run finds nothing to delete and writes no extra cleanup row.
	deleted, err = repo.CleanupAccessAudits(ctx, cutoff, audit)
	if err != nil || deleted != 0 {
		t.Fatalf("second cleanup = %d, err = %v", deleted, err)
	}
	if _, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{Limit: 10}); err != nil || total != 2 {
		t.Fatalf("total after no-op cleanup = %d, err = %v", total, err)
	}
}
