// Package acl provides the shared HTTP guard used by CMDB server modules that
// gate whole route groups on a global ACL action.
package acl

import (
	"context"
	"log/slog"
	"net/http"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// Gate is the RFC-013 authorization surface a guarded module needs.
type Gate interface {
	ACLMode() cibiz.ACLMode
	AuthorizeGlobalAction(ctx context.Context, subject cibiz.ACLSubject, action string) (*cibiz.ACLDecision, error)
	RecordAccessAudit(ctx context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error)
}

// Subject converts the verified JWT/tenant context into an ACL subject.
func Subject(r *http.Request) cibiz.ACLSubject {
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

// MethodAction returns read for GET/HEAD and write otherwise.
func MethodAction(readAction, writeAction string) func(*http.Request) string {
	return func(r *http.Request) string {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return readAction
		}
		return writeAction
	}
}

// Guard gates requests by action. Shadow mode logs would-deny and allows;
// enforce mode records a best-effort deny audit and writes errs.ErrForbidden;
// evaluation errors fail closed outside shadow mode.
func Guard(gate Gate, actionFor func(*http.Request) string, endpoint string, writeErr func(http.ResponseWriter, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if gate == nil {
				next.ServeHTTP(w, r)
				return
			}
			mode := gate.ACLMode()
			if mode == cibiz.ACLModeOff {
				next.ServeHTTP(w, r)
				return
			}
			action := actionFor(r)
			subject := Subject(r)
			decision, err := gate.AuthorizeGlobalAction(r.Context(), subject, action)
			if err != nil {
				if mode == cibiz.ACLModeShadow {
					slog.Default().Warn("cmdb: acl shadow evaluation failed",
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
					slog.Default().Warn("cmdb: acl shadow would deny",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.String("reason", reason))
					next.ServeHTTP(w, r)
					return
				}
				if _, auditErr := gate.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
					Action: action, ResourceType: cibiz.ACLResourceGlobal, Result: cibiz.AccessAuditResultDeny,
					ReasonCode: reason, Detail: map[string]any{"endpoint": endpoint},
				}); auditErr != nil {
					slog.Default().Warn("cmdb: acl denial audit failed",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", auditErr))
				}
				writeErr(w, errs.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
