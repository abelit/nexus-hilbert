package infraconnector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type fakeBackend struct {
	t *testing.T

	manager *httptest.Server
	cmdb    *httptest.Server

	mu             sync.Mutex
	snapshotAt     time.Time
	devices        []SnapshotItem
	networkDevices []SnapshotItem
	clusters       []SnapshotItem
	nodes          []SnapshotItem
	devicePage     []SnapshotItem // optional multi-page override
	deviceNext     string
	snapshotCalls  map[string]int
	snapshotError  map[string]int
	tokenCalls     int

	batchCalls  []BatchRequest
	batchRaw    []string
	cmdbRespond func(req BatchRequest, callIndex int) (status int, body []byte)

	remoteConfig    RemoteConfig
	remoteConfigSet bool
	requests        []SyncRequest
	claimedIDs      []uint64
	results         map[uint64]RequestResult
}

func newFakeBackend(t *testing.T) *fakeBackend {
	t.Helper()
	fb := &fakeBackend{
		t:             t,
		snapshotAt:    time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		snapshotCalls: map[string]int{},
		snapshotError: map[string]int{},
	}
	fb.manager = httptest.NewServer(http.HandlerFunc(fb.handleManager))
	fb.cmdb = httptest.NewServer(http.HandlerFunc(fb.handleCMDB))
	t.Cleanup(fb.manager.Close)
	t.Cleanup(fb.cmdb.Close)
	return fb
}

func (fb *fakeBackend) config() Config {
	return testConfig(fb.manager.URL, fb.cmdb.URL)
}

func (fb *fakeBackend) client(cfg Config) *Client {
	return NewClient(cfg)
}

