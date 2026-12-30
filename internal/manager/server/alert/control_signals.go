package alert

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IngestControlReader is the read-only seam for GET /v1/alerts/control-signals.
// Implemented by service/alert.IngestControlService.
type IngestControlReader interface {
	ListControlSignals(ctx context.Context, caller svc.Caller, filter ingest.ControlSignalFilter) (*ingest.ControlSignalsPage, error)
}

// WithIngestControl wires the admin-only control-health and ingest-gap read
// endpoint. nil keeps the route unregistered.
func (h *Handler) WithIngestControl(reader IngestControlReader) *Handler {
	h.ingestControl = reader
	return h
}

// listControlSignals serves GET /v1/alerts/control-signals. It is read-only,
// requires an admin session (the current tree has no separate ops role), and
// returns sanitized control signals plus link health and ingest gaps.
func (h *Handler) listControlSignals(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if h.ingestControl == nil {
		writeErr(w, errs.ErrNotFound)
		return
	}
	q := r.URL.Query()
	page, err := positiveIntQuery(q.Get("page"), 1)
	if err != nil {
		writeErr(w, errs.ErrInvalid)
		return
	}
	pageSize, err := boundedPageSizeQuery(q.Get("page_size"), 20, 100)
	if err != nil {
		writeErr(w, errs.ErrInvalid)
		return
	}
	filter := ingest.ControlSignalFilter{
		OriginID:   strings.TrimSpace(q.Get("origin_id")),
		ClusterUID: strings.TrimSpace(q.Get("cluster_uid")),
		RuleName:   strings.TrimSpace(q.Get("rule")),
		Health:     strings.ToLower(strings.TrimSpace(q.Get("health"))),
		Page:       page,
		PageSize:   pageSize,
	}
	out, err := h.ingestControl.ListControlSignals(r.Context(), caller, filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func positiveIntQuery(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, errs.ErrInvalid
	}
	return n, nil
}

func boundedPageSizeQuery(raw string, def, max int) (int, error) {
	n, err := positiveIntQuery(raw, def)
	if err != nil {
		return 0, err
	}
	if n > max {
		return 0, errs.ErrInvalid
	}
	return n, nil
}
