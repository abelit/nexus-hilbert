package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestCaseReportFeedbackRecordsHumanReviewAndScopesAccess(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	caseRepo := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:fb", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	rep := &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 1,
		FrozenPermissionsJSON: `{"version":1,"data_scope":"active:default","tenant_id":"default","allowed_roles":["admin","user","viewer"],"evidence_roles":["admin","user"]}`,
		Kind:                  model.CaseReportKindAI, Status: model.CaseReportStatusReady,
	}
	require.NoError(t, caseRepo.CreateCaseReport(ctx, rep))
	uc := cases.NewUsecase(caseRepo)
	actor := cases.ReportActor{UserID: 9, Role: "user", TenantID: "default"}

	fb, err := uc.SubmitReportFeedback(ctx, c.ID, actor, cases.ReportFeedbackInput{
		ReportID: rep.ID, Feedback: "partial", Reason: "root cause partly confirmed",
	})
	require.NoError(t, err)
	require.Equal(t, rep.ID, fb.ReportID)
	require.Equal(t, "partial", fb.Feedback)
	require.NotNil(t, fb.ActorID)
	require.EqualValues(t, 9, *fb.ActorID)

	list, err := uc.ListReportFeedbacks(ctx, c.ID, rep.ID, actor, 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "root cause partly confirmed", list[0].Reason)

	_, err = uc.SubmitReportFeedback(ctx, c.ID, actor, cases.ReportFeedbackInput{
		ReportID: rep.ID, Feedback: "invalid", Reason: "x",
	})
	require.ErrorIs(t, err, errs.ErrInvalid)
	_, err = uc.SubmitReportFeedback(ctx, c.ID, actor, cases.ReportFeedbackInput{
		ReportID: rep.ID, Feedback: "accepted", Reason: " ",
	})
	require.ErrorIs(t, err, errs.ErrInvalid)

	cross := cases.ReportActor{UserID: 7, Role: "user", TenantID: "org:team-a"}
	_, err = uc.SubmitReportFeedback(ctx, c.ID, cross, cases.ReportFeedbackInput{
		ReportID: rep.ID, Feedback: "accepted", Reason: "cross",
	})
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, err = uc.ListReportFeedbacks(ctx, c.ID, rep.ID, cross, 10)
	require.ErrorIs(t, err, errs.ErrForbidden)

	// A report must belong to the case path.
	other := &model.Case{
		Scope: "active:default", PartitionKey: "p2", Anchor: "device:fb2", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, other))
	_, err = uc.SubmitReportFeedback(ctx, other.ID, actor, cases.ReportFeedbackInput{
		ReportID: rep.ID, Feedback: "accepted", Reason: "wrong case",
	})
	require.ErrorIs(t, err, errs.ErrNotFound)
}
