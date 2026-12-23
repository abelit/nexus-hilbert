package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

var _ cibiz.AccessAuditRepo = (*Repo)(nil)

// RecordAccessAudit appends one immutable access-audit row. Callers treat an
// error on a sensitive reveal/export as a failed operation (fail-closed).
func (r *Repo) RecordAccessAudit(ctx context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	row, err := accessAuditRow(event)
	if err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, fmt.Errorf("cmdb access audit: save: %w", err)
	}
	out, err := accessAuditEventFromRow(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAccessAudits reads access-audit rows newest first, applying the admin
// query filters. The limit is already clamped by the usecase.
func (r *Repo) ListAccessAudits(ctx context.Context, filter cibiz.AccessAuditFilter) ([]cibiz.AccessAuditEvent, int64, error) {
	if r.db == nil {
		return nil, 0, errNilDB
	}
	q := r.db.WithContext(ctx).Model(&cimodel.AccessAudit{})
	if filter.TenantID != "" {
		q = q.Where("tenant_id = ?", filter.TenantID)
	}
	if filter.From != nil {
		q = q.Where("occurred_at >= ?", filter.From.UTC())
	}
	if filter.To != nil {
		q = q.Where("occurred_at <= ?", filter.To.UTC())
	}
	if filter.ActorUserID > 0 {
		q = q.Where("actor_user_id = ?", filter.ActorUserID)
	}
	if filter.Action != "" {
		q = q.Where("action = ?", filter.Action)
	}
	if filter.ResourceType != "" {
		q = q.Where("resource_type = ?", filter.ResourceType)
	}
	if filter.ResourceID > 0 {
		q = q.Where("resource_id = ?", filter.ResourceID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("cmdb access audit: count: %w", err)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = cibiz.DefaultAccessAuditLimit
	}
	if limit > cibiz.MaxAccessAuditLimit {
		limit = cibiz.MaxAccessAuditLimit
	}
	var rows []cimodel.AccessAudit
	if err := q.Order("occurred_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("cmdb access audit: list: %w", err)
	}
	out := make([]cibiz.AccessAuditEvent, 0, len(rows))
	for _, row := range rows {
		event, err := accessAuditEventFromRow(row)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, event)
	}
	return out, total, nil
}

func accessAuditRow(event cibiz.AccessAuditEvent) (cimodel.AccessAudit, error) {
	detailJSON := ""
	if event.Detail != nil {
		raw, err := json.Marshal(event.Detail)
		if err != nil {
			return cimodel.AccessAudit{}, fmt.Errorf("cmdb access audit: encode detail: %w", err)
		}
		detailJSON = string(raw)
	}
	occurred := event.OccurredAt
	if occurred.IsZero() {
		occurred = time.Now().UTC()
	}
	tenant := event.TenantID
	if tenant == "" {
		tenant = cibiz.DefaultAccessAuditTenantID
	}
	return cimodel.AccessAudit{
		OccurredAt: occurred, TenantID: tenant,
		RequestID: event.RequestID, TraceID: event.TraceID,
		ActorUserID: event.ActorUserID, ActorEmail: event.ActorEmail, TokenID: event.TokenID,
		Action: event.Action, ResourceType: event.ResourceType,
		ResourceID: event.ResourceID, AttributeID: event.AttributeID,
		Sensitivity: event.Sensitivity, Result: event.Result,
		ReasonCode: event.ReasonCode, DetailJSON: detailJSON,
	}, nil
}

func accessAuditEventFromRow(row cimodel.AccessAudit) (cibiz.AccessAuditEvent, error) {
	event := cibiz.AccessAuditEvent{
		ID: row.ID, OccurredAt: row.OccurredAt, TenantID: row.TenantID,
		RequestID: row.RequestID, TraceID: row.TraceID,
		ActorUserID: row.ActorUserID, ActorEmail: row.ActorEmail, TokenID: row.TokenID,
		Action: row.Action, ResourceType: row.ResourceType,
		ResourceID: row.ResourceID, AttributeID: row.AttributeID,
		Sensitivity: row.Sensitivity, Result: row.Result,
		ReasonCode: row.ReasonCode,
	}
	raw := strings.TrimSpace(row.DetailJSON)
	if raw != "" {
		var detail map[string]any
		if err := json.Unmarshal([]byte(raw), &detail); err != nil {
			return cibiz.AccessAuditEvent{}, fmt.Errorf("cmdb access audit %d: decode detail: %w", row.ID, err)
		}
		event.Detail = detail
	}
	return event, nil
}
