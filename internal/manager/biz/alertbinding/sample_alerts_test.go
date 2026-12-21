package alertbinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

type fakeSampleProvider struct {
	sources    []alertbinding.SampleSource
	listedErr  error
	promAlerts map[uint64][]promquery.Alert
	promErr    error
	amAlerts   []alertbinding.AlertmanagerAlert
	amErr      error
	latest     *alertbinding.LatestAlertsResult
	latestErr  error
	gotPromID  uint64
	promCalled bool
	amCalled   bool
	latestCall bool
}

func (f *fakeSampleProvider) ListSampleSources(context.Context) ([]alertbinding.SampleSource, error) {
	return f.sources, f.listedErr
}

func (f *fakeSampleProvider) PrometheusAlerts(_ context.Context, connectionID uint64) ([]promquery.Alert, error) {
	f.gotPromID = connectionID
	f.promCalled = true
	if f.promErr != nil {
		return nil, f.promErr
	}
	return f.promAlerts[connectionID], nil
}

func (f *fakeSampleProvider) AlertmanagerAlerts(context.Context) ([]alertbinding.AlertmanagerAlert, error) {
	f.amCalled = true
	if f.amErr != nil {
		return nil, f.amErr
	}
	return f.amAlerts, nil
}

func (f *fakeSampleProvider) LatestAlerts(context.Context) (*alertbinding.LatestAlertsResult, error) {
	f.latestCall = true
	if f.latestErr != nil {
		return nil, f.latestErr
	}
	return f.latest, nil
}

func sampleUsecase(provider alertbinding.SampleAlertProvider) *alertbinding.Usecase {
	uc := alertbinding.NewUsecase(nil, nil, nil)
	uc.SetSampleAlertProvider(provider)
	return uc
}

type decodedSamplePayload struct {
	Receiver string `json:"receiver"`
	Status   string `json:"status"`
	Alerts   []struct {
		Status       string            `json:"status"`
		Labels       map[string]string `json:"labels"`
		Annotations  map[string]string `json:"annotations"`
		StartsAt     string            `json:"startsAt"`
		EndsAt       string            `json:"endsAt"`
		GeneratorURL string            `json:"generatorURL"`
		Fingerprint  string            `json:"fingerprint"`
	} `json:"alerts"`
	TruncatedAlerts int `json:"truncatedAlerts"`
}

func decodeSamplePayload(t *testing.T, raw json.RawMessage) decodedSamplePayload {
	t.Helper()
	var out decodedSamplePayload
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode payload %s: %v", raw, err)
	}
	return out
}

func TestFetchSamplePayloadFromPrometheus(t *testing.T) {
	active := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourcePrometheus, ID: "prometheus", Name: "平台 Prometheus"},
			{Kind: alertbinding.SampleSourcePrometheus, ID: "prometheus:7", Name: "外部 Prometheus", ConnectionID: 7},
		},
		promAlerts: map[uint64][]promquery.Alert{
			0: {{
				Labels:      map[string]string{"alertname": "HighCPU", "severity": "critical"},
				Annotations: map[string]string{"title": "CPU high"},
				State:       "firing",
				ActiveAt:    active,
				Value:       "0.95",
			}},
		},
	}
	uc := sampleUsecase(provider)

	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{
		Source:   alertbinding.SampleSourcePrometheus,
		Receiver: "yida-cgzair",
	})
	if err != nil {
		t.Fatalf("FetchSamplePayload: %v", err)
	}
	if !provider.promCalled || provider.gotPromID != 0 || provider.amCalled {
		t.Fatalf("provider calls = prom:%v id:%d am:%v", provider.promCalled, provider.gotPromID, provider.amCalled)
	}
	if result.Source.Name != "平台 Prometheus" || result.AlertCount != 1 || result.TotalAlertCount != 1 || result.Truncated != 0 {
		t.Fatalf("result metadata = %+v", result)
	}
	if result.FetchedAt.IsZero() {
		t.Fatal("fetched_at missing")
	}
	payload := decodeSamplePayload(t, result.Payload)
	if payload.Receiver != "yida-cgzair" || payload.Status != "firing" {
		t.Fatalf("payload envelope = %+v", payload)
	}
	if len(payload.Alerts) != 1 {
		t.Fatalf("alerts = %+v", payload.Alerts)
	}
	alert := payload.Alerts[0]
	if alert.Status != "firing" {
		t.Errorf("alert status = %q, want firing", alert.Status)
	}
	if alert.Labels["severity"] != "critical" || alert.Annotations["title"] != "CPU high" {
		t.Errorf("labels/annotations = %v / %v", alert.Labels, alert.Annotations)
	}
	if alert.StartsAt != "2026-12-22T08:00:00Z" {
		t.Errorf("startsAt = %q", alert.StartsAt)
	}
	if alert.EndsAt != "0001-01-01T00:00:00Z" {
		t.Errorf("endsAt = %q", alert.EndsAt)
	}
	if len(alert.Fingerprint) != 16 {
		t.Errorf("fingerprint = %q, want 16 hex chars", alert.Fingerprint)
	}
	if alert.GeneratorURL != "" {
		t.Errorf("generatorURL = %q, want empty", alert.GeneratorURL)
	}
}

