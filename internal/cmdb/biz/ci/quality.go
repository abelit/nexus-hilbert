package ci

import (
	"context"
	"fmt"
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
