package infraconnector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

// Entity types shared between the manager snapshot contract and the CMDB
// projection contract.
const (
	EntityDevice        = "device"
	EntityNetworkDevice = "network_device"
	EntityK8sCluster    = "k8s_cluster"
	EntityK8sNode       = "k8s_node"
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
	Devices        EntitySyncSummary `json:"devices"`
	NetworkDevices EntitySyncSummary `json:"network_devices"`
	K8sClusters    EntitySyncSummary `json:"k8s_clusters"`
	K8sNodes       EntitySyncSummary `json:"k8s_nodes"`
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
	fields     []infrasyncspec.FieldMapping
	fetch      func(context.Context) (Snapshot, error)
}

func (s *Syncer) fetchFunc(sourceType string) (func(context.Context) (Snapshot, error), bool) {
	switch sourceType {
	case EntityDevice:
		return s.client.SnapshotDevices, true
	case EntityNetworkDevice:
		return s.client.SnapshotNetworkDevices, true
	case EntityK8sCluster:
		return s.client.SnapshotK8sClusters, true
	case EntityK8sNode:
		return s.client.SnapshotK8sNodes, true
	default:
		return nil, false
	}
}

func (s *Syncer) entitySpecs(cfg Config) []syncEntitySpec {
	mappings := effectiveSourceMappings(cfg)
	specs := make([]syncEntitySpec, 0, len(mappings))
	for _, mapping := range mappings {
		if !mapping.Enabled {
			continue
		}
		fetch, ok := s.fetchFunc(mapping.SourceType)
		if !ok {
			s.log.Warn("infra sync ignores unsupported source model", slog.String("source_type", mapping.SourceType))
			continue
		}
		specs = append(specs, syncEntitySpec{
			entityType: mapping.SourceType,
			model:      mapping.TargetModel,
			fields:     mapping.Fields,
			fetch:      fetch,
		})
	}
	return specs
}

// effectiveSourceMappings returns configured source mappings, or derives the
// legacy device/K8s mappings from the startup configuration when the manager
// did not send a sources array.
func effectiveSourceMappings(cfg Config) []infrasyncspec.SourceMapping {
	if cfg.Sources != nil {
		return infrasyncspec.NormalizeSources(cfg.Sources)
	}
	defaults := infrasyncspec.DefaultSources()
	out := make([]infrasyncspec.SourceMapping, 0, 3)
	for _, mapping := range defaults {
		switch mapping.SourceType {
		case EntityDevice:
			if strings.TrimSpace(cfg.DeviceModel) != "" {
				mapping.TargetModel = cfg.DeviceModel
			}
			out = append(out, mapping)
		case EntityK8sCluster:
			if strings.TrimSpace(cfg.K8sClusterModel) != "" {
				mapping.TargetModel = cfg.K8sClusterModel
			}
			out = append(out, mapping)
		case EntityK8sNode:
			if strings.TrimSpace(cfg.K8sNodeModel) != "" {
				mapping.TargetModel = cfg.K8sNodeModel
			}
			out = append(out, mapping)
		}
	}
	return out
}

func sourceMappingFor(cfg Config, sourceType string) (infrasyncspec.SourceMapping, bool) {
	for _, mapping := range effectiveSourceMappings(cfg) {
		if mapping.SourceType == sourceType {
			return mapping, true
		}
	}
	return infrasyncspec.SourceMapping{}, false
}

// SyncOnce runs one full sync across devices, K8s clusters and K8s nodes. A
// failing chunk or entity is recorded and the remaining chunks/entities still
// run; all errors are returned joined.
func (s *Syncer) SyncOnce(ctx context.Context) (SyncSummary, error) {
	return s.syncOnce(ctx, s.cfg)
}

func (s *Syncer) syncOnce(ctx context.Context, cfg Config) (SyncSummary, error) {
	var summary SyncSummary
	if err := validateConfig(cfg); err != nil {
		return summary, err
	}

	specs := s.entitySpecs(cfg)
	var errs []error
	for _, spec := range specs {
		stats := statsForEntity(&summary, spec.entityType)
		if err := ctx.Err(); err != nil {
			stats.Errors++
			errs = append(errs, fmt.Errorf("sync %s: %w", spec.entityType, err))
			break
		}
		if err := s.syncEntity(ctx, cfg, spec, stats); err != nil {
			errs = append(errs, err)
		}
	}
	return summary, errors.Join(errs...)
}

