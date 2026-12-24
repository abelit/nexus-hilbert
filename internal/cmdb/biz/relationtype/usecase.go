package relationtype

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"unicode/utf8"

	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Domain-specific errors. Each wraps an internal/pkg/errs sentinel so
// errs.HTTPStatus can map it without the HTTP layer needing to know this
// package's error vocabulary — that is the pattern AGENTS.md points at when it
// says errs.HTTPStatus is the single source of truth for status codes.
var (
	// ErrNameRequired is returned when a create or update omits the name.
	ErrNameRequired = fmt.Errorf("%w: relation type name is required", errs.ErrInvalid)
	// ErrNameTooLong is returned when the name exceeds the column width.
	ErrNameTooLong = fmt.Errorf("%w: relation type name is too long", errs.ErrInvalid)
	// ErrNameExists is returned when another live relation type already uses
	// the name. It is a conflict, not a malformed request.
	ErrNameExists = fmt.Errorf("%w: relation type name already exists", errs.ErrConflict)
	// ErrColorTooLong is returned when the colour exceeds the column width.
	ErrColorTooLong = fmt.Errorf("%w: relation type colour is too long", errs.ErrInvalid)
	// ErrColorInvalid is returned for a colour that is not a #rrggbb literal.
	ErrColorInvalid = fmt.Errorf("%w: relation type colour must be a #rrggbb literal", errs.ErrInvalid)
	// ErrCategoryTooLong is returned when category exceeds its column width.
	ErrCategoryTooLong = fmt.Errorf("%w: relation type category is too long", errs.ErrInvalid)
	// ErrDirectionInvalid is returned for a direction outside the known set.
	ErrDirectionInvalid = fmt.Errorf("%w: relation type direction must be empty, src_to_dst, dst_to_src or bidirectional", errs.ErrInvalid)
	// ErrWeightInvalid is returned for a weight outside 0..1 or not finite.
	ErrWeightInvalid = fmt.Errorf("%w: relation type weight must be between 0 and 1", errs.ErrInvalid)
	// ErrInverseOfTooLong is returned when inverse_of exceeds its column width.
	ErrInverseOfTooLong = fmt.Errorf("%w: relation type inverse_of is too long", errs.ErrInvalid)
	// ErrSubPropertyOfInvalid is returned for an empty sub_property_of entry.
	ErrSubPropertyOfInvalid = fmt.Errorf("%w: sub_property_of entries must be non-empty", errs.ErrInvalid)
	// ErrSubPropertyOfTooLong is returned when sub_property_of has too many or
	// too-long entries.
	ErrSubPropertyOfTooLong = fmt.Errorf("%w: sub_property_of has too many or too-long entries", errs.ErrInvalid)
	// ErrDisplayNameZHLong is returned when display_name_zh exceeds its column width.
	ErrDisplayNameZHLong = fmt.Errorf("%w: relation type display_name_zh is too long", errs.ErrInvalid)
	// ErrDisplayNameENLong is returned when display_name_en exceeds its column width.
	ErrDisplayNameENLong = fmt.Errorf("%w: relation type display_name_en is too long", errs.ErrInvalid)
	// ErrDescriptionTooLong is returned when description exceeds the input cap.
	ErrDescriptionTooLong = fmt.Errorf("%w: relation type description is too long", errs.ErrInvalid)
	// ErrReplacementTooLong is returned when replacement exceeds its column width.
	ErrReplacementTooLong = fmt.Errorf("%w: relation type replacement is too long", errs.ErrInvalid)
	// ErrRevisionInvalid is returned for a negative revision.
	ErrRevisionInvalid = fmt.Errorf("%w: relation type revision must not be negative", errs.ErrInvalid)
	// ErrDisplayNameOverrideTooLong is returned when display_name_override exceeds its column width.
	ErrDisplayNameOverrideTooLong = fmt.Errorf("%w: relation type display_name_override is too long", errs.ErrInvalid)
)

