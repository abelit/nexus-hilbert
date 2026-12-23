package store

import (
	"context"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
)

func TestNetworkDeviceSnapshotAndSourceIdentity(t *testing.T) {
	db := newStoreTestDB(t)
	if err := db.AutoMigrate(&devicemodel.DeviceNetwork{}); err != nil {
		t.Fatalf("migrate device_network: %v", err)
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	strong := &devicemodel.Device{
		Fingerprint: "network-identity:snmp:engine-1", Name: "core-switch", Hostname: "core-switch",
		OS: "network", Arch: "network", IPAddress: "10.0.0.2", Roles: devicemodel.RoleBitNetwork, UpdatedAt: now,
	}
	weak := &devicemodel.Device{
		Fingerprint: "network-candidate:7", Name: "weak-switch", Hostname: "weak-switch",
		OS: "network", Arch: "network", IPAddress: "10.0.0.3", Roles: devicemodel.RoleBitNetwork, UpdatedAt: now,
	}
	for _, d := range []*devicemodel.Device{strong, weak} {
		if err := db.Create(d).Error; err != nil {
			t.Fatalf("create device %s: %v", d.Name, err)
		}
	}
	profiles := []*devicemodel.DeviceNetwork{
		{DeviceID: strong.ID, DeviceKind: "switch", Vendor: "Cisco", Model: "C9300", SerialNumber: "SN-1", ManagementAddress: "10.0.0.2", SysName: "core-switch", SysDescription: "Cisco IOS", SnmpEngineID: "engine-1", LldpChassisID: "lldp-1", LldpChassisSubtype: "local", BridgeBaseMAC: "aa:bb:cc:dd:ee:ff", UpdatedAt: now.Add(time.Minute)},
		{DeviceID: weak.ID, DeviceKind: "switch", Vendor: "Huawei", Model: "S5735", ManagementAddress: "10.0.0.3", SysName: "weak-switch", UpdatedAt: now},
	}
	for _, p := range profiles {
		if err := db.Create(p).Error; err != nil {
			t.Fatalf("create profile %d: %v", p.DeviceID, err)
		}
	}

	repo := NewRepo(db)
	rows, total, err := repo.ListNetworkDevices(context.Background(), 0, 10)
	if err != nil {
		t.Fatalf("ListNetworkDevices: %v", err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("rows=%d total=%d", len(rows), total)
	}
	if rows[0].Vendor != "Cisco" || rows[0].SerialNumber != "SN-1" || rows[0].SysName != "core-switch" || rows[0].BridgeBaseMAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("profile row = %+v", rows[0])
	}

	uc := biz.NewUsecase(repo)
	page, err := uc.SnapshotNetworkDevices(context.Background(), 0, 10)
	if err != nil {
		t.Fatalf("SnapshotNetworkDevices: %v", err)
	}
	if page.Entity != biz.EntityNetworkDevice || len(page.Items) != 2 {
		t.Fatalf("page = %+v", page)
	}
	if page.Items[0].SourceID != biz.NetworkDeviceSourceID(strong.Fingerprint) || page.Items[0].SourceID == "" {
		t.Fatalf("strong source_id = %q", page.Items[0].SourceID)
	}
	if page.Items[1].SourceID != "" {
		t.Fatalf("weak source_id = %q, want empty", page.Items[1].SourceID)
	}
	if page.Items[0].Values["vendor"] != "Cisco" || page.Items[0].Values["snmp_engine_id"] != "engine-1" {
		t.Fatalf("values = %+v", page.Items[0].Values)
	}
	if page.Items[0].ObservedAt.Before(now.Add(time.Minute)) {
		t.Fatalf("observed_at = %v, want profile update time", page.Items[0].ObservedAt)
	}
}
