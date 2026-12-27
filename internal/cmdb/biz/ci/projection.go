package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/google/uuid"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// MaxProjectionBatchItems is the largest number of items one projection batch
// may carry. It matches the discovery batch ceiling (RFC-012).
const MaxProjectionBatchItems = 1000

// MaxProjectionManifestBytes bounds the serialized batch item manifest. It
// matches the HTTP request limit (4 MiB) and leaves ample headroom below the
// MySQL MEDIUMTEXT column capacity (16 MiB). The schema field is MEDIUMTEXT
// because a valid 1000-item manifest can exceed MySQL TEXT's 64 KiB limit.
const MaxProjectionManifestBytes = 4 << 20

// Schema widths of the projection ledger and identity columns. Every bounded
// field is validated at the trust boundary before any repository call so MySQL
// strict mode cannot turn deterministic input into a 500, and non-strict mode
// cannot silently truncate an idempotency key (batch_id/item_key) or corrupt
// provenance (source_system/source_id/actor).
const (
	projectionBatchIDMaxLen        = 128
	projectionSourceSystemMaxLen   = 64
	projectionSourceRevisionMaxLen = 128
	projectionEntityTypeMaxLen     = 32
	projectionSourceIDMaxLen       = 128
	projectionItemKeyMaxLen        = 191
	projectionActorMaxLen          = 128
)

// Errors surfaced by the projection use case and the ownership guard.
var (
	// ErrSourceOwnedAttribute is returned when a non-projection write targets
	// an attribute whose ownership policy is not curated. The message names the
	// attribute and its policy.
	ErrSourceOwnedAttribute = fmt.Errorf("%w: attribute ownership forbids this write", errs.ErrForbidden)

	// ErrProjectionBatchConflict is returned when a batch_id is replayed with a
	// different source system or source revision than the recorded header, or
	// when a replay's item list does not match the recorded batch manifest.
	ErrProjectionBatchConflict = fmt.Errorf("%w: projection batch already exists with a different source, revision or item manifest", errs.ErrConflict)
)

// Item reason codes for projection items refused before reaching the store.
// They are stable strings so connectors and the console can act on them
// without parsing prose.
const (
	// ProjectionReasonModelNotFound means the item's model reference resolved
	// to no model.
	ProjectionReasonModelNotFound = "model_not_found"
	// ProjectionReasonModelResolveFailed means resolving the item's model
	// returned an error.
	ProjectionReasonModelResolveFailed = "model_resolve_failed"
	// ProjectionReasonUnknownAttribute means the item supplied a key that is
	// not an attribute of its model.
	ProjectionReasonUnknownAttribute = "unknown_attribute"
	// ProjectionReasonAttributeNotAllowed means the item targeted an attribute
	// whose ownership policy is not owned by the projection source.
	ProjectionReasonAttributeNotAllowed = "attribute_not_allowed"
	// ProjectionReasonSensitiveAttribute means the item targeted a password,
	// link, file or computed attribute, which projection never writes.
	ProjectionReasonSensitiveAttribute = "sensitive_attribute"
	// ProjectionReasonUniqueAttributeNotAllowed means the model's unique
	// attribute is not owned by projection/system and cannot carry the canonical
	// key.
	ProjectionReasonUniqueAttributeNotAllowed = "unique_attribute_not_allowed"
	// ProjectionReasonUniqueAttributeSupplied means the item's values included
	// the model's unique attribute, which is reserved for the canonical key.
	ProjectionReasonUniqueAttributeSupplied = "unique_attribute_supplied"
	// ProjectionReasonACLDenied means RFC-013 ACL denied the item's model for
	// the projection_write action.
	ProjectionReasonACLDenied = "acl_denied"
	// ProjectionReasonDuplicateAttribute means two value keys resolved to the
	// same attribute id.
	ProjectionReasonDuplicateAttribute = "duplicate_attribute"
)

// WithProjectionRepo injects the RFC-012 projection persistence port. It is
// wired at the composition root after the store exists, matching the other
// optional ports on Usecase.
func (u *Usecase) WithProjectionRepo(repo ProjectionRepo) *Usecase {
	u.projection = repo
	return u
}

// projectionCanonicalNamespace is the fixed RFC 4122 UUIDv5 namespace for
// infrastructure projection canonical keys. Do not change it without migrating
// every c_ci_external_identities row and projected CI unique value.
var projectionCanonicalNamespace = uuid.MustParse("8f3c2a1e-5b7d-4c9a-9e21-7d6b4f0a1c23")

// projectionCanonicalKey builds the immutable UUIDv5 identity key a projected
// CI carries as its model unique value. The input identity tuple is
// sourceSystem:entityType:sourceID; the UUID is deterministic across runs.
func projectionCanonicalKey(sourceSystem, entityType, sourceID string) string {
	return uuid.NewSHA1(projectionCanonicalNamespace, []byte(projectionLegacyCanonicalKey(sourceSystem, entityType, sourceID))).String()
}

// projectionLegacyCanonicalKey is the pre-UUIDv5 canonical key retained in the
// compatibility external_id attribute when a target model binds one.
func projectionLegacyCanonicalKey(sourceSystem, entityType, sourceID string) string {
	return sourceSystem + ":" + entityType + ":" + sourceID
}

