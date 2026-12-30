package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type fakeWebhookService struct {
	enabled  bool
	authed   bool
	res      *ingest.Result
	err      error
	ingested bool
	last     svc.IngestWebhookInput
}

func (f *fakeWebhookService) Enabled() bool         { return f.enabled }
func (f *fakeWebhookService) Authorize(string) bool { return f.authed }
func (f *fakeWebhookService) Ingest(_ context.Context, in svc.IngestWebhookInput) (*ingest.Result, error) {
	f.ingested = true
	f.last = in
	return f.res, f.err
}

func postWebhook(t *testing.T, h *Handler, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/alerts/webhook/alertmanager", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	h.alertmanagerWebhook(rec, req)
	return rec
}

func TestAlertmanagerWebhookContract(t *testing.T) {
	valid := `{"version":"4","status":"firing","truncatedAlerts":0,"receiver":"hilbert-observe-a","alerts":[{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:00:00Z"}]}`

	t.Run("disabled returns 404", func(t *testing.T) {
		h := NewHandler(nil, nil, nil).WithWebhook(&fakeWebhookService{enabled: false})
		rec := postWebhook(t, h, "application/json", valid)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("code = %d, want 404", rec.Code)
		}
	})
	t.Run("bad bearer returns 401 before content-type", func(t *testing.T) {
		svc := &fakeWebhookService{enabled: true, authed: false}
		h := NewHandler(nil, nil, nil).WithWebhook(svc)
		rec := postWebhook(t, h, "text/plain", valid)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("code = %d, want 401", rec.Code)
		}
		if svc.ingested {
			t.Fatal("unauthorized request reached ingest")
		}
	})
	t.Run("non-json content type returns 415", func(t *testing.T) {
		h := NewHandler(nil, nil, nil).WithWebhook(&fakeWebhookService{enabled: true, authed: true})
		rec := postWebhook(t, h, "text/plain", valid)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("code = %d, want 415", rec.Code)
		}
	})
	t.Run("invalid envelope returns 400", func(t *testing.T) {
		for _, body := range []string{
			`not-json`,
			`{"version":"3","alerts":[]}`,
			`{"version":"4","alerts":null}`,
			`{"version":"4","truncatedAlerts":-1,"alerts":[]}`,
			`{"version":"4","status":"weird","alerts":[]}`,
			`{"version":"4","unknown":"x","alerts":[]}`,
		} {
			h := NewHandler(nil, nil, nil).WithWebhook(&fakeWebhookService{enabled: true, authed: true})
			rec := postWebhook(t, h, "application/json", body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("body %q code = %d, want 400", body, rec.Code)
			}
		}
	})
	t.Run("oversize body and batch return 413", func(t *testing.T) {
		h := NewHandler(nil, nil, nil).WithWebhook(&fakeWebhookService{enabled: true, authed: true})
		big := strings.Repeat("x", maxWebhookBodyBytes+1)
		rec := postWebhook(t, h, "application/json", big)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversize body code = %d, want 413", rec.Code)
		}
		var alerts bytes.Buffer
		alerts.WriteString(`{"version":"4","alerts":[`)
		for i := 0; i < maxWebhookAlerts+1; i++ {
			if i > 0 {
				alerts.WriteByte(',')
			}
			alerts.WriteString(`{}`)
		}
		alerts.WriteString(`]}`)
		rec = postWebhook(t, h, "application/json", alerts.String())
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversize batch code = %d, want 413", rec.Code)
		}
	})
	t.Run("exact boundary 500 alerts accepted", func(t *testing.T) {
		svc := &fakeWebhookService{enabled: true, authed: true, res: &ingest.Result{Received: 500}}
		h := NewHandler(nil, nil, nil).WithWebhook(svc)
		var b strings.Builder
		b.WriteString(`{"version":"4","alerts":[`)
		for i := 0; i < maxWebhookAlerts; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{}`)
		}
		b.WriteString(`]}`)
		rec := postWebhook(t, h, "application/json", b.String())
		if rec.Code != http.StatusOK || len(svc.last.Alerts) != maxWebhookAlerts {
			t.Fatalf("exact 500 code=%d count=%d", rec.Code, len(svc.last.Alerts))
		}
	})
	t.Run("exact 1MiB body accepted and one byte over rejected", func(t *testing.T) {
		prefix := `{"version":"4","alerts":[{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:00:00Z","annotations":{"pad":"`
		suffix := `"}}]}`
		padLen := maxWebhookBodyBytes - len(prefix) - len(suffix)
		if padLen < 0 {
			t.Fatal("prefix larger than body limit")
		}
		body := prefix + strings.Repeat("x", padLen) + suffix
		if len(body) != maxWebhookBodyBytes {
			t.Fatalf("body length = %d, want %d", len(body), maxWebhookBodyBytes)
		}
		svc := &fakeWebhookService{enabled: true, authed: true, res: &ingest.Result{Received: 1}}
		h := NewHandler(nil, nil, nil).WithWebhook(svc)
		if rec := postWebhook(t, h, "application/json", body); rec.Code != http.StatusOK {
			t.Fatalf("exact 1MiB code = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		big := prefix + strings.Repeat("x", padLen+1) + suffix
		if rec := postWebhook(t, h, "application/json", big); rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("1MiB+1 code = %d, want 413", rec.Code)
		}
	})
	t.Run("success passes batch through and returns result", func(t *testing.T) {
		svc := &fakeWebhookService{
			enabled: true, authed: true,
			res: &ingest.Result{Received: 1, Created: 1, Control: 2, Quarantined: 3},
		}
		h := NewHandler(nil, nil, nil).WithWebhook(svc)
		req := httptest.NewRequest(http.MethodPost, "/v1/alerts/webhook/alertmanager", strings.NewReader(valid))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("Authorization", "Bearer secret-token-value")
		ctx := auditctx.WithSlot(req.Context())
		rec := httptest.NewRecorder()
		h.alertmanagerWebhook(rec, req.WithContext(ctx))
		if rec.Code != http.StatusOK {
			t.Fatalf("code = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		if !svc.ingested || len(svc.last.Alerts) != 1 || svc.last.Version != "4" {
			t.Fatalf("ingest input = %+v", svc.last)
		}
		var out ingest.Result
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Created != 1 {
			t.Fatalf("response = %s err=%v", rec.Body.String(), err)
		}
		ev, ok := auditmw.GetAuditEvent(ctx)
		if !ok {
			t.Fatal("successful batch did not record sanitized audit event")
		}
		if ev.Action != auditmodel.ActionAlertIngestBatch || ev.ResourceType != auditmodel.ResourceAlertIngest || ev.Status != auditmodel.StatusSuccess {
			t.Fatalf("audit event = %+v", ev)
		}
		blob, _ := json.Marshal(ev.Payload)
		if strings.Contains(string(blob), "secret-token-value") || strings.Contains(string(blob), `"alertname"`) || strings.Contains(string(blob), "hilbert-observe-a") {
			t.Fatalf("audit payload leaked payload/token: %s", blob)
		}
		for _, want := range []string{`"created":1`, `"control":2`, `"quarantined":3`} {
			if !strings.Contains(string(blob), want) {
				t.Errorf("audit payload missing %s: %s", want, blob)
			}
		}
	})
	t.Run("ingest errors map to 503 without leaking details", func(t *testing.T) {
		svc := &fakeWebhookService{enabled: true, authed: true, err: errors.New("database secret detail")}
		h := NewHandler(nil, nil, nil).WithWebhook(svc)
		rec := postWebhook(t, h, "application/json", valid)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("code = %d, want 503", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "database secret detail") {
			t.Fatalf("response leaked internal error: %s", rec.Body.String())
		}
		svc.err = errs.ErrInvalid
		rec = postWebhook(t, h, "application/json", valid)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid ingest code = %d, want 400", rec.Code)
		}
		svc.err = errs.ErrBudgetExceeded
		rec = postWebhook(t, h, "application/json", valid)
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("rate limited code = %d retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
		}
	})
}

func TestWebhookAuthLogThrottle(t *testing.T) {
	var throttle webhookAuthLog
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	if due, suppressed := throttle.observe(now); !due || suppressed != 0 {
		t.Fatalf("first observe = due:%v suppressed:%d", due, suppressed)
	}
	for i := 0; i < 3; i++ {
		if due, _ := throttle.observe(now.Add(time.Duration(i+1) * time.Second)); due {
			t.Fatal("auth failure log was not throttled inside the window")
		}
	}
	if due, suppressed := throttle.observe(now.Add(time.Minute)); !due || suppressed != 3 {
		t.Fatalf("after window = due:%v suppressed:%d", due, suppressed)
	}
}
