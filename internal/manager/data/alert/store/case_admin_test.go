package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/contract"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestCaseUsecaseClaimPriorityCloseAndDetail(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:1", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		PriorityPendingReview: true, DecisionJSON: "{}", MemberCount: 1,
		StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "case-ep", SignalKey: "case-sig", RuleName: "DiskHigh",
		Severity: "warning", State: model.EpisodeStateFiring, FiringSeen: true,
		StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	ci := uint64(42)
	require.NoError(t, NewIngestRepo(repo.db).UpsertResourceMatches(ctx, []model.ResourceMatch{{
		Scope: "active:default", EpisodeID: ep.ID, Role: model.ResourceRoleTarget, Revision: "v1",
		Status: model.ResourceMatchMatched, EntityType: "device", CIID: &ci, PolicyVersion: "m2-resource-v1", EvidenceJSON: "{}",
	}}))

	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now.Add(time.Minute) })
	claimed, err := uc.ClaimCase(ctx, c.ID, 9, 1)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusAcknowledged, claimed.Status)
	require.NotNil(t, claimed.OwnerUserID)
	require.EqualValues(t, 9, *claimed.OwnerUserID)
	require.EqualValues(t, 2, claimed.RowVersion)

	_, err = uc.AdjustPriority(ctx, c.ID, "PX", "bad", 9, 0)
	require.Error(t, err)
	adjusted, err := uc.AdjustPriority(ctx, c.ID, "P1", "business impact confirmed", 9, claimed.RowVersion)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP1, adjusted.Priority)
	require.Equal(t, model.CasePriorityP1, adjusted.PeakPriority)
	require.False(t, adjusted.PriorityPendingReview)

	_, err = uc.BeginObservation(ctx, c.ID, 9, adjusted.RowVersion)
	require.Error(t, err, "firing member must block observation")
	require.NoError(t, repo.db.Model(&model.Episode{}).Where("id = ?", ep.ID).Update("state", model.EpisodeStateResolved).Error)
	observing, err := uc.BeginObservation(ctx, c.ID, 9, adjusted.RowVersion)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusObserving, observing.Status)
	_, err = uc.MarkPendingClose(ctx, c.ID, 9, observing.RowVersion)
	require.Error(t, err, "observation window must not elapse early")
	uc.SetClock(func() time.Time { return now.Add(10 * time.Minute) })
	pending, err := uc.MarkPendingClose(ctx, c.ID, 9, observing.RowVersion)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusPendingClose, pending.Status)
	closed, err := uc.CloseCase(ctx, c.ID, "verified recovered", 9, pending.RowVersion)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusClosed, closed.Status)
	require.NotNil(t, closed.ClosedAt)
	require.NotNil(t, closed.RecoveredAt)

	detail, err := uc.GetCase(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, detail.Members, 1)
	require.Len(t, detail.Resources, 1)
	require.Equal(t, model.ResourceMatchMatched, detail.Resources[0].Status)
	require.GreaterOrEqual(t, len(detail.Events), 3)

	list, err := uc.ListCases(ctx, model.CaseStatusClosed, "", 10, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	total, err := uc.CountCases(ctx, model.CaseStatusClosed, "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)

	rep, err := uc.GenerateBaselineReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, model.CaseReportKindDeterministic, rep.Kind)
	require.Equal(t, model.CaseReportStatusReady, rep.Status)
	require.Equal(t, 0, rep.RunNo)
	require.Empty(t, rep.RootCause)
	require.Contains(t, rep.FindingsMD, "尚未执行 AI 根因分析")
	require.Contains(t, rep.EvidenceCheckJSON, "deterministic_baseline_only")
	require.Contains(t, rep.EvidenceJSON, "episode_id")

	rep2, err := uc.GenerateBaselineReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, 1, rep2.RunNo)
	reports, err := uc.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, reports, 2)

	_, err = uc.GetPostmortem(ctx, c.ID)
	require.ErrorIs(t, err, errs.ErrNotFound)
	pm, err := uc.UpsertPostmortem(ctx, c.ID, 9, cases.PostmortemInput{
		RootCauseStatus: model.PostmortemRootCauseUnknown, Conclusion: "根因未确定",
		ActualImpact: "单节点磁盘告警", ActionsJSON: `["replace disk"]`, PreventionJSON: `["add monitoring"]`,
	})
	require.NoError(t, err)
	require.EqualValues(t, c.ID, pm.CaseID)
	require.Equal(t, model.PostmortemRootCauseUnknown, pm.RootCauseStatus)
	pm2, err := uc.UpsertPostmortem(ctx, c.ID, 10, cases.PostmortemInput{
		RootCauseStatus: model.PostmortemRootCauseConfirmed, Conclusion: "磁盘故障",
	})
	require.NoError(t, err)
	require.Equal(t, pm.ID, pm2.ID)
	got, err := uc.GetPostmortem(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.PostmortemRootCauseConfirmed, got.RootCauseStatus)
}

