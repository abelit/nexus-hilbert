// Package alertbinding holds persistence entities for the Alertmanager to
// Yida form binding sub-domain.
//
// Hilbert is the authoritative store for binding definitions: a mutable draft
// lives on Binding, published definitions are immutable Version snapshots, and
// Meta carries the monotonically increasing revision that Morse polls to
// decide whether its last-known-good cache is stale.
package alertbinding

import "time"

// Binding is one Alertmanager -> Yida form configuration row. DraftJSON is the
// working copy; ActiveVersion points at the published Version snapshot (0 when
// never published).
type Binding struct {
	ID            uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	Key           string    `gorm:"column:key;size:64;not null;uniqueIndex:uniq_alert_binding_key"`
	Name          string    `gorm:"column:name;size:128;not null;default:''"`
	Enabled       bool      `gorm:"column:enabled;not null"`
	Priority      int       `gorm:"column:priority;not null;default:0"`
	DraftJSON     string    `gorm:"column:draft_json;type:text;not null"`
	ActiveVersion int       `gorm:"column:active_version;not null;default:0"`
	CreatedBy     uint64    `gorm:"column:created_by;not null;default:0"`
	UpdatedBy     uint64    `gorm:"column:updated_by;not null;default:0"`
	CreatedAt     time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (Binding) TableName() string { return "alert_form_bindings" }

// Version is an immutable published snapshot of one binding definition.
// Versions are never updated or deleted, including when the parent binding is
// deleted, so history stays traceable and version numbers are never reused.
type Version struct {
	ID             uint64    `gorm:"column:id;primaryKey;autoIncrement"`
	BindingKey     string    `gorm:"column:binding_key;size:64;not null;uniqueIndex:uniq_alert_binding_version,priority:1"`
	Version        int       `gorm:"column:version;not null;uniqueIndex:uniq_alert_binding_version,priority:2"`
	DefinitionJSON string    `gorm:"column:definition_json;type:text;not null"`
	PublishedBy    uint64    `gorm:"column:published_by;not null;default:0"`
	PublishedAt    time.Time `gorm:"column:published_at;autoCreateTime"`
}

func (Version) TableName() string { return "alert_form_binding_versions" }

// Meta is the single-row (ID=1) sync state table. Revision increments on every
// change visible to Morse; Initialized becomes true after the first successful
// publish so Morse can tell "never configured" from "all bindings removed".
type Meta struct {
	ID          uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Revision    int64     `gorm:"column:revision;not null;default:0"`
	Initialized bool      `gorm:"column:initialized;not null"`
	UpdatedAt   time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (Meta) TableName() string { return "alert_form_binding_meta" }
