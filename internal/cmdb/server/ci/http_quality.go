package ci

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func (h *Handler) registerQuality(r chi.Router) {
	r.Get("/v1/cmdb/quality", h.qualityReport)
	r.Get("/v1/cmdb/quality/history", h.qualityHistory)
	r.Get("/v1/cmdb/quality/findings", h.qualityFindings)
	r.With(requireAdmin).Post("/v1/cmdb/quality/snapshots", h.recordQualitySnapshot)
}

// qualityReport returns a read-only data-quality snapshot: model/instance
// counts, classification and governance coverage, relation/identity integrity
// and lifecycle distribution. It never mutates state.
func (h *Handler) qualityReport(w http.ResponseWriter, r *http.Request) {
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeGlobalAction(w, r, t, cibiz.ACLActionRead, map[string]any{"endpoint": "quality_report"}) {
		return
	}
	report, err := h.uc.QualityReport(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// qualityHistory lists persisted trend snapshots, newest first.
func (h *Handler) qualityHistory(w http.ResponseWriter, r *http.Request) {
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeGlobalAction(w, r, t, cibiz.ACLActionRead, map[string]any{"endpoint": "quality_history"}) {
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := h.uc.QualityHistory(r.Context(), limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

// recordQualitySnapshot computes and persists one trend point. Admin-only: it
// is a governance action, not a per-request read.
func (h *Handler) recordQualitySnapshot(w http.ResponseWriter, r *http.Request) {
	view, err := h.uc.RecordQualitySnapshot(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// qualityFindings evaluates configurable quality thresholds and returns the
// breached metrics. Every threshold is a ratio in [0,1]; omitted parameters
// use DefaultQualityThresholds. It is read-only and intended for alerting and
// dashboards.
func (h *Handler) qualityFindings(w http.ResponseWriter, r *http.Request) {
	thresholds := cibiz.DefaultQualityThresholds()
	q := r.URL.Query()
	for key, dst := range map[string]*float64{
		"max_host_missing_ratio":                  &thresholds.MaxHostMissingRatio,
		"max_platform_missing_ratio":              &thresholds.MaxPlatformMissingRatio,
		"max_cluster_missing_ratio":               &thresholds.MaxClusterMissingRatio,
		"max_governance_missing_ratio":            &thresholds.MaxGovernanceMissingRatio,
		"max_service_instance_host_missing_ratio": &thresholds.MaxServiceInstanceHostMissingRatio,
		"max_relation_orphan_ratio":               &thresholds.MaxRelationOrphanRatio,
		"max_relation_missing_evidence_ratio":     &thresholds.MaxRelationMissingEvidenceRatio,
		"max_identity_stale_ratio":                &thresholds.MaxIdentityStaleRatio,
		"max_lifecycle_missing_ratio":             &thresholds.MaxLifecycleMissingRatio,
	} {
		raw := q.Get(key)
		if raw == "" {
			continue
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			writeErr(w, fmt.Errorf("%w: %s must be a number between 0 and 1", errs.ErrInvalid, key))
			return
		}
		*dst = v
	}
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeGlobalAction(w, r, t, cibiz.ACLActionRead, map[string]any{"endpoint": "quality_findings"}) {
		return
	}
	report, err := h.uc.QualityFindings(r.Context(), &thresholds)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
