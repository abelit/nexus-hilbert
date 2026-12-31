package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/contract"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/budget"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/investigator"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

// ManagementRepo is the case-center read/action persistence contract.
type ManagementRepo interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	GetCaseByID(ctx context.Context, id uint64) (*model.Case, error)
	ListCases(ctx context.Context, status, priority string, limit, offset int) ([]model.Case, error)
	CountCases(ctx context.Context, status, priority string) (int64, error)
	ListCasesByDomain(ctx context.Context, domain, status, priority string, limit, offset int) ([]model.Case, error)
	CountCasesByDomain(ctx context.Context, domain, status, priority string) (int64, error)
	ListCaseMembers(ctx context.Context, caseID uint64) ([]model.Episode, error)
	ListCaseEvents(ctx context.Context, caseID uint64) ([]model.CaseEvent, error)
	ListCaseResourceMatches(ctx context.Context, caseID uint64) ([]model.ResourceMatch, error)
	UpdateCase(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error
	MoveCaseMembers(ctx context.Context, fromCaseID, toCaseID uint64, episodeIDs []uint64) (int64, error)
	NextCaseEventSeq(ctx context.Context, caseID uint64) (int, error)
	CreateCaseEvent(ctx context.Context, ev *model.CaseEvent) error
	CreateCasePriorityAssessment(ctx context.Context, a *model.CasePriorityAssessment) error
	ListCasePriorityAssessments(ctx context.Context, caseID uint64, limit int) ([]model.CasePriorityAssessment, error)
	ListObservingCases(ctx context.Context, limit int) ([]model.Case, error)
	ListCaseRecoveryChecks(ctx context.Context, caseID uint64, limit int) ([]model.CaseRecoveryCheck, error)
	CreateCaseRecoveryCheck(ctx context.Context, c *model.CaseRecoveryCheck) error
	CreateCaseReportFeedback(ctx context.Context, f *model.CaseReportFeedback) error
	ListCaseReportFeedbacks(ctx context.Context, caseID, reportID uint64, limit int) ([]model.CaseReportFeedback, error)
	GetRecoveryPolicy(ctx context.Context, domainID, serviceKey string) (*model.CaseRecoveryPolicy, error)
	ListRecoveryPolicies(ctx context.Context, domainID string) ([]model.CaseRecoveryPolicy, error)
	UpsertRecoveryPolicy(ctx context.Context, p *model.CaseRecoveryPolicy) error
	LatestCasePriorityAssessment(ctx context.Context, caseID uint64) (*model.CasePriorityAssessment, error)
	NextCaseReportRunNo(ctx context.Context, caseID uint64, analysisVersion int) (int, error)
	CreateCaseReport(ctx context.Context, rep *model.CaseReport) error
	CreateCaseAIReportWithQuota(ctx context.Context, rep *model.CaseReport, dailyLimit int, now time.Time) (bool, error)
	CountActiveCaseReports(ctx context.Context, kind string, now time.Time) (int64, error)
	ClaimCaseReport(ctx context.Context, id uint64, workerID string, now, leaseUntil time.Time) (bool, error)
	ReleaseCaseReport(ctx context.Context, id uint64, workerID string) error
	ListRecoverableCaseReports(ctx context.Context, now time.Time, limit int) ([]model.CaseReport, error)
	UpdateCaseReport(ctx context.Context, id uint64, fields map[string]any) error
	CountCaseReportsSince(ctx context.Context, scope, kind string, since time.Time) (int64, error)
	CountCaseAutoReportsSince(ctx context.Context, caseID uint64, since time.Time) (int64, error)
	ListAutoInvestigationCandidates(ctx context.Context, limit int) ([]model.Case, error)
	ListCaseReports(ctx context.Context, caseID uint64) ([]model.CaseReport, error)
	GetCaseReportByID(ctx context.Context, caseID, reportID uint64) (*model.CaseReport, error)
	SupersedeCaseReports(ctx context.Context, caseID uint64, at time.Time, reason string) error
	CreateCase(ctx context.Context, c *model.Case) error
	GetCasePostmortem(ctx context.Context, caseID uint64) (*model.CasePostmortem, error)
	UpsertCasePostmortem(ctx context.Context, pm *model.CasePostmortem) error
	CreateCaseExclusion(ctx context.Context, ex *model.CaseExclusion) error
	HasCaseExclusion(ctx context.Context, scope string, a, b uint64) (bool, error)
}

type PostmortemInput struct {
	RootCauseStatus string
	Conclusion      string
	ActualImpact    string
	ActionsJSON     string
	PreventionJSON  string
	MergeCorrect    *bool
	AIUseful        *bool
	EvidenceGaps    string
}

// AIWorker is the chatruntime worker seam for M4 case-level RCA.
type AIWorker interface {
	SpawnWorker(ctx context.Context, req chatruntime.SpawnRequest) (*chatruntime.Worker, error)
}

// SetAIWorker enables the optional case-level AI report worker. Keeping it
// unset leaves deterministic baseline reports available and fails closed for
// AI requests.
func (u *Usecase) SetAIDailyLimit(limit int) {
	u.aiDailyLimit = limit
}

func (u *Usecase) SetEvidenceReader(reader investigator.EvidenceReader) {
	u.evidenceReader = reader
}

// SetInvestigationBudget wires the deployment-wide shared concurrency gate
// used by both native investigations and case AI reports.
func (u *Usecase) SetInvestigationBudget(g budget.Gate, limit int) {
	u.budget = g
	if limit <= 0 {
		limit = u.aiMaxConcurrent
	}
	if limit <= 0 {
		limit = 5
	}
	u.budgetLimit = limit
}

// SetAutoInvestigationEnabled controls the M4 automatic case scheduler. It is
// enabled only by the explicit "case" investigation strategy.
func (u *Usecase) SetAutoInvestigationEnabled(enabled bool) {
	u.autoInvestigationEnabled = enabled
}

// SetAutoInvestigationStrategyResolver resolves the strategy fixed on each
// case (with a deployment fallback for historical rows).
func (u *Usecase) SetAutoInvestigationStrategyResolver(fn func(*model.Case) string) {
	u.autoStrategyResolver = fn
}

func (u *Usecase) SetAIWorker(worker AIWorker, maxConcurrent int, timeout time.Duration) {
	u.aiWorker = worker
	u.aiMaxConcurrent = maxConcurrent
	if maxConcurrent > 0 {
		u.aiSem = make(chan struct{}, maxConcurrent)
	}
	if timeout > 0 {
		u.aiTimeout = timeout
	}
}

// CaseDetail is the read model for one case with its members and timeline.
type CaseDetail struct {
	Case                model.Case                     `json:"case"`
	Members             []model.Episode                `json:"members"`
	Events              []model.CaseEvent              `json:"events"`
	Resources           []model.ResourceMatch          `json:"resources,omitempty"`
	PriorityAssessments []model.CasePriorityAssessment `json:"priority_assessments,omitempty"`
}

// Usecase implements the M3 case-center read and manual action paths.
type Usecase struct {
	repo                     ManagementRepo
	now                      func() time.Time
	aiWorker                 AIWorker
	aiSem                    chan struct{}
	aiTimeout                time.Duration
	aiDailyLimit             int
	aiMaxConcurrent          int
	evidenceReader           investigator.EvidenceReader
	autoInvestigationEnabled bool
	autoStrategyResolver     func(*model.Case) string
	budget                   budget.Gate
	budgetLimit              int
	propagationTopology      PropagationTopology
	propagationResolver      TopologyNodeCIResolver
	cmdbPropagation          CMDBPropagationProvider
	reportTargetAccess       ReportTargetAccessChecker
	recoveryQuery            RecoveryQueryRunner
}

