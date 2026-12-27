package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	projAttrExternalID model.ID = 101
	projAttrHostname   model.ID = 102
)

// projectionFixture is a model whose unique attribute (`external_id`) and
// `hostname` are both source-owned, mirroring an RFC-012 projection target.
type projectionFixture struct {
	repo  *ProjectionRepo
	db    *gorm.DB
	ct    citypemodel.CIType
	specs map[model.ID]cibiz.AttributeSpec
}

func newProjectionFixture(t *testing.T) *projectionFixture {
	t.Helper()
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}); err != nil {
		t.Fatalf("migrate CI type table: %v", err)
	}
	specs := map[model.ID]cibiz.AttributeSpec{
		projAttrExternalID: {
			ID: projAttrExternalID, Name: "external_id", Alias: "外部 ID",
			ValueType: valuemodel.TypeText, IsIndex: true, IsUnique: true, IsRequired: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projAttrHostname: {
			ID: projAttrHostname, Name: "hostname", Alias: "主机名",
			ValueType: valuemodel.TypeText, IsIndex: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
	}
	ct := citypemodel.CIType{
		Name: "projected_host", Alias: "投影主机",
		UniqueID: projAttrExternalID, Enabled: true,
	}
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("create CI type: %v", err)
	}
	return &projectionFixture{
		repo:  NewProjectionRepo(db),
		db:    db,
		ct:    ct,
		specs: specs,
	}
}

func (f *projectionFixture) createBatch(t *testing.T, batchID, revision string) {
	t.Helper()
	if err := f.repo.CreateProjectionBatch(context.Background(), cibiz.ProjectionBatchState{
		BatchID:        batchID,
		SourceSystem:   "manager",
		SourceRevision: revision,
		Actor:          "tok_projection",
		RequestedCount: 1,
	}); err != nil {
		t.Fatalf("CreateProjectionBatch(%q) error = %v", batchID, err)
	}
}

// item builds a projected item write. It deliberately leaves the unique
// attribute out of Values: the store must defensively write the canonical key
// as the unique value.
func (f *projectionFixture) item(batchID, itemKey, sourceID, canonicalKey, hostname string, observedAt time.Time) cibiz.ProjectedItemWrite {
	return cibiz.ProjectedItemWrite{
		BatchID:          batchID,
		ItemKey:          itemKey,
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         sourceID,
		TypeID:           f.ct.ID,
		UniqueAttrID:     projAttrExternalID,
		CanonicalKey:     canonicalKey,
		Specs:            f.specs,
		Values:           map[model.ID]any{projAttrHostname: hostname},
		ObservedAt:       observedAt,
		Audit:            cibiz.AuditInfo{Actor: 7},
	}
}

func projCountRows(t *testing.T, db *gorm.DB, value any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(value).Count(&n).Error; err != nil {
		t.Fatalf("count %T: %v", value, err)
	}
	return n
}

func projTextValue(t *testing.T, db *gorm.DB, ciID, attrID model.ID) string {
	t.Helper()
	var rows []valuemodel.ValueIndexText
	if err := db.Where("ci_id = ? AND attr_id = ?", ciID, attrID).Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("load text value ci=%d attr=%d: %v", ciID, attrID, err)
	}
	if len(rows) != 1 {
		t.Fatalf("text value rows for ci %d attr %d = %d, want 1", ciID, attrID, len(rows))
	}
	return rows[0].Value
}

func projLoadIdentity(t *testing.T, db *gorm.DB, sourceID string) projectionmodel.ExternalIdentity {
	t.Helper()
	var identity projectionmodel.ExternalIdentity
	if err := db.Where("source_system = ? AND source_entity_type = ? AND source_id = ?",
		"manager", "device", sourceID).First(&identity).Error; err != nil {
		t.Fatalf("load external identity %q: %v", sourceID, err)
	}
	return identity
}

func projLoadItem(t *testing.T, db *gorm.DB, batchID, itemKey string) projectionmodel.Item {
	t.Helper()
	var item projectionmodel.Item
	if err := db.Where("batch_id = ? AND item_key = ?", batchID, itemKey).First(&item).Error; err != nil {
		t.Fatalf("load projection item %q/%q: %v", batchID, itemKey, err)
	}
	return item
}

type projRowCounts struct {
	Batches    int64
	Items      int64
	Identities int64
	CIs        int64
	Records    int64
}

func projCounts(t *testing.T, db *gorm.DB) projRowCounts {
	t.Helper()
	return projRowCounts{
		Batches:    projCountRows(t, db, &projectionmodel.Batch{}),
		Items:      projCountRows(t, db, &projectionmodel.Item{}),
		Identities: projCountRows(t, db, &projectionmodel.ExternalIdentity{}),
		CIs:        projCountRows(t, db, &cimodel.CI{}),
		Records:    projCountRows(t, db, &cimodel.OperationRecord{}),
	}
}

