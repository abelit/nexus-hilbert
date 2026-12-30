package alert

import "time"

// Resource match roles and statuses for alert_resource_matches (RFC-014 §3).
const (
	ResourceRoleTarget  = "target"
	ResourceRoleHost    = "host"
	ResourceRoleCluster = "cluster"
	ResourceRoleService = "service"

	ResourceMatchMatched     = "matched"
	ResourceMatchCandidate   = "candidate"
	ResourceMatchUnmatched   = "unmatched"
	ResourceMatchAmbiguous   = "ambiguous"
	ResourceMatchStale       = "stale"
	ResourceMatchDenied      = "denied"
	ResourceMatchUnavailable = "unavailable"
)

// ResourceMatch is one versioned identity resolution result for an episode
// role. The unique key is (scope, episode_id, role, revision); historical
// revisions are retained rather than silently overwritten.
type ResourceMatch struct {
	ID            uint64     `gorm:"column:id;primaryKey;autoIncrement"`
	Scope         string     `gorm:"column:scope;size:80;not null;uniqueIndex:uk_alert_resource_matches_scope_episode_role_rev,priority:1"`
	EpisodeID     uint64     `gorm:"column:episode_id;not null;uniqueIndex:uk_alert_resource_matches_scope_episode_role_rev,priority:2;index:idx_alert_resource_matches_episode"`
	Role          string     `gorm:"column:role;size:32;not null;uniqueIndex:uk_alert_resource_matches_scope_episode_role_rev,priority:3"`
	Revision      string     `gorm:"column:revision;size:64;not null;uniqueIndex:uk_alert_resource_matches_scope_episode_role_rev,priority:4"`
	Status        string     `gorm:"column:status;size:32;not null;default:'';index:idx_alert_resource_matches_status"`
	EntityType    string     `gorm:"column:entity_type;size:64;not null;default:''"`
	SourceSystem  string     `gorm:"column:source_system;size:64;not null;default:''"`
	SourceID      string     `gorm:"column:source_id;size:128;not null;default:''"`
	CIID          *uint64    `gorm:"column:ci_id;index:idx_alert_resource_matches_ci"`
	CanonicalKey  string     `gorm:"column:canonical_key;size:255;not null;default:''"`
	Confidence    *float64   `gorm:"column:confidence"`
	EvidenceJSON  string     `gorm:"column:evidence_json;type:text;not null"`
	ObservedAt    *time.Time `gorm:"column:observed_at"`
	StaleAt       *time.Time `gorm:"column:stale_at"`
	PolicyVersion string     `gorm:"column:policy_version;size:64;not null;default:''"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (ResourceMatch) TableName() string { return "alert_resource_matches" }
