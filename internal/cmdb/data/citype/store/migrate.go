// Package store implements CMDB persistence for model definitions: CI types,
// attributes, their bindings and groupings, model-level relations, and the
// relation-type dictionary.
package store

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

var errNilDB = errors.New("cmdb citype store: nil db")

// Migrate registers the model-definition schema.
//
// It must run BEFORE the CI-side migrator in a fresh database only by
// convention, not by constraint: CMDB declares no database-level foreign keys,
// so there is no ordering dependency for AutoMigrate to satisfy.
//
// cantor bootstraps built-in rows here too (the relation-type dictionary, the
// seven IPAM/DCIM CI models, the built-in attribute set). Seeding is
// deliberately NOT part of Migrate: seeding writes business rows, and doing it
// inside a boot-time migration makes a partially seeded database
// indistinguishable from an edited one. It belongs in an explicit command.
func Migrate(db *gorm.DB) error {
	if db == nil {
		return errNilDB
	}
	if err := db.AutoMigrate(
		&citypemodel.RelationType{},
		&citypemodel.CITypeGroup{},
		&citypemodel.CITypeGroupItem{},
		&citypemodel.CIType{},
		&citypemodel.CITypeLayer{},
		&citypemodel.CITypeInheritance{},
		&citypemodel.CITypeRelation{},
		&citypemodel.Attribute{},
		&citypemodel.CITypeAttribute{},
		&citypemodel.CITypeAttributeGroup{},
		&citypemodel.CITypeAttributeGroupItem{},
		&citypemodel.CITypeUniqueConstraint{},
		&citypemodel.CITypeTrigger{},
		// Per-user preferences: what one person has subscribed to and how they
		// have arranged it. They carry a uid rather than a tenant, matching the
		// rest of CMDB.
		&citypemodel.PreferenceShowAttributes{},
		&citypemodel.PreferenceCITypeOrder{},
		&citypemodel.PreferenceTreeView{},
		&citypemodel.PreferenceAutoSubscriptionConfig{},
		// The service-tree definitions and saved searches. The definitions are
		// also READ by the resource-management service tree, which is why they
		// live in this package's schema rather than the resource one's.
		&citypemodel.PreferenceRelationView{},
		&citypemodel.PreferenceSearchOption{},
	); err != nil {
		return err
	}
	if err := backfillModelText(db); err != nil {
		return err
	}
	if err := backfillModelLayer(db); err != nil {
		return err
	}
	if err := backfillTypeLayers(db); err != nil {
		return err
	}
	if err := backfillBindingOwnership(db); err != nil {
		return err
	}
	if err := backfillCommonModelFields(db); err != nil {
		return err
	}
	if err := backfillDefaultMetaAttributes(db); err != nil {
		return err
	}
	if err := backfillAttributeGroups(db); err != nil {
		return err
	}
	if err := backfillRelationTypeSemantics(db); err != nil {
		return err
	}
	return backfillInverseRelationTypes(db)
}

// Match live rows by exact code in Go, even on case-insensitive MySQL
// collations. Never create types, modify an instance, or overwrite a user
// edit (including an explicit clear). UpdateColumns preserves updated_at.
func backfillModelText(db *gorm.DB) error {
	const missing = "deleted_at IS NULL AND (definition IS NULL OR description IS NULL)"
	var batch []citypemodel.CIType
	err := db.Model(&citypemodel.CIType{}).Select("id", "name").Where(missing).
		FindInBatches(&batch, 100, func(tx *gorm.DB, _ int) error {
			for _, ct := range batch {
				definition, description := citypebiz.ModelTextDefaults(ct.Name)
				if definition == "" {
					continue
				}
				if err := tx.Model(&citypemodel.CIType{}).
					Where("id = ? AND name = ?", ct.ID, ct.Name).Where(missing).
					UpdateColumns(map[string]any{
						"definition":  gorm.Expr("COALESCE(definition, ?)", definition),
						"description": gorm.Expr("COALESCE(description, ?)", description),
					}).Error; err != nil {
					return fmt.Errorf("model %d: %w", ct.ID, err)
				}
			}
			return nil
		}).Error
	if err != nil {
		return fmt.Errorf("cmdb citype: backfill model text: %w", err)
	}
	return nil
}

