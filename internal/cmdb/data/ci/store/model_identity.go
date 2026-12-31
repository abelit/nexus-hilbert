package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// ModelIdentityItem reports one model's identity/display attribute change.
type ModelIdentityItem struct {
	Model           string `json:"model"`
	PreviousUnique  string `json:"previous_unique,omitempty"`
	PreviousShow    string `json:"previous_show,omitempty"`
	UniqueChanged   bool   `json:"unique_changed"`
	ShowChanged     bool   `json:"show_changed"`
	CIs             int    `json:"cis"`
	UUIDsBackfilled int    `json:"uuids_backfilled"`
	NamesBackfilled int    `json:"names_backfilled"`
	Skipped         int    `json:"skipped"`
}

// ModelIdentityReport is the operator-facing result of normalizing every
// active model to uuid as its identifying attribute and name as its display
// attribute.
type ModelIdentityReport struct {
	DryRun        bool                `json:"dry_run"`
	ModelsChecked int                 `json:"models_checked"`
	ModelsUpdated int                 `json:"models_updated"`
	UniqueChanged int                 `json:"unique_changed"`
	ShowChanged   int                 `json:"show_changed"`
	TotalUUIDs    int                 `json:"total_uuids"`
	TotalNames    int                 `json:"total_names"`
	TotalSkipped  int                 `json:"total_skipped"`
	Models        []ModelIdentityItem `json:"models"`
}

var errModelIdentityDryRun = errors.New("model identity dry run rollback")

type modelIdentityAttr struct {
	Attribute citypemodel.Attribute
	Binding   citypemodel.CITypeAttribute
	Spec      cibiz.AttributeSpec
}

type modelIdentityMeta struct {
	Type   citypemodel.CIType
	ByName map[string]modelIdentityAttr
	ByID   map[model.ID]modelIdentityAttr
	Specs  map[model.ID]cibiz.AttributeSpec
}

