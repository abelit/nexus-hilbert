package alert

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	bizaudit "github.com/abelit/nexus-hilbert/internal/manager/biz/audit"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IngestPromotionReader is the admin-only M2.5 promotion seam.
type IngestPromotionReader interface {
	PromoteShadowToActive(ctx context.Context, caller svc.Caller, domainID string) (*ingest.PromotionResult, error)
}

func (h *Handler) WithIngestPromotion(reader IngestPromotionReader) *Handler {
	h.ingestPromotion = reader
	return h
}

type promoteShadowReq struct {
	DomainID string `json:"domain_id,omitempty"`
}

func (h *Handler) promoteShadowToActive(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if h.ingestPromotion == nil {
		writeErr(w, errs.ErrNotFound)
		return
	}
	var req promoteShadowReq
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, errs.ErrInvalid)
			return
		}
	}
	result, err := h.ingestPromotion.PromoteShadowToActive(r.Context(), caller, req.DomainID)
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_ingest_promote", ResourceType: "alert_ingest", ResourceID: req.DomainID,
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusOK, result)
}
