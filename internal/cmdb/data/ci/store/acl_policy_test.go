package store

import (
	"context"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
)

func TestACLPolicyCRUDVersionAndAudit(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := NewRepo(db)
	ctx := context.Background()
	audit := cibiz.AccessAuditEvent{
		OccurredAt:  time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
		ActorUserID: 7, ActorEmail: "admin@example.test", Action: cibiz.AccessAuditActionPolicyChange,
		ResourceType: "global", Result: cibiz.AccessAuditResultAllow,
		ReasonCode: "acl_policy_upsert", Detail: map[string]any{"effect": "deny"},
	}
	policy := cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: 42,
		Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectDeny,
		Reason: "need to know", CreatedBy: 7,
	}
	saved, version, err := repo.UpsertACLPolicy(ctx, policy, audit)
	if err != nil {
		t.Fatalf("UpsertACLPolicy: %v", err)
	}
	if saved.ID == 0 || version != 1 || saved.Effect != cibiz.ACLEffectDeny || saved.CreatedBy != 7 {
		t.Fatalf("saved=%+v version=%d", saved, version)
	}

	// Same natural key updates the reason and advances the version without a duplicate row.
	policy.Reason = "updated reason"
	updated, version2, err := repo.UpsertACLPolicy(ctx, policy, audit)
	if err != nil {
		t.Fatalf("UpsertACLPolicy(update): %v", err)
	}
	if updated.ID != saved.ID || version2 != 2 || updated.Reason != "updated reason" {
		t.Fatalf("updated=%+v version=%d", updated, version2)
	}
	if got, err := repo.ACLPolicyVersion(ctx); err != nil || got != 2 {
		t.Fatalf("ACLPolicyVersion = %d, err=%v", got, err)
	}
	list, err := repo.ListACLPolicies(ctx, cibiz.ACLPolicyFilter{Action: cibiz.ACLActionReadSensitive, Effect: cibiz.ACLEffectDeny})
	if err != nil || len(list) != 1 || list[0].ID != saved.ID {
		t.Fatalf("ListACLPolicies = %+v, err=%v", list, err)
	}
	audits, total, err := repo.ListAccessAudits(ctx, cibiz.AccessAuditFilter{Action: cibiz.AccessAuditActionPolicyChange, Limit: 10})
	if err != nil || total != 2 || len(audits) != 2 {
		t.Fatalf("policy audits = %+v total=%d err=%v", audits, total, err)
	}

	deleted, version3, err := repo.DeleteACLPolicy(ctx, saved.ID, audit)
	if err != nil || !deleted || version3 != 3 {
		t.Fatalf("DeleteACLPolicy deleted=%v version=%d err=%v", deleted, version3, err)
	}
	if list, err := repo.ListACLPolicies(ctx, cibiz.ACLPolicyFilter{}); err != nil || len(list) != 0 {
		t.Fatalf("policies after delete = %+v err=%v", list, err)
	}
	if deleted, _, err := repo.DeleteACLPolicy(ctx, saved.ID, audit); err != nil || deleted {
		t.Fatalf("second delete deleted=%v err=%v", deleted, err)
	}
}
