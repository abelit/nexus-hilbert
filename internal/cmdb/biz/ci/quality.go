package ci

import (
	"context"
	"fmt"
	"sort"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// CategoryCoverage is one key attribute's population and value distribution.
type CategoryCoverage struct {
	Total     int64            `json:"total"`
	WithValue int64            `json:"with_value"`
	Missing   int64            `json:"missing"`
	Values    map[string]int64 `json:"values,omitempty"`
}

// ServiceInstanceQuality summarizes instance-to-host/node linkage coverage.
type ServiceInstanceQuality struct {
	Total       int64 `json:"total"`
	WithHost    int64 `json:"with_host"`
	MissingHost int64 `json:"missing_host"`
}

// RelationQuality summarizes relation graph integrity and provenance.
type RelationQuality struct {
	Total              int64            `json:"total"`
	ByType             map[string]int64 `json:"by_type,omitempty"`
	OrphanEndpoints    int64            `json:"orphan_endpoints"`
	OrphanRelationType int64            `json:"orphan_relation_type"`
	SelfLoops          int64            `json:"self_loops"`
	MissingEvidence    int64            `json:"missing_evidence"`
	LegacyEvidence     int64            `json:"legacy_evidence"`
	MissingObservedAt  int64            `json:"missing_observed_at"`
}

// IdentityQuality summarizes external identities and projection outcomes.
type IdentityQuality struct {
	Total              int64            `json:"total"`
	ByState            map[string]int64 `json:"by_state,omitempty"`
	Stale              int64            `json:"stale"`
	ProjectionOutcomes map[string]int64 `json:"projection_outcomes,omitempty"`
}

// QualityReport is a read-only CMDB data-quality snapshot used by AIOps
// governance dashboards and periodic inspections.
type QualityReport struct {
	GeneratedAt      time.Time                   `json:"generated_at"`
	Models           int64                       `json:"models"`
	Instances        int64                       `json:"instances"`
	Relations        int64                       `json:"relations"`
	Hosts            CategoryCoverage            `json:"hosts"`
	Platforms        CategoryCoverage            `json:"platforms"`
	Clusters         CategoryCoverage            `json:"clusters"`
	ServiceInstances ServiceInstanceQuality      `json:"service_instances"`
	Governance       map[string]CategoryCoverage `json:"governance,omitempty"`
	RelationQuality  RelationQuality             `json:"relation_quality"`
	Identity         IdentityQuality             `json:"identity"`
	Lifecycle        map[string]int64            `json:"lifecycle,omitempty"`
}

// QualityRepo is the optional read port for the data-quality report.
type QualityRepo interface {
	QualityReport(ctx context.Context) (*QualityReport, error)
}

// QualityReport builds the read-only data-quality snapshot. The generated
// timestamp comes from the usecase clock so tests are deterministic.
func (u *Usecase) QualityReport(ctx context.Context) (*QualityReport, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(QualityRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	report, err := repo.QualityReport(ctx)
	if err != nil {
		return nil, err
	}
	if report == nil {
		report = &QualityReport{}
	}
	report.GeneratedAt = u.Now().UTC()
	return report, nil
}

// QualitySnapshotView is one persisted trend point.
type QualitySnapshotView struct {
	ID        model.ID      `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	Report    QualityReport `json:"report"`
}

// QualityHistoryRepo persists and lists quality snapshots.
type QualityHistoryRepo interface {
	SaveQualitySnapshot(ctx context.Context, report QualityReport) (*QualitySnapshotView, error)
	ListQualitySnapshots(ctx context.Context, limit int) ([]QualitySnapshotView, error)
}

// RecordQualitySnapshot computes the current report and persists it as a trend
// point. The report is read first, then stored as immutable JSON.
func (u *Usecase) RecordQualitySnapshot(ctx context.Context) (*QualitySnapshotView, error) {
	report, err := u.QualityReport(ctx)
	if err != nil {
		return nil, err
	}
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(QualityHistoryRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	return repo.SaveQualitySnapshot(ctx, *report)
}

// QualityHistory returns up to limit recent snapshots (default 20, max 100).
func (u *Usecase) QualityHistory(ctx context.Context, limit int) ([]QualitySnapshotView, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.repo.(QualityHistoryRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	items, err := repo.ListQualitySnapshots(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("cmdb quality history: %w", err)
	}
	if items == nil {
		items = []QualitySnapshotView{}
	}
	return items, nil
}

// QualityThresholds bounds the acceptable missing/orphan/stale ratios in a
// quality report. A threshold is a ratio in [0,1]; a report exceeding it
// produces a finding. Values are deliberately explicit at the call boundary:
// the zero value is meaningful (no tolerance), while a nil threshold option
// from the usecase selects DefaultQualityThresholds.
type QualityThresholds struct {
	MaxHostMissingRatio                float64 `json:"max_host_missing_ratio"`
	MaxPlatformMissingRatio            float64 `json:"max_platform_missing_ratio"`
	MaxClusterMissingRatio             float64 `json:"max_cluster_missing_ratio"`
	MaxGovernanceMissingRatio          float64 `json:"max_governance_missing_ratio"`
	MaxServiceInstanceHostMissingRatio float64 `json:"max_service_instance_host_missing_ratio"`
	MaxRelationOrphanRatio             float64 `json:"max_relation_orphan_ratio"`
	MaxRelationMissingEvidenceRatio    float64 `json:"max_relation_missing_evidence_ratio"`
	MaxIdentityStaleRatio              float64 `json:"max_identity_stale_ratio"`
	MaxLifecycleMissingRatio           float64 `json:"max_lifecycle_missing_ratio"`
}

// DefaultQualityThresholds returns conservative alert thresholds for a normal
// AIOps deployment. Operators can tighten them per environment through the
// findings API query parameters.
func DefaultQualityThresholds() QualityThresholds {
	return QualityThresholds{
		MaxHostMissingRatio:                0.10,
		MaxPlatformMissingRatio:            0.10,
		MaxClusterMissingRatio:             0.10,
		MaxGovernanceMissingRatio:          0.20,
		MaxServiceInstanceHostMissingRatio: 0.20,
		MaxRelationOrphanRatio:             0.01,
		MaxRelationMissingEvidenceRatio:    0.50,
		MaxIdentityStaleRatio:              0.10,
		MaxLifecycleMissingRatio:           0.20,
	}
}

// QualityFinding is one threshold breach in a QualityReport.
type QualityFinding struct {
	Code      string  `json:"code"`
	Severity  string  `json:"severity"`
	Metric    string  `json:"metric"`
	Subject   string  `json:"subject,omitempty"`
	Observed  float64 `json:"observed"`
	Threshold float64 `json:"threshold"`
	Message   string  `json:"message"`
}

// QualityFindingsReport is the threshold-evaluated view of a quality report.
type QualityFindingsReport struct {
	GeneratedAt time.Time         `json:"generated_at"`
	Thresholds  QualityThresholds `json:"thresholds"`
	Findings    []QualityFinding  `json:"findings"`
	Total       int               `json:"total"`
}

// Validate checks that every threshold is a ratio in [0,1].
func (t QualityThresholds) Validate() error {
	for name, v := range map[string]float64{
		"max_host_missing_ratio":                  t.MaxHostMissingRatio,
		"max_platform_missing_ratio":              t.MaxPlatformMissingRatio,
		"max_cluster_missing_ratio":               t.MaxClusterMissingRatio,
		"max_governance_missing_ratio":            t.MaxGovernanceMissingRatio,
		"max_service_instance_host_missing_ratio": t.MaxServiceInstanceHostMissingRatio,
		"max_relation_orphan_ratio":               t.MaxRelationOrphanRatio,
		"max_relation_missing_evidence_ratio":     t.MaxRelationMissingEvidenceRatio,
		"max_identity_stale_ratio":                t.MaxIdentityStaleRatio,
		"max_lifecycle_missing_ratio":             t.MaxLifecycleMissingRatio,
	} {
		if v < 0 || v > 1 {
			return fmt.Errorf("%w: %s must be between 0 and 1", errs.ErrInvalid, name)
		}
	}
	return nil
}

// EvaluateQualityFindings applies thresholds to a report without mutating it.
func EvaluateQualityFindings(report *QualityReport, thresholds QualityThresholds) []QualityFinding {
	findings := []QualityFinding{}
	if report == nil {
		return findings
	}
	add := func(code, metric, subject string, missing, total int64, threshold float64, label string) {
		if total <= 0 || missing <= 0 {
			return
		}
		observed := float64(missing) / float64(total)
		if observed <= threshold {
			return
		}
		severity := "warning"
		if threshold == 0 || observed >= threshold*2 {
			severity = "critical"
		}
		findings = append(findings, QualityFinding{
			Code: code, Severity: severity, Metric: metric, Subject: subject,
			Observed: observed, Threshold: threshold,
			Message: fmt.Sprintf("%s: %d of %d missing (%.1f%% > %.1f%%)", label, missing, total, observed*100, threshold*100),
		})
	}

	add("host_classification_missing", "host_kind", "", report.Hosts.Missing, report.Hosts.Total, thresholds.MaxHostMissingRatio, "host host_kind missing")
	add("platform_classification_missing", "platform_type", "", report.Platforms.Missing, report.Platforms.Total, thresholds.MaxPlatformMissingRatio, "platform platform_type missing")
	add("cluster_classification_missing", "cluster_type", "", report.Clusters.Missing, report.Clusters.Total, thresholds.MaxClusterMissingRatio, "cluster cluster_type missing")
	add("service_instance_host_missing", "service_instance_host", "", report.ServiceInstances.MissingHost, report.ServiceInstances.Total, thresholds.MaxServiceInstanceHostMissingRatio, "service_instance RUNS_ON host/k8s_node missing")

	governanceKeys := make([]string, 0, len(report.Governance))
	for key := range report.Governance {
		governanceKeys = append(governanceKeys, key)
	}
	sort.Strings(governanceKeys)
	for _, key := range governanceKeys {
		cov := report.Governance[key]
		add("governance_missing", "governance", key, cov.Missing, cov.Total, thresholds.MaxGovernanceMissingRatio, key+" missing")
	}

	if report.RelationQuality.Total > 0 {
		orphan := report.RelationQuality.OrphanEndpoints + report.RelationQuality.OrphanRelationType
		add("relation_orphan", "relations", "", orphan, report.RelationQuality.Total, thresholds.MaxRelationOrphanRatio, "relations with orphan endpoint/type")
		add("relation_missing_evidence", "relations", "", report.RelationQuality.MissingEvidence, report.RelationQuality.Total, thresholds.MaxRelationMissingEvidenceRatio, "relations missing evidence_source")
	}
	add("identity_stale", "identities", "", report.Identity.Stale, report.Identity.Total, thresholds.MaxIdentityStaleRatio, "external identities stale/retired/suppressed")

	lifecycleTotal := report.Lifecycle["service_instance.total"]
	lifecycleMissing := report.Lifecycle["service_instance.missing"]
	add("lifecycle_missing", "service_instance_lifecycle", "", lifecycleMissing, lifecycleTotal, thresholds.MaxLifecycleMissingRatio, "service_instance lifecycle_status missing")
	return findings
}

// QualityFindings computes the current quality report and evaluates the given
// thresholds. A nil thresholds argument uses DefaultQualityThresholds.
func (u *Usecase) QualityFindings(ctx context.Context, thresholds *QualityThresholds) (*QualityFindingsReport, error) {
	t := DefaultQualityThresholds()
	if thresholds != nil {
		t = *thresholds
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	report, err := u.QualityReport(ctx)
	if err != nil {
		return nil, err
	}
	findings := EvaluateQualityFindings(report, t)
	return &QualityFindingsReport{
		GeneratedAt: u.Now().UTC(),
		Thresholds:  t,
		Findings:    findings,
		Total:       len(findings),
	}, nil
}
