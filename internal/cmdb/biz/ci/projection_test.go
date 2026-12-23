package ci

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// --- projection test doubles ---

type projectionResolverFake struct {
	sets      map[string]*AttributeSet
	errs      map[string]error
	calls     []string
	resolveFn func(context.Context, string) (*AttributeSet, error)
}

func (r *projectionResolverFake) ResolveForCI(ctx context.Context, ref string) (*AttributeSet, error) {
	r.calls = append(r.calls, ref)
	if r.resolveFn != nil {
		return r.resolveFn(ctx, ref)
	}
	if err := r.errs[ref]; err != nil {
		return nil, err
	}
	return r.sets[ref], nil
}

func (r *projectionResolverFake) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return TypeRelationRule{}, false, nil
}

func (r *projectionResolverFake) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

type projectionRepoFake struct {
	batches        map[string]*ProjectionBatchState
	items          map[string][]ProjectionItemResult
	created        []ProjectionBatchState
	applied        []ProjectedItemWrite
	recorded       []ProjectedItemOutcome
	loadBatchCalls []string
	loadItemsCalls []string
	applyFn        func(ProjectedItemWrite) (*ProjectionItemResult, error)
	loadBatchErr   error
	loadItemsErr   error
	createErr      error
	recordErr      error
	statuses       []ProjectionStatus
	statusErr      error
}

func newProjectionRepoFake() *projectionRepoFake {
	return &projectionRepoFake{
		batches: map[string]*ProjectionBatchState{},
		items:   map[string][]ProjectionItemResult{},
	}
}

func (r *projectionRepoFake) LoadProjectionBatch(_ context.Context, batchID string) (*ProjectionBatchState, error) {
	r.loadBatchCalls = append(r.loadBatchCalls, batchID)
	if r.loadBatchErr != nil {
		return nil, r.loadBatchErr
	}
	return r.batches[batchID], nil
}

func (r *projectionRepoFake) CreateProjectionBatch(_ context.Context, state ProjectionBatchState) error {
	r.created = append(r.created, state)
	if r.createErr != nil {
		return r.createErr
	}
	if _, exists := r.batches[state.BatchID]; !exists {
		copied := state
		r.batches[state.BatchID] = &copied
	}
	return nil
}

func (r *projectionRepoFake) LoadProjectionItems(_ context.Context, batchID string) ([]ProjectionItemResult, error) {
	r.loadItemsCalls = append(r.loadItemsCalls, batchID)
	if r.loadItemsErr != nil {
		return nil, r.loadItemsErr
	}
	return r.items[batchID], nil
}

func (r *projectionRepoFake) ApplyProjectedItem(_ context.Context, in ProjectedItemWrite) (*ProjectionItemResult, error) {
	r.applied = append(r.applied, in)
	if r.applyFn != nil {
		res, err := r.applyFn(in)
		if err != nil || res == nil {
			return res, err
		}
		if !in.DryRun {
			r.appendItem(in.BatchID, *res)
		}
		return res, nil
	}
	res := &ProjectionItemResult{
		ItemKey:    in.ItemKey,
		EntityType: in.SourceEntityType,
		SourceID:   in.SourceID,
		Status:     string(ProjectionStatusApplied),
		Changes:    []Change{},
	}
	if !in.DryRun {
		r.appendItem(in.BatchID, *res)
	}
	return res, nil
}

func (r *projectionRepoFake) RecordProjectedItem(_ context.Context, in ProjectedItemOutcome) (*ProjectionItemResult, error) {
	r.recorded = append(r.recorded, in)
	if r.recordErr != nil {
		return nil, r.recordErr
	}
	if existing, ok := r.findItem(in.BatchID, in.ItemKey); ok {
		return &existing, nil
	}
	changes := in.Changes
	if changes == nil {
		changes = []Change{}
	}
	res := ProjectionItemResult{
		ItemKey:    in.ItemKey,
		EntityType: in.SourceEntityType,
		SourceID:   in.SourceID,
		Status:     string(in.Status),
		Reason:     in.Reason,
		CIID:       in.CIID,
		Changes:    changes,
	}
	r.appendItem(in.BatchID, res)
	return &res, nil
}

func (r *projectionRepoFake) appendItem(batchID string, item ProjectionItemResult) {
	if _, exists := r.findItem(batchID, item.ItemKey); exists {
		return
	}
	r.items[batchID] = append(r.items[batchID], item)
}

func (r *projectionRepoFake) findItem(batchID, itemKey string) (ProjectionItemResult, bool) {
	for _, item := range r.items[batchID] {
		if item.ItemKey == itemKey {
			return item, true
		}
	}
	return ProjectionItemResult{}, false
}

const (
	projTestAttrUnique       model.ID = 1
	projTestAttrHostname     model.ID = 2
	projTestAttrTitle        model.ID = 3
	projTestAttrObserved     model.ID = 4
	projTestAttrSystem       model.ID = 5
	projTestAttrPassword     model.ID = 6
	projTestAttrLink         model.ID = 7
	projTestAttrFile         model.ID = 8
	projTestAttrComputed     model.ID = 9
	projTestAttrLegacy       model.ID = 10
	projTestAttrAliasHost    model.ID = 11
	projTestAttrCPU          model.ID = 12
	projTestAttrEnv          model.ID = 13
	projTestAttrRequired     model.ID = 14
	projTestModelID          model.ID = 1
	projTestTypeDevice       string   = "device"
	projTestSourceSystem     string   = "manager"
	projTestBatchRevision    string   = "rev-1"
	projTestActor            string   = "tok_projection"
	projTestObservedAtString string   = "2026-12-22T10:00:00Z"
)