func TestCaseUsecaseMergeAndSplit(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	ir := NewIngestRepo(repo.db)
	_ = ir
	mkCase := func(anchor string) *model.Case {
		c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: anchor, FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
		require.NoError(t, cr.CreateCase(ctx, c))
		return c
	}
	c1 := mkCase("device:1")
	c2 := mkCase("device:2")
	ep1 := &model.Episode{Scope: "active:default", EpisodeKey: "m1", SignalKey: "ms1", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateResolved, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c1.ID}
	ep2 := &model.Episode{Scope: "active:default", EpisodeKey: "m2", SignalKey: "ms2", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateResolved, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c2.ID}
	require.NoError(t, ir.CreateEpisode(ctx, ep1))
	require.NoError(t, ir.CreateEpisode(ctx, ep2))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now.Add(time.Minute) })
	preview, err := uc.PreviewMerge(ctx, c1.ID, c2.ID)
	require.NoError(t, err)
	require.Equal(t, 1, preview.SourceMembers)
	merged, err := uc.MergeCases(ctx, c1.ID, c2.ID, "same device family", 9, 1, 1)
	require.NoError(t, err)
	require.Equal(t, 2, merged.MemberCount)
	source, err := cr.GetCaseByID(ctx, c2.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusMerged, source.Status)
	require.EqualValues(t, c1.ID, *source.MergedIntoCaseID)

	sp, err := uc.PreviewSplit(ctx, c1.ID, []uint64{ep2.ID})
	require.NoError(t, err)
	require.Len(t, sp.RemainingIDs, 1)
	newCase, err := uc.SplitCase(ctx, c1.ID, []uint64{ep2.ID}, "separate device", 9, merged.RowVersion)
	require.NoError(t, err)
	require.EqualValues(t, 1, newCase.MemberCount)
	old, err := cr.GetCaseByID(ctx, c1.ID)
	require.NoError(t, err)
	require.Equal(t, 1, old.MemberCount)
	members, err := cr.ListCaseMembers(ctx, newCase.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.EqualValues(t, ep2.ID, members[0].ID)
	excluded, err := cr.HasCaseExclusion(ctx, "active:default", c1.ID, newCase.ID)
	require.NoError(t, err)
	require.True(t, excluded)
	_, err = uc.MergeCases(ctx, c1.ID, newCase.ID, "try merge back", 9, 0, 0)
	require.Error(t, err, "split exclusion must block merge-back")
}

type fakeAIWorker struct{}

func (fakeAIWorker) SpawnWorker(_ context.Context, req chatruntime.SpawnRequest) (*chatruntime.Worker, error) {
	return &chatruntime.Worker{
		ID: "agent-test", SessionID: "sess-test", AgentName: req.AgentName,
		Status: chatruntime.WorkerStatusCompleted, Result: "# 分析\n已观测事实...",
	}, nil
}