// normalizeProjectionBatchRequest trims the batch's identifiers once so
// whitespace variants cannot create distinct identities or batch keys, and
// copies the item slice before mutating it.
func normalizeProjectionBatchRequest(in ProjectionBatchRequest) ProjectionBatchRequest {
	in.BatchID = strings.TrimSpace(in.BatchID)
	in.SourceSystem = strings.TrimSpace(in.SourceSystem)
	in.SourceRevision = strings.TrimSpace(in.SourceRevision)
	in.Actor = strings.TrimSpace(in.Actor)
	if len(in.Items) == 0 {
		return in
	}
	items := make([]ProjectionItemRequest, len(in.Items))
	copy(items, in.Items)
	for i := range items {
		items[i].ItemKey = strings.TrimSpace(items[i].ItemKey)
		items[i].EntityType = strings.TrimSpace(items[i].EntityType)
		items[i].SourceID = strings.TrimSpace(items[i].SourceID)
		items[i].ModelRef = strings.TrimSpace(items[i].ModelRef)
	}
	in.Items = items
	return in
}

// ApplyProjectionBatch validates one projection batch and applies each item.
//
// Item-level validation failures are returned as per-item rejected outcomes so
// one bad entity does not discard a connector's whole batch; every non-dry-run
// item outcome — including those rejected before the store — is persisted in
// the batch ledger. Request-shape failures (missing required fields, widths
// above the schema bounds, too many items, duplicate item keys, canonical keys
// wider than the indexed text column) fail the batch with an errs.ErrInvalid
// error. A repository error fails the batch; replaying the same batch resumes
// the missing item keys from the recorded manifest instead of returning a
// successful partial result, and only a complete batch takes the immutable
// replay fast path.
func (u *Usecase) ApplyProjectionBatch(ctx context.Context, in ProjectionBatchRequest) (*ProjectionBatchResult, error) {
	return u.applyProjectionBatch(ctx, in, nil)
}

// ApplyProjectionBatchAuthorized applies a projection batch for one caller
// subject. Enforce mode checks global projection_write and rejects an item with
// reason acl_denied when its model denies projection_write; shadow mode logs
// would-deny without changing outcomes; off mode keeps the legacy path.
func (u *Usecase) ApplyProjectionBatchAuthorized(ctx context.Context, subject ACLSubject, in ProjectionBatchRequest) (*ProjectionBatchResult, error) {
	if u.ACLMode() == ACLModeOff {
		return u.ApplyProjectionBatch(ctx, in)
	}
	return u.applyProjectionBatch(ctx, in, &subject)
}

