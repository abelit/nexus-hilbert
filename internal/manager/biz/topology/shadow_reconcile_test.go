package topology_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/topology"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/topology"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type shadowResolverFunc func(context.Context, []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error)

func (f shadowResolverFunc) ResolveTopologyNodes(ctx context.Context, queries []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
	return f(ctx, queries)
}

func TestShadowReconcileComputesCoverageAndSwitchGates(t *testing.T) {
	uc := newUC(t)
	ctx := context.Background()
	device, err := uc.CreateNode(ctx, string(model.NodeTypeDevice), "host-a", "")
	if err != nil {
		t.Fatal(err)
	}
	service, err := uc.CreateNode(ctx, string(model.NodeTypeService), "orders", "")
	if err != nil {
		t.Fatal(err)
	}
	cluster, err := uc.CreateNode(ctx, string(model.NodeTypeCluster), "prod-a", "")
	if err != nil {
		t.Fatal(err)
	}
	ci100 := uint64(100)
	uc.SetShadowResolver(shadowResolverFunc(func(_ context.Context, queries []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
		if len(queries) != 3 {
			t.Fatalf("queries = %+v", queries)
		}
		return []biz.ShadowIdentityResolution{
			{SourceID: strconv.FormatUint(device.ID, 10), Status: biz.ShadowStatusMatched, CIID: &ci100},
			{SourceID: strconv.FormatUint(service.ID, 10), Status: biz.ShadowStatusAmbiguous, Reason: "multiple_candidates"},
			{SourceID: strconv.FormatUint(cluster.ID, 10), Status: biz.ShadowStatusStale, Reason: "mapped_ci_missing"},
		}, nil
	}))
	report, err := uc.ReconcileShadow(ctx, biz.ShadowReconcileInput{IncludeItems: true})
	if err != nil {
		t.Fatalf("ReconcileShadow: %v", err)
	}
	if report.Mode != biz.ShadowMode || report.TotalNodes != 3 || report.Mapped != 1 || report.Ambiguous != 1 || report.Stale != 1 {
		t.Fatalf("report = %+v", report)
	}
	if report.ReadyToSwitch {
		t.Fatal("3 nodes with only 1 matched must not be ready to switch")
	}
	wantReasons := []string{"ambiguous_ratio_above_threshold", "mapped_ratio_below_threshold", "stale_ratio_above_threshold"}
	if len(report.BlockingReasons) != len(wantReasons) {
		t.Fatalf("blocking reasons = %v, want %v", report.BlockingReasons, wantReasons)
	}
	for i := range wantReasons {
		if report.BlockingReasons[i] != wantReasons[i] {
			t.Fatalf("blocking reasons = %v, want %v", report.BlockingReasons, wantReasons)
		}
	}
	if len(report.Items) != 3 || report.Items[0].CIID == nil || *report.Items[0].CIID != 100 {
		t.Fatalf("items = %+v", report.Items)
	}
	if report.ResolverBatches != 1 {
		t.Fatalf("batches = %d", report.ResolverBatches)
	}
}

func TestShadowReconcileReadyAndMissingResultHandling(t *testing.T) {
	uc := newUC(t)
	ctx := context.Background()
	n, err := uc.CreateNode(ctx, string(model.NodeTypeDevice), "host-a", "")
	if err != nil {
		t.Fatal(err)
	}
	ci1 := uint64(1)
	uc.SetShadowResolver(shadowResolverFunc(func(context.Context, []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
		return []biz.ShadowIdentityResolution{{SourceID: strconv.FormatUint(n.ID, 10), Status: biz.ShadowStatusMatched, CIID: &ci1}}, nil
	}))
	report, err := uc.ReconcileShadow(ctx, biz.ShadowReconcileInput{})
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !report.ReadyToSwitch || len(report.BlockingReasons) != 0 || report.Mapped != 1 {
		t.Fatalf("report = %+v", report)
	}
	if report.Items != nil {
		t.Fatalf("items should be omitted unless requested: %+v", report.Items)
	}

	// A resolver that omits a node is treated as unmatched, not matched.
	uc.SetShadowResolver(shadowResolverFunc(func(context.Context, []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
		return nil, nil
	}))
	missing, err := uc.ReconcileShadow(ctx, biz.ShadowReconcileInput{IncludeItems: true})
	if err != nil {
		t.Fatalf("reconcile missing: %v", err)
	}
	if missing.Unmatched != 1 || missing.Items[0].Reason != "resolver_missing_result" {
		t.Fatalf("missing result report = %+v", missing)
	}

	// A matched answer without a CI id is rejected as unmatched.
	uc.SetShadowResolver(shadowResolverFunc(func(context.Context, []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
		return []biz.ShadowIdentityResolution{{SourceID: strconv.FormatUint(n.ID, 10), Status: biz.ShadowStatusMatched}}, nil
	}))
	noCI, err := uc.ReconcileShadow(ctx, biz.ShadowReconcileInput{IncludeItems: true})
	if err != nil {
		t.Fatalf("reconcile no ci: %v", err)
	}
	if noCI.Mapped != 0 || noCI.Unmatched != 1 || noCI.Items[0].Reason != "matched_without_ci" {
		t.Fatalf("no ci report = %+v", noCI)
	}
}

func TestShadowReconcileRequiresResolverAndValidThresholds(t *testing.T) {
	uc := newUC(t)
	if _, err := uc.ReconcileShadow(context.Background(), biz.ShadowReconcileInput{}); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("unwired error = %v", err)
	}
	uc.SetShadowResolver(shadowResolverFunc(func(context.Context, []biz.ShadowNodeQuery) ([]biz.ShadowIdentityResolution, error) {
		return nil, nil
	}))
	bad := biz.DefaultShadowSwitchThresholds()
	bad.MinMappedRatio = 1.5
	if _, err := uc.ReconcileShadow(context.Background(), biz.ShadowReconcileInput{Thresholds: &bad}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bad threshold error = %v", err)
	}
	// Empty manager topology has no nodes and must not claim readiness.
	empty, err := uc.ReconcileShadow(context.Background(), biz.ShadowReconcileInput{})
	if err != nil {
		t.Fatalf("empty reconcile: %v", err)
	}
	if empty.ReadyToSwitch || len(empty.BlockingReasons) != 1 || empty.BlockingReasons[0] != "no_nodes" {
		t.Fatalf("empty report = %+v", empty)
	}
}