func TestProjectionApplyCreatesCIIdentityAndLedger(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	f.createBatch(t, "batch-create", "rev-1")
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	write := f.item("batch-create", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", observed)
	// Even if a direct caller supplies a different unique value, the store
	// must write the canonical key.
	write.Values[projAttrExternalID] = "caller-supplied-unique-value"

	res, err := f.repo.ApplyProjectedItem(ctx, write)
	if err != nil {
		t.Fatalf("ApplyProjectedItem() error = %v", err)
	}
	if res.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("status = %q, want %q", res.Status, cibiz.ProjectionStatusApplied)
	}
	if res.Reason != "" {
		t.Fatalf("reason = %q, want empty", res.Reason)
	}
	if res.CIID == nil || *res.CIID == 0 {
		t.Fatalf("CIID = %v, want the created CI id", res.CIID)
	}
	if len(res.Changes) == 0 {
		t.Fatal("changes = empty, want the created attribute changes")
	}

	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &projectionmodel.ExternalIdentity{}); n != 1 {
		t.Fatalf("external identity rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 1 {
		t.Fatalf("projection item rows = %d, want 1", n)
	}

	if got := projTextValue(t, f.db, *res.CIID, projAttrExternalID); got != "manager:device:fp_1" {
		t.Fatalf("unique attribute value = %q, want canonical key", got)
	}
	if got := projTextValue(t, f.db, *res.CIID, projAttrHostname); got != "web-01" {
		t.Fatalf("hostname = %q, want web-01", got)
	}

	identity := projLoadIdentity(t, f.db, "fp_1")
	if identity.CIID != *res.CIID || identity.CanonicalKey != "manager:device:fp_1" ||
		identity.IdentityState != projectionmodel.IdentityStateActive {
		t.Fatalf("identity = %+v, want active mapping to CI %d", identity, *res.CIID)
	}
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(observed) {
		t.Fatalf("identity ObservedAt = %v, want %v", identity.ObservedAt, observed)
	}
	if identity.LastSeenAt == nil || !identity.LastSeenAt.Equal(observed) {
		t.Fatalf("identity LastSeenAt = %v, want %v", identity.LastSeenAt, observed)
	}
	if identity.StaleAt != nil {
		t.Fatalf("identity StaleAt = %v, want nil", identity.StaleAt)
	}

	item := projLoadItem(t, f.db, "batch-create", "device:fp_1")
	if item.SourceEntityType != "device" || item.SourceID != "fp_1" {
		t.Fatalf("item source = %q/%q, want device/fp_1", item.SourceEntityType, item.SourceID)
	}
	if item.Status != "applied" || item.Reason != "" {
		t.Fatalf("item status/reason = %q/%q, want applied/empty", item.Status, item.Reason)
	}
	if item.CIID == nil || *item.CIID != *res.CIID {
		t.Fatalf("item CIID = %v, want %d", item.CIID, *res.CIID)
	}
	if item.ObservedAt == nil || !item.ObservedAt.Equal(observed) {
		t.Fatalf("item ObservedAt = %v, want %v", item.ObservedAt, observed)
	}

	loaded, err := f.repo.LoadProjectionItems(ctx, "batch-create")
	if err != nil {
		t.Fatalf("LoadProjectionItems() error = %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("loaded items = %d, want 1", len(loaded))
	}
	got := loaded[0]
	if got.ItemKey != res.ItemKey || got.EntityType != res.EntityType ||
		got.SourceID != res.SourceID || got.Status != res.Status ||
		got.Reason != res.Reason || got.CIID == nil || *got.CIID != *res.CIID {
		t.Fatalf("loaded item = %+v, want %+v", got, *res)
	}
	if !reflect.DeepEqual(got.Changes, res.Changes) {
		t.Fatalf("loaded changes = %+v, want %+v", got.Changes, res.Changes)
	}

	var rec cimodel.OperationRecord
	if err := f.db.Where("origin = ?", "projection").First(&rec).Error; err != nil {
		t.Fatalf("load projection operation record: %v", err)
	}
	if rec.Origin == nil || *rec.Origin != "projection" {
		t.Fatalf("operation origin = %v, want projection", rec.Origin)
	}
	if rec.Reason == nil || *rec.Reason != "batch batch-create source manager" {
		t.Fatalf("operation reason = %v, want %q", rec.Reason, "batch batch-create source manager")
	}
}

func TestProjectionApplyIsIdempotentPerBatchItem(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	f.createBatch(t, "batch-idem", "rev-1")
	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	first, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-idem", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t1))
	if err != nil {
		t.Fatalf("first ApplyProjectedItem() error = %v", err)
	}
	if first.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("first status = %q, want applied", first.Status)
	}
	var ciBefore cimodel.CI
	if err := f.db.First(&ciBefore, *first.CIID).Error; err != nil {
		t.Fatal(err)
	}

	// Replay with different values and a later observation time: the stored
	// outcome wins before any evaluation or write.
	t2 := t1.Add(time.Hour)
	second, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-idem", "device:fp_1", "fp_1", "manager:device:fp_1", "replayed-name", t2))
	if err != nil {
		t.Fatalf("replay ApplyProjectedItem() error = %v", err)
	}
	if second.Status != first.Status || second.Reason != first.Reason ||
		second.CIID == nil || *second.CIID != *first.CIID {
		t.Fatalf("replayed result = %+v, want stored result %+v", *second, *first)
	}
	if !reflect.DeepEqual(second.Changes, first.Changes) {
		t.Fatalf("replayed changes = %+v, want %+v", second.Changes, first.Changes)
	}

	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 1 {
		t.Fatalf("projection item rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &projectionmodel.ExternalIdentity{}); n != 1 {
		t.Fatalf("external identity rows = %d, want 1", n)
	}
	if got := projTextValue(t, f.db, *first.CIID, projAttrHostname); got != "web-01" {
		t.Fatalf("hostname after replay = %q, want the original web-01 (replay must not write)", got)
	}
	var ciAfter cimodel.CI
	if err := f.db.First(&ciAfter, *first.CIID).Error; err != nil {
		t.Fatal(err)
	}
	if !ciAfter.UpdatedAt.Equal(ciBefore.UpdatedAt) {
		t.Fatalf("CI updated_at changed on idempotent replay: before=%v after=%v",
			ciBefore.UpdatedAt, ciAfter.UpdatedAt)
	}
}

func TestProjectionApplyUpdatesExistingIdentity(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	f.createBatch(t, "batch-1", "rev-1")
	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	first, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-1", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t1))
	if err != nil {
		t.Fatalf("initial ApplyProjectedItem() error = %v", err)
	}

	// A stale marker from an earlier disappearance must be cleared when the
	// source reports the entity again.
	staleAt := t1.Add(time.Minute)
	if err := f.db.Model(&projectionmodel.ExternalIdentity{}).
		Where("source_id = ?", "fp_1").
		Updates(map[string]any{"stale_at": staleAt}).Error; err != nil {
		t.Fatalf("mark identity stale: %v", err)
	}

	f.createBatch(t, "batch-2", "rev-2")
	t2 := t1.Add(10 * time.Minute)
	updated, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-2", "device:fp_1", "fp_1", "manager:device:fp_1", "web-02", t2))
	if err != nil {
		t.Fatalf("update ApplyProjectedItem() error = %v", err)
	}
	if updated.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("update status = %q, want applied", updated.Status)
	}
	if updated.CIID == nil || *updated.CIID != *first.CIID {
		t.Fatalf("update CIID = %v, want %d", updated.CIID, *first.CIID)
	}
	if len(updated.Changes) == 0 {
		t.Fatal("update changes = empty, want the hostname change")
	}
	if got := projTextValue(t, f.db, *first.CIID, projAttrHostname); got != "web-02" {
		t.Fatalf("hostname = %q, want web-02", got)
	}
	if got := projTextValue(t, f.db, *first.CIID, projAttrExternalID); got != "manager:device:fp_1" {
		t.Fatalf("unique attribute value = %q, want canonical key", got)
	}

	identity := projLoadIdentity(t, f.db, "fp_1")
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(t2) {
		t.Fatalf("identity ObservedAt = %v, want %v", identity.ObservedAt, t2)
	}
	if identity.LastSeenAt == nil || !identity.LastSeenAt.Equal(t2) {
		t.Fatalf("identity LastSeenAt = %v, want %v", identity.LastSeenAt, t2)
	}
	if identity.StaleAt != nil {
		t.Fatalf("identity StaleAt = %v, want nil after reappearance", identity.StaleAt)
	}
	if identity.CanonicalKey != "manager:device:fp_1" ||
		identity.IdentityState != projectionmodel.IdentityStateActive {
		t.Fatalf("identity canonical/state = %q/%q, want canonical active",
			identity.CanonicalKey, identity.IdentityState)
	}

	// Replaying the same values in a new batch is unchanged, keeps the mapped
	// CI, and still advances the identity's observation timestamps.
	f.createBatch(t, "batch-3", "rev-3")
	t3 := t2.Add(10 * time.Minute)
	replay, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-3", "device:fp_1", "fp_1", "manager:device:fp_1", "web-02", t3))
	if err != nil {
		t.Fatalf("unchanged ApplyProjectedItem() error = %v", err)
	}
	if replay.Status != string(cibiz.ProjectionStatusUnchanged) {
		t.Fatalf("replay status = %q, want unchanged", replay.Status)
	}
	if replay.Reason != "" {
		t.Fatalf("replay reason = %q, want empty", replay.Reason)
	}
	if replay.CIID == nil || *replay.CIID != *first.CIID {
		t.Fatalf("replay CIID = %v, want %d", replay.CIID, *first.CIID)
	}
	if len(replay.Changes) != 0 {
		t.Fatalf("replay changes = %+v, want empty", replay.Changes)
	}
	if got := projTextValue(t, f.db, *first.CIID, projAttrHostname); got != "web-02" {
		t.Fatalf("hostname after unchanged replay = %q, want web-02", got)
	}
	identity = projLoadIdentity(t, f.db, "fp_1")
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(t3) {
		t.Fatalf("identity ObservedAt after unchanged replay = %v, want %v", identity.ObservedAt, t3)
	}
	if identity.LastSeenAt == nil || !identity.LastSeenAt.Equal(t3) {
		t.Fatalf("identity LastSeenAt after unchanged replay = %v, want %v", identity.LastSeenAt, t3)
	}

	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 3 {
		t.Fatalf("projection item rows = %d, want 3", n)
	}
	if n := projCountRows(t, f.db, &projectionmodel.ExternalIdentity{}); n != 1 {
		t.Fatalf("external identity rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1", n)
	}
}

