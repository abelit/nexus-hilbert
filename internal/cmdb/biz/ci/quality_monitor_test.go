package ci

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

type qualityMonitorRepo struct {
	readRepoStub
	report    QualityReport
	reportErr error
	saveErr   error
	saved     []QualityReport
}

func (r *qualityMonitorRepo) QualityReport(context.Context) (*QualityReport, error) {
	if r.reportErr != nil {
		return nil, r.reportErr
	}
	report := r.report
	return &report, nil
}

func (r *qualityMonitorRepo) SaveQualitySnapshot(_ context.Context, report QualityReport) (*QualitySnapshotView, error) {
	if r.saveErr != nil {
		return nil, r.saveErr
	}
	r.saved = append(r.saved, report)
	return &QualitySnapshotView{ID: model.ID(len(r.saved)), CreatedAt: report.GeneratedAt, Report: report}, nil
}

func (r *qualityMonitorRepo) ListQualitySnapshots(context.Context, int) ([]QualitySnapshotView, error) {
	return nil, nil
}

func monitorReport() QualityReport {
	return QualityReport{
		Models:           6,
		Instances:        20,
		Relations:        20,
		Hosts:            CategoryCoverage{Total: 10, WithValue: 8, Missing: 2},
		Platforms:        CategoryCoverage{Total: 5, WithValue: 4, Missing: 1},
		Clusters:         CategoryCoverage{Total: 4, WithValue: 3, Missing: 1},
		ServiceInstances: ServiceInstanceQuality{Total: 10, WithHost: 7, MissingHost: 3},
		Governance: map[string]CategoryCoverage{
			"host.environment": {Total: 10, WithValue: 5, Missing: 5},
		},
		RelationQuality: RelationQuality{
			Total: 20, OrphanEndpoints: 1, OrphanRelationType: 1, MissingEvidence: 4,
		},
		Identity:  IdentityQuality{Total: 10, Stale: 2},
		Lifecycle: map[string]int64{"service_instance.total": 10, "service_instance.missing": 4},
	}
}

func monitorThresholds() QualityThresholds {
	t := DefaultQualityThresholds()
	t.MaxHostMissingRatio = 0.15       // 0.20 => warning (below 2x)
	t.MaxPlatformMissingRatio = 0.10   // 0.20 => critical (at 2x)
	t.MaxClusterMissingRatio = 0.50    // 0.25 => no finding
	t.MaxGovernanceMissingRatio = 0.50 // 0.50 => no finding
	t.MaxServiceInstanceHostMissingRatio = 0.35
	t.MaxRelationOrphanRatio = 0.05 // 0.10 => critical (at 2x)
	t.MaxRelationMissingEvidenceRatio = 0.50
	t.MaxIdentityStaleRatio = 0.25
	t.MaxLifecycleMissingRatio = 0.50
	return t
}

