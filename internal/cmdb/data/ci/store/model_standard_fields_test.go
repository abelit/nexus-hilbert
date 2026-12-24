package store

import (
	"context"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestBackfillModelAliasesFillsFromNamePreservingExisting(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	type seeded struct {
		model citypemodel.CIType
		attrs map[string]citypemodel.Attribute
	}
	models := map[string]seeded{}
	for _, modelName := range cibiz.BuiltinStandardModels() {
		ct, attrs := seedApplyModel(t, db, string(modelName), "uid", []applyAttrSeed{
			{name: "uid", typ: "2", indexed: true, unique: true, required: true},
			{name: "name", typ: "2", indexed: true},
			{name: "alias", typ: "2", indexed: true},
		})
		models[string(modelName)] = seeded{model: ct, attrs: attrs}
	}
	hostSeed := models[string(cibiz.ModelHost)]
	hostCI := seedApplyCI(t, db, hostSeed.model, hostSeed.attrs, map[string]any{
		"uid": "host-uid-1", "name": "host-one",
	})
	dbSeed := models[string(cibiz.ModelDatabase)]
	dbCI := seedApplyCI(t, db, dbSeed.model, dbSeed.attrs, map[string]any{
		"uid": "db-uid-1", "name": "db-one", "alias": "existing-alias",
	})

	ctx := context.Background()
	dry, err := BackfillModelAliases(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.TotalAliases != 1 {
		t.Fatalf("dry report = %+v, want 1 alias", dry)
	}
	if got := applyValueByAttr(t, db, hostCI.ID, hostSeed.attrs["alias"].ID); got != nil {
		t.Fatalf("dry run wrote host.alias = %v", got)
	}

	applied, err := BackfillModelAliases(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.TotalAliases != 1 {
		t.Fatalf("apply report = %+v, want 1 alias", applied)
	}
	if got := applyValueByAttr(t, db, hostCI.ID, hostSeed.attrs["alias"].ID); got != "host-one" {
		t.Fatalf("host.alias = %v", got)
	}
	if got := applyValueByAttr(t, db, dbCI.ID, dbSeed.attrs["alias"].ID); got != "existing-alias" {
		t.Fatalf("database.alias = %v, want existing alias preserved", got)
	}

	again, err := BackfillModelAliases(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.TotalAliases != 0 {
		t.Fatalf("second apply = %+v, want no changes", again)
	}
}

func TestBackfillModelUUIDsUsesExistingUUIDOrDeterministicFallback(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	type seeded struct {
		model citypemodel.CIType
		attrs map[string]citypemodel.Attribute
	}
	models := map[string]seeded{}
	for _, modelName := range cibiz.BuiltinStandardModels() {
		ct, attrs := seedApplyModel(t, db, string(modelName), "uid", []applyAttrSeed{
			{name: "uid", typ: "2", indexed: true, unique: true, required: true},
			{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
			{name: "name", typ: "2", indexed: true},
		})
		models[string(modelName)] = seeded{model: ct, attrs: attrs}
	}
	hostSeed := models[string(cibiz.ModelHost)]
	hostCI := seedApplyCI(t, db, hostSeed.model, hostSeed.attrs, map[string]any{
		"uid": "host-uid-1", "name": "host-one",
	})
	platformSeed := models[string(cibiz.ModelPlatform)]
	platformUUID := "33c66667-dbec-460d-b3ad-30a3a78230bf"
	platformCI := seedApplyCI(t, db, platformSeed.model, platformSeed.attrs, map[string]any{
		"uid": platformUUID, "name": "platform-one",
	})
	dbSeed := models[string(cibiz.ModelDatabase)]
	dbUUID := "b38f1154-9447-4a3a-b915-169e456d223e"
	dbCI := seedApplyCI(t, db, dbSeed.model, dbSeed.attrs, map[string]any{
		"uid": dbUUID, "uuid": dbUUID, "name": "db-one",
	})

	ctx := context.Background()
	dry, err := BackfillModelUUIDs(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.TotalUUIDs != 2 {
		t.Fatalf("dry report = %+v, want 2 uuids", dry)
	}
	if got := applyValueByAttr(t, db, hostCI.ID, hostSeed.attrs["uuid"].ID); got != nil {
		t.Fatalf("dry run wrote host.uuid = %v", got)
	}

	applied, err := BackfillModelUUIDs(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.TotalUUIDs != 2 {
		t.Fatalf("apply report = %+v, want 2 uuids", applied)
	}
	hostUUID := applyValueByAttr(t, db, hostCI.ID, hostSeed.attrs["uuid"].ID)
	if hostUUID != deterministicModelUUID(string(cibiz.ModelHost), "host-uid-1") {
		t.Fatalf("host.uuid = %v", hostUUID)
	}
	if u, ok := hostUUID.(string); !ok || len(u) != 36 {
		t.Fatalf("host.uuid is not a UUID: %v", hostUUID)
	}
	if got := applyValueByAttr(t, db, platformCI.ID, platformSeed.attrs["uuid"].ID); got != platformUUID {
		t.Fatalf("platform.uuid = %v, want %v", got, platformUUID)
	}
	if got := applyValueByAttr(t, db, dbCI.ID, dbSeed.attrs["uuid"].ID); got != dbUUID {
		t.Fatalf("database.uuid = %v, want existing %v", got, dbUUID)
	}
	again, err := BackfillModelUUIDs(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.TotalUUIDs != 0 {
		t.Fatalf("second apply = %+v, want no changes", again)
	}
}
