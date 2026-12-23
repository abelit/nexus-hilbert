package store

import (
	"context"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// QueryProjectionStatuses reads the identity mapping and latest ledger item for
// each requested source entity in two batched reads. It is read-only and does
// not write any table.
func (r *ProjectionRepo) QueryProjectionStatuses(ctx context.Context, sourceSystem string, items []cibiz.ProjectionStatusQuery) ([]cibiz.ProjectionStatus, error) {
	if len(items) == 0 {
		return []cibiz.ProjectionStatus{}, nil
	}
	sourceIDs := make([]string, 0, len(items))
	seenSource := make(map[string]bool, len(items))
	for _, query := range items {
		if !seenSource[query.SourceID] {
			seenSource[query.SourceID] = true
			sourceIDs = append(sourceIDs, query.SourceID)
		}
	}

	identities := make(map[string]*projectionmodel.ExternalIdentity, len(items))
	var identityRows []projectionmodel.ExternalIdentity
	if err := r.db.WithContext(ctx).
		Where("source_system = ? AND source_id IN ?", sourceSystem, sourceIDs).
		Find(&identityRows).Error; err != nil {
		return nil, err
	}
	for i := range identityRows {
		row := identityRows[i]
		identities[row.SourceEntityType+"\x00"+row.SourceID] = &row
	}

	latestItems := make(map[string]*projectionmodel.Item, len(items))
	var itemRows []projectionmodel.Item
	tenant := tenantctx.ID(ctx)
	sub := r.db.WithContext(ctx).
		Table("c_ci_projection_items AS i2").
		Select("MAX(i2.id)").
		Joins("JOIN c_ci_projection_batches AS b2 ON b2.batch_id = i2.batch_id AND b2.tenant_id = i2.tenant_id").
		Where("b2.source_system = ? AND b2.tenant_id = ? AND i2.tenant_id = ? AND i2.source_id IN ?",
			sourceSystem, tenant, tenant, sourceIDs).
		Group("i2.source_entity_type, i2.source_id")
	if err := r.db.WithContext(ctx).
		Model(&projectionmodel.Item{}).
		Where("id IN (?)", sub).
		Find(&itemRows).Error; err != nil {
		return nil, err
	}
	for i := range itemRows {
		row := itemRows[i]
		latestItems[row.SourceEntityType+"\x00"+row.SourceID] = &row
	}

	out := make([]cibiz.ProjectionStatus, 0, len(items))
	for _, query := range items {
		status := cibiz.ProjectionStatus{
			EntityType: query.EntityType,
			SourceID:   query.SourceID,
			State:      "never",
		}
		key := query.EntityType + "\x00" + query.SourceID
		identity, hasIdentity := identities[key]
		if !hasIdentity {
			out = append(out, status)
			continue
		}
		status.IdentityState = identity.IdentityState
		status.CIID = &identity.CIID
		status.ObservedAt = identity.ObservedAt
		status.LastSeenAt = identity.LastSeenAt
		switch identity.IdentityState {
		case projectionmodel.IdentityStateSuppressed:
			status.State = "suppressed"
		case projectionmodel.IdentityStateRetired:
			status.State = "retired"
		}
		item, hasItem := latestItems[key]
		if !hasItem {
			if identity.IdentityState == projectionmodel.IdentityStateActive && status.State == "never" {
				status.State = "synced"
			}
			out = append(out, status)
			continue
		}
		status.BatchID = item.BatchID
		status.Reason = item.Reason
		if item.CIID != nil {
			status.CIID = item.CIID
		}
		projected := item.CreatedAt.UTC()
		status.ProjectedAt = &projected
		if item.ObservedAt != nil {
			status.ObservedAt = item.ObservedAt
		}
		if status.State != "suppressed" && status.State != "retired" {
			switch item.Status {
			case projectionmodel.ItemStatusApplied, projectionmodel.ItemStatusUnchanged:
				status.State = "synced"
			case projectionmodel.ItemStatusConflict:
				status.State = "conflict"
			case projectionmodel.ItemStatusRejected:
				status.State = "rejected"
			default:
				status.State = item.Status
			}
		}
		out = append(out, status)
	}
	return out, nil
}
