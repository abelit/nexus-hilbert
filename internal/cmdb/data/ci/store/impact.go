package store

import (
	"context"
	"fmt"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

var _ cibiz.ImpactGraphRepo = (*Repo)(nil)

// ImpactEdges returns every live relation touching the given instances, with
// both endpoint models and the relation vocabulary semantics needed to decide
// propagation. Edges whose endpoint is deleted or whose relation type is gone
// are omitted rather than returned as uninterpretable rows.
func (r *Repo) ImpactEdges(ctx context.Context, ciIDs []model.ID) ([]cibiz.ImpactEdge, error) {
	if len(ciIDs) == 0 {
		return nil, nil
	}
	var rows []cimodel.Relation
	if err := r.db.WithContext(ctx).
		Where("first_ci_id IN ? OR second_ci_id IN ?", ciIDs, ciIDs).
		Order("id").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci: impact edges: load relations: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	endpointIDs := make([]model.ID, 0, len(rows)*2)
	seenEndpoint := map[model.ID]bool{}
	relationTypeIDs := make([]model.ID, 0, len(rows))
	seenType := map[model.ID]bool{}
	for _, row := range rows {
		for _, id := range []model.ID{row.FirstCIID, row.SecondCIID} {
			if id != 0 && !seenEndpoint[id] {
				seenEndpoint[id] = true
				endpointIDs = append(endpointIDs, id)
			}
		}
		if row.RelationTypeID != 0 && !seenType[row.RelationTypeID] {
			seenType[row.RelationTypeID] = true
			relationTypeIDs = append(relationTypeIDs, row.RelationTypeID)
		}
	}
	types, err := r.TypeIDsForInstances(ctx, endpointIDs)
	if err != nil {
		return nil, err
	}
	relationTypes, err := r.RelationTypesByID(ctx, relationTypeIDs)
	if err != nil {
		return nil, err
	}

	names := make(map[model.ID]string)
	for _, rt := range relationTypes {
		if rt.Name != "DEPLOYED_TO" && rt.Name != "POWERED_BY" && rt.Name != "RUNS_ON" {
			continue
		}
		var selected []citypemodel.CIType
		ids := make([]model.ID, 0)
		for _, id := range types {
			if _, ok := names[id]; !ok {
				ids = append(ids, id)
				names[id] = ""
			}
		}
		if err := r.db.WithContext(ctx).Select("id", "name").Where("id IN ?", ids).Find(&selected).Error; err != nil {
			return nil, fmt.Errorf("load impact model names: %w", err)
		}
		for _, t := range selected {
			names[t.ID] = t.Name
		}
		break
	}
	out := make([]cibiz.ImpactEdge, 0, len(rows))
	for _, row := range rows {
		firstType, firstLive := types[row.FirstCIID]
		secondType, secondLive := types[row.SecondCIID]
		if !firstLive || !secondLive {
			continue
		}
		rt, ok := relationTypes[row.RelationTypeID]
		if !ok {
			continue
		}
		propagates := rt.PropagatesDefault
		weight := rt.WeightDefault
		if cibiz.RequiresImpactAggregation(rt.Name, names[firstType], names[secondType]) {
			propagates = false
			weight = 0
		}
		out = append(out, cibiz.ImpactEdge{
			RelationID:            row.ID,
			FirstCIID:             row.FirstCIID,
			SecondCIID:            row.SecondCIID,
			FirstTypeID:           firstType,
			SecondTypeID:          secondType,
			RelationTypeID:        row.RelationTypeID,
			RelationTypeName:      rt.Name,
			RelationTypeCategory:  rt.Category,
			RelationTypeDirection: rt.Direction,
			Propagates:            &propagates,
			Weight:                &weight,
			EvidenceSource:        row.EvidenceSource,
			Confidence:            row.Confidence,
			ObservedAt:            row.ObservedAt,
			ValidFrom:             row.ValidFrom,
			ValidTo:               row.ValidTo,
			PropsJSON:             row.PropsJSON,
		})
	}
	return out, nil
}
