package citype

import (
	"context"
	"fmt"
	"sort"
	"strings"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// SchemaCompatibilityIssue describes one mismatch between the built-in model
// contract and a deployment's live schema. Errors make the deployment
// incompatible with the contract; warnings are operator-visible drift that the
// built-in bootstrap deliberately does not overwrite.
type SchemaCompatibilityIssue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

// SchemaCompatibilityReport is the read-only result of checking built-in model,
// attribute, relation and vocabulary contracts against the current database.
type SchemaCompatibilityReport struct {
	Compatible          bool                       `json:"compatible"`
	ModelsChecked       int                        `json:"models_checked"`
	RelationsChecked    int                        `json:"relations_checked"`
	VocabularyChecked   int                        `json:"vocabulary_checked"`
	VocabularySupported bool                       `json:"vocabulary_supported"`
	Errors              int                        `json:"errors"`
	Warnings            int                        `json:"warnings"`
	Issues              []SchemaCompatibilityIssue `json:"issues"`
}

type relationTypeByNameRepo interface {
	RelationTypeByName(ctx context.Context, name string) (*citypemodel.RelationType, error)
}

func (u *Usecase) CheckBuiltinCompatibility(ctx context.Context, models []cibiz.BuiltinModelSpec, relations []cibiz.BuiltinRelationSpec) (*SchemaCompatibilityReport, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	report := &SchemaCompatibilityReport{
		ModelsChecked:       len(models),
		RelationsChecked:    len(relations),
		VocabularySupported: false,
		Issues:              []SchemaCompatibilityIssue{},
	}
	add := func(severity, code, subject, message string) {
		if severity == "error" {
			report.Errors++
		} else {
			report.Warnings++
		}
		report.Issues = append(report.Issues, SchemaCompatibilityIssue{
			Severity: severity, Code: code, Subject: subject, Message: message,
		})
	}

	types, err := u.repo.ListTypes(ctx, ListFilter{})
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: list models: %w", err)
	}
	byName := make(map[string]citypemodel.CIType, len(types))
	typeNameByID := make(map[model.ID]string, len(types))
	typeIDs := make([]model.ID, 0, len(types))
	for _, t := range types {
		byName[t.Name] = t
		typeNameByID[t.ID] = t.Name
		typeIDs = append(typeIDs, t.ID)
	}

	bindings, err := u.repo.BindingsForTypes(ctx, typeIDs)
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: list bindings: %w", err)
	}
	attrIDs := make([]model.ID, 0, len(bindings))
	seenAttrID := map[model.ID]bool{}
	for _, b := range bindings {
		if !seenAttrID[b.AttrID] {
			seenAttrID[b.AttrID] = true
			attrIDs = append(attrIDs, b.AttrID)
		}
	}
	attrsByID, err := u.repo.AttributesByID(ctx, attrIDs)
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: load attributes: %w", err)
	}
	bindingByType := map[model.ID]map[string]citypemodel.CITypeAttribute{}
	for _, b := range bindings {
		attr, ok := attrsByID[b.AttrID]
		if !ok {
			continue
		}
		if bindingByType[b.TypeID] == nil {
			bindingByType[b.TypeID] = map[string]citypemodel.CITypeAttribute{}
		}
		bindingByType[b.TypeID][attr.Name] = b
	}

	// Resolve the shared attribute dictionary by name once. Choice value checks
	// are batched by attribute id after this pass.
	attrsByName := make(map[string]citypemodel.Attribute, len(attrsByID))
	choiceAttrIDs := []model.ID{}
	seenChoice := map[model.ID]bool{}
	for _, a := range attrsByID {
		attrsByName[a.Name] = a
		if a.IsChoice && !seenChoice[a.ID] {
			seenChoice[a.ID] = true
			choiceAttrIDs = append(choiceAttrIDs, a.ID)
		}
	}
	choicesByAttrID, err := u.repo.ChoiceValues(ctx, choiceAttrIDs)
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: load choices: %w", err)
	}

	for _, spec := range models {
		t, exists := byName[spec.Name]
		if !exists {
			add("error", "missing_model", spec.Name, fmt.Sprintf("built-in model %q is missing", spec.Name))
			continue
		}
		if spec.UniqueKey != "" {
			if unique, ok := attrsByID[t.UniqueID]; ok && unique.Name != spec.UniqueKey && !containsString(spec.LegacyUniqueKeys, unique.Name) {
				add("warning", "unique_key_mismatch", spec.Name, fmt.Sprintf("unique key is %q, contract expects %q", unique.Name, spec.UniqueKey))
			}
		}
		if spec.ShowKey != "" && t.ShowID != nil {
			if show, ok := attrsByID[*t.ShowID]; ok && show.Name != spec.ShowKey && !containsString(spec.LegacyShowKeys, show.Name) {
				add("warning", "show_key_mismatch", spec.Name, fmt.Sprintf("show key is %q, contract expects %q", show.Name, spec.ShowKey))
			}
		}
		for _, attr := range spec.Attributes {
			subject := spec.Name + "." + attr.Name
			dictAttr, inDict := attrsByName[attr.Name]
			if !inDict {
				add("error", "missing_attribute", subject, "built-in attribute is missing from the dictionary")
				continue
			}
			binding, bound := bindingByType[t.ID][attr.Name]
			if !bound {
				add("error", "missing_binding", subject, "attribute exists in the dictionary but is not bound to the model")
			}
			referenceMatches := attr.ReferenceTypeName != "" && dictAttr.IsReference &&
				dictAttr.ReferenceTypeID != nil && typeNameByID[*dictAttr.ReferenceTypeID] == attr.ReferenceTypeName
			if dictAttr.ValueType != attr.ValueType && !referenceMatches {
				add("error", "attribute_type_mismatch", subject, fmt.Sprintf("value type is %q, contract expects %q", dictAttr.ValueType, attr.ValueType))
			}
			if attr.ReferenceTypeName != "" && dictAttr.IsReference && !referenceMatches {
				actual := ""
				if dictAttr.ReferenceTypeID != nil {
					actual = typeNameByID[*dictAttr.ReferenceTypeID]
				}
				add("error", "attribute_reference_mismatch", subject, fmt.Sprintf("reference model is %q, contract expects %q", actual, attr.ReferenceTypeName))
			}
			if dictAttr.IsList != attr.IsList {
				add("warning", "attribute_list_mismatch", subject, fmt.Sprintf("is_list is %t, contract expects %t", dictAttr.IsList, attr.IsList))
			}
			if dictAttr.IsUnique != attr.IsUnique && !(attr.LegacyNonUnique && !dictAttr.IsUnique) {
				add("warning", "attribute_unique_mismatch", subject, fmt.Sprintf("is_unique is %t, contract expects %t", dictAttr.IsUnique, attr.IsUnique))
			}
			if bound {
				if attr.Required && !binding.IsRequired {
					add("warning", "binding_required_mismatch", subject, "binding is not required; contract declares it required")
				}
				if attr.Ownership != "" && binding.Ownership != attr.Ownership && !containsString(attr.LegacyOwnerships, binding.Ownership) {
					add("warning", "binding_ownership_mismatch", subject, fmt.Sprintf("ownership is %q, contract expects %q", binding.Ownership, attr.Ownership))
				}
			}
			if len(attr.Choices) > 0 {
				if !dictAttr.IsChoice {
					add("error", "attribute_choice_mismatch", subject, "contract declares static choices but the attribute is not a choice")
					continue
				}
				actual := map[string]bool{}
				for _, cv := range choicesByAttrID[dictAttr.ID] {
					actual[fmt.Sprint(cv.Value)] = true
				}
				expected := make([]string, 0, len(attr.Choices))
				for _, c := range attr.Choices {
					expected = append(expected, c.Value)
				}
				sort.Strings(expected)
				for _, value := range expected {
					if !actual[value] {
						add("error", "missing_choice_value", subject+"="+value, "contract choice value is missing")
					}
				}
			}
		}
	}

	// Relation rules: both models must exist and the pair must carry the
	// expected vocabulary and cardinality. Existing operator choices are
	// reported as warnings rather than errors because the bootstrap never
	// overwrites them.
	typeRelations, err := u.repo.ListTypeRelations(ctx, TypeRelationFilter{})
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: list model relations: %w", err)
	}
	rtIDs := make([]model.ID, 0, len(typeRelations))
	seenRT := map[model.ID]bool{}
	for _, rel := range typeRelations {
		if !seenRT[rel.RelationTypeID] {
			seenRT[rel.RelationTypeID] = true
			rtIDs = append(rtIDs, rel.RelationTypeID)
		}
	}
	relationTypes, err := u.repo.RelationTypesByID(ctx, rtIDs)
	if err != nil {
		return nil, fmt.Errorf("cmdb schema compatibility: load relation types: %w", err)
	}
	type pairKey struct{ parent, child model.ID }
	byPair := make(map[pairKey]citypemodel.CITypeRelation, len(typeRelations))
	for _, rel := range typeRelations {
		byPair[pairKey{rel.ParentID, rel.ChildID}] = rel
	}
	for _, spec := range relations {
		subject := spec.ParentModel + "->" + spec.ChildModel
		parent, parentOK := byName[spec.ParentModel]
		child, childOK := byName[spec.ChildModel]
		if !parentOK || !childOK {
			// missing_model already reports the absent endpoint.
			continue
		}
		rel, ok := byPair[pairKey{parent.ID, child.ID}]
		if !ok {
			add("error", "missing_relation", subject, "expected model relation is missing")
			continue
		}
		rt, rtOK := relationTypes[rel.RelationTypeID]
		if !rtOK {
			add("error", "missing_relation_type", subject, "model relation references a missing relation type")
		} else if rt.Name != spec.RelationTypeName {
			add("warning", "relation_type_mismatch", subject, fmt.Sprintf("relation type is %q, contract expects %q", rt.Name, spec.RelationTypeName))
		}
		actualConstraint := ""
		if rel.Constraint != nil {
			actualConstraint = strings.TrimSpace(*rel.Constraint)
		}
		if actualConstraint != string(spec.Constraint) && !legacyConstraintMatches(spec.LegacyConstraints, actualConstraint) {
			add("warning", "relation_constraint_mismatch", subject, fmt.Sprintf("constraint is %q, contract expects %q", actualConstraint, spec.Constraint))
		}
	}

	if lookup, ok := u.repo.(relationTypeByNameRepo); ok {
		report.VocabularySupported = true
		vocab := cibiz.TargetRelationTypes()
		report.VocabularyChecked = len(vocab)
		for _, spec := range vocab {
			rt, err := lookup.RelationTypeByName(ctx, spec.Name)
			if err != nil {
				return nil, fmt.Errorf("cmdb schema compatibility: lookup relation type %s: %w", spec.Name, err)
			}
			if rt == nil {
				add("warning", "missing_vocabulary", spec.Name, "managed relation vocabulary word is not provisioned")
				continue
			}
			if rt.Direction != "" && rt.Direction != spec.Direction {
				add("warning", "vocabulary_direction_mismatch", spec.Name, fmt.Sprintf("direction is %q, vocabulary expects %q", rt.Direction, spec.Direction))
			}
			if rt.PropagatesDefault != spec.Propagates {
				add("warning", "vocabulary_propagation_mismatch", spec.Name, fmt.Sprintf("propagates is %t, vocabulary expects %t", rt.PropagatesDefault, spec.Propagates))
			}
			if rt.WeightDefault != spec.Weight {
				add("warning", "vocabulary_weight_mismatch", spec.Name, fmt.Sprintf("weight is %.2f, vocabulary expects %.2f", rt.WeightDefault, spec.Weight))
			}
		}
	}
	report.Compatible = report.Errors == 0
	return report, nil
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func legacyConstraintMatches(values []model.Constraint, actual string) bool {
	for _, v := range values {
		if string(v) == actual {
			return true
		}
	}
	return false
}