func statsForEntity(summary *SyncSummary, sourceType string) *EntitySyncSummary {
	switch sourceType {
	case EntityNetworkDevice:
		return &summary.NetworkDevices
	case EntityK8sCluster:
		return &summary.K8sClusters
	case EntityK8sNode:
		return &summary.K8sNodes
	default:
		return &summary.Devices
	}
}

func validateConfig(cfg Config) error {
	if strings.TrimSpace(cfg.SourceSystem) == "" {
		return fmt.Errorf("infra connector: source system must not be empty")
	}
	if cfg.BatchSize < minBatchSize || cfg.BatchSize > maxBatchSize {
		return fmt.Errorf("infra connector: batch size %d must be between %d and %d", cfg.BatchSize, minBatchSize, maxBatchSize)
	}
	if cfg.Sources != nil {
		if err := infrasyncspec.ValidateSources(infrasyncspec.NormalizeSources(cfg.Sources)); err != nil {
			return fmt.Errorf("infra connector: invalid source mappings: %w", err)
		}
		return nil
	}
	if strings.TrimSpace(cfg.DeviceModel) == "" || strings.TrimSpace(cfg.K8sClusterModel) == "" || strings.TrimSpace(cfg.K8sNodeModel) == "" {
		return fmt.Errorf("infra connector: projection models must not be empty")
	}
	return nil
}

func (s *Syncer) validate() error { return validateConfig(s.cfg) }

func (s *Syncer) syncEntity(ctx context.Context, cfg Config, spec syncEntitySpec, stats *EntitySyncSummary) error {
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

	items, skippedDeleted, skippedInvalid := buildBatchItemsWithFields(cfg, spec.entityType, spec.model, spec.fields, snap.Items)
	stats.SkippedDeleted = skippedDeleted
	stats.SkippedInvalid = skippedInvalid
	observedAt := snap.SnapshotAt.UTC()

	var errs []error
	for chunkIndex := 0; chunkIndex*cfg.BatchSize < len(items); chunkIndex++ {
		if err := ctx.Err(); err != nil {
			stats.Errors++
			errs = append(errs, fmt.Errorf("sync %s: %w", spec.entityType, err))
			break
		}
		start := chunkIndex * cfg.BatchSize
		end := start + cfg.BatchSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]

		sourceRevision, batchID, err := buildBatchIdentity(cfg.SourceSystem, spec.entityType, chunkIndex, observedAt, chunk)
		if err != nil {
			stats.Errors++
			err = fmt.Errorf("sync %s: %w", spec.entityType, err)
			s.log.Error("infra sync batch rejected locally", slog.String("entity", spec.entityType), slog.Any("err", err))
			errs = append(errs, err)
			continue
		}

		result, err := s.client.ApplyProjectionBatch(ctx, BatchRequest{
			BatchID:        batchID,
			SourceSystem:   cfg.SourceSystem,
			SourceRevision: sourceRevision,
			ObservedAt:     observedAt,
			DryRun:         cfg.DryRun,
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
			slog.Bool("dry_run", cfg.DryRun),
		)
	}
	return errors.Join(errs...)
}

