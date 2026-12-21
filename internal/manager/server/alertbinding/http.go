// Package alertbinding exposes the Alertmanager -> Yida form binding
// configuration over HTTP. Every route is admin-only; mutations write an
// audit event keyed by the binding key (and version for publish/rollback).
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

const maxBodyBytes = 1 << 20

type Handler struct {
	svc *svc.Service
	log *slog.Logger
}

func NewHandler(s *svc.Service, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: s, log: log}
}

// Register attaches the admin configuration routes and the machine sync route:
//
//	GET    /v1/alert-bindings                      (admin)
//	POST   /v1/alert-bindings                      (admin)
//	GET    /v1/alert-bindings/sync                 (machine scope alert-bindings:read)
//	GET    /v1/alert-bindings/{key}                (admin)
//	PUT    /v1/alert-bindings/{key}                (admin)
//	DELETE /v1/alert-bindings/{key}                (admin)
//	POST   /v1/alert-bindings/{key}/publish        (admin)
//	GET    /v1/alert-bindings/{key}/versions       (admin)
//	GET    /v1/alert-bindings/{key}/versions/{version} (admin)
//	POST   /v1/alert-bindings/{key}/rollback       (admin)
func (h *Handler) Register(r chi.Router) {
	r.Get("/v1/alert-bindings", h.list)
	r.Post("/v1/alert-bindings", h.create)
	r.Get("/v1/alert-bindings/sync", h.syncBindings)
	r.Get("/v1/alert-bindings/{key}", h.get)
	r.Put("/v1/alert-bindings/{key}", h.update)
	r.Delete("/v1/alert-bindings/{key}", h.delete)
	r.Post("/v1/alert-bindings/{key}/publish", h.publish)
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
