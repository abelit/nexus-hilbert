package store

import (
	"context"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestCheckBuiltinCompatibilityReportsMissingThenCompatible(t *testing.T) {
	repo, db := newWriteRepo(t)
	if err := db.AutoMigrate(&valuemodel.ChoiceInt{}, &valuemodel.ChoiceFloat{}, &valuemodel.ChoiceText{}); err != nil {
		t.Fatalf("migrate choice tables: %v", err)
	}
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()

	before, err := uc.CheckBuiltinCompatibility(ctx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
	if err != nil {
		t.Fatalf("check empty: %v", err)
	}
	if before.Compatible || before.Errors == 0 {
		t.Fatalf("empty database should be incompatible: %+v", before)
	}
	if !before.VocabularySupported || before.VocabularyChecked != len(cibiz.TargetRelationTypes()) {
		t.Fatalf("vocabulary support = %v, checked = %d", before.VocabularySupported, before.VocabularyChecked)
	}

	if _, err := uc.EnsureBuiltinModels(ctx, citypebiz.BuiltinEnsureInput{
		Models: cibiz.AllBuiltinModels(), Relations: cibiz.AllBuiltinRelations(),
	}); err != nil {
		t.Fatalf("ensure builtins: %v", err)
	}
	after, err := uc.CheckBuiltinCompatibility(ctx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
	if err != nil {
		t.Fatalf("check bootstrapped: %v", err)
	}
	if !after.Compatible || after.Errors != 0 {
		t.Fatalf("bootstrapped database should be compatible: %+v", after)
	}
	if after.ModelsChecked != len(cibiz.AllBuiltinModels()) || after.RelationsChecked != len(cibiz.AllBuiltinRelations()) {
		t.Fatalf("checked counts = %d/%d", after.ModelsChecked, after.RelationsChecked)
	}

	// Removing one required choice from host_kind is a compatibility break and
	// must be reported as an error, not silently repaired by the checker.
	var hostKind citypemodel.Attribute
	if err := db.Where("name = ?", cibiz.AttrHostKind).First(&hostKind).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("attr_id = ? AND value = ?", hostKind.ID, "physical_server").Delete(&valuemodel.ChoiceText{}).Error; err != nil {
		t.Fatal(err)
	}
	drift, err := uc.CheckBuiltinCompatibility(ctx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
	if err != nil {
		t.Fatalf("check drift: %v", err)
	}
	found := false
	for _, issue := range drift.Issues {
		if issue.Code == "missing_choice_value" && issue.Subject == "host.host_kind=physical_server" {
			found = true
		}
	}
	if drift.Compatible || !found {
		t.Fatalf("drift report did not flag missing choice: %+v", drift)
	}
}
