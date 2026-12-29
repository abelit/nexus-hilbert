package ci

import (
	"context"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func cacheImpactFixture(minAvailable string) (*impactTestRepo, impactTestResolver) {
	sets := map[string]*AttributeSet{
		"2": impactSet("cache_mw_cluster", map[string]model.ID{"name": 1, "min_available_replicas": 2, "desired_replicas": 3}),
		"3": impactSet("cache_mw_instance", map[string]model.ID{"name": 4, "ha_role": 5, "cluster_role": 6}),
		"4": impactSet("application_service", map[string]model.ID{"name": 7, "criticality": 8}),
	}
	cis := map[model.ID]*cimodel.CI{
		700: {Base: model.Base{ID: 700}, TypeID: 2},
		701: {Base: model.Base{ID: 701}, TypeID: 3},
		702: {Base: model.Base{ID: 702}, TypeID: 3},
		400: {Base: model.Base{ID: 400}, TypeID: 4},
	}
	rows := map[model.ID][]ValueRow{
		700: {
			{AttrID: 1, Table: value.TableIndexTexts, Text: "session-cache"},
			{AttrID: 3, Table: value.TableIndexIntegers, Int: 2},
		},
		701: {
			{AttrID: 4, Table: value.TableIndexTexts, Text: "redis-primary"},
			{AttrID: 5, Table: value.TableIndexTexts, Text: "primary"},
		},
		702: {
			{AttrID: 4, Table: value.TableIndexTexts, Text: "redis-replica"},
			{AttrID: 5, Table: value.TableIndexTexts, Text: "replica"},
		},
		400: {
			{AttrID: 7, Table: value.TableIndexTexts, Text: "order-api"},
			{AttrID: 8, Table: value.TableIndexTexts, Text: "critical"},
		},
	}
	if minAvailable != "" {
		rows[700] = append(rows[700], ValueRow{AttrID: 2, Table: value.TableIndexTexts, Text: minAvailable})
	}
	edges := []ImpactEdge{
		{RelationID: 1, FirstCIID: 700, SecondCIID: 701, FirstTypeID: 2, SecondTypeID: 3,
			RelationTypeID: 30, RelationTypeName: "HAS_MEMBER", RelationTypeCategory: "structure",
			RelationTypeDirection: "src_to_dst", Propagates: impactBool(false), Weight: impactFloat(0)},
		{RelationID: 2, FirstCIID: 700, SecondCIID: 702, FirstTypeID: 2, SecondTypeID: 3,
			RelationTypeID: 30, RelationTypeName: "HAS_MEMBER", RelationTypeCategory: "structure",
			RelationTypeDirection: "src_to_dst", Propagates: impactBool(false), Weight: impactFloat(0)},
		{RelationID: 3, FirstCIID: 400, SecondCIID: 700, FirstTypeID: 4, SecondTypeID: 2,
			RelationTypeID: 31, RelationTypeName: "DEPENDS_ON", RelationTypeCategory: "dependency",
			RelationTypeDirection: "dst_to_src", Propagates: impactBool(true), Weight: impactFloat(0.8)},
	}
	return &impactTestRepo{cis: cis, rows: rows, edges: edges}, impactTestResolver{sets: sets}
}

func TestImpactAnalysisSuppressesSingleCacheReplicaFailure(t *testing.T) {
	repo, resolver := cacheImpactFixture("")
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{StartCIID: 702, Direction: "downstream"})
	if err != nil {
		t.Fatalf("replica impact: %v", err)
	}
	for _, a := range res.Affected {
		if a.CIID == 400 {
			t.Fatalf("single replica failure must not mark application service affected: %+v", res)
		}
	}
	if len(res.SuppressedContexts) != 1 || res.SuppressedContexts[0].CIID != 700 ||
		res.SuppressedContexts[0].Model != "cache_mw_cluster" || !strings.Contains(res.SuppressedContexts[0].Reason, "replica") {
		t.Fatalf("suppressed contexts = %+v", res.SuppressedContexts)
	}
}

func TestImpactAnalysisPropagatesPrimaryFailureAndInsufficientReplicaBudget(t *testing.T) {
	repo, resolver := cacheImpactFixture("")
	uc := NewUsecase(repo, resolver, nil)
	res, err := uc.ImpactAnalysis(context.Background(), ImpactQuery{StartCIID: 701, Direction: "downstream"})
	if err != nil {
		t.Fatalf("primary impact: %v", err)
	}
	if !hasAffected(res, 400) {
		t.Fatalf("primary failure must affect application service: %+v", res.Affected)
	}
	if len(res.SuppressedContexts) != 0 {
		t.Fatalf("primary failure should not be suppressed: %+v", res.SuppressedContexts)
	}

	repo, resolver = cacheImpactFixture("2")
	uc = NewUsecase(repo, resolver, nil)
	res, err = uc.ImpactAnalysis(context.Background(), ImpactQuery{StartCIID: 702, Direction: "downstream"})
	if err != nil {
		t.Fatalf("replica budget impact: %v", err)
	}
	if !hasAffected(res, 400) {
		t.Fatalf("replica failure below min_available_replicas must propagate: %+v", res.Affected)
	}
	if len(res.SuppressedContexts) != 0 {
		t.Fatalf("budget violation should not be suppressed: %+v", res.SuppressedContexts)
	}
}

func hasAffected(res *ImpactResult, id model.ID) bool {
	for _, a := range res.Affected {
		if a.CIID == id {
			return true
		}
	}
	return false
}
