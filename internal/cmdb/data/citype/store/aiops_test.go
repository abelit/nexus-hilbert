package store

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"gorm.io/gorm"
)

// Seed only the pre-existing dictionary and model dependencies. Avoid
// copying any instance data or making the installer create them on demand.
func aiopsFixture(t *testing.T) (*Repo, *gorm.DB) {
	t.Helper()
	repo, db := newWriteRepo(t)
	b, err := os.ReadFile("../../../biz/citype/aiops_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Attributes []struct {
			Name, Kind string
			Shared     bool
		}
		Extensions, Models []struct{ Name string }
		Rules              []struct{ Src, Dst string }
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	for _, a := range c.Attributes {
		if !a.Shared {
			continue
		}
		row := ct.Attribute{Name: a.Name, Alias: a.Name, ValueType: map[string]string{"text": "2", "int": "0", "datetime": "3"}[a.Kind]}
		if a.Name == "uuid" {
			row.IsUnique = true
			row.IsIndex = true
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	required := map[string]bool{}
	for _, r := range c.Rules {
		required[r.Src] = true
		required[r.Dst] = true
	}
	for _, m := range c.Extensions {
		required[m.Name] = true
	}
	for _, m := range c.Models {
		delete(required, m.Name)
	}
	key := seedAttr(t, db, "legacy_code")
	for name := range required {
		mustType(t, repo, name, key.ID)
	}
	return repo, db
}

func TestAIOpsCatalogueIsAdditive(t *testing.T) {
	repo, db := aiopsFixture(t)
	ctx := context.Background()
	r, err := repo.EnsureAIOpsModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Models != 14 || len(r.Groups) != 14 || r.Rules != 59 || r.Attributes != 100 {
		t.Fatalf("unexpected changes: %+v", r)
	}
	for id := range r.Groups {
		var row ct.CIType
		if err := db.First(&row, id).Error; err != nil {
			t.Fatal(err)
		}
		if row.Definition == nil || *row.Definition == "" || row.Description == nil || *row.Description == "" || row.ShowID == nil {
			t.Fatalf("incomplete model %s", row.Name)
		}
		var key ct.CITypeAttribute
		if err := db.Where("type_id=? AND attr_id=?", id, row.UniqueID).First(&key).Error; err != nil {
			t.Fatal(err)
		}
		if !key.IsRequired || row.Name == "deployment_group" && key.Ownership != ct.OwnershipSystem {
			t.Fatalf("bad key: %+v", key)
		}
	}
	host, err := repo.GetTypeByName(ctx, "host")
	if err != nil {
		t.Fatal(err)
	}
	var fields []ct.CITypeAttribute
	if err := db.Where("type_id=? AND attr_id<>?", host.ID, host.UniqueID).Find(&fields).Error; err != nil {
		t.Fatal(err)
	}
	if len(fields) == 0 {
		t.Fatal("missing optional host fields")
	}
	for _, f := range fields {
		if f.IsRequired || f.DefaultShow {
			t.Fatalf("unexpected required/visible field %+v", f)
		}
	}
	var rule ct.CITypeRelation
	if err := db.Where("parent_id=child_id").First(&rule).Error; err != nil {
		t.Fatal(err)
	}
	if rule.Constraint == nil || *rule.Constraint != string(model.ConstraintMany2Many) {
		t.Fatalf("bad route rule %+v", rule)
	}
	again, err := repo.EnsureAIOpsModels(ctx)
	if err != nil || again.Models+again.Bindings+again.Attributes+again.Rules != 0 {
		t.Fatalf("rerun: %+v, %v", again, err)
	}
}

func TestAIOpsCatalogueRollsBackOnConflictingPair(t *testing.T) {
	repo, db := aiopsFixture(t)
	ctx := context.Background()
	src, err := repo.GetTypeByName(ctx, "application_service")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := repo.GetTypeByName(ctx, "cache_mw_cluster")
	if err != nil {
		t.Fatal(err)
	}
	old := ct.CITypeRelation{ParentID: src.ID, ChildID: dst.ID, RelationTypeID: 999}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureAIOpsModels(ctx); err == nil {
		t.Fatal("expected R166 conflict")
	}
	if row, err := repo.GetTypeByName(ctx, "deployment_group"); err != nil || row != nil {
		t.Fatalf("model escaped rollback: %v, %v", row, err)
	}
	if row, err := repo.GetAttributeByName(ctx, "deployment_group_code"); err != nil || row != nil {
		t.Fatalf("attribute escaped rollback: %v, %v", row, err)
	}
	if row, err := repo.TypeRelationByPair(ctx, src.ID, dst.ID); err != nil || row == nil || row.RelationTypeID != 999 {
		t.Fatalf("lost original rule: %v, %v", row, err)
	}
}
