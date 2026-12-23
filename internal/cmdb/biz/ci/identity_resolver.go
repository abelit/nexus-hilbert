package ci

import (
	"context"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// MaxIdentityResolveQueries bounds one resolver batch.
const MaxIdentityResolveQueries = 500

// Stable resolver statuses consumed by AIOps.
const (
	IdentityResolutionMatched   = "matched"
	IdentityResolutionUnmatched = "unmatched"
	IdentityResolutionAmbiguous = "ambiguous"
	IdentityResolutionStale     = "stale"
)

// Stable reason codes for non-matched resolutions.
const (
	IdentityReasonUnmapped   = "identity_unmapped"
	IdentityReasonSuppressed = "identity_suppressed"
	IdentityReasonRetired    = "identity_retired"
	IdentityReasonStale      = "identity_stale"
	IdentityReasonCIMissing  = "mapped_ci_missing"
	IdentityReasonAmbiguous  = "multiple_candidates"
	IdentityReasonMerged     = "identity_merged"
	IdentityReasonReplaced   = "identity_replaced"
	IdentityReasonUnknown    = "identity_state_unknown"
)

// IdentityEvidenceSource is the evidence label returned with a resolved
// identity. The mapping itself is the evidence; observed_at/confidence come
// from the stored identity row.
const IdentityEvidenceSource = "external_identity"

// IdentityResolveQuery identifies one source entity. EntityType may be empty
// to look up across entity types; multiple distinct CI candidates then yield
// ambiguous instead of guessing.
type IdentityResolveQuery struct {
	EntityType string `json:"entity_type,omitempty"`
	SourceID   string `json:"source_id"`
}

// IdentityResolveCandidate is one candidate of an ambiguous resolution.
type IdentityResolveCandidate struct {
	EntityType    string     `json:"entity_type"`
	SourceID      string     `json:"source_id"`
	CIID          *model.ID  `json:"ci_id,omitempty"`
	CanonicalKey  string     `json:"canonical_key,omitempty"`
	IdentityState string     `json:"identity_state,omitempty"`
	ObservedAt    *time.Time `json:"observed_at,omitempty"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
	StaleAt       *time.Time `json:"stale_at,omitempty"`
}

// IdentityResolution is the deterministic answer for one resolve query.
type IdentityResolution struct {
	SourceSystem   string                     `json:"source_system"`
	EntityType     string                     `json:"entity_type,omitempty"`
	SourceID       string                     `json:"source_id"`
	Status         string                     `json:"status"`
	Reason         string                     `json:"reason,omitempty"`
	CIID           *model.ID                  `json:"ci_id,omitempty"`
	CanonicalKey   string                     `json:"canonical_key,omitempty"`
	Confidence     *float64                   `json:"confidence,omitempty"`
	EvidenceSource string                     `json:"evidence_source,omitempty"`
	IdentityState  string                     `json:"identity_state,omitempty"`
	ObservedAt     *time.Time                 `json:"observed_at,omitempty"`
	LastSeenAt     *time.Time                 `json:"last_seen_at,omitempty"`
	StaleAt        *time.Time                 `json:"stale_at,omitempty"`
	Candidates     []IdentityResolveCandidate `json:"candidates,omitempty"`
}

// IdentityResolverRepo is the persistence port for deterministic external
// identity resolution. It is kept separate from ProjectionRepo so projection
// fakes do not need to implement read-only resolver methods.
type IdentityResolverRepo interface {
	ResolveExternalIdentities(ctx context.Context, sourceSystem string, queries []IdentityResolveQuery) ([]IdentityResolution, error)
}

// ResolveExternalIdentities validates and executes one resolver batch.
func (u *Usecase) ResolveExternalIdentities(ctx context.Context, sourceSystem string, queries []IdentityResolveQuery) ([]IdentityResolution, error) {
	if u.projection == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.projection.(IdentityResolverRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	sourceSystem = strings.TrimSpace(sourceSystem)
	if sourceSystem == "" || len(sourceSystem) > 64 {
		return nil, fmt.Errorf("%w: source_system must be 1-64 characters", errs.ErrInvalid)
	}
	if len(queries) == 0 || len(queries) > MaxIdentityResolveQueries {
		return nil, fmt.Errorf("%w: items must contain 1-%d entries", errs.ErrInvalid, MaxIdentityResolveQueries)
	}
	clean := make([]IdentityResolveQuery, 0, len(queries))
	for _, q := range queries {
		entityType := strings.TrimSpace(q.EntityType)
		sourceID := strings.TrimSpace(q.SourceID)
		if len(entityType) > 32 || sourceID == "" || len(sourceID) > 128 {
			return nil, fmt.Errorf("%w: each resolve query needs valid entity_type (optional, <=32) and source_id (1-128)", errs.ErrInvalid)
		}
		clean = append(clean, IdentityResolveQuery{EntityType: entityType, SourceID: sourceID})
	}
	res, err := repo.ResolveExternalIdentities(ctx, sourceSystem, clean)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = []IdentityResolution{}
	}
	return res, nil
}
