package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

var _ cibiz.ACLPolicyRepo = (*Repo)(nil)

func aclPolicyFromRow(row cimodel.ACLPolicy) cibiz.ACLPolicy {
	return cibiz.ACLPolicy{
		ID: row.ID, SubjectType: row.SubjectType, SubjectID: row.SubjectID,
		ResourceType: row.ResourceType, ResourceID: row.ResourceID,
		Action: row.Action, Effect: row.Effect, Reason: row.Reason,
		CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (r *Repo) ListACLPolicies(ctx context.Context, filter cibiz.ACLPolicyFilter) ([]cibiz.ACLPolicy, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	q := r.db.WithContext(ctx).Model(&cimodel.ACLPolicy{})
	if filter.SubjectType != "" {
		q = q.Where("subject_type = ?", filter.SubjectType)
	}
	if filter.SubjectID != "" {
		q = q.Where("subject_id = ?", filter.SubjectID)
	}
	if filter.ResourceType != "" {
		q = q.Where("resource_type = ?", filter.ResourceType)
	}
	if filter.ResourceID > 0 {
		q = q.Where("resource_id = ?", filter.ResourceID)
	}
	if filter.Action != "" {
		q = q.Where("action = ?", filter.Action)
	}
	if filter.Effect != "" {
		q = q.Where("effect = ?", filter.Effect)
	}
	var rows []cimodel.ACLPolicy
	if err := q.Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb acl: list policies: %w", err)
	}
	out := make([]cibiz.ACLPolicy, 0, len(rows))
	for _, row := range rows {
		out = append(out, aclPolicyFromRow(row))
	}
	return out, nil
}

func (r *Repo) ACLPolicyVersion(ctx context.Context) (model.ID, error) {
	if r.db == nil {
		return 0, errNilDB
	}
	var row cimodel.ACLPolicyVersion
	err := r.db.WithContext(ctx).Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cmdb acl: latest policy version: %w", err)
	}
	return row.ID, nil
}

func (r *Repo) UpsertACLPolicy(ctx context.Context, policy cibiz.ACLPolicy, audit cibiz.AccessAuditEvent) (*cibiz.ACLPolicy, model.ID, error) {
	if r.db == nil {
		return nil, 0, errNilDB
	}
	var saved cibiz.ACLPolicy
	var version model.ID
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row cimodel.ACLPolicy
		err := tx.Where(
			"subject_type = ? AND subject_id = ? AND resource_type = ? AND resource_id = ? AND action = ? AND effect = ?",
			policy.SubjectType, policy.SubjectID, policy.ResourceType, policy.ResourceID, policy.Action, policy.Effect,
		).First(&row).Error
		switch {
		case err == nil:
			updates := map[string]any{"reason": policy.Reason, "updated_at": time.Now().UTC()}
			if err := tx.Model(&row).Updates(updates).Error; err != nil {
				return fmt.Errorf("cmdb acl: update policy %d: %w", row.ID, err)
			}
			row.Reason = policy.Reason
		case errors.Is(err, gorm.ErrRecordNotFound):
			row = cimodel.ACLPolicy{
				SubjectType: policy.SubjectType, SubjectID: policy.SubjectID,
				ResourceType: policy.ResourceType, ResourceID: policy.ResourceID,
				Action: policy.Action, Effect: policy.Effect, Reason: policy.Reason,
				CreatedBy: policy.CreatedBy,
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("cmdb acl: create policy: %w", err)
			}
		default:
			return fmt.Errorf("cmdb acl: find policy: %w", err)
		}
		versionRow := cimodel.ACLPolicyVersion{ChangedBy: audit.ActorUserID}
		if err := tx.Create(&versionRow).Error; err != nil {
			return fmt.Errorf("cmdb acl: create policy version: %w", err)
		}
		version = versionRow.ID
		auditRow, err := accessAuditRow(audit)
		if err != nil {
			return err
		}
		if err := tx.Create(&auditRow).Error; err != nil {
			return fmt.Errorf("cmdb acl: write policy audit: %w", err)
		}
		saved = aclPolicyFromRow(row)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return &saved, version, nil
}

func (r *Repo) DeleteACLPolicy(ctx context.Context, id model.ID, audit cibiz.AccessAuditEvent) (bool, model.ID, error) {
	if r.db == nil {
		return false, 0, errNilDB
	}
	deleted := false
	var version model.ID
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row cimodel.ACLPolicy
		if err := tx.First(&row, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("cmdb acl: load policy %d: %w", id, err)
		}
		if err := tx.Delete(&row).Error; err != nil {
			return fmt.Errorf("cmdb acl: delete policy %d: %w", id, err)
		}
		versionRow := cimodel.ACLPolicyVersion{ChangedBy: audit.ActorUserID}
		if err := tx.Create(&versionRow).Error; err != nil {
			return fmt.Errorf("cmdb acl: create policy version: %w", err)
		}
		version = versionRow.ID
		auditRow, err := accessAuditRow(audit)
		if err != nil {
			return err
		}
		if err := tx.Create(&auditRow).Error; err != nil {
			return fmt.Errorf("cmdb acl: write policy audit: %w", err)
		}
		deleted = true
		return nil
	})
	if err != nil {
		return false, 0, err
	}
	return deleted, version, nil
}
