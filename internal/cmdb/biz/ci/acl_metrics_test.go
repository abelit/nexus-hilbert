package ci

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type aclMetricsRepo struct {
	*aclFakeRepo
	auditErr error
}

func (r *aclMetricsRepo) RecordAccessAudit(context.Context, AccessAuditEvent) (*AccessAuditEvent, error) {
	if r.auditErr != nil {
		return nil, r.auditErr
	}
	return &AccessAuditEvent{ID: 1}, nil
}

func (r *aclMetricsRepo) ListAccessAudits(context.Context, AccessAuditFilter) ([]AccessAuditEvent, int64, error) {
	return nil, 0, r.auditErr
}

func TestACLMetricsRecordDecisionsVersionAndAuditErrors(t *testing.T) {
	reg := prometheus.NewRegistry()
	repo := &aclMetricsRepo{
		aclFakeRepo: &aclFakeRepo{
			version: 4,
			policies: []ACLPolicy{{
				ID: 9, SubjectType: ACLSubjectUser, SubjectID: "8",
				ResourceType: ACLResourceCI, ResourceID: 42,
				Action: ACLActionReadSensitive, Effect: ACLEffectAllow,
			}},
		},
		auditErr: errors.New("audit storage down"),
	}
	uc := NewUsecase(repo, nil, nil).WithACLMode(ACLModeEnforce).WithACLMetrics(reg)
	ctx := context.Background()
	user := ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	viewer := ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}
	resource := ACLResource{Type: ACLResourceCI, ID: 42, ModelID: 1}

	if got, err := uc.AuthorizeAccess(ctx, user, resource, ACLActionReadSensitive); err != nil || !got.Allowed {
		t.Fatalf("allow decision = %+v, err = %v", got, err)
	}
	if got, err := uc.AuthorizeAccess(ctx, viewer, resource, ACLActionWrite); err != nil || got.Allowed {
		t.Fatalf("deny decision = %+v, err = %v", got, err)
	}
	if got := testutil.ToFloat64(uc.aclMetrics.decisions.WithLabelValues("enforce", ACLActionReadSensitive, "allow")); got != 1 {
		t.Fatalf("allow counter = %v, want 1", got)
	}
	if got := testutil.ToFloat64(uc.aclMetrics.decisions.WithLabelValues("enforce", ACLActionWrite, "deny")); got != 1 {
		t.Fatalf("deny counter = %v, want 1", got)
	}
	if got := testutil.ToFloat64(uc.aclMetrics.policyVersion); got != 4 {
		t.Fatalf("policy version gauge = %v, want 4", got)
	}

	// A policy write advances the exported version immediately.
	if _, version, err := uc.UpsertACLPolicy(ctx, ACLPolicy{
		SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 1,
		Action: ACLActionWrite, Effect: ACLEffectAllow,
	}, AccessAuditEvent{ActorUserID: 7}); err != nil || version != 5 {
		t.Fatalf("upsert version = %d, err = %v", version, err)
	}
	if got := testutil.ToFloat64(uc.aclMetrics.policyVersion); got != 5 {
		t.Fatalf("policy version gauge after upsert = %v, want 5", got)
	}

	// Audit write failure increments the error counter and still fails closed.
	if _, err := uc.RecordAccessAudit(ctx, AccessAuditEvent{
		Action: AccessAuditActionReadSensitive, ResourceType: "ci", ResourceID: 42,
		Sensitivity: "secret", Result: AccessAuditResultAllow,
	}); err == nil {
		t.Fatal("audit failure was swallowed")
	}
	if got := testutil.ToFloat64(uc.aclMetrics.auditWriteErrors); got != 1 {
		t.Fatalf("audit write errors = %v, want 1", got)
	}

	if normalizedACLMetricAction("not-an-action") != "other" {
		t.Fatal("unknown action was not folded into other")
	}
	var nilUsecase *Usecase
	if nilUsecase.WithACLMetrics(reg) != nil {
		t.Fatal("nil usecase WithACLMetrics did not return nil")
	}
}
