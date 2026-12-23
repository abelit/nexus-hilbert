package topology

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/topology"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// The manager side of the dual-topology CI<->Node mapping contract. In shadow
// mode this task never writes to CMDB: it resolves every manager topology node
// through the deterministic CMDB identity resolver and reports coverage and
// drift metrics. Operators switch on consumers only after the thresholds in
// this report are met; the mapping itself stays the admin identity-link API.
const (
	ShadowSourceSystem = "manager"
	ShadowEntityType   = "topology_node"
	ShadowMode         = "shadow"

	ShadowStatusMatched   = "matched"
	ShadowStatusUnmatched = "unmatched"
	ShadowStatusAmbiguous = "ambiguous"
	ShadowStatusStale     = "stale"

	shadowResolveBatchSize = 500
	shadowDefaultPageSize  = 500
	shadowDefaultMaxNodes  = 5000
	shadowDefaultMaxItems  = 200
	shadowMaxItems         = 500
)

// ShadowNodeQuery identifies one manager topology node to the resolver.
type ShadowNodeQuery struct {
	NodeID uint64
	Type   string
	Name   string
}

// ShadowIdentityResolution is the deterministic answer for one manager node.
// CIID is present only for a matched/stale mapping that still points at a CI.
type ShadowIdentityResolution struct {
	SourceID     string
	Status       string
	Reason       string
	CIID         *uint64
	CanonicalKey string
}

// ShadowNodeResolver batches manager topology nodes through the CMDB
// deterministic identity resolver. Implementations must not guess by name.
type ShadowNodeResolver interface {
	ResolveTopologyNodes(ctx context.Context, queries []ShadowNodeQuery) ([]ShadowIdentityResolution, error)
}

// ShadowSwitchThresholds are the minimum mapping quality gates for switching
// consumers from the manager topology graph to CI ids.
type ShadowSwitchThresholds struct {
	MinMappedRatio    float64 `json:"min_mapped_ratio"`
	MaxUnmatchedRatio float64 `json:"max_unmatched_ratio"`
	MaxAmbiguousRatio float64 `json:"max_ambiguous_ratio"`
	MaxStaleRatio     float64 `json:"max_stale_ratio"`
}

// DefaultShadowSwitchThresholds returns conservative switch gates: at least
// 95% of manager nodes must resolve, with almost no unmatched/stale/ambiguous
// nodes. Thresholds are ratios in [0,1].
func DefaultShadowSwitchThresholds() ShadowSwitchThresholds {
	return ShadowSwitchThresholds{
		MinMappedRatio:    0.95,
		MaxUnmatchedRatio: 0.05,
		MaxAmbiguousRatio: 0.00,
		MaxStaleRatio:     0.02,
	}
}

func (t ShadowSwitchThresholds) validate() error {
	for name, v := range map[string]float64{
		"min_mapped_ratio":    t.MinMappedRatio,
		"max_unmatched_ratio": t.MaxUnmatchedRatio,
		"max_ambiguous_ratio": t.MaxAmbiguousRatio,
		"max_stale_ratio":     t.MaxStaleRatio,
	} {
		if v < 0 || v > 1 {
			return fmt.Errorf("%w: %s must be between 0 and 1", errs.ErrInvalid, name)
		}
	}
	if t.MaxUnmatchedRatio+t.MaxStaleRatio+t.MaxAmbiguousRatio > 1 {
		return fmt.Errorf("%w: switch ratio thresholds must not sum above 1", errs.ErrInvalid)
	}
	return nil
}

// ShadowReconcileInput bounds one shadow reconciliation run.
type ShadowReconcileInput struct {
	// IncludeItems includes per-node items (up to MaxItems). Even without
	// items the aggregate counts and switch gates are computed over all nodes.
	IncludeItems bool

	// MaxItems caps returned per-node items (default 200, max 500).
	MaxItems int

	// PageSize is the manager node page read size.
	PageSize int

	// Thresholds overrides DefaultShadowSwitchThresholds when non-nil.
	Thresholds *ShadowSwitchThresholds
}

