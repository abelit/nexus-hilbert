package alertbinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type fakeTestSendForwarder struct {
	key      string
	payload  []byte
	calls    int
	response json.RawMessage
	err      error
}

func (f *fakeTestSendForwarder) Preview(context.Context, json.RawMessage, json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("unexpected Preview call")
}

func (f *fakeTestSendForwarder) Capabilities(context.Context) (json.RawMessage, error) {
	return nil, errors.New("unexpected Capabilities call")
}

func (f *fakeTestSendForwarder) TestSend(_ context.Context, key string, payload json.RawMessage) (json.RawMessage, error) {
	f.calls++
	f.key = key
	f.payload = append([]byte(nil), payload...)
	return f.response, f.err
}

func newTestSendUsecase(t *testing.T, forwarder biz.MorseForwarder) *biz.Usecase {
	t.Helper()
	_, repo := newTestUsecase(t)
	return biz.NewUsecase(repo, forwarder, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

const sampleTestAlertPayload = `{"receiver":"r","status":"resolved","alerts":[{"status":"resolved","labels":{"alertname":"CPUHigh","ci_mon_type":"prometheus"},"annotations":{"title":"CPU high","summary":"sum"},"startsAt":"2020-01-01T00:00:00Z","endsAt":"2020-01-01T00:01:00Z","fingerprint":"old-fp"}]}`

func TestTestSendRewritesPayloadAndReturnsMorseResults(t *testing.T) {
	forwarder := &fakeTestSendForwarder{response: json.RawMessage(`{"status":"success","code":201,"message":"ok","data":[{"alert_id":"alert-1","form_instance_id":"inst-1","notify_status":"success","binding_key":"prod","binding_version":1}]}`)}
	uc := newTestSendUsecase(t, forwarder)
	mustCreateBinding(t, uc, "prod", validDraft, 10)
	version, err := uc.Publish(context.Background(), "prod", 7)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}

	before := time.Now().UTC().Add(-2 * time.Second)
	out, err := uc.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload))
	if err != nil {
		t.Fatalf("TestSend: %v", err)
	}
	after := time.Now().UTC().Add(2 * time.Second)
	if forwarder.calls != 1 || forwarder.key != "prod" {
		t.Fatalf("forwarder calls=%d key=%q, want 1 / prod", forwarder.calls, forwarder.key)
	}
	if out.BindingKey != "prod" || out.BindingVersion != version || len(out.Results) != 1 {
		t.Fatalf("output = %+v", out)
	}
	if out.Results[0].FormInstanceID != "inst-1" || out.Results[0].NotifyStatus != "success" {
		t.Fatalf("result = %+v", out.Results[0])
	}

	var sent struct {
		Status string `json:"status"`
		Alerts []struct {
			Status      string            `json:"status"`
			Fingerprint string            `json:"fingerprint"`
			StartsAt    string            `json:"startsAt"`
			EndsAt      string            `json:"endsAt"`
			Labels      map[string]string `json:"labels"`
			Annotations map[string]string `json:"annotations"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(forwarder.payload, &sent); err != nil {
		t.Fatalf("decode forwarded payload: %v\n%s", err, forwarder.payload)
	}
	if sent.Status != "firing" || len(sent.Alerts) != 1 {
		t.Fatalf("forwarded envelope = %+v", sent)
	}
	alert := sent.Alerts[0]
	if alert.Status != "firing" || alert.EndsAt != "0001-01-01T00:00:00Z" {
		t.Errorf("alert status/endsAt = %q / %q", alert.Status, alert.EndsAt)
	}
	if len(alert.Fingerprint) != 16 || alert.Fingerprint == "old-fp" {
		t.Errorf("fingerprint = %q, want 16-char new value", alert.Fingerprint)
	}
	started, err := time.Parse(time.RFC3339Nano, alert.StartsAt)
	if err != nil || started.Before(before) || started.After(after) {
		t.Errorf("startsAt = %q (parsed %v err %v), want near now", alert.StartsAt, started, err)
	}
	if alert.Annotations["title"] != "[测试] CPU high" || alert.Annotations["summary"] != "sum" {
		t.Errorf("annotations = %+v", alert.Annotations)
	}
	if alert.Labels["alertname"] != "CPUHigh" || alert.Labels["ci_mon_type"] != "prometheus" {
		t.Errorf("labels lost: %+v", alert.Labels)
	}

	// A second send must not reuse the same test fingerprint or double the prefix.
	firstFP := alert.Fingerprint
	if _, err := uc.TestSend(context.Background(), "prod", json.RawMessage(`{"alerts":[{"annotations":{"title":"[测试] already"},"fingerprint":"old"}]}`)); err != nil {
		t.Fatalf("second TestSend: %v", err)
	}
	var sent2 struct {
		Alerts []struct {
			Fingerprint string            `json:"fingerprint"`
			Annotations map[string]string `json:"annotations"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(forwarder.payload, &sent2); err != nil {
		t.Fatalf("decode second payload: %v", err)
	}
	if sent2.Alerts[0].Fingerprint == firstFP || len(sent2.Alerts[0].Fingerprint) != 16 {
		t.Errorf("second fingerprint = %q, want fresh 16-char value", sent2.Alerts[0].Fingerprint)
	}
	if sent2.Alerts[0].Annotations["title"] != "[测试] already" {
		t.Errorf("title doubled prefix: %q", sent2.Alerts[0].Annotations["title"])
	}
}

func TestTestSendRejectsUnpublishedMissingAndInvalidPayloads(t *testing.T) {
	forwarder := &fakeTestSendForwarder{response: json.RawMessage(`{"status":"success","data":[]}`)}
	uc := newTestSendUsecase(t, forwarder)
	ctx := context.Background()

	if _, err := uc.TestSend(ctx, "missing", json.RawMessage(sampleTestAlertPayload)); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("missing key err = %v, want ErrNotFound", err)
	}
	mustCreateBinding(t, uc, "draft-only", validDraft, 10)
	if _, err := uc.TestSend(ctx, "draft-only", json.RawMessage(sampleTestAlertPayload)); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("unpublished err = %v, want ErrConflict", err)
	}

	mustCreateBinding(t, uc, "prod", validDraft, 10)
	if _, err := uc.Publish(ctx, "prod", 7); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	badPayloads := []string{
		``,
		`[]`,
		`{`,
		`{}`,
		`{"alerts":[]}`,
		`{"alerts":{}}`,
		`{"alerts":[1]}`,
		`{"alerts":[{"annotations":"bad"}]}`,
	}
	for _, payload := range badPayloads {
		if _, err := uc.TestSend(ctx, "prod", json.RawMessage(payload)); !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("payload %q err = %v, want ErrInvalid", payload, err)
		}
	}
	if forwarder.calls != 0 {
		t.Fatalf("forwarder calls = %d, want 0 for rejected requests", forwarder.calls)
	}
}

