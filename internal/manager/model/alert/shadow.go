package alert

import "time"

// Shadow/active ingest run modes and state constants for the isolated
// Alertmanager ingest tables introduced in M1 (RFC-014 §6.1).
const (
	RunModeShadow = "shadow"
	RunModeActive = "active"

	EpisodeStateFiring               = "firing"
	EpisodeStateResolved             = "resolved"
	EpisodeStateSupersededUnverified = "superseded_unverified"

	ControlTypeWatchdog      = "watchdog"
	ControlTypeInfoInhibitor = "info_inhibitor"
	ControlTypeUnrecognized  = "unrecognized"
	ControlStateFiring       = "firing"
	ControlStateResolved     = "resolved"

	TaskKindShadowObserve = "shadow_observe"
	// TaskKindMirrorResolve is the durable post-commit task created for an
	// active-mode mirrored episode. M2.1 creates it in the same transaction
	// as the formal instance; M2.3 attaches asynchronous resource resolution.
	TaskKindMirrorResolve = "mirror_resolve"
	TaskStatePending      = "pending"
	TaskStateRunning      = "running"
	TaskStateDone         = "done"
	TaskStateFailed       = "failed"

	ProcessingKindQuarantine          = "ingest_quarantine"
	ProcessingKindGap                 = "ingest_gap"
	ProcessingKindNativeEventScan     = "native_event_scan"
	ProcessingKindResourceResolveScan = "resource_resolve_scan"
	EpisodeQualityPartialHistory      = "partial_history"
)

