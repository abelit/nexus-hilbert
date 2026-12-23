package ci

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// DefaultQualityMonitorInterval is how often the CMDB service samples the
// data-quality report for Prometheus and, when enabled, records trend
// snapshots. It is deliberately much longer than a scrape interval: the
// report runs several aggregate queries and does not need second-level
// freshness.
const DefaultQualityMonitorInterval = 5 * time.Minute

// QualityMetric labels are closed, bounded sets. Do not add host names, model
// ids, CI ids or arbitrary attribute names here.
const (
	qualityMetricHostKind            = "host_kind"
	qualityMetricPlatformType        = "platform_type"
	qualityMetricClusterType         = "cluster_type"
	qualityMetricServiceInstanceHost = "service_instance_host"
	qualityMetricRelationOrphan      = "relation_orphan"
	qualityMetricRelationMissingEvid = "relation_missing_evidence"
	qualityMetricIdentityStale       = "identity_stale"
	qualityMetricLifecycleMissing    = "lifecycle_missing"
	qualityFindingSeverityCritical   = "critical"
	qualityFindingSeverityWarning    = "warning"
	qualityEvaluationTimeout         = 30 * time.Second
)

var qualityRatioMetrics = []string{
	qualityMetricHostKind,
	qualityMetricPlatformType,
	qualityMetricClusterType,
	qualityMetricServiceInstanceHost,
	qualityMetricRelationOrphan,
	qualityMetricRelationMissingEvid,
	qualityMetricIdentityStale,
	qualityMetricLifecycleMissing,
}

// QualityMonitorConfig controls the periodic CMDB data-quality evaluation.
// Interval <= 0 and SnapshotInterval <= 0 disable the monitor. SnapshotInterval
// <= 0 disables automatic trend snapshots while keeping metrics.
type QualityMonitorConfig struct {
	Interval         time.Duration
	SnapshotInterval time.Duration
	Thresholds       *QualityThresholds
}

// QualityMonitor periodically evaluates the quality report, exports bounded
// Prometheus gauges/counters, and optionally persists trend snapshots. It is
// read-only unless SnapshotInterval > 0.
type QualityMonitor struct {
	uc               *Usecase
	log              *slog.Logger
	thresholds       QualityThresholds
	interval         time.Duration
	snapshotInterval time.Duration
	metrics          *qualityMetrics
	lastSnapshot     time.Time
}

type qualityMetrics struct {
	findings            *prometheus.GaugeVec
	missingRatio        *prometheus.GaugeVec
	lastSuccess         prometheus.Gauge
	evaluationDuration  prometheus.Histogram
	evaluationErrors    prometheus.Counter
	snapshotLastSuccess prometheus.Gauge
	snapshotErrors      prometheus.Counter
}

func newQualityMetrics(reg prometheus.Registerer) *qualityMetrics {
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	m := &qualityMetrics{
		findings: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "nexus_hilbert_cmdb_quality_findings",
				Help: "Number of threshold-evaluated CMDB quality findings by severity (critical|warning).",
			},
			[]string{"severity"},
		),
		missingRatio: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "nexus_hilbert_cmdb_quality_missing_ratio",
				Help: "CMDB quality missing/problem ratio in [0,1] by metric (host_kind, platform_type, cluster_type, service_instance_host, relation_orphan, relation_missing_evidence, identity_stale, lifecycle_missing).",
			},
			[]string{"metric"},
		),
		lastSuccess: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "nexus_hilbert_cmdb_quality_last_success_timestamp_seconds",
				Help: "Unix timestamp of the last successful CMDB quality evaluation.",
			},
		),
		evaluationDuration: prometheus.NewHistogram(
			prometheus.HistogramOpts{
				Name:    "nexus_hilbert_cmdb_quality_evaluation_duration_seconds",
				Help:    "Duration of one CMDB quality report evaluation in seconds.",
				Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
			},
		),
		evaluationErrors: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "nexus_hilbert_cmdb_quality_evaluation_errors_total",
				Help: "Total failed CMDB quality evaluations.",
			},
		),
		snapshotLastSuccess: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "nexus_hilbert_cmdb_quality_snapshot_last_success_timestamp_seconds",
				Help: "Unix timestamp of the last successful automatic CMDB quality snapshot.",
			},
		),
		snapshotErrors: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "nexus_hilbert_cmdb_quality_snapshot_errors_total",
				Help: "Total failed automatic CMDB quality snapshot writes.",
			},
		),
	}
	reg.MustRegister(m.findings, m.missingRatio, m.lastSuccess, m.evaluationDuration,
		m.evaluationErrors, m.snapshotLastSuccess, m.snapshotErrors)
	// Initialize bounded label series so scrapes before the first evaluation
	// (or after a restart) are explicit zeros rather than missing series.
	m.findings.WithLabelValues(qualityFindingSeverityCritical).Set(0)
	m.findings.WithLabelValues(qualityFindingSeverityWarning).Set(0)
	for _, metric := range qualityRatioMetrics {
		m.missingRatio.WithLabelValues(metric).Set(0)
	}
	return m
}