func TestProjectionRejectsStaleObservation(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	f.createBatch(t, "batch-current", "rev-2")
	observed := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	first, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-current", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", observed))
	if err != nil {
		t.Fatalf("initial ApplyProjectedItem() error = %v", err)
	}

	f.createBatch(t, "batch-stale", "rev-1")
	staleObserved := observed.Add(-time.Hour)
	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-stale", "device:fp_1", "fp_1", "manager:device:fp_1", "stale-host", staleObserved))
	if err != nil {
		t.Fatalf("stale ApplyProjectedItem() error = %v", err)
	}
	if res.Status != string(cibiz.ProjectionStatusRejected) {
		t.Fatalf("stale status = %q, want rejected", res.Status)
	}
	if res.Reason != cibiz.ProjectionReasonStaleObservation {
		t.Fatalf("stale reason = %q, want %q", res.Reason, cibiz.ProjectionReasonStaleObservation)
	}
	if res.CIID != nil {
		t.Fatalf("stale CIID = %v, want nil", res.CIID)
	}
	if len(res.Changes) != 0 {
		t.Fatalf("stale changes = %+v, want empty", res.Changes)
	}

	if got := projTextValue(t, f.db, *first.CIID, projAttrHostname); got != "web-01" {
		t.Fatalf("hostname = %q, want the earlier value web-01", got)
	}
	identity := projLoadIdentity(t, f.db, "fp_1")
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(observed) {
		t.Fatalf("identity ObservedAt = %v, want unchanged %v", identity.ObservedAt, observed)
	}
	if identity.LastSeenAt == nil || !identity.LastSeenAt.Equal(observed) {
		t.Fatalf("identity LastSeenAt = %v, want unchanged %v", identity.LastSeenAt, observed)
	}
	if identity.CanonicalKey != "manager:device:fp_1" ||
		identity.IdentityState != projectionmodel.IdentityStateActive {
		t.Fatalf("identity canonical/state = %q/%q, want unchanged canonical active",
			identity.CanonicalKey, identity.IdentityState)
	}

	item := projLoadItem(t, f.db, "batch-stale", "device:fp_1")
	if item.Status != "rejected" || item.Reason != "stale_observation" {
		t.Fatalf("item status/reason = %q/%q, want rejected/stale_observation", item.Status, item.Reason)
	}
	if item.CIID != nil {
		t.Fatalf("item CIID = %v, want nil for rejected item", item.CIID)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1", n)
	}
}

func TestProjectionConflictsWhenCanonicalKeyExistsWithoutIdentity(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	canonicalKey := "manager:device:fp_1"

	manual, err := NewRepo(f.db).WriteCI(ctx, cibiz.WriteSpec{
		TypeRef:      f.ct.Name,
		TypeID:       f.ct.ID,
		UniqueAttrID: projAttrExternalID,
		UniqueValue:  canonicalKey,
		Policy:       cibiz.ExistReject,
		Specs:        f.specs,
		Values: map[model.ID]any{
			projAttrExternalID: canonicalKey,
			projAttrHostname:   "manual-host",
		},
		Audit: cibiz.AuditInfo{Origin: "test", Reason: "seed conflicting CI"},
	})
	if err != nil {
		t.Fatalf("seed conflicting CI: %v", err)
	}

	f.createBatch(t, "batch-conflict", "rev-1")
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// A dry-run preview reports the same conflict without recording an item.
	dryRun := f.item("batch-conflict", "device:fp_1", "fp_1", canonicalKey, "projection-host", observed)
	dryRun.DryRun = true
	preview, err := f.repo.ApplyProjectedItem(ctx, dryRun)
	if err != nil {
		t.Fatalf("dry-run ApplyProjectedItem() error = %v", err)
	}
	if preview.Status != string(cibiz.ProjectionStatusConflict) ||
		preview.Reason != cibiz.ProjectionReasonCanonicalKeyExists {
		t.Fatalf("dry-run status/reason = %q/%q, want conflict/canonical_key_exists",
			preview.Status, preview.Reason)
	}
	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 0 {
		t.Fatalf("dry-run conflict wrote %d ledger items, want 0", n)
	}

	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-conflict", "device:fp_1", "fp_1", canonicalKey, "projection-host", observed))
	if err != nil {
		t.Fatalf("ApplyProjectedItem() error = %v", err)
	}
	if res.Status != string(cibiz.ProjectionStatusConflict) {
		t.Fatalf("status = %q, want conflict", res.Status)
	}
	if res.Reason != cibiz.ProjectionReasonCanonicalKeyExists {
		t.Fatalf("reason = %q, want %q", res.Reason, cibiz.ProjectionReasonCanonicalKeyExists)
	}
	if res.CIID != nil {
		t.Fatalf("conflict CIID = %v, want nil", res.CIID)
	}

	if n := projCountRows(t, f.db, &projectionmodel.ExternalIdentity{}); n != 0 {
		t.Fatalf("external identity rows = %d, want 0 on conflict", n)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1", n)
	}
	if got := projTextValue(t, f.db, manual.CIID, projAttrHostname); got != "manual-host" {
		t.Fatalf("manual hostname = %q, want it untouched", got)
	}
	if got := projTextValue(t, f.db, manual.CIID, projAttrExternalID); got != canonicalKey {
		t.Fatalf("manual unique value = %q, want %q", got, canonicalKey)
	}

	item := projLoadItem(t, f.db, "batch-conflict", "device:fp_1")
	if item.Status != "conflict" || item.Reason != "canonical_key_exists" {
		t.Fatalf("item status/reason = %q/%q, want conflict/canonical_key_exists", item.Status, item.Reason)
	}
	if item.CIID != nil {
		t.Fatalf("item CIID = %v, want nil for conflict", item.CIID)
	}
}

