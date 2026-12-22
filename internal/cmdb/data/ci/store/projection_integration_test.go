package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypestore "github.com/abelit/nexus-hilbert/internal/cmdb/data/citype/store"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

// Integration coverage for RFC-012 projection replay and validation.
//
// These tests wire the real citype resolver, the real CI store, the real
// projection ledger store and the real CI use case over SQLite. Only the
// failure injection wrapper is a test double, so replay defects cannot hide
// behind a fake repository's differing semantics.
const (
	integrationAttrExternalID model.ID = 1
	integrationAttrHostname   model.ID = 2
	integrationAttrCPU        model.ID = 3
	integrationAttrEnv        model.ID = 4
	integrationAttrOwner      model.ID = 5
	integrationTypeID         model.ID = 1
	integrationModelRef                = "projected_host"
)

func newProjectionIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newTestDB(t)
	if err := citypestore.Migrate(db); err != nil {
		t.Fatalf("citype Migrate: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("ci Migrate: %v", err)
	}

	ct := citypemodel.CIType{Name: integrationModelRef, Alias: "投影主机", UniqueID: integrationAttrExternalID, Enabled: true}
	ct.ID = integrationTypeID
	if err := db.Create(&ct).Error; err != nil {
		t.Fatalf("seed CI type: %v", err)
	}

	attrs := []citypemodel.Attribute{
		{Name: "external_id", Alias: "外部ID", ValueType: string(valuemodel.TypeText), IsIndex: true, IsUnique: true},
		{Name: "hostname", Alias: "主机名", ValueType: string(valuemodel.TypeText), IsIndex: true},
		{Name: "cpu", Alias: "CPU核数", ValueType: string(valuemodel.TypeInt), IsIndex: true},
		{Name: "env", Alias: "环境", ValueType: string(valuemodel.TypeText), IsIndex: true, IsChoice: true},
		{Name: "owner", Alias: "负责人", ValueType: string(valuemodel.TypeText), IsIndex: true},
	}
	attrIDs := []model.ID{
		integrationAttrExternalID, integrationAttrHostname, integrationAttrCPU,
		integrationAttrEnv, integrationAttrOwner,
	}
	for i := range attrs {
		attrs[i].ID = attrIDs[i]
		if err := db.Create(&attrs[i]).Error; err != nil {
			t.Fatalf("seed attribute %s: %v", attrs[i].Name, err)
		}
	}

	bindings := []citypemodel.CITypeAttribute{
		{TypeID: integrationTypeID, AttrID: integrationAttrExternalID, Order: 1, IsRequired: true, DefaultShow: true, Ownership: citypemodel.OwnershipSourceOwned},
		{TypeID: integrationTypeID, AttrID: integrationAttrHostname, Order: 2, IsRequired: true, DefaultShow: true, Ownership: citypemodel.OwnershipSourceOwned},
		{TypeID: integrationTypeID, AttrID: integrationAttrCPU, Order: 3, DefaultShow: true, Ownership: citypemodel.OwnershipSourceOwned},
		{TypeID: integrationTypeID, AttrID: integrationAttrEnv, Order: 4, DefaultShow: true, Ownership: citypemodel.OwnershipSourceOwned},
		{TypeID: integrationTypeID, AttrID: integrationAttrOwner, Order: 5, DefaultShow: true, Ownership: citypemodel.OwnershipCurated},
	}
	for i := range bindings {
		if err := db.Create(&bindings[i]).Error; err != nil {
			t.Fatalf("seed binding %d: %v", bindings[i].AttrID, err)
		}
	}
	for _, choice := range []string{"prod", "dev"} {
		if err := db.Create(&valuemodel.ChoiceText{
			AttrID: integrationAttrEnv, Value: choice,
			Option: map[string]any{"label": choice},
		}).Error; err != nil {
			t.Fatalf("seed choice %q: %v", choice, err)
		}
	}
	return db
}

