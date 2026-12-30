package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/contract"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/investigator"
	aiopsmodel "github.com/abelit/nexus-hilbert/internal/manager/model/aiops"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type caseEvidenceReader struct {
	call  investigator.EvidenceCall
	owner uint64
	reads int
}

func (r *caseEvidenceReader) ListInvestigationCalls(_ context.Context, root string, _ time.Time) (investigator.EvidenceRecords, error) {
	if root != "sess-case" {
		return investigator.EvidenceRecords{}, nil
	}
	return investigator.EvidenceRecords{OwnerID: r.owner, Calls: []investigator.EvidenceCall{r.call}}, nil
}

func (r *caseEvidenceReader) GetInvestigationCall(_ context.Context, root, callID string, _ time.Time) (investigator.EvidenceCall, uint64, error) {
	r.reads++
	if root != "sess-case" || callID != "call-1" {
		return investigator.EvidenceCall{}, 0, errs.ErrNotFound
	}
	return r.call, r.owner, nil
}

type sessionAIWorker struct {
	session string
	result  string
}

func (w sessionAIWorker) SpawnWorker(_ context.Context, _ chatruntime.SpawnRequest) (*chatruntime.Worker, error) {
	return &chatruntime.Worker{
		ID: "agent-case", SessionID: w.session,
		Status: chatruntime.WorkerStatusCompleted, Result: w.result,
	}, nil
}

func TestCaseReportFreezesContextPermissionsAndValidatesEvidence(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "active:default|prod|cluster-a", Anchor: "device:7", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MaxActiveSeverity: "critical", PeakSeverity: "critical", DecisionJSON: "{}", MemberCount: 1,
		StartedAt: now.Add(-2 * time.Minute), FirstMemberAt: now.Add(-2 * time.Minute), LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "ctx-ep", SignalKey: "ctx-sig", RuleName: "DeviceDiskHigh",
		Severity: "critical", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Add(-2 * time.Minute).Unix(),
		ObservedCount: 3, CaseID: &c.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	ci := uint64(42)
	require.NoError(t, NewIngestRepo(repo.db).UpsertResourceMatches(ctx, []model.ResourceMatch{{
		Scope: "active:default", EpisodeID: ep.ID, Role: model.ResourceRoleTarget, Revision: "v1",
		Status: model.ResourceMatchMatched, EntityType: "device", CIID: &ci, PolicyVersion: "m2-resource-v1", EvidenceJSON: "{}",
	}}))

	result := `{"host_load":{"load1":1.2}}`
	ended := now.Add(-30 * time.Second)
	call := investigator.EvidenceCall{
		ToolCall: aiopsmodel.ToolCall{
			ID: "call-1", ToolName: "get_host_load", Status: aiopsmodel.StatusSuccess,
			ArgumentsJSON: `{}`, ResultJSON: &result, EndedAt: &ended,
		},
		SessionID: "sess-case",
	}
	reader := &caseEvidenceReader{call: call, owner: 9}
	workerResult := "```json\n{\"root_cause\":\"disk full\",\"root_cause_source_ids\":[\"E1\"],\"evidence\":[{\"summary\":\"host load observed\",\"source_ids\":[\"E1\"]}]}\n```"
	fake := sessionAIWorker{session: "sess-case", result: workerResult}

	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(fake, 1, time.Second)
	uc.SetEvidenceReader(reader)
	actor := cases.ReportActor{UserID: 9, Role: "user", TenantID: "default"}
	_, err := uc.GenerateAIReportWithActor(ctx, c.ID, actor)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		rows, _ := cr.ListCaseReports(ctx, c.ID)
		return len(rows) > 0 && rows[0].Status == model.CaseReportStatusReady
	}, 2*time.Second, 20*time.Millisecond)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	got := rows[0]
	require.Equal(t, c.ID, got.CaseID)
	require.NotEmpty(t, got.FrozenContextJSON)
	require.Contains(t, got.FrozenContextJSON, "device:7")
	require.Contains(t, got.FrozenContextJSON, "ctx-sig")
	require.Contains(t, got.FrozenContextJSON, "cluster-a")
	require.Contains(t, got.FrozenContextJSON, `"resources"`)
	var perms map[string]any
	require.NoError(t, json.Unmarshal([]byte(got.FrozenPermissionsJSON), &perms))
	require.Equal(t, "active:default", perms["data_scope"])
	require.Equal(t, "default", perms["tenant_id"])
	require.Equal(t, "m4-report-acl-v1", perms["policy_version"])
	var check model.EvidenceCheck
	require.NoError(t, json.Unmarshal([]byte(got.EvidenceCheckJSON), &check))
	require.Equal(t, 1, check.Version)
	require.Len(t, check.Sources, 1)
	require.Equal(t, "E1", check.Sources[0].ID)
	require.Equal(t, "traceable", check.RootCause.Status)
	require.Contains(t, check.Issues, "ai_output_requires_manual_verification")
	require.Equal(t, "disk full", got.RootCause)
	require.Equal(t, 1, got.ToolCallCount)

	// Owner user can read the raw tool observation with no-store semantics handled by HTTP.
	detail, err := uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E1", actor)
	require.NoError(t, err)
	require.Equal(t, "E1", detail.Source.ID)
	require.Contains(t, detail.Result, "load1")

	// A different user in the same role cannot read another user's session evidence.
	_, err = uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E1", cases.ReportActor{UserID: 10, Role: "user", TenantID: "default"})
	require.ErrorIs(t, err, errs.ErrForbidden)

	// Admin can read a user session, viewer cannot read raw evidence, and tenant boundary is enforced.
	_, err = uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E1", cases.ReportActor{UserID: 1, Role: "admin", TenantID: "default"})
	require.NoError(t, err)
	_, err = uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E1", cases.ReportActor{UserID: 9, Role: "viewer", TenantID: "default"})
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, err = uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E1", cases.ReportActor{UserID: 9, Role: "user", TenantID: "org:team-a"})
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, err = uc.ReadCaseReportEvidence(ctx, c.ID, got.ID, "E9", actor)
	require.ErrorIs(t, err, errs.ErrNotFound)
}

