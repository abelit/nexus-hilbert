package alert

import "time"

const (
	CaseIdempotencyInProgress = "in_progress"
	CaseIdempotencyCompleted  = "completed"
)

// CaseIdempotencyKey stores the durable reservation and replay result for case
// write endpoints. (owner, operation, key) is unique; response bodies are only
// retained for successful mutations and expire per deployment retention.
type CaseIdempotencyKey struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Owner          string    `gorm:"column:owner;size:64;not null;uniqueIndex:uk_alert_case_idem_owner_op_key,priority:1"`
	Operation      string    `gorm:"column:operation;size:191;not null;uniqueIndex:uk_alert_case_idem_owner_op_key,priority:2"`
	Key            string    `gorm:"column:key;size:128;not null;uniqueIndex:uk_alert_case_idem_owner_op_key,priority:3"`
	RequestHash    string    `gorm:"column:request_hash;size:64;not null;default:''"`
	Status         string    `gorm:"column:status;size:16;not null;default:'in_progress'"`
	ResponseStatus int       `gorm:"column:response_status;not null;default:0"`
	ResponseBody   string    `gorm:"column:response_body;type:longtext"`
	ExpiresAt      time.Time `gorm:"column:expires_at;index:idx_alert_case_idem_expires"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt      time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (CaseIdempotencyKey) TableName() string { return "alert_case_idempotency_keys" }