func projectionTestSet(uniqueOwnership string) *AttributeSet {
	specs := map[model.ID]AttributeSpec{
		projTestAttrUnique: {
			ID: projTestAttrUnique, Name: "external_id", Alias: "外部ID",
			ValueType: valuemodel.TypeText, IsIndex: true, IsUnique: true, IsRequired: true,
			Ownership: uniqueOwnership,
		},
		projTestAttrHostname: {
			ID: projTestAttrHostname, Name: "hostname",
			ValueType: valuemodel.TypeText, IsIndex: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrTitle: {
			ID: projTestAttrTitle, Name: "title",
			ValueType: valuemodel.TypeText,
			Ownership: citypemodel.OwnershipCurated,
		},
		projTestAttrObserved: {
			ID: projTestAttrObserved, Name: "observed_note",
			ValueType: valuemodel.TypeText,
			Ownership: citypemodel.OwnershipObserved,
		},
		projTestAttrSystem: {
			ID: projTestAttrSystem, Name: "system_id",
			ValueType: valuemodel.TypeText,
			Ownership: citypemodel.OwnershipSystem,
		},
		projTestAttrPassword: {
			ID: projTestAttrPassword, Name: "secret",
			ValueType: valuemodel.TypeText, IsPassword: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrLink: {
			ID: projTestAttrLink, Name: "doc_link",
			ValueType: valuemodel.TypeText, IsLink: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrFile: {
			ID: projTestAttrFile, Name: "attachment",
			ValueType: valuemodel.TypeText, IsFile: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrComputed: {
			ID: projTestAttrComputed, Name: "computed",
			ValueType: valuemodel.TypeText, IsComputed: true, HasComputeScript: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrLegacy: {
			ID: projTestAttrLegacy, Name: "legacy",
			ValueType: valuemodel.TypeText,
			// Empty ownership is a legacy binding and must behave as curated.
			Ownership: "",
		},
		projTestAttrAliasHost: {
			ID: projTestAttrAliasHost, Name: "alias_host", Alias: "host-alias",
			ValueType: valuemodel.TypeText,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrCPU: {
			ID: projTestAttrCPU, Name: "cpu",
			ValueType: valuemodel.TypeInt, IsIndex: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrEnv: {
			ID: projTestAttrEnv, Name: "env",
			ValueType: valuemodel.TypeText, IsIndex: true, IsChoice: true,
			Choices: []Choice{
				{Value: "prod", Label: "Production"},
				{Value: "dev", Label: "Development"},
			},
			Ownership: citypemodel.OwnershipSourceOwned,
		},
		projTestAttrRequired: {
			ID: projTestAttrRequired, Name: "required_note",
			ValueType: valuemodel.TypeText, IsRequired: true,
			Ownership: citypemodel.OwnershipSourceOwned,
		},
	}
	set := &AttributeSet{
		Type:         citypemodel.CIType{Base: model.Base{ID: projTestModelID}, Name: projTestTypeDevice},
		Specs:        specs,
		ByName:       map[string]model.ID{},
		ByAlias:      map[string]model.ID{},
		UniqueAttrID: projTestAttrUnique,
		UniqueAttr:   specs[projTestAttrUnique],
		ShowAttr:     specs[projTestAttrUnique],
	}
	for id, spec := range specs {
		if spec.Name != "" {
			set.ByName[spec.Name] = id
		}
		if spec.Alias != "" {
			set.ByAlias[spec.Alias] = id
		}
	}
	return set
}

func newProjectionFixture() (*Usecase, *projectionResolverFake, *projectionRepoFake) {
	resolver := &projectionResolverFake{
		sets: map[string]*AttributeSet{
			projTestTypeDevice: projectionTestSet(citypemodel.OwnershipSourceOwned),
		},
	}
	repo := newProjectionRepoFake()
	uc := NewUsecase(nil, resolver, nil).WithProjectionRepo(repo)
	return uc, resolver, repo
}

func projectionTestObservedAt() time.Time {
	t, _ := time.Parse(time.RFC3339, projTestObservedAtString)
	return t
}

func projectionTestItem(sourceID string, values map[string]any) ProjectionItemRequest {
	return ProjectionItemRequest{
		EntityType: projTestTypeDevice,
		SourceID:   sourceID,
		ModelRef:   projTestTypeDevice,
		Values:     values,
	}
}

func projectionTestRequest(batchID string, items ...ProjectionItemRequest) ProjectionBatchRequest {
	return ProjectionBatchRequest{
		SourceSystem:   projTestSourceSystem,
		BatchID:        batchID,
		SourceRevision: projTestBatchRevision,
		ObservedAt:     projectionTestObservedAt(),
		Actor:          projTestActor,
		Items:          items,
	}
}

func TestApplyProjectionBatchValidatesRequest(t *testing.T) {
	validItem := projectionTestItem("fp_1", map[string]any{"hostname": "web-01"})

	var tooMany []ProjectionItemRequest
	for i := 0; i < MaxProjectionBatchItems+1; i++ {
		tooMany = append(tooMany, projectionTestItem(fmt.Sprintf("fp_%d", i), nil))
	}
	duplicateExplicit := []ProjectionItemRequest{
		{ItemKey: "dup", EntityType: projTestTypeDevice, SourceID: "fp_a", ModelRef: projTestTypeDevice},
		{ItemKey: "dup", EntityType: projTestTypeDevice, SourceID: "fp_b", ModelRef: projTestTypeDevice},
	}
	duplicateDerived := []ProjectionItemRequest{
		projectionTestItem("fp_a", nil),
		projectionTestItem("fp_a", nil),
	}

	cases := []struct {
		name   string
		mutate func(*ProjectionBatchRequest)
	}{
		{"empty batch_id", func(r *ProjectionBatchRequest) { r.BatchID = "" }},
		{"empty source_system", func(r *ProjectionBatchRequest) { r.SourceSystem = "" }},
		{"zero observed_at", func(r *ProjectionBatchRequest) { r.ObservedAt = time.Time{} }},
		{"empty entity_type", func(r *ProjectionBatchRequest) { r.Items[0].EntityType = "" }},
		{"empty source_id", func(r *ProjectionBatchRequest) { r.Items[0].SourceID = "" }},
		{"empty model", func(r *ProjectionBatchRequest) { r.Items[0].ModelRef = "" }},
		{"more than max items", func(r *ProjectionBatchRequest) { r.Items = tooMany }},
		{"duplicate explicit item_key", func(r *ProjectionBatchRequest) { r.Items = duplicateExplicit }},
		{"duplicate derived item_key", func(r *ProjectionBatchRequest) { r.Items = duplicateDerived }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, _, repo := newProjectionFixture()
			req := projectionTestRequest("batch-1", validItem)
			tc.mutate(&req)

			got, err := uc.ApplyProjectionBatch(context.Background(), req)
			if err == nil || !errors.Is(err, errs.ErrInvalid) {
				t.Fatalf("ApplyProjectionBatch() error = %v, want ErrInvalid", err)
			}
			if got != nil {
				t.Fatalf("result = %+v, want nil on request error", got)
			}
			if len(repo.created) != 0 || len(repo.applied) != 0 {
				t.Fatalf("repo writes = created %d applied %d, want none", len(repo.created), len(repo.applied))
			}
		})
	}
}

func TestApplyProjectionBatchBuildsCanonicalKey(t *testing.T) {
	uc, resolver, repo := newProjectionFixture()
	req := projectionTestRequest("batch-canonical", projectionTestItem("fp_123", map[string]any{
		"hostname":   "web-01",
		"host-alias": "alias-value",
	}))

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(resolver.calls) != 1 || resolver.calls[0] != projTestTypeDevice {
		t.Fatalf("resolver calls = %v, want [%s]", resolver.calls, projTestTypeDevice)
	}
	if len(repo.created) != 1 {
		t.Fatalf("CreateProjectionBatch calls = %d, want 1", len(repo.created))
	}
	state := repo.created[0]
	if state.BatchID != "batch-canonical" || state.SourceSystem != projTestSourceSystem ||
		state.SourceRevision != projTestBatchRevision || state.Actor != projTestActor || state.RequestedCount != 1 {
		t.Fatalf("batch state = %+v", state)
	}
	if len(repo.applied) != 1 {
		t.Fatalf("ApplyProjectedItem calls = %d, want 1", len(repo.applied))
	}

	write := repo.applied[0]
	wantCanonical := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_123")
	if write.CanonicalKey != wantCanonical {
		t.Fatalf("CanonicalKey = %q, want %q", write.CanonicalKey, wantCanonical)
	}
	if write.ItemKey != "device:fp_123" {
		t.Fatalf("ItemKey = %q, want derived %q", write.ItemKey, "device:fp_123")
	}
	wantValues := map[model.ID]any{
		projTestAttrUnique:    wantCanonical,
		projTestAttrHostname:  "web-01",
		projTestAttrAliasHost: "alias-value",
	}
	if !reflect.DeepEqual(write.Values, wantValues) {
		t.Fatalf("Values = %#v, want %#v", write.Values, wantValues)
	}
	if write.BatchID != "batch-canonical" || write.SourceSystem != projTestSourceSystem ||
		write.SourceEntityType != projTestTypeDevice || write.SourceID != "fp_123" ||
		write.TypeID != projTestModelID || write.UniqueAttrID != projTestAttrUnique ||
		!write.ObservedAt.Equal(req.ObservedAt) || write.DryRun {
		t.Fatalf("write = %+v", write)
	}
	if write.Audit.Origin != "projection" ||
		write.Audit.Reason != "batch batch-canonical source manager" ||
		write.Audit.ActorEmail != projTestActor {
		t.Fatalf("audit = %+v", write.Audit)
	}

	if got.BatchID != "batch-canonical" || got.SourceSystem != projTestSourceSystem ||
		got.SourceRevision != projTestBatchRevision || got.DryRun {
		t.Fatalf("result header = %+v", got)
	}
	if len(got.Items) != 1 {
		t.Fatalf("result items = %d, want 1", len(got.Items))
	}
	item := got.Items[0]
	if item.ItemKey != "device:fp_123" || item.EntityType != projTestTypeDevice ||
		item.SourceID != "fp_123" || item.Status != string(ProjectionStatusApplied) {
		t.Fatalf("item = %+v", item)
	}
	wantCounts := ProjectionCounts{Total: 1, Applied: 1}
	if got.Counts != wantCounts {
		t.Fatalf("counts = %+v, want %+v", got.Counts, wantCounts)
	}
}

func TestApplyProjectionBatchRejectsCuratedAndSensitiveAttributes(t *testing.T) {
	cases := []struct {
		name       string
		values     map[string]any
		wantReason string
	}{
		{"curated", map[string]any{"title": "x"}, ProjectionReasonAttributeNotAllowed},
		{"observed", map[string]any{"observed_note": "x"}, ProjectionReasonAttributeNotAllowed},
		{"system", map[string]any{"system_id": "x"}, ProjectionReasonAttributeNotAllowed},
		{"legacy empty ownership", map[string]any{"legacy": "x"}, ProjectionReasonAttributeNotAllowed},
		{"password", map[string]any{"secret": "hunter2"}, ProjectionReasonSensitiveAttribute},
		{"link", map[string]any{"doc_link": "https://example.test/doc"}, ProjectionReasonSensitiveAttribute},
		{"file", map[string]any{"attachment": "file.pdf"}, ProjectionReasonSensitiveAttribute},
		{"computed", map[string]any{"computed": "x"}, ProjectionReasonSensitiveAttribute},
		{"unknown", map[string]any{"missing": "x"}, ProjectionReasonUnknownAttribute},
		{"unique supplied by caller", map[string]any{"external_id": "raw-fingerprint"}, ProjectionReasonUniqueAttributeSupplied},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, _, repo := newProjectionFixture()
			req := projectionTestRequest("batch-reject", projectionTestItem("fp_1", tc.values))

			got, err := uc.ApplyProjectionBatch(context.Background(), req)
			if err != nil {
				t.Fatalf("ApplyProjectionBatch() error = %v, want item-level rejection", err)
			}
			if got == nil || len(got.Items) != 1 {
				t.Fatalf("result = %+v, want one item", got)
			}
			item := got.Items[0]
			if item.Status != string(ProjectionStatusRejected) {
				t.Fatalf("status = %q, want %q", item.Status, ProjectionStatusRejected)
			}
			if item.Reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", item.Reason, tc.wantReason)
			}
			if item.CIID != nil {
				t.Fatalf("CIID = %v, want nil", *item.CIID)
			}
			// Even an all-rejected non-dry-run batch creates its header and
			// persists the rejection so replay is immutable and auditable.
			if len(repo.created) != 1 || repo.created[0].RequestedCount != 1 {
				t.Fatalf("created = %+v, want one batch header", repo.created)
			}
			if len(repo.applied) != 0 {
				t.Fatalf("applied = %d, want 0", len(repo.applied))
			}
			if len(repo.recorded) != 1 || repo.recorded[0].Reason != tc.wantReason ||
				repo.recorded[0].Status != ProjectionStatusRejected {
				t.Fatalf("recorded = %+v, want the persisted rejection", repo.recorded)
			}
			want := ProjectionCounts{Total: 1, Rejected: 1}
			if got.Counts != want {
				t.Fatalf("counts = %+v, want %+v", got.Counts, want)
			}
		})
	}
}

func TestApplyProjectionBatchRequiresSourceOwnedUniqueAttribute(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ownership string
	}{
		{"curated unique", citypemodel.OwnershipCurated},
		{"observed unique", citypemodel.OwnershipObserved},
		{"empty unique", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &projectionResolverFake{
				sets: map[string]*AttributeSet{
					projTestTypeDevice: projectionTestSet(tc.ownership),
				},
			}
			repo := newProjectionRepoFake()
			uc := NewUsecase(nil, resolver, nil).WithProjectionRepo(repo)
			req := projectionTestRequest("batch-unique", projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}))

			got, err := uc.ApplyProjectionBatch(context.Background(), req)
			if err != nil {
				t.Fatalf("ApplyProjectionBatch() error = %v, want item-level rejection", err)
			}
			if got == nil || len(got.Items) != 1 || got.Items[0].Status != string(ProjectionStatusRejected) {
				t.Fatalf("result = %+v, want one rejected item", got)
			}
			if got.Items[0].Reason != ProjectionReasonUniqueAttributeNotAllowed {
				t.Fatalf("reason = %q, want %q", got.Items[0].Reason, ProjectionReasonUniqueAttributeNotAllowed)
			}
			if len(repo.created) != 1 || len(repo.applied) != 0 || len(repo.recorded) != 1 {
				t.Fatalf("repo writes = created %d applied %d recorded %d, want header + rejection only",
					len(repo.created), len(repo.applied), len(repo.recorded))
			}
		})
	}
}

