// Package store is the GORM-backed persistence layer for the alert-binding
// sub-domain. Config rows are hard-deleted; published versions are retained
// forever for traceability and to keep version numbers monotonic.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// DB exposes the handle for migration tests and composition; production code
// should use the typed methods.
func (r *Repo) DB() *gorm.DB { return r.db }

func (r *Repo) ListBindings(ctx context.Context) ([]model.Binding, error) {
	rows := make([]model.Binding, 0)
	err := r.db.WithContext(ctx).Order("priority DESC, `key` ASC").Find(&rows).Error
	return rows, err
}

func (r *Repo) GetBinding(ctx context.Context, key string) (*model.Binding, error) {
	var row model.Binding
	if err := r.db.WithContext(ctx).Where("`key` = ?", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: binding %q", errs.ErrNotFound, key)
		}
		return nil, err
	}
	return &row, nil
}

// CreateBinding inserts a new binding and bumps the sync revision in the same
// transaction.
func (r *Repo) CreateBinding(ctx context.Context, b *model.Binding) error {
	if b == nil || strings.TrimSpace(b.Key) == "" {
		return fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(b).Error; err != nil {
			if isDuplicate(err) {
				return fmt.Errorf("%w: binding %q already exists", errs.ErrConflict, b.Key)
			}
			return err
		}
		return bumpRevision(tx, false)
	})
}

// UpdateDraft saves the working draft only. Drafts are never synced to Morse,
// so this deliberately does not bump the revision.
func (r *Repo) UpdateDraft(ctx context.Context, key, draftJSON string, updatedBy uint64) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	result := r.db.WithContext(ctx).Model(&model.Binding{}).
		Where("`key` = ?", key).
		Updates(map[string]any{
			"draft_json": draftJSON,
			"updated_by": updatedBy,
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		// MySQL reports 0 affected rows for a no-op update, so check whether
		// the binding actually exists before reporting ErrNotFound.
		var count int64
		if err := r.db.WithContext(ctx).Model(&model.Binding{}).
			Where("`key` = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%w: binding %q", errs.ErrNotFound, key)
		}
	}
	return nil
}

// UpdateMeta updates row-level metadata (name/enabled/priority) and bumps the
// sync revision in the same transaction.
func (r *Repo) UpdateMeta(ctx context.Context, key, name string, enabled bool, priority int, updatedBy uint64) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := loadBinding(tx, key); err != nil {
			return err
		}
		if err := tx.Model(&model.Binding{}).
			Where("`key` = ?", key).
			Updates(map[string]any{
				"name":       name,
				"enabled":    enabled,
				"priority":   priority,
				"updated_by": updatedBy,
				"updated_at": time.Now(),
			}).Error; err != nil {
			return err
		}
		return bumpRevision(tx, false)
	})
}

// DeleteBinding removes the binding row and its draft while keeping all
// published versions, then bumps the sync revision.
func (r *Repo) DeleteBinding(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Where("`key` = ?", key).Delete(&model.Binding{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: binding %q", errs.ErrNotFound, key)
		}
		return bumpRevision(tx, false)
	})
}

// PublishBinding snapshots defJSON as the next monotonically increasing version
// for key, points active_version at it, marks the store initialized and bumps
// the sync revision. Max version is computed inside the transaction so version
// numbers stay monotonic even after rollbacks and deletes.
func (r *Repo) PublishBinding(ctx context.Context, key, defJSON string, publishedBy uint64) (int, error) {
	if strings.TrimSpace(key) == "" {
		return 0, fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	next := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := loadBinding(tx, key); err != nil {
			return err
		}
		var maxVersion int
		if err := tx.Model(&model.Version{}).
			Where("binding_key = ?", key).
			Select("COALESCE(MAX(version), 0)").
			Scan(&maxVersion).Error; err != nil {
			return err
		}
		next = maxVersion + 1
		version := model.Version{
			BindingKey:     key,
			Version:        next,
			DefinitionJSON: defJSON,
			PublishedBy:    publishedBy,
			PublishedAt:    time.Now(),
		}
		if err := tx.Create(&version).Error; err != nil {
			if isDuplicate(err) {
				return fmt.Errorf("%w: version %d for binding %q already exists", errs.ErrConflict, next, key)
			}
			return err
		}
		if err := tx.Model(&model.Binding{}).
			Where("`key` = ?", key).
			Updates(map[string]any{
				"active_version": next,
				"updated_by":     publishedBy,
				"updated_at":     time.Now(),
			}).Error; err != nil {
			return err
		}
		return bumpRevision(tx, true)
	})
	if err != nil {
		return 0, err
	}
	return next, nil
}

