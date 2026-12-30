package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

var _ ingest.NativeRepo = (*IngestRepo)(nil)

func (r *IngestRepo) LockProcessingState(ctx context.Context, scope, kind, partitionKey string, seed model.ProcessingState) (*model.ProcessingState, bool, error) {
	if scope == "" || kind == "" || partitionKey == "" {
		return nil, false, fmt.Errorf("%w: processing state scope/kind/partition required", errs.ErrInvalid)
	}
	seed.Scope = scope
	seed.Kind = kind
	seed.PartitionKey = partitionKey
	if seed.PayloadJSON == "" {
		seed.PayloadJSON = "{}"
	}
	if seed.RowVersion == 0 {
		seed.RowVersion = 1
	}
	res := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed)
	if res.Error != nil && !isDuplicateKey(res.Error) {
		return nil, false, res.Error
	}
	if res.Error == nil && res.RowsAffected > 0 {
		return &seed, true, nil
	}
	var state model.ProcessingState
	if err := r.locking(ctx).Where("scope = ? AND kind = ? AND partition_key = ?", scope, kind, partitionKey).First(&state).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, errs.ErrNotFound
		}
		return nil, false, err
	}
	return &state, false, nil
}

func (r *IngestRepo) UpdateProcessingState(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error {
	return r.conditionalUpdate(ctx, &model.ProcessingState{}, id, expectedVersion, fields)
}

func (r *IngestRepo) ListSignalHeadsByScope(ctx context.Context, scope string) ([]model.SignalHead, error) {
	if scope == "" {
		return nil, errs.ErrInvalid
	}
	var heads []model.SignalHead
	if err := dbx.WithContext(ctx, r.db).Where("scope = ?", scope).Order("id ASC").Find(&heads).Error; err != nil {
		return nil, err
	}
	return heads, nil
}

func (r *IngestRepo) ListPendingNativeEvents(ctx context.Context, limit int) ([]model.Event, error) {
	if limit <= 0 {
		limit = 100
	}
	var events []model.Event
	err := dbx.WithContext(ctx, r.db).
		Table("alert_events AS e").
		Select("e.*").
		Joins("JOIN alert_incidents AS i ON i.id = e.incident_id AND i.deleted_at IS NULL").
		Where("e.deleted_at IS NULL AND e.episode_id IS NULL").
		Where("(i.source_type IS NULL OR i.source_type IN ?)", model.NativeIncidentSourceValues()).
		Where("(e.event_type IN ? OR (e.event_type = ? AND e.actor_type IN ?))",
			[]string{model.EventTypeFiring, model.EventTypeReopened},
			model.EventTypeResolved,
			[]string{model.ActorTypeSystem, ""}).
		Order("e.id ASC").
		Limit(limit).
		Scan(&events).Error
	if err != nil {
		return nil, err
	}
	return events, nil
}

func (r *IngestRepo) GetIncidentForIngest(ctx context.Context, id uint64) (*model.Incident, error) {
	if id == 0 {
		return nil, errs.ErrInvalid
	}
	var inc model.Incident
	if err := dbx.WithContext(ctx, r.db).Where("id = ? AND deleted_at IS NULL", id).First(&inc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &inc, nil
}

func (r *IngestRepo) FindLatestEpisodeByInstance(ctx context.Context, scope string, instanceID uint64) (*model.Episode, error) {
	if scope == "" || instanceID == 0 {
		return nil, errs.ErrInvalid
	}
	var ep model.Episode
	if err := dbx.WithContext(ctx, r.db).
		Where("scope = ? AND instance_id = ?", scope, instanceID).
		Order("start_sec DESC, start_nsec DESC, id DESC").
		First(&ep).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &ep, nil
}

func (r *IngestRepo) AttachEventEpisode(ctx context.Context, eventID, episodeID uint64) error {
	if eventID == 0 || episodeID == 0 {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Table("alert_events").
		Where("id = ? AND episode_id IS NULL AND deleted_at IS NULL", eventID).
		Update("episode_id", episodeID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}
