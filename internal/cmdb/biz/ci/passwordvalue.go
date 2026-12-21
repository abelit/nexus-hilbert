package ci

import (
	"context"
	"fmt"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ErrNotPasswordAttribute refuses a reveal request aimed at an ordinary
// attribute. The dedicated endpoint exists only for secrets; every other field
// is already served by the ordinary read API.
var ErrNotPasswordAttribute = fmt.Errorf("%w: attribute is not a password field", errs.ErrInvalid)

// PasswordValue returns the stored value of ONE password attribute.
//
// Ordinary list and detail reads never echo a password (see renderInstance);
// this explicit method is the only read that returns one, so the console can
// reveal it when an administrator asks. The HTTP route is admin-gated, never
// audited with the value and marked no-store.
func (u *Usecase) PasswordValue(ctx context.Context, ciID model.ID, attrRef string) (string, error) {
	if u.repo == nil || u.types == nil {
		return "", errs.ErrNotWiredYet
	}
	if ciID <= 0 {
		return "", errs.ErrInvalid
	}
	ci, err := u.repo.LoadCI(ctx, ciID)
	if err != nil {
		return "", err
	}
	if ci == nil {
		return "", ErrInstanceNotFound
	}
	set, err := u.types.ResolveForCI(ctx, fmt.Sprint(ci.TypeID))
	if err != nil {
		return "", err
	}
	if set == nil {
		return "", fmt.Errorf("%w: model %d", ErrTypeNotFound, ci.TypeID)
	}
	attrID, ok := set.ResolveAttrID(attrRef)
	if !ok {
		return "", fmt.Errorf("%w: %w: %q", errs.ErrInvalid, ErrUnknownAttribute, attrRef)
	}
	spec, ok := set.Specs[attrID]
	if !ok {
		return "", fmt.Errorf("%w: %w: %q", errs.ErrInvalid, ErrUnknownAttribute, attrRef)
	}
	if !spec.IsPassword {
		return "", ErrNotPasswordAttribute
	}
	rows, err := u.repo.LoadValueRows(ctx, ciID)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.AttrID != attrID {
			continue
		}
		return rowText(row), nil
	}
	return "", nil
}
