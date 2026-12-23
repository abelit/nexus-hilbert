package store

import (
	"context"
	"errors"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	k8smodel "github.com/abelit/nexus-hilbert/internal/manager/model/k8s"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestRequestRepoLifecycleAndTargetResolver(t *testing.T) {
	db := newStoreTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	device := sampleDevice("fp-device")
	if err := db.Create(device).Error; err != nil {
		t.Fatalf("create device: %v", err)
	}
	uid := "cluster-uid-1"
	cluster := &k8smodel.Cluster{Name: "cluster-1", UID: &uid, Mode: "managed"}
	if err := db.Create(cluster).Error; err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	node := &k8smodel.Node{ClusterID: cluster.ID, NodeName: "node-1", NodeUID: "node-uid-1"}
	if err := db.Create(node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}

	resolver := NewTargetResolver(db)
	sourceID, name, err := resolver.Resolve(ctx, infrasyncmodel.TargetDevice, device.ID)
	if err != nil || sourceID != biz.DeviceSourceID("fp-device") || name != "fp-device" {
		t.Fatalf("resolve device = %q %q %v", sourceID, name, err)
	}
	sourceID, name, err = resolver.Resolve(ctx, infrasyncmodel.TargetK8sCluster, cluster.ID)
	if err != nil || sourceID != "cluster-uid-1" || name != "cluster-1" {
		t.Fatalf("resolve cluster = %q %q %v", sourceID, name, err)
	}
	sourceID, name, err = resolver.Resolve(ctx, infrasyncmodel.TargetK8sNode, node.ID)
	if err != nil || sourceID != "cluster-uid-1/node-uid-1" || name != "node-1" {
		t.Fatalf("resolve node = %q %q %v", sourceID, name, err)
	}
	if _, _, err := resolver.Resolve(ctx, infrasyncmodel.TargetDevice, 9999); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("missing device error = %v", err)
	}

	repo := NewRequestRepo(db)
	req := &infrasyncmodel.SyncRequest{
		TargetType: infrasyncmodel.TargetDevice, TargetID: device.ID, SourceID: sourceID,
		TargetName: name, Status: infrasyncmodel.RequestStatusPending, RequestedAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Create(ctx, req); err != nil {
		t.Fatalf("Create request: %v", err)
	}
	active, err := repo.FindActive(ctx, infrasyncmodel.TargetDevice, device.ID)
	if err != nil || active == nil || active.ID != req.ID {
		t.Fatalf("FindActive = %+v, %v", active, err)
	}
	latest, err := repo.LatestByTargets(ctx, infrasyncmodel.TargetDevice, []uint64{device.ID, 999})
	if err != nil || latest[device.ID] == nil || latest[device.ID].ID != req.ID {
		t.Fatalf("LatestByTargets = %+v, %v", latest, err)
	}

	claimed, err := repo.Claim(ctx, "conn-1", now)
	if err != nil || claimed == nil || claimed.ID != req.ID || claimed.Status != infrasyncmodel.RequestStatusRunning {
		t.Fatalf("Claim = %+v, %v", claimed, err)
	}
	if next, err := repo.Claim(ctx, "conn-1", now); err != nil || next != nil {
		t.Fatalf("second Claim = %+v, %v", next, err)
	}
	if _, err := repo.Complete(ctx, req.ID, "other-conn", infrasyncmodel.RequestStatusSucceeded, "ok", "b", nil, now); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("wrong connector Complete error = %v", err)
	}
	ciID := uint64(42)
	done, err := repo.Complete(ctx, req.ID, "conn-1", infrasyncmodel.RequestStatusSucceeded, "ok", "batch-1", &ciID, now.Add(time.Second))
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if done.Status != infrasyncmodel.RequestStatusSucceeded || done.CIID == nil || *done.CIID != 42 || done.FinishedAt == nil {
		t.Fatalf("completed = %+v", done)
	}
	if active, _ := repo.FindActive(ctx, infrasyncmodel.TargetDevice, device.ID); active != nil {
		t.Fatalf("completed request still active: %+v", active)
	}
}

func TestStaleRunningRequestIsRequeuedOnClaim(t *testing.T) {
	db := newStoreTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := NewRequestRepo(db)
	ctx := context.Background()
	old := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	req := &infrasyncmodel.SyncRequest{
		TargetType: infrasyncmodel.TargetDevice, TargetID: 1, SourceID: "s1",
		Status: infrasyncmodel.RequestStatusPending, RequestedAt: old, CreatedAt: old, UpdatedAt: old,
	}
	if err := repo.Create(ctx, req); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := repo.Claim(ctx, "conn-old", old); err != nil {
		t.Fatalf("first Claim: %v", err)
	}
	// A fresh claim before the lease expires finds nothing.
	if got, err := repo.Claim(ctx, "conn-new", old.Add(time.Minute)); err != nil || got != nil {
		t.Fatalf("early Claim = %+v, %v", got, err)
	}
	reclaimed, err := repo.Claim(ctx, "conn-new", old.Add(staleClaimAfter+time.Second))
	if err != nil || reclaimed == nil || reclaimed.ID != req.ID || reclaimed.ClaimedBy != "conn-new" {
		t.Fatalf("reclaimed = %+v, %v", reclaimed, err)
	}
}

func TestTargetResolverNetworkDeviceUsesStrongIdentity(t *testing.T) {
	db := newStoreTestDB(t)
	if err := db.AutoMigrate(&devicemodel.DeviceNetwork{}); err != nil {
		t.Fatalf("migrate device_network: %v", err)
	}
	strong := sampleDevice("network-identity:snmp:engine-9")
	strong.OS, strong.Arch, strong.Roles = "network", "network", devicemodel.RoleBitNetwork
	if err := db.Create(strong).Error; err != nil {
		t.Fatalf("create strong device: %v", err)
	}
	if err := db.Create(&devicemodel.DeviceNetwork{DeviceID: strong.ID, DeviceKind: "switch", SysName: "core-switch"}).Error; err != nil {
		t.Fatalf("create profile: %v", err)
	}
	weak := sampleDevice("network-candidate:3")
	weak.OS, weak.Arch, weak.Roles = "network", "network", devicemodel.RoleBitNetwork
	if err := db.Create(weak).Error; err != nil {
		t.Fatalf("create weak device: %v", err)
	}
	if err := db.Create(&devicemodel.DeviceNetwork{DeviceID: weak.ID, DeviceKind: "switch"}).Error; err != nil {
		t.Fatalf("create weak profile: %v", err)
	}

	resolver := NewTargetResolver(db)
	sourceID, name, err := resolver.Resolve(context.Background(), infrasyncmodel.TargetNetworkDevice, strong.ID)
	if err != nil {
		t.Fatalf("Resolve strong: %v", err)
	}
	want := biz.NetworkDeviceSourceID(strong.Fingerprint)
	if sourceID != want || sourceID == "" || name == "" {
		t.Fatalf("resolved = %q %q, want source %q", sourceID, name, want)
	}
	if _, _, err := resolver.Resolve(context.Background(), infrasyncmodel.TargetNetworkDevice, weak.ID); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("weak identity error = %v, want ErrInvalid", err)
	}
}
