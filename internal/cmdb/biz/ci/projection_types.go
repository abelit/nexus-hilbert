package ci

import (
	"context"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// ProjectionItemStatus is the per-item outcome recorded in the projection
// ledger and returned in a projection batch response.
//
// The values match the projectionmodel.ItemStatus* constants; the biz layer
// keeps its own copy so it does not depend on the persistence model.
type ProjectionItemStatus string

const (
	// ProjectionStatusApplied means the item created or changed the mapped CI.
	ProjectionStatusApplied ProjectionItemStatus = "applied"
	// ProjectionStatusUnchanged means the item produced no CI changes.
	ProjectionStatusUnchanged ProjectionItemStatus = "unchanged"
	// ProjectionStatusConflict means the item could not be applied without a
	// conflict that needs review.
	ProjectionStatusConflict ProjectionItemStatus = "conflict"
	// ProjectionStatusRejected means the item was refused; nothing was written
	// for it.
	ProjectionStatusRejected ProjectionItemStatus = "rejected"
)

// Item reason codes recorded beside the status. reasons are stable strings so
// connectors and the console can act on them without parsing prose.
const (
	// ProjectionReasonStaleObservation means the observation is older than the
	// identity's last recorded observation.
	ProjectionReasonStaleObservation = "stale_observation"
	// ProjectionReasonMappedCIMissing means the identity maps to a CI that no
	// longer exists.
	ProjectionReasonMappedCIMissing = "mapped_ci_missing"
	// ProjectionReasonIdentitySuppressed means the source identity maps to a
	// CI that was manually deleted. Automatic projection does not recreate it;
	// an explicit manual sync may recreate it.
	ProjectionReasonIdentitySuppressed = "identity_suppressed"
	// ProjectionReasonModelMismatch means the mapped CI belongs to a different
	// model than the projection item targets.
	ProjectionReasonModelMismatch = "model_mismatch"
	// ProjectionReasonCanonicalKeyExists means an unmapped CI already holds the
	// canonical key the item would create.
	ProjectionReasonCanonicalKeyExists = "canonical_key_exists"
	// ProjectionReasonInvalidValue means a supplied value failed the model's
	// type, choice, storage or width validation.
	ProjectionReasonInvalidValue = "invalid_value"
	// ProjectionReasonRequiredAttributeMissing means a create omitted a
	// required, non-computed attribute.
	ProjectionReasonRequiredAttributeMissing = "required_attribute_missing"
	// ProjectionReasonRequiredAttributeEmpty means the item supplied an empty
	// value for a required attribute, on create or update.
	ProjectionReasonRequiredAttributeEmpty = "required_attribute_empty"
)

// ProjectionBatchRequest is one projection batch submitted by a connector.
type ProjectionBatchRequest struct {
	SourceSystem   string    `json:"source_system"`
	BatchID        string    `json:"batch_id"`
	SourceRevision string    `json:"source_revision,omitempty"`
	ObservedAt     time.Time `json:"observed_at"`
	DryRun         bool      `json:"dry_run"`
	// AllowRecreate lets an explicit manual sync recreate a CI whose identity
	// was suppressed by a manual CMDB delete. Scheduled syncs leave it false.
	AllowRecreate bool                    `json:"allow_recreate,omitempty"`
	Actor         string                  `json:"-"`
	Items         []ProjectionItemRequest `json:"items"`
}

// ProjectionItemRequest is one entity in a projection batch.
type ProjectionItemRequest struct {
	ItemKey    string            `json:"item_key"`
	EntityType string            `json:"entity_type"`
	SourceID   string            `json:"source_id"`
	ModelRef   string            `json:"model"`
	Values     map[string]any    `json:"values"`
	References map[string]string `json:"references,omitempty"`
}

// ProjectionItemResult is the ledger outcome for one projection item.
type ProjectionItemResult struct {
	ItemKey    string    `json:"item_key"`
	EntityType string    `json:"entity_type"`
	SourceID   string    `json:"source_id"`
	Status     string    `json:"status"`
	Reason     string    `json:"reason"`
	CIID       *model.ID `json:"ci_id"`
	Changes    []Change  `json:"changes"`
}

// ProjectionBatchResult is the response for one projection batch.
type ProjectionBatchResult struct {
	BatchID        string                 `json:"batch_id"`
	SourceSystem   string                 `json:"source_system"`
	SourceRevision string                 `json:"source_revision"`
	DryRun         bool                   `json:"dry_run"`
	Items          []ProjectionItemResult `json:"items"`
	Counts         ProjectionCounts       `json:"counts"`
}

// ProjectionCounts aggregates the per-item outcomes of a batch.
type ProjectionCounts struct {
	Total     int `json:"total"`
	Applied   int `json:"applied"`
	Unchanged int `json:"unchanged"`
	Conflict  int `json:"conflict"`
	Rejected  int `json:"rejected"`
}

// ProjectionBatchItemRef is one requested item's stable identity as captured
// in the batch header. The manifest keeps the original count, order and entity
// identity so an incomplete batch can only resume its exact missing keys.
type ProjectionBatchItemRef struct {
	ItemKey    string `json:"item_key"`
	EntityType string `json:"entity_type"`
	SourceID   string `json:"source_id"`
}

// ProjectionBatchState is the persisted header of a projection batch.
type ProjectionBatchState struct {
	BatchID        string
	SourceSystem   string
	SourceRevision string
	Actor          string
	RequestedCount int
	ItemRefs       []ProjectionBatchItemRef
}

// ProjectedItemWrite is everything the store needs to apply one projection
// item: the resolved model and attribute specs, the canonical key, the desired
// values, and the observation time.
type ProjectedItemWrite struct {
	BatchID          string
	ItemKey          string
	SourceSystem     string
	SourceEntityType string
	SourceID         string
	TypeName         string
	TypeID           model.ID
	UniqueAttrID     model.ID
	CanonicalKey     string
	Specs            map[model.ID]AttributeSpec
	Values           map[model.ID]any
	References       map[string]string
	ObservedAt       time.Time
	Audit            AuditInfo
	DryRun           bool
	AllowRecreate    bool
}

// ProjectedItemOutcome is a per-item outcome decided before the store's apply
// step — for example a use-case validation or ownership rejection. Persisting
// it gives the batch ledger a complete, ordered audit trail and makes replay
// return the original rejection instead of re-evaluating it.
type ProjectedItemOutcome struct {
	BatchID          string
	ItemKey          string
	SourceSystem     string
	SourceEntityType string
	SourceID         string
	ObservedAt       time.Time
	Status           ProjectionItemStatus
	Reason           string
	CIID             *model.ID
	Changes          []Change
}

// ProjectionRepo is the CMDB persistence port for RFC-012 projections: the
// batch ledger header, the per-item outcomes, and the transactional
// identity/CI apply step.
type ProjectionRepo interface {
	// LoadProjectionBatch returns the batch header, or nil when it does not
	// exist.
	LoadProjectionBatch(ctx context.Context, batchID string) (*ProjectionBatchState, error)

	// CreateProjectionBatch records the batch header. A repeated batch_id is
	// tolerated and leaves the existing header untouched.
	CreateProjectionBatch(ctx context.Context, state ProjectionBatchState) error

	// LoadProjectionItems returns the batch's recorded item outcomes ordered
	// by ledger id.
	LoadProjectionItems(ctx context.Context, batchID string) ([]ProjectionItemResult, error)

	// RecordProjectedItem records a pre-computed outcome for (batch_id,
	// item_key) without touching a CI or identity. An already recorded row wins
	// and is returned as-is so replay stays idempotent.
	RecordProjectedItem(ctx context.Context, in ProjectedItemOutcome) (*ProjectionItemResult, error)

	// ApplyProjectedItem applies one item in a single transaction: identity
	// lookup, conflict and stale checks, value validation, CI create/update,
	// identity upsert and ledger item insert. A previously recorded (batch_id,
	// item_key) outcome is returned as-is. Dry-run computes the preview without
	// writing any table and ignores previously recorded ledger outcomes.
	ApplyProjectedItem(ctx context.Context, in ProjectedItemWrite) (*ProjectionItemResult, error)

	// QueryProjectionStatuses returns the external identity and latest ledger
	// outcome for each requested source entity. Unknown entities return a
	// "never" state.
	QueryProjectionStatuses(ctx context.Context, sourceSystem string, items []ProjectionStatusQuery) ([]ProjectionStatus, error)
}

// ProjectionStatusQuery identifies one external identity to inspect.
type ProjectionStatusQuery struct {
	EntityType string `json:"entity_type"`
	SourceID   string `json:"source_id"`
}

// ProjectionStatus is the CMDB-side state of one external identity. State is
// the user-facing summary (synced, conflict, rejected, never, suppressed,
// retired, ...).
type ProjectionStatus struct {
	EntityType    string     `json:"entity_type"`
	SourceID      string     `json:"source_id"`
	State         string     `json:"state"`
	CIID          *model.ID  `json:"ci_id"`
	Reason        string     `json:"reason"`
	BatchID       string     `json:"batch_id"`
	IdentityState string     `json:"identity_state"`
	ObservedAt    *time.Time `json:"observed_at"`
	LastSeenAt    *time.Time `json:"last_seen_at"`
	ProjectedAt   *time.Time `json:"projected_at"`
}
