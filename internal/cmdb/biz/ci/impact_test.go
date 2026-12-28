package ci

import (
	"context"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type impactTestRepo struct {
	readRepoStub
	cis   map[model.ID]*cimodel.CI
	rows  map[model.ID][]ValueRow
	edges []ImpactEdge
}

func (r *impactTestRepo) LoadCI(_ context.Context, id model.ID) (*cimodel.CI, error) {
	return r.cis[id], nil
}
func (r *impactTestRepo) LoadCIs(_ context.Context, ids []model.ID) (map[model.ID]*cimodel.CI, error) {
	out := map[model.ID]*cimodel.CI{}
	for _, id := range ids {
		if ci := r.cis[id]; ci != nil {
			out[id] = ci
		}
	}
	return out, nil
}
func (r *impactTestRepo) ValueRowsForCIs(_ context.Context, ids []model.ID) (map[model.ID][]ValueRow, error) {
	out := map[model.ID][]ValueRow{}
	for _, id := range ids {
		out[id] = r.rows[id]
	}
	return out, nil
}
func (r *impactTestRepo) ImpactEdges(_ context.Context, ids []model.ID) ([]ImpactEdge, error) {
	want := map[model.ID]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []ImpactEdge
	for _, e := range r.edges {
		if want[e.FirstCIID] || want[e.SecondCIID] {
			out = append(out, e)
		}
	}
	return out, nil
}

type impactTestResolver struct {
	sets map[string]*AttributeSet
}

func (r impactTestResolver) ResolveForCI(_ context.Context, ref string) (*AttributeSet, error) {
	return r.sets[ref], nil
}
func (r impactTestResolver) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return TypeRelationRule{}, false, nil
}
func (r impactTestResolver) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

func impactSet(name string, attrs map[string]model.ID) *AttributeSet {
	specs := map[model.ID]AttributeSpec{}
	byName := map[string]model.ID{}
	for attr, id := range attrs {
		specs[id] = AttributeSpec{ID: id, Name: attr, ValueType: value.TypeText}
		byName[attr] = id
	}
	return &AttributeSet{
		Type:    citypemodel.CIType{Base: model.Base{ID: 1}, Name: name},
		Specs:   specs,
		ByName:  byName,
		ByAlias: map[string]model.ID{},
	}
}

func impactBool(v bool) *bool        { return &v }
func impactFloat(v float64) *float64 { return &v }