func TestApplyProjectionBatchCachesResolutionAndRejectsUnresolvedModels(t *testing.T) {
	t.Run("caches model resolution", func(t *testing.T) {
		uc, resolver, repo := newProjectionFixture()
		req := projectionTestRequest("batch-cache",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_2", map[string]any{"hostname": "web-02"}),
		)

		if _, err := uc.ApplyProjectionBatch(context.Background(), req); err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(resolver.calls) != 1 {
			t.Fatalf("resolver calls = %v, want model resolved once", resolver.calls)
		}
		if len(repo.applied) != 2 {
			t.Fatalf("applied = %d, want 2", len(repo.applied))
		}
	})

	t.Run("missing and failing models reject only their item", func(t *testing.T) {
		resolver := &projectionResolverFake{
			sets: map[string]*AttributeSet{
				projTestTypeDevice: projectionTestSet(citypemodel.OwnershipSourceOwned),
			},
			errs: map[string]error{
				"broken": errors.New("resolver exploded"),
			},
		}
		repo := newProjectionRepoFake()
		uc := NewUsecase(nil, resolver, nil).WithProjectionRepo(repo)
		req := projectionTestRequest("batch-resolve",
			projectionTestItem("fp_ok", map[string]any{"hostname": "web-01"}),
			ProjectionItemRequest{EntityType: projTestTypeDevice, SourceID: "fp_missing", ModelRef: "ghost"},
			ProjectionItemRequest{EntityType: projTestTypeDevice, SourceID: "fp_broken", ModelRef: "broken"},
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v, want per-item rejections", err)
		}
		if len(got.Items) != 3 {
			t.Fatalf("items = %d, want 3", len(got.Items))
		}
		if got.Items[0].Status != string(ProjectionStatusApplied) {
			t.Fatalf("first item status = %q, want applied", got.Items[0].Status)
		}
		if got.Items[1].Status != string(ProjectionStatusRejected) || got.Items[1].Reason != ProjectionReasonModelNotFound {
			t.Fatalf("missing-model item = %+v", got.Items[1])
		}
		if got.Items[2].Status != string(ProjectionStatusRejected) || got.Items[2].Reason != ProjectionReasonModelResolveFailed {
			t.Fatalf("failing-model item = %+v", got.Items[2])
		}
		if len(repo.applied) != 1 {
			t.Fatalf("applied = %d, want only the valid item", len(repo.applied))
		}
		if len(repo.recorded) != 2 {
			t.Fatalf("recorded = %d, want both pre-store rejections persisted", len(repo.recorded))
		}
		if len(repo.created) != 1 || repo.created[0].RequestedCount != 3 {
			t.Fatalf("created = %+v, want one header for three items", repo.created)
		}
		want := ProjectionCounts{Total: 3, Applied: 1, Rejected: 2}
		if got.Counts != want {
			t.Fatalf("counts = %+v, want %+v", got.Counts, want)
		}
	})
}