func (u *Usecase) applyProjectionBatch(ctx context.Context, in ProjectionBatchRequest, subject *ACLSubject) (*ProjectionBatchResult, error) {
	defer u.InvalidateImpactCache()
	if u.projection == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	mode := u.ACLMode()
	enforce := mode == ACLModeEnforce
	var policies []ACLPolicy
	var aclSubject *ACLSubject
	if subject != nil && mode != ACLModeOff {
		if repo, ok := u.repo.(ACLPolicyRepo); ok {
			loaded, err := u.aclPoliciesForDecision(ctx, repo)
			if err != nil {
				if enforce {
					return nil, err
				}
				u.log.Warn("cmdb: projection shadow acl unavailable", "err", err)
			} else {
				policies = loaded
				aclSubject = subject
				global := EvaluateACL(ACLModeEnforce, *subject, ACLResource{Type: ACLResourceGlobal}, ACLActionProjectionWrite, policies)
				u.recordACLDecision(&global, ACLActionProjectionWrite)
				if !global.Allowed {
					if enforce {
						return nil, errs.ErrForbidden
					}
					u.log.Warn("cmdb: projection acl shadow would deny",
						"action", ACLActionProjectionWrite, "resource_type", ACLResourceGlobal, "reason", global.Reason)
				}
			}
		} else if enforce {
			return nil, errs.ErrNotWiredYet
		}
	}

	in = normalizeProjectionBatchRequest(in)
	if err := validateProjectionBatchEnvelope(in); err != nil {
		return nil, err
	}

	var (
		existing      *ProjectionBatchState
		recordedItems []ProjectionItemResult
	)

	// A recorded batch is immutable once complete: replaying it returns the
	// ledger outcomes in their recorded order. A different source or revision
	// is a conflict rather than a silent merge into another connector's batch.
	// Checking a complete recorded batch before validating items keeps replay
	// idempotent even if the caller resubmits only the batch identity.
	if !in.DryRun {
		loaded, err := u.projection.LoadProjectionBatch(ctx, in.BatchID)
		if err != nil {
			return nil, fmt.Errorf("cmdb projection: load batch %q: %w", in.BatchID, err)
		}
		if loaded != nil {
			if loaded.SourceSystem != in.SourceSystem || loaded.SourceRevision != in.SourceRevision {
				return nil, fmt.Errorf("%w: batch %q belongs to source %q revision %q",
					ErrProjectionBatchConflict, in.BatchID, loaded.SourceSystem, loaded.SourceRevision)
			}
			existing = loaded
			recordedItems, err = u.projection.LoadProjectionItems(ctx, in.BatchID)
			if err != nil {
				return nil, fmt.Errorf("cmdb projection: load items for batch %q: %w", in.BatchID, err)
			}
			if len(existing.ItemRefs) > 0 {
				ordered, missing, err := orderProjectionLedgerItems(existing.ItemRefs, recordedItems)
				if err != nil {
					return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
				}
				if len(missing) == 0 {
					// Complete manifest batch: fast path only. When the caller
					// resends items, verify they are the recorded batch rather than
					// silently returning another payload's results.
					if len(in.Items) > 0 {
						seeds, err := validateProjectionBatchItems(in)
						if err != nil {
							return nil, err
						}
						if err := compareProjectionItemRefs(existing.ItemRefs, seeds); err != nil {
							return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
						}
					}
					return projectionBatchResult(existing.BatchID, existing.SourceSystem, existing.SourceRevision, false, ordered), nil
				}
			} else if len(recordedItems) >= existing.RequestedCount {
				// Manifest-less legacy headers (and hand-built test fixtures): a
				// complete ledger still replays immutably. New batches always
				// carry the ordered ItemRefs manifest.
				return projectionBatchResult(existing.BatchID, existing.SourceSystem, existing.SourceRevision, false, recordedItems), nil
			}
		}
	}

	seeds, err := validateProjectionBatchItems(in)
	if err != nil {
		return nil, err
	}
	requestRefs := projectionItemRefs(seeds)

	var pendingSeeds []projectionItemSeed
	recordedByKey := make(map[string]ProjectionItemResult, len(recordedItems))
	if existing != nil {
		if len(existing.ItemRefs) > 0 {
			// Incomplete manifest batch: the resubmitted request must be the
			// original batch, and only the missing item keys are prepared/applied.
			if len(seeds) == 0 {
				return nil, fmt.Errorf("%w: batch %q is incomplete (%d of %d items recorded); resubmit the original items to resume",
					ErrProjectionBatchConflict, in.BatchID, len(recordedItems), len(existing.ItemRefs))
			}
			if err := compareProjectionItemRefs(existing.ItemRefs, seeds); err != nil {
				return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
			}
			ordered, missing, err := orderProjectionLedgerItems(existing.ItemRefs, recordedItems)
			if err != nil {
				return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
			}
			if len(missing) == 0 {
				return projectionBatchResult(existing.BatchID, existing.SourceSystem, existing.SourceRevision, false, ordered), nil
			}
			for _, item := range recordedItems {
				recordedByKey[item.ItemKey] = item
			}
			missingKeys := make(map[string]bool, len(missing))
			for _, ref := range missing {
				missingKeys[ref.ItemKey] = true
			}
			for _, seed := range seeds {
				if missingKeys[seed.itemKey] {
					pendingSeeds = append(pendingSeeds, seed)
				}
			}
		} else {
			// Manifest-less legacy fallback: validate the recorded prefix and
			// count, then resume the remaining items.
			if len(seeds) == 0 {
				return nil, fmt.Errorf("%w: batch %q is incomplete (%d of %d items recorded); resubmit the original items to resume",
					ErrProjectionBatchConflict, in.BatchID, len(recordedItems), existing.RequestedCount)
			}
			if len(seeds) != existing.RequestedCount {
				return nil, fmt.Errorf("%w: batch %q requested %d items, request carries %d; resubmit the original batch to resume",
					ErrProjectionBatchConflict, in.BatchID, existing.RequestedCount, len(seeds))
			}
			if len(recordedItems) > existing.RequestedCount {
				return nil, fmt.Errorf("%w: batch %q has %d ledger items, more than the %d requested",
					ErrProjectionBatchConflict, in.BatchID, len(recordedItems), existing.RequestedCount)
			}
			for i := range recordedItems {
				rec := recordedItems[i]
				seed := seeds[i]
				if seed.itemKey != rec.ItemKey ||
					seed.item.EntityType != rec.EntityType ||
					seed.item.SourceID != rec.SourceID {
					return nil, fmt.Errorf("%w: batch %q replay item %d (%q) does not match the recorded ledger",
						ErrProjectionBatchConflict, in.BatchID, i, seed.itemKey)
				}
				recordedByKey[rec.ItemKey] = rec
			}
			pendingSeeds = seeds[len(recordedItems):]
		}
	} else {
		pendingSeeds = seeds
	}

	preparedPending, err := u.prepareProjectionItems(ctx, in, pendingSeeds, aclSubject, policies, enforce)
	if err != nil {
		return nil, fmt.Errorf("cmdb projection: prepare batch %q: %w", in.BatchID, err)
	}

	// Every non-dry-run batch gets a header, including all-rejected and empty
	// batches: a later replay must return the original outcomes even if model
	// configuration changes afterwards. The header captures the ordered item
	// manifest so a partial batch can resume its exact missing keys.
	if !in.DryRun && existing == nil {
		if err := validateProjectionManifestSize(requestRefs); err != nil {
			return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
		}
		state := ProjectionBatchState{
			BatchID:        in.BatchID,
			SourceSystem:   in.SourceSystem,
			SourceRevision: in.SourceRevision,
			Actor:          in.Actor,
			RequestedCount: len(seeds),
			ItemRefs:       requestRefs,
		}
		if err := u.projection.CreateProjectionBatch(ctx, state); err != nil {
			return nil, fmt.Errorf("cmdb projection: create batch %q: %w", in.BatchID, err)
		}
		created, err := u.projection.LoadProjectionBatch(ctx, in.BatchID)
		if err != nil {
			return nil, fmt.Errorf("cmdb projection: reload batch %q: %w", in.BatchID, err)
		}
		if created == nil {
			return nil, fmt.Errorf("cmdb projection: batch %q missing after create", in.BatchID)
		}
		if created.SourceSystem != in.SourceSystem || created.SourceRevision != in.SourceRevision {
			return nil, fmt.Errorf("%w: batch %q belongs to source %q revision %q",
				ErrProjectionBatchConflict, in.BatchID, created.SourceSystem, created.SourceRevision)
		}
		if created.RequestedCount != len(seeds) {
			return nil, fmt.Errorf("%w: batch %q requested %d items, request carries %d",
				ErrProjectionBatchConflict, in.BatchID, created.RequestedCount, len(seeds))
		}
		if len(created.ItemRefs) > 0 {
			if err := compareProjectionItemRefs(created.ItemRefs, seeds); err != nil {
				return nil, fmt.Errorf("cmdb projection: batch %q: %w", in.BatchID, err)
			}
		}
	}

	preparedByKey := make(map[string]preparedProjectionItem, len(preparedPending))
	for i, p := range preparedPending {
		preparedByKey[pendingSeeds[i].itemKey] = p
	}

	items := make([]ProjectionItemResult, 0, len(seeds))
	for _, seed := range seeds {
		if recorded, ok := recordedByKey[seed.itemKey]; ok {
			items = append(items, recorded)
			continue
		}
		p, ok := preparedByKey[seed.itemKey]
		if !ok {
			return nil, fmt.Errorf("cmdb projection: batch %q item %q was neither recorded nor prepared", in.BatchID, seed.itemKey)
		}

		var result *ProjectionItemResult
		if p.rejected != nil {
			if in.DryRun {
				result = p.rejected
			} else {
				outcome := ProjectedItemOutcome{
					BatchID:          in.BatchID,
					ItemKey:          seed.itemKey,
					SourceSystem:     in.SourceSystem,
					SourceEntityType: seed.item.EntityType,
					SourceID:         seed.item.SourceID,
					ObservedAt:       in.ObservedAt,
					Status:           ProjectionStatusRejected,
					Reason:           p.rejected.Reason,
					Changes:          []Change{},
				}
				result, err = u.projection.RecordProjectedItem(ctx, outcome)
				if err != nil {
					return nil, fmt.Errorf("cmdb projection: record item %q of batch %q: %w", seed.itemKey, in.BatchID, err)
				}
			}
		} else {
			if p.write == nil {
				return nil, fmt.Errorf("cmdb projection: batch %q item %q has no prepared write", in.BatchID, seed.itemKey)
			}
			result, err = u.projection.ApplyProjectedItem(ctx, *p.write)
			if err != nil {
				return nil, fmt.Errorf("cmdb projection: apply item %q of batch %q: %w", seed.itemKey, in.BatchID, err)
			}
		}
		if result == nil {
			return nil, fmt.Errorf("cmdb projection: item %q of batch %q returned no result", seed.itemKey, in.BatchID)
		}
		items = append(items, *result)
	}

	return projectionBatchResult(in.BatchID, in.SourceSystem, in.SourceRevision, in.DryRun, items), nil
}