func newMonitorForTest(t *testing.T, repo *qualityMonitorRepo, cfg QualityMonitorConfig) (*QualityMonitor, *prometheus.Registry) {
	t.Helper()
	uc := NewUsecase(repo, nil, nil)
	uc.Now = func() time.Time { return time.Unix(1700000000, 0).UTC() }
	reg := prometheus.NewRegistry()
	m := NewQualityMonitor(uc, reg, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if m == nil {
		t.Fatal("NewQualityMonitor returned nil")
	}
	return m, reg
}

func TestQualityMonitorExportsMetricsAndRatios(t *testing.T) {
	repo := &qualityMonitorRepo{report: monitorReport()}
	thresholds := monitorThresholds()
	m, reg := newMonitorForTest(t, repo, QualityMonitorConfig{
		Interval:   time.Minute,
		Thresholds: &thresholds,
	})

	now := time.Unix(1700001234, 0)
	m.sample(context.Background(), now, false)

	if got := testutil.ToFloat64(m.metrics.findings.WithLabelValues(qualityFindingSeverityCritical)); got != 2 {
		t.Errorf("critical findings = %v, want 2", got)
	}
	if got := testutil.ToFloat64(m.metrics.findings.WithLabelValues(qualityFindingSeverityWarning)); got != 1 {
		t.Errorf("warning findings = %v, want 1", got)
	}
	wantRatios := map[string]float64{
		qualityMetricHostKind:            0.2,
		qualityMetricPlatformType:        0.2,
		qualityMetricClusterType:         0.25,
		qualityMetricServiceInstanceHost: 0.3,
		qualityMetricRelationOrphan:      0.1,
		qualityMetricRelationMissingEvid: 0.2,
		qualityMetricIdentityStale:       0.2,
		qualityMetricLifecycleMissing:    0.4,
	}
	for metric, want := range wantRatios {
		if got := testutil.ToFloat64(m.metrics.missingRatio.WithLabelValues(metric)); got != want {
			t.Errorf("missing ratio %s = %v, want %v", metric, got, want)
		}
	}
	if got := testutil.ToFloat64(m.metrics.lastSuccess); got != float64(now.Unix()) {
		t.Errorf("last success = %v, want %d", got, now.Unix())
	}
	if got := testutil.ToFloat64(m.metrics.evaluationErrors); got != 0 {
		t.Errorf("evaluation errors = %v, want 0", got)
	}
	if len(repo.saved) != 0 {
		t.Fatalf("snapshot disabled but saved %d reports", len(repo.saved))
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	names := map[string]bool{}
	for _, family := range families {
		names[family.GetName()] = true
	}
	for _, name := range []string{
		"nexus_hilbert_cmdb_quality_findings",
		"nexus_hilbert_cmdb_quality_missing_ratio",
		"nexus_hilbert_cmdb_quality_last_success_timestamp_seconds",
		"nexus_hilbert_cmdb_quality_evaluation_duration_seconds",
	} {
		if !names[name] {
			t.Errorf("registered metric %s missing from gather", name)
		}
	}
}

func TestQualityMonitorSnapshotsFollowIntervalAndRecordErrors(t *testing.T) {
	repo := &qualityMonitorRepo{report: monitorReport()}
	m, _ := newMonitorForTest(t, repo, QualityMonitorConfig{
		Interval:         time.Minute,
		SnapshotInterval: 10 * time.Minute,
	})
	t0 := time.Unix(1700002000, 0)
	m.sample(context.Background(), t0, true) // initial snapshot
	if len(repo.saved) != 1 {
		t.Fatalf("initial saved = %d, want 1", len(repo.saved))
	}
	if got := testutil.ToFloat64(m.metrics.snapshotLastSuccess); got != float64(t0.Unix()) {
		t.Fatalf("snapshot last success = %v, want %d", got, t0.Unix())
	}

	m.sample(context.Background(), t0.Add(5*time.Minute), false)
	if len(repo.saved) != 1 {
		t.Fatalf("snapshot before interval saved = %d, want 1", len(repo.saved))
	}
	t1 := t0.Add(10 * time.Minute)
	m.sample(context.Background(), t1, false)
	if len(repo.saved) != 2 {
		t.Fatalf("saved after interval = %d, want 2", len(repo.saved))
	}
	if got := testutil.ToFloat64(m.metrics.snapshotLastSuccess); got != float64(t1.Unix()) {
		t.Fatalf("snapshot last success = %v, want %d", got, t1.Unix())
	}

	// A failed snapshot write is counted and does not move the success
	// timestamp; the next due tick retries.
	repo.saveErr = errors.New("write failed")
	m.sample(context.Background(), t1.Add(10*time.Minute), false)
	if got := testutil.ToFloat64(m.metrics.snapshotErrors); got != 1 {
		t.Fatalf("snapshot errors = %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.metrics.snapshotLastSuccess); got != float64(t1.Unix()) {
		t.Fatalf("failed snapshot moved last success to %v", got)
	}
}

func TestQualityMonitorEvaluationErrorKeepsLastSuccess(t *testing.T) {
	repo := &qualityMonitorRepo{report: monitorReport()}
	m, _ := newMonitorForTest(t, repo, QualityMonitorConfig{Interval: time.Minute})
	now := time.Unix(1700003000, 0)
	m.sample(context.Background(), now, false)
	repo.reportErr = errors.New("database unavailable")
	m.sample(context.Background(), now.Add(time.Minute), false)
	if got := testutil.ToFloat64(m.metrics.evaluationErrors); got != 1 {
		t.Fatalf("evaluation errors = %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.metrics.lastSuccess); got != float64(now.Unix()) {
		t.Fatalf("last success after failure = %v, want %d", got, now.Unix())
	}
}

func TestNewQualityMonitorDisabledAndSnapshotOnly(t *testing.T) {
	uc := NewUsecase(&qualityMonitorRepo{report: monitorReport()}, nil, nil)
	if got := NewQualityMonitor(uc, prometheus.NewRegistry(), QualityMonitorConfig{}, nil); got != nil {
		t.Fatalf("disabled monitor = %+v, want nil", got)
	}
	m := NewQualityMonitor(uc, prometheus.NewRegistry(), QualityMonitorConfig{SnapshotInterval: 5 * time.Minute}, nil)
	if m == nil || m.Interval() != 5*time.Minute || m.snapshotInterval != 5*time.Minute {
		t.Fatalf("snapshot-only monitor = %+v", m)
	}
	if got := NewQualityMonitor(nil, prometheus.NewRegistry(), QualityMonitorConfig{Interval: time.Minute}, nil); got != nil {
		t.Fatalf("nil usecase monitor = %+v, want nil", got)
	}
}

func TestQualityMonitorRunStopsOnCancel(t *testing.T) {
	repo := &qualityMonitorRepo{report: monitorReport()}
	m, _ := newMonitorForTest(t, repo, QualityMonitorConfig{Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	deadline := time.After(time.Second)
	for {
		if testutil.ToFloat64(m.metrics.lastSuccess) > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("monitor did not sample")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}