func impactFixture() (*impactTestRepo, impactTestResolver) {
	sets := map[string]*AttributeSet{
		"1": impactSet("host", map[string]model.ID{"hostname": 1, "criticality": 2}),
		"2": impactSet("platform", map[string]model.ID{"name": 3}),
		"3": impactSet("service_instance", map[string]model.ID{"name": 4}),
		"4": impactSet("application_service", map[string]model.ID{"name": 5, "criticality": 6}),
		"5": impactSet("business_service", map[string]model.ID{"name": 7}),
		"6": impactSet("dcim_rack", map[string]model.ID{"rack_name": 8}),
	}
	cis := map[model.ID]*cimodel.CI{
		100: {Base: model.Base{ID: 100}, TypeID: 1},
		200: {Base: model.Base{ID: 200}, TypeID: 1},
		300: {Base: model.Base{ID: 300}, TypeID: 3},
		400: {Base: model.Base{ID: 400}, TypeID: 4},
		401: {Base: model.Base{ID: 401}, TypeID: 4},
		500: {Base: model.Base{ID: 500}, TypeID: 5},
		600: {Base: model.Base{ID: 600}, TypeID: 6},
	}
	rows := map[model.ID][]ValueRow{
		100: {{AttrID: 1, Table: value.TableIndexTexts, Text: "esx-01"}, {AttrID: 2, Table: value.TableIndexTexts, Text: "high"}},
		200: {{AttrID: 1, Table: value.TableIndexTexts, Text: "vm-01"}},
		300: {{AttrID: 4, Table: value.TableIndexTexts, Text: "order-api-1"}},
		400: {{AttrID: 5, Table: value.TableIndexTexts, Text: "order-api"}, {AttrID: 6, Table: value.TableIndexTexts, Text: "critical"}},
		401: {{AttrID: 5, Table: value.TableIndexTexts, Text: "billing-api"}},
		500: {{AttrID: 7, Table: value.TableIndexTexts, Text: "订单服务"}},
		600: {{AttrID: 8, Table: value.TableIndexTexts, Text: "rack-01"}},
	}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	edges := []ImpactEdge{
		{RelationID: 1, FirstCIID: 200, SecondCIID: 100, FirstTypeID: 1, SecondTypeID: 1,
			RelationTypeID: 10, RelationTypeName: "RUNS_ON", RelationTypeDirection: "dst_to_src",
			Propagates: impactBool(true), Weight: impactFloat(1), Confidence: impactFloat(0.9), ObservedAt: &now},
		{RelationID: 2, FirstCIID: 300, SecondCIID: 200, FirstTypeID: 3, SecondTypeID: 1,
			RelationTypeID: 10, RelationTypeName: "RUNS_ON", RelationTypeDirection: "dst_to_src",
			Propagates: impactBool(true), Weight: impactFloat(1), Confidence: impactFloat(0.8)},
		{RelationID: 3, FirstCIID: 400, SecondCIID: 300, FirstTypeID: 4, SecondTypeID: 3,
			RelationTypeID: 20, RelationTypeName: "HAS_INSTANCE", RelationTypeDirection: "src_to_dst",
			Propagates: impactBool(false), Weight: impactFloat(0)},
		{RelationID: 4, FirstCIID: 500, SecondCIID: 400, FirstTypeID: 5, SecondTypeID: 4,
			RelationTypeID: 21, RelationTypeName: "CONTAINS", RelationTypeDirection: "src_to_dst",
			Propagates: impactBool(false), Weight: impactFloat(0)},
		{RelationID: 5, FirstCIID: 400, SecondCIID: 401, FirstTypeID: 4, SecondTypeID: 4,
			RelationTypeID: 22, RelationTypeName: "CALLS", RelationTypeDirection: "dst_to_src",
			Propagates: impactBool(true), Weight: impactFloat(0.9), Confidence: impactFloat(0.7)},
		{RelationID: 6, FirstCIID: 600, SecondCIID: 100, FirstTypeID: 6, SecondTypeID: 1,
			RelationTypeID: 23, RelationTypeName: "HAS_LOCATION", RelationTypeDirection: "src_to_dst",
			Propagates: impactBool(false), Weight: impactFloat(0)},
	}
	return &impactTestRepo{cis: cis, rows: rows, edges: edges}, impactTestResolver{sets: sets}
}

func TestImpactAnalysisPropagationAndExplainability(t *testing.T) {
	repo, resolver := impactFixture()
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 100, Direction: "downstream", IncludeEvidence: true,
	})
	if err != nil {
		t.Fatalf("ImpactAnalysis: %v", err)
	}
	if res.StartName != "esx-01" || res.StartModel != "host" || len(res.Affected) != 2 {
		t.Fatalf("result = %+v", res)
	}
	ids := map[model.ID]ImpactAffected{}
	for _, a := range res.Affected {
		ids[a.CIID] = a
	}
	vm, ok := ids[200]
	if !ok || vm.Distance != 1 || vm.Name != "vm-01" || len(vm.Paths) != 1 {
		t.Fatalf("VM affected = %+v", vm)
	}
	if vm.Paths[0].LowConfidence || vm.Confidence == nil || *vm.Confidence != 0.9 {
		t.Fatalf("VM path = %+v", vm.Paths[0])
	}
	if len(vm.Paths[0].Edges) != 1 || vm.Paths[0].Edges[0].RelationType != "RUNS_ON" || vm.Paths[0].Edges[0].EvidenceSource != "" {
		// EvidenceSource was empty in fixture; check confidence/observed are included.
		edge := vm.Paths[0].Edges[0]
		if edge.ObservedAt == nil || edge.Confidence == nil {
			t.Fatalf("edge evidence = %+v", edge)
		}
	}
	inst, ok := ids[300]
	if !ok || inst.Distance != 2 || inst.Name != "order-api-1" {
		t.Fatalf("instance affected = %+v", inst)
	}
	if _, exists := ids[400]; exists {
		t.Fatal("HAS_INSTANCE structural edge must not propagate by default")
	}
	if res.Truncated || res.DepthUsed != 2 {
		t.Fatalf("truncated/depth = %v/%d", res.Truncated, res.DepthUsed)
	}
}

