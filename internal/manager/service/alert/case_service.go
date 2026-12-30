package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	casesbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type CaseFilter struct {
	Status   string
	Priority string
	Page     int
	PageSize int
}

type CaseSummary struct {
	ID                    uint64     `json:"id"`
	Scope                 string     `json:"scope"`
	Status                string     `json:"status"`
	Priority              string     `json:"priority"`
	PeakPriority          string     `json:"peak_priority"`
	PriorityPendingReview bool       `json:"priority_pending_review"`
	InvestigationStrategy string     `json:"investigation_strategy,omitempty"`
	Anchor                string     `json:"anchor"`
	FaultFamily           string     `json:"fault_family"`
	MaxActiveSeverity     string     `json:"max_active_severity"`
	PeakSeverity          string     `json:"peak_severity"`
	MemberCount           int        `json:"member_count"`
	OwnerUserID           *uint64    `json:"owner_user_id,omitempty"`
	StartedAt             time.Time  `json:"started_at"`
	FirstMemberAt         time.Time  `json:"first_member_at"`
	LastChangedAt         time.Time  `json:"last_changed_at"`
	RecoveredAt           *time.Time `json:"recovered_at,omitempty"`
	ClosedAt              *time.Time `json:"closed_at,omitempty"`
	MergedIntoCaseID      *uint64    `json:"merged_into_case_id,omitempty"`
	RowVersion            uint64     `json:"row_version"`
}

type CaseMember struct {
	EpisodeID      uint64          `json:"episode_id"`
	RuleName       string          `json:"rule_name"`
	DisplayName    string          `json:"display_name"`
	Severity       string          `json:"severity"`
	State          string          `json:"state"`
	StartSec       int64           `json:"start_sec"`
	StartNsec      int32           `json:"start_nsec"`
	EndSec         *int64          `json:"end_sec,omitempty"`
	InstanceID     *uint64         `json:"instance_id,omitempty"`
	QualityFlags   json.RawMessage `json:"quality_flags,omitempty"`
	ObservedCount  uint64          `json:"observed_count"`
	LastObservedAt time.Time       `json:"last_observed_at"`
}

