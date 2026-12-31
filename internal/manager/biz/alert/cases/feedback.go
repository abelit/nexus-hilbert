package cases

import (
	"context"
	"fmt"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ReportFeedbackInput carries one human review of a case report version.
type ReportFeedbackInput struct {
	ReportID uint64
	Feedback string
	Reason   string
}

func validCaseFeedback(v string) bool {
	return v == model.CaseFeedbackAccepted || v == model.CaseFeedbackRejected ||
		v == model.CaseFeedbackPartial || v == model.CaseFeedbackUnknown
}

func (u *Usecase) loadAccessibleFeedbackReport(ctx context.Context, caseID, reportID uint64, actor ReportActor) (*model.Case, *model.CaseReport, error) {
	c, err := u.repo.GetCaseByID(ctx, caseID)
	if err != nil {
		return nil, nil, err
	}
	if !actorCanAccessScope(actor, c.Scope) {
		return nil, nil, errs.ErrForbidden
	}
	rep, err := u.repo.GetCaseReportByID(ctx, caseID, reportID)
	if err != nil {
		return nil, nil, err
	}
	if rep.Scope != c.Scope {
		return nil, nil, errs.ErrForbidden
	}
	if !ReportAccessAllowed(rep, actor.UserID, actor.Role, actor.TenantID, actor.Superuser) {
		return nil, nil, errs.ErrForbidden
	}
	if !u.ReportTargetsAccessible(ctx, rep, actor) {
		return nil, nil, errs.ErrForbidden
	}
	return c, rep, nil
}

// SubmitReportFeedback records operator feedback linked to one report version.
// It never mutates the report, case or alert state.
func (u *Usecase) SubmitReportFeedback(ctx context.Context, caseID uint64, actor ReportActor, in ReportFeedbackInput) (*model.CaseReportFeedback, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || in.ReportID == 0 || actor.UserID == 0 {
		return nil, fmt.Errorf("%w: case, report and caller required", errs.ErrInvalid)
	}
	in.Feedback = strings.ToLower(strings.TrimSpace(in.Feedback))
	if !validCaseFeedback(in.Feedback) {
		return nil, fmt.Errorf("%w: invalid report feedback %q", errs.ErrInvalid, in.Feedback)
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len(in.Reason) > 2000 {
		return nil, fmt.Errorf("%w: feedback reason must be 1-2000 characters", errs.ErrInvalid)
	}
	c, _, err := u.loadAccessibleFeedbackReport(ctx, caseID, in.ReportID, actor)
	if err != nil {
		return nil, err
	}
	uid := actor.UserID
	f := &model.CaseReportFeedback{
		Scope: c.Scope, CaseID: c.ID, ReportID: in.ReportID,
		Feedback: in.Feedback, Reason: in.Reason, ActorID: &uid,
	}
	if err := u.repo.CreateCaseReportFeedback(ctx, f); err != nil {
		return nil, err
	}
	return f, nil
}

func (u *Usecase) ListReportFeedbacks(ctx context.Context, caseID, reportID uint64, actor ReportActor, limit int) ([]model.CaseReportFeedback, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || actor.UserID == 0 {
		return nil, fmt.Errorf("%w: case and caller required", errs.ErrInvalid)
	}
	if reportID > 0 {
		if _, _, err := u.loadAccessibleFeedbackReport(ctx, caseID, reportID, actor); err != nil {
			return nil, err
		}
	} else {
		c, err := u.repo.GetCaseByID(ctx, caseID)
		if err != nil {
			return nil, err
		}
		if !actorCanAccessScope(actor, c.Scope) {
			return nil, errs.ErrForbidden
		}
	}
	return u.repo.ListCaseReportFeedbacks(ctx, caseID, reportID, limit)
}
