package ci

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// ACL modes (RFC-013). Off preserves the pre-ACL behavior; shadow evaluates
// and reports would-deny decisions without enforcing; enforce denies at wired
// entry points.
type ACLMode string

const (
	ACLModeOff     ACLMode = "off"
	ACLModeShadow  ACLMode = "shadow"
	ACLModeEnforce ACLMode = "enforce"
)

// Policy subjects.
const (
	ACLSubjectUser   = "user"
	ACLSubjectRole   = "role"
	ACLSubjectTenant = "tenant"
	ACLSubjectToken  = "token"
)

// Policy resources.
const (
	ACLResourceGlobal    = "global"
	ACLResourceModel     = "model"
	ACLResourceCI        = "ci"
	ACLResourceRelation  = "relation"
	ACLResourceAttribute = "attribute"
)

// Policy actions. The sensitive actions reuse the access-audit vocabulary so
// one decision can be logged consistently.
const (
	ACLActionRead            = "read"
	ACLActionSearch          = "search"
	ACLActionImpact          = "impact"
	ACLActionWrite           = "write"
	ACLActionDelete          = "delete"
	ACLActionExport          = "export"
	ACLActionPasswordRead    = AccessAuditActionPasswordRead
	ACLActionReadSensitive   = AccessAuditActionReadSensitive
	ACLActionManageSchema    = "manage_schema"
	ACLActionManageACL       = "manage_acl"
	ACLActionAuditRead       = "audit_read"
	ACLActionResolveIdentity = "resolve_identity"
	ACLActionLinkIdentity    = "link_identity"
	ACLActionProjectionWrite = "projection_write"
)

const (
	ACLEffectAllow = "allow"
	ACLEffectDeny  = "deny"
)