func TestCaseUsecaseGenerateAIReport(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:1", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "ai-ep", SignalKey: "ai-sig", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateFiring, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	uc := cases.NewUsecase(cr)
	rep, err := uc.GenerateAIReport(ctx, c.ID, 9)
	require.EqualError(t, err, errs.ErrNotWiredYet.Error())
	uc.SetAIWorker(fakeAIWorker{}, 1, time.Second)
	rep, err = uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, model.CaseReportKindAI, rep.Kind)
	require.Equal(t, model.CaseReportStatusRunning, rep.Status)
	require.Eventually(t, func() bool {
		rows, err := cr.ListCaseReports(ctx, c.ID)
		if err != nil || len(rows) == 0 {
			return false
		}
		return rows[0].Status == model.CaseReportStatusReady
	}, 2*time.Second, 20*time.Millisecond)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	require.Contains(t, rows[0].FindingsMD, "已观测事实")
	require.Contains(t, rows[0].EvidenceCheckJSON, "ai_output_requires_manual_verification")
	require.Equal(t, "agent-test", *rows[0].WorkerID)
}

func TestCaseAIBudgetAndPendingDedupe(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:2", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "budget-ep", SignalKey: "budget-sig", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateFiring, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(fakeAIWorker{}, 1, time.Second)
	pending := &model.CaseReport{Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 0, Kind: model.CaseReportKindAI, Status: model.CaseReportStatusPending, PinpointedTarget: "{}", RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}", SuggestedJSON: "[]", ConfidenceFactors: "{}", CreatedAt: now}
	require.NoError(t, cr.CreateCaseReport(ctx, pending))
	got, err := uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, pending.ID, got.ID, "pending AI report must be reused")

	uc.SetAIDailyLimit(1)
	require.NoError(t, repo.db.Model(&model.CaseReport{}).Where("id = ?", pending.ID).Update("status", model.CaseReportStatusReady).Error)
	skipped, err := uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, model.CaseReportStatusSkipped, skipped.Status)
	require.Equal(t, "daily_budget_exceeded", skipped.StatusReason)
}

type resultAIWorker struct{ result string }

func (w resultAIWorker) SpawnWorker(_ context.Context, _ chatruntime.SpawnRequest) (*chatruntime.Worker, error) {
	return &chatruntime.Worker{ID: "agent-json", SessionID: "sess-json", Status: chatruntime.WorkerStatusCompleted, Result: w.result}, nil
}

func TestCaseUsecaseStructuredAIResultValidatesSources(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:3", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "json-ep", SignalKey: "json-sig", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateFiring, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	valid := "```json\n{\"root_cause\":\"磁盘故障\",\"root_cause_source_ids\":[\"episode:" + "1" + "\"],\"evidence\":[{\"summary\":\"episode observed\",\"source_ids\":[\"episode:" + "1" + "\"]}]}\n```"
	// Use the actual persisted episode ID in the reference.
	valid = "```json\n{\"root_cause\":\"disk failure\",\"root_cause_source_ids\":[\"episode:" + uintStringForTest(ep.ID) + "\"],\"evidence\":[{\"summary\":\"episode observed\",\"source_ids\":[\"episode:" + uintStringForTest(ep.ID) + "\"]}]}\n```"
	uc := cases.NewUsecase(cr)
	uc.SetAIWorker(resultAIWorker{result: valid}, 1, time.Second)
	_, err := uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		rows, _ := cr.ListCaseReports(ctx, c.ID)
		return len(rows) > 0 && rows[0].Status == model.CaseReportStatusReady
	}, 2*time.Second, 20*time.Millisecond)
	rows, _ := cr.ListCaseReports(ctx, c.ID)
	require.Equal(t, "disk failure", rows[0].RootCause)
	require.Contains(t, rows[0].EvidenceCheckJSON, `"status":"traceable"`)
	require.Contains(t, rows[0].EvidenceCheckJSON, "ai_output_requires_manual_verification")

	invalid := "```json\n{\"root_cause\":\"guessed\",\"root_cause_source_ids\":[\"episode:999999\"]}\n```"
	uc.SetAIWorker(resultAIWorker{result: invalid}, 1, time.Second)
	_, err = uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		rows, _ := cr.ListCaseReports(ctx, c.ID)
		return len(rows) > 1 && rows[0].Status == model.CaseReportStatusReady && rows[0].RunNo == 1
	}, 2*time.Second, 20*time.Millisecond)
	rows, _ = cr.ListCaseReports(ctx, c.ID)
	require.Empty(t, rows[0].RootCause)
	require.Contains(t, rows[0].EvidenceCheckJSON, "root_cause_sources_unverified")
}

