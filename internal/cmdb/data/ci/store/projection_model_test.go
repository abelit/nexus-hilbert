package store

import (
	"testing"
	"time"

	cmdbmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
)

// RFC-012 persists external identity mappings and an append-only projection
// ledger. The unique keys are the idempotency contract: one identity row per
// (tenant_id, source_system, source_entity_type, source_id), one batch per
// (tenant_id, batch_id), and one item outcome per (tenant_id, batch_id, item_key).
func TestProjectionTablesAndUniqueIndexes(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	for _, table := range []string{
		"c_ci_external_identities",
		"c_ci_projection_batches",
		"c_ci_projection_items",
	} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("table %s was not created", table)
		}
	}

	indexes := []struct {
		model any
		name  string
	}{
		{&projectionmodel.ExternalIdentity{}, "idx_c_ci_external_identities_tenant_source"},
		{&projectionmodel.ExternalIdentity{}, "idx_c_ci_external_identities_ci_id"},
		{&projectionmodel.ExternalIdentity{}, "idx_c_ci_external_identities_canonical_key"},
		{&projectionmodel.Batch{}, "idx_c_ci_projection_batches_tenant_batch"},
		{&projectionmodel.Item{}, "idx_c_ci_projection_items_tenant_batch_item"},
		{&projectionmodel.Item{}, "idx_c_ci_projection_items_ci_id"},
	}
	for _, tc := range indexes {
		if !db.Migrator().HasIndex(tc.model, tc.name) {
			t.Errorf("index %s on %T was not created", tc.name, tc.model)
		}
	}

	identity := projectionmodel.ExternalIdentity{
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         "fp_1",
		CIID:             11,
		CanonicalKey:     "manager:device:fp_1",
		IdentityKind:     "fingerprint",
		IdentityState:    projectionmodel.IdentityStateActive,
	}
	if err := db.Create(&identity).Error; err != nil {
		t.Fatalf("create identity: %v", err)
	}
	duplicateIdentity := projectionmodel.ExternalIdentity{
		SourceSystem:     identity.SourceSystem,
		SourceEntityType: identity.SourceEntityType,
		SourceID:         identity.SourceID,
		CIID:             12,
		CanonicalKey:     "manager:device:fp_1",
		IdentityKind:     identity.IdentityKind,
		IdentityState:    projectionmodel.IdentityStateActive,
	}
	if err := db.Create(&duplicateIdentity).Error; err == nil {
		t.Fatal("duplicate (source_system, source_entity_type, source_id) insert succeeded, want unique constraint error")
	}
	otherIdentity := projectionmodel.ExternalIdentity{
		SourceSystem:     identity.SourceSystem,
		SourceEntityType: identity.SourceEntityType,
		SourceID:         "fp_2",
		CIID:             12,
		CanonicalKey:     "manager:device:fp_2",
		IdentityKind:     identity.IdentityKind,
		IdentityState:    projectionmodel.IdentityStateActive,
	}
	if err := db.Create(&otherIdentity).Error; err != nil {
		t.Fatalf("create identity with a different source_id: %v", err)
	}

	batch := projectionmodel.Batch{
		BatchID:        "batch-1",
		SourceSystem:   "manager",
		SourceRevision: "rev-1",
		RequestedCount: 2,
		Actor:          "machine:infra-connector",
	}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("create batch: %v", err)
	}
	duplicateBatch := projectionmodel.Batch{
		BatchID:        batch.BatchID,
		SourceSystem:   "manager",
		SourceRevision: "rev-2",
		RequestedCount: 1,
		Actor:          "machine:infra-connector",
	}
	if err := db.Create(&duplicateBatch).Error; err == nil {
		t.Fatal("duplicate batch_id insert succeeded, want unique constraint error")
	}

	ciID := cmdbmodel.ID(11)
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	item := projectionmodel.Item{
		BatchID:          batch.BatchID,
		ItemKey:          "device:fp_1",
		SourceEntityType: "device",
		SourceID:         "fp_1",
		CIID:             &ciID,
		Status:           projectionmodel.ItemStatusApplied,
		Reason:           "",
		ChangesJSON:      "[]",
		ObservedAt:       &observed,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("create item: %v", err)
	}
	duplicateItem := projectionmodel.Item{
		BatchID:          item.BatchID,
		ItemKey:          item.ItemKey,
		SourceEntityType: item.SourceEntityType,
		SourceID:         item.SourceID,
		CIID:             &ciID,
		Status:           projectionmodel.ItemStatusUnchanged,
		ChangesJSON:      "[]",
	}
	if err := db.Create(&duplicateItem).Error; err == nil {
		t.Fatal("duplicate (batch_id, item_key) insert succeeded, want unique constraint error")
	}
	otherItem := projectionmodel.Item{
		BatchID:          item.BatchID,
		ItemKey:          "device:fp_2",
		SourceEntityType: "device",
		SourceID:         "fp_2",
		CIID:             &ciID,
		Status:           projectionmodel.ItemStatusUnchanged,
		ChangesJSON:      "[]",
	}
	if err := db.Create(&otherItem).Error; err != nil {
		t.Fatalf("create item with a different item_key: %v", err)
	}
}

func TestExternalIdentityRoundTrip(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	observed := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	lastSeen := observed.Add(30 * time.Minute)
	staleAt := observed.Add(2 * time.Hour)
	want := projectionmodel.ExternalIdentity{
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         "fp_round_trip",
		CIID:             42,
		CanonicalKey:     "manager:device:fp_round_trip",
		IdentityKind:     "fingerprint",
		IdentityState:    projectionmodel.IdentityStateRetired,
		ObservedAt:       &observed,
		LastSeenAt:       &lastSeen,
		StaleAt:          &staleAt,
	}
	if err := db.Create(&want).Error; err != nil {
		t.Fatalf("create identity: %v", err)
	}

	var got projectionmodel.ExternalIdentity
	if err := db.First(&got, want.ID).Error; err != nil {
		t.Fatalf("read identity: %v", err)
	}
	if got.SourceSystem != want.SourceSystem ||
		got.SourceEntityType != want.SourceEntityType ||
		got.SourceID != want.SourceID ||
		got.CIID != want.CIID ||
		got.CanonicalKey != want.CanonicalKey ||
		got.IdentityKind != want.IdentityKind ||
		got.IdentityState != want.IdentityState {
		t.Fatalf("identity scalar fields did not round-trip: got %+v, want %+v", got, want)
	}
	if got.ObservedAt == nil || !got.ObservedAt.Equal(observed) {
		t.Fatalf("ObservedAt = %v, want %v", got.ObservedAt, observed)
	}
	if got.LastSeenAt == nil || !got.LastSeenAt.Equal(lastSeen) {
		t.Fatalf("LastSeenAt = %v, want %v", got.LastSeenAt, lastSeen)
	}
	if got.StaleAt == nil || !got.StaleAt.Equal(staleAt) {
		t.Fatalf("StaleAt = %v, want %v", got.StaleAt, staleAt)
	}
}
