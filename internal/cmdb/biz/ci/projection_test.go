package ci

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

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
	loadBatchCalls []string
	loadItemsCalls []string
	applyFn        func(ProjectedItemWrite) (*ProjectionItemResult, error)
	loadBatchErr   error
	loadItemsErr   error
	createErr      error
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
		return r.applyFn(in)
	}
	return &ProjectionItemResult{
		ItemKey:    in.ItemKey,
		EntityType: in.SourceEntityType,
		SourceID:   in.SourceID,
		Status:     string(ProjectionStatusApplied),
		Changes:    []Change{},
	}, nil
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
	if write.CanonicalKey != "manager:device:fp_123" {
		t.Fatalf("CanonicalKey = %q, want %q", write.CanonicalKey, "manager:device:fp_123")
	}
	if write.ItemKey != "device:fp_123" {
		t.Fatalf("ItemKey = %q, want derived %q", write.ItemKey, "device:fp_123")
	}
	wantValues := map[model.ID]any{
		projTestAttrUnique:    "manager:device:fp_123",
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
		name   string
		values map[string]any
	}{
		{"curated", map[string]any{"title": "x"}},
		{"observed", map[string]any{"observed_note": "x"}},
		{"system", map[string]any{"system_id": "x"}},
		{"legacy empty ownership", map[string]any{"legacy": "x"}},
		{"password", map[string]any{"secret": "hunter2"}},
		{"link", map[string]any{"doc_link": "https://example.test/doc"}},
		{"file", map[string]any{"attachment": "file.pdf"}},
		{"computed", map[string]any{"computed": "x"}},
		{"unknown", map[string]any{"missing": "x"}},
		{"unique supplied by caller", map[string]any{"external_id": "raw-fingerprint"}},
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
			if item.Reason == "" {
				t.Fatal("rejected item has empty reason")
			}
			if item.CIID != nil {
				t.Fatalf("CIID = %v, want nil", *item.CIID)
			}
			if len(repo.created) != 0 || len(repo.applied) != 0 {
				t.Fatalf("repo writes = created %d applied %d, want none", len(repo.created), len(repo.applied))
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
			if got.Items[0].Reason == "" {
				t.Fatal("rejected item has empty reason")
			}
			if len(repo.created) != 0 || len(repo.applied) != 0 {
				t.Fatalf("repo writes = created %d applied %d, want none", len(repo.created), len(repo.applied))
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
		if write.SourceID != wantSource || write.CanonicalKey != projTestSourceSystem+":"+projTestTypeDevice+":"+wantSource {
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
	if len(got.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(got.Items))
	}
	if got.Items[0].Status != string(ProjectionStatusApplied) ||
		got.Items[1].Status != string(ProjectionStatusRejected) {
		t.Fatalf("items = %+v", got.Items)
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
	if repo.applied[0].CanonicalKey != "manager:device:fp_1" {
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

func TestApplyProjectionBatchCanonicalKeyLengthLimit(t *testing.T) {
	prefix := projTestSourceSystem + ":" + projTestTypeDevice + ":"
	exactID := strings.Repeat("x", valuemodel.MaxIndexedTextLen-len(prefix))
	tooLongID := strings.Repeat("y", valuemodel.MaxIndexedTextLen-len(prefix)+1)

	if got := projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, exactID); len(got) != valuemodel.MaxIndexedTextLen {
		t.Fatalf("canonical key length = %d, want %d", len(got), valuemodel.MaxIndexedTextLen)
	}

	t.Run("length 128 is accepted unmodified", func(t *testing.T) {
		uc, _, repo := newProjectionFixture()
		req := projectionTestRequest("batch-128", projectionTestItem(exactID, map[string]any{"hostname": "web-01"}))
		if _, err := uc.ApplyProjectionBatch(context.Background(), req); err != nil {
			t.Fatalf("ApplyProjectionBatch() error = %v", err)
		}
		if len(repo.applied) != 1 || repo.applied[0].CanonicalKey != projectionCanonicalKey(projTestSourceSystem, projTestTypeDevice, exactID) {
			t.Fatalf("applied = %+v", repo.applied)
		}
	})

	t.Run("length above 128 is rejected", func(t *testing.T) {
		uc, _, repo := newProjectionFixture()
		req := projectionTestRequest("batch-129", projectionTestItem(tooLongID, map[string]any{"hostname": "web-01"}))
		got, err := uc.ApplyProjectionBatch(context.Background(), req)
		if err == nil || !errors.Is(err, errs.ErrInvalid) {
			t.Fatalf("error = %v, want ErrInvalid", err)
		}
		if got != nil {
			t.Fatalf("result = %+v, want nil", got)
		}
		if len(repo.created) != 0 || len(repo.applied) != 0 {
			t.Fatalf("repo writes = created %d applied %d, want none", len(repo.created), len(repo.applied))
		}
	})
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
