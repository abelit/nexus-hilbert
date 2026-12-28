package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func (h *Handler) registerImpact(r chi.Router) {
	r.Post("/v1/cmdb/impact", h.impactAnalysis)
}

// impactAnalysis runs one bounded, read-only impact traversal.
//
// Request: {start_ci_id, direction, max_depth, max_nodes, max_paths,
// only_propagating, include_structural_start, include_structural_ancestors,
// as_of, confidence_min, include_relation_types, exclude_relation_types,
// include_evidence, group_by}.
// Unknown fields are rejected so a typo cannot silently change propagation.
// Response: the ImpactResult envelope with affected CIs, explainable paths,
// explicit truncation flags, counts and optional groups/business roll-up.
func (h *Handler) impactAnalysis(w http.ResponseWriter, r *http.Request) {
	var query cibiz.ImpactQuery
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(&query); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed impact query: %v", errs.ErrInvalid, err))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeCIAction(w, r, t, query.StartCIID, cibiz.ACLActionImpact, map[string]any{"endpoint": "impact_analysis"}) {
		return
	}
	res, err := h.uc.ImpactAnalysisAuthorized(r.Context(), aclSubjectForRequest(r, t), query)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