// Column widths. The colour stays cantor's String(7). The name was widened
// from cantor's String(16) so the dictionary can hold the vocabulary that
// nexus-topocortex already uses (e.g. MEMBER_OF_REDUNDANCY_GROUP), which is a
// prerequisite for mirroring ontology relation types into CMDB.
//
// THE NAME LIMIT IS IN CHARACTERS, NOT BYTES. MySQL's varchar(64) counts
// characters, so a 64-character Chinese name fits; `len()` counts bytes and
// would reject it at 22 characters.
const (
	MaxNameLen  = 64
	MaxColorLen = 7

	MaxCategoryLen            = 32
	MaxInverseOfLen           = 64
	MaxDisplayNameLen         = 128
	MaxDescriptionLen         = 4096
	MaxReplacementLen         = 64
	MaxDisplayNameOverrideLen = 128
	MaxSubPropertyOfItems     = 32
	MaxSubPropertyOfItemLen   = 64
)

// Direction values accepted for a relation type. An empty value means the
// direction has not been declared.
const (
	DirectionSrcToDst      = "src_to_dst"
	DirectionDstToSrc      = "dst_to_src"
	DirectionBidirectional = "bidirectional"
)

// Fields is the optional write payload for a relation type. A nil pointer
// means "not supplied": Create uses defaults and Update preserves the stored
// value. Non-nil zero values (empty string, false, 0, empty list) are written.
type Fields struct {
	Name                *string
	Color               *string
	Category            *string
	Direction           *string
	PropagatesDefault   *bool
	WeightDefault       *float64
	InverseOf           *string
	Transitive          *bool
	SubPropertyOf       *[]string
	DisplayNameZH       *string
	DisplayNameEN       *string
	Description         *string
	Deprecated          *bool
	Replacement         *string
	Revision            *int32
	DisplayNameOverride *string
}

// DefaultColor mirrors cantor's server-side default for c_relation_types.color.
const DefaultColor = "#1890ff"

// Usecase is the relation-type dictionary service.
type Usecase struct {
	repo Repo
	log  *slog.Logger
}

// NewUsecase builds the usecase. A nil logger falls back to slog.Default.
func NewUsecase(repo Repo, log *slog.Logger) *Usecase {
	if log == nil {
		log = slog.Default()
	}
	return &Usecase{repo: repo, log: log.With(slog.String("comp", "cmdb-relationtype"))}
}

// List returns every live relation type.
//
// The dictionary is bounded (a handful of rows) and cantor returned it whole
// with no pagination, so there is no limit here. The HTTP layer still reports
// a total so the shape matches Nexus Hilbert's list convention.
func (u *Usecase) List(ctx context.Context) ([]citypemodel.RelationType, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	return u.repo.List(ctx)
}

// ListUsable is the selector view: it drops deprecated rows so a console
// dropdown or a connector cannot offer retired vocabulary. The dictionary page
// keeps using List so an operator can still see what was retired and why.
func (u *Usecase) ListUsable(ctx context.Context) ([]citypemodel.RelationType, error) {
	rows, err := u.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]citypemodel.RelationType, 0, len(rows))
	for _, rt := range rows {
		if rt.Deprecated {
			continue
		}
		out = append(out, rt)
	}
	return out, nil
}

// Create adds a relation type.
//
// The duplicate-name check is a read followed by a write, so two concurrent
// creates of the same name can both pass it. That is cantor's behaviour too —
// its c_relation_types.name carries a plain index, not a unique one, so the
// database would not catch it either. A unique index cannot be added here
// without a data-cleanup migration for any existing cantor database that
// already holds duplicates, so the race is accepted and documented rather than
// silently papered over.
func (u *Usecase) Create(ctx context.Context, in Fields) (*citypemodel.RelationType, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if in.Name == nil {
		return nil, ErrNameRequired
	}
	name, err := NormalizeName(*in.Name)
	if err != nil {
		return nil, err
	}
	color, err := NormalizeColor(derefString(in.Color))
	if err != nil {
		return nil, err
	}

	if existing, err := u.repo.FindByName(ctx, name); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, fmt.Errorf("%w: %s", ErrNameExists, name)
	}

	rt := &citypemodel.RelationType{
		Name: name, Color: color, SemanticEdited: true,
		// Mirror the column default explicitly so an omitted weight and an
		// explicit 0 stay distinguishable at the storage layer.
		WeightDefault: 1,
	}
	if err := applyFields(rt, in); err != nil {
		return nil, err
	}
	if err := u.repo.Create(ctx, rt); err != nil {
		return nil, err
	}
	return rt, nil
}