func TestApplyProjectionBatchReplaysExistingBatch(t *testing.T) {
	t.Run("returns recorded items", func(t *testing.T) {
		uc, resolver, repo := newProjectionFixture()
		repo.batches["batch-existing"] = &ProjectionBatchState{
			BatchID: "batch-existing", SourceSystem: projTestSourceSystem,
			SourceRevision: projTestBatchRevision, Actor: "tok_old", RequestedCount: 2,
		}
		recorded := []ProjectionItemResult{
			{
				ItemKey: "device:fp_1", EntityType: projTestTypeDevice, SourceID: "fp_1",
				Status: string(ProjectionStatusApplied), Changes: []Change{},
			},
			{
				ItemKey: "device:fp_2", EntityType: projTestTypeDevice, SourceID: "fp_2",
				Status: string(ProjectionStatusConflict), Reason: ProjectionReasonCanonicalKeyExists,
				Changes: []Change{},
			},
		}
		repo.items["batch-existing"] = recorded
		req := projectionTestRequest("batch-existing",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_2", map[string]any{"hostname": "web-02"}),
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if !reflect.DeepEqual(got.Items, recorded) {
			t.Fatalf("items = %+v, want recorded %+v", got.Items, recorded)
		}
		want := ProjectionCounts{Total: 2, Applied: 1, Conflict: 1}
		if got.Counts != want {
			t.Fatalf("counts = %+v, want %+v", got.Counts, want)
		}
		if got.BatchID != "batch-existing" || got.SourceSystem != projTestSourceSystem ||
			got.SourceRevision != projTestBatchRevision || got.DryRun {
			t.Fatalf("result header = %+v", got)
		}
		if len(repo.created) != 0 || len(repo.applied) != 0 {
			t.Fatalf("repo writes = created %d applied %d, want none on replay", len(repo.created), len(repo.applied))
		}
		if len(resolver.calls) != 0 {
			t.Fatalf("resolver calls = %v, want none on replay", resolver.calls)
		}
		if len(repo.loadItemsCalls) != 1 || repo.loadItemsCalls[0] != "batch-existing" {
			t.Fatalf("LoadProjectionItems calls = %v", repo.loadItemsCalls)
		}
	})

	t.Run("source or revision mismatch conflicts", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*ProjectionBatchRequest)
		}{
			{"source mismatch", func(r *ProjectionBatchRequest) { r.SourceSystem = "other" }},
			{"revision mismatch", func(r *ProjectionBatchRequest) { r.SourceRevision = "rev-2" }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc, _, repo := newProjectionFixture()
				repo.batches["batch-existing"] = &ProjectionBatchState{
					BatchID: "batch-existing", SourceSystem: projTestSourceSystem,
					SourceRevision: projTestBatchRevision, RequestedCount: 1,
				}
				req := projectionTestRequest("batch-existing",
					projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}))
				tc.mutate(&req)

				got, err := uc.ApplyProjectionBatch(context.Background(), req)
				if err == nil || !errors.Is(err, ErrProjectionBatchConflict) || !errors.Is(err, errs.ErrConflict) {
					t.Fatalf("error = %v, want ErrProjectionBatchConflict wrapping ErrConflict", err)
				}
				if got != nil {
					t.Fatalf("result = %+v, want nil", got)
				}
				if len(repo.loadItemsCalls) != 0 || len(repo.created) != 0 || len(repo.applied) != 0 {
					t.Fatalf("repo writes/reads = loadItems %d created %d applied %d, want none",
						len(repo.loadItemsCalls), len(repo.created), len(repo.applied))
				}
			})
		}
	})
}

func TestApplyProjectionBatchCreatesBatchAndAggregatesCounts(t *testing.T) {
	uc, _, repo := newProjectionFixture()
	statuses := map[string]ProjectionItemStatus{
		"fp_a": ProjectionStatusApplied,
		"fp_b": ProjectionStatusUnchanged,
		"fp_c": ProjectionStatusConflict,
		"fp_d": ProjectionStatusRejected,
	}
	repo.applyFn = func(in ProjectedItemWrite) (*ProjectionItemResult, error) {
		status := statuses[in.SourceID]
		return &ProjectionItemResult{
			ItemKey: in.ItemKey, EntityType: in.SourceEntityType, SourceID: in.SourceID,
			Status: string(status), Changes: []Change{},
		}, nil
	}
	req := projectionTestRequest("batch-multi",
		projectionTestItem("fp_a", map[string]any{"hostname": "a"}),
		projectionTestItem("fp_b", map[string]any{"hostname": "b"}),
		projectionTestItem("fp_c", map[string]any{"hostname": "c"}),
		projectionTestItem("fp_d", map[string]any{"hostname": "d"}),
	)

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("CreateProjectionBatch calls = %d, want 1", len(repo.created))
	}
	if repo.created[0].RequestedCount != 4 || repo.created[0].BatchID != "batch-multi" {
		t.Fatalf("batch state = %+v", repo.created[0])
	}
	if len(repo.applied) != 4 {
		t.Fatalf("ApplyProjectedItem calls = %d, want 4", len(repo.applied))
	}
	for i, write := range repo.applied {
		wantSource := req.Items[i].SourceID
		if want := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, wantSource); write.SourceID != wantSource || write.CanonicalKey != want {
			t.Fatalf("write[%d] = %+v", i, write)
		}
		if write.Values[projTestAttrUnique] != write.CanonicalKey {
			t.Fatalf("write[%d] unique value = %v, want canonical key", i, write.Values[projTestAttrUnique])
		}
	}
	want := ProjectionCounts{Total: 4, Applied: 1, Unchanged: 1, Conflict: 1, Rejected: 1}
	if got.Counts != want {
		t.Fatalf("counts = %+v, want %+v", got.Counts, want)
	}
	if len(got.Items) != 4 {
		t.Fatalf("items = %d, want 4", len(got.Items))
	}
	for i, sourceID := range []string{"fp_a", "fp_b", "fp_c", "fp_d"} {
		if got.Items[i].SourceID != sourceID || got.Items[i].Status != string(statuses[sourceID]) {
			t.Fatalf("item[%d] = %+v", i, got.Items[i])
		}
	}
}

func TestApplyProjectionBatchCombinesRejectedAndAppliedItems(t *testing.T) {
	uc, _, repo := newProjectionFixture()
	req := projectionTestRequest("batch-mixed",
		projectionTestItem("fp_ok", map[string]any{"hostname": "web-01"}),
		projectionTestItem("fp_bad", map[string]any{"title": "curated"}),
	)

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(repo.created) != 1 || repo.created[0].RequestedCount != 2 {
		t.Fatalf("created = %+v", repo.created)
	}
	if len(repo.applied) != 1 || repo.applied[0].SourceID != "fp_ok" {
		t.Fatalf("applied = %+v, want only fp_ok", repo.applied)
	}
	if len(repo.recorded) != 1 || repo.recorded[0].Reason != ProjectionReasonAttributeNotAllowed {
		t.Fatalf("recorded = %+v, want the curated-attribute rejection persisted", repo.recorded)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(got.Items))
	}
	if got.Items[0].Status != string(ProjectionStatusApplied) ||
		got.Items[1].Status != string(ProjectionStatusRejected) ||
		got.Items[1].Reason != ProjectionReasonAttributeNotAllowed {
		t.Fatalf("items = %+v", got.Items)
	}
	if len(repo.items["batch-mixed"]) != 2 {
		t.Fatalf("ledger items = %d, want 2 (applied + rejected)", len(repo.items["batch-mixed"]))
	}
	want := ProjectionCounts{Total: 2, Applied: 1, Rejected: 1}
	if got.Counts != want {
		t.Fatalf("counts = %+v, want %+v", got.Counts, want)
	}
}

func TestApplyProjectionBatchPropagatesRepoErrors(t *testing.T) {
	t.Run("apply error fails the batch", func(t *testing.T) {
		uc, _, repo := newProjectionFixture()
		boom := errors.New("apply failed")
		repo.applyFn = func(in ProjectedItemWrite) (*ProjectionItemResult, error) {
			if in.SourceID == "fp_bad" {
				return nil, boom
			}
			return &ProjectionItemResult{
				ItemKey: in.ItemKey, EntityType: in.SourceEntityType, SourceID: in.SourceID,
				Status: string(ProjectionStatusApplied), Changes: []Change{},
			}, nil
		}
		req := projectionTestRequest("batch-err",
			projectionTestItem("fp_ok", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_bad", map[string]any{"hostname": "web-02"}),
		)
		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want wrapped repo error", err)
		}
		if got != nil {
			t.Fatalf("result = %+v, want nil", got)
		}
		if len(repo.applied) != 2 {
			t.Fatalf("applied calls = %d, want 2 (replay resumes idempotently)", len(repo.applied))
		}
	})

	t.Run("create batch error fails the batch", func(t *testing.T) {
		uc, _, repo := newProjectionFixture()
		boom := errors.New("create failed")
		repo.createErr = boom
		req := projectionTestRequest("batch-create-err",
			projectionTestItem("fp_ok", map[string]any{"hostname": "web-01"}))
		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want wrapped repo error", err)
		}
		if got != nil {
			t.Fatalf("result = %+v, want nil", got)
		}
		if len(repo.applied) != 0 {
			t.Fatalf("applied = %d, want none after batch create error", len(repo.applied))
		}
	})
}