// Run executes a full sync immediately, then repeats on the configured
// interval and polls for admin configuration changes and manual requests. Cycle
// errors are logged and do not stop the loop.
func (s *Syncer) Run(ctx context.Context) error {
	if s.cfg.Interval <= 0 {
		return fmt.Errorf("infra connector: interval %s must be positive", s.cfg.Interval)
	}
	const configPollCap = 10 * time.Second
	current := s.cfg
	autoEnabled := true
	var nextFull time.Time
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if remote, err := s.client.FetchConfig(ctx); err == nil {
			if next, applyErr := current.withRemote(remote); applyErr != nil {
				s.log.Warn("infra sync remote config ignored", slog.Any("err", applyErr))
			} else {
				current = next
				autoEnabled = remote.Enabled
			}
		} else if ctx.Err() == nil {
			// Older managers or transient outages fall back to the startup
			// configuration; debug level keeps this from becoming log spam.
			s.log.Debug("infra sync remote config unavailable", slog.Any("err", err))
		}
		now := time.Now()
		if nextFull.IsZero() || !now.Before(nextFull) {
			if autoEnabled {
				s.runCycle(ctx, current)
			}
			nextFull = time.Now().Add(current.Interval)
		}
		s.processPendingRequests(ctx, current, 4)

		poll := configPollCap
		if current.Interval > 0 && current.Interval < poll {
			poll = current.Interval
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func (c Config) withRemote(remote RemoteConfig) (Config, error) {
	next := c
	if remote.IntervalSeconds != 0 {
		if remote.IntervalSeconds < 10 || remote.IntervalSeconds > 86400 {
			return Config{}, fmt.Errorf("infra sync: interval_seconds must be between 10 and 86400")
		}
		next.Interval = time.Duration(remote.IntervalSeconds) * time.Second
	}
	if strings.TrimSpace(remote.DeviceModel) != "" {
		next.DeviceModel = strings.TrimSpace(remote.DeviceModel)
	}
	if strings.TrimSpace(remote.K8sClusterModel) != "" {
		next.K8sClusterModel = strings.TrimSpace(remote.K8sClusterModel)
	}
	if strings.TrimSpace(remote.K8sNodeModel) != "" {
		next.K8sNodeModel = strings.TrimSpace(remote.K8sNodeModel)
	}
	next.DryRun = remote.DryRun
	if remote.Sources != nil {
		next.Sources = infrasyncspec.NormalizeSources(remote.Sources)
	}
	if err := validateConfig(next); err != nil {
		return Config{}, err
	}
	return next, nil
}

func (s *Syncer) runCycle(ctx context.Context, cfg Config) {
	summary, err := s.syncOnce(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.log.Error("infra sync cycle failed", slog.Any("err", err), slog.Any("summary", summary))
		return
	}
	s.log.Info("infra sync cycle completed", slog.Any("summary", summary))
}

// processPendingRequests claims and applies up to limit manual sync requests.
func (s *Syncer) processPendingRequests(ctx context.Context, cfg Config, limit int) {
	connectorID := connectorInstanceID()
	for i := 0; i < limit; i++ {
		if ctx.Err() != nil {
			return
		}
		req, err := s.client.ClaimSyncRequest(ctx, connectorID)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("infra sync claim failed", slog.Any("err", err))
			}
			return
		}
		if req == nil {
			return
		}
		s.handleManualRequest(ctx, cfg, connectorID, req)
	}
}

func connectorInstanceID() string {
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		id := strings.TrimSpace(host)
		if len(id) > 128 {
			id = id[:128]
		}
		return id
	}
	return "infra-connector"
}

// ProcessNextRequest is exported for tests and one-shot tooling. It claims and
// executes at most one manual request and reports whether a request ran.
func (s *Syncer) ProcessNextRequest(ctx context.Context, cfg Config) (bool, error) {
	connectorID := connectorInstanceID()
	req, err := s.client.ClaimSyncRequest(ctx, connectorID)
	if err != nil {
		return false, err
	}
	if req == nil {
		return false, nil
	}
	s.handleManualRequest(ctx, cfg, connectorID, req)
	return true, nil
}