func NewUsecase(repo ManagementRepo) *Usecase {
	return &Usecase{repo: repo, now: func() time.Time { return time.Now().UTC() }, aiTimeout: 5 * time.Minute, aiDailyLimit: 20}
}

func (u *Usecase) SetClock(now func() time.Time) {
	if now != nil {
		u.now = now
	}
}

func (u *Usecase) ListCases(ctx context.Context, status, priority string, limit, offset int) ([]model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	return u.repo.ListCases(ctx, strings.TrimSpace(status), strings.TrimSpace(priority), limit, offset)
}

func (u *Usecase) CountCases(ctx context.Context, status, priority string) (int64, error) {
	if u == nil || u.repo == nil {
		return 0, errs.ErrNotWiredYet
	}
	return u.repo.CountCases(ctx, strings.TrimSpace(status), strings.TrimSpace(priority))
}

// ListCasesForDomain lists cases in one tenant/domain. An empty domain keeps
// the legacy unscoped behavior reserved for internal/system callers.
func (u *Usecase) ListCasesForDomain(ctx context.Context, domain, status, priority string, limit, offset int) ([]model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return u.ListCases(ctx, status, priority, limit, offset)
	}
	return u.repo.ListCasesByDomain(ctx, domain, strings.TrimSpace(status), strings.TrimSpace(priority), limit, offset)
}

func (u *Usecase) CountCasesForDomain(ctx context.Context, domain, status, priority string) (int64, error) {
	if u == nil || u.repo == nil {
		return 0, errs.ErrNotWiredYet
	}
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return u.CountCases(ctx, status, priority)
	}
	return u.repo.CountCasesByDomain(ctx, domain, strings.TrimSpace(status), strings.TrimSpace(priority))
}

// CaseScopeAccessAllowed checks a case scope's domain suffix against the
// caller's tenant. Superusers may cross domains. Callers must already be
// authenticated.
func CaseScopeAccessAllowed(scope, tenantID string, superuser bool) bool {
	if superuser {
		return true
	}
	tenant := strings.TrimSpace(tenantID)
	if tenant == "" {
		tenant = "default"
	}
	return tenant == normalizeTenantID(scopeDomain(scope))
}

func (u *Usecase) GetCase(ctx context.Context, id uint64) (*CaseDetail, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: case id required", errs.ErrInvalid)
	}
	c, err := u.repo.GetCaseByID(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := u.repo.ListCaseMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	events, err := u.repo.ListCaseEvents(ctx, id)
	if err != nil {
		return nil, err
	}
	resources, err := u.repo.ListCaseResourceMatches(ctx, id)
	if err != nil {
		return nil, err
	}
	assessments, err := u.repo.ListCasePriorityAssessments(ctx, id, 20)
	if err != nil {
		return nil, err
	}
	return &CaseDetail{Case: *c, Members: members, Events: events, Resources: resources, PriorityAssessments: assessments}, nil
}

// ClaimCase assigns ownership and acknowledges an open case. expectedVersion
// is optional for legacy callers; when provided it is enforced with 409.
func (u *Usecase) ListCaseReports(ctx context.Context, caseID uint64) ([]model.CaseReport, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 {
		return nil, fmt.Errorf("%w: case id required", errs.ErrInvalid)
	}
	if _, err := u.repo.GetCaseByID(ctx, caseID); err != nil {
		return nil, err
	}
	return u.repo.ListCaseReports(ctx, caseID)
}

// GenerateBaselineReport writes a deterministic, evidence-preserving report
// for manual validation before any AI worker is enabled. It never invents a
// root cause: RootCause stays empty and evidence checks are explicitly marked
// as baseline-only.
func (u *Usecase) GenerateBaselineReport(ctx context.Context, caseID, actorID uint64) (*model.CaseReport, error) {
	return u.GenerateBaselineReportWithActor(ctx, caseID, ReportActor{UserID: actorID, Role: "user", TenantID: "default"})
}

// GenerateBaselineReportWithActor writes the deterministic baseline while
// freezing the case context and permissions used for this report.
func (u *Usecase) GenerateBaselineReportWithActor(ctx context.Context, caseID uint64, actor ReportActor) (*model.CaseReport, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 {
		return nil, fmt.Errorf("%w: case id required", errs.ErrInvalid)
	}
	// Resolve external topology before opening the write transaction. Provider
	// failures degrade to an explicit unavailable snapshot and never block the
	// deterministic report.
	var prePropagation PropagationSnapshot
	if preCase, preErr := u.repo.GetCaseByID(ctx, caseID); preErr == nil && actorCanAccessScope(actor, preCase.Scope) {
		if preMembers, listErr := u.repo.ListCaseMembers(ctx, caseID); listErr == nil {
			if preResources, resErr := u.repo.ListCaseResourceMatches(ctx, caseID); resErr == nil {
				preNow := u.now().UTC()
				preStart := time.Unix(membersStart(preMembers, preCase), 0).UTC()
				preEnd := preNow
				if preCase.ClosedAt != nil {
					preEnd = preCase.ClosedAt.UTC()
				}
				snapshot, snapErr := u.propagationSnapshot(ctx, preResources, preStart, preEnd)
				if snapErr != nil {
					logPropagationFailure(snapErr)
				} else {
					prePropagation = snapshot
				}
			}
		}
	}
	var out *model.CaseReport
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, caseID)
		if err != nil {
			return err
		}
		if !actorCanAccessScope(actor, c.Scope) {
			return errs.ErrForbidden
		}
		members, err := u.repo.ListCaseMembers(txCtx, caseID)
		if err != nil {
			return err
		}
		events, err := u.repo.ListCaseEvents(txCtx, caseID)
		if err != nil {
			return err
		}
		resources, err := u.repo.ListCaseResourceMatches(txCtx, caseID)
		if err != nil {
			return err
		}
		av := analysisVersionOf(c)
		runNo, err := u.repo.NextCaseReportRunNo(txCtx, caseID, av)
		if err != nil {
			return err
		}
		now := u.now().UTC()
		start := time.Unix(membersStart(members, c), 0).UTC()
		end := now
		if c.ClosedAt != nil {
			end = c.ClosedAt.UTC()
		}
		evidence := make([]map[string]any, 0, len(members))
		related := make([]map[string]any, 0, len(members))
		for _, ep := range members {
			evidence = append(evidence, map[string]any{
				"type": "episode", "episode_id": ep.ID, "rule": ep.RuleName,
				"state": ep.State, "severity": ep.Severity, "start_sec": ep.StartSec,
			})
			related = append(related, map[string]any{
				"episode_id": ep.ID, "rule": ep.RuleName, "severity": ep.Severity, "state": ep.State,
			})
		}
		evidenceJSON, _ := json.Marshal(evidence)
		relatedJSON, _ := json.Marshal(related)
		check := baselineEvidenceCheck()
		checkJSON, _ := json.Marshal(check)
		findings := fmt.Sprintf("# 故障事件 #%d\n\n## 已观测事实\n- 优先级：%s（峰值 %s）\n- 锚点：%s\n- 故障族：%s\n- 成员轮次：%d\n- 事件数：%d\n- 时间线事件：%d\n\n## 候选原因\n- 当前仅有规则族与成员摘要，尚未执行 AI 根因分析。\n\n## 证据与缺口\n- 证据引用：%d 个成员轮次。\n- 缺口：未采集日志/指标/链路/变更证据，根因未确定。\n",
			c.ID, c.Priority, c.PeakPriority, c.Anchor, c.FaultFamily, len(members), len(events), len(events), len(evidence))
		var createdBy *uint64
		if actor.UserID > 0 {
			uid := actor.UserID
			createdBy = &uid
		}
		readyAt := now
		rep := &model.CaseReport{
			Scope: c.Scope, CaseID: c.ID, AnalysisVersion: av, RunNo: runNo, CaseVersion: c.RowVersion,
			FrozenContextJSON:     buildFrozenContext(c, members, resources, prePropagation, now),
			FrozenPermissionsJSON: buildFrozenPermissions(c, actor, now),
			Kind:                  model.CaseReportKindDeterministic, Status: model.CaseReportStatusReady,
			StatusReason: "", Summary: fmt.Sprintf("故障事件 #%d：%d 个成员，优先级 %s", c.ID, len(members), c.Priority),
			RootCause: "", AffectedWindow: start.Format(time.RFC3339) + "/" + end.Format(time.RFC3339),
			PinpointedTarget: "{}", RelatedAlertsJSON: string(relatedJSON), EvidenceJSON: string(evidenceJSON),
			EvidenceCheckJSON: string(checkJSON), SuggestedJSON: "[]", FindingsMD: findings,
			ConfidenceFactors: "{}", ToolCallCount: 0, CreatedBy: createdBy, ReadyAt: &readyAt,
		}
		if err := u.repo.CreateCaseReport(txCtx, rep); err != nil {
			return err
		}
		out = rep
		dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseReport(model.CaseReportKindDeterministic, model.CaseReportStatusReady) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func membersStart(members []model.Episode, c *model.Case) int64 {
	if len(members) == 0 {
		if !c.StartedAt.IsZero() {
			return c.StartedAt.Unix()
		}
		return time.Now().UTC().Unix()
	}
	min := members[0].StartSec
	for _, m := range members[1:] {
		if m.StartSec < min {
			min = m.StartSec
		}
	}
	return min
}