// projectionItemRefs builds the ordered manifest persisted in the batch header.
func projectionItemRefs(seeds []projectionItemSeed) []ProjectionBatchItemRef {
	refs := make([]ProjectionBatchItemRef, len(seeds))
	for i, seed := range seeds {
		refs[i] = ProjectionBatchItemRef{
			ItemKey:    seed.itemKey,
			EntityType: seed.item.EntityType,
			SourceID:   seed.item.SourceID,
		}
	}
	return refs
}

// validateProjectionManifestSize enforces the serialized manifest bound at the
// trust boundary before the batch header is inserted.
func validateProjectionManifestSize(refs []ProjectionBatchItemRef) error {
	raw, err := json.Marshal(refs)
	if err != nil {
		return fmt.Errorf("marshal item manifest: %w", err)
	}
	if len(raw) > MaxProjectionManifestBytes {
		return fmt.Errorf("%w: item manifest is %d bytes, exceeding %d",
			errs.ErrInvalid, len(raw), MaxProjectionManifestBytes)
	}
	return nil
}

// compareProjectionItemRefs verifies that a resubmitted request is the exact
// batch recorded in the header manifest (same count, order and entity identity).
func compareProjectionItemRefs(refs []ProjectionBatchItemRef, seeds []projectionItemSeed) error {
	if len(refs) != len(seeds) {
		return fmt.Errorf("%w: manifest has %d items, request carries %d",
			ErrProjectionBatchConflict, len(refs), len(seeds))
	}
	for i, ref := range refs {
		seed := seeds[i]
		if ref.ItemKey != seed.itemKey ||
			ref.EntityType != seed.item.EntityType ||
			ref.SourceID != seed.item.SourceID {
			return fmt.Errorf("%w: manifest item %d is %q (%s/%s), request carries %q (%s/%s)",
				ErrProjectionBatchConflict, i, ref.ItemKey, ref.EntityType, ref.SourceID,
				seed.itemKey, seed.item.EntityType, seed.item.SourceID)
		}
	}
	return nil
}