func (s *Syncer) handleManualRequest(ctx context.Context, cfg Config, connectorID string, req *SyncRequest) {
	status := "failed"
	message := ""
	batchID := ""
	sourceRevision := ""
	var ciID *uint64
	complete := func() {
		result := RequestResult{
			ConnectorID: connectorID, Status: status, Message: message,
			BatchID: batchID, CIID: ciID,
		}
		if err := s.client.CompleteSyncRequest(ctx, req.ID, result); err != nil && ctx.Err() == nil {
			s.log.Error("infra sync manual result report failed",
				slog.Uint64("request_id", req.ID), slog.Any("err", err))
		}
	}

	mapping, mapped := sourceMappingFor(cfg, req.TargetType)
	if !mapped {
		status, message = "rejected", "source_mapping_not_configured"
		complete()
		return
	}
	fetch, supported := s.fetchFunc(req.TargetType)
	if !supported {
		status, message = "rejected", "unsupported target_type"
		complete()
		return
	}
	model := mapping.TargetModel
	snap, err := fetch(ctx)
	if err != nil {
		message = "fetch snapshot: " + err.Error()
		complete()
		return
	}
	var found *SnapshotItem
	for i := range snap.Items {
		if snap.Items[i].SourceID == req.SourceID {
			item := snap.Items[i]
			found = &item
			break
		}
	}
	if found == nil {
		status, message = "rejected", "entity_not_found"
		complete()
		return
	}
	if found.Deleted {
		status, message = "rejected", "entity_deleted"
		complete()
		return
	}
	items, skippedDeleted, skippedInvalid := buildBatchItemsWithFields(cfg, req.TargetType, model, mapping.Fields, []SnapshotItem{*found})
	if len(items) != 1 {
		status, message = "rejected", "item_invalid"
		if skippedDeleted > 0 || skippedInvalid > 0 {
			message = fmt.Sprintf("item_invalid (deleted=%d invalid=%d)", skippedDeleted, skippedInvalid)
		}
		complete()
		return
	}
	clusterItemKey := items[0].ItemKey
	if req.TargetType == EntityK8sCluster {
		nodeMapping, mapped := sourceMappingFor(cfg, EntityK8sNode)
		if mapped && nodeMapping.Enabled {
			nodeSnap, nodeErr := s.client.SnapshotK8sNodes(ctx)
			if nodeErr != nil {
				message = "fetch k8s nodes snapshot: " + nodeErr.Error()
				complete()
				return
			}
			clusterUID := snapshotString(found.Values["cluster_uid"])
			if clusterUID == "" {
				clusterUID = strings.TrimSpace(found.SourceID)
			}
			nodeItems := make([]SnapshotItem, 0)
			for _, node := range nodeSnap.Items {
				if node.Deleted {
					continue
				}
				nodeUID := snapshotString(node.Values["cluster_uid"])
				if nodeUID == clusterUID || (clusterUID != "" && strings.HasPrefix(node.SourceID, clusterUID+"/")) {
					nodeItems = append(nodeItems, node)
				}
			}
			if len(nodeItems) > 0 {
				nodeBatch, _, _ := buildBatchItemsWithFields(cfg, EntityK8sNode, nodeMapping.TargetModel, nodeMapping.Fields, nodeItems)
				items = append(items, nodeBatch...)
			}
		}
	}
	observedAt := snap.SnapshotAt.UTC()
	if observedAt.IsZero() {
		message = "snapshot has no snapshot_at"
		complete()
		return
	}
	sourceRevision, batchID, err = buildManualBatchIdentity(cfg.SourceSystem, req.TargetType, req.ID, observedAt, items)
	if err != nil {
		message = err.Error()
		complete()
		return
	}
	result, err := s.client.ApplyProjectionBatch(ctx, BatchRequest{
		BatchID: batchID, SourceSystem: cfg.SourceSystem, SourceRevision: sourceRevision,
		ObservedAt: observedAt, DryRun: cfg.DryRun, AllowRecreate: true, Items: items,
	})
	if err != nil {
		message = "apply projection: " + err.Error()
		complete()
		return
	}
	if result == nil || len(result.Items) == 0 {
		message = "cmdb returned no item result"
		complete()
		return
	}
	itemRes := result.Items[0]
	nodeResults := make([]BatchItemResult, 0, len(result.Items))
	for i := range result.Items {
		if result.Items[i].ItemKey == clusterItemKey {
			itemRes = result.Items[i]
			continue
		}
		nodeResults = append(nodeResults, result.Items[i])
	}
	if itemRes.CIID != nil && *itemRes.CIID > 0 {
		id := uint64(*itemRes.CIID)
		ciID = &id
	}
	message = itemRes.Reason
	if message == "" {
		message = itemRes.Status
	}
	if cfg.DryRun {
		message = "dry-run: " + message
	}
	switch itemRes.Status {
	case "applied", "unchanged":
		if cfg.DryRun {
			status = "dry_run"
		} else {
			status = "succeeded"
		}
	case "conflict":
		status = "conflict"
	case "rejected":
		status = "rejected"
	default:
		status = "failed"
	}
	if status == "succeeded" || status == "dry_run" {
		if nodeStatus, nodeMessage := nodeFailureSummary(nodeResults); nodeStatus != "" {
			status = nodeStatus
			message = nodeMessage
		}
	}
	complete()
	s.log.Info("infra sync manual request processed",
		slog.Uint64("request_id", req.ID),
		slog.String("entity", req.TargetType),
		slog.String("status", status),
		slog.String("batch_id", batchID),
		slog.Bool("dry_run", cfg.DryRun))
}

