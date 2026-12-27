package infrasync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
	"time"

	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
)

type fakeRepo struct {
	devices  []DeviceRecord
	network  []NetworkDeviceRecord
	clusters []K8sClusterRecord
	nodes    []K8sNodeRecord
	totals   map[string]int64
	err      error

	gotAfter uint64
	gotLimit int
}

func (f *fakeRepo) ListDevices(_ context.Context, afterID uint64, limit int) ([]DeviceRecord, int64, error) {
	f.gotAfter, f.gotLimit = afterID, limit
	if f.err != nil {
		return nil, 0, f.err
	}
	return filterRecords(f.devices, afterID, limit, func(r DeviceRecord) uint64 { return r.ID }), f.total("devices", int64(len(f.devices))), nil
}

func (f *fakeRepo) ListNetworkDevices(_ context.Context, afterID uint64, limit int) ([]NetworkDeviceRecord, int64, error) {
	f.gotAfter, f.gotLimit = afterID, limit
	if f.err != nil {
		return nil, 0, f.err
	}
	return filterRecords(f.network, afterID, limit, func(r NetworkDeviceRecord) uint64 { return r.ID }), f.total("network", int64(len(f.network))), nil
}

func (f *fakeRepo) ListK8sClusters(_ context.Context, afterID uint64, limit int) ([]K8sClusterRecord, int64, error) {
	f.gotAfter, f.gotLimit = afterID, limit
	if f.err != nil {
		return nil, 0, f.err
	}
	return filterRecords(f.clusters, afterID, limit, func(r K8sClusterRecord) uint64 { return r.ID }), f.total("clusters", int64(len(f.clusters))), nil
}

func (f *fakeRepo) ListK8sNodes(_ context.Context, afterID uint64, limit int) ([]K8sNodeRecord, int64, error) {
	f.gotAfter, f.gotLimit = afterID, limit
	if f.err != nil {
		return nil, 0, f.err
	}
	return filterRecords(f.nodes, afterID, limit, func(r K8sNodeRecord) uint64 { return r.ID }), f.total("nodes", int64(len(f.nodes))), nil
}

func (f *fakeRepo) total(key string, fallback int64) int64 {
	if v, ok := f.totals[key]; ok {
		return v
	}
	return fallback
}