func newProjectionIntegrationUsecase(t *testing.T, db *gorm.DB, repo cibiz.ProjectionRepo) (*cibiz.Usecase, *ProjectionRepo) {
	t.Helper()
	citypeUC := citypebiz.NewUsecase(citypestore.NewRepo(db), nil)
	resolver := citypebiz.NewCIResolver(citypeUC)
	realRepo := NewProjectionRepo(db)
	if repo == nil {
		repo = realRepo
	}
	uc := cibiz.NewUsecase(NewRepo(db), resolver, nil).WithProjectionRepo(repo)
	return uc, realRepo
}

// flakyProjectionRepo delegates every call to the real store and injects one
// transient failure at a chosen item, simulating a mid-batch repository error.
type flakyProjectionRepo struct {
	*ProjectionRepo

	mu          sync.Mutex
	failItemKey string
	failOnce    bool
}

var _ cibiz.ProjectionRepo = (*flakyProjectionRepo)(nil)

func (r *flakyProjectionRepo) ApplyProjectedItem(ctx context.Context, in cibiz.ProjectedItemWrite) (*cibiz.ProjectionItemResult, error) {
	r.mu.Lock()
	if r.failOnce && in.ItemKey == r.failItemKey {
		r.failOnce = false
		r.mu.Unlock()
		return nil, errors.New("transient repository failure")
	}
	r.mu.Unlock()
	return r.ProjectionRepo.ApplyProjectedItem(ctx, in)
}

func integrationBatch(batchID string, observed time.Time, items ...cibiz.ProjectionItemRequest) cibiz.ProjectionBatchRequest {
	return cibiz.ProjectionBatchRequest{
		SourceSystem:   "manager",
		BatchID:        batchID,
		SourceRevision: "rev-7",
		ObservedAt:     observed,
		Actor:          "tok_machine",
		Items:          items,
	}
}

func integrationItem(key, sourceID string, values map[string]any) cibiz.ProjectionItemRequest {
	return cibiz.ProjectionItemRequest{
		ItemKey:    key,
		EntityType: "device",
		SourceID:   sourceID,
		ModelRef:   integrationModelRef,
		Values:     values,
	}
}

func integrationLedgerRows(t *testing.T, db *gorm.DB, batchID string) []projectionmodel.Item {
	t.Helper()
	var rows []projectionmodel.Item
	if err := db.Where("batch_id = ?", batchID).Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("load ledger rows for %q: %v", batchID, err)
	}
	return rows
}

func integrationRowCounts(t *testing.T, db *gorm.DB) projRowCounts {
	t.Helper()
	return projCounts(t, db)
}

