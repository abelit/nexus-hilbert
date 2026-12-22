package citype

import (
	"context"
	"testing"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestCIResolverCopiesBindingOwnership(t *testing.T) {
	a, b := newAttr(1, "hostname"), newAttr(2, "cpu")
	repo := newAttrRepo().withAttr(a).withAttr(b)
	repo.types = []citypemodel.CIType{{Name: "host", Alias: "host", Enabled: true, UniqueID: a.ID}}
	repo.types[0].ID = 10

	owned := bindingFixture(10, a.ID, 0, true)
	owned.Ownership = citypemodel.OwnershipSourceOwned
	defaulted := bindingFixture(10, b.ID, 1, false)
	// defaulted.Ownership is left empty to exercise the curated fallback.
	repo.bindings = []citypemodel.CITypeAttribute{owned, defaulted}

	set, err := NewCIResolver(NewUsecase(repo, nil)).ResolveForCI(context.Background(), "10")
	if err != nil {
		t.Fatalf("ResolveForCI() error = %v", err)
	}
	if set == nil {
		t.Fatal("ResolveForCI() = nil, want the model's attribute set")
	}
	if got := set.Specs[a.ID].Ownership; got != citypemodel.OwnershipSourceOwned {
		t.Fatalf("hostname ownership = %q, want %q", got, citypemodel.OwnershipSourceOwned)
	}
	if got := set.Specs[b.ID].Ownership; got != citypemodel.OwnershipCurated {
		t.Fatalf("cpu ownership = %q, want the empty ownership to fall back to %q",
			got, citypemodel.OwnershipCurated)
	}
}
