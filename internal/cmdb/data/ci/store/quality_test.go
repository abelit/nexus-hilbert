package store

import (
	"context"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestQualityReportCountsCoverageAndIntegrity(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}, &citypemodel.RelationType{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	types := []citypemodel.CIType{
		{Name: "host", Alias: "host", Enabled: true},
		{Name: "platform", Alias: "platform", Enabled: true},
		{Name: "cluster", Alias: "cluster", Enabled: true},
		{Name: "service_instance", Alias: "si", Enabled: true},
	}
	for i := range types {
		if err := db.Create(&types[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	attrs := []citypemodel.Attribute{
		{Name: "host_kind", ValueType: "2", IsChoice: true, IsIndex: true},
		{Name: "platform_type", ValueType: "2", IsChoice: true, IsIndex: true},
		{Name: "cluster_type", ValueType: "2", IsChoice: true, IsIndex: true},
		{Name: "lifecycle_status", ValueType: "2", IsChoice: true, IsIndex: true},
		{Name: "environment", ValueType: "2", IsIndex: true},
		{Name: "owner_team", ValueType: "2", IsIndex: true},
		{Name: "criticality", ValueType: "2", IsIndex: true},
	}
	for i := range attrs {
		if err := db.Create(&attrs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Bindings: host carries kind + governance, platform/cluster type, service_instance lifecycle.
	bindings := []citypemodel.CITypeAttribute{
		{TypeID: types[0].ID, AttrID: attrs[0].ID}, {TypeID: types[0].ID, AttrID: attrs[4].ID},
		{TypeID: types[0].ID, AttrID: attrs[5].ID}, {TypeID: types[0].ID, AttrID: attrs[6].ID},
		{TypeID: types[1].ID, AttrID: attrs[1].ID},
		{TypeID: types[2].ID, AttrID: attrs[2].ID},
		{TypeID: types[3].ID, AttrID: attrs[3].ID},
	}
	for i := range bindings {
		if err := db.Create(&bindings[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	ciSeed := []struct {
		id, typeID model.ID
	}{
		{100, types[0].ID}, {101, types[0].ID},
		{200, types[1].ID}, {300, types[2].ID},
		{400, types[3].ID}, {401, types[3].ID},
	}
	for _, seed := range ciSeed {
		ci := cimodel.CI{TypeID: seed.typeID, PropsJSON: "{}"}
		ci.ID = seed.id
		if err := db.Create(&ci).Error; err != nil {
			t.Fatal(err)
		}
	}
	values := []struct {
		ciID, attrID model.ID
		text         string
	}{
		{100, attrs[0].ID, "physical_server"}, {100, attrs[4].ID, "prod"}, {100, attrs[5].ID, "ops"}, {100, attrs[6].ID, "high"},
		{200, attrs[1].ID, "public_cloud"},
		{300, attrs[2].ID, "kubernetes"},
		{400, attrs[3].ID, "in_use"},
	}
	for _, v := range values {
		if err := db.Create(&value.ValueIndexText{CIID: v.ciID, AttrID: v.attrID, Value: v.text}).Error; err != nil {
			t.Fatal(err)
		}
	}
	rtRun := citypemodel.RelationType{Name: "RUNS_ON", Category: "runtime", Direction: "dst_to_src", PropagatesDefault: true, WeightDefault: 1}
	if err := db.Create(&rtRun).Error; err != nil {
		t.Fatal(err)
	}
	rtContains := citypemodel.RelationType{Name: "CONTAINS", Category: "structure", Direction: "src_to_dst"}
	if err := db.Create(&rtContains).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rels := []cimodel.Relation{
		{FirstCIID: 400, SecondCIID: 100, RelationTypeID: rtRun.ID, EvidenceSource: "manual", ObservedAt: &now},
		{FirstCIID: 999, SecondCIID: 100, RelationTypeID: rtRun.ID, EvidenceSource: "legacy"},
		{FirstCIID: 100, SecondCIID: 100, RelationTypeID: rtContains.ID, EvidenceSource: ""},
	}
	for i := range rels {
		if err := db.Create(&rels[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	identities := []projectionmodel.ExternalIdentity{
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s1", CIID: 100, CanonicalKey: "k1", IdentityState: "active"},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s2", CIID: 101, CanonicalKey: "k2", IdentityState: "retired"},
	}
	for i := range identities {
		if err := db.Create(&identities[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	report, err := NewRepo(db).QualityReport(context.Background())
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if report.Models != 4 || report.Instances != 6 || report.Relations != 3 {
		t.Fatalf("counts = models %d instances %d relations %d", report.Models, report.Instances, report.Relations)
	}
	if report.Hosts.Total != 2 || report.Hosts.WithValue != 1 || report.Hosts.Missing != 1 || report.Hosts.Values["physical_server"] != 1 {
		t.Fatalf("host coverage = %+v", report.Hosts)
	}
	if report.Platforms.WithValue != 1 || report.Platforms.Values["public_cloud"] != 1 {
		t.Fatalf("platform coverage = %+v", report.Platforms)
	}
	if report.Clusters.WithValue != 1 || report.Clusters.Values["kubernetes"] != 1 {
		t.Fatalf("cluster coverage = %+v", report.Clusters)
	}
	if report.ServiceInstances.Total != 2 || report.ServiceInstances.WithHost != 1 || report.ServiceInstances.MissingHost != 1 {
		t.Fatalf("service instance coverage = %+v", report.ServiceInstances)
	}
	if report.Governance["host.environment"].WithValue != 1 || report.Governance["host.environment"].Missing != 1 {
		t.Fatalf("governance = %+v", report.Governance)
	}
	rq := report.RelationQuality
	if rq.Total != 3 || rq.ByType["RUNS_ON"] != 2 || rq.ByType["CONTAINS"] != 1 ||
		rq.OrphanEndpoints != 1 || rq.SelfLoops != 1 || rq.MissingEvidence != 1 || rq.LegacyEvidence != 1 || rq.MissingObservedAt != 2 {
		t.Fatalf("relation quality = %+v", rq)
	}
	if report.Identity.Total != 2 || report.Identity.ByState["active"] != 1 || report.Identity.ByState["retired"] != 1 || report.Identity.Stale != 1 {
		t.Fatalf("identity quality = %+v", report.Identity)
	}
	if report.Lifecycle["service_instance.in_use"] != 1 || report.Lifecycle["service_instance.missing"] != 1 || report.Lifecycle["service_instance.total"] != 2 {
		t.Fatalf("lifecycle = %+v", report.Lifecycle)
	}

	// Quality snapshots persist the rendered report for trend inspection.
	repo := NewRepo(db)
	saved, err := repo.SaveQualitySnapshot(context.Background(), *report)
	if err != nil || saved.ID == 0 || saved.Report.Hosts.WithValue != 1 {
		t.Fatalf("SaveQualitySnapshot = %+v, err = %v", saved, err)
	}
	history, err := repo.ListQualitySnapshots(context.Background(), 10)
	if err != nil || len(history) != 1 || history[0].ID != saved.ID || history[0].Report.Hosts.Total != 2 {
		t.Fatalf("ListQualitySnapshots = %+v, err = %v", history, err)
	}
}