func TestApplyProjectionBatchDryRunDoesNotCreateBatch(t *testing.T) {
	uc, _, repo := newProjectionFixture()
	repo.applyFn = func(in ProjectedItemWrite) (*ProjectionItemResult, error) {
		if !in.DryRun {
			t.Errorf("ApplyProjectedItem DryRun = false, want true")
		}
		return &ProjectionItemResult{
			ItemKey: in.ItemKey, EntityType: in.SourceEntityType, SourceID: in.SourceID,
			Status: string(ProjectionStatusApplied), Changes: []Change{},
		}, nil
	}
	req := projectionTestRequest("batch-dry", projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}))
	req.DryRun = true

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(repo.created) != 0 {
		t.Fatalf("CreateProjectionBatch calls = %d, want 0 on dry-run", len(repo.created))
	}
	if len(repo.loadBatchCalls) != 0 {
		t.Fatalf("LoadProjectionBatch calls = %v, want none on dry-run", repo.loadBatchCalls)
	}
	if len(repo.applied) != 1 || !repo.applied[0].DryRun {
		t.Fatalf("applied = %+v, want one DryRun write", repo.applied)
	}
	if want := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1"); repo.applied[0].CanonicalKey != want {
		t.Fatalf("CanonicalKey = %q", repo.applied[0].CanonicalKey)
	}
	if !got.DryRun || got.BatchID != "batch-dry" {
		t.Fatalf("result = %+v", got)
	}
	want := ProjectionCounts{Total: 1, Applied: 1}
	if got.Counts != want {
		t.Fatalf("counts = %+v, want %+v", got.Counts, want)
	}
}

func TestProjectionCanonicalKeyIsDeterministicUUIDv5(t *testing.T) {
	key := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1")
	if key != projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1") {
		t.Fatal("canonical key is not deterministic")
	}
	parsed, err := uuid.Parse(key)
	if err != nil || len(key) != 36 || key != strings.ToLower(key) || parsed.Version() != 5 {
		t.Fatalf("canonical key = %q (err=%v), want lowercase UUIDv5", key, err)
	}
	if legacy := projectionLegacyCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1"); legacy != "manager:device:fp_1" {
		t.Fatalf("legacy canonical key = %q", legacy)
	}
	// A long source id no longer changes canonical key width; the UUIDv5 stays 36 chars.
	longID := strings.Repeat("x", valuemodel.MaxIndexedTextLen)
	if got := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, longID); len(got) != 36 {
		t.Fatalf("long source canonical key = %q", got)
	}
}

func TestApplyProjectionBatchMirrorsLegacyExternalIDWithUUIDUniqueKey(t *testing.T) {
	set := projectionTestSet(citypemodel.OwnershipSourceOwned)
	uniqueID := projTestAttrUnique
	set.Specs[uniqueID] = AttributeSpec{
		ID: uniqueID, Name: "uuid", Alias: "UUID",
		ValueType: valuemodel.TypeText, IsIndex: true, IsUnique: true, IsRequired: true,
		Ownership: citypemodel.OwnershipSourceOwned,
	}
	externalID := model.ID(15)
	set.Specs[externalID] = AttributeSpec{
		ID: externalID, Name: "external_id", Alias: "外部 ID",
		ValueType: valuemodel.TypeText, IsIndex: true, Ownership: citypemodel.OwnershipSourceOwned,
	}
	set.ByName["uuid"] = uniqueID
	set.ByName["external_id"] = externalID
	set.UniqueAttr = set.Specs[uniqueID]
	resolver := &projectionResolverFake{sets: map[string]*AttributeSet{projTestTypeDevice: set}}
	repo := newProjectionRepoFake()
	uc := NewUsecase(nil, resolver, nil).WithProjectionRepo(repo)

	req := projectionTestRequest("batch-uuid", projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}))
	if _, err := uc.ApplyProjectionBatch(context.Background(), req); err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(repo.applied) != 1 {
		t.Fatalf("applied = %d, want 1", len(repo.applied))
	}
	write := repo.applied[0]
	wantUUID := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1")
	if write.UniqueAttrID != uniqueID || write.CanonicalKey != wantUUID {
		t.Fatalf("write identity = %+v", write)
	}
	if write.Values[uniqueID] != wantUUID {
		t.Fatalf("uuid value = %v, want %q", write.Values[uniqueID], wantUUID)
	}
	if write.Values[externalID] != "manager:device:fp_1" {
		t.Fatalf("external_id value = %v, want legacy key", write.Values[externalID])
	}

	// An explicit external_id mapping wins over the compatibility mirror.
	repo.applied = nil
	req = projectionTestRequest("batch-uuid-external", projectionTestItem("fp_1", map[string]any{
		"hostname": "web-01", "external_id": "mapped-external",
	}))
	if _, err := uc.ApplyProjectionBatch(context.Background(), req); err != nil {
		t.Fatalf("ApplyProjectionBatch explicit external_id error = %v", err)
	}
	if got := repo.applied[0].Values[externalID]; got != "mapped-external" {
		t.Fatalf("explicit external_id = %v, want mapped-external", got)
	}
}

func TestApplyProjectionBatchRequiresProjectionRepo(t *testing.T) {
	resolver := &projectionResolverFake{
		sets: map[string]*AttributeSet{
			projTestTypeDevice: projectionTestSet(citypemodel.OwnershipSourceOwned),
		},
	}
	uc := NewUsecase(nil, resolver, nil)
	got, err := uc.ApplyProjectionBatch(context.Background(),
		projectionTestRequest("batch-unwired", projectionTestItem("fp_1", map[string]any{"hostname": "web-01"})))
	if !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("error = %v, want ErrNotWiredYet", err)
	}
	if got != nil {
		t.Fatalf("result = %+v, want nil", got)
	}
}

func TestApplyProjectionBatchPropagatesContextCancellationDuringResolution(t *testing.T) {
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	expiredDeadline := time.Now().Add(-time.Second)
	expiredCtx, cancelExpired := context.WithDeadline(context.Background(), expiredDeadline)
	defer cancelExpired()

	cases := []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceledCtx, context.Canceled},
		{"deadline exceeded", expiredCtx, context.DeadlineExceeded},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &projectionResolverFake{
				resolveFn: func(ctx context.Context, _ string) (*AttributeSet, error) {
					return nil, ctx.Err()
				},
			}
			repo := newProjectionRepoFake()
			uc := NewUsecase(nil, resolver, nil).WithProjectionRepo(repo)
			req := projectionTestRequest("batch-canceled",
				projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}))

			got, err := uc.ApplyProjectionBatch(tc.ctx, req)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if got != nil {
				t.Fatalf("result = %+v, want nil on context error", got)
			}
			if len(repo.created) != 0 || len(repo.applied) != 0 {
				t.Fatalf("repo writes = created %d applied %d, want none", len(repo.created), len(repo.applied))
			}
		})
	}
}

