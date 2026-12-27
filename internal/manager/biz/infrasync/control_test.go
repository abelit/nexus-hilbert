package infrasync

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"testing"
	"time"

	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	settingmodel "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

type memConfigStore struct {
	values map[string]string
}

func (m *memConfigStore) Get(_ context.Context, category, key string) (string, bool, error) {
	v, ok := m.values[category+"|"+key]
	return v, ok, nil
}

func (m *memConfigStore) SetBatch(_ context.Context, settings []settingmodel.Setting) error {
	for _, s := range settings {
		if s.Category == "" || s.Key == "" {
			return errs.ErrInvalid
		}
		if m.values == nil {
			m.values = map[string]string{}
		}
		m.values[s.Category+"|"+s.Key] = s.Value
	}
	return nil
}

func TestConfigServiceDefaultsUpdateAndValidation(t *testing.T) {
	store := &memConfigStore{}
	svc := NewConfigService(store)
	ctx := context.Background()

	cfg, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("Get defaults: %v", err)
	}
	if !cfg.Enabled || cfg.IntervalSeconds != 300 || cfg.DryRun || cfg.DeviceModel != "host" {
		t.Fatalf("defaults = %+v", cfg)
	}
	if len(cfg.Sources) != 4 {
		t.Fatalf("default sources = %+v", cfg.Sources)
	}
	for _, wantSource := range []string{infrasyncspec.SourceDevice, infrasyncspec.SourceNetworkDevice, infrasyncspec.SourceK8sCluster, infrasyncspec.SourceK8sNode} {
		found := false
		for _, src := range cfg.Sources {
			if src.SourceType == wantSource && src.Enabled && len(src.Fields) > 0 {
				found = true
			}
		}
		if !found {
			t.Fatalf("default source %s missing or incomplete: %+v", wantSource, cfg.Sources)
		}
	}

	want := Config{Enabled: false, IntervalSeconds: 60, DryRun: true, DeviceModel: "host_v2", K8sClusterModel: "cluster_v2", K8sNodeModel: "node_v2"}
	got, err := svc.Update(ctx, want)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Enabled != want.Enabled || got.IntervalSeconds != want.IntervalSeconds || !got.DryRun || got.DeviceModel != "host_v2" || got.K8sClusterModel != "cluster_v2" || got.K8sNodeModel != "node_v2" {
		t.Fatalf("updated = %+v", got)
	}
	reloaded, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.DeviceModel != "host_v2" || reloaded.K8sClusterModel != "cluster_v2" || reloaded.K8sNodeModel != "node_v2" || !reflect.DeepEqual(reloaded.Sources, got.Sources) {
		t.Fatalf("reload = %+v, want sources %+v", reloaded, got.Sources)
	}

	if _, err := svc.Update(ctx, Config{Enabled: true, IntervalSeconds: 5, DeviceModel: "host", K8sClusterModel: "c", K8sNodeModel: "n"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("interval validation error = %v", err)
	}
	if _, err := svc.Update(ctx, Config{Enabled: true, IntervalSeconds: 60, DeviceModel: "bad model", K8sClusterModel: "c", K8sNodeModel: "n"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("model validation error = %v", err)
	}
}

func TestConfigServicePersistsSourcesAndFieldMappings(t *testing.T) {
	store := &memConfigStore{}
	svc := NewConfigService(store)
	ctx := context.Background()
	// Keep only device and network_device with custom mappings.
	deviceFields := []infrasyncspec.FieldMapping{{Source: "name", Target: "host_alias"}, {Source: "environment", Target: "device_environment"}}
	networkFields := []infrasyncspec.FieldMapping{{Source: "vendor", Target: "vendor"}, {Source: "serial_number", Target: "serial_number"}}
	sources := []infrasyncspec.SourceMapping{
		{SourceType: infrasyncspec.SourceDevice, Enabled: true, TargetModel: "custom_host", Fields: deviceFields},
		{SourceType: infrasyncspec.SourceNetworkDevice, Enabled: false, TargetModel: "custom_switch", Fields: networkFields},
	}
	got, err := svc.Update(ctx, Config{Enabled: true, IntervalSeconds: 300, Sources: sources})
	if err != nil {
		t.Fatalf("Update sources: %v", err)
	}
	if len(got.Sources) != 2 || !reflect.DeepEqual(got.Sources[0].Fields, deviceFields) || got.Sources[1].Enabled || got.Sources[1].TargetModel != "custom_switch" {
		t.Fatalf("sources = %+v", got.Sources)
	}
	reloaded, err := svc.Get(ctx)
	if err != nil || !reflect.DeepEqual(reloaded.Sources, got.Sources) {
		t.Fatalf("reloaded = %+v, %v", reloaded, err)
	}
	// Unknown source field and duplicate source models are rejected.
	if _, err := svc.Update(ctx, Config{Enabled: true, IntervalSeconds: 300, Sources: []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceDevice, Enabled: true, TargetModel: "host",
		Fields: []infrasyncspec.FieldMapping{{Source: "unknown", Target: "name"}},
	}}}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown field error = %v", err)
	}
	if _, err := svc.Update(ctx, Config{Enabled: true, IntervalSeconds: 300, Sources: []infrasyncspec.SourceMapping{
		{SourceType: infrasyncspec.SourceDevice, TargetModel: "host"},
		{SourceType: infrasyncspec.SourceDevice, TargetModel: "host2"},
	}}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("duplicate source error = %v", err)
	}
}

