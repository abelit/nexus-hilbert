package device

import (
	"testing"

	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
)

func TestDeviceSyncEntitySplitsNetworkDevices(t *testing.T) {
	host := &devicemodel.Device{Fingerprint: "fp-host", OS: "linux"}
	entity, sourceID := deviceSyncEntity(host)
	if entity != "device" || sourceID == "" {
		t.Fatalf("host target = %q %q", entity, sourceID)
	}
	network := &devicemodel.Device{Fingerprint: "network-identity:snmp:engine-1", OS: "network"}
	entity, sourceID = deviceSyncEntity(network)
	if entity != "network_device" || sourceID == "" {
		t.Fatalf("network target = %q %q", entity, sourceID)
	}
	weak := &devicemodel.Device{Fingerprint: "network-candidate:1", OS: "network"}
	entity, sourceID = deviceSyncEntity(weak)
	if entity != "network_device" || sourceID != "" {
		t.Fatalf("weak network target = %q %q, want empty source id", entity, sourceID)
	}
}
