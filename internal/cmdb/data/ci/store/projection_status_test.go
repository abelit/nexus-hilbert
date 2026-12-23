package store

import (
	"context"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
)

func TestQueryProjectionStatuses(t *testing.T) {
	f := newProjectionFixture(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	ciID := int32(55)
	identity := projectionmodel.ExternalIdentity{
		SourceSystem: "manager", SourceEntityType: "device", SourceID: "s1",
		CIID: ciID, CanonicalKey: "manager:device:s1", IdentityKind: "fingerprint",
		IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now, LastSeenAt: &now,
	}
	if err := f.db.Create(&identity).Error; err != nil {
		t.Fatalf("create identity: %v", err)
	}
	conflictIdentity := projectionmodel.ExternalIdentity{
		SourceSystem: "manager", SourceEntityType: "device", SourceID: "s2",
		CIID: 57, CanonicalKey: "manager:device:s2", IdentityKind: "fingerprint",
		IdentityState: projectionmodel.IdentityStateActive, ObservedAt: &now,
	}
	if err := f.db.Create(&conflictIdentity).Error; err != nil {
		t.Fatalf("create conflict identity: %v", err)
	}
	batch := projectionmodel.Batch{BatchID: "b1", SourceSystem: "manager", SourceRevision: "rev", RequestedCount: 1, ItemRefsJSON: "[]"}
	if err := f.db.Create(&batch).Error; err != nil {
		t.Fatalf("create batch: %v", err)
	}
	item := projectionmodel.Item{
		BatchID: "b1", ItemKey: "device:s1", SourceEntityType: "device", SourceID: "s1",
		CIID: &ciID, Status: projectionmodel.ItemStatusApplied, Reason: "", ChangesJSON: "[]", ObservedAt: &now,
	}
	if err := f.db.Create(&item).Error; err != nil {
		t.Fatalf("create item: %v", err)
	}
	conflictItem := projectionmodel.Item{
		BatchID: "b1", ItemKey: "device:s2", SourceEntityType: "device", SourceID: "s2",
		Status: projectionmodel.ItemStatusConflict, Reason: "canonical_key_exists", ChangesJSON: "[]", ObservedAt: &now,
	}
	if err := f.db.Create(&conflictItem).Error; err != nil {
		t.Fatalf("create conflict item: %v", err)
	}
	suppressed := projectionmodel.ExternalIdentity{
		SourceSystem: "manager", SourceEntityType: "device", SourceID: "s3",
		CIID: 56, CanonicalKey: "manager:device:s3", IdentityKind: "fingerprint",
		IdentityState: projectionmodel.IdentityStateSuppressed, ObservedAt: &now,
	}
	if err := f.db.Create(&suppressed).Error; err != nil {
		t.Fatalf("create suppressed identity: %v", err)
	}

	got, err := f.repo.QueryProjectionStatuses(context.Background(), "manager", []cibiz.ProjectionStatusQuery{
		{EntityType: "device", SourceID: "s1"},
		{EntityType: "device", SourceID: "s2"},
		{EntityType: "device", SourceID: "s3"},
		{EntityType: "device", SourceID: "missing"},
	})
	if err != nil {
		t.Fatalf("QueryProjectionStatuses: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("len = %d", len(got))
	}
	if got[0].State != "synced" || got[0].CIID == nil || *got[0].CIID != 55 || got[0].ProjectedAt == nil || got[0].BatchID != "b1" {
		t.Fatalf("s1 = %+v", got[0])
	}
	if got[1].State != "conflict" || got[1].Reason != "canonical_key_exists" {
		t.Fatalf("s2 = %+v", got[1])
	}
	if got[2].State != "suppressed" {
		t.Fatalf("s3 = %+v", got[2])
	}
	if got[3].State != "never" {
		t.Fatalf("missing = %+v", got[3])
	}
}
