package ci

import (
	"context"
	"fmt"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

type countingImpactRepo struct {
	*impactTestRepo
	edgeCalls int
}

func (r *countingImpactRepo) ImpactEdges(ctx context.Context, ids []model.ID) ([]ImpactEdge, error) {
	r.edgeCalls++
	return r.impactTestRepo.ImpactEdges(ctx, ids)
}

func TestImpactAnalysisCacheHitExpiryAndInvalidation(t *testing.T) {
	base, resolver := impactFixture()
	repo := &countingImpactRepo{impactTestRepo: base}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	uc := NewUsecase(repo, resolver, nil)
	uc.Now = func() time.Time { return now }
	uc.WithImpactCache(10*time.Second, 16)
	query := ImpactQuery{StartCIID: 100, Direction: "downstream"}

	first, err := uc.ImpactAnalysis(context.Background(), query)
	if err != nil {
		t.Fatalf("first impact: %v", err)
	}
	if len(first.Affected) != 2 || repo.edgeCalls == 0 {
		t.Fatalf("first result=%+v calls=%d", first, repo.edgeCalls)
	}
	firstCalls := repo.edgeCalls
	second, err := uc.ImpactAnalysis(context.Background(), query)
	if err != nil {
		t.Fatalf("second impact: %v", err)
	}
	if repo.edgeCalls != firstCalls {
		t.Fatalf("cached query re-read graph: calls %d -> %d", firstCalls, repo.edgeCalls)
	}
	if second.StartCIID != first.StartCIID || len(second.Affected) != len(first.Affected) {
		t.Fatalf("cached result = %+v, want %+v", second, first)
	}

	// Mutating graph data is invisible until invalidation, then the next query
	// recomputes and sees the new affected CI.
	base.cis[201] = &cimodel.CI{Base: model.Base{ID: 201}, TypeID: 1}
	base.edges = append(base.edges, ImpactEdge{
		RelationID: 7, FirstCIID: 201, SecondCIID: 100, FirstTypeID: 1, SecondTypeID: 1,
		RelationTypeID: 10, RelationTypeName: "RUNS_ON", RelationTypeDirection: "dst_to_src",
		Propagates: impactBool(true), Weight: impactFloat(1),
	})
	cached, err := uc.ImpactAnalysis(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(cached.Affected) != 2 {
		t.Fatalf("cache should still hold old result before invalidation: %+v", cached.Affected)
	}
	uc.InvalidateImpactCache()
	refreshed, err := uc.ImpactAnalysis(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Affected) != 3 {
		t.Fatalf("after invalidation affected = %d, want 3", len(refreshed.Affected))
	}

	// Expiry also forces a recompute.
	calls := repo.edgeCalls
	now = now.Add(11 * time.Second)
	if _, err := uc.ImpactAnalysis(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if repo.edgeCalls == calls {
		t.Fatal("expired cache entry was not recomputed")
	}
}

func TestWithImpactCacheDisables(t *testing.T) {
	base, resolver := impactFixture()
	repo := &countingImpactRepo{impactTestRepo: base}
	uc := NewUsecase(repo, resolver, nil).WithImpactCache(0, 0)
	query := ImpactQuery{StartCIID: 100, Direction: "downstream"}
	if _, err := uc.ImpactAnalysis(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	calls := repo.edgeCalls
	if _, err := uc.ImpactAnalysis(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if repo.edgeCalls == calls {
		t.Fatal("disabled cache should recompute")
	}
}

func benchmarkImpactFixture(n int) (*impactTestRepo, impactTestResolver) {
	sets := map[string]*AttributeSet{
		"1": impactSet("host", map[string]model.ID{"name": 1}),
		"3": impactSet("service_instance", map[string]model.ID{"name": 2}),
	}
	cis := map[model.ID]*cimodel.CI{
		1: {Base: model.Base{ID: 1}, TypeID: 1},
	}
	rows := map[model.ID][]ValueRow{}
	edges := make([]ImpactEdge, 0, n)
	for i := 0; i < n; i++ {
		id := model.ID(1000 + i)
		cis[id] = &cimodel.CI{Base: model.Base{ID: id}, TypeID: 3}
		edges = append(edges, ImpactEdge{
			RelationID: id, FirstCIID: id, SecondCIID: 1, FirstTypeID: 3, SecondTypeID: 1,
			RelationTypeID: 10, RelationTypeName: "RUNS_ON", RelationTypeDirection: "dst_to_src",
			Propagates: impactBool(true), Weight: impactFloat(1),
		})
	}
	return &impactTestRepo{cis: cis, rows: rows, edges: edges}, impactTestResolver{sets: sets}
}

func BenchmarkImpactAnalysis(b *testing.B) {
	repo, resolver := benchmarkImpactFixture(500)
	uc := NewUsecase(repo, resolver, nil).WithImpactCache(0, 0)
	query := ImpactQuery{StartCIID: 1, Direction: "downstream", MaxDepth: 4, MaxNodes: 2000, MaxPaths: 500}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := uc.ImpactAnalysis(context.Background(), query)
		if err != nil {
			b.Fatal(err)
		}
		if len(res.Affected) != 500 {
			b.Fatalf("affected = %d, want 500 (%s)", len(res.Affected), fmt.Sprint(res.Counts))
		}
	}
}

func BenchmarkImpactAnalysisCached(b *testing.B) {
	repo, resolver := benchmarkImpactFixture(500)
	uc := NewUsecase(repo, resolver, nil).WithImpactCache(time.Minute, 16)
	query := ImpactQuery{StartCIID: 1, Direction: "downstream", MaxDepth: 4, MaxNodes: 2000, MaxPaths: 500}
	if _, err := uc.ImpactAnalysis(context.Background(), query); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := uc.ImpactAnalysis(context.Background(), query)
		if err != nil {
			b.Fatal(err)
		}
		if len(res.Affected) != 500 {
			b.Fatalf("affected = %d, want 500", len(res.Affected))
		}
	}
}
