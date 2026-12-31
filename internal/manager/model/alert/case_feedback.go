package alert

import "time"

const (
	CaseFeedbackAccepted = "accepted"
	CaseFeedbackRejected = "rejected"
	CaseFeedbackPartial  = "partial"
	CaseFeedbackUnknown  = "unknown"
)

// CaseReportFeedback is one append-only human review of a case report. It is
// operator feedback only and never changes alert, case or report state.
type CaseReportFeedback struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope     string    `gorm:"column:scope;size:80;not null;index:idx_alert_case_feedback_scope_case_report,priority:1"`
	CaseID    uint64    `gorm:"column:case_id;not null;index:idx_alert_case_feedback_scope_case_report,priority:2"`
	ReportID  uint64    `gorm:"column:report_id;not null;index:idx_alert_case_feedback_scope_case_report,priority:3"`
	Feedback  string    `gorm:"column:feedback;size:16;not null;default:''"`
	Reason    string    `gorm:"column:reason;type:text;not null"`
	ActorID   *uint64   `gorm:"column:actor_id"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (CaseReportFeedback) TableName() string { return "alert_case_report_feedbacks" }