func TestApplyProjectionBatchEnforcesSchemaWidths(t *testing.T) {
	t.Run("exact schema widths are accepted", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*ProjectionBatchRequest)
			check  func(*testing.T, *ProjectionBatchRequest, *ProjectionBatchResult, *projectionRepoFake)
		}{
			{
				name:   "batch_id 128",
				mutate: func(r *ProjectionBatchRequest) { r.BatchID = strings.Repeat("b", 128) },
				check: func(t *testing.T, req *ProjectionBatchRequest, got *ProjectionBatchResult, repo *projectionRepoFake) {
					if got.BatchID != req.BatchID || len(repo.created[0].BatchID) != 128 {
						t.Fatalf("batch_id = %q / %q", got.BatchID, repo.created[0].BatchID)
					}
				},
			},
			{
				name:   "source_system 64",
				mutate: func(r *ProjectionBatchRequest) { r.SourceSystem = strings.Repeat("s", 64) },
				check: func(t *testing.T, req *ProjectionBatchRequest, _ *ProjectionBatchResult, repo *projectionRepoFake) {
					if repo.created[0].SourceSystem != req.SourceSystem ||
						repo.applied[0].CanonicalKey != projectionCanonicalKey(req.SourceSystem, req.Items[0].EntityType, req.Items[0].SourceID) {
						t.Fatalf("source_system = %q / canonical %q", repo.created[0].SourceSystem, repo.applied[0].CanonicalKey)
					}
				},
			},
			{
				name:   "source_revision 128",
				mutate: func(r *ProjectionBatchRequest) { r.SourceRevision = strings.Repeat("r", 128) },
				check: func(t *testing.T, req *ProjectionBatchRequest, got *ProjectionBatchResult, _ *projectionRepoFake) {
					if got.SourceRevision != req.SourceRevision || len(got.SourceRevision) != 128 {
						t.Fatalf("source_revision = %q", got.SourceRevision)
					}
				},
			},
			{
				name:   "actor 128",
				mutate: func(r *ProjectionBatchRequest) { r.Actor = strings.Repeat("a", 128) },
				check: func(t *testing.T, req *ProjectionBatchRequest, _ *ProjectionBatchResult, repo *projectionRepoFake) {
					if repo.created[0].Actor != req.Actor || repo.applied[0].Audit.ActorEmail != req.Actor {
						t.Fatalf("actor = %q / audit %q", repo.created[0].Actor, repo.applied[0].Audit.ActorEmail)
					}
				},
			},
			{
				name:   "entity_type 32",
				mutate: func(r *ProjectionBatchRequest) { r.Items[0].EntityType = strings.Repeat("e", 32) },
				check: func(t *testing.T, req *ProjectionBatchRequest, got *ProjectionBatchResult, repo *projectionRepoFake) {
					if repo.applied[0].SourceEntityType != req.Items[0].EntityType ||
						got.Items[0].EntityType != req.Items[0].EntityType {
						t.Fatalf("entity_type = %q / %q", repo.applied[0].SourceEntityType, got.Items[0].EntityType)
					}
				},
			},
			{
				name:   "item_key 191",
				mutate: func(r *ProjectionBatchRequest) { r.Items[0].ItemKey = strings.Repeat("k", 191) },
				check: func(t *testing.T, req *ProjectionBatchRequest, got *ProjectionBatchResult, _ *projectionRepoFake) {
					if got.Items[0].ItemKey != req.Items[0].ItemKey || len(got.Items[0].ItemKey) != 191 {
						t.Fatalf("item_key = %q", got.Items[0].ItemKey)
					}
				},
			},
			{
				name: "source_id 128 yields UUIDv5 canonical key",
				mutate: func(r *ProjectionBatchRequest) {
					r.Items[0].SourceID = strings.Repeat("x", projectionSourceIDMaxLen)
				},
				check: func(t *testing.T, req *ProjectionBatchRequest, got *ProjectionBatchResult, repo *projectionRepoFake) {
					want := projectionCanonicalKey(req.SourceSystem, req.Items[0].EntityType, req.Items[0].SourceID)
					if len(want) != 36 || repo.applied[0].CanonicalKey != want || got.Items[0].SourceID != req.Items[0].SourceID {
						t.Fatalf("canonical key = %q (len %d), want %q", repo.applied[0].CanonicalKey, len(repo.applied[0].CanonicalKey), want)
					}
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc, _, repo := newProjectionFixture()
				req := projectionTestRequest("batch-width-ok", projectionTestItem("fp_1", nil))
				tc.mutate(&req)
				got, err := uc.ApplyProjectionBatch(context.Background(), req)
				if err != nil {
					t.Fatalf("ApplyProjectionBatch() error = %v", err)
				}
				if len(repo.created) != 1 || len(repo.applied) != 1 {
					t.Fatalf("repo writes = created %d applied %d, want 1 each", len(repo.created), len(repo.applied))
				}
				tc.check(t, &req, got, repo)
			})
		}
	})

	t.Run("values above schema widths are rejected with the field name", func(t *testing.T) {
		cases := []struct {
			name      string
			mutate    func(*ProjectionBatchRequest)
			wantField string
		}{
			{"batch_id 129", func(r *ProjectionBatchRequest) { r.BatchID = strings.Repeat("b", 129) }, "batch_id"},
			{"source_system 65", func(r *ProjectionBatchRequest) { r.SourceSystem = strings.Repeat("s", 65) }, "source_system"},
			{"source_revision 129", func(r *ProjectionBatchRequest) { r.SourceRevision = strings.Repeat("r", 129) }, "source_revision"},
			{"actor 129", func(r *ProjectionBatchRequest) { r.Actor = strings.Repeat("a", 129) }, "actor"},
			{"entity_type 33", func(r *ProjectionBatchRequest) { r.Items[0].EntityType = strings.Repeat("e", 33) }, "entity_type"},
			{"source_id 129", func(r *ProjectionBatchRequest) { r.Items[0].SourceID = strings.Repeat("i", 129) }, "source_id"},
			{"item_key 192", func(r *ProjectionBatchRequest) { r.Items[0].ItemKey = strings.Repeat("k", 192) }, "item_key"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc, _, repo := newProjectionFixture()
				req := projectionTestRequest("batch-width-bad", projectionTestItem("fp_1", nil))
				tc.mutate(&req)
				got, err := uc.ApplyProjectionBatch(context.Background(), req)
				if err == nil || !errors.Is(err, errs.ErrInvalid) {
					t.Fatalf("error = %v, want ErrInvalid", err)
				}
				if got != nil {
					t.Fatalf("result = %+v, want nil", got)
				}
				if !strings.Contains(err.Error(), tc.wantField) {
					t.Fatalf("error = %q, want field %q named", err, tc.wantField)
				}
				if len(repo.created) != 0 || len(repo.applied) != 0 || len(repo.recorded) != 0 {
					t.Fatalf("repo writes = created %d applied %d recorded %d, want none",
						len(repo.created), len(repo.applied), len(repo.recorded))
				}
			})
		}
	})
}

func TestApplyProjectionBatchTrimsBatchAndItemIdentifiers(t *testing.T) {
	uc, _, repo := newProjectionFixture()
	req := projectionTestRequest(" batch-trim ", projectionTestItem(" f", nil))
	req.SourceSystem = " manager "
	req.SourceRevision = " rev-trim "
	req.Actor = " tok_trim "
	req.Items[0].EntityType = " device "
	req.Items[0].SourceID = " fp_1 "
	req.Items[0].ModelRef = " device "
	req.Items[0].ItemKey = " custom-key "

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(repo.created) != 1 {
		t.Fatalf("created = %d, want 1", len(repo.created))
	}
	state := repo.created[0]
	if state.BatchID != "batch-trim" || state.SourceSystem != "manager" ||
		state.SourceRevision != "rev-trim" || state.Actor != "tok_trim" {
		t.Fatalf("batch state = %+v, want trimmed identifiers", state)
	}
	if len(state.ItemRefs) != 1 || state.ItemRefs[0] != (ProjectionBatchItemRef{
		ItemKey: "custom-key", EntityType: "device", SourceID: "fp_1",
	}) {
		t.Fatalf("item refs = %+v, want trimmed manifest", state.ItemRefs)
	}
	if len(repo.applied) != 1 {
		t.Fatalf("applied = %d, want 1", len(repo.applied))
	}
	write := repo.applied[0]
	if write.CanonicalKey != projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, "fp_1") || write.ItemKey != "custom-key" ||
		write.SourceID != "fp_1" || write.SourceEntityType != "device" {
		t.Fatalf("write = %+v, want trimmed identity", write)
	}
	if got.BatchID != "batch-trim" || got.SourceSystem != "manager" ||
		got.SourceRevision != "rev-trim" || got.Items[0].ItemKey != "custom-key" ||
		got.Items[0].EntityType != "device" || got.Items[0].SourceID != "fp_1" {
		t.Fatalf("result = %+v, want trimmed header and item", got)
	}
}

