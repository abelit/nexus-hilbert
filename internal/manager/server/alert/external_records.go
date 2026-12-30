package alert

import (
	"context"
	"net/http"

	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ExternalRecord is one sanitized upstream record candidate for an episode.
// Raw labels/annotations and message bodies are never returned here.
type ExternalRecord struct {
	ID          string `json:"id,omitempty"`
	AlertName   string `json:"alert_name,omitempty"`
	Status      string `json:"status,omitempty"`
	StartsAt    string `json:"starts_at,omitempty"`
	EndsAt      string `json:"ends_at,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Match       string `json:"match"`
	MatchReason string `json:"match_reason,omitempty"`
	LabelDigest string `json:"label_digest,omitempty"`
}

// ExternalRecordsResult reports whether upstream records can be matched to
// this episode exactly. Coverage is "partial" when upstream paging did not
// return every candidate.
type ExternalRecordsResult struct {
	EpisodeID uint64           `json:"episode_id"`
	Status    string           `json:"status"`
	Coverage  string           `json:"coverage,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Records   []ExternalRecord `json:"records"`
}

// ExternalRecordsReader resolves external read-only records for one episode.
// Implementations must apply the caller's authorization before querying.
type ExternalRecordsReader interface {
	ListEpisodeExternalRecords(ctx context.Context, caller svc.Caller, episodeID uint64) (*ExternalRecordsResult, error)
}

func (h *Handler) WithExternalRecords(reader ExternalRecordsReader) *Handler {
	h.externalRecords = reader
	return h
}

func (h *Handler) listEpisodeExternalRecords(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	if h.externalRecords == nil {
		writeJSON(w, http.StatusOK, &ExternalRecordsResult{
			EpisodeID: id, Status: "not_configured", Reason: "external_records_reader_not_wired",
			Records: []ExternalRecord{},
		})
		return
	}
	result, err := h.externalRecords.ListEpisodeExternalRecords(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if result == nil {
		result = &ExternalRecordsResult{EpisodeID: id, Status: "not_configured", Records: []ExternalRecord{}}
	}
	if result.Records == nil {
		result.Records = []ExternalRecord{}
	}
	writeJSON(w, http.StatusOK, result)
}
