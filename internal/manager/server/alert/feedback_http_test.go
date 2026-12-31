package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
)

type fakeFeedbackCaseService struct {
	fakeCaseService
	submitCalls int
	lastInput   svc.CaseReportFeedbackInput
}

func (f *fakeFeedbackCaseService) SubmitCaseFeedback(_ context.Context, _ svc.Caller, caseID uint64, in svc.CaseReportFeedbackInput) (*svc.CaseReportFeedback, error) {
	f.submitCalls++
	f.lastInput = in
	return &svc.CaseReportFeedback{ID: 1, CaseID: caseID, ReportID: in.ReportID, Feedback: in.Feedback, Reason: in.Reason}, nil
}

func (f *fakeFeedbackCaseService) ListCaseFeedbacks(_ context.Context, _ svc.Caller, caseID, reportID uint64, _ int) ([]*svc.CaseReportFeedback, error) {
	return []*svc.CaseReportFeedback{{ID: 1, CaseID: caseID, ReportID: reportID, Feedback: "accepted"}}, nil
}

func TestCaseFeedbackHTTPRoutesAndRoleGuards(t *testing.T) {
	fake := &fakeFeedbackCaseService{}
	h := NewHandler(nil, nil, nil).WithCases(fake)
	r := chi.NewRouter()
	h.Register(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, caseRequest(http.MethodGet, "/v1/alert-cases/9/feedback?report_id=2", "", "viewer"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "accepted")

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, caseRequest(http.MethodPost, "/v1/alert-cases/9/feedback", `{"report_id":2,"feedback":"partial","reason":"partly right"}`, "viewer"))
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, fake.submitCalls)

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, caseRequest(http.MethodPost, "/v1/alert-cases/9/feedback", `{"report_id":2,"feedback":"partial","reason":"partly right"}`, "user"))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, 1, fake.submitCalls)
	require.EqualValues(t, 2, fake.lastInput.ReportID)
	require.Equal(t, "partial", fake.lastInput.Feedback)
	require.Equal(t, "partly right", fake.lastInput.Reason)
}
