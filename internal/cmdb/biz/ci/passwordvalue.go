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

// PasswordValueResult is one resolved password attribute plus the identity
// metadata needed for an access-audit row. Value is the only secret field and
// must never be logged or written to an audit record.
type PasswordValueResult struct {
	Value         string
	AttributeID   model.ID
	AttributeName string
}

// PasswordValue returns the stored value of ONE password attribute.
//
// Ordinary list and detail reads never echo a password (see renderInstance);
// this explicit method is the only read that returns one, so the console can
// reveal it when an administrator asks. The HTTP route is admin-gated, never
// audited with the value and marked no-store.
func (u *Usecase) PasswordValue(ctx context.Context, ciID model.ID, attrRef string) (string, error) {
	result, err := u.PasswordValueWithMeta(ctx, ciID, attrRef)
	if err != nil {
		return "", err
	}
	return result.Value, nil
}

// PasswordValueWithMeta resolves the stored password value and its attribute
// metadata for the HTTP access-audit path. Callers must record the audit before
// releasing Value to the client.
func (u *Usecase) PasswordValueWithMeta(ctx context.Context, ciID model.ID, attrRef string) (*PasswordValueResult, error) {
	if u.repo == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	if ciID <= 0 {
		return nil, errs.ErrInvalid
	}
	ci, err := u.repo.LoadCI(ctx, ciID)
	if err != nil {
		return nil, err
	}
	if ci == nil {
		return nil, ErrInstanceNotFound
	}
	set, err := u.types.ResolveForCI(ctx, fmt.Sprint(ci.TypeID))
	if err != nil {
		return nil, err
	}
	if set == nil {
		return nil, fmt.Errorf("%w: model %d", ErrTypeNotFound, ci.TypeID)
	}
	attrID, ok := set.ResolveAttrID(attrRef)
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q", errs.ErrInvalid, ErrUnknownAttribute, attrRef)
	}
	spec, ok := set.Specs[attrID]
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q", errs.ErrInvalid, ErrUnknownAttribute, attrRef)
	}
	if !spec.IsPassword {
		return nil, ErrNotPasswordAttribute
	}
	result := &PasswordValueResult{AttributeID: attrID, AttributeName: spec.Name}
	rows, err := u.repo.LoadValueRows(ctx, ciID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.AttrID != attrID {
			continue
		}
		result.Value = rowText(row)
		return result, nil
	}
	return result, nil
}
