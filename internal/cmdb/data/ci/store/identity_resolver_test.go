package store

import (
	"context"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
)

func TestResolveExternalIdentitiesStatuses(t *testing.T) {
	f := newProjectionFixture(t)
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	for _, id := range []model.ID{101, 102, 103} {
		ci := cimodel.CI{Base: model.Base{ID: id}, TypeID: f.ct.ID, PropsJSON: "{}"}
		if err := f.db.Create(&ci).Error; err != nil {
			t.Fatalf("create CI %d: %v", id, err)
		}
	}
	rows := []projectionmodel.ExternalIdentity{
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s1", CIID: 101, CanonicalKey: "vcenter:vm:s1", IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now, LastSeenAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s2", CIID: 102, CanonicalKey: "vcenter:vm:s2", IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "host", SourceID: "s2", CIID: 103, CanonicalKey: "vcenter:host:s2", IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s3", CIID: 104, CanonicalKey: "vcenter:vm:s3", IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s4", CIID: 101, CanonicalKey: "vcenter:vm:s4", IdentityState: projectionmodel.IdentityStateRetired, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s5", CIID: 101, CanonicalKey: "vcenter:vm:s5", IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now, StaleAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s6", CIID: 101, CanonicalKey: "vcenter:vm:s6", IdentityState: projectionmodel.IdentityStateSuppressed, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s7", CIID: 101, CanonicalKey: "vcenter:vm:s7", IdentityState: projectionmodel.IdentityStateMerged, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s8", CIID: 101, CanonicalKey: "vcenter:vm:s8", IdentityState: projectionmodel.IdentityStateReplaced, ObservedAt: &now},
		{SourceSystem: "vcenter", SourceEntityType: "vm", SourceID: "s9", CIID: 101, CanonicalKey: "vcenter:vm:s9", IdentityState: "unknown", ObservedAt: &now},
	}
	for i := range rows {
		if err := f.db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("create identity %s: %v", rows[i].SourceID, err)
		}
	}

	got, err := f.repo.ResolveExternalIdentities(context.Background(), "vcenter", []cibiz.IdentityResolveQuery{
		{EntityType: "vm", SourceID: "s1"},
		{SourceID: "s2"}, // entity_type omitted: ambiguous across vm/host
		{EntityType: "vm", SourceID: "s3"},
		{EntityType: "vm", SourceID: "s4"},
		{EntityType: "vm", SourceID: "s5"},
		{EntityType: "vm", SourceID: "s6"},
		{EntityType: "vm", SourceID: "missing"},
		{EntityType: "vm", SourceID: "s7"},
		{EntityType: "vm", SourceID: "s8"},
		{EntityType: "vm", SourceID: "s9"},
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("len = %d, want 10", len(got))
	}
	if got[0].Status != cibiz.IdentityResolutionMatched || got[0].CIID == nil || *got[0].CIID != 101 ||
		got[0].Confidence == nil || *got[0].Confidence != 1 || got[0].EvidenceSource != cibiz.IdentityEvidenceSource ||
		got[0].CanonicalKey != "vcenter:vm:s1" || got[0].ObservedAt == nil {
		t.Fatalf("s1 = %+v", got[0])
	}
	if got[1].Status != cibiz.IdentityResolutionAmbiguous || got[1].Reason != cibiz.IdentityReasonAmbiguous ||
		len(got[1].Candidates) != 2 || got[1].CIID != nil {
		t.Fatalf("s2 ambiguous = %+v", got[1])
	}
	if got[2].Status != cibiz.IdentityResolutionStale || got[2].Reason != cibiz.IdentityReasonCIMissing {
		t.Fatalf("s3 missing CI = %+v", got[2])
	}
	if got[3].Status != cibiz.IdentityResolutionStale || got[3].Reason != cibiz.IdentityReasonRetired {
		t.Fatalf("s4 retired = %+v", got[3])
	}
	if got[4].Status != cibiz.IdentityResolutionStale || got[4].Reason != cibiz.IdentityReasonStale {
		t.Fatalf("s5 stale_at = %+v", got[4])
	}
	if got[5].Status != cibiz.IdentityResolutionUnmatched || got[5].Reason != cibiz.IdentityReasonSuppressed {
		t.Fatalf("s6 suppressed = %+v", got[5])
	}
	if got[6].Status != cibiz.IdentityResolutionUnmatched || got[6].Reason != cibiz.IdentityReasonUnmapped {
		t.Fatalf("missing = %+v", got[6])
	}
	if got[7].Status != cibiz.IdentityResolutionStale || got[7].Reason != cibiz.IdentityReasonMerged ||
		got[7].CIID != nil || len(got[7].Candidates) != 1 {
		t.Fatalf("s7 merged = %+v", got[7])
	}
	if got[8].Status != cibiz.IdentityResolutionStale || got[8].Reason != cibiz.IdentityReasonReplaced || got[8].CIID != nil {
		t.Fatalf("s8 replaced = %+v", got[8])
	}
	if got[9].Status != cibiz.IdentityResolutionStale || got[9].Reason != cibiz.IdentityReasonUnknown || got[9].CIID != nil {
		t.Fatalf("s9 unknown state = %+v", got[9])
	}
}
