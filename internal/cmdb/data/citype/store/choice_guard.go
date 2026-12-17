package store

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

// ensureChoiceValuesNotInUse refuses a choice-list update that removes or
// renames a value still present on a live instance. Label-only changes keep the
// same value keys and pass; adding choices passes. The caller runs this inside
// the same transaction as the choice-table replacement so a refusal cannot
// leave half the update applied.
func ensureChoiceValuesNotInUse(ctx context.Context, tx *gorm.DB, attr citypemodel.Attribute, next []citypebiz.ChoiceValue) error {
	vt := value.ValueType(attr.ValueType)
	choiceTable, ok := vt.ChoiceTable()
	if !ok {
		return nil
	}
	oldByAttr, err := choiceValuesFromDB(ctx, tx, choiceTable, []model.ID{attr.ID})
	if err != nil {
		return err
	}
	nextKeys := make(map[string]bool, len(next))
	for _, c := range next {
		key, err := value.CanonicalKey(vt, c.Value)
		if err != nil {
			return fmt.Errorf("%w: %v", citypebiz.ErrAttributeChoiceValueInvalid, err)
		}
		if key != "" {
			nextKeys[key] = true
		}
	}
	var removed []citypebiz.ChoiceValue
	removedKeys := make(map[string]bool)
	for _, c := range oldByAttr[attr.ID] {
		key, err := value.CanonicalKey(vt, c.Value)
		if err != nil || key == "" || nextKeys[key] {
			continue
		}
		if !removedKeys[key] {
			removed = append(removed, c)
			removedKeys[key] = true
		}
	}
	if len(removed) == 0 {
		return nil
	}
	live, err := liveAttributeValueKeys(tx, attr)
	if err != nil {
		return err
	}
	for _, c := range removed {
		key, _ := value.CanonicalKey(vt, c.Value)
		if n := live[key]; n > 0 {
			return fmt.Errorf("%w: choice value %q is still used by %d instance value(s)",
				citypebiz.ErrAttributeChoiceValueInUse, c.Value, n)
		}
	}
	return nil
}

// liveAttributeValueKeys counts live stored values of one attribute by their
// canonical key, so a metadata update can compare them against the choice list
// without depending on the storage table.
func liveAttributeValueKeys(tx *gorm.DB, attr citypemodel.Attribute) (map[string]int, error) {
	table, err := tableFor(attr)
	if err != nil {
		return nil, err
	}
	vt := value.ValueType(attr.ValueType)
	keys := map[string]int{}
	add := func(raw any) {
		key, err := value.CanonicalKey(vt, raw)
		if err == nil && key != "" {
			keys[key]++
		}
	}
	switch table {
	case value.TableIndexTexts:
		var rows []value.ValueIndexText
		if err := tx.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb attribute: read indexed text values: %w", err)
		}
		for _, row := range rows {
			add(row.Value)
		}
	case value.TableTexts:
		var rows []value.ValueText
		if err := tx.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb attribute: read text values: %w", err)
		}
		for _, row := range rows {
			add(row.Value)
		}
	case value.TableIndexIntegers:
		var rows []value.ValueIndexInt
		if err := tx.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb attribute: read integer values: %w", err)
		}
		for _, row := range rows {
			add(int32(row.Value))
		}
	case value.TableIndexFloats:
		var rows []value.ValueIndexFloat
		if err := tx.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb attribute: read float values: %w", err)
		}
		for _, row := range rows {
			add(row.Value)
		}
	case value.TableIndexDateTime:
		var rows []value.ValueIndexDateTime
		if err := tx.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb attribute: read datetime values: %w", err)
		}
		for _, row := range rows {
			add(row.Value)
		}
	default:
		return nil, fmt.Errorf("cmdb attribute: unsupported value table %s for choice attribute", table)
	}
	return keys, nil
}