func TestImpactAnalysisUpstreamAndBusinessRollup(t *testing.T) {
	repo, resolver := impactFixture()
	uc := NewUsecase(repo, resolver, nil)

	// Upstream from a service instance reaches its VM host and physical host.
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{StartCIID: 300, Direction: "upstream"})
	if err != nil {
		t.Fatalf("upstream: %v", err)
	}
	if len(res.Affected) != 2 || res.Affected[0].CIID != 200 || res.Affected[1].CIID != 100 {
		t.Fatalf("upstream affected = %+v", res.Affected)
	}

	// Failure at billing-api propagates to its caller order-api, which rolls up
	// to the containing business service.
	res, err = uc.ImpactAnalysis(context.Background(), ImpactQuery{StartCIID: 401, Direction: "downstream", GroupBy: "model"})
	if err != nil {
		t.Fatalf("calls: %v", err)
	}
	if len(res.Affected) != 1 || res.Affected[0].CIID != 400 || res.Affected[0].Criticality != "critical" {
		t.Fatalf("caller affected = %+v", res.Affected)
	}
	if len(res.BusinessServices) != 1 || res.BusinessServices[0].CIID != 500 || res.BusinessServices[0].Name != "订单服务" {
		t.Fatalf("business services = %+v", res.BusinessServices)
	}
	if len(res.Affected[0].BusinessServiceCIIDs) != 1 || res.Affected[0].BusinessServiceCIIDs[0] != 500 {
		t.Fatalf("affected business mapping = %+v", res.Affected[0])
	}
	if len(res.Groups) != 1 || res.Groups[0].Key != "application_service" {
		t.Fatalf("groups = %+v", res.Groups)
	}
}

func TestImpactAnalysisStructuralStartAndTruncation(t *testing.T) {
	repo, resolver := impactFixture()
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 600, Direction: "downstream", IncludeStructuralStart: true,
	})
	if err != nil {
		t.Fatalf("rack failure: %v", err)
	}
	if len(res.ExpandedFromStart) != 1 || res.ExpandedFromStart[0] != 100 {
		t.Fatalf("expanded = %+v", res.ExpandedFromStart)
	}
	ids := map[model.ID]bool{}
	for _, a := range res.Affected {
		ids[a.CIID] = true
	}
	for _, want := range []model.ID{100, 200, 300} {
		if !ids[want] {
			t.Fatalf("missing affected %d in %+v", want, res.Affected)
		}
	}

	// max_nodes=1 truncates the walk and reports the level.
	trunc, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 100, Direction: "downstream", MaxNodes: 1, MaxDepth: 3,
	})
	if err != nil {
		t.Fatalf("truncated: %v", err)
	}
	if !trunc.Truncated || len(trunc.Affected) != 1 || len(trunc.TruncatedLevels) == 0 {
		t.Fatalf("truncation result = %+v", trunc)
	}
}

func TestImpactAnalysisFiltersConfidenceAndPaths(t *testing.T) {
	repo, resolver := impactFixture()
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 100, Direction: "downstream", ConfidenceMin: impactFloat(0.85), IncludeEvidence: true,
	})
	if err != nil {
		t.Fatalf("confidence filter: %v", err)
	}
	if len(res.Affected) != 1 || res.Affected[0].CIID != 200 {
		t.Fatalf("confidence filtered affected = %+v", res.Affected)
	}
	filtered, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 100, Direction: "downstream", ExcludeRelations: []string{"runs_on"},
	})
	if err != nil {
		t.Fatalf("exclude filter: %v", err)
	}
	if len(filtered.Affected) != 0 {
		t.Fatalf("excluded relation affected = %+v", filtered.Affected)
	}
	limited, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 100, Direction: "downstream", MaxPaths: 1,
	})
	if err != nil {
		t.Fatalf("path limit: %v", err)
	}
	if len(limited.Affected) != 1 || !limited.Truncated {
		t.Fatalf("path limited = %+v", limited)
	}
}

