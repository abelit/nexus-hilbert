package ci

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type qualityFindingsRepo struct {
	readRepoStub
	report QualityReport
}

func (r *qualityFindingsRepo) QualityReport(context.Context) (*QualityReport, error) {
	report := r.report
	return &report, nil
}

func TestEvaluateQualityFindingsThresholds(t *testing.T) {
	report := &QualityReport{
		Hosts:            CategoryCoverage{Total: 10, Missing: 2},
		Platforms:        CategoryCoverage{Total: 10, Missing: 0},
		Clusters:         CategoryCoverage{Total: 4, Missing: 1},
		ServiceInstances: ServiceInstanceQuality{Total: 10, MissingHost: 5},
		Governance: map[string]CategoryCoverage{
			"host.environment": {Total: 10, Missing: 3},
		},
		RelationQuality: RelationQuality{Total: 100, OrphanEndpoints: 2, MissingEvidence: 60},
		Identity:        IdentityQuality{Total: 10, Stale: 1},
		Lifecycle:       map[string]int64{"service_instance.total": 10, "service_instance.missing": 4},
	}
	got := EvaluateQualityFindings(report, QualityThresholds{
		MaxHostMissingRatio:                0.15,
		MaxPlatformMissingRatio:            0.10,
		MaxClusterMissingRatio:             0.10,
		MaxGovernanceMissingRatio:          0.20,
		MaxServiceInstanceHostMissingRatio: 0.20,
		MaxRelationOrphanRatio:             0.01,
		MaxRelationMissingEvidenceRatio:    0.50,
		MaxIdentityStaleRatio:              0.10,
		MaxLifecycleMissingRatio:           0.20,
	})
	codes := map[string]QualityFinding{}
	for _, f := range got {
		codes[f.Code] = f
	}
	for _, code := range []string{
		"host_classification_missing", "cluster_classification_missing",
		"service_instance_host_missing", "governance_missing",
		"relation_missing_evidence", "lifecycle_missing",
	} {
		if _, ok := codes[code]; !ok {
			t.Errorf("missing finding %s in %+v", code, got)
		}
	}
	if _, ok := codes["platform_classification_missing"]; ok {
		t.Errorf("platform with zero missing should not alert: %+v", codes["platform_classification_missing"])
	}
	if orphan, ok := codes["relation_orphan"]; !ok || orphan.Observed != 0.02 || orphan.Severity != "critical" {
		t.Errorf("orphan finding = %+v, present=%v", orphan, ok)
	}
	// Each finding must carry the observed ratio and configured threshold.
	host := codes["host_classification_missing"]
	if host.Observed != 0.2 || host.Threshold != 0.15 || host.Severity != "warning" {
		t.Fatalf("host finding = %+v", host)
	}
	// The governance finding keeps the subject so a dashboard can link to it.
	for _, f := range got {
		if f.Code == "governance_missing" && f.Subject != "host.environment" {
			t.Fatalf("governance subject = %+v", f)
		}
	}
}

func TestQualityFindingsNilThresholdsUsesDefaultsAndValidates(t *testing.T) {
	repo := &qualityFindingsRepo{report: QualityReport{Hosts: CategoryCoverage{Total: 10, Missing: 5}}}
	uc := NewUsecase(repo, nil, nil)
	got, err := uc.QualityFindings(context.Background(), nil)
	if err != nil {
		t.Fatalf("QualityFindings: %v", err)
	}
	if got.Total != 1 || got.Findings[0].Code != "host_classification_missing" || got.Findings[0].Threshold != DefaultQualityThresholds().MaxHostMissingRatio {
		t.Fatalf("report = %+v", got)
	}
	bad := QualityThresholds{MaxHostMissingRatio: 1.5}
	if _, err := uc.QualityFindings(context.Background(), &bad); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("invalid threshold error = %v", err)
	}
}
