package ci

import (
	"context"
	"fmt"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

// validateEntityWrite runs the semantic rules against the resulting state of a
// write. Updates merge the stored values so patching one field (for example
// tenancy) still sees the existing host_kind.
func (u *Usecase) validateEntityWrite(ctx context.Context, set *AttributeSet, ciID model.ID, values map[model.ID]any, mode SemanticWriteMode) error {
	if set == nil {
		return nil
	}
	// The catalogue numeric limits need only the supplied value.
	if set.Type.Name == "service_endpoint" || set.Type.Name == "deployment_group" || set.Type.Name == "monitor_target" || set.Type.Name == "message_topic" || set.Type.Name == "slo" {
		return ValidateEntitySemantics(set, values, mode)
	}
	if set.Type.Name != "host" && set.Type.Name != "platform" && set.Type.Name != "cluster" {
		return nil
	}
	if !needsSemanticValidation(set) {
		return nil
	}
	checkValues := values
	if mode == SemanticWriteUpdate && ciID > 0 && u.repo != nil {
		merged := make(map[model.ID]any, len(values))
		rows, err := u.repo.ValueRowsForCIs(ctx, []model.ID{ciID})
		if err != nil {
			return fmt.Errorf("cmdb ci: load semantic state for CI %d: %w", ciID, err)
		}
		for _, row := range rows[ciID] {
			merged[row.AttrID] = documentValue(row)
		}
		for id, raw := range values {
			merged[id] = raw
		}
		checkValues = merged
	}
	return ValidateEntitySemantics(set, checkValues, mode)
}

// validateRelationWrite loads both endpoints' models and values and applies
// the relation-level semantic rules. Missing models/values are treated as an
// unclassified legacy endpoint rather than guessed here; the model-pair rule
// and required constraints still apply.
func (u *Usecase) validateRelationWrite(ctx context.Context, first, second *cimodel.CI, relationTypeName string) error {
	if u.types == nil || u.repo == nil || first == nil || second == nil || !isSemanticRelationType(relationTypeName) {
		return nil
	}
	firstSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(first.TypeID))
	if err != nil {
		return err
	}
	if firstSet == nil {
		return fmt.Errorf("%w: model %d", ErrTypeNotFound, first.TypeID)
	}
	secondSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(second.TypeID))
	if err != nil {
		return err
	}
	if secondSet == nil {
		return fmt.Errorf("%w: model %d", ErrTypeNotFound, second.TypeID)
	}
	if !needsSemanticRelationValidation(firstSet, secondSet) {
		return nil
	}
	firstValues, secondValues := map[model.ID]any{}, map[model.ID]any{}
	rows, err := u.repo.ValueRowsForCIs(ctx, []model.ID{first.ID, second.ID})
	if err != nil {
		return fmt.Errorf("cmdb ci: load semantic relation state for CIs %d,%d: %w", first.ID, second.ID, err)
	}
	for _, row := range rows[first.ID] {
		firstValues[row.AttrID] = documentValue(row)
	}
	for _, row := range rows[second.ID] {
		secondValues[row.AttrID] = documentValue(row)
	}
	return ValidateRelationSemantics(relationTypeName, firstSet.Type.Name, secondSet.Type.Name, firstSet, secondSet, firstValues, secondValues)
}

// relationTypeName resolves the vocabulary name of the edge being written.
// When the caller supplies an explicit type different from the pair's default,
// the explicit type's name is looked up and validated; otherwise the pair rule
// supplies the name.
func (u *Usecase) relationTypeName(ctx context.Context, rule TypeRelationRule, requestedID model.ID) (string, error) {
	// Always validate against the model-pair rule first. An explicit relation
	// type may label the edge, but it must not be able to select a weaker
	// semantic rule that bypasses the pair contract.
	pairName := rule.RelationTypeName
	if pairName == "" && rule.RelationTypeID != 0 && u.repo != nil {
		types, err := u.repo.RelationTypesByID(ctx, []model.ID{rule.RelationTypeID})
		if err != nil {
			return "", fmt.Errorf("cmdb ci: resolve relation type %d: %w", rule.RelationTypeID, err)
		}
		rt, ok := types[rule.RelationTypeID]
		if !ok {
			return "", fmt.Errorf("%w: relation type %d", ErrRelationTypeUndeclared, rule.RelationTypeID)
		}
		pairName = rt.Name
	}
	if requestedID == 0 || requestedID == rule.RelationTypeID {
		return pairName, nil
	}
	if u.repo == nil {
		return pairName, nil
	}
	types, err := u.repo.RelationTypesByID(ctx, []model.ID{requestedID})
	if err != nil {
		return "", fmt.Errorf("cmdb ci: resolve relation type %d: %w", requestedID, err)
	}
	rt, ok := types[requestedID]
	if !ok {
		return "", fmt.Errorf("%w: relation type %d", ErrRelationTypeUndeclared, requestedID)
	}
	if isSemanticRelationType(pairName) || isSemanticRelationType(rt.Name) {
		if rt.Name != pairName {
			return "", fmt.Errorf("%w: relation type %q must match model pair rule %q", ErrRelationSemantics, rt.Name, pairName)
		}
	}
	return pairName, nil
}

