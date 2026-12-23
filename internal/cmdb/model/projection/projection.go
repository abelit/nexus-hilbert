// Package projection holds the RFC-012 CMDB-owned projection entities: the
// external identity mapping between infrastructure sources and CIs, and the
// append-only ledger of projection batches and their per-item outcomes.
//
// These tables are port-only (cantor has no counterpart). They are additive:
// existing CMDB tables and code ignore them.
package projection

import (
	"time"

	cmdbmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// Identity lifecycle states for an external identity mapping (RFC-012).
//
// The values are untyped strings so they can be written to the string column
// and compared against API status values without conversions.
const (
	// IdentityStateActive is a live mapping to a canonical CI.
	IdentityStateActive = "active"
	// IdentityStateAliased marks an older source identifier retained as an
	// alias of the canonical identity (rebind, UID migration, cluster rebuild).
	IdentityStateAliased = "aliased"
	// IdentityStateReplaced marks a mapping superseded by a new identity.
	IdentityStateReplaced = "replaced"
	// IdentityStateRetired marks an identity whose source disappeared past the
	// stale grace period; the CI itself is not deleted automatically.
	IdentityStateRetired = "retired"
	// IdentityStateMerged marks an identity folded into another CI.
	IdentityStateMerged = "merged"
	// IdentityStateSuppressed is a tombstone that prevents a manually deleted CI
	// from being recreated from the same source identity.
	IdentityStateSuppressed = "suppressed"
)

// Per-item outcomes recorded in the projection ledger.
const (
	// ItemStatusApplied means the item changed (or created) the mapped CI.
	ItemStatusApplied = "applied"
	// ItemStatusUnchanged means the item produced no CI changes.
	ItemStatusUnchanged = "unchanged"
	// ItemStatusConflict means the item could not be applied without a
	// conflict that needs review (for example a canonical key owned by an
	// unmapped CI, or a mapped CI whose model no longer matches).
	ItemStatusConflict = "conflict"
	// ItemStatusRejected means the item was refused (for example a stale
	// observation); nothing was written for it.
	ItemStatusRejected = "rejected"
)

// ExternalIdentity maps one source-system entity to a CMDB CI
// (c_ci_external_identities).
//
// The unique key is (source_system, source_entity_type, source_id). It applies
// to every row: identities are never soft-deleted or hard-deleted, so a
// suppressed or retired identifier still occupies its key and the lifecycle is
// carried by IdentityState instead. A single CI may have several identity rows
// (aliases from rebind, UID migration, or cluster rebuild), so ci_id is a plain
// index rather than unique.
type ExternalIdentity struct {
	cmdbmodel.Base

	TenantID         string `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_ci_external_identities_tenant_id;uniqueIndex:idx_c_ci_external_identities_tenant_source,priority:1"`
	SourceSystem     string `gorm:"column:source_system;size:64;not null;uniqueIndex:idx_c_ci_external_identities_tenant_source,priority:2"`
	SourceEntityType string `gorm:"column:source_entity_type;size:32;not null;uniqueIndex:idx_c_ci_external_identities_tenant_source,priority:3"`
	SourceID         string `gorm:"column:source_id;size:128;not null;uniqueIndex:idx_c_ci_external_identities_tenant_source,priority:4"`

	CIID cmdbmodel.ID `gorm:"column:ci_id;not null;index:idx_c_ci_external_identities_ci_id"`

	// CanonicalKey is the deterministic, immutable key stored in the CI's
	// unique attribute. It does not change when the source's raw fingerprint
	// or UID changes; the old raw identifier stays as another identity row.
	//
	// The width matches the indexed-text value column (value.MaxIndexedTextLen,
	// 128): the same key is written as the CI's unique attribute value, so a
	// wider identity column would merely defer the overflow to MySQL.
	CanonicalKey string `gorm:"column:canonical_key;size:128;not null;index:idx_c_ci_external_identities_canonical_key"`

	// IdentityKind names the identifier family, e.g. fingerprint,
	// cluster_uid_node_uid, strong_network_id.
	IdentityKind string `gorm:"column:identity_kind;size:32;not null;default:''"`

	IdentityState string `gorm:"column:identity_state;size:16;not null;default:'active'"`

	ObservedAt *time.Time `gorm:"column:observed_at"`
	LastSeenAt *time.Time `gorm:"column:last_seen_at"`
	StaleAt    *time.Time `gorm:"column:stale_at"`
}

func (ExternalIdentity) TableName() string { return "c_ci_external_identities" }

// Batch is one projection request's ledger header (c_ci_projection_batches).
//
// Append-only: the ledger records what happened and is never rewritten. A
// repeated batch_id is replayed from these rows rather than reprocessed, which
// is why batch_id carries a unique index.
type Batch struct {
	cmdbmodel.AppendOnlyBase

	TenantID       string `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_ci_projection_batches_tenant_id;uniqueIndex:idx_c_ci_projection_batches_tenant_batch,priority:1"`
	BatchID        string `gorm:"column:batch_id;size:128;not null;uniqueIndex:idx_c_ci_projection_batches_tenant_batch,priority:2"`
	SourceSystem   string `gorm:"column:source_system;size:64;not null"`
	SourceRevision string `gorm:"column:source_revision;size:128;not null;default:''"`
	RequestedCount int    `gorm:"column:requested_count;not null;default:0"`
	Actor          string `gorm:"column:actor;size:128;not null;default:''"`

	// ItemRefsJSON is the ordered manifest of the batch's requested items
	// captured when the header was created. It lets an incomplete batch resume
	// only its exact missing item keys in their original positions, and rejects
	// a replay that reuses the batch_id with a different item list. It is
	// nullable so the additive AutoMigrate column is safe on both backends.
	//
	// MEDIUMTEXT (16 MiB), not TEXT: a valid batch may carry 1000 items and the
	// serialized manifest can exceed MySQL TEXT's 64 KiB limit. The use case and
	// repository both bound the serialized manifest to 4 MiB before insert.
	ItemRefsJSON string `gorm:"column:item_refs_json;type:mediumtext"`
}

func (Batch) TableName() string { return "c_ci_projection_batches" }

// Item is one item's outcome inside a projection batch (c_ci_projection_items).
//
// Append-only, like its batch header. Every non-dry-run item receives a row,
// including outcomes rejected before the CI write step, so a replay always
// reconstructs the original ordered result and audit trail. (batch_id,
// item_key) is the per-item idempotency key: replaying an item returns the
// stored outcome. CIID is NULL for outcomes that did not resolve to a CI
// (conflict or rejected).
type Item struct {
	cmdbmodel.AppendOnlyBase

	TenantID         string        `gorm:"column:tenant_id;size:64;not null;default:'default';index:idx_c_ci_projection_items_tenant_id;uniqueIndex:idx_c_ci_projection_items_tenant_batch_item,priority:1"`
	BatchID          string        `gorm:"column:batch_id;size:128;not null;uniqueIndex:idx_c_ci_projection_items_tenant_batch_item,priority:2"`
	ItemKey          string        `gorm:"column:item_key;size:191;not null;uniqueIndex:idx_c_ci_projection_items_tenant_batch_item,priority:3"`
	SourceEntityType string        `gorm:"column:source_entity_type;size:32;not null;default:'';index:idx_c_ci_projection_items_source,priority:1"`
	SourceID         string        `gorm:"column:source_id;size:128;not null;default:'';index:idx_c_ci_projection_items_source,priority:2"`
	CIID             *cmdbmodel.ID `gorm:"column:ci_id;index:idx_c_ci_projection_items_ci_id"`
	Status           string        `gorm:"column:status;size:16;not null"`
	Reason           string        `gorm:"column:reason;size:255;not null;default:''"`

	// ChangesJSON is the serialized field-level change summary. TEXT with no
	// default, matching the MySQL constraint documented on CI.PropsJSON.
	ChangesJSON string `gorm:"column:changes_json;type:text;not null"`

	ObservedAt *time.Time `gorm:"column:observed_at"`
}

func (Item) TableName() string { return "c_ci_projection_items" }
