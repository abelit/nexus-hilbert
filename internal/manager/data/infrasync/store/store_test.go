package store

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
	k8smodel "github.com/abelit/nexus-hilbert/internal/manager/model/k8s"
)

func newStoreTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&devicemodel.Device{}, &k8smodel.Cluster{}, &k8smodel.Node{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func sampleDevice(fingerprint string) *devicemodel.Device {
	return &devicemodel.Device{
		Fingerprint:   fingerprint,
		Name:          fingerprint,
		Hostname:      fingerprint + ".local",
		OS:            "linux",
		OSVersion:     "22.04",
		Arch:          "amd64",
		KernelVersion: "6.8.0",
		CPUCount:      8,
		MemTotalBytes: 16 << 30,
		Roles:         devicemodel.RoleBitServer,
		UpdatedAt:     time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}
}

func TestListDevicesIncludesTombstonesAndDropsShadowedDeletes(t *testing.T) {
	db := newStoreTestDB(t)
	live := sampleDevice("live")
	live.ID = 1
	live.Description = "existing"
	env := "prod"
	live.Environment = &env
	deleted := sampleDevice("deleted-only")
	deleted.ID = 2
	shadowDeleted := sampleDevice("shadow")
	shadowDeleted.ID = 3
	shadowLive := sampleDevice("shadow")
	shadowLive.ID = 4
	shadowLive.Name = "shadow-live"
	for _, d := range []*devicemodel.Device{live, deleted, shadowDeleted} {
		if err := db.Create(d).Error; err != nil {
			t.Fatalf("create device %d: %v", d.ID, err)
		}
	}
	if err := db.Delete(&devicemodel.Device{}, 2).Error; err != nil {
		t.Fatalf("delete device 2: %v", err)
	}
	if err := db.Delete(&devicemodel.Device{}, 3).Error; err != nil {
		t.Fatalf("delete device 3: %v", err)
	}
	if err := db.Create(shadowLive).Error; err != nil {
		t.Fatalf("create device 4: %v", err)
	}

	repo := NewRepo(db)
	ctx := context.Background()
	rows, total, err := repo.ListDevices(ctx, 0, 2)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(rows) != 2 || rows[0].ID != 1 || rows[1].ID != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Deleted || rows[0].DeletedAt != nil || rows[0].Name != "live" || rows[0].Description != "existing" {
		t.Fatalf("live row = %+v", rows[0])
	}
	if rows[0].Environment == nil || *rows[0].Environment != "prod" || rows[0].Roles != devicemodel.RoleBitServer {
		t.Fatalf("live row environment/roles = %+v", rows[0])
	}
	if !rows[1].Deleted || rows[1].DeletedAt == nil || rows[1].Fingerprint != "deleted-only" {
		t.Fatalf("tombstone row = %+v", rows[1])
	}

	rows, total, err = repo.ListDevices(ctx, 2, 10)
	if err != nil {
		t.Fatalf("ListDevices second page: %v", err)
	}
	if total != 3 || len(rows) != 1 || rows[0].ID != 4 || rows[0].Deleted || rows[0].Name != "shadow-live" {
		t.Fatalf("second page = total %d rows %+v", total, rows)
	}
}

func sampleCluster(id uint64, name string, uid *string) *k8smodel.Cluster {
	return &k8smodel.Cluster{
		ID:                 id,
		Name:               name,
		UID:                uid,
		Mode:               k8smodel.ModeFullNode,
		BootstrapTokenHash: "hash",
		Version:            "v1.32.0",
		UpdatedAt:          time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC),
	}
}

func strPtr(v string) *string { return &v }