// MergePreview describes the effect of merging source into target.
type MergePreview struct {
	TargetID        uint64   `json:"target_id"`
	SourceID        uint64   `json:"source_id"`
	TargetMembers   int      `json:"target_members"`
	SourceMembers   int      `json:"source_members"`
	MovedEpisodeIDs []uint64 `json:"moved_episode_ids"`
	TargetPriority  string   `json:"target_priority"`
}

func (u *Usecase) PreviewMerge(ctx context.Context, targetID, sourceID uint64) (*MergePreview, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	target, source, err := u.loadMergePair(ctx, targetID, sourceID)
	if err != nil {
		return nil, err
	}
	members, err := u.repo.ListCaseMembers(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(members))
	for _, ep := range members {
		ids = append(ids, ep.ID)
	}
	prio := target.Priority
	for i := range members {
		prio = moreUrgent(prio, priorityForEpisode(&members[i]).priority)
	}
	return &MergePreview{
		TargetID: target.ID, SourceID: source.ID, TargetMembers: target.MemberCount,
		SourceMembers: len(members), MovedEpisodeIDs: ids, TargetPriority: prio,
	}, nil
}

func (u *Usecase) loadMergePair(ctx context.Context, targetID, sourceID uint64) (*model.Case, *model.Case, error) {
	if targetID == 0 || sourceID == 0 || targetID == sourceID {
		return nil, nil, fmt.Errorf("%w: distinct target and source case ids required", errs.ErrInvalid)
	}
	target, err := u.repo.GetCaseByID(ctx, targetID)
	if err != nil {
		return nil, nil, err
	}
	source, err := u.repo.GetCaseByID(ctx, sourceID)
	if err != nil {
		return nil, nil, err
	}
	if target.Scope != source.Scope {
		return nil, nil, fmt.Errorf("%w: cases belong to different scopes", errs.ErrConflict)
	}
	excluded, err := u.repo.HasCaseExclusion(ctx, target.Scope, target.ID, source.ID)
	if err != nil {
		return nil, nil, err
	}
	if excluded {
		return nil, nil, fmt.Errorf("%w: cases were previously split and are excluded from merging", errs.ErrConflict)
	}
	if target.Status == model.CaseStatusClosed || target.Status == model.CaseStatusMerged ||
		source.Status == model.CaseStatusClosed || source.Status == model.CaseStatusMerged {
		return nil, nil, fmt.Errorf("%w: closed or merged case cannot be merged", errs.ErrConflict)
	}
	if target.MemberCount+source.MemberCount > 200 {
		return nil, nil, fmt.Errorf("%w: merged case would exceed 200 members", errs.ErrConflict)
	}
	return target, source, nil
}

func (u *Usecase) MergeCases(ctx context.Context, targetID, sourceID uint64, reason string, userID, targetVersion, sourceVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: merge reason required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		target, source, err := u.loadMergePair(txCtx, targetID, sourceID)
		if err != nil {
			return err
		}
		if targetVersion > 0 && target.RowVersion != targetVersion {
			return errs.ErrConflict
		}
		if sourceVersion > 0 && source.RowVersion != sourceVersion {
			return errs.ErrConflict
		}
		members, err := u.repo.ListCaseMembers(txCtx, source.ID)
		if err != nil {
			return err
		}
		ids := make([]uint64, 0, len(members))
		sev := target.PeakSeverity
		prio := target.Priority
		for _, ep := range members {
			ids = append(ids, ep.ID)
			sev = maxSeverity(sev, ep.Severity)
			prio = moreUrgent(prio, priorityForEpisode(&ep).priority)
		}
		if _, err := u.repo.MoveCaseMembers(txCtx, source.ID, target.ID, ids); err != nil {
			return err
		}
		now := u.now().UTC()
		if err := u.repo.UpdateCase(txCtx, target.ID, target.RowVersion, map[string]any{
			"member_count": target.MemberCount + len(members), "analysis_version": nextAnalysisVersion(target),
			"max_active_severity": maxSeverity(target.MaxActiveSeverity, sev),
			"peak_severity":       sev, "priority": prio, "peak_priority": moreUrgent(target.PeakPriority, prio), "last_changed_at": now,
		}); err != nil {
			return err
		}
		if err := u.repo.SupersedeCaseReports(txCtx, target.ID, now, "merge"); err != nil {
			return err
		}
		if err := u.repo.SupersedeCaseReports(txCtx, source.ID, now, "merge"); err != nil {
			return err
		}
		mergedInto := target.ID
		if err := u.repo.UpdateCase(txCtx, source.ID, source.RowVersion, map[string]any{
			"status": model.CaseStatusMerged, "merged_into_case_id": mergedInto, "last_changed_at": now,
		}); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, target.Scope, target.ID, "merged", userID, map[string]any{
			"source_case_id": source.ID, "moved_members": len(members), "reason": reason,
		}, now); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, source.Scope, source.ID, model.CaseEventStatus, userID, map[string]any{
			"from_status": source.Status, "to_status": model.CaseStatusMerged, "merged_into_case_id": target.ID, "reason": reason,
		}, now); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, target.ID)
		if err == nil {
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("merged") })
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SplitPreview describes the effect of splitting a subset of episodes.
type SplitPreview struct {
	CaseID            uint64   `json:"case_id"`
	SelectedIDs       []uint64 `json:"selected_episode_ids"`
	RemainingIDs      []uint64 `json:"remaining_episode_ids"`
	NewPriority       string   `json:"new_priority"`
	RemainingPriority string   `json:"remaining_priority"`
}

func (u *Usecase) PreviewSplit(ctx context.Context, caseID uint64, episodeIDs []uint64) (*SplitPreview, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	c, selected, remaining, err := u.loadSplit(ctx, caseID, episodeIDs)
	if err != nil {
		return nil, err
	}
	return &SplitPreview{
		CaseID: c.ID, SelectedIDs: episodeIDsOf(selected), RemainingIDs: episodeIDsOf(remaining),
		NewPriority: priorityForMembers(selected), RemainingPriority: priorityForMembers(remaining),
	}, nil
}

