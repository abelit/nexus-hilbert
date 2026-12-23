package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func (h *Handler) registerACL(r chi.Router) {
	r.With(requireAdmin).Get("/v1/cmdb/acl/policies", h.listACLPolicies)
	r.With(requireAdmin).Post("/v1/cmdb/acl/policies", h.upsertACLPolicy)
	r.With(requireAdmin).Delete("/v1/cmdb/acl/policies/{id}", h.deleteACLPolicy)
}

func (h *Handler) listACLPolicies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := cibiz.ACLPolicyFilter{
		SubjectType:  strings.TrimSpace(q.Get("subject_type")),
		SubjectID:    strings.TrimSpace(q.Get("subject_id")),
		ResourceType: strings.TrimSpace(q.Get("resource_type")),
		Action:       strings.TrimSpace(q.Get("action")),
		Effect:       strings.TrimSpace(q.Get("effect")),
	}
	if raw := strings.TrimSpace(q.Get("resource_id")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.ResourceID = model.ID(n)
	}
	items, err := h.uc.ListACLPolicies(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type aclPolicyRequest struct {
	SubjectType  string `json:"subject_type"`
	SubjectID    string `json:"subject_id"`
	ResourceType string `json:"resource_type"`
	ResourceID   int64  `json:"resource_id"`
	Action       string `json:"action"`
	Effect       string `json:"effect"`
	Reason       string `json:"reason,omitempty"`
}

func (h *Handler) upsertACLPolicy(w http.ResponseWriter, r *http.Request) {
	t, ok := tenantctx.From(r.Context())
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	var req aclPolicyRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed acl policy: %v", errs.ErrInvalid, err))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	if req.ResourceID < 0 || req.ResourceID > int64(maxModelID) {
		writeErr(w, fmt.Errorf("%w: resource_id is out of range", errs.ErrInvalid))
		return
	}
	policy := cibiz.ACLPolicy{
		SubjectType: req.SubjectType, SubjectID: req.SubjectID,
		ResourceType: req.ResourceType, ResourceID: model.ID(req.ResourceID),
		Action: req.Action, Effect: req.Effect, Reason: req.Reason,
	}
	audit := accessAuditBase(r, t)
	saved, version, err := h.uc.UpsertACLPolicy(r.Context(), policy, audit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": saved, "version": version})
}

func (h *Handler) deleteACLPolicy(w http.ResponseWriter, r *http.Request) {
	t, ok := tenantctx.From(r.Context())
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	audit := accessAuditBase(r, t)
	version, err := h.uc.DeleteACLPolicy(r.Context(), id, audit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "version": version})
}

// aclSubjectForRequest converts verified middleware identity into the ACL
// subject shape. Machine tokens carry scopes/token_id and no user role.
func aclSubjectForRequest(r *http.Request, t tenantctx.Tenant) cibiz.ACLSubject {
	if claims, ok := auth.ClaimsFrom(r.Context()); ok && claims != nil && claims.Kind == "api" {
		return cibiz.ACLSubject{
			TokenID:  claims.TokenID,
			Scopes:   append([]string(nil), claims.Scopes...),
			TenantID: cibiz.DefaultAccessAuditTenantID,
		}
	}
	return cibiz.ACLSubject{
		UserID: auditActorID(t), Email: t.Email, Role: t.Role,
		IsSuperuser: t.IsSuperuser, TenantID: cibiz.DefaultAccessAuditTenantID,
	}
}

