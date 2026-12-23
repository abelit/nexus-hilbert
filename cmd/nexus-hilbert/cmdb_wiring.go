package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	topologybiz "github.com/abelit/nexus-hilbert/internal/manager/biz/topology"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
)

// cmdbCallerTokenTTL is deliberately short: the token is minted per request
// and only needs to outlive one CMDB round-trip.
const cmdbCallerTokenTTL = time.Minute

// newCMDBClient builds the read-only CMDB client used by the assistant's
// tools. An empty NEXUS_HILBERT_CMDB_API_URL (or a nil signer) disables the tools
// instead of leaving a client that fails on every call. See ADR-037.
func newCMDBClient(cfg *config.Config, signer *auth.Signer, log *slog.Logger) *cmdb.Client {
	if cfg == nil || signer == nil {
		return nil
	}
	client := cmdb.New(cfg.CMDB.APIURL, cmdb.NewSignerMinter(signer, cmdbCallerTokenTTL), nil, log)
	if client != nil && cfg.CMDB.ServiceReadEnabled {
		client = client.WithServiceIdentity(cmdb.NewServiceSignerMinter(signer, cmdbCallerTokenTTL))
	}
	return client
}

// topologyShadowResolver adapts the caller-authenticated CMDB HTTP client to
// the manager topology shadow reconciliation port. In an interactive admin
// request the caller's own token reaches CMDB; a background run needs the
// explicit read-only service identity enabled by NEXUS_HILBERT_CMDB_SERVICE_READ.
type topologyShadowResolver struct {
	client *cmdb.Client
}

var _ topologybiz.ShadowNodeResolver = topologyShadowResolver{}

func (r topologyShadowResolver) ResolveTopologyNodes(ctx context.Context, queries []topologybiz.ShadowNodeQuery) ([]topologybiz.ShadowIdentityResolution, error) {
	if r.client == nil {
		return nil, errors.New("topology shadow: CMDB client not configured")
	}
	type item struct {
		EntityType string `json:"entity_type"`
		SourceID   string `json:"source_id"`
	}
	items := make([]item, 0, len(queries))
	for _, q := range queries {
		items = append(items, item{EntityType: topologybiz.ShadowEntityType, SourceID: strconv.FormatUint(q.NodeID, 10)})
	}
	raw, err := r.client.Post(ctx, "/identities/resolve", map[string]any{
		"source_system": topologybiz.ShadowSourceSystem,
		"items":         items,
	})
	if err != nil {
		return nil, err
	}
	var dto struct {
		Items []struct {
			SourceID     string  `json:"source_id"`
			Status       string  `json:"status"`
			Reason       string  `json:"reason"`
			CIID         *uint64 `json:"ci_id"`
			CanonicalKey string  `json:"canonical_key"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &dto); err != nil {
		return nil, fmt.Errorf("topology shadow: decode identity resolution: %w", err)
	}
	out := make([]topologybiz.ShadowIdentityResolution, 0, len(dto.Items))
	for _, it := range dto.Items {
		out = append(out, topologybiz.ShadowIdentityResolution{
			SourceID: it.SourceID, Status: it.Status, Reason: it.Reason,
			CIID: it.CIID, CanonicalKey: it.CanonicalKey,
		})
	}
	return out, nil
}
