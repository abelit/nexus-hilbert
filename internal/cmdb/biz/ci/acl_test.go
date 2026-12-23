package ci

import (
	"context"
	"errors"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type aclFakeRepo struct {
	readRepoStub
	policies  []ACLPolicy
	version   model.ID
	created   []ACLPolicy
	deleted   []model.ID
	audits    []AccessAuditEvent
	nextID    model.ID
	listCalls int
}

func (r *aclFakeRepo) ListACLPolicies(context.Context, ACLPolicyFilter) ([]ACLPolicy, error) {
	r.listCalls++
	return r.policies, nil
}
func (r *aclFakeRepo) UpsertACLPolicy(_ context.Context, p ACLPolicy, audit AccessAuditEvent) (*ACLPolicy, model.ID, error) {
	r.nextID++
	p.ID = r.nextID
	r.created = append(r.created, p)
	r.audits = append(r.audits, audit)
	r.version++
	return &p, r.version, nil
}
func (r *aclFakeRepo) DeleteACLPolicy(_ context.Context, id model.ID, audit AccessAuditEvent) (bool, model.ID, error) {
	r.deleted = append(r.deleted, id)
	r.audits = append(r.audits, audit)
	r.version++
	return true, r.version, nil
}
func (r *aclFakeRepo) ACLPolicyVersion(context.Context) (model.ID, error) { return r.version, nil }

func (r *aclFakeRepo) LoadCI(_ context.Context, id model.ID) (*cimodel.CI, error) {
	ci := cimodel.CI{TypeID: 1}
	ci.ID = id
	return &ci, nil
}

func TestEvaluateACLModesAndDefaultMatrix(t *testing.T) {
	user := ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	viewer := ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}
	admin := ACLSubject{UserID: 7, Role: "admin", TenantID: "default"}
	super := ACLSubject{UserID: 1, IsSuperuser: true, TenantID: "default"}
	tokenRead := ACLSubject{TokenID: "key-1", Scopes: []string{"cmdb:read"}, TenantID: "default"}
	ci42 := ACLResource{Type: ACLResourceCI, ID: 42, ModelID: 5}

	if got := EvaluateACL(ACLModeOff, viewer, ci42, ACLActionWrite, nil); !got.Allowed || got.Reason != "mode_off" {
		t.Fatalf("off mode = %+v", got)
	}
	for _, tc := range []struct {
		name    string
		subject ACLSubject
		action  string
		allowed bool
	}{
		{"admin all", admin, ACLActionManageACL, true},
		{"superuser bypass", super, ACLActionPasswordRead, true},
		{"user read", user, ACLActionRead, true},
		{"user write", user, ACLActionWrite, true},
		{"user export", user, ACLActionExport, true},
		{"user password denied", user, ACLActionPasswordRead, false},
		{"user sensitive denied", user, ACLActionReadSensitive, false},
		{"user acl denied", user, ACLActionManageACL, false},
		{"viewer read", viewer, ACLActionRead, true},
		{"viewer write denied", viewer, ACLActionWrite, false},
		{"viewer export denied", viewer, ACLActionExport, false},
		{"token read", tokenRead, ACLActionRead, true},
		{"token write denied", tokenRead, ACLActionWrite, false},
		{"token sensitive denied", tokenRead, ACLActionReadSensitive, false},
		{"token projection write", ACLSubject{TokenID: "p", Scopes: []string{"cmdb:projection"}}, ACLActionProjectionWrite, true},
	} {
		got := EvaluateACL(ACLModeEnforce, tc.subject, ci42, tc.action, nil)
		if got.Allowed != tc.allowed {
			t.Errorf("%s: allowed = %v, want %v (%+v)", tc.name, got.Allowed, tc.allowed, got)
		}
		if got.Mode != ACLModeEnforce || (!tc.subject.IsSuperuser && !got.Default) {
			t.Errorf("%s: decision = %+v", tc.name, got)
		}
	}
}

