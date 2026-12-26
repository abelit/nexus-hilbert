package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// The example fixture format is the reviewed AIOps dictionary's `cases`
// section (aiops-model-altas-best-practice.json) or the entry handbook's
// entry-examples.json. Both carry the same models, rules, nodes and edges.
//
// Importing examples writes synthetic data through the ordinary use cases so
// ownership, uniqueness, cardinality and relation semantics are enforced by the
// same code path as a human edit. It never writes projection-only relations:
// those remain evidence for query-layer checks.
const (
	exampleSourceSystem = "example"
	exampleSourceRev    = "1"
	exampleCatalogCase  = "C00"
)

// exampleObservedAt is the synthetic observation time used by the fixture
// contract. Node valid_from_at/valid_until_at in the fixture span a wider
// window, and relation validity columns stay NULL so imported edges are active.
var exampleObservedAt = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

// ExampleFixture is the subset of the dictionary the importer needs.
type ExampleFixture struct {
	Models map[string]ExampleModel `json:"models"`
	Rules  map[string]ExampleRule  `json:"rules"`
	Cases  []ExampleCase           `json:"cases"`
}

type ExampleModel struct {
	Key       string            `json:"key"`
	Ownership map[string]string `json:"ownership"`
	Required  []string          `json:"required"`
}

type ExampleRule struct {
	Src         string   `json:"src"`
	Predicate   string   `json:"predicate"`
	Dst         string   `json:"dst"`
	Channel     string   `json:"channel"`
	PredicateID model.ID `json:"predicate_id"`
}

type ExampleNode struct {
	Model    string         `json:"model"`
	Values   map[string]any `json:"values"`
	SourceID string         `json:"source_id,omitempty"`
}

type ExampleCase struct {
	ID    string                 `json:"id"`
	Title string                 `json:"title"`
	Nodes map[string]ExampleNode `json:"nodes"`
	Edges []map[string]any       `json:"edges"`
}

// ExampleImportOptions controls one import run.
type ExampleImportOptions struct {
	// SkipCatalogNodes omits the C00 per-model catalogue nodes. C00 relations
	// are never written because each pair is an independent, mutually exclusive
	// example rather than one connected topology.
	SkipCatalogNodes bool
}

// ExampleCaseResult summarizes one imported scenario.
type ExampleCaseResult struct {
	CaseID                   string `json:"case"`
	Nodes                    int    `json:"nodes"`
	ProjectedNodes           int    `json:"projected_nodes"`
	NonWritableValuesSkipped int    `json:"non_writable_values_skipped"`
	Relations                int    `json:"relations"`
	ProjectionEdgesSkipped   int    `json:"projection_edges_skipped"`
	CatalogNodes             int    `json:"catalog_nodes,omitempty"`
	CatalogEdgesSkipped      int    `json:"catalog_edges_skipped,omitempty"`
}

// ExampleImportReport aggregates the per-case results of one run.
type ExampleImportReport struct {
	DryRun                   bool                `json:"dry_run"`
	Cases                    int                 `json:"cases"`
	Nodes                    int                 `json:"nodes"`
	ProjectedNodes           int                 `json:"projected_nodes"`
	NonWritableValuesSkipped int                 `json:"non_writable_values_skipped"`
	Relations                int                 `json:"relations"`
	ProjectionEdgesSkipped   int                 `json:"projection_edges_skipped"`
	CatalogNodes             int                 `json:"catalog_nodes"`
	CatalogEdgesSkipped      int                 `json:"catalog_edges_skipped"`
	Details                  []ExampleCaseResult `json:"details,omitempty"`
}

// Add accumulates one case result.
func (r *ExampleImportReport) Add(res *ExampleCaseResult) {
	if res == nil {
		return
	}
	r.Cases++
	r.Nodes += res.Nodes
	r.ProjectedNodes += res.ProjectedNodes
	r.NonWritableValuesSkipped += res.NonWritableValuesSkipped
	r.Relations += res.Relations
	r.ProjectionEdgesSkipped += res.ProjectionEdgesSkipped
	r.CatalogNodes += res.CatalogNodes
	r.CatalogEdgesSkipped += res.CatalogEdgesSkipped
	r.Details = append(r.Details, *res)
}