func buildManualBatchIdentity(sourceSystem, entityType string, requestID uint64, observedAt time.Time, items []BatchItem) (string, string, error) {
	revision, _, err := buildBatchIdentity(sourceSystem, entityType, 0, observedAt, items)
	if err != nil {
		return "", "", err
	}
	batchID := fmt.Sprintf("%s-%s-manual-%d-%s", sourceSystem, entityType, requestID, revision[:16])
	if len(batchID) > maxBatchIDLen {
		sum := sha256.Sum256([]byte(batchID))
		batchID = fmt.Sprintf("manual-%d-%s", requestID, hex.EncodeToString(sum[:24]))
	}
	return revision, batchID, nil
}

// buildBatchItems is the legacy helper that maps using the default field
// mapping for one entity type. Production sync uses buildBatchItemsWithFields
// with the source mapping pulled from the manager configuration.
func buildBatchItems(cfg Config, entityType, model string, items []SnapshotItem) ([]BatchItem, int, int) {
	fields, ok := infrasyncspec.DefaultFields(entityType)
	if !ok {
		return nil, 0, len(items)
	}
	return buildBatchItemsWithFields(cfg, entityType, model, fields, items)
}

func buildBatchItemsWithFields(cfg Config, entityType, model string, fields []infrasyncspec.FieldMapping, items []SnapshotItem) ([]BatchItem, int, int) {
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

		values := make(map[string]any, len(fields))
		for _, mapping := range fields {
			sourceField := strings.TrimSpace(mapping.Source)
			targetAttr := strings.TrimSpace(mapping.Target)
			if sourceField == "" || targetAttr == "" || len(targetAttr) > 64 {
				continue
			}
			if value, ok := item.Values[sourceField]; ok {
				values[targetAttr] = value
			}
		}
		if len(fields) == 0 {
			skippedInvalid++
			continue
		}
		out = append(out, BatchItem{
			ItemKey:    itemKey,
			EntityType: entityType,
			SourceID:   sourceID,
			Model:      model,
			Values:     values,
			References: item.References,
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

// snapshotString reads a string value out of a snapshot item's values map.
func snapshotString(raw any) string {
	value, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// nodeFailureSummary surfaces the worst non-success outcome from the nodes
// synced alongside a cluster manual request. applied/unchanged are healthy;
// conflict needs review, rejected is a deterministic refusal, and anything
// else is treated as a failure.
func nodeFailureSummary(results []BatchItemResult) (string, string) {
	bestStatus := ""
	bestRank := 0
	bestMessage := ""
	for _, result := range results {
		if result.Status == "applied" || result.Status == "unchanged" || result.Status == "dry_run" {
			continue
		}
		status := result.Status
		rank := 1
		switch status {
		case "rejected":
			rank = 2
		case "conflict":
			rank = 3
		default:
			status = "failed"
		}
		if rank <= bestRank {
			continue
		}
		bestStatus = status
		bestRank = rank
		bestMessage = result.Reason
		if bestMessage == "" {
			bestMessage = result.Status
		}
	}
	return bestStatus, bestMessage
}
