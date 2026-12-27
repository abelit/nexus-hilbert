package citype

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	value "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

// This opt-in catalogue contains only the approved physical additions.
// Never import the review snapshot or materialize its query projections.
//
//go:embed aiops_catalog.json
var aiopsCatalogue string

//go:embed aiops_resilience.json
var resilienceCatalogue string

type catalogAttribute struct {
	Name, Alias, Kind string
	Shared            bool
}
type catalogModel struct {
	Name, Alias, Key, Definition, Description, Group, Layer string
	Fields                                                  []string
}
type catalogRule struct{ ID, Src, Predicate, Dst, Cardinality string }
type catalog struct {
	Attributes         []catalogAttribute
	Shared, Curated    []string
	Models, Extensions []catalogModel
	Rules              []catalogRule
}

// AIOpsChanges counts inserts. Groups contains only newly created models,
// for the store to attach in the same transaction without moving old members.
type AIOpsChanges struct {
	Models, Attributes, Bindings, Rules int
	RepairedRuleID                      model.ID            `json:"repaired_rule_id,omitempty"`
	Groups                              map[model.ID]string `json:"-"`
}

// InstallAIOpsCatalog requires a transaction-bound repository. Any conflict
// aborts the entire installation, including history records.
func (u *Usecase) InstallAIOpsCatalog(ctx context.Context, resilience bool) (*AIOpsChanges, error) {
	var c catalog
	if err := json.Unmarshal([]byte(aiopsCatalogue), &c); err != nil {
		return nil, fmt.Errorf("decode AIOps catalogue: %w", err)
	}
	if resilience {
		var extra catalog
		if err := json.Unmarshal([]byte(resilienceCatalogue), &extra); err != nil {
			return nil, fmt.Errorf("decode resilience catalogue: %w", err)
		}
		c.Attributes = append(c.Attributes, extra.Attributes...)
		c.Models = append(c.Models, extra.Models...)
		c.Extensions = append(c.Extensions, extra.Extensions...)
		c.Curated = append(c.Curated, extra.Curated...)
		c.Rules = append(c.Rules, extra.Rules...)
	}
	out := &AIOpsChanges{Groups: make(map[model.ID]string)}
	commonOut := &BuiltinModelResult{Created: []string{}, Existing: []string{}}
	if err := u.ensureCommonModelFieldAttributes(ctx, 0, commonOut); err != nil {
		return nil, fmt.Errorf("common model fields: %w", err)
	}
	ids := make(map[string]model.ID, len(c.Attributes))
	for _, a := range c.Attributes {
		if _, exists := ids[a.Name]; exists {
			return nil, fmt.Errorf("duplicate attribute %q in catalogue", a.Name)
		}
		id, err := u.catalogAttribute(ctx, a, out)
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %w", a.Name, err)
		}
		ids[a.Name] = id
	}
	for _, m := range append(c.Models, c.Extensions...) {
		if err := u.catalogModel(ctx, m, c, ids, out); err != nil {
			return nil, fmt.Errorf("model %s: %w", m.Name, err)
		}
	}
	for _, r := range c.Rules {
		if err := u.catalogRule(ctx, r, out); err != nil {
			return nil, fmt.Errorf("rule %s (%s %s %s): %w", r.ID, r.Src, r.Predicate, r.Dst, err)
		}
	}
	return out, nil
}

func (u *Usecase) catalogAttribute(ctx context.Context, spec catalogAttribute, out *AIOpsChanges) (model.ID, error) {
	kind, ok := map[string]value.ValueType{"key": value.TypeText, "text": value.TypeText, "datetime": value.TypeDateTime, "int": value.TypeInt, "float": value.TypeFloat}[spec.Kind]
	if !ok {
		return 0, fmt.Errorf("unknown kind %q", spec.Kind)
	}
	unique := spec.Kind == "key"
	attr, err := u.repo.GetAttributeByName(ctx, spec.Name)
	if err != nil {
		return 0, err
	}
	if attr != nil {
		if attr.DeletedAt != nil || attr.Name != spec.Name || attr.ValueType != string(kind) || attr.IsUnique != unique || (unique && !attr.IsIndex) ||
			attr.IsList || attr.IsPassword || attr.IsFile || attr.IsReference || attr.IsComputed || attr.IsLink || attr.IsBool || attr.IsDynamic ||
			(!spec.Shared && (attr.IsChoice || attr.Alias != spec.Alias)) {
			return 0, fmt.Errorf("incompatible dictionary entry %d", attr.ID)
		}
		return attr.ID, nil
	}
	if spec.Shared {
		return 0, fmt.Errorf("missing shared dictionary entry")
	}
	created, err := u.CreateAttribute(ctx, CreateAttributeInput{Name: spec.Name, Alias: spec.Alias, ValueType: string(kind), IsUnique: unique, IsIndex: unique})
	if err != nil {
		return 0, err
	}
	out.Attributes++
	return created.ID, nil
}