// ParseExampleFixture decodes and structurally validates one fixture file.
func ParseExampleFixture(r io.Reader) (*ExampleFixture, error) {
	var fixture ExampleFixture
	if err := json.NewDecoder(r).Decode(&fixture); err != nil {
		return nil, fmt.Errorf("cmdb examples: decode fixture: %w", err)
	}
	if len(fixture.Models) == 0 || len(fixture.Rules) == 0 || len(fixture.Cases) == 0 {
		return nil, fmt.Errorf("%w: fixture requires models, rules and cases", errs.ErrInvalid)
	}
	seen := map[string]bool{}
	for _, c := range fixture.Cases {
		if strings.TrimSpace(c.ID) == "" || seen[c.ID] {
			return nil, fmt.Errorf("%w: duplicate or empty case id %q", errs.ErrInvalid, c.ID)
		}
		seen[c.ID] = true
		if len(c.Nodes) == 0 {
			return nil, fmt.Errorf("%w: case %s has no nodes", errs.ErrInvalid, c.ID)
		}
		for role, node := range c.Nodes {
			meta, ok := fixture.Models[node.Model]
			if !ok {
				return nil, fmt.Errorf("%w: case %s role %s: unknown model %q", errs.ErrInvalid, c.ID, role, node.Model)
			}
			if node.Values == nil {
				return nil, fmt.Errorf("%w: case %s role %s: missing values", errs.ErrInvalid, c.ID, role)
			}
			if _, ok := node.Values[meta.Key]; !ok {
				return nil, fmt.Errorf("%w: case %s role %s: missing unique key %q", errs.ErrInvalid, c.ID, role, meta.Key)
			}
			for k, v := range node.Values {
				s, ok := v.(string)
				if !ok || !strings.HasPrefix(s, "@") {
					continue
				}
				if _, exists := c.Nodes[s[1:]]; !exists {
					return nil, fmt.Errorf("%w: case %s role %s field %s references unknown role %q",
						errs.ErrInvalid, c.ID, role, k, s)
				}
			}
		}
		for i, e := range c.Edges {
			src, _ := e["src"].(string)
			ruleKey, _ := e["rule"].(string)
			dst, _ := e["dst"].(string)
			if src == "" || dst == "" || ruleKey == "" {
				return nil, fmt.Errorf("%w: case %s edge %d is incomplete", errs.ErrInvalid, c.ID, i)
			}
			rule, ok := fixture.Rules[ruleKey]
			if !ok {
				return nil, fmt.Errorf("%w: case %s edge %d: unknown rule %q", errs.ErrInvalid, c.ID, i, ruleKey)
			}
			sn, ok := c.Nodes[src]
			if !ok {
				return nil, fmt.Errorf("%w: case %s edge %d: unknown source role %q", errs.ErrInvalid, c.ID, i, src)
			}
			dn, ok := c.Nodes[dst]
			if !ok {
				return nil, fmt.Errorf("%w: case %s edge %d: unknown target role %q", errs.ErrInvalid, c.ID, i, dst)
			}
			if sn.Model != rule.Src || dn.Model != rule.Dst {
				return nil, fmt.Errorf("%w: case %s edge %d: %s %s %s does not match rule %s",
					errs.ErrInvalid, c.ID, i, sn.Model, rule.Predicate, dn.Model, ruleKey)
			}
		}
	}
	return &fixture, nil
}

func (f *ExampleFixture) caseByID(id string) (*ExampleCase, error) {
	for i := range f.Cases {
		if f.Cases[i].ID == id {
			return &f.Cases[i], nil
		}
	}
	return nil, fmt.Errorf("%w: example case %q", errs.ErrNotFound, id)
}

// CaseIDs returns the fixture case IDs in file order.
func (f *ExampleFixture) CaseIDs() []string {
	ids := make([]string, 0, len(f.Cases))
	for _, c := range f.Cases {
		ids = append(ids, c.ID)
	}
	return ids
}

type examplePendingRef struct {
	attr   string
	target string
	source bool
}

type examplePlannedNode struct {
	role    string
	node    ExampleNode
	set     *AttributeSet
	manual  map[string]any
	source  map[string]any
	skip    int
	intRefs []examplePendingRef
}