func uintStringForTest(v uint64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func TestCaseUsecaseRecoverAIReportsLease(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:4", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "recover-ai", SignalKey: "recover-ai-sig", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateFiring, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(fakeAIWorker{}, 5, time.Second)

	pending := &model.CaseReport{Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 0, Kind: model.CaseReportKindAI, Status: model.CaseReportStatusPending, PinpointedTarget: "{}", RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}", SuggestedJSON: "[]", ConfidenceFactors: "{}", CreatedAt: now}
	require.NoError(t, cr.CreateCaseReport(ctx, pending))
	expired := now.Add(-time.Minute)
	runningExpired := &model.CaseReport{Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 1, Kind: model.CaseReportKindAI, Status: model.CaseReportStatusRunning, LeaseOwner: "dead", LeaseUntil: &expired, PinpointedTarget: "{}", RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}", SuggestedJSON: "[]", ConfidenceFactors: "{}"}
	require.NoError(t, cr.CreateCaseReport(ctx, runningExpired))
	future := now.Add(10 * time.Minute)
	runningLive := &model.CaseReport{Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 2, Kind: model.CaseReportKindAI, Status: model.CaseReportStatusRunning, LeaseOwner: "live", LeaseUntil: &future, PinpointedTarget: "{}", RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}", SuggestedJSON: "[]", ConfidenceFactors: "{}"}
	require.NoError(t, cr.CreateCaseReport(ctx, runningLive))

	n, err := uc.RecoverAIReportsOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Eventually(t, func() bool {
		rows, _ := cr.ListCaseReports(ctx, c.ID)
		ready := 0
		for _, r := range rows {
			if r.Status == model.CaseReportStatusReady {
				ready++
			}
		}
		return ready == 2
	}, 2*time.Second, 20*time.Millisecond)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	var live model.CaseReport
	for _, r := range rows {
		if r.RunNo == 2 {
			live = r
		}
	}
	require.Equal(t, model.CaseReportStatusRunning, live.Status, "active lease must not be reclaimed")
	require.Equal(t, "live", live.LeaseOwner)
}

func TestCaseAIGlobalConcurrencyQuota(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:5", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "quota-ep", SignalKey: "quota-sig", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateFiring, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	c2 := &model.Case{Scope: "active:default", PartitionKey: "p", Anchor: "device:6", FaultFamily: "disk", Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c2))
	liveUntil := now.Add(5 * time.Minute)
	live := &model.CaseReport{Scope: c.Scope, CaseID: c2.ID, AnalysisVersion: 1, RunNo: 0, Kind: model.CaseReportKindAI, Status: model.CaseReportStatusRunning, LeaseOwner: "other", LeaseUntil: &liveUntil, PinpointedTarget: "{}", RelatedAlertsJSON: "[]", EvidenceJSON: "[]", EvidenceCheckJSON: "{}", SuggestedJSON: "[]", ConfidenceFactors: "{}"}
	require.NoError(t, cr.CreateCaseReport(ctx, live))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(fakeAIWorker{}, 1, time.Second)
	rep, err := uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Equal(t, model.CaseReportStatusSkipped, rep.Status)
	require.Equal(t, "global_concurrency_limit", rep.StatusReason)
}