func (u *Usecase) loadSplit(ctx context.Context, caseID uint64, episodeIDs []uint64) (*model.Case, []model.Episode, []model.Episode, error) {
	if caseID == 0 || len(episodeIDs) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: case id and non-empty episode subset required", errs.ErrInvalid)
	}
	c, err := u.repo.GetCaseByID(ctx, caseID)
	if err != nil {
		return nil, nil, nil, err
	}
	if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
		return nil, nil, nil, fmt.Errorf("%w: closed or merged case cannot be split", errs.ErrConflict)
	}
	members, err := u.repo.ListCaseMembers(ctx, caseID)
	if err != nil {
		return nil, nil, nil, err
	}
	want := map[uint64]struct{}{}
	for _, id := range episodeIDs {
		want[id] = struct{}{}
	}
	if len(want) != len(episodeIDs) {
		return nil, nil, nil, fmt.Errorf("%w: duplicate episode ids in split", errs.ErrInvalid)
	}
	selected := make([]model.Episode, 0, len(want))
	remaining := make([]model.Episode, 0, len(members))
	for _, ep := range members {
		if _, ok := want[ep.ID]; ok {
			selected = append(selected, ep)
			delete(want, ep.ID)
		} else {
			remaining = append(remaining, ep)
		}
	}
	if len(want) > 0 {
		return nil, nil, nil, fmt.Errorf("%w: selected episode does not belong to case", errs.ErrInvalid)
	}
	if len(selected) == 0 || len(remaining) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: split must be a non-empty proper subset", errs.ErrInvalid)
	}
	return c, selected, remaining, nil
}

func (u *Usecase) SplitCase(ctx context.Context, caseID uint64, episodeIDs []uint64, reason string, userID, expectedVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: split reason required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, selected, remaining, err := u.loadSplit(txCtx, caseID, episodeIDs)
		if err != nil {
			return err
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		now := u.now().UTC()
		start := selected[0].StartSec
		for _, ep := range selected[1:] {
			if ep.StartSec < start {
				start = ep.StartSec
			}
		}
		decision, _ := json.Marshal(map[string]any{"strategy": "manual_split", "from_case_id": c.ID, "reason": reason})
		newCase := &model.Case{
			Scope: c.Scope, PartitionKey: c.PartitionKey, Anchor: c.Anchor, FaultFamily: c.FaultFamily, AnalysisVersion: 1,
			InvestigationStrategy: c.InvestigationStrategy,
			MaxActiveSeverity:     maxSeverityOf(selected), PeakSeverity: maxSeverityOf(selected),
			Priority: priorityForMembers(selected), PeakPriority: priorityForMembers(selected),
			DecisionJSON: string(decision), Status: model.CaseStatusOpen, MemberCount: len(selected),
			StartedAt: time.Unix(start, 0).UTC(), FirstMemberAt: time.Unix(start, 0).UTC(), LastChangedAt: now, RowVersion: 1,
		}
		if err := u.repo.CreateCase(txCtx, newCase); err != nil {
			return err
		}
		if _, err := u.repo.MoveCaseMembers(txCtx, c.ID, newCase.ID, episodeIDsOf(selected)); err != nil {
			return err
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, map[string]any{
			"member_count": len(remaining), "analysis_version": nextAnalysisVersion(c),
			"max_active_severity": maxSeverityOf(remaining),
			"peak_severity":       maxSeverityOf(remaining), "priority": priorityForMembers(remaining),
			"last_changed_at": now,
		}); err != nil {
			return err
		}
		if err := u.repo.SupersedeCaseReports(txCtx, c.ID, now, "split"); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventMemberRemoved, userID, map[string]any{
			"new_case_id": newCase.ID, "episode_ids": episodeIDsOf(selected), "reason": reason,
		}, now); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, newCase.Scope, newCase.ID, model.CaseEventCreated, userID, map[string]any{
			"split_from_case_id": c.ID, "episode_ids": episodeIDsOf(selected), "reason": reason,
		}, now); err != nil {
			return err
		}
		uid := userID
		if err := u.repo.CreateCaseExclusion(txCtx, &model.CaseExclusion{
			Scope: c.Scope, CaseAID: c.ID, CaseBID: newCase.ID, Reason: reason, CreatedBy: &uid,
		}); err != nil {
			return err
		}
		out = newCase
		dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("split") })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// BeginObservation starts the 5-minute observation window after all members
// have a terminal source state.
func (u *Usecase) BeginObservation(ctx context.Context, id, userID, expectedVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
			return fmt.Errorf("%w: case is %s", errs.ErrConflict, c.Status)
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		members, err := u.repo.ListCaseMembers(txCtx, id)
		if err != nil {
			return err
		}
		if len(members) == 0 {
			return fmt.Errorf("%w: case has no members", errs.ErrConflict)
		}
		for _, ep := range members {
			if ep.State != model.EpisodeStateResolved {
				return fmt.Errorf("%w: member episode %d is not resolved", errs.ErrConflict, ep.ID)
			}
		}
		now := u.now().UTC()
		until := now.Add(5 * time.Minute)
		recovered := now
		if c.RecoveredAt != nil {
			recovered = *c.RecoveredAt
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, map[string]any{
			"status": model.CaseStatusObserving, "recovered_at": recovered, "observation_until": until, "last_changed_at": now,
		}); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventStatus, userID, map[string]any{
			"from_status": c.Status, "to_status": model.CaseStatusObserving, "observation_until": until.Format(time.RFC3339),
		}, now); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, c.ID)
		if err == nil {
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("observing") })
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (u *Usecase) MarkPendingClose(ctx context.Context, id, userID, expectedVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status != model.CaseStatusObserving {
			return fmt.Errorf("%w: case is not observing", errs.ErrConflict)
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		now := u.now().UTC()
		if c.ObservationUntil != nil && now.Before(*c.ObservationUntil) {
			return fmt.Errorf("%w: observation window has not elapsed", errs.ErrConflict)
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, map[string]any{
			"status": model.CaseStatusPendingClose, "last_changed_at": now,
		}); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventStatus, userID, map[string]any{
			"from_status": model.CaseStatusObserving, "to_status": model.CaseStatusPendingClose,
		}, now); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, c.ID)
		if err == nil {
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("pending_close") })
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func episodeIDsOf(eps []model.Episode) []uint64 {
	out := make([]uint64, 0, len(eps))
	for _, ep := range eps {
		out = append(out, ep.ID)
	}
	return out
}

func priorityForMembers(members []model.Episode) string {
	if len(members) == 0 {
		return model.CasePriorityP3
	}
	best := priorityForEpisode(&members[0])
	for i := 1; i < len(members); i++ {
		d := priorityForEpisode(&members[i])
		if priorityRank(d.priority) < priorityRank(best.priority) {
			best = d
		}
	}
	return best.priority
}

func maxSeverityOf(members []model.Episode) string {
	if len(members) == 0 {
		return ""
	}
	out := members[0].Severity
	for i := 1; i < len(members); i++ {
		out = maxSeverity(out, members[i].Severity)
	}
	return out
}

func (u *Usecase) GetPostmortem(ctx context.Context, caseID uint64) (*model.CasePostmortem, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 {
		return nil, fmt.Errorf("%w: case id required", errs.ErrInvalid)
	}
	if _, err := u.repo.GetCaseByID(ctx, caseID); err != nil {
		return nil, err
	}
	return u.repo.GetCasePostmortem(ctx, caseID)
}

