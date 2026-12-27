// Package projection builds the HTTP routes for RFC-012 projection batches and
// read-only sync status lookups. Batch writes accept only machine tokens
// (Kind "api"); status lookups are read-only and available to authenticated
// console sessions and machine tokens with cmdb:read.
package projection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// maxBatchBody bounds one projection batch. It is far larger than an ordinary
// write because one request may carry up to MaxProjectionBatchItems entities,
// and it is still bounded so a body cannot grow allocations without limit.
const maxBatchBody = 4 << 20

// Service is the projection use case the handler depends on. The consumer
// declares the interface so handler tests can substitute a fake.
type Service interface {
	ApplyProjectionBatch(context.Context, cibiz.ProjectionBatchRequest) (*cibiz.ProjectionBatchResult, error)
	QueryProjectionStatuses(context.Context, string, []cibiz.ProjectionStatusQuery) ([]cibiz.ProjectionStatus, error)
	ResolveExternalIdentities(context.Context, string, []cibiz.IdentityResolveQuery) ([]cibiz.IdentityResolution, error)
	LinkExternalIdentity(context.Context, cibiz.IdentityLinkInput) (*cibiz.IdentityLinkResult, error)
}

// authorizedService is the optional RFC-013 per-item projection path. Test
// doubles that only implement Service keep the pre-ACL behavior.
type authorizedService interface {
	ApplyProjectionBatchAuthorized(context.Context, cibiz.ACLSubject, cibiz.ProjectionBatchRequest) (*cibiz.ProjectionBatchResult, error)
}

var _ Service = (*cibiz.Usecase)(nil)

// aclService is the optional RFC-013 capability of the production use case.
// Test doubles that do not implement it keep their pre-ACL behavior; the
// wired *cibiz.Usecase implements both methods.
type aclService interface {
	ACLMode() cibiz.ACLMode
	AuthorizeGlobalAction(ctx context.Context, subject cibiz.ACLSubject, action string) (*cibiz.ACLDecision, error)
	RecordAccessAudit(ctx context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error)
}

// Handler exposes the machine projection route under /v1/cmdb.
type Handler struct {
	uc Service
}

// NewHandler builds the handler around the projection use case.
func NewHandler(uc Service) *Handler { return &Handler{uc: uc} }

func projectionACLSubject(r *http.Request) cibiz.ACLSubject {
	tenant := tenantctx.ID(r.Context())
	if claims, ok := auth.ClaimsFrom(r.Context()); ok && claims != nil {
		if claims.Kind == "api" {
			return cibiz.ACLSubject{
				TokenID:  claims.TokenID,
				Scopes:   append([]string(nil), claims.Scopes...),
				TenantID: tenant,
			}
		}
		return cibiz.ACLSubject{
			UserID: model.ID(claims.UserID), Email: claims.Email, Role: claims.Role,
			IsSuperuser: claims.IsSuperuser, TenantID: tenant,
		}
	}
	if t, ok := tenantctx.From(r.Context()); ok {
		return cibiz.ACLSubject{
			UserID: model.ID(t.UserID), Email: t.Email, Role: t.Role,
			IsSuperuser: t.IsSuperuser, TenantID: tenant,
		}
	}
	return cibiz.ACLSubject{TenantID: tenant}
}

