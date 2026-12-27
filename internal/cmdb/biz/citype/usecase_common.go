package citype

import (
	"context"
	"fmt"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// bindMissingCommonModelFields binds the four standard model fields when they
// exist in the attribute dictionary and are not already visible through the
// model's own or inherited bindings. Existing bindings are never changed.
func (u *Usecase) bindMissingCommonModelFields(ctx context.Context, typeID model.ID, actor model.ID) error {
	if u.repo == nil || typeID == 0 {
		return nil
	}
	commonIDs := make([]model.ID, 0, 4)
	for _, spec := range cibiz.CommonModelFieldAttributes() {
		attr, err := u.repo.FindAttribute(ctx, spec.Name)
		if err != nil {
			return fmt.Errorf("resolve common attribute %s: %w", spec.Name, err)
		}
		if attr != nil {
			commonIDs = append(commonIDs, attr.ID)
		}
	}
	if len(commonIDs) == 0 {
		return nil
	}
	ancestors, err := u.repo.AncestorIDs(ctx, typeID)
	if err != nil {
		return fmt.Errorf("load model ancestors: %w", err)
	}
	ids := append([]model.ID{typeID}, ancestors...)
	bindings, err := u.repo.BindingsForTypes(ctx, ids)
	if err != nil {
		return fmt.Errorf("load model bindings: %w", err)
	}
	bound := make(map[model.ID]bool, len(bindings))
	for _, binding := range bindings {
		bound[binding.AttrID] = true
	}
	missing := make([]model.ID, 0, len(commonIDs))
	for _, id := range commonIDs {
		if !bound[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	owner := citypemodel.OwnershipCurated
	if _, err := u.repo.AddBindings(ctx, BindingsAddSpec{
		TypeID:      typeID,
		AttrIDs:     missing,
		DefaultShow: true,
		Ownership:   &owner,
		Actor:       actor,
	}); err != nil {
		return err
	}
	return nil
}