// orderProjectionLedgerItems reconstructs the original ordered outcomes from
// a batch manifest and the ledger rows. It reports every manifest item whose
// outcome is still missing so the use case can resume exactly those keys.
func orderProjectionLedgerItems(refs []ProjectionBatchItemRef, recorded []ProjectionItemResult) ([]ProjectionItemResult, []ProjectionBatchItemRef, error) {
	byKey := make(map[string]ProjectionItemResult, len(recorded))
	for _, item := range recorded {
		if _, duplicate := byKey[item.ItemKey]; duplicate {
			return nil, nil, fmt.Errorf("%w: ledger contains duplicate item key %q",
				ErrProjectionBatchConflict, item.ItemKey)
		}
		byKey[item.ItemKey] = item
	}

	manifestKeys := make(map[string]struct{}, len(refs))
	ordered := make([]ProjectionItemResult, 0, len(refs))
	missing := make([]ProjectionBatchItemRef, 0)
	for _, ref := range refs {
		if _, duplicate := manifestKeys[ref.ItemKey]; duplicate {
			return nil, nil, fmt.Errorf("%w: batch manifest contains duplicate item key %q",
				ErrProjectionBatchConflict, ref.ItemKey)
		}
		manifestKeys[ref.ItemKey] = struct{}{}
		item, ok := byKey[ref.ItemKey]
		if !ok {
			missing = append(missing, ref)
			continue
		}
		if item.EntityType != ref.EntityType || item.SourceID != ref.SourceID {
			return nil, nil, fmt.Errorf("%w: ledger item %q (%s/%s) does not match manifest (%s/%s)",
				ErrProjectionBatchConflict, ref.ItemKey, item.EntityType, item.SourceID,
				ref.EntityType, ref.SourceID)
		}
		ordered = append(ordered, item)
	}
	for key := range byKey {
		if _, known := manifestKeys[key]; !known {
			return nil, nil, fmt.Errorf("%w: ledger contains item key %q not in the batch manifest",
				ErrProjectionBatchConflict, key)
		}
	}
	return ordered, missing, nil
}

// projectionBatchResult wraps replayed ledger items with their batch header and
// aggregated counts.
func projectionBatchResult(batchID, sourceSystem, sourceRevision string, dryRun bool, items []ProjectionItemResult) *ProjectionBatchResult {
	if items == nil {
		items = []ProjectionItemResult{}
	}
	counts := ProjectionCounts{Total: len(items)}
	for _, item := range items {
		countProjectionStatus(&counts, item.Status)
	}
	return &ProjectionBatchResult{
		BatchID:        batchID,
		SourceSystem:   sourceSystem,
		SourceRevision: sourceRevision,
		DryRun:         dryRun,
		Items:          items,
		Counts:         counts,
	}
}

func countProjectionStatus(counts *ProjectionCounts, status string) {
	switch ProjectionItemStatus(status) {
	case ProjectionStatusApplied:
		counts.Applied++
	case ProjectionStatusUnchanged:
		counts.Unchanged++
	case ProjectionStatusConflict:
		counts.Conflict++
	case ProjectionStatusRejected:
		counts.Rejected++
	}
}

// projectionItemSeed is one structurally valid item with its derived ledger key
// and canonical key.
type projectionItemSeed struct {
	item         ProjectionItemRequest
	itemKey      string
	modelRef     string
	canonicalKey string
}

// validateProjectionBatchEnvelope checks the batch fields needed to look up a
// recorded batch, build canonical keys and fit the ledger schema.
func validateProjectionBatchEnvelope(in ProjectionBatchRequest) error {
	if strings.TrimSpace(in.BatchID) == "" {
		return fmt.Errorf("%w: batch_id is required", errs.ErrInvalid)
	}
	if len(in.BatchID) > projectionBatchIDMaxLen {
		return fmt.Errorf("%w: batch_id is %d bytes, exceeding %d",
			errs.ErrInvalid, len(in.BatchID), projectionBatchIDMaxLen)
	}
	if strings.TrimSpace(in.SourceSystem) == "" {
		return fmt.Errorf("%w: source_system is required", errs.ErrInvalid)
	}
	if len(in.SourceSystem) > projectionSourceSystemMaxLen {
		return fmt.Errorf("%w: source_system is %d bytes, exceeding %d",
			errs.ErrInvalid, len(in.SourceSystem), projectionSourceSystemMaxLen)
	}
	if len(in.SourceRevision) > projectionSourceRevisionMaxLen {
		return fmt.Errorf("%w: source_revision is %d bytes, exceeding %d",
			errs.ErrInvalid, len(in.SourceRevision), projectionSourceRevisionMaxLen)
	}
	if len(in.Actor) > projectionActorMaxLen {
		return fmt.Errorf("%w: actor is %d bytes, exceeding %d",
			errs.ErrInvalid, len(in.Actor), projectionActorMaxLen)
	}
	if len(in.Items) > MaxProjectionBatchItems {
		return fmt.Errorf("%w: batch has %d items, more than the %d permitted",
			errs.ErrInvalid, len(in.Items), MaxProjectionBatchItems)
	}
	return nil
}

