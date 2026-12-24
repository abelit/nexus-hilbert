package store

import (
	"context"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestImpactEdgesReturnsPropagationSemantics(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.RelationType{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}
	ct := citypemodel.CIType{Name: "host", Alias: "host", Enabled: true}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("create type: %v", err)
	}
	vm := cimodel.CI{TypeID: ct.ID, PropsJSON: "{}"}
	phys := cimodel.CI{TypeID: ct.ID, PropsJSON: "{}"}
	deleted := cimodel.CI{TypeID: ct.ID, PropsJSON: "{}"}
	for i, ci := range []*cimodel.CI{&vm, &phys, &deleted} {
		if err := db.Create(ci).Error; err != nil {
			t.Fatalf("create ci %d: %v", i, err)
		}
	}
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	rt := citypemodel.RelationType{Name: "RUNS_ON", Category: "runtime", Direction: "dst_to_src", PropagatesDefault: true, WeightDefault: 1}
	if err := db.Create(&rt).Error; err != nil {
		t.Fatalf("create relation type: %v", err)
	}
	rel := cimodel.Relation{FirstCIID: vm.ID, SecondCIID: phys.ID, RelationTypeID: rt.ID, EvidenceSource: "manual"}
	if err := db.Create(&rel).Error; err != nil {
		t.Fatalf("create relation: %v", err)
	}
	deadRel := cimodel.Relation{FirstCIID: vm.ID, SecondCIID: deleted.ID, RelationTypeID: rt.ID}
	if err := db.Create(&deadRel).Error; err != nil {
		t.Fatalf("create dead relation: %v", err)
	}

	repo := NewRepo(db)
	edges, err := repo.ImpactEdges(context.Background(), []model.ID{vm.ID})
	if err != nil {
		t.Fatalf("ImpactEdges: %v", err)
	}
	if len(edges) != 1 {
		t.Fatalf("edges = %+v, want only the live endpoint edge", edges)
	}
	e := edges[0]
	if e.RelationID != rel.ID || e.FirstCIID != vm.ID || e.SecondCIID != phys.ID ||
		e.RelationTypeName != "RUNS_ON" || e.RelationTypeDirection != "dst_to_src" ||
		e.Propagates == nil || !*e.Propagates || e.Weight == nil || *e.Weight != 1 ||
		e.EvidenceSource != "manual" {
		t.Fatalf("edge = %+v", e)
	}
}

func TestImpactDeploymentGroupIsContextOnly(t *testing.T) {
	repo, db := newRelationRepo(t, nil)
	if err := db.AutoMigrate(&citypemodel.CIType{}); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"application_service", "deployment_group", "platform"} {
		row := citypemodel.CIType{Name: name, Alias: name, Enabled: true}
		row.ID = model.ID(701 + i)
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&cimodel.CI{}).Where("id = ?", isolatedA+model.ID(i)).Update("type_id", row.ID).Error; err != nil {
			t.Fatal(err)
		}
	}
	rt := citypemodel.RelationType{Name: "DEPLOYED_TO", PropagatesDefault: true, WeightDefault: 0.7}
	rt.ID = 70
	if err := db.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []model.ID{isolatedB, isolatedC} {
		if err := db.Create(&cimodel.Relation{FirstCIID: isolatedA, SecondCIID: id, RelationTypeID: rt.ID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.ImpactEdges(context.Background(), []model.ID{isolatedA})
	if err != nil || len(got) != 2 || *got[0].Propagates || *got[0].Weight != 0 || !*got[1].Propagates {
		t.Fatalf("deployment impact: %+v, %v", got, err)
	}
}
