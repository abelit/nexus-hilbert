package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ProjectionRepo is the GORM implementation of the RFC-012 projection port:
// the append-only batch/item ledger, the external identity map, and the
// transactional item apply.
type ProjectionRepo struct {
	db *gorm.DB
}

var _ cibiz.ProjectionRepo = (*ProjectionRepo)(nil)

// NewProjectionRepo builds the projection repo around an open *gorm.DB.
func NewProjectionRepo(db *gorm.DB) *ProjectionRepo { return &ProjectionRepo{db: db} }

// CreateProjectionBatch records a batch header.
//
// The insert tolerates an existing batch_id rather than failing: two callers
// racing to start the same batch must converge on one header, and the replay
// path reads the first writer's rows. GORM's OnConflict clause is rendered
// per dialect (ON CONFLICT DO NOTHING on SQLite, ON DUPLICATE KEY UPDATE on
// MySQL), so the same call is safe on both backends.
func (r *ProjectionRepo) CreateProjectionBatch(ctx context.Context, state cibiz.ProjectionBatchState) error {
	batch := projectionmodel.Batch{
		BatchID:        state.BatchID,
		SourceSystem:   state.SourceSystem,
		SourceRevision: state.SourceRevision,
		RequestedCount: state.RequestedCount,
		Actor:          state.Actor,
	}
	if err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "batch_id"}},
			DoNothing: true,
		}).
		Create(&batch).Error; err != nil {
		return fmt.Errorf("cmdb projection: create batch %q: %w", state.BatchID, err)
	}
	return nil
}

// LoadProjectionBatch returns the batch header, or nil when it does not exist.
func (r *ProjectionRepo) LoadProjectionBatch(ctx context.Context, batchID string) (*cibiz.ProjectionBatchState, error) {
	var batch projectionmodel.Batch
	err := r.db.WithContext(ctx).Where("batch_id = ?", batchID).First(&batch).Error
	switch {
	case err == nil:
		return &cibiz.ProjectionBatchState{
			BatchID:        batch.BatchID,
			SourceSystem:   batch.SourceSystem,
			SourceRevision: batch.SourceRevision,
			Actor:          batch.Actor,
			RequestedCount: batch.RequestedCount,
		}, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, nil
	default:
		return nil, fmt.Errorf("cmdb projection: load batch %q: %w", batchID, err)
	}
}

// LoadProjectionItems returns a batch's recorded outcomes in ledger order.
func (r *ProjectionRepo) LoadProjectionItems(ctx context.Context, batchID string) ([]cibiz.ProjectionItemResult, error) {
	var rows []projectionmodel.Item
	if err := r.db.WithContext(ctx).
		Where("batch_id = ?", batchID).
		Order("id").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb projection: load items for batch %q: %w", batchID, err)
	}
	out := make([]cibiz.ProjectionItemResult, 0, len(rows))
	for _, row := range rows {
		result, err := projectionItemResult(row)
		if err != nil {
			return nil, err
		}
		out = append(out, result)
	}
	return out, nil
}

// ApplyProjectedItem applies one projection item in one transaction.
func (r *ProjectionRepo) ApplyProjectedItem(ctx context.Context, in cibiz.ProjectedItemWrite) (*cibiz.ProjectionItemResult, error) {
	var result cibiz.ProjectionItemResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = applyProjectedItemTx(tx, in)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("cmdb projection: apply item %q of batch %q: %w", in.ItemKey, in.BatchID, err)
	}
	return &result, nil
}

