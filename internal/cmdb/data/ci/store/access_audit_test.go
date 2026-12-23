package store

import (
	"context"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

func TestAccessAuditRecordAndListFilters(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := NewRepo(db)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)

	first, err := repo.RecordAccessAudit(ctx, cibiz.AccessAuditEvent{
		OccurredAt: t0, TenantID: "default", RequestID: "req-1", TraceID: "trace-1",
		ActorUserID: 7, ActorEmail: "admin@example.test",
		Action: cibiz.AccessAuditActionPasswordRead, ResourceType: "ci", ResourceID: 42,
		AttributeID: ptrID(2), Sensitivity: "secret", Result: cibiz.AccessAuditResultAllow,
		ReasonCode: "admin_allowed", Detail: map[string]any{"attribute": "root_password", "reason": "break glass"},
	})
	if err != nil {
		t.Fatalf("RecordAccessAudit(first): %v", err)
	}
	if first.ID == 0 || first.OccurredAt != t0 || first.Detail["attribute"] != "root_password" {
		t.Fatalf("first = %+v", first)
	}
	if _, err := repo.RecordAccessAudit(ctx, cibiz.AccessAuditEvent{
		OccurredAt: t1, ActorUserID: 8, Action: cibiz.AccessAuditActionPasswordRead,
		ResourceType: "ci", ResourceID: 42, Sensitivity: "secret",
		Result: cibiz.AccessAuditResultDeny, ReasonCode: "admin_required",
	}); err != nil {
		t.Fatalf("RecordAccessAudit(second): %v", err)
	}

	all, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAccessAudits(all): %v", err)
	}
	if total != 2 || len(all) != 2 || all[0].ActorUserID != 8 || all[1].ID != first.ID {
		t.Fatalf("all = %+v total=%d", all, total)
	}

	byActor, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{ActorUserID: 7, Action: cibiz.AccessAuditActionPasswordRead, ResourceType: "ci", ResourceID: 42})
	if err != nil {
		t.Fatalf("ListAccessAudits(filter): %v", err)
	}
	if total != 1 || len(byActor) != 1 || byActor[0].ID != first.ID || byActor[0].Detail["reason"] != "break glass" {
		t.Fatalf("filtered = %+v total=%d", byActor, total)
	}

	from, to := t0.Add(30*time.Minute), t1.Add(time.Minute)
	window, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{From: &from, To: &to})
	if err != nil {
		t.Fatalf("ListAccessAudits(window): %v", err)
	}
	if total != 1 || len(window) != 1 || window[0].ActorUserID != 8 {
		t.Fatalf("window = %+v total=%d", window, total)
	}

	// Tenant filtering keeps the reserved default scope explicit.
	other, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{TenantID: "tenant-2"})
	if err != nil {
		t.Fatalf("ListAccessAudits(tenant): %v", err)
	}
	if total != 0 || len(other) != 0 {
		t.Fatalf("tenant filter = %+v total=%d", other, total)
	}
}

func ptrID(id model.ID) *model.ID { return &id }
