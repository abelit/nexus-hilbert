package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IngestRepo implements ingest.Repo using the isolated shadow tables.
type IngestRepo struct {
	db *gorm.DB
}

func NewIngestRepo(db *gorm.DB) *IngestRepo { return &IngestRepo{db: db} }

var _ ingest.Repo = (*IngestRepo)(nil)

func (r *IngestRepo) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return dbx.Transaction(ctx, r.db, fn)
}

func (r *IngestRepo) locking(ctx context.Context) *gorm.DB {
	tx := dbx.WithContext(ctx, r.db)
	if r.db.Dialector.Name() == "mysql" {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

func (r *IngestRepo) LockSignalHead(ctx context.Context, scope, signalKey string, seed model.SignalHead) (*model.SignalHead, bool, error) {
	if scope == "" || signalKey == "" {
		return nil, false, fmt.Errorf("%w: scope and signal key required", errs.ErrInvalid)
	}
	seed.Scope = scope
	seed.SignalKey = signalKey
	if seed.RowVersion == 0 {
		seed.RowVersion = 1
	}
	res := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed)
	if res.Error != nil {
		if isDuplicateKey(res.Error) {
			res = &gorm.DB{RowsAffected: 0}
		} else {
			return nil, false, res.Error
		}
	}
	if res.RowsAffected > 0 {
		return &seed, true, nil
	}
	var head model.SignalHead
	if err := r.locking(ctx).Where("scope = ? AND signal_key = ?", scope, signalKey).First(&head).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, errs.ErrNotFound
		}
		return nil, false, err
	}
	return &head, false, nil
}