// applyProjectedItemTx is the item apply body, taking the caller's transaction.
//
// EVERYTHING ONE ITEM TOUCHES IS IN THIS TRANSACTION: the ledger lookup, the
// identity mapping, the CI row/values/history and the ledger item. A crash or
// failure at any step rolls all of them back, so a replay cannot observe a CI
// that changed without its identity or ledger entry.
func applyProjectedItemTx(tx *gorm.DB, in cibiz.ProjectedItemWrite) (cibiz.ProjectionItemResult, error) {
	// Idempotency outranks every other rule. A real write locks the batch
	// header first so two concurrent retries of the same item serialise here
	// instead of racing the unique (batch_id, item_key) index. Dry-run is
	// read-only and takes no lock; it also tolerates a missing batch header
	// because it writes nothing.
	if !in.DryRun {
		if err := lockProjectionBatchTx(tx, in.BatchID); err != nil {
			return cibiz.ProjectionItemResult{}, err
		}
	}
	existing, err := findProjectionItemTx(tx, in.BatchID, in.ItemKey)
	if err != nil {
		return cibiz.ProjectionItemResult{}, err
	}
	if existing != nil {
		return projectionItemResult(*existing)
	}

	// The canonical key is the CI's unique value. The use case sets the same
	// value; setting it here too keeps a direct store caller from creating a
	// CI whose unique attribute bypasses the identity mapping.
	values := make(map[model.ID]any, len(in.Values)+1)
	for attrID, value := range in.Values {
		values[attrID] = value
	}
	values[in.UniqueAttrID] = in.CanonicalKey

	// Every write carries projection provenance. Only the batch id and source
	// name go into the audit reason — never the item values, which may carry
	// sensitive data.
	audit := in.Audit
	audit.Origin = "projection"
	audit.Reason = fmt.Sprintf("batch %s source %s", in.BatchID, in.SourceSystem)

	// Real writes take the per-model lock, the same lock writeCITx uses. The
	// identity and canonical-value lookups below and the create/update must be
	// one atomic decision for the model, or two concurrent projections could
	// both decide to create the same entity.
	if !in.DryRun {
		if err := lockTypeRow(tx, in.TypeID); err != nil {
			return cibiz.ProjectionItemResult{}, err
		}
	}

	emit := func(status cibiz.ProjectionItemStatus, reason string, ciID *model.ID, changes []cibiz.Change) (cibiz.ProjectionItemResult, error) {
		if changes == nil {
			changes = []cibiz.Change{}
		}
		result := cibiz.ProjectionItemResult{
			ItemKey:    in.ItemKey,
			EntityType: in.SourceEntityType,
			SourceID:   in.SourceID,
			Status:     string(status),
			Reason:     reason,
			CIID:       ciID,
			Changes:    changes,
		}
		if in.DryRun {
			return result, nil
		}
		if err := insertProjectionItemTx(tx, in, result); err != nil {
			return cibiz.ProjectionItemResult{}, err
		}
		return result, nil
	}

	identity, err := findProjectionIdentityTx(tx, in.SourceSystem, in.SourceEntityType, in.SourceID)
	if err != nil {
		return cibiz.ProjectionItemResult{}, err
	}

	if identity == nil {
		// No mapping yet. An existing CI holding the canonical key is already
		// some manual or other-source asset: creating an identity for it would
		// silently hijack that CI, so the item is a conflict for review.
		conflicting, err := findCIByUnique(tx, in.TypeID, in.UniqueAttrID, in.Specs, values[in.UniqueAttrID])
		if err != nil {
			return cibiz.ProjectionItemResult{}, err
		}
		if conflicting != nil {
			return emit(cibiz.ProjectionStatusConflict, cibiz.ProjectionReasonCanonicalKeyExists, nil, nil)
		}
		if in.DryRun {
			return emit(cibiz.ProjectionStatusApplied, "", nil, nil)
		}

		res, err := writeCITx(tx, cibiz.WriteSpec{
			TypeRef:      fmt.Sprint(in.TypeID),
			TypeID:       in.TypeID,
			UniqueAttrID: in.UniqueAttrID,
			UniqueValue:  values[in.UniqueAttrID],
			Policy:       cibiz.ExistReject,
			Specs:        in.Specs,
			Values:       values,
			Audit:        audit,
		})
		if err != nil {
			return cibiz.ProjectionItemResult{}, err
		}

		observed := in.ObservedAt
		next := projectionmodel.ExternalIdentity{
			SourceSystem:     in.SourceSystem,
			SourceEntityType: in.SourceEntityType,
			SourceID:         in.SourceID,
			CIID:             res.CIID,
			CanonicalKey:     in.CanonicalKey,
			IdentityState:    projectionmodel.IdentityStateActive,
			ObservedAt:       &observed,
			LastSeenAt:       &observed,
		}
		if err := tx.Create(&next).Error; err != nil {
			return cibiz.ProjectionItemResult{}, fmt.Errorf("create external identity: %w", err)
		}

		ciID := res.CIID
		return emit(cibiz.ProjectionStatusApplied, "", &ciID, res.Changes)
	}

	var ci cimodel.CI
	err = tx.Where("delete_marker = 0").First(&ci, identity.CIID).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return emit(cibiz.ProjectionStatusConflict, cibiz.ProjectionReasonMappedCIMissing, nil, nil)
	case err != nil:
		return cibiz.ProjectionItemResult{}, fmt.Errorf("load mapped CI %d: %w", identity.CIID, err)
	}
	if ci.TypeID != in.TypeID {
		return emit(cibiz.ProjectionStatusConflict, cibiz.ProjectionReasonModelMismatch, nil, nil)
	}
	// An older observation must not overwrite a newer one, even if its values
	// differ: out-of-order connector deliveries are expected, not an error.
	if identity.ObservedAt != nil && in.ObservedAt.Before(*identity.ObservedAt) {
		return emit(cibiz.ProjectionStatusRejected, cibiz.ProjectionReasonStaleObservation, nil, nil)
	}

	ciID := ci.ID
	if in.DryRun {
		changes, err := previewProjectionChanges(tx, ci.ID, in.TypeID, in.Specs, values)
		if err != nil {
			return cibiz.ProjectionItemResult{}, err
		}
		status := cibiz.ProjectionStatusApplied
		if len(changes) == 0 {
			status = cibiz.ProjectionStatusUnchanged
		}
		return emit(status, "", &ciID, changes)
	}

	res, err := writeCITx(tx, cibiz.WriteSpec{
		TypeRef:      fmt.Sprint(in.TypeID),
		TypeID:       in.TypeID,
		UniqueAttrID: in.UniqueAttrID,
		UniqueValue:  values[in.UniqueAttrID],
		Policy:       cibiz.ExistReplace,
		Specs:        in.Specs,
		Values:       values,
		Audit:        audit,
		ValidatingID: ci.ID,
	})
	if err != nil {
		return cibiz.ProjectionItemResult{}, err
	}

	// A reappearing source entity clears its stale marker and advances the
	// observation time even when the values themselves did not change: the
	// identity is alive because the source just reported it.
	observed := in.ObservedAt
	if err := tx.Model(&projectionmodel.ExternalIdentity{}).
		Where("id = ?", identity.ID).
		Updates(map[string]any{
			"observed_at":    observed,
			"last_seen_at":   observed,
			"stale_at":       nil,
			"canonical_key":  in.CanonicalKey,
			"identity_state": projectionmodel.IdentityStateActive,
		}).Error; err != nil {
		return cibiz.ProjectionItemResult{}, fmt.Errorf("update external identity %d: %w", identity.ID, err)
	}

	status := cibiz.ProjectionStatusApplied
	if len(res.Changes) == 0 {
		status = cibiz.ProjectionStatusUnchanged
	}
	return emit(status, "", &ciID, res.Changes)
}