func TestProjectionSuppressesMissingMappedCIAndAllowsManualRecreate(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	identity := projectionmodel.ExternalIdentity{
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         "fp_missing",
		CIID:             999999,
		CanonicalKey:     "manager:device:fp_missing",
		IdentityState:    projectionmodel.IdentityStateActive,
		ObservedAt:       &observed,
	}
	if err := f.db.Create(&identity).Error; err != nil {
		t.Fatalf("seed dangling identity: %v", err)
	}

	f.createBatch(t, "batch-missing-ci", "rev-1")
	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-missing-ci", "device:fp_missing", "fp_missing", identity.CanonicalKey, "web-01", observed))
	if err != nil {
		t.Fatalf("ApplyProjectedItem() error = %v", err)
	}
	if res.Status != string(cibiz.ProjectionStatusRejected) || res.Reason != cibiz.ProjectionReasonIdentitySuppressed {
		t.Fatalf("status/reason = %q/%q, want rejected/identity_suppressed", res.Status, res.Reason)
	}
	if res.CIID != nil {
		t.Fatalf("CIID = %v, want nil", res.CIID)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 0 {
		t.Fatalf("c_cis rows = %d, want 0", n)
	}
	if n := projCountRows(t, f.db, &projectionmodel.ExternalIdentity{}); n != 1 {
		t.Fatalf("external identity rows = %d, want 1", n)
	}
	item := projLoadItem(t, f.db, "batch-missing-ci", "device:fp_missing")
	if item.Status != "rejected" || item.Reason != "identity_suppressed" {
		t.Fatalf("item status/reason = %q/%q, want rejected/identity_suppressed", item.Status, item.Reason)
	}
	var suppressed projectionmodel.ExternalIdentity
	if err := f.db.First(&suppressed, identity.ID).Error; err != nil {
		t.Fatalf("reload identity: %v", err)
	}
	if suppressed.IdentityState != projectionmodel.IdentityStateSuppressed {
		t.Fatalf("identity_state = %q, want suppressed", suppressed.IdentityState)
	}

	// Explicit manual sync (allow_recreate) rebinds the identity and creates a
	// replacement CI with the same canonical key.
	f.createBatch(t, "batch-recreate", "rev-2")
	recreate := f.item("batch-recreate", "device:fp_missing", "fp_missing", identity.CanonicalKey, "web-01", observed.Add(time.Minute))
	recreate.AllowRecreate = true
	created, err := f.repo.ApplyProjectedItem(ctx, recreate)
	if err != nil {
		t.Fatalf("recreate ApplyProjectedItem() error = %v", err)
	}
	if created.Status != string(cibiz.ProjectionStatusApplied) || created.CIID == nil {
		t.Fatalf("recreate result = %+v", created)
	}
	if created.CIID != nil && *created.CIID == identity.CIID {
		t.Fatalf("recreate reused missing CI id %d", *created.CIID)
	}
	var rebound projectionmodel.ExternalIdentity
	if err := f.db.First(&rebound, identity.ID).Error; err != nil {
		t.Fatalf("reload rebound identity: %v", err)
	}
	if rebound.IdentityState != projectionmodel.IdentityStateActive || rebound.CIID != *created.CIID {
		t.Fatalf("rebound identity = %+v", rebound)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 1 {
		t.Fatalf("c_cis rows = %d, want 1 after recreate", n)
	}
}

func TestDeleteCISuppressesProjectionIdentity(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	canonicalKey := "manager:device:fp_deleted"
	f.createBatch(t, "batch-delete", "rev-1")
	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-delete", "device:fp_deleted", "fp_deleted", canonicalKey, "web-01", observed))
	if err != nil {
		t.Fatalf("create projected CI: %v", err)
	}
	if res.CIID == nil || res.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("create result = %+v", res)
	}
	ciID := *res.CIID
	if err := NewRepo(f.db).DeleteCI(ctx, ciID); err != nil {
		t.Fatalf("DeleteCI: %v", err)
	}
	var identity projectionmodel.ExternalIdentity
	if err := f.db.Where("source_system = ? AND source_entity_type = ? AND source_id = ?", "manager", "device", "fp_deleted").First(&identity).Error; err != nil {
		t.Fatalf("load identity: %v", err)
	}
	if identity.IdentityState != projectionmodel.IdentityStateSuppressed {
		t.Fatalf("identity_state = %q, want suppressed", identity.IdentityState)
	}

	// Automatic sync must not recreate the manually deleted CI.
	f.createBatch(t, "batch-auto-after-delete", "rev-2")
	autoRes, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-auto-after-delete", "device:fp_deleted", "fp_deleted", canonicalKey, "web-01", observed.Add(time.Minute)))
	if err != nil {
		t.Fatalf("auto after delete: %v", err)
	}
	if autoRes.Status != string(cibiz.ProjectionStatusRejected) || autoRes.Reason != cibiz.ProjectionReasonIdentitySuppressed {
		t.Fatalf("auto after delete = %+v", autoRes)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 0 {
		t.Fatalf("c_cis rows = %d, want 0", n)
	}

	// Explicit manual sync recreates it and reactivates the identity.
	f.createBatch(t, "batch-manual-after-delete", "rev-3")
	manual := f.item("batch-manual-after-delete", "device:fp_deleted", "fp_deleted", canonicalKey, "web-01", observed.Add(2*time.Minute))
	manual.AllowRecreate = true
	manualRes, err := f.repo.ApplyProjectedItem(ctx, manual)
	if err != nil {
		t.Fatalf("manual after delete: %v", err)
	}
	if manualRes.Status != string(cibiz.ProjectionStatusApplied) || manualRes.CIID == nil {
		t.Fatalf("manual after delete = %+v", manualRes)
	}
	if err := f.db.Where("source_system = ? AND source_entity_type = ? AND source_id = ?", "manager", "device", "fp_deleted").First(&identity).Error; err != nil {
		t.Fatalf("reload identity: %v", err)
	}
	if identity.IdentityState != projectionmodel.IdentityStateActive || identity.CIID != *manualRes.CIID {
		t.Fatalf("identity after manual sync = %+v", identity)
	}
}

func TestProjectionConflictsOnModelMismatch(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	other := citypemodel.CIType{Name: "other_host", Alias: "其他主机", UniqueID: projAttrExternalID, Enabled: true}
	if err := f.db.Create(&other).Error; err != nil {
		t.Fatalf("create other CI type: %v", err)
	}
	canonicalKey := "manager:device:fp_wrong_model"
	otherCI, err := NewRepo(f.db).WriteCI(ctx, cibiz.WriteSpec{
		TypeRef:      other.Name,
		TypeID:       other.ID,
		UniqueAttrID: projAttrExternalID,
		UniqueValue:  canonicalKey,
		Policy:       cibiz.ExistReject,
		Specs:        f.specs,
		Values: map[model.ID]any{
			projAttrExternalID: canonicalKey,
			projAttrHostname:   "other-host",
		},
		Audit: cibiz.AuditInfo{Origin: "test", Reason: "seed other-model CI"},
	})
	if err != nil {
		t.Fatalf("seed other-model CI: %v", err)
	}
	identity := projectionmodel.ExternalIdentity{
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         "fp_wrong_model",
		CIID:             otherCI.CIID,
		CanonicalKey:     canonicalKey,
		IdentityState:    projectionmodel.IdentityStateActive,
		ObservedAt:       &observed,
	}
	if err := f.db.Create(&identity).Error; err != nil {
		t.Fatalf("seed mismatched identity: %v", err)
	}

	f.createBatch(t, "batch-mismatch", "rev-1")
	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-mismatch", "device:fp_wrong_model", "fp_wrong_model", canonicalKey, "projection-host", observed))
	if err != nil {
		t.Fatalf("ApplyProjectedItem() error = %v", err)
	}
	if res.Status != string(cibiz.ProjectionStatusConflict) {
		t.Fatalf("status = %q, want conflict", res.Status)
	}
	if res.Reason != cibiz.ProjectionReasonModelMismatch {
		t.Fatalf("reason = %q, want %q", res.Reason, cibiz.ProjectionReasonModelMismatch)
	}
	if got := projTextValue(t, f.db, otherCI.CIID, projAttrHostname); got != "other-host" {
		t.Fatalf("other-model hostname = %q, want it untouched", got)
	}
	item := projLoadItem(t, f.db, "batch-mismatch", "device:fp_wrong_model")
	if item.Status != "conflict" || item.Reason != "model_mismatch" {
		t.Fatalf("item status/reason = %q/%q, want conflict/model_mismatch", item.Status, item.Reason)
	}
}

func TestProjectionDryRunWritesNothing(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// On a fresh database a dry-run create previews applied and writes no rows
	// at all, including no batch header.
	create := f.item("batch-dry-create", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t1)
	create.DryRun = true
	preview, err := f.repo.ApplyProjectedItem(ctx, create)
	if err != nil {
		t.Fatalf("dry-run create ApplyProjectedItem() error = %v", err)
	}
	if preview.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("dry-run create status = %q, want applied", preview.Status)
	}
	if preview.Reason != "" || preview.CIID != nil {
		t.Fatalf("dry-run create result = %+v, want applied preview without CI", *preview)
	}
	if len(preview.Changes) == 0 {
		t.Fatal("dry-run create changes = empty, want the planned value changes")
	}
	if got := projCounts(t, f.db); (got != projRowCounts{}) {
		t.Fatalf("dry-run create wrote rows: %+v", got)
	}

	// Apply a real batch so the update previews have an identity and CI.
	f.createBatch(t, "batch-real", "rev-1")
	applied, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-real", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t1))
	if err != nil {
		t.Fatalf("real ApplyProjectedItem() error = %v", err)
	}
	before := projCounts(t, f.db)

	// Dry-run with a changed value previews applied.
	t2 := t1.Add(time.Hour)
	dryApplied := f.item("batch-dry-update", "device:fp_1", "fp_1", "manager:device:fp_1", "web-02", t2)
	dryApplied.DryRun = true
	appliedPreview, err := f.repo.ApplyProjectedItem(ctx, dryApplied)
	if err != nil {
		t.Fatalf("dry-run update ApplyProjectedItem() error = %v", err)
	}
	if appliedPreview.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("dry-run update status = %q, want applied", appliedPreview.Status)
	}
	if appliedPreview.CIID == nil || *appliedPreview.CIID != *applied.CIID {
		t.Fatalf("dry-run update CIID = %v, want %d", appliedPreview.CIID, *applied.CIID)
	}

	// Dry-run with the same value previews unchanged.
	dryUnchanged := f.item("batch-dry-same", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t2)
	dryUnchanged.DryRun = true
	unchangedPreview, err := f.repo.ApplyProjectedItem(ctx, dryUnchanged)
	if err != nil {
		t.Fatalf("dry-run replay ApplyProjectedItem() error = %v", err)
	}
	if unchangedPreview.Status != string(cibiz.ProjectionStatusUnchanged) {
		t.Fatalf("dry-run replay status = %q, want unchanged", unchangedPreview.Status)
	}
	if unchangedPreview.CIID == nil || *unchangedPreview.CIID != *applied.CIID {
		t.Fatalf("dry-run replay CIID = %v, want %d", unchangedPreview.CIID, *applied.CIID)
	}
	if len(unchangedPreview.Changes) != 0 {
		t.Fatalf("dry-run replay changes = %+v, want empty", unchangedPreview.Changes)
	}

	// Dry-run with an older observation previews rejected.
	dryStale := f.item("batch-dry-stale", "device:fp_1", "fp_1", "manager:device:fp_1", "web-03", t1.Add(-time.Hour))
	dryStale.DryRun = true
	stalePreview, err := f.repo.ApplyProjectedItem(ctx, dryStale)
	if err != nil {
		t.Fatalf("dry-run stale ApplyProjectedItem() error = %v", err)
	}
	if stalePreview.Status != string(cibiz.ProjectionStatusRejected) ||
		stalePreview.Reason != cibiz.ProjectionReasonStaleObservation {
		t.Fatalf("dry-run stale status/reason = %q/%q, want rejected/stale_observation",
			stalePreview.Status, stalePreview.Reason)
	}
	if stalePreview.CIID != nil {
		t.Fatalf("dry-run stale CIID = %v, want nil", stalePreview.CIID)
	}

	if after := projCounts(t, f.db); after != before {
		t.Fatalf("dry-run changed row counts: before=%+v after=%+v", before, after)
	}
	if got := projTextValue(t, f.db, *applied.CIID, projAttrHostname); got != "web-01" {
		t.Fatalf("hostname after dry-run = %q, want web-01", got)
	}
	identity := projLoadIdentity(t, f.db, "fp_1")
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(t1) {
		t.Fatalf("identity ObservedAt after dry-run = %v, want unchanged %v", identity.ObservedAt, t1)
	}
	for _, batchID := range []string{"batch-dry-create", "batch-dry-update", "batch-dry-same", "batch-dry-stale"} {
		state, err := f.repo.LoadProjectionBatch(ctx, batchID)
		if err != nil {
			t.Fatalf("LoadProjectionBatch(%q) error = %v", batchID, err)
		}
		if state != nil {
			t.Fatalf("dry-run created batch %q: %+v", batchID, *state)
		}
		items, err := f.repo.LoadProjectionItems(ctx, batchID)
		if err != nil {
			t.Fatalf("LoadProjectionItems(%q) error = %v", batchID, err)
		}
		if len(items) != 0 {
			t.Fatalf("dry-run wrote %d ledger items for batch %q", len(items), batchID)
		}
	}
}

