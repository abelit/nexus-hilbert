package ci

import (
	"slices"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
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

func TestLineageDataServiceChecks(t *testing.T) {
	g := Lineage{
		Nodes: []LineageNode{
			{ID: 1, Model: "database"}, {ID: 2, Model: "database"},
			{ID: 3, Model: "cache"}, {ID: 4, Model: "message_queue"},
			{ID: 5, Model: "message_topic"}, {ID: 6, Model: "logical_database"},
			{ID: 7, Model: "cache_mw_instance"}, {ID: 8, Model: "cache_mw_cluster"},
			{ID: 10, Model: "host"}, {ID: 11, Model: "platform"},
			{ID: 12, Model: "message_queue"}, {ID: 13, Model: "db_cluster"},
		},
		Edges: []LineageEdge{
			{Source: 2, Target: 10, Predicate: "RUNS_ON", Evidence: "manual"},
			{Source: 3, Target: 11, Predicate: "DEPLOYED_TO", Evidence: "manual"},
			{Source: 12, Target: 5, Predicate: "CONTAINS", Evidence: "manual"},
			{Source: 13, Target: 6, Predicate: "CONTAINS", Evidence: "manual"},
		},
	}
	visited := map[lineageVisit]bool{}
	for _, n := range g.Nodes {
		visited[lineageVisit{n.ID, true}] = true
		visited[lineageVisit{n.ID, false}] = true
	}
	g.classify(visited)
	got := map[model.ID]string{}
	for _, gap := range g.Gaps {
		got[gap.CIID] = gap.Rule
	}
	for _, id := range []model.ID{1, 4, 7, 8} {
		if got[id] == "" {
			t.Fatalf("node %d missing gap; gaps=%+v", id, g.Gaps)
		}
	}
	for _, id := range []model.ID{2, 3, 5, 6} {
		if got[id] != "" {
			t.Fatalf("node %d should be satisfied, got gap %q", id, got[id])
		}
	}
}

func TestLineageK8sClusterChecksUseK8sCluster(t *testing.T) {
	g := Lineage{
		Nodes: []LineageNode{
			{ID: 1, Model: "k8s_node"},
			{ID: 2, Model: "k8s_cluster"},
			{ID: 3, Model: "k8s_workload"},
			{ID: 4, Model: "cluster"},
		},
		Edges: []LineageEdge{
			{Source: 1, Target: 2, Predicate: "DEPLOYED_TO", Evidence: "manual"},
			{Source: 3, Target: 4, Predicate: "DEPLOYED_TO", Evidence: "manual"},
		},
	}
	visited := map[lineageVisit]bool{}
	for _, n := range g.Nodes {
		visited[lineageVisit{n.ID, true}] = true
		visited[lineageVisit{n.ID, false}] = true
	}
	g.classify(visited)
	hasGap := func(ciID model.ID, rule string) bool {
		for _, gap := range g.Gaps {
			if gap.CIID == ciID && gap.Rule == rule {
				return true
			}
		}
		return false
	}
	if hasGap(1, "R036") {
		t.Fatalf("k8s_node -> k8s_cluster should satisfy R036; gaps=%+v", g.Gaps)
	}
	if !hasGap(3, "R035") {
		t.Fatalf("k8s_workload -> generic cluster must not satisfy R035; gaps=%+v", g.Gaps)
	}
}

func TestLineageCacheInstanceRequiresMemberAndCarrier(t *testing.T) {
	gaps := func(edges []LineageEdge) map[model.ID]string {
		g := Lineage{
			Nodes: []LineageNode{
				{ID: 1, Model: "cache_mw_cluster"},
				{ID: 2, Model: "cache_mw_instance"},
				{ID: 3, Model: "container"},
				{ID: 4, Model: "host"},
			},
			Edges: edges,
		}
		visited := map[lineageVisit]bool{}
		for _, n := range g.Nodes {
			visited[lineageVisit{n.ID, true}] = true
			visited[lineageVisit{n.ID, false}] = true
		}
		g.classify(visited)
		got := map[model.ID]string{}
		for _, gap := range g.Gaps {
			got[gap.CIID] = gap.Rule
		}
		return got
	}
	if got := gaps([]LineageEdge{
		{Source: 1, Target: 2, Predicate: "HAS_MEMBER", Evidence: "manual"},
		{Source: 2, Target: 3, Predicate: "RUNS_ON", Evidence: "manual"},
		{Source: 3, Target: 4, Predicate: "RUNS_ON", Evidence: "manual"},
	}); len(got) != 0 {
		t.Fatalf("complete cache path has gaps %+v", got)
	}
	if got := gaps([]LineageEdge{
		{Source: 1, Target: 2, Predicate: "HAS_MEMBER", Evidence: "manual"},
	}); got[2] != "R093/194/195" {
		t.Fatalf("cache instance without carrier gap = %q, want R093/194/195", got[2])
	}
}
