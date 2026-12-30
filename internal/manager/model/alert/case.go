package alert

import "time"

const (
	CaseStatusOpen         = "open"
	CaseStatusAcknowledged = "acknowledged"
	CaseStatusObserving    = "observing"
	CaseStatusPendingClose = "pending_close"
	CaseStatusClosed       = "closed"
	CaseStatusMerged       = "merged"

	CasePriorityP0 = "P0"
	CasePriorityP1 = "P1"
	CasePriorityP2 = "P2"
	CasePriorityP3 = "P3"
	CasePriorityP4 = "P4"

	CaseEventCreated        = "created"
	CaseEventMemberJoined   = "member_joined"
	CaseEventMemberRemoved  = "member_removed"
	CaseEventPriority       = "priority_changed"
	CaseEventStatus         = "status_changed"
	CaseEventClaimed        = "claimed"
	CaseEventClosed         = "closed"
	CaseEventCandidate      = "candidate_case"
	CaseEventPolicySnapshot = "policy_snapshot"
)

// Case is a fault event aggregate (M3). It groups independently actionable
// business episodes that share a proven resource/anchor and fault family.
type Case struct {
	ID                         uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope                      string     `gorm:"column:scope;size:80;not null;index:idx_alert_cases_scope_status_priority,priority:1"`
	PartitionKey               string     `gorm:"column:partition_key;size:191;not null;index:idx_alert_cases_partition_anchor,priority:1"`
	Anchor                     string     `gorm:"column:anchor;size:191;not null;index:idx_alert_cases_partition_anchor,priority:2"`
	FaultFamily                string     `gorm:"column:fault_family;size:64;not null;default:'';index:idx_alert_cases_partition_anchor,priority:3"`
	AnalysisVersion            int        `gorm:"column:analysis_version;not null;default:1"`
	InvestigationStrategy      string     `gorm:"column:investigation_strategy;size:16;not null;default:''"`
	MaxActiveSeverity          string     `gorm:"column:max_active_severity;size:16;not null;default:''"`
	PeakSeverity               string     `gorm:"column:peak_severity;size:16;not null;default:''"`
	Priority                   string     `gorm:"column:priority;size:8;not null;default:'P3'"`
	PeakPriority               string     `gorm:"column:peak_priority;size:8;not null;default:'P3'"`
	PriorityPendingReview      bool       `gorm:"column:priority_pending_review;not null;default:false"`
	PriorityManual             string     `gorm:"column:priority_manual;size:8;not null;default:''"`
	PriorityManualUntil        *time.Time `gorm:"column:priority_manual_until"`
	PriorityManualBy           *uint64    `gorm:"column:priority_manual_by"`
	PriorityManualReason       string     `gorm:"column:priority_manual_reason;type:text"`
	PriorityManualEvidenceJSON string     `gorm:"column:priority_manual_evidence_json;type:text"`
	PriorityDowngradeCandidate string     `gorm:"column:priority_downgrade_candidate;size:8;not null;default:''"`
	PriorityDowngradeSince     *time.Time `gorm:"column:priority_downgrade_since"`
	DecisionJSON               string     `gorm:"column:decision_json;type:text;not null"`
	Status                     string     `gorm:"column:status;size:32;not null;default:'open';index:idx_alert_cases_scope_status_priority,priority:2"`
	MemberCount                int        `gorm:"column:member_count;not null;default:0"`
	OwnerUserID                *uint64    `gorm:"column:owner_user_id"`
	StartedAt                  time.Time  `gorm:"column:started_at;index:idx_alert_cases_scope_status_priority,priority:4"`
	FirstMemberAt              time.Time  `gorm:"column:first_member_at;index:idx_alert_cases_partition_anchor,priority:4"`
	LastChangedAt              time.Time  `gorm:"column:last_changed_at"`
	RecoveredAt                *time.Time `gorm:"column:recovered_at"`
	ObservationUntil           *time.Time `gorm:"column:observation_until"`
	ClosedAt                   *time.Time `gorm:"column:closed_at"`
	MergedIntoCaseID           *uint64    `gorm:"column:merged_into_case_id"`
	RowVersion                 uint64     `gorm:"column:row_version;not null;default:1"`
	CreatedAt                  time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                  time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (Case) TableName() string { return "alert_cases" }

// CaseEvent is an append-only event log for a case.
type CaseEvent struct {
	ID          uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope       string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_case_events_scope_case_seq,priority:1"`
	CaseID      uint64    `gorm:"column:case_id;not null;uniqueIndex:uk_alert_case_events_scope_case_seq,priority:2;index:idx_alert_case_events_case"`
	Seq         int       `gorm:"column:seq;not null;uniqueIndex:uk_alert_case_events_scope_case_seq,priority:3"`
	EventType   string    `gorm:"column:event_type;size:32;not null;default:''"`
	ActorType   string    `gorm:"column:actor_type;size:16;not null;default:'system'"`
	ActorID     *uint64   `gorm:"column:actor_id"`
	PayloadJSON string    `gorm:"column:payload_json;type:text;not null"`
	OccurredAt  time.Time `gorm:"column:occurred_at"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (CaseEvent) TableName() string { return "alert_case_events" }

// CasePriorityAssessment is an append-only record of every priority
// adjudication: input summary, evidence freshness, policy version, matched
// rule, suggested priority, applied priority, manual overrides and actor.
type CasePriorityAssessment struct {
	ID                uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope             string    `gorm:"column:scope;size:80;not null;index:idx_alert_case_priority_scope_case,priority:1"`
	CaseID            uint64    `gorm:"column:case_id;not null;index:idx_alert_case_priority_scope_case,priority:2"`
	CaseVersion       uint64    `gorm:"column:case_version;not null;default:0"`
	PolicyVersion     string    `gorm:"column:policy_version;size:64;not null;default:''"`
	InputsJSON        string    `gorm:"column:inputs_json;type:text;not null"`
	EvidenceRefsJSON  string    `gorm:"column:evidence_refs_json;type:text;not null"`
	EvidenceState     string    `gorm:"column:evidence_state;size:32;not null;default:''"`
	MatchedRule       string    `gorm:"column:matched_rule;size:64;not null;default:''"`
	SuggestedPriority string    `gorm:"column:suggested_priority;size:8;not null;default:''"`
	AppliedPriority   string    `gorm:"column:applied_priority;size:8;not null;default:''"`
	PendingReview     bool      `gorm:"column:pending_review;not null;default:false"`
	ManualOverride    bool      `gorm:"column:manual_override;not null;default:false"`
	ManualPriority    string    `gorm:"column:manual_priority;size:8;not null;default:''"`
	ConfirmedBy       *uint64   `gorm:"column:confirmed_by"`
	ActorType         string    `gorm:"column:actor_type;size:16;not null;default:'system'"`
	ActorID           *uint64   `gorm:"column:actor_id"`
	Reason            string    `gorm:"column:reason;type:text;not null"`
	OccurredAt        time.Time `gorm:"column:occurred_at"`
	CreatedAt         time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (CasePriorityAssessment) TableName() string { return "alert_case_priority_assessments" }