func TestProjectionBatchMethodsAreIdempotent(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()

	missing, err := f.repo.LoadProjectionBatch(ctx, "batch-1")
	if err != nil {
		t.Fatalf("LoadProjectionBatch(missing) error = %v", err)
	}
	if missing != nil {
		t.Fatalf("LoadProjectionBatch(missing) = %+v, want nil", *missing)
	}
	items, err := f.repo.LoadProjectionItems(ctx, "batch-1")
	if err != nil {
		t.Fatalf("LoadProjectionItems(missing) error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("LoadProjectionItems(missing) = %d items, want 0", len(items))
	}

	first := cibiz.ProjectionBatchState{
		BatchID:        "batch-1",
		SourceSystem:   "manager",
		SourceRevision: "rev-1",
		Actor:          "tok_1",
		RequestedCount: 2,
		ItemRefs: []cibiz.ProjectionBatchItemRef{
			{ItemKey: "device:fp_1", EntityType: "device", SourceID: "fp_1"},
			{ItemKey: "device:fp_2", EntityType: "device", SourceID: "fp_2"},
		},
	}
	if err := f.repo.CreateProjectionBatch(ctx, first); err != nil {
		t.Fatalf("CreateProjectionBatch() error = %v", err)
	}
	// A repeated batch_id must not fail and must not rewrite the first header.
	second := cibiz.ProjectionBatchState{
		BatchID:        "batch-1",
		SourceSystem:   "manager",
		SourceRevision: "rev-2",
		Actor:          "tok_2",
		RequestedCount: 9,
	}
	if err := f.repo.CreateProjectionBatch(ctx, second); err != nil {
		t.Fatalf("duplicate CreateProjectionBatch() error = %v", err)
	}
	if n := projCountRows(t, f.db, &projectionmodel.Batch{}); n != 1 {
		t.Fatalf("projection batch rows = %d, want 1", n)
	}

	loaded, err := f.repo.LoadProjectionBatch(ctx, "batch-1")
	if err != nil {
		t.Fatalf("LoadProjectionBatch() error = %v", err)
	}
	if loaded == nil || !reflect.DeepEqual(*loaded, first) {
		t.Fatalf("LoadProjectionBatch() = %+v, want %+v", loaded, first)
	}
}

func TestProjectionApplyRequiresBatchHeader(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	res, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-missing-header", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", observed))
	if err == nil {
		t.Fatal("ApplyProjectedItem() without a batch header = nil error, want error")
	}
	if !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("ApplyProjectedItem() without a batch header error = %v, want ErrNotFound", err)
	}
	if res != nil {
		t.Fatalf("ApplyProjectedItem() result = %+v, want nil on error", *res)
	}
	if got := projCounts(t, f.db); (got != projRowCounts{}) {
		t.Fatalf("failed apply wrote rows: %+v", got)
	}
}

func TestProjectionStatusConstantsMatchLedgerModel(t *testing.T) {
	pairs := map[cibiz.ProjectionItemStatus]string{
		cibiz.ProjectionStatusApplied:   projectionmodel.ItemStatusApplied,
		cibiz.ProjectionStatusUnchanged: projectionmodel.ItemStatusUnchanged,
		cibiz.ProjectionStatusConflict:  projectionmodel.ItemStatusConflict,
		cibiz.ProjectionStatusRejected:  projectionmodel.ItemStatusRejected,
	}
	for status, want := range pairs {
		if string(status) != want {
			t.Errorf("status constant %q = %q, want %q", status, string(status), want)
		}
	}
}

func TestProjectionDryRunIgnoresRecordedLedgerOutcome(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	f.createBatch(t, "batch-ledger-dry", "rev-1")
	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)

	applied, err := f.repo.ApplyProjectedItem(ctx,
		f.item("batch-ledger-dry", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t1))
	if err != nil {
		t.Fatalf("initial ApplyProjectedItem() error = %v", err)
	}
	if applied.CIID == nil {
		t.Fatal("initial applied item has no CIID")
	}
	before := projCounts(t, f.db)
	identityBefore := projLoadIdentity(t, f.db, "fp_1")

	// A dry-run reusing the recorded batch_id/item_key must preview current
	// state rather than replaying the stored ledger outcome.
	dryChanged := f.item("batch-ledger-dry", "device:fp_1", "fp_1", "manager:device:fp_1", "web-02", t2)
	dryChanged.DryRun = true
	preview, err := f.repo.ApplyProjectedItem(ctx, dryChanged)
	if err != nil {
		t.Fatalf("dry-run update ApplyProjectedItem() error = %v", err)
	}
	if preview.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("dry-run status = %q, want applied", preview.Status)
	}
	if preview.CIID == nil || *preview.CIID != *applied.CIID {
		t.Fatalf("dry-run CIID = %v, want %d", preview.CIID, *applied.CIID)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].Old != "web-01" || preview.Changes[0].New != "web-02" {
		t.Fatalf("dry-run changes = %+v, want hostname web-01 -> web-02", preview.Changes)
	}

	dryUnchanged := f.item("batch-ledger-dry", "device:fp_1", "fp_1", "manager:device:fp_1", "web-01", t2)
	dryUnchanged.DryRun = true
	preview, err = f.repo.ApplyProjectedItem(ctx, dryUnchanged)
	if err != nil {
		t.Fatalf("dry-run unchanged ApplyProjectedItem() error = %v", err)
	}
	if preview.Status != string(cibiz.ProjectionStatusUnchanged) || len(preview.Changes) != 0 {
		t.Fatalf("dry-run unchanged result = %+v", preview)
	}

	if after := projCounts(t, f.db); after != before {
		t.Fatalf("dry-run on recorded ledger changed rows: before=%+v after=%+v", before, after)
	}
	if got := projTextValue(t, f.db, *applied.CIID, projAttrHostname); got != "web-01" {
		t.Fatalf("hostname after dry-run = %q, want web-01", got)
	}
	identityAfter := projLoadIdentity(t, f.db, "fp_1")
	if identityAfter.ObservedAt == nil || !identityAfter.ObservedAt.Equal(*identityBefore.ObservedAt) {
		t.Fatalf("identity observed_at changed by dry-run: before=%v after=%v", identityBefore.ObservedAt, identityAfter.ObservedAt)
	}
}

