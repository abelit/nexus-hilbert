package alert

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	bizaudit "github.com/abelit/nexus-hilbert/internal/manager/biz/audit"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type CaseService interface {
	ListCases(ctx context.Context, caller svc.Caller, in svc.CaseFilter) (*svc.CaseListResult, error)
	GetCase(ctx context.Context, caller svc.Caller, id uint64) (*svc.CaseDetail, error)
	ClaimCase(ctx context.Context, caller svc.Caller, id uint64, expectedVersion uint64) (*svc.CaseSummary, error)
	AdjustPriority(ctx context.Context, caller svc.Caller, id uint64, priority, reason string, expectedVersion uint64) (*svc.CaseSummary, error)
	CloseCase(ctx context.Context, caller svc.Caller, id uint64, reason string, expectedVersion uint64) (*svc.CaseSummary, error)
	ListCaseReports(ctx context.Context, caller svc.Caller, caseID uint64) ([]*svc.CaseReport, error)
	GenerateCaseReport(ctx context.Context, caller svc.Caller, caseID uint64) (*svc.CaseReport, error)
	GenerateCaseAIReport(ctx context.Context, caller svc.Caller, caseID uint64) (*svc.CaseReport, error)
	PreviewMerge(ctx context.Context, caller svc.Caller, targetID, sourceID uint64) (*svc.CaseMergePreview, error)
	MergeCases(ctx context.Context, caller svc.Caller, targetID, sourceID uint64, reason string, targetVersion, sourceVersion uint64) (*svc.CaseSummary, error)
	PreviewSplit(ctx context.Context, caller svc.Caller, caseID uint64, episodeIDs []uint64) (*svc.CaseSplitPreview, error)
	SplitCase(ctx context.Context, caller svc.Caller, caseID uint64, episodeIDs []uint64, reason string, expectedVersion uint64) (*svc.CaseSummary, error)
	BeginObservation(ctx context.Context, caller svc.Caller, id uint64, expectedVersion uint64) (*svc.CaseSummary, error)
	MarkPendingClose(ctx context.Context, caller svc.Caller, id uint64, expectedVersion uint64) (*svc.CaseSummary, error)
	GetPostmortem(ctx context.Context, caller svc.Caller, caseID uint64) (*svc.CasePostmortem, error)
	UpsertPostmortem(ctx context.Context, caller svc.Caller, caseID uint64, in svc.CasePostmortemInput) (*svc.CasePostmortem, error)
}

type casePostmortemReq struct {
	RootCauseStatus string          `json:"root_cause_status"`
	Conclusion      string          `json:"conclusion"`
	ActualImpact    string          `json:"actual_impact"`
	Actions         json.RawMessage `json:"actions"`
	Prevention      json.RawMessage `json:"prevention"`
	MergeCorrect    *bool           `json:"merge_correct"`
	AIUseful        *bool           `json:"ai_useful"`
	EvidenceGaps    string          `json:"evidence_gaps"`
}

type caseMergePreviewReq struct {
	SourceCaseID uint64 `json:"source_case_id"`
}

type caseMergeReq struct {
	SourceCaseID    uint64 `json:"source_case_id"`
	Reason          string `json:"reason"`
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
	SourceVersion   uint64 `json:"source_version,omitempty"`
}

type caseSplitPreviewReq struct {
	EpisodeIDs []uint64 `json:"episode_ids"`
}

type caseSplitReq struct {
	EpisodeIDs      []uint64 `json:"episode_ids"`
	Reason          string   `json:"reason"`
	ExpectedVersion uint64   `json:"expected_version,omitempty"`
}

type caseVersionReq struct {
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
}

func (h *Handler) WithCases(c CaseService) *Handler {
	h.cases = c
	return h
}

type caseClaimReq struct {
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
}

type casePriorityReq struct {
	Priority        string `json:"priority"`
	Reason          string `json:"reason"`
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
}

type caseCloseReq struct {
	Reason          string `json:"reason"`
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
}

