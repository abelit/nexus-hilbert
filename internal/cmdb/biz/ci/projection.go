package ci

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// MaxProjectionBatchItems is the largest number of items one projection batch
// may carry. It matches the discovery batch ceiling (RFC-012).
const MaxProjectionBatchItems = 1000

// Errors surfaced by the projection use case and the ownership guard.
var (
	// ErrSourceOwnedAttribute is returned when a non-projection write targets
	// an attribute whose ownership policy is not curated. The message names the
	// attribute and its policy.
	ErrSourceOwnedAttribute = fmt.Errorf("%w: attribute ownership forbids this write", errs.ErrForbidden)

	// ErrProjectionBatchConflict is returned when a batch_id is replayed with a
	// different source system or source revision than the recorded header.
	ErrProjectionBatchConflict = fmt.Errorf("%w: projection batch already exists with a different source or revision", errs.ErrConflict)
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

// projectionCanonicalKey builds the immutable identity key a projected CI
// carries as its unique value. The format is exact: there is no escaping,
// truncation or hashing, so callers enforce its width limit before writing.
func projectionCanonicalKey(sourceSystem, entityType, sourceID string) string {
	return sourceSystem + ":" + entityType + ":" + sourceID
}

// ApplyProjectionBatch validates one projection batch and applies each item.
//
// Item-level validation failures are returned as per-item rejected outcomes so
// one bad entity does not discard a connector's whole batch. Request-shape
// failures (missing required fields, too many items, duplicate item keys,
// canonical keys wider than the indexed text column) fail the batch with an
// errs.ErrInvalid error. A repository error fails the batch; replaying the same
// batch resumes from the ledger idempotently.
func (u *Usecase) ApplyProjectionBatch(ctx context.Context, in ProjectionBatchRequest) (*ProjectionBatchResult, error) {
	if u.projection == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}

	if err := validateProjectionBatchEnvelope(in); err != nil {
		return nil, err
	}

	// A recorded batch is immutable: replaying it returns the ledger outcomes
	// as they were recorded. A different source or revision is a conflict
	// rather than a silent merge into another connector's batch. Checking a
	// recorded batch before validating items keeps replay idempotent even if
	// the caller resubmits only the batch identity.
	if !in.DryRun {
		existing, err := u.projection.LoadProjectionBatch(ctx, in.BatchID)
		if err != nil {
			return nil, fmt.Errorf("cmdb projection: load batch %q: %w", in.BatchID, err)
		}
		if existing != nil {
			if existing.SourceSystem != in.SourceSystem || existing.SourceRevision != in.SourceRevision {
				return nil, fmt.Errorf("%w: batch %q belongs to source %q revision %q",
					ErrProjectionBatchConflict, in.BatchID, existing.SourceSystem, existing.SourceRevision)
			}
			items, err := u.projection.LoadProjectionItems(ctx, in.BatchID)
			if err != nil {
				return nil, fmt.Errorf("cmdb projection: load items for batch %q: %w", in.BatchID, err)
			}
			return projectionBatchResult(existing.BatchID, existing.SourceSystem, existing.SourceRevision, false, items), nil
		}
	}

	seeds, err := validateProjectionBatchItems(in)
	if err != nil {
		return nil, err
	}
	prepared, err := u.prepareProjectionItems(ctx, in, seeds)
	if err != nil {
		return nil, fmt.Errorf("cmdb projection: prepare batch %q: %w", in.BatchID, err)
	}
	validWrites := 0
	for _, p := range prepared {
		if p.write != nil {
			validWrites++
		}
	}

	// A real batch writes its header before applying items, and reloads it so a
	// concurrent writer using the same batch_id with different provenance is
	// caught as a conflict instead of having items appended under its header.
	// A batch with no applicable item is not recorded: there is nothing to
	// resume and replay re-evaluates the same rejections.
	if !in.DryRun && validWrites > 0 {
		state := ProjectionBatchState{
			BatchID:        in.BatchID,
			SourceSystem:   in.SourceSystem,
			SourceRevision: in.SourceRevision,
			Actor:          in.Actor,
			RequestedCount: len(in.Items),
		}
		if err := u.projection.CreateProjectionBatch(ctx, state); err != nil {
			return nil, fmt.Errorf("cmdb projection: create batch %q: %w", in.BatchID, err)
		}
		created, err := u.projection.LoadProjectionBatch(ctx, in.BatchID)
		if err != nil {
			return nil, fmt.Errorf("cmdb projection: reload batch %q: %w", in.BatchID, err)
		}
		if created != nil && (created.SourceSystem != in.SourceSystem || created.SourceRevision != in.SourceRevision) {
			return nil, fmt.Errorf("%w: batch %q belongs to source %q revision %q",
				ErrProjectionBatchConflict, in.BatchID, created.SourceSystem, created.SourceRevision)
		}
	}

	items := make([]ProjectionItemResult, 0, len(prepared))
	counts := ProjectionCounts{Total: len(prepared)}
	for _, p := range prepared {
		if p.rejected != nil {
			items = append(items, *p.rejected)
			counts.Rejected++
			continue
		}
		result, err := u.projection.ApplyProjectedItem(ctx, *p.write)
		if err != nil {
			return nil, fmt.Errorf("cmdb projection: apply item %q of batch %q: %w", p.write.ItemKey, in.BatchID, err)
		}
		if result == nil {
			return nil, fmt.Errorf("cmdb projection: apply item %q of batch %q returned no result", p.write.ItemKey, in.BatchID)
		}
		items = append(items, *result)
		countProjectionStatus(&counts, result.Status)
	}

	return &ProjectionBatchResult{
		BatchID:        in.BatchID,
		SourceSystem:   in.SourceSystem,
		SourceRevision: in.SourceRevision,
		DryRun:         in.DryRun,
		Items:          items,
		Counts:         counts,
	}, nil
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
// recorded batch and build canonical keys.
func validateProjectionBatchEnvelope(in ProjectionBatchRequest) error {
	if strings.TrimSpace(in.BatchID) == "" {
		return fmt.Errorf("%w: batch_id is required", errs.ErrInvalid)
	}
	if strings.TrimSpace(in.SourceSystem) == "" {
		return fmt.Errorf("%w: source_system is required", errs.ErrInvalid)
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
	if len(in.Items) > MaxProjectionBatchItems {
		return nil, fmt.Errorf("%w: batch has %d items, more than the %d permitted",
			errs.ErrInvalid, len(in.Items), MaxProjectionBatchItems)
	}

	seeds := make([]projectionItemSeed, 0, len(in.Items))
	seenKeys := make(map[string]struct{}, len(in.Items))
	for i, item := range in.Items {
		if strings.TrimSpace(item.EntityType) == "" {
			return nil, fmt.Errorf("%w: items[%d].entity_type is required", errs.ErrInvalid, i)
		}
		if strings.TrimSpace(item.SourceID) == "" {
			return nil, fmt.Errorf("%w: items[%d].source_id is required", errs.ErrInvalid, i)
		}
		modelRef := strings.TrimSpace(item.ModelRef)
		if modelRef == "" {
			return nil, fmt.Errorf("%w: items[%d].model is required", errs.ErrInvalid, i)
		}
		itemKey := strings.TrimSpace(item.ItemKey)
		if itemKey == "" {
			itemKey = item.EntityType + ":" + item.SourceID
		}
		if _, duplicate := seenKeys[itemKey]; duplicate {
			return nil, fmt.Errorf("%w: duplicate item_key %q", errs.ErrInvalid, itemKey)
		}
		seenKeys[itemKey] = struct{}{}

		canonicalKey := projectionCanonicalKey(in.SourceSystem, item.EntityType, item.SourceID)
		if len(canonicalKey) > value.MaxIndexedTextLen {
			return nil, fmt.Errorf("%w: items[%d] canonical key is %d bytes, exceeding %d",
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
// validates its attribute ownership and sensitivity. Ordinary resolution
// failures become rejected outcomes, but a canceled or expired request context
// is a batch-level error: a timed-out batch must not be reported to the
// connector as permanently rejected entities.
func (u *Usecase) prepareProjectionItems(ctx context.Context, in ProjectionBatchRequest, seeds []projectionItemSeed) ([]preparedProjectionItem, error) {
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
	// The canonical key is reserved for the unique attribute; callers cannot
	// supply it.
	values[set.UniqueAttrID] = seed.canonicalKey

	return ProjectedItemWrite{
		BatchID:          in.BatchID,
		ItemKey:          seed.itemKey,
		SourceSystem:     in.SourceSystem,
		SourceEntityType: seed.item.EntityType,
		SourceID:         seed.item.SourceID,
		TypeID:           set.Type.ID,
		UniqueAttrID:     set.UniqueAttrID,
		CanonicalKey:     seed.canonicalKey,
		Specs:            set.Specs,
		Values:           values,
		ObservedAt:       in.ObservedAt,
		Audit: AuditInfo{
			ActorEmail: in.Actor,
			Origin:     "projection",
			Reason:     fmt.Sprintf("batch %s source %s", in.BatchID, in.SourceSystem),
		},
		DryRun: in.DryRun,
	}, ""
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
