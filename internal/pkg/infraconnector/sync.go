package infraconnector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

// Entity types shared between the manager snapshot contract and the CMDB
// projection contract.
const (
	EntityDevice     = "device"
	EntityK8sCluster = "k8s_cluster"
	EntityK8sNode    = "k8s_node"
)

// Projection ledger width limits; items exceeding them are skipped locally so
// one malformed entity cannot reject an entire batch at the CMDB boundary.
const (
	maxItemKeyLen      = 191
	maxCanonicalKeyLen = 128
	maxBatchIDLen      = 128
)

// EntitySyncSummary counts what one entity sync fetched, skipped and applied.
type EntitySyncSummary struct {
	Fetched        int `json:"fetched"`
	SkippedDeleted int `json:"skipped_deleted"`
	SkippedInvalid int `json:"skipped_invalid"`
	Batches        int `json:"batches"`
	Applied        int `json:"applied"`
	Unchanged      int `json:"unchanged"`
	Conflict       int `json:"conflict"`
	Rejected       int `json:"rejected"`
	Errors         int `json:"errors"`
}

// SyncSummary aggregates the outcome of one SyncOnce cycle per entity.
type SyncSummary struct {
	Devices     EntitySyncSummary `json:"devices"`
	K8sClusters EntitySyncSummary `json:"k8s_clusters"`
	K8sNodes    EntitySyncSummary `json:"k8s_nodes"`
}

// Syncer maps manager snapshots into deterministic CMDB projection batches.
type Syncer struct {
	cfg    Config
	client *Client
	log    *slog.Logger
}

// NewSyncer creates a Syncer. A nil logger falls back to slog.Default.
func NewSyncer(cfg Config, client *Client, log *slog.Logger) *Syncer {
	if log == nil {
		log = slog.Default()
	}
	return &Syncer{cfg: cfg, client: client, log: log}
}

type syncEntitySpec struct {
	entityType string
	model      string
	fetch      func(context.Context) (Snapshot, error)
}

func (s *Syncer) entitySpecs() []syncEntitySpec {
	return []syncEntitySpec{
		{entityType: EntityDevice, model: s.cfg.DeviceModel, fetch: s.client.SnapshotDevices},
		{entityType: EntityK8sCluster, model: s.cfg.K8sClusterModel, fetch: s.client.SnapshotK8sClusters},
		{entityType: EntityK8sNode, model: s.cfg.K8sNodeModel, fetch: s.client.SnapshotK8sNodes},
	}
}

// SyncOnce runs one full sync across devices, K8s clusters and K8s nodes. A
// failing chunk or entity is recorded and the remaining chunks/entities still
// run; all errors are returned joined.
func (s *Syncer) SyncOnce(ctx context.Context) (SyncSummary, error) {
	var summary SyncSummary
	if err := s.validate(); err != nil {
		return summary, err
	}

	stats := []*EntitySyncSummary{&summary.Devices, &summary.K8sClusters, &summary.K8sNodes}
	specs := s.entitySpecs()
	var errs []error
	for i, spec := range specs {
		if err := ctx.Err(); err != nil {
			stats[i].Errors++
			errs = append(errs, fmt.Errorf("sync %s: %w", spec.entityType, err))
			break
		}
		if err := s.syncEntity(ctx, spec, stats[i]); err != nil {
			errs = append(errs, err)
		}
	}
	return summary, errors.Join(errs...)
}

func (s *Syncer) validate() error {
	if strings.TrimSpace(s.cfg.SourceSystem) == "" {
		return fmt.Errorf("infra connector: source system must not be empty")
	}
	if s.cfg.BatchSize < minBatchSize || s.cfg.BatchSize > maxBatchSize {
		return fmt.Errorf("infra connector: batch size %d must be between %d and %d", s.cfg.BatchSize, minBatchSize, maxBatchSize)
	}
	if strings.TrimSpace(s.cfg.DeviceModel) == "" || strings.TrimSpace(s.cfg.K8sClusterModel) == "" || strings.TrimSpace(s.cfg.K8sNodeModel) == "" {
		return fmt.Errorf("infra connector: projection models must not be empty")
	}
	return nil
}

