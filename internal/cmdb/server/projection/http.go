// Package projection builds the HTTP route for RFC-012 machine projection
// batches. It is mounted inside the protected CMDB group and accepts only
// machine tokens (Kind "api"); ordinary console sessions are refused.
package projection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// maxBatchBody bounds one projection batch. It is far larger than an ordinary
// write because one request may carry up to MaxProjectionBatchItems entities,
// and it is still bounded so a body cannot grow allocations without limit.
const maxBatchBody = 4 << 20

// Service is the projection use case the handler depends on. The consumer
// declares the interface so handler tests can substitute a fake.
type Service interface {
	ApplyProjectionBatch(context.Context, cibiz.ProjectionBatchRequest) (*cibiz.ProjectionBatchResult, error)
}

var _ Service = (*cibiz.Usecase)(nil)

// Handler exposes the machine projection route under /v1/cmdb.
type Handler struct {
	uc Service
}

// NewHandler builds the handler around the projection use case.
func NewHandler(uc Service) *Handler { return &Handler{uc: uc} }

// Register attaches the projection routes.
//
// Routes:
//
//	POST /v1/cmdb/projection/v1/batches (machine token, kind "api") — apply or replay a batch
//
// Request: a JSON object with batch_id, source_system, optional source_revision,
// RFC3339 observed_at, dry_run, and items[] of
// {item_key, entity_type, source_id, model, values}. Bodies are capped at 4 MiB.
// Response: 200 with the ProjectionBatchResult JSON (batch header, per-item
// status/reason/ci_id/changes, and aggregated counts). Malformed input and
// validation failures return 400, batch conflicts 409, in the CMDB
// {error, code} envelope.
//
// The route is mounted in the protected CMDB group: auth.Middleware verifies
// the JWT and authscope.Middleware enforces the machine catalog and scopes.
// On top of that the handler refuses any caller that is not a machine token,
// so an ordinary user session cannot drive projection writes.
func (h *Handler) Register(r chi.Router) {
	r.Post("/v1/cmdb/projection/v1/batches", h.applyBatch)
}

// batchRequest is the wire shape of one projection batch submission.
type batchRequest struct {
	BatchID        string        `json:"batch_id"`
	SourceSystem   string        `json:"source_system"`
	SourceRevision string        `json:"source_revision"`
	ObservedAt     string        `json:"observed_at"`
	DryRun         bool          `json:"dry_run"`
	Items          []itemRequest `json:"items"`
}

// itemRequest is one entity in a projection batch on the wire.
type itemRequest struct {
	ItemKey    string         `json:"item_key"`
	EntityType string         `json:"entity_type"`
	SourceID   string         `json:"source_id"`
	Model      string         `json:"model"`
	Values     map[string]any `json:"values"`
}

func (h *Handler) applyBatch(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != "api" {
		writeErr(w, errs.ErrForbidden)
		return
	}

	req, err := decodeBatch(w, r)
	if err != nil {
		writeErr(w, err)
		return
	}
	observedAt, err := parseObservedAt(req.ObservedAt)
	if err != nil {
		writeErr(w, err)
		return
	}

	actor := claims.TokenID
	if actor == "" {
		actor = claims.Email
	}
	items := make([]cibiz.ProjectionItemRequest, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, cibiz.ProjectionItemRequest{
			ItemKey:    item.ItemKey,
			EntityType: item.EntityType,
			SourceID:   item.SourceID,
			ModelRef:   item.Model,
			Values:     item.Values,
		})
	}

	res, err := h.uc.ApplyProjectionBatch(r.Context(), cibiz.ProjectionBatchRequest{
		SourceSystem:   req.SourceSystem,
		BatchID:        req.BatchID,
		SourceRevision: req.SourceRevision,
		ObservedAt:     observedAt,
		DryRun:         req.DryRun,
		Actor:          actor,
		Items:          items,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	if res == nil {
		writeErr(w, fmt.Errorf("cmdb projection: apply batch returned no result"))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// decodeBatch reads one JSON object within the body limit. Numbers stay exact
// as json.Number so 64-bit values survive into the value layer.
func decodeBatch(w http.ResponseWriter, r *http.Request) (*batchRequest, error) {
	var req batchRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBatchBody))
	dec.UseNumber()
	if err := dec.Decode(&req); err != nil {
		return nil, fmt.Errorf("%w: malformed JSON body", errs.ErrInvalid)
	}
	// A batch is a single JSON document; trailing content is a malformed
	// request rather than something silently ignored.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid)
	}
	return &req, nil
}

// parseObservedAt parses the RFC3339 observation time and normalizes it to UTC.
func parseObservedAt(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("%w: observed_at is required", errs.ErrInvalid)
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: observed_at must be an RFC3339 timestamp", errs.ErrInvalid)
	}
	return t.UTC(), nil
}

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func writeErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	writeJSON(w, errs.HTTPStatus(err), errorBody{Error: err.Error(), Code: errCode(err)})
}

func errCode(err error) string {
	switch {
	case errors.Is(err, errs.ErrNotFound):
		return "not_found"
	case errors.Is(err, errs.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, errs.ErrForbidden):
		return "forbidden"
	case errors.Is(err, errs.ErrConflict):
		return "conflict"
	case errors.Is(err, errs.ErrInvalid):
		return "invalid"
	case errors.Is(err, errs.ErrNotWiredYet):
		return "not_wired_yet"
	}
	return "internal"
}
