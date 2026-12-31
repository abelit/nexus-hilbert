package alert

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	casesbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestCaseRecoveryPolicyAndCheckService(t *testing.T) {
	db := newScopeTestDB(t)
	caseRepo := store.NewCaseRepo(db)
	now := time.Now().UTC()
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:recovery", FaultFamily: "disk",
		Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MemberCount: 1, StartedAt: now.Add(-time.Minute), FirstMemberAt: now.Add(-time.Minute),
		LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(context.Background(), c))
	svc := NewCaseService(casesbiz.NewUsecase(caseRepo))
	ctx := context.Background()
	admin := Caller{UserID: 1, Role: "admin", TenantID: "default"}
	user := Caller{UserID: 7, Role: "user", TenantID: "default"}

	_, err := svc.UpsertRecoveryPolicy(ctx, user, "device:recovery", CaseRecoveryPolicyInput{RequireAvailabilityProbe: true})
	require.True(t, errors.Is(err, errs.ErrForbidden))
	_, err = svc.UpsertRecoveryPolicy(ctx, admin, "device:recovery", CaseRecoveryPolicyInput{})
	require.True(t, errors.Is(err, errs.ErrInvalid), "policy needs at least one condition")

	_, err = svc.UpsertRecoveryPolicy(ctx, admin, "device:recovery", CaseRecoveryPolicyInput{
		RequireAvailabilityProbe: true, ErrorRateQuery: "sum(rate(errors[5m]))",
	})
	require.True(t, errors.Is(err, errs.ErrInvalid), "error_rate_query requires max_error_rate")

	policy, err := svc.UpsertRecoveryPolicy(ctx, admin, "device:recovery", CaseRecoveryPolicyInput{
		RequireAvailabilityProbe: true, RequireCriticalTransaction: true, WindowSeconds: 600,
		AvailabilityQuery: "min(up)", AvailabilityMinValue: floatPtr(1),
	})
	require.NoError(t, err)
	require.Equal(t, "default", policy.DomainID)
	require.Equal(t, "m5-recovery-v1", policy.PolicyVersion)
	require.Equal(t, "min(up)", policy.AvailabilityQuery)
	policies, err := svc.ListRecoveryPolicies(ctx, user)
	require.NoError(t, err)
	require.Len(t, policies, 1)
	require.Empty(t, policies[0].AvailabilityQuery, "non-admin policy reads must not expose PromQL")
	adminPolicies, err := svc.ListRecoveryPolicies(ctx, admin)
	require.NoError(t, err)
	require.Len(t, adminPolicies, 1)
	require.Equal(t, "min(up)", adminPolicies[0].AvailabilityQuery)

	check, err := svc.CreateRecoveryCheck(ctx, user, c.ID, CaseRecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeAvailability, Status: model.RecoveryCheckPassed,
		ObservedAt: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.Equal(t, c.ID, check.CaseID)
	require.Equal(t, "external_probe", check.Source)
	checks, err := svc.ListRecoveryChecks(ctx, user, c.ID)
	require.NoError(t, err)
	require.Len(t, checks, 1)

	_, err = svc.CreateRecoveryCheck(ctx, user, c.ID, CaseRecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeMetric, Status: model.RecoveryCheckPassed,
	})
	require.True(t, errors.Is(err, errs.ErrInvalid), "key_metric requires a numeric observation")

	_, err = svc.ListRecoveryChecks(ctx, Caller{UserID: 8, Role: "user", TenantID: "team-a"}, c.ID)
	require.True(t, errors.Is(err, errs.ErrForbidden))
}

func floatPtr(v float64) *float64 { return &v }