// enforceGlobalACL gates one projection/identity action on the global ACL.
// Shadow mode logs would-deny and allows; enforce mode records a best-effort
// deny audit and returns 403; errors fail closed in enforce mode.
func (h *Handler) enforceGlobalACL(w http.ResponseWriter, r *http.Request, action, endpoint string) bool {
	svc, ok := h.uc.(aclService)
	if !ok {
		return true
	}
	mode := svc.ACLMode()
	if mode == cibiz.ACLModeOff {
		return true
	}
	subject := projectionACLSubject(r)
	decision, err := svc.AuthorizeGlobalAction(r.Context(), subject, action)
	if err != nil {
		if mode == cibiz.ACLModeShadow {
			slog.Default().Warn("cmdb: projection acl shadow evaluation failed",
				slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", err))
			return true
		}
		writeErr(w, err)
		return false
	}
	if decision == nil || !decision.Allowed {
		reason := "acl_deny"
		if decision != nil && decision.Reason != "" {
			reason = decision.Reason
		}
		if mode == cibiz.ACLModeShadow {
			slog.Default().Warn("cmdb: projection acl shadow would deny",
				slog.String("action", action), slog.String("endpoint", endpoint), slog.String("reason", reason))
			return true
		}
		if _, auditErr := svc.RecordAccessAudit(r.Context(), cibiz.AccessAuditEvent{
			Action: action, ResourceType: cibiz.ACLResourceGlobal, Result: cibiz.AccessAuditResultDeny,
			ReasonCode: reason, Detail: map[string]any{"endpoint": endpoint},
		}); auditErr != nil {
			slog.Default().Warn("cmdb: projection acl denial audit failed",
				slog.String("action", action), slog.String("endpoint", endpoint), slog.Any("err", auditErr))
		}
		writeErr(w, errs.ErrForbidden)
		return false
	}
	return true
}

// Register attaches the projection routes.
//
// Routes:
//
//	POST /v1/cmdb/projection/v1/batches (machine token, kind "api") — apply or replay a batch
//	POST /v1/cmdb/projection/v1/statuses — read-only projection status lookup
//	POST /v1/cmdb/identities/resolve — deterministic source-identity resolver
//	POST /v1/cmdb/identities/link — admin link of an existing CI to an external identity
//
// Request: a JSON object with batch_id, source_system, optional source_revision,
// RFC3339 observed_at, dry_run, and items[] of
// {item_key, entity_type, source_id, model, values}. Bodies are capped at 4 MiB
// and unknown fields are rejected so a misspelled control such as dryRun cannot
// silently become dry_run=false.
// Response: 200 with {batch_id, source_system, source_revision, dry_run, items,
// counts}; each item carries item_key, entity_type, source_id, status, reason,
// ci_id and changes[] of {attr_id, old, new}. Malformed input and validation
// failures return 400, batch conflicts 409, in the CMDB {error, code} envelope.
//
// The route is mounted in the protected CMDB group: auth.Middleware verifies
// the JWT and authscope.Middleware enforces the machine catalog and scopes.
// On top of that the handler refuses any caller that is not a machine token,
// so an ordinary user session cannot drive projection writes.
func (h *Handler) Register(r chi.Router) {
	r.Post("/v1/cmdb/projection/v1/batches", h.applyBatch)
	r.Post("/v1/cmdb/projection/v1/statuses", h.queryStatuses)
	r.Post("/v1/cmdb/identities/resolve", h.resolveIdentities)
	r.Post("/v1/cmdb/identities/link", h.linkIdentity)
}

// batchRequest is the wire shape of one projection batch submission.
type batchRequest struct {
	BatchID        string        `json:"batch_id"`
	SourceSystem   string        `json:"source_system"`
	SourceRevision string        `json:"source_revision"`
	ObservedAt     string        `json:"observed_at"`
	DryRun         bool          `json:"dry_run"`
	AllowRecreate  bool          `json:"allow_recreate"`
	Items          []itemRequest `json:"items"`
}

// itemRequest is one entity in a projection batch on the wire.
type itemRequest struct {
	ItemKey    string            `json:"item_key"`
	EntityType string            `json:"entity_type"`
	SourceID   string            `json:"source_id"`
	Model      string            `json:"model"`
	Values     map[string]any    `json:"values"`
	References map[string]string `json:"references,omitempty"`
}

func (h *Handler) applyBatch(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != "api" {
		writeErr(w, errs.ErrForbidden)
		return
	}
	if !h.enforceGlobalACL(w, r, cibiz.ACLActionProjectionWrite, "projection_batch") {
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
			References: item.References,
		})
	}

	batch := cibiz.ProjectionBatchRequest{
		SourceSystem:   req.SourceSystem,
		BatchID:        req.BatchID,
		SourceRevision: req.SourceRevision,
		ObservedAt:     observedAt,
		DryRun:         req.DryRun,
		AllowRecreate:  req.AllowRecreate,
		Actor:          actor,
		Items:          items,
	}
	var res *cibiz.ProjectionBatchResult
	if authSvc, ok := h.uc.(authorizedService); ok {
		res, err = authSvc.ApplyProjectionBatchAuthorized(r.Context(), projectionACLSubject(r), batch)
	} else {
		res, err = h.uc.ApplyProjectionBatch(r.Context(), batch)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if res == nil {
		writeErr(w, fmt.Errorf("cmdb projection: apply batch returned no result"))
		return
	}
	writeJSON(w, http.StatusOK, toBatchResponse(res))
}

// batchResponse is the wire shape of a projection batch result. It mirrors
// cibiz.ProjectionBatchResult but translates Change to the public change
// summary: cibiz.Change is the ledger and persistence shape, carrying internal
// fields and Go field names that do not belong in the public machine API.
type batchResponse struct {
	BatchID        string                 `json:"batch_id"`
	SourceSystem   string                 `json:"source_system"`
	SourceRevision string                 `json:"source_revision"`
	DryRun         bool                   `json:"dry_run"`
	Items          []itemResponse         `json:"items"`
	Counts         cibiz.ProjectionCounts `json:"counts"`
}

type itemResponse struct {
	ItemKey    string           `json:"item_key"`
	EntityType string           `json:"entity_type"`
	SourceID   string           `json:"source_id"`
	Status     string           `json:"status"`
	Reason     string           `json:"reason"`
	CIID       *model.ID        `json:"ci_id"`
	Changes    []changeResponse `json:"changes"`
}