// lockProjectionBatchTx locks the batch header row for the duration of the
// transaction. On MySQL this is SELECT ... FOR UPDATE; on SQLite the write
// transaction already serialises writers and the clause is omitted, matching
// lockTypeRow.
func lockProjectionBatchTx(tx *gorm.DB, batchID string) error {
	var batch projectionmodel.Batch
	q := tx.Where("batch_id = ?", batchID)
	if tx.Dialector.Name() != "sqlite" {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&batch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("projection batch %q: %w", batchID, errs.ErrNotFound)
		}
		return fmt.Errorf("lock projection batch %q: %w", batchID, err)
	}
	return nil
}

func findProjectionItemTx(tx *gorm.DB, batchID, itemKey string) (*projectionmodel.Item, error) {
	var item projectionmodel.Item
	err := tx.Where("batch_id = ? AND item_key = ?", batchID, itemKey).First(&item).Error
	switch {
	case err == nil:
		return &item, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, nil
	default:
		return nil, fmt.Errorf("look up ledger item %q in batch %q: %w", itemKey, batchID, err)
	}
}

func findProjectionIdentityTx(tx *gorm.DB, sourceSystem, entityType, sourceID string) (*projectionmodel.ExternalIdentity, error) {
	var identity projectionmodel.ExternalIdentity
	err := tx.Where("source_system = ? AND source_entity_type = ? AND source_id = ?",
		sourceSystem, entityType, sourceID).First(&identity).Error
	switch {
	case err == nil:
		return &identity, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, nil
	default:
		return nil, fmt.Errorf("look up external identity: %w", err)
	}
}

