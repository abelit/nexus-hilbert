package store

import (
	"context"
	"fmt"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestEnsureBuiltinChoicesAddsMissingValuesPreservingLegacy(t *testing.T) {
	repo, db := newWriteRepo(t)
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()

	/* cluster_type is shared with legacy db_cluster/cache models, so it may
	   already exist as a choice attribute with a non-AIOps value set. */
	attr := citypemodel.Attribute{
		Name: "cluster_type", Alias: "cluster_type", ValueType: "2",
		IsChoice: true, IsIndex: true,
	}
	if err := db.Create(&attr).Error; err != nil {
		t.Fatalf("create cluster_type: %v", err)
	}
	legacy := valuemodel.ChoiceText{
		AttrID: attr.ID, Value: "ora-standalone",
		Option: map[string]any{"label": "Oracle 单机"},
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("create legacy choice: %v", err)
	}

	dry, err := uc.EnsureBuiltinChoices(ctx, cibiz.AllBuiltinModels(), true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.AddedValues != 0 || len(dry.Attributes) != 1 {
		t.Fatalf("dry report = %+v, want one item with no writes", dry)
	}
	if dry.Attributes[0].Attribute != "cluster_type" || len(dry.Attributes[0].MissingValues) != 5 {
		t.Fatalf("dry item = %+v", dry.Attributes[0])
	}
	before, err := repo.ChoiceValues(ctx, []model.ID{attr.ID})
	if err != nil {
		t.Fatalf("load choices before apply: %v", err)
	}
	if len(before[attr.ID]) != 1 {
		t.Fatalf("dry run changed choices: %+v", before[attr.ID])
	}

	applied, err := uc.EnsureBuiltinChoices(ctx, cibiz.AllBuiltinModels(), false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.AddedValues != 5 || len(applied.Attributes) != 1 || len(applied.Attributes[0].AddedValues) != 5 {
		t.Fatalf("apply report = %+v", applied)
	}
	after, err := repo.ChoiceValues(ctx, []model.ID{attr.ID})
	if err != nil {
		t.Fatalf("load choices after apply: %v", err)
	}
	values := map[string]map[string]any{}
	for _, cv := range after[attr.ID] {
		values[fmt.Sprint(cv.Value)] = cv.Option
	}
	for _, want := range []string{"virtualization", "hci", "kubernetes", "database", "other"} {
		if _, ok := values[want]; !ok {
			t.Fatalf("missing repaired choice %q in %+v", want, values)
		}
	}
	if got := values["ora-standalone"]; got["label"] != "Oracle 单机" {
		t.Fatalf("legacy choice option was not preserved: %+v", got)
	}

	again, err := uc.EnsureBuiltinChoices(ctx, cibiz.AllBuiltinModels(), false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.AddedValues != 0 || len(again.Attributes) != 0 {
		t.Fatalf("second apply = %+v, want no changes", again)
	}
}
