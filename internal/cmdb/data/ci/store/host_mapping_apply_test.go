package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type applyAttrSeed struct {
	name     string
	typ      string
	indexed  bool
	unique   bool
	required bool
}

func seedApplyModel(t *testing.T, db *gorm.DB, name string, uniqueName string, seeds []applyAttrSeed) (citypemodel.CIType, map[string]citypemodel.Attribute) {
	t.Helper()
	attrs := map[string]citypemodel.Attribute{}
	for _, seed := range seeds {
		a := citypemodel.Attribute{
			Name: seed.name, Alias: seed.name, ValueType: seed.typ,
			IsIndex: seed.indexed, IsUnique: seed.unique,
		}
		if err := db.Create(&a).Error; err != nil {
			t.Fatalf("create attr %s: %v", seed.name, err)
		}
		attrs[seed.name] = a
	}
	unique := attrs[uniqueName]
	ct := citypemodel.CIType{Name: name, Alias: name, UniqueID: unique.ID, Enabled: true}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("create model %s: %v", name, err)
	}
	for _, seed := range seeds {
		a := attrs[seed.name]
		b := citypemodel.CITypeAttribute{
			TypeID: ct.ID, AttrID: a.ID, DefaultShow: true,
			IsRequired: seed.required, Ownership: citypemodel.OwnershipCurated,
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatalf("bind %s.%s: %v", name, seed.name, err)
		}
	}
	return ct, attrs
}

func seedApplyCI(t *testing.T, db *gorm.DB, ct citypemodel.CIType, attrs map[string]citypemodel.Attribute, values map[string]any) cimodel.CI {
	t.Helper()
	ci := cimodel.CI{TypeID: ct.ID, PropsJSON: "{}"}
	if err := db.Create(&ci).Error; err != nil {
		t.Fatalf("create CI %s: %v", ct.Name, err)
	}
	for name, raw := range values {
		a, ok := attrs[name]
		if !ok {
			t.Fatalf("unknown attr %s.%s", ct.Name, name)
		}
		if err := insertApplyValue(db, ci.ID, a, raw); err != nil {
			t.Fatalf("insert %s.%s: %v", ct.Name, name, err)
		}
	}
	return ci
}

func insertApplyValue(db *gorm.DB, ciID model.ID, a citypemodel.Attribute, raw any) error {
	switch value.ValueType(a.ValueType) {
	case value.TypeInt:
		return db.Create(&value.ValueIndexInt{CIID: ciID, AttrID: a.ID, Value: model.Int32(raw.(int))}).Error
	case value.TypeFloat:
		return db.Create(&value.ValueIndexFloat{CIID: ciID, AttrID: a.ID, Value: raw.(float64)}).Error
	case value.TypeDateTime:
		ts := raw.(time.Time)
		return db.Create(&value.ValueIndexDateTime{CIID: ciID, AttrID: a.ID, Value: ts}).Error
	default:
		if a.IsIndex {
			return db.Create(&value.ValueIndexText{CIID: ciID, AttrID: a.ID, Value: raw.(string)}).Error
		}
		return db.Create(&value.ValueText{CIID: ciID, AttrID: a.ID, Value: raw.(string)}).Error
	}
}

func applyValueByAttr(t *testing.T, db *gorm.DB, ciID model.ID, attrID model.ID) any {
	t.Helper()
	rows, err := (&Repo{db: db}).LoadValueRows(context.Background(), ciID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.AttrID != attrID {
			continue
		}
		switch row.Table {
		case value.TableIndexIntegers:
			return int64(row.Int)
		case value.TableIndexFloats:
			return row.Float
		case value.TableIndexDateTime:
			return row.Time
		default:
			return row.Text
		}
	}
	return nil
}