// previewProjectionChanges computes the attribute changes a write WOULD make
// using the same pure planner the real write path uses, without touching any
// table. This keeps a dry-run preview honest: it is the real decision, not a
// simplified approximation.
func previewProjectionChanges(tx *gorm.DB, ciID, typeID model.ID, specs map[model.ID]cibiz.AttributeSpec, values map[model.ID]any) ([]cibiz.Change, error) {
	existing, err := loadValueRows(tx, ciID)
	if err != nil {
		return nil, err
	}
	_, changes, err := planUpsert(ciID, typeID, specs, existing, values)
	if err != nil {
		return nil, err
	}
	return changes, nil
}

func insertProjectionItemTx(tx *gorm.DB, in cibiz.ProjectedItemWrite, result cibiz.ProjectionItemResult) error {
	changes := result.Changes
	if changes == nil {
		changes = []cibiz.Change{}
	}
	changesJSON, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("marshal ledger changes: %w", err)
	}
	observed := in.ObservedAt
	row := &projectionmodel.Item{
		BatchID:          in.BatchID,
		ItemKey:          in.ItemKey,
		SourceEntityType: in.SourceEntityType,
		SourceID:         in.SourceID,
		CIID:             result.CIID,
		Status:           result.Status,
		Reason:           result.Reason,
		ChangesJSON:      string(changesJSON),
		ObservedAt:       &observed,
	}
	if err := tx.Create(row).Error; err != nil {
		return fmt.Errorf("insert ledger item: %w", err)
	}
	return nil
}

func projectionItemResult(row projectionmodel.Item) (cibiz.ProjectionItemResult, error) {
	changes, err := decodeProjectionChanges(row.ChangesJSON)
	if err != nil {
		return cibiz.ProjectionItemResult{}, fmt.Errorf("ledger item %d: %w", row.ID, err)
	}
	var ciID *model.ID
	if row.CIID != nil {
		id := *row.CIID
		ciID = &id
	}
	return cibiz.ProjectionItemResult{
		ItemKey:    row.ItemKey,
		EntityType: row.SourceEntityType,
		SourceID:   row.SourceID,
		Status:     row.Status,
		Reason:     row.Reason,
		CIID:       ciID,
		Changes:    changes,
	}, nil
}

func decodeProjectionChanges(raw string) ([]cibiz.Change, error) {
	if strings.TrimSpace(raw) == "" {
		return []cibiz.Change{}, nil
	}
	var changes []cibiz.Change
	if err := json.Unmarshal([]byte(raw), &changes); err != nil {
		return nil, fmt.Errorf("decode changes_json: %w", err)
	}
	if len(changes) == 0 {
		return []cibiz.Change{}, nil
	}
	return changes, nil
}