func (s *Syncer) syncEntity(ctx context.Context, spec syncEntitySpec, stats *EntitySyncSummary) error {
	snap, err := spec.fetch(ctx)
	if err != nil {
		stats.Errors++
		err = fmt.Errorf("sync %s: fetch snapshot: %w", spec.entityType, err)
		s.log.Error("infra sync entity failed", slog.String("entity", spec.entityType), slog.Any("err", err))
		return err
	}
	stats.Fetched = len(snap.Items)
	if snap.SnapshotAt.IsZero() {
		stats.Errors++
		err := fmt.Errorf("sync %s: snapshot has no snapshot_at", spec.entityType)
		s.log.Error("infra sync entity failed", slog.String("entity", spec.entityType), slog.Any("err", err))
		return err
	}

	items, skippedDeleted, skippedInvalid := buildBatchItems(s.cfg, spec.entityType, spec.model, snap.Items)
	stats.SkippedDeleted = skippedDeleted
	stats.SkippedInvalid = skippedInvalid
	observedAt := snap.SnapshotAt.UTC()

	var errs []error
	for chunkIndex := 0; chunkIndex*s.cfg.BatchSize < len(items); chunkIndex++ {
		if err := ctx.Err(); err != nil {
			stats.Errors++
			errs = append(errs, fmt.Errorf("sync %s: %w", spec.entityType, err))
			break
		}
		start := chunkIndex * s.cfg.BatchSize
		end := start + s.cfg.BatchSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]

		sourceRevision, batchID, err := buildBatchIdentity(s.cfg.SourceSystem, spec.entityType, chunkIndex, observedAt, chunk)
		if err != nil {
			stats.Errors++
			err = fmt.Errorf("sync %s: %w", spec.entityType, err)
			s.log.Error("infra sync batch rejected locally", slog.String("entity", spec.entityType), slog.Any("err", err))
			errs = append(errs, err)
			continue
		}

		result, err := s.client.ApplyProjectionBatch(ctx, BatchRequest{
			BatchID:        batchID,
			SourceSystem:   s.cfg.SourceSystem,
			SourceRevision: sourceRevision,
			ObservedAt:     observedAt,
			DryRun:         s.cfg.DryRun,
			Items:          chunk,
		})
		if err != nil {
			stats.Errors++
			err = fmt.Errorf("sync %s batch %s: %w", spec.entityType, batchID, err)
			s.log.Error("infra sync batch failed",
				slog.String("entity", spec.entityType),
				slog.String("batch_id", batchID),
				slog.Any("err", err),
			)
			errs = append(errs, err)
			continue
		}
		if result == nil {
			stats.Errors++
			err := fmt.Errorf("sync %s batch %s: cmdb returned an empty result", spec.entityType, batchID)
			s.log.Error("infra sync batch failed",
				slog.String("entity", spec.entityType),
				slog.String("batch_id", batchID),
				slog.Any("err", err),
			)
			errs = append(errs, err)
			continue
		}

		stats.Batches++
		stats.Applied += result.Counts.Applied
		stats.Unchanged += result.Counts.Unchanged
		stats.Conflict += result.Counts.Conflict
		stats.Rejected += result.Counts.Rejected

		s.log.Info("infra sync batch submitted",
			slog.String("entity", spec.entityType),
			slog.String("batch_id", batchID),
			slog.Int("items", len(chunk)),
			slog.Int("applied", result.Counts.Applied),
			slog.Int("unchanged", result.Counts.Unchanged),
			slog.Int("conflict", result.Counts.Conflict),
			slog.Int("rejected", result.Counts.Rejected),
			slog.Bool("dry_run", s.cfg.DryRun),
		)
	}
	return errors.Join(errs...)
}

// Run executes one sync immediately and then repeats on the configured
// interval until ctx is cancelled. Cycle errors are logged and do not stop the
// loop.
func (s *Syncer) Run(ctx context.Context) error {
	if s.cfg.Interval <= 0 {
		return fmt.Errorf("infra connector: interval %s must be positive", s.cfg.Interval)
	}
	s.runCycle(ctx)
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.runCycle(ctx)
		}
	}
}

