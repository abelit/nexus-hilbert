package store

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm/clause"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// repairAccountRule runs only inside the locked catalogue transaction. This
// correction is specific to a reviewed installation. A matching numeric ID
// alone is never sufficient. No CI or instance relation is rewritten.
func (r *Repo) repairAccountRule(ctx context.Context, u *citypebiz.Usecase) (bool, error) {
	db := r.db.WithContext(ctx)
	var rules []ct.CITypeRelation
	if err := db.Where("parent_id=? AND child_id=?", 54, 57).Find(&rules).Error; err != nil {
		return false, err
	}
	if len(rules) != 1 {
		return false, fmt.Errorf("expected exactly one members/accounts rule, found %d", len(rules))
	}
	row := rules[0]
	if row.ID != 145 || row.DeletedAt != nil || row.Constraint == nil || *row.Constraint != string(model.ConstraintMany2Many) ||
		!slices.Equal(row.ParentAttrIDs, ct.IDList{168}) || !slices.Equal(row.ChildAttrIDs, ct.IDList{5}) {
		return false, fmt.Errorf("unexpected rule ID, cardinality or attribute binding")
	}
	// Attribute 5 has a legacy deletion timestamp but an active GORM
	// marker. Accept only the existing accounts unique key in that case.
	// Do not restore it or modify its bindings on other models.
	for _, spec := range []struct {
		id, attr  model.ID
		name, key string
	}{{54, 168, "members", "userid"}, {57, 5, "accounts", "uuid"}} {
		var n int64
		if err := db.Table("c_ci_types t").Joins("JOIN c_ci_type_attributes b ON b.type_id=t.id AND b.delete_marker=0 AND b.deleted_at IS NULL").
			Joins("JOIN c_attributes a ON b.attr_id=a.id AND a.delete_marker=0 AND (a.deleted_at IS NULL OR (a.id=5 AND t.id=57 AND t.unique_id=a.id AND a.is_unique=1))").
			Where("t.id=? AND t.name=? AND t.delete_marker=0 AND t.deleted_at IS NULL AND a.id=? AND a.name=?", spec.id, spec.name, spec.attr, spec.key).Count(&n).Error; err != nil {
			return false, err
		}
		if n != 1 {
			return false, fmt.Errorf("missing exact binding %s.%s", spec.name, spec.key)
		}
	}
	types, err := r.RelationTypesByID(ctx, []model.ID{6, 14})
	if err != nil {
		return false, err
	}
	if types[6].Name != "MANAGES" || types[6].Deprecated || types[14].Name != "POWERED_BY" {
		return false, fmt.Errorf("unexpected relation vocabulary")
	}
	if row.RelationTypeID == 6 {
		return false, nil
	}
	if row.RelationTypeID != 14 {
		return false, fmt.Errorf("unexpected existing relation type %d", row.RelationTypeID)
	}
	// Rules are shared. Check every tenant for conflicting facts. Only read IDs.
	var facts []struct {
		ID, RelationTypeID model.ID
		Mismatch           int
	}
	if err := db.Table("c_ci_relations r").Select("r.id,r.relation_type_id,(r.tenant_id<>p.tenant_id OR r.tenant_id<>c.tenant_id OR p.delete_marker<>0 OR c.delete_marker<>0 OR p.deleted_at IS NOT NULL OR c.deleted_at IS NOT NULL) AS mismatch").
		Joins("JOIN c_cis p ON r.first_ci_id=p.id JOIN c_cis c ON r.second_ci_id=c.id").
		Where("p.type_id=? AND c.type_id=? AND r.delete_marker=0 AND r.deleted_at IS NULL", row.ParentID, row.ChildID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Limit(2).Find(&facts).Error; err != nil {
		return false, err
	}
	if len(facts) != 1 || facts[0].ID != 527 || facts[0].RelationTypeID != 6 || facts[0].Mismatch != 0 {
		return false, fmt.Errorf("account facts changed since review")
	}
	_, err = u.SaveTypeRelation(ctx, citypebiz.TypeRelationInput{
		ParentRef: "members", ChildRef: "accounts", RelationTypeID: 6, Constraint: *row.Constraint,
		ParentAttrIDs: row.ParentAttrIDs, ChildAttrIDs: row.ChildAttrIDs,
	})
	if err != nil {
		return false, fmt.Errorf("update management rule: %w", err)
	}
	return true, nil
}
