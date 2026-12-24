package file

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

// ACLGate is the RFC-013 authorization surface for file routes. It is optional
// so handler tests and deployments without a wired CMDB use case keep their
// historical behavior.
type ACLGate interface {
	ACLMode() cibiz.ACLMode
	AuthorizeGlobalAction(ctx context.Context, subject cibiz.ACLSubject, action string) (*cibiz.ACLDecision, error)
	RecordAccessAudit(ctx context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error)
}

// WithACL attaches the RFC-013 authorization gate.
func (h *Handler) WithACL(gate ACLGate) *Handler {
	if h != nil {
		h.acl = gate
	}
	return h
}

func fileACLSubject(r *http.Request) cibiz.ACLSubject {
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
			subject := fileACLSubject(r)
			decision, err := h.acl.AuthorizeGlobalAction(r.Context(), subject, action)
			if err != nil {
				if mode == cibiz.ACLModeShadow {
					slog.Default().Warn("cmdb: file acl shadow evaluation failed",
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
					slog.Default().Warn("cmdb: file acl shadow would deny",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.String("reason", reason))
					next.ServeHTTP(w, r)
					return
				}
				if _, auditErr := h.acl.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
					Action: action, ResourceType: cibiz.ACLResourceGlobal, Result: cibiz.AccessAuditResultDeny,
					ReasonCode: reason, Detail: map[string]any{"endpoint": endpoint},
				}); auditErr != nil {
					slog.Default().Warn("cmdb: file acl denial audit failed",
						slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", auditErr))
				}
				writeErr(w, errs.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// auditSensitiveFileRead records an allowed attachment read before bytes are
// served. The detail carries only the file id and endpoint, never contents.
func (h *Handler) auditSensitiveFileRead(r *http.Request, fileID, endpoint string) error {
	if h == nil || h.acl == nil {
		return nil
	}
	_, err := h.acl.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
		Action: cibiz.ACLActionReadSensitive, ResourceType: "file",
		Result: cibiz.AccessAuditResultAllow, ReasonCode: "file_read_allowed",
		Detail: map[string]any{"endpoint": endpoint, "file_id": fileID},
	})
	return err
}