// RollbackBinding points active_version at an existing historical version
// without creating a new version or touching history, then bumps the sync
// revision.
func (r *Repo) RollbackBinding(ctx context.Context, key string, version int, updatedBy uint64) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: binding key is required", errs.ErrInvalid)
	}
	if version <= 0 {
		return fmt.Errorf("%w: version must be positive", errs.ErrInvalid)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := loadBinding(tx, key); err != nil {
			return err
		}
		var row model.Version
		if err := tx.Where("binding_key = ? AND version = ?", key, version).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("%w: binding %q version %d", errs.ErrNotFound, key, version)
			}
			return err
		}
		if err := tx.Model(&model.Binding{}).
			Where("`key` = ?", key).
			Updates(map[string]any{
				"active_version": version,
				"updated_by":     updatedBy,
				"updated_at":     time.Now(),
			}).Error; err != nil {
			return err
		}
		return bumpRevision(tx, true)
	})
}

func (r *Repo) ListVersions(ctx context.Context, key string) ([]model.Version, error) {
	rows := make([]model.Version, 0)
	err := r.db.WithContext(ctx).
		Where("binding_key = ?", key).
		Order("version ASC").
		Find(&rows).Error
	return rows, err
}

func (r *Repo) GetVersion(ctx context.Context, key string, version int) (*model.Version, error) {
	var row model.Version
	if err := r.db.WithContext(ctx).
		Where("binding_key = ? AND version = ?", key, version).
		First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: binding %q version %d", errs.ErrNotFound, key, version)
		}
		return nil, err
	}
	return &row, nil
}

// SyncRows reads a consistent snapshot for the Morse sync endpoint: the meta
// row, every binding with active_version > 0 (disabled included), and each
// binding's active version definition keyed by binding key.
func (r *Repo) SyncRows(ctx context.Context) (model.Meta, []model.Binding, map[string]model.Version, error) {
	var meta model.Meta
	bindings := make([]model.Binding, 0)
	versions := make(map[string]model.Version)

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&meta, 1).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("%w: alert binding meta row", errs.ErrNotFound)
			}
			return err
		}
		if err := tx.Where("active_version > ?", 0).
			Order("priority DESC, `key` ASC").
			Find(&bindings).Error; err != nil {
			return err
		}
		for _, binding := range bindings {
			var row model.Version
			if err := tx.Where("binding_key = ? AND version = ?", binding.Key, binding.ActiveVersion).
				First(&row).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return fmt.Errorf("%w: active version %d for binding %q", errs.ErrNotFound, binding.ActiveVersion, binding.Key)
				}
				return err
			}
			versions[binding.Key] = row
		}
		return nil
	})
	if err != nil {
		return model.Meta{}, nil, nil, err
	}
	return meta, bindings, versions, nil
}

func loadBinding(tx *gorm.DB, key string) (*model.Binding, error) {
	var row model.Binding
	if err := tx.Where("`key` = ?", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: binding %q", errs.ErrNotFound, key)
		}
		return nil, err
	}
	return &row, nil
}

// bumpRevision atomically increments the singleton meta revision and returns
// the row in the caller's transaction so state changes and the revision stay
// consistent.
func bumpRevision(tx *gorm.DB, initialized bool) error {
	updates := map[string]any{
		"revision":   gorm.Expr("revision + 1"),
		"updated_at": time.Now(),
	}
	if initialized {
		updates["initialized"] = true
	}
	result := tx.Model(&model.Meta{}).Where("id = ?", 1).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: alert binding meta row", errs.ErrNotFound)
	}
	return nil
}

func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint failed") ||
		strings.Contains(text, "duplicate entry") ||
		strings.Contains(text, "duplicated key")
}
