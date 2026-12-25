package ci

import (
	"slices"
	"testing"
	"time"
)

func TestLineageCoverageAndEvidence(t *testing.T) {
	now := time.Now()
	g := Lineage{Nodes: []LineageNode{
		{ID: 1, Model: "application_service"}, {ID: 2, Model: "business_service"},
		{ID: 3, Model: "application_service"}, {ID: 4, Model: "service_instance"},
		{ID: 5, Model: "host", Environment: "prod"}, {ID: 6, Model: "container", State: "retired"},
	}, Edges: []LineageEdge{
		{Source: 2, Target: 1, Predicate: "CONTAINS", Evidence: "inference"},
		{Source: 1, Target: 3, Predicate: "CALLS", Evidence: "manual"},
		{Source: 3, Target: 1, Predicate: "CALLS", Evidence: "discovery", ObservedAt: &now},
		{Source: 4, Target: 5, Predicate: "RUNS_ON", Evidence: "legacy"},
		{Source: 4, Target: 6, Predicate: "RUNS_ON", Evidence: "manual"},
		{Source: 1, Target: 5, Predicate: "CONNECTS_TO", Evidence: "manager"},
	}}
	g.classify(map[lineageVisit]bool{{1, true}: true, {1, false}: true, {4, false}: true})
	for i, reason := range []string{"inference", "observation", "", "multiple", "inactive", "connection"} {
		e := g.Edges[i]
		if reason == "" && e.Status != "established" || reason != "" && (e.Status != "pending" || !slices.Contains(e.Reasons, reason)) {
			t.Fatalf("edge %+v", e)
		}
	}
	if len(g.Gaps) != 2 || g.Gaps[0].Rule != "R004" || g.Gaps[1].Rule != "R011" {
		t.Fatalf("incorrect gaps %+v", g.Gaps)
	}
	g.Truncated = true
	g.Gaps = nil
	g.classify(map[lineageVisit]bool{{1, true}: true})
	if len(g.Gaps) > 0 {
		t.Fatal("truncated graph produced false missing records")
	}
}