// UpsertPostmortem records the retrospective for a closed case. Root cause
// may explicitly remain undetermined.
func (u *Usecase) UpsertPostmortem(ctx context.Context, caseID uint64, actorID uint64, in PostmortemInput) (*model.CasePostmortem, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || actorID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	status := strings.ToLower(strings.TrimSpace(in.RootCauseStatus))
	if status == "" {
		status = model.PostmortemRootCauseUnknown
	}
	if status != model.PostmortemRootCauseConfirmed && status != model.PostmortemRootCauseUnknown {
		return nil, fmt.Errorf("%w: invalid root cause status %q", errs.ErrInvalid, status)
	}
	if strings.TrimSpace(in.Conclusion) == "" {
		return nil, fmt.Errorf("%w: conclusion required", errs.ErrInvalid)
	}
	var out *model.CasePostmortem
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, caseID)
		if err != nil {
			return err
		}
		if c.Status != model.CaseStatusClosed {
			return fmt.Errorf("%w: postmortem requires a closed case", errs.ErrConflict)
		}
		now := u.now().UTC()
		uid := actorID
		pm := &model.CasePostmortem{
			Scope: c.Scope, CaseID: caseID, RootCauseStatus: status, Conclusion: strings.TrimSpace(in.Conclusion),
			ActualImpact: strings.TrimSpace(in.ActualImpact), ActionsJSON: in.ActionsJSON, PreventionJSON: in.PreventionJSON,
			MergeCorrect: in.MergeCorrect, AIUseful: in.AIUseful, EvidenceGaps: strings.TrimSpace(in.EvidenceGaps),
			CreatedBy: &uid, UpdatedBy: &uid,
		}
		if pm.ActionsJSON == "" {
			pm.ActionsJSON = "[]"
		}
		if pm.PreventionJSON == "" {
			pm.PreventionJSON = "[]"
		}
		existing, getErr := u.repo.GetCasePostmortem(txCtx, caseID)
		if getErr != nil && !errors.Is(getErr, errs.ErrNotFound) {
			return getErr
		}
		if existing != nil {
			pm.ID = existing.ID
			pm.CreatedAt = existing.CreatedAt
			pm.CreatedBy = existing.CreatedBy
		}
		if err := u.repo.UpsertCasePostmortem(txCtx, pm); err != nil {
			return err
		}
		out = pm
		out.UpdatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GenerateAIReport queues one case-level AI investigation report. The report
// row is returned immediately in pending state; the worker runs in the
// background and updates the same row. It never changes alert/case state.
func (u *Usecase) GenerateAIReport(ctx context.Context, caseID, actorID uint64) (*model.CaseReport, error) {
	return u.GenerateAIReportWithActor(ctx, caseID, ReportActor{UserID: actorID, Role: "user", TenantID: "default"})
}

// GenerateAIReportWithActor queues an AI report with a frozen case snapshot
// and permission context for the requesting actor.
func (u *Usecase) GenerateAIReportWithActor(ctx context.Context, caseID uint64, actor ReportActor) (*model.CaseReport, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if u.aiWorker == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || actor.UserID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	c, err := u.repo.GetCaseByID(ctx, caseID)
	if err != nil {
		return nil, err
	}
	if !actorCanAccessScope(actor, c.Scope) {
		return nil, errs.ErrForbidden
	}
	members, err := u.repo.ListCaseMembers(ctx, caseID)
	if err != nil {
		return nil, err
	}
	events, err := u.repo.ListCaseEvents(ctx, caseID)
	if err != nil {
		return nil, err
	}
	resources, err := u.repo.ListCaseResourceMatches(ctx, caseID)
	if err != nil {
		return nil, err
	}
	av := analysisVersionOf(c)
	existingReports, err := u.repo.ListCaseReports(ctx, caseID)
	if err != nil {
		return nil, err
	}
	for i := range existingReports {
		r := &existingReports[i]
		if r.SupersededAt != nil || r.AnalysisVersion != av {
			continue
		}
		if r.Kind == model.CaseReportKindAI && (r.Status == model.CaseReportStatusPending || r.Status == model.CaseReportStatusRunning) {
			return r, nil
		}
	}
	runNo, err := u.repo.NextCaseReportRunNo(ctx, caseID, av)
	if err != nil {
		return nil, err
	}
	return u.queueAIReport(ctx, c, members, events, resources, actor, runNo, model.CaseReportTriggerManual, av)
}

func (u *Usecase) queueAIReport(ctx context.Context, c *model.Case, members []model.Episode, events []model.CaseEvent, resources []model.ResourceMatch, actor ReportActor, runNo int, trigger string, av int) (*model.CaseReport, error) {
	if trigger == "" {
		trigger = model.CaseReportTriggerManual
	}
	nowCreate := u.now().UTC()
	windowStart := time.Unix(membersStart(members, c), 0).UTC()
	windowEnd := nowCreate
	if c.ClosedAt != nil {
		windowEnd = c.ClosedAt.UTC()
	}
	propagation, propErr := u.propagationSnapshot(ctx, resources, windowStart, windowEnd)
	if propErr != nil {
		logPropagationFailure(propErr)
	}
	var createdBy *uint64
	if actor.UserID > 0 {
		uid := actor.UserID
		createdBy = &uid
	}
	rep := &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: av, RunNo: runNo, CaseVersion: c.RowVersion,
		FrozenContextJSON:     buildFrozenContext(c, members, resources, propagation, nowCreate),
		FrozenPermissionsJSON: buildFrozenPermissions(c, actor, nowCreate),
		Kind:                  model.CaseReportKindAI, Trigger: trigger, Status: model.CaseReportStatusPending,
		Summary: "AI 案例调查排队中", RootCause: "", PinpointedTarget: "{}",
		RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}",
		SuggestedJSON: "[]", ConfidenceFactors: "{}", CreatedBy: createdBy,
	}
	quotaExceeded, err := u.repo.CreateCaseAIReportWithQuota(ctx, rep, u.aiDailyLimit, nowCreate)
	if err != nil {
		if errors.Is(err, errs.ErrConflict) && trigger != model.CaseReportTriggerAutomatic {
			// Another replica won the same run_no race; return its active report.
			if rows, listErr := u.repo.ListCaseReports(ctx, c.ID); listErr == nil {
				for i := range rows {
					if rows[i].AnalysisVersion == av && rows[i].SupersededAt == nil &&
						rows[i].Kind == model.CaseReportKindAI && (rows[i].Status == model.CaseReportStatusPending || rows[i].Status == model.CaseReportStatusRunning) {
						return &rows[i], nil
					}
				}
				if len(rows) > 0 {
					return &rows[0], nil
				}
			}
		}
		return nil, err
	}
	if quotaExceeded {
		prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusSkipped)
		return rep, nil
	}
	dbx.AfterCommit(ctx, func() { prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusPending) })
	worker := u.aiWorker
	sem := u.aiSem
	timeout := u.aiTimeout
	budgetKey := fmt.Sprintf("case_ai:%d", rep.ID)
	budgetOwner := fmt.Sprintf("case-ai-slot:%d", rep.ID)
	sharedAcquired := false
	releaseBudget := func() {
		if sharedAcquired && u.budget != nil {
			if err := u.budget.Release(context.Background(), budgetKey, budgetOwner); err != nil {
				slog.Default().Warn("case AI investigation budget release failed", slog.Any("err", err))
			}
		}
	}
	markSkipped := func(reason string) (*model.CaseReport, error) {
		_ = u.repo.UpdateCaseReport(ctx, rep.ID, map[string]any{
			"status": model.CaseReportStatusSkipped, "status_reason": reason,
		})
		rep.Status = model.CaseReportStatusSkipped
		rep.StatusReason = reason
		prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusSkipped)
		return rep, nil
	}
	if u.budget != nil && u.budgetLimit > 0 {
		ok, berr := u.budget.Acquire(ctx, budgetKey, budget.KindCaseAI, budgetOwner, u.budgetLimit, nowCreate, nowCreate.Add(timeout+5*time.Minute))
		if berr != nil {
			slog.Default().Warn("case AI shared budget acquire failed", slog.Any("err", berr))
			return markSkipped("shared_concurrency_unavailable")
		}
		if !ok {
			return markSkipped("shared_concurrency_limit")
		}
		sharedAcquired = true
	}
	if u.budget == nil && u.aiMaxConcurrent > 0 {
		active, countErr := u.repo.CountActiveCaseReports(ctx, model.CaseReportKindAI, u.now().UTC())
		if countErr != nil {
			releaseBudget()
			return nil, countErr
		}
		if active >= int64(u.aiMaxConcurrent) {
			releaseBudget()
			return markSkipped("global_concurrency_limit")
		}
	}
	if sem != nil {
		select {
		case sem <- struct{}{}:
		default:
			releaseBudget()
			return markSkipped("concurrency_limit")
		}
	}
	workerID := fmt.Sprintf("case-ai-%d", time.Now().UTC().UnixNano())
	nowClaim := u.now().UTC()
	claimed, err := u.repo.ClaimCaseReport(ctx, rep.ID, workerID, nowClaim, nowClaim.Add(timeout+5*time.Minute))
	if err != nil {
		releaseBudget()
		if sem != nil {
			<-sem
		}
		return nil, err
	}
	if !claimed {
		releaseBudget()
		if sem != nil {
			<-sem
		}
		// Another replica claimed this report row; return its latest state.
		if rows, listErr := u.repo.ListCaseReports(ctx, c.ID); listErr == nil {
			for i := range rows {
				if rows[i].ID == rep.ID {
					return &rows[i], nil
				}
			}
		}
		return rep, nil
	}
	rep.Status = model.CaseReportStatusRunning
	prompt := buildCasePrompt(c, members, events)
	memberIDs := make([]uint64, 0, len(members))
	for _, ep := range members {
		memberIDs = append(memberIDs, ep.ID)
	}
	go func() {
		defer releaseBudget()
		u.runAIReport(rep.ID, prompt, memberIDs, worker, sem, timeout)
	}()
	return rep, nil
}

