package infrasync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// JSONGetter is the read-only CMDB client surface used to verify that the
// configured projection models exist.
type JSONGetter interface {
	Get(ctx context.Context, path string, query url.Values) (json.RawMessage, error)
}

// CMDBModelChecker checks target model names against the CMDB CI type catalog.
type CMDBModelChecker struct {
	getter JSONGetter
}

func NewCMDBModelChecker(getter JSONGetter) *CMDBModelChecker {
	if getter == nil {
		return nil
	}
	return &CMDBModelChecker{getter: getter}
}

// ModelsReady returns a map model name -> exists. Errors (for example CMDB
// unreachable or caller lacks cmdb:read) are returned to the caller so the UI
// can show an explicit "unknown/unavailable" state instead of false negatives.
func (c *CMDBModelChecker) ModelsReady(ctx context.Context, models []string) (map[string]bool, error) {
	if c == nil || c.getter == nil {
		return nil, fmt.Errorf("infra sync: cmdb model checker not configured")
	}
	raw, err := c.getter.Get(ctx, "/ci-types", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("infra sync: decode CMDB CI types: %w", err)
	}
	have := make(map[string]bool, len(resp.Items))
	for _, item := range resp.Items {
		have[item.Name] = true
	}
	out := make(map[string]bool, len(models))
	for _, model := range models {
		out[model] = have[model]
	}
	return out, nil
}