// validateProjectionBatchItems checks the item shape that must hold before any
// model resolution. Per-item ownership and attribute validation happens later
// so it can produce rejected items instead of a batch error.
func validateProjectionBatchItems(in ProjectionBatchRequest) ([]projectionItemSeed, error) {
	if in.ObservedAt.IsZero() {
		return nil, fmt.Errorf("%w: observed_at is required", errs.ErrInvalid)
	}

	seeds := make([]projectionItemSeed, 0, len(in.Items))
	seenKeys := make(map[string]struct{}, len(in.Items))
	for i, item := range in.Items {
		if strings.TrimSpace(item.EntityType) == "" {
			return nil, fmt.Errorf("%w: items[%d].entity_type is required", errs.ErrInvalid, i)
		}
		if len(item.EntityType) > projectionEntityTypeMaxLen {
			return nil, fmt.Errorf("%w: items[%d].entity_type is %d bytes, exceeding %d",
				errs.ErrInvalid, i, len(item.EntityType), projectionEntityTypeMaxLen)
		}
		if strings.TrimSpace(item.SourceID) == "" {
			return nil, fmt.Errorf("%w: items[%d].source_id is required", errs.ErrInvalid, i)
		}
		if len(item.SourceID) > projectionSourceIDMaxLen {
			return nil, fmt.Errorf("%w: items[%d].source_id is %d bytes, exceeding %d",
				errs.ErrInvalid, i, len(item.SourceID), projectionSourceIDMaxLen)
		}
		modelRef := strings.TrimSpace(item.ModelRef)
		if modelRef == "" {
			return nil, fmt.Errorf("%w: items[%d].model is required", errs.ErrInvalid, i)
		}
		itemKey := strings.TrimSpace(item.ItemKey)
		if itemKey == "" {
			itemKey = item.EntityType + ":" + item.SourceID
		}
		if len(itemKey) > projectionItemKeyMaxLen {
			return nil, fmt.Errorf("%w: items[%d].item_key is %d bytes, exceeding %d",
				errs.ErrInvalid, i, len(itemKey), projectionItemKeyMaxLen)
		}
		if _, duplicate := seenKeys[itemKey]; duplicate {
			return nil, fmt.Errorf("%w: duplicate item_key %q", errs.ErrInvalid, itemKey)
		}
		seenKeys[itemKey] = struct{}{}

		canonicalKey := projectionCanonicalKey(in.SourceSystem, item.EntityType, item.SourceID)
		if len(canonicalKey) > value.MaxIndexedTextLen {
			return nil, fmt.Errorf("%w: items[%d] canonical_key is %d bytes, exceeding %d",
				errs.ErrInvalid, i, len(canonicalKey), value.MaxIndexedTextLen)
		}
		seeds = append(seeds, projectionItemSeed{
			item: item, itemKey: itemKey, modelRef: modelRef, canonicalKey: canonicalKey,
		})
	}
	return seeds, nil
}

// preparedProjectionItem is either a write ready for the store or a rejected
// outcome with its reason.
type preparedProjectionItem struct {
	write    *ProjectedItemWrite
	rejected *ProjectionItemResult
}

type projectionModelResolution struct {
	set    *AttributeSet
	reason string
}

// prepareProjectionItems resolves each item's model once per ModelRef and
// validates its attribute ownership, sensitivity and values. Ordinary
// resolution failures become rejected outcomes, but a canceled or expired
// request context is a batch-level error: a timed-out batch must not be
// reported to the connector as permanently rejected entities.
func (u *Usecase) prepareProjectionItems(ctx context.Context, in ProjectionBatchRequest, seeds []projectionItemSeed, subject *ACLSubject, policies []ACLPolicy, enforce bool) ([]preparedProjectionItem, error) {
	cache := make(map[string]projectionModelResolution, 4)
	out := make([]preparedProjectionItem, 0, len(seeds))

	for _, seed := range seeds {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resolution, cached := cache[seed.modelRef]
		if !cached {
			set, err := u.types.ResolveForCI(ctx, seed.modelRef)
			switch {
			case err != nil:
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, ctxErr
				}
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil, err
				}
				if u.log != nil {
					u.log.Warn("cmdb ci: projection model resolution failed",
						slog.String("model", seed.modelRef), slog.Any("err", err))
				}
				resolution = projectionModelResolution{reason: ProjectionReasonModelResolveFailed}
			case set == nil:
				resolution = projectionModelResolution{reason: ProjectionReasonModelNotFound}
			default:
				resolution = projectionModelResolution{set: set}
			}
			cache[seed.modelRef] = resolution
		}

		if resolution.set == nil {
			out = append(out, rejectedProjectionItem(seed, resolution.reason))
			continue
		}
		if subject != nil {
			decision := EvaluateACL(ACLModeEnforce, *subject,
				ACLResource{Type: ACLResourceModel, ID: resolution.set.Type.ID},
				ACLActionProjectionWrite, policies)
			u.recordACLDecision(&decision, ACLActionProjectionWrite)
			if !decision.Allowed {
				if enforce {
					out = append(out, rejectedProjectionItem(seed, ProjectionReasonACLDenied))
					continue
				}
				u.log.Warn("cmdb: projection acl shadow would deny",
					"action", ACLActionProjectionWrite, "resource_type", ACLResourceModel,
					"resource_id", resolution.set.Type.ID, "reason", decision.Reason)
			}
		}
		write, reason := buildProjectedItemWrite(in, seed, resolution.set)
		if reason != "" {
			out = append(out, rejectedProjectionItem(seed, reason))
			continue
		}
		out = append(out, preparedProjectionItem{write: &write})
	}
	return out, nil
}