func (h *Handler) listCases(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	result, err := h.cases.ListCases(r.Context(), caller, svc.CaseFilter{
		Status: r.URL.Query().Get("status"), Priority: r.URL.Query().Get("priority"),
		Page: intQuery(r, "page", 1), PageSize: intQuery(r, "page_size", 20),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) getCase(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.cases.GetCase(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) getCasePostmortem(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.GetPostmortem(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) upsertCasePostmortem(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_postmortem", func(caller svc.Caller, id uint64) (any, string, error) {
		var req casePostmortemReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.UpsertPostmortem(r.Context(), caller, id, svc.CasePostmortemInput{
			RootCauseStatus: req.RootCauseStatus, Conclusion: req.Conclusion, ActualImpact: req.ActualImpact,
			ActionsJSON: string(req.Actions), PreventionJSON: string(req.Prevention),
			MergeCorrect: req.MergeCorrect, AIUseful: req.AIUseful, EvidenceGaps: req.EvidenceGaps,
		})
		if err != nil {
			return nil, "", err
		}
		return item, item.RootCauseStatus, nil
	})
}

func (h *Handler) generateCaseAIReport(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.GenerateCaseAIReport(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_ai_report_generate", ResourceType: "alert_case", ResourceID: strconv.FormatUint(id, 10),
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusAccepted, item)
}

func (h *Handler) listCaseReports(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	items, err := h.cases.ListCaseReports(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (h *Handler) generateCaseReport(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.GenerateCaseReport(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_report_generate", ResourceType: "alert_case", ResourceID: strconv.FormatUint(id, 10),
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) mergeCasePreview(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req caseMergePreviewReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.PreviewMerge(r.Context(), caller, id, req.SourceCaseID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) mergeCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_merge", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseMergeReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.MergeCases(r.Context(), caller, id, req.SourceCaseID, req.Reason, req.ExpectedVersion, req.SourceVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Status, nil
	})
}

func (h *Handler) splitCasePreview(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req caseSplitPreviewReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.PreviewSplit(r.Context(), caller, id, req.EpisodeIDs)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) splitCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_split", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseSplitReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.SplitCase(r.Context(), caller, id, req.EpisodeIDs, req.Reason, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Status, nil
	})
}

func (h *Handler) observeCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_observe", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseVersionReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.BeginObservation(r.Context(), caller, id, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Status, nil
	})
}

func (h *Handler) pendingCloseCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_pending_close", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseVersionReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.MarkPendingClose(r.Context(), caller, id, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Status, nil
	})
}

func (h *Handler) claimCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_claim", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseClaimReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.ClaimCase(r.Context(), caller, id, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, "", nil
	})
}

func (h *Handler) priorityCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_priority", func(caller svc.Caller, id uint64) (any, string, error) {
		var req casePriorityReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.AdjustPriority(r.Context(), caller, id, req.Priority, req.Reason, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Priority, nil
	})
}

func (h *Handler) closeCase(w http.ResponseWriter, r *http.Request) {
	h.mutateCase(w, r, "alert_case_close", func(caller svc.Caller, id uint64) (any, string, error) {
		var req caseCloseReq
		if err := decodeCaseBody(r, &req); err != nil {
			return nil, "", err
		}
		item, err := h.cases.CloseCase(r.Context(), caller, id, req.Reason, req.ExpectedVersion)
		if err != nil {
			return nil, "", err
		}
		return item, item.Status, nil
	})
}

func (h *Handler) mutateCase(w http.ResponseWriter, r *http.Request, action string, fn func(svc.Caller, uint64) (any, string, error)) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.cases == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	item, resourceName, err := fn(caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: action, ResourceType: "alert_case", ResourceID: strconv.FormatUint(id, 10),
		ResourceName: resourceName, Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusOK, item)
}

func decodeCaseBody(r *http.Request, out any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(out); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errs.ErrInvalid
		}
		return errors.Join(errs.ErrInvalid, err)
	}
	return nil
}
