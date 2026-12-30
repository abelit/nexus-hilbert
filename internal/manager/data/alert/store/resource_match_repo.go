package store

import (
	"context"
	"fmt"

	"gorm.io/gorm/clause"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func (r *IngestRepo) ListEpisodesForResourceResolve(ctx context.Context, afterID uint64, limit int) ([]model.Episode, error) {
	if limit <= 0 {
		limit = 100
	}
	var out []model.Episode
	err := dbx.WithContext(ctx, r.db).
		Where("id > ?", afterID).
		Where("(scope = ? OR scope LIKE ?)", "native:default", "active:%").
		Order("id ASC").
		Limit(limit).
		Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *IngestRepo) UpsertResourceMatches(ctx context.Context, matches []model.ResourceMatch) error {
	if len(matches) == 0 {
		return nil
	}
	for i := range matches {
		m := &matches[i]
		if m.Scope == "" || m.EpisodeID == 0 || m.Role == "" || m.Revision == "" {
			return fmt.Errorf("%w: resource match scope/episode/role/revision required", errs.ErrInvalid)
		}
		if m.EvidenceJSON == "" {
			m.EvidenceJSON = "{}"
		}
	}
	return dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "scope"}, {Name: "episode_id"}, {Name: "role"}, {Name: "revision"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"status", "entity_type", "source_system", "source_id", "ci_id", "canonical_key",
			"confidence", "evidence_json", "observed_at", "stale_at", "policy_version", "updated_at",
		}),
	}).Create(&matches).Error
}