type CaseEvent struct {
	ID         uint64          `json:"id"`
	CaseID     uint64          `json:"case_id"`
	Seq        int             `json:"seq"`
	EventType  string          `json:"event_type"`
	ActorType  string          `json:"actor_type"`
	ActorID    *uint64         `json:"actor_id,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	OccurredAt time.Time       `json:"occurred_at"`
}

type CaseResourceMatch struct {
	EpisodeID     uint64     `json:"episode_id"`
	Role          string     `json:"role"`
	Revision      string     `json:"revision"`
	Status        string     `json:"status"`
	EntityType    string     `json:"entity_type,omitempty"`
	SourceSystem  string     `json:"source_system,omitempty"`
	SourceID      string     `json:"source_id,omitempty"`
	CIID          *uint64    `json:"ci_id,omitempty"`
	CanonicalKey  string     `json:"canonical_key,omitempty"`
	Confidence    *float64   `json:"confidence,omitempty"`
	ObservedAt    *time.Time `json:"observed_at,omitempty"`
	StaleAt       *time.Time `json:"stale_at,omitempty"`
	PolicyVersion string     `json:"policy_version,omitempty"`
}

type CaseDetail struct {
	Case      *CaseSummary        `json:"case"`
	Members   []CaseMember        `json:"members"`
	Events    []CaseEvent         `json:"events"`
	Resources []CaseResourceMatch `json:"resources"`
}

type CaseListResult struct {
	Items    []*CaseSummary `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

type CaseReport struct {
	ID                uint64          `json:"id"`
	CaseID            uint64          `json:"case_id"`
	AnalysisVersion   int             `json:"analysis_version"`
	RunNo             int             `json:"run_no"`
	CaseVersion       uint64          `json:"case_version,omitempty"`
	FrozenContext     json.RawMessage `json:"frozen_context,omitempty"`
	FrozenPermissions json.RawMessage `json:"frozen_permissions,omitempty"`
	SupersededAt      *time.Time      `json:"superseded_at,omitempty"`
	SupersededReason  string          `json:"superseded_reason,omitempty"`
	Kind              string          `json:"kind"`
	Trigger           string          `json:"trigger,omitempty"`
	Status            string          `json:"status"`
	StatusReason      string          `json:"status_reason,omitempty"`
	Summary           string          `json:"summary,omitempty"`
	RootCause         string          `json:"root_cause,omitempty"`
	AffectedWindow    string          `json:"affected_window,omitempty"`
	PinpointedTarget  json.RawMessage `json:"pinpointed_target,omitempty"`
	RelatedAlerts     json.RawMessage `json:"related_alerts,omitempty"`
	Evidence          json.RawMessage `json:"evidence,omitempty"`
	EvidenceCheck     json.RawMessage `json:"evidence_check,omitempty"`
	SuggestedActions  json.RawMessage `json:"suggested_actions,omitempty"`
	FindingsMD        string          `json:"findings_md,omitempty"`
	Confidence        *float64        `json:"confidence,omitempty"`
	ConfidenceFactors json.RawMessage `json:"confidence_factors,omitempty"`
	ToolCallCount     int             `json:"tool_call_count"`
	CreatedAt         time.Time       `json:"created_at"`
	ReadyAt           *time.Time      `json:"ready_at,omitempty"`
}

type CaseService struct {
	uc *casesbiz.Usecase
}

func NewCaseService(uc *casesbiz.Usecase) *CaseService {
	return &CaseService{uc: uc}
}

func (s *CaseService) ListCases(ctx context.Context, _ Caller, in CaseFilter) (*CaseListResult, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	page := in.Page
	if page < 1 {
		page = 1
	}
	size := in.PageSize
	if size <= 0 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	rows, err := s.uc.ListCases(ctx, in.Status, in.Priority, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	total, err := s.uc.CountCases(ctx, in.Status, in.Priority)
	if err != nil {
		return nil, err
	}
	out := &CaseListResult{Items: make([]*CaseSummary, 0, len(rows)), Total: total, Page: page, PageSize: size}
	for i := range rows {
		out.Items = append(out.Items, toCaseSummary(&rows[i]))
	}
	return out, nil
}

func (s *CaseService) GetCase(ctx context.Context, _ Caller, id uint64) (*CaseDetail, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	detail, err := s.uc.GetCase(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &CaseDetail{Case: toCaseSummary(&detail.Case), Members: make([]CaseMember, 0, len(detail.Members)), Events: make([]CaseEvent, 0, len(detail.Events)), Resources: make([]CaseResourceMatch, 0, len(detail.Resources))}
	for i := range detail.Members {
		out.Members = append(out.Members, toCaseMember(&detail.Members[i]))
	}
	for i := range detail.Events {
		out.Events = append(out.Events, toCaseEvent(&detail.Events[i]))
	}
	for i := range detail.Resources {
		out.Resources = append(out.Resources, toCaseResourceMatch(&detail.Resources[i]))
	}
	return out, nil
}

func (s *CaseService) ListCaseReports(ctx context.Context, caller Caller, caseID uint64) ([]*CaseReport, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	rows, err := s.uc.ListCaseReports(ctx, caseID)
	if err != nil {
		return nil, err
	}
	out := make([]*CaseReport, 0, len(rows))
	for i := range rows {
		if !casesbiz.ReportAccessAllowed(&rows[i], caller.UserID, caller.Role, caller.TenantID, caller.IsSuperuser) {
			continue
		}
		out = append(out, toCaseReport(&rows[i]))
	}
	return out, nil
}

// ReadCaseReportEvidence authorizes and returns one raw report observation.
func (s *CaseService) ReadCaseReportEvidence(ctx context.Context, caller Caller, caseID, reportID uint64, sourceID string) (*model.EvidenceDetail, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	return s.uc.ReadCaseReportEvidence(ctx, caseID, reportID, sourceID, casesbiz.ReportActor{
		UserID: caller.UserID, Role: caller.Role, TenantID: caller.TenantID, Superuser: caller.IsSuperuser,
	})
}

func (s *CaseService) GenerateCaseReport(ctx context.Context, caller Caller, caseID uint64) (*CaseReport, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	rep, err := s.uc.GenerateBaselineReportWithActor(ctx, caseID, casesbiz.ReportActor{
		UserID: caller.UserID, Role: caller.Role, TenantID: caller.TenantID, Superuser: caller.IsSuperuser,
	})
	if err != nil {
		return nil, err
	}
	return toCaseReport(rep), nil
}

type CaseMergePreview struct {
	TargetID        uint64   `json:"target_id"`
	SourceID        uint64   `json:"source_id"`
	TargetMembers   int      `json:"target_members"`
	SourceMembers   int      `json:"source_members"`
	MovedEpisodeIDs []uint64 `json:"moved_episode_ids"`
	TargetPriority  string   `json:"target_priority"`
}

type CaseSplitPreview struct {
	CaseID            uint64   `json:"case_id"`
	SelectedIDs       []uint64 `json:"selected_episode_ids"`
	RemainingIDs      []uint64 `json:"remaining_episode_ids"`
	NewPriority       string   `json:"new_priority"`
	RemainingPriority string   `json:"remaining_priority"`
}

func (s *CaseService) PreviewMerge(ctx context.Context, _ Caller, targetID, sourceID uint64) (*CaseMergePreview, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	p, err := s.uc.PreviewMerge(ctx, targetID, sourceID)
	if err != nil {
		return nil, err
	}
	return &CaseMergePreview{
		TargetID: p.TargetID, SourceID: p.SourceID, TargetMembers: p.TargetMembers,
		SourceMembers: p.SourceMembers, MovedEpisodeIDs: p.MovedEpisodeIDs, TargetPriority: p.TargetPriority,
	}, nil
}

func (s *CaseService) MergeCases(ctx context.Context, caller Caller, targetID, sourceID uint64, reason string, targetVersion, sourceVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.MergeCases(ctx, targetID, sourceID, reason, caller.UserID, targetVersion, sourceVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) PreviewSplit(ctx context.Context, _ Caller, caseID uint64, episodeIDs []uint64) (*CaseSplitPreview, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	p, err := s.uc.PreviewSplit(ctx, caseID, episodeIDs)
	if err != nil {
		return nil, err
	}
	return &CaseSplitPreview{
		CaseID: p.CaseID, SelectedIDs: p.SelectedIDs, RemainingIDs: p.RemainingIDs,
		NewPriority: p.NewPriority, RemainingPriority: p.RemainingPriority,
	}, nil
}

func (s *CaseService) SplitCase(ctx context.Context, caller Caller, caseID uint64, episodeIDs []uint64, reason string, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.SplitCase(ctx, caseID, episodeIDs, reason, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) BeginObservation(ctx context.Context, caller Caller, id uint64, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.BeginObservation(ctx, id, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) MarkPendingClose(ctx context.Context, caller Caller, id uint64, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.MarkPendingClose(ctx, id, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) GenerateCaseAIReport(ctx context.Context, caller Caller, caseID uint64) (*CaseReport, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	rep, err := s.uc.GenerateAIReportWithActor(ctx, caseID, casesbiz.ReportActor{
		UserID: caller.UserID, Role: caller.Role, TenantID: caller.TenantID, Superuser: caller.IsSuperuser,
	})
	if err != nil {
		return nil, err
	}
	return toCaseReport(rep), nil
}

func (s *CaseService) ClaimCase(ctx context.Context, caller Caller, id uint64, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.ClaimCase(ctx, id, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) AdjustPriority(ctx context.Context, caller Caller, id uint64, priority, reason string, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.AdjustPriority(ctx, id, priority, reason, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func (s *CaseService) CloseCase(ctx context.Context, caller Caller, id uint64, reason string, expectedVersion uint64) (*CaseSummary, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, err := s.uc.CloseCase(ctx, id, reason, caller.UserID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return toCaseSummary(c), nil
}

func toCaseSummary(c *model.Case) *CaseSummary {
	if c == nil {
		return nil
	}
	return &CaseSummary{
		ID: c.ID, Scope: c.Scope, Status: c.Status, Priority: c.Priority, PeakPriority: c.PeakPriority,
		PriorityPendingReview: c.PriorityPendingReview, InvestigationStrategy: c.InvestigationStrategy,
		Anchor: c.Anchor, FaultFamily: c.FaultFamily,
		MaxActiveSeverity: c.MaxActiveSeverity, PeakSeverity: c.PeakSeverity, MemberCount: c.MemberCount,
		OwnerUserID: c.OwnerUserID, StartedAt: c.StartedAt, FirstMemberAt: c.FirstMemberAt,
		LastChangedAt: c.LastChangedAt, RecoveredAt: c.RecoveredAt, ClosedAt: c.ClosedAt,
		MergedIntoCaseID: c.MergedIntoCaseID, RowVersion: c.RowVersion,
	}
}

func toCaseMember(ep *model.Episode) CaseMember {
	flags := json.RawMessage("[]")
	if ep.QualityFlagsJSON != "" && json.Valid([]byte(ep.QualityFlagsJSON)) {
		flags = json.RawMessage(ep.QualityFlagsJSON)
	}
	return CaseMember{
		EpisodeID: ep.ID, RuleName: ep.RuleName, DisplayName: ep.DisplayName, Severity: ep.Severity,
		State: ep.State, StartSec: ep.StartSec, StartNsec: ep.StartNsec, EndSec: ep.EndSec,
		InstanceID: ep.InstanceID, QualityFlags: flags, ObservedCount: ep.ObservedCount,
		LastObservedAt: ep.LastObservedAt,
	}
}

func toCaseReport(rep *model.CaseReport) *CaseReport {
	if rep == nil {
		return nil
	}
	raw := func(s string) json.RawMessage {
		if s != "" && json.Valid([]byte(s)) {
			return json.RawMessage(s)
		}
		return nil
	}
	return &CaseReport{
		ID: rep.ID, CaseID: rep.CaseID, AnalysisVersion: rep.AnalysisVersion, RunNo: rep.RunNo,
		CaseVersion: rep.CaseVersion, FrozenContext: raw(rep.FrozenContextJSON),
		FrozenPermissions: raw(rep.FrozenPermissionsJSON), SupersededAt: rep.SupersededAt, SupersededReason: rep.SupersededReason,
		Kind: rep.Kind, Trigger: rep.Trigger, Status: rep.Status, StatusReason: rep.StatusReason, Summary: rep.Summary,
		RootCause: rep.RootCause, AffectedWindow: rep.AffectedWindow,
		PinpointedTarget: raw(rep.PinpointedTarget), RelatedAlerts: raw(rep.RelatedAlertsJSON),
		Evidence: raw(rep.EvidenceJSON), EvidenceCheck: raw(rep.EvidenceCheckJSON),
		SuggestedActions: raw(rep.SuggestedJSON), FindingsMD: rep.FindingsMD, Confidence: rep.Confidence,
		ConfidenceFactors: raw(rep.ConfidenceFactors), ToolCallCount: rep.ToolCallCount,
		CreatedAt: rep.CreatedAt, ReadyAt: rep.ReadyAt,
	}
}

func toCaseEvent(ev *model.CaseEvent) CaseEvent {
	payload := json.RawMessage("{}")
	if ev.PayloadJSON != "" && json.Valid([]byte(ev.PayloadJSON)) {
		payload = json.RawMessage(ev.PayloadJSON)
	}
	return CaseEvent{
		ID: ev.ID, CaseID: ev.CaseID, Seq: ev.Seq, EventType: ev.EventType,
		ActorType: ev.ActorType, ActorID: ev.ActorID, Payload: payload, OccurredAt: ev.OccurredAt,
	}
}

type CasePostmortem struct {
	CaseID          uint64          `json:"case_id"`
	RootCauseStatus string          `json:"root_cause_status"`
	Conclusion      string          `json:"conclusion"`
	ActualImpact    string          `json:"actual_impact,omitempty"`
	Actions         json.RawMessage `json:"actions,omitempty"`
	Prevention      json.RawMessage `json:"prevention,omitempty"`
	MergeCorrect    *bool           `json:"merge_correct,omitempty"`
	AIUseful        *bool           `json:"ai_useful,omitempty"`
	EvidenceGaps    string          `json:"evidence_gaps,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type CasePostmortemInput struct {
	RootCauseStatus string
	Conclusion      string
	ActualImpact    string
	ActionsJSON     string
	PreventionJSON  string
	MergeCorrect    *bool
	AIUseful        *bool
	EvidenceGaps    string
}

func (s *CaseService) GetPostmortem(ctx context.Context, _ Caller, caseID uint64) (*CasePostmortem, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	pm, err := s.uc.GetPostmortem(ctx, caseID)
	if err != nil {
		return nil, err
	}
	return toCasePostmortem(pm), nil
}

func (s *CaseService) UpsertPostmortem(ctx context.Context, caller Caller, caseID uint64, in CasePostmortemInput) (*CasePostmortem, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	pm, err := s.uc.UpsertPostmortem(ctx, caseID, caller.UserID, casesbiz.PostmortemInput{
		RootCauseStatus: in.RootCauseStatus, Conclusion: in.Conclusion, ActualImpact: in.ActualImpact,
		ActionsJSON: in.ActionsJSON, PreventionJSON: in.PreventionJSON,
		MergeCorrect: in.MergeCorrect, AIUseful: in.AIUseful, EvidenceGaps: in.EvidenceGaps,
	})
	if err != nil {
		return nil, err
	}
	return toCasePostmortem(pm), nil
}

func toCasePostmortem(pm *model.CasePostmortem) *CasePostmortem {
	if pm == nil {
		return nil
	}
	raw := func(s string) json.RawMessage {
		if s != "" && json.Valid([]byte(s)) {
			return json.RawMessage(s)
		}
		return nil
	}
	return &CasePostmortem{
		CaseID: pm.CaseID, RootCauseStatus: pm.RootCauseStatus, Conclusion: pm.Conclusion,
		ActualImpact: pm.ActualImpact, Actions: raw(pm.ActionsJSON), Prevention: raw(pm.PreventionJSON),
		MergeCorrect: pm.MergeCorrect, AIUseful: pm.AIUseful, EvidenceGaps: pm.EvidenceGaps,
		CreatedAt: pm.CreatedAt, UpdatedAt: pm.UpdatedAt,
	}
}

func toCaseResourceMatch(m *model.ResourceMatch) CaseResourceMatch {
	return CaseResourceMatch{
		EpisodeID: m.EpisodeID, Role: m.Role, Revision: m.Revision, Status: m.Status,
		EntityType: m.EntityType, SourceSystem: m.SourceSystem, SourceID: m.SourceID,
		CIID: m.CIID, CanonicalKey: m.CanonicalKey, Confidence: m.Confidence,
		ObservedAt: m.ObservedAt, StaleAt: m.StaleAt, PolicyVersion: m.PolicyVersion,
	}
}

// CasePriorityEvidence is the transport-neutral evidence input for RFC-014
// section 4.3 priority adjudication.
type CasePriorityEvidence struct {
	PolicyVersion string

	BusinessConsistency string

	ProductionTarget                   bool
	CoreTarget                         bool
	KeyProductionTarget                bool
	CoreBusinessAllPathsDown           bool
	IndependentObservationCorroborated bool
	CommanderConfirmed                 bool
	ImportantProductionInterrupted     bool
	CoreServiceSevereDegradation       bool
	ImportantServiceDegraded           bool
	CriticalRedundancyLost             bool
	CriticalResourceRecentRisk         bool
	LowRiskVerified                    bool
	NoCurrentBusinessImpact            bool
	SufficientHandlingWindow           bool
	ScopedLocalAnomaly                 bool
	IsolatedTestInstance               bool

	EvidenceAt         *time.Time
	EvidenceValidUntil *time.Time
	EvidenceRefs       []string

	Reason           string
	ConfirmDowngrade bool
	ExpectedVersion  uint64
}

// CasePriorityEvaluation is the adjudication result returned to the SPA.
type CasePriorityEvaluation struct {
	CaseID             uint64       `json:"case_id"`
	Case               *CaseSummary `json:"case,omitempty"`
	PolicyVersion      string       `json:"policy_version"`
	EvidenceState      string       `json:"evidence_state"`
	EvidenceSufficient bool         `json:"evidence_sufficient"`
	MatchedRule        string       `json:"matched_rule"`
	SuggestedPriority  string       `json:"suggested_priority"`
	AppliedPriority    string       `json:"applied_priority"`
	PendingReview      bool         `json:"pending_review"`
	ManualOverride     bool         `json:"manual_override"`
	EvidenceRefs       []string     `json:"evidence_refs,omitempty"`
	CaseVersion        uint64       `json:"case_version"`
	OccurredAt         time.Time    `json:"occurred_at"`
}

func (s *CaseService) EvaluatePriority(ctx context.Context, caller Caller, id uint64, in CasePriorityEvidence) (*CasePriorityEvaluation, error) {
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caller.UserID == 0 {
		return nil, fmt.Errorf("%w: caller user required", errs.ErrUnauthorized)
	}
	c, a, err := s.uc.EvaluatePriority(ctx, id, caller.UserID, casesbiz.PriorityEvidenceInput{
		PolicyVersion: in.PolicyVersion, BusinessConsistency: in.BusinessConsistency,
		ProductionTarget: in.ProductionTarget, CoreTarget: in.CoreTarget, KeyProductionTarget: in.KeyProductionTarget,
		CoreBusinessAllPathsDown: in.CoreBusinessAllPathsDown, IndependentObservationCorroborated: in.IndependentObservationCorroborated,
		CommanderConfirmed: in.CommanderConfirmed, ImportantProductionInterrupted: in.ImportantProductionInterrupted,
		CoreServiceSevereDegradation: in.CoreServiceSevereDegradation, ImportantServiceDegraded: in.ImportantServiceDegraded,
		CriticalRedundancyLost: in.CriticalRedundancyLost, CriticalResourceRecentRisk: in.CriticalResourceRecentRisk,
		LowRiskVerified: in.LowRiskVerified, NoCurrentBusinessImpact: in.NoCurrentBusinessImpact,
		SufficientHandlingWindow: in.SufficientHandlingWindow, ScopedLocalAnomaly: in.ScopedLocalAnomaly,
		IsolatedTestInstance: in.IsolatedTestInstance, EvidenceAt: in.EvidenceAt, EvidenceValidUntil: in.EvidenceValidUntil,
		EvidenceRefs: in.EvidenceRefs, Reason: in.Reason, ConfirmDowngrade: in.ConfirmDowngrade,
		ExpectedVersion: in.ExpectedVersion,
	})
	if err != nil {
		return nil, err
	}
	var refs []string
	if a.EvidenceRefsJSON != "" {
		_ = json.Unmarshal([]byte(a.EvidenceRefsJSON), &refs)
	}
	return &CasePriorityEvaluation{
		CaseID: c.ID, Case: toCaseSummary(c), PolicyVersion: a.PolicyVersion, EvidenceState: a.EvidenceState,
		EvidenceSufficient: a.EvidenceState == casesbiz.PriorityEvidenceStateValid,
		MatchedRule:        a.MatchedRule, SuggestedPriority: a.SuggestedPriority, AppliedPriority: a.AppliedPriority,
		PendingReview: a.PendingReview, ManualOverride: a.ManualOverride, EvidenceRefs: refs,
		CaseVersion: a.CaseVersion, OccurredAt: a.OccurredAt,
	}, nil
}
