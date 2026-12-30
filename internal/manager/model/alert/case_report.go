package alert

import "time"

const (
	CaseReportStatusPending = "pending"
	CaseReportStatusRunning = "running"
	CaseReportStatusReady   = "ready"
	CaseReportStatusFailed  = "failed"
	CaseReportStatusSkipped = "skipped"

	CaseReportKindDeterministic = "deterministic_baseline"
	CaseReportKindAI            = "ai_case"

	CaseReportTriggerManual    = "manual"
	CaseReportTriggerAutomatic = "automatic"
)

// CaseReport is the M4 report artifact bound to a fault case and analysis
// version. Automatic runs use run_no=0; manual runs get increasing numbers.
type CaseReport struct {
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope                 string     `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_case_reports_scope_case_version_run,priority:1"`
	CaseID                uint64     `gorm:"column:case_id;not null;uniqueIndex:uk_alert_case_reports_scope_case_version_run,priority:2;index:idx_alert_case_reports_case_created"`
	AnalysisVersion       int        `gorm:"column:analysis_version;not null;uniqueIndex:uk_alert_case_reports_scope_case_version_run,priority:3"`
	RunNo                 int        `gorm:"column:run_no;not null;uniqueIndex:uk_alert_case_reports_scope_case_version_run,priority:4"`
	CaseVersion           uint64     `gorm:"column:case_version;not null;default:0"`
	FrozenContextJSON     string     `gorm:"column:frozen_context_json;type:text"`
	FrozenPermissionsJSON string     `gorm:"column:frozen_permissions_json;type:text"`
	Kind                  string     `gorm:"column:kind;size:32;not null;default:''"`
	Trigger               string     `gorm:"column:trigger_kind;size:16;not null;default:'manual'"`
	Status                string     `gorm:"column:status;size:16;not null;default:'pending'"`
	StatusReason          string     `gorm:"column:status_reason;type:text;not null"`
	Summary               string     `gorm:"column:summary;size:1024;not null;default:''"`
	RootCause             string     `gorm:"column:root_cause;size:1024;not null;default:''"`
	AffectedWindow        string     `gorm:"column:affected_window;size:64;not null;default:''"`
	PinpointedTarget      string     `gorm:"column:pinpointed_target_json;type:text;not null"`
	RelatedAlertsJSON     string     `gorm:"column:related_alerts_json;type:text;not null"`
	EvidenceJSON          string     `gorm:"column:evidence_json;type:text;not null"`
	EvidenceCheckJSON     string     `gorm:"column:evidence_check_json;type:text;not null"`
	SuggestedJSON         string     `gorm:"column:suggested_actions_json;type:text;not null"`
	FindingsMD            string     `gorm:"column:findings_md;type:longtext;not null"`
	Confidence            *float64   `gorm:"column:confidence"`
	ConfidenceFactors     string     `gorm:"column:confidence_factors_json;type:text;not null"`
	WorkerID              *string    `gorm:"column:worker_id;size:64"`
	LeaseOwner            string     `gorm:"column:lease_owner;size:128;not null;default:''"`
	LeaseUntil            *time.Time `gorm:"column:lease_until;index:idx_alert_case_reports_lease"`
	AuditSessionID        *string    `gorm:"column:audit_session_id;size:36;index"`
	ToolCallCount         int        `gorm:"column:tool_call_count;not null;default:0"`
	SupersededAt          *time.Time `gorm:"column:superseded_at;index:idx_alert_case_reports_superseded"`
	SupersededReason      string     `gorm:"column:superseded_reason;size:64;not null;default:''"`
	CreatedBy             *uint64    `gorm:"column:created_by"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	ReadyAt               *time.Time `gorm:"column:ready_at"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (CaseReport) TableName() string { return "alert_case_reports" }