type fakeStatusProvider struct {
	callSource string
	callItems  []ProjectionStatusQuery
	statuses   []ProjectionStatus
	err        error
}

func (f *fakeStatusProvider) QueryProjectionStatuses(_ context.Context, source string, items []ProjectionStatusQuery) ([]ProjectionStatus, error) {
	f.callSource, f.callItems = source, items
	return f.statuses, f.err
}

type fakeRequestStatusStore struct {
	latest map[uint64]*infrasyncmodel.SyncRequest
}

func (f *fakeRequestStatusStore) LatestByTargets(_ context.Context, _ string, _ []uint64) (map[uint64]*infrasyncmodel.SyncRequest, error) {
	return f.latest, nil
}

func TestStatusServiceMergesCMDBAndManualRequestState(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	projected := now.Add(-time.Minute)
	finished := now
	ciID := uint64(9)
	provider := &fakeStatusProvider{statuses: []ProjectionStatus{
		{EntityType: "device", SourceID: "s1", State: "synced", CIID: &ciID, ProjectedAt: &projected},
		{EntityType: "device", SourceID: "s2", State: "conflict", Reason: "canonical_key_exists"},
	}}
	requests := &fakeRequestStatusStore{latest: map[uint64]*infrasyncmodel.SyncRequest{
		1: {ID: 11, TargetID: 1, Status: infrasyncmodel.RequestStatusPending, RequestedAt: now},
		2: {ID: 12, TargetID: 2, Status: infrasyncmodel.RequestStatusSucceeded, FinishedAt: &finished, CIID: &ciID},
	}}
	svc := NewStatusService(provider, requests, "manager")

	got := svc.ForTargets(context.Background(), "device", []Target{
		{ID: 1, SourceID: "s1"}, {ID: 2, SourceID: "s2"}, {ID: 3, SourceID: "s3"}, {ID: 4, SourceID: ""},
	})
	if provider.callSource != "manager" || len(provider.callItems) != 3 {
		t.Fatalf("provider query = %q %+v", provider.callSource, provider.callItems)
	}
	if got[1].State != "pending" || got[1].RequestID == nil || *got[1].RequestID != 11 {
		t.Fatalf("target 1 = %+v", got[1])
	}
	if got[2].State != "synced" || got[2].CIID == nil || *got[2].CIID != 9 {
		t.Fatalf("target 2 = %+v", got[2])
	}
	if got[3].State != "never" {
		t.Fatalf("target 3 = %+v", got[3])
	}
	if got[4].State != "never" {
		t.Fatalf("target 4 = %+v", got[4])
	}
}

func TestStatusServiceReportsCMDBUnavailableExplicitly(t *testing.T) {
	svc := NewStatusService(&fakeStatusProvider{err: errors.New("down")}, nil, "")
	got := svc.ForTargets(context.Background(), "device", []Target{{ID: 1, SourceID: "s1"}})
	if got[1].State != "unavailable" || got[1].Reason != "cmdb_unavailable" {
		t.Fatalf("status = %+v", got[1])
	}
	svc = NewStatusService(nil, nil, "")
	got = svc.ForTargets(context.Background(), "device", []Target{{ID: 1, SourceID: "s1"}})
	if got[1].State != "unavailable" || got[1].Reason != "cmdb_not_configured" {
		t.Fatalf("nil provider status = %+v", got[1])
	}
}