// Update patches a relation type. Fields left nil keep their stored value, so
// a caller that only sends name/colour cannot wipe the semantic columns.
func (u *Usecase) Update(ctx context.Context, id int32, in Fields) (*citypemodel.RelationType, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: relation type id is required", errs.ErrInvalid)
	}

	existing, err := u.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errs.ErrNotFound
	}

	name := existing.Name
	if in.Name != nil {
		normalized, err := NormalizeName(*in.Name)
		if err != nil {
			return nil, err
		}
		name = normalized
	}
	if in.Color != nil {
		color, err := NormalizeColor(*in.Color)
		if err != nil {
			return nil, err
		}
		existing.Color = color
	}

	// Renaming to a name held by a DIFFERENT row is a conflict; renaming to its
	// own current name is not.
	if other, err := u.repo.FindByName(ctx, name); err != nil {
		return nil, err
	} else if other != nil && other.ID != id {
		return nil, fmt.Errorf("%w: %s", ErrNameExists, name)
	}

	existing.Name = name
	if err := applyFields(existing, in); err != nil {
		return nil, err
	}
	existing.SemanticEdited = true
	if err := u.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func applyFields(rt *citypemodel.RelationType, in Fields) error {
	if in.Category != nil {
		value, err := trimmedField(*in.Category, MaxCategoryLen, ErrCategoryTooLong)
		if err != nil {
			return err
		}
		rt.Category = value
	}
	if in.Direction != nil {
		value := strings.TrimSpace(*in.Direction)
		if !validDirection(value) {
			return fmt.Errorf("%w: %q", ErrDirectionInvalid, value)
		}
		rt.Direction = value
	}
	if in.PropagatesDefault != nil {
		rt.PropagatesDefault = *in.PropagatesDefault
	}
	if in.WeightDefault != nil {
		weight := *in.WeightDefault
		if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < 0 || weight > 1 {
			return fmt.Errorf("%w: %v", ErrWeightInvalid, weight)
		}
		rt.WeightDefault = weight
	}
	if in.InverseOf != nil {
		value, err := trimmedField(*in.InverseOf, MaxInverseOfLen, ErrInverseOfTooLong)
		if err != nil {
			return err
		}
		rt.InverseOf = value
	}
	if in.Transitive != nil {
		rt.Transitive = *in.Transitive
	}
	if in.SubPropertyOf != nil {
		list, err := normalizeSubPropertyOf(*in.SubPropertyOf)
		if err != nil {
			return err
		}
		rt.SubPropertyOf = list
	}
	if in.DisplayNameZH != nil {
		value, err := trimmedField(*in.DisplayNameZH, MaxDisplayNameLen, ErrDisplayNameZHLong)
		if err != nil {
			return err
		}
		rt.DisplayNameZH = value
	}
	if in.DisplayNameEN != nil {
		value, err := trimmedField(*in.DisplayNameEN, MaxDisplayNameLen, ErrDisplayNameENLong)
		if err != nil {
			return err
		}
		rt.DisplayNameEN = value
	}
	if in.Description != nil {
		value, err := trimmedField(*in.Description, MaxDescriptionLen, ErrDescriptionTooLong)
		if err != nil {
			return err
		}
		rt.Description = value
	}
	if in.Deprecated != nil {
		rt.Deprecated = *in.Deprecated
	}
	if in.Replacement != nil {
		value, err := trimmedField(*in.Replacement, MaxReplacementLen, ErrReplacementTooLong)
		if err != nil {
			return err
		}
		rt.Replacement = value
	}
	if in.Revision != nil {
		if *in.Revision < 0 {
			return fmt.Errorf("%w: %d", ErrRevisionInvalid, *in.Revision)
		}
		rt.Revision = *in.Revision
	}
	if in.DisplayNameOverride != nil {
		value, err := trimmedField(*in.DisplayNameOverride, MaxDisplayNameOverrideLen, ErrDisplayNameOverrideTooLong)
		if err != nil {
			return err
		}
		rt.DisplayNameOverride = value
	}
	return nil
}

