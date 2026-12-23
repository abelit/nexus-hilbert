package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

const (
	// DefaultAccessAuditTenantID is the reserved single-tenant scope until
	// RFC-013 P3 introduces explicit tenant claims.
	DefaultAccessAuditTenantID = "default"

	AccessAuditActionPasswordRead  = "password_read"
	AccessAuditActionReadSensitive = "read_sensitive"
	AccessAuditActionExport        = "export"
	AccessAuditActionAuditRead     = "audit_read"
	AccessAuditActionPolicyChange  = "policy_change"
	AccessAuditActionDeny          = "deny"

	AccessAuditResultAllow = "allow"
	AccessAuditResultDeny  = "deny"

	DefaultAccessAuditLimit = 50
	MaxAccessAuditLimit     = 200
	maxAccessAuditDetail    = 4 << 10
)

// AccessAuditEvent is one row of the append-only access audit. Detail carries
// bounded, non-secret metadata only (attribute name, reason, ticket id, ...).
type AccessAuditEvent struct {
	ID           model.ID       `json:"id"`
	OccurredAt   time.Time      `json:"occurred_at"`
	TenantID     string         `json:"tenant_id,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	TraceID      string         `json:"trace_id,omitempty"`
	ActorUserID  model.ID       `json:"actor_user_id"`
	ActorEmail   string         `json:"actor_email,omitempty"`
	TokenID      string         `json:"token_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   model.ID       `json:"resource_id"`
	AttributeID  *model.ID      `json:"attribute_id,omitempty"`
	Sensitivity  string         `json:"sensitivity,omitempty"`
	Result       string         `json:"result"`
	ReasonCode   string         `json:"reason_code,omitempty"`
	Detail       map[string]any `json:"detail,omitempty"`
}

// AccessAuditFilter selects audit rows for the admin-only read API.
type AccessAuditFilter struct {
	TenantID     string
	From         *time.Time
	To           *time.Time
	ActorUserID  model.ID
	Action       string
	ResourceType string
	ResourceID   model.ID
	Limit        int
}

// AccessAuditPage is the list envelope shared with the other CMDB collection
// endpoints.
type AccessAuditPage struct {
	Items []AccessAuditEvent `json:"items"`
	Total int64              `json:"total"`
}

// AccessAuditRepo is the persistence port for append-only access auditing.
// It is optional so read-only test doubles that do not exercise audit paths
// keep implementing Repo unchanged.
type AccessAuditRepo interface {
	RecordAccessAudit(ctx context.Context, event AccessAuditEvent) (*AccessAuditEvent, error)
	ListAccessAudits(ctx context.Context, filter AccessAuditFilter) ([]AccessAuditEvent, int64, error)
}

func truncateAuditString(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || len(value) <= limit {
		return value
	}
	// Limits mirror DB column widths in bytes. Trim at a valid UTF-8 boundary
	// instead of splitting a multi-byte rune.
	truncated := []byte(value)[:limit]
	for len(truncated) > 0 && !utf8.Valid(truncated) {
		truncated = truncated[:len(truncated)-1]
	}
	return string(truncated)
}

func (u *Usecase) normalizeAccessAuditEvent(event AccessAuditEvent) (AccessAuditEvent, error) {
	if u.Now != nil && event.OccurredAt.IsZero() {
		event.OccurredAt = u.Now().UTC()
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	event.TenantID = truncateAuditString(event.TenantID, 64)
	if event.TenantID == "" {
		event.TenantID = DefaultAccessAuditTenantID
	}
	event.RequestID = truncateAuditString(event.RequestID, 128)
	event.TraceID = truncateAuditString(event.TraceID, 64)
	event.ActorEmail = truncateAuditString(event.ActorEmail, 255)
	event.TokenID = truncateAuditString(event.TokenID, 128)
	event.Action = truncateAuditString(event.Action, 32)
	event.ResourceType = truncateAuditString(event.ResourceType, 32)
	event.Sensitivity = truncateAuditString(event.Sensitivity, 16)
	event.Result = truncateAuditString(event.Result, 16)
	event.ReasonCode = truncateAuditString(event.ReasonCode, 64)
	if event.Action == "" || event.ResourceType == "" || event.Result == "" {
		return event, fmt.Errorf("%w: access audit requires action, resource_type and result", errs.ErrInvalid)
	}
	if event.Result != AccessAuditResultAllow && event.Result != AccessAuditResultDeny {
		return event, fmt.Errorf("%w: access audit result must be allow or deny", errs.ErrInvalid)
	}
	if event.Detail != nil {
		raw, err := json.Marshal(event.Detail)
		if err != nil {
			return event, fmt.Errorf("%w: access audit detail: %v", errs.ErrInvalid, err)
		}
		if len(raw) > maxAccessAuditDetail {
			return event, fmt.Errorf("%w: access audit detail exceeds %d bytes", errs.ErrInvalid, maxAccessAuditDetail)
		}
	}
	return event, nil
}

// RecordAccessAudit appends one access audit row. Sensitive callers must treat
// an error as a failed operation and must not return the protected value.
func (u *Usecase) RecordAccessAudit(ctx context.Context, event AccessAuditEvent) (*AccessAuditEvent, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(AccessAuditRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	if strings.TrimSpace(event.TenantID) == "" {
		event.TenantID = tenantctx.ID(ctx)
	}
	event, err := u.normalizeAccessAuditEvent(event)
	if err != nil {
		return nil, err
	}
	saved, err := repo.RecordAccessAudit(ctx, event)
	if err != nil {
		u.recordAuditWriteError()
	}
	return saved, err
}

// ListAccessAudits returns append-only access audit rows, newest first.
func (u *Usecase) ListAccessAudits(ctx context.Context, filter AccessAuditFilter) (*AccessAuditPage, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(AccessAuditRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	filter.TenantID = truncateAuditString(filter.TenantID, 64)
	filter.Action = truncateAuditString(filter.Action, 32)
	filter.ResourceType = truncateAuditString(filter.ResourceType, 32)
	if filter.Limit <= 0 {
		filter.Limit = DefaultAccessAuditLimit
	}
	if filter.Limit > MaxAccessAuditLimit {
		filter.Limit = MaxAccessAuditLimit
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return nil, fmt.Errorf("%w: from must not be after to", errs.ErrInvalid)
	}
	items, total, err := repo.ListAccessAudits(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []AccessAuditEvent{}
	}
	return &AccessAuditPage{Items: items, Total: total}, nil
}
