package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// ACLGate is the RFC-013 authorization surface the discovery handler needs.
// It is optional so handler tests and deployments without a wired CMDB use
// case keep the historical behavior.
type ACLGate interface {
	ACLMode() cibiz.ACLMode
	AuthorizeGlobalAction(ctx context.Context, subject cibiz.ACLSubject, action string) (*cibiz.ACLDecision, error)
	RecordAccessAudit(ctx context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error)
}

// ResourceACLGate is the optional per-model/per-CI authorization surface.
// The wired *cibiz.Usecase implements it; fake gates in tests may only
// implement ACLGate and fall back to module-level gating.
type ResourceACLGate interface {
	AuthorizeModelRef(ctx context.Context, subject cibiz.ACLSubject, ref, action string) (*cibiz.ACLDecision, cibiz.ACLResource, error)
	AuthorizeCIAccess(ctx context.Context, subject cibiz.ACLSubject, ciID model.ID, action string) (*cibiz.ACLDecision, cibiz.ACLResource, error)
}

// WithACL attaches the RFC-013 authorization gate.
func (h *Handler) WithACL(gate ACLGate) *Handler {
	if h != nil {
		h.acl = gate
	}
	return h
}

func discoveryACLSubject(r *http.Request) cibiz.ACLSubject {
	tenant := tenantctx.ID(r.Context())
	if claims, ok := auth.ClaimsFrom(r.Context()); ok && claims != nil {
		if claims.Kind == "api" {
			return cibiz.ACLSubject{
				TokenID:  claims.TokenID,
				Scopes:   append([]string(nil), claims.Scopes...),
				TenantID: tenant,
			}
		}
		return cibiz.ACLSubject{
			UserID: model.ID(claims.UserID), Email: claims.Email, Role: claims.Role,
			IsSuperuser: claims.IsSuperuser, TenantID: tenant,
		}
	}
	if t, ok := tenantctx.From(r.Context()); ok {
		return cibiz.ACLSubject{
			UserID: model.ID(t.UserID), Email: t.Email, Role: t.Role,
			IsSuperuser: t.IsSuperuser, TenantID: tenant,
		}
	}
	return cibiz.ACLSubject{TenantID: tenant}
}

// guard gates one route on a global action. Shadow mode logs would-deny and
// allows; enforce mode records a best-effort deny audit and returns 403;
// evaluation errors fail closed outside shadow mode.
func (h *Handler) guard(action, endpoint string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if h == nil || h.acl == nil {
				next.ServeHTTP(w, r)
				return
			}
			mode := h.acl.ACLMode()
			if mode == cibiz.ACLModeOff {
				next.ServeHTTP(w, r)
				return
			}
			subject := discoveryACLSubject(r)
			decision, err := h.acl.AuthorizeGlobalAction(r.Context(), subject, action)
			if err != nil {
				if mode == cibiz.ACLModeShadow {
					slog.Default().Warn("cmdb: discovery acl shadow evaluation failed",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", err))
					next.ServeHTTP(w, r)
					return
				}
				writeErr(w, err)
				return
			}
			if decision == nil || !decision.Allowed {
				reason := "acl_deny"
				if decision != nil && decision.Reason != "" {
					reason = decision.Reason
				}
				if mode == cibiz.ACLModeShadow {
					slog.Default().Warn("cmdb: discovery acl shadow would deny",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.String("reason", reason))
					next.ServeHTTP(w, r)
					return
				}
				if _, auditErr := h.acl.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
					Action: action, ResourceType: cibiz.ACLResourceGlobal, Result: cibiz.AccessAuditResultDeny,
					ReasonCode: reason, Detail: map[string]any{"endpoint": endpoint},
				}); auditErr != nil {
					slog.Default().Warn("cmdb: discovery acl denial audit failed",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", auditErr))
				}
				writeErr(w, errs.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) enforceResource(w http.ResponseWriter, r *http.Request, resource cibiz.ACLResource, action, endpoint string, decision *cibiz.ACLDecision, err error, mode cibiz.ACLMode) bool {
	if err != nil {
		if mode == cibiz.ACLModeShadow {
			slog.Default().Warn("cmdb: discovery resource acl shadow evaluation failed",
				slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", err))
			return true
		}
		writeErr(w, err)
		return false
	}
	if decision == nil || !decision.Allowed {
		reason := "acl_deny"
		if decision != nil && decision.Reason != "" {
			reason = decision.Reason
		}
		if mode == cibiz.ACLModeShadow {
			slog.Default().Warn("cmdb: discovery resource acl shadow would deny",
				slog.String("action", action), slog.String("endpoint", endpoint),
				slog.String("resource_type", resource.Type), slog.Int64("resource_id", int64(resource.ID)),
				slog.String("reason", reason))
			return true
		}
		if _, auditErr := h.acl.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
			Action: action, ResourceType: resource.Type, ResourceID: resource.ID,
			Result: cibiz.AccessAuditResultDeny, ReasonCode: reason,
			Detail: map[string]any{"endpoint": endpoint},
		}); auditErr != nil {
			slog.Default().Warn("cmdb: discovery resource acl denial audit failed",
				slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", auditErr))
		}
		writeErr(w, errs.ErrForbidden)
		return false
	}
	return true
}

func (h *Handler) authorizeModelRef(w http.ResponseWriter, r *http.Request, ref, action, endpoint string) bool {
	if h == nil || h.acl == nil {
		return true
	}
	mode := h.acl.ACLMode()
	if mode == cibiz.ACLModeOff {
		return true
	}
	gate, ok := h.acl.(ResourceACLGate)
	if !ok {
		return true
	}
	subject := discoveryACLSubject(r)
	decision, resource, err := gate.AuthorizeModelRef(r.Context(), subject, ref, action)
	return h.enforceResource(w, r, resource, action, endpoint, decision, err, mode)
}

func (h *Handler) authorizeModelID(w http.ResponseWriter, r *http.Request, id model.ID, action, endpoint string) bool {
	if id <= 0 {
		return true
	}
	return h.authorizeModelRef(w, r, fmt.Sprint(id), action, endpoint)
}

func (h *Handler) authorizeCIAccess(w http.ResponseWriter, r *http.Request, ciID model.ID, action, endpoint string) bool {
	if h == nil || h.acl == nil {
		return true
	}
	mode := h.acl.ACLMode()
	if mode == cibiz.ACLModeOff {
		return true
	}
	gate, ok := h.acl.(ResourceACLGate)
	if !ok {
		return true
	}
	subject := discoveryACLSubject(r)
	decision, resource, err := gate.AuthorizeCIAccess(r.Context(), subject, ciID, action)
	return h.enforceResource(w, r, resource, action, endpoint, decision, err, mode)
}