// ImportExampleCase creates the case's instances and stored relations through
// the ordinary use cases. It is idempotent: projection batches replay their
// recorded outcomes, curated creates use ExistReplace and an existing relation
// pair is refreshed in place.
func (u *Usecase) ImportExampleCase(ctx context.Context, fixture *ExampleFixture, caseID string, opts ExampleImportOptions) (*ExampleCaseResult, error) {
	if u.repo == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	c, err := fixture.caseByID(caseID)
	if err != nil {
		return nil, err
	}
	catalog := c.ID == exampleCatalogCase
	result := &ExampleCaseResult{CaseID: c.ID}
	if catalog && opts.SkipCatalogNodes {
		result.CatalogEdgesSkipped = len(c.Edges)
		return result, nil
	}

	roles := make([]string, 0, len(c.Nodes))
	for role := range c.Nodes {
		roles = append(roles, role)
	}
	sort.Strings(roles)

	roleKeys := make(map[string]string, len(c.Nodes))
	for role, node := range c.Nodes {
		meta := fixture.Models[node.Model]
		v, ok := node.Values[meta.Key]
		if !ok {
			return nil, fmt.Errorf("%w: case %s role %s has no key value", errs.ErrInvalid, c.ID, role)
		}
		roleKeys[role] = fmt.Sprint(v)
	}

	plans := make(map[string]*examplePlannedNode, len(roles))
	for _, role := range roles {
		plan, err := u.planExampleNode(ctx, fixture, c, role, roleKeys)
		if err != nil {
			return nil, fmt.Errorf("case %s role %s: %w", c.ID, role, err)
		}
		plans[role] = plan
	}

	ids := make(map[string]model.ID, len(roles))
	pending := append([]string(nil), roles...)
	for len(pending) > 0 {
		progressed := false
		for i, role := range pending {
			plan := plans[role]
			ready := true
			for _, ref := range plan.intRefs {
				if ids[ref.target] == 0 {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			for _, ref := range plan.intRefs {
				if ref.source {
					plan.source[ref.attr] = ids[ref.target]
				} else {
					plan.manual[ref.attr] = ids[ref.target]
				}
			}
			ciID, projected, err := u.writeExampleNode(ctx, plan)
			if err != nil {
				return nil, fmt.Errorf("case %s role %s model %s: %w", c.ID, role, plan.node.Model, err)
			}
			ids[role] = ciID
			result.Nodes++
			if projected {
				result.ProjectedNodes++
			}
			result.NonWritableValuesSkipped += plan.skip
			pending = append(pending[:i], pending[i+1:]...)
			progressed = true
			break
		}
		if !progressed {
			return nil, fmt.Errorf("%w: case %s has unresolved instance references", errs.ErrInvalid, c.ID)
		}
	}
	if catalog {
		result.CatalogNodes = result.Nodes
		result.CatalogEdgesSkipped = len(c.Edges)
		return result, nil
	}

	for i, edge := range c.Edges {
		src, _ := edge["src"].(string)
		ruleKey, _ := edge["rule"].(string)
		dst, _ := edge["dst"].(string)
		rule := fixture.Rules[ruleKey]
		if rule.Channel == "投影" {
			result.ProjectionEdgesSkipped++
			continue
		}
		first, second := ids[src], ids[dst]
		if first == 0 || second == 0 {
			return nil, fmt.Errorf("%w: case %s edge %d has an unresolved endpoint", errs.ErrInvalid, c.ID, i)
		}
		props, observedAt, err := exampleEdgeEvidence(edge, c.ID, ruleKey)
		if err != nil {
			return nil, fmt.Errorf("case %s edge %d (%s): %w", c.ID, i, ruleKey, err)
		}
		// Relation type 0 lets the live model-pair rule supply the vocabulary;
		// a fixture ID from another database must not become a write target.
		if _, err := u.AddRelation(ctx, AddRelationRequest{
			FirstCIID:      first,
			SecondCIID:     second,
			PropsJSON:      props,
			EvidenceSource: string(model.RelationEvidenceImport),
			ObservedAt:     &observedAt,
		}, AuditInfo{}); err != nil {
			return nil, fmt.Errorf("case %s edge %d (%s -> %s): %w", c.ID, i, ruleKey, rule.Predicate, err)
		}
		result.Relations++
	}
	return result, nil
}

func (u *Usecase) planExampleNode(ctx context.Context, fixture *ExampleFixture, c *ExampleCase, role string, roleKeys map[string]string) (*examplePlannedNode, error) {
	node := c.Nodes[role]
	set, err := u.resolveSet(ctx, node.Model)
	if err != nil {
		return nil, err
	}
	if set == nil {
		return nil, fmt.Errorf("%w: model %q", ErrTypeNotFound, node.Model)
	}
	plan := &examplePlannedNode{
		role: role, node: node, set: set,
		manual: map[string]any{}, source: map[string]any{},
	}
	keys := make([]string, 0, len(node.Values))
	for k := range node.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		raw := node.Values[key]
		attrID, ok := set.ResolveAttrID(key)
		if !ok {
			return nil, fmt.Errorf("%w: unknown attribute %q", errs.ErrInvalid, key)
		}
		spec, ok := set.Specs[attrID]
		if !ok {
			return nil, fmt.Errorf("%w: attribute %q has no binding", errs.ErrInvalid, key)
		}
		owner := spec.Ownership
		if owner == "" {
			owner = "curated"
		}
		if s, ok := raw.(string); ok && strings.HasPrefix(s, "@") {
			target := s[1:]
			if _, exists := c.Nodes[target]; !exists {
				return nil, fmt.Errorf("%w: field %s references unknown role %q", errs.ErrInvalid, key, s)
			}
			if spec.ValueType == value.TypeInt {
				plan.intRefs = append(plan.intRefs, examplePendingRef{
					attr: key, target: target, source: owner == "source_owned",
				})
				continue
			}
			raw = roleKeys[target]
		}
		switch owner {
		case "curated":
			if spec.IsComputed || spec.IsPassword || spec.IsLink || spec.IsFile {
				plan.skip++
				continue
			}
			plan.manual[key] = raw
		case "source_owned":
			if node.SourceID == "" {
				// Ordinary writes cannot set source-owned fields; the fixture
				// records them for review, but only the projection path may write.
				plan.skip++
				continue
			}
			if spec.IsComputed || spec.IsPassword || spec.IsLink || spec.IsFile {
				plan.skip++
				continue
			}
			plan.source[key] = raw
		default:
			// System-generated values (canonical keys, system UUIDs) are not
			// fixture inputs; the projection store creates them when needed.
			plan.skip++
		}
	}
	return plan, nil
}

func (u *Usecase) writeExampleNode(ctx context.Context, plan *examplePlannedNode) (model.ID, bool, error) {
	if plan.node.SourceID != "" {
		if u.projection == nil {
			return 0, false, errs.ErrNotWiredYet
		}
		batch, err := u.ApplyProjectionBatch(ctx, ProjectionBatchRequest{
			BatchID:        "example-" + plan.node.SourceID,
			SourceSystem:   exampleSourceSystem,
			SourceRevision: exampleSourceRev,
			ObservedAt:     exampleObservedAt,
			Items: []ProjectionItemRequest{{
				ItemKey:    plan.node.SourceID,
				EntityType: plan.node.Model,
				SourceID:   plan.node.SourceID,
				ModelRef:   plan.node.Model,
				Values:     plan.source,
			}},
		})
		if err != nil {
			return 0, true, err
		}
		if len(batch.Items) != 1 {
			return 0, true, fmt.Errorf("%w: projection batch returned %d items", errs.ErrInvalid, len(batch.Items))
		}
		item := batch.Items[0]
		if item.Status == string(ProjectionStatusRejected) || item.Status == string(ProjectionStatusConflict) {
			return 0, true, fmt.Errorf("%w: projection %s: %s", errs.ErrInvalid, item.Status, item.Reason)
		}
		if item.CIID == nil {
			return 0, true, fmt.Errorf("%w: projection item %s has no CI id", errs.ErrInvalid, item.Status)
		}
		ciID := *item.CIID
		if len(plan.manual) > 0 {
			if _, err := u.Update(ctx, ciID, WriteRequest{Values: plan.manual, NoAttributePolicy: ExistReject}); err != nil {
				return 0, true, err
			}
		}
		return ciID, true, nil
	}
	res, err := u.Create(ctx, WriteRequest{
		TypeRef: plan.node.Model, Values: plan.manual,
		ExistPolicy: ExistReplace, NoAttributePolicy: ExistReject,
	})
	if err != nil {
		return 0, false, err
	}
	return res.CIID, false, nil
}

func exampleEdgeEvidence(edge map[string]any, caseID, ruleKey string) (string, time.Time, error) {
	props := map[string]any{
		"synthetic":    true,
		"example_case": caseID,
		"example_rule": ruleKey,
	}
	for k, v := range edge {
		switch k {
		case "src", "rule", "dst":
			continue
		default:
			props[k] = v
		}
	}
	observed := exampleObservedAt
	var raw string
	if ev, ok := edge["evidence"].(map[string]any); ok {
		if s, ok := ev["observed_at"].(string); ok {
			raw = s
		}
	}
	if s, ok := edge["observed_at"].(string); ok && s != "" {
		raw = s
	}
	if raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("%w: observed_at %q", errs.ErrInvalid, raw)
		}
		observed = parsed
	}
	encoded, err := json.Marshal(props)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("cmdb examples: encode edge props: %w", err)
	}
	return string(encoded), observed, nil
}
