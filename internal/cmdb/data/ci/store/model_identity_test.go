package store

import (
	"context"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestNormalizeModelIdentitySwitchesKeysAndBackfillsValues(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeInheritance{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}

	uuidAttr := citypemodel.Attribute{Name: "uuid", Alias: "ID", ValueType: "2", IsUnique: true, IsIndex: true}
	nameAttr := citypemodel.Attribute{Name: "name", Alias: "名称", ValueType: "2", IsIndex: true}
	if err := db.Create(&uuidAttr).Error; err != nil {
		t.Fatalf("seed uuid: %v", err)
	}
	if err := db.Create(&nameAttr).Error; err != nil {
		t.Fatalf("seed name: %v", err)
	}

	service, attrs := seedApplyModel(t, db, "application_service", "application_service_code", []applyAttrSeed{
		{name: "application_service_code", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "alias", typ: "2", indexed: true},
		{name: "uuid", typ: "2", indexed: true, unique: true},
	})
	// The shared uuid/name attributes are the dictionary rows seeded above.
	attrs["uuid"] = uuidAttr
	attrs["name"] = nameAttr
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", service.ID, attrs["uuid"].ID).
		Update("attr_id", uuidAttr.ID).Error; err != nil {
		t.Fatalf("bind shared uuid: %v", err)
	}
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", service.ID, attrs["name"].ID).
		Update("attr_id", nameAttr.ID).Error; err != nil {
		t.Fatalf("bind shared name: %v", err)
	}
	alias := attrs["alias"]
	if err := db.Model(&citypemodel.CIType{}).Where("id = ?", service.ID).
		Update("show_id", alias.ID).Error; err != nil {
		t.Fatalf("set show: %v", err)
	}
	svcCI := seedApplyCI(t, db, service, map[string]citypemodel.Attribute{
		"application_service_code": attrs["application_service_code"],
		"alias":                    alias,
	}, map[string]any{
		"application_service_code": "order-service",
		"alias":                    "订单服务",
	})

	region, regionAttrs := seedApplyModel(t, db, "dcim_region", "region_name", []applyAttrSeed{
		{name: "region_name", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "uuid", typ: "2", indexed: true, unique: true},
	})
	regionAttrs["uuid"] = uuidAttr
	regionAttrs["name"] = nameAttr
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", region.ID, regionAttrs["uuid"].ID).
		Update("attr_id", uuidAttr.ID).Error; err != nil {
		t.Fatalf("bind region uuid: %v", err)
	}
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", region.ID, regionAttrs["name"].ID).
		Update("attr_id", nameAttr.ID).Error; err != nil {
		t.Fatalf("bind region name: %v", err)
	}
	regionCI := seedApplyCI(t, db, region, map[string]citypemodel.Attribute{
		"region_name": regionAttrs["region_name"],
	}, map[string]any{"region_name": "cn-north"})

	ctx := context.Background()
	dry, err := NormalizeModelIdentity(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.ModelsUpdated != 2 || dry.UniqueChanged != 2 || dry.ShowChanged != 2 {
		t.Fatalf("dry report = %+v", dry)
	}
	if dry.TotalUUIDs != 2 || dry.TotalNames != 2 {
		t.Fatalf("dry backfills = %+v", dry)
	}
	var unchanged citypemodel.CIType
	if err := db.First(&unchanged, service.ID).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.UniqueID == uuidAttr.ID {
		t.Fatal("dry run changed application_service unique_id")
	}

	applied, err := NormalizeModelIdentity(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.ModelsUpdated != 2 || applied.UniqueChanged != 2 || applied.ShowChanged != 2 {
		t.Fatalf("apply report = %+v", applied)
	}
	var updated citypemodel.CIType
	if err := db.First(&updated, service.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.UniqueID != uuidAttr.ID || updated.ShowID == nil || *updated.ShowID != nameAttr.ID {
		t.Fatalf("application_service identity = %d/%v, want uuid/name", updated.UniqueID, updated.ShowID)
	}
	var regionUpdated citypemodel.CIType
	if err := db.First(&regionUpdated, region.ID).Error; err != nil {
		t.Fatal(err)
	}
	if regionUpdated.UniqueID != uuidAttr.ID || regionUpdated.ShowID == nil || *regionUpdated.ShowID != nameAttr.ID {
		t.Fatalf("dcim_region identity = %d/%v, want uuid/name", regionUpdated.UniqueID, regionUpdated.ShowID)
	}

	wantSvcUUID := cibiz.DeterministicUUID("application_service", "order-service")
	if got := applyValueByAttr(t, db, svcCI.ID, uuidAttr.ID); got != wantSvcUUID {
		t.Fatalf("application_service uuid = %v, want %v", got, wantSvcUUID)
	}
	if got := applyValueByAttr(t, db, svcCI.ID, nameAttr.ID); got != "订单服务" {
		t.Fatalf("application_service name = %v, want previous display alias", got)
	}
	wantRegionUUID := cibiz.DeterministicUUID("dcim_region", "cn-north")
	if got := applyValueByAttr(t, db, regionCI.ID, uuidAttr.ID); got != wantRegionUUID {
		t.Fatalf("dcim_region uuid = %v, want %v", got, wantRegionUUID)
	}
	if got := applyValueByAttr(t, db, regionCI.ID, nameAttr.ID); got != "cn-north" {
		t.Fatalf("dcim_region name = %v, want previous unique value", got)
	}

	again, err := NormalizeModelIdentity(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.ModelsUpdated != 0 || again.UniqueChanged != 0 || again.ShowChanged != 0 || again.TotalUUIDs != 0 || again.TotalNames != 0 {
		t.Fatalf("second apply = %+v, want no changes", again)
	}
	var _ model.ID
}