func TestEvaluateACLExplicitPoliciesAndPrecedence(t *testing.T) {
	user := ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	resource := ACLResource{Type: ACLResourceCI, ID: 42, ModelID: 5}
	allow := ACLPolicy{ID: 1, SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionPasswordRead, Effect: ACLEffectAllow}
	deny := ACLPolicy{ID: 2, SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionPasswordRead, Effect: ACLEffectDeny}

	got := EvaluateACL(ACLModeShadow, user, resource, ACLActionPasswordRead, []ACLPolicy{allow})
	if !got.Allowed || got.Mode != ACLModeShadow || got.Reason != "acl_allow" || got.PolicyID != 1 || got.Default {
		t.Fatalf("explicit allow = %+v", got)
	}
	got = EvaluateACL(ACLModeEnforce, user, resource, ACLActionPasswordRead, []ACLPolicy{allow, deny})
	if got.Allowed || got.Reason != "acl_deny" || got.PolicyID != 2 {
		t.Fatalf("explicit deny must win = %+v", got)
	}

	// Model rules match a CI carrying ModelID; resource_id 0 is a model wildcard.
	modelAllow := ACLPolicy{ID: 3, SubjectType: ACLSubjectRole, SubjectID: "viewer", ResourceType: ACLResourceModel, ResourceID: 5, Action: ACLActionWrite, Effect: ACLEffectAllow}
	if got := EvaluateACL(ACLModeEnforce, ACLSubject{UserID: 9, Role: "viewer"}, resource, ACLActionWrite, []ACLPolicy{modelAllow}); !got.Allowed || got.PolicyID != 3 {
		t.Fatalf("model allow = %+v", got)
	}
	wildcard := ACLPolicy{ID: 4, SubjectType: ACLSubjectTenant, SubjectID: "default", ResourceType: ACLResourceModel, ResourceID: 0, Action: ACLActionWrite, Effect: ACLEffectDeny}
	if got := EvaluateACL(ACLModeEnforce, user, resource, ACLActionWrite, []ACLPolicy{wildcard}); got.Allowed || got.PolicyID != 4 {
		t.Fatalf("model wildcard deny = %+v", got)
	}
	// A policy for a different tenant or action does not match.
	otherTenant := ACLPolicy{ID: 5, SubjectType: ACLSubjectTenant, SubjectID: "tenant-2", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionRead, Effect: ACLEffectDeny}
	if got := EvaluateACL(ACLModeEnforce, user, resource, ACLActionRead, []ACLPolicy{otherTenant}); !got.Allowed || got.PolicyID != 0 {
		t.Fatalf("other tenant policy = %+v", got)
	}
}

func TestACLPolicyCRUDValidationAndAuthorize(t *testing.T) {
	repo := &aclFakeRepo{}
	uc := NewUsecase(repo, nil, nil).WithACLMode(ACLModeEnforce).WithACLMode(ACLModeEnforce)
	baseAudit := AccessAuditEvent{ActorUserID: 7, ActorEmail: "admin@example.test"}
	saved, version, err := uc.UpsertACLPolicy(context.Background(), ACLPolicy{
		SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42,
		Action: ACLActionRead, Effect: ACLEffectDeny, Reason: "restricted",
	}, baseAudit)
	if err != nil || saved.ID != 1 || version != 1 {
		t.Fatalf("upsert = %+v version=%d err=%v", saved, version, err)
	}
	if len(repo.audits) != 1 || repo.audits[0].Action != AccessAuditActionPolicyChange || repo.audits[0].Result != AccessAuditResultAllow ||
		repo.audits[0].ReasonCode != "acl_policy_upsert" || repo.audits[0].Detail["effect"] != ACLEffectDeny {
		t.Fatalf("policy audit = %+v", repo.audits)
	}
	if got, err := uc.DeleteACLPolicy(context.Background(), 1, baseAudit); err != nil || got != 2 {
		t.Fatalf("delete version = %d, err = %v", got, err)
	}
	for _, bad := range []ACLPolicy{
		{SubjectType: ACLSubjectUser, SubjectID: "abc", ResourceType: ACLResourceCI, ResourceID: 1, Action: ACLActionRead, Effect: ACLEffectAllow},
		{SubjectType: ACLSubjectRole, SubjectID: "owner", ResourceType: ACLResourceCI, ResourceID: 1, Action: ACLActionRead, Effect: ACLEffectAllow},
		{SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceGlobal, ResourceID: 1, Action: ACLActionRead, Effect: ACLEffectAllow},
		{SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 0, Action: ACLActionRead, Effect: ACLEffectAllow},
		{SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 1, Action: "fly", Effect: ACLEffectAllow},
		{SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 1, Action: ACLActionRead, Effect: "maybe"},
	} {
		if _, _, err := uc.UpsertACLPolicy(context.Background(), bad, baseAudit); !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("bad policy %+v error = %v, want ErrInvalid", bad, err)
		}
	}

	// AuthorizeAccess reads the repo in shadow/enforce and short-circuits in off.
	repo.policies = []ACLPolicy{{ID: 9, SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionReadSensitive, Effect: ACLEffectAllow}}
	decision, err := uc.AuthorizeAccess(context.Background(), ACLSubject{UserID: 8, Role: "user"}, ACLResource{Type: ACLResourceCI, ID: 42}, ACLActionReadSensitive)
	if err != nil || !decision.Allowed || decision.PolicyID != 9 {
		t.Fatalf("authorize = %+v, err = %v", decision, err)
	}
	uc.WithACLMode(ACLModeOff)
	decision, err = uc.AuthorizeAccess(context.Background(), ACLSubject{UserID: 8, Role: "viewer"}, ACLResource{Type: ACLResourceCI, ID: 42}, ACLActionManageACL)
	if err != nil || !decision.Allowed || decision.Mode != ACLModeOff {
		t.Fatalf("off authorize = %+v, err = %v", decision, err)
	}
	if _, err := NewUsecase(&readRepoStub{}, nil, nil).WithACLMode(ACLModeShadow).AuthorizeAccess(context.Background(), ACLSubject{}, ACLResource{}, ACLActionRead); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("unwired authorize error = %v", err)
	}
}

