package ci

import (
	"net/http"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// GET /v1/cmdb/instances/{id}/lineage returns the visible upstream and
// downstream graph and coverage checks. Requires CI and relation read access
// and identity resolution permission for each mapping.
func (h *Handler) getInstanceLineage(w http.ResponseWriter, r *http.Request) {
	t, ok := tenantctx.From(r.Context())
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	if !h.authorizeCIAction(w, r, t, id, cibiz.ACLActionRead, map[string]any{"endpoint": "instance_lineage"}) {
		return
	}
	graph, err := h.uc.InstanceLineage(r.Context(), aclSubjectForRequest(r, t), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, graph)
}
