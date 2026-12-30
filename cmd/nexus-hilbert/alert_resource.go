package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/resourcematch"
)

// cmdbResourceResolver adapts the existing caller/service-authenticated CMDB
// HTTP client to the resource matching port. Background calls rely on the
// explicit NEXUS_HILBERT_CMDB_SERVICE_READ service identity; without it the
// client fails closed and the scanner records an unavailable match.
type cmdbResourceResolver struct {
	client *cmdbclient.Client
}

func (r cmdbResourceResolver) ResolveManagerIdentities(ctx context.Context, items []resourcematch.IdentityItem) ([]resourcematch.IdentityResult, error) {
	if r.client == nil {
		return nil, errors.New("resource match: CMDB client not configured")
	}
	type query struct {
		EntityType string `json:"entity_type"`
		SourceID   string `json:"source_id"`
	}
	queries := make([]query, 0, len(items))
	for _, it := range items {
		queries = append(queries, query{EntityType: it.EntityType, SourceID: it.SourceID})
	}
	raw, err := r.client.Post(ctx, "/identities/resolve", map[string]any{
		"source_system": resourcematch.SourceSystem,
		"items":         queries,
	})
	if err != nil {
		return nil, err
	}
	var dto struct {
		Items []struct {
			EntityType   string   `json:"entity_type"`
			SourceID     string   `json:"source_id"`
			Status       string   `json:"status"`
			Reason       string   `json:"reason"`
			CIID         *uint64  `json:"ci_id"`
			CanonicalKey string   `json:"canonical_key"`
			Confidence   *float64 `json:"confidence"`
			ObservedAt   string   `json:"observed_at"`
			StaleAt      string   `json:"stale_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &dto); err != nil {
		return nil, fmt.Errorf("resource match: decode CMDB identity resolution: %w", err)
	}
	out := make([]resourcematch.IdentityResult, 0, len(dto.Items))
	for _, it := range dto.Items {
		res := resourcematch.IdentityResult{
			EntityType: it.EntityType, SourceID: it.SourceID, Status: it.Status, Reason: it.Reason,
			CIID: it.CIID, CanonicalKey: it.CanonicalKey, Confidence: it.Confidence,
		}
		if t, ok := parseCMDBTime(it.ObservedAt); ok {
			res.ObservedAt = &t
		}
		if t, ok := parseCMDBTime(it.StaleAt); ok {
			res.StaleAt = &t
		}
		out = append(out, res)
	}
	return out, nil
}

func parseCMDBTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}
