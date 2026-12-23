package infrasync

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

// JSONGetter is the read-only CMDB client surface used to inspect the model
// catalog and effective attributes.
type JSONGetter interface {
	Get(ctx context.Context, path string, query url.Values) (json.RawMessage, error)
}

// SourceReadiness reports whether one source mapping can be projected by the
// current CMDB model configuration. It is advisory on GET and enforced for
// enabled sources on PUT.
type SourceReadiness struct {
	TargetModel     string   `json:"target_model"`
	Ready           bool     `json:"ready"`
	UniqueAttribute string   `json:"unique_attribute,omitempty"`
	Errors          []string `json:"errors,omitempty"`
}

type cmdbType struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Alias     string `json:"alias"`
	UniqueKey string `json:"unique_key"`
}

type cmdbAttribute struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Alias            string `json:"alias"`
	ValueType        string `json:"value_type"`
	IsList           bool   `json:"is_list"`
	IsChoice         bool   `json:"is_choice"`
	IsUnique         bool   `json:"is_unique"`
	IsRequired       bool   `json:"is_required"`
	Ownership        string `json:"ownership"`
	IsPassword       bool   `json:"is_password"`
	IsLink           bool   `json:"is_link"`
	IsFile           bool   `json:"is_file"`
	IsComputed       bool   `json:"is_computed"`
	HasComputeScript bool   `json:"has_compute_script"`
}

type cmdbModel struct {
	Type       cmdbType
	UniqueName string
	Attributes map[string]cmdbAttribute
}

// CMDBModelChecker validates source mappings against CMDB model definitions.
type CMDBModelChecker struct {
	getter JSONGetter
}

func NewCMDBModelChecker(getter JSONGetter) *CMDBModelChecker {
	if getter == nil {
		return nil
	}
	return &CMDBModelChecker{getter: getter}
}

// ModelsReady checks only model existence. It is kept for callers that need
// the lightweight readiness probe.
func (c *CMDBModelChecker) ModelsReady(ctx context.Context, models []string) (map[string]bool, error) {
	if c == nil || c.getter == nil {
		return nil, fmt.Errorf("infra sync: cmdb model checker not configured")
	}
	types, err := c.listTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(models))
	for _, model := range models {
		_, out[model] = types[model]
	}
	return out, nil
}