func TestProjectionCreateDryRunMatchesValidation(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	t.Run("missing required attribute", func(t *testing.T) {
		f.createBatch(t, "batch-dry-required", "rev-1")
		specs := make(map[model.ID]cibiz.AttributeSpec, len(f.specs))
		for id, spec := range f.specs {
			specs[id] = spec
		}
		hostname := specs[projAttrHostname]
		hostname.IsRequired = true
		specs[projAttrHostname] = hostname

		write := f.item("batch-dry-required", "device:fp_req", "fp_req", "manager:device:fp_req", "web-01", observed)
		write.Specs = specs
		write.Values = map[model.ID]any{}
		write.DryRun = true
		before := projCounts(t, f.db)

		preview, err := f.repo.ApplyProjectedItem(ctx, write)
		if err != nil {
			t.Fatalf("dry-run ApplyProjectedItem() error = %v", err)
		}
		if preview.Status != string(cibiz.ProjectionStatusRejected) ||
			preview.Reason != cibiz.ProjectionReasonRequiredAttributeMissing {
			t.Fatalf("dry-run result = %+v, want rejected/required_attribute_missing", preview)
		}
		if preview.CIID != nil || len(preview.Changes) != 0 {
			t.Fatalf("dry-run rejection = %+v, want no CI or changes", preview)
		}
		if after := projCounts(t, f.db); after != before {
			t.Fatalf("dry-run required rejection wrote rows: before=%+v after=%+v", before, after)
		}

		write.DryRun = false
		real, err := f.repo.ApplyProjectedItem(ctx, write)
		if err != nil {
			t.Fatalf("real ApplyProjectedItem() error = %v", err)
		}
		if real.Status != string(cibiz.ProjectionStatusRejected) ||
			real.Reason != cibiz.ProjectionReasonRequiredAttributeMissing {
			t.Fatalf("real result = %+v, want the same rejection as dry-run", real)
		}
		if n := projCountRows(t, f.db, &cimodel.CI{}); n != 0 {
			t.Fatalf("c_cis rows = %d, want 0", n)
		}
		item := projLoadItem(t, f.db, "batch-dry-required", "device:fp_req")
		if item.Status != "rejected" || item.Reason != cibiz.ProjectionReasonRequiredAttributeMissing {
			t.Fatalf("ledger item = %+v, want rejected/required_attribute_missing", item)
		}
	})

	t.Run("invalid typed value", func(t *testing.T) {
		f.createBatch(t, "batch-dry-invalid", "rev-1")
		specs := make(map[model.ID]cibiz.AttributeSpec, len(f.specs)+1)
		for id, spec := range f.specs {
			specs[id] = spec
		}
		const cpuAttr model.ID = 103
		specs[cpuAttr] = cibiz.AttributeSpec{
			ID: cpuAttr, Name: "cpu", ValueType: valuemodel.TypeInt, IsIndex: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		}

		write := f.item("batch-dry-invalid", "device:fp_bad", "fp_bad", "manager:device:fp_bad", "web-01", observed)
		write.Specs = specs
		write.Values[cpuAttr] = "abc"
		write.DryRun = true
		before := projCounts(t, f.db)

		preview, err := f.repo.ApplyProjectedItem(ctx, write)
		if err != nil {
			t.Fatalf("dry-run invalid ApplyProjectedItem() error = %v", err)
		}
		if preview.Status != string(cibiz.ProjectionStatusRejected) ||
			preview.Reason != cibiz.ProjectionReasonInvalidValue {
			t.Fatalf("dry-run result = %+v, want rejected/invalid_value", preview)
		}
		if after := projCounts(t, f.db); after != before {
			t.Fatalf("dry-run invalid rejection wrote rows: before=%+v after=%+v", before, after)
		}

		write.DryRun = false
		real, err := f.repo.ApplyProjectedItem(ctx, write)
		if err != nil {
			t.Fatalf("real invalid ApplyProjectedItem() error = %v", err)
		}
		if real.Status != string(cibiz.ProjectionStatusRejected) ||
			real.Reason != cibiz.ProjectionReasonInvalidValue {
			t.Fatalf("real result = %+v, want rejected/invalid_value", real)
		}
		if n := projCountRows(t, f.db, &cimodel.CI{}); n != 0 {
			t.Fatalf("c_cis rows = %d, want 0", n)
		}
	})
}

func TestRecordProjectedItemPersistsOutcomeAndIsIdempotent(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	observed := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	f.createBatch(t, "batch-record", "rev-1")

	outcome := cibiz.ProjectedItemOutcome{
		BatchID:          "batch-record",
		ItemKey:          "device:fp_rejected",
		SourceSystem:     "manager",
		SourceEntityType: "device",
		SourceID:         "fp_rejected",
		ObservedAt:       observed,
		Status:           cibiz.ProjectionStatusRejected,
		Reason:           cibiz.ProjectionReasonAttributeNotAllowed,
	}
	first, err := f.repo.RecordProjectedItem(ctx, outcome)
	if err != nil {
		t.Fatalf("RecordProjectedItem() error = %v", err)
	}
	if first.ItemKey != outcome.ItemKey || first.EntityType != outcome.SourceEntityType ||
		first.SourceID != outcome.SourceID || first.Status != string(cibiz.ProjectionStatusRejected) ||
		first.Reason != outcome.Reason || first.CIID != nil || len(first.Changes) != 0 {
		t.Fatalf("result = %+v", first)
	}
	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 1 {
		t.Fatalf("projection item rows = %d, want 1", n)
	}
	if n := projCountRows(t, f.db, &cimodel.CI{}); n != 0 {
		t.Fatalf("c_cis rows = %d, want 0", n)
	}

	// Replaying the same (batch_id, item_key) returns the stored outcome even
	// when the caller supplies a different reason.
	replay, err := f.repo.RecordProjectedItem(ctx, cibiz.ProjectedItemOutcome{
		BatchID:          outcome.BatchID,
		ItemKey:          outcome.ItemKey,
		SourceSystem:     outcome.SourceSystem,
		SourceEntityType: outcome.SourceEntityType,
		SourceID:         outcome.SourceID,
		ObservedAt:       observed.Add(time.Hour),
		Status:           cibiz.ProjectionStatusConflict,
		Reason:           cibiz.ProjectionReasonCanonicalKeyExists,
	})
	if err != nil {
		t.Fatalf("replay RecordProjectedItem() error = %v", err)
	}
	if !reflect.DeepEqual(replay, first) {
		t.Fatalf("replay = %+v, want stored %+v", replay, first)
	}
	if n := projCountRows(t, f.db, &projectionmodel.Item{}); n != 1 {
		t.Fatalf("projection item rows after replay = %d, want 1", n)
	}
	item := projLoadItem(t, f.db, "batch-record", "device:fp_rejected")
	if item.Status != "rejected" || item.Reason != cibiz.ProjectionReasonAttributeNotAllowed {
		t.Fatalf("ledger item = %+v, want the original rejection", item)
	}
	if item.ObservedAt == nil || !item.ObservedAt.Equal(observed) {
		t.Fatalf("ledger observed_at = %v, want %v", item.ObservedAt, observed)
	}

	// A missing batch header is refused rather than creating an orphan item.
	if _, err := f.repo.RecordProjectedItem(ctx, cibiz.ProjectedItemOutcome{
		BatchID: "batch-missing", ItemKey: "device:fp_1", SourceSystem: "manager",
		SourceEntityType: "device", SourceID: "fp_1", ObservedAt: observed,
		Status: cibiz.ProjectionStatusRejected, Reason: cibiz.ProjectionReasonInvalidValue,
	}); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("missing-header error = %v, want ErrNotFound", err)
	}
}