func (s *Syncer) runCycle(ctx context.Context) {
	summary, err := s.SyncOnce(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.log.Error("infra sync cycle failed", slog.Any("err", err), slog.Any("summary", summary))
		return
	}
	s.log.Info("infra sync cycle completed", slog.Any("summary", summary))
}

// allowedValueFields is the static-field whitelist per entity type. Runtime
// fields (online, last_seen_at, usage, status) never pass through.
func allowedValueFields(entityType string) []string {
	switch entityType {
	case EntityDevice:
		return []string{
			"name", "hostname", "os", "os_version", "arch", "kernel_version",
			"ip_address", "cpu_count", "mem_total_bytes", "disk_total_bytes",
			"roles", "device_environment", "description",
		}
	case EntityK8sCluster:
		return []string{"cluster_uid", "name", "version", "mode"}
	case EntityK8sNode:
		return []string{
			"cluster_uid", "node_uid", "node_name", "provider_id",
			"kubelet_version", "capacity_json", "allocatable_json",
		}
	default:
		return nil
	}
}

func buildBatchItems(cfg Config, entityType, model string, items []SnapshotItem) ([]BatchItem, int, int) {
	allowed := allowedValueFields(entityType)
	seen := make(map[string]struct{}, len(items))
	out := make([]BatchItem, 0, len(items))
	skippedDeleted := 0
	skippedInvalid := 0

	for _, item := range items {
		if item.Deleted {
			skippedDeleted++
			continue
		}
		sourceID := strings.TrimSpace(item.SourceID)
		if sourceID == "" {
			skippedInvalid++
			continue
		}
		itemKey := entityType + ":" + sourceID
		canonicalKey := cfg.SourceSystem + ":" + entityType + ":" + sourceID
		if len(sourceID) > 128 || len(itemKey) > maxItemKeyLen || len(canonicalKey) > maxCanonicalKeyLen {
			skippedInvalid++
			continue
		}
		if _, duplicate := seen[itemKey]; duplicate {
			skippedInvalid++
			continue
		}
		seen[itemKey] = struct{}{}

		values := make(map[string]any, len(allowed))
		for _, field := range allowed {
			lookup := field
			if entityType == EntityDevice && field == "device_environment" {
				// manager's free-form device environment is mapped to a
				// non-choice CMDB attribute; the shared "environment" attribute
				// in CMDB is a fixed choice list (prod/dev/test/...).
				lookup = "environment"
			}
			if value, ok := item.Values[lookup]; ok {
				values[field] = value
			}
		}
		out = append(out, BatchItem{
			ItemKey:    itemKey,
			EntityType: entityType,
			SourceID:   sourceID,
			Model:      model,
			Values:     values,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ItemKey < out[j].ItemKey })
	return out, skippedDeleted, skippedInvalid
}

type batchDigestPayload struct {
	SourceSystem string      `json:"source_system"`
	EntityType   string      `json:"entity_type"`
	ObservedAt   string      `json:"observed_at"`
	Items        []BatchItem `json:"items"`
}

// buildBatchIdentity derives the source_revision (payload digest) and a
// deterministic batch_id from the batch content and observation time.
func buildBatchIdentity(sourceSystem, entityType string, chunkIndex int, observedAt time.Time, items []BatchItem) (string, string, error) {
	payload := batchDigestPayload{
		SourceSystem: sourceSystem,
		EntityType:   entityType,
		ObservedAt:   observedAt.UTC().Format(time.RFC3339Nano),
		Items:        items,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", "", fmt.Errorf("encode batch payload: %w", err)
	}
	sum := sha256.Sum256(raw)
	revision := hex.EncodeToString(sum[:])
	batchID := fmt.Sprintf("%s-%s-%d-%s", sourceSystem, entityType, chunkIndex, revision[:16])
	if len(batchID) > maxBatchIDLen {
		return "", "", fmt.Errorf("batch_id %q exceeds %d bytes", batchID, maxBatchIDLen)
	}
	return revision, batchID, nil
}
