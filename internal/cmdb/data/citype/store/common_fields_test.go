package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func seedCommonAttributes(t *testing.T, db *gorm.DB) map[string]citypemodel.Attribute {
	t.Helper()
	out := map[string]citypemodel.Attribute{}
	for _, item := range []struct {
		name, alias string
		unique      bool
	}{
		{"uuid", "ID", true},
		{"code", "代码", true},
		{"name", "名称", false},
		{"alias", "别名", false},
	} {
		attr := citypemodel.Attribute{
			Name: item.name, Alias: item.alias, ValueType: "2",
			IsIndex: true, IsUnique: item.unique,
		}
		if item.name == "uuid" {
			legacyDeleted := time.Date(2022, 12, 14, 19, 25, 42, 0, time.UTC)
			attr.DeletedAt = &legacyDeleted
		}
		if err := db.Create(&attr).Error; err != nil {
			t.Fatalf("seed attribute %s: %v", item.name, err)
		}
		out[item.name] = attr
	}
	return out
}

func boundAttributeNames(t *testing.T, db *gorm.DB, typeID uint64) map[string]citypemodel.CITypeAttribute {
	t.Helper()
	var rows []citypemodel.CITypeAttribute
	if err := db.Where("type_id = ?", typeID).Find(&rows).Error; err != nil {
		t.Fatalf("load bindings for type %d: %v", typeID, err)
	}
	var attrs []citypemodel.Attribute
	if err := db.Find(&attrs).Error; err != nil {
		t.Fatalf("load attributes: %v", err)
	}
	byID := map[uint64]string{}
	for _, attr := range attrs {
		byID[uint64(attr.ID)] = attr.Name
	}
	out := map[string]citypemodel.CITypeAttribute{}
	for _, row := range rows {
		out[byID[uint64(row.AttrID)]] = row
	}
	return out
}

func TestBackfillCommonModelFieldsIsIdempotentAndPreservesBindings(t *testing.T) {
	repo, db := newWriteRepo(t)
	common := seedCommonAttributes(t, db)
	hostname := seedAttr(t, db, "hostname")
	model := mustType(t, repo, "legacy_model", hostname.ID)

	// Existing common binding (name) must keep its settings.
	existingBinding := citypemodel.CITypeAttribute{
		TypeID: model.ID, AttrID: common["name"].ID,
		Ownership: citypemodel.OwnershipSourceOwned, DefaultShow: false, IsRequired: false,
	}
	if err := db.Create(&existingBinding).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&existingBinding).UpdateColumn("default_show", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := backfillCommonModelFields(db); err != nil {
		t.Fatalf("backfillCommonModelFields: %v", err)
	}
	bound := boundAttributeNames(t, db, uint64(model.ID))
	for _, field := range []string{"uuid", "code", "name", "alias"} {
		binding, ok := bound[field]
		if !ok {
			t.Fatalf("model missing common field %s: %#v", field, bound)
		}
		if field == "name" {
			if binding.Ownership != citypemodel.OwnershipSourceOwned || binding.DefaultShow {
				t.Fatalf("existing name binding was modified: %+v", binding)
			}
			continue
		}
		if binding.Ownership != citypemodel.OwnershipCurated || !binding.DefaultShow || binding.IsRequired {
			t.Fatalf("%s binding = %+v, want curated/visible/optional", field, binding)
		}
	}
	before := len(boundAttributeNames(t, db, uint64(model.ID)))
	if err := backfillCommonModelFields(db); err != nil {
		t.Fatalf("second backfillCommonModelFields: %v", err)
	}
	if after := len(boundAttributeNames(t, db, uint64(model.ID))); after != before {
		t.Fatalf("bindings changed on second backfill: %d -> %d", before, after)
	}
}

func TestBackfillCommonModelFieldsRespectsInheritedFields(t *testing.T) {
	repo, db := newWriteRepo(t)
	common := seedCommonAttributes(t, db)
	hostname := seedAttr(t, db, "hostname")
	parent := mustType(t, repo, "parent_model", hostname.ID)
	if err := db.Create(&citypemodel.CITypeAttribute{
		TypeID: parent.ID, AttrID: common["uuid"].ID,
		Ownership: citypemodel.OwnershipSystem, IsRequired: true, DefaultShow: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	child := mustType(t, repo, "child_model", hostname.ID, parent.ID)
	if err := backfillCommonModelFields(db); err != nil {
		t.Fatalf("backfillCommonModelFields: %v", err)
	}
	// The child inherits uuid from its parent; no direct shadowing binding is added.
	childBound := boundAttributeNames(t, db, uint64(child.ID))
	if _, exists := childBound["uuid"]; exists {
		t.Fatalf("child shadowed inherited uuid binding: %+v", childBound["uuid"])
	}
	for _, field := range []string{"code", "name", "alias"} {
		if _, ok := childBound[field]; !ok {
			t.Fatalf("child missing common field %s", field)
		}
	}
}

func TestCreateModelBindsExistingCommonFields(t *testing.T) {
	repo, db := newWriteRepo(t)
	seedCommonAttributes(t, db)
	seedAttr(t, db, "hostname")
	uc := citypebiz.NewUsecase(repo, nil)

	view, err := uc.Create(context.Background(), citypebiz.CreateInput{
		Name: "new_model", UniqueKey: "hostname", Actor: 7,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	bound := boundAttributeNames(t, db, uint64(view.Type.ID))
	for _, field := range []string{"hostname", "uuid", "code", "name", "alias"} {
		if _, ok := bound[field]; !ok {
			t.Fatalf("new model missing %s: %#v", field, bound)
		}
	}
	if bound["uuid"].Ownership != citypemodel.OwnershipCurated || !bound["uuid"].DefaultShow {
		t.Fatalf("uuid binding = %+v", bound["uuid"])
	}
	if !bound["hostname"].IsRequired {
		t.Fatalf("unique binding lost required flag: %+v", bound["hostname"])
	}
}

func TestEnsureBuiltinModelsAddsCommonFields(t *testing.T) {
	repo, db := newWriteRepo(t)
	seedAttr(t, db, "hostname")
	uc := citypebiz.NewUsecase(repo, nil)
	spec := cibiz.BuiltinModelSpec{
		Name: "common_builtin", Alias: "公共字段内置模型", UniqueKey: "hostname",
		Attributes: []cibiz.BuiltinAttributeSpec{{Name: "hostname", ValueType: "2", IsIndex: true, IsUnique: true}},
	}
	if _, err := uc.EnsureBuiltinModels(context.Background(), citypebiz.BuiltinEnsureInput{Models: []cibiz.BuiltinModelSpec{spec}, Actor: 7}); err != nil {
		t.Fatalf("EnsureBuiltinModels: %v", err)
	}
	view, err := uc.GetByRef(context.Background(), spec.Name)
	if err != nil || view == nil {
		t.Fatalf("GetByRef: %v %v", view, err)
	}
	bound := boundAttributeNames(t, db, uint64(view.Type.ID))
	for _, field := range []string{"hostname", "uuid", "code", "name", "alias"} {
		if _, ok := bound[field]; !ok {
			t.Fatalf("builtin model missing %s: %#v", field, bound)
		}
	}
}