// SignalHead is the per-(scope, signal_key) head/watermark row.
type SignalHead struct {
	ID               uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope            string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_signal_heads_scope_signal,priority:1"`
	SignalKey        string    `gorm:"column:signal_key;size:64;not null;uniqueIndex:uk_alert_signal_heads_scope_signal,priority:2"`
	OriginID         string    `gorm:"column:origin_id;size:64;not null;default:''"`
	ClusterUID       string    `gorm:"column:cluster_uid;size:128;not null;default:''"`
	LatestStartSec   int64     `gorm:"column:latest_start_sec;not null;default:0"`
	LatestStartNsec  int32     `gorm:"column:latest_start_nsec;not null;default:0"`
	CurrentEpisodeID *uint64   `gorm:"column:current_episode_id;index:idx_alert_signal_heads_current_episode"`
	IncidentID       *uint64   `gorm:"column:incident_id"`
	RowVersion       uint64    `gorm:"column:row_version;not null;default:1"`
	CreatedAt        time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (SignalHead) TableName() string { return "alert_signal_heads" }

// Episode is one firing/resolved round of a signal. Start/end instants are
// stored as UTC seconds + nanoseconds so MySQL DATETIME precision cannot lose
// identity.
type Episode struct {
	ID               uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope            string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_episodes_scope_episode,priority:1"`
	EpisodeKey       string    `gorm:"column:episode_key;size:64;not null;uniqueIndex:uk_alert_episodes_scope_episode,priority:2"`
	SignalKey        string    `gorm:"column:signal_key;size:64;not null;index:idx_alert_episodes_signal_start,priority:1"`
	OriginID         string    `gorm:"column:origin_id;size:64;not null;default:''"`
	ClusterUID       string    `gorm:"column:cluster_uid;size:128;not null;default:''"`
	RuleName         string    `gorm:"column:rule_name;size:256;not null;default:''"`
	DisplayName      string    `gorm:"column:display_name;size:256;not null;default:''"`
	RawSeverity      string    `gorm:"column:raw_severity;size:64;not null;default:''"`
	Severity         string    `gorm:"column:severity;size:16;not null;default:''"`
	RawLevel         *string   `gorm:"column:raw_level;size:16"`
	LevelConflict    bool      `gorm:"column:level_conflict;not null;default:false"`
	QualityFlagsJSON string    `gorm:"column:quality_flags_json;type:text;not null"`
	Actionable       string    `gorm:"column:actionable;size:16;not null;default:''"`
	ContextOnly      bool      `gorm:"column:context_only;not null;default:false"`
	Category         string    `gorm:"column:category;size:64;not null;default:''"`
	SignalDim        string    `gorm:"column:signal_dim;size:64;not null;default:''"`
	Title            string    `gorm:"column:title;size:256;not null;default:''"`
	Summary          string    `gorm:"column:summary;type:text;not null"`
	Description      string    `gorm:"column:description;type:text;not null"`
	RunbookURL       string    `gorm:"column:runbook_url;size:512;not null;default:''"`
	StartSec         int64     `gorm:"column:start_sec;not null;index:idx_alert_episodes_signal_start,priority:2"`
	StartNsec        int32     `gorm:"column:start_nsec;not null;index:idx_alert_episodes_signal_start,priority:3"`
	EndSec           *int64    `gorm:"column:end_sec"`
	EndNsec          *int32    `gorm:"column:end_nsec"`
	EndEstimated     bool      `gorm:"column:end_estimated;not null;default:false"`
	LastObservedAt   time.Time `gorm:"column:last_observed_at"`
	ObservedCount    uint64    `gorm:"column:observed_count;not null;default:0"`
	DuplicateCount   uint64    `gorm:"column:duplicate_count;not null;default:0"`
	LateCount        uint64    `gorm:"column:late_count;not null;default:0"`
	State            string    `gorm:"column:state;size:32;not null;index:idx_alert_episodes_scope_state,priority:1"`
	FiringSeen       bool      `gorm:"column:firing_seen;not null;default:false"`
	ResolvedSeen     bool      `gorm:"column:resolved_seen;not null;default:false"`
	Superseded       bool      `gorm:"column:superseded;not null;default:false"`
	GapReason        string    `gorm:"column:gap_reason;size:64;not null;default:''"`
	MappingVersion   string    `gorm:"column:mapping_version;size:32;not null;default:''"`
	PolicyVersion    string    `gorm:"column:policy_version;size:64;not null;default:''"`
	InstanceID       *uint64   `gorm:"column:instance_id"`
	CaseID           *uint64   `gorm:"column:case_id"`
	RowVersion       uint64    `gorm:"column:row_version;not null;default:1"`
	CreatedAt        time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (Episode) TableName() string { return "alert_episodes" }

// ControlSignal is the isolated state for severity=none control signals
// (Watchdog, InfoInhibitor, unrecognized). It never creates business rows.
type ControlSignal struct {
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope             string     `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_control_signals_scope_origin_signal,priority:1"`
	OriginID          string     `gorm:"column:origin_id;size:64;not null;uniqueIndex:uk_alert_control_signals_scope_origin_signal,priority:2"`
	SignalKey         string     `gorm:"column:signal_key;size:64;not null;uniqueIndex:uk_alert_control_signals_scope_origin_signal,priority:3"`
	ClusterUID        string     `gorm:"column:cluster_uid;size:128;not null;default:''"`
	RuleName          string     `gorm:"column:rule_name;size:256;not null;default:''"`
	ControlType       string     `gorm:"column:control_type;size:32;not null;default:''"`
	State             string     `gorm:"column:state;size:16;not null;default:''"`
	CurrentEpisodeKey string     `gorm:"column:current_episode_key;size:64;not null;default:''"`
	CurrentStartSec   int64      `gorm:"column:current_start_sec;not null;default:0"`
	CurrentStartNsec  int32      `gorm:"column:current_start_nsec;not null;default:0"`
	CurrentEndSec     *int64     `gorm:"column:current_end_sec"`
	CurrentEndNsec    *int32     `gorm:"column:current_end_nsec"`
	EndEstimated      bool       `gorm:"column:end_estimated;not null;default:false"`
	FirstObservedAt   time.Time  `gorm:"column:first_observed_at"`
	LastObservedAt    time.Time  `gorm:"column:last_observed_at"`
	LastLateAt        *time.Time `gorm:"column:last_late_at"`
	ObservedCount     uint64     `gorm:"column:observed_count;not null;default:0"`
	DuplicateCount    uint64     `gorm:"column:duplicate_count;not null;default:0"`
	LateCount         uint64     `gorm:"column:late_count;not null;default:0"`
	RawLevel          *string    `gorm:"column:raw_level;size:16"`
	QualityFlagsJSON  string     `gorm:"column:quality_flags_json;type:text;not null"`
	MappingVersion    string     `gorm:"column:mapping_version;size:32;not null;default:''"`
	RowVersion        uint64     `gorm:"column:row_version;not null;default:1"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (ControlSignal) TableName() string { return "alert_control_signals" }

// ProcessingState stores bounded quarantine/gap summaries and processing
// cursors per (scope, kind, partition).
type ProcessingState struct {
	ID           uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Scope        string    `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_processing_state_scope_kind_partition,priority:1"`
	Kind         string    `gorm:"column:kind;size:32;not null;uniqueIndex:uk_alert_processing_state_scope_kind_partition,priority:2"`
	PartitionKey string    `gorm:"column:partition_key;size:128;not null;uniqueIndex:uk_alert_processing_state_scope_kind_partition,priority:3"`
	PayloadJSON  string    `gorm:"column:payload_json;type:text;not null"`
	RowVersion   uint64    `gorm:"column:row_version;not null;default:1"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (ProcessingState) TableName() string { return "alert_processing_state" }

// Task is a durable post-commit task for ingest/shadow processing.
type Task struct {
	ID              uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope           string     `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_tasks_scope_kind_operation,priority:1"`
	Kind            string     `gorm:"column:kind;size:32;not null;uniqueIndex:uk_alert_tasks_scope_kind_operation,priority:2"`
	OperationKey    string     `gorm:"column:operation_key;size:191;not null;uniqueIndex:uk_alert_tasks_scope_kind_operation,priority:3"`
	PayloadJSON     string     `gorm:"column:payload_json;type:text;not null"`
	State           string     `gorm:"column:state;size:16;not null;default:pending;index:idx_alert_tasks_state_not_before,priority:1"`
	Priority        int        `gorm:"column:priority;not null;default:0"`
	NotBefore       time.Time  `gorm:"column:not_before;index:idx_alert_tasks_state_not_before,priority:2"`
	LeaseOwner      string     `gorm:"column:lease_owner;size:128;not null;default:''"`
	LeaseGeneration uint64     `gorm:"column:lease_generation;not null;default:0"`
	LeaseUntil      *time.Time `gorm:"column:lease_until"`
	Attempts        int        `gorm:"column:attempts;not null;default:0"`
	LastErrorClass  string     `gorm:"column:last_error_class;size:64;not null;default:''"`
	CreatedAt       time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (Task) TableName() string { return "alert_tasks" }