func (fb *fakeBackend) handleManager(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == tokenPath {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		fb.mu.Lock()
		fb.tokenCalls++
		fb.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(exchangeResponse{AccessToken: "tok-1", TokenType: "Bearer", ExpiresIn: 3600})
		return
	}

	switch {
	case r.URL.Path == syncConfigPath:
		fb.mu.Lock()
		set, remote := fb.remoteConfigSet, fb.remoteConfig
		fb.mu.Unlock()
		if !set {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(remote)
		return
	case r.URL.Path == claimRequestPath:
		var body struct {
			ConnectorID string `json:"connector_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "decode", http.StatusBadRequest)
			return
		}
		fb.mu.Lock()
		defer fb.mu.Unlock()
		if len(fb.requests) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		req := fb.requests[0]
		fb.requests = fb.requests[1:]
		fb.claimedIDs = append(fb.claimedIDs, req.ID)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(req)
		return
	case strings.HasPrefix(r.URL.Path, "/api/v1/infra-sync/v1/requests/") && strings.HasSuffix(r.URL.Path, "/result"):
		raw := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/infra-sync/v1/requests/"), "/result")
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		var result RequestResult
		if err := json.NewDecoder(r.Body).Decode(&result); err != nil {
			http.Error(w, "decode", http.StatusBadRequest)
			return
		}
		fb.mu.Lock()
		if fb.results == nil {
			fb.results = map[uint64]RequestResult{}
		}
		fb.results[id] = result
		fb.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": result.Status})
		return
	}

	fb.mu.Lock()
	fb.snapshotCalls[r.URL.Path]++
	status := fb.snapshotError[r.URL.Path]
	snapshotAt := fb.snapshotAt
	var entity string
	var items []SnapshotItem
	nextCursor := ""
	switch r.URL.Path {
	case devicesSnapshotPath:
		entity = EntityDevice
		if r.URL.Query().Get("cursor") == "" && fb.devicePage != nil {
			items = fb.devicePage
			nextCursor = fb.deviceNext
		} else {
			items = fb.devices
		}
	case networkDevicesSnapshotPath:
		entity = EntityNetworkDevice
		items = fb.networkDevices
	case clustersSnapshotPath:
		entity = EntityK8sCluster
		items = fb.clusters
	case nodesSnapshotPath:
		entity = EntityK8sNode
		items = fb.nodes
	default:
		fb.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	fb.mu.Unlock()

	if status != 0 {
		http.Error(w, "snapshot failed", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snapshotPageResponse{
		Entity:     entity,
		SnapshotAt: snapshotAt,
		Total:      int64(len(items)),
		Items:      items,
		NextCursor: nextCursor,
	})
}

func (fb *fakeBackend) handleCMDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != projectionBatchesPath {
		http.NotFound(w, r)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var req BatchRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		http.Error(w, "decode body", http.StatusBadRequest)
		return
	}
	fb.mu.Lock()
	fb.batchCalls = append(fb.batchCalls, req)
	fb.batchRaw = append(fb.batchRaw, string(raw))
	callIndex := len(fb.batchCalls) - 1
	respond := fb.cmdbRespond
	fb.mu.Unlock()

	if respond != nil {
		status, body := respond(req, callIndex)
		if status != 0 && status != http.StatusOK {
			if body == nil {
				http.Error(w, "cmdb error", status)
				return
			}
			w.WriteHeader(status)
			_, _ = w.Write(body)
			return
		}
		if body != nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(defaultBatchResult(req))
}

func defaultBatchResult(req BatchRequest) BatchResult {
	res := BatchResult{
		BatchID:        req.BatchID,
		SourceSystem:   req.SourceSystem,
		SourceRevision: req.SourceRevision,
		DryRun:         req.DryRun,
		Counts:         BatchCounts{Total: len(req.Items), Applied: len(req.Items)},
	}
	for _, item := range req.Items {
		res.Items = append(res.Items, BatchItemResult{
			ItemKey:    item.ItemKey,
			EntityType: item.EntityType,
			SourceID:   item.SourceID,
			Status:     "applied",
		})
	}
	return res
}

func (fb *fakeBackend) batches() []BatchRequest {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	out := make([]BatchRequest, len(fb.batchCalls))
	copy(out, fb.batchCalls)
	return out
}

func (fb *fakeBackend) rawBatches() []string {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	out := make([]string, len(fb.batchRaw))
	copy(out, fb.batchRaw)
	return out
}

func (fb *fakeBackend) calls(path string) int {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	return fb.snapshotCalls[path]
}

func (fb *fakeBackend) resultForRequest(id uint64) (RequestResult, bool) {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	res, ok := fb.results[id]
	return res, ok
}

func deviceItem(sourceID string) SnapshotItem {
	return SnapshotItem{
		SourceID:   sourceID,
		Revision:   "rev-" + sourceID,
		ObservedAt: time.Date(2026, 6, 1, 11, 59, 0, 0, time.UTC),
		Values: map[string]any{
			"name":             "name-" + sourceID,
			"hostname":         "host-" + sourceID,
			"os":               "linux",
			"os_version":       "6.8",
			"arch":             "amd64",
			"kernel_version":   "6.8.0",
			"ip_address":       "10.0.0.1",
			"cpu_count":        8,
			"mem_total_bytes":  int64(17_179_869_184),
			"disk_total_bytes": int64(100_000_000_000),
			"roles":            []string{"server"},
			"environment":      "prod",
			"description":      "rack-1",
		},
	}
}

func clusterItem(sourceID string) SnapshotItem {
	return SnapshotItem{
		SourceID: sourceID,
		Values: map[string]any{
			"cluster_uid": sourceID,
			"name":        "cluster-" + sourceID,
			"version":     "1.30",
			"mode":        "managed",
			"status":      "Healthy", // runtime field, must be dropped
		},
	}
}

func nodeItem(sourceID string) SnapshotItem {
	return SnapshotItem{
		SourceID: sourceID,
		Values: map[string]any{
			"cluster_uid":      "cluster-1",
			"node_uid":         "node-1",
			"node_name":        "node-name-1",
			"provider_id":      "aws:///vpc/i-1",
			"kubelet_version":  "v1.30.0",
			"capacity_json":    `{"cpu":"8"}`,
			"allocatable_json": `{"cpu":"7"}`,
			"status":           "Ready", // runtime field, must be dropped
		},
	}
}

func TestBuildBatchItemsDeviceMapping(t *testing.T) {
	cfg := testConfig("", "")
	item := deviceItem("dev-a")
	item.Values["online"] = true
	item.Values["last_seen_at"] = "2026-06-01T12:00:00Z"
	item.Values["cpu_usage"] = 0.42
	item.Values["mem_usage"] = 0.5
	item.Values["disk_usage"] = 0.6
	item.Values["status"] = "online"
	item.Values["edge_token"] = "secret"
	item.Values["roles"] = []string{"server", "gpu"}

	items, deleted, invalid := buildBatchItems(cfg, EntityDevice, cfg.DeviceModel, []SnapshotItem{item})
	if deleted != 0 || invalid != 0 || len(items) != 1 {
		t.Fatalf("mapping result = items %d deleted %d invalid %d", len(items), deleted, invalid)
	}
	got := items[0]
	if got.ItemKey != "device:dev-a" || got.EntityType != EntityDevice || got.SourceID != "dev-a" || got.Model != "host" {
		t.Fatalf("item identity = %+v", got)
	}
	wantValues := map[string]any{
		"name":               "name-dev-a",
		"hostname":           "host-dev-a",
		"os":                 "linux",
		"os_version":         "6.8",
		"arch":               "amd64",
		"kernel_version":     "6.8.0",
		"ip_address":         "10.0.0.1",
		"cpu_count":          8,
		"mem_total_bytes":    int64(17_179_869_184),
		"disk_total_bytes":   int64(100_000_000_000),
		"roles":              []string{"server", "gpu"},
		"device_environment": "prod",
		"description":        "rack-1",
	}
	if !reflect.DeepEqual(got.Values, wantValues) {
		t.Fatalf("values = %#v, want %#v", got.Values, wantValues)
	}
	for _, runtimeField := range []string{"online", "last_seen_at", "cpu_usage", "mem_usage", "disk_usage", "status", "edge_token"} {
		if _, present := got.Values[runtimeField]; present {
			t.Errorf("runtime field %q leaked into values", runtimeField)
		}
	}
}

func TestBuildBatchItemsK8sMapping(t *testing.T) {
	cfg := testConfig("", "")
	clusters, _, invalid := buildBatchItems(cfg, EntityK8sCluster, cfg.K8sClusterModel, []SnapshotItem{clusterItem("uid-1")})
	if invalid != 0 || len(clusters) != 1 {
		t.Fatalf("cluster mapping = %d invalid %d", len(clusters), invalid)
	}
	if clusters[0].ItemKey != "k8s_cluster:uid-1" || clusters[0].Model != "k8s_cluster" {
		t.Fatalf("cluster item = %+v", clusters[0])
	}
	wantCluster := map[string]any{"cluster_uid": "uid-1", "name": "cluster-uid-1", "version": "1.30", "mode": "managed"}
	if !reflect.DeepEqual(clusters[0].Values, wantCluster) {
		t.Fatalf("cluster values = %#v, want %#v", clusters[0].Values, wantCluster)
	}

	nodes, _, invalid := buildBatchItems(cfg, EntityK8sNode, cfg.K8sNodeModel, []SnapshotItem{nodeItem("cluster-1/node-1")})
	if invalid != 0 || len(nodes) != 1 {
		t.Fatalf("node mapping = %d invalid %d", len(nodes), invalid)
	}
	if nodes[0].ItemKey != "k8s_node:cluster-1/node-1" || nodes[0].Model != "k8s_node" {
		t.Fatalf("node item = %+v", nodes[0])
	}
	wantNode := map[string]any{
		"cluster_uid":      "cluster-1",
		"node_uid":         "node-1",
		"node_name":        "node-name-1",
		"provider_id":      "aws:///vpc/i-1",
		"kubelet_version":  "v1.30.0",
		"capacity_json":    `{"cpu":"8"}`,
		"allocatable_json": `{"cpu":"7"}`,
	}
	if !reflect.DeepEqual(nodes[0].Values, wantNode) {
		t.Fatalf("node values = %#v, want %#v", nodes[0].Values, wantNode)
	}
}

func TestBuildBatchItemsSkipRulesAndSorting(t *testing.T) {
	cfg := testConfig("", "")
	tooLong := strings.Repeat("x", 114) // canonical key manager:device:<id> = 129 > 128
	items, deleted, invalid := buildBatchItems(cfg, EntityDevice, cfg.DeviceModel, []SnapshotItem{
		deviceItem("dev-b"),
		{SourceID: "dev-deleted", Deleted: true},
		{SourceID: ""},
		{SourceID: "   "},
		deviceItem(tooLong),
		deviceItem("dev-a"),
		deviceItem("dev-a"), // duplicate item_key
	})
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2: %+v", len(items), items)
	}
	if deleted != 1 {
		t.Errorf("skippedDeleted = %d, want 1", deleted)
	}
	if invalid != 4 {
		t.Errorf("skippedInvalid = %d, want 4", invalid)
	}
	if items[0].ItemKey != "device:dev-a" || items[1].ItemKey != "device:dev-b" {
		t.Fatalf("items not sorted by item_key: %q, %q", items[0].ItemKey, items[1].ItemKey)
	}
}

func TestSyncOnceDeterministicBatches(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-b"), deviceItem("dev-a")}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}
	if summary.Devices.Fetched != 2 || summary.Devices.Batches != 1 || summary.Devices.Applied != 2 {
		t.Fatalf("summary = %+v", summary.Devices)
	}
	first := fb.batches()
	if len(first) != 1 {
		t.Fatalf("batches = %d, want 1", len(first))
	}
	req := first[0]
	if len(req.Items) != 2 || req.Items[0].ItemKey != "device:dev-a" || req.Items[1].ItemKey != "device:dev-b" {
		t.Fatalf("items = %+v", req.Items)
	}
	if req.SourceSystem != "manager" || req.DryRun {
		t.Fatalf("batch envelope = %+v", req)
	}
	if !strings.HasPrefix(req.BatchID, "manager-device-0-") {
		t.Errorf("batch_id = %q, want manager-device-0-<digest>", req.BatchID)
	}
	if len(req.BatchID) > 128 || len(req.SourceRevision) != 64 {
		t.Errorf("batch_id len %d revision len %d", len(req.BatchID), len(req.SourceRevision))
	}
	if !req.ObservedAt.Equal(fb.snapshotAt) {
		t.Errorf("observed_at = %v, want %v", req.ObservedAt, fb.snapshotAt)
	}
	firstRaw := fb.rawBatches()

	// Repeating against the same snapshot produces the identical payload and
	// batch identity, so the CMDB projection API can replay idempotently.
	if _, err := syncer.SyncOnce(context.Background()); err != nil {
		t.Fatalf("second SyncOnce() error = %v", err)
	}
	second := fb.batches()
	if len(second) != 2 {
		t.Fatalf("batches after second sync = %d, want 2", len(second))
	}
	if second[1].BatchID != req.BatchID || second[1].SourceRevision != req.SourceRevision {
		t.Fatalf("repeat batch identity = %q/%q, want %q/%q",
			second[1].BatchID, second[1].SourceRevision, req.BatchID, req.SourceRevision)
	}
	if raw := fb.rawBatches(); raw[1] != firstRaw[0] {
		t.Fatalf("repeat payload differs:\n%s\n%s", firstRaw[0], raw[1])
	}

	// A new snapshot_at changes both the payload digest and batch_id.
	fb.mu.Lock()
	fb.snapshotAt = fb.snapshotAt.Add(time.Minute)
	fb.mu.Unlock()
	if _, err := syncer.SyncOnce(context.Background()); err != nil {
		t.Fatalf("third SyncOnce() error = %v", err)
	}
	third := fb.batches()[2]
	if third.BatchID == req.BatchID || third.SourceRevision == req.SourceRevision {
		t.Fatalf("new snapshot_at reused batch identity %q/%q", third.BatchID, third.SourceRevision)
	}
}

func TestSyncOnceChunksAndAggregatesCounts(t *testing.T) {
	fb := newFakeBackend(t)
	for _, id := range []string{"dev-e", "dev-a", "dev-d", "dev-b", "dev-c", "dev-deleted"} {
		item := deviceItem(id)
		item.Deleted = id == "dev-deleted"
		fb.devices = append(fb.devices, item)
	}
	cfg := fb.config()
	cfg.BatchSize = 2
	fb.cmdbRespond = func(req BatchRequest, callIndex int) (int, []byte) {
		counts := []BatchCounts{
			{Total: 2, Applied: 2},
			{Total: 2, Unchanged: 1, Conflict: 1},
			{Total: 1, Rejected: 1},
		}[callIndex]
		body, _ := json.Marshal(BatchResult{
			BatchID:        req.BatchID,
			SourceSystem:   req.SourceSystem,
			SourceRevision: req.SourceRevision,
			DryRun:         req.DryRun,
			Counts:         counts,
		})
		return http.StatusOK, body
	}
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}
	got := summary.Devices
	if got.Fetched != 6 || got.SkippedDeleted != 1 || got.SkippedInvalid != 0 || got.Batches != 3 {
		t.Fatalf("summary = %+v", got)
	}
	if got.Applied != 2 || got.Unchanged != 1 || got.Conflict != 1 || got.Rejected != 1 {
		t.Fatalf("aggregated counts = %+v", got)
	}
	batches := fb.batches()
	if len(batches) != 3 {
		t.Fatalf("batches = %d, want 3", len(batches))
	}
	wantSizes := []int{2, 2, 1}
	var allKeys []string
	for i, batch := range batches {
		if len(batch.Items) != wantSizes[i] {
			t.Errorf("batch %d size = %d, want %d", i, len(batch.Items), wantSizes[i])
		}
		if !strings.Contains(batch.BatchID, "-device-"+strconv.Itoa(i)+"-") {
			t.Errorf("batch %d id = %q, want chunk index %d", i, batch.BatchID, i)
		}
		if len(batch.SourceRevision) != 64 {
			t.Errorf("batch %d revision = %q", i, batch.SourceRevision)
		}
		for _, item := range batch.Items {
			allKeys = append(allKeys, item.ItemKey)
		}
	}
	wantKeys := []string{
		"device:dev-a", "device:dev-b",
		"device:dev-c", "device:dev-d",
		"device:dev-e",
	}
	if !reflect.DeepEqual(allKeys, wantKeys) {
		t.Fatalf("keys across chunks = %v, want %v", allKeys, wantKeys)
	}
}

func TestSyncOnceMapsAllEntitiesAndDryRun(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1")}
	fb.clusters = []SnapshotItem{clusterItem("uid-1")}
	fb.nodes = []SnapshotItem{nodeItem("cluster-1/node-1")}
	cfg := fb.config()
	cfg.DeviceModel = "host_prod"
	cfg.K8sClusterModel = "cluster_prod"
	cfg.K8sNodeModel = "node_prod"
	cfg.DryRun = true
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}
	if summary.Devices.Batches != 1 || summary.K8sClusters.Batches != 1 || summary.K8sNodes.Batches != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.K8sClusters.Fetched != 1 || summary.K8sNodes.Fetched != 1 {
		t.Fatalf("fetched counts = %+v / %+v", summary.K8sClusters, summary.K8sNodes)
	}

	byEntity := map[string]BatchRequest{}
	for _, batch := range fb.batches() {
		if !batch.DryRun {
			t.Errorf("batch %s dry_run = false, want true", batch.BatchID)
		}
		if len(batch.Items) != 1 {
			t.Fatalf("batch %s items = %d", batch.BatchID, len(batch.Items))
		}
		byEntity[batch.Items[0].EntityType] = batch
	}
	if got := byEntity[EntityDevice].Items[0]; got.Model != "host_prod" || got.ItemKey != "device:dev-1" {
		t.Errorf("device item = %+v", got)
	}
	if got := byEntity[EntityK8sCluster].Items[0]; got.Model != "cluster_prod" || got.ItemKey != "k8s_cluster:uid-1" {
		t.Errorf("cluster item = %+v", got)
	}
	if got := byEntity[EntityK8sNode].Items[0]; got.Model != "node_prod" || got.ItemKey != "k8s_node:cluster-1/node-1" {
		t.Errorf("node item = %+v", got)
	}
	if _, leaked := byEntity[EntityK8sCluster].Items[0].Values["status"]; leaked {
		t.Error("cluster runtime status leaked into batch values")
	}
	if _, leaked := byEntity[EntityK8sNode].Items[0].Values["status"]; leaked {
		t.Error("node runtime status leaked into batch values")
	}
}

func TestSyncOnceCMDBErrorIsReportedAndDoesNotStopOtherBatches(t *testing.T) {
	fb := newFakeBackend(t)
	for _, id := range []string{"dev-a", "dev-b", "dev-c", "dev-d", "dev-e"} {
		fb.devices = append(fb.devices, deviceItem(id))
	}
	fb.clusters = []SnapshotItem{clusterItem("uid-1")}
	cfg := fb.config()
	cfg.BatchSize = 2
	fb.cmdbRespond = func(req BatchRequest, callIndex int) (int, []byte) {
		if callIndex == 1 {
			return http.StatusInternalServerError, []byte("cmdb backend down")
		}
		return 0, nil // fall through to default success response
	}
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err == nil {
		t.Fatal("SyncOnce() error = nil, want aggregated CMDB error")
	}
	if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "cmdb backend down") {
		t.Fatalf("error = %q, want status and bounded body", err)
	}
	got := summary.Devices
	if got.Errors != 1 || got.Batches != 2 {
		t.Fatalf("device summary = %+v, want errors=1 batches=2", got)
	}
	if got.Applied != 3 {
		t.Fatalf("device applied = %d, want 3 (2 + 1 from successful chunks)", got.Applied)
	}
	if summary.K8sClusters.Batches != 1 || summary.K8sClusters.Applied != 1 {
		t.Fatalf("cluster summary = %+v, want continued sync", summary.K8sClusters)
	}
	// 3 device chunks + 1 cluster batch: the two successful device chunks and
	// the cluster batch all reached the CMDB.
	if batches := fb.batches(); len(batches) != 4 {
		t.Fatalf("cmdb batches = %d, want 4", len(batches))
	}
}

func TestSyncOnceFetchErrorContinuesOtherEntities(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1")}
	fb.clusters = []SnapshotItem{clusterItem("uid-1")}
	fb.snapshotError[devicesSnapshotPath] = http.StatusBadGateway
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err == nil {
		t.Fatal("SyncOnce() error = nil, want fetch error")
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("error = %q, want 502", err)
	}
	if summary.Devices.Errors != 1 || summary.Devices.Fetched != 0 {
		t.Fatalf("device summary = %+v", summary.Devices)
	}
	if summary.K8sClusters.Batches != 1 || summary.K8sClusters.Applied != 1 {
		t.Fatalf("cluster summary = %+v, want cluster sync to continue", summary.K8sClusters)
	}
}

func TestSyncOnceAllSkippedSubmitsNoBatch(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{
		{SourceID: "dev-deleted", Deleted: true},
		{SourceID: ""},
	}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}
	if summary.Devices.Fetched != 2 || summary.Devices.SkippedDeleted != 1 || summary.Devices.SkippedInvalid != 1 {
		t.Fatalf("device summary = %+v", summary.Devices)
	}
	if len(fb.batches()) != 0 {
		t.Fatalf("cmdb batches = %d, want 0", len(fb.batches()))
	}
}

func TestSyncOncePaginationViaClient(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-2")}
	fb.devicePage = []SnapshotItem{deviceItem("dev-1")}
	fb.deviceNext = "next-1"
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}
	if summary.Devices.Fetched != 2 || summary.Devices.Batches != 1 {
		t.Fatalf("device summary = %+v", summary.Devices)
	}
	if calls := fb.calls(devicesSnapshotPath); calls != 2 {
		t.Fatalf("device snapshot calls = %d, want 2 pages", calls)
	}
	batches := fb.batches()
	if len(batches) != 1 || len(batches[0].Items) != 2 {
		t.Fatalf("batches = %+v", batches)
	}
	keys := []string{batches[0].Items[0].ItemKey, batches[0].Items[1].ItemKey}
	sort.Strings(keys)
	if !reflect.DeepEqual(keys, []string{"device:dev-1", "device:dev-2"}) {
		t.Fatalf("keys = %v", keys)
	}
}

func TestRunImmediateTickerAndCancel(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1")}
	cfg := fb.config()
	cfg.Interval = 20 * time.Millisecond
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- syncer.Run(ctx) }()

	waitUntil(t, time.Second, func() bool { return fb.calls(devicesSnapshotPath) >= 1 })
	// The ticker should trigger at least one more sync.
	waitUntil(t, time.Second, func() bool { return fb.calls(devicesSnapshotPath) >= 2 })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit after context cancellation")
	}
}

func TestRunRejectsNonPositiveInterval(t *testing.T) {
	cfg := testConfig("http://manager", "http://cmdb")
	cfg.Interval = 0
	syncer := NewSyncer(cfg, NewClient(cfg), discardLogger())
	if err := syncer.Run(context.Background()); err == nil {
		t.Fatal("Run() error = nil, want interval error")
	}
}

func TestSyncOnceAggregatesMultipleChunkErrors(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-a"), deviceItem("dev-b"), deviceItem("dev-c")}
	cfg := fb.config()
	cfg.BatchSize = 1
	fb.cmdbRespond = func(_ BatchRequest, _ int) (int, []byte) {
		return http.StatusBadRequest, []byte("invalid batch")
	}
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	summary, err := syncer.SyncOnce(context.Background())
	if err == nil {
		t.Fatal("SyncOnce() error = nil, want errors")
	}
	if got := countLeafErrors(err); got != 3 {
		t.Fatalf("leaf errors = %d, want 3 (%v)", got, err)
	}
	if summary.Devices.Errors != 3 || summary.Devices.Batches != 0 {
		t.Fatalf("device summary = %+v", summary.Devices)
	}
}

func countLeafErrors(err error) int {
	if err == nil {
		return 0
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		total := 0
		for _, child := range multi.Unwrap() {
			total += countLeafErrors(child)
		}
		return total
	}
	if single := errors.Unwrap(err); single != nil {
		return countLeafErrors(single)
	}
	return 1
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestClientRemoteConfigAndManualRequestMethods(t *testing.T) {
	fb := newFakeBackend(t)
	cfg := fb.config()
	client := fb.client(cfg)
	ctx := context.Background()

	// Config endpoint 404 is an error so the caller can fall back.
	if _, err := client.FetchConfig(ctx); err == nil {
		t.Fatal("FetchConfig error = nil, want 404 error")
	}
	fb.mu.Lock()
	fb.remoteConfig = RemoteConfig{Enabled: true, IntervalSeconds: 60, DryRun: true, DeviceModel: "host_x", K8sClusterModel: "kc_x", K8sNodeModel: "kn_x"}
	fb.remoteConfigSet = true
	fb.mu.Unlock()
	remote, err := client.FetchConfig(ctx)
	if err != nil || remote.DeviceModel != "host_x" || !remote.DryRun || remote.IntervalSeconds != 60 {
		t.Fatalf("FetchConfig = %+v, %v", remote, err)
	}

	if req, err := client.ClaimSyncRequest(ctx, "conn-1"); err != nil || req != nil {
		t.Fatalf("empty claim = %+v, %v", req, err)
	}
	fb.mu.Lock()
	fb.requests = append(fb.requests, SyncRequest{ID: 7, TargetType: EntityDevice, TargetID: 3, SourceID: "dev-3", TargetName: "host-3"})
	fb.mu.Unlock()
	req, err := client.ClaimSyncRequest(ctx, "conn-1")
	if err != nil || req == nil || req.ID != 7 || req.SourceID != "dev-3" {
		t.Fatalf("claim = %+v, %v", req, err)
	}
	ciID := uint64(88)
	if err := client.CompleteSyncRequest(ctx, 7, RequestResult{
		ConnectorID: "conn-1", Status: "succeeded", Message: "applied", BatchID: "batch-7", CIID: &ciID,
	}); err != nil {
		t.Fatalf("CompleteSyncRequest: %v", err)
	}
	got, ok := fb.resultForRequest(7)
	if !ok || got.Status != "succeeded" || got.BatchID != "batch-7" || got.CIID == nil || *got.CIID != 88 {
		t.Fatalf("result = %+v, ok=%v", got, ok)
	}
}

func TestProcessNextRequestAppliesOneEntity(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1"), deviceItem("dev-2")}
	fb.requests = []SyncRequest{{ID: 9, TargetType: EntityDevice, TargetID: 2, SourceID: "dev-2", TargetName: "host-2"}}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	ran, err := syncer.ProcessNextRequest(context.Background(), cfg)
	if err != nil || !ran {
		t.Fatalf("ProcessNextRequest = %v, %v", ran, err)
	}
	batches := fb.batches()
	if len(batches) != 1 || len(batches[0].Items) != 1 || !batches[0].AllowRecreate {
		t.Fatalf("batches = %+v", batches)
	}
	item := batches[0].Items[0]
	if item.SourceID != "dev-2" || item.Model != cfg.DeviceModel {
		t.Fatalf("item = %+v", item)
	}
	if !strings.Contains(batches[0].BatchID, "manual-9") {
		t.Fatalf("batch id = %q, want manual request marker", batches[0].BatchID)
	}
	res, ok := fb.resultForRequest(9)
	if !ok || res.Status != "succeeded" || res.BatchID != batches[0].BatchID {
		t.Fatalf("result = %+v, ok=%v", res, ok)
	}
	if again, err := syncer.ProcessNextRequest(context.Background(), cfg); err != nil || again {
		t.Fatalf("empty ProcessNextRequest = %v, %v", again, err)
	}
}

func TestProcessNextRequestReportsMissingDeletedAndConflict(t *testing.T) {
	fb := newFakeBackend(t)
	fb.requests = []SyncRequest{{ID: 1, TargetType: EntityDevice, SourceID: "missing"}}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())
	if _, err := syncer.ProcessNextRequest(context.Background(), cfg); err != nil {
		t.Fatalf("missing request: %v", err)
	}
	if res, _ := fb.resultForRequest(1); res.Status != "rejected" || res.Message != "entity_not_found" {
		t.Fatalf("missing result = %+v", res)
	}

	deleted := deviceItem("dev-del")
	deleted.Deleted = true
	fb.devices = []SnapshotItem{deleted}
	fb.requests = append(fb.requests, SyncRequest{ID: 2, TargetType: EntityDevice, SourceID: "dev-del"})
	if _, err := syncer.ProcessNextRequest(context.Background(), cfg); err != nil {
		t.Fatalf("deleted request: %v", err)
	}
	if res, _ := fb.resultForRequest(2); res.Status != "rejected" || res.Message != "entity_deleted" {
		t.Fatalf("deleted result = %+v", res)
	}

	fb.devices = []SnapshotItem{deviceItem("dev-c")}
	fb.requests = append(fb.requests, SyncRequest{ID: 3, TargetType: EntityDevice, SourceID: "dev-c"})
	fb.cmdbRespond = func(req BatchRequest, _ int) (int, []byte) {
		res := defaultBatchResult(req)
		res.Counts = BatchCounts{Total: 1, Conflict: 1}
		res.Items[0].Status = "conflict"
		res.Items[0].Reason = "canonical_key_exists"
		body, _ := json.Marshal(res)
		return http.StatusOK, body
	}
	if _, err := syncer.ProcessNextRequest(context.Background(), cfg); err != nil {
		t.Fatalf("conflict request: %v", err)
	}
	if res, _ := fb.resultForRequest(3); res.Status != "conflict" || res.Message != "canonical_key_exists" {
		t.Fatalf("conflict result = %+v", res)
	}
}

func clusterNodeItem(clusterUID, nodeUID string) SnapshotItem {
	item := nodeItem(clusterUID + "/" + nodeUID)
	item.SourceID = clusterUID + "/" + nodeUID
	item.Values["cluster_uid"] = clusterUID
	item.Values["node_uid"] = nodeUID
	return item
}

func TestProcessNextRequestClusterAlsoSyncsItsNodes(t *testing.T) {
	fb := newFakeBackend(t)
	fb.clusters = []SnapshotItem{clusterItem("cluster-1"), clusterItem("cluster-2")}
	deletedNode := clusterNodeItem("cluster-1", "node-deleted")
	deletedNode.Deleted = true
	fb.nodes = []SnapshotItem{
		clusterNodeItem("cluster-1", "node-a"),
		clusterNodeItem("cluster-1", "node-b"),
		deletedNode,
		clusterNodeItem("cluster-2", "node-c"),
	}
	fb.requests = []SyncRequest{{ID: 11, TargetType: EntityK8sCluster, TargetID: 4, SourceID: "cluster-1", TargetName: "cluster-1"}}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	ran, err := syncer.ProcessNextRequest(context.Background(), cfg)
	if err != nil || !ran {
		t.Fatalf("ProcessNextRequest = %v, %v", ran, err)
	}
	batches := fb.batches()
	if len(batches) != 1 {
		t.Fatalf("batches = %d, want 1", len(batches))
	}
	batch := batches[0]
	if !batch.AllowRecreate || len(batch.Items) != 3 {
		t.Fatalf("batch = %+v, want cluster + 2 nodes", batch)
	}
	if batch.Items[0].EntityType != EntityK8sCluster || batch.Items[0].Model != cfg.K8sClusterModel {
		t.Fatalf("first item = %+v, want the cluster", batch.Items[0])
	}
	nodeSources := []string{}
	for _, item := range batch.Items[1:] {
		if item.EntityType != EntityK8sNode || item.Model != cfg.K8sNodeModel {
			t.Fatalf("node item = %+v", item)
		}
		nodeSources = append(nodeSources, item.SourceID)
	}
	sort.Strings(nodeSources)
	if !reflect.DeepEqual(nodeSources, []string{"cluster-1/node-a", "cluster-1/node-b"}) {
		t.Fatalf("node sources = %v, want only this cluster's live nodes", nodeSources)
	}
	if got := fb.calls(nodesSnapshotPath); got != 1 {
		t.Fatalf("node snapshot calls = %d, want 1", got)
	}
	res, ok := fb.resultForRequest(11)
	if !ok || res.Status != "succeeded" || res.BatchID != batch.BatchID {
		t.Fatalf("result = %+v, ok=%v", res, ok)
	}
}

func TestProcessNextRequestClusterReportsNodeFailure(t *testing.T) {
	fb := newFakeBackend(t)
	fb.clusters = []SnapshotItem{clusterItem("cluster-1")}
	fb.nodes = []SnapshotItem{clusterNodeItem("cluster-1", "node-a"), clusterNodeItem("cluster-1", "node-b")}
	fb.requests = []SyncRequest{{ID: 12, TargetType: EntityK8sCluster, TargetID: 4, SourceID: "cluster-1"}}
	fb.cmdbRespond = func(req BatchRequest, _ int) (int, []byte) {
		res := defaultBatchResult(req)
		for i := range res.Items {
			if res.Items[i].EntityType == EntityK8sNode && res.Items[i].SourceID == "cluster-1/node-b" {
				res.Items[i].Status = "rejected"
				res.Items[i].Reason = "invalid_value"
			}
		}
		body, _ := json.Marshal(res)
		return http.StatusOK, body
	}
	cfg := fb.config()
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	if _, err := syncer.ProcessNextRequest(context.Background(), cfg); err != nil {
		t.Fatalf("ProcessNextRequest: %v", err)
	}
	res, ok := fb.resultForRequest(12)
	if !ok || res.Status != "rejected" || res.Message != "invalid_value" {
		t.Fatalf("result = %+v, want node failure surfaced", res)
	}
}

func TestRunUsesRemoteConfigAndProcessesManualRequest(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1")}
	fb.mu.Lock()
	fb.remoteConfig = RemoteConfig{Enabled: false, DryRun: true, DeviceModel: "host_remote", K8sClusterModel: "kc", K8sNodeModel: "kn"}
	fb.remoteConfigSet = true
	fb.requests = []SyncRequest{{ID: 21, TargetType: EntityDevice, SourceID: "dev-1", TargetName: "host-1"}}
	fb.mu.Unlock()
	cfg := fb.config()
	cfg.Interval = 20 * time.Millisecond
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- syncer.Run(ctx) }()
	waitUntil(t, time.Second, func() bool {
		res, ok := fb.resultForRequest(21)
		return ok && res.Status == "dry_run"
	})
	if fb.calls(devicesSnapshotPath) == 0 {
		t.Fatal("manual request did not fetch device snapshot")
	}
	batches := fb.batches()
	if len(batches) != 1 || !batches[0].DryRun || batches[0].Items[0].Model != "host_remote" {
		t.Fatalf("batches = %+v", batches)
	}
	// Scheduled sync is disabled by the remote config; the only snapshot
	// fetch was the manual request.
	if got := fb.calls(devicesSnapshotPath); got != 1 {
		t.Fatalf("device snapshot calls = %d, want 1", got)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit")
	}
}

func networkDeviceItem(sourceID string) SnapshotItem {
	return SnapshotItem{
		SourceID:   sourceID,
		Revision:   "rev-" + sourceID,
		ObservedAt: time.Date(2026, 6, 1, 11, 59, 0, 0, time.UTC),
		Values: map[string]any{
			"name":                 "core-switch",
			"description":          "core",
			"hostname":             "core-switch",
			"ip_address":           "10.0.0.2",
			"roles":                []string{"network"},
			"device_kind":          "switch",
			"vendor":               "Cisco",
			"model":                "C9300",
			"serial_number":        "SN-1",
			"management_address":   "10.0.0.2",
			"sys_name":             "core-switch",
			"sys_description":      "Cisco IOS",
			"snmp_engine_id":       "engine-1",
			"lldp_chassis_id":      "chassis-1",
			"lldp_chassis_subtype": "local",
			"bridge_base_mac":      "aa:bb:cc:dd:ee:ff",
			"environment":          "prod",
		},
	}
}

func TestSyncOnceUsesConfiguredFieldMappingsAndNetworkDevices(t *testing.T) {
	fb := newFakeBackend(t)
	fb.devices = []SnapshotItem{deviceItem("dev-1")}
	fb.networkDevices = []SnapshotItem{networkDeviceItem("net-1")}
	cfg := fb.config()
	cfg.Sources = []infrasyncspec.SourceMapping{
		{
			SourceType: EntityDevice, Enabled: true, TargetModel: "host_custom",
			Fields: []infrasyncspec.FieldMapping{
				{Source: "name", Target: "asset_name"},
				{Source: "environment", Target: "env"},
			},
		},
		{
			SourceType: EntityNetworkDevice, Enabled: true, TargetModel: "switch_custom",
			Fields: []infrasyncspec.FieldMapping{
				{Source: "vendor", Target: "vendor_brand"},
				{Source: "serial_number", Target: "serial"},
				{Source: "snmp_engine_id", Target: "engine"},
			},
		},
		{
			SourceType: EntityK8sCluster, Enabled: false, TargetModel: "k8s_cluster",
			Fields: []infrasyncspec.FieldMapping{{Source: "cluster_uid", Target: "cluster_uid"}},
		},
	}
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())
	summary, err := syncer.SyncOnce(context.Background())
	if err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if summary.Devices.Fetched != 1 || summary.NetworkDevices.Fetched != 1 || summary.K8sClusters.Fetched != 0 {
		t.Fatalf("summary = %+v", summary)
	}
	if fb.calls(clustersSnapshotPath) != 0 {
		t.Fatal("disabled source was fetched")
	}
	batches := fb.batches()
	if len(batches) != 2 {
		t.Fatalf("batches = %+v", batches)
	}
	byEntity := map[string]BatchRequest{}
	for _, b := range batches {
		if len(b.Items) == 1 {
			byEntity[b.Items[0].EntityType] = b
		}
	}
	devBatch := byEntity[EntityDevice]
	if devBatch.AllowRecreate {
		t.Fatal("scheduled sync must not allow recreating deleted CIs")
	}
	if devBatch.Items[0].Model != "host_custom" || devBatch.Items[0].Values["asset_name"] != "name-dev-1" || devBatch.Items[0].Values["env"] != "prod" {
		t.Fatalf("device batch = %+v", devBatch)
	}
	if _, ok := devBatch.Items[0].Values["name"]; ok {
		t.Fatalf("unmapped field leaked: %+v", devBatch.Items[0].Values)
	}
	netBatch := byEntity[EntityNetworkDevice]
	if netBatch.Items[0].Model != "switch_custom" || netBatch.Items[0].Values["vendor_brand"] != "Cisco" || netBatch.Items[0].Values["serial"] != "SN-1" || netBatch.Items[0].Values["engine"] != "engine-1" {
		t.Fatalf("network batch = %+v", netBatch)
	}
	if _, ok := netBatch.Items[0].Values["vendor"]; ok {
		t.Fatalf("unmapped network field leaked: %+v", netBatch.Items[0].Values)
	}
}

func TestProcessNextRequestNetworkDeviceMapping(t *testing.T) {
	fb := newFakeBackend(t)
	fb.networkDevices = []SnapshotItem{networkDeviceItem("net-1")}
	fb.requests = []SyncRequest{{ID: 5, TargetType: EntityNetworkDevice, SourceID: "net-1", TargetName: "core-switch"}}
	cfg := fb.config()
	cfg.Sources = []infrasyncspec.SourceMapping{{
		SourceType: EntityNetworkDevice, Enabled: false, TargetModel: "switch_custom",
		Fields: []infrasyncspec.FieldMapping{
			{Source: "vendor", Target: "vendor_brand"},
			{Source: "management_address", Target: "mgmt_ip"},
		},
	}}
	syncer := NewSyncer(cfg, fb.client(cfg), discardLogger())
	ran, err := syncer.ProcessNextRequest(context.Background(), cfg)
	if err != nil || !ran {
		t.Fatalf("ProcessNextRequest = %v, %v", ran, err)
	}
	batches := fb.batches()
	if len(batches) != 1 || batches[0].Items[0].Model != "switch_custom" || batches[0].Items[0].Values["vendor_brand"] != "Cisco" || batches[0].Items[0].Values["mgmt_ip"] != "10.0.0.2" {
		t.Fatalf("batches = %+v", batches)
	}
	res, ok := fb.resultForRequest(5)
	if !ok || res.Status != "succeeded" {
		t.Fatalf("result = %+v, ok=%v", res, ok)
	}
}

func TestBuildBatchItemsCarriesRelationReferences(t *testing.T) {
	cfg := testConfig("", "")
	item := SnapshotItem{
		SourceID:   "cluster/node",
		ObservedAt: time.Now().UTC(),
		Values:     map[string]any{"cluster_uid": "c1", "node_uid": "n1"},
		References: map[string]string{"host": "host-source-id"},
	}
	items, _, invalid := buildBatchItems(cfg, EntityK8sNode, cfg.K8sNodeModel, []SnapshotItem{item})
	if invalid != 0 || len(items) != 1 {
		t.Fatalf("items = %d invalid = %d", len(items), invalid)
	}
	if items[0].References["host"] != "host-source-id" {
		t.Fatalf("references = %#v", items[0].References)
	}
	if _, leaked := items[0].Values["host"]; leaked {
		t.Fatalf("reference leaked into values: %#v", items[0].Values)
	}
}
