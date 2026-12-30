package resourcematch

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	ScanScope       = "resource:default"
	ScanPartition   = "episodes"
	PolicyVersion   = "m2-resource-v1"
	MatchRevision   = "v1"
	SourceSystem    = "manager"
	defaultBatch    = 50
	defaultTick     = 30 * time.Second
	maxResolveBatch = 100
)

// IdentityItem is one trusted identity candidate sent to CMDB resolution.
type IdentityItem struct {
	EntityType string
	SourceID   string
	Role       string
	Basis      string
}

// IdentityResult is the deterministic CMDB resolution for one identity item.
type IdentityResult struct {
	EntityType   string
	SourceID     string
	Status       string
	Reason       string
	CIID         *uint64
	CanonicalKey string
	Confidence   *float64
	ObservedAt   *time.Time
	StaleAt      *time.Time
}

// Resolver resolves trusted Manager identities through the CMDB contract.
type Resolver interface {
	ResolveManagerIdentities(ctx context.Context, items []IdentityItem) ([]IdentityResult, error)
}

// DeviceFingerprint loads a verified device fingerprint for a Manager device ID.
type DeviceFingerprint func(ctx context.Context, deviceID uint64) (string, error)

// Repo is the persistence contract for resource matching.
type Repo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	LockProcessingState(ctx context.Context, scope, kind, partitionKey string, seed model.ProcessingState) (*model.ProcessingState, bool, error)
	UpdateProcessingState(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	ListEpisodesForResourceResolve(ctx context.Context, afterID uint64, limit int) ([]model.Episode, error)
	GetIncidentForIngest(ctx context.Context, id uint64) (*model.Incident, error)
	UpsertResourceMatches(ctx context.Context, matches []model.ResourceMatch) error
}

// ScannerOptions configures the asynchronous resource matching scanner.
type ScannerOptions struct {
	BatchSize int
	Tick      time.Duration
	Log       *slog.Logger
}

// Scanner resolves episode resource identities asynchronously. It is
// default-off and never changes alert status, notification, or ticket state.
type Scanner struct {
	repo        Repo
	resolver    Resolver
	fingerprint DeviceFingerprint
	batchSize   int
	tick        time.Duration
	log         *slog.Logger
}

func NewScanner(repo Repo, resolver Resolver, fingerprint DeviceFingerprint, opts ScannerOptions) *Scanner {
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultBatch
	}
	if opts.Tick <= 0 {
		opts.Tick = defaultTick
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Scanner{repo: repo, resolver: resolver, fingerprint: fingerprint, batchSize: opts.BatchSize, tick: opts.Tick, log: opts.Log}
}

func (s *Scanner) Loop(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
	if _, err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		s.log.Warn("resource match scan failed", slog.Any("err", err))
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := s.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				s.log.Warn("resource match scan failed", slog.Any("err", err))
			}
		}
	}
}

// RunOnce processes one bounded batch. External resolution happens outside
// the database transaction; cursor and matches are committed together.
func (s *Scanner) RunOnce(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	var episodes []model.Episode
	err := s.repo.Transaction(ctx, func(txCtx context.Context) error {
		state, _, err := s.repo.LockProcessingState(txCtx, ScanScope, model.ProcessingKindResourceResolveScan, ScanPartition, model.ProcessingState{
			Scope: ScanScope, Kind: model.ProcessingKindResourceResolveScan, PartitionKey: ScanPartition,
			PayloadJSON: "{}", RowVersion: 1,
		})
		if err != nil {
			return err
		}
		var payload struct {
			LastEpisodeID uint64 `json:"last_episode_id"`
		}
		if state.PayloadJSON != "" {
			_ = json.Unmarshal([]byte(state.PayloadJSON), &payload)
		}
		episodes, err = s.repo.ListEpisodesForResourceResolve(txCtx, payload.LastEpisodeID, s.batchSize)
		return err
	})
	if err != nil {
		return 0, err
	}
	if len(episodes) == 0 {
		return 0, nil
	}

	var allMatches []model.ResourceMatch
	var maxEpisodeID uint64
	for i := range episodes {
		ep := &episodes[i]
		if ep.ID > maxEpisodeID {
			maxEpisodeID = ep.ID
		}
		matches, err := s.resolveEpisode(ctx, ep)
		if err != nil {
			return 0, err
		}
		allMatches = append(allMatches, matches...)
	}

	err = s.repo.Transaction(ctx, func(txCtx context.Context) error {
		state, _, err := s.repo.LockProcessingState(txCtx, ScanScope, model.ProcessingKindResourceResolveScan, ScanPartition, model.ProcessingState{
			Scope: ScanScope, Kind: model.ProcessingKindResourceResolveScan, PartitionKey: ScanPartition,
			PayloadJSON: "{}", RowVersion: 1,
		})
		if err != nil {
			return err
		}
		if err := s.repo.UpsertResourceMatches(txCtx, allMatches); err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]any{"last_episode_id": maxEpisodeID, "revision": MatchRevision})
		if err != nil {
			return err
		}
		return s.repo.UpdateProcessingState(txCtx, state.ID, state.RowVersion, map[string]any{
			"payload_json": string(payload),
		})
	})
	if err != nil {
		return 0, err
	}
	return len(episodes), nil
}