// ShadowReconciliationItem is one manager node's mapping result.
type ShadowReconciliationItem struct {
	NodeID       uint64  `json:"node_id"`
	NodeType     string  `json:"node_type"`
	NodeName     string  `json:"node_name"`
	Status       string  `json:"status"`
	Reason       string  `json:"reason,omitempty"`
	CIID         *uint64 `json:"ci_id,omitempty"`
	CanonicalKey string  `json:"canonical_key,omitempty"`
}

// ShadowReconciliationReport is the read-only shadow reconciliation result.
type ShadowReconciliationReport struct {
	GeneratedAt     time.Time                  `json:"generated_at"`
	Mode            string                     `json:"mode"`
	TotalNodes      int                        `json:"total_nodes"`
	Mapped          int                        `json:"mapped"`
	Unmatched       int                        `json:"unmatched"`
	Ambiguous       int                        `json:"ambiguous"`
	Stale           int                        `json:"stale"`
	MappedRatio     float64                    `json:"mapped_ratio"`
	UnmatchedRatio  float64                    `json:"unmatched_ratio"`
	AmbiguousRatio  float64                    `json:"ambiguous_ratio"`
	StaleRatio      float64                    `json:"stale_ratio"`
	Thresholds      ShadowSwitchThresholds     `json:"thresholds"`
	ReadyToSwitch   bool                       `json:"ready_to_switch"`
	BlockingReasons []string                   `json:"blocking_reasons,omitempty"`
	Items           []ShadowReconciliationItem `json:"items,omitempty"`
	ItemsTruncated  bool                       `json:"items_truncated,omitempty"`
	NodesTruncated  bool                       `json:"nodes_truncated,omitempty"`
	ResolverBatches int                        `json:"resolver_batches"`
}

// SetShadowResolver wires the CMDB identity resolver adapter. Leaving it nil
// keeps ReconcileShadow returning ErrNotWiredYet.
func (u *Usecase) SetShadowResolver(resolver ShadowNodeResolver) *Usecase {
	if u != nil {
		u.shadowResolver = resolver
	}
	return u
}

// ShadowConfigured reports whether the shadow task has both a node repo and a
// resolver, so composition roots can avoid starting an unusable loop.
func (u *Usecase) ShadowConfigured() bool {
	return u != nil && u.nodes != nil && u.shadowResolver != nil
}

