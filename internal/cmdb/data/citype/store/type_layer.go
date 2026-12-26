package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

var _ citypebiz.TypeLayerStore = (*Repo)(nil)

func (r *Repo) ListTypeLayers(ctx context.Context) ([]citypemodel.CITypeLayer, error) {
	var rows []citypemodel.CITypeLayer
	if err := r.db.WithContext(ctx).Where("delete_marker = 0").
		Order("`order` ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci type layer: list: %w", err)
	}
	return rows, nil
}

func (r *Repo) GetTypeLayer(ctx context.Context, code string) (*citypemodel.CITypeLayer, error) {
	var row citypemodel.CITypeLayer
	err := r.db.WithContext(ctx).Where("code = ? AND delete_marker = 0", strings.ToUpper(strings.TrimSpace(code))).
		Order("id ASC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cmdb ci type layer: get %q: %w", code, err)
	}
	return &row, nil
}

func (r *Repo) CreateTypeLayer(ctx context.Context, layer citypemodel.CITypeLayer) (*citypemodel.CITypeLayer, error) {
	if err := r.db.WithContext(ctx).Create(&layer).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci type layer: create %s: %w", layer.Code, err)
	}
	return &layer, nil
}

func (r *Repo) UpdateTypeLayer(ctx context.Context, layer citypemodel.CITypeLayer) error {
	res := r.db.WithContext(ctx).Model(&citypemodel.CITypeLayer{}).
		Where("code = ? AND delete_marker = 0", layer.Code).
		Updates(map[string]any{
			"name":       layer.Name,
			"name_en":    layer.NameEn,
			"color":      layer.Color,
			"dark_color": layer.DarkColor,
		})
	if res.Error != nil {
		return fmt.Errorf("cmdb ci type layer: update %s: %w", layer.Code, res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: layer %s", errs.ErrNotFound, layer.Code)
	}
	return nil
}

func (r *Repo) DeleteTypeLayer(ctx context.Context, code string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("code = ? AND delete_marker = 0", code).Delete(&citypemodel.CITypeLayer{})
		if res.Error != nil {
			return fmt.Errorf("cmdb ci type layer: delete %s: %w", code, res.Error)
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("%w: layer %s", errs.ErrNotFound, code)
		}
		return nil
	})
}

func (r *Repo) ReorderTypeLayers(ctx context.Context, codes []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, code := range codes {
			order := int64((i + 1) * 10)
			if order > 32767 {
				return fmt.Errorf("%w: layer order overflow", errs.ErrInvalid)
			}
			res := tx.Model(&citypemodel.CITypeLayer{}).
				Where("code = ? AND delete_marker = 0", code).
				Update("order", model.SmallInt(order))
			if res.Error != nil {
				return fmt.Errorf("cmdb ci type layer: reorder %s: %w", code, res.Error)
			}
			if res.RowsAffected == 0 {
				return fmt.Errorf("%w: layer %s", errs.ErrNotFound, code)
			}
		}
		return nil
	})
}

func (r *Repo) CountModelsByLayer(ctx context.Context, code string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&citypemodel.CIType{}).
		Where("layer = ? AND delete_marker = 0 AND deleted_at IS NULL", code).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("cmdb ci type layer: count models for %s: %w", code, err)
	}
	return count, nil
}

// backfillTypeLayers seeds the built-in layer definitions on a fresh schema and
// makes sure every layer already referenced by a model has a definition. It
// never overwrites operator edits and never resurrects a deleted layer unless
// the whole table predates the feature (no rows at all, including deleted).
func backfillTypeLayers(db *gorm.DB) error {
	var total int64
	if err := db.Unscoped().Model(&citypemodel.CITypeLayer{}).Count(&total).Error; err != nil {
		return fmt.Errorf("cmdb citype: count type layers: %w", err)
	}
	if total == 0 {
		for _, def := range citypebiz.DefaultTypeLayers() {
			row := citypemodel.CITypeLayer{
				Code: def.Code, Name: def.Name, NameEn: def.NameEn,
				Color: def.Color, DarkColor: def.DarkColor, Order: model.SmallInt(def.Order),
			}
			if err := db.Create(&row).Error; err != nil {
				return fmt.Errorf("cmdb citype: seed type layer %s: %w", def.Code, err)
			}
		}
	}
	var layers []citypemodel.CITypeLayer
	if err := db.Where("delete_marker = 0").Find(&layers).Error; err != nil {
		return fmt.Errorf("cmdb citype: load type layers: %w", err)
	}
	defined := make(map[string]bool, len(layers))
	maxOrder := 0
	for _, layer := range layers {
		defined[layer.Code] = true
		if int(layer.Order) > maxOrder {
			maxOrder = int(layer.Order)
		}
	}
	var used []string
	if err := db.Model(&citypemodel.CIType{}).
		Where("deleted_at IS NULL AND layer IS NOT NULL AND layer <> ''").
		Distinct().Pluck("layer", &used).Error; err != nil {
		return fmt.Errorf("cmdb citype: list used layers: %w", err)
	}
	defaults := map[string]citypebiz.TypeLayerDefault{}
	for _, def := range citypebiz.DefaultTypeLayers() {
		defaults[def.Code] = def
	}
	for _, raw := range used {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code == "" || defined[code] {
			continue
		}
		def, ok := defaults[code]
		if !ok {
			def = citypebiz.TypeLayerDefault{Code: code, Name: code, NameEn: code, Color: "#64748B", DarkColor: "#94A3B8"}
		}
		maxOrder += 10
		if maxOrder > 32767 {
			return fmt.Errorf("cmdb citype: layer order overflow")
		}
		row := citypemodel.CITypeLayer{
			Code: code, Name: def.Name, NameEn: def.NameEn,
			Color: def.Color, DarkColor: def.DarkColor, Order: model.SmallInt(maxOrder),
		}
		if err := db.Create(&row).Error; err != nil {
			return fmt.Errorf("cmdb citype: backfill type layer %s: %w", code, err)
		}
		defined[code] = true
	}
	return nil
}