// changeResponse is the public summary of one attribute-level change: which
// attribute changed and its previous and new value. Absent values are omitted
// (a create has no old value; a clear has no new value), matching the existing
// CMDB write response.
type changeResponse struct {
	AttrID model.ID `json:"attr_id"`
	Old    any      `json:"old,omitempty"`
	New    any      `json:"new,omitempty"`
}

func toBatchResponse(res *cibiz.ProjectionBatchResult) batchResponse {
	items := make([]itemResponse, 0, len(res.Items))
	for _, item := range res.Items {
		changes := make([]changeResponse, 0, len(item.Changes))
		for _, chg := range item.Changes {
			changes = append(changes, changeResponse{AttrID: chg.AttrID, Old: chg.Old, New: chg.New})
		}
		items = append(items, itemResponse{
			ItemKey:    item.ItemKey,
			EntityType: item.EntityType,
			SourceID:   item.SourceID,
			Status:     item.Status,
			Reason:     item.Reason,
			CIID:       item.CIID,
			Changes:    changes,
		})
	}
	return batchResponse{
		BatchID:        res.BatchID,
		SourceSystem:   res.SourceSystem,
		SourceRevision: res.SourceRevision,
		DryRun:         res.DryRun,
		Items:          items,
		Counts:         res.Counts,
	}
}

// decodeBatch reads one JSON object within the body limit. Unknown fields are
// rejected so a safety-control typo such as "dryRun" cannot silently decode as
// dry_run=false and apply real writes. Numbers stay exact as json.Number so
// 64-bit values survive into the value layer.
func decodeBatch(w http.ResponseWriter, r *http.Request) (*batchRequest, error) {
	var req batchRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBatchBody))
	dec.UseNumber()
	dec.DisallowUnknownFields()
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

type statusesRequest struct {
	SourceSystem string                        `json:"source_system"`
	Items        []cibiz.ProjectionStatusQuery `json:"items"`
}

type statusItemResponse struct {
	EntityType    string  `json:"entity_type"`
	SourceID      string  `json:"source_id"`
	State         string  `json:"state"`
	CIID          *uint64 `json:"ci_id"`
	Reason        string  `json:"reason"`
	BatchID       string  `json:"batch_id"`
	IdentityState string  `json:"identity_state"`
	ObservedAt    string  `json:"observed_at,omitempty"`
	LastSeenAt    string  `json:"last_seen_at,omitempty"`
	ProjectedAt   string  `json:"projected_at,omitempty"`
}

type statusesResponse struct {
	Items []statusItemResponse `json:"items"`
}