func isSemanticRelationType(name string) bool {
	switch name {
	case "RUNS_ON", "DEPLOYED_TO", "HAS_MEMBER", "HAS_LOCATION", "POWERED_BY":
		return true
	}
	return false
}

func needsSemanticValidation(set *AttributeSet) bool {
	return hasAttribute(set, AttrHostKind) || hasAttribute(set, AttrPlatformType) || hasAttribute(set, AttrClusterType)
}

func needsSemanticRelationValidation(firstSet, secondSet *AttributeSet) bool {
	return needsSemanticValidation(firstSet) || needsSemanticValidation(secondSet)
}

// validateRelationSpecsForWrite applies relation semantic checks to edges that
// are written in the same transaction as a new CI (discovery/import paths),
// using the new CI's incoming values instead of a stored row.
func (u *Usecase) validateRelationSpecsForWrite(ctx context.Context, set *AttributeSet, newValues map[model.ID]any, relations []RelationSpec, valueCache map[model.ID]map[model.ID]any) error {
	if len(relations) == 0 || u.repo == nil || u.types == nil {
		return nil
	}
	for _, rel := range relations {
		if rel.RelationTypeID == 0 || rel.PeerCIID == 0 {
			continue
		}
		peerSet, err := u.types.ResolveForCI(ctx, fmt.Sprint(rel.PeerTypeID))
		if err != nil {
			return err
		}
		if peerSet == nil {
			continue
		}
		firstSet, secondSet := set, peerSet
		if !rel.DiscoveredIsFirst {
			firstSet, secondSet = peerSet, set
		}
		if !needsSemanticRelationValidation(firstSet, secondSet) {
			continue
		}
		types, err := u.repo.RelationTypesByID(ctx, []model.ID{rel.RelationTypeID})
		if err != nil {
			return fmt.Errorf("cmdb ci: resolve relation type %d: %w", rel.RelationTypeID, err)
		}
		rt, ok := types[rel.RelationTypeID]
		if !ok {
			return fmt.Errorf("%w: relation type %d", ErrRelationTypeUndeclared, rel.RelationTypeID)
		}
		peerValues := map[model.ID]any{}
		if valueCache != nil {
			if cached, ok := valueCache[rel.PeerCIID]; ok {
				peerValues = cached
			}
		}
		if _, loaded := valueCache[rel.PeerCIID]; !loaded && valueCache != nil {
			rows, err := u.repo.ValueRowsForCIs(ctx, []model.ID{rel.PeerCIID})
			if err != nil {
				return fmt.Errorf("cmdb ci: load semantic state for peer CI %d: %w", rel.PeerCIID, err)
			}
			peerValues = map[model.ID]any{}
			for _, row := range rows[rel.PeerCIID] {
				peerValues[row.AttrID] = documentValue(row)
			}
			valueCache[rel.PeerCIID] = peerValues
		} else if valueCache == nil {
			rows, err := u.repo.ValueRowsForCIs(ctx, []model.ID{rel.PeerCIID})
			if err != nil {
				return fmt.Errorf("cmdb ci: load semantic state for peer CI %d: %w", rel.PeerCIID, err)
			}
			for _, row := range rows[rel.PeerCIID] {
				peerValues[row.AttrID] = documentValue(row)
			}
		}
		firstValues, secondValues := newValues, peerValues
		if !rel.DiscoveredIsFirst {
			firstValues, secondValues = peerValues, newValues
		}
		if err := ValidateRelationSemantics(rt.Name, firstSet.Type.Name, secondSet.Type.Name, firstSet, secondSet, firstValues, secondValues); err != nil {
			return err
		}
	}
	return nil
}
