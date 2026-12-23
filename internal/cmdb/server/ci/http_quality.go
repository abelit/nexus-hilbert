package ci

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (h *Handler) registerQuality(r chi.Router) {
	r.Get("/v1/cmdb/quality", h.qualityReport)
	r.Get("/v1/cmdb/quality/history", h.qualityHistory)
	r.With(requireAdmin).Post("/v1/cmdb/quality/snapshots", h.recordQualitySnapshot)
}

// qualityReport returns a read-only data-quality snapshot: model/instance
// counts, classification and governance coverage, relation/identity integrity
// and lifecycle distribution. It never mutates state.
func (h *Handler) qualityReport(w http.ResponseWriter, r *http.Request) {
	report, err := h.uc.QualityReport(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// qualityHistory lists persisted trend snapshots, newest first.
func (h *Handler) qualityHistory(w http.ResponseWriter, r *http.Request) {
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
