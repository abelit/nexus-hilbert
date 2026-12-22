package ci

import (
	"context"
	"errors"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type ownershipWriteRepo struct {
	readRepoStub
	ci          *cimodel.CI
	writeCalls  int
	upsertCalls int
	lastWrite   WriteSpec
	lastUpdate  UpdateInput
}

func (r *ownershipWriteRepo) LoadCI(context.Context, model.ID) (*cimodel.CI, error) {
	return r.ci, nil
}

func (r *ownershipWriteRepo) WriteCI(_ context.Context, in WriteSpec) (*WriteResult, error) {
	r.writeCalls++
	r.lastWrite = in
	return &WriteResult{CIID: 42, Created: true}, nil
}

func (r *ownershipWriteRepo) UpsertCIValues(_ context.Context, in UpdateInput) ([]Change, error) {
	r.upsertCalls++
	r.lastUpdate = in
	return nil, nil
}

func ownershipFixture() (*ownershipWriteRepo, *Usecase) {
	nameSpec := AttributeSpec{
		ID: 1, Name: "name", ValueType: valuemodel.TypeText,
		IsIndex: true, IsUnique: true, Ownership: citypemodel.OwnershipCurated,
	}
	hostnameSpec := AttributeSpec{
		ID: 2, Name: "hostname", ValueType: valuemodel.TypeText,
		IsIndex: true, Ownership: citypemodel.OwnershipSourceOwned,
	}
	observedSpec := AttributeSpec{
		ID: 3, Name: "last_seen", ValueType: valuemodel.TypeText,
		Ownership: citypemodel.OwnershipObserved,
	}
	systemSpec := AttributeSpec{
		ID: 4, Name: "lifecycle", ValueType: valuemodel.TypeText,
		Ownership: citypemodel.OwnershipSystem,
	}
	// Empty ownership is a legacy binding and must remain writable as curated.
	noteSpec := AttributeSpec{ID: 5, Name: "note", ValueType: valuemodel.TypeText}

	specs := map[model.ID]AttributeSpec{
		1: nameSpec, 2: hostnameSpec, 3: observedSpec, 4: systemSpec, 5: noteSpec,
	}
	set := &AttributeSet{
		Type:         citypemodel.CIType{Base: model.Base{ID: 7}, Name: "host"},
		Specs:        specs,
		ByName:       map[string]model.ID{"name": 1, "hostname": 2, "last_seen": 3, "lifecycle": 4, "note": 5},
		ByAlias:      map[string]model.ID{},
		UniqueAttrID: 1,
		UniqueAttr:   nameSpec,
		ShowAttr:     nameSpec,
	}
	repo := &ownershipWriteRepo{ci: &cimodel.CI{Base: model.Base{ID: 42}, TypeID: 7}}
	uc := NewUsecase(repo, &triggerSetResolver{set: set}, nil)
	return repo, uc
}

func TestCreateRejectsSourceOwnedAttribute(t *testing.T) {
	repo, uc := ownershipFixture()
	_, err := uc.Create(context.Background(), WriteRequest{
		TypeRef: "host",
		Values:  map[string]any{"name": "host-1", "hostname": "source-value"},
	})
	if !errors.Is(err, ErrSourceOwnedAttribute) {
		t.Fatalf("Create() error = %v, want ErrSourceOwnedAttribute", err)
	}
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("Create() error = %v, want wrapped ErrForbidden", err)
	}
	if !strings.Contains(err.Error(), "hostname") || !strings.Contains(err.Error(), citypemodel.OwnershipSourceOwned) {
		t.Fatalf("error = %q, want attribute name and ownership", err)
	}
	if repo.writeCalls != 0 {
		t.Fatalf("WriteCI calls = %d, want 0", repo.writeCalls)
	}

	// A curated attribute (and a legacy empty-ownership binding) stays writable.
	if _, err := uc.Create(context.Background(), WriteRequest{
		TypeRef: "host",
		Values:  map[string]any{"name": "host-2", "note": "curated-value"},
	}); err != nil {
		t.Fatalf("Create() curated error = %v", err)
	}
	if repo.writeCalls != 1 {
		t.Fatalf("WriteCI calls = %d, want 1", repo.writeCalls)
	}
	if repo.lastWrite.Values[5] != "curated-value" {
		t.Fatalf("written values = %+v, want note", repo.lastWrite.Values)
	}
}