func TestListK8sClustersFiltersUIDAndShadowedDeletes(t *testing.T) {
	db := newStoreTestDB(t)
	live := sampleCluster(1, "live", strPtr("uid-live"))
	deleted := sampleCluster(2, "deleted", strPtr("uid-deleted"))
	shadowDeleted := sampleCluster(3, "shadow-deleted", strPtr("uid-shadow"))
	shadowLive := sampleCluster(4, "shadow-live", strPtr("uid-shadow"))
	noUID := sampleCluster(5, "no-uid", nil)
	emptyUID := sampleCluster(6, "empty-uid", strPtr(""))
	for _, c := range []*k8smodel.Cluster{live, deleted, shadowDeleted, noUID, emptyUID} {
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create cluster %d: %v", c.ID, err)
		}
	}
	if err := db.Delete(&k8smodel.Cluster{}, 2).Error; err != nil {
		t.Fatalf("delete cluster 2: %v", err)
	}
	if err := db.Delete(&k8smodel.Cluster{}, 3).Error; err != nil {
		t.Fatalf("delete cluster 3: %v", err)
	}
	if err := db.Create(shadowLive).Error; err != nil {
		t.Fatalf("create cluster 4: %v", err)
	}

	repo := NewRepo(db)
	ctx := context.Background()
	rows, total, err := repo.ListK8sClusters(ctx, 0, 2)
	if err != nil {
		t.Fatalf("ListK8sClusters: %v", err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(rows) != 2 || rows[0].ID != 1 || rows[0].UID != "uid-live" || rows[0].Deleted {
		t.Fatalf("first page = %+v", rows)
	}
	if rows[1].ID != 2 || rows[1].UID != "uid-deleted" || !rows[1].Deleted || rows[1].DeletedAt == nil {
		t.Fatalf("tombstone = %+v", rows[1])
	}

	rows, total, err = repo.ListK8sClusters(ctx, 2, 10)
	if err != nil {
		t.Fatalf("ListK8sClusters second page: %v", err)
	}
	if total != 3 || len(rows) != 1 || rows[0].ID != 4 || rows[0].Deleted || rows[0].UID != "uid-shadow" {
		t.Fatalf("second page = total %d rows %+v", total, rows)
	}
}

func TestListK8sNodesOnlyLiveClustersWithBoundUID(t *testing.T) {
	db := newStoreTestDB(t)
	clusters := []*k8smodel.Cluster{
		sampleCluster(10, "bound", strPtr("c-uid")),
		sampleCluster(11, "unbound", nil),
		sampleCluster(12, "deleted", strPtr("c-deleted")),
	}
	for _, c := range clusters {
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create cluster %d: %v", c.ID, err)
		}
	}
	if err := db.Delete(&k8smodel.Cluster{}, 12).Error; err != nil {
		t.Fatalf("delete cluster 12: %v", err)
	}
	hostDev := sampleDevice("k8s-node:10:n-uid-1")
	hostDev.ID = 42
	if err := db.Create(hostDev).Error; err != nil {
		t.Fatalf("create host device: %v", err)
	}
	hostDevID := hostDev.ID
	nodes := []*k8smodel.Node{
		{ID: 20, ClusterID: 10, NodeUID: "n-uid-1", NodeName: "node-1", ProviderID: "aws:///i-1", KubeletVersion: "v1.32.1", CapacityJSON: `{"cpu":"8"}`, AllocatableJSON: `{"cpu":"7800m"}`, DeviceID: &hostDevID, UpdatedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)},
		{ID: 21, ClusterID: 10, NodeUID: "", NodeName: "empty-uid", UpdatedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)},
		{ID: 22, ClusterID: 11, NodeUID: "n-unbound", NodeName: "unbound", UpdatedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)},
		{ID: 23, ClusterID: 12, NodeUID: "n-deleted", NodeName: "deleted", UpdatedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)},
		{ID: 24, ClusterID: 10, NodeUID: "n-uid-2", NodeName: "node-2", UpdatedAt: time.Date(2026, 12, 20, 12, 30, 0, 0, time.UTC)},
	}
	for _, n := range nodes {
		if err := db.Create(n).Error; err != nil {
			t.Fatalf("create node %d: %v", n.ID, err)
		}
	}

	repo := NewRepo(db)
	ctx := context.Background()
	rows, total, err := repo.ListK8sNodes(ctx, 0, 1)
	if err != nil {
		t.Fatalf("ListK8sNodes: %v", err)
	}
	if total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}
	if len(rows) != 1 || rows[0].ID != 20 || rows[0].ClusterUID != "c-uid" || rows[0].NodeUID != "n-uid-1" {
		t.Fatalf("first node = %+v", rows)
	}
	want := rows[0]
	if want.NodeName != "node-1" || want.ProviderID != "aws:///i-1" || want.KubeletVersion != "v1.32.1" ||
		want.CapacityJSON != `{"cpu":"8"}` || want.AllocatableJSON != `{"cpu":"7800m"}` {
		t.Fatalf("node fields = %+v", want)
	}
	if want.HostFingerprint != "k8s-node:10:n-uid-1" {
		t.Fatalf("host fingerprint = %q", want.HostFingerprint)
	}

	rows, total, err = repo.ListK8sNodes(ctx, 20, 10)
	if err != nil {
		t.Fatalf("ListK8sNodes second page: %v", err)
	}
	if total != 2 || len(rows) != 1 || rows[0].ID != 24 || rows[0].NodeUID != "n-uid-2" {
		t.Fatalf("second page = total %d rows %+v", total, rows)
	}
}

func TestLookupK8sNodeSourcesByDevice(t *testing.T) {
	db := newStoreTestDB(t)
	live := sampleCluster(10, "live", strPtr("cluster-uid"))
	deleted := sampleCluster(11, "deleted", strPtr("deleted-uid"))
	for _, c := range []*k8smodel.Cluster{live, deleted} {
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create cluster: %v", err)
		}
	}
	if err := db.Delete(&k8smodel.Cluster{}, 11).Error; err != nil {
		t.Fatalf("delete cluster: %v", err)
	}
	deviceA, deviceB, deviceC, deviceD := uint64(42), uint64(43), uint64(44), uint64(45)
	nodes := []*k8smodel.Node{
		{ID: 9, ClusterID: 10, NodeUID: "node-uid", NodeName: "node-a", DeviceID: &deviceA},
		{ID: 10, ClusterID: 10, NodeUID: "", NodeName: "no-uid", DeviceID: &deviceB},
		{ID: 11, ClusterID: 11, NodeUID: "deleted-node", NodeName: "deleted", DeviceID: &deviceC},
		{ID: 12, ClusterID: 10, NodeUID: "node-d", NodeName: "node-d", DeviceID: &deviceD},
	}
	for _, n := range nodes {
		if err := db.Create(n).Error; err != nil {
			t.Fatalf("create node: %v", err)
		}
	}
	repo := NewRepo(db)
	got, err := repo.LookupK8sNodeSources(context.Background(), []uint64{42, 43, 44, 45, 99})
	if err != nil {
		t.Fatalf("LookupK8sNodeSources: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("bindings = %+v, want devices 42 and 45 only", got)
	}
	if got[42].NodeID != 9 || got[42].SourceID != "cluster-uid/node-uid" {
		t.Fatalf("device 42 binding = %+v", got[42])
	}
	if got[45].NodeID != 12 || got[45].SourceID != "cluster-uid/node-d" {
		t.Fatalf("device 45 binding = %+v", got[45])
	}
}