// backfillModelLayer fills the architectural layer for rows that predate the
// column. It only touches NULL values so an explicit empty string (clear) and
// every operator edit survive restarts.
func backfillModelLayer(db *gorm.DB) error {
	const missing = "deleted_at IS NULL AND layer IS NULL"
	var batch []citypemodel.CIType
	err := db.Model(&citypemodel.CIType{}).Select("id", "name").Where(missing).
		FindInBatches(&batch, 100, func(tx *gorm.DB, _ int) error {
			for _, ct := range batch {
				layer := citypebiz.ModelLayerDefault(ct.Name)
				if layer == "" {
					continue
				}
				if err := tx.Model(&citypemodel.CIType{}).
					Where("id = ? AND name = ?", ct.ID, ct.Name).Where(missing).
					UpdateColumns(map[string]any{"layer": layer}).Error; err != nil {
					return fmt.Errorf("model %d: %w", ct.ID, err)
				}
			}
			return nil
		}).Error
	if err != nil {
		return fmt.Errorf("cmdb citype: backfill model layer: %w", err)
	}
	return nil
}

// backfillBindingOwnership classifies bindings that predate the ownership
// column. It only fills unset values, so it is idempotent and never overwrites
// a policy an operator or a projection has already chosen.
func backfillBindingOwnership(db *gorm.DB) error {
	if err := db.Unscoped().Model(&citypemodel.CITypeAttribute{}).
		Where("ownership = ? OR ownership IS NULL", "").
		Update("ownership", citypemodel.OwnershipCurated).Error; err != nil {
		return fmt.Errorf("cmdb citype: backfill binding ownership: %w", err)
	}
	return nil
}

// backfillCommonModelFields binds uuid/code/name/alias to every active model
// that does not already see the field through its own or inherited bindings.
// It only adds missing bindings with the curated default and is idempotent.
func backfillCommonModelFields(db *gorm.DB) error {
	commonNames := []string{"uuid", "code", "name", "alias"}
	var attrs []citypemodel.Attribute
	if err := db.Where("name IN ?", commonNames).Find(&attrs).Error; err != nil {
		return fmt.Errorf("cmdb citype: load common attributes: %w", err)
	}
	attrIDs := make(map[string]model.ID, len(attrs))
	for _, attr := range attrs {
		// Liveness is delete_marker=0 (applied by the soft-delete scope).
		// Adopted legacy rows may retain an old deleted_at while still active.
		attrIDs[attr.Name] = attr.ID
	}
	orderedIDs := make([]model.ID, 0, len(commonNames))
	for _, name := range commonNames {
		if id := attrIDs[name]; id != 0 {
			orderedIDs = append(orderedIDs, id)
		}
	}
	if len(orderedIDs) == 0 {
		return nil
	}
	var types []citypemodel.CIType
	if err := db.Select("id", "name").Order("id").Find(&types).Error; err != nil {
		return fmt.Errorf("cmdb citype: load models for common fields: %w", err)
	}
	if len(types) == 0 {
		return nil
	}
	var edges []citypemodel.CITypeInheritance
	if err := db.Find(&edges).Error; err != nil {
		return fmt.Errorf("cmdb citype: load inheritance for common fields: %w", err)
	}
	parents := make(map[model.ID][]model.ID)
	for _, edge := range edges {
		parents[edge.ChildID] = append(parents[edge.ChildID], edge.ParentID)
	}
	var bindings []citypemodel.CITypeAttribute
	if err := db.Where("attr_id IN ?", orderedIDs).Find(&bindings).Error; err != nil {
		return fmt.Errorf("cmdb citype: load common bindings: %w", err)
	}
	direct := make(map[model.ID]map[model.ID]bool)
	for _, binding := range bindings {
		if direct[binding.TypeID] == nil {
			direct[binding.TypeID] = make(map[model.ID]bool)
		}
		direct[binding.TypeID][binding.AttrID] = true
	}
	effective := func(typeID model.ID) map[model.ID]bool {
		out := make(map[model.ID]bool)
		visited := make(map[model.ID]bool)
		queue := []model.ID{typeID}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			if visited[current] {
				continue
			}
			visited[current] = true
			for attrID := range direct[current] {
				out[attrID] = true
			}
			queue = append(queue, parents[current]...)
		}
		return out
	}
	owner := citypemodel.OwnershipCurated
	for _, ct := range types {
		seen := effective(ct.ID)
		missing := make([]model.ID, 0, len(orderedIDs))
		for _, attrID := range orderedIDs {
			if !seen[attrID] {
				missing = append(missing, attrID)
			}
		}
		if len(missing) == 0 {
			continue
		}
		for _, attrID := range missing {
			row := citypemodel.CITypeAttribute{
				TypeID:      ct.ID,
				AttrID:      attrID,
				IsRequired:  false,
				DefaultShow: true,
				Ownership:   owner,
			}
			if err := db.Create(&row).Error; err != nil {
				return fmt.Errorf("cmdb citype: bind common attribute %d to model %d: %w", attrID, ct.ID, err)
			}
		}
	}
	return nil
}