func TestProjectionCanonicalKeyColumnWidthAndManifestColumn(t *testing.T) {
	f := newProjectionFixture(t)
	if !f.db.Migrator().HasColumn(&projectionmodel.Batch{}, "item_refs_json") {
		t.Fatal("c_ci_projection_batches.item_refs_json column was not created")
	}
	cols, err := f.db.Migrator().ColumnTypes(&projectionmodel.Batch{})
	if err != nil {
		t.Fatalf("column types: %v", err)
	}
	foundManifest := false
	for _, col := range cols {
		if col.Name() == "item_refs_json" {
			foundManifest = true
			if got := strings.ToLower(col.DatabaseTypeName()); !strings.Contains(got, "mediumtext") {
				t.Fatalf("item_refs_json column type = %q, want mediumtext", got)
			}
		}
	}
	if !foundManifest {
		t.Fatal("item_refs_json not found in batch column types")
	}
	stmt := &gorm.Statement{DB: f.db}
	if err := stmt.Parse(&projectionmodel.ExternalIdentity{}); err != nil {
		t.Fatalf("parse external identity: %v", err)
	}
	field := stmt.Schema.LookUpField("canonical_key")
	if field == nil {
		t.Fatal("canonical_key field not found")
	}
	if field.Size != valuemodel.MaxIndexedTextLen {
		t.Fatalf("canonical_key schema width = %d, want %d", field.Size, valuemodel.MaxIndexedTextLen)
	}
}

func TestProjectionManifestSizeBoundAndMaxBatchRoundTrip(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()

	oversized := []cibiz.ProjectionBatchItemRef{{
		ItemKey:    strings.Repeat("k", cibiz.MaxProjectionManifestBytes+1),
		EntityType: "device",
		SourceID:   "fp_1",
	}}
	err := f.repo.CreateProjectionBatch(ctx, cibiz.ProjectionBatchState{
		BatchID:        "batch-oversized",
		SourceSystem:   "manager",
		RequestedCount: 1,
		ItemRefs:       oversized,
	})
	if !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("oversized manifest error = %v, want ErrInvalid", err)
	}

	refs := make([]cibiz.ProjectionBatchItemRef, cibiz.MaxProjectionBatchItems)
	for i := range refs {
		refs[i] = cibiz.ProjectionBatchItemRef{
			ItemKey:    fmt.Sprintf("%0191d", i),
			EntityType: strings.Repeat("e", 32),
			SourceID:   strings.Repeat("s", 128),
		}
	}
	if err := f.repo.CreateProjectionBatch(ctx, cibiz.ProjectionBatchState{
		BatchID:        "batch-max-manifest",
		SourceSystem:   "manager",
		RequestedCount: len(refs),
		ItemRefs:       refs,
	}); err != nil {
		t.Fatalf("max manifest CreateProjectionBatch() error = %v", err)
	}
	loaded, err := f.repo.LoadProjectionBatch(ctx, "batch-max-manifest")
	if err != nil {
		t.Fatalf("max manifest LoadProjectionBatch() error = %v", err)
	}
	if loaded == nil {
		t.Fatal("max manifest LoadProjectionBatch() returned nil")
	}
	if !reflect.DeepEqual(loaded.ItemRefs, refs) {
		t.Fatalf("max manifest round trip mismatch: got %d refs, want %d", len(loaded.ItemRefs), len(refs))
	}
}

func TestProjectionCreateRequiredSystemUUID(t *testing.T) {
	f := newProjectionFixture(t)
	key := f.specs[projAttrExternalID]
	key.Name, key.Ownership = "cluster_code", citypemodel.OwnershipSystem
	f.specs[key.ID] = key
	extra := key
	extra.Name, extra.ID = "uuid", 103
	f.specs[extra.ID] = extra
	ctx := context.Background()
	const canonical = "ad4b4cd2-cf2e-51be-a7c3-cd95f5bd1254"
	item := f.item("uuid-create", "node", "sample", canonical, "initial", time.Now().UTC())
	item.DryRun = true
	extra.Ownership = citypemodel.OwnershipCurated
	f.specs[extra.ID] = extra
	if r, err := f.repo.ApplyProjectedItem(ctx, item); err != nil || r.Reason != cibiz.ProjectionReasonRequiredAttributeMissing {
		t.Fatalf("unexpected curated UUID result %+v %v", r, err)
	}
	extra.Ownership = citypemodel.OwnershipSystem
	f.specs[extra.ID] = extra
	if r, err := f.repo.ApplyProjectedItem(ctx, item); err != nil || r.Status != string(cibiz.ProjectionStatusApplied) || r.CIID != nil {
		t.Fatalf("unexpected preview %+v %v", r, err)
	}
	item.DryRun = false
	f.createBatch(t, item.BatchID, "1")
	r, err := f.repo.ApplyProjectedItem(ctx, item)
	if err != nil || r.CIID == nil || projTextValue(t, f.db, *r.CIID, extra.ID) != canonical {
		t.Fatalf("create %+v %v", r, err)
	}
	if err := f.db.Model(&valuemodel.ValueIndexText{}).Where("ci_id=? AND attr_id=?", *r.CIID, extra.ID).Update("value", "old-uuid").Error; err != nil {
		t.Fatal(err)
	}
	item.BatchID = "uuid-update"
	item.Values[projAttrHostname] = "changed"
	f.createBatch(t, item.BatchID, "2")
	if _, err := f.repo.ApplyProjectedItem(ctx, item); err != nil || projTextValue(t, f.db, *r.CIID, extra.ID) != "old-uuid" {
		t.Fatalf("existing UUID changed on refresh: %v", err)
	}
}

