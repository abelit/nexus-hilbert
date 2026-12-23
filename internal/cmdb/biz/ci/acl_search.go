package ci

import (
	"context"

	"github.com/abelit/nexus-hilbert/internal/cmdb/biz/search"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ciTypeLister is the optional store capability ACL search filtering needs:
// the set of models that may own visible instances. It is separate from
// QueryRepo so existing test doubles need not grow a method unrelated to the
// query language.
type ciTypeLister interface {
	ListCITypes(ctx context.Context) ([]search.Type, error)
}

// SearchAuthorized runs a search for a caller subject. In enforce mode it
// restricts the query itself — before counting, paging or facets — to models
// the subject may search and away from explicitly denied CIs, so an invisible
// instance cannot leak through totals or aggregation. Off and shadow modes
// keep the pre-ACL search behavior; shadow callers record would-deny at the
// HTTP decision point.
func (u *Usecase) SearchAuthorized(ctx context.Context, subject ACLSubject, req SearchRequest) (*SearchPage, error) {
	page, err := u.searchWithACLAction(ctx, subject, req, []string{ACLActionSearch})
	if err != nil {
		return nil, err
	}
	if err := u.redactSearchHits(ctx, subject, page); err != nil {
		return nil, err
	}
	return page, nil
}

// searchWithACLAction applies one or more ACL actions (for example search and
// export for a server-side export) to the global check and the query
// restriction before counting, paging or aggregation.
func (u *Usecase) searchWithACLAction(ctx context.Context, subject ACLSubject, req SearchRequest, actions []string) (*SearchPage, error) {
	if u.ACLMode() != ACLModeEnforce {
		if u.ACLMode() == ACLModeShadow {
			u.observeSearchACL(ctx, subject, actions)
		}
		return u.Search(ctx, req)
	}
	if u.repo == nil || u.types == nil {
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
	for _, action := range actions {
		global := EvaluateACL(ACLModeEnforce, subject, ACLResource{Type: ACLResourceGlobal}, action, policies)
		if !global.Allowed {
			return nil, errs.ErrForbidden
		}
	}
	lister, ok := u.repo.(ciTypeLister)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	types, err := lister.ListCITypes(ctx)
	if err != nil {
		return nil, err
	}
	allowedTypes := make([]model.ID, 0, len(types))
	for _, typ := range types {
		allowed := true
		for _, action := range actions {
			decision := EvaluateACL(ACLModeEnforce, subject, ACLResource{Type: ACLResourceModel, ID: typ.ID}, action, policies)
			u.recordACLDecision(&decision, action)
			if !decision.Allowed {
				allowed = false
			}
		}
		if allowed {
			allowedTypes = append(allowedTypes, typ.ID)
		}
	}
	actionSet := make(map[string]bool, len(actions))
	for _, action := range actions {
		actionSet[action] = true
	}
	deniedCIs := make([]model.ID, 0)
	seen := map[model.ID]bool{}
	for _, policy := range policies {
		if policy.ResourceType != ACLResourceCI || policy.ResourceID <= 0 ||
			!actionSet[policy.Action] || policy.Effect != ACLEffectDeny ||
			!aclPolicyMatchesSubject(policy, subject) || seen[policy.ResourceID] {
			continue
		}
		seen[policy.ResourceID] = true
		deniedCIs = append(deniedCIs, policy.ResourceID)
	}

	// No model is visible: keep the normal page envelope but match no rows.
	if len(types) > 0 && len(allowedTypes) == 0 {
		allowedTypes = []model.ID{0}
	}
	if len(allowedTypes) == 0 && len(deniedCIs) == 0 {
		return u.Search(ctx, req)
	}
	var restrict search.Node
	if len(allowedTypes) > 0 {
		restrict = &search.TypeTerm{Types: allowedTypes}
	}
	if len(deniedCIs) > 0 {
		excluded := &search.Not{Inner: &search.IDTerm{IDs: deniedCIs}}
		if restrict == nil {
			restrict = excluded
		} else {
			restrict = &search.And{Left: restrict, Right: excluded}
		}
	}
	return u.searchWith(ctx, req, restrict)
}

// observeSearchACL evaluates and logs would-deny decisions in shadow mode
// without changing the search result set.
func (u *Usecase) observeSearchACL(ctx context.Context, subject ACLSubject, actions []string) {
	if u == nil || u.repo == nil || len(actions) == 0 {
		return
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		return
	}
	policies, err := u.aclPoliciesForDecision(ctx, repo)
	if err != nil {
		u.log.Warn("cmdb: acl shadow policy load failed", "err", err)
		return
	}
	for _, action := range actions {
		decision := EvaluateACL(ACLModeShadow, subject, ACLResource{Type: ACLResourceGlobal}, action, policies)
		u.recordACLDecision(&decision, action)
		if !decision.Allowed {
			u.log.Warn("cmdb: acl shadow would deny",
				"action", action, "resource_type", ACLResourceGlobal, "reason", decision.Reason)
		}
	}
	if lister, ok := u.repo.(ciTypeLister); ok {
		types, err := lister.ListCITypes(ctx)
		if err != nil {
			u.log.Warn("cmdb: acl shadow model list failed", "err", err)
		} else {
			for _, typ := range types {
				for _, action := range actions {
					decision := EvaluateACL(ACLModeShadow, subject, ACLResource{Type: ACLResourceModel, ID: typ.ID}, action, policies)
					u.recordACLDecision(&decision, action)
					if !decision.Allowed {
						u.log.Warn("cmdb: acl shadow would deny",
							"action", action, "resource_type", ACLResourceModel,
							"resource_id", typ.ID, "reason", decision.Reason)
					}
				}
			}
		}
	}
	actionSet := make(map[string]bool, len(actions))
	for _, action := range actions {
		actionSet[action] = true
	}
	for _, policy := range policies {
		if policy.ResourceType == ACLResourceCI && policy.ResourceID > 0 &&
			actionSet[policy.Action] && policy.Effect == ACLEffectDeny &&
			aclPolicyMatchesSubject(policy, subject) {
			u.log.Warn("cmdb: acl shadow would deny",
				"action", policy.Action, "resource_type", ACLResourceCI,
				"resource_id", policy.ResourceID, "reason", "acl_deny")
		}
	}
}