func TestFetchSamplePayloadFromExternalPrometheusAndTruncation(t *testing.T) {
	alerts := make([]promquery.Alert, 60)
	for i := range alerts {
		alerts[i] = promquery.Alert{
			Labels:   map[string]string{"instance": "host-1", "alertname": "DiskFull"},
			State:    "pending",
			ActiveAt: time.Date(2026, 12, 22, 8, 0, i, 0, time.UTC),
		}
	}
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourcePrometheus, ID: "prometheus:7", Name: "外部 Prometheus", ConnectionID: 7},
		},
		promAlerts: map[uint64][]promquery.Alert{7: alerts},
	}
	uc := sampleUsecase(provider)

	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{
		Source:       alertbinding.SampleSourcePrometheus,
		ConnectionID: 7,
	})
	if err != nil {
		t.Fatalf("FetchSamplePayload: %v", err)
	}
	if provider.gotPromID != 7 {
		t.Fatalf("connection id = %d, want 7", provider.gotPromID)
	}
	if result.Source.Name != "外部 Prometheus" || result.AlertCount != 50 || result.TotalAlertCount != 60 || result.Truncated != 10 {
		t.Fatalf("result metadata = %+v", result)
	}
	payload := decodeSamplePayload(t, result.Payload)
	if payload.Receiver != "prometheus" || payload.TruncatedAlerts != 10 {
		t.Fatalf("payload envelope = %+v", payload)
	}
	if len(payload.Alerts) != 50 {
		t.Fatalf("alerts = %d, want 50", len(payload.Alerts))
	}
	// Active Prometheus alerts are always sent to Alertmanager as firing,
	// even when Prometheus reports the rule as pending.
	if payload.Alerts[0].Status != "firing" {
		t.Errorf("pending alert status = %q, want firing", payload.Alerts[0].Status)
	}
}

func TestFetchSamplePayloadFromAlertmanager(t *testing.T) {
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourceAlertmanager, ID: "alertmanager", Name: "Alertmanager"},
		},
		amAlerts: []alertbinding.AlertmanagerAlert{
			{
				Labels:       map[string]string{"alertname": "NodeDown"},
				Annotations:  map[string]string{"summary": "node down"},
				StartsAt:     "2026-12-22T08:00:00+00:00",
				EndsAt:       "0001-01-01T00:00:00Z",
				GeneratorURL: "http://prometheus/graph?g0.expr=up",
				Fingerprint:  "abc123",
				Status:       alertbinding.AlertmanagerAlertStatus{State: "active"},
			},
			{
				Labels:   map[string]string{"alertname": "NoFingerprint"},
				StartsAt: "2026-12-22T09:00:00Z",
				EndsAt:   "0001-01-01T00:00:00Z",
				Status:   alertbinding.AlertmanagerAlertStatus{State: "active"},
			},
		},
	}
	uc := sampleUsecase(provider)

	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{
		Source:   alertbinding.SampleSourceAlertmanager,
		Receiver: "yida-cgzair",
	})
	if err != nil {
		t.Fatalf("FetchSamplePayload: %v", err)
	}
	if !provider.amCalled || provider.promCalled {
		t.Fatalf("provider calls = am:%v prom:%v", provider.amCalled, provider.promCalled)
	}
	if result.AlertCount != 2 || result.Source.ID != "alertmanager" {
		t.Fatalf("result metadata = %+v", result)
	}
	payload := decodeSamplePayload(t, result.Payload)
	first := payload.Alerts[0]
	if first.Status != "firing" || first.Fingerprint != "abc123" {
		t.Errorf("first alert = %+v", first)
	}
	if first.StartsAt != "2026-12-22T08:00:00Z" {
		t.Errorf("startsAt = %q, want UTC normalized", first.StartsAt)
	}
	if first.EndsAt != "0001-01-01T00:00:00Z" {
		t.Errorf("endsAt = %q", first.EndsAt)
	}
	if first.GeneratorURL != "http://prometheus/graph?g0.expr=up" {
		t.Errorf("generatorURL = %q", first.GeneratorURL)
	}
	if len(payload.Alerts[1].Fingerprint) != 16 {
		t.Errorf("computed fingerprint = %q", payload.Alerts[1].Fingerprint)
	}
}