// ACLPolicy is one access-control rule as the API presents it.
type ACLPolicy struct {
	ID           model.ID  `json:"id"`
	SubjectType  string    `json:"subject_type"`
	SubjectID    string    `json:"subject_id"`
	ResourceType string    `json:"resource_type"`
	ResourceID   model.ID  `json:"resource_id"`
	Action       string    `json:"action"`
	Effect       string    `json:"effect"`
	Reason       string    `json:"reason,omitempty"`
	CreatedBy    model.ID  `json:"created_by,omitempty"`
	CreatedAt    time.Time `json:"created_at,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

// ACLPolicyFilter narrows a policy listing.
type ACLPolicyFilter struct {
	SubjectType  string
	SubjectID    string
	ResourceType string
	ResourceID   model.ID
	Action       string
	Effect       string
}

// ACLPolicyList is the admin list response.
type ACLPolicyList struct {
	Items   []ACLPolicy `json:"items"`
	Total   int         `json:"total"`
	Version model.ID    `json:"version"`
}

// ACLSubject is the verified caller identity used for one decision.
type ACLSubject struct {
	UserID      model.ID
	Email       string
	Role        string
	IsSuperuser bool
	TenantID    string
	TokenID     string
	Scopes      []string
}

// ACLResource identifies the target of a decision. ModelID is optional and
// lets a CI inherit a model-level rule; ResourceID 0 on a model/global policy
// means all models within the tenant.
type ACLResource struct {
	Type     string
	ID       model.ID
	ModelID  model.ID
	TenantID string
}

// ACLDecision is the explainable result of one access evaluation.
type ACLDecision struct {
	Allowed  bool     `json:"allowed"`
	Effect   string   `json:"effect"`
	Reason   string   `json:"reason"`
	Mode     ACLMode  `json:"mode"`
	PolicyID model.ID `json:"policy_id,omitempty"`
	Default  bool     `json:"default"`
}

// ACLPolicyRepo persists policies, advances the policy version and writes the
// policy_change audit row in the same transaction.
type ACLPolicyRepo interface {
	ListACLPolicies(ctx context.Context, filter ACLPolicyFilter) ([]ACLPolicy, error)
	UpsertACLPolicy(ctx context.Context, policy ACLPolicy, audit AccessAuditEvent) (*ACLPolicy, model.ID, error)
	DeleteACLPolicy(ctx context.Context, id model.ID, audit AccessAuditEvent) (bool, model.ID, error)
	ACLPolicyVersion(ctx context.Context) (model.ID, error)
}

var validACLSubjects = map[string]bool{
	ACLSubjectUser: true, ACLSubjectRole: true, ACLSubjectTenant: true, ACLSubjectToken: true,
}

var validACLResources = map[string]bool{
	ACLResourceGlobal: true, ACLResourceModel: true, ACLResourceCI: true,
	ACLResourceRelation: true, ACLResourceAttribute: true,
}

var validACLActions = map[string]bool{
	ACLActionRead: true, ACLActionSearch: true, ACLActionImpact: true,
	ACLActionWrite: true, ACLActionDelete: true, ACLActionExport: true,
	ACLActionPasswordRead: true, ACLActionReadSensitive: true,
	ACLActionManageSchema: true, ACLActionManageACL: true, ACLActionAuditRead: true,
	ACLActionResolveIdentity: true, ACLActionLinkIdentity: true, ACLActionProjectionWrite: true,
}

// NormalizeACLMode maps an environment/config value to a supported mode.
func NormalizeACLMode(raw string) ACLMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ACLModeShadow):
		return ACLModeShadow
	case string(ACLModeEnforce):
		return ACLModeEnforce
	default:
		return ACLModeOff
	}
}

// WithACLMode configures the RFC-013 enforcement mode. Unknown values map to
// off so a typo cannot silently lock out users.
func (u *Usecase) WithACLMode(mode ACLMode) *Usecase {
	if u != nil {
		u.aclMode = NormalizeACLMode(string(mode))
		u.invalidateACLCache()
	}
	return u
}

type aclPolicyCacheEntry struct {
	version  model.ID
	policies []ACLPolicy
}

func (u *Usecase) invalidateACLCache() {
	if u == nil {
		return
	}
	u.aclCacheMu.Lock()
	u.aclCache = nil
	u.aclCacheMu.Unlock()
}

func (u *Usecase) aclPoliciesForDecision(ctx context.Context, repo ACLPolicyRepo) ([]ACLPolicy, error) {
	tenant := tenantctx.ID(ctx)
	version, err := repo.ACLPolicyVersion(ctx)
	if err != nil {
		return nil, err
	}
	u.recordACLPolicyVersion(version)
	u.aclCacheMu.RLock()
	entry, ok := u.aclCache[tenant]
	if ok && entry.version == version {
		policies := entry.policies
		u.aclCacheMu.RUnlock()
		return policies, nil
	}
	u.aclCacheMu.RUnlock()
	policies, err := repo.ListACLPolicies(ctx, ACLPolicyFilter{})
	if err != nil {
		return nil, err
	}
	u.aclCacheMu.Lock()
	if u.aclCache == nil {
		u.aclCache = map[string]aclPolicyCacheEntry{}
	}
	u.aclCache[tenant] = aclPolicyCacheEntry{version: version, policies: policies}
	u.aclCacheMu.Unlock()
	return policies, nil
}

// ACLMode returns the effective mode (off when unset).
func (u *Usecase) ACLMode() ACLMode {
	if u == nil {
		return ACLModeOff
	}
	return NormalizeACLMode(string(u.aclMode))
}

func normalizeACLPolicy(in ACLPolicy, actor model.ID) (ACLPolicy, error) {
	in.SubjectType = strings.ToLower(strings.TrimSpace(in.SubjectType))
	in.SubjectID = strings.TrimSpace(in.SubjectID)
	in.ResourceType = strings.ToLower(strings.TrimSpace(in.ResourceType))
	in.Action = strings.ToLower(strings.TrimSpace(in.Action))
	in.Effect = strings.ToLower(strings.TrimSpace(in.Effect))
	in.Reason = truncateAuditString(in.Reason, 512)
	if in.CreatedBy == 0 {
		in.CreatedBy = actor
	}
	if !validACLSubjects[in.SubjectType] {
		return in, fmt.Errorf("%w: unknown acl subject_type %q", errs.ErrInvalid, in.SubjectType)
	}
	if in.SubjectID == "" || len(in.SubjectID) > 128 {
		return in, fmt.Errorf("%w: acl subject_id must be 1-128 characters", errs.ErrInvalid)
	}
	switch in.SubjectType {
	case ACLSubjectUser:
		if n, err := strconv.ParseUint(in.SubjectID, 10, 64); err != nil || n == 0 {
			return in, fmt.Errorf("%w: user subject_id must be a positive numeric id", errs.ErrInvalid)
		}
	case ACLSubjectRole:
		if in.SubjectID != "admin" && in.SubjectID != "user" && in.SubjectID != "viewer" {
			return in, fmt.Errorf("%w: unknown role subject_id %q", errs.ErrInvalid, in.SubjectID)
		}
	}
	if !validACLResources[in.ResourceType] {
		return in, fmt.Errorf("%w: unknown acl resource_type %q", errs.ErrInvalid, in.ResourceType)
	}
	if in.ResourceID < 0 {
		return in, fmt.Errorf("%w: acl resource_id must not be negative", errs.ErrInvalid)
	}
	if in.ResourceType == ACLResourceGlobal && in.ResourceID != 0 {
		return in, fmt.Errorf("%w: global policy resource_id must be 0", errs.ErrInvalid)
	}
	if (in.ResourceType == ACLResourceCI || in.ResourceType == ACLResourceRelation || in.ResourceType == ACLResourceAttribute) && in.ResourceID <= 0 {
		return in, fmt.Errorf("%w: %s policy requires a positive resource_id", errs.ErrInvalid, in.ResourceType)
	}
	if !validACLActions[in.Action] {
		return in, fmt.Errorf("%w: unknown acl action %q", errs.ErrInvalid, in.Action)
	}
	if in.Effect != ACLEffectAllow && in.Effect != ACLEffectDeny {
		return in, fmt.Errorf("%w: acl effect must be allow or deny", errs.ErrInvalid)
	}
	return in, nil
}

// validateACLResourceExists enforces the RFC-013 rule that allow policies name
// a live resource while deny policies may be pre-created before the resource
// exists (useful for grayscale rollout). A model or global wildcard (id 0) has
// no single row to look up.
func (u *Usecase) validateACLResourceExists(ctx context.Context, policy ACLPolicy) error {
	if policy.Effect != ACLEffectAllow || policy.ResourceID == 0 {
		return nil
	}
	switch policy.ResourceType {
	case ACLResourceGlobal:
		return nil
	case ACLResourceModel:
		if u.types == nil {
			return errs.ErrNotWiredYet
		}
		set, err := u.types.ResolveForCI(ctx, strconv.FormatUint(uint64(policy.ResourceID), 10))
		if err != nil {
			return err
		}
		if set == nil {
			return fmt.Errorf("%w: acl model resource %d does not exist", errs.ErrInvalid, policy.ResourceID)
		}
	case ACLResourceCI:
		if u.repo == nil {
			return errs.ErrNotWiredYet
		}
		ci, err := u.repo.LoadCI(ctx, policy.ResourceID)
		if err != nil {
			return err
		}
		if ci == nil {
			return fmt.Errorf("%w: acl ci resource %d does not exist", errs.ErrInvalid, policy.ResourceID)
		}
	case ACLResourceRelation:
		if u.repo == nil {
			return errs.ErrNotWiredYet
		}
		repo, ok := u.repo.(RelationRepo)
		if !ok {
			return errs.ErrNotWiredYet
		}
		rel, err := repo.LoadRelation(ctx, policy.ResourceID)
		if err != nil {
			return err
		}
		if rel == nil {
			return fmt.Errorf("%w: acl relation resource %d does not exist", errs.ErrInvalid, policy.ResourceID)
		}
	case ACLResourceAttribute:
		if u.repo == nil {
			return errs.ErrNotWiredYet
		}
		repo, ok := u.repo.(QueryRepo)
		if !ok {
			return errs.ErrNotWiredYet
		}
		attrs, err := repo.QueryAttributes(ctx, []string{strconv.FormatUint(uint64(policy.ResourceID), 10)})
		if err != nil {
			return err
		}
		if len(attrs) == 0 {
			return fmt.Errorf("%w: acl attribute resource %d does not exist", errs.ErrInvalid, policy.ResourceID)
		}
	}
	return nil
}

func normalizeACLPolicyAudit(event AccessAuditEvent, actor model.ID, reasonCode string, detail map[string]any) AccessAuditEvent {
	event.Action = AccessAuditActionPolicyChange
	event.ResourceType = ACLResourceGlobal
	event.ResourceID = 0
	event.Result = AccessAuditResultAllow
	event.ReasonCode = reasonCode
	event.Detail = detail
	if event.ActorUserID == 0 {
		event.ActorUserID = actor
	}
	return event
}

// ListACLPolicies returns active policies and the current policy generation.
func (u *Usecase) ListACLPolicies(ctx context.Context, filter ACLPolicyFilter) (*ACLPolicyList, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	items, err := repo.ListACLPolicies(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []ACLPolicy{}
	}
	version, err := repo.ACLPolicyVersion(ctx)
	if err != nil {
		return nil, err
	}
	return &ACLPolicyList{Items: items, Total: len(items), Version: version}, nil
}

// UpsertACLPolicy creates or updates one policy. The policy write, version
// marker and policy_change audit row are committed in one store transaction.
func (u *Usecase) UpsertACLPolicy(ctx context.Context, policy ACLPolicy, audit AccessAuditEvent) (*ACLPolicy, model.ID, error) {
	if u.repo == nil {
		return nil, 0, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return nil, 0, errs.ErrNotWiredYet
	}
	policy, err := normalizeACLPolicy(policy, audit.ActorUserID)
	if err != nil {
		return nil, 0, err
	}
	if err := u.validateACLResourceExists(ctx, policy); err != nil {
		return nil, 0, err
	}
	audit = normalizeACLPolicyAudit(audit, policy.CreatedBy, "acl_policy_upsert", map[string]any{
		"subject_type": policy.SubjectType, "subject_id": policy.SubjectID,
		"resource_type": policy.ResourceType, "resource_id": policy.ResourceID,
		"action": policy.Action, "effect": policy.Effect, "reason": policy.Reason,
	})
	audit, err = u.normalizeAccessAuditEvent(audit)
	if err != nil {
		return nil, 0, err
	}
	saved, version, err := repo.UpsertACLPolicy(ctx, policy, audit)
	if err == nil {
		u.invalidateACLCache()
		u.recordACLPolicyVersion(version)
	}
	return saved, version, err
}

// DeleteACLPolicy soft-deletes one policy and appends a version/audit row.
func (u *Usecase) DeleteACLPolicy(ctx context.Context, id model.ID, audit AccessAuditEvent) (model.ID, error) {
	if u.repo == nil {
		return 0, errs.ErrNotWiredYet
	}
	if id <= 0 {
		return 0, errs.ErrInvalid
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return 0, errs.ErrNotWiredYet
	}
	audit = normalizeACLPolicyAudit(audit, audit.ActorUserID, "acl_policy_delete", map[string]any{"policy_id": id})
	audit, err := u.normalizeAccessAuditEvent(audit)
	if err != nil {
		return 0, err
	}
	deleted, version, err := repo.DeleteACLPolicy(ctx, id, audit)
	if err != nil {
		return 0, err
	}
	if !deleted {
		return 0, fmt.Errorf("%w: acl policy %d", errs.ErrNotFound, id)
	}
	u.invalidateACLCache()
	u.recordACLPolicyVersion(version)
	return version, nil
}

// AuthorizeAccess evaluates one decision with the configured mode. In off mode
// it returns allow without touching policy storage; shadow/enforce load the
// current policies and return the would-be decision.
func (u *Usecase) AuthorizeAccess(ctx context.Context, subject ACLSubject, resource ACLResource, action string) (*ACLDecision, error) {
	mode := u.ACLMode()
	if mode == ACLModeOff {
		decision := &ACLDecision{Allowed: true, Effect: ACLEffectAllow, Reason: "mode_off", Mode: mode}
		u.recordACLDecision(decision, action)
		return decision, nil
	}
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	policies, err := u.aclPoliciesForDecision(ctx, repo)
	if err != nil {
		return nil, err
	}
	decision := EvaluateACL(mode, subject, resource, action, policies)
	u.recordACLDecision(&decision, action)
	return &decision, nil
}

// AuthorizeGlobalAction evaluates a global capability (module-level read,
// projection_write, identity resolve/link, ...) for one caller subject.
func (u *Usecase) AuthorizeGlobalAction(ctx context.Context, subject ACLSubject, action string) (*ACLDecision, error) {
	return u.AuthorizeAccess(ctx, subject, ACLResource{Type: ACLResourceGlobal}, action)
}

// AuthorizeModelRef evaluates a model-level operation after resolving ref.
// Off mode short-circuits without touching the type resolver or policy store.
func (u *Usecase) AuthorizeModelRef(ctx context.Context, subject ACLSubject, ref, action string) (*ACLDecision, ACLResource, error) {
	resource := ACLResource{Type: ACLResourceModel}
	if u.ACLMode() == ACLModeOff {
		return &ACLDecision{Allowed: true, Effect: ACLEffectAllow, Reason: "mode_off", Mode: ACLModeOff}, resource, nil
	}
	if u.types == nil {
		return nil, resource, errs.ErrNotWiredYet
	}
	set, err := u.types.ResolveForCI(ctx, ref)
	if err != nil {
		return nil, resource, err
	}
	if set == nil {
		return nil, resource, fmt.Errorf("%w: model %q", ErrTypeNotFound, ref)
	}
	resource.ID = set.Type.ID
	decision, err := u.AuthorizeAccess(ctx, subject, resource, action)
	return decision, resource, err
}

// AuthorizeCIAccess evaluates a CI-level operation and returns the resolved
// resource (including ModelID for model-rule inheritance). Off mode
// short-circuits without loading the CI.
func (u *Usecase) AuthorizeCIAccess(ctx context.Context, subject ACLSubject, ciID model.ID, action string) (*ACLDecision, ACLResource, error) {
	decision, resource, _, err := u.authorizeCIAccess(ctx, subject, ciID, action, false)
	return decision, resource, err
}

// AuthorizeExistingCIAccess is AuthorizeCIAccess for idempotent operations: a
// missing CI is reported with exists=false instead of an error so a DELETE
// whose target is already gone can stay a no-op. When exists is true the
// decision is enforced exactly like AuthorizeCIAccess.
func (u *Usecase) AuthorizeExistingCIAccess(ctx context.Context, subject ACLSubject, ciID model.ID, action string) (*ACLDecision, ACLResource, bool, error) {
	return u.authorizeCIAccess(ctx, subject, ciID, action, true)
}

func (u *Usecase) authorizeCIAccess(ctx context.Context, subject ACLSubject, ciID model.ID, action string, allowMissing bool) (*ACLDecision, ACLResource, bool, error) {
	resource := ACLResource{Type: ACLResourceCI, ID: ciID}
	mode := u.ACLMode()
	if mode == ACLModeOff {
		return &ACLDecision{Allowed: true, Effect: ACLEffectAllow, Reason: "mode_off", Mode: mode}, resource, true, nil
	}
	if u.repo == nil {
		return nil, resource, false, errs.ErrNotWiredYet
	}
	ci, err := u.repo.LoadCI(ctx, ciID)
	if err != nil {
		return nil, resource, false, err
	}
	if ci == nil {
		if allowMissing {
			return &ACLDecision{Allowed: true, Effect: ACLEffectAllow, Reason: "resource_absent", Mode: mode}, resource, false, nil
		}
		return nil, resource, false, ErrInstanceNotFound
	}
	resource.ModelID = ci.TypeID
	decision, err := u.AuthorizeAccess(ctx, subject, resource, action)
	return decision, resource, true, err
}

// AuthorizeRelationAccess evaluates an edge operation by id. It checks the
// relation resource itself and, when that is allowed, both endpoint instances so
// a model-level CI rule cannot be bypassed by deleting the edge.
func (u *Usecase) AuthorizeRelationAccess(ctx context.Context, subject ACLSubject, relationID model.ID, action string) (*ACLDecision, ACLResource, error) {
	resource := ACLResource{Type: ACLResourceRelation, ID: relationID}
	if u.ACLMode() == ACLModeOff {
		return &ACLDecision{Allowed: true, Effect: ACLEffectAllow, Reason: "mode_off", Mode: ACLModeOff}, resource, nil
	}
	if u.repo == nil {
		return nil, resource, errs.ErrNotWiredYet
	}
	rel, err := u.repo.LoadRelation(ctx, relationID)
	if err != nil {
		return nil, resource, err
	}
	if rel == nil {
		return nil, resource, fmt.Errorf("%w: %d", ErrRelationNotFound, relationID)
	}
	decision, err := u.AuthorizeAccess(ctx, subject, resource, action)
	if err != nil || decision == nil || !decision.Allowed {
		return decision, resource, err
	}
	for _, ciID := range []model.ID{rel.FirstCIID, rel.SecondCIID} {
		endpointDecision, endpointResource, endpointErr := u.AuthorizeCIAccess(ctx, subject, ciID, action)
		if endpointErr != nil || endpointDecision == nil || !endpointDecision.Allowed {
			return endpointDecision, endpointResource, endpointErr
		}
	}
	return decision, resource, nil
}

// EvaluateACL is the pure RFC-013 decision function: superuser bypass, explicit
// deny over allow, then the built-in role/scope default matrix. Mode is carried
// on the result so shadow callers can report a would-deny without enforcing it.
func EvaluateACL(mode ACLMode, subject ACLSubject, resource ACLResource, action string, policies []ACLPolicy) ACLDecision {
	mode = NormalizeACLMode(string(mode))
	decision := ACLDecision{Mode: mode}
	if mode == ACLModeOff {
		decision.Allowed = true
		decision.Effect = ACLEffectAllow
		decision.Reason = "mode_off"
		return decision
	}
	if subject.IsSuperuser {
		decision.Allowed = true
		decision.Effect = ACLEffectAllow
		decision.Reason = "superuser"
		return decision
	}
	action = strings.ToLower(strings.TrimSpace(action))
	resource.Type = strings.ToLower(strings.TrimSpace(resource.Type))
	var denyPolicy, allowPolicy *ACLPolicy
	for i := range policies {
		policy := policies[i]
		if !aclPolicyMatchesSubject(policy, subject) || !aclPolicyMatchesResource(policy, resource) || policy.Action != action {
			continue
		}
		if policy.Effect == ACLEffectDeny && denyPolicy == nil {
			denyPolicy = &policies[i]
		}
		if policy.Effect == ACLEffectAllow && allowPolicy == nil {
			allowPolicy = &policies[i]
		}
	}
	if denyPolicy != nil {
		decision.Allowed = false
		decision.Effect = ACLEffectDeny
		decision.Reason = "acl_deny"
		decision.PolicyID = denyPolicy.ID
		return decision
	}
	if allowPolicy != nil {
		decision.Allowed = true
		decision.Effect = ACLEffectAllow
		decision.Reason = "acl_allow"
		decision.PolicyID = allowPolicy.ID
		return decision
	}
	decision.Default = true
	if aclRoleDefault(subject, action) {
		decision.Allowed = true
		decision.Effect = ACLEffectAllow
		decision.Reason = "role_default"
	} else {
		decision.Allowed = false
		decision.Effect = ACLEffectDeny
		decision.Reason = "default_deny"
	}
	return decision
}

func aclPolicyMatchesSubject(policy ACLPolicy, subject ACLSubject) bool {
	switch policy.SubjectType {
	case ACLSubjectUser:
		return subject.UserID > 0 && policy.SubjectID == strconv.FormatUint(uint64(subject.UserID), 10)
	case ACLSubjectRole:
		return subject.Role != "" && policy.SubjectID == subject.Role
	case ACLSubjectTenant:
		tenant := strings.TrimSpace(subject.TenantID)
		if tenant == "" {
			tenant = DefaultAccessAuditTenantID
		}
		return policy.SubjectID == tenant
	case ACLSubjectToken:
		return subject.TokenID != "" && policy.SubjectID == subject.TokenID
	default:
		return false
	}
}

func aclPolicyMatchesResource(policy ACLPolicy, resource ACLResource) bool {
	if policy.ResourceType == resource.Type {
		if policy.ResourceID == resource.ID {
			return true
		}
		if policy.ResourceID == 0 && (policy.ResourceType == ACLResourceGlobal || policy.ResourceType == ACLResourceModel) {
			return true
		}
	}
	// A CI or attribute inherits a model-level rule when the caller supplied
	// the owning model id. A model rule with resource_id 0 is the model wildcard.
	if resource.ModelID > 0 && policy.ResourceType == ACLResourceModel {
		return policy.ResourceID == 0 || policy.ResourceID == resource.ModelID
	}
	return false
}

// aclRoleDefault implements the RFC-013 default matrix used when no explicit
// policy matches. It is role/scope based and deliberately independent of
// resource ids; admins bypass earlier via role default, superusers earlier still.
func aclRoleDefault(subject ACLSubject, action string) bool {
	role := strings.ToLower(strings.TrimSpace(subject.Role))
	if role == "admin" {
		return true
	}
	switch role {
	case "user":
		switch action {
		case ACLActionRead, ACLActionSearch, ACLActionImpact, ACLActionWrite, ACLActionDelete, ACLActionExport, ACLActionResolveIdentity:
			return true
		default:
			return false
		}
	case "viewer":
		switch action {
		case ACLActionRead, ACLActionSearch, ACLActionImpact, ACLActionResolveIdentity:
			return true
		default:
			return false
		}
	}
	if subject.TokenID != "" {
		for _, scope := range subject.Scopes {
			switch strings.TrimSpace(scope) {
			case "cmdb:read":
				if action == ACLActionRead || action == ACLActionSearch || action == ACLActionImpact || action == ACLActionResolveIdentity {
					return true
				}
			case "cmdb:write":
				if action == ACLActionRead || action == ACLActionSearch || action == ACLActionImpact ||
					action == ACLActionWrite || action == ACLActionDelete || action == ACLActionResolveIdentity {
					return true
				}
			case "cmdb:projection":
				if action == ACLActionProjectionWrite {
					return true
				}
			}
		}
	}
	return false
}