func rejectedProjectionItem(seed projectionItemSeed, reason string) preparedProjectionItem {
	return preparedProjectionItem{
		rejected: &ProjectionItemResult{
			ItemKey:    seed.itemKey,
			EntityType: seed.item.EntityType,
			SourceID:   seed.item.SourceID,
			Status:     string(ProjectionStatusRejected),
			Reason:     reason,
			Changes:    []Change{},
		},
	}
}

func validProjectionReferences(refs map[string]string) bool {
	if len(refs) > 8 {
		return false
	}
	for key, value := range refs {
		if strings.TrimSpace(key) == "" || len(key) > 32 || len(value) > 256 {
			return false
		}
	}
	return true
}

// buildProjectedItemWrite applies the projection write whitelist: the unique
// attribute must be source-owned or system-managed, every supplied value must
// resolve to a source_owned, non-sensitive attribute, the unique attribute may
// not be supplied, and the canonical key is written as the unique value.
func buildProjectedItemWrite(in ProjectionBatchRequest, seed projectionItemSeed, set *AttributeSet) (ProjectedItemWrite, string) {
	uniqueSpec, ok := set.Specs[set.UniqueAttrID]
	if !ok && set.UniqueAttr.ID != 0 && set.UniqueAttr.ID == set.UniqueAttrID {
		uniqueSpec, ok = set.UniqueAttr, true
	}
	if !ok || set.UniqueAttrID == 0 {
		return ProjectedItemWrite{}, ProjectionReasonUniqueAttributeNotAllowed
	}
	switch normalizedOwnership(uniqueSpec.Ownership) {
	case citypemodel.OwnershipSourceOwned, citypemodel.OwnershipSystem:
	default:
		return ProjectedItemWrite{}, ProjectionReasonUniqueAttributeNotAllowed
	}
	if projectionSensitiveAttribute(uniqueSpec) {
		return ProjectedItemWrite{}, ProjectionReasonSensitiveAttribute
	}

	keys := make([]string, 0, len(seed.item.Values))
	for key := range seed.item.Values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	values := make(map[model.ID]any, len(seed.item.Values)+1)
	seenAttr := make(map[model.ID]struct{}, len(seed.item.Values))
	for _, key := range keys {
		attrID, ok := set.ResolveAttrID(key)
		if !ok {
			return ProjectedItemWrite{}, ProjectionReasonUnknownAttribute
		}
		if attrID == set.UniqueAttrID {
			return ProjectedItemWrite{}, ProjectionReasonUniqueAttributeSupplied
		}
		spec, ok := set.Specs[attrID]
		if !ok {
			return ProjectedItemWrite{}, ProjectionReasonUnknownAttribute
		}
		if _, duplicate := seenAttr[attrID]; duplicate {
			return ProjectedItemWrite{}, ProjectionReasonDuplicateAttribute
		}
		seenAttr[attrID] = struct{}{}
		if normalizedOwnership(spec.Ownership) != citypemodel.OwnershipSourceOwned {
			return ProjectedItemWrite{}, ProjectionReasonAttributeNotAllowed
		}
		if projectionSensitiveAttribute(spec) {
			return ProjectedItemWrite{}, ProjectionReasonSensitiveAttribute
		}
		values[attrID] = seed.item.Values[key]
	}
	if !validProjectionReferences(seed.item.References) {
		return ProjectedItemWrite{}, ProjectionReasonInvalidValue
	}
	// The canonical key is reserved for the unique attribute; callers cannot
	// supply it.
	values[set.UniqueAttrID] = seed.canonicalKey

	// Compatibility: models migrated to a UUIDv5 unique key may retain a
	// non-unique external_id attribute. Keep the historical canonical key there
	// so existing external_id consumers and already-projected CIs keep working.
	// An explicit field mapping to external_id takes precedence.
	if externalIDAttrID, ok := set.ByName["external_id"]; ok && externalIDAttrID != set.UniqueAttrID {
		if spec, exists := set.Specs[externalIDAttrID]; exists {
			ownership := normalizedOwnership(spec.Ownership)
			if _, supplied := values[externalIDAttrID]; !supplied &&
				(ownership == citypemodel.OwnershipSourceOwned || ownership == citypemodel.OwnershipSystem) &&
				!projectionSensitiveAttribute(spec) {
				values[externalIDAttrID] = projectionLegacyCanonicalKey(in.SourceSystem, seed.item.EntityType, seed.item.SourceID)
			}
		}
	}

	// Validate every supplied value through the same pure planner the store's
	// write path runs, so malformed types, out-of-range values, disallowed
	// choices and oversized indexed text become deterministic per-item
	// rejections instead of store errors. Required-presence for create depends
	// on the identity mapping and is enforced atomically in the store.
	if reason := ProjectionValueRejectionReason(set.Specs, set.Type.ID, values, false); reason != "" {
		return ProjectedItemWrite{}, reason
	}
	if err := ValidateEntitySemantics(set, values, SemanticWriteProjection); err != nil {
		return ProjectedItemWrite{}, ProjectionReasonInvalidValue
	}

	return ProjectedItemWrite{
		BatchID:          in.BatchID,
		ItemKey:          seed.itemKey,
		SourceSystem:     in.SourceSystem,
		SourceEntityType: seed.item.EntityType,
		SourceID:         seed.item.SourceID,
		TypeName:         set.Type.Name,
		TypeID:           set.Type.ID,
		UniqueAttrID:     set.UniqueAttrID,
		CanonicalKey:     seed.canonicalKey,
		Specs:            set.Specs,
		Values:           values,
		References:       seed.item.References,
		ObservedAt:       in.ObservedAt,
		Audit: AuditInfo{
			ActorEmail: in.Actor,
			Origin:     "projection",
			Reason:     fmt.Sprintf("batch %s source %s", in.BatchID, in.SourceSystem),
		},
		DryRun:        in.DryRun,
		AllowRecreate: in.AllowRecreate,
	}, ""
}