// The two vocabulary words whose CMDB storage direction is the INVERSE of the
// topocortex relation they map to.
//
// DO NOT FLIP THE EDGES. manage has 6 one2many rules and contain has 36; a flip
// would turn them into many2one, which the CMDB constraint model does not have.
// The ontology connector reverses the endpoints using this field instead.
func backfillInverseRelationTypes(db *gorm.DB) error {
	inverses := []struct{ name, inverse string }{
		{"contain", "PART_OF"},
		{"manage", "OWNED_BY"},
	}
	for _, seed := range inverses {
		// semantic_edited rows are CMDB-authored or operator-edited; an
		// operator clearing inverse_of must not be refilled on restart.
		if err := db.Model(&citypemodel.RelationType{}).
			Where("name = ? AND inverse_of = '' AND revision >= 1 AND semantic_edited = ?", seed.name, false).
			Update("inverse_of", seed.inverse).Error; err != nil {
			return fmt.Errorf("cmdb citype: backfill inverse for %q: %w", seed.name, err)
		}
		// Bump the revision only forward; a later ontology sync may already
		// have a higher revision.
		if err := db.Model(&citypemodel.RelationType{}).
			Where("name = ? AND inverse_of = ? AND revision < 2 AND semantic_edited = ?", seed.name, seed.inverse, false).
			Update("revision", 2).Error; err != nil {
			return fmt.Errorf("cmdb citype: bump revision for %q: %w", seed.name, err)
		}
	}
	return nil
}

// The first semantic values for the eight live vocabulary words.
//
// THIS IS A BACKFILL, NOT A SEED. It runs inside Migrate because the semantics
// columns are new and every existing row predates them; unlike seeding business
// rows, filling a column that has no value yet is a migration. It only touches
// rows whose category is empty, whose revision is zero and which were never
// written through CMDB (semantic_edited = false), so an operator edit is never
// overwritten. Clearing a field in the console sets semantic_edited and keeps
// the cleared value on the next restart.
func backfillRelationTypeSemantics(db *gorm.DB) error {
	type seed struct {
		name, category, direction, displayZH, displayEN, description, replacement string
		propagates, transitive, deprecated                                        bool
		weight                                                                    float64
	}
	seeds := []seed{
		{"contain", "structure", "src_to_dst", "包含", "Contains", "结构包含：整体由部分组成，不传播故障。", "", false, true, false, 0},
		{"deploy", "runtime", "dst_to_src", "部署", "Deploys", "部署：工作负载部署到宿主，宿主故障影响工作负载。", "", true, false, false, 1.0},
		{"install", "runtime", "dst_to_src", "安装", "Installs", "安装：已弃用，等价于运行于。", "RUNS_ON", true, false, true, 0.8},
		{"connect", "dependency", "bidirectional", "连接", "Connects", "连接：逻辑或物理连接，方向与语义待拆分。", "", true, false, false, 0.6},
		{"manage", "ownership", "src_to_dst", "管理", "Manages", "管理：人员或团队负责资源，不传播故障。", "", false, false, false, 0},
		{"bind", "ownership", "src_to_dst", "绑定", "Binds", "绑定：SLA/合同与服务的关联，不传播故障。", "", false, false, false, 0},
		{"depend", "dependency", "dst_to_src", "依赖", "Depends on", "依赖：源依赖目标，目标故障影响源。", "", true, false, false, 0.8},
		{"run", "runtime", "dst_to_src", "运行于", "Runs on", "运行于：工作负载运行在宿主上，宿主故障影响工作负载。", "", true, false, false, 1.0},
	}
	for _, s := range seeds {
		updates := map[string]any{
			"category":           s.category,
			"direction":          s.direction,
			"propagates_default": s.propagates,
			"weight_default":     s.weight,
			"transitive":         s.transitive,
			"display_name_zh":    s.displayZH,
			"display_name_en":    s.displayEN,
			"description":        s.description,
			"deprecated":         s.deprecated,
			"replacement":        s.replacement,
			"revision":           1,
		}
		if err := db.Model(&citypemodel.RelationType{}).
			Where("name = ? AND category = '' AND revision = 0 AND semantic_edited = ?", s.name, false).
			Updates(updates).Error; err != nil {
			return fmt.Errorf("cmdb citype: backfill relation type %q: %w", s.name, err)
		}
	}
	return nil
}