// NormalizeModelIdentity makes uuid the identifying attribute and name the
// display attribute of every active CI model. Before each model's unique_id is
// switched, existing instances receive a deterministic uuid derived from their
// previous identifying value (a valid UUID is kept as-is) and a non-empty name
// derived from the previous display or identifying value. The command is
// idempotent: a second run reports no changes.
func NormalizeModelIdentity(ctx context.Context, db *gorm.DB, dryRun bool) (*ModelIdentityReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	report := &ModelIdentityReport{DryRun: dryRun, Models: []ModelIdentityItem{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		metas, uuidAttr, nameAttr, err := loadModelIdentityMetas(tx)
		if err != nil {
			return err
		}
		for _, meta := range metas {
			item, changed, err := normalizeModelIdentityTx(ctx, tx, meta, uuidAttr, nameAttr, dryRun)
			if err != nil {
				return err
			}
			if !changed {
				continue
			}
			report.Models = append(report.Models, item)
			report.ModelsUpdated++
			if item.UniqueChanged {
				report.UniqueChanged++
			}
			if item.ShowChanged {
				report.ShowChanged++
			}
			report.TotalUUIDs += item.UUIDsBackfilled
			report.TotalNames += item.NamesBackfilled
			report.TotalSkipped += item.Skipped
		}
		report.ModelsChecked = len(metas)
		if dryRun {
			return errModelIdentityDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errModelIdentityDryRun) {
		return nil, err
	}
	return report, nil
}

func normalizeModelIdentityTx(ctx context.Context, tx *gorm.DB, meta *modelIdentityMeta, uuidAttr, nameAttr citypemodel.Attribute, dryRun bool) (ModelIdentityItem, bool, error) {
	item := ModelIdentityItem{Model: meta.Type.Name}
	oldUnique, ok := meta.ByID[meta.Type.UniqueID]
	if !ok {
		return item, false, fmt.Errorf("cmdb model identity: %s unique attribute %d is not bound", meta.Type.Name, meta.Type.UniqueID)
	}
	item.PreviousUnique = oldUnique.Attribute.Name
	if meta.Type.ShowID != nil {
		if oldShow, ok := meta.ByID[*meta.Type.ShowID]; ok {
			item.PreviousShow = oldShow.Attribute.Name
		}
	}
	item.UniqueChanged = meta.Type.UniqueID != uuidAttr.ID
	item.ShowChanged = meta.Type.ShowID == nil || *meta.Type.ShowID != nameAttr.ID

	cis, err := loadCIsByType(tx, meta.Type.ID)
	if err != nil {
		return item, false, err
	}
	item.CIs = len(cis)
	ids := make([]model.ID, 0, len(cis))
	for _, ci := range cis {
		ids = append(ids, ci.ID)
	}
	rowsByCI, err := (&Repo{db: tx}).ValueRowsForCIs(ctx, ids)
	if err != nil {
		return item, false, err
	}
	for _, ci := range cis {
		rows := rowsByCI[ci.ID]
		currentUUID := strings.TrimSpace(rowsText(rows, uuidAttr.ID))
		currentName := strings.TrimSpace(rowsText(rows, nameAttr.ID))
		oldUniqueValue := strings.TrimSpace(rowsText(rows, meta.Type.UniqueID))

		updates := map[model.ID]any{}
		if currentUUID == "" {
			seed := oldUniqueValue
			if seed == "" && meta.Type.UniqueID == uuidAttr.ID {
				seed = currentName
			}
			if seed != "" {
				updates[uuidAttr.ID] = cibiz.DeterministicUUID(meta.Type.Name, seed)
				item.UUIDsBackfilled++
			} else {
				item.Skipped++
			}
		}
		if currentName == "" {
			seed := ""
			if meta.Type.ShowID != nil && *meta.Type.ShowID != nameAttr.ID {
				if oldShow, ok := meta.ByID[*meta.Type.ShowID]; ok {
					seed = strings.TrimSpace(rowsText(rows, oldShow.Attribute.ID))
				}
			}
			if seed == "" {
				seed = oldUniqueValue
			}
			if seed == "" && meta.Type.UniqueID == uuidAttr.ID {
				seed = currentUUID
			}
			if seed != "" {
				updates[nameAttr.ID] = seed
				item.NamesBackfilled++
			}
		}
		if len(updates) == 0 {
			continue
		}
		uniqueValue := oldUniqueValue
		if meta.Type.UniqueID == uuidAttr.ID {
			if generated, ok := updates[uuidAttr.ID]; ok {
				uniqueValue = fmt.Sprint(generated)
			} else {
				uniqueValue = currentUUID
			}
		}
		if uniqueValue == "" {
			item.Skipped++
			continue
		}
		if dryRun {
			continue
		}
		if _, err := writeCITx(tx, cibiz.WriteSpec{
			TypeRef:      meta.Type.Name,
			TypeID:       meta.Type.ID,
			UniqueAttrID: meta.Type.UniqueID,
			UniqueValue:  uniqueValue,
			ValidatingID: ci.ID,
			Policy:       cibiz.ExistReplace,
			Specs:        meta.Specs,
			Values:       updates,
			Audit: cibiz.AuditInfo{
				Origin: "model_identity",
				Reason: "normalize identity uuid and name",
			},
		}); err != nil {
			return item, false, fmt.Errorf("cmdb model identity: update %s CI %d: %w", meta.Type.Name, ci.ID, err)
		}
	}

	if item.UniqueChanged || item.ShowChanged {
		if !dryRun {
			updates := map[string]any{}
			if item.UniqueChanged {
				updates["unique_id"] = uuidAttr.ID
			}
			if item.ShowChanged {
				updates["show_id"] = nameAttr.ID
			}
			if err := tx.Model(&citypemodel.CIType{}).
				Where("id = ? AND name = ?", meta.Type.ID, meta.Type.Name).
				UpdateColumns(updates).Error; err != nil {
				return item, false, fmt.Errorf("cmdb model identity: update %s identity: %w", meta.Type.Name, err)
			}
		}
		return item, true, nil
	}
	return item, item.UUIDsBackfilled > 0 || item.NamesBackfilled > 0 || item.Skipped > 0, nil
}

func loadModelIdentityMetas(db *gorm.DB) ([]*modelIdentityMeta, citypemodel.Attribute, citypemodel.Attribute, error) {
	var types []citypemodel.CIType
	if err := db.Unscoped().Where("delete_marker = 0").Order("id").Find(&types).Error; err != nil {
		return nil, citypemodel.Attribute{}, citypemodel.Attribute{}, fmt.Errorf("cmdb model identity: load models: %w", err)
	}
	var uuidAttr, nameAttr citypemodel.Attribute
	if err := db.Unscoped().Where("delete_marker = 0 AND name = ?", "uuid").Order("id").First(&uuidAttr).Error; err != nil {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: uuid attribute: %w", err)
	}
	if err := db.Unscoped().Where("delete_marker = 0 AND name = ?", "name").Order("id").First(&nameAttr).Error; err != nil {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: name attribute: %w", err)
	}
	if uuidAttr.ValueType != string(valuemodel.TypeText) || !uuidAttr.IsUnique || !uuidAttr.IsIndex ||
		uuidAttr.IsList || uuidAttr.IsPassword || uuidAttr.IsFile || uuidAttr.IsLink || uuidAttr.IsReference ||
		uuidAttr.IsComputed || uuidAttr.IsBool || uuidAttr.IsDynamic {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: uuid attribute %d is not a unique indexed text attribute", uuidAttr.ID)
	}
	if nameAttr.ValueType != string(valuemodel.TypeText) || nameAttr.IsList || nameAttr.IsPassword ||
		nameAttr.IsFile || nameAttr.IsLink || nameAttr.IsReference || nameAttr.IsComputed || nameAttr.IsBool || nameAttr.IsDynamic {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: name attribute %d is not a plain text attribute", nameAttr.ID)
	}
	if len(types) == 0 {
		return nil, uuidAttr, nameAttr, nil
	}
	var edges []citypemodel.CITypeInheritance
	if err := db.Unscoped().Where("delete_marker = 0").Find(&edges).Error; err != nil {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: load inheritance: %w", err)
	}
	parents := make(map[model.ID][]model.ID, len(edges))
	for _, edge := range edges {
		parents[edge.ChildID] = append(parents[edge.ChildID], edge.ParentID)
	}
	typeIDs := make([]model.ID, 0, len(types))
	for _, ct := range types {
		typeIDs = append(typeIDs, ct.ID)
	}
	var bindings []citypemodel.CITypeAttribute
	if err := db.Unscoped().Where("delete_marker = 0 AND type_id IN ?", typeIDs).Find(&bindings).Error; err != nil {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: load bindings: %w", err)
	}
	bindingsByType := make(map[model.ID][]citypemodel.CITypeAttribute, len(typeIDs))
	attrIDs := make([]model.ID, 0, len(bindings)+2)
	for _, b := range bindings {
		bindingsByType[b.TypeID] = append(bindingsByType[b.TypeID], b)
		attrIDs = append(attrIDs, b.AttrID)
	}
	attrIDs = append(attrIDs, uuidAttr.ID, nameAttr.ID)
	var attrs []citypemodel.Attribute
	if err := db.Unscoped().Where("delete_marker = 0 AND id IN ?", uniqueIDs(attrIDs)).Find(&attrs).Error; err != nil {
		return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: load attributes: %w", err)
	}
	attrsByID := make(map[model.ID]citypemodel.Attribute, len(attrs))
	for _, a := range attrs {
		attrsByID[a.ID] = a
	}
	metas := make([]*modelIdentityMeta, 0, len(types))
	for _, ct := range types {
		meta := &modelIdentityMeta{
			Type:   ct,
			ByName: map[string]modelIdentityAttr{},
			ByID:   map[model.ID]modelIdentityAttr{},
			Specs:  map[model.ID]cibiz.AttributeSpec{},
		}
		seenType := map[model.ID]bool{}
		queue := []model.ID{ct.ID}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			if seenType[current] {
				continue
			}
			seenType[current] = true
			for _, b := range bindingsByType[current] {
				if _, exists := meta.ByID[b.AttrID]; exists {
					continue
				}
				a, ok := attrsByID[b.AttrID]
				if !ok {
					continue
				}
				spec := cibiz.AttributeSpec{
					ID:         a.ID,
					Name:       a.Name,
					Alias:      a.Alias,
					ValueType:  valuemodel.ValueType(a.ValueType),
					IsList:     a.IsList,
					IsIndex:    a.IsIndex,
					IsUnique:   a.IsUnique,
					IsRequired: b.IsRequired,
					IsDynamic:  a.IsDynamic,
					Ownership:  b.Ownership,
					IsPassword: a.IsPassword,
					IsLink:     a.IsLink,
					IsFile:     a.IsFile,
					IsChoice:   a.IsChoice,
				}
				entry := modelIdentityAttr{Attribute: a, Binding: b, Spec: spec}
				meta.ByID[a.ID] = entry
				meta.ByName[a.Name] = entry
				meta.Specs[a.ID] = spec
			}
			queue = append(queue, parents[current]...)
		}
		for _, attr := range []citypemodel.Attribute{uuidAttr, nameAttr} {
			if _, ok := meta.ByID[attr.ID]; ok {
				continue
			}
			binding := citypemodel.CITypeAttribute{
				TypeID:      ct.ID,
				AttrID:      attr.ID,
				DefaultShow: true,
				Ownership:   citypemodel.OwnershipCurated,
			}
			if err := db.Create(&binding).Error; err != nil {
				return nil, uuidAttr, nameAttr, fmt.Errorf("cmdb model identity: bind %s to %s: %w", attr.Name, ct.Name, err)
			}
			spec := cibiz.AttributeSpec{
				ID:        attr.ID,
				Name:      attr.Name,
				Alias:     attr.Alias,
				ValueType: valuemodel.ValueType(attr.ValueType),
				IsIndex:   attr.IsIndex,
				IsUnique:  attr.IsUnique,
				Ownership: binding.Ownership,
				IsChoice:  attr.IsChoice,
			}
			entry := modelIdentityAttr{Attribute: attr, Binding: binding, Spec: spec}
			meta.ByID[attr.ID] = entry
			meta.ByName[attr.Name] = entry
			meta.Specs[attr.ID] = spec
		}
		metas = append(metas, meta)
	}
	return metas, uuidAttr, nameAttr, nil
}