func TestApplyHostMappingCreatesHostIdentitiesRelationsAndServiceLifecycle(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	runOn := citypemodel.RelationType{Name: "RUNS_ON"}
	if err := db.Create(&runOn).Error; err != nil {
		t.Fatal(err)
	}

	server, serverAttrs := seedApplyModel(t, db, "server", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "host_name", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
		{name: "data_status", typ: "2", indexed: true},
		{name: "status", typ: "2", indexed: true},
		{name: "os_type", typ: "2", indexed: true},
		{name: "cpu_count", typ: "0", indexed: true},
		{name: "ip", typ: "2", indexed: true},
	})
	host, hostAttrs := seedApplyModel(t, db, "host", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "host_uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "external_id", typ: "2", indexed: true, unique: true, required: true},
		{name: "host_kind", typ: "2", indexed: true, required: true},
		{name: "name", typ: "2", indexed: true},
		{name: "hostname", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
		{name: "lifecycle_status", typ: "2", indexed: true},
		{name: "criticality", typ: "2", indexed: true},
		{name: "owner_team", typ: "2", indexed: true},
		{name: "source_system", typ: "2", indexed: true},
		{name: "observed_at", typ: "3", indexed: true},
		{name: "kind_evidence_source", typ: "2", indexed: true},
		{name: "kind_observed_at", typ: "3", indexed: true},
		{name: "kind_confidence", typ: "1"},
		{name: "os", typ: "2", indexed: true},
		{name: "cpu_count", typ: "0", indexed: true},
	})
	appInstance, appAttrs := seedApplyModel(t, db, "app_instance", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "data_status", typ: "2", indexed: true},
	})
	serviceInstance, svcAttrs := seedApplyModel(t, db, "service_instance", "service_instance_code", []applyAttrSeed{
		{name: "service_instance_code", typ: "2", indexed: true, unique: true, required: true},
		{name: "lifecycle_status", typ: "2", indexed: true},
		{name: "source_system", typ: "2", indexed: true},
		{name: "observed_at", typ: "3", indexed: true},
	})
	database, dbAttrs := seedApplyModel(t, db, "database", "database_code", []applyAttrSeed{
		{name: "database_code", typ: "2", indexed: true, unique: true, required: true},
	})

	srvCI := seedApplyCI(t, db, server, serverAttrs, map[string]any{
		"uuid": "uuid-server-1", "name": "srv-1", "host_name": "srv-1.local",
		"environment": "prod", "data_status": "active", "status": "active",
		"os_type": "Linux", "cpu_count": 16, "ip": "10.0.0.1",
	})
	appCI := seedApplyCI(t, db, appInstance, appAttrs, map[string]any{
		"uuid": "uuid-app-1", "data_status": "active",
	})
	svcCI := seedApplyCI(t, db, serviceInstance, svcAttrs, map[string]any{
		"service_instance_code": "uuid-app-1", "lifecycle_status": "planned",
	})
	dbCI := seedApplyCI(t, db, database, dbAttrs, map[string]any{"database_code": "db-1"})

	m2m := "2"
	for _, rule := range []citypemodel.CITypeRelation{
		{ParentID: serviceInstance.ID, ChildID: host.ID, RelationTypeID: runOn.ID, Constraint: &m2m},
		{ParentID: database.ID, ChildID: host.ID, RelationTypeID: runOn.ID, Constraint: &m2m},
	} {
		if err := db.Create(&rule).Error; err != nil {
			t.Fatalf("create type relation: %v", err)
		}
	}
	for _, rel := range []cimodel.Relation{
		{FirstCIID: appCI.ID, SecondCIID: srvCI.ID, RelationTypeID: runOn.ID},
		{FirstCIID: dbCI.ID, SecondCIID: srvCI.ID, RelationTypeID: runOn.ID},
	} {
		if err := db.Create(&rel).Error; err != nil {
			t.Fatalf("seed legacy relation: %v", err)
		}
	}

	ctx := context.Background()
	dry, err := ApplyHostMapping(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.CreatedTargets != 1 || dry.RelationsCreated != 2 || dry.IdentitiesCreated != 2 {
		t.Fatalf("dry report = %+v", dry)
	}
	if n := countCIs(t, db, host.ID); n != 0 {
		t.Fatalf("dry run created %d host CIs", n)
	}
	if n := countCIs(t, db, serviceInstance.ID); n != 1 {
		t.Fatalf("dry run changed service_instance count to %d", n)
	}

	applied, err := ApplyHostMapping(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.CreatedTargets != 1 || applied.RelationsCreated != 2 || applied.IdentitiesCreated != 2 || applied.ServiceInstancesUpdated != 1 {
		t.Fatalf("apply report = %+v", applied)
	}
	if applied.ReviewCount != 0 {
		t.Fatalf("review count = %d", applied.ReviewCount)
	}
	var hostCI cimodel.CI
	if err := db.Where("type_id = ?", host.ID).First(&hostCI).Error; err != nil {
		t.Fatalf("load created host: %v", err)
	}
	for name, want := range map[string]any{
		"uuid":             "uuid-server-1",
		"host_uuid":        "uuid-server-1",
		"external_id":      "legacy:server:uuid-server-1",
		"host_kind":        "physical_server",
		"name":             "srv-1",
		"hostname":         "srv-1.local",
		"environment":      "prod",
		"lifecycle_status": "in_use",
		"criticality":      "medium",
		"owner_team":       "unassigned",
	} {
		got := applyValueByAttr(t, db, hostCI.ID, hostAttrs[name].ID)
		if got != want {
			t.Fatalf("host.%s = %v, want %v", name, got, want)
		}
	}
	if got := applyValueByAttr(t, db, hostCI.ID, hostAttrs["cpu_count"].ID); got != int64(16) {
		t.Fatalf("host.cpu_count = %v, want 16", got)
	}
	if got := applyValueByAttr(t, db, svcCI.ID, svcAttrs["lifecycle_status"].ID); got != "in_use" {
		t.Fatalf("service_instance.lifecycle_status = %v, want in_use", got)
	}

	var identities []projectionmodel.ExternalIdentity
	if err := db.Where("source_system = ? AND source_entity_type IN ?", "legacy", []string{"server", "app_instance"}).
		Order("source_entity_type").Find(&identities).Error; err != nil {
		t.Fatal(err)
	}
	if len(identities) != 2 {
		t.Fatalf("identities = %+v, want 2", identities)
	}
	var targetRelations int64
	if err := db.Model(&cimodel.Relation{}).
		Where("(first_ci_id = ? AND second_ci_id = ?) OR (first_ci_id = ? AND second_ci_id = ?)",
			svcCI.ID, hostCI.ID, dbCI.ID, hostCI.ID).
		Count(&targetRelations).Error; err != nil {
		t.Fatal(err)
	}
	if targetRelations != 2 {
		t.Fatalf("target relations = %d, want 2", targetRelations)
	}

	again, err := ApplyHostMapping(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.CreatedTargets != 0 || again.UpdatedTargets != 0 || again.ServiceInstancesUpdated != 0 || again.RelationsCreated != 0 || again.IdentitiesCreated != 0 {
		t.Fatalf("second apply = %+v, want no changes", again)
	}
	if again.ReviewCount != 0 || again.UnchangedTargets != 1 || again.IdentitiesExisting != 2 || again.RelationsExisting != 2 {
		t.Fatalf("second apply counts = %+v", again)
	}
}

func TestClassifyVirtualPlatformLegacyProviders(t *testing.T) {
	cases := []struct {
		provider, name, alias string
		want                  string
		ok                    bool
	}{
		{"VMWare", "vcenter-1", "", "virtualization", true},
		{"深信服", "深信服超融合", "", "hci", true},
		{"华为云", "华为私有云", "", "private_cloud", true},
		{"unknown", "legacy platform", "", "", false},
	}
	for _, tc := range cases {
		got, _, ok := classifyVirtualPlatform(tc.provider, tc.name, tc.alias)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("classify(%q,%q,%q) = %q/%v, want %q/%v", tc.provider, tc.name, tc.alias, got, ok, tc.want, tc.ok)
		}
	}
}

func TestApplyHostMappingResolvesHostReviewOverride(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate CI: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.CITypeRelation{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	host, hostAttrs := seedApplyModel(t, db, "host", "uuid", []applyAttrSeed{
		{name: "uuid", typ: "2", indexed: true, unique: true, required: true},
		{name: "host_uuid", typ: "2", indexed: true, unique: true},
		{name: "external_id", typ: "2", indexed: true, unique: true, required: true},
		{name: "host_kind", typ: "2", indexed: true},
		{name: "name", typ: "2", indexed: true},
		{name: "hostname", typ: "2", indexed: true},
		{name: "environment", typ: "2", indexed: true},
		{name: "lifecycle_status", typ: "2", indexed: true},
		{name: "criticality", typ: "2", indexed: true},
		{name: "owner_team", typ: "2", indexed: true},
		{name: "source_system", typ: "2", indexed: true},
		{name: "observed_at", typ: "3", indexed: true},
		{name: "kind_evidence_source", typ: "2", indexed: true},
		{name: "kind_observed_at", typ: "3", indexed: true},
		{name: "kind_confidence", typ: "1"},
	})
	existing := seedApplyCI(t, db, host, hostAttrs, map[string]any{
		"uuid": "uuid-existing-host", "external_id": "manager:device:fp-existing",
		"name": "grafana", "hostname": "grafana",
	})

	ctx := context.Background()
	dry, err := ApplyHostMapping(ctx, db, true, HostMappingApplyOptions{
		HostKinds: map[model.ID]string{existing.ID: "virtual_machine"},
	})
	if err != nil {
		t.Fatalf("dry run override: %v", err)
	}
	if dry.Planned != 1 || dry.ReviewCount != 0 {
		t.Fatalf("dry override report = %+v", dry)
	}
	if n := countCIs(t, db, host.ID); n != 1 {
		t.Fatalf("dry override created duplicate hosts: %d", n)
	}

	applied, err := ApplyHostMapping(ctx, db, false, HostMappingApplyOptions{
		HostKinds: map[model.ID]string{existing.ID: "virtual_machine"},
	})
	if err != nil {
		t.Fatalf("apply override: %v", err)
	}
	if applied.UpdatedTargets != 1 || applied.ReviewCount != 0 || applied.IdentitiesCreated != 1 {
		t.Fatalf("apply override report = %+v", applied)
	}
	if n := countCIs(t, db, host.ID); n != 1 {
		t.Fatalf("apply override duplicated host: %d", n)
	}
	if got := applyValueByAttr(t, db, existing.ID, hostAttrs["host_kind"].ID); got != "virtual_machine" {
		t.Fatalf("host_kind = %v, want virtual_machine", got)
	}
	if got := applyValueByAttr(t, db, existing.ID, hostAttrs["external_id"].ID); got != "manager:device:fp-existing" {
		t.Fatalf("external_id = %v, want existing manager device identity preserved", got)
	}
	if got := applyValueByAttr(t, db, existing.ID, hostAttrs["host_uuid"].ID); got != "uuid-existing-host" {
		t.Fatalf("host_uuid = %v", got)
	}
}
