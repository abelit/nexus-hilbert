package store

import (
	"fmt"
	"sort"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// backfillAttributeGroups gives every bound attribute of every live model a
// section and keeps 元信息 limited to the six governance attributes. Models with
// no sections receive the 基本信息/元信息 pair used by the biz and product
// models; models with existing sections keep their order and only gain
// memberships for ungrouped attributes. It is idempotent.
func backfillAttributeGroups(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var types []citypemodel.CIType
		if err := tx.Select("id", "name").Order("id").Find(&types).Error; err != nil {
			return fmt.Errorf("cmdb citype: load models for attribute groups: %w", err)
		}
		for _, ct := range types {
			var bindings []citypemodel.CITypeAttribute
			if err := tx.Where("type_id = ?", ct.ID).Find(&bindings).Error; err != nil {
				return fmt.Errorf("cmdb citype: load bindings of model %s: %w", ct.Name, err)
			}
			if len(bindings) == 0 {
				continue
			}
			sort.SliceStable(bindings, func(i, j int) bool {
				if bindings[i].Order != bindings[j].Order {
					return bindings[i].Order < bindings[j].Order
				}
				return bindings[i].ID < bindings[j].ID
			})
			attrIDs := make([]model.ID, 0, len(bindings))
			for _, binding := range bindings {
				attrIDs = append(attrIDs, binding.AttrID)
			}
			if err := ensureDefaultAttributeGroupMembershipTx(tx, ct.ID, attrIDs); err != nil {
				return fmt.Errorf("cmdb citype: backfill attribute groups of model %s: %w", ct.Name, err)
			}
		}
		return nil
	})
}