type fakePoster struct {
	path string
	body any
	resp string
	err  error
}

func (f *fakePoster) Post(_ context.Context, path string, body any) (json.RawMessage, error) {
	f.path, f.body = path, body
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(f.resp), nil
}

func TestCMDBStatusClientParsesWireResponse(t *testing.T) {
	poster := &fakePoster{resp: `{"items":[{"entity_type":"device","source_id":"s1","state":"synced","ci_id":7,"reason":"","batch_id":"b1","identity_state":"active","observed_at":"2026-12-20T10:00:00Z","projected_at":"2026-12-20T10:01:00Z"}]}`}
	client := NewCMDBStatusClient(poster)
	statuses, err := client.QueryProjectionStatuses(context.Background(), "manager", []ProjectionStatusQuery{{EntityType: "device", SourceID: "s1"}})
	if err != nil {
		t.Fatalf("QueryProjectionStatuses: %v", err)
	}
	if poster.path != "/projection/v1/statuses" {
		t.Fatalf("path = %q", poster.path)
	}
	if len(statuses) != 1 || statuses[0].State != "synced" || statuses[0].CIID == nil || *statuses[0].CIID != 7 || statuses[0].ProjectedAt == nil {
		t.Fatalf("statuses = %+v", statuses)
	}

	bad := NewCMDBStatusClient(&fakePoster{resp: `{"items":[{"observed_at":"not-a-time"}]}`})
	if _, err := bad.QueryProjectionStatuses(context.Background(), "manager", []ProjectionStatusQuery{{EntityType: "device", SourceID: "s1"}}); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
}

type fakeRequestStore struct {
	active    *infrasyncmodel.SyncRequest
	created   []*infrasyncmodel.SyncRequest
	claimed   *infrasyncmodel.SyncRequest
	completed map[string]any
}

func (f *fakeRequestStore) Create(_ context.Context, req *infrasyncmodel.SyncRequest) error {
	f.created = append(f.created, req)
	return nil
}
func (f *fakeRequestStore) FindActive(context.Context, string, uint64) (*infrasyncmodel.SyncRequest, error) {
	return f.active, nil
}
func (f *fakeRequestStore) Claim(_ context.Context, connectorID string, _ time.Time) (*infrasyncmodel.SyncRequest, error) {
	if f.claimed == nil {
		return nil, nil
	}
	out := *f.claimed
	out.Status, out.ClaimedBy = infrasyncmodel.RequestStatusRunning, connectorID
	return &out, nil
}
func (f *fakeRequestStore) Complete(_ context.Context, _ uint64, connectorID, status, message, batchID string, ciID *uint64, _ time.Time) (*infrasyncmodel.SyncRequest, error) {
	f.completed = map[string]any{"connector": connectorID, "status": status, "message": message, "batch": batchID, "ci_id": ciID}
	return &infrasyncmodel.SyncRequest{Status: status, Message: message, BatchID: batchID, CIID: ciID}, nil
}

type fakeTargets struct {
	sourceID string
	name     string
	err      error
}

func (f fakeTargets) Resolve(context.Context, string, uint64) (string, string, error) {
	return f.sourceID, f.name, f.err
}

func TestRequestServiceCreateDedupeAndValidation(t *testing.T) {
	store := &fakeRequestStore{}
	svc := NewRequestService(store, fakeTargets{sourceID: "abc", name: "host-1"})
	ctx := context.Background()
	actor := RequestActor{UserID: 7, Email: "admin@example.com"}

	req, err := svc.Create(ctx, actor, infrasyncmodel.TargetDevice, 3)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if req.Status != infrasyncmodel.RequestStatusPending || req.SourceID != "abc" || req.TargetName != "host-1" || req.RequestedBy != 7 {
		t.Fatalf("request = %+v", req)
	}
	if len(store.created) != 1 {
		t.Fatalf("created = %d", len(store.created))
	}
	// Active request is reused instead of duplicating.
	store.active = &infrasyncmodel.SyncRequest{ID: 99, Status: infrasyncmodel.RequestStatusPending}
	req, err = svc.Create(ctx, actor, infrasyncmodel.TargetDevice, 3)
	if err != nil || req.ID != 99 || len(store.created) != 1 {
		t.Fatalf("dedupe = %+v, created=%d, err=%v", req, len(store.created), err)
	}
	if _, err := svc.Create(ctx, actor, "bad", 3); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bad target error = %v", err)
	}
	if _, err := NewRequestService(store, fakeTargets{err: errs.ErrNotFound}).Create(ctx, actor, infrasyncmodel.TargetDevice, 3); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("resolve error = %v", err)
	}
	if _, err := NewRequestService(store, fakeTargets{sourceID: " "}).Create(ctx, actor, infrasyncmodel.TargetDevice, 3); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty source ID error = %v", err)
	}
}

