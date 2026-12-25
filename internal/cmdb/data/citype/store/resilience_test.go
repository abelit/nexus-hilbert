package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ci "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestResilienceCatalogue(t *testing.T) {
	repo, db := aiopsFixture(t)
	ctx := context.Background()
	seedAttr(t, db, "version")
	key := seedAttr(t, db, "inventory_key")
	for _, name := range []string{"RAM", "dcim_rack", "network_device"} {
		m, err := repo.GetTypeByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if m == nil {
			mustType(t, repo, name, key.ID)
		}
	}
	if _, err := repo.EnsureAIOpsModels(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureResilienceModels(ctx, true); err == nil {
		t.Fatal("expected unrelated site to reject correction")
	}
	if m, err := repo.GetTypeByName(ctx, "mq_cluster"); m != nil || err != nil {
		t.Fatalf("new model escaped rollback: %v %v", m, err)
	}
	changes, err := repo.EnsureResilienceModels(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Models != 3 || changes.Rules != 26 || changes.Attributes != 24 || changes.RepairedRuleID != 0 {
		t.Fatalf("unexpected additions: %+v", changes)
	}
	for _, name := range []string{"mq_cluster", "mq_broker", "dr_protection_group"} {
		m, err := repo.GetTypeByName(ctx, name)
		if err != nil || m == nil || m.Definition == nil || *m.Definition == "" || m.Description == nil || *m.Description == "" {
			t.Fatalf("missing documentation %s: %v", name, err)
		}
		var binding ct.CITypeAttribute
		if err := db.Where("type_id=? AND attr_id=?", m.ID, m.UniqueID).First(&binding).Error; err != nil || !binding.IsRequired || binding.Ownership != ct.OwnershipSystem {
			t.Fatalf("bad key %s: %+v %v", name, binding, err)
		}
	}
	again, err := repo.EnsureResilienceModels(ctx, false)
	if err != nil || again.Models+again.Rules+again.Bindings+again.Attributes != 0 {
		t.Fatalf("non-idempotent: %+v %v", again, err)
	}
}

func TestReviewedAccountRule(t *testing.T) {
	_, db := newWriteRepo(t)
	if err := db.AutoMigrate(&ci.Relation{}); err != nil {
		t.Fatal(err)
	}
	create := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []struct {
		id, attr  model.ID
		name, key string
	}{{54, 168, "members", "userid"}, {57, 5, "accounts", "uuid"}} {
		a := ct.Attribute{Name: v.key, Alias: v.key, ValueType: "2", IsUnique: true}
		a.ID = v.attr
		create(&a)
		m := ct.CIType{Name: v.name, Alias: v.name, UniqueID: v.attr}
		m.ID = v.id
		create(&m)
		create(&ct.CITypeAttribute{TypeID: v.id, AttrID: v.attr})
		n := ci.CI{TypeID: v.id, PropsJSON: "{}"}
		n.ID = v.id
		create(&n)
	}
	if err := db.Model(&ct.Attribute{}).Where("id=5").Update("deleted_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	for id, name := range map[model.ID]string{6: "MANAGES", 14: "POWERED_BY"} {
		rt := ct.RelationType{Name: name}
		rt.ID = id
		create(&rt)
	}
	constraint := "2"
	row := ct.CITypeRelation{ParentID: 54, ChildID: 57, ParentAttrIDs: ct.IDList{168}, ChildAttrIDs: ct.IDList{5}, RelationTypeID: 14, Constraint: &constraint}
	row.ID = 145
	create(&row)
	fact := ci.Relation{FirstCIID: 54, SecondCIID: 57, RelationTypeID: 6, EvidenceSource: "legacy"}
	fact.ID = 527
	apply := func() (bool, error) {
		var changed bool
		err := db.Transaction(func(tx *gorm.DB) error {
			r := NewRepo(tx)
			var err error
			changed, err = r.repairAccountRule(context.Background(), citypebiz.NewUsecase(r, nil))
			return err
		})
		return changed, err
	}
	if _, err := apply(); err == nil {
		t.Fatal("accepted missing instance evidence")
	}
	create(&fact)
	if changed, err := apply(); !changed || err != nil {
		t.Fatalf("not corrected: %v", err)
	}
	if changed, err := apply(); changed || err != nil {
		t.Fatalf("repeated correction: %v", err)
	}
	var got ct.CITypeRelation
	if err := db.First(&got, 145).Error; err != nil || got.RelationTypeID != 6 || !slices.Equal(got.ParentAttrIDs, row.ParentAttrIDs) || !slices.Equal(got.ChildAttrIDs, row.ChildAttrIDs) || got.Constraint == nil || *got.Constraint != "2" {
		t.Fatalf("unexpected rule: %+v %v", got, err)
	}
	var edge ci.Relation
	if err := db.First(&edge, 527).Error; err != nil || edge.RelationTypeID != 6 || edge.EvidenceSource != "legacy" || !edge.UpdatedAt.Equal(fact.UpdatedAt) {
		t.Fatalf("edge mutated: %+v %v", edge, err)
	}
}
