package device

import (
	"context"
	"testing"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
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

type k8sBindingResolverStub struct {
	bindings map[uint64]infrasyncbiz.K8sNodeSource
}

func (r k8sBindingResolverStub) LookupK8sNodeSources(_ context.Context, ids []uint64) (map[uint64]infrasyncbiz.K8sNodeSource, error) {
	out := map[uint64]infrasyncbiz.K8sNodeSource{}
	for _, id := range ids {
		if binding, ok := r.bindings[id]; ok {
			out[id] = binding
		}
	}
	return out, nil
}

type statusProviderStub struct {
	queries []infrasyncbiz.ProjectionStatusQuery
}

func (p *statusProviderStub) QueryProjectionStatuses(_ context.Context, _ string, items []infrasyncbiz.ProjectionStatusQuery) ([]infrasyncbiz.ProjectionStatus, error) {
	p.queries = append(p.queries, items...)
	out := make([]infrasyncbiz.ProjectionStatus, 0, len(items))
	for _, item := range items {
		if item.EntityType == infrasyncbiz.EntityK8sNode && item.SourceID == "cluster-uid/node-uid" {
			out = append(out, infrasyncbiz.ProjectionStatus{
				EntityType: item.EntityType,
				SourceID:   item.SourceID,
				State:      "synced",
				CIID:       uint64Ptr(5760),
			})
		}
	}
	return out, nil
}

type requestStoreStub struct {
	calls map[string][]uint64
}

func (r *requestStoreStub) LatestByTargets(_ context.Context, targetType string, targetIDs []uint64) (map[uint64]*infrasyncmodel.SyncRequest, error) {
	if r.calls == nil {
		r.calls = map[string][]uint64{}
	}
	r.calls[targetType] = append([]uint64(nil), targetIDs...)
	return nil, nil
}

func uint64Ptr(v uint64) *uint64 { return &v }

func TestDeviceStatusUsesK8sNodeIdentityForKubernetesDevices(t *testing.T) {
	provider := &statusProviderStub{}
	requests := &requestStoreStub{}
	svc := infrasyncbiz.NewStatusService(provider, requests, "manager")
	h := &Handler{
		syncStatus: svc,
		k8sNodeSources: k8sBindingResolverStub{bindings: map[uint64]infrasyncbiz.K8sNodeSource{
			42: {NodeID: 9, SourceID: "cluster-uid/node-uid"},
		}},
	}
	rows := []*devicemodel.Device{
		{ID: 42, Fingerprint: "fp-node", OS: "linux"},
		{ID: 43, Fingerprint: "fp-host", OS: "linux"},
	}
	items := []deviceItem{{ID: 42}, {ID: 43}}
	h.attachSyncStatuses(context.Background(), rows, items)

	if items[0].CMDBStatus == nil || items[0].CMDBStatus.State != "synced" || items[0].CMDBStatus.CIID == nil || *items[0].CMDBStatus.CIID != 5760 {
		t.Fatalf("k8s device status = %+v", items[0].CMDBStatus)
	}
	if items[0].CMDBSyncTarget == nil || items[0].CMDBSyncTarget.TargetType != "k8s_node" || items[0].CMDBSyncTarget.TargetID != 9 {
		t.Fatalf("k8s device target = %+v", items[0].CMDBSyncTarget)
	}
	if items[1].CMDBSyncTarget == nil || items[1].CMDBSyncTarget.TargetType != "device" || items[1].CMDBSyncTarget.TargetID != 43 {
		t.Fatalf("host device target = %+v", items[1].CMDBSyncTarget)
	}
	if got := requests.calls["k8s_node"]; len(got) != 1 || got[0] != 9 {
		t.Fatalf("k8s_node request lookup = %v, want [9]", got)
	}
	if got := requests.calls["device"]; len(got) != 1 || got[0] != 43 {
		t.Fatalf("device request lookup = %v, want [43]", got)
	}
	foundNodeQuery := false
	for _, q := range provider.queries {
		if q.EntityType == infrasyncbiz.EntityK8sNode && q.SourceID == "cluster-uid/node-uid" {
			foundNodeQuery = true
		}
	}
	if !foundNodeQuery {
		t.Fatalf("provider queries = %+v, want k8s_node identity", provider.queries)
	}
}