func (r *IngestRepo) UpdateSignalHead(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error {
	return r.conditionalUpdate(ctx, &model.SignalHead{}, id, expectedVersion, fields)
}

func (r *IngestRepo) GetEpisodeByKey(ctx context.Context, scope, episodeKey string) (*model.Episode, error) {
	var ep model.Episode
	if err := r.locking(ctx).Where("scope = ? AND episode_key = ?", scope, episodeKey).First(&ep).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &ep, nil
}

func (r *IngestRepo) GetEpisodeByID(ctx context.Context, id uint64) (*model.Episode, error) {
	var ep model.Episode
	if err := r.locking(ctx).Where("id = ?", id).First(&ep).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &ep, nil
}

func (r *IngestRepo) CreateEpisode(ctx context.Context, ep *model.Episode) error {
	if ep == nil {
		return errs.ErrInvalid
	}
	if ep.RowVersion == 0 {
		ep.RowVersion = 1
	}
	if ep.QualityFlagsJSON == "" {
		ep.QualityFlagsJSON = "[]"
	}
	if err := dbx.WithContext(ctx, r.db).Create(ep).Error; err != nil {
		if isDuplicateKey(err) {
			return errs.ErrConflict
		}
		return err
	}
	return nil
}

func (r *IngestRepo) UpdateEpisode(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error {
	return r.conditionalUpdate(ctx, &model.Episode{}, id, expectedVersion, fields)
}

func (r *IngestRepo) GetMirrorIncidentByDedupeKey(ctx context.Context, dedupeKey string) (*model.Incident, error) {
	if dedupeKey == "" {
		return nil, errs.ErrInvalid
	}
	var inc model.Incident
	if err := dbx.WithContext(ctx, r.db).Where("dedupe_key = ?", normalizeAlertDedupeKey(dedupeKey)).First(&inc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &inc, nil
}

func (r *IngestRepo) CreateMirrorIncident(ctx context.Context, inc *model.Incident) error {
	if inc == nil || inc.DedupeKey == "" {
		return errs.ErrInvalid
	}
	if inc.SourceType != model.IncidentSourceMirror {
		return fmt.Errorf("%w: mirror incident source must be %q", errs.ErrInvalid, model.IncidentSourceMirror)
	}
	if strings.TrimSpace(inc.DomainID) == "" {
		inc.DomainID = "default"
	}
	inc.Title = limitAlertTitle(inc.Title)
	inc.DedupeKey = normalizeAlertDedupeKey(inc.DedupeKey)
	if err := dbx.WithContext(ctx, r.db).Create(inc).Error; err != nil {
		if isDuplicateKey(err) {
			return errs.ErrConflict
		}
		return err
	}
	return nil
}

func (r *IngestRepo) ReopenMirrorIncident(ctx context.Context, id uint64, update ingest.MirrorIncidentRefresh, now time.Time) error {
	if id == 0 {
		return errs.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if update.FiredAt.IsZero() {
		update.FiredAt = now
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Incident{}).
		Where("id = ? AND source_type = ?", id, model.IncidentSourceMirror).
		Updates(map[string]any{
			"title":            limitAlertTitle(update.Title),
			"rule":             update.Rule,
			"rule_name":        update.RuleName,
			"severity":         update.Severity,
			"status":           model.StatusOpen,
			"summary":          update.Summary,
			"description":      update.Description,
			"labels_json":      update.LabelsJSON,
			"annotations_json": update.AnnotationsJSON,
			"runbook_url":      update.RunbookURL,
			"event_count":      gorm.Expr("event_count + ?", 1),
			"last_fired_at":    update.FiredAt,
			"acknowledged_at":  nil,
			"acknowledged_by":  nil,
			"silenced_until":   nil,
			"resolved_at":      nil,
			"resolved_by":      nil,
			"updated_at":       now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.ErrNotFound
	}
	return nil
}

func (r *IngestRepo) ResolveMirrorIncident(ctx context.Context, id uint64, resolvedAt, now time.Time) error {
	if id == 0 {
		return errs.ErrInvalid
	}
	if resolvedAt.IsZero() {
		resolvedAt = now
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	// Local resolution and source recovery are distinct facts. If the
	// incident was resolved locally first, keep the local timestamp and only
	// let the episode/event record the upstream recovery.
	return dbx.WithContext(ctx, r.db).Model(&model.Incident{}).
		Where("id = ? AND source_type = ? AND status <> ?", id, model.IncidentSourceMirror, model.StatusResolved).
		Updates(map[string]any{
			"status":      model.StatusResolved,
			"resolved_at": resolvedAt,
			"resolved_by": nil,
			"updated_at":  now,
		}).Error
}

func (r *IngestRepo) CreateMirrorEvent(ctx context.Context, ev *model.Event) error {
	if ev == nil || ev.IncidentID == 0 {
		return errs.ErrInvalid
	}
	ev.Title = limitAlertTitle(ev.Title)
	if ev.SnapshotJSON == "" {
		ev.SnapshotJSON = "{}"
	}
	return dbx.WithContext(ctx, r.db).Create(ev).Error
}

func (r *IngestRepo) CreateTaskIfAbsent(ctx context.Context, task *model.Task) (bool, error) {
	if task == nil || task.Scope == "" || task.Kind == "" || task.OperationKey == "" {
		return false, fmt.Errorf("%w: task scope/kind/operation key required", errs.ErrInvalid)
	}
	if task.PayloadJSON == "" {
		task.PayloadJSON = "{}"
	}
	if task.State == "" {
		task.State = model.TaskStatePending
	}
	res := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(task)
	if res.Error != nil {
		if isDuplicateKey(res.Error) {
			return false, nil
		}
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *IngestRepo) LockControlSignal(ctx context.Context, scope, originID, signalKey string, seed model.ControlSignal) (*model.ControlSignal, bool, error) {
	if scope == "" || originID == "" || signalKey == "" {
		return nil, false, fmt.Errorf("%w: scope/origin/signal required", errs.ErrInvalid)
	}
	seed.Scope = scope
	seed.OriginID = originID
	seed.SignalKey = signalKey
	if seed.RowVersion == 0 {
		seed.RowVersion = 1
	}
	if seed.QualityFlagsJSON == "" {
		seed.QualityFlagsJSON = "[]"
	}
	res := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed)
	if res.Error != nil {
		if isDuplicateKey(res.Error) {
			res = &gorm.DB{RowsAffected: 0}
		} else {
			return nil, false, res.Error
		}
	}
	if res.RowsAffected > 0 {
		return &seed, true, nil
	}
	var row model.ControlSignal
	if err := r.locking(ctx).Where("scope = ? AND origin_id = ? AND signal_key = ?", scope, originID, signalKey).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, errs.ErrNotFound
		}
		return nil, false, err
	}
	return &row, false, nil
}

func (r *IngestRepo) UpdateControlSignal(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error {
	return r.conditionalUpdate(ctx, &model.ControlSignal{}, id, expectedVersion, fields)
}

func (r *IngestRepo) conditionalUpdate(ctx context.Context, table any, id, expectedVersion uint64, fields map[string]any) error {
	updates := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		updates[k] = v
	}
	updates["row_version"] = expectedVersion + 1
	updates["updated_at"] = time.Now().UTC()
	res := dbx.WithContext(ctx, r.db).Model(table).
		Where("id = ? AND row_version = ?", id, expectedVersion).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

type quarantinePayload struct {
	Entries []ingest.QuarantineEntry `json:"entries"`
	Counts  map[string]uint64        `json:"counts"`
	Total   uint64                   `json:"total"`
	Omitted uint64                   `json:"omitted"`
}

func (r *IngestRepo) AppendQuarantine(ctx context.Context, scope, partitionKey string, entries []ingest.QuarantineEntry, reasonCounts map[string]uint64, maxEntries int, now time.Time) error {
	if scope == "" || partitionKey == "" {
		return errs.ErrInvalid
	}
	if maxEntries <= 0 {
		maxEntries = 100
	}
	return r.updateProcessingState(ctx, scope, model.ProcessingKindQuarantine, partitionKey, func(state *model.ProcessingState) error {
		payload := quarantinePayload{Counts: map[string]uint64{}}
		if state.PayloadJSON != "" {
			_ = json.Unmarshal([]byte(state.PayloadJSON), &payload)
		}
		if payload.Counts == nil {
			payload.Counts = map[string]uint64{}
		}
		for k, v := range reasonCounts {
			payload.Counts[k] += v
		}
		for _, entry := range entries {
			payload.Total++
			if len(payload.Entries) < maxEntries {
				payload.Entries = append(payload.Entries, entry)
			} else {
				payload.Omitted++
			}
		}
		blob, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		state.PayloadJSON = string(blob)
		return nil
	}, now)
}

type ingestGapPayload struct {
	TruncatedBatches     uint64     `json:"truncated_batches"`
	TruncatedAlertsTotal uint64     `json:"truncated_alerts_total"`
	LastTruncatedAt      *time.Time `json:"last_truncated_at,omitempty"`
}

func (r *IngestRepo) RecordIngestGap(ctx context.Context, scope, partitionKey string, truncatedAlerts int, now time.Time) error {
	if scope == "" || partitionKey == "" {
		return errs.ErrInvalid
	}
	return r.updateProcessingState(ctx, scope, model.ProcessingKindGap, partitionKey, func(state *model.ProcessingState) error {
		payload := ingestGapPayload{}
		if state.PayloadJSON != "" {
			_ = json.Unmarshal([]byte(state.PayloadJSON), &payload)
		}
		payload.TruncatedBatches++
		payload.TruncatedAlertsTotal += uint64(maxInt(truncatedAlerts, 0))
		t := now.UTC()
		payload.LastTruncatedAt = &t
		blob, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		state.PayloadJSON = string(blob)
		return nil
	}, now)
}

func (r *IngestRepo) updateProcessingState(ctx context.Context, scope, kind, partitionKey string, mutate func(*model.ProcessingState) error, now time.Time) error {
	seed := model.ProcessingState{
		Scope: scope, Kind: kind, PartitionKey: partitionKey,
		PayloadJSON: "{}", RowVersion: 1,
	}
	res := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed)
	if res.Error != nil && !isDuplicateKey(res.Error) {
		return res.Error
	}
	var state model.ProcessingState
	if err := r.locking(ctx).Where("scope = ? AND kind = ? AND partition_key = ?", scope, kind, partitionKey).First(&state).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errs.ErrNotFound
		}
		return err
	}
	if err := mutate(&state); err != nil {
		return err
	}
	upd := dbx.WithContext(ctx, r.db).Model(&model.ProcessingState{}).
		Where("id = ? AND row_version = ?", state.ID, state.RowVersion).
		Updates(map[string]any{
			"payload_json": state.PayloadJSON,
			"row_version":  state.RowVersion + 1,
			"updated_at":   now.UTC(),
		})
	if upd.Error != nil {
		return upd.Error
	}
	if upd.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

// ListControlSignals returns isolated control-signal rows for one scope with
// optional exact filters. Results are ordered deterministically for paging in
// the usecase.
func (r *IngestRepo) ListControlSignals(ctx context.Context, scope, originID, clusterUID, ruleName string) ([]model.ControlSignal, error) {
	if scope == "" {
		return nil, errs.ErrInvalid
	}
	q := dbx.WithContext(ctx, r.db).Where("scope = ?", scope)
	if originID != "" {
		q = q.Where("origin_id = ?", originID)
	}
	if clusterUID != "" {
		q = q.Where("cluster_uid = ?", clusterUID)
	}
	if ruleName != "" {
		q = q.Where("rule_name = ?", ruleName)
	}
	var rows []model.ControlSignal
	if err := q.Order("origin_id ASC, cluster_uid ASC, rule_name ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListProcessingStates returns ingest gap and quarantine summaries for one
// scope. Query payloads are bounded by the writer (100 entries max).
func (r *IngestRepo) ListProcessingStates(ctx context.Context, scope string, kinds []string) ([]model.ProcessingState, error) {
	if scope == "" || len(kinds) == 0 {
		return nil, errs.ErrInvalid
	}
	var rows []model.ProcessingState
	if err := dbx.WithContext(ctx, r.db).
		Where("scope = ? AND kind IN ?", scope, kinds).
		Order("kind ASC, partition_key ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ClaimTask atomically leases the next due task. Pending tasks are eligible
// at/after not_before; running tasks whose lease_until has passed are
// reclaimable. MySQL uses SKIP LOCKED so concurrent managers never claim the
// same row; SQLite serializes writers.
func (r *IngestRepo) ClaimTask(ctx context.Context, scope string, kinds []string, workerID string, now time.Time, lease time.Duration) (*model.Task, error) {
	if scope == "" || len(kinds) == 0 || workerID == "" {
		return nil, fmt.Errorf("%w: task claim scope/kinds/worker required", errs.ErrInvalid)
	}
	if lease <= 0 {
		return nil, fmt.Errorf("%w: lease must be positive", errs.ErrInvalid)
	}
	now = now.UTC()
	var claimed *model.Task
	err := dbx.Transaction(ctx, r.db, func(ctx context.Context) error {
		q := dbx.WithContext(ctx, r.db).
			Where("scope = ? AND kind IN ?", scope, kinds).
			Where("((state = ? AND not_before <= ?) OR (state = ? AND lease_until IS NOT NULL AND lease_until < ?))",
				model.TaskStatePending, now, model.TaskStateRunning, now)
		if r.db.Dialector.Name() == "mysql" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		var task model.Task
		if err := q.Order("priority DESC, not_before ASC, id ASC").First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errs.ErrNotFound
			}
			return err
		}
		generation := task.LeaseGeneration + 1
		updated := dbx.WithContext(ctx, r.db).Model(&model.Task{}).
			Where("id = ? AND state = ? AND lease_generation = ?", task.ID, task.State, task.LeaseGeneration).
			Updates(map[string]any{
				"state":            model.TaskStateRunning,
				"lease_owner":      workerID,
				"lease_generation": generation,
				"lease_until":      now.Add(lease),
				"attempts":         task.Attempts + 1,
				"last_error_class": "",
				"updated_at":       now,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errs.ErrConflict
		}
		task.State = model.TaskStateRunning
		task.LeaseOwner = workerID
		task.LeaseGeneration = generation
		until := now.Add(lease)
		task.LeaseUntil = &until
		task.Attempts++
		task.LastErrorClass = ""
		task.UpdatedAt = now
		claimed = &task
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *IngestRepo) RenewTaskLease(ctx context.Context, taskID, generation uint64, owner string, until time.Time) error {
	if taskID == 0 || owner == "" {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Task{}).
		Where("id = ? AND state = ? AND lease_owner = ? AND lease_generation = ?", taskID, model.TaskStateRunning, owner, generation).
		Updates(map[string]any{"lease_until": until.UTC(), "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func (r *IngestRepo) FinishTask(ctx context.Context, taskID, generation uint64, owner, state, errorClass string) error {
	if taskID == 0 || owner == "" || (state != model.TaskStateDone && state != model.TaskStateFailed) {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Task{}).
		Where("id = ? AND state = ? AND lease_owner = ? AND lease_generation = ?", taskID, model.TaskStateRunning, owner, generation).
		Updates(map[string]any{
			"state":            state,
			"lease_owner":      "",
			"lease_until":      nil,
			"last_error_class": errorClass,
			"updated_at":       time.Now().UTC(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func (r *IngestRepo) ReleaseTask(ctx context.Context, taskID, generation uint64, owner string, notBefore time.Time, errorClass string) error {
	if taskID == 0 || owner == "" {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Task{}).
		Where("id = ? AND state = ? AND lease_owner = ? AND lease_generation = ?", taskID, model.TaskStateRunning, owner, generation).
		Updates(map[string]any{
			"state":            model.TaskStatePending,
			"not_before":       notBefore.UTC(),
			"lease_owner":      "",
			"lease_until":      nil,
			"last_error_class": errorClass,
			"updated_at":       time.Now().UTC(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