// ProjectionValueRejectionReason classifies deterministic invalid input in a
// projected item's values as a stable per-item rejection reason. An empty
// string means the values are valid.
//
// The value planner is the same pure planner the real write executes, so the
// preview and the apply cannot disagree. `create` controls the create-only
// required-presence rule; the use case passes false (create-vs-update depends
// on the identity mapping), and the store re-checks inside the transaction with
// the real flag so the decision is atomic. Both real and dry-run creates call
// this same validation before emitting any outcome.
func ProjectionValueRejectionReason(specs map[model.ID]AttributeSpec, typeID model.ID, values map[model.ID]any, create bool) string {
	if create {
		if err := ValidateRequiredPresence(specs, values); err != nil {
			return ProjectionReasonRequiredAttributeMissing
		}
	}
	if err := ValidateSuppliedValues(specs, values); err != nil {
		return ProjectionReasonRequiredAttributeEmpty
	}
	if _, _, err := PlanValueUpsert(0, typeID, specs, nil, values); err != nil {
		return ProjectionReasonInvalidValue
	}
	return ""
}

// SetCreateUUID fills the additional mandatory system UUID on legacy models
// whose unique key is a separate system code. Only use after the locked
// identity lookup has selected create/recreate. Existing UUIDs are immutable.
func (in ProjectedItemWrite) SetCreateUUID(values map[model.ID]any) {
	key := in.Specs[in.UniqueAttrID]
	switch key.Name {
	case "cluster_code", "platform_code", "workload_uid", "cache_code", "mq_code":
	default:
		return
	}
	if key.Ownership != citypemodel.OwnershipSystem || in.CanonicalKey == "" {
		return
	}
	for id, spec := range in.Specs {
		if spec.Name == "uuid" && spec.Ownership == citypemodel.OwnershipSystem &&
			spec.IsRequired && spec.IsUnique && spec.IsIndex && !spec.IsList &&
			spec.ValueType == value.TypeText && !projectionSensitiveAttribute(spec) {
			values[id] = in.CanonicalKey
			return
		}
	}
}

func projectionSensitiveAttribute(spec AttributeSpec) bool {
	return spec.IsPassword || spec.IsLink || spec.IsFile || spec.IsComputed || spec.HasComputeScript
}

// normalizedOwnership treats a legacy binding's empty ownership as curated, the
// same normalization every read path applies (RFC-012 / Task 1).
func normalizedOwnership(ownership string) string {
	if ownership == "" {
		return citypemodel.OwnershipCurated
	}
	return ownership
}

// rejectNonCuratedDefault refuses materializing a configured default for an
// attribute whose ownership policy is not curated. Defaults are applied after
// NormalizeValues's ownership guard, so checking here closes the path for both
// literal defaults and computed tokens such as $created_at/$updated_at.
func rejectNonCuratedDefault(spec AttributeSpec) error {
	ownership := normalizedOwnership(spec.Ownership)
	if ownership == citypemodel.OwnershipCurated {
		return nil
	}
	return fmt.Errorf("%w: attribute %q has ownership %q; defaults are not writable on this path",
		ErrSourceOwnedAttribute, spec.Name, ownership)
}

// rejectNonCuratedWrites is the normal-write ownership guard. Only curated
// (including legacy empty) attributes may be written by create, update, import
// and the other ordinary write paths; source-owned, observed and system fields
// belong to the projection API. Projection writes call ApplyProjectedItem
// directly and never pass through this helper.
func rejectNonCuratedWrites(set *AttributeSet, values map[model.ID]any) error {
	if set == nil {
		return nil
	}
	for _, attrID := range sortedAttrIDs(values) {
		spec, ok := set.Specs[attrID]
		if !ok {
			// Unknown attributes are rejected or dropped by normalization.
			continue
		}
		ownership := normalizedOwnership(spec.Ownership)
		if ownership == citypemodel.OwnershipCurated {
			continue
		}
		return fmt.Errorf("%w: attribute %q has ownership %q; only curated attributes are writable on this path",
			ErrSourceOwnedAttribute, spec.Name, ownership)
	}
	return nil
}
