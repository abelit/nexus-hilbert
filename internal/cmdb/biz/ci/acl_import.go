package ci

import (
	"context"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// importAuthorizer evaluates row-level import permissions against one policy
// snapshot. Model and existing-instance/parent checks run before the single
// write transaction, so a denied row refuses the whole sheet instead of
// producing a partial import.
type importAuthorizer struct {
	u        *Usecase
	subject  ACLSubject
	policies []ACLPolicy
	enforce  bool
}

func (u *Usecase) newImportAuthorizer(ctx context.Context, subject ACLSubject, enforce bool) (*importAuthorizer, error) {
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
	return &importAuthorizer{u: u, subject: subject, policies: policies, enforce: enforce}, nil
}

func (a *importAuthorizer) decision(resource ACLResource, action string) bool {
	decision := EvaluateACL(ACLModeEnforce, a.subject, resource, action, a.policies)
	a.u.recordACLDecision(&decision, action)
	if !decision.Allowed && !a.enforce {
		a.u.log.Warn("cmdb: import acl shadow would deny",
			"action", action, "resource_type", resource.Type,
			"resource_id", resource.ID, "reason", decision.Reason)
		return true
	}
	return decision.Allowed
}

func (a *importAuthorizer) allowModel(typeID model.ID, action string) bool {
	if typeID <= 0 {
		return false
	}
	return a.decision(ACLResource{Type: ACLResourceModel, ID: typeID}, action)
}

func (a *importAuthorizer) allowCI(ciID, typeID model.ID, action string) bool {
	if ciID <= 0 || typeID <= 0 {
		return false
	}
	return a.decision(ACLResource{Type: ACLResourceCI, ID: ciID, ModelID: typeID}, action)
}

func (a *importAuthorizer) checkRows(plan *importPlan, rows []ImportRow, action string) error {
	parentTypes := make(map[int]model.ID, len(plan.relations))
	for _, rel := range plan.relations {
		parentTypes[rel.Index] = rel.ParentTypeID
	}
	for _, row := range rows {
		if !row.OK {
			continue
		}
		if row.InstanceID > 0 && !a.allowCI(row.InstanceID, plan.set.Type.ID, action) {
			return errs.ErrForbidden
		}
		for _, parent := range row.Parents {
			if !a.allowCI(parent.ParentID, parentTypes[parent.ColumnIndex], action) {
				return errs.ErrForbidden
			}
		}
	}
	return nil
}

// PreviewImportAuthorized validates a sheet for one caller subject. Enforce
// mode requires model read and read permission on every existing instance or
// parent the sheet would mention. Off and shadow modes keep the unscoped path.
func (u *Usecase) PreviewImportAuthorized(ctx context.Context, subject ACLSubject, req ImportRequest) (*ImportPreview, error) {
	mode := u.ACLMode()
	if mode == ACLModeOff {
		return u.PreviewImport(ctx, req)
	}
	auth, err := u.newImportAuthorizer(ctx, subject, mode == ACLModeEnforce)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: import shadow acl unavailable", "err", err)
			return u.PreviewImport(ctx, req)
		}
		return nil, err
	}
	return u.previewImport(ctx, req, auth)
}

// CommitImportAuthorized writes a sheet for one caller subject. Enforce mode
// requires model write and write permission on every existing instance or
// parent the sheet would update/relate, checked before the all-or-nothing
// transaction begins. Off and shadow modes keep the unscoped path.
func (u *Usecase) CommitImportAuthorized(ctx context.Context, subject ACLSubject, req ImportRequest) (*ImportResult, error) {
	mode := u.ACLMode()
	if mode == ACLModeOff {
		return u.CommitImport(ctx, req)
	}
	auth, err := u.newImportAuthorizer(ctx, subject, mode == ACLModeEnforce)
	if err != nil {
		if mode == ACLModeShadow {
			u.log.Warn("cmdb: import shadow acl unavailable", "err", err)
			return u.CommitImport(ctx, req)
		}
		return nil, err
	}
	return u.commitImport(ctx, req, auth)
}
