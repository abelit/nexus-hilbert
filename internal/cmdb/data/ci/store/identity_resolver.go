package store

import (
	"context"
	"fmt"
	"sort"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
)

var _ cibiz.IdentityResolverRepo = (*ProjectionRepo)(nil)

// ResolveExternalIdentities resolves exact identity tuples, or with an empty
// entity_type searches across entity types and reports ambiguous when more
// than one distinct CI matches. It is read-only and never creates or changes
// an identity.
func (r *ProjectionRepo) ResolveExternalIdentities(ctx context.Context, sourceSystem string, queries []cibiz.IdentityResolveQuery) ([]cibiz.IdentityResolution, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	if len(queries) == 0 {
		return []cibiz.IdentityResolution{}, nil
	}
	sourceIDs := make([]string, 0, len(queries))
	seen := make(map[string]bool, len(queries))
	for _, q := range queries {
		if !seen[q.SourceID] {
			seen[q.SourceID] = true
			sourceIDs = append(sourceIDs, q.SourceID)
		}
	}
	identities := make(map[string][]projectionmodel.ExternalIdentity, len(sourceIDs))
	var rows []projectionmodel.ExternalIdentity
	if err := r.db.WithContext(ctx).
		Where("source_system = ? AND source_id IN ?", sourceSystem, sourceIDs).
		Order("id").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb identity resolver: load identities: %w", err)
	}
	for _, row := range rows {
		identities[row.SourceID] = append(identities[row.SourceID], row)
	}

	// Load the live CI ids once. A mapping whose CI is gone is stale, not a
	// match and not silently dropped.
	ciIDs := make([]model.ID, 0, len(rows))
	seenCI := make(map[model.ID]bool, len(rows))
	for _, row := range rows {
		if row.CIID == 0 || seenCI[row.CIID] {
			continue
		}
		seenCI[row.CIID] = true
		ciIDs = append(ciIDs, row.CIID)
	}
	liveCI := make(map[model.ID]bool, len(ciIDs))
	if len(ciIDs) > 0 {
		var existing []cimodel.CI
		if err := r.db.WithContext(ctx).
			Select("id").
			Where("id IN ? AND delete_marker = 0 AND deleted_at IS NULL", ciIDs).
			Find(&existing).Error; err != nil {
			return nil, fmt.Errorf("cmdb identity resolver: load CIs: %w", err)
		}
		for _, ci := range existing {
			liveCI[ci.ID] = true
		}
	}

	confidence := 1.0
	out := make([]cibiz.IdentityResolution, 0, len(queries))
	for _, q := range queries {
		res := cibiz.IdentityResolution{
			SourceSystem: sourceSystem,
			EntityType:   q.EntityType,
			SourceID:     q.SourceID,
			Status:       cibiz.IdentityResolutionUnmatched,
			Reason:       cibiz.IdentityReasonUnmapped,
		}
		matches := make([]projectionmodel.ExternalIdentity, 0, 2)
		for _, row := range identities[q.SourceID] {
			if q.EntityType != "" && row.SourceEntityType != q.EntityType {
				continue
			}
			matches = append(matches, row)
		}
		if len(matches) == 0 {
			out = append(out, res)
			continue
		}
		sort.SliceStable(matches, func(i, j int) bool {
			if matches[i].SourceEntityType != matches[j].SourceEntityType {
				return matches[i].SourceEntityType < matches[j].SourceEntityType
			}
			return matches[i].ID < matches[j].ID
		})

		// A query without entity_type may match several entity rows pointing at
		// different CIs; that is an ambiguity, not a first-row choice.
		distinctCI := make(map[model.ID]bool)
		for _, row := range matches {
			if row.CIID != 0 {
				distinctCI[row.CIID] = true
			}
		}
		if len(distinctCI) > 1 {
			res.Status = cibiz.IdentityResolutionAmbiguous
			res.Reason = cibiz.IdentityReasonAmbiguous
			res.Candidates = identityCandidates(matches)
			out = append(out, res)
			continue
		}
		match := matches[0]
		if res.EntityType == "" {
			res.EntityType = match.SourceEntityType
		}
		res.IdentityState = match.IdentityState
		res.ObservedAt = match.ObservedAt
		res.LastSeenAt = match.LastSeenAt
		res.StaleAt = match.StaleAt
		res.CanonicalKey = match.CanonicalKey
		ciID := match.CIID
		switch {
		case match.IdentityState == projectionmodel.IdentityStateSuppressed:
			res.Status = cibiz.IdentityResolutionUnmatched
			res.Reason = cibiz.IdentityReasonSuppressed
		case match.IdentityState == projectionmodel.IdentityStateMerged:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonMerged
			res.Candidates = identityCandidates(matches)
		case match.IdentityState == projectionmodel.IdentityStateReplaced:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonReplaced
			res.Candidates = identityCandidates(matches)
		case match.IdentityState == projectionmodel.IdentityStateRetired:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonRetired
			if ciID != 0 {
				res.CIID = &ciID
			}
		case match.IdentityState != projectionmodel.IdentityStateActive && match.IdentityState != projectionmodel.IdentityStateAliased:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonUnknown
			res.Candidates = identityCandidates(matches)
		case match.StaleAt != nil:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonStale
			if ciID != 0 {
				res.CIID = &ciID
			}
		case ciID == 0 || !liveCI[ciID]:
			res.Status = cibiz.IdentityResolutionStale
			res.Reason = cibiz.IdentityReasonCIMissing
			if ciID != 0 {
				res.CIID = &ciID
			}
		default:
			res.Status = cibiz.IdentityResolutionMatched
			res.Reason = ""
			res.CIID = &ciID
			res.Confidence = &confidence
			res.EvidenceSource = cibiz.IdentityEvidenceSource
		}
		out = append(out, res)
	}
	return out, nil
}

func identityCandidates(rows []projectionmodel.ExternalIdentity) []cibiz.IdentityResolveCandidate {
	out := make([]cibiz.IdentityResolveCandidate, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		key := row.SourceEntityType + "\x00" + fmt.Sprint(row.CIID)
		if seen[key] {
			continue
		}
		seen[key] = true
		c := cibiz.IdentityResolveCandidate{
			EntityType:    row.SourceEntityType,
			SourceID:      row.SourceID,
			CanonicalKey:  row.CanonicalKey,
			IdentityState: row.IdentityState,
			ObservedAt:    row.ObservedAt,
			LastSeenAt:    row.LastSeenAt,
			StaleAt:       row.StaleAt,
		}
		if row.CIID != 0 {
			id := row.CIID
			c.CIID = &id
		}
		out = append(out, c)
	}
	return out
}
