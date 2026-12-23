package ci

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type aclImpactRepo struct {
	*impactTestRepo
	policies []ACLPolicy
	version  model.ID
}

func (r *aclImpactRepo) ListACLPolicies(context.Context, ACLPolicyFilter) ([]ACLPolicy, error) {
	return r.policies, nil
}
func (r *aclImpactRepo) UpsertACLPolicy(context.Context, ACLPolicy, AccessAuditEvent) (*ACLPolicy, model.ID, error) {
	return nil, 0, errs.ErrNotWiredYet
}
func (r *aclImpactRepo) DeleteACLPolicy(context.Context, model.ID, AccessAuditEvent) (bool, model.ID, error) {
	return false, 0, errs.ErrNotWiredYet
}
func (r *aclImpactRepo) ACLPolicyVersion(context.Context) (model.ID, error) {
	return r.version, nil
}

func aclImpactUsecase(policies []ACLPolicy) *Usecase {
	base, resolver := impactFixture()
	repo := &aclImpactRepo{impactTestRepo: base, policies: policies, version: 1}
	return NewUsecase(repo, resolver, nil).WithACLMode(ACLModeEnforce)
}

func TestImpactAnalysisAuthorizedFiltersNodesEdgesAndRollup(t *testing.T) {
	ctx := context.Background()
	viewer := ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}

	// Denying one model hides its node and everything only reachable through it.
	uc := aclImpactUsecase([]ACLPolicy{{
		ID: 1, SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 3,
		Action: ACLActionImpact, Effect: ACLEffectDeny,
	}})
	res, err := uc.ImpactAnalysisAuthorized(ctx, viewer, ImpactQuery{StartCIID: 100, Direction: "downstream"})
	if err != nil {
		t.Fatalf("authorized impact: %v", err)
	}
	if len(res.Affected) != 1 || res.Affected[0].CIID != 200 || !res.Filtered || res.FilteredCount == 0 {
		t.Fatalf("filtered impact = %+v", res)
	}

	// An explicit relation deny hides that edge while both endpoint models stay visible.
	uc = aclImpactUsecase([]ACLPolicy{{
		ID: 2, SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceRelation, ResourceID: 2,
		Action: ACLActionRead, Effect: ACLEffectDeny,
	}})
	res, err = uc.ImpactAnalysisAuthorized(ctx, viewer, ImpactQuery{StartCIID: 100, Direction: "downstream"})
	if err != nil || len(res.Affected) != 1 || res.Affected[0].CIID != 200 || !res.Filtered {
		t.Fatalf("relation-filtered impact = %+v, err = %v", res, err)
	}

	// Business service roll-up obeys the same visibility: hiding model 5 removes
	// the rolled-up business service and its per-affected mapping.
	uc = aclImpactUsecase([]ACLPolicy{{
		ID: 3, SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 5,
		Action: ACLActionRead, Effect: ACLEffectDeny,
	}})
	res, err = uc.ImpactAnalysisAuthorized(ctx, viewer, ImpactQuery{StartCIID: 401, Direction: "downstream", GroupBy: "model"})
	if err != nil {
		t.Fatalf("rollup impact: %v", err)
	}
	if len(res.Affected) != 1 || len(res.BusinessServices) != 0 || len(res.Affected[0].BusinessServiceCIIDs) != 0 || !res.Filtered {
		t.Fatalf("rollup-filtered impact = %+v", res)
	}

	// Denying the start CI's model refuses the query rather than returning empty.
	uc = aclImpactUsecase([]ACLPolicy{{
		ID: 4, SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 1,
		Action: ACLActionRead, Effect: ACLEffectDeny,
	}})
	if _, err := uc.ImpactAnalysisAuthorized(ctx, viewer, ImpactQuery{StartCIID: 100, Direction: "downstream"}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("denied start error = %v, want ErrForbidden", err)
	}
	// A role with no impact grant is denied globally.
	if _, err := aclImpactUsecase(nil).ImpactAnalysisAuthorized(ctx, ACLSubject{Role: "guest"}, ImpactQuery{StartCIID: 100}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("guest impact error = %v, want ErrForbidden", err)
	}
}

func TestImpactAnalysisAuthorizedDoesNotShareUnscopedCache(t *testing.T) {
	ctx := context.Background()
	viewer := ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}
	base, resolver := impactFixture()
	repo := &aclImpactRepo{impactTestRepo: base, version: 1, policies: []ACLPolicy{{
		ID: 1, SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 3,
		Action: ACLActionImpact, Effect: ACLEffectDeny,
	}}}
	uc := NewUsecase(repo, resolver, nil).WithACLMode(ACLModeEnforce).WithImpactCache(time.Minute, 8)
	query := ImpactQuery{StartCIID: 100, Direction: "downstream"}

	filtered, err := uc.ImpactAnalysisAuthorized(ctx, viewer, query)
	if err != nil || len(filtered.Affected) != 1 {
		t.Fatalf("first authorized = %+v, err = %v", filtered, err)
	}
	unscoped, err := uc.ImpactAnalysis(ctx, query)
	if err != nil || len(unscoped.Affected) != 2 {
		t.Fatalf("unscoped = %+v, err = %v", unscoped, err)
	}
	filteredAgain, err := uc.ImpactAnalysisAuthorized(ctx, viewer, query)
	if err != nil || len(filteredAgain.Affected) != 1 {
		t.Fatalf("authorized reused unscoped cache = %+v, err = %v", filteredAgain, err)
	}
}