// NewQualityMonitor builds the monitor and registers its metrics on reg. It
// returns nil when both intervals are non-positive (monitor disabled).
func NewQualityMonitor(uc *Usecase, reg prometheus.Registerer, cfg QualityMonitorConfig, log *slog.Logger) *QualityMonitor {
	if uc == nil {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = cfg.SnapshotInterval
	}
	if interval <= 0 {
		return nil
	}
	snapshotInterval := cfg.SnapshotInterval
	if snapshotInterval > 0 && snapshotInterval < interval {
		snapshotInterval = interval
	}
	thresholds := DefaultQualityThresholds()
	if cfg.Thresholds != nil {
		thresholds = *cfg.Thresholds
	}
	return &QualityMonitor{
		uc:               uc,
		log:              log,
		thresholds:       thresholds,
		interval:         interval,
		snapshotInterval: snapshotInterval,
		metrics:          newQualityMetrics(reg),
	}
}

// Interval returns the effective evaluation interval (zero when disabled).
func (m *QualityMonitor) Interval() time.Duration {
	if m == nil {
		return 0
	}
	return m.interval
}

// Run evaluates immediately, then every interval until ctx is cancelled.
// With SnapshotInterval > 0 the immediate evaluation also records the initial
// trend snapshot; later snapshots follow the configured interval.
func (m *QualityMonitor) Run(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.sample(ctx, time.Now(), true)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			m.sample(ctx, now, false)
		}
	}
}

// sample runs one quality evaluation. Errors are logged and counted; the loop
// keeps running because a transient database error should not stop the
// monitor.
func (m *QualityMonitor) sample(ctx context.Context, now time.Time, forceSnapshot bool) {
	evalCtx, cancel := context.WithTimeout(ctx, qualityEvaluationTimeout)
	defer cancel()

	started := time.Now()
	report, err := m.uc.QualityReport(evalCtx)
	if err != nil {
		m.metrics.evaluationErrors.Inc()
		m.log.Warn("cmdb quality monitor: evaluation failed", slog.Any("err", err))
		return
	}
	findings := EvaluateQualityFindings(report, m.thresholds)
	m.metrics.evaluationDuration.Observe(time.Since(started).Seconds())
	m.updateMetrics(report, findings, now)

	if m.snapshotInterval <= 0 {
		return
	}
	if !forceSnapshot && !m.lastSnapshot.IsZero() && now.Sub(m.lastSnapshot) < m.snapshotInterval {
		return
	}
	repo, ok := m.uc.repo.(QualityHistoryRepo)
	if !ok {
		m.metrics.snapshotErrors.Inc()
		m.log.Warn("cmdb quality monitor: snapshot repository not wired")
		return
	}
	saved, err := repo.SaveQualitySnapshot(evalCtx, *report)
	if err != nil {
		m.metrics.snapshotErrors.Inc()
		m.log.Warn("cmdb quality monitor: snapshot failed", slog.Any("err", err))
		return
	}
	m.lastSnapshot = now
	m.metrics.snapshotLastSuccess.Set(float64(now.Unix()))
	m.log.Info("cmdb quality monitor: snapshot recorded", slog.Int64("id", int64(saved.ID)))
}

func (m *QualityMonitor) updateMetrics(report *QualityReport, findings []QualityFinding, now time.Time) {
	critical, warning := 0, 0
	for _, finding := range findings {
		if finding.Severity == qualityFindingSeverityCritical {
			critical++
		} else {
			warning++
		}
	}
	m.metrics.findings.WithLabelValues(qualityFindingSeverityCritical).Set(float64(critical))
	m.metrics.findings.WithLabelValues(qualityFindingSeverityWarning).Set(float64(warning))

	missing := map[string]float64{
		qualityMetricHostKind:            ratioOf(report.Hosts.Missing, report.Hosts.Total),
		qualityMetricPlatformType:        ratioOf(report.Platforms.Missing, report.Platforms.Total),
		qualityMetricClusterType:         ratioOf(report.Clusters.Missing, report.Clusters.Total),
		qualityMetricServiceInstanceHost: ratioOf(report.ServiceInstances.MissingHost, report.ServiceInstances.Total),
		qualityMetricRelationOrphan:      ratioOf(report.RelationQuality.OrphanEndpoints+report.RelationQuality.OrphanRelationType, report.RelationQuality.Total),
		qualityMetricRelationMissingEvid: ratioOf(report.RelationQuality.MissingEvidence, report.RelationQuality.Total),
		qualityMetricIdentityStale:       ratioOf(report.Identity.Stale, report.Identity.Total),
		qualityMetricLifecycleMissing: ratioOf(
			report.Lifecycle["service_instance.missing"],
			report.Lifecycle["service_instance.total"],
		),
	}
	for metric, value := range missing {
		m.metrics.missingRatio.WithLabelValues(metric).Set(value)
	}
	m.metrics.lastSuccess.Set(float64(now.Unix()))
}

func ratioOf(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) / float64(total)
}

// String documents the monitor for logs/tests without exposing internals.
func (m *QualityMonitor) String() string {
	if m == nil {
		return "quality-monitor(disabled)"
	}
	return fmt.Sprintf("quality-monitor(interval=%s,snapshot=%s)", m.interval, m.snapshotInterval)
}
