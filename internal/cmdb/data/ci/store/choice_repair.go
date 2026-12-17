package store

import (
	"context"
	"fmt"
	"sort"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

var _ cibiz.ChoiceRepairRepo = (*Repo)(nil)

type rawRepairRow struct {
	CIID   model.ID
	AttrID model.ID
	Raw    string
}

// ListChoiceRepairRows returns every live value of a static choice attribute
// across the storage tables its value type selects, together with the CI's
// model id. Deleted value rows and dynamic (webhook/reference) choice sources
// are excluded.
func (r *Repo) ListChoiceRepairRows(ctx context.Context) ([]cibiz.ChoiceRepairRow, error) {
	var attrs []citypemodel.Attribute
	if err := r.db.WithContext(ctx).Where("is_choice = ?", true).Find(&attrs).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci: list choice attributes: %w", err)
	}
	byTable := map[string][]citypemodel.Attribute{}
	byAttr := map[model.ID]citypemodel.Attribute{}
	for _, a := range attrs {
		if len(a.ChoiceWebHook) > 0 || len(a.ChoiceOther) > 0 {
			continue
		}
		vt := value.ValueType(a.ValueType)
		if _, ok := vt.ChoiceTable(); !ok {
			continue
		}
		table, err := tableForAttr(a)
		if err != nil {
			continue
		}
		byTable[table] = append(byTable[table], a)
		byAttr[a.ID] = a
	}

	var raw []rawRepairRow
	for table, list := range byTable {
		ids := make([]model.ID, 0, len(list))
		for _, a := range list {
			ids = append(ids, a.ID)
		}
		key := func(attrID model.ID, carrier any) string {
			a := byAttr[attrID]
			vt := value.ValueType(a.ValueType)
			k, err := value.CanonicalKey(vt, carrier)
			if err != nil || k == "" {
				return fmt.Sprint(carrier)
			}
			return k
		}
		switch table {
		case value.TableIndexTexts:
			var rows []value.ValueIndexText
			if err := r.db.WithContext(ctx).Where("attr_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
				return nil, fmt.Errorf("cmdb ci: read indexed text choice values: %w", err)
			}
			for _, row := range rows {
				raw = append(raw, rawRepairRow{CIID: row.CIID, AttrID: row.AttrID, Raw: key(row.AttrID, row.Value)})
			}
		case value.TableTexts:
			var rows []value.ValueText
			if err := r.db.WithContext(ctx).Where("attr_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
				return nil, fmt.Errorf("cmdb ci: read text choice values: %w", err)
			}
			for _, row := range rows {
				raw = append(raw, rawRepairRow{CIID: row.CIID, AttrID: row.AttrID, Raw: key(row.AttrID, row.Value)})
			}
		case value.TableIndexIntegers:
			var rows []value.ValueIndexInt
			if err := r.db.WithContext(ctx).Where("attr_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
				return nil, fmt.Errorf("cmdb ci: read integer choice values: %w", err)
			}
			for _, row := range rows {
				raw = append(raw, rawRepairRow{CIID: row.CIID, AttrID: row.AttrID, Raw: key(row.AttrID, int32(row.Value))})
			}
		case value.TableIndexFloats:
			var rows []value.ValueIndexFloat
			if err := r.db.WithContext(ctx).Where("attr_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
				return nil, fmt.Errorf("cmdb ci: read float choice values: %w", err)
			}
			for _, row := range rows {
				raw = append(raw, rawRepairRow{CIID: row.CIID, AttrID: row.AttrID, Raw: key(row.AttrID, row.Value)})
			}
		case value.TableIndexDateTime:
			var rows []value.ValueIndexDateTime
			if err := r.db.WithContext(ctx).Where("attr_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
				return nil, fmt.Errorf("cmdb ci: read datetime choice values: %w", err)
			}
			for _, row := range rows {
				raw = append(raw, rawRepairRow{CIID: row.CIID, AttrID: row.AttrID, Raw: key(row.AttrID, row.Value)})
			}
		}
	}
	if len(raw) == 0 {
		return []cibiz.ChoiceRepairRow{}, nil
	}

	ciIDs := make([]model.ID, 0, len(raw))
	seen := map[model.ID]bool{}
	for _, row := range raw {
		if !seen[row.CIID] {
			seen[row.CIID] = true
			ciIDs = append(ciIDs, row.CIID)
		}
	}
	var cis []cimodel.CI
	if err := r.db.WithContext(ctx).Where("id IN ?", ciIDs).Find(&cis).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci: load repair CIs: %w", err)
	}
	typeByCI := make(map[model.ID]model.ID, len(cis))
	for _, ci := range cis {
		typeByCI[ci.ID] = ci.TypeID
	}
	out := make([]cibiz.ChoiceRepairRow, 0, len(raw))
	for _, row := range raw {
		typeID, ok := typeByCI[row.CIID]
		if !ok {
			continue
		}
		out = append(out, cibiz.ChoiceRepairRow{
			CIID: row.CIID, TypeID: typeID, AttrID: row.AttrID, Raw: row.Raw,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CIID != out[j].CIID {
			return out[i].CIID < out[j].CIID
		}
		return out[i].AttrID < out[j].AttrID
	})
	return out, nil
}

// tableForAttr mirrors tableFor for the value table of an attribute, kept
// local to this file so the repair scan does not depend on citype's helpers.
func tableForAttr(a citypemodel.Attribute) (string, error) {
	vt := value.ValueType(a.ValueType)
	if !vt.Valid() {
		return "", fmt.Errorf("unknown value_type %q", a.ValueType)
	}
	mods := value.StorageModifiers{IsPassword: a.IsPassword, IsLink: a.IsLink, IsFile: a.IsFile}
	return vt.StorageTable(vt.EffectiveIndex(a.IsIndex, mods))
}
