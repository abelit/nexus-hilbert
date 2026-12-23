package ci

import (
	"context"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// impactVisibility evaluates ACL for the nodes and edges an impact traversal
// touches. Decisions are cached by CI id so one traversal does not re-evaluate
// the same node; the policy snapshot is fixed for the request.
type impactVisibility struct {
	u             *Usecase
	subject       ACLSubject
	policies      []ACLPolicy
	enforce       bool
	known         map[model.ID]bool
	filteredNodes map[model.ID]bool
	filteredEdges map[model.ID]bool
}

func newImpactVisibility(u *Usecase, subject ACLSubject, policies []ACLPolicy, enforce bool) *impactVisibility {
	return &impactVisibility{
		u:             u,
		subject:       subject,
		policies:      policies,
		enforce:       enforce,
		known:         map[model.ID]bool{},
		filteredNodes: map[model.ID]bool{},
		filteredEdges: map[model.ID]bool{},
	}
}

func (v *impactVisibility) evaluateCI(id, typeID model.ID) bool {
	if v == nil {
		return true
	}
	if allowed, ok := v.known[id]; ok {
		return allowed
	}
	allowed := id > 0 && typeID > 0
	deniedAction, deniedReason := "", ""
	if allowed {
		resource := ACLResource{Type: ACLResourceCI, ID: id, ModelID: typeID}
		for _, action := range []string{ACLActionRead, ACLActionImpact} {
			decision := EvaluateACL(ACLModeEnforce, v.subject, resource, action, v.policies)
			if !decision.Allowed {
				allowed = false
				deniedAction, deniedReason = action, decision.Reason
				break
			}
		}
	}
	if !allowed && !v.enforce {
		if v.u != nil {
			v.u.log.Warn("cmdb: impact acl shadow would deny",
				"action", deniedAction, "resource_type", ACLResourceCI,
				"resource_id", id, "reason", deniedReason)
		}
		v.known[id] = true
		return true
	}
	v.known[id] = allowed
	if !allowed {
		v.filteredNodes[id] = true
	}
	return allowed
}

func (v *impactVisibility) allow(id, typeID model.ID) bool {
	return v.evaluateCI(id, typeID)
}

func (v *impactVisibility) filterEdges(edges []ImpactEdge) []ImpactEdge {
	if v == nil || len(edges) == 0 {
		return edges
	}
	out := make([]ImpactEdge, 0, len(edges))
	for _, edge := range edges {
		relationOK := true
		if edge.RelationID > 0 {
			decision := EvaluateACL(ACLModeEnforce, v.subject,
				ACLResource{Type: ACLResourceRelation, ID: edge.RelationID}, ACLActionRead, v.policies)
			relationOK = decision.Allowed
			if !relationOK {
				if !v.enforce {
					if v.u != nil {
						v.u.log.Warn("cmdb: impact acl shadow would deny",
							"action", ACLActionRead, "resource_type", ACLResourceRelation,
							"resource_id", edge.RelationID, "reason", decision.Reason)
					}
					relationOK = true
				} else {
					v.filteredEdges[edge.RelationID] = true
				}
			}
		}
		firstOK := v.evaluateCI(edge.FirstCIID, edge.FirstTypeID)
		secondOK := true
		if edge.SecondCIID > 0 {
			secondOK = v.evaluateCI(edge.SecondCIID, edge.SecondTypeID)
		}
		if relationOK && firstOK && secondOK {
			out = append(out, edge)
		}
	}
	return out
}

func (v *impactVisibility) summary() (bool, int) {
	if v == nil {
		return false, 0
	}
	count := len(v.filteredNodes) + len(v.filteredEdges)
	return count > 0, count
}

// ImpactAnalysisAuthorized runs an impact traversal for one caller subject.
// Enforce mode validates the start CI for read and impact, filters every
// traversal edge whose relation or endpoints are not visible, filters business
// service roll-ups the same way, reports the filtering through Filtered and
// FilteredCount, and bypasses the cross-request cache. Off and shadow modes
// keep the existing unscoped behavior.
func (u *Usecase) ImpactAnalysisAuthorized(ctx context.Context, subject ACLSubject, query ImpactQuery) (*ImpactResult, error) {
	mode := u.ACLMode()
	if mode == ACLModeOff {
		return u.ImpactAnalysis(ctx, query)
	}
	enforce := mode == ACLModeEnforce
	if u.repo == nil || u.types == nil {
		if !enforce {
			u.log.Warn("cmdb: impact shadow acl unavailable")
			return u.ImpactAnalysis(ctx, query)
		}
		return nil, errs.ErrNotWiredYet
	}
	query, err := normalizeImpactQuery(query)
	if err != nil {
		return nil, err
	}
	repo, ok := u.repo.(ACLPolicyRepo)
	if !ok {
		if !enforce {
			return u.ImpactAnalysis(ctx, query)
		}
		return nil, errs.ErrNotWiredYet
	}
	policies, err := u.aclPoliciesForDecision(ctx, repo)
	if err != nil {
		if !enforce {
			u.log.Warn("cmdb: impact shadow acl policy load failed", "err", err)
			return u.ImpactAnalysis(ctx, query)
		}
		return nil, err
	}
	global := EvaluateACL(ACLModeEnforce, subject, ACLResource{Type: ACLResourceGlobal}, ACLActionImpact, policies)
	u.recordACLDecision(&global, ACLActionImpact)
	if !global.Allowed {
		if enforce {
			return nil, errs.ErrForbidden
		}
		u.log.Warn("cmdb: impact acl shadow would deny",
			"action", ACLActionImpact, "resource_type", ACLResourceGlobal, "reason", global.Reason)
	}
	startCI, err := u.repo.LoadCI(ctx, query.StartCIID)
	if err != nil {
		return nil, err
	}
	if startCI == nil {
		return nil, ErrInstanceNotFound
	}
	vis := newImpactVisibility(u, subject, policies, enforce)
	if !vis.evaluateCI(startCI.ID, startCI.TypeID) {
		return nil, errs.ErrForbidden
	}
	delete(vis.filteredNodes, startCI.ID)
	res, err := u.impactAnalysis(ctx, query, vis)
	if err != nil {
		return nil, err
	}
	return res, nil
}