func filterRecords[T any](rows []T, afterID uint64, limit int, id func(T) uint64) []T {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		if id(row) <= afterID {
			continue
		}
		out = append(out, row)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

func testUsecase(t *testing.T, repo *fakeRepo, now time.Time) *Usecase {
	t.Helper()
	uc := NewUsecase(repo)
	uc.now = func() time.Time { return now }
	return uc
}

func TestSnapshotDevicesMapsStaticFieldsAndTombstones(t *testing.T) {
	updated := time.Date(2026, 12, 20, 8, 30, 0, 123456789, time.UTC)
	deletedAt := time.Date(2026, 12, 21, 9, 0, 0, 987654321, time.UTC)
	env := "prod"
	repo := &fakeRepo{
		devices: []DeviceRecord{
			{
				ID:             7,
				Fingerprint:    "fp-live",
				Name:           "host-7",
				Description:    "primary",
				Hostname:       "host-7.local",
				OS:             "linux",
				OSVersion:      "22.04",
				Arch:           "amd64",
				KernelVersion:  "6.8.0",
				IPAddress:      "10.0.0.7",
				CPUCount:       16,
				MemTotalBytes:  64 << 30,
				DiskTotalBytes: 2 << 40,
				Roles:          devicemodel.RoleBitServer | devicemodel.RoleBitStorage,
				UpdatedAt:      updated,
			},
			{
				ID:          9,
				Fingerprint: "fp-deleted",
				Name:        "host-9",
				Environment: &env,
				Roles:       devicemodel.RoleBitGPU,
				UpdatedAt:   time.Date(2026, 12, 19, 1, 2, 3, 0, time.UTC),
				Deleted:     true,
				DeletedAt:   &deletedAt,
			},
		},
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 555, time.FixedZone("CST", 8*3600))
	page, err := testUsecase(t, repo, now).SnapshotDevices(context.Background(), 0, 100)
	if err != nil {
		t.Fatalf("SnapshotDevices: %v", err)
	}
	if page.Entity != EntityDevice {
		t.Fatalf("entity = %q, want %q", page.Entity, EntityDevice)
	}
	if !page.SnapshotAt.Equal(now.UTC()) || page.SnapshotAt.Location() != time.UTC {
		t.Fatalf("snapshot_at = %v, want UTC %v", page.SnapshotAt, now.UTC())
	}
	if page.Total != 2 || len(page.Items) != 2 || page.NextCursor != "" {
		t.Fatalf("page = total %d items %d next %q", page.Total, len(page.Items), page.NextCursor)
	}

	live := page.Items[0]
	sum := sha256.Sum256([]byte("device:fp-live"))
	if want := hex.EncodeToString(sum[:]); live.SourceID != want {
		t.Fatalf("live source_id = %q, want %q", live.SourceID, want)
	}
	if live.Deleted || live.DeletedAt != nil {
		t.Fatalf("live tombstone marker = %v %v", live.Deleted, live.DeletedAt)
	}
	if live.Revision != updated.Format(time.RFC3339Nano) {
		t.Fatalf("live revision = %q, want %q", live.Revision, updated.Format(time.RFC3339Nano))
	}
	if !live.ObservedAt.Equal(updated) || live.ObservedAt.Location() != time.UTC {
		t.Fatalf("live observed_at = %v", live.ObservedAt)
	}
	wantLive := map[string]any{
		"name":             "host-7",
		"description":      "primary",
		"hostname":         "host-7.local",
		"os":               "linux",
		"os_version":       "22.04",
		"arch":             "amd64",
		"kernel_version":   "6.8.0",
		"ip_address":       "10.0.0.7",
		"cpu_count":        16,
		"mem_total_bytes":  uint64(64 << 30),
		"disk_total_bytes": uint64(2 << 40),
		"roles":            []string{"server", "storage"},
	}
	if !reflect.DeepEqual(live.Values, wantLive) {
		t.Fatalf("live values = %#v, want %#v", live.Values, wantLive)
	}
	for _, forbidden := range []string{"online", "last_seen_at", "cpu_usage_pct", "mem_usage_pct", "disk_usage_pct", "fingerprint", "environment"} {
		if _, ok := live.Values[forbidden]; ok {
			t.Fatalf("live values must not contain %q", forbidden)
		}
	}

	deleted := page.Items[1]
	sum = sha256.Sum256([]byte("device:fp-deleted"))
	if deleted.SourceID != hex.EncodeToString(sum[:]) {
		t.Fatalf("deleted source_id = %q", deleted.SourceID)
	}
	if !deleted.Deleted || deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(deletedAt) || deleted.DeletedAt.Location() != time.UTC {
		t.Fatalf("deleted marker = %v %v", deleted.Deleted, deleted.DeletedAt)
	}
	if deleted.Revision != deletedAt.Format(time.RFC3339Nano) {
		t.Fatalf("deleted revision = %q, want deleted_at %q", deleted.Revision, deletedAt.Format(time.RFC3339Nano))
	}
	if !deleted.ObservedAt.Equal(deletedAt) {
		t.Fatalf("deleted observed_at = %v, want %v", deleted.ObservedAt, deletedAt)
	}
	if deleted.Values["environment"] != "prod" {
		t.Fatalf("environment = %#v", deleted.Values["environment"])
	}
	if !reflect.DeepEqual(deleted.Values["roles"], []string{"gpu"}) {
		t.Fatalf("roles = %#v", deleted.Values["roles"])
	}
}

func TestSnapshotDevicesDeletedWithoutDeletedAtUsesUpdatedAt(t *testing.T) {
	updated := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	repo := &fakeRepo{devices: []DeviceRecord{{ID: 1, Fingerprint: "fp", UpdatedAt: updated, Deleted: true}}}
	page, err := testUsecase(t, repo, updated).SnapshotDevices(context.Background(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	item := page.Items[0]
	if item.Revision != updated.Format(time.RFC3339Nano) || !item.ObservedAt.Equal(updated) || item.DeletedAt != nil {
		t.Fatalf("item = %+v", item)
	}
}

func TestSnapshotPaginationAndLimitClamp(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		devices: []DeviceRecord{
			{ID: 1, Fingerprint: "a", UpdatedAt: now},
			{ID: 2, Fingerprint: "b", UpdatedAt: now},
			{ID: 3, Fingerprint: "c", UpdatedAt: now},
		},
		totals: map[string]int64{"devices": 10},
	}
	uc := testUsecase(t, repo, now)
	page, err := uc.SnapshotDevices(context.Background(), 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if repo.gotAfter != 0 || repo.gotLimit != 3 {
		t.Fatalf("repo request after=%d limit=%d, want after=0 limit=3 (limit+1)", repo.gotAfter, repo.gotLimit)
	}
	if len(page.Items) != 2 || page.NextCursor != "2" || page.Total != 10 {
		t.Fatalf("page = items %d next %q total %d", len(page.Items), page.NextCursor, page.Total)
	}

	page, err = uc.SnapshotDevices(context.Background(), 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if repo.gotAfter != 2 || len(page.Items) != 1 || page.NextCursor != "" || page.Total != 10 {
		t.Fatalf("second page = items %d next %q total %d (after %d)", len(page.Items), page.NextCursor, page.Total, repo.gotAfter)
	}

	for _, tc := range []struct {
		limit int
		want  int
	}{
		{0, DefaultSnapshotLimit + 1},
		{-5, DefaultSnapshotLimit + 1},
		{501, MaxSnapshotLimit + 1},
		{500, MaxSnapshotLimit + 1},
		{7, 8},
	} {
		if _, err := uc.SnapshotDevices(context.Background(), 0, tc.limit); err != nil {
			t.Fatal(err)
		}
		if repo.gotLimit != tc.want {
			t.Fatalf("limit %d -> repo limit %d, want %d", tc.limit, repo.gotLimit, tc.want)
		}
	}
}

func TestSnapshotEmptyPageStillReturnsTotal(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	repo := &fakeRepo{totals: map[string]int64{"devices": 4}}
	page, err := testUsecase(t, repo, now).SnapshotDevices(context.Background(), 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.Total != 4 || page.NextCursor != "" {
		t.Fatalf("empty page = %+v", page)
	}
}

func TestSnapshotK8sClustersAndNodesMapIdentityAndValues(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	updated := now.Add(-time.Hour)
	deletedAt := now.Add(-time.Minute)
	repo := &fakeRepo{
		clusters: []K8sClusterRecord{
			{ID: 3, UID: "cluster-uid", Name: "prod", Version: "v1.32", Mode: "full-node", UpdatedAt: updated},
			{ID: 5, UID: "cluster-old", Name: "old", UpdatedAt: updated, Deleted: true, DeletedAt: &deletedAt},
		},
		nodes: []K8sNodeRecord{
			{
				ID:              8,
				ClusterUID:      "cluster-uid",
				NodeUID:         "node-uid",
				NodeName:        "node-1",
				ProviderID:      "aws:///i-1",
				KubeletVersion:  "v1.32.1",
				CapacityJSON:    `{"cpu":"8"}`,
				AllocatableJSON: `{"cpu":"7800m"}`,
				UpdatedAt:       updated,
			},
		},
	}
	uc := testUsecase(t, repo, now)

	clusters, err := uc.SnapshotK8sClusters(context.Background(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if clusters.Entity != EntityK8sCluster || len(clusters.Items) != 2 {
		t.Fatalf("clusters page = %+v", clusters)
	}
	live := clusters.Items[0]
	if live.SourceID != "cluster-uid" || live.Deleted || live.DeletedAt != nil {
		t.Fatalf("live cluster = %+v", live)
	}
	wantClusterValues := map[string]any{
		"cluster_uid": "cluster-uid",
		"name":        "prod",
		"version":     "v1.32",
		"mode":        "full-node",
	}
	if !reflect.DeepEqual(live.Values, wantClusterValues) {
		t.Fatalf("cluster values = %#v", live.Values)
	}
	tombstone := clusters.Items[1]
	if tombstone.SourceID != "cluster-old" || !tombstone.Deleted || tombstone.DeletedAt == nil || !tombstone.DeletedAt.Equal(deletedAt) {
		t.Fatalf("tombstone = %+v", tombstone)
	}
	if tombstone.Revision != deletedAt.Format(time.RFC3339Nano) || !tombstone.ObservedAt.Equal(deletedAt) {
		t.Fatalf("tombstone timestamps = %q %v", tombstone.Revision, tombstone.ObservedAt)
	}

	nodes, err := uc.SnapshotK8sNodes(context.Background(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if nodes.Entity != EntityK8sNode || len(nodes.Items) != 1 || nodes.Total != 1 {
		t.Fatalf("nodes page = %+v", nodes)
	}
	node := nodes.Items[0]
	if node.SourceID != "cluster-uid/node-uid" || node.Deleted || node.DeletedAt != nil {
		t.Fatalf("node = %+v", node)
	}
	wantNodeValues := map[string]any{
		"cluster_uid":      "cluster-uid",
		"node_uid":         "node-uid",
		"node_name":        "node-1",
		"provider_id":      "aws:///i-1",
		"kubelet_version":  "v1.32.1",
		"capacity_json":    `{"cpu":"8"}`,
		"allocatable_json": `{"cpu":"7800m"}`,
	}
	if !reflect.DeepEqual(node.Values, wantNodeValues) {
		t.Fatalf("node values = %#v", node.Values)
	}
	if node.Revision != updated.Format(time.RFC3339Nano) || !node.ObservedAt.Equal(updated) {
		t.Fatalf("node timestamps = %q %v", node.Revision, node.ObservedAt)
	}
}

func TestSnapshotPaginationWorksForClustersAndNodes(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		clusters: []K8sClusterRecord{{ID: 4, UID: "a", UpdatedAt: now}, {ID: 6, UID: "b", UpdatedAt: now}},
		nodes: []K8sNodeRecord{
			{ID: 2, ClusterUID: "a", NodeUID: "n1", UpdatedAt: now},
			{ID: 3, ClusterUID: "a", NodeUID: "n2", UpdatedAt: now},
		},
	}
	uc := testUsecase(t, repo, now)
	clusters, err := uc.SnapshotK8sClusters(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if clusters.NextCursor != "4" || len(clusters.Items) != 1 {
		t.Fatalf("cluster page = %+v", clusters)
	}
	nodes, err := uc.SnapshotK8sNodes(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if nodes.NextCursor != "2" || len(nodes.Items) != 1 {
		t.Fatalf("node page = %+v", nodes)
	}
}

func TestSnapshotPropagatesRepoErrors(t *testing.T) {
	boom := errors.New("boom")
	repo := &fakeRepo{err: boom}
	uc := NewUsecase(repo)
	if _, err := uc.SnapshotDevices(context.Background(), 0, 10); !errors.Is(err, boom) {
		t.Fatalf("devices err = %v", err)
	}
	if _, err := uc.SnapshotK8sClusters(context.Background(), 0, 10); !errors.Is(err, boom) {
		t.Fatalf("clusters err = %v", err)
	}
	if _, err := uc.SnapshotK8sNodes(context.Background(), 0, 10); !errors.Is(err, boom) {
		t.Fatalf("nodes err = %v", err)
	}
}

func TestSnapshotDevicesCarriesHostKindEvidence(t *testing.T) {
	observed := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 12, 27, 8, 1, 0, 0, time.UTC)
	confidence := 0.9
	repo := &fakeRepo{devices: []DeviceRecord{{
		ID:                 11,
		Fingerprint:        "fp-kind",
		Name:               "node-1",
		Hostname:           "node-1",
		HostKind:           "virtual_machine",
		KindEvidenceSource: "edge:dmi",
		KindObservedAt:     &observed,
		KindConfidence:     &confidence,
		UpdatedAt:          updated,
	}}}
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	page, err := testUsecase(t, repo, now).SnapshotDevices(context.Background(), 0, 100)
	if err != nil {
		t.Fatalf("SnapshotDevices: %v", err)
	}
	values := page.Items[0].Values
	if values["host_kind"] != "virtual_machine" || values["kind_evidence_source"] != "edge:dmi" {
		t.Fatalf("host classification = %#v", values)
	}
	if got, ok := values["kind_observed_at"].(time.Time); !ok || !got.Equal(observed) {
		t.Fatalf("kind_observed_at = %#v", values["kind_observed_at"])
	}
	if got, ok := values["kind_confidence"].(float64); !ok || got != confidence {
		t.Fatalf("kind_confidence = %#v", values["kind_confidence"])
	}
}

func TestSnapshotK8sNodesReferencesLinkedHostDevice(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	repo := &fakeRepo{nodes: []K8sNodeRecord{{
		ID:              1,
		ClusterUID:      "cluster-uid",
		NodeUID:         "node-uid",
		NodeName:        "node-1",
		HostFingerprint: "k8s-node:4:node-uid",
		UpdatedAt:       now,
	}}}
	page, err := testUsecase(t, repo, now).SnapshotK8sNodes(context.Background(), 0, 10)
	if err != nil {
		t.Fatalf("SnapshotK8sNodes: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d", len(page.Items))
	}
	want := DeviceSourceID("k8s-node:4:node-uid")
	if got := page.Items[0].References["host"]; got != want {
		t.Fatalf("host reference = %q, want %q", got, want)
	}
	if _, leaked := page.Items[0].Values["host_source_id"]; leaked {
		t.Fatalf("host reference leaked into CI values: %#v", page.Items[0].Values)
	}
}
