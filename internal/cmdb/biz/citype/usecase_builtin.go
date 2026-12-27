package citype

import (
	"context"
	"fmt"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Creating the models a feature addresses by name.
//
// NOTHING IN THE PRODUCT DOES THIS. cantor's deployment either had `dcim_rack`
// or its DCIM pages answered 404, and the model names were tribal knowledge —
// four names, a dozen attributes and which of them are numeric, none of it
// written down anywhere a fresh install could find. The port keeps resolving
// them by name, so this exists to make the names reachable.
//
// IT IS AN EXPLICIT ACTION, NOT A STARTUP SIDE EFFECT. ADMINS.md's rule is that
// a migration is something an operator runs and can roll back; creating models
// during startup would put rows in a database from a code path nobody chose and
// nobody can see. This is the opposite: one call, one report, and it never
// MODIFIES anything — an existing model is left exactly as it is, however it is
// configured.

// BuiltinModelResult is what a bootstrap created and what it left alone.
type BuiltinModelResult struct {
	// Created are the models and attributes this call added.
	Created []string

	// Existing are the models and attributes that were already there. They are
	// reported rather than counted because a model that exists with the wrong
	// attributes is the case an operator has to look at, and "12 skipped" says
	// nothing about which.
	Existing []string
}

// EnsureBuiltinModels creates the named models and attributes if they are
// absent, and changes nothing that exists — except that it fills a MISSING
// display binding on a built-in model whose spec declares one. That gap is a
// deployment created before the spec had a display attribute; a show key the
// operator chose is never replaced.
//
// THE ATTRIBUTE DICTIONARY IS SHARED, so an attribute is created once and
// bound to each model that needs it — the same `u_count` serves a rack and a
// device. A deployment that already has one of these attributes bound to its
// own models keeps it: the bootstrap reads the dictionary before writing.
//
// AN UNBOUND ATTRIBUTE IS STILL CREATED. A device model needs `u_start` and
// `u_count`, and which models are devices is the deployment's decision — so the
// dictionary entries are made and left for the model configuration page, rather
// than being bound to models a bootstrap invented.
func (u *Usecase) EnsureBuiltinModels(ctx context.Context, in BuiltinEnsureInput) (*BuiltinModelResult, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	out := &BuiltinModelResult{Created: []string{}, Existing: []string{}}
	if err := u.ensureCommonModelFieldAttributes(ctx, in.Actor, out); err != nil {
		return nil, err
	}

	// The unbound device-side attributes first, so a later model's binding can
	// find them.
	for _, spec := range cibiz.BuiltinDeviceAttributes() {
		if _, err := u.ensureAttribute(ctx, spec, in.Actor, out); err != nil {
			return nil, err
		}
	}

	for _, spec := range in.Models {
		// THE ATTRIBUTES COME FIRST, because a model's identifying attribute
		// has to exist before the model can name it — the create path resolves
		// the key against the dictionary and refuses one that is not there.
		attrIDs := make([]model.ID, 0, len(spec.Attributes))
		for _, attr := range spec.Attributes {
			id, err := u.ensureAttribute(ctx, attr, in.Actor, out)
			if err != nil {
				return nil, err
			}
			attrIDs = append(attrIDs, id)
		}

		view, err := u.GetByRef(ctx, spec.Name)
		if err != nil {
			return nil, err
		}
		createdModel := false
		if view != nil {
			out.Existing = append(out.Existing, "model "+spec.Name)
			if err := u.ensureBuiltinShowKey(ctx, spec, view, in.Actor); err != nil {
				return nil, err
			}
		} else {
			created, err := u.Create(ctx, CreateInput{
				Name:             spec.Name,
				Alias:            spec.Alias,
				UniqueKey:        spec.UniqueKey,
				ShowKey:          spec.ShowKey,
				Actor:            in.Actor,
				SkipCommonFields: true,
			})
			if err != nil {
				return nil, fmt.Errorf("create the built-in model %s: %w", spec.Name, err)
			}
			view = created
			createdModel = true
			out.Created = append(out.Created, "model "+spec.Name)
		}
		// Binding is idempotent, so this is a no-op for a model that already
		// carries them — and it is what makes a model that exists with only
		// SOME of them still usable, because the missing ones are added and the
		// model's own configuration is untouched. Bind one attribute at a time
		// so each binding can carry its declared ownership and requiredness;
		// existing bindings are skipped, never rewritten.
		for i, attr := range spec.Attributes {
			bind := BindAttributesInput{TypeRef: spec.Name, AttrIDs: []model.ID{attrIDs[i]}, Actor: in.Actor}
			if attr.Required {
				required := true
				bind.IsRequired = &required
			}
			if attr.Ownership != "" {
				ownership := attr.Ownership
				bind.Ownership = &ownership
			}
			if _, err := u.BindAttributes(ctx, bind); err != nil {
				return nil, fmt.Errorf("bind the built-in attribute %s of %s: %w", attr.Name, spec.Name, err)
			}
		}
		// CreateType auto-binds the unique attribute with the schema default
		// ownership (curated). For a model this call just created, apply the
		// declared ownership/required settings to that binding. Existing
		// models are never modified.
		if createdModel {
			if err := u.bindMissingCommonModelFields(ctx, view.Type.ID, in.Actor); err != nil {
				return nil, fmt.Errorf("bind common fields of %s: %w", spec.Name, err)
			}
			for i, attr := range spec.Attributes {
				if attr.Name != spec.UniqueKey || (attr.Ownership == "" && !attr.Required) {
					continue
				}
				change := BindingChange{AttrID: attrIDs[i]}
				if attr.Ownership != "" {
					ownership := attr.Ownership
					change.Ownership = &ownership
				}
				if attr.Required {
					required := true
					change.IsRequired = &required
				}
				if _, err := u.UpdateBindings(ctx, UpdateBindingsInput{
					TypeRef: spec.Name, Changes: []BindingChange{change}, Actor: in.Actor,
				}); err != nil {
					return nil, fmt.Errorf("set the built-in unique binding of %s: %w", spec.Name, err)
				}
			}
		}
	}

	for _, spec := range in.Relations {
		if err := u.ensureBuiltinRelation(ctx, spec, in.Actor, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (u *Usecase) ensureCommonModelFieldAttributes(ctx context.Context, actor model.ID, out *BuiltinModelResult) error {
	for _, spec := range cibiz.CommonModelFieldAttributes() {
		if _, err := u.ensureAttribute(ctx, spec, actor, out); err != nil {
			return fmt.Errorf("common attribute %s: %w", spec.Name, err)
		}
	}
	return nil
}

// ensureBuiltinShowKey fills a missing display binding. A model with no show
// key labels its instances by the unique attribute, which is why a deployment
// created before the spec declared `name` shows codes; the next bootstrap run
// repairs it. A binding the operator already chose is left alone.
func (u *Usecase) ensureBuiltinShowKey(ctx context.Context, spec cibiz.BuiltinModelSpec, view *View, actor model.ID) error {
	if spec.ShowKey == "" || view == nil || view.Type.ShowID != nil {
		return nil
	}
	showKey := spec.ShowKey
	if _, err := u.Update(ctx, UpdateInput{ID: view.Type.ID, ShowKey: &showKey, Actor: actor}); err != nil {
		return fmt.Errorf("set the built-in show key of %s: %w", spec.Name, err)
	}
	return nil
}

// ensureBuiltinRelation creates one model relation if the pair has no live rule.
// It NEVER edits an existing rule: the operator's cardinality, relation type
// and attribute mapping are left exactly as they are.
func (u *Usecase) ensureBuiltinRelation(ctx context.Context, spec cibiz.BuiltinRelationSpec, actor model.ID, out *BuiltinModelResult) error {
	parent, err := u.GetByRef(ctx, spec.ParentModel)
	if err != nil {
		return err
	}
	if parent == nil {
		return fmt.Errorf("%w: parent model %q", errs.ErrNotFound, spec.ParentModel)
	}
	child, err := u.GetByRef(ctx, spec.ChildModel)
	if err != nil {
		return err
	}
	if child == nil {
		return fmt.Errorf("%w: child model %q", errs.ErrNotFound, spec.ChildModel)
	}
	vocab, ok := cibiz.TargetRelationType(spec.RelationTypeName)
	if !ok {
		return fmt.Errorf("built-in relation type %q is not in the target vocabulary", spec.RelationTypeName)
	}
	rt, err := u.repo.EnsureRelationType(ctx, vocab)
	if err != nil {
		return err
	}
	existing, err := u.repo.TypeRelationByPair(ctx, parent.Type.ID, child.Type.ID)
	if err != nil {
		return err
	}
	label := "relation " + spec.ParentModel + "->" + spec.ChildModel
	if existing != nil {
		out.Existing = append(out.Existing, label)
		return nil
	}
	if _, err := u.SaveTypeRelation(ctx, TypeRelationInput{
		ParentRef: spec.ParentModel, ChildRef: spec.ChildModel,
		RelationTypeID: rt.ID,
		Constraint:     string(spec.Constraint),
		AllowSelf:      spec.AllowSelf,
		Actor:          actor,
	}); err != nil {
		return fmt.Errorf("create the built-in relation %s: %w", label, err)
	}
	out.Created = append(out.Created, label)
	return nil
}

// BuiltinEnsureInput is one bootstrap request.
type BuiltinEnsureInput struct {
	// Models are the models to create. The caller supplies them rather than
	// this package knowing which feature wants which, so the vocabulary stays
	// with the feature that resolves it.
	Models []cibiz.BuiltinModelSpec

	// Relations are the model relations the feature needs. An existing rule is
	// reported and left untouched.
	Relations []cibiz.BuiltinRelationSpec

	Actor model.ID
}

// ensureAttribute creates one dictionary entry if it is absent and returns its
// id.
//
// ABSENCE IS ASKED OF THE REPOSITORY rather than of GetAttribute, which reports
// a missing attribute as an error because a caller asking for one by name has
// asked for something that is not there. Here the absence is the expected case.
func (u *Usecase) ensureAttribute(ctx context.Context, spec cibiz.BuiltinAttributeSpec, actor model.ID, out *BuiltinModelResult) (model.ID, error) {
	existing, err := u.resolveAttribute(ctx, spec.Name)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		out.Existing = append(out.Existing, "attribute "+spec.Name)
		return existing.ID, nil
	}
	choices := make([]ChoiceValue, 0, len(spec.Choices))
	for _, choice := range spec.Choices {
		label := choice.Label
		if label == "" {
			label = choice.Value
		}
		choices = append(choices, ChoiceValue{
			Value:  choice.Value,
			Option: map[string]any{"label": label},
		})
	}
	valueType := spec.ValueType
	var referenceTypeID *model.ID
	if spec.ReferenceTypeName != "" {
		referenceType, err := u.repo.GetTypeByName(ctx, spec.ReferenceTypeName)
		if err != nil {
			return 0, err
		}
		if referenceType != nil {
			valueType = string(valuemodel.TypeInt)
			id := referenceType.ID
			referenceTypeID = &id
		}
	}
	alias := spec.Alias
	if alias == "" {
		alias = spec.Name
	}
	created, err := u.CreateAttribute(ctx, CreateAttributeInput{
		Name:            spec.Name,
		Alias:           alias,
		ValueType:       valueType,
		IsList:          spec.IsList,
		IsIndex:         spec.IsIndex,
		IsUnique:        spec.IsUnique,
		IsReference:     referenceTypeID != nil,
		ReferenceTypeID: referenceTypeID,
		ChoiceValue:     choices,
		Actor:           actor,
	})
	if err != nil {
		return 0, fmt.Errorf("create the built-in attribute %s: %w", spec.Name, err)
	}
	out.Created = append(out.Created, "attribute "+spec.Name)
	return created.ID, nil
}

// BuiltinChoiceRepairItem describes the missing choice values found for one
// shared attribute dictionary entry.
type BuiltinChoiceRepairItem struct {
	Attribute      string   `json:"attribute"`
	AttributeID    model.ID `json:"attribute_id"`
	ExistingValues int      `json:"existing_values"`
	MissingValues  []string `json:"missing_values,omitempty"`
	AddedValues    []string `json:"added_values,omitempty"`
}

// BuiltinChoiceRepairReport is the operator-facing result of ensuring the
// static choices declared by built-in model specifications.
type BuiltinChoiceRepairReport struct {
	DryRun      bool                      `json:"dry_run"`
	Checked     int                       `json:"checked"`
	AddedValues int                       `json:"added_values"`
	Attributes  []BuiltinChoiceRepairItem `json:"attributes"`
}

// EnsureBuiltinChoices adds missing static choice values to existing shared
// attributes without removing or rewriting any operator-managed value. Some
// attributes are shared with legacy models (for example cluster_type is also
// used by db_cluster), so the repair is additive and idempotent. It is an
// explicit maintenance action; missing attributes or non-choice attributes are
// left for bootstrap/compatibility reporting rather than guessed at.
func (u *Usecase) EnsureBuiltinChoices(ctx context.Context, models []cibiz.BuiltinModelSpec, dryRun bool) (*BuiltinChoiceRepairReport, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	report := &BuiltinChoiceRepairReport{
		DryRun:     dryRun,
		Attributes: []BuiltinChoiceRepairItem{},
	}
	seenAttrs := map[string]bool{}
	for _, modelSpec := range models {
		for _, attrSpec := range modelSpec.Attributes {
			if len(attrSpec.Choices) == 0 || seenAttrs[attrSpec.Name] {
				continue
			}
			seenAttrs[attrSpec.Name] = true
			report.Checked++
			attr, err := u.repo.GetAttributeByName(ctx, attrSpec.Name)
			if err != nil {
				return nil, err
			}
			if attr == nil {
				continue
			}
			if !attr.IsChoice {
				return nil, fmt.Errorf("builtin choice repair: attribute %s is not a choice attribute", attrSpec.Name)
			}
			byAttr, err := u.repo.ChoiceValues(ctx, []model.ID{attr.ID})
			if err != nil {
				return nil, err
			}
			existingValues := byAttr[attr.ID]
			existing := make(map[string]bool, len(existingValues))
			effective := make([]ChoiceValue, 0, len(existingValues)+len(attrSpec.Choices))
			for _, cv := range existingValues {
				existing[fmt.Sprint(cv.Value)] = true
				effective = append(effective, cv)
			}
			missingNames := make([]string, 0)
			missingChoices := make([]cibiz.BuiltinChoice, 0)
			for _, choice := range attrSpec.Choices {
				if existing[choice.Value] {
					continue
				}
				missingNames = append(missingNames, choice.Value)
				missingChoices = append(missingChoices, choice)
			}
			if len(missingChoices) == 0 {
				continue
			}
			item := BuiltinChoiceRepairItem{
				Attribute:      attrSpec.Name,
				AttributeID:    attr.ID,
				ExistingValues: len(existingValues),
				MissingValues:  missingNames,
			}
			if !dryRun {
				for _, choice := range missingChoices {
					label := choice.Label
					if label == "" {
						label = choice.Value
					}
					effective = append(effective, ChoiceValue{
						Value:  choice.Value,
						Option: map[string]any{"label": label},
					})
				}
				if _, err := u.UpdateAttribute(ctx, UpdateAttributeInput{
					ID:          attr.ID,
					ChoiceValue: &effective,
				}); err != nil {
					return nil, fmt.Errorf("builtin choice repair: update %s: %w", attrSpec.Name, err)
				}
				item.AddedValues = append([]string{}, missingNames...)
				report.AddedValues += len(missingNames)
			}
			report.Attributes = append(report.Attributes, item)
		}
	}
	return report, nil
}
