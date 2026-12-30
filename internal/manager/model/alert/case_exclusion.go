package alert

import "time"

// CaseExclusion stores a manual split relationship that must not be merged
// back automatically or manually for the recorded scope.
type CaseExclusion struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope     string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_case_exclusions_scope_pair,priority:1"`
	CaseAID   uint64    `gorm:"column:case_a_id;not null;uniqueIndex:uk_alert_case_exclusions_scope_pair,priority:2"`
	CaseBID   uint64    `gorm:"column:case_b_id;not null;uniqueIndex:uk_alert_case_exclusions_scope_pair,priority:3"`
	Reason    string    `gorm:"column:reason;type:text;not null"`
	CreatedBy *uint64   `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (CaseExclusion) TableName() string { return "alert_case_exclusions" }
