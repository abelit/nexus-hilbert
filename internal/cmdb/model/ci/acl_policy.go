package ci

import (
	"time"

	cmdbmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// ACLPolicy is one RFC-013 access-control rule. Rules are additive and
// explicit deny always wins over allow; schema/model definitions stay shared
// until the tenant phase. Policy changes are soft-deleted and every change
// appends an ACLPolicyVersion row so caches can invalidate by version.
type ACLPolicy struct {
	cmdbmodel.Base

	TenantID string `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_acl_policies_tenant_id"`

	SubjectType  string       `gorm:"column:subject_type;size:32;not null;index:idx_c_acl_policies_subject,priority:1"`
	SubjectID    string       `gorm:"column:subject_id;size:128;not null;index:idx_c_acl_policies_subject,priority:2"`
	ResourceType string       `gorm:"column:resource_type;size:32;not null;index"`
	ResourceID   cmdbmodel.ID `gorm:"column:resource_id;not null;default:0"`
	Action       string       `gorm:"column:action;size:32;not null;index"`
	Effect       string       `gorm:"column:effect;size:16;not null;index"`
	Reason       string       `gorm:"column:reason;size:512;not null;default:''"`
	CreatedBy    cmdbmodel.ID `gorm:"column:created_by;not null;default:0"`
}

func (ACLPolicy) TableName() string { return "c_acl_policies" }

// ACLPolicyVersion is an append-only version marker. Its auto-increment ID is
// the policy generation used in cache keys and responses; every upsert/delete
// inserts one row in the same transaction as the policy change.
type ACLPolicyVersion struct {
	ID        cmdbmodel.ID `gorm:"primaryKey;autoIncrement"`
	TenantID  string       `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_acl_policy_versions_tenant_id"`
	ChangedBy cmdbmodel.ID `gorm:"column:changed_by;not null;default:0"`
	CreatedAt time.Time    `gorm:"column:created_at;index"`
}

func (ACLPolicyVersion) TableName() string { return "c_acl_policy_versions" }
