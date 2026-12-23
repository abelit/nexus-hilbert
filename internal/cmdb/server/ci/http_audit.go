package ci

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/trace"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// registerAudit mounts the admin-only access-audit query API (RFC-013 P1).
func (h *Handler) registerAudit(r chi.Router) {
	r.With(requireAdmin).Get("/v1/cmdb/audit/access", h.listAccessAudits)
}

// listAccessAudits returns append-only sensitive access audit rows, newest
// first. Admin-only; the query never returns secret values or request bodies.
func (h *Handler) listAccessAudits(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantctx.From(r.Context()); !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	q := r.URL.Query()
	filter := cibiz.AccessAuditFilter{}
	if raw := strings.TrimSpace(q.Get("from")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.From = &parsed
	}
	if raw := strings.TrimSpace(q.Get("to")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.To = &parsed
	}
	if raw := strings.TrimSpace(q.Get("actor_user_id")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.ActorUserID = model.ID(n)
	}
	if raw := strings.TrimSpace(q.Get("resource_id")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.ResourceID = model.ID(n)
	}
	filter.Action = strings.TrimSpace(q.Get("action"))
	filter.ResourceType = strings.TrimSpace(q.Get("resource_type"))
	filter.TenantID = strings.TrimSpace(q.Get("tenant_id"))
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeErr(w, errs.ErrInvalid)
			return
		}
		filter.Limit = n
	}
	page, err := h.uc.ListAccessAudits(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func auditActorID(t tenantctx.Tenant) model.ID {
	if t.UserID == 0 || int64(t.UserID) > int64(maxModelID) {
		return 0
	}
	return model.ID(t.UserID)
}

func requestTraceID(r *http.Request) string {
	if sc := trace.SpanContextFromContext(r.Context()); sc.IsValid() {
		return sc.TraceID().String()
	}
	return ""
}

func auditString(value string, limit int) string {
	value = strings.TrimSpace(value)
	if value == "" || limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func passwordAuditDetail(r *http.Request, attr string) map[string]any {
	detail := map[string]any{"attribute": auditString(attr, 128)}
	if reason := auditString(r.URL.Query().Get("reason"), 512); reason != "" {
		detail["reason"] = reason
	}
	if ticket := auditString(r.URL.Query().Get("ticket_id"), 128); ticket != "" {
		detail["ticket_id"] = ticket
	}
	return detail
}

// recordAccessAudit appends one audit row from the HTTP boundary. It never
// writes secret values; callers decide whether an error is fail-closed (secret
// reveal) or best-effort (denial logging).
func accessAuditBase(r *http.Request, t tenantctx.Tenant) cibiz.AccessAuditEvent {
	return cibiz.AccessAuditEvent{
		RequestID:   auditString(r.Header.Get("X-Request-ID"), 128),
		TraceID:     requestTraceID(r),
		TenantID:    cibiz.DefaultAccessAuditTenantID,
		ActorUserID: auditActorID(t),
		ActorEmail:  t.Email,
	}
}

func (h *Handler) recordAccessAudit(r *http.Request, t tenantctx.Tenant, event cibiz.AccessAuditEvent) error {
	if h.uc == nil {
		return errs.ErrNotWiredYet
	}
	base := accessAuditBase(r, t)
	event.RequestID = base.RequestID
	event.TraceID = base.TraceID
	event.TenantID = base.TenantID
	event.ActorUserID = base.ActorUserID
	event.ActorEmail = base.ActorEmail
	_, err := h.uc.RecordAccessAudit(r.Context(), event)
	return err
}