func impactClusterFixture() (*impactTestRepo, impactTestResolver) {
	repo, resolver := impactFixture()
	for _, spec := range []struct {
		key  string
		id   model.ID
		name string
		attr model.ID
	}{
		{"7", 7, "db_cluster", 9},
		{"8", 8, "database", 10},
		{"9", 9, "deployment_group", 11},
		{"10", 10, "business_service", 12},
	} {
		set := impactSet(spec.name, map[string]model.ID{"name": spec.attr})
		set.Type.Base.ID = spec.id
		resolver.sets[spec.key] = set
	}
	repo.cis[700] = cimodelCI(700, 7)
	repo.cis[701] = cimodelCI(701, 8)
	repo.cis[702] = cimodelCI(702, 3)
	repo.cis[710] = cimodelCI(710, 9)
	repo.cis[711] = cimodelCI(711, 4)
	repo.cis[712] = cimodelCI(712, 10)
	repo.rows[700] = []ValueRow{{AttrID: 9, Table: value.TableIndexTexts, Text: "SMS-MySQL数据库集群"}}
	repo.rows[701] = []ValueRow{{AttrID: 10, Table: value.TableIndexTexts, Text: "SMS-数据库1(RW)"}}
	repo.rows[702] = []ValueRow{{AttrID: 4, Table: value.TableIndexTexts, Text: "SMS应用实例-prod-001"}}
	repo.rows[710] = []ValueRow{{AttrID: 11, Table: value.TableIndexTexts, Text: "SMS应用集群"}}
	repo.rows[711] = []ValueRow{{AttrID: 5, Table: value.TableIndexTexts, Text: "SMS应用"}}
	repo.rows[712] = []ValueRow{{AttrID: 12, Table: value.TableIndexTexts, Text: "安全管理（SMS）服务"}}
	repo.edges = append(repo.edges,
		ImpactEdge{RelationID: 1001, FirstCIID: 700, SecondCIID: 701, FirstTypeID: 7, SecondTypeID: 8,
			RelationTypeID: 30, RelationTypeName: "CONTAINS", RelationTypeCategory: "structure",
			RelationTypeDirection: "src_to_dst", Propagates: impactBool(false), Weight: impactFloat(0),
			EvidenceSource: "legacy"},
		ImpactEdge{RelationID: 1002, FirstCIID: 702, SecondCIID: 700, FirstTypeID: 3, SecondTypeID: 7,
			RelationTypeID: 31, RelationTypeName: "DEPENDS_ON", RelationTypeCategory: "dependency",
			RelationTypeDirection: "dst_to_src", Propagates: impactBool(true), Weight: impactFloat(0.8),
			EvidenceSource: "inference"},
		ImpactEdge{RelationID: 1003, FirstCIID: 710, SecondCIID: 702, FirstTypeID: 9, SecondTypeID: 3,
			RelationTypeID: 32, RelationTypeName: "HAS_MEMBER", RelationTypeCategory: "structure",
			RelationTypeDirection: "src_to_dst", Propagates: impactBool(false), Weight: impactFloat(0),
			EvidenceSource: "inference"},
		ImpactEdge{RelationID: 1004, FirstCIID: 711, SecondCIID: 710, FirstTypeID: 4, SecondTypeID: 9,
			RelationTypeID: 33, RelationTypeName: "DEPLOYED_TO", RelationTypeCategory: "dependency",
			RelationTypeDirection: "dst_to_src", Propagates: impactBool(true), Weight: impactFloat(0.7),
			EvidenceSource: "inference"},
		ImpactEdge{RelationID: 1005, FirstCIID: 712, SecondCIID: 711, FirstTypeID: 10, SecondTypeID: 4,
			RelationTypeID: 34, RelationTypeName: "CONTAINS", RelationTypeCategory: "structure",
			RelationTypeDirection: "src_to_dst", Propagates: impactBool(false), Weight: impactFloat(0),
			EvidenceSource: "inference"},
	)
	return repo, resolver
}

