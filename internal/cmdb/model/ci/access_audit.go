package ci

import (
	"time"

	cmdbmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// AccessAudit is one append-only record of a sensitive access or authorization
// decision (c_access_audits). It is separate from c_records, which records
// writes and attribute changes: read/export/password access has no changed
// attribute old/new pair and must not be mixed with write history.
//
// Secret values, passwords, request bodies and tokens never belong in this
// table. DetailJSON is bounded metadata (reason, ticket, attribute name), and
// TenantID defaults to the reserved single-tenant value until RFC-013 P3.
type AccessAudit struct {
	ID cmdbmodel.ID `gorm:"primaryKey;autoIncrement"`

	OccurredAt time.Time `gorm:"column:occurred_at;not null;index;index:idx_c_access_audits_tenant_time,priority:2"`
	TenantID   string    `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_access_audits_tenant_time,priority:1"`

	RequestID string `gorm:"column:request_id;size:128;not null;default:''"`
	TraceID   string `gorm:"column:trace_id;size:64;not null;default:''"`

	ActorUserID cmdbmodel.ID `gorm:"column:actor_user_id;not null;default:0;index"`
	ActorEmail  string       `gorm:"column:actor_email;size:255;not null;default:''"`
	TokenID     string       `gorm:"column:token_id;size:128;not null;default:''"`

	Action       string        `gorm:"column:action;size:32;not null;index"`
	ResourceType string        `gorm:"column:resource_type;size:32;not null;index"`
	ResourceID   cmdbmodel.ID  `gorm:"column:resource_id;not null;default:0;index"`
	AttributeID  *cmdbmodel.ID `gorm:"column:attribute_id;index"`
	Sensitivity  string        `gorm:"column:sensitivity;size:16;not null;default:''"`
	Result       string        `gorm:"column:result;size:16;not null;index"`
	ReasonCode   string        `gorm:"column:reason_code;size:64;not null;default:''"`
	DetailJSON   string        `gorm:"column:detail_json;type:text;not null;default:''"`
}

func (AccessAudit) TableName() string { return "c_access_audits" }