// ReconcileShadow runs one read-only shadow reconciliation pass. It reads
// manager nodes, asks the CMDB resolver for deterministic identity mappings,
// and returns coverage plus switch-gate metrics. No CI, relation or external
// identity row is written.
func (u *Usecase) ReconcileShadow(ctx context.Context, in ShadowReconcileInput) (*ShadowReconciliationReport, error) {
	if u == nil || u.nodes == nil || u.shadowResolver == nil {
		return nil, errs.ErrNotWiredYet
	}
	thresholds := DefaultShadowSwitchThresholds()
	if in.Thresholds != nil {
		thresholds = *in.Thresholds
	}
	if err := thresholds.validate(); err != nil {
		return nil, err
	}
	pageSize := in.PageSize
	if pageSize <= 0 {
		pageSize = shadowDefaultPageSize
	}
	maxItems := in.MaxItems
	if maxItems <= 0 {
		maxItems = shadowDefaultMaxItems
	}
	if maxItems > shadowMaxItems {
		maxItems = shadowMaxItems
	}

	report := &ShadowReconciliationReport{
		GeneratedAt: time.Now().UTC(),
		Mode:        ShadowMode,
		Thresholds:  thresholds,
	}
	if in.IncludeItems {
		report.Items = []ShadowReconciliationItem{}
	}
	// answers[source_id] is filled per resolver batch. We process node metadata
	// in the same pass so we never need a second read.
	answers := map[string]ShadowIdentityResolution{}
	pending := make([]*model.Node, 0, shadowResolveBatchSize)
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		queries := make([]ShadowNodeQuery, 0, len(pending))
		for _, n := range pending {
			queries = append(queries, ShadowNodeQuery{NodeID: n.ID, Type: n.Type, Name: n.Name})
		}
		batchAnswers, err := u.shadowResolver.ResolveTopologyNodes(ctx, queries)
		if err != nil {
			return fmt.Errorf("topology shadow reconcile: resolve %d nodes: %w", len(queries), err)
		}
		report.ResolverBatches++
		for _, answer := range batchAnswers {
			key := strings.TrimSpace(answer.SourceID)
			if key == "" && answer.CIID != nil {
				continue
			}
			if key != "" {
				answers[key] = answer
			}
		}
		for _, n := range pending {
			applyShadowAnswer(report, n, answers[strconv.FormatUint(n.ID, 10)], in.IncludeItems, maxItems)
		}
		pending = pending[:0]
		return nil
	}

	offset := 0
	for {
		nodes, err := u.nodes.List(ctx, NodeListFilter{Limit: pageSize, Offset: offset})
		if err != nil {
			return nil, fmt.Errorf("topology shadow reconcile: list nodes: %w", err)
		}
		if len(nodes) == 0 {
			break
		}
		for _, node := range nodes {
			if report.TotalNodes >= shadowDefaultMaxNodes {
				report.NodesTruncated = true
				break
			}
			pending = append(pending, node)
			report.TotalNodes++
			if len(pending) >= shadowResolveBatchSize {
				if err := flush(); err != nil {
					return nil, err
				}
			}
		}
		if report.NodesTruncated {
			break
		}
		offset += len(nodes)
		if len(nodes) < pageSize {
			break
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}

	if report.TotalNodes > 0 {
		report.MappedRatio = float64(report.Mapped) / float64(report.TotalNodes)
		report.UnmatchedRatio = float64(report.Unmatched) / float64(report.TotalNodes)
		report.AmbiguousRatio = float64(report.Ambiguous) / float64(report.TotalNodes)
		report.StaleRatio = float64(report.Stale) / float64(report.TotalNodes)
	}
	if in.IncludeItems {
		sort.Slice(report.Items, func(i, j int) bool { return report.Items[i].NodeID < report.Items[j].NodeID })
	}
	reasons := []string{}
	if report.TotalNodes == 0 {
		reasons = append(reasons, "no_nodes")
	}
	if report.NodesTruncated {
		reasons = append(reasons, "nodes_truncated")
	}
	if report.TotalNodes > 0 {
		if report.MappedRatio < thresholds.MinMappedRatio {
			reasons = append(reasons, "mapped_ratio_below_threshold")
		}
		if report.UnmatchedRatio > thresholds.MaxUnmatchedRatio {
			reasons = append(reasons, "unmatched_ratio_above_threshold")
		}
		if report.AmbiguousRatio > thresholds.MaxAmbiguousRatio {
			reasons = append(reasons, "ambiguous_ratio_above_threshold")
		}
		if report.StaleRatio > thresholds.MaxStaleRatio {
			reasons = append(reasons, "stale_ratio_above_threshold")
		}
	}
	sort.Strings(reasons)
	report.BlockingReasons = reasons
	report.ReadyToSwitch = len(reasons) == 0
	return report, nil
}

func applyShadowAnswer(report *ShadowReconciliationReport, node *model.Node, answer ShadowIdentityResolution, includeItems bool, maxItems int) {
	status := strings.TrimSpace(answer.Status)
	reason := strings.TrimSpace(answer.Reason)
	switch status {
	case ShadowStatusMatched:
		if answer.CIID == nil {
			status = ShadowStatusUnmatched
			reason = "matched_without_ci"
		}
	case ShadowStatusAmbiguous:
	case ShadowStatusStale:
	default:
		if status == "" {
			reason = "resolver_missing_result"
		}
		status = ShadowStatusUnmatched
	}
	switch status {
	case ShadowStatusMatched:
		report.Mapped++
	case ShadowStatusAmbiguous:
		report.Ambiguous++
	case ShadowStatusStale:
		report.Stale++
	default:
		report.Unmatched++
	}
	if includeItems {
		if len(report.Items) >= maxItems {
			report.ItemsTruncated = true
			return
		}
		report.Items = append(report.Items, ShadowReconciliationItem{
			NodeID: node.ID, NodeType: node.Type, NodeName: node.Name,
			Status: status, Reason: reason, CIID: answer.CIID,
			CanonicalKey: answer.CanonicalKey,
		})
	}
}
