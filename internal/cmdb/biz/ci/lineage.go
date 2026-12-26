package ci

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// LineageReader returns a bounded adjacency list. It is separate from impact:
// an inventory edge need not propagate faults and a mapping is never an edge.
type LineageReader interface {
	LineageLinks(ctx context.Context, ids []model.ID, at time.Time, limit int) ([]LineageEdge, error)
}

type LineageNode struct {
	ID          model.ID `json:"id"`
	TypeID      model.ID `json:"type_id"`
	Model       string   `json:"model"`
	Alias       string   `json:"alias"`
	Layer       string   `json:"layer,omitempty"`
	Name        string   `json:"name"`
	Environment string   `json:"environment,omitempty"`
	HostKind    string   `json:"host_kind,omitempty"`
	Disabled    bool     `json:"disabled,omitempty"`
	State       string   `json:"state,omitempty"`
}

type LineageEdge struct {
	ID           model.ID   `json:"id"`
	Source       model.ID   `json:"source"`
	Target       model.ID   `json:"target"`
	SourceType   model.ID   `json:"-"`
	SourceModel  string     `json:"-"`
	TargetType   model.ID   `json:"-"`
	Unconfigured bool       `json:"-"`
	Mapping      bool       `json:"-" gorm:"-"`
	Predicate    string     `json:"predicate"`
	Evidence     string     `json:"evidence"`
	Stance       string     `json:"stance,omitempty"`
	ObservedAt   *time.Time `json:"observed_at,omitempty"`
	ValidFrom    *time.Time `json:"valid_from,omitempty"`
	ValidTo      *time.Time `json:"valid_to,omitempty"`
	Confidence   *float64   `json:"confidence,omitempty"`
	Upstream     bool       `json:"upstream" gorm:"-"`
	Downstream   bool       `json:"downstream" gorm:"-"`
	Status       string     `json:"status" gorm:"-"`
	Reasons      []string   `json:"reasons,omitempty" gorm:"-"`
}

// A gap is a check at one visible CI, never an invented endpoint.
type LineageGap struct {
	CIID      model.ID `json:"ci_id"`
	Rule      string   `json:"rule"`
	Predicate string   `json:"predicate"`
	Target    string   `json:"model"`
	Layer     string   `json:"layer,omitempty"`
	Incoming  bool     `json:"incoming"`
}

type Lineage struct {
	RootID    model.ID      `json:"root_id"`
	AsOf      time.Time     `json:"as_of"`
	Nodes     []LineageNode `json:"nodes"`
	Edges     []LineageEdge `json:"edges"`
	Gaps      []LineageGap  `json:"gaps"`
	Filtered  bool          `json:"filtered"`
	Truncated bool          `json:"truncated"`
}

const (
	lineageMaxNodes  = 1500
	lineageMaxEdges  = 3500
	lineageMaxDepth  = 24
	lineageBatch     = 200
	lineageScanLimit = 20000
)

type lineageVisit struct {
	id       model.ID
	upstream bool
}