func TestRequestServiceClaimAndCompleteValidation(t *testing.T) {
	store := &fakeRequestStore{claimed: &infrasyncmodel.SyncRequest{ID: 5}}
	svc := NewRequestService(store, fakeTargets{})
	ctx := context.Background()
	if _, err := svc.Claim(ctx, " "); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("blank claim error = %v", err)
	}
	req, err := svc.Claim(ctx, "conn-1")
	if err != nil || req.ID != 5 || req.ClaimedBy != "conn-1" {
		t.Fatalf("claim = %+v, %v", req, err)
	}
	if _, err := svc.Complete(ctx, 5, "conn-1", "bogus", "", "", nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("bogus status error = %v", err)
	}
	ciID := uint64(12)
	if _, err := svc.Complete(ctx, 5, "conn-1", infrasyncmodel.RequestStatusSucceeded, "ok", "batch-1", &ciID); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if store.completed["status"] != "succeeded" || store.completed["batch"] != "batch-1" {
		t.Fatalf("completed = %+v", store.completed)
	}
}

func TestCMDBModelChecker(t *testing.T) {
	checker := NewCMDBModelChecker(fakeGetter{raw: `{"items":[{"name":"host"},{"name":"k8s_node"}]}`})
	ready, err := checker.ModelsReady(context.Background(), []string{"host", "k8s_cluster"})
	if err != nil {
		t.Fatalf("ModelsReady: %v", err)
	}
	if !ready["host"] || ready["k8s_cluster"] {
		t.Fatalf("ready = %+v", ready)
	}
}

type fakeGetter struct {
	raw string
	err error
}

func (f fakeGetter) Get(context.Context, string, url.Values) (json.RawMessage, error) {
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(f.raw), nil
}

func TestStatusServiceKeepsSuppressedStateOnRejectedRequest(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	provider := &fakeStatusProvider{statuses: []ProjectionStatus{
		{EntityType: "device", SourceID: "s1", State: "suppressed", Reason: "identity_suppressed"},
	}}
	requests := &fakeRequestStatusStore{latest: map[uint64]*infrasyncmodel.SyncRequest{
		1: {ID: 21, TargetID: 1, Status: infrasyncmodel.RequestStatusRejected, Message: "identity_suppressed", FinishedAt: &now},
	}}
	got := NewStatusService(provider, requests, "manager").ForTargets(context.Background(), "device", []Target{{ID: 1, SourceID: "s1"}})
	if got[1].State != "suppressed" || got[1].Reason != "identity_suppressed" || got[1].RequestID == nil {
		t.Fatalf("status = %+v", got[1])
	}
}

func TestConfigServiceUpgradesPersistedHostEvidenceMappings(t *testing.T) {
	store := &memConfigStore{}
	svc := NewConfigService(store)
	ctx := context.Background()
	legacy := []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceDevice, Enabled: true, TargetModel: "host",
		Fields: []infrasyncspec.FieldMapping{{Source: "name", Target: "name"}, {Source: "os", Target: "os"}},
	}}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	store.values = map[string]string{
		settingmodel.CategoryInfraSync + "|" + settingmodel.KeyInfraSyncSources: string(raw),
	}
	cfg, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(cfg.Sources) != 1 {
		t.Fatalf("sources = %+v", cfg.Sources)
	}
	got := map[string]string{}
	for _, f := range cfg.Sources[0].Fields {
		got[f.Source] = f.Target
	}
	for _, field := range []string{"host_kind", "kind_evidence_source", "kind_observed_at", "kind_confidence"} {
		if got[field] != field {
			t.Fatalf("missing upgraded mapping %q: %#v", field, got)
		}
	}
	if got["name"] != "name" || got["os"] != "os" {
		t.Fatalf("existing mappings changed: %#v", got)
	}
}
