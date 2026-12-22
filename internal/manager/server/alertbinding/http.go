// Package alertbinding exposes the Alertmanager -> Yida form binding
// configuration over HTTP. Configuration routes are admin-only; mutations
// write an audit event keyed by the binding key (and version for
// publish/rollback). The sync route is machine-scoped, authenticated by an API
// token carrying the alert-bindings:read scope rather than an admin session.
package alertbinding

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	bizaudit "github.com/abelit/nexus-hilbert/internal/manager/biz/audit"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

const (
	maxBodyBytes         = 1 << 20
	capabilitiesCacheTTL = 60 * time.Second
)

type Handler struct {
	svc *svc.Service
	log *slog.Logger

	capMu     sync.Mutex
	capRaw    json.RawMessage
	capExpiry time.Time
	capTTL    time.Duration
	now       func() time.Time
}

func NewHandler(s *svc.Service, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: s, log: log, capTTL: capabilitiesCacheTTL, now: time.Now}
}

// SetCapabilitiesClock overrides the clock used by the capabilities cache.
// Tests use it to advance past the 60-second TTL without sleeping.
func (h *Handler) SetCapabilitiesClock(now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	h.capMu.Lock()
	h.now = now
	h.capMu.Unlock()
}

// Register attaches the admin configuration routes and the machine sync route.
// Static preview/capabilities/sync routes are registered before /{key} so chi
// never shadows them with the key wildcard:
//
//	GET    /v1/alert-bindings                      (admin)
//	POST   /v1/alert-bindings                      (admin)
//	POST   /v1/alert-bindings/preview              (admin)
//	GET    /v1/alert-bindings/capabilities         (admin)
//	GET    /v1/alert-bindings/sample-sources       (admin)
//	POST   /v1/alert-bindings/sample-payload       (admin)
//	GET    /v1/alert-bindings/forms/{form_uuid}/fields (admin)
//	GET    /v1/alert-bindings/sync                 (machine scope alert-bindings:read)
//	GET    /v1/alert-bindings/{key}                (admin)
//	PUT    /v1/alert-bindings/{key}                (admin)
//	DELETE /v1/alert-bindings/{key}                (admin)
//	POST   /v1/alert-bindings/{key}/publish        (admin)
//	POST   /v1/alert-bindings/{key}/test-send      (admin)
//	GET    /v1/alert-bindings/{key}/versions       (admin)
//	GET    /v1/alert-bindings/{key}/versions/{version} (admin)
//	POST   /v1/alert-bindings/{key}/rollback       (admin)
func (h *Handler) Register(r chi.Router) {
	r.Get("/v1/alert-bindings", h.list)
	r.Post("/v1/alert-bindings", h.create)
	r.Post("/v1/alert-bindings/preview", h.preview)
	r.Get("/v1/alert-bindings/capabilities", h.capabilities)
	r.Get("/v1/alert-bindings/sample-sources", h.sampleSources)
	r.Post("/v1/alert-bindings/sample-payload", h.samplePayload)
	r.Get("/v1/alert-bindings/forms/{form_uuid}/fields", h.formFields)
	r.Get("/v1/alert-bindings/sync", h.syncBindings)
	r.Get("/v1/alert-bindings/{key}", h.get)
	r.Put("/v1/alert-bindings/{key}", h.update)
	r.Delete("/v1/alert-bindings/{key}", h.delete)
	r.Post("/v1/alert-bindings/{key}/publish", h.publish)
	r.Post("/v1/alert-bindings/{key}/test-send", h.testSend)
	r.Get("/v1/alert-bindings/{key}/versions", h.listVersions)
	r.Get("/v1/alert-bindings/{key}/versions/{version}", h.getVersion)
	r.Post("/v1/alert-bindings/{key}/rollback", h.rollback)
}

type createRequest struct {
	Key      string          `json:"key"`
	Name     string          `json:"name"`
	Enabled  bool            `json:"enabled"`
	Priority int             `json:"priority"`
	Draft    json.RawMessage `json:"draft"`
}

