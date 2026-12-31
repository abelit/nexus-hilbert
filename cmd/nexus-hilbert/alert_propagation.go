package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	topologybiz "github.com/abelit/nexus-hilbert/internal/manager/biz/topology"
)

const (
	propagationResolveBatch = 100
	propagationResolveWait  = 2 * time.Second
)

// topologyPropagationReader adapts the manager topology usecase to the alert
// domain's read-only propagation seam.
type topologyPropagationReader struct {
	topology *topologybiz.Usecase
}

func (r topologyPropagationReader) ListPropagationNodes(ctx context.Context, limit int) ([]cases.PropagationNode, error) {
	if r.topology == nil {
		return nil, errors.New("topology propagation: topology usecase not configured")
	}
	rows, _, err := r.topology.ListNodes(ctx, topologybiz.NodeListFilter{Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]cases.PropagationNode, 0, len(rows))
	for _, row := range rows {
		out = append(out, cases.PropagationNode{ID: row.ID, Type: row.Type, Name: row.Name})
	}
	return out, nil
}

func (r topologyPropagationReader) ListPropagationRelations(ctx context.Context, limit int) ([]cases.PropagationRelation, error) {
	if r.topology == nil {
		return nil, errors.New("topology propagation: topology usecase not configured")
	}
	rows, _, err := r.topology.ListRelations(ctx, topologybiz.RelationListFilter{Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]cases.PropagationRelation, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.DeletedAt != nil {
			continue
		}
		out = append(out, cases.PropagationRelation{
			ID: row.ID, SrcID: row.SrcID, DstID: row.DstID, Type: row.Type,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}

func (r topologyPropagationReader) ListPropagationRelationTypes(ctx context.Context) ([]cases.PropagationRelationType, error) {
	if r.topology == nil {
		return nil, errors.New("topology propagation: topology usecase not configured")
	}
	rows, err := r.topology.ListRelationTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]cases.PropagationRelationType, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, cases.PropagationRelationType{
			Name: row.Name, Direction: row.Direction, SemanticsTag: row.SemanticsTag,
			PropagatesFailure: row.PropagatesFailure,
		})
	}
	return out, nil
}

// topologyNodeCIResolver resolves explicit manager/topology_node/<id> identity
// bindings through the CMDB resolver. A failed batch returns an error so the
// report freezes an explicit unavailable status instead of guessing mappings.
type topologyNodeCIResolver struct {
	client *cmdbclient.Client
}