func TestProjectionReconcilesK8sNodeClusterRelation(t *testing.T) {
	f := newProjectionFixture(t)
	if err := f.db.AutoMigrate(&citypemodel.CITypeRelation{}, &citypemodel.RelationType{}); err != nil {
		t.Fatalf("migrate model relations: %v", err)
	}
	ctx := context.Background()
	observed := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)

	clusterAttr := model.ID(201)
	nodeAttrUnique := model.ID(301)
	nodeAttrClusterUID := model.ID(302)
	clusterType := citypemodel.CIType{Name: "k8s_cluster", Alias: "K8s 集群", UniqueID: clusterAttr, Enabled: true}
	if err := f.db.Create(&clusterType).Error; err != nil {
		t.Fatalf("create cluster type: %v", err)
	}
	nodeType := citypemodel.CIType{Name: "k8s_node", Alias: "K8s 节点", UniqueID: nodeAttrUnique, Enabled: true}
	if err := f.db.Create(&nodeType).Error; err != nil {
		t.Fatalf("create node type: %v", err)
	}
	relationType := citypemodel.RelationType{Name: "DEPLOYED_TO", Color: "#10b981"}
	if err := f.db.Create(&relationType).Error; err != nil {
		t.Fatalf("create relation type: %v", err)
	}
	m2m := string(model.ConstraintMany2Many)
	if err := f.db.Create(&citypemodel.CITypeRelation{
		ParentID: nodeType.ID, ChildID: clusterType.ID,
		RelationTypeID: relationType.ID, Constraint: &m2m,
	}).Error; err != nil {
		t.Fatalf("create model relation: %v", err)
	}

	clusterCI := cimodel.CI{TypeID: clusterType.ID, TenantID: "default", PropsJSON: "{}"}
	if err := f.db.Create(&clusterCI).Error; err != nil {
		t.Fatalf("create cluster CI: %v", err)
	}
	clusterIdentity := projectionmodel.ExternalIdentity{
		TenantID: "default", SourceSystem: "manager", SourceEntityType: "k8s_cluster",
		SourceID: "cluster-uid-1", CIID: clusterCI.ID,
		CanonicalKey: "manager:k8s_cluster:cluster-uid-1", IdentityState: projectionmodel.IdentityStateActive,
		ObservedAt: &observed,
	}
	if err := f.db.Create(&clusterIdentity).Error; err != nil {
		t.Fatalf("create cluster identity: %v", err)
	}

	nodeSpecs := map[model.ID]cibiz.AttributeSpec{
		nodeAttrUnique: {
			ID: nodeAttrUnique, Name: "external_id", ValueType: valuemodel.TypeText,
			IsIndex: true, IsUnique: true, IsRequired: true, Ownership: citypemodel.OwnershipSourceOwned,
		},
		nodeAttrClusterUID: {
			ID: nodeAttrClusterUID, Name: "cluster_uid", ValueType: valuemodel.TypeText,
			IsIndex: true, Ownership: citypemodel.OwnershipSourceOwned,
		},
	}
	write := func(batchID, hostname string, at time.Time) cibiz.ProjectedItemWrite {
		f.createBatch(t, batchID, "rev-"+batchID)
		return cibiz.ProjectedItemWrite{
			BatchID: batchID, ItemKey: "k8s_node:cluster-uid-1/node-a",
			SourceSystem: "manager", SourceEntityType: "k8s_node",
			SourceID: "cluster-uid-1/node-a", TypeName: "k8s_node",
			TypeID: nodeType.ID, UniqueAttrID: nodeAttrUnique,
			CanonicalKey: "manager:k8s_node:cluster-uid-1/node-a",
			Specs:        nodeSpecs,
			Values:       map[model.ID]any{nodeAttrClusterUID: "cluster-uid-1"},
			ObservedAt:   at,
			Audit:        cibiz.AuditInfo{Actor: 7},
		}
	}
	res, err := f.repo.ApplyProjectedItem(ctx, write("batch-node-1", "node-a", observed))
	if err != nil {
		t.Fatalf("ApplyProjectedItem(node): %v", err)
	}
	if res.CIID == nil || res.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("node projection = %+v", res)
	}
	nodeCIID := *res.CIID
	var relations []cimodel.Relation
	if err := f.db.Where("first_ci_id = ? AND second_ci_id = ? AND delete_marker = 0", nodeCIID, clusterCI.ID).Find(&relations).Error; err != nil {
		t.Fatalf("load relation: %v", err)
	}
	if len(relations) != 1 || relations[0].RelationTypeID != relationType.ID {
		t.Fatalf("relations = %+v, want one DEPLOYED_TO node→cluster edge", relations)
	}

	// A later node sync keeps the single edge instead of duplicating it.
	f.createBatch(t, "batch-node-2", "rev-2")
	second := write("batch-node-1", "node-a", observed.Add(time.Minute))
	second.BatchID = "batch-node-2"
	second.ItemKey = "k8s_node:cluster-uid-1/node-a"
	if _, err := f.repo.ApplyProjectedItem(ctx, second); err != nil {
		t.Fatalf("second node sync: %v", err)
	}
	if n := projCountRows(t, f.db, &cimodel.Relation{}); n != 1 {
		t.Fatalf("relation rows = %d, want 1 after repeated sync", n)
	}
}

func TestProjectionReconcilesK8sNodeHostRelation(t *testing.T) {
	f := newProjectionFixture(t)
	if err := f.db.AutoMigrate(&citypemodel.CITypeRelation{}, &citypemodel.RelationType{}); err != nil {
		t.Fatalf("migrate model relations: %v", err)
	}
	ctx := context.Background()
	observed := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)

	hostAttrUnique := model.ID(401)
	nodeAttrUnique := model.ID(311)
	hostType := citypemodel.CIType{Name: "host", Alias: "主机", UniqueID: hostAttrUnique, Enabled: true}
	if err := f.db.Create(&hostType).Error; err != nil {
		t.Fatalf("create host type: %v", err)
	}
	nodeType := citypemodel.CIType{Name: "k8s_node", Alias: "K8s 节点", UniqueID: nodeAttrUnique, Enabled: true}
	if err := f.db.Create(&nodeType).Error; err != nil {
		t.Fatalf("create node type: %v", err)
	}
	relationType := citypemodel.RelationType{Name: "RUNS_ON", Color: "#f59e0b"}
	if err := f.db.Create(&relationType).Error; err != nil {
		t.Fatalf("create relation type: %v", err)
	}
	m2m := string(model.ConstraintMany2Many)
	if err := f.db.Create(&citypemodel.CITypeRelation{
		ParentID: nodeType.ID, ChildID: hostType.ID,
		RelationTypeID: relationType.ID, Constraint: &m2m,
	}).Error; err != nil {
		t.Fatalf("create model relation: %v", err)
	}
	hostCI := cimodel.CI{TypeID: hostType.ID, TenantID: "default", PropsJSON: "{}"}
	if err := f.db.Create(&hostCI).Error; err != nil {
		t.Fatalf("create host CI: %v", err)
	}
	hostIdentity := projectionmodel.ExternalIdentity{
		TenantID: "default", SourceSystem: "manager", SourceEntityType: "device",
		SourceID: "host-source-id", CIID: hostCI.ID,
		CanonicalKey: "manager:host:host-source-id", IdentityState: projectionmodel.IdentityStateActive,
		ObservedAt: &observed,
	}
	if err := f.db.Create(&hostIdentity).Error; err != nil {
		t.Fatalf("create host identity: %v", err)
	}

	nodeSpecs := map[model.ID]cibiz.AttributeSpec{
		nodeAttrUnique: {
			ID: nodeAttrUnique, Name: "external_id", ValueType: valuemodel.TypeText,
			IsIndex: true, IsUnique: true, IsRequired: true, Ownership: citypemodel.OwnershipSourceOwned,
		},
	}
	f.createBatch(t, "batch-node-host", "rev-node-host")
	in := cibiz.ProjectedItemWrite{
		BatchID: "batch-node-host", ItemKey: "k8s_node:c1/n1",
		SourceSystem: "manager", SourceEntityType: "k8s_node",
		SourceID: "c1/n1", TypeName: "k8s_node",
		TypeID: nodeType.ID, UniqueAttrID: nodeAttrUnique,
		CanonicalKey: "manager:k8s_node:c1/n1",
		Specs:        nodeSpecs,
		Values:       map[model.ID]any{},
		References:   map[string]string{"host": "host-source-id"},
		ObservedAt:   observed,
		Audit:        cibiz.AuditInfo{Actor: 7},
	}
	res, err := f.repo.ApplyProjectedItem(ctx, in)
	if err != nil {
		t.Fatalf("ApplyProjectedItem(node): %v", err)
	}
	if res.CIID == nil || res.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("node projection = %+v", res)
	}
	var relations []cimodel.Relation
	if err := f.db.Where("first_ci_id = ? AND second_ci_id = ? AND delete_marker = 0", *res.CIID, hostCI.ID).Find(&relations).Error; err != nil {
		t.Fatalf("load relation: %v", err)
	}
	if len(relations) != 1 || relations[0].RelationTypeID != relationType.ID {
		t.Fatalf("relations = %+v, want one RUNS_ON node→host edge", relations)
	}
}