func TestCaseReportSupersededOnSplitAndNextAnalysisVersion(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:5", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		DecisionJSON: "{}", MemberCount: 2, AnalysisVersion: 1,
		StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep1 := &model.Episode{Scope: "active:default", EpisodeKey: "sp1", SignalKey: "sps1", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateResolved, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	ep2 := &model.Episode{Scope: "active:default", EpisodeKey: "sp2", SignalKey: "sps2", RuleName: "DiskHigh", Severity: "warning", State: model.EpisodeStateResolved, StartSec: now.Unix(), ObservedCount: 1, CaseID: &c.ID}
	ir := NewIngestRepo(repo.db)
	require.NoError(t, ir.CreateEpisode(ctx, ep1))
	require.NoError(t, ir.CreateEpisode(ctx, ep2))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	actor := cases.ReportActor{UserID: 9, Role: "user", TenantID: "default"}
	_, err := uc.GenerateBaselineReportWithActor(ctx, c.ID, cases.ReportActor{UserID: 9, Role: "user", TenantID: "org:team-a"})
	require.ErrorIs(t, err, errs.ErrForbidden, "cross-tenant report generation must fail closed")
	rep, err := uc.GenerateBaselineReportWithActor(ctx, c.ID, actor)
	require.NoError(t, err)
	require.Equal(t, 1, rep.AnalysisVersion)
	require.NotEmpty(t, rep.FrozenContextJSON)
	pending := &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 1,
		Kind: model.CaseReportKindAI, Status: model.CaseReportStatusPending,
	}
	require.NoError(t, cr.CreateCaseReport(ctx, pending))

	_, err = uc.SplitCase(ctx, c.ID, []uint64{ep2.ID}, "separate symptom", 9, 1)
	require.NoError(t, err)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.NotNil(t, row.SupersededAt)
		require.Equal(t, "split", row.SupersededReason)
		if row.ID == pending.ID {
			require.Equal(t, model.CaseReportStatusSkipped, row.Status)
			require.Equal(t, "superseded:split", row.StatusReason)
		}
	}
	oldCase, err := cr.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, 2, oldCase.AnalysisVersion)
	next, err := uc.GenerateBaselineReportWithActor(ctx, c.ID, actor)
	require.NoError(t, err)
	require.Equal(t, 2, next.AnalysisVersion)
	require.Equal(t, 0, next.RunNo)
}
