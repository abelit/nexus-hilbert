package store

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestModelLayerDefaultsMatchDictionary(t *testing.T) {
	body, err := os.ReadFile("../../../../../docs/design/CMDB-AIOps-Design/model-relations-current.json")
	if err != nil {
		t.Fatal(err)
	}
	var dictionary struct {
		Models map[string]struct {
			Layer string `json:"layer"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &dictionary); err != nil {
		t.Fatal(err)
	}
	if len(dictionary.Models) != 118 {
		t.Fatalf("dictionary models = %d, want 118", len(dictionary.Models))
	}
	for name, model := range dictionary.Models {
		if got := citypebiz.ModelLayerDefault(name); got != model.Layer {
			t.Fatalf("ModelLayerDefault(%s) = %q, want %q", name, got, model.Layer)
		}
	}
	if got := citypebiz.ModelLayerDefault("custom_model"); got != "" {
		t.Fatalf("unknown model layer = %q, want empty", got)
	}
}

func TestModelLayerBackfillPreservesExplicitClearAndSkipsDeleted(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	cleared := ""
	rows := []citypemodel.CIType{
		{Name: "biz", Alias: "biz", UniqueID: 1, Enabled: true},
		{Name: "host", Alias: "host", UniqueID: 1, Enabled: true},
		{Name: "custom_model", Alias: "custom", UniqueID: 1, Enabled: true},
		{Name: "product", Alias: "product", UniqueID: 1, Enabled: true, Layer: &cleared},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed %s: %v", rows[i].Name, err)
		}
	}
	deleted := citypemodel.CIType{Name: "application_service", Alias: "application_service", UniqueID: 1, Enabled: true}
	deleted.DeleteMarker = 1
	if err := db.Create(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var got []citypemodel.CIType
	if err := db.Order("id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	byName := map[string]citypemodel.CIType{}
	for _, row := range got {
		byName[row.Name] = row
	}
	if byName["biz"].Layer == nil || *byName["biz"].Layer != "L1" {
		t.Fatalf("biz layer = %v", byName["biz"].Layer)
	}
	if byName["host"].Layer == nil || *byName["host"].Layer != "L6" {
		t.Fatalf("host layer = %v", byName["host"].Layer)
	}
	if byName["custom_model"].Layer != nil {
		t.Fatalf("custom model layer = %v, want NULL", *byName["custom_model"].Layer)
	}
	if byName["product"].Layer == nil || *byName["product"].Layer != "" {
		t.Fatalf("explicit clear was overwritten: %v", byName["product"].Layer)
	}
	if byName["application_service"].Layer != nil {
		t.Fatalf("deleted model was backfilled: %v", *byName["application_service"].Layer)
	}
}

func TestModelLayerCreateUpdateAndHistory(t *testing.T) {
	repo, db := newWriteRepo(t)
	seedAttr(t, db, "hostname")
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()
	view, err := uc.Create(ctx, citypebiz.CreateInput{Name: "my_model", UniqueKey: "hostname", Layer: " l4 ", Actor: 7})
	if err != nil {
		t.Fatal(err)
	}
	if view.Type.Layer == nil || *view.Type.Layer != "L4" {
		t.Fatalf("created layer = %v", view.Type.Layer)
	}
	if _, err := uc.Create(ctx, citypebiz.CreateInput{Name: "bad_layer", UniqueKey: "hostname", Layer: "L9"}); err == nil {
		t.Fatal("invalid layer accepted on create")
	}
	updatedLayer := "G"
	if _, err := uc.Update(ctx, citypebiz.UpdateInput{ID: view.Type.ID, Layer: &updatedLayer, Actor: 7}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetType(ctx, view.Type.ID)
	if err != nil || got == nil || got.Layer == nil || *got.Layer != "G" {
		t.Fatalf("updated layer = %+v, err = %v", got, err)
	}
	bad := "not-a-layer"
	if _, err := uc.Update(ctx, citypebiz.UpdateInput{ID: view.Type.ID, Layer: &bad, Actor: 7}); err == nil {
		t.Fatal("invalid layer accepted on update")
	}
	cleared := ""
	if _, err := uc.Update(ctx, citypebiz.UpdateInput{ID: view.Type.ID, Layer: &cleared, Actor: 7}); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetType(ctx, view.Type.ID)
	if err != nil || got == nil || got.Layer == nil || *got.Layer != "" {
		t.Fatalf("cleared layer = %+v, err = %v", got, err)
	}
}