func (u *Usecase) runAIReport(reportID uint64, prompt string, memberIDs []uint64, spawner AIWorker, sem chan struct{}, timeout time.Duration) {
	if sem != nil {
		defer func() { <-sem }()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	worker, err := spawner.SpawnWorker(ctx, chatruntime.SpawnRequest{
		AgentName: "incident-investigator", Prompt: prompt, Background: false,
		SessionKind: "investigation", Locale: "zh",
	})
	updateCtx, updateCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer updateCancel()
	if err != nil {
		u.updateReportWithRetry(updateCtx, reportID, map[string]any{
			"status": model.CaseReportStatusFailed, "status_reason": err.Error(),
			"lease_owner": "", "lease_until": nil,
		})
		prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusFailed)
		return
	}
	if worker == nil || worker.Status != chatruntime.WorkerStatusCompleted {
		reason := "worker did not complete"
		if worker != nil && worker.Err != "" {
			reason = worker.Err
		}
		fields := map[string]any{"status": model.CaseReportStatusFailed, "status_reason": reason, "lease_owner": "", "lease_until": nil}
		if worker != nil {
			fields["worker_id"] = worker.ID
		}
		u.updateReportWithRetry(updateCtx, reportID, fields)
		prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusFailed)
		return
	}
	summary := worker.Result
	if len(summary) > 1024 {
		summary = summary[:1024]
	}
	sessionID := worker.SessionID
	evidenceMode := u.evidenceReader != nil
	var sources []model.EvidenceSource
	var collectIssues []string
	toolCalls := 0
	if evidenceMode && sessionID != "" {
		sources, collectIssues, _, toolCalls = investigator.CollectEvidence(context.Background(), u.evidenceReader, sessionID)
	}
	fields := map[string]any{
		"status": model.CaseReportStatusReady, "status_reason": "", "summary": summary,
		"root_cause": "", "findings_md": worker.Result, "ready_at": u.now().UTC(),
		"evidence_check_json": `{}`,
		"worker_id":           worker.ID, "audit_session_id": sessionID,
		"lease_owner": "", "lease_until": nil,
	}
	if toolCalls > 0 {
		fields["tool_call_count"] = toolCalls
	}
	applyStructuredAIResult(fields, worker.Result, memberIDs, sources, collectIssues, evidenceMode)
	u.updateReportWithRetry(updateCtx, reportID, fields)
	prom.IncAlertCaseReport(model.CaseReportKindAI, model.CaseReportStatusReady)
}

type aiCaseExtract struct {
	RootCause        string                        `json:"root_cause"`
	RootCauseSources []string                      `json:"root_cause_source_ids"`
	AffectedWindow   string                        `json:"affected_window"`
	Evidence         []model.InvestigationEvidence `json:"evidence"`
	SuggestedActions []map[string]any              `json:"suggested_actions"`
	Confidence       *float64                      `json:"confidence"`
}

func applyStructuredAIResult(fields map[string]any, result string, memberIDs []uint64, sources []model.EvidenceSource, collectIssues []string, evidenceMode bool) {
	check := model.EvidenceCheck{
		Version: 1, Status: "incomplete",
		RootCause: model.EvidenceReference{SourceIDs: []string{}, Status: "unverified"},
		Sources:   append([]model.EvidenceSource{}, sources...),
		Issues:    []string{"ai_output_requires_manual_verification"},
	}
	check.Issues = append(check.Issues, collectIssues...)
	finalize := func() {
		if b, err := json.Marshal(check); err == nil {
			fields["evidence_check_json"] = string(b)
		}
	}
	block := extractAIJSONBlock(result)
	if block == "" {
		check.Issues = append(check.Issues, "structured_extraction_unavailable")
		finalize()
		return
	}
	var ex aiCaseExtract
	if err := json.Unmarshal([]byte(block), &ex); err != nil {
		check.Issues = append(check.Issues, "structured_extraction_invalid")
		finalize()
		return
	}
	rootCause := strings.TrimSpace(ex.RootCause)
	if evidenceMode {
		rootRef := investigator.CheckEvidenceReference(ex.RootCauseSources, sources)
		check.RootCause = rootRef
		if rootCause != "" && (rootRef.Status != "traceable" || len(ex.RootCauseSources) == 0) {
			check.Issues = appendIssueUnique(check.Issues, "root_cause_sources_unverified")
			check.Issues = append(check.Issues, rootRef.Issues...)
			rootCause = ""
		}
	} else {
		allowed := map[string]struct{}{}
		for _, id := range memberIDs {
			allowed[fmt.Sprintf("episode:%d", id)] = struct{}{}
			allowed[fmt.Sprintf("member:%d", id)] = struct{}{}
		}
		refs := make([]string, 0, len(ex.RootCauseSources))
		valid := true
		for _, ref := range ex.RootCauseSources {
			ref = strings.TrimSpace(ref)
			refs = append(refs, ref)
			if _, ok := allowed[ref]; !ok {
				valid = false
			}
		}
		if rootCause != "" && (len(refs) == 0 || !valid) {
			valid = false
		}
		if len(refs) > 0 {
			check.RootCause.SourceIDs = refs
		}
		if valid && rootCause != "" {
			check.RootCause.Status = "traceable"
		} else if rootCause != "" {
			check.RootCause.Issues = []string{"unknown_source"}
			check.Issues = appendIssueUnique(check.Issues, "root_cause_sources_unverified")
			rootCause = ""
		}
	}
	validEvidence := make([]model.InvestigationEvidence, 0, len(ex.Evidence))
	for _, item := range ex.Evidence {
		var ref model.EvidenceReference
		if evidenceMode {
			ref = investigator.CheckEvidenceReference(item.SourceIDs, sources)
		} else {
			allowed := map[string]struct{}{}
			for _, id := range memberIDs {
				allowed[fmt.Sprintf("episode:%d", id)] = struct{}{}
				allowed[fmt.Sprintf("member:%d", id)] = struct{}{}
			}
			ok := len(item.SourceIDs) > 0
			for _, id := range item.SourceIDs {
				if _, found := allowed[strings.TrimSpace(id)]; !found {
					ok = false
				}
			}
			ref = model.EvidenceReference{SourceIDs: append([]string(nil), item.SourceIDs...), Status: "unverified"}
			if ok {
				ref.Status = "traceable"
			}
		}
		if ref.Status != "traceable" {
			check.Issues = appendIssueUnique(check.Issues, "evidence_source_unverified")
			continue
		}
		item.EvidenceReference = ref
		item.Step = len(validEvidence) + 1
		if evidenceMode {
			tools := ""
			for _, source := range sources {
				for _, id := range item.SourceIDs {
					if source.ID == strings.TrimSpace(id) && source.Tool != "" && !strings.Contains(tools, source.Tool) {
						if tools != "" {
							tools += ", "
						}
						tools += source.Tool
					}
				}
			}
			item.Tool = tools
		} else {
			item.Tool = ""
		}
		validEvidence = append(validEvidence, item)
	}
	if rootCause != "" && check.RootCause.Status == "traceable" {
		check.Status = "partial"
	}
	if b, err := json.Marshal(check); err == nil {
		fields["evidence_check_json"] = string(b)
	}
	if rootCause != "" {
		fields["root_cause"] = rootCause
	}
	if strings.TrimSpace(ex.AffectedWindow) != "" {
		fields["affected_window"] = strings.TrimSpace(ex.AffectedWindow)
	}
	if b, err := json.Marshal(validEvidence); err == nil {
		fields["evidence_json"] = string(b)
	}
	if b, err := json.Marshal(ex.SuggestedActions); err == nil {
		fields["suggested_actions_json"] = string(b)
	}
	if ex.Confidence != nil {
		c := *ex.Confidence
		if c > 1 {
			c = c / 100
		}
		if c > 1 {
			c = 1
		}
		if c < 0 {
			c = 0
		}
		fields["confidence"] = c
	}
}