func TestFetchSamplePayloadFromLatestAlert(t *testing.T) {
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourceLatestAlert, ID: "latest_alert", Name: "最新告警"},
		},
		latest: &alertbinding.LatestAlertsResult{
			Total: 3,
			Items: []json.RawMessage{
				json.RawMessage(`{"_id":"newest","alert":{"status":"firing","labels":{"alertname":"DiskFull","mon_type":"prometheus"},"annotations":{"title":"Disk full"},"startsAt":"2026-12-22T09:00:00Z","endsAt":"0001-01-01T00:00:00Z","generatorURL":"http://prometheus/graph"}}`),
				json.RawMessage(`{"_id":"legacy-without-alert"}`),
				json.RawMessage(`{"_id":"older","alert":{"status":"resolved","labels":{"alertname":"NodeDown"},"annotations":{},"startsAt":"2026-12-22T08:00:00Z","endsAt":"2026-12-22T08:30:00Z","fingerprint":"abc123"}}`),
			},
		},
	}
	uc := sampleUsecase(provider)

	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{
		Source:   alertbinding.SampleSourceLatestAlert,
		Receiver: "yida-cgzair",
	})
	if err != nil {
		t.Fatalf("FetchSamplePayload: %v", err)
	}
	if !provider.latestCall || provider.promCalled || provider.amCalled {
		t.Fatalf("provider calls = latest:%v prom:%v am:%v", provider.latestCall, provider.promCalled, provider.amCalled)
	}
	if result.Source.Name != "最新告警" || result.AlertCount != 2 || result.TotalAlertCount != 3 || result.Truncated != 1 {
		t.Fatalf("result metadata = %+v", result)
	}
	payload := decodeSamplePayload(t, result.Payload)
	if payload.Receiver != "yida-cgzair" || len(payload.Alerts) != 2 {
		t.Fatalf("payload envelope = %+v", payload)
	}
	newest := payload.Alerts[0]
	if newest.Status != "firing" || newest.Labels["mon_type"] != "prometheus" || newest.Annotations["title"] != "Disk full" {
		t.Errorf("newest alert = %+v", newest)
	}
	if newest.StartsAt != "2026-12-22T09:00:00Z" || newest.EndsAt != "0001-01-01T00:00:00Z" {
		t.Errorf("newest times = %q / %q", newest.StartsAt, newest.EndsAt)
	}
	if len(newest.Fingerprint) != 16 {
		t.Errorf("computed fingerprint = %q, want 16 hex chars", newest.Fingerprint)
	}
	older := payload.Alerts[1]
	if older.Status != "resolved" || older.Fingerprint != "abc123" {
		t.Errorf("older alert = %+v", older)
	}
}

