package citype

import (
	"context"
	"errors"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestUpdateBindingsRejectsUnknownOwnership(t *testing.T) {
	repo := newAttrRepo().withAttr(newAttr(1, "hostname"))
	repo.types = []citypemodel.CIType{{Name: "host", Alias: "host", Enabled: true}}
	repo.types[0].ID = 10
	repo.bindings = []citypemodel.CITypeAttribute{bindingFixture(10, 1, 0, false)}

	bogus := "bogus"
	_, err := NewUsecase(repo, nil).UpdateBindings(context.Background(), UpdateBindingsInput{
		TypeRef: "10",
		Changes: []BindingChange{{AttrID: 1, Ownership: &bogus}},
		Actor:   7,
	})
	if !errors.Is(err, ErrBindingOwnershipInvalid) {
		t.Fatalf("UpdateBindings() error = %v, want ErrBindingOwnershipInvalid", err)
	}
	if !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("error = %v, want it to map to a 400", err)
	}
	if repo.updatedBind != nil {
		t.Fatalf("UpdateBindings wrote %+v, want no repository write for an invalid ownership", repo.updatedBind)
	}
}

func TestUpdateBindingsForwardsValidOwnership(t *testing.T) {
	repo := newAttrRepo().withAttr(newAttr(1, "hostname"))
	repo.types = []citypemodel.CIType{{Name: "host", Alias: "host", Enabled: true}}
	repo.types[0].ID = 10
	repo.bindings = []citypemodel.CITypeAttribute{bindingFixture(10, 1, 0, false)}

	ownership := citypemodel.OwnershipObserved
	res, err := NewUsecase(repo, nil).UpdateBindings(context.Background(), UpdateBindingsInput{
		TypeRef: "10",
		Changes: []BindingChange{{AttrID: 1, Ownership: &ownership}},
		Actor:   7,
	})
	if err != nil {
		t.Fatalf("UpdateBindings() error = %v", err)
	}
	if len(res.Applied) != 1 || res.Applied[0] != 1 {
		t.Fatalf("Applied = %v, want [1]", res.Applied)
	}
	if repo.updatedBind == nil || len(repo.updatedBind.Changes) != 1 {
		t.Fatalf("recorded spec = %+v, want one change forwarded", repo.updatedBind)
	}
	got := repo.updatedBind.Changes[0].Ownership
	if got == nil || *got != citypemodel.OwnershipObserved {
		t.Fatalf("ownership = %v, want %q", got, citypemodel.OwnershipObserved)
	}
}

func TestBindAttributesRejectsUnknownOwnership(t *testing.T) {
	repo := newAttrRepo().withAttr(newAttr(1, "hostname"))
	repo.types = []citypemodel.CIType{{Name: "host", Alias: "host", Enabled: true}}
	repo.types[0].ID = 10

	bogus := "bogus"
	_, err := NewUsecase(repo, nil).BindAttributes(context.Background(), BindAttributesInput{
		TypeRef:   "10",
		AttrIDs:   []model.ID{1},
		Ownership: &bogus,
		Actor:     7,
	})
	if !errors.Is(err, ErrBindingOwnershipInvalid) {
		t.Fatalf("BindAttributes() error = %v, want ErrBindingOwnershipInvalid", err)
	}
	if repo.addedBind != nil {
		t.Fatalf("BindAttributes wrote %+v, want no repository write for an invalid ownership", repo.addedBind)
	}
}

func TestBindAttributesForwardsValidOwnership(t *testing.T) {
	repo := newAttrRepo().withAttr(newAttr(1, "hostname"))
	repo.types = []citypemodel.CIType{{Name: "host", Alias: "host", Enabled: true}}
	repo.types[0].ID = 10

	ownership := citypemodel.OwnershipSourceOwned
	if _, err := NewUsecase(repo, nil).BindAttributes(context.Background(), BindAttributesInput{
		TypeRef:   "10",
		AttrIDs:   []model.ID{1},
		Ownership: &ownership,
		Actor:     7,
	}); err != nil {
		t.Fatalf("BindAttributes() error = %v", err)
	}
	if repo.addedBind == nil || repo.addedBind.Ownership == nil ||
		*repo.addedBind.Ownership != citypemodel.OwnershipSourceOwned {
		t.Fatalf("recorded spec = %+v, want ownership %q forwarded", repo.addedBind, citypemodel.OwnershipSourceOwned)
	}
}

func TestListTypeAttributesCarriesOwnership(t *testing.T) {
	parent, child := model.ID(10), model.ID(20)
	a, b, c := newAttr(1, "hostname"), newAttr(2, "cpu"), newAttr(3, "memory")
	repo := newAttrRepo().withAttr(a).withAttr(b).withAttr(c)
	repo.types = []citypemodel.CIType{{Name: "parent", Alias: "父", Enabled: true}, {Name: "child", Alias: "子", Enabled: true}}
	repo.types[0].ID = parent
	repo.types[1].ID = child
	repo.ancestors = []model.ID{parent}
	repo.aliases[parent] = "父"

	inheritedOwned := bindingFixture(parent, a.ID, 0, false)
	inheritedOwned.Ownership = citypemodel.OwnershipSourceOwned
	inheritedSystem := bindingFixture(parent, c.ID, 1, false)
	inheritedSystem.Ownership = citypemodel.OwnershipSystem
	overridden := bindingFixture(child, a.ID, 0, true)
	overridden.Ownership = citypemodel.OwnershipObserved
	defaulted := bindingFixture(child, b.ID, 1, false)
	// defaulted.Ownership is left empty to exercise the curated fallback.
	repo.bindings = []citypemodel.CITypeAttribute{inheritedOwned, inheritedSystem, overridden, defaulted}

	got, err := attrUsecase(repo).ListTypeAttributes(context.Background(), "20")
	if err != nil {
		t.Fatalf("ListTypeAttributes() error = %v", err)
	}
	names := make([]string, 0, len(got.Attributes))
	byName := map[string]TypeAttribute{}
	for _, item := range got.Attributes {
		names = append(names, item.Name)
		byName[item.Name] = item
	}
	if strings.Join(names, ",") != "hostname,memory,cpu" {
		t.Fatalf("order = %v, want hostname,memory,cpu", names)
	}
	if byName["hostname"].Ownership != citypemodel.OwnershipObserved {
		t.Fatalf("hostname ownership = %q, want the child's override %q",
			byName["hostname"].Ownership, citypemodel.OwnershipObserved)
	}
	if byName["memory"].Ownership != citypemodel.OwnershipSystem {
		t.Fatalf("memory ownership = %q, want inherited %q",
			byName["memory"].Ownership, citypemodel.OwnershipSystem)
	}
	if byName["cpu"].Ownership != citypemodel.OwnershipCurated {
		t.Fatalf("cpu ownership = %q, want the empty binding to fall back to %q",
			byName["cpu"].Ownership, citypemodel.OwnershipCurated)
	}
}