// queryStatuses returns the external identity and latest ledger outcome for a
// batch of source entities. It never writes data.
func (h *Handler) queryStatuses(w http.ResponseWriter, r *http.Request) {
	if !h.enforceGlobalACL(w, r, cibiz.ACLActionRead, "projection_statuses") {
		return
	}
	var req statusesRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed JSON body", errs.ErrInvalid))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	statuses, err := h.uc.QueryProjectionStatuses(r.Context(), req.SourceSystem, req.Items)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]statusItemResponse, 0, len(statuses))
	for _, st := range statuses {
		item := statusItemResponse{
			EntityType: st.EntityType, SourceID: st.SourceID, State: st.State,
			Reason: st.Reason, BatchID: st.BatchID, IdentityState: st.IdentityState,
		}
		if st.CIID != nil && int64(*st.CIID) > 0 {
			id := uint64(*st.CIID)
			item.CIID = &id
		}
		if st.ObservedAt != nil {
			item.ObservedAt = st.ObservedAt.UTC().Format(time.RFC3339Nano)
		}
		if st.LastSeenAt != nil {
			item.LastSeenAt = st.LastSeenAt.UTC().Format(time.RFC3339Nano)
		}
		if st.ProjectedAt != nil {
			item.ProjectedAt = st.ProjectedAt.UTC().Format(time.RFC3339Nano)
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, statusesResponse{Items: out})
}

type resolveIdentitiesRequest struct {
	SourceSystem string                       `json:"source_system"`
	Items        []cibiz.IdentityResolveQuery `json:"items"`
}

type resolveCandidateResponse struct {
	EntityType    string  `json:"entity_type"`
	SourceID      string  `json:"source_id"`
	CIID          *uint64 `json:"ci_id,omitempty"`
	CanonicalKey  string  `json:"canonical_key,omitempty"`
	IdentityState string  `json:"identity_state,omitempty"`
	ObservedAt    string  `json:"observed_at,omitempty"`
	LastSeenAt    string  `json:"last_seen_at,omitempty"`
	StaleAt       string  `json:"stale_at,omitempty"`
}

type resolveIdentityItemResponse struct {
	SourceSystem   string                     `json:"source_system"`
	EntityType     string                     `json:"entity_type,omitempty"`
	SourceID       string                     `json:"source_id"`
	Status         string                     `json:"status"`
	Reason         string                     `json:"reason,omitempty"`
	CIID           *uint64                    `json:"ci_id,omitempty"`
	CanonicalKey   string                     `json:"canonical_key,omitempty"`
	Confidence     *float64                   `json:"confidence,omitempty"`
	EvidenceSource string                     `json:"evidence_source,omitempty"`
	IdentityState  string                     `json:"identity_state,omitempty"`
	ObservedAt     string                     `json:"observed_at,omitempty"`
	LastSeenAt     string                     `json:"last_seen_at,omitempty"`
	StaleAt        string                     `json:"stale_at,omitempty"`
	Candidates     []resolveCandidateResponse `json:"candidates,omitempty"`
}

type resolveIdentitiesResponse struct {
	Items []resolveIdentityItemResponse `json:"items"`
}

// resolveIdentities answers deterministic source-identity lookups. It is
// read-only, accepts no unknown fields, and returns matched/unmatched/
// ambiguous/stale without guessing or creating a CI.
func (h *Handler) resolveIdentities(w http.ResponseWriter, r *http.Request) {
	if !h.enforceGlobalACL(w, r, cibiz.ACLActionResolveIdentity, "identities_resolve") {
		return
	}
	var req resolveIdentitiesRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed JSON body", errs.ErrInvalid))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	results, err := h.uc.ResolveExternalIdentities(r.Context(), req.SourceSystem, req.Items)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]resolveIdentityItemResponse, 0, len(results))
	for _, res := range results {
		item := resolveIdentityItemResponse{
			SourceSystem: res.SourceSystem, EntityType: res.EntityType, SourceID: res.SourceID,
			Status: res.Status, Reason: res.Reason, CanonicalKey: res.CanonicalKey,
			Confidence: res.Confidence, EvidenceSource: res.EvidenceSource,
			IdentityState: res.IdentityState,
		}
		if res.CIID != nil && *res.CIID > 0 {
			id := uint64(*res.CIID)
			item.CIID = &id
		}
		if res.ObservedAt != nil {
			item.ObservedAt = res.ObservedAt.UTC().Format(time.RFC3339Nano)
		}
		if res.LastSeenAt != nil {
			item.LastSeenAt = res.LastSeenAt.UTC().Format(time.RFC3339Nano)
		}
		if res.StaleAt != nil {
			item.StaleAt = res.StaleAt.UTC().Format(time.RFC3339Nano)
		}
		for _, c := range res.Candidates {
			cr := resolveCandidateResponse{
				EntityType: c.EntityType, SourceID: c.SourceID, CanonicalKey: c.CanonicalKey,
				IdentityState: c.IdentityState,
			}
			if c.CIID != nil && *c.CIID > 0 {
				id := uint64(*c.CIID)
				cr.CIID = &id
			}
			if c.ObservedAt != nil {
				cr.ObservedAt = c.ObservedAt.UTC().Format(time.RFC3339Nano)
			}
			if c.LastSeenAt != nil {
				cr.LastSeenAt = c.LastSeenAt.UTC().Format(time.RFC3339Nano)
			}
			if c.StaleAt != nil {
				cr.StaleAt = c.StaleAt.UTC().Format(time.RFC3339Nano)
			}
			item.Candidates = append(item.Candidates, cr)
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, resolveIdentitiesResponse{Items: out})
}

type linkIdentityRequest struct {
	SourceSystem string `json:"source_system"`
	EntityType   string `json:"entity_type"`
	SourceID     string `json:"source_id"`
	CIID         int32  `json:"ci_id"`
	CanonicalKey string `json:"canonical_key,omitempty"`
	IdentityKind string `json:"identity_kind,omitempty"`
}

// linkIdentity is the admin-only entry for binding an existing CI to an
// external source identity (for example manager/topology_node/<node_id>).
// Machine tokens are rejected: this is an operator mapping decision, not a
// connector projection write.
func (h *Handler) linkIdentity(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != "" || (!claims.IsSuperuser && claims.Role != "admin") {
		writeErr(w, errs.ErrForbidden)
		return
	}
	if !h.enforceGlobalACL(w, r, cibiz.ACLActionLinkIdentity, "identities_link") {
		return
	}
	var req linkIdentityRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed identity link body", errs.ErrInvalid))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	res, err := h.uc.LinkExternalIdentity(r.Context(), cibiz.IdentityLinkInput{
		SourceSystem: req.SourceSystem, EntityType: req.EntityType, SourceID: req.SourceID,
		CIID: model.ID(req.CIID), CanonicalKey: req.CanonicalKey, IdentityKind: req.IdentityKind,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
