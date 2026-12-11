package server

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/integrationtoken"
	"github.com/abelit/nexus-hilbert/internal/pkg/apiscope"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/integrationauth"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// AccessKeyDTO is the redacted view of an API access key. The secret key is
// only ever returned by create; owner, hash and audience stay server-side.
type AccessKeyDTO struct {
	PublicID   string     `json:"public_id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func accessKeyDTO(token integrationtoken.Token) AccessKeyDTO {
	return AccessKeyDTO{
		PublicID:   token.PublicID,
		Name:       token.Name,
		Scopes:     token.Scopes,
		CreatedAt:  token.CreatedAt,
		ExpiresAt:  token.ExpiresAt,
		LastUsedAt: token.LastUsedAt,
	}
}

// AccessKeyHandler serves administrator-owned AK/SK credentials for the direct
// HTTP API. Everything here is JWT-authenticated and admin-only; the exchange
// endpoint that trades an AK/SK pair for a short-lived token lives elsewhere.
type AccessKeyHandler struct{ tokens *integrationtoken.Usecase }

func NewAccessKeyHandler(tokens *integrationtoken.Usecase) *AccessKeyHandler {
	return &AccessKeyHandler{tokens: tokens}
}

func (h *AccessKeyHandler) Register(r chi.Router) {
	r.Get("/v1/iam/access-keys", h.list)
	r.Post("/v1/iam/access-keys", h.create)
	r.Put("/v1/iam/access-keys/{id}", h.update)
	r.Delete("/v1/iam/access-keys/{id}", h.remove)
}

// list handles GET /v1/iam/access-keys. Admin only. Query: limit (1-100,
// default 20) and offset. Returns the caller's API access keys, the total
// count, and the scopes a machine caller may be granted.
func (h *AccessKeyHandler) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	t, _ := tenantctx.From(r.Context())
	if !accessKeyAdmin(w, t) {
		return
	}
	limit, offset := 20, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeErr(w, errs.ErrInvalid)
			return
		}
		limit = n
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeErr(w, errs.ErrInvalid)
			return
		}
		offset = n
	}
	items, total, err := h.tokens.List(r.Context(), t.UserID, integrationauth.AudienceAPI, limit, offset)
	if err != nil {
		writeErr(w, err)
		return
	}
	out := make([]AccessKeyDTO, 0, len(items))
	for _, item := range items {
		out = append(out, accessKeyDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total, "scopes": apiscope.MachineScopes()})
}

// create handles POST /v1/iam/access-keys. Admin only. Body: name, scopes and
// an optional expires_at. Requested scopes must be machine-callable. Returns
// the redacted item plus the one-time access_key ("ak_"+public_id) and
// secret_key; neither is retrievable afterwards.
func (h *AccessKeyHandler) create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	t, _ := tenantctx.From(r.Context())
	if !accessKeyAdmin(w, t) {
		return
	}
	in, ok := decodeAccessKeyInput(w, r)
	if !ok {
		return
	}
	if !machineScopesOnly(in.Scopes) {
		writeErr(w, errs.ErrInvalid)
		return
	}
	item, secret, err := h.tokens.Create(r.Context(), t.UserID, integrationauth.AudienceAPI, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"item": accessKeyDTO(item), "access_key": "ak_" + item.PublicID, "secret_key": secret})
}

// update handles PUT /v1/iam/access-keys/{id}. Admin only. Body matches
// create. Changes name, scopes and expires_at without rotating the secret.
func (h *AccessKeyHandler) update(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	t, _ := tenantctx.From(r.Context())
	if !accessKeyAdmin(w, t) {
		return
	}
	in, ok := decodeAccessKeyInput(w, r)
	if !ok {
		return
	}
	if !machineScopesOnly(in.Scopes) {
		writeErr(w, errs.ErrInvalid)
		return
	}
	item, err := h.tokens.Update(r.Context(), t.UserID, integrationauth.AudienceAPI, chi.URLParam(r, "id"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": accessKeyDTO(item)})
}

// remove handles DELETE /v1/iam/access-keys/{id}. Admin only. Deletes only the
// caller's access key and returns 204.
func (h *AccessKeyHandler) remove(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	t, _ := tenantctx.From(r.Context())
	if !accessKeyAdmin(w, t) {
		return
	}
	if err := h.tokens.Delete(r.Context(), t.UserID, integrationauth.AudienceAPI, chi.URLParam(r, "id")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func accessKeyAdmin(w http.ResponseWriter, t tenantctx.Tenant) bool {
	if t.Role != "admin" && !t.IsSuperuser {
		writeErr(w, errs.ErrForbidden)
		return false
	}
	return true
}

func decodeAccessKeyInput(w http.ResponseWriter, r *http.Request) (integrationtoken.CreateInput, bool) {
	var in integrationtoken.CreateInput
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		writeErr(w, errs.ErrInvalid)
		return in, false
	}
	var extra json.RawMessage
	if err := d.Decode(&extra); err != io.EOF {
		writeErr(w, errs.ErrInvalid)
		return in, false
	}
	return in, true
}

// machineScopesOnly reports whether every requested scope grants at least one
// machine-callable operation. The usecase validates against the wider API
// contract; this narrows the management surface to reviewed operations.
func machineScopesOnly(scopes []string) bool {
	allowed := apiscope.MachineScopes()
	for _, scope := range scopes {
		if !slices.Contains(allowed, scope) {
			return false
		}
	}
	return true
}
