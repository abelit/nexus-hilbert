package alert

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	bizaudit "github.com/abelit/nexus-hilbert/internal/manager/biz/audit"
	alertmodel "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	auditmw "github.com/abelit/nexus-hilbert/internal/manager/server/middleware"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// CaseRecoveryService is the optional recovery-verification surface wired
// alongside CaseService. It is kept separate so existing minimal fakes that
// only implement CaseService remain valid.
type CaseRecoveryService interface {
	ListRecoveryPolicies(ctx context.Context, caller svc.Caller) ([]*svc.CaseRecoveryPolicy, error)
	UpsertRecoveryPolicy(ctx context.Context, caller svc.Caller, serviceKey string, in svc.CaseRecoveryPolicyInput) (*svc.CaseRecoveryPolicy, error)
	ListRecoveryChecks(ctx context.Context, caller svc.Caller, caseID uint64) ([]*svc.CaseRecoveryCheck, error)
	CreateRecoveryCheck(ctx context.Context, caller svc.Caller, caseID uint64, in svc.CaseRecoveryCheckInput) (*svc.CaseRecoveryCheck, error)
}

// CaseFeedbackService records operator feedback on report versions.
type CaseFeedbackService interface {
	SubmitCaseFeedback(ctx context.Context, caller svc.Caller, caseID uint64, in svc.CaseReportFeedbackInput) (*svc.CaseReportFeedback, error)
	ListCaseFeedbacks(ctx context.Context, caller svc.Caller, caseID, reportID uint64, limit int) ([]*svc.CaseReportFeedback, error)
}

type CaseService interface {
	ListCases(ctx context.Context, caller svc.Caller, in svc.CaseFilter) (*svc.CaseListResult, error)
	GetCase(ctx context.Context, caller svc.Caller, id uint64) (*svc.CaseDetail, error)
	ClaimCase(ctx context.Context, caller svc.Caller, id uint64, expectedVersion uint64) (*svc.CaseSummary, error)
	AdjustPriority(ctx context.Context, caller svc.Caller, id uint64, priority, reason string, expectedVersion uint64) (*svc.CaseSummary, error)
	EvaluatePriority(ctx context.Context, caller svc.Caller, id uint64, in svc.CasePriorityEvidence) (*svc.CasePriorityEvaluation, error)
	CloseCase(ctx context.Context, caller svc.Caller, id uint64, reason string, expectedVersion uint64) (*svc.CaseSummary, error)
	ListCaseReports(ctx context.Context, caller svc.Caller, caseID uint64) ([]*svc.CaseReport, error)
	ReadCaseReportEvidence(ctx context.Context, caller svc.Caller, caseID, reportID uint64, sourceID string) (*alertmodel.EvidenceDetail, error)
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
	if recovery, ok := c.(CaseRecoveryService); ok {
		h.caseRecovery = recovery
	}
	if feedback, ok := c.(CaseFeedbackService); ok {
		h.caseFeedback = feedback
	}
	return h
}

type caseRecoveryPolicyReq struct {
	DomainID                   string   `json:"domain_id,omitempty"`
	PolicyVersion              string   `json:"policy_version,omitempty"`
	RequireAvailabilityProbe   bool     `json:"require_availability_probe"`
	RequireCriticalTransaction bool     `json:"require_critical_transaction"`
	MaxErrorRate               *float64 `json:"max_error_rate,omitempty"`
	MaxLatencyMs               *float64 `json:"max_latency_ms,omitempty"`
	AvailabilityQuery          string   `json:"availability_query,omitempty"`
	AvailabilityMinValue       *float64 `json:"availability_min_value,omitempty"`
	ErrorRateQuery             string   `json:"error_rate_query,omitempty"`
	LatencyQuery               string   `json:"latency_query,omitempty"`
	WindowSeconds              int      `json:"window_seconds,omitempty"`
	Enabled                    *bool    `json:"enabled,omitempty"`
}

type caseRecoveryCheckReq struct {
	CheckType     string     `json:"check_type"`
	Target        string     `json:"target,omitempty"`
	Status        string     `json:"status"`
	Source        string     `json:"source,omitempty"`
	PolicyVersion string     `json:"policy_version,omitempty"`
	Summary       string     `json:"summary,omitempty"`
	EvidenceRef   string     `json:"evidence_ref,omitempty"`
	ErrorRate     *float64   `json:"error_rate,omitempty"`
	LatencyMs     *float64   `json:"latency_ms,omitempty"`
	ObservedAt    time.Time  `json:"observed_at"`
	ValidUntil    *time.Time `json:"valid_until,omitempty"`
}