func TestApplyProjectionBatchValidatesItemValues(t *testing.T) {
	cases := []struct {
		name       string
		values     map[string]any
		wantReason string
	}{
		{"invalid int", map[string]any{"cpu": "abc"}, ProjectionReasonInvalidValue},
		{"invalid choice", map[string]any{"env": "staging"}, ProjectionReasonInvalidValue},
		{"required required-field empty", map[string]any{"required_note": ""}, ProjectionReasonRequiredAttributeEmpty},
		{"required field nil", map[string]any{"required_note": nil}, ProjectionReasonRequiredAttributeEmpty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uc, _, repo := newProjectionFixture()
			req := projectionTestRequest("batch-value-invalid", projectionTestItem("fp_1", tc.values))
			got, err := uc.ApplyProjectionBatch(context.Background(), req)
			if err != nil {
				t.Fatalf("ApplyProjectionBatch() error = %v, want per-item rejection", err)
			}
			if len(got.Items) != 1 || got.Items[0].Status != string(ProjectionStatusRejected) ||
				got.Items[0].Reason != tc.wantReason {
				t.Fatalf("items = %+v, want one rejected item with reason %q", got.Items, tc.wantReason)
			}
			if len(repo.created) != 1 || len(repo.applied) != 0 || len(repo.recorded) != 1 {
				t.Fatalf("repo writes = created %d applied %d recorded %d, want header + rejection",
					len(repo.created), len(repo.applied), len(repo.recorded))
			}
			if got.Counts != (ProjectionCounts{Total: 1, Rejected: 1}) {
				t.Fatalf("counts = %+v", got.Counts)
			}
		})
	}

	t.Run("valid typed and choice values are accepted", func(t *testing.T) {
		uc, _, repo := newProjectionFixture()
		req := projectionTestRequest("batch-value-valid", projectionTestItem("fp_1", map[string]any{
			"cpu": "4", "env": "prod", "required_note": "ok",
		}))
		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(got.Items) != 1 || got.Items[0].Status != string(ProjectionStatusApplied) {
			t.Fatalf("items = %+v, want applied", got.Items)
		}
		if len(repo.created) != 1 || len(repo.applied) != 1 || len(repo.recorded) != 0 {
			t.Fatalf("repo writes = created %d applied %d recorded %d", len(repo.created), len(repo.applied), len(repo.recorded))
		}
	})

	t.Run("create-only required presence is decided by the store", func(t *testing.T) {
		set := projectionTestSet(citypemodel.OwnershipSourceOwned)
		values := map[model.ID]any{projTestAttrUnique: "manager:device:fp_1"}
		if reason := ProjectionValueRejectionReason(set.Specs, set.Type.ID, values, true); reason != ProjectionReasonRequiredAttributeMissing {
			t.Fatalf("create reason = %q, want %q", reason, ProjectionReasonRequiredAttributeMissing)
		}
		if reason := ProjectionValueRejectionReason(set.Specs, set.Type.ID, values, false); reason != "" {
			t.Fatalf("update reason = %q, want empty (required presence is create-only)", reason)
		}
	})
}

func TestApplyProjectionBatchDryRunDoesNotRecordRejections(t *testing.T) {
	uc, _, repo := newProjectionFixture()
	req := projectionTestRequest("batch-dry-reject",
		projectionTestItem("fp_1", map[string]any{"title": "curated"}))
	req.DryRun = true

	got, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Status != string(ProjectionStatusRejected) ||
		got.Items[0].Reason != ProjectionReasonAttributeNotAllowed {
		t.Fatalf("items = %+v", got.Items)
	}
	if len(repo.created) != 0 || len(repo.applied) != 0 || len(repo.recorded) != 0 || len(repo.loadBatchCalls) != 0 {
		t.Fatalf("dry-run writes = created %d applied %d recorded %d loadBatch %d, want none",
			len(repo.created), len(repo.applied), len(repo.recorded), len(repo.loadBatchCalls))
	}
}

func projectionTestRefs(sourceIDs ...string) []ProjectionBatchItemRef {
	refs := make([]ProjectionBatchItemRef, len(sourceIDs))
	for i, sourceID := range sourceIDs {
		refs[i] = ProjectionBatchItemRef{
			ItemKey:    projTestTypeDevice + ":" + sourceID,
			EntityType: projTestTypeDevice,
			SourceID:   sourceID,
		}
	}
	return refs
}

func TestApplyProjectionBatchReplaysRecordedRejections(t *testing.T) {
	uc, resolver, repo := newProjectionFixture()
	req := projectionTestRequest("batch-mixed-replay",
		projectionTestItem("fp_ok", map[string]any{"hostname": "web-01"}),
		projectionTestItem("fp_bad", map[string]any{"title": "curated"}),
	)

	first, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("first ApplyProjectionBatch() error = %v", err)
	}
	if len(first.Items) != 2 || first.Counts != (ProjectionCounts{Total: 2, Applied: 1, Rejected: 1}) {
		t.Fatalf("first result = %+v", first)
	}
	if len(repo.created) != 1 || len(repo.applied) != 1 || len(repo.recorded) != 1 {
		t.Fatalf("first writes = created %d applied %d recorded %d", len(repo.created), len(repo.applied), len(repo.recorded))
	}
	if len(repo.items["batch-mixed-replay"]) != 2 {
		t.Fatalf("ledger items = %d, want 2", len(repo.items["batch-mixed-replay"]))
	}
	resolverCalls := len(resolver.calls)
	loadCalls := len(repo.loadItemsCalls)

	second, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("replay ApplyProjectionBatch() error = %v", err)
	}
	if !reflect.DeepEqual(second.Items, first.Items) {
		t.Fatalf("replayed items = %+v, want original %+v", second.Items, first.Items)
	}
	if second.Counts != first.Counts {
		t.Fatalf("replayed counts = %+v, want %+v", second.Counts, first.Counts)
	}
	if len(repo.created) != 1 || len(repo.applied) != 1 || len(repo.recorded) != 1 {
		t.Fatalf("replay writes = created %d applied %d recorded %d, want unchanged",
			len(repo.created), len(repo.applied), len(repo.recorded))
	}
	if len(resolver.calls) != resolverCalls {
		t.Fatalf("resolver calls = %v, want no re-resolution on replay", resolver.calls)
	}
	if len(repo.loadItemsCalls) != loadCalls+1 {
		t.Fatalf("LoadProjectionItems calls = %d, want %d", len(repo.loadItemsCalls), loadCalls+1)
	}
	if len(repo.items["batch-mixed-replay"]) != 2 {
		t.Fatalf("ledger items after replay = %d, want 2", len(repo.items["batch-mixed-replay"]))
	}
}

func TestApplyProjectionBatchReplaysAllRejectedWithoutReevaluating(t *testing.T) {
	uc, resolver, repo := newProjectionFixture()
	req := projectionTestRequest("batch-all-rejected",
		projectionTestItem("fp_bad", map[string]any{"title": "curated"}))

	first, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("first ApplyProjectionBatch() error = %v", err)
	}
	if len(first.Items) != 1 || first.Items[0].Status != string(ProjectionStatusRejected) ||
		first.Items[0].Reason != ProjectionReasonAttributeNotAllowed {
		t.Fatalf("first result = %+v", first)
	}
	if len(repo.created) != 1 || len(repo.applied) != 0 || len(repo.recorded) != 1 {
		t.Fatalf("first writes = created %d applied %d recorded %d, want header + rejection",
			len(repo.created), len(repo.applied), len(repo.recorded))
	}

	// If the model configuration changes so the same payload would now pass,
	// the recorded batch must still replay its original rejection and not write.
	updated := projectionTestSet(citypemodel.OwnershipSourceOwned)
	title := updated.Specs[projTestAttrTitle]
	title.Ownership = citypemodel.OwnershipSourceOwned
	updated.Specs[projTestAttrTitle] = title
	resolver.sets[projTestTypeDevice] = updated
	resolverCalls := len(resolver.calls)

	second, err := uc.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("replay ApplyProjectionBatch() error = %v", err)
	}
	if !reflect.DeepEqual(second.Items, first.Items) || second.Counts != first.Counts {
		t.Fatalf("replayed result = %+v, want original %+v", second, first)
	}
	if len(resolver.calls) != resolverCalls {
		t.Fatalf("resolver calls = %v, want none on replay", resolver.calls)
	}
	if len(repo.created) != 1 || len(repo.applied) != 0 || len(repo.recorded) != 1 {
		t.Fatalf("replay writes = created %d applied %d recorded %d, want unchanged",
			len(repo.created), len(repo.applied), len(repo.recorded))
	}
}