func TestTestSendParsesSkippedAndFailedResultsAndUpstreamErrors(t *testing.T) {
	forwarder := &fakeTestSendForwarder{response: json.RawMessage(`{"status":"success","code":201,"data":[{"binding_key":"prod","status":"skipped","reason":"binding_disabled"}]}`)}
	uc := newTestSendUsecase(t, forwarder)
	mustCreateBinding(t, uc, "prod", validDraft, 10)
	if _, err := uc.Publish(context.Background(), "prod", 7); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	out, err := uc.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload))
	if err != nil {
		t.Fatalf("TestSend skipped: %v", err)
	}
	if len(out.Results) != 1 || out.Results[0].Status != "skipped" || out.Results[0].Reason != "binding_disabled" {
		t.Fatalf("skipped results = %+v", out.Results)
	}

	forwarder.response = json.RawMessage(`{"status":"success","code":201,"data":[{"alert_id":"a","notify_status":"failed","binding_key":"prod","binding_version":1}]}`)
	out, err = uc.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload))
	if err != nil || len(out.Results) != 1 || out.Results[0].NotifyStatus != "failed" {
		t.Fatalf("failed result out=%+v err=%v", out, err)
	}

	forwarder.response = json.RawMessage(`{"status":"error","message":"yida unavailable"}`)
	if _, err := uc.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload)); !errors.Is(err, biz.ErrMorseUpstream) || !strings.Contains(err.Error(), "yida unavailable") {
		t.Fatalf("envelope error = %v, want ErrMorseUpstream with message", err)
	}

	forwarder.response = nil
	forwarder.err = biz.ErrMorseTimeout
	if _, err := uc.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload)); !errors.Is(err, biz.ErrMorseTimeout) {
		t.Fatalf("timeout err = %v, want ErrMorseTimeout", err)
	}

	ucNoMorse := newTestSendUsecase(t, nil)
	mustCreateBinding(t, ucNoMorse, "prod", validDraft, 10)
	if _, err := ucNoMorse.Publish(context.Background(), "prod", 7); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if _, err := ucNoMorse.TestSend(context.Background(), "prod", json.RawMessage(sampleTestAlertPayload)); !errors.Is(err, biz.ErrMorseNotConfigured) {
		t.Fatalf("no forwarder err = %v, want ErrMorseNotConfigured", err)
	}
}