func (h *Handler) listRecoveryPolicies(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.caseRecovery == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	items, err := h.caseRecovery.ListRecoveryPolicies(r.Context(), caller)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (h *Handler) upsertRecoveryPolicy(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireCaseAdmin(w, r)
	if !ok {
		return
	}
	if h.caseRecovery == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	serviceKey := strings.TrimSpace(chi.URLParam(r, "serviceKey"))
	var req caseRecoveryPolicyReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.caseRecovery.UpsertRecoveryPolicy(r.Context(), caller, serviceKey, svc.CaseRecoveryPolicyInput{
		DomainID: req.DomainID, PolicyVersion: req.PolicyVersion,
		RequireAvailabilityProbe:   req.RequireAvailabilityProbe,
		RequireCriticalTransaction: req.RequireCriticalTransaction,
		MaxErrorRate:               req.MaxErrorRate, MaxLatencyMs: req.MaxLatencyMs,
		AvailabilityQuery: req.AvailabilityQuery, AvailabilityMinValue: req.AvailabilityMinValue,
		ErrorRateQuery: req.ErrorRateQuery, LatencyQuery: req.LatencyQuery,
		WindowSeconds: req.WindowSeconds, Enabled: req.Enabled,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_recovery_policy_upsert", ResourceType: "alert_case_recovery_policy",
		ResourceID: item.DomainID + "/" + item.ServiceKey, ResourceName: item.ServiceKey,
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) listRecoveryChecks(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.caseRecovery == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	items, err := h.caseRecovery.ListRecoveryChecks(r.Context(), caller, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (h *Handler) createRecoveryCheck(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireCaseWriter(w, r)
	if !ok {
		return
	}
	if h.caseRecovery == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req caseRecoveryCheckReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.caseRecovery.CreateRecoveryCheck(r.Context(), caller, id, svc.CaseRecoveryCheckInput{
		CheckType: req.CheckType, Target: req.Target, Status: req.Status, Source: req.Source,
		PolicyVersion: req.PolicyVersion, Summary: req.Summary, EvidenceRef: req.EvidenceRef,
		ErrorRate: req.ErrorRate, LatencyMs: req.LatencyMs, ObservedAt: req.ObservedAt, ValidUntil: req.ValidUntil,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_recovery_check_create", ResourceType: "alert_case",
		ResourceID: strconv.FormatUint(id, 10), ResourceName: item.Status,
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusCreated, item)
}

type caseClaimReq struct {
	ExpectedVersion uint64 `json:"expected_version,omitempty"`
}

type casePriorityEvidenceReq struct {
	PolicyVersion                      string     `json:"policy_version"`
	BusinessConsistency                string     `json:"business_consistency"`
	ProductionTarget                   bool       `json:"production_target"`
	CoreTarget                         bool       `json:"core_target"`
	KeyProductionTarget                bool       `json:"key_production_target"`
	CoreBusinessAllPathsDown           bool       `json:"core_business_all_paths_down"`
	IndependentObservationCorroborated bool       `json:"independent_observation_corroborated"`
	CommanderConfirmed                 bool       `json:"commander_confirmed"`
	ImportantProductionInterrupted     bool       `json:"important_production_interrupted"`
	CoreServiceSevereDegradation       bool       `json:"core_service_severe_degradation"`
	ImportantServiceDegraded           bool       `json:"important_service_degraded"`
	CriticalRedundancyLost             bool       `json:"critical_redundancy_lost"`
	CriticalResourceRecentRisk         bool       `json:"critical_resource_recent_risk"`
	LowRiskVerified                    bool       `json:"low_risk_verified"`
	NoCurrentBusinessImpact            bool       `json:"no_current_business_impact"`
	SufficientHandlingWindow           bool       `json:"sufficient_handling_window"`
	ScopedLocalAnomaly                 bool       `json:"scoped_local_anomaly"`
	IsolatedTestInstance               bool       `json:"isolated_test_instance"`
	EvidenceAt                         *time.Time `json:"evidence_at,omitempty"`
	EvidenceValidUntil                 *time.Time `json:"evidence_valid_until,omitempty"`
	EvidenceRefs                       []string   `json:"evidence_refs,omitempty"`
	Reason                             string     `json:"reason,omitempty"`
	ConfirmDowngrade                   bool       `json:"confirm_downgrade,omitempty"`
	ExpectedVersion                    uint64     `json:"expected_version,omitempty"`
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
	h.mutateCase(w, r, "alert_case_postmortem", false, func(caller svc.Caller, id uint64) (any, string, error) {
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
	caller, ok := requireCaseWriter(w, r)
	if !ok {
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
	caller, ok := requireCaseWriter(w, r)
	if !ok {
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
	caller, ok := requireCaseAdmin(w, r)
	if !ok {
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
	h.mutateCase(w, r, "alert_case_merge", true, func(caller svc.Caller, id uint64) (any, string, error) {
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
	caller, ok := requireCaseAdmin(w, r)
	if !ok {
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
	h.mutateCase(w, r, "alert_case_split", true, func(caller svc.Caller, id uint64) (any, string, error) {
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
	h.mutateCase(w, r, "alert_case_observe", false, func(caller svc.Caller, id uint64) (any, string, error) {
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
	h.mutateCase(w, r, "alert_case_pending_close", false, func(caller svc.Caller, id uint64) (any, string, error) {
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
	h.mutateCase(w, r, "alert_case_claim", false, func(caller svc.Caller, id uint64) (any, string, error) {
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
	h.mutateCase(w, r, "alert_case_priority", false, func(caller svc.Caller, id uint64) (any, string, error) {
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
	h.mutateCase(w, r, "alert_case_close", false, func(caller svc.Caller, id uint64) (any, string, error) {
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

func (h *Handler) mutateCase(w http.ResponseWriter, r *http.Request, action string, adminOnly bool, fn func(svc.Caller, uint64) (any, string, error)) {
	caller, ok := requireCaseWriter(w, r)
	if !ok {
		return
	}
	if adminOnly && caller.Role != "admin" {
		writeErr(w, errs.ErrForbidden)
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

func requireCaseWriter(w http.ResponseWriter, r *http.Request) (svc.Caller, bool) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return svc.Caller{}, false
	}
	if caller.Role != "admin" && caller.Role != "user" {
		writeErr(w, errs.ErrForbidden)
		return svc.Caller{}, false
	}
	return caller, true
}

func requireCaseAdmin(w http.ResponseWriter, r *http.Request) (svc.Caller, bool) {
	caller, ok := requireCaseWriter(w, r)
	if !ok {
		return svc.Caller{}, false
	}
	if caller.Role != "admin" {
		writeErr(w, errs.ErrForbidden)
		return svc.Caller{}, false
	}
	return caller, true
}

func (h *Handler) evaluateCasePriority(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireCaseWriter(w, r)
	if !ok {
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
	var req casePriorityEvidenceReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.cases.EvaluatePriority(r.Context(), caller, id, svc.CasePriorityEvidence{
		PolicyVersion: req.PolicyVersion, BusinessConsistency: req.BusinessConsistency,
		ProductionTarget: req.ProductionTarget, CoreTarget: req.CoreTarget, KeyProductionTarget: req.KeyProductionTarget,
		CoreBusinessAllPathsDown: req.CoreBusinessAllPathsDown, IndependentObservationCorroborated: req.IndependentObservationCorroborated,
		CommanderConfirmed: req.CommanderConfirmed, ImportantProductionInterrupted: req.ImportantProductionInterrupted,
		CoreServiceSevereDegradation: req.CoreServiceSevereDegradation, ImportantServiceDegraded: req.ImportantServiceDegraded,
		CriticalRedundancyLost: req.CriticalRedundancyLost, CriticalResourceRecentRisk: req.CriticalResourceRecentRisk,
		LowRiskVerified: req.LowRiskVerified, NoCurrentBusinessImpact: req.NoCurrentBusinessImpact,
		SufficientHandlingWindow: req.SufficientHandlingWindow, ScopedLocalAnomaly: req.ScopedLocalAnomaly,
		IsolatedTestInstance: req.IsolatedTestInstance, EvidenceAt: req.EvidenceAt, EvidenceValidUntil: req.EvidenceValidUntil,
		EvidenceRefs: req.EvidenceRefs, Reason: req.Reason, ConfirmDowngrade: req.ConfirmDowngrade,
		ExpectedVersion: req.ExpectedVersion,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_priority_evaluate", ResourceType: "alert_case", ResourceID: strconv.FormatUint(id, 10),
		ResourceName: item.AppliedPriority, Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) getCaseReportEvidence(w http.ResponseWriter, r *http.Request) {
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
	reportID, err := strconv.ParseUint(strings.TrimSpace(chi.URLParam(r, "reportID")), 10, 64)
	if err != nil || reportID == 0 {
		writeErr(w, errs.ErrInvalid)
		return
	}
	sourceID := strings.TrimSpace(chi.URLParam(r, "sourceID"))
	if sourceID == "" {
		writeErr(w, errs.ErrInvalid)
		return
	}
	detail, err := h.cases.ReadCaseReportEvidence(r.Context(), caller, id, reportID, sourceID)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, detail)
}

type caseFeedbackReq struct {
	ReportID uint64 `json:"report_id"`
	Feedback string `json:"feedback"`
	Reason   string `json:"reason"`
}

func (h *Handler) listCaseFeedback(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerFromRequest(r)
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.caseFeedback == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var reportID uint64
	if raw := strings.TrimSpace(r.URL.Query().Get("report_id")); raw != "" {
		reportID, err = strconv.ParseUint(raw, 10, 64)
		if err != nil || reportID == 0 {
			writeErr(w, errs.ErrInvalid)
			return
		}
	}
	items, err := h.caseFeedback.ListCaseFeedbacks(r.Context(), caller, id, reportID, 100)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (h *Handler) createCaseFeedback(w http.ResponseWriter, r *http.Request) {
	caller, ok := requireCaseWriter(w, r)
	if !ok {
		return
	}
	if h.caseFeedback == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req caseFeedbackReq
	if err := decodeCaseBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.caseFeedback.SubmitCaseFeedback(r.Context(), caller, id, svc.CaseReportFeedbackInput{
		ReportID: req.ReportID, Feedback: req.Feedback, Reason: req.Reason,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	auditmw.SetAuditEvent(r, bizaudit.Event{
		Action: "alert_case_feedback", ResourceType: "alert_case_report",
		ResourceID: strconv.FormatUint(item.ReportID, 10), ResourceName: item.Feedback,
		Status: auditmodel.StatusSuccess,
	})
	writeJSON(w, http.StatusCreated, item)
}