func TestUpdateRejectsSourceOwnedAttribute(t *testing.T) {
	repo, uc := ownershipFixture()
	_, err := uc.Update(context.Background(), 42, WriteRequest{
		Values: map[string]any{"hostname": "source-value"},
	})
	if !errors.Is(err, ErrSourceOwnedAttribute) {
		t.Fatalf("Update() error = %v, want ErrSourceOwnedAttribute", err)
	}
	if !strings.Contains(err.Error(), "hostname") || !strings.Contains(err.Error(), citypemodel.OwnershipSourceOwned) {
		t.Fatalf("error = %q, want attribute name and ownership", err)
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("UpsertCIValues calls = %d, want 0", repo.upsertCalls)
	}

	if _, err := uc.Update(context.Background(), 42, WriteRequest{
		Values: map[string]any{"note": "curated-value"},
	}); err != nil {
		t.Fatalf("Update() curated error = %v", err)
	}
	if repo.upsertCalls != 1 {
		t.Fatalf("UpsertCIValues calls = %d, want 1", repo.upsertCalls)
	}
}

func TestWriteWithRelationsRejectsSourceOwnedAttribute(t *testing.T) {
	repo, uc := ownershipFixture()
	_, err := uc.WriteWithRelations(context.Background(), WriteRequest{
		TypeRef: "host",
		Values:  map[string]any{"name": "host-1", "hostname": "source-value"},
	}, nil, false)
	if !errors.Is(err, ErrSourceOwnedAttribute) {
		t.Fatalf("WriteWithRelations() error = %v, want ErrSourceOwnedAttribute", err)
	}
	if repo.writeCalls != 0 {
		t.Fatalf("WriteCI calls = %d, want 0", repo.writeCalls)
	}

	if _, err := uc.WriteWithRelations(context.Background(), WriteRequest{
		TypeRef: "host",
		Values:  map[string]any{"name": "host-2", "note": "curated-value"},
	}, nil, false); err != nil {
		t.Fatalf("WriteWithRelations() curated error = %v", err)
	}
	if repo.writeCalls != 1 {
		t.Fatalf("WriteCI calls = %d, want 1", repo.writeCalls)
	}
}

func TestNormalWritesRejectObservedAndSystemAttributes(t *testing.T) {
	cases := []struct {
		name      string
		attribute string
		ownership string
	}{
		{"observed", "last_seen", citypemodel.OwnershipObserved},
		{"system", "lifecycle", citypemodel.OwnershipSystem},
	}

	for _, tc := range cases {
		t.Run(tc.name+" create", func(t *testing.T) {
			repo, uc := ownershipFixture()
			_, err := uc.Create(context.Background(), WriteRequest{
				TypeRef: "host",
				Values:  map[string]any{"name": "host-1", tc.attribute: "x"},
			})
			if !errors.Is(err, ErrSourceOwnedAttribute) {
				t.Fatalf("Create() error = %v, want ErrSourceOwnedAttribute", err)
			}
			if !strings.Contains(err.Error(), tc.attribute) || !strings.Contains(err.Error(), tc.ownership) {
				t.Fatalf("error = %q, want attribute name and ownership", err)
			}
			if repo.writeCalls != 0 {
				t.Fatalf("WriteCI calls = %d, want 0", repo.writeCalls)
			}
		})

		t.Run(tc.name+" update", func(t *testing.T) {
			repo, uc := ownershipFixture()
			_, err := uc.Update(context.Background(), 42, WriteRequest{
				Values: map[string]any{tc.attribute: "x"},
			})
			if !errors.Is(err, ErrSourceOwnedAttribute) {
				t.Fatalf("Update() error = %v, want ErrSourceOwnedAttribute", err)
			}
			if repo.upsertCalls != 0 {
				t.Fatalf("UpsertCIValues calls = %d, want 0", repo.upsertCalls)
			}
		})
	}
}