type updateRequest struct {
	Name     *string         `json:"name"`
	Enabled  *bool           `json:"enabled"`
	Priority *int            `json:"priority"`
	Draft    json.RawMessage `json:"draft"`
}

type rollbackRequest struct {
	Version int `json:"version"`
}

type previewRequest struct {
	Binding json.RawMessage `json:"binding"`
	Payload json.RawMessage `json:"payload"`
}

type samplePayloadRequest struct {
	Source       string `json:"source"`
	ConnectionID uint64 `json:"connection_id"`
	Receiver     string `json:"receiver"`
}

type testSendRequest struct {
	Payload json.RawMessage `json:"payload"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	views, err := h.svc.List(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": views, "total": len(views)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	detail, err := h.svc.Get(r.Context(), key)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in createRequest
	if !decode(w, r, &in) {
		return
	}
	view, err := h.svc.Create(r.Context(), biz.CreateInput{
		Key:      in.Key,
		Name:     in.Name,
		Enabled:  in.Enabled,
		Priority: in.Priority,
		Draft:    in.Draft,
	}, caller.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingCreate, view.Key, view.Name, map[string]any{
		"key":            view.Key,
		"enabled":        view.Enabled,
		"priority":       view.Priority,
		"active_version": view.ActiveVersion,
	})
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	var in updateRequest
	if !decode(w, r, &in) {
		return
	}
	view, err := h.svc.Update(r.Context(), key, biz.UpdateInput{
		Name:     in.Name,
		Enabled:  in.Enabled,
		Priority: in.Priority,
		Draft:    in.Draft,
	}, caller.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingUpdate, view.Key, view.Name, map[string]any{
		"key":            view.Key,
		"enabled":        view.Enabled,
		"priority":       view.Priority,
		"active_version": view.ActiveVersion,
	})
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), key); err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingDelete, key, key, map[string]any{"key": key})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	version, err := h.svc.Publish(r.Context(), key, caller.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingPublish, key, key, map[string]any{
		"key":     key,
		"version": version,
	})
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "version": version})
}

// testSend forwards the current sample payload through the published binding
// to create a real, marked Yida test instance via Morse.
func (h *Handler) testSend(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	var in testSendRequest
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.TestSend(r.Context(), key, in.Payload)
	if err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingTestSend, key, key, map[string]any{
		"key":             key,
		"binding_version": out.BindingVersion,
		"result_count":    len(out.Results),
		"operator_id":     caller.UserID,
	})
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) listVersions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	versions, err := h.svc.ListVersions(r.Context(), key)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": versions, "total": len(versions)})
}

func (h *Handler) getVersion(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	version, ok := versionParam(w, r)
	if !ok {
		return
	}
	view, err := h.svc.GetVersion(r.Context(), key, version)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) rollback(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, ok := keyParam(w, r)
	if !ok {
		return
	}
	var in rollbackRequest
	if !decode(w, r, &in) {
		return
	}
	if in.Version <= 0 {
		writeErr(w, errors.Join(errs.ErrInvalid, errors.New("version must be a positive integer")))
		return
	}
	if err := h.svc.Rollback(r.Context(), key, in.Version, caller.UserID); err != nil {
		writeErr(w, err)
		return
	}
	h.auditMutation(r, auditmodel.ActionAlertBindingRollback, key, key, map[string]any{
		"key":     key,
		"version": in.Version,
	})
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "active_version": in.Version})
}

// preview forwards a draft definition and sample Alertmanager payload to
// Morse. It never writes the store. Morse 400 field errors pass through; other
// upstream failures become 502, missing connection 409, and timeouts 504.
func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in previewRequest
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Preview(r.Context(), in.Binding, in.Payload)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeRawJSON(w, http.StatusOK, out)
}

// sampleSources lists configured live sources for the editor's sample payload
// picker (platform/external Prometheus and optional Alertmanager).
func (h *Handler) sampleSources(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	sources, err := h.svc.SampleSources(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": sources, "total": len(sources)})
}

// samplePayload fetches alerts from one configured source (active
// Prometheus/Alertmanager alerts or the latest stored alerts from Morse) and
// converts them to an Alertmanager webhook-shaped payload for the editor and
// preview.
func (h *Handler) samplePayload(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in samplePayloadRequest
	if !decode(w, r, &in) {
		return
	}
	result, err := h.svc.FetchSamplePayload(r.Context(), biz.FetchSamplePayloadInput{
		Source:       in.Source,
		ConnectionID: in.ConnectionID,
		Receiver:     in.Receiver,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// formFields proxies selectable Yida form fields from the dingtalk service.
func (h *Handler) formFields(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	formUUID := chi.URLParam(r, "form_uuid")
	raw, err := h.svc.FormFields(r.Context(), formUUID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeRawJSON(w, http.StatusOK, raw)
}

// capabilities proxies Morse binding capabilities. Successful responses are
// cached in-process for 60 seconds; if a refresh fails, the last cached value
// is served instead of surfacing a transient Morse outage.
func (h *Handler) capabilities(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if cached, ok := h.cachedCapabilities(); ok {
		writeRawJSON(w, http.StatusOK, cached)
		return
	}
	raw, err := h.svc.Capabilities(r.Context())
	if err != nil {
		if stale, ok := h.staleCapabilities(); ok {
			writeRawJSON(w, http.StatusOK, stale)
			return
		}
		writeErr(w, err)
		return
	}
	h.storeCapabilities(raw)
	writeRawJSON(w, http.StatusOK, raw)
}

func (h *Handler) cachedCapabilities() (json.RawMessage, bool) {
	h.capMu.Lock()
	defer h.capMu.Unlock()
	if len(h.capRaw) == 0 || h.now == nil {
		return nil, false
	}
	if !h.now().Before(h.capExpiry) {
		return nil, false
	}
	return append(json.RawMessage(nil), h.capRaw...), true
}

func (h *Handler) staleCapabilities() (json.RawMessage, bool) {
	h.capMu.Lock()
	defer h.capMu.Unlock()
	if len(h.capRaw) == 0 {
		return nil, false
	}
	return append(json.RawMessage(nil), h.capRaw...), true
}

func (h *Handler) storeCapabilities(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	h.capMu.Lock()
	defer h.capMu.Unlock()
	if h.now == nil {
		h.now = time.Now
	}
	ttl := h.capTTL
	if ttl <= 0 {
		ttl = capabilitiesCacheTTL
	}
	h.capRaw = append(json.RawMessage(nil), raw...)
	h.capExpiry = h.now().Add(ttl)
}

// syncBindings serves the machine-readable full snapshot of published
// bindings. It is not an admin route: callers must present a verified API
// token (Kind "api") carrying the alert-bindings:read scope.
func (h *Handler) syncBindings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: "method not allowed", Code: "method-not-allowed"})
		return
	}
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != "api" || !slices.Contains(claims.Scopes, "alert-bindings:read") {
		writeErr(w, errs.ErrForbidden)
		return
	}
	snapshot, err := h.svc.Sync(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	// Marshal before setting ETag or writing headers so a malformed stored
	// definition surfaces as a 500 error envelope rather than a 200 with an
	// empty or partial body.
	payload, err := marshalJSON(snapshot)
	if err != nil {
		writeErr(w, err)
		return
	}
	etag := `"` + strconv.FormatInt(snapshot.Revision, 10) + `"`
	w.Header().Set("ETag", etag)
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSONPayload(w, http.StatusOK, payload)
}

func ifNoneMatchMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func requireAdmin(w http.ResponseWriter, r *http.Request) (tenantctx.Tenant, bool) {
	tenant, ok := tenantctx.From(r.Context())
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return tenantctx.Tenant{}, false
	}
	if !(tenant.IsSuperuser || tenant.Role == "admin") {
		writeErr(w, errs.ErrForbidden)
		return tenantctx.Tenant{}, false
	}
	return tenant, true
}

func keyParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := chi.URLParam(r, "key")
	if strings.TrimSpace(key) == "" {
		writeErr(w, errors.Join(errs.ErrInvalid, errors.New("binding key is required")))
		return "", false
	}
	return key, true
}

func versionParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	version, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || version <= 0 {
		writeErr(w, errors.Join(errs.ErrInvalid, errors.New("version must be a positive integer")))
		return 0, false
	}
	return version, true
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	if err := decoder.Decode(target); err != nil {
		writeErr(w, errors.Join(errs.ErrInvalid, err))
		return false
	}
	return true
}

func (h *Handler) auditMutation(r *http.Request, action, key, name string, payload map[string]any) {
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action:       action,
		ResourceType: auditmodel.ResourceAlertBinding,
		ResourceID:   key,
		ResourceName: name,
		Status:       auditmodel.StatusSuccess,
		Payload:      payload,
	})
}

type errorBody struct {
	Error  string             `json:"error"`
	Code   string             `json:"code"`
	Errors []model.FieldError `json:"errors,omitempty"`
}

func marshalJSON(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	return json.Marshal(body)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	payload, err := marshalJSON(body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSONPayload(w, status, payload)
}

func writeJSONPayload(w http.ResponseWriter, status int, payload []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if len(payload) == 0 {
		return
	}
	payload = append(payload, '\n')
	_, _ = w.Write(payload)
}

// writeRawJSON writes an already-marshaled body byte-for-byte. Proxy routes
// use it so Morse responses (and passed-through 400 field errors) keep their
// exact upstream encoding.
func writeRawJSON(w http.ResponseWriter, status int, payload []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if len(payload) == 0 {
		return
	}
	_, _ = w.Write(payload)
}

func writeErr(w http.ResponseWriter, err error) {
	status := errs.HTTPStatus(err)
	code := errCode(err)
	body := errorBody{Error: err.Error(), Code: code}
	var verr *model.ValidationError
	if errors.As(err, &verr) {
		status = http.StatusBadRequest
		code = "invalid"
		body = errorBody{Error: err.Error(), Code: code, Errors: verr.Errors}
	}
	var upErr *biz.MorseUpstreamError
	switch {
	case errors.As(err, &upErr) && upErr.StatusCode == http.StatusBadRequest:
		if len(upErr.Body) > 0 {
			writeRawJSON(w, http.StatusBadRequest, upErr.Body)
			return
		}
		status = http.StatusBadRequest
		code = "morse_preview_invalid"
		body = errorBody{Error: upErr.Error(), Code: code}
	case errors.As(err, &upErr):
		status = http.StatusBadGateway
		code = "morse_upstream_error"
		body = errorBody{Error: upErr.Error(), Code: code}
	case errors.Is(err, biz.ErrMorseNotConfigured):
		status = http.StatusConflict
		code = "morse_connection_not_configured"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrMorseTimeout):
		status = http.StatusGatewayTimeout
		code = "morse_timeout"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrMorsePreviewInvalid):
		status = http.StatusBadRequest
		code = "morse_preview_invalid"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrMorseCredential):
		status = http.StatusBadGateway
		code = "morse_credential_undecryptable"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrMorseUpstream):
		status = http.StatusBadGateway
		code = "morse_upstream_error"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrYidaFormsNotConfigured):
		status = http.StatusConflict
		code = "yida_forms_not_configured"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrYidaFormsTimeout):
		status = http.StatusGatewayTimeout
		code = "yida_forms_timeout"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrYidaFormsUpstream):
		status = http.StatusBadGateway
		code = "yida_forms_upstream_error"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrSampleSourceNotConfigured):
		status = http.StatusConflict
		code = "sample_source_not_configured"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrSampleSourceTimeout):
		status = http.StatusGatewayTimeout
		code = "sample_source_timeout"
		body = errorBody{Error: err.Error(), Code: code}
	case errors.Is(err, biz.ErrSampleSourceUpstream):
		status = http.StatusBadGateway
		code = "sample_source_upstream_error"
		body = errorBody{Error: err.Error(), Code: code}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func errCode(err error) string {
	switch {
	case errors.Is(err, errs.ErrNotFound):
		return "not-found"
	case errors.Is(err, errs.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, errs.ErrForbidden):
		return "forbidden"
	case errors.Is(err, errs.ErrConflict):
		return "conflict"
	case errors.Is(err, errs.ErrInvalid):
		return "invalid"
	default:
		return "internal"
	}
}
