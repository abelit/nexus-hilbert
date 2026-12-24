package store

import (
	"context"
	"strings"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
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

func TestCheckBuiltinCompatibilityAcceptsOwnerMemberReference(t *testing.T) {
	repo, db := newWriteRepo(t)
	if err := db.AutoMigrate(&valuemodel.ChoiceInt{}, &valuemodel.ChoiceFloat{}, &valuemodel.ChoiceText{}); err != nil {
		t.Fatalf("migrate choice tables: %v", err)
	}
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()
	if _, err := uc.EnsureBuiltinModels(ctx, citypebiz.BuiltinEnsureInput{
		Models: cibiz.AllBuiltinModels(), Relations: cibiz.AllBuiltinRelations(),
	}); err != nil {
		t.Fatalf("ensure builtins: %v", err)
	}

	members := citypemodel.CIType{Name: cibiz.BuiltinOwnerReferenceModel, Alias: "成员", UniqueID: 1, Enabled: true}
	if err := db.Create(&members).Error; err != nil {
		t.Fatalf("create members model: %v", err)
	}
	var owner citypemodel.Attribute
	if err := db.Where("name = ?", "owner").First(&owner).Error; err != nil {
		t.Fatalf("load owner attribute: %v", err)
	}
	if err := db.Model(&owner).Updates(map[string]any{
		"value_type":        "0",
		"is_reference":      true,
		"reference_type_id": members.ID,
	}).Error; err != nil {
		t.Fatalf("make owner a members reference: %v", err)
	}

	report, err := uc.CheckBuiltinCompatibility(ctx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
	if err != nil {
		t.Fatalf("check compatibility: %v", err)
	}
	if !report.Compatible {
		for _, issue := range report.Issues {
			if issue.Severity == "error" && (strings.HasSuffix(issue.Subject, ".owner")) {
				t.Fatalf("owner reference compatibility issue: %+v", issue)
			}
		}
		t.Fatalf("compatibility report = %+v, want compatible", report)
	}
}

func TestCheckBuiltinCompatibilityAcceptsDocumentedLegacyShapes(t *testing.T) {
	repo, db := newWriteRepo(t)
	if err := db.AutoMigrate(&valuemodel.ChoiceInt{}, &valuemodel.ChoiceFloat{}, &valuemodel.ChoiceText{}); err != nil {
		t.Fatalf("migrate choice tables: %v", err)
	}
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()
	if _, err := uc.EnsureBuiltinModels(ctx, citypebiz.BuiltinEnsureInput{
		Models: cibiz.AllBuiltinModels(), Relations: cibiz.AllBuiltinRelations(),
	}); err != nil {
		t.Fatalf("ensure builtins: %v", err)
	}
	for _, spec := range cibiz.TargetRelationTypes() {
		if _, err := repo.EnsureRelationType(ctx, spec); err != nil {
			t.Fatalf("ensure vocabulary %s: %v", spec.Name, err)
		}
	}

	attrID := func(name string) int64 {
		var a citypemodel.Attribute
		if err := db.Where("name = ?", name).First(&a).Error; err != nil {
			t.Fatalf("find attr %s: %v", name, err)
		}
		return int64(a.ID)
	}
	typeID := func(name string) int64 {
		var typ citypemodel.CIType
		if err := db.Where("name = ?", name).First(&typ).Error; err != nil {
			t.Fatalf("find type %s: %v", name, err)
		}
		return int64(typ.ID)
	}
	bindAttr := func(typeName, attrName string) {
		ct := citypemodel.CITypeAttribute{
			TypeID: model.ID(typeID(typeName)), AttrID: model.ID(attrID(attrName)),
			DefaultShow: true, IsRequired: attrName == "uuid",
		}
		if err := db.Create(&ct).Error; err != nil {
			t.Fatalf("bind %s.%s: %v", typeName, attrName, err)
		}
	}
	makeAttr := func(name string) int64 {
		if err := db.Where("name = ?", name).First(&citypemodel.Attribute{}).Error; err == nil {
			return attrID(name)
		}
		a := citypemodel.Attribute{Name: name, Alias: name, ValueType: "2"}
		if err := db.Create(&a).Error; err != nil {
			t.Fatalf("create attr %s: %v", name, err)
		}
		return int64(a.ID)
	}

	uuidID := makeAttr("uuid")
	hostnameID := attrID("hostname")
	_ = hostnameID
	bindAttr("host", "uuid")
	hostID := typeID("host")
	if err := db.Model(&citypemodel.CIType{}).Where("id = ?", hostID).
		Updates(map[string]any{"unique_id": uuidID, "show_id": attrID("hostname")}).Error; err != nil {
		t.Fatal(err)
	}

	nameID := makeAttr("name")
	for _, name := range []string{"dcim_region", "dcim_idc", "dcim_server_room", "dcim_rack"} {
		bindAttr(name, "name")
		if err := db.Model(&citypemodel.CIType{}).Where("id = ?", typeID(name)).
			Update("unique_id", nameID).Error; err != nil {
			t.Fatal(err)
		}
	}

	nodeNameID := makeAttr("node_name")
	bindAttr("k8s_node", "uuid")
	bindAttr("k8s_node", "node_name")
	nodeID := typeID("k8s_node")
	if err := db.Model(&citypemodel.CIType{}).Where("id = ?", nodeID).
		Updates(map[string]any{"unique_id": uuidID, "show_id": nodeNameID}).Error; err != nil {
		t.Fatal(err)
	}
	nodeUIDID := attrID("node_uid")
	if err := db.Model(&citypemodel.Attribute{}).Where("id = ?", nodeUIDID).
		Update("is_unique", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", nodeID, nodeUIDID).
		Update("ownership", "source_owned").Error; err != nil {
		t.Fatal(err)
	}

	bindAttr("database", "uuid")
	if err := db.Model(&citypemodel.CIType{}).Where("id = ?", typeID("database")).
		Update("unique_id", uuidID).Error; err != nil {
		t.Fatal(err)
	}

	ipamAddrIDAttr := makeAttr("ipam_address_id")
	bindAttr("ipam_address", "ipam_address_id")
	if err := db.Model(&citypemodel.CIType{}).Where("id = ?", typeID("ipam_address")).
		Update("unique_id", ipamAddrIDAttr).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&citypemodel.Attribute{}).Where("name = ?", "ip").
		Update("is_unique", false).Error; err != nil {
		t.Fatal(err)
	}

	if err := db.Model(&citypemodel.CITypeRelation{}).
		Where("parent_id = ? AND child_id = ?", typeID("ipam_scope"), typeID("ipam_subnet")).
		Update("constraint", "2").Error; err != nil {
		t.Fatal(err)
	}

	report, err := uc.CheckBuiltinCompatibility(ctx, cibiz.AllBuiltinModels(), cibiz.AllBuiltinRelations())
	if err != nil {
		t.Fatalf("check compatibility: %v", err)
	}
	if !report.Compatible || report.Errors != 0 || report.Warnings != 0 {
		for _, issue := range report.Issues {
			t.Logf("%s %s %s: %s", issue.Severity, issue.Code, issue.Subject, issue.Message)
		}
		t.Fatalf("report = compatible:%v errors:%d warnings:%d, want clean", report.Compatible, report.Errors, report.Warnings)
	}
}
