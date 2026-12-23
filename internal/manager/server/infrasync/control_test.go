package infrasync

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeConfigService struct {
	cfg     infrasyncbiz.Config
	updated *infrasyncbiz.Config
	err     error
}

func (f *fakeConfigService) Get(context.Context) (infrasyncbiz.Config, error) {
	return f.cfg, f.err
}

func (f *fakeConfigService) Update(_ context.Context, cfg infrasyncbiz.Config) (infrasyncbiz.Config, error) {
	if f.err != nil {
		return infrasyncbiz.Config{}, f.err
	}
	f.updated = &cfg
	f.cfg = cfg
	return cfg, nil
}

type fakeRequestService struct {
	created  *infrasyncmodel.SyncRequest
	claimed  *infrasyncmodel.SyncRequest
	done     *infrasyncmodel.SyncRequest
	lastID   uint64
	lastStat string
	err      error
}

func (f *fakeRequestService) Create(_ context.Context, actor infrasyncbiz.RequestActor, targetType string, targetID uint64) (*infrasyncmodel.SyncRequest, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.created = &infrasyncmodel.SyncRequest{
		ID: 1, TargetType: targetType, TargetID: targetID, SourceID: "src-1", TargetName: "host-1",
		Status: infrasyncmodel.RequestStatusPending, RequestedBy: actor.UserID, RequestedByEmail: actor.Email,
		RequestedAt: time.Unix(1, 0).UTC(),
	}
	return f.created, nil
}

func (f *fakeRequestService) Claim(_ context.Context, connectorID string) (*infrasyncmodel.SyncRequest, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.claimed == nil {
		return nil, nil
	}
	out := *f.claimed
	out.ClaimedBy = connectorID
	return &out, nil
}

func (f *fakeRequestService) Complete(_ context.Context, id uint64, _, status, message, batchID string, ciID *uint64) (*infrasyncmodel.SyncRequest, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.lastID, f.lastStat = id, status
	f.done = &infrasyncmodel.SyncRequest{ID: id, Status: status, Message: message, BatchID: batchID, CIID: ciID}
	return f.done, nil
}

func newControlRouter(cfg ConfigService, req RequestService) chi.Router {
	r := chi.NewRouter()
	h := NewHandler(&fakeService{})
	h.SetControl(cfg, req)
	h.RegisterProtected(r)
	return r
}

func humanRequest(method, path, body string, admin bool) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	t := tenantctx.Tenant{UserID: 7, Email: "admin@example.com", Role: "user"}
	if admin {
		t.Role = "admin"
	}
	return req.WithContext(tenantctx.With(req.Context(), t))
}

func machineRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	return req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Kind: "api", TokenID: "tok_1"}))
}

func TestControlSettingsAndRequestAdminGates(t *testing.T) {
	cfg := &fakeConfigService{cfg: infrasyncbiz.DefaultConfig()}
	req := &fakeRequestService{}
	r := newControlRouter(cfg, req)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodGet, "/v1/infra-sync/settings", "", false))
	if rec.Code != 200 {
		t.Fatalf("GET settings status = %d, body %s", rec.Code, rec.Body.String())
	}
	var got settingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.DeviceModel != "host" {
		t.Fatalf("settings = %+v, %v", got, err)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPut, "/v1/infra-sync/settings", `{"enabled":false,"interval_seconds":60,"dry_run":true,"device_model":"host","k8s_cluster_model":"kc","k8s_node_model":"kn"}`, false))
	if rec.Code != 403 {
		t.Fatalf("non-admin PUT status = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPut, "/v1/infra-sync/settings", `{"enabled":false,"interval_seconds":60,"dry_run":true,"device_model":"host","k8s_cluster_model":"kc","k8s_node_model":"kn"}`, true))
	if rec.Code != 200 || cfg.updated == nil || cfg.updated.IntervalSeconds != 60 || !cfg.updated.DryRun {
		t.Fatalf("admin PUT status=%d updated=%+v body=%s", rec.Code, cfg.updated, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPost, "/v1/infra-sync/requests", `{"target_type":"device","target_id":3}`, true))
	if rec.Code != http.StatusAccepted || req.created == nil || req.created.TargetID != 3 {
		t.Fatalf("create request status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPost, "/v1/infra-sync/requests", `{"target_type":"device","target_id":3}`, false))
	if rec.Code != 403 {
		t.Fatalf("non-admin create status = %d, want 403", rec.Code)
	}
}

func TestControlMachineConfigAndClaimResult(t *testing.T) {
	cfg := &fakeConfigService{cfg: infrasyncbiz.DefaultConfig()}
	req := &fakeRequestService{}
	r := newControlRouter(cfg, req)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodGet, "/v1/infra-sync/v1/config", "", true))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("human machine config status = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, machineRequest(http.MethodGet, "/v1/infra-sync/v1/config", ""))
	if rec.Code != 200 {
		t.Fatalf("machine config status = %d, body %s", rec.Code, rec.Body.String())
	}

	// No pending request -> 204.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, machineRequest(http.MethodPost, "/v1/infra-sync/v1/requests/claim", `{"connector_id":"conn-1"}`))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("empty claim status = %d, body %s", rec.Code, rec.Body.String())
	}
	req.claimed = &infrasyncmodel.SyncRequest{ID: 5, TargetType: "device", TargetID: 3, SourceID: "src-3", TargetName: "host-3"}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, machineRequest(http.MethodPost, "/v1/infra-sync/v1/requests/claim", `{"connector_id":"conn-1"}`))
	if rec.Code != 200 {
		t.Fatalf("claim status = %d, body %s", rec.Code, rec.Body.String())
	}
	var claimed claimResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &claimed); err != nil || claimed.ID != 5 || claimed.SourceID != "src-3" {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, machineRequest(http.MethodPost, "/v1/infra-sync/v1/requests/5/result", `{"connector_id":"conn-1","status":"succeeded","message":"ok","batch_id":"b1","ci_id":9}`))
	if rec.Code != 200 || req.lastID != 5 || req.lastStat != "succeeded" {
		t.Fatalf("result status = %d, body %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPost, "/v1/infra-sync/v1/requests/5/result", `{"connector_id":"conn-1","status":"succeeded"}`, true))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("human result status = %d, want 403", rec.Code)
	}
}