func appendIssueUnique(issues []string, issue string) []string {
	for _, existing := range issues {
		if existing == issue {
			return issues
		}
	}
	return append(issues, issue)
}

func extractAIJSONBlock(result string) string {
	start := strings.Index(result, "```json")
	if start >= 0 {
		rest := result[start+len("```json"):]
		if end := strings.Index(rest, "```"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	start = strings.Index(result, "{")
	end := strings.LastIndex(result, "}")
	if start < 0 || end <= start || end-start > 64*1024 {
		return ""
	}
	return strings.TrimSpace(result[start : end+1])
}

func (u *Usecase) updateReportWithRetry(ctx context.Context, reportID uint64, fields map[string]any) {
	for attempt := 0; attempt < 8; attempt++ {
		if err := u.repo.UpdateCaseReport(ctx, reportID, fields); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func buildCasePrompt(c *model.Case, members []model.Episode, events []model.CaseEvent) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请对故障事件 #%d 做只读根因分析。不要修改任何告警、案例、配置或工单；无法核实的结论必须标记未知。\n\n", c.ID)
	fmt.Fprintf(&b, "## 事件\n- 状态: %s\n- 优先级: %s (峰值 %s)\n- 锚点: %s\n- 故障族: %s\n- 成员数: %d\n\n", c.Status, c.Priority, c.PeakPriority, c.Anchor, c.FaultFamily, len(members))
	b.WriteString("## 成员轮次\n")
	for _, ep := range members {
		fmt.Fprintf(&b, "- episode=%d rule=%s severity=%s state=%s observed=%d\n", ep.ID, ep.RuleName, ep.Severity, ep.State, ep.ObservedCount)
	}
	b.WriteString("\n## 时间线\n")
	for _, ev := range events {
		fmt.Fprintf(&b, "- %s at %s\n", ev.EventType, ev.OccurredAt.UTC().Format(time.RFC3339))
	}
	b.WriteString("\n输出 Markdown：已观测事实、候选原因与反证、影响、证据缺口、下一步核验。\n")
	return b.String()
}

// RecoverAIReportsOnce reclaims pending reports and expired running leases
// and dispatches them to the worker. It is safe to run on every replica.
func (u *Usecase) RecoverAIReportsOnce(ctx context.Context, limit int) (int, error) {
	if u == nil || u.repo == nil || u.aiWorker == nil {
		return 0, nil
	}
	spawner, sem, timeout := u.aiWorker, u.aiSem, u.aiTimeout
	now := u.now().UTC()
	rows, err := u.repo.ListRecoverableCaseReports(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	for i := range rows {
		rep := rows[i]
		if u.budget == nil && u.aiMaxConcurrent > 0 {
			active, countErr := u.repo.CountActiveCaseReports(ctx, model.CaseReportKindAI, now)
			if countErr != nil {
				return dispatched, countErr
			}
			if active >= int64(u.aiMaxConcurrent) {
				break
			}
		}
		if sem != nil {
			select {
			case sem <- struct{}{}:
			default:
				continue
			}
		}
		budgetKey := fmt.Sprintf("case_ai:%d", rep.ID)
		budgetOwner := fmt.Sprintf("case-ai-recover-slot:%d", rep.ID)
		sharedAcquired := false
		if u.budget != nil && u.budgetLimit > 0 {
			ok, berr := u.budget.Acquire(ctx, budgetKey, budget.KindCaseAI, budgetOwner, u.budgetLimit, now, now.Add(timeout+5*time.Minute))
			if berr != nil || !ok {
				if berr != nil {
					slog.Default().Warn("case AI recovery shared budget acquire failed", slog.Any("err", berr))
				}
				if sem != nil {
					<-sem
				}
				continue
			}
			sharedAcquired = true
		}
		releaseBudget := func() {
			if sharedAcquired && u.budget != nil {
				if err := u.budget.Release(context.Background(), budgetKey, budgetOwner); err != nil {
					slog.Default().Warn("case AI recovery budget release failed", slog.Any("err", err))
				}
			}
		}
		releaseAll := func() {
			releaseBudget()
			if sem != nil {
				<-sem
			}
		}
		workerID := fmt.Sprintf("case-ai-recover-%d-%d", time.Now().UTC().UnixNano(), i)
		claimed, err := u.repo.ClaimCaseReport(ctx, rep.ID, workerID, now, now.Add(timeout+5*time.Minute))
		if err != nil || !claimed {
			releaseAll()
			continue
		}
		fail := func(reason string) {
			_ = u.repo.UpdateCaseReport(ctx, rep.ID, map[string]any{
				"status": model.CaseReportStatusFailed, "status_reason": reason, "lease_owner": "", "lease_until": nil,
			})
			releaseAll()
		}
		cancel := func(reason string) {
			_ = u.repo.UpdateCaseReport(ctx, rep.ID, map[string]any{
				"status": model.CaseReportStatusSkipped, "status_reason": reason, "lease_owner": "", "lease_until": nil,
			})
			releaseAll()
		}
		c, err := u.repo.GetCaseByID(ctx, rep.CaseID)
		if err != nil {
			fail(err.Error())
			continue
		}
		if rep.AnalysisVersion > 0 && rep.AnalysisVersion != analysisVersionOf(c) {
			cancel("superseded_analysis_version")
			continue
		}
		members, err := u.repo.ListCaseMembers(ctx, rep.CaseID)
		if err != nil {
			fail(err.Error())
			continue
		}
		if rep.Trigger == model.CaseReportTriggerAutomatic {
			if c.Status != model.CaseStatusOpen && c.Status != model.CaseStatusAcknowledged {
				cancel("case_not_active")
				continue
			}
			if c.Priority == model.CasePriorityP4 {
				cancel("priority_manual_only")
				continue
			}
			active := false
			for j := range members {
				if members[j].State == model.EpisodeStateFiring {
					active = true
					break
				}
			}
			if !active {
				cancel("case_not_active")
				continue
			}
		}
		events, err := u.repo.ListCaseEvents(ctx, rep.CaseID)
		if err != nil {
			fail(err.Error())
			continue
		}
		memberIDs := make([]uint64, 0, len(members))
		for _, ep := range members {
			memberIDs = append(memberIDs, ep.ID)
		}
		go func() {
			defer releaseBudget()
			u.runAIReport(rep.ID, buildCasePrompt(c, members, events), memberIDs, spawner, sem, timeout)
		}()
		dispatched++
	}
	return dispatched, nil
}

func (u *Usecase) ClaimCase(ctx context.Context, id, userID, expectedVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
			return fmt.Errorf("%w: case is %s", errs.ErrConflict, c.Status)
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		if c.OwnerUserID != nil && *c.OwnerUserID != userID {
			return fmt.Errorf("%w: case already owned by another user", errs.ErrConflict)
		}
		now := u.now().UTC()
		fields := map[string]any{
			"owner_user_id": userID, "status": model.CaseStatusAcknowledged, "last_changed_at": now,
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, fields); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventClaimed, userID, map[string]any{
			"from_status": c.Status, "to_status": model.CaseStatusAcknowledged,
		}, now); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, c.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AdjustPriority applies a manual priority override with an auditable reason.
func (u *Usecase) AdjustPriority(ctx context.Context, id uint64, priority, reason string, userID, expectedVersion uint64) (*model.Case, error) {
	return u.AdjustPriorityWithOptions(ctx, id, priority, reason, userID, expectedVersion, PriorityOverrideOptions{})
}

// AdjustPriorityWithOptions applies a manual override with evidence, expiry
// and conflict-review protection. Manual raises act as a floor while valid;
// lowering below the latest stored evidence requires ConflictReviewed.
func (u *Usecase) AdjustPriorityWithOptions(ctx context.Context, id uint64, priority, reason string, userID, expectedVersion uint64, opts PriorityOverrideOptions) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	priority = strings.ToUpper(strings.TrimSpace(priority))
	if !validCasePriority(priority) {
		return nil, fmt.Errorf("%w: invalid priority %q", errs.ErrInvalid, priority)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: reason required", errs.ErrInvalid)
	}
	now := u.now().UTC()
	// Every manual override has a deadline. Callers may choose it; otherwise
	// the pilot default is four hours and a later evaluation recalculates.
	var expires *time.Time
	if opts.ExpiresAt != nil && !opts.ExpiresAt.IsZero() {
		t := opts.ExpiresAt.UTC()
		if !t.After(now) {
			return nil, fmt.Errorf("%w: manual priority expiry must be in the future", errs.ErrInvalid)
		}
		expires = &t
	} else {
		t := now.Add(4 * time.Hour)
		expires = &t
	}
	refs := append([]string(nil), opts.EvidenceRefs...)
	evidenceJSON, _ := json.Marshal(map[string]any{
		"evidence_refs": refs, "conflict_reviewed": opts.ConflictReviewed,
	})
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
			return fmt.Errorf("%w: case is %s", errs.ErrConflict, c.Status)
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		latest, latestErr := u.repo.LatestCasePriorityAssessment(txCtx, c.ID)
		if latestErr != nil && !errors.Is(latestErr, errs.ErrNotFound) {
			return latestErr
		}
		if latest != nil && priorityRank(priority) > priorityRank(latest.SuggestedPriority) && !opts.ConflictReviewed {
			return ErrPriorityConflictReviewRequired
		}
		peak := moreUrgent(c.PeakPriority, priority)
		uid := userID
		fields := map[string]any{
			"priority": priority, "peak_priority": peak, "priority_pending_review": false,
			"priority_manual": priority, "priority_manual_until": expires, "priority_manual_by": &uid,
			"priority_manual_reason": reason, "priority_manual_evidence_json": string(evidenceJSON),
			"priority_downgrade_candidate": "", "priority_downgrade_since": nil, "last_changed_at": now,
		}
		if expires == nil {
			fields["priority_manual_until"] = nil
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, fields); err != nil {
			return err
		}
		payload := map[string]any{
			"from": c.Priority, "to": priority, "reason": reason, "manual": true,
			"evidence_refs": refs, "expires_at": expires, "conflict_reviewed": opts.ConflictReviewed,
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventPriority, userID, payload, now); err != nil {
			return err
		}
		manual := priority
		assessment := &model.CasePriorityAssessment{
			Scope: c.Scope, CaseID: c.ID, CaseVersion: c.RowVersion + 1,
			PolicyVersion: "manual", InputsJSON: string(evidenceJSON), EvidenceRefsJSON: mustJSON(refs),
			EvidenceState: "manual", MatchedRule: "manual_override",
			SuggestedPriority: c.Priority, AppliedPriority: priority, PendingReview: false,
			ManualOverride: true, ManualPriority: manual, ActorType: model.ActorTypeUser, ActorID: &uid,
			Reason: reason, OccurredAt: now,
		}
		if err := u.repo.CreateCasePriorityAssessment(txCtx, assessment); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, c.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CloseCase closes a case only after all member episodes are resolved.
func (u *Usecase) CloseCase(ctx context.Context, id uint64, reason string, userID, expectedVersion uint64) (*model.Case, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 || userID == 0 {
		return nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: close reason required", errs.ErrInvalid)
	}
	var out *model.Case
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status != model.CaseStatusPendingClose {
			return fmt.Errorf("%w: case must be pending_close before closing", errs.ErrConflict)
		}
		if expectedVersion > 0 && c.RowVersion != expectedVersion {
			return errs.ErrConflict
		}
		members, err := u.repo.ListCaseMembers(txCtx, id)
		if err != nil {
			return err
		}
		for _, ep := range members {
			if ep.State == model.EpisodeStateFiring || ep.State == model.EpisodeStateSupersededUnverified {
				return fmt.Errorf("%w: member episode %d is still active or unverified", errs.ErrConflict, ep.ID)
			}
		}
		now := u.now().UTC()
		fields := map[string]any{
			"status": model.CaseStatusClosed, "closed_at": now, "last_changed_at": now,
		}
		if c.RecoveredAt == nil {
			fields["recovered_at"] = now
		}
		if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, fields); err != nil {
			return err
		}
		if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventClosed, userID, map[string]any{
			"reason": reason, "from_status": c.Status,
		}, now); err != nil {
			return err
		}
		out, err = u.repo.GetCaseByID(txCtx, c.ID)
		if err == nil {
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("closed") })
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (u *Usecase) appendEvent(ctx context.Context, scope string, caseID uint64, eventType string, userID uint64, payload map[string]any, at time.Time) error {
	seq, err := u.repo.NextCaseEventSeq(ctx, caseID)
	if err != nil {
		return err
	}
	blob, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	actor := model.ActorTypeUser
	var actorID *uint64
	if userID > 0 {
		uid := userID
		actorID = &uid
	} else {
		actor = model.ActorTypeSystem
	}
	return u.repo.CreateCaseEvent(ctx, &model.CaseEvent{
		Scope: scope, CaseID: caseID, Seq: seq, EventType: eventType,
		ActorType: actor, ActorID: actorID, PayloadJSON: string(blob), OccurredAt: at,
	})
}

func validCasePriority(p string) bool {
	return p == model.CasePriorityP0 || p == model.CasePriorityP1 || p == model.CasePriorityP2 ||
		p == model.CasePriorityP3 || p == model.CasePriorityP4
}