func TestApplyProjectionBatchResumesIncompleteBatchFromManifest(t *testing.T) {
	seedIncomplete := func(t *testing.T) (*Usecase, *projectionResolverFake, *projectionRepoFake, ProjectionItemResult) {
		t.Helper()
		uc, resolver, repo := newProjectionFixture()
		repo.batches["batch-resume"] = &ProjectionBatchState{
			BatchID:        "batch-resume",
			SourceSystem:   projTestSourceSystem,
			SourceRevision: projTestBatchRevision,
			Actor:          projTestActor,
			RequestedCount: 2,
			ItemRefs:       projectionTestRefs("fp_1", "fp_2"),
		}
		recorded := ProjectionItemResult{
			ItemKey:    "device:fp_1",
			EntityType: projTestTypeDevice,
			SourceID:   "fp_1",
			Status:     string(ProjectionStatusApplied),
			Changes:    []Change{{AttrID: projTestAttrHostname, New: "web-01"}},
		}
		repo.items["batch-resume"] = []ProjectionItemResult{recorded}
		return uc, resolver, repo, recorded
	}

	t.Run("resumes when the first item failed before any ledger row", func(t *testing.T) {
		uc, resolver, repo := newProjectionFixture()
		repo.batches["batch-resume"] = &ProjectionBatchState{
			BatchID:        "batch-resume",
			SourceSystem:   projTestSourceSystem,
			SourceRevision: projTestBatchRevision,
			Actor:          projTestActor,
			RequestedCount: 2,
			ItemRefs:       projectionTestRefs("fp_1", "fp_2"),
		}
		req := projectionTestRequest("batch-resume",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_2", map[string]any{"hostname": "web-02"}),
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(repo.created) != 0 {
			t.Fatalf("CreateProjectionBatch calls = %d, want 0 on resume", len(repo.created))
		}
		if len(repo.applied) != 2 || repo.applied[0].SourceID != "fp_1" || repo.applied[1].SourceID != "fp_2" {
			t.Fatalf("applied = %+v, want both items in manifest order", repo.applied)
		}
		if len(resolver.calls) != 1 {
			t.Fatalf("resolver calls = %v, want one cached resolution", resolver.calls)
		}
		if len(got.Items) != 2 || got.Items[0].SourceID != "fp_1" || got.Items[1].SourceID != "fp_2" {
			t.Fatalf("items = %+v, want both missing items applied in order", got.Items)
		}
		if got.Counts != (ProjectionCounts{Total: 2, Applied: 2}) {
			t.Fatalf("counts = %+v", got.Counts)
		}
	})

	t.Run("resumes only the missing item keys", func(t *testing.T) {
		uc, resolver, repo, recorded := seedIncomplete(t)
		req := projectionTestRequest("batch-resume",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_2", map[string]any{"hostname": "web-02"}),
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(repo.created) != 0 {
			t.Fatalf("CreateProjectionBatch calls = %d, want 0 on resume", len(repo.created))
		}
		if len(repo.applied) != 1 || repo.applied[0].SourceID != "fp_2" {
			t.Fatalf("applied = %+v, want only the missing fp_2", repo.applied)
		}
		if len(resolver.calls) != 1 {
			t.Fatalf("resolver calls = %v, want only pending resolution", resolver.calls)
		}
		if len(got.Items) != 2 || !reflect.DeepEqual(got.Items[0], recorded) || got.Items[1].SourceID != "fp_2" {
			t.Fatalf("items = %+v, want recorded fp_1 then resumed fp_2", got.Items)
		}
		if got.Counts != (ProjectionCounts{Total: 2, Applied: 2}) {
			t.Fatalf("counts = %+v", got.Counts)
		}
	})

	t.Run("rejects a changed missing item", func(t *testing.T) {
		uc, resolver, repo, _ := seedIncomplete(t)
		req := projectionTestRequest("batch-resume",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_3", map[string]any{"hostname": "web-03"}),
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err == nil || !errors.Is(err, ErrProjectionBatchConflict) || !errors.Is(err, errs.ErrConflict) {
			t.Fatalf("error = %v, want ErrProjectionBatchConflict wrapping ErrConflict", err)
		}
		if got != nil {
			t.Fatalf("result = %+v, want nil", got)
		}
		if len(resolver.calls) != 0 || len(repo.applied) != 0 || len(repo.recorded) != 0 || len(repo.created) != 0 {
			t.Fatalf("repo work = resolver %d applied %d recorded %d created %d, want none",
				len(resolver.calls), len(repo.applied), len(repo.recorded), len(repo.created))
		}
	})

	t.Run("rejects an incomplete replay without items", func(t *testing.T) {
		uc, resolver, repo, _ := seedIncomplete(t)
		req := projectionTestRequest("batch-resume")

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err == nil || !errors.Is(err, ErrProjectionBatchConflict) {
			t.Fatalf("error = %v, want ErrProjectionBatchConflict", err)
		}
		if got != nil {
			t.Fatalf("result = %+v, want nil", got)
		}
		if len(resolver.calls) != 0 || len(repo.applied) != 0 || len(repo.recorded) != 0 {
			t.Fatalf("repo work = resolver %d applied %d recorded %d, want none",
				len(resolver.calls), len(repo.applied), len(repo.recorded))
		}
	})

	t.Run("reconstructs original order from the manifest", func(t *testing.T) {
		uc, resolver, repo := newProjectionFixture()
		repo.batches["batch-resume"] = &ProjectionBatchState{
			BatchID: "batch-resume", SourceSystem: projTestSourceSystem,
			SourceRevision: projTestBatchRevision, Actor: projTestActor,
			RequestedCount: 2, ItemRefs: projectionTestRefs("fp_1", "fp_2"),
		}
		first := ProjectionItemResult{
			ItemKey: "device:fp_1", EntityType: projTestTypeDevice, SourceID: "fp_1",
			Status: string(ProjectionStatusApplied), Changes: []Change{},
		}
		second := ProjectionItemResult{
			ItemKey: "device:fp_2", EntityType: projTestTypeDevice, SourceID: "fp_2",
			Status: string(ProjectionStatusConflict), Reason: ProjectionReasonCanonicalKeyExists,
			Changes: []Change{},
		}
		repo.items["batch-resume"] = []ProjectionItemResult{second, first}
		req := projectionTestRequest("batch-resume",
			projectionTestItem("fp_1", map[string]any{"hostname": "web-01"}),
			projectionTestItem("fp_2", map[string]any{"hostname": "web-02"}),
		)

		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(got.Items) != 2 || !reflect.DeepEqual(got.Items[0], first) || !reflect.DeepEqual(got.Items[1], second) {
			t.Fatalf("items = %+v, want manifest order [fp_1 fp_2]", got.Items)
		}
		if got.Counts != (ProjectionCounts{Total: 2, Applied: 1, Conflict: 1}) {
			t.Fatalf("counts = %+v", got.Counts)
		}
		if len(resolver.calls) != 0 || len(repo.applied) != 0 || len(repo.recorded) != 0 {
			t.Fatalf("complete replay work = resolver %d applied %d recorded %d, want none",
				len(resolver.calls), len(repo.applied), len(repo.recorded))
		}
	})
}

func TestValidateProjectionManifestSize(t *testing.T) {
	maxRefs := make([]ProjectionBatchItemRef, MaxProjectionBatchItems)
	for i := range maxRefs {
		maxRefs[i] = ProjectionBatchItemRef{
			ItemKey:    fmt.Sprintf("%0191d", i),
			EntityType: strings.Repeat("e", 32),
			SourceID:   strings.Repeat("s", 128),
		}
	}
	if err := validateProjectionManifestSize(maxRefs); err != nil {
		t.Fatalf("max bounded manifest rejected: %v", err)
	}
	oversized := []ProjectionBatchItemRef{{
		ItemKey:    strings.Repeat("k", MaxProjectionManifestBytes+1),
		EntityType: "device",
		SourceID:   "fp_1",
	}}
	if err := validateProjectionManifestSize(oversized); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("oversized manifest error = %v, want ErrInvalid", err)
	}
}

func (r *projectionRepoFake) QueryProjectionStatuses(_ context.Context, _ string, _ []ProjectionStatusQuery) ([]ProjectionStatus, error) {
	if r.statusErr != nil {
		return nil, r.statusErr
	}
	return r.statuses, nil
}
