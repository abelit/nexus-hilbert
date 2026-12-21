package alertbinding

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

const (
	SampleSourcePrometheus   = "prometheus"
	SampleSourceAlertmanager = "alertmanager"
	SampleSourceLatestAlert  = "latest_alert"

	sampleMaxAlerts      = 50
	sampleEndsAtSentinel = "0001-01-01T00:00:00Z"
)

var (
	ErrSampleSourceNotConfigured = errors.New("alertbinding: sample alert source is not configured")
	ErrSampleSourceUpstream      = errors.New("alertbinding: sample alert source upstream failed")
	ErrSampleSourceTimeout       = errors.New("alertbinding: sample alert source request timed out")
)

// SampleSource describes one selectable source for the editor's sample
// payload picker. ConnectionID is non-zero only for external Prometheus
// connections managed under CI monitoring.
type SampleSource struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	ConnectionID uint64 `json:"connection_id,omitempty"`
}

// SampleAlertProvider is the production seam over the platform/external
// Prometheus clients and the optional Alertmanager client.
type SampleAlertProvider interface {
	ListSampleSources(ctx context.Context) ([]SampleSource, error)
	PrometheusAlerts(ctx context.Context, connectionID uint64) ([]promquery.Alert, error)
	AlertmanagerAlerts(ctx context.Context) ([]AlertmanagerAlert, error)
	LatestAlerts(ctx context.Context) (*LatestAlertsResult, error)
}

// LatestAlertsResult is one page of newest-first alert documents from the
// external alert store. Each document carries the delivered alert under its
// "alert" field.
type LatestAlertsResult struct {
	Items []json.RawMessage
	Total int
}

type FetchSamplePayloadInput struct {
	Source       string `json:"source"`
	ConnectionID uint64 `json:"connection_id"`
	Receiver     string `json:"receiver"`
}

type SamplePayloadResult struct {
	Source          SampleSource    `json:"source"`
	FetchedAt       time.Time       `json:"fetched_at"`
	AlertCount      int             `json:"alert_count"`
	TotalAlertCount int             `json:"total_alert_count"`
	Truncated       int             `json:"truncated"`
	Payload         json.RawMessage `json:"payload"`
}

// SetSampleAlertProvider wires live sample-alert fetching. Without it the
// sample-source endpoints return an empty list / not-configured.
func (u *Usecase) SetSampleAlertProvider(provider SampleAlertProvider) {
	u.sampleProvider = provider
}

func (u *Usecase) SampleSources(ctx context.Context) ([]SampleSource, error) {
	if u.sampleProvider == nil {
		return []SampleSource{}, nil
	}
	sources, err := u.sampleProvider.ListSampleSources(ctx)
	if err != nil {
		return nil, wrapSampleSourceError(err)
	}
	if sources == nil {
		return []SampleSource{}, nil
	}
	return sources, nil
}