// ensureDefaultAttributeGroupMembershipTx enforces the section invariant for a
// model: every bound attribute belongs to a section, and 元信息 contains only
// the six governance attributes. Attributes wrongly placed in 元信息 are moved
// back to the primary section; an emptied 元信息 section is removed. It also
// adds each requested ungrouped attribute to 基本信息 or 元信息. Existing group
// order and unrelated memberships are left untouched.
func ensureDefaultAttributeGroupMembershipTx(tx *gorm.DB, typeID model.ID, attrIDs []model.ID) error {
	if typeID == 0 || len(attrIDs) == 0 {
		return nil
	}
	ids := make([]model.ID, 0, len(attrIDs))
	seenIDs := make(map[model.ID]bool, len(attrIDs))
	for _, id := range attrIDs {
		if id == 0 || seenIDs[id] {
			continue
		}
		seenIDs[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}

	var groups []citypemodel.CITypeAttributeGroup
	if err := tx.Where("type_id = ?", typeID).Find(&groups).Error; err != nil {
		return fmt.Errorf("load attribute groups of model %d: %w", typeID, err)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Order != groups[j].Order {
			return groups[i].Order < groups[j].Order
		}
		return groups[i].ID < groups[j].ID
	})
	groupIDs := make([]model.ID, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.ID)
	}
	itemsByGroup := make(map[model.ID][]citypemodel.CITypeAttributeGroupItem)
	grouped := make(map[model.ID]bool)
	nextItemOrder := make(map[model.ID]model.SmallInt)
	hasItems := make(map[model.ID]bool)
	if len(groupIDs) > 0 {
		var items []citypemodel.CITypeAttributeGroupItem
		if err := tx.Where("group_id IN ?", groupIDs).Find(&items).Error; err != nil {
			return fmt.Errorf("load attribute group items of model %d: %w", typeID, err)
		}
		for _, item := range items {
			itemsByGroup[item.GroupID] = append(itemsByGroup[item.GroupID], item)
			grouped[item.AttrID] = true
			if !hasItems[item.GroupID] || item.Order >= nextItemOrder[item.GroupID] {
				nextItemOrder[item.GroupID] = item.Order
				hasItems[item.GroupID] = true
			}
		}
		for groupID := range hasItems {
			nextItemOrder[groupID]++
		}
	}

	// Load names for the requested attributes and for every member of 元信息 so
	// the prohibited ones can be moved out.
	nameIDs := append([]model.ID{}, ids...)
	for _, group := range groups {
		if group.Name != citypebiz.AttributeGroupMeta {
			continue
		}
		for _, item := range itemsByGroup[group.ID] {
			nameIDs = append(nameIDs, item.AttrID)
		}
	}
	var attrs []citypemodel.Attribute
	if err := tx.Where("id IN ?", nameIDs).Find(&attrs).Error; err != nil {
		return fmt.Errorf("load attributes: %w", err)
	}
	namesByID := make(map[model.ID]string, len(attrs))
	for _, attr := range attrs {
		namesByID[attr.ID] = attr.Name
	}

	groupIDByName := func(name string) model.ID {
		for _, group := range groups {
			if group.Name == name {
				return group.ID
			}
		}
		return 0
	}
	nextGroupOrder := func() model.SmallInt {
		if len(groups) == 0 {
			return 0
		}
		maxOrder := groups[0].Order
		for _, group := range groups[1:] {
			if group.Order > maxOrder {
				maxOrder = group.Order
			}
		}
		return maxOrder + 1
	}
	createGroup := func(name string, order model.SmallInt) (model.ID, error) {
		group := citypemodel.CITypeAttributeGroup{Name: name, TypeID: typeID, Order: order}
		if err := tx.Create(&group).Error; err != nil {
			return 0, fmt.Errorf("create attribute group %q: %w", name, err)
		}
		groups = append(groups, group)
		return group.ID, nil
	}
	appendItems := func(groupID model.ID, pending []model.ID) error {
		order := nextItemOrder[groupID]
		for _, attrID := range pending {
			row := citypemodel.CITypeAttributeGroupItem{GroupID: groupID, AttrID: attrID, Order: order}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("add attribute %d to group %d: %w", attrID, groupID, err)
			}
			order++
		}
		nextItemOrder[groupID] = order
		return nil
	}

	// --- move prohibited members out of 元信息 ---
	var misplaced []citypemodel.CITypeAttributeGroupItem
	removedByGroup := make(map[model.ID]int)
	for _, group := range groups {
		if group.Name != citypebiz.AttributeGroupMeta {
			continue
		}
		for _, item := range itemsByGroup[group.ID] {
			name, ok := namesByID[item.AttrID]
			if !ok {
				// Attribute is gone; the read path already ignores dangling items.
				continue
			}
			if !citypebiz.IsMetaAttributeName(name) {
				misplaced = append(misplaced, item)
				removedByGroup[group.ID]++
			}
		}
	}
	if len(misplaced) > 0 {
		basicID := groupIDByName(citypebiz.AttributeGroupBasic)
		if basicID == 0 {
			for _, group := range groups {
				if group.Name != citypebiz.AttributeGroupMeta {
					basicID = group.ID
					break
				}
			}
		}
		if basicID == 0 {
			order := model.SmallInt(0)
			if len(groups) > 0 {
				minOrder := groups[0].Order
				for _, group := range groups[1:] {
					if group.Order < minOrder {
						minOrder = group.Order
					}
				}
				if minOrder > 0 {
					order = minOrder - 1
				}
			}
			created, err := createGroup(citypebiz.AttributeGroupBasic, order)
			if err != nil {
				return err
			}
			basicID = created
		}

		inBasic := make(map[model.ID]bool)
		for _, item := range itemsByGroup[basicID] {
			inBasic[item.AttrID] = true
		}
		inOther := make(map[model.ID]bool)
		for _, group := range groups {
			if group.ID == basicID || group.Name == citypebiz.AttributeGroupMeta {
				continue
			}
			for _, item := range itemsByGroup[group.ID] {
				inOther[item.AttrID] = true
			}
		}
		removedItemIDs := make(map[model.ID]bool, len(misplaced))
		for _, item := range misplaced {
			removedItemIDs[item.ID] = true
			if err := tx.Delete(&citypemodel.CITypeAttributeGroupItem{}, item.ID).Error; err != nil {
				return fmt.Errorf("remove attribute %d from %s: %w", item.AttrID, citypebiz.AttributeGroupMeta, err)
			}
		}
		toMove := make([]model.ID, 0, len(misplaced))
		seenMove := make(map[model.ID]bool)
		for _, item := range misplaced {
			if inBasic[item.AttrID] || inOther[item.AttrID] || seenMove[item.AttrID] {
				continue
			}
			seenMove[item.AttrID] = true
			toMove = append(toMove, item.AttrID)
		}
		if err := appendItems(basicID, toMove); err != nil {
			return err
		}

		kept := make([]citypemodel.CITypeAttributeGroup, 0, len(groups))
		for _, group := range groups {
			if group.Name != citypebiz.AttributeGroupMeta || removedByGroup[group.ID] == 0 {
				kept = append(kept, group)
				continue
			}
			var remaining []citypemodel.CITypeAttributeGroupItem
			for _, item := range itemsByGroup[group.ID] {
				if !removedItemIDs[item.ID] {
					remaining = append(remaining, item)
				}
			}
			if len(remaining) == 0 {
				if err := tx.Delete(&citypemodel.CITypeAttributeGroup{}, group.ID).Error; err != nil {
					return fmt.Errorf("delete empty %s group %d: %w", citypebiz.AttributeGroupMeta, group.ID, err)
				}
				delete(nextItemOrder, group.ID)
				continue
			}
			sort.SliceStable(remaining, func(i, j int) bool {
				if remaining[i].Order != remaining[j].Order {
					return remaining[i].Order < remaining[j].Order
				}
				return remaining[i].ID < remaining[j].ID
			})
			for index, item := range remaining {
				order := model.SmallInt(index)
				if item.Order == order {
					continue
				}
				if err := tx.Model(&citypemodel.CITypeAttributeGroupItem{}).Where("id = ?", item.ID).
					Update("order", order).Error; err != nil {
					return fmt.Errorf("renumber %s item %d: %w", citypebiz.AttributeGroupMeta, item.ID, err)
				}
			}
			nextItemOrder[group.ID] = model.SmallInt(len(remaining))
			kept = append(kept, group)
		}
		groups = kept
	}

	var basicPending, metaPending []model.ID
	for _, id := range ids {
		name, ok := namesByID[id]
		if !ok || grouped[id] {
			continue
		}
		if citypebiz.IsMetaAttributeName(name) {
			metaPending = append(metaPending, id)
		} else {
			basicPending = append(basicPending, id)
		}
	}
	if len(basicPending) == 0 && len(metaPending) == 0 {
		return nil
	}

	var basicGroupID, metaGroupID model.ID
	if len(basicPending) > 0 {
		basicGroupID = groupIDByName(citypebiz.AttributeGroupBasic)
		if basicGroupID == 0 {
			if len(groups) > 0 {
				// Preserve a legacy model's primary section rather than adding a
				// parallel 基本信息 section next to 默认/概览/运维.
				basicGroupID = groups[0].ID
			} else {
				created, err := createGroup(citypebiz.AttributeGroupBasic, 0)
				if err != nil {
					return err
				}
				basicGroupID = created
			}
		}
	}
	if len(metaPending) > 0 {
		metaGroupID = groupIDByName(citypebiz.AttributeGroupMeta)
		if metaGroupID == 0 {
			created, err := createGroup(citypebiz.AttributeGroupMeta, nextGroupOrder())
			if err != nil {
				return err
			}
			metaGroupID = created
		}
	}

	if len(basicPending) > 0 {
		if err := appendItems(basicGroupID, basicPending); err != nil {
			return err
		}
	}
	if len(metaPending) > 0 {
		if err := appendItems(metaGroupID, metaPending); err != nil {
			return err
		}
	}
	return nil
}
