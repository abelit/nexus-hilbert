package investigator

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/contract"
	alertmodel "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestAutoInvestigationFilterBlocksAutoButNotManualForce(t *testing.T) {
	repo := &fakeRepo{}
	uc := NewUsecase(repo, &fakeSpawner{}, nil, Config{Enabled: true, MinSeverity: "warning"}, nil)
	uc.SetAutoInvestigationFilter(func(*alertmodel.Incident) bool { return false })
	inc := &alertmodel.Incident{ID: 501, Rule: "DeviceDiskHigh", Severity: "critical", SourceType: alertmodel.IncidentSourceNative}

	uc.Enqueue(context.Background(), inc)
	if len(repo.created) != 0 {
		t.Fatalf("auto Enqueue created %d reports, want 0 under strategy filter", len(repo.created))
	}
	if err := uc.ForceEnqueue(context.Background(), inc); err != nil {
		t.Fatalf("ForceEnqueue: %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("manual ForceEnqueue created %d reports, want 1", len(repo.created))
	}
}

type fakeBudgetGate struct {
	allow    bool
	acquire  atomic.Int32
	release  atomic.Int32
	lastKey  string
	lastKind string
	lastLim  int
}

func (g *fakeBudgetGate) Acquire(_ context.Context, key, kind, _ string, limit int, _, _ time.Time) (bool, error) {
	g.acquire.Add(1)
	g.lastKey, g.lastKind, g.lastLim = key, kind, limit
	return g.allow, nil
}

func (g *fakeBudgetGate) Release(_ context.Context, _ string, _ string) error {
	g.release.Add(1)
	return nil
}

func TestInvestigationBudgetGateLimitsAndReleases(t *testing.T) {
	repo := &fakeRepo{}
	gate := &fakeBudgetGate{allow: false}
	uc := NewUsecase(repo, &fakeSpawner{}, nil, Config{Enabled: true, MinSeverity: "warning", MaxConcurrent: 2}, nil)
	uc.WithInvestigationBudget(gate, 2)
	inc := &alertmodel.Incident{ID: 601, Rule: "DeviceDiskHigh", Severity: "critical", SourceType: alertmodel.IncidentSourceNative}
	uc.Enqueue(context.Background(), inc)
	if gate.acquire.Load() != 1 || gate.lastLim != 2 || gate.lastKind != "native_investigation" {
		t.Fatalf("budget gate not used: %+v", gate)
	}
	if len(repo.created) != 1 || repo.created[0].Status != alertmodel.InvestigationStatusSkipped {
		t.Fatalf("expected skipped report when shared budget full, got %+v", repo.created)
	}
	if !strings.Contains(repo.created[0].StatusReason, "shared concurrency limit") {
		t.Fatalf("status reason = %q", repo.created[0].StatusReason)
	}
	if gate.release.Load() != 0 {
		t.Fatalf("blocked acquire must not release another slot: %d", gate.release.Load())
	}

	gate.allow = true
	repo2 := &fakeRepo{}
	spawner := &fakeSpawner{worker: &chatruntime.Worker{ID: "wkr_gate", SessionID: "ses_gate", Result: "done"}}
	uc2 := NewUsecase(repo2, spawner, nil, Config{Enabled: true, MinSeverity: "warning", MaxConcurrent: 2}, nil)
	uc2.WithInvestigationBudget(gate, 2)
	uc2.Enqueue(context.Background(), &alertmodel.Incident{ID: 602, Rule: "DeviceDiskHigh", Severity: "critical", SourceType: alertmodel.IncidentSourceNative})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && gate.release.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if gate.release.Load() != 1 {
		t.Fatalf("budget slot was not released after run: %d", gate.release.Load())
	}
}
