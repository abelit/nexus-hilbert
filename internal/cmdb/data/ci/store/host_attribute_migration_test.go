package store

import (
	"context"
	"math"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestMigrateHostAttributeTypesMovesTextValuesToFloat(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.Attribute{}); err != nil {
		t.Fatalf("migrate attributes: %v", err)
	}
	mem := citypemodel.Attribute{Name: hostMemTotalBytesAttr, Alias: hostMemTotalBytesAttr, ValueType: "2"}
	mem.ID = 512
	disk := citypemodel.Attribute{Name: hostDiskTotalBytesAttr, Alias: hostDiskTotalBytesAttr, ValueType: "2"}
	disk.ID = 513
	if err := db.Create(&mem).Error; err != nil {
		t.Fatalf("create mem attr: %v", err)
	}
	if err := db.Create(&disk).Error; err != nil {
		t.Fatalf("create disk attr: %v", err)
	}
	memValues := []string{"16239534080", "29208727552"}
	for i, raw := range memValues {
		row := valuemodel.ValueText{CIID: model.ID(i + 1), AttrID: mem.ID, Value: raw}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("create mem value: %v", err)
		}
	}
	diskValue := valuemodel.ValueText{CIID: model.ID(1), AttrID: disk.ID, Value: "1073741824"}
	if err := db.Create(&diskValue).Error; err != nil {
		t.Fatalf("create disk value: %v", err)
	}

	ctx := context.Background()
	dry, err := MigrateHostAttributeTypes(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.TotalRows != 3 || dry.MigratedRows != 0 {
		t.Fatalf("dry report = %+v, want 3 rows and 0 migrated", dry)
	}
	var attr citypemodel.Attribute
	if err := db.First(&attr, mem.ID).Error; err != nil {
		t.Fatal(err)
	}
	if attr.ValueType != "2" {
		t.Fatalf("dry run changed mem value_type to %q", attr.ValueType)
	}

	report, err := MigrateHostAttributeTypes(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.DryRun || report.TotalRows != 3 || report.MigratedRows != 3 {
		t.Fatalf("apply report = %+v", report)
	}
	if err := db.First(&attr, mem.ID).Error; err != nil {
		t.Fatal(err)
	}
	if attr.ValueType != "1" {
		t.Fatalf("mem value_type = %q, want 1", attr.ValueType)
	}
	var diskAttr citypemodel.Attribute
	if err := db.First(&diskAttr, disk.ID).Error; err != nil {
		t.Fatal(err)
	}
	if diskAttr.ValueType != "1" {
		t.Fatalf("disk value_type = %q, want 1", diskAttr.ValueType)
	}
	var textCount int64
	if err := db.Model(&valuemodel.ValueText{}).Where("attr_id IN ?", []int64{512, 513}).Count(&textCount).Error; err != nil {
		t.Fatal(err)
	}
	if textCount != 0 {
		t.Fatalf("text rows remaining = %d, want 0", textCount)
	}
	var gotMem []valuemodel.ValueIndexFloat
	if err := db.Where("attr_id = ?", mem.ID).Order("value").Find(&gotMem).Error; err != nil {
		t.Fatal(err)
	}
	if len(gotMem) != 2 || math.Abs(gotMem[0].Value-16239534080) > 0.5 || math.Abs(gotMem[1].Value-29208727552) > 0.5 {
		t.Fatalf("migrated mem values = %+v", gotMem)
	}

	again, err := MigrateHostAttributeTypes(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.MigratedRows != 0 {
		t.Fatalf("second apply migrated %d rows, want 0", again.MigratedRows)
	}
	for _, item := range again.Attributes {
		if !item.AlreadyMigrated {
			t.Fatalf("second apply item = %+v, want AlreadyMigrated", item)
		}
	}
}

func TestMigrateHostAttributeTypesRejectsNonNumericWithoutWrites(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.Attribute{}); err != nil {
		t.Fatalf("migrate attributes: %v", err)
	}
	mem := citypemodel.Attribute{Name: hostMemTotalBytesAttr, Alias: hostMemTotalBytesAttr, ValueType: "2"}
	if err := db.Create(&mem).Error; err != nil {
		t.Fatal(err)
	}
	disk := citypemodel.Attribute{Name: hostDiskTotalBytesAttr, Alias: hostDiskTotalBytesAttr, ValueType: "2"}
	if err := db.Create(&disk).Error; err != nil {
		t.Fatal(err)
	}
	bad := valuemodel.ValueText{CIID: 1, AttrID: disk.ID, Value: "32GB"}
	if err := db.Create(&bad).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateHostAttributeTypes(context.Background(), db, false); err == nil {
		t.Fatal("expected non-numeric byte value to fail validation")
	}
	var attr citypemodel.Attribute
	if err := db.First(&attr, mem.ID).Error; err != nil {
		t.Fatal(err)
	}
	if attr.ValueType != "2" {
		t.Fatalf("mem value_type changed to %q after failed run", attr.ValueType)
	}
	var textCount int64
	if err := db.Model(&valuemodel.ValueText{}).Where("attr_id = ?", disk.ID).Count(&textCount).Error; err != nil {
		t.Fatal(err)
	}
	if textCount != 1 {
		t.Fatalf("text rows = %d, want 1 after failed run", textCount)
	}
}