func (u *Usecase) FetchSamplePayload(ctx context.Context, in FetchSamplePayloadInput) (*SamplePayloadResult, error) {
	if u.sampleProvider == nil {
		return nil, ErrSampleSourceNotConfigured
	}
	kind := strings.ToLower(strings.TrimSpace(in.Source))
	if kind == "" {
		return nil, fmt.Errorf("%w: source is required", errs.ErrInvalid)
	}
	if kind != SampleSourcePrometheus && kind != SampleSourceAlertmanager && kind != SampleSourceLatestAlert {
		return nil, fmt.Errorf("%w: unknown sample source %q", errs.ErrInvalid, kind)
	}

	sources, err := u.SampleSources(ctx)
	if err != nil {
		return nil, err
	}
	var source *SampleSource
	for i := range sources {
		if sources[i].Kind != kind {
			continue
		}
		if kind == SampleSourcePrometheus && sources[i].ConnectionID != in.ConnectionID {
			continue
		}
		source = &sources[i]
		break
	}
	if source == nil {
		return nil, fmt.Errorf("%w: sample source %s is not available", ErrSampleSourceNotConfigured, kind)
	}

	receiver := strings.TrimSpace(in.Receiver)
	switch kind {
	case SampleSourcePrometheus:
		if receiver == "" {
			receiver = "prometheus"
		}
		alerts, err := u.sampleProvider.PrometheusAlerts(ctx, in.ConnectionID)
		if err != nil {
			return nil, wrapSampleSourceError(err)
		}
		return buildPrometheusSample(*source, receiver, alerts)
	case SampleSourceAlertmanager:
		if receiver == "" {
			receiver = "alertmanager"
		}
		alerts, err := u.sampleProvider.AlertmanagerAlerts(ctx)
		if err != nil {
			return nil, wrapSampleSourceError(err)
		}
		return buildAlertmanagerSample(*source, receiver, alerts)
	case SampleSourceLatestAlert:
		if receiver == "" {
			receiver = "latest_alert"
		}
		page, err := u.sampleProvider.LatestAlerts(ctx)
		if err != nil {
			return nil, wrapSampleSourceError(err)
		}
		if page == nil {
			page = &LatestAlertsResult{}
		}
		return buildLatestAlertSample(*source, receiver, page.Items, page.Total)
	default:
		return nil, ErrSampleSourceNotConfigured
	}
}

func wrapSampleSourceError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrSampleSourceNotConfigured) ||
		errors.Is(err, ErrSampleSourceUpstream) ||
		errors.Is(err, ErrSampleSourceTimeout) ||
		errors.Is(err, errs.ErrConflict) ||
		errors.Is(err, errs.ErrInvalid) ||
		errors.Is(err, errs.ErrNotFound) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %v", ErrSampleSourceTimeout, err)
	}
	return fmt.Errorf("%w: %v", ErrSampleSourceUpstream, err)
}

type sampleWebhookPayload struct {
	Receiver        string               `json:"receiver"`
	Status          string               `json:"status"`
	Alerts          []sampleWebhookAlert `json:"alerts"`
	TruncatedAlerts int                  `json:"truncatedAlerts,omitempty"`
}

type sampleWebhookAlert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     string            `json:"startsAt"`
	EndsAt       string            `json:"endsAt"`
	GeneratorURL string            `json:"generatorURL,omitempty"`
	Fingerprint  string            `json:"fingerprint"`
}

func buildPrometheusSample(source SampleSource, receiver string, alerts []promquery.Alert) (*SamplePayloadResult, error) {
	total := len(alerts)
	limited := alerts
	if len(limited) > sampleMaxAlerts {
		limited = limited[:sampleMaxAlerts]
	}
	out := make([]sampleWebhookAlert, 0, len(limited))
	for _, alert := range limited {
		labels := copyStringMap(alert.Labels)
		annotations := copyStringMap(alert.Annotations)
		status := "firing"
		if strings.EqualFold(strings.TrimSpace(alert.State), "resolved") {
			status = "resolved"
		}
		startsAt := ""
		if !alert.ActiveAt.IsZero() {
			startsAt = alert.ActiveAt.UTC().Format(time.RFC3339Nano)
		}
		out = append(out, sampleWebhookAlert{
			Status:      status,
			Labels:      labels,
			Annotations: annotations,
			StartsAt:    startsAt,
			EndsAt:      sampleEndsAtSentinel,
			Fingerprint: alertFingerprint(labels),
		})
	}
	return newSampleResult(source, receiver, out, total)
}

