package ci

import (
	"context"
	"testing"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestProjectionItemACLRejectsDeniedModel(t *testing.T) {
	resolver := &projectionResolverFake{sets: map[string]*AttributeSet{
		projTestTypeDevice: projectionTestSet(citypemodel.OwnershipSourceOwned),
	}}
	aclRepo := &aclFakeRepo{version: 1, policies: []ACLPolicy{{
		SubjectType: ACLSubjectToken, SubjectID: "tok-1",
		ResourceType: ACLResourceModel, ResourceID: projTestModelID,
		Action: ACLActionProjectionWrite, Effect: ACLEffectDeny,
	}}}
	subject := ACLSubject{TokenID: "tok-1", Scopes: []string{"cmdb:projection"}, TenantID: "default"}
	ctx := context.Background()

	proj := newProjectionRepoFake()
	uc := NewUsecase(aclRepo, resolver, nil).WithProjectionRepo(proj).WithACLMode(ACLModeEnforce)
	res, err := uc.ApplyProjectionBatchAuthorized(ctx, subject,
		projectionTestRequest("batch-acl-deny", projectionTestItem("fp-acl-1", map[string]any{"hostname": "web-1"})))
	if err != nil {
		t.Fatalf("apply batch: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Status != string(ProjectionStatusRejected) ||
		res.Items[0].Reason != ProjectionReasonACLDenied || len(proj.applied) != 0 {
		t.Fatalf("enforce result = %+v applied=%d", res.Items, len(proj.applied))
	}

	shadowProj := newProjectionRepoFake()
	shadow := NewUsecase(aclRepo, resolver, nil).WithProjectionRepo(shadowProj).WithACLMode(ACLModeShadow)
	res, err = shadow.ApplyProjectionBatchAuthorized(ctx, subject,
		projectionTestRequest("batch-acl-shadow", projectionTestItem("fp-acl-2", map[string]any{"hostname": "web-2"})))
	if err != nil {
		t.Fatalf("shadow batch: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Status != string(ProjectionStatusApplied) || len(shadowProj.applied) != 1 {
		t.Fatalf("shadow result = %+v applied=%d", res.Items, len(shadowProj.applied))
	}
}
