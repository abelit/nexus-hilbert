package alertbinding_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

type fakeHTTPProvider struct {
	sources    []biz.SampleSource
	promAlerts map[uint64][]promquery.Alert
	promErr    error
	amAlerts   []biz.AlertmanagerAlert
	amErr      error
	latest     *biz.LatestAlertsResult
	latestErr  error
	gotPromID  uint64
}

func (f *fakeHTTPProvider) ListSampleSources(context.Context) ([]biz.SampleSource, error) {
	return f.sources, nil
}

func (f *fakeHTTPProvider) PrometheusAlerts(_ context.Context, connectionID uint64) ([]promquery.Alert, error) {
	f.gotPromID = connectionID
	return f.promAlerts[connectionID], f.promErr
}

func (f *fakeHTTPProvider) AlertmanagerAlerts(context.Context) ([]biz.AlertmanagerAlert, error) {
	return f.amAlerts, f.amErr
}

func (f *fakeHTTPProvider) LatestAlerts(context.Context) (*biz.LatestAlertsResult, error) {
	return f.latest, f.latestErr
}

func TestSampleSourcesAndPayloadRoutes(t *testing.T) {
	provider := &fakeHTTPProvider{
		sources: []biz.SampleSource{
			{Kind: biz.SampleSourcePrometheus, ID: "prometheus", Name: "平台 Prometheus"},
			{Kind: biz.SampleSourcePrometheus, ID: "prometheus:7", Name: "外部 Prometheus", ConnectionID: 7},
			{Kind: biz.SampleSourceAlertmanager, ID: "alertmanager", Name: "Alertmanager"},
			{Kind: biz.SampleSourceLatestAlert, ID: "latest_alert", Name: "最新告警"},
		},
		promAlerts: map[uint64][]promquery.Alert{
			0: {{
				Labels:      map[string]string{"alertname": "HighCPU", "severity": "critical"},
				Annotations: map[string]string{"title": "CPU high"},
				State:       "firing",
				ActiveAt:    time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC),
			}},
		},
		amAlerts: []biz.AlertmanagerAlert{{
			Labels:   map[string]string{"alertname": "NodeDown"},
			StartsAt: "2026-12-22T08:00:00Z",
			EndsAt:   "0001-01-01T00:00:00Z",
			Status:   biz.AlertmanagerAlertStatus{State: "active"},
		}},
		latest: &biz.LatestAlertsResult{
			Total: 1,
			Items: []json.RawMessage{json.RawMessage(`{"_id":"a1","alert":{"status":"firing","labels":{"alertname":"DiskFull"},"startsAt":"2026-12-22T09:00:00Z"}}`)},
		},
	}
	router, service, _ := newTestRouter(t, "admin")
	service.SetSampleAlertProvider(provider)

	rec := do(t, router, http.MethodGet, "/v1/alert-bindings/sample-sources", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sources status = %d body=%s", rec.Code, rec.Body)
	}
	listed := decodeBody[struct {
		Items []biz.SampleSource `json:"items"`
		Total int                `json:"total"`
	}](t, rec)
	if listed.Total != 4 || len(listed.Items) != 4 || listed.Items[1].ConnectionID != 7 {
		t.Fatalf("sources = %+v", listed)
	}

	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{
		"source":        biz.SampleSourcePrometheus,
		"connection_id": 0,
		"receiver":      "yida-cgzair",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("payload status = %d body=%s", rec.Code, rec.Body)
	}
	result := decodeBody[biz.SamplePayloadResult](t, rec)
	if result.Source.ID != "prometheus" || result.AlertCount != 1 || provider.gotPromID != 0 {
		t.Fatalf("result = %+v provider=%+v", result, provider)
	}
	if len(result.Payload) == 0 {
		t.Fatal("payload missing")
	}

	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{
		"source":   biz.SampleSourceAlertmanager,
		"receiver": "yida-cgzair",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("alertmanager payload status = %d body=%s", rec.Code, rec.Body)
	}
	amResult := decodeBody[biz.SamplePayloadResult](t, rec)
	if amResult.Source.ID != "alertmanager" || amResult.AlertCount != 1 {
		t.Fatalf("alertmanager result = %+v", amResult)
	}

	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{
		"source":   biz.SampleSourceLatestAlert,
		"receiver": "yida-cgzair",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("latest alert payload status = %d body=%s", rec.Code, rec.Body)
	}
	latestResult := decodeBody[biz.SamplePayloadResult](t, rec)
	if latestResult.Source.ID != "latest_alert" || latestResult.AlertCount != 1 {
		t.Fatalf("latest alert result = %+v", latestResult)
	}
}

func TestSamplePayloadErrorStatuses(t *testing.T) {
	provider := &fakeHTTPProvider{
		sources: []biz.SampleSource{{Kind: biz.SampleSourcePrometheus, ID: "prometheus", Name: "平台 Prometheus"}},
		promErr: biz.ErrSampleSourceTimeout,
	}
	router, service, _ := newTestRouter(t, "admin")
	service.SetSampleAlertProvider(provider)

	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{"source": "prometheus"})
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("timeout status = %d body=%s", rec.Code, rec.Body)
	}
	body := decodeBody[struct {
		Code string `json:"code"`
	}](t, rec)
	if body.Code != "sample_source_timeout" {
		t.Fatalf("timeout code = %q", body.Code)
	}

	provider.promErr = biz.ErrSampleSourceUpstream
	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{"source": "prometheus"})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("upstream status = %d body=%s", rec.Code, rec.Body)
	}
	body = decodeBody[struct {
		Code string `json:"code"`
	}](t, rec)
	if body.Code != "sample_source_upstream_error" {
		t.Fatalf("upstream code = %q", body.Code)
	}

	provider.sources = nil
	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{"source": "prometheus"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("not configured status = %d body=%s", rec.Code, rec.Body)
	}
	body = decodeBody[struct {
		Code string `json:"code"`
	}](t, rec)
	if body.Code != "sample_source_not_configured" {
		t.Fatalf("not configured code = %q", body.Code)
	}

	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{"source": "bogus"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown source status = %d body=%s", rec.Code, rec.Body)
	}
}