func TestFetchSamplePayloadLatestAlertErrors(t *testing.T) {
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourceLatestAlert, ID: "latest_alert", Name: "最新告警"},
		},
	}
	uc := sampleUsecase(provider)
	provider.latestErr = alertbinding.ErrSampleSourceTimeout
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourceLatestAlert}); !errors.Is(err, alertbinding.ErrSampleSourceTimeout) {
		t.Fatalf("timeout err = %v, want ErrSampleSourceTimeout", err)
	}

	provider.latestErr = nil
	provider.latest = &alertbinding.LatestAlertsResult{Items: []json.RawMessage{json.RawMessage(`{"alert":"not-an-object"}`)}}
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourceLatestAlert}); !errors.Is(err, alertbinding.ErrSampleSourceUpstream) {
		t.Fatalf("malformed alert err = %v, want ErrSampleSourceUpstream", err)
	}

	provider.latest = &alertbinding.LatestAlertsResult{Items: []json.RawMessage{json.RawMessage(`{"_id":"no-alert"}`)}}
	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourceLatestAlert})
	if err != nil {
		t.Fatalf("empty stored alerts: %v", err)
	}
	if result.AlertCount != 0 || result.TotalAlertCount != 1 || result.Truncated != 1 {
		t.Fatalf("empty stored alerts metadata = %+v", result)
	}
	payload := decodeSamplePayload(t, result.Payload)
	if payload.Receiver != "latest_alert" || len(payload.Alerts) != 0 {
		t.Fatalf("empty stored alerts payload = %+v", payload)
	}
}

func TestFetchSamplePayloadZeroAlertsAndErrors(t *testing.T) {
	provider := &fakeSampleProvider{
		sources: []alertbinding.SampleSource{
			{Kind: alertbinding.SampleSourcePrometheus, ID: "prometheus", Name: "平台 Prometheus"},
		},
	}
	uc := sampleUsecase(provider)
	result, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{
		Source:   alertbinding.SampleSourcePrometheus,
		Receiver: "r",
	})
	if err != nil {
		t.Fatalf("zero alerts: %v", err)
	}
	if result.AlertCount != 0 || result.TotalAlertCount != 0 {
		t.Fatalf("zero alerts metadata = %+v", result)
	}
	payload := decodeSamplePayload(t, result.Payload)
	if payload.Status != "firing" || payload.Alerts == nil || len(payload.Alerts) != 0 {
		t.Fatalf("zero alerts payload = %s", result.Payload)
	}

	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: "nope"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown source err = %v, want ErrInvalid", err)
	}
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourceAlertmanager}); !errors.Is(err, alertbinding.ErrSampleSourceNotConfigured) {
		t.Fatalf("unlisted source err = %v, want ErrSampleSourceNotConfigured", err)
	}
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourcePrometheus, ConnectionID: 99}); !errors.Is(err, alertbinding.ErrSampleSourceNotConfigured) {
		t.Fatalf("unknown connection err = %v, want ErrSampleSourceNotConfigured", err)
	}

	provider.promErr = alertbinding.ErrSampleSourceTimeout
	provider.sources = []alertbinding.SampleSource{{Kind: alertbinding.SampleSourcePrometheus, ID: "prometheus", Name: "平台 Prometheus"}}
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourcePrometheus}); !errors.Is(err, alertbinding.ErrSampleSourceTimeout) {
		t.Fatalf("timeout err = %v, want ErrSampleSourceTimeout", err)
	}
	provider.promErr = errors.New("dial failed")
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourcePrometheus}); !errors.Is(err, alertbinding.ErrSampleSourceUpstream) {
		t.Fatalf("upstream err = %v, want ErrSampleSourceUpstream", err)
	}
}

func TestSampleSourcesEmptyWithoutProvider(t *testing.T) {
	uc := alertbinding.NewUsecase(nil, nil, nil)
	sources, err := uc.SampleSources(context.Background())
	if err != nil {
		t.Fatalf("SampleSources: %v", err)
	}
	if sources == nil || len(sources) != 0 {
		t.Fatalf("sources = %#v, want empty non-nil", sources)
	}
	if _, err := uc.FetchSamplePayload(context.Background(), alertbinding.FetchSamplePayloadInput{Source: alertbinding.SampleSourcePrometheus}); !errors.Is(err, alertbinding.ErrSampleSourceNotConfigured) {
		t.Fatalf("err = %v, want ErrSampleSourceNotConfigured", err)
	}
}
