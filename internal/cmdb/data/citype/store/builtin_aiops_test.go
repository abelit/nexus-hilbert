package store

import (
	"context"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestEnsureAIOpsBuiltinsCreateKindsOwnershipAndRelations(t *testing.T) {
	repo, db := newWriteRepo(t)
	if err := db.AutoMigrate(&valuemodel.ChoiceInt{}, &valuemodel.ChoiceFloat{}, &valuemodel.ChoiceText{}); err != nil {
		t.Fatalf("migrate choice tables: %v", err)
	}
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()
	in := citypebiz.BuiltinEnsureInput{
		Models:    cibiz.AllBuiltinModels(),
		Relations: cibiz.AllBuiltinRelations(),
	}
	first, err := uc.EnsureBuiltinModels(ctx, in)
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	for _, label := range []string{
		"model host", "model platform", "model cluster",
		"relation host->host", "relation host->platform",
		"relation cluster->platform", "relation host->cluster",
	} {
		if !containsString(first.Created, label) {
			t.Fatalf("%q not created: %v", label, first.Created)
		}
	}

	// host_kind is a real static choice attribute with the three controlled
	// values and a required source-owned binding.
	var hostKind citypemodel.Attribute
	if err := db.Where("name = ?", cibiz.AttrHostKind).First(&hostKind).Error; err != nil {
		t.Fatalf("host_kind attribute: %v", err)
	}
	if !hostKind.IsChoice {
		t.Fatal("host_kind is not a choice attribute")
	}
	choices, err := repo.ChoiceValues(ctx, []model.ID{hostKind.ID})
	if err != nil {
		t.Fatalf("host_kind choices: %v", err)
	}
	if len(choices[hostKind.ID]) != 3 {
		t.Fatalf("host_kind choices = %+v, want 3", choices[hostKind.ID])
	}
	var hostType citypemodel.CIType
	if err := db.Where("name = ?", "host").First(&hostType).Error; err != nil {
		t.Fatalf("host model: %v", err)
	}
	var binding citypemodel.CITypeAttribute
	if err := db.Where("type_id = ? AND attr_id = ?", hostType.ID, hostKind.ID).First(&binding).Error; err != nil {
		t.Fatalf("host_kind binding: %v", err)
	}
	if !binding.IsRequired || binding.Ownership != "source_owned" {
		t.Fatalf("host_kind binding = %+v, want required source_owned", binding)
	}
	var hostUUID citypemodel.Attribute
	if err := db.Where("name = ?", cibiz.AttrHostUUID).First(&hostUUID).Error; err != nil {
		t.Fatalf("host_uuid attribute: %v", err)
	}
	var uniqueBinding citypemodel.CITypeAttribute
	if err := db.Where("type_id = ? AND attr_id = ?", hostType.ID, hostUUID.ID).First(&uniqueBinding).Error; err != nil {
		t.Fatalf("host_uuid binding: %v", err)
	}
	if !uniqueBinding.IsRequired || uniqueBinding.Ownership != "system" {
		t.Fatalf("host_uuid binding = %+v, want required system", uniqueBinding)
	}

	// Running again is idempotent.
	second, err := uc.EnsureBuiltinModels(ctx, in)
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if len(second.Created) != 0 {
		t.Fatalf("second ensure created %v", second.Created)
	}
}
