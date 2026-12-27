package store

import (
	"fmt"
	"sort"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// backfillDefaultMetaAttributes binds the six standard metadata attributes to
// every live model that does not see them through its own or inherited
// bindings, then groups them under 元信息. It works from inheritance roots down,
// so a child model inherits fields added to its parent instead of carrying a
// duplicate shadowing binding. Existing bindings are left untouched and the
// operation is idempotent.
func backfillDefaultMetaAttributes(db *gorm.DB) error {
	names := citypebiz.MetaAttributeNames()
	var attrs []citypemodel.Attribute
	if err := db.Where("name IN ?", names).Find(&attrs).Error; err != nil {
		return fmt.Errorf("cmdb citype: load standard meta attributes: %w", err)
	}
	if len(attrs) != len(names) {
		// A fresh or trimmed database may not have this dictionary yet.
		return nil
	}
	byName := make(map[string]citypemodel.Attribute, len(attrs))
	for _, attr := range attrs {
		byName[attr.Name] = attr
	}
	ids := make([]model.ID, 0, len(names))
	for _, name := range names {
		attr, ok := byName[name]
		if !ok {
			return nil
		}
		ids = append(ids, attr.ID)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var types []citypemodel.CIType
		if err := tx.Select("id", "name").Order("id").Find(&types).Error; err != nil {
			return fmt.Errorf("cmdb citype: load models for standard meta fields: %w", err)
		}
		if len(types) == 0 {
			return nil
		}
		var edges []citypemodel.CITypeInheritance
		if err := tx.Find(&edges).Error; err != nil {
			return fmt.Errorf("cmdb citype: load inheritance for standard meta fields: %w", err)
		}
		parents := make(map[model.ID][]model.ID)
		children := make(map[model.ID][]model.ID)
		indegree := make(map[model.ID]int, len(types))
		for _, ct := range types {
			indegree[ct.ID] = 0
		}
		for _, edge := range edges {
			parents[edge.ChildID] = append(parents[edge.ChildID], edge.ParentID)
			children[edge.ParentID] = append(children[edge.ParentID], edge.ChildID)
			indegree[edge.ChildID]++
		}
		queue := make([]model.ID, 0, len(types))
		for _, ct := range types {
			if indegree[ct.ID] == 0 {
				queue = append(queue, ct.ID)
			}
		}
		sort.Slice(queue, func(i, j int) bool { return queue[i] < queue[j] })
		order := make([]model.ID, 0, len(types))
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			order = append(order, current)
			for _, child := range children[current] {
				indegree[child]--
				if indegree[child] == 0 {
					queue = append(queue, child)
				}
			}
			sort.Slice(queue, func(i, j int) bool { return queue[i] < queue[j] })
		}
		if len(order) < len(types) {
			// Defensive: a malformed inheritance cycle must not skip models.
			seen := make(map[model.ID]bool, len(order))
			for _, id := range order {
				seen[id] = true
			}
			for _, ct := range types {
				if !seen[ct.ID] {
					order = append(order, ct.ID)
				}
			}
		}

		var bindings []citypemodel.CITypeAttribute
		if err := tx.Where("attr_id IN ?", ids).Find(&bindings).Error; err != nil {
			return fmt.Errorf("cmdb citype: load standard meta bindings: %w", err)
		}
		own := make(map[model.ID]map[model.ID]bool)
		for _, binding := range bindings {
			if own[binding.TypeID] == nil {
				own[binding.TypeID] = make(map[model.ID]bool)
			}
			own[binding.TypeID][binding.AttrID] = true
		}
		effective := make(map[model.ID]map[model.ID]bool, len(types))
		namesByID := make(map[model.ID]string, len(types))
		for _, ct := range types {
			namesByID[ct.ID] = ct.Name
		}
		owner := citypemodel.OwnershipCurated
		for _, typeID := range order {
			eff := make(map[model.ID]bool)
			for attrID := range own[typeID] {
				eff[attrID] = true
			}
			for _, parentID := range parents[typeID] {
				for attrID := range effective[parentID] {
					eff[attrID] = true
				}
			}
			missing := make([]model.ID, 0, len(ids))
			for _, attrID := range ids {
				if !eff[attrID] {
					missing = append(missing, attrID)
				}
			}
			if len(missing) > 0 {
				if own[typeID] == nil {
					own[typeID] = make(map[model.ID]bool)
				}
				for _, attrID := range missing {
					row := citypemodel.CITypeAttribute{
						TypeID:      typeID,
						AttrID:      attrID,
						IsRequired:  false,
						DefaultShow: true,
						Ownership:   owner,
					}
					if err := tx.Create(&row).Error; err != nil {
						return fmt.Errorf("cmdb citype: bind standard meta attribute %d to model %s: %w", attrID, namesByID[typeID], err)
					}
					own[typeID][attrID] = true
					eff[attrID] = true
				}
				if err := ensureDefaultAttributeGroupMembershipTx(tx, typeID, ids); err != nil {
					return fmt.Errorf("cmdb citype: group standard meta attributes of model %s: %w", namesByID[typeID], err)
				}
			}
			effective[typeID] = eff
		}
		return nil
	})
}