func (r topologyNodeCIResolver) ResolveTopologyNodeCIs(ctx context.Context, nodeIDs []uint64) (map[uint64]uint64, error) {
	if r.client == nil {
		return nil, errors.New("topology identity: CMDB client not configured")
	}
	out := map[uint64]uint64{}
	for start := 0; start < len(nodeIDs); start += propagationResolveBatch {
		end := start + propagationResolveBatch
		if end > len(nodeIDs) {
			end = len(nodeIDs)
		}
		type item struct {
			EntityType string `json:"entity_type"`
			SourceID   string `json:"source_id"`
		}
		items := make([]item, 0, end-start)
		for _, id := range nodeIDs[start:end] {
			items = append(items, item{EntityType: topologybiz.ShadowEntityType, SourceID: strconv.FormatUint(id, 10)})
		}
		batchCtx, cancel := context.WithTimeout(ctx, propagationResolveWait)
		raw, err := r.client.Post(batchCtx, "/identities/resolve", map[string]any{
			"source_system": topologybiz.ShadowSourceSystem,
			"items":         items,
		})
		cancel()
		if err != nil {
			return nil, fmt.Errorf("topology identity: resolve batch: %w", err)
		}
		var dto struct {
			Items []struct {
				SourceID string  `json:"source_id"`
				Status   string  `json:"status"`
				CIID     *uint64 `json:"ci_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &dto); err != nil {
			return nil, fmt.Errorf("topology identity: decode resolution: %w", err)
		}
		for _, it := range dto.Items {
			if it.Status != "matched" || it.CIID == nil || *it.CIID == 0 {
				continue
			}
			nodeID, err := strconv.ParseUint(it.SourceID, 10, 64)
			if err != nil || nodeID == 0 {
				continue
			}
			out[nodeID] = *it.CIID
		}
	}
	return out, nil
}

const cmdbPropagationMaxStarts = 50

// cmdbPropagationProvider adapts the caller/service-authenticated CMDB impact
// endpoint to the report context propagation seam. CMDB enforces relation
// direction, validity at as_of, only_propagating and per-target ACL.
type cmdbPropagationProvider struct {
	client *cmdbclient.Client
}

func (p cmdbPropagationProvider) CMDBPropagation(ctx context.Context, startCIIDs []uint64, asOf time.Time, maxDepth, maxNodes, maxPaths int) (cases.CMDBPropagationResult, error) {
	out := cases.CMDBPropagationResult{}
	if p.client == nil {
		return out, errors.New("cmdb propagation: CMDB client not configured")
	}
	if len(startCIIDs) == 0 {
		return out, nil
	}
	starts := startCIIDs
	if len(starts) > cmdbPropagationMaxStarts {
		starts = starts[:cmdbPropagationMaxStarts]
		out.Truncated = true
	}
	type outcome struct {
		edges     []cases.PropagationCMDBEdge
		truncated bool
		filtered  bool
		err       error
	}
	outcomes := make(chan outcome, len(starts))
	sem := make(chan struct{}, 4)
	for _, start := range starts {
		go func(start uint64) {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				outcomes <- outcome{err: ctx.Err()}
				return
			}
			edges, truncated, filtered, err := p.queryImpact(ctx, start, asOf, maxDepth, maxNodes, maxPaths)
			outcomes <- outcome{edges: edges, truncated: truncated, filtered: filtered, err: err}
		}(start)
	}
	var firstErr error
	for range starts {
		res := <-outcomes
		out.Edges = append(out.Edges, res.edges...)
		if res.truncated {
			out.Truncated = true
		}
		if res.filtered {
			out.Filtered = true
		}
		if res.err != nil && firstErr == nil {
			firstErr = res.err
		}
	}
	return out, firstErr
}

func (p cmdbPropagationProvider) queryImpact(ctx context.Context, start uint64, asOf time.Time, maxDepth, maxNodes, maxPaths int) ([]cases.PropagationCMDBEdge, bool, bool, error) {
	body := map[string]any{
		"start_ci_id":                  start,
		"direction":                    "both",
		"max_depth":                    maxDepth,
		"max_nodes":                    maxNodes,
		"max_paths":                    maxPaths,
		"only_propagating":             true,
		"include_structural_start":     false,
		"include_structural_ancestors": false,
		"include_evidence":             true,
	}
	if !asOf.IsZero() {
		body["as_of"] = asOf.UTC().Format(time.RFC3339Nano)
	}
	callCtx, cancel := context.WithTimeout(ctx, propagationResolveWait)
	defer cancel()
	raw, err := p.client.Post(callCtx, "/impact", body)
	if err != nil {
		return nil, false, false, err
	}
	var dto struct {
		StartName string `json:"start_name"`
		Truncated bool   `json:"truncated"`
		Filtered  bool   `json:"filtered"`
		Nodes     []struct {
			CIID uint64 `json:"ci_id"`
			Name string `json:"name"`
		} `json:"nodes"`
		Affected []struct {
			CIID  uint64 `json:"ci_id"`
			Name  string `json:"name"`
			Paths []struct {
				Nodes []uint64 `json:"nodes"`
				Edges []struct {
					RelationID     uint64     `json:"relation_id"`
					RelationType   string     `json:"relation_type"`
					Direction      string     `json:"direction"`
					Propagates     bool       `json:"propagates"`
					FromCIID       uint64     `json:"from_ci_id"`
					ToCIID         uint64     `json:"to_ci_id"`
					EvidenceSource string     `json:"evidence_source"`
					Confidence     *float64   `json:"confidence"`
					ObservedAt     *time.Time `json:"observed_at"`
				} `json:"edges"`
			} `json:"paths"`
		} `json:"affected"`
	}
	if err := json.Unmarshal(raw, &dto); err != nil {
		return nil, false, false, fmt.Errorf("cmdb propagation: decode impact: %w", err)
	}
	names := map[uint64]string{}
	if start != 0 && dto.StartName != "" {
		names[start] = dto.StartName
	}
	for _, n := range dto.Nodes {
		if n.CIID != 0 && n.Name != "" {
			names[n.CIID] = n.Name
		}
	}
	for _, a := range dto.Affected {
		if a.CIID != 0 && a.Name != "" {
			names[a.CIID] = a.Name
		}
	}
	edges := []cases.PropagationCMDBEdge{}
	for _, a := range dto.Affected {
		for _, path := range a.Paths {
			for i, ev := range path.Edges {
				if !ev.Propagates || ev.RelationID == 0 || i+1 >= len(path.Nodes) {
					continue
				}
				from, to := path.Nodes[i], path.Nodes[i+1]
				if from == 0 || to == 0 || from == to {
					continue
				}
				edges = append(edges, cases.PropagationCMDBEdge{
					RelationID: ev.RelationID, RelationType: ev.RelationType,
					RelationDirection: ev.Direction,
					FromCIID:          from, ToCIID: to,
					FromName: names[from], ToName: names[to],
					Direction:      cmdbStepDirection(ev.Direction, ev.FromCIID, ev.ToCIID, from, to),
					Hop:            i + 1,
					Propagates:     ev.Propagates,
					EvidenceSource: ev.EvidenceSource, Confidence: ev.Confidence, ObservedAt: ev.ObservedAt,
				})
			}
		}
	}
	return edges, dto.Truncated, dto.Filtered, nil
}

func cmdbStepDirection(relationDirection string, storedFrom, storedTo, stepFrom, stepTo uint64) string {
	switch strings.ToLower(strings.TrimSpace(relationDirection)) {
	case "bidirectional", "both":
		return "bidirectional"
	case "dst_to_src":
		if stepFrom == storedTo && stepTo == storedFrom {
			return "downstream"
		}
		if stepFrom == storedFrom && stepTo == storedTo {
			return "upstream"
		}
	default:
		if stepFrom == storedFrom && stepTo == storedTo {
			return "downstream"
		}
		if stepFrom == storedTo && stepTo == storedFrom {
			return "upstream"
		}
	}
	return ""
}