// enforceACL handles one evaluated decision. Shadow mode logs would-deny and
// lets the caller continue; enforce mode records a deny audit (best effort) and
// returns false. Evaluation errors are fail-closed outside shadow mode.
func (h *Handler) enforceACL(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, resource cibiz.ACLResource, action, sensitivity string, detail map[string]any, decision *cibiz.ACLDecision, err error) bool {
	mode := h.uc.ACLMode()
	if err != nil {
		if mode == cibiz.ACLModeShadow {
			slog.Default().Warn("cmdb: acl shadow evaluation failed",
				slog.String("action", action), slog.String("resource_type", resource.Type),
				slog.Int64("resource_id", int64(resource.ID)), slog.Any("err", err))
			return true
		}
		writeErr(w, err)
		return false
	}
	if decision == nil {
		writeErr(w, errs.ErrForbidden)
		return false
	}
	if mode == cibiz.ACLModeShadow && !decision.Allowed {
		slog.Default().Warn("cmdb: acl shadow would deny",
			slog.String("action", action), slog.String("resource_type", resource.Type),
			slog.Int64("resource_id", int64(resource.ID)), slog.String("reason", decision.Reason))
		return true
	}
	if mode == cibiz.ACLModeEnforce && !decision.Allowed {
		reason := decision.Reason
		if reason == "" {
			reason = "acl_deny"
		}
		if auditErr := h.recordAccessAudit(r, t, cibiz.AccessAuditEvent{
			Action: action, ResourceType: resource.Type, ResourceID: resource.ID,
			Sensitivity: sensitivity, Result: cibiz.AccessAuditResultDeny,
			ReasonCode: reason, Detail: detail,
		}); auditErr != nil {
			slog.Default().Warn("cmdb: acl denial audit failed",
				slog.String("action", action), slog.String("resource_type", resource.Type),
				slog.Int64("resource_id", int64(resource.ID)), slog.Any("err", auditErr))
		}
		writeErr(w, errs.ErrForbidden)
		return false
	}
	return true
}

// requireGlobalACL gates a whole module route on a global action. It is used
// for modules whose resources are not yet mapped to per-model/per-CI checks
// (DCIM/IPAM); explicit global deny or a role without the action still blocks.
func (h *Handler) requireGlobalACL(action, endpoint string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t, _ := tenantctx.From(r.Context())
			if !h.authorizeGlobalAction(w, r, t, action, map[string]any{"endpoint": endpoint}) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) authorizeGlobalAction(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	resource := cibiz.ACLResource{Type: cibiz.ACLResourceGlobal}
	decision, err := h.uc.AuthorizeAccess(r.Context(), subject, resource, action)
	return h.enforceACL(w, r, t, resource, action, "", detail, decision, err)
}

func (h *Handler) authorizeModelAction(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, ref, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	decision, resource, err := h.uc.AuthorizeModelRef(r.Context(), subject, ref, action)
	return h.enforceACL(w, r, t, resource, action, "", detail, decision, err)
}

func (h *Handler) authorizeCIAction(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, id model.ID, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	decision, resource, err := h.uc.AuthorizeCIAccess(r.Context(), subject, id, action)
	return h.enforceACL(w, r, t, resource, action, "", detail, decision, err)
}

func (h *Handler) authorizeRelationEndpoints(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, first, second model.ID, action string, detail map[string]any) bool {
	return h.authorizeCIActions(w, r, t, []model.ID{first, second}, action, detail)
}

// authorizeExistingRelationEndpoints is for idempotent deletes: an endpoint
// that is already gone has no edge to protect, so it is skipped rather than
// turning the no-op delete into a 404 under enforce mode.
func (h *Handler) authorizeExistingRelationEndpoints(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, first, second model.ID, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	seen := map[model.ID]bool{}
	for _, id := range []model.ID{first, second} {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		decision, resource, exists, err := h.uc.AuthorizeExistingCIAccess(r.Context(), subject, id, action)
		if err != nil {
			if !h.enforceACL(w, r, t, resource, action, "", detail, nil, err) {
				return false
			}
			continue
		}
		if !exists {
			continue
		}
		if !h.enforceACL(w, r, t, resource, action, "", detail, decision, nil) {
			return false
		}
	}
	return true
}

func (h *Handler) authorizeCIActions(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, ids []model.ID, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	seen := make(map[model.ID]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		decision, resource, err := h.uc.AuthorizeCIAccess(r.Context(), subject, id, action)
		if !h.enforceACL(w, r, t, resource, action, "", detail, decision, err) {
			return false
		}
	}
	return true
}

func (h *Handler) authorizeRelationAction(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, relationID model.ID, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	decision, resource, err := h.uc.AuthorizeRelationAccess(r.Context(), subject, relationID, action)
	return h.enforceACL(w, r, t, resource, action, "", detail, decision, err)
}

// authorizeSensitive evaluates ACL for a sensitive action. It returns true when
// the caller may continue.
func (h *Handler) authorizeSensitive(w http.ResponseWriter, r *http.Request, t tenantctx.Tenant, id model.ID, action string, detail map[string]any) bool {
	subject := aclSubjectForRequest(r, t)
	decision, resource, err := h.uc.AuthorizeCIAccess(r.Context(), subject, id, action)
	return h.enforceACL(w, r, t, resource, action, "secret", detail, decision, err)
}
