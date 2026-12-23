package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

var _ cibiz.IdentityLinkRepo = (*ProjectionRepo)(nil)

// LinkExternalIdentity creates or refreshes one external identity mapping for
// an existing CI. A key already mapped to another CI is a conflict; it is
// never silently rebound. Linking is additive and does not change CI values.
func (r *ProjectionRepo) LinkExternalIdentity(ctx context.Context, in cibiz.IdentityLinkInput, now time.Time) (*cibiz.IdentityLinkResult, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	if in.CanonicalKey == "" {
		in.CanonicalKey = in.SourceSystem + ":" + in.EntityType + ":" + in.SourceID
	}
	var result cibiz.IdentityLinkResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ci cimodel.CI
		if err := tx.Where("id = ? AND delete_marker = 0 AND deleted_at IS NULL", in.CIID).First(&ci).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("%w: CI %d", errs.ErrNotFound, in.CIID)
			}
			return fmt.Errorf("cmdb identity link: load CI %d: %w", in.CIID, err)
		}
		existing, err := findProjectionIdentityTx(tx, in.SourceSystem, in.EntityType, in.SourceID)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.CIID != in.CIID {
				return fmt.Errorf("%w: identity %s/%s/%s already maps to CI %d",
					errs.ErrConflict, in.SourceSystem, in.EntityType, in.SourceID, existing.CIID)
			}
			observed := now
			updates := map[string]any{
				"canonical_key":  in.CanonicalKey,
				"identity_state": projectionmodel.IdentityStateActive,
				"observed_at":    observed,
				"last_seen_at":   observed,
				"stale_at":       nil,
			}
			if in.IdentityKind != "" {
				updates["identity_kind"] = in.IdentityKind
			}
			if err := tx.Model(&projectionmodel.ExternalIdentity{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
				return fmt.Errorf("cmdb identity link: update identity %d: %w", existing.ID, err)
			}
			result = cibiz.IdentityLinkResult{
				SourceSystem: in.SourceSystem, EntityType: in.EntityType, SourceID: in.SourceID,
				CIID: in.CIID, CanonicalKey: in.CanonicalKey, IdentityKind: existing.IdentityKind,
				IdentityState: projectionmodel.IdentityStateActive, Updated: true, ObservedAt: &observed,
			}
			if in.IdentityKind != "" {
				result.IdentityKind = in.IdentityKind
			}
			return nil
		}
		observed := now
		next := projectionmodel.ExternalIdentity{
			SourceSystem:     in.SourceSystem,
			SourceEntityType: in.EntityType,
			SourceID:         in.SourceID,
			CIID:             in.CIID,
			CanonicalKey:     in.CanonicalKey,
			IdentityKind:     in.IdentityKind,
			IdentityState:    projectionmodel.IdentityStateActive,
			ObservedAt:       &observed,
			LastSeenAt:       &observed,
		}
		if err := tx.Create(&next).Error; err != nil {
			return fmt.Errorf("cmdb identity link: create identity: %w", err)
		}
		result = cibiz.IdentityLinkResult{
			SourceSystem: in.SourceSystem, EntityType: in.EntityType, SourceID: in.SourceID,
			CIID: in.CIID, CanonicalKey: in.CanonicalKey, IdentityKind: in.IdentityKind,
			IdentityState: projectionmodel.IdentityStateActive, Created: true, ObservedAt: &observed,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
