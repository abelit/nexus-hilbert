package ci

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type exampleResolver map[string]*AttributeSet

func (r exampleResolver) ResolveForCI(_ context.Context, ref string) (*AttributeSet, error) {
	return r[ref], nil
}
func (exampleResolver) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return TypeRelationRule{}, false, nil
}
func (exampleResolver) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

func exampleSet(name string, specs ...AttributeSpec) *AttributeSet {
	set := &AttributeSet{
		Type:    citypemodel.CIType{Name: name},
		Specs:   map[model.ID]AttributeSpec{},
		ByName:  map[string]model.ID{},
		ByAlias: map[string]model.ID{},
	}
	set.Type.ID = 1
	for i, spec := range specs {
		id := model.ID(i + 1)
		spec.ID = id
		if spec.Ownership == "" {
			spec.Ownership = "curated"
		}
		set.Specs[id] = spec
		set.ByName[spec.Name] = id
		if spec.IsUnique {
			set.UniqueAttrID = id
			set.UniqueAttr = spec
		}
	}
	return set
}

const exampleFixtureJSON = `{
  "models": {
    "application_service": {"key": "application_service_code", "ownership": {"application_service_code": "curated", "name": "curated", "source_system": "source_owned"}},
    "monitor_target": {"key": "monitor_target_ref", "ownership": {"monitor_target_ref": "system", "subject_type": "source_owned", "subject_ref": "source_owned", "name": "source_owned"}},
    "db_config": {"key": "uuid", "ownership": {"uuid": "curated", "db_related": "curated"}}
  },
  "rules": {
    "R001": {"src": "application_service", "predicate": "CALLS", "dst": "application_service", "channel": "主图", "predicate_id": 22},
    "R126": {"src": "monitor_target", "predicate": "MEASURES", "dst": "application_service", "channel": "投影"}
  },
  "cases": [{
    "id": "E01",
    "title": "fixture",
    "nodes": {
      "svc": {"model": "application_service", "values": {"application_service_code": "e01-svc", "name": "订单服务", "source_system": "example"}},
      "mt": {"model": "monitor_target", "source_id": "e01-mt", "values": {"monitor_target_ref": "ignored-system", "subject_ref": "@svc", "name": "监控目标"}}
    },
    "edges": [
      {"src": "svc", "rule": "R001", "dst": "svc", "evidence": {"source": "trace", "evidence_id": "fixture/E01/001", "observed_at": "2026-12-20T03:00:00Z", "valid_from": "2026-12-20T02:55:00Z", "valid_to": "2026-12-20T03:05:00Z", "tenant_id": "example", "synthetic": true}, "operation": "submit"},
      {"src": "mt", "rule": "R126", "dst": "svc", "evidence": {"synthetic": true}}
    ]
  }]
}`

func TestParseExampleFixtureAndReferences(t *testing.T) {
	fixture, err := ParseExampleFixture(strings.NewReader(exampleFixtureJSON))
	if err != nil {
		t.Fatalf("ParseExampleFixture: %v", err)
	}
	if got := fixture.CaseIDs(); len(got) != 1 || got[0] != "E01" {
		t.Fatalf("case ids = %v", got)
	}
	if _, err := ParseExampleFixture(strings.NewReader(strings.ReplaceAll(exampleFixtureJSON, `"@svc"`, `"@missing"`))); err == nil {
		t.Fatal("unknown @role reference was accepted")
	}
	if _, err := ParseExampleFixture(strings.NewReader(strings.ReplaceAll(exampleFixtureJSON, `"rule": "R001"`, `"rule": "R404"`))); err == nil {
		t.Fatal("unknown rule was accepted")
	}
}