func buildAlertmanagerSample(source SampleSource, receiver string, alerts []AlertmanagerAlert) (*SamplePayloadResult, error) {
	total := len(alerts)
	limited := alerts
	if len(limited) > sampleMaxAlerts {
		limited = limited[:sampleMaxAlerts]
	}
	out := make([]sampleWebhookAlert, 0, len(limited))
	for _, alert := range limited {
		labels := copyStringMap(alert.Labels)
		annotations := copyStringMap(alert.Annotations)
		status := "firing"
		if strings.EqualFold(strings.TrimSpace(alert.Status.State), "resolved") {
			status = "resolved"
		}
		endsAt := normalizeAlertTime(alert.EndsAt)
		if endsAt == "" {
			endsAt = sampleEndsAtSentinel
		}
		fingerprint := strings.TrimSpace(alert.Fingerprint)
		if fingerprint == "" {
			fingerprint = alertFingerprint(labels)
		}
		out = append(out, sampleWebhookAlert{
			Status:       status,
			Labels:       labels,
			Annotations:  annotations,
			StartsAt:     normalizeAlertTime(alert.StartsAt),
			EndsAt:       endsAt,
			GeneratorURL: strings.TrimSpace(alert.GeneratorURL),
			Fingerprint:  fingerprint,
		})
	}
	return newSampleResult(source, receiver, out, total)
}

type storedAlertDocument struct {
	Alert json.RawMessage `json:"alert"`
}

func buildLatestAlertSample(source SampleSource, receiver string, documents []json.RawMessage, total int) (*SamplePayloadResult, error) {
	if total < len(documents) {
		total = len(documents)
	}
	limited := documents
	if len(limited) > sampleMaxAlerts {
		limited = limited[:sampleMaxAlerts]
	}
	out := make([]sampleWebhookAlert, 0, len(limited))
	for i, rawDocument := range limited {
		var doc storedAlertDocument
		if err := json.Unmarshal(rawDocument, &doc); err != nil {
			return nil, fmt.Errorf("%w: decode alert document %d: %v", ErrSampleSourceUpstream, i, err)
		}
		rawAlert := bytes.TrimSpace(doc.Alert)
		if len(rawAlert) == 0 || bytes.Equal(rawAlert, []byte("null")) {
			continue
		}
		var alert sampleWebhookAlert
		if err := json.Unmarshal(rawAlert, &alert); err != nil {
			return nil, fmt.Errorf("%w: decode stored alert %d: %v", ErrSampleSourceUpstream, i, err)
		}
		alert.Status = strings.ToLower(strings.TrimSpace(alert.Status))
		if alert.Status == "" {
			alert.Status = "firing"
		}
		if alert.Labels == nil {
			alert.Labels = map[string]string{}
		}
		if alert.Annotations == nil {
			alert.Annotations = map[string]string{}
		}
		alert.StartsAt = normalizeAlertTime(alert.StartsAt)
		alert.EndsAt = normalizeAlertTime(alert.EndsAt)
		if alert.EndsAt == "" {
			alert.EndsAt = sampleEndsAtSentinel
		}
		alert.GeneratorURL = strings.TrimSpace(alert.GeneratorURL)
		alert.Fingerprint = strings.TrimSpace(alert.Fingerprint)
		if alert.Fingerprint == "" {
			alert.Fingerprint = alertFingerprint(alert.Labels)
		}
		out = append(out, alert)
	}
	return newSampleResult(source, receiver, out, total)
}

func newSampleResult(source SampleSource, receiver string, alerts []sampleWebhookAlert, total int) (*SamplePayloadResult, error) {
	truncated := total - len(alerts)
	if truncated < 0 {
		truncated = 0
	}
	status := "firing"
	if len(alerts) > 0 {
		allResolved := true
		for _, alert := range alerts {
			if alert.Status != "resolved" {
				allResolved = false
				break
			}
		}
		if allResolved {
			status = "resolved"
		}
	}
	payload := sampleWebhookPayload{
		Receiver:        receiver,
		Status:          status,
		Alerts:          alerts,
		TruncatedAlerts: truncated,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: encode payload: %v", ErrSampleSourceUpstream, err)
	}
	return &SamplePayloadResult{
		Source:          source,
		FetchedAt:       time.Now().UTC(),
		AlertCount:      len(alerts),
		TotalAlertCount: total,
		Truncated:       truncated,
		Payload:         raw,
	}, nil
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func alertFingerprint(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, key := range keys {
		_, _ = h.Write([]byte(key))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(labels[key]))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func normalizeAlertTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	if parsed.Year() == 1 {
		return sampleEndsAtSentinel
	}
	return parsed.UTC().Format(time.RFC3339Nano)
}