// InstanceLineage traverses upstream and downstream separately. A walk cannot
// reverse at a shared host, group or caller and pick up an unrelated sibling.
func (u *Usecase) InstanceLineage(ctx context.Context, subject ACLSubject, id model.ID) (*Lineage, error) {
	repo, ok := u.repo.(LineageReader)
	if !ok || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id <= 0 {
		return nil, errs.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	mode := u.ACLMode()
	var policies []ACLPolicy
	if mode != ACLModeOff {
		var err error
		policies, err = u.policiesForReadRedaction(ctx)
		if err != nil && mode == ACLModeEnforce {
			return nil, err
		}
		if err != nil {
			u.log.Warn("cmdb: lineage shadow policies unavailable", "err", err)
		}
	}
	allowed := func(resource ACLResource, action string) bool {
		if mode == ACLModeOff {
			return true
		}
		decision := EvaluateACL(mode, subject, resource, action, policies)
		u.recordACLDecision(&decision, action)
		return mode != ACLModeEnforce || decision.Allowed
	}
	root, err := u.loadInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if root.DeletedAt != nil || root.DeleteMarker != 0 {
		return nil, ErrInstanceNotFound
	}
	if !allowed(ACLResource{Type: ACLResourceCI, ID: id, ModelID: root.TypeID}, ACLActionRead) {
		return nil, errs.ErrForbidden
	}
	result := &Lineage{RootID: id, AsOf: u.Now().UTC(), Edges: []LineageEdge{}, Gaps: []LineageGap{}}
	types := map[model.ID]model.ID{id: root.TypeID}
	ids := []model.ID{id}
	frontier := []lineageVisit{{id, true}, {id, false}}
	visited := map[lineageVisit]bool{frontier[0]: true, frontier[1]: true}
	type edgeKey struct {
		source string
		id     model.ID
	}
	used := map[edgeKey]int{}
	remaining := lineageScanLimit
	for depth := 0; len(frontier) > 0; depth++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if depth >= lineageMaxDepth {
			result.Truncated = true
			break
		}
		var next []lineageVisit
		// Group both directions of the same vertex in one read.
		dirs := map[model.ID][]bool{}
		var level []model.ID
		for _, v := range frontier {
			if len(dirs[v.id]) == 0 {
				level = append(level, v.id)
			}
			dirs[v.id] = append(dirs[v.id], v.upstream)
		}
		for batch := range slices.Chunk(level, lineageBatch) {
			rows, err := repo.LineageLinks(ctx, batch, result.AsOf, remaining+1)
			if err != nil {
				return nil, fmt.Errorf("cmdb: load lineage at depth %d: %w", depth, err)
			}
			if len(rows) > remaining {
				rows = rows[:remaining]
				result.Truncated = true
			}
			remaining -= len(rows)
			for _, edge := range rows {
				mapping := edge.Mapping
				// Placement is stored region -> rack -> host, but walk toward
				// infrastructure when following a service downstream.
				reverse := edge.Predicate == "HAS_LOCATION"
				for _, from := range []model.ID{edge.Source, edge.Target} {
					to, tid := edge.Target, edge.TargetType
					if from == edge.Target {
						to, tid = edge.Source, edge.SourceType
					}
					for _, up := range dirs[from] {
						outgoing := (from == edge.Source) != reverse
						// Show the protection group of a downstream resource as
						// context without walking back out to unrelated members.
						protection := !up && from == edge.Target && edge.Predicate == "HAS_MEMBER" && edge.SourceModel == "dr_protection_group"
						if !mapping && !protection && outgoing == up && edge.Source != edge.Target {
							continue
						}
						resource := ACLResource{Type: ACLResourceCI, ID: to, ModelID: tid}
						if !allowed(resource, ACLActionRead) ||
							(!mapping && !allowed(ACLResource{Type: ACLResourceRelation, ID: edge.ID}, ACLActionRead)) ||
							(mapping && (!allowed(resource, ACLActionResolveIdentity) || !allowed(ACLResource{Type: ACLResourceCI, ID: from, ModelID: types[from]}, ACLActionResolveIdentity))) {
							result.Filtered = true
							continue
						}
						if _, known := types[to]; !known {
							if len(ids) >= lineageMaxNodes {
								result.Truncated = true
								continue
							}
							types[to] = tid
							ids = append(ids, to)
						}
						key := edgeKey{id: edge.ID}
						if mapping {
							key.source = edge.Evidence
						}
						index, seen := used[key]
						if !seen {
							if len(result.Edges) >= lineageMaxEdges {
								result.Truncated = true
								break
							}
							index = len(result.Edges)
							used[key] = index
							result.Edges = append(result.Edges, edge)
						}
						if up {
							result.Edges[index].Upstream = true
						} else {
							result.Edges[index].Downstream = true
						}
						v := lineageVisit{to, up}
						if !protection && !visited[v] && edge.Predicate != "CONNECTS_TO" {
							visited[v] = true
							next = append(next, v)
						}
					}
				}
				if result.Truncated && (len(result.Edges) >= lineageMaxEdges || len(ids) >= lineageMaxNodes) {
					break
				}
			}
			if result.Truncated {
				break
			}
		}
		if result.Truncated {
			break
		}
		frontier = next
	}
	if err := u.lineageNodes(ctx, result, types, ids, subject, policies, mode); err != nil {
		return nil, err
	}
	result.classify(visited)
	layerByModel := map[string]string{}
	for i := range result.Gaps {
		target := result.Gaps[i].Target
		layer, known := layerByModel[target]
		if !known {
			set, err := u.types.ResolveForCI(ctx, target)
			if err != nil {
				return nil, fmt.Errorf("cmdb: resolve lineage gap model %q: %w", target, err)
			}
			if set != nil && set.Type.Layer != nil {
				layer = *set.Type.Layer
			}
			layerByModel[target] = layer
		}
		result.Gaps[i].Layer = layer
	}
	return result, nil
}

func (u *Usecase) lineageNodes(ctx context.Context, result *Lineage, types map[model.ID]model.ID, ids []model.ID, subject ACLSubject, policies []ACLPolicy, mode ACLMode) error {
	sets := map[model.ID]*AttributeSet{}
	for batch := range slices.Chunk(ids, lineageBatch) {
		values, err := u.repo.ValueRowsForCIs(ctx, batch)
		if err != nil {
			return fmt.Errorf("cmdb: read lineage attributes: %w", err)
		}
		for _, id := range batch {
			tid := types[id]
			set := sets[tid]
			if set == nil {
				set, err = u.typeSetFor(ctx, tid)
				if err != nil {
					return err
				}
				sets[tid] = set
			}
			layer := ""
			if set.Type.Layer != nil {
				layer = *set.Type.Layer
			}
			n := LineageNode{Disabled: !set.Type.Enabled, ID: id, TypeID: tid, Model: set.Type.Name, Alias: set.Type.Alias, Layer: layer}
			fields := map[string]any{}
			for _, v := range values[id] {
				spec, ok := set.Specs[v.AttrID]
				if !ok || spec.IsPassword || spec.IsFile || spec.IsLink || readSensitivity(spec) == "secret" {
					continue
				}
				switch spec.Name {
				case "name", "node_name", "hostname", "environment", "host_kind", "data_status", "lifecycle_status", "status":
					fields[spec.Name] = strings.TrimSpace(valueLabel(v))
				}
			}
			if mode != ACLModeOff {
				u.redactValues(ctx, subject, id, tid, set, fields, policies, mode)
			}
			get := func(k string) string { v, _ := fields[k].(string); return v }
			switch n.Model {
			case "members", "accounts", "duty_members", "apple_profiles":
			default:
				for _, k := range []string{"name", "node_name", "hostname"} {
					if v := get(k); v != "" {
						n.Name = v
						break
					}
				}
			}
			n.Environment = get("environment")
			n.HostKind = get("host_kind")
			for _, k := range []string{"lifecycle_status", "data_status", "status"} {
				if s := get(k); s != "" {
					n.State = s
					if lineageInactive(s) {
						break
					}
				}
			}
			result.Nodes = append(result.Nodes, n)
		}
	}
	return nil
}