func TestACLCacheReusesPoliciesUntilVersionChanges(t *testing.T) {
	allow := ACLPolicy{ID: 9, SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionReadSensitive, Effect: ACLEffectAllow}
	deny := ACLPolicy{ID: 10, SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42, Action: ACLActionReadSensitive, Effect: ACLEffectDeny}
	repo := &aclFakeRepo{version: 1, policies: []ACLPolicy{allow}}
	uc := NewUsecase(repo, nil, nil).WithACLMode(ACLModeEnforce)
	subject := ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	resource := ACLResource{Type: ACLResourceCI, ID: 42}
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		got, err := uc.AuthorizeAccess(ctx, subject, resource, ACLActionReadSensitive)
		if err != nil || !got.Allowed || got.PolicyID != allow.ID {
			t.Fatalf("decision %d = %+v, err = %v", i, got, err)
		}
	}
	if repo.listCalls != 1 {
		t.Fatalf("policy list calls = %d, want 1 (cached within version)", repo.listCalls)
	}

	// Another instance changes policy and advances the version: the next
	// decision reloads instead of serving a stale allow.
	repo.version = 2
	repo.policies = []ACLPolicy{deny}
	got, err := uc.AuthorizeAccess(ctx, subject, resource, ACLActionReadSensitive)
	if err != nil || got.Allowed || got.PolicyID != deny.ID {
		t.Fatalf("decision after external version change = %+v, err = %v", got, err)
	}
	if repo.listCalls != 2 {
		t.Fatalf("policy list calls = %d, want 2", repo.listCalls)
	}

	// A local policy write invalidates the cache; the next decision reloads
	// even before another decision has observed the new version.
	if _, _, err := uc.UpsertACLPolicy(ctx, ACLPolicy{
		SubjectType: ACLSubjectUser, SubjectID: "8", ResourceType: ACLResourceCI, ResourceID: 42,
		Action: ACLActionReadSensitive, Effect: ACLEffectAllow, Reason: "local change",
	}, AccessAuditEvent{ActorUserID: 7}); err != nil {
		t.Fatalf("UpsertACLPolicy: %v", err)
	}
	repo.policies = []ACLPolicy{allow, deny}
	got, err = uc.AuthorizeAccess(ctx, subject, resource, ACLActionReadSensitive)
	if err != nil || got.Allowed || got.PolicyID != deny.ID {
		t.Fatalf("decision after local write = %+v, err = %v", got, err)
	}
	if repo.listCalls != 3 {
		t.Fatalf("policy list calls = %d, want 3 (local write invalidates cache)", repo.listCalls)
	}
}

func TestACLPolicyAllowValidatesModelResource(t *testing.T) {
	repo := &aclFakeRepo{version: 1}
	resolver := &resolverStub{ct: citypemodel.CIType{Base: model.Base{ID: 1}, Name: "host"}}
	uc := NewUsecase(repo, resolver, nil)
	audit := AccessAuditEvent{ActorUserID: 7}
	policy := ACLPolicy{
		SubjectType: ACLSubjectRole, SubjectID: "viewer",
		ResourceType: ACLResourceModel, ResourceID: 1,
		Action: ACLActionWrite, Effect: ACLEffectAllow,
	}
	if _, _, err := uc.UpsertACLPolicy(context.Background(), policy, audit); err != nil {
		t.Fatalf("allow on existing model: %v", err)
	}
	policy.ResourceID = 2
	if _, _, err := uc.UpsertACLPolicy(context.Background(), policy, audit); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("allow on missing model error = %v, want ErrInvalid", err)
	}
	// A wildcard model allow (id 0) has no single row to check.
	policy.ResourceID = 0
	if _, _, err := uc.UpsertACLPolicy(context.Background(), policy, audit); err != nil {
		t.Fatalf("allow wildcard model: %v", err)
	}
}