func validDirection(value string) bool {
	switch value {
	case "", DirectionSrcToDst, DirectionDstToSrc, DirectionBidirectional:
		return true
	default:
		return false
	}
}

func trimmedField(raw string, max int, tooLong error) (string, error) {
	value := strings.TrimSpace(raw)
	if utf8.RuneCountInString(value) > max {
		return "", fmt.Errorf("%w: %d > %d", tooLong, utf8.RuneCountInString(value), max)
	}
	return value, nil
}

func normalizeSubPropertyOf(items []string) (citypemodel.StringList, error) {
	if len(items) > MaxSubPropertyOfItems {
		return nil, fmt.Errorf("%w: %d > %d items", ErrSubPropertyOfTooLong, len(items), MaxSubPropertyOfItems)
	}
	out := make(citypemodel.StringList, 0, len(items))
	for _, raw := range items {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, ErrSubPropertyOfInvalid
		}
		if utf8.RuneCountInString(value) > MaxSubPropertyOfItemLen {
			return nil, fmt.Errorf("%w: entry %q exceeds %d", ErrSubPropertyOfTooLong, value, MaxSubPropertyOfItemLen)
		}
		out = append(out, value)
	}
	return out, nil
}

// Delete soft-deletes a relation type.
//
// It does not check whether the relation type is in use. cantor did not either,
// and blocking the delete would be a behaviour change: an unused-but-referenced
// dictionary entry is a data problem the operator should see rather than have
// hidden behind a refusal.
func (u *Usecase) Delete(ctx context.Context, id int32) error {
	if u.repo == nil {
		return errs.ErrNotWiredYet
	}
	if id == 0 {
		return fmt.Errorf("%w: relation type id is required", errs.ErrInvalid)
	}
	existing, err := u.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return errs.ErrNotFound
	}
	return u.repo.SoftDelete(ctx, id)
}

// NormalizeInput trims and validates a name/colour pair, applying the default
// colour when none is supplied.
func NormalizeInput(name, color string) (string, string, error) {
	normalizedName, err := NormalizeName(name)
	if err != nil {
		return "", "", err
	}
	normalizedColor, err := NormalizeColor(color)
	if err != nil {
		return "", "", err
	}
	return normalizedName, normalizedColor, nil
}

// NormalizeName trims and validates a relation-type name.
func NormalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrNameRequired
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		return "", fmt.Errorf("%w: %d > %d", ErrNameTooLong, utf8.RuneCountInString(name), MaxNameLen)
	}
	return name, nil
}

// NormalizeColor trims and validates a colour, applying DefaultColor when it is
// empty.
func NormalizeColor(color string) (string, error) {
	color = strings.TrimSpace(color)
	if color == "" {
		return DefaultColor, nil
	}
	if len(color) > MaxColorLen {
		return "", fmt.Errorf("%w: %d > %d", ErrColorTooLong, len(color), MaxColorLen)
	}
	// cantor accepted any 7-character string into a varchar(7); a malformed
	// colour then broke the UI in ways that were hard to trace back. Validating
	// the shape here is a strict improvement that cannot reject a value cantor
	// would have stored correctly.
	if !isHexColor(color) {
		return "", fmt.Errorf("%w: %q", ErrColorInvalid, color)
	}
	return color, nil
}

// isHexColor reports whether s is a "#rrggbb" literal. The three-digit CSS
// shorthand is deliberately not accepted because it would not fit cantor's
// stored format.
func isHexColor(s string) bool {
	if len(s) != MaxColorLen || s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}