func (u *Usecase) catalogModel(ctx context.Context, m catalogModel, c catalog, ids map[string]model.ID, out *AIOpsChanges) error {
	t, err := u.repo.GetTypeByName(ctx, m.Name)
	if err != nil {
		return err
	}
	fields := m.Fields
	createdModel := false
	if m.Key != "" {
		fields = slices.Concat(c.Shared, fields)
		if t == nil {
			created, err := u.Create(ctx, CreateInput{Name: m.Name, Alias: m.Alias, Definition: &m.Definition, Description: &m.Description, UniqueKey: m.Key, ShowKey: "name", Layer: m.Layer, SkipCommonFields: true})
			if err != nil {
				return err
			}
			t = &created.Type
			createdModel = true
			out.Groups[t.ID] = m.Group
			out.Models++
			out.Bindings++ // Create always binds the key.
			if m.Name != "business_journey" && m.Name != "slo" {
				owner := ct.OwnershipSystem
				if _, err := u.UpdateBindings(ctx, UpdateBindingsInput{TypeRef: m.Name, Changes: []BindingChange{{AttrID: t.UniqueID, Ownership: &owner}}}); err != nil {
					return err
				}
			}
		}
		if t.UniqueID != ids[m.Key] || t.Definition == nil || *t.Definition == "" || t.Description == nil || *t.Description == "" {
			return fmt.Errorf("incompatible identity or missing documentation")
		}
	}
	if t == nil || t.DeletedAt != nil || t.Name != m.Name {
		return fmt.Errorf("missing exact model code")
	}
	// Skip inherited bindings too. Shadowing an inherited field changes its
	// ownership and requiredness even if no stored value was modified.
	effective, err := u.ListTypeAttributes(ctx, m.Name)
	if err != nil {
		return err
	}
	seen := map[model.ID]bool{}
	for _, a := range effective.Attributes {
		seen[a.ID] = true
	}
	byOwner := map[string][]model.ID{}
	for _, name := range fields {
		id := ids[name]
		if id == 0 {
			return fmt.Errorf("unknown attribute %s", name)
		}
		if seen[id] {
			continue
		}
		owner := ct.OwnershipSourceOwned
		if slices.Contains(c.Curated, name) || m.Name == "business_journey" || m.Name == "slo" {
			owner = ct.OwnershipCurated
		}
		byOwner[owner] = append(byOwner[owner], id)
	}
	for _, owner := range []string{ct.OwnershipCurated, ct.OwnershipSourceOwned} {
		if len(byOwner[owner]) == 0 {
			continue
		}
		show := m.Key != ""
		added, err := u.BindAttributes(ctx, BindAttributesInput{TypeRef: m.Name, AttrIDs: byOwner[owner], Ownership: &owner, DefaultShow: &show})
		if err != nil {
			return err
		}
		out.Bindings += len(added)
	}
	if createdModel {
		if err := u.bindMissingCommonModelFields(ctx, t.ID, 0); err != nil {
			return fmt.Errorf("bind common fields: %w", err)
		}
	}
	return nil
}

func (u *Usecase) catalogRule(ctx context.Context, r catalogRule, out *AIOpsChanges) error {
	src, err := u.repo.GetTypeByName(ctx, r.Src)
	if err != nil {
		return err
	}
	dst, err := u.repo.GetTypeByName(ctx, r.Dst)
	if err != nil {
		return err
	}
	if src == nil || dst == nil || src.DeletedAt != nil || dst.DeletedAt != nil || src.Name != r.Src || dst.Name != r.Dst {
		return fmt.Errorf("missing exact endpoint model")
	}
	constraint, ok := map[string]model.Constraint{"1:N": model.ConstraintOne2Many, "M:N": model.ConstraintMany2Many}[r.Cardinality]
	if !ok {
		return fmt.Errorf("unsupported cardinality %q", r.Cardinality)
	}
	vocab, ok := cibiz.TargetRelationType(r.Predicate)
	if !ok {
		return fmt.Errorf("unknown predicate")
	}
	rt, err := u.repo.EnsureRelationType(ctx, vocab)
	if err != nil {
		return err
	}
	if rt.DeletedAt != nil || rt.Name != r.Predicate || rt.Deprecated || rt.Direction != vocab.Direction || (!vocab.Propagates && rt.PropagatesDefault) {
		return fmt.Errorf("incompatible relation vocabulary %d", rt.ID)
	}
	old, err := u.repo.TypeRelationByPair(ctx, src.ID, dst.ID)
	if err != nil {
		return err
	}
	if old != nil {
		if old.DeletedAt != nil || old.RelationTypeID != rt.ID || old.Constraint == nil || *old.Constraint != string(constraint) {
			return fmt.Errorf("conflicting existing rule %d", old.ID)
		}
		return nil
	}
	_, err = u.SaveTypeRelation(ctx, TypeRelationInput{ParentRef: r.Src, ChildRef: r.Dst, RelationTypeID: rt.ID, Constraint: string(constraint), AllowSelf: r.ID == "R022" && r.Src == "service_endpoint" && r.Predicate == "ROUTES_TO"})
	if err != nil {
		return err
	}
	out.Rules++
	return nil
}
