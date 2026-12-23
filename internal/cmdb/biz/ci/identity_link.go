package ci

import (
	"context"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IdentityLinkInput binds one existing CMDB CI to an external source identity.
// It is the admin/operator entry for mappings such as
// (manager, topology_node, <node_id>) -> CI.
type IdentityLinkInput struct {
	SourceSystem string   `json:"source_system"`
	EntityType   string   `json:"entity_type"`
	SourceID     string   `json:"source_id"`
	CIID         model.ID `json:"ci_id"`
	CanonicalKey string   `json:"canonical_key,omitempty"`
	IdentityKind string   `json:"identity_kind,omitempty"`
}

// IdentityLinkResult describes the identity after linking.
type IdentityLinkResult struct {
	SourceSystem  string     `json:"source_system"`
	EntityType    string     `json:"entity_type"`
	SourceID      string     `json:"source_id"`
	CIID          model.ID   `json:"ci_id"`
	CanonicalKey  string     `json:"canonical_key"`
	IdentityKind  string     `json:"identity_kind,omitempty"`
	IdentityState string     `json:"identity_state"`
	Created       bool       `json:"created"`
	Updated       bool       `json:"updated"`
	ObservedAt    *time.Time `json:"observed_at,omitempty"`
}

// IdentityLinkRepo is the optional persistence port for linking an existing
// CI to an external identity.
type IdentityLinkRepo interface {
	LinkExternalIdentity(ctx context.Context, in IdentityLinkInput, now time.Time) (*IdentityLinkResult, error)
}

// LinkExternalIdentity validates and links one current entity to an existing
// CI. It never overwrites an identity already mapped to a different CI; that
// is a conflict for review.
func (u *Usecase) LinkExternalIdentity(ctx context.Context, in IdentityLinkInput) (*IdentityLinkResult, error) {
	if u.repo == nil || u.projection == nil {
		return nil, errs.ErrNotWiredYet
	}
	repo, ok := u.projection.(IdentityLinkRepo)
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	in.SourceSystem = strings.TrimSpace(in.SourceSystem)
	in.EntityType = strings.TrimSpace(in.EntityType)
	in.SourceID = strings.TrimSpace(in.SourceID)
	in.CanonicalKey = strings.TrimSpace(in.CanonicalKey)
	in.IdentityKind = strings.TrimSpace(in.IdentityKind)
	if in.SourceSystem == "" || len(in.SourceSystem) > 64 ||
		in.EntityType == "" || len(in.EntityType) > 32 ||
		in.SourceID == "" || len(in.SourceID) > 128 || in.CIID <= 0 {
		return nil, fmt.Errorf("%w: source_system, entity_type, source_id and ci_id are required", errs.ErrInvalid)
	}
	if len(in.IdentityKind) > 32 {
		return nil, fmt.Errorf("%w: identity_kind must be <=32 characters", errs.ErrInvalid)
	}
	if in.CanonicalKey == "" {
		in.CanonicalKey = in.SourceSystem + ":" + in.EntityType + ":" + in.SourceID
	}
	if len(in.CanonicalKey) > 128 {
		return nil, fmt.Errorf("%w: canonical_key must be <=128 characters", errs.ErrInvalid)
	}
	if _, err := u.loadInstance(ctx, in.CIID); err != nil {
		return nil, err
	}
	return repo.LinkExternalIdentity(ctx, in, u.Now().UTC())
}