func TestShapeExampleValuesSplitsByOwnershipAndResolvesTextRefs(t *testing.T) {
	fixture, err := ParseExampleFixture(strings.NewReader(exampleFixtureJSON))
	if err != nil {
		t.Fatal(err)
	}
	app := exampleSet("application_service",
		AttributeSpec{Name: "application_service_code", ValueType: value.TypeText, IsUnique: true},
		AttributeSpec{Name: "name", ValueType: value.TypeText},
		AttributeSpec{Name: "source_system", ValueType: value.TypeText, Ownership: "source_owned"},
		AttributeSpec{Name: "observed_at", ValueType: value.TypeText, Ownership: "source_owned"},
	)
	monitor := exampleSet("monitor_target",
		AttributeSpec{Name: "monitor_target_ref", ValueType: value.TypeText, IsUnique: true, Ownership: "system"},
		AttributeSpec{Name: "subject_ref", ValueType: value.TypeText, Ownership: "source_owned"},
		AttributeSpec{Name: "name", ValueType: value.TypeText, Ownership: "source_owned"},
	)
	uc := NewUsecase(nil, exampleResolver{"application_service": app, "monitor_target": monitor}, nil)
	c := &fixture.Cases[0]
	roleKeys := map[string]string{"svc": "e01-svc", "mt": "ignored-system"}

	svc, err := uc.planExampleNode(context.Background(), fixture, c, "svc", roleKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(svc.manual) != 2 || svc.manual["name"] != "订单服务" || svc.skip != 1 {
		t.Fatalf("svc plan = manual %v skip %d", svc.manual, svc.skip)
	}
	if _, ok := svc.source["source_system"]; ok {
		t.Fatalf("source-owned field leaked into curated create: %v", svc.source)
	}

	mt, err := uc.planExampleNode(context.Background(), fixture, c, "mt", roleKeys)
	if err != nil {
		t.Fatal(err)
	}
	if mt.source["subject_ref"] != "e01-svc" {
		t.Fatalf("subject_ref = %v, want resolved unique key", mt.source["subject_ref"])
	}
	if mt.skip != 1 { // system key is not a fixture write input
		t.Fatalf("system key should be skipped, got %d skips", mt.skip)
	}
}

func TestShapeExampleValuesDefersIntegerReference(t *testing.T) {
	fixture := &ExampleFixture{
		Models: map[string]ExampleModel{"db_config": {Key: "uuid", Ownership: map[string]string{"uuid": "curated", "db_related": "curated"}}},
		Rules:  map[string]ExampleRule{},
		Cases: []ExampleCase{{
			ID: "C00",
			Nodes: map[string]ExampleNode{
				"db_config": {Model: "db_config", Values: map[string]any{"uuid": "cfg-1", "db_related": "@database", "name": "cfg"}},
				"database":  {Model: "database", Values: map[string]any{"uuid": "db-1"}},
			},
		}},
	}
	set := exampleSet("db_config",
		AttributeSpec{Name: "uuid", ValueType: value.TypeText, IsUnique: true},
		AttributeSpec{Name: "db_related", ValueType: value.TypeInt},
		AttributeSpec{Name: "name", ValueType: value.TypeText},
	)
	uc := NewUsecase(nil, exampleResolver{"db_config": set}, nil)
	plan, err := uc.planExampleNode(context.Background(), fixture, &fixture.Cases[0], "db_config", map[string]string{"db_config": "cfg-1", "database": "db-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.intRefs) != 1 || plan.intRefs[0].target != "database" {
		t.Fatalf("int refs = %+v", plan.intRefs)
	}
	if _, set := plan.manual["db_related"]; set {
		t.Fatal("integer reference was resolved before its target CI id existed")
	}
}

func TestExampleEdgeEvidenceKeepsFixtureMetadata(t *testing.T) {
	props, observed, err := exampleEdgeEvidence(map[string]any{
		"src": "svc", "rule": "R001", "dst": "caller", "operation": "submit",
		"evidence": map[string]any{
			"source": "trace", "evidence_id": "fixture/E01/001",
			"observed_at": "2026-12-20T03:00:00Z", "valid_from": "2026-12-20T02:55:00Z",
			"valid_to": "2026-12-20T03:05:00Z", "tenant_id": "example", "synthetic": true,
		},
	}, "E01", "R016")
	if err != nil {
		t.Fatal(err)
	}
	if !observed.Equal(time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("observed = %v", observed)
	}
	for _, want := range []string{`"synthetic":true`, `"example_case":"E01"`, `"example_rule":"R016"`, `"operation":"submit"`, `"evidence_id":"fixture/E01/001"`} {
		if !strings.Contains(props, want) {
			t.Fatalf("props %s missing %s", props, want)
		}
	}
	if strings.Contains(props, `"src"`) || strings.Contains(props, `"rule"`) || strings.Contains(props, `"dst"`) {
		t.Fatalf("endpoint keys leaked into props: %s", props)
	}
	// Entry-handbook edges keep observed_at at the top level and evidence as a string.
	_, observed, err = exampleEdgeEvidence(map[string]any{
		"src": "a", "rule": "R016", "dst": "b", "observed_at": "2026-12-21T04:05:06Z", "evidence": "trace-b01-R016",
	}, "B01", "R016")
	if err != nil || observed.Format(time.RFC3339) != "2026-12-21T04:05:06Z" {
		t.Fatalf("entry edge observed = %v, %v", observed, err)
	}
	if _, _, err := exampleEdgeEvidence(map[string]any{
		"src": "a", "rule": "R016", "dst": "b", "observed_at": "not-a-time",
	}, "B01", "R016"); err == nil {
		t.Fatal("invalid observed_at accepted")
	}
}

func TestExampleFixtureUnknownAttributeRejected(t *testing.T) {
	fixture := &ExampleFixture{
		Models: map[string]ExampleModel{"application_service": {Key: "application_service_code"}},
		Rules:  map[string]ExampleRule{},
		Cases:  []ExampleCase{{ID: "X", Nodes: map[string]ExampleNode{"svc": {Model: "application_service", Values: map[string]any{"application_service_code": "x", "nope": 1}}}}},
	}
	set := exampleSet("application_service", AttributeSpec{Name: "application_service_code", ValueType: value.TypeText, IsUnique: true})
	uc := NewUsecase(nil, exampleResolver{"application_service": set}, nil)
	if _, err := uc.planExampleNode(context.Background(), fixture, &fixture.Cases[0], "svc", map[string]string{"svc": "x"}); err == nil || !strings.Contains(fmt.Sprint(err), "nope") {
		t.Fatalf("unknown attribute error = %v", err)
	}
}

func TestBestPracticeFixtureIsLoadable(t *testing.T) {
	f, err := os.Open("../../../../docs/design/CMDB-AIOps-Design/aiops-model-altas-best-practice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fixture, err := ParseExampleFixture(f)
	if err != nil {
		t.Fatalf("ParseExampleFixture: %v", err)
	}
	ids := fixture.CaseIDs()
	if len(ids) != 36 || ids[0] != "E01" || ids[len(ids)-1] != "C00" {
		t.Fatalf("unexpected case ids: %v", ids)
	}
	nodes, stored, projections, catalogEdges := 0, 0, 0, 0
	for _, c := range fixture.Cases {
		nodes += len(c.Nodes)
		for _, e := range c.Edges {
			ruleKey, _ := e["rule"].(string)
			channel := fixture.Rules[ruleKey].Channel
			switch {
			case c.ID == "C00":
				catalogEdges++
			case channel == "投影":
				projections++
			default:
				stored++
			}
		}
	}
	if nodes != 1621 || stored != 1439 || projections != 654 || catalogEdges != 247 {
		t.Fatalf("fixture totals nodes=%d stored=%d projections=%d catalog_edges=%d", nodes, stored, projections, catalogEdges)
	}
}
