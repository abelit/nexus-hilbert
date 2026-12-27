// Package infrasync exposes the machine-only infrastructure snapshot API.
//
// The routes are mounted in the protected manager group behind auth.Middleware
// and authscope.Middleware. On top of that the handler refuses any caller that
// is not a machine API token (Kind "api"), so ordinary console sessions cannot
// read the sync snapshots.
package infrasync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const machineKind = "api"

// Service is the snapshot surface used by the HTTP handler.
type Service interface {
	SnapshotDevices(ctx context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error)
	SnapshotNetworkDevices(ctx context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error)
	SnapshotK8sClusters(ctx context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error)
	SnapshotK8sNodes(ctx context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error)
}

// Handler serves /v1/infra-sync/v1/* and the human-facing control routes.
type Handler struct {
	svc          Service
	config       ConfigService
	requests     RequestService
	modelChecker MappingChecker
}

// NewHandler builds the handler around the snapshot service.
func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// SetControl wires the admin settings and manual request services.
func (h *Handler) SetControl(config ConfigService, requests RequestService) {
	h.config = config
	h.requests = requests
}

// SetModelChecker wires an optional CMDB model/field mapping checker.
func (h *Handler) SetModelChecker(checker MappingChecker) {
	h.modelChecker = checker
}

// RegisterProtected attaches the snapshot routes on the protected router.
//
// Routes (machine token with scope infra-sync:read):
//
//	GET /v1/infra-sync/v1/devices
//	GET /v1/infra-sync/v1/k8s/clusters
//	GET /v1/infra-sync/v1/k8s/nodes
func (h *Handler) RegisterProtected(r chi.Router) {
	r.Get("/v1/infra-sync/v1/devices", h.snapshotDevices)
	r.Get("/v1/infra-sync/v1/network-devices", h.snapshotNetworkDevices)
	r.Get("/v1/infra-sync/v1/k8s/clusters", h.snapshotK8sClusters)
	r.Get("/v1/infra-sync/v1/k8s/nodes", h.snapshotK8sNodes)
	r.Get("/v1/infra-sync/v1/config", h.machineConfig)
	r.Post("/v1/infra-sync/v1/requests/claim", h.claimRequest)
	r.Post("/v1/infra-sync/v1/requests/{id}/result", h.completeRequest)

	r.Get("/v1/infra-sync/settings", h.getSettings)
	r.Put("/v1/infra-sync/settings", h.updateSettings)
	r.Post("/v1/infra-sync/requests", h.createRequest)
}

type snapshotFunc func(context.Context, uint64, int) (*infrasyncbiz.SnapshotPage, error)

func (h *Handler) snapshotDevices(w http.ResponseWriter, r *http.Request) {
	h.snapshot(w, r, h.svc.SnapshotDevices)
}

func (h *Handler) snapshotNetworkDevices(w http.ResponseWriter, r *http.Request) {
	h.snapshot(w, r, h.svc.SnapshotNetworkDevices)
}

func (h *Handler) snapshotK8sClusters(w http.ResponseWriter, r *http.Request) {
	h.snapshot(w, r, h.svc.SnapshotK8sClusters)
}

func (h *Handler) snapshotK8sNodes(w http.ResponseWriter, r *http.Request) {
	h.snapshot(w, r, h.svc.SnapshotK8sNodes)
}

func (h *Handler) snapshot(w http.ResponseWriter, r *http.Request, load snapshotFunc) {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != machineKind {
		writeErr(w, errs.ErrForbidden)
		return
	}
	cursor, limit, err := parseQuery(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	page, err := load(r.Context(), cursor, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if page == nil {
		writeErr(w, errors.New("infrasync: empty snapshot page"))
		return
	}
	writeJSON(w, http.StatusOK, toResponse(page))
}

func parseQuery(r *http.Request) (uint64, int, error) {
	q := r.URL.Query()
	var cursor uint64
	if raw := q.Get("cursor"); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("%w: cursor must be a non-negative integer", errs.ErrInvalid)
		}
		cursor = v
	}
	limit := infrasyncbiz.DefaultSnapshotLimit
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > infrasyncbiz.MaxSnapshotLimit {
			return 0, 0, fmt.Errorf("%w: limit must be between 1 and %d", errs.ErrInvalid, infrasyncbiz.MaxSnapshotLimit)
		}
		limit = v
	}
	return cursor, limit, nil
}

type snapshotResponse struct {
	Entity     string                 `json:"entity"`
	SnapshotAt string                 `json:"snapshot_at"`
	Items      []snapshotItemResponse `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
	Total      int64                  `json:"total"`
}

type snapshotItemResponse struct {
	SourceID   string            `json:"source_id"`
	Revision   string            `json:"revision"`
	ObservedAt string            `json:"observed_at"`
	Deleted    bool              `json:"deleted"`
	DeletedAt  string            `json:"deleted_at,omitempty"`
	Values     map[string]any    `json:"values"`
	References map[string]string `json:"references,omitempty"`
}

func toResponse(page *infrasyncbiz.SnapshotPage) snapshotResponse {
	items := make([]snapshotItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		values := item.Values
		if values == nil {
			values = map[string]any{}
		}
		dto := snapshotItemResponse{
			SourceID:   item.SourceID,
			Revision:   item.Revision,
			ObservedAt: formatTime(item.ObservedAt),
			Deleted:    item.Deleted,
			Values:     values,
			References: item.References,
		}
		if item.Deleted && item.DeletedAt != nil {
			dto.DeletedAt = formatTime(*item.DeletedAt)
		}
		items = append(items, dto)
	}
	return snapshotResponse{
		Entity:     page.Entity,
		SnapshotAt: formatTime(page.SnapshotAt),
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	}
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if body == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, err error) {
	status := errs.HTTPStatus(err)
	message := err.Error()
	if status == http.StatusInternalServerError {
		// Do not leak storage or internal error details to machine callers.
		message = "internal server error"
	}
	writeJSON(w, status, errorBody{Error: message, Code: errCode(err)})
}

func errCode(err error) string {
	switch {
	case errors.Is(err, errs.ErrInvalid):
		return "invalid"
	case errors.Is(err, errs.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, errs.ErrForbidden):
		return "forbidden"
	case errors.Is(err, errs.ErrNotFound):
		return "not_found"
	case errors.Is(err, errs.ErrConflict):
		return "conflict"
	default:
		return "internal"
	}
}
