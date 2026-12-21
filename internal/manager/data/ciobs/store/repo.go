package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

func (r *Repo) List(ctx context.Context, provider string) ([]model.Link, error) {
	var rows []model.Link
	err := r.db.WithContext(ctx).Where("provider = ?", provider).Order("ci_type_id, priority, id").Find(&rows).Error
	return rows, err
}

func (r *Repo) ListByType(ctx context.Context, provider string, ciTypeID uint64) ([]model.Link, error) {
	var rows []model.Link
	err := r.db.WithContext(ctx).
		Where("provider = ? AND ci_type_id = ?", provider, ciTypeID).
		Order("priority, id").
		Find(&rows).Error
	return rows, err
}

func (r *Repo) GetByID(ctx context.Context, id uint64) (*model.Link, error) {
	var row model.Link
	err := r.db.WithContext(ctx).First(&row, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: link %d", errs.ErrNotFound, id)
		}
		return nil, err
	}
	return &row, nil
}

func (r *Repo) Create(ctx context.Context, link *model.Link) error {
	if err := r.db.WithContext(ctx).Create(link).Error; err != nil {
		return err
	}
	// Reload timestamps so the returned view reflects what was stored.
	return r.db.WithContext(ctx).First(link, link.ID).Error
}

func (r *Repo) Update(ctx context.Context, link *model.Link) error {
	// The caller builds a fresh row without timestamps; omit created_at or
	// MySQL strict mode rejects the zero datetime on every save.
	result := r.db.WithContext(ctx).Omit("created_at").Save(link)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: link %d", errs.ErrNotFound, link.ID)
	}
	return nil
}

func (r *Repo) DeleteByID(ctx context.Context, id uint64) error {
	result := r.db.WithContext(ctx).Delete(&model.Link{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: link %d", errs.ErrNotFound, id)
	}
	return nil
}