func TestProjectionIntegrationResumesPartialBatchAndReplaysImmutably(t *testing.T) {
	db := newProjectionIntegrationDB(t)
	realRepo := NewProjectionRepo(db)
	flaky := &flakyProjectionRepo{ProjectionRepo: realRepo, failItemKey: "device:fp_2", failOnce: true}
	uc, _ := newProjectionIntegrationUsecase(t, db, flaky)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	req := integrationBatch("batch-resume-integration", t0,
		integrationItem("device:fp_1", "fp_1", map[string]any{"hostname": "web-01", "cpu": "4", "env": "prod"}),
		integrationItem("device:fp_bad", "fp_bad", map[string]any{"owner": "team-a"}),
		integrationItem("device:fp_2", "fp_2", map[string]any{"hostname": "web-02", "cpu": "8", "env": "dev"}),
	)

	// First attempt: item 1 applies, item 2 is rejected by the use case before
	// the store, and item 3 fails transiently inside the store.
	got, err := uc.ApplyProjectionBatch(ctx, req)
	if err == nil || !strings.Contains(err.Error(), "transient repository failure") {
		t.Fatalf("first ApplyProjectionBatch() error = %v, want transient failure", err)
	}
	if got != nil {
		t.Fatalf("first result = %+v, want nil on batch error", got)
	}

	batch, err := realRepo.LoadProjectionBatch(ctx, req.BatchID)
	if err != nil {
		t.Fatalf("LoadProjectionBatch() error = %v", err)
	}
	if batch == nil || batch.RequestedCount != 3 || len(batch.ItemRefs) != 3 {
		t.Fatalf("batch header = %+v, want RequestedCount 3 and a 3-item manifest", batch)
	}
	rows := integrationLedgerRows(t, db, req.BatchID)
	if len(rows) != 2 {
		t.Fatalf("ledger rows after partial failure = %d, want 2", len(rows))
	}
	if rows[0].ItemKey != "device:fp_1" || rows[0].Status != string(cibiz.ProjectionStatusApplied) ||
		rows[1].ItemKey != "device:fp_bad" || rows[1].Status != string(cibiz.ProjectionStatusRejected) ||
		rows[1].Reason != cibiz.ProjectionReasonAttributeNotAllowed {
		t.Fatalf("partial ledger = %+v", rows)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 1 || counts.Identities != 1 || counts.Items != 2 || counts.Batches != 1 {
		t.Fatalf("counts after partial failure = %+v, want 1 CI/identity, 2 items, 1 batch", counts)
	}

	// Reusing the batch with a different manifest must conflict rather than
	// silently applying a substituted item under the same batch id.
	substituted := req
	substituted.Items = append([]cibiz.ProjectionItemRequest(nil), req.Items...)
	substituted.Items[2] = integrationItem("device:fp_3", "fp_3", map[string]any{"hostname": "web-03"})
	got, err = uc.ApplyProjectionBatch(ctx, substituted)
	if err == nil || !errors.Is(err, cibiz.ErrProjectionBatchConflict) {
		t.Fatalf("substituted replay error = %v, want ErrProjectionBatchConflict", err)
	}
	if got != nil {
		t.Fatalf("substituted replay result = %+v, want nil", got)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 1 || counts.Identities != 1 || counts.Items != 2 {
		t.Fatalf("substituted replay wrote rows: %+v", counts)
	}

	// Retrying the original request resumes exactly the missing item 3.
	got, err = uc.ApplyProjectionBatch(ctx, req)
	if err != nil {
		t.Fatalf("resume ApplyProjectionBatch() error = %v", err)
	}
	wantStatuses := []string{
		string(cibiz.ProjectionStatusApplied),
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusApplied),
	}
	if len(got.Items) != 3 {
		t.Fatalf("resumed items = %d, want 3", len(got.Items))
	}
	for i, status := range wantStatuses {
		if got.Items[i].Status != status {
			t.Fatalf("resumed item[%d] = %+v, want status %q", i, got.Items[i], status)
		}
	}
	if got.Items[1].Reason != cibiz.ProjectionReasonAttributeNotAllowed || got.Items[1].CIID != nil {
		t.Fatalf("resumed rejection = %+v", got.Items[1])
	}
	if got.Counts != (cibiz.ProjectionCounts{Total: 3, Applied: 2, Rejected: 1}) {
		t.Fatalf("resumed counts = %+v", got.Counts)
	}
	rows = integrationLedgerRows(t, db, req.BatchID)
	if len(rows) != 3 || rows[0].ItemKey != "device:fp_1" ||
		rows[1].ItemKey != "device:fp_bad" || rows[2].ItemKey != "device:fp_2" {
		t.Fatalf("resumed ledger = %+v, want the three items in manifest order", rows)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 2 || counts.Identities != 2 || counts.Items != 3 {
		t.Fatalf("counts after resume = %+v", counts)
	}
	identityBefore := projLoadIdentity(t, db, "fp_2")
	var ciBefore cimodel.CI
	if err := db.Where("type_id = ?", integrationTypeID).Order("id").First(&ciBefore).Error; err != nil {
		t.Fatalf("load first CI: %v", err)
	}
	if identityBefore.ObservedAt == nil || !identityBefore.ObservedAt.Equal(t0) {
		t.Fatalf("identity fp_2 observed_at = %v, want %v", identityBefore.ObservedAt, t0)
	}
	firstCIID := got.Items[0].CIID
	if firstCIID == nil || got.Items[2].CIID == nil {
		t.Fatalf("applied items missing ci_id: %+v", got.Items)
	}
	if host := projTextValue(t, db, *got.Items[0].CIID, integrationAttrHostname); host != "web-01" {
		t.Fatalf("fp_1 hostname = %q, want web-01", host)
	}
	if host := projTextValue(t, db, *got.Items[2].CIID, integrationAttrHostname); host != "web-02" {
		t.Fatalf("fp_2 hostname = %q, want web-02", host)
	}

	// Complete replay must return the original ordered result without rewriting.
	replay, err := uc.ApplyProjectionBatch(ctx, req)
	if err != nil {
		t.Fatalf("replay ApplyProjectionBatch() error = %v", err)
	}
	if !reflect.DeepEqual(replay.Items, got.Items) || replay.Counts != got.Counts {
		t.Fatalf("replay result = %+v, want original %+v", replay, got)
	}
	// A batch-identity-only replay also returns the original ledger result.
	identityOnly := cibiz.ProjectionBatchRequest{
		SourceSystem: req.SourceSystem, BatchID: req.BatchID, SourceRevision: req.SourceRevision,
	}
	replayOnly, err := uc.ApplyProjectionBatch(ctx, identityOnly)
	if err != nil {
		t.Fatalf("identity-only replay error = %v", err)
	}
	if !reflect.DeepEqual(replayOnly.Items, got.Items) || replayOnly.Counts != got.Counts {
		t.Fatalf("identity-only replay = %+v, want original %+v", replayOnly, got)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 2 || counts.Identities != 2 || counts.Items != 3 ||
		counts.Batches != 1 {
		t.Fatalf("complete replay changed rows: %+v", counts)
	}
	identityAfter := projLoadIdentity(t, db, "fp_2")
	if !reflect.DeepEqual(identityAfter.ObservedAt, identityBefore.ObservedAt) ||
		!reflect.DeepEqual(identityAfter.LastSeenAt, identityBefore.LastSeenAt) {
		t.Fatalf("complete replay touched identity timestamps: before=%+v after=%+v", identityBefore, identityAfter)
	}
	var ciAfter cimodel.CI
	if err := db.First(&ciAfter, ciBefore.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !ciAfter.UpdatedAt.Equal(ciBefore.UpdatedAt) {
		t.Fatalf("complete replay updated CI: before=%v after=%v", ciBefore.UpdatedAt, ciAfter.UpdatedAt)
	}
}

func TestProjectionIntegrationAllRejectedBatchIsImmutable(t *testing.T) {
	db := newProjectionIntegrationDB(t)
	uc, realRepo := newProjectionIntegrationUsecase(t, db, nil)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)

	req := integrationBatch("batch-all-rejected-integration", t0,
		integrationItem("device:fp_rejected", "fp_rejected", map[string]any{"owner": "team-a"}),
	)
	got, err := uc.ApplyProjectionBatch(ctx, req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Status != string(cibiz.ProjectionStatusRejected) ||
		got.Items[0].Reason != cibiz.ProjectionReasonAttributeNotAllowed ||
		got.Counts != (cibiz.ProjectionCounts{Total: 1, Rejected: 1}) {
		t.Fatalf("first result = %+v", got)
	}
	batch, err := realRepo.LoadProjectionBatch(ctx, req.BatchID)
	if err != nil || batch == nil || batch.RequestedCount != 1 {
		t.Fatalf("all-rejected batch header = %+v, err=%v, want recorded header", batch, err)
	}
	if rows := integrationLedgerRows(t, db, req.BatchID); len(rows) != 1 ||
		rows[0].Status != string(cibiz.ProjectionStatusRejected) ||
		rows[0].Reason != cibiz.ProjectionReasonAttributeNotAllowed {
		t.Fatalf("all-rejected ledger = %+v", rows)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 0 || counts.Identities != 0 || counts.Items != 1 || counts.Batches != 1 {
		t.Fatalf("counts after all-rejected batch = %+v", counts)
	}

	// Reclassify the attribute so the same payload would now apply if it were
	// re-evaluated. Replay must still return the original rejection and write
	// nothing: the recorded batch is immutable.
	if err := db.Model(&citypemodel.CITypeAttribute{}).
		Where("type_id = ? AND attr_id = ?", integrationTypeID, integrationAttrOwner).
		Update("ownership", citypemodel.OwnershipSourceOwned).Error; err != nil {
		t.Fatalf("reclassify owner attribute: %v", err)
	}
	replay, err := uc.ApplyProjectionBatch(ctx, req)
	if err != nil {
		t.Fatalf("replay ApplyProjectionBatch() error = %v", err)
	}
	if !reflect.DeepEqual(replay.Items, got.Items) || replay.Counts != got.Counts {
		t.Fatalf("replayed result = %+v, want original %+v", replay, got)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 0 || counts.Identities != 0 || counts.Items != 1 ||
		counts.Batches != 1 {
		t.Fatalf("replay wrote rows after reclassification: %+v", counts)
	}
}

func TestProjectionIntegrationValidatesCreateAndUpdateValues(t *testing.T) {
	db := newProjectionIntegrationDB(t)
	uc, _ := newProjectionIntegrationUsecase(t, db, nil)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	// Create validation: missing required hostname is decided atomically inside
	// the store create transaction; malformed int/choice payloads are rejected
	// before the store; a valid item applies.
	createReq := integrationBatch("batch-create-validation", t0,
		integrationItem("create:missing-required", "fp_missing", map[string]any{"cpu": "4"}),
		integrationItem("create:bad-int", "fp_badint", map[string]any{"hostname": "web-2", "cpu": "abc"}),
		integrationItem("create:bad-choice", "fp_badchoice", map[string]any{"hostname": "web-3", "env": "staging"}),
		integrationItem("create:valid", "fp_valid", map[string]any{"hostname": "web-4", "cpu": "4", "env": "prod"}),
	)
	got, err := uc.ApplyProjectionBatch(ctx, createReq)
	if err != nil {
		t.Fatalf("create validation ApplyProjectionBatch() error = %v", err)
	}
	wantCreateStatuses := []string{
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusApplied),
	}
	wantCreateReasons := []string{
		cibiz.ProjectionReasonRequiredAttributeMissing,
		cibiz.ProjectionReasonInvalidValue,
		cibiz.ProjectionReasonInvalidValue,
		"",
	}
	if len(got.Items) != len(wantCreateStatuses) {
		t.Fatalf("create items = %d, want %d", len(got.Items), len(wantCreateStatuses))
	}
	for i := range wantCreateStatuses {
		if got.Items[i].Status != wantCreateStatuses[i] || got.Items[i].Reason != wantCreateReasons[i] {
			t.Fatalf("create item[%d] = %+v, want status %q reason %q",
				i, got.Items[i], wantCreateStatuses[i], wantCreateReasons[i])
		}
	}
	if got.Counts != (cibiz.ProjectionCounts{Total: 4, Applied: 1, Rejected: 3}) {
		t.Fatalf("create counts = %+v", got.Counts)
	}
	if rows := integrationLedgerRows(t, db, createReq.BatchID); len(rows) != 4 {
		t.Fatalf("create ledger rows = %d, want 4", len(rows))
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 1 || counts.Identities != 1 || counts.Batches != 1 {
		t.Fatalf("counts after create validation = %+v", counts)
	}
	validCIID := got.Items[3].CIID
	if validCIID == nil {
		t.Fatal("valid create item has no ci_id")
	}

	// Dry-run create must run the same validation/planning as a real create and
	// write nothing, including no batch header for the dry-run id.
	dryReq := integrationBatch("batch-create-validation-dry", t0,
		integrationItem("create:missing-required", "fp_missing", map[string]any{"cpu": "4"}),
		integrationItem("create:bad-int", "fp_badint", map[string]any{"hostname": "web-2", "cpu": "abc"}),
		integrationItem("create:valid", "fp_valid_dry", map[string]any{"hostname": "web-dry", "cpu": "4"}),
	)
	dryReq.DryRun = true
	dryGot, err := uc.ApplyProjectionBatch(ctx, dryReq)
	if err != nil {
		t.Fatalf("dry-run create error = %v", err)
	}
	if len(dryGot.Items) != 3 ||
		dryGot.Items[0].Status != string(cibiz.ProjectionStatusRejected) ||
		dryGot.Items[0].Reason != cibiz.ProjectionReasonRequiredAttributeMissing ||
		dryGot.Items[1].Status != string(cibiz.ProjectionStatusRejected) ||
		dryGot.Items[1].Reason != cibiz.ProjectionReasonInvalidValue ||
		dryGot.Items[2].Status != string(cibiz.ProjectionStatusApplied) ||
		len(dryGot.Items[2].Changes) == 0 {
		t.Fatalf("dry-run create items = %+v", dryGot.Items)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 1 || counts.Identities != 1 ||
		counts.Batches != 1 || counts.Items != 4 {
		t.Fatalf("dry-run create wrote rows: %+v", counts)
	}
	if dryBatch, err := NewProjectionRepo(db).LoadProjectionBatch(ctx, dryReq.BatchID); err != nil || dryBatch != nil {
		t.Fatalf("dry-run created batch header: %+v, err=%v", dryBatch, err)
	}

	// Update validation: required values cannot be emptied or nulled, malformed
	// values are rejected, required presence is create-only, and a valid update
	// applies.
	t1 := t0.Add(time.Hour)
	updateReq := integrationBatch("batch-update-validation", t1,
		integrationItem("update:empty-required", "fp_valid", map[string]any{"hostname": "", "cpu": "8"}),
		integrationItem("update:nil-required", "fp_valid", map[string]any{"hostname": nil, "cpu": "8"}),
		integrationItem("update:bad-int", "fp_valid", map[string]any{"hostname": "web-5", "cpu": "oops"}),
		integrationItem("update:valid", "fp_valid", map[string]any{"hostname": "web-5", "cpu": "8", "env": "dev"}),
		integrationItem("update:omit-required", "fp_valid", map[string]any{"cpu": "16"}),
	)
	updated, err := uc.ApplyProjectionBatch(ctx, updateReq)
	if err != nil {
		t.Fatalf("update validation ApplyProjectionBatch() error = %v", err)
	}
	wantUpdateStatuses := []string{
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusRejected),
		string(cibiz.ProjectionStatusApplied),
		string(cibiz.ProjectionStatusApplied),
	}
	wantUpdateReasons := []string{
		cibiz.ProjectionReasonRequiredAttributeEmpty,
		cibiz.ProjectionReasonRequiredAttributeEmpty,
		cibiz.ProjectionReasonInvalidValue,
		"",
		"",
	}
	if len(updated.Items) != len(wantUpdateStatuses) {
		t.Fatalf("update items = %d, want %d", len(updated.Items), len(wantUpdateStatuses))
	}
	for i := range wantUpdateStatuses {
		if updated.Items[i].Status != wantUpdateStatuses[i] || updated.Items[i].Reason != wantUpdateReasons[i] {
			t.Fatalf("update item[%d] = %+v, want status %q reason %q",
				i, updated.Items[i], wantUpdateStatuses[i], wantUpdateReasons[i])
		}
	}
	if updated.Counts != (cibiz.ProjectionCounts{Total: 5, Applied: 2, Rejected: 3}) {
		t.Fatalf("update counts = %+v", updated.Counts)
	}
	if host := projTextValue(t, db, *validCIID, integrationAttrHostname); host != "web-5" {
		t.Fatalf("hostname after update batch = %q, want web-5", host)
	}
	var cpuRows []valuemodel.ValueIndexInt
	if err := db.Where("ci_id = ? AND attr_id = ?", *validCIID, integrationAttrCPU).Find(&cpuRows).Error; err != nil {
		t.Fatalf("load cpu value: %v", err)
	}
	if len(cpuRows) != 1 || cpuRows[0].Value != 16 {
		t.Fatalf("cpu rows = %+v, want 16 (omit-required update kept hostname)", cpuRows)
	}
	identity := projLoadIdentity(t, db, "fp_valid")
	if identity.ObservedAt == nil || !identity.ObservedAt.Equal(t1) {
		t.Fatalf("identity observed_at = %v, want %v", identity.ObservedAt, t1)
	}
	if counts := integrationRowCounts(t, db); counts.CIs != 1 || counts.Identities != 1 ||
		counts.Batches != 2 || counts.Items != 9 {
		t.Fatalf("counts after update validation = %+v, want 1 CI/identity, 2 batches, 9 ledger rows", counts)
	}
}