func (s *Scanner) resolveEpisode(ctx context.Context, ep *model.Episode) ([]model.ResourceMatch, error) {
	if ep.InstanceID == nil || *ep.InstanceID == 0 {
		return nil, nil
	}
	inc, err := s.repo.GetIncidentForIngest(ctx, *ep.InstanceID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if inc == nil {
		return nil, nil
	}
	labels := decodeLabels(inc.LabelsJSON)
	items := make([]IdentityItem, 0, 4)
	extras := make([]model.ResourceMatch, 0, 4)

	if clusterUID := strings.TrimSpace(ep.ClusterUID); clusterUID != "" {
		items = append(items, IdentityItem{
			EntityType: "k8s_cluster", SourceID: infrasyncbiz.K8sClusterSourceID(clusterUID),
			Role: model.ResourceRoleCluster, Basis: "server_binding.cluster_uid",
		})
	}
	if nodeUID := strings.TrimSpace(firstNonEmpty(labels["node_uid"], labels["k8s_node_uid"])); nodeUID != "" && strings.TrimSpace(ep.ClusterUID) != "" {
		if sourceID := infrasyncbiz.K8sNodeSourceID(ep.ClusterUID, nodeUID); sourceID != "" {
			items = append(items, IdentityItem{
				EntityType: "k8s_node", SourceID: sourceID,
				Role: model.ResourceRoleHost, Basis: "label.node_uid",
			})
		}
	}
	if inc.DeviceID != nil && *inc.DeviceID > 0 {
		if s.fingerprint == nil {
			extras = append(extras, unavailableMatch(ep, model.ResourceRoleTarget, "device", "", "fingerprint_resolver_not_configured"))
		} else {
			fp, err := s.fingerprint(ctx, *inc.DeviceID)
			if err != nil || strings.TrimSpace(fp) == "" {
				extras = append(extras, unavailableMatch(ep, model.ResourceRoleTarget, "device", "", "device_fingerprint_unavailable"))
			} else {
				items = append(items, IdentityItem{
					EntityType: "device", SourceID: infrasyncbiz.DeviceSourceID(fp),
					Role: model.ResourceRoleTarget, Basis: "manager_device.fingerprint",
				})
			}
		}
	}
	if len(items) > maxResolveBatch {
		items = items[:maxResolveBatch]
	}
	// Names, labels and other weak hints are stored only as candidates and are
	// never sent to CMDB or promoted to a confirmed match.
	if svc := strings.TrimSpace(labels["service"]); svc != "" {
		extras = append(extras, candidateMatch(ep, model.ResourceRoleService, "service", "label.service"))
	}

	results := map[string]IdentityResult{}
	if len(items) > 0 && s.resolver != nil {
		out, err := s.resolver.ResolveManagerIdentities(ctx, items)
		if err != nil {
			return nil, err
		}
		for _, res := range out {
			results[res.EntityType+"\x00"+res.SourceID] = res
		}
	}
	matches := make([]model.ResourceMatch, 0, len(items)+len(extras))
	for _, item := range items {
		m := model.ResourceMatch{
			Scope: ep.Scope, EpisodeID: ep.ID, Role: item.Role, Revision: MatchRevision,
			EntityType: item.EntityType, SourceSystem: SourceSystem, SourceID: item.SourceID,
			PolicyVersion: PolicyVersion, EvidenceJSON: "{}",
		}
		res, ok := results[item.EntityType+"\x00"+item.SourceID]
		if s.resolver == nil {
			m.Status = model.ResourceMatchUnavailable
			m.EvidenceJSON = evidenceJSON(map[string]any{"basis": item.Basis, "reason": "resolver_not_configured"})
		} else if !ok {
			m.Status = model.ResourceMatchUnavailable
			m.EvidenceJSON = evidenceJSON(map[string]any{"basis": item.Basis, "reason": "resolver_missing_result"})
		} else {
			m.Status = normalizeStatus(res.Status)
			m.CIID = res.CIID
			m.CanonicalKey = res.CanonicalKey
			m.Confidence = res.Confidence
			m.ObservedAt = res.ObservedAt
			m.StaleAt = res.StaleAt
			m.EvidenceJSON = evidenceJSON(map[string]any{"basis": item.Basis, "reason": res.Reason, "resolver_status": res.Status})
		}
		matches = append(matches, m)
	}
	matches = append(matches, extras...)
	return matches, nil
}

func unavailableMatch(ep *model.Episode, role, entityType, sourceID, reason string) model.ResourceMatch {
	return model.ResourceMatch{
		Scope: ep.Scope, EpisodeID: ep.ID, Role: role, Revision: MatchRevision,
		Status: model.ResourceMatchUnavailable, EntityType: entityType, SourceID: sourceID,
		PolicyVersion: PolicyVersion,
		EvidenceJSON:  evidenceJSON(map[string]any{"reason": reason}),
	}
}

func candidateMatch(ep *model.Episode, role, entityType, basis string) model.ResourceMatch {
	return model.ResourceMatch{
		Scope: ep.Scope, EpisodeID: ep.ID, Role: role, Revision: MatchRevision,
		Status: model.ResourceMatchCandidate, EntityType: entityType,
		PolicyVersion: PolicyVersion,
		EvidenceJSON:  evidenceJSON(map[string]any{"basis": basis, "reason": "weak_label_only"}),
	}
}

func normalizeStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case model.ResourceMatchMatched:
		return model.ResourceMatchMatched
	case model.ResourceMatchUnmatched:
		return model.ResourceMatchUnmatched
	case model.ResourceMatchAmbiguous:
		return model.ResourceMatchAmbiguous
	case model.ResourceMatchStale:
		return model.ResourceMatchStale
	case model.ResourceMatchDenied, "rejected":
		return model.ResourceMatchDenied
	case model.ResourceMatchUnavailable, "":
		return model.ResourceMatchUnavailable
	default:
		return model.ResourceMatchUnavailable
	}
}

func evidenceJSON(values map[string]any) string {
	b, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeLabels(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
