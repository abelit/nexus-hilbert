package store

import (
	"context"
	"sort"
	"testing"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestBackfillDefaultMetaAttributesRespectsInheritance(t *testing.T) {
	_, db := newAttrRepo(t)
	attrs := map[string]citypemodel.Attribute{}
	for _, name := range citypebiz.MetaAttributeNames() {
		attrs[name] = seedAttr(t, db, name)
	}
	unique := seedAttr(t, db, "hostname")

	parent := seedType(t, db, "parent_model", "父模型", unique.ID, nil)
	child := seedType(t, db, "child_model", "子模型", unique.ID, nil)
	bindAttr(t, db, parent.ID, unique.ID)
	bindAttr(t, db, child.ID, unique.ID)
	envBinding := citypemodel.CITypeAttribute{TypeID: parent.ID, AttrID: attrs["environment"].ID, DefaultShow: true, Ownership: citypemodel.OwnershipSourceOwned}
	if err := db.Create(&envBinding).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&envBinding).UpdateColumn("default_show", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&citypemodel.CITypeInheritance{ParentID: parent.ID, ChildID: child.ID}).Error; err != nil {
		t.Fatal(err)
	}

	if err := backfillDefaultMetaAttributes(db); err != nil {
		t.Fatalf("backfillDefaultMetaAttributes() error = %v", err)
	}
	parentBound := boundAttributeNames(t, db, uint64(parent.ID))
	for _, name := range citypebiz.MetaAttributeNames() {
		if _, ok := parentBound[name]; !ok {
			t.Fatalf("parent missing meta field %s: %v", name, keys(parentBound))
		}
	}
	env := parentBound["environment"]
	if env.Ownership != citypemodel.OwnershipSourceOwned || env.DefaultShow {
		t.Fatalf("existing environment binding was modified: %+v", env)
	}
	childBound := boundAttributeNames(t, db, uint64(child.ID))
	for _, name := range citypebiz.MetaAttributeNames() {
		if _, ok := childBound[name]; ok {
			t.Fatalf("child shadowed inherited meta field %s: %+v", name, childBound[name])
		}
	}
	meta := groupOf(t, db, parent.ID, citypebiz.AttributeGroupMeta)
	names := attributeNamesInGroup(t, db, meta.ID)
	sort.Strings(names)
	want := append([]string(nil), citypebiz.MetaAttributeNames()...)
	sort.Strings(want)
	if len(names) != len(want) {
		t.Fatalf("parent meta membership = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("parent meta membership = %v, want %v", names, want)
		}
	}

	// Idempotent: no duplicate bindings or group items.
	var beforeBindings, beforeItems int64
	if err := db.Model(&citypemodel.CITypeAttribute{}).Count(&beforeBindings).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&citypemodel.CITypeAttributeGroupItem{}).Count(&beforeItems).Error; err != nil {
		t.Fatal(err)
	}
	if err := backfillDefaultMetaAttributes(db); err != nil {
		t.Fatalf("second backfillDefaultMetaAttributes() error = %v", err)
	}
	var afterBindings, afterItems int64
	if err := db.Model(&citypemodel.CITypeAttribute{}).Count(&afterBindings).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&citypemodel.CITypeAttributeGroupItem{}).Count(&afterItems).Error; err != nil {
		t.Fatal(err)
	}
	if afterBindings != beforeBindings || afterItems != beforeItems {
		t.Fatalf("second run changed rows: bindings %d->%d, items %d->%d", beforeBindings, afterBindings, beforeItems, afterItems)
	}
}

func TestCreateModelBindsStandardMetaFields(t *testing.T) {
	repo, db := newWriteRepo(t)
	seedCommonAttributes(t, db)
	for _, name := range citypebiz.MetaAttributeNames() {
		seedAttr(t, db, name)
	}
	seedAttr(t, db, "hostname")
	uc := citypebiz.NewUsecase(repo, nil)

	view, err := uc.Create(context.Background(), citypebiz.CreateInput{
		Name: "new_meta_model", UniqueKey: "hostname", Actor: 7,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	bound := boundAttributeNames(t, db, uint64(view.Type.ID))
	for _, name := range citypebiz.MetaAttributeNames() {
		if _, ok := bound[name]; !ok {
			t.Fatalf("new model missing meta field %s: %v", name, keys(bound))
		}
	}
	meta := groupOf(t, db, view.Type.ID, citypebiz.AttributeGroupMeta)
	names := attributeNamesInGroup(t, db, meta.ID)
	if len(names) != len(citypebiz.MetaAttributeNames()) {
		t.Fatalf("meta membership = %v, want the six standard fields", names)
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