// CheckSources validates every configured source against the CMDB catalog and
// returns per-source readiness. A CMDB transport error is returned as an error;
// model/field problems are reported per source so disabled mappings can be
// saved and shown with their issues.
func (c *CMDBModelChecker) CheckSources(ctx context.Context, sources []infrasyncspec.SourceMapping) (map[string]SourceReadiness, error) {
	if c == nil || c.getter == nil {
		return nil, fmt.Errorf("infra sync: cmdb model checker not configured")
	}
	types, err := c.listTypes(ctx)
	if err != nil {
		return nil, err
	}
	models := make(map[string]*cmdbModel, 4)
	out := make(map[string]SourceReadiness, len(sources))
	for _, src := range sources {
		spec, ok := infrasyncspec.Lookup(src.SourceType)
		if !ok {
			out[src.SourceType] = SourceReadiness{TargetModel: src.TargetModel, Errors: []string{"unsupported source_type"}}
			continue
		}
		target := strings.TrimSpace(src.TargetModel)
		res := SourceReadiness{TargetModel: target}
		model, cached := models[target]
		if !cached {
			t, exists := types[target]
			if !exists {
				res.Errors = append(res.Errors, fmt.Sprintf("target model %q does not exist in CMDB", target))
				models[target] = nil
			} else {
				m, err := c.loadModel(ctx, t)
				if err != nil {
					return nil, err
				}
				models[target] = m
				model = m
			}
		}
		if model == nil {
			if len(res.Errors) == 0 {
				res.Errors = append(res.Errors, fmt.Sprintf("target model %q does not exist in CMDB", target))
			}
			out[src.SourceType] = res
			continue
		}
		res.UniqueAttribute = model.UniqueName
		res.Errors = append(res.Errors, validateUniqueAttribute(model)...)
		validSources := make(map[string]bool, len(spec.Fields))
		for _, f := range spec.Fields {
			validSources[f.Key] = true
		}
		for _, mapping := range src.Fields {
			sourceKey := strings.TrimSpace(mapping.Source)
			targetKey := strings.TrimSpace(mapping.Target)
			if !validSources[sourceKey] {
				res.Errors = append(res.Errors, fmt.Sprintf("source field %q is not available for %s", sourceKey, src.SourceType))
				continue
			}
			if targetKey == "" {
				res.Errors = append(res.Errors, fmt.Sprintf("source field %q has no target attribute", sourceKey))
				continue
			}
			if targetKey == model.UniqueName {
				res.Errors = append(res.Errors, fmt.Sprintf("target attribute %q is the unique attribute and is written automatically", targetKey))
				continue
			}
			attr, exists := model.Attributes[targetKey]
			if !exists {
				res.Errors = append(res.Errors, fmt.Sprintf("target attribute %q does not exist on model %q", targetKey, target))
				continue
			}
			if attr.Ownership != "source_owned" {
				res.Errors = append(res.Errors, fmt.Sprintf("target attribute %q must have ownership source_owned (currently %q)", targetKey, attr.Ownership))
			}
			if attr.IsUnique {
				res.Errors = append(res.Errors, fmt.Sprintf("target attribute %q is unique and cannot be projected", targetKey))
			}
			if attr.IsPassword || attr.IsLink || attr.IsFile || attr.IsComputed || attr.HasComputeScript {
				res.Errors = append(res.Errors, fmt.Sprintf("target attribute %q is sensitive or computed and cannot be projected", targetKey))
			}
		}
		res.Ready = len(res.Errors) == 0
		if res.Ready {
			res.Errors = nil
		}
		out[src.SourceType] = res
	}
	return out, nil
}

func validateUniqueAttribute(model *cmdbModel) []string {
	var errs []string
	if model.UniqueName == "" {
		return []string{fmt.Sprintf("model %q has no unique attribute configured", model.Type.Name)}
	}
	attr, ok := model.Attributes[model.UniqueName]
	if !ok {
		return []string{fmt.Sprintf("unique attribute %q is not bound to model %q", model.UniqueName, model.Type.Name)}
	}
	if attr.Ownership != "source_owned" && attr.Ownership != "system" {
		errs = append(errs, fmt.Sprintf("unique attribute %q must have ownership source_owned or system (currently %q)", model.UniqueName, attr.Ownership))
	}
	if attr.IsPassword || attr.IsLink || attr.IsFile || attr.IsComputed || attr.HasComputeScript {
		errs = append(errs, fmt.Sprintf("unique attribute %q is sensitive or computed", model.UniqueName))
	}
	return errs
}

func (c *CMDBModelChecker) listTypes(ctx context.Context) (map[string]cmdbType, error) {
	raw, err := c.getter.Get(ctx, "/ci-types", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []cmdbType `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("infra sync: decode CMDB CI types: %w", err)
	}
	out := make(map[string]cmdbType, len(resp.Items))
	for _, t := range resp.Items {
		out[t.Name] = t
	}
	return out, nil
}

func (c *CMDBModelChecker) loadModel(ctx context.Context, t cmdbType) (*cmdbModel, error) {
	raw, err := c.getter.Get(ctx, "/ci-types/"+strconv.FormatInt(t.ID, 10)+"/attributes", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Unique     string          `json:"unique"`
		Attributes []cmdbAttribute `json:"attributes"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("infra sync: decode CMDB model attributes: %w", err)
	}
	m := &cmdbModel{
		Type:       t,
		UniqueName: strings.TrimSpace(resp.Unique),
		Attributes: make(map[string]cmdbAttribute, len(resp.Attributes)),
	}
	if m.UniqueName == "" {
		m.UniqueName = strings.TrimSpace(t.UniqueKey)
	}
	for _, attr := range resp.Attributes {
		m.Attributes[attr.Name] = attr
	}
	return m, nil
}
