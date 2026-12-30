package alert

import "time"

const (
	PostmortemRootCauseConfirmed = "confirmed"
	PostmortemRootCauseUnknown   = "undetermined"
)

// CasePostmortem is the M3 retrospective record for a closed fault case.
// It records conclusions, impact, actions, and review signals without
// modifying original alerts, notifications, tickets, or reports.
type CasePostmortem struct {
	ID              uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope           string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_case_postmortems_scope_case,priority:1"`
	CaseID          uint64    `gorm:"column:case_id;not null;uniqueIndex:uk_alert_case_postmortems_scope_case,priority:2"`
	RootCauseStatus string    `gorm:"column:root_cause_status;size:32;not null;default:'undetermined'"`
	Conclusion      string    `gorm:"column:conclusion;type:text;not null"`
	ActualImpact    string    `gorm:"column:actual_impact;type:text;not null"`
	ActionsJSON     string    `gorm:"column:actions_json;type:text;not null"`
	PreventionJSON  string    `gorm:"column:prevention_json;type:text;not null"`
	MergeCorrect    *bool     `gorm:"column:merge_correct"`
	AIUseful        *bool     `gorm:"column:ai_useful"`
	EvidenceGaps    string    `gorm:"column:evidence_gaps;type:text;not null"`
	CreatedBy       *uint64   `gorm:"column:created_by"`
	UpdatedBy       *uint64   `gorm:"column:updated_by"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (CasePostmortem) TableName() string { return "alert_case_postmortems" }
