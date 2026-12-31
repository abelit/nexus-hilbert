package alert

import "time"

const (
	RecoveryCheckTypeAvailability = "availability_probe"
	RecoveryCheckTypeTransaction  = "critical_transaction"
	RecoveryCheckTypeMetric       = "key_metric"

	RecoveryCheckPassed  = "passed"
	RecoveryCheckFailed  = "failed"
	RecoveryCheckUnknown = "unknown"

	RecoveryPolicyDefaultVersion = "m5-recovery-v1"
)

// CaseRecoveryPolicy registers the probe and critical-transaction evidence a
// service needs before an observing case can move to pending_close.
type CaseRecoveryPolicy struct {
	ID                         uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	DomainID                   string    `gorm:"column:domain_id;size:64;not null;default:'default';uniqueIndex:uk_alert_recovery_policy_domain_key,priority:1"`
	ServiceKey                 string    `gorm:"column:service_key;size:191;not null;uniqueIndex:uk_alert_recovery_policy_domain_key,priority:2"`
	PolicyVersion              string    `gorm:"column:policy_version;size:64;not null;default:'m5-recovery-v1'"`
	RequireAvailabilityProbe   bool      `gorm:"column:require_availability_probe;not null;default:false"`
	RequireCriticalTransaction bool      `gorm:"column:require_critical_transaction;not null;default:false"`
	MaxErrorRate               *float64  `gorm:"column:max_error_rate"`
	MaxLatencyMs               *float64  `gorm:"column:max_latency_ms"`
	AvailabilityQuery          string    `gorm:"column:availability_query;size:2048;not null;default:''"`
	AvailabilityMinValue       *float64  `gorm:"column:availability_min_value"`
	ErrorRateQuery             string    `gorm:"column:error_rate_query;size:2048;not null;default:''"`
	LatencyQuery               string    `gorm:"column:latency_query;size:2048;not null;default:''"`
	WindowSeconds              int       `gorm:"column:window_seconds;not null;default:600"`
	Enabled                    bool      `gorm:"column:enabled;not null;default:true"`
	UpdatedBy                  *uint64   `gorm:"column:updated_by"`
	CreatedAt                  time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                  time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (CaseRecoveryPolicy) TableName() string { return "alert_case_recovery_policies" }

// CaseRecoveryCheck is one append-only probe or transaction observation for a
// case. It never changes alert status; the recovery verifier evaluates it.
type CaseRecoveryCheck struct {
	ID            uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope         string     `gorm:"column:scope;size:80;not null;index:idx_alert_case_recovery_checks_case_observed,priority:1"`
	CaseID        uint64     `gorm:"column:case_id;not null;index:idx_alert_case_recovery_checks_case_observed,priority:2"`
	CheckType     string     `gorm:"column:check_type;size:32;not null;default:''"`
	Target        string     `gorm:"column:target;size:255;not null;default:''"`
	Status        string     `gorm:"column:status;size:16;not null;default:'unknown'"`
	Source        string     `gorm:"column:source;size:64;not null;default:'external_probe'"`
	PolicyVersion string     `gorm:"column:policy_version;size:64;not null;default:''"`
	Summary       string     `gorm:"column:summary;size:500;not null;default:''"`
	EvidenceRef   string     `gorm:"column:evidence_ref;size:255;not null;default:''"`
	ErrorRate     *float64   `gorm:"column:error_rate"`
	LatencyMs     *float64   `gorm:"column:latency_ms"`
	ObservedAt    time.Time  `gorm:"column:observed_at;index:idx_alert_case_recovery_checks_case_observed,priority:3"`
	ValidUntil    *time.Time `gorm:"column:valid_until"`
	CreatedBy     *uint64    `gorm:"column:created_by"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime"`
}

func (CaseRecoveryCheck) TableName() string { return "alert_case_recovery_checks" }