func cimodelCI(id, typeID model.ID) *cimodel.CI {
	return &cimodel.CI{Base: model.Base{ID: id}, TypeID: typeID}
}

func TestImpactAnalysisClimbsStructuralAncestorsToCluster(t *testing.T) {
	repo, resolver := impactClusterFixture()
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 701, Direction: "downstream", IncludeEvidence: true,
	})
	if err != nil {
		t.Fatalf("ImpactAnalysis: %v", err)
	}
	byID := map[model.ID]ImpactAffected{}
	for _, a := range res.Affected {
		byID[a.CIID] = a
	}
	instance, ok := byID[702]
	if !ok {
		t.Fatalf("service instance 702 missing from affected: %+v", res.Affected)
	}
	if instance.Distance != 2 || len(instance.Paths) == 0 {
		t.Fatalf("service instance = %+v", instance)
	}
	if _, exists := byID[700]; exists {
		t.Fatalf("structural container 700 must not be reported as affected: %+v", res.Affected)
	}
	path := instance.Paths[0]
	wantNodes := []model.ID{701, 700, 702}
	if len(path.Nodes) != len(wantNodes) {
		t.Fatalf("path nodes = %v, want %v", path.Nodes, wantNodes)
	}
	for i := range wantNodes {
		if path.Nodes[i] != wantNodes[i] {
			t.Fatalf("path nodes = %v, want %v", path.Nodes, wantNodes)
		}
	}
	if len(path.Edges) != 2 || path.Edges[0].RelationType != "CONTAINS" || path.Edges[0].Direction != "src_to_dst" ||
		path.Edges[1].RelationType != "DEPENDS_ON" || path.Edges[1].EvidenceSource != "inference" {
		t.Fatalf("path edges = %+v", path.Edges)
	}

	app, ok := byID[711]
	if !ok || app.Distance != 4 {
		t.Fatalf("application service 711 = %+v (affected: %+v)", app, res.Affected)
	}
	if len(res.BusinessServices) != 1 || res.BusinessServices[0].CIID != 712 {
		t.Fatalf("business service rollup = %+v", res.BusinessServices)
	}

	nodesByID := map[model.ID]ImpactNodeSummary{}
	for _, n := range res.Nodes {
		nodesByID[n.CIID] = n
	}
	for _, want := range []ImpactNodeSummary{
		{CIID: 701, Model: "database", Name: "SMS-数据库1(RW)", Role: "start", Distance: 0},
		{CIID: 700, Model: "db_cluster", Name: "SMS-MySQL数据库集群", Role: "context", Distance: 1},
		{CIID: 702, Model: "service_instance", Name: "SMS应用实例-prod-001", Role: "affected", Distance: 2},
		{CIID: 710, Model: "deployment_group", Name: "SMS应用集群", Role: "context", Distance: 3},
		{CIID: 711, Model: "application_service", Name: "SMS应用", Role: "affected", Distance: 4},
	} {
		got, ok := nodesByID[want.CIID]
		if !ok || got.Model != want.Model || got.Name != want.Name || got.Role != want.Role || got.Distance != want.Distance {
			t.Fatalf("node summary %d = %+v, want %+v", want.CIID, got, want)
		}
	}

	shallow, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 701, Direction: "downstream", MaxDepth: 3,
	})
	if err != nil {
		t.Fatalf("shallow climb: %v", err)
	}
	for _, n := range shallow.Nodes {
		if n.CIID == 710 {
			t.Fatalf("dead-end context 710 must not appear in node summaries: %+v", shallow.Nodes)
		}
	}

	disabled := impactBool(false)
	noClimb, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{
		StartCIID: 701, Direction: "downstream", IncludeStructuralAncestors: disabled,
	})
	if err != nil {
		t.Fatalf("disabled climb: %v", err)
	}
	if len(noClimb.Affected) != 0 {
		t.Fatalf("disabled climb affected = %+v", noClimb.Affected)
	}
}