type fakeChecker struct {
	readiness map[string]infrasyncbiz.SourceReadiness
	err       error
	calls     int
}

func (f *fakeChecker) CheckSources(_ context.Context, _ []infrasyncspec.SourceMapping) (map[string]infrasyncbiz.SourceReadiness, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.readiness, nil
}

func TestControlSettingsSourceMappingsAndValidation(t *testing.T) {
	cfg := &fakeConfigService{cfg: infrasyncbiz.DefaultConfig()}
	req := &fakeRequestService{}
	checker := &fakeChecker{readiness: map[string]infrasyncbiz.SourceReadiness{
		"device":         {TargetModel: "custom_host", Ready: true, UniqueAttribute: "external_id"},
		"network_device": {TargetModel: "network_device", Ready: false, Errors: []string{"field missing"}},
	}}
	r := chi.NewRouter()
	h := NewHandler(&fakeService{})
	h.SetControl(cfg, req)
	h.SetModelChecker(checker)
	h.RegisterProtected(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodGet, "/v1/infra-sync/settings", "", true))
	if rec.Code != 200 {
		t.Fatalf("GET status = %d, body %s", rec.Code, rec.Body.String())
	}
	var got settingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.SourceCatalog) == 0 || got.SourceReadiness["device"].UniqueAttribute != "external_id" {
		t.Fatalf("settings response = %+v", got)
	}

	body := `{
		"enabled": true,
		"interval_seconds": 300,
		"dry_run": false,
		"sources": [
			{"source_type":"device","enabled":true,"target_model":"custom_host","fields":[{"source":"name","target":"asset_name"}]},
			{"source_type":"network_device","enabled":false,"target_model":"network_device","fields":[{"source":"vendor","target":"vendor"}]}
		]
	}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPut, "/v1/infra-sync/settings", body, true))
	if rec.Code != 200 || cfg.updated == nil || len(cfg.updated.Sources) != 2 || cfg.updated.Sources[0].TargetModel != "custom_host" {
		t.Fatalf("PUT sources status=%d updated=%+v body=%s", rec.Code, cfg.updated, rec.Body.String())
	}
	if checker.calls < 2 {
		t.Fatalf("checker calls = %d", checker.calls)
	}

	// An enabled source with an invalid mapping is rejected and not persisted.
	cfg.updated = nil
	checker.readiness["device"] = infrasyncbiz.SourceReadiness{TargetModel: "custom_host", Ready: false, Errors: []string{"target attribute missing"}}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, humanRequest(http.MethodPut, "/v1/infra-sync/settings", body, true))
	if rec.Code != http.StatusBadRequest || cfg.updated != nil {
		t.Fatalf("invalid mapping PUT status=%d updated=%+v body=%s", rec.Code, cfg.updated, rec.Body.String())
	}
}
