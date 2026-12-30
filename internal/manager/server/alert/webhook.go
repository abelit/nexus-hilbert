package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	bizaudit "github.com/abelit/nexus-hilbert/internal/manager/biz/audit"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

const (
	maxWebhookBodyBytes = 1 << 20
	maxWebhookAlerts    = 500
	webhookAuthLogEvery = time.Minute
)

// WebhookService is the narrow ingest seam for the public Alertmanager v4
// receiver. Implemented by service/alert.IngestWebhookService.
type WebhookService interface {
	Enabled() bool
	Authorize(authorization string) bool
	Ingest(ctx context.Context, in svc.IngestWebhookInput) (*ingest.Result, error)
}

// WithWebhook wires the Alertmanager webhook receiver. nil keeps the route
// registered but disabled (404).
func (h *Handler) WithWebhook(webhook WebhookService) *Handler {
	h.webhook = webhook
	return h
}

// RegisterWebhook mounts the public machine-authenticated webhook outside the
// user JWT group. The handler performs its own bearer authentication.
func (h *Handler) RegisterWebhook(r chi.Router) {
	r.Post("/v1/alerts/webhook/alertmanager", h.alertmanagerWebhook)
}

type webhookAuthLog struct {
	mu         sync.Mutex
	last       time.Time
	suppressed uint64
}

// observe reports whether a log line is due and how many failures were
// suppressed since the previous line.
func (l *webhookAuthLog) observe(now time.Time) (bool, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last.IsZero() || now.Sub(l.last) >= webhookAuthLogEvery {
		suppressed := l.suppressed
		l.suppressed = 0
		l.last = now
		return true, suppressed
	}
	l.suppressed++
	return false, 0
}

func (h *Handler) logWebhookAuthFailure() {
	if h == nil {
		return
	}
	now := time.Now()
	if log, suppressed := h.webhookAuthLog.observe(now); log {
		slog.Warn("alertmanager webhook authentication failed",
			slog.String("route", "/v1/alerts/webhook/alertmanager"),
			slog.Uint64("suppressed_since_last", suppressed))
	}
}

type webhookEnvelope struct {
	Version            string             `json:"version"`
	GroupKey           string             `json:"groupKey"`
	TruncatedAlerts    int                `json:"truncatedAlerts"`
	Status             string             `json:"status"`
	Receiver           string             `json:"receiver"`
	GroupLabels        map[string]string  `json:"groupLabels"`
	CommonLabels       map[string]string  `json:"commonLabels"`
	CommonAnnotations  map[string]string  `json:"commonAnnotations"`
	ExternalURL        string             `json:"externalURL"`
	NotificationReason string             `json:"notification_reason"`
	RouteLabels        map[string]string  `json:"routeLabels"`
	Alerts             *[]json.RawMessage `json:"alerts"`
}

func (h *Handler) alertmanagerWebhook(w http.ResponseWriter, r *http.Request) {
	outcome := "unavailable"
	defer func() { prom.IncAlertmanagerWebhookRequest(outcome) }()

	if h.webhook == nil || !h.webhook.Enabled() {
		outcome = "disabled"
		writeErr(w, errs.ErrNotFound)
		return
	}
	if !h.webhook.Authorize(r.Header.Get("Authorization")) {
		outcome = "unauthorized"
		prom.IncAlertmanagerWebhookAuthFailure()
		h.logWebhookAuthFailure()
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		outcome = "unsupported_media_type"
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{Error: "unsupported media type", Code: "unsupported_media_type"})
		return
	}
	if r.ContentLength > maxWebhookBodyBytes {
		outcome = "too_large"
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "request body too large", Code: "payload_too_large"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes+1))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) || len(body) > maxWebhookBodyBytes {
			outcome = "too_large"
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "request body too large", Code: "payload_too_large"})
			return
		}
		outcome = "invalid"
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid request body", Code: "invalid_argument"})
		return
	}
	if len(body) > maxWebhookBodyBytes {
		outcome = "too_large"
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "request body too large", Code: "payload_too_large"})
		return
	}
	var env webhookEnvelope
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		outcome = "invalid"
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid JSON envelope", Code: "invalid_argument"})
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		outcome = "invalid"
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid JSON envelope", Code: "invalid_argument"})
		return
	}
	if env.Version != "4" || env.TruncatedAlerts < 0 || env.Alerts == nil {
		outcome = "invalid"
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid Alertmanager envelope", Code: "invalid_argument"})
		return
	}
	if env.Status != "" && env.Status != "firing" && env.Status != "resolved" {
		outcome = "invalid"
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid Alertmanager envelope", Code: "invalid_argument"})
		return
	}
	if len(*env.Alerts) > maxWebhookAlerts {
		outcome = "too_large"
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "too many alerts in one batch", Code: "payload_too_large"})
		return
	}
	res, err := h.webhook.Ingest(r.Context(), svc.IngestWebhookInput{
		Authorization:   r.Header.Get("Authorization"),
		Version:         env.Version,
		TruncatedAlerts: env.TruncatedAlerts,
		Status:          env.Status,
		Alerts:          *env.Alerts,
	})
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrUnauthorized):
			outcome = "unauthorized"
			prom.IncAlertmanagerWebhookAuthFailure()
			h.logWebhookAuthFailure()
			writeErr(w, errs.ErrUnauthorized)
		case errors.Is(err, errs.ErrNotFound):
			outcome = "disabled"
			writeErr(w, errs.ErrNotFound)
		case errors.Is(err, errs.ErrInvalid):
			outcome = "invalid"
			writeJSON(w, http.StatusBadRequest, errorBody{Error: "invalid Alertmanager envelope", Code: "invalid_argument"})
		case errors.Is(err, errs.ErrBudgetExceeded):
			outcome = "rate_limited"
			w.Header().Set("Retry-After", "1")
			writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "service unavailable", Code: "service_unavailable"})
		default:
			slog.Error("alertmanager webhook ingest failed", slog.String("error", err.Error()))
			w.Header().Set("Retry-After", "1")
			writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: "service unavailable", Code: "service_unavailable"})
		}
		return
	}
	outcome = "accepted"
	if res != nil {
		prom.AddAlertmanagerWebhookAlerts("created", res.Created)
		prom.AddAlertmanagerWebhookAlerts("reopened", res.Reopened)
		prom.AddAlertmanagerWebhookAlerts("resolved", res.Resolved)
		prom.AddAlertmanagerWebhookAlerts("duplicate", res.Duplicate)
		prom.AddAlertmanagerWebhookAlerts("stale", res.Stale)
		prom.AddAlertmanagerWebhookAlerts("control", res.Control)
		prom.AddAlertmanagerWebhookAlerts("quarantined", res.Quarantined)
		auditmw.SetAuditEvent(r, bizaudit.Event{
			Action:       auditmodel.ActionAlertIngestBatch,
			ResourceType: auditmodel.ResourceAlertIngest,
			ResourceID:   "alertmanager",
			ResourceName: "Alertmanager webhook batch",
			Status:       auditmodel.StatusSuccess,
			Payload: map[string]any{
				"version":          env.Version,
				"status":           env.Status,
				"truncated_alerts": env.TruncatedAlerts,
				"received":         res.Received,
				"created":          res.Created,
				"reopened":         res.Reopened,
				"resolved":         res.Resolved,
				"duplicate":        res.Duplicate,
				"stale":            res.Stale,
				"control":          res.Control,
				"quarantined":      res.Quarantined,
			},
		})
	}
	writeJSON(w, http.StatusOK, res)
}
