package store

import (
	"context"
	"fmt"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ci "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type lineageResolver struct {
	cibiz.TypeResolver
	types map[string]ct.CIType
}

func (r lineageResolver) ResolveForCI(_ context.Context, ref string) (*cibiz.AttributeSet, error) {
	return &cibiz.AttributeSet{Type: r.types[ref], Specs: map[model.ID]cibiz.AttributeSpec{
		9: {ID: 9, Name: "name"}, 10: {ID: 10, Name: "hostname", IsPassword: true},
	}}, nil
}

func TestLineageRead(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&ct.CIType{}, &ct.RelationType{}, &ct.CITypeRelation{}); err != nil {
		t.Fatal(err)
	}
	save := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	types := map[string]ct.CIType{}
	makeCI := func(name, tenant string) ci.CI {
		m := ct.CIType{Name: name, Alias: name, Enabled: true, UniqueID: 8}
		save(&m)
		types[fmt.Sprint(m.ID)] = m
		n := ci.CI{TypeID: m.ID, PropsJSON: "{}", TenantID: tenant}
		if err := db.WithContext(tenantctx.With(context.Background(), tenantctx.Tenant{TenantID: tenant})).Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	app := makeCI("application", "")
	svc := makeCI("application_service", "")
	caller := makeCI("business_service", "")
	group := makeCI("deployment_group", "")
	sibling := makeCI("sibling", "")
	other := makeCI("private", "other")
	host := makeCI("host", "")
	retired := makeCI("retired", "")
	stale := makeCI("stale", "")
	save(&value.ValueIndexText{CIID: svc.ID, AttrID: 9, Value: "orders"})
	save(&value.ValueIndexText{CIID: host.ID, AttrID: 10, Value: "hidden"})
	save(&ci.LayerMapping{Batch: "service-layers", SourceModel: "application", TargetModel: "application_service", SourceCIID: app.ID, TargetCIID: svc.ID})
	for _, n := range []ci.CI{app, svc} {
		save(&value.ValueIndexText{CIID: n.ID, AttrID: 8, Value: "id-1"})
	}
	connect := func(a, b ci.CI, p string, until *time.Time) model.ID {
		rt := ct.RelationType{Name: p, Category: "runtime"}
		save(&rt)
		save(&ct.CITypeRelation{ParentID: a.TypeID, ChildID: b.TypeID, RelationTypeID: rt.ID})
		e := ci.Relation{FirstCIID: a.ID, SecondCIID: b.ID, RelationTypeID: rt.ID, EvidenceSource: "manual", ValidTo: until}
		save(&e)
		return e.ID
	}
	past := time.Now().Add(-time.Hour)
	connect(caller, svc, "CONTAINS", nil)
	connect(caller, sibling, "OTHER", nil)
	deploy := connect(svc, group, "DEPLOYED_TO", nil)
	connect(group, host, "RUNS_ON", nil)
	connect(sibling, host, "SHARED", nil)
	connect(svc, stale, "EXPIRED", &past)
	connect(svc, other, "FOREIGN", nil)
	connect(svc, retired, "REMOVED", nil)
	if err := db.Delete(&retired).Error; err != nil {
		t.Fatal(err)
	}
	get := func() *cibiz.Lineage {
		t.Helper()
		uc := cibiz.NewUsecase(NewRepo(db), lineageResolver{types: types}, nil).WithACLMode(cibiz.ACLModeEnforce)
		g, err := uc.InstanceLineage(context.Background(), cibiz.ACLSubject{Role: "viewer"}, svc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := get()
	if len(g.Nodes) != 5 || len(g.Edges) != 4 || g.Nodes[0].Name != "orders" || g.Filtered || g.Truncated {
		t.Fatalf("unexpected graph %+v", g)
	}
	for _, n := range g.Nodes {
		if n.Name == "hidden" || n.ID == sibling.ID || n.ID == other.ID || n.ID == retired.ID || n.ID == stale.ID {
			t.Fatalf("unexpected node %+v", n)
		}
	}
	for _, e := range g.Edges {
		if e.Status == "pending" || (e.Source == caller.ID && !e.Upstream) || (e.ID == deploy && !e.Downstream) {
			t.Fatalf("bad edge %+v", e)
		}
	}
	if err := db.Model(&value.ValueIndexText{}).Where("ci_id=? AND attr_id=8", app.ID).Update("value", "ID-1").Error; err != nil {
		t.Fatal(err)
	}
	if g = get(); len(g.Edges) != 3 {
		t.Fatalf("unverified mapping %+v", g.Edges)
	}
	dr := makeCI("dr_protection_group", "")
	member := connect(dr, group, "HAS_MEMBER", nil)
	var membership ci.Relation
	if err := db.First(&membership, member).Error; err != nil {
		t.Fatal(err)
	}
	save(&ci.Relation{FirstCIID: dr.ID, SecondCIID: sibling.ID, RelationTypeID: membership.RelationTypeID, EvidenceSource: "manual"})
	g = get()
	if len(g.Nodes) != 5 || len(g.Edges) != 4 {
		t.Fatalf("expected just the protection group, got %+v", g)
	}
	for _, e := range g.Edges {
		if e.Source == dr.ID && (e.ID != member || e.Target != group.ID || !e.Downstream || e.Status != "established") {
			t.Fatalf("unexpected protection group link %+v", e)
		}
	}
	save(&ci.ACLPolicy{SubjectType: "role", SubjectID: "viewer", ResourceType: cibiz.ACLResourceRelation, ResourceID: deploy, Action: "read", Effect: "deny"})
	save(&ci.ACLPolicy{SubjectType: "role", SubjectID: "viewer", ResourceType: cibiz.ACLResourceCI, ResourceID: caller.ID, Action: "read", Effect: "deny"})
	if g = get(); len(g.Nodes) != 1 || len(g.Edges) != 0 || !g.Filtered || len(g.Gaps) != 0 {
		t.Fatalf("access filtered graph %+v", g)
	}
}
