package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	alertmodel "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeCaseService struct {
	CaseService
	listCalls     int
	claimCalls    int
	mergeCalls    int
	prioCalls     int
	lastEvidence  svc.CasePriorityEvidence
	evidenceReads int
}

func (f *fakeCaseService) ListCases(context.Context, svc.Caller, svc.CaseFilter) (*svc.CaseListResult, error) {
	f.listCalls++
	return &svc.CaseListResult{Items: []*svc.CaseSummary{}, Total: 0, Page: 1, PageSize: 20}, nil
}
func (f *fakeCaseService) ClaimCase(context.Context, svc.Caller, uint64, uint64) (*svc.CaseSummary, error) {
	f.claimCalls++
	return &svc.CaseSummary{ID: 1, Status: "acknowledged", Priority: "P3", RowVersion: 2}, nil
}
func (f *fakeCaseService) MergeCases(context.Context, svc.Caller, uint64, uint64, string, uint64, uint64) (*svc.CaseSummary, error) {
	f.mergeCalls++
	return &svc.CaseSummary{ID: 1, Status: "merged", Priority: "P3", RowVersion: 3}, nil
}
func (f *fakeCaseService) PreviewMerge(context.Context, svc.Caller, uint64, uint64) (*svc.CaseMergePreview, error) {
	return &svc.CaseMergePreview{TargetID: 1, SourceID: 2}, nil
}
func (f *fakeCaseService) ReadCaseReportEvidence(_ context.Context, _ svc.Caller, caseID, reportID uint64, sourceID string) (*alertmodel.EvidenceDetail, error) {
	f.evidenceReads++
	return &alertmodel.EvidenceDetail{
		Source: alertmodel.EvidenceSource{ID: sourceID, Tool: "query_promql", State: "available"},
		Result: `{"records":[]}`,
	}, nil
}

func (f *fakeCaseService) EvaluatePriority(_ context.Context, _ svc.Caller, id uint64, in svc.CasePriorityEvidence) (*svc.CasePriorityEvaluation, error) {
	f.prioCalls++
	f.lastEvidence = in
	return &svc.CasePriorityEvaluation{CaseID: id, AppliedPriority: "P1", SuggestedPriority: "P1"}, nil
}

func caseRequest(method, path, body, role string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role != "" {
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 7, Role: role}))
	}
	return req
}

func TestCaseHTTPRoleGuards(t *testing.T) {
	fake := &fakeCaseService{}
	h := NewHandler(nil, nil, nil).WithCases(fake)
	r := chi.NewRouter()
	h.Register(r)

	for _, tt := range []struct {
		name, method, path, body, role string
		want                           int
		calls                          func() int
	}{
		{"unauthenticated list", http.MethodGet, "/v1/alert-cases", "", "", 401, func() int { return fake.listCalls }},
		{"viewer list allowed", http.MethodGet, "/v1/alert-cases", "", "viewer", 200, func() int { return fake.listCalls }},
		{"viewer claim forbidden", http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "viewer", 403, func() int { return fake.claimCalls }},
		{"user claim allowed", http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "user", 200, func() int { return fake.claimCalls }},
		{"viewer evaluate forbidden", http.MethodPost, "/v1/alert-cases/1/priority/evaluate", `{}`, "viewer", 403, func() int { return fake.prioCalls }},
		{"user merge forbidden", http.MethodPost, "/v1/alert-cases/1/merge", `{"source_case_id":2,"reason":"x"}`, "user", 403, func() int { return fake.mergeCalls }},
		{"admin merge allowed", http.MethodPost, "/v1/alert-cases/1/merge", `{"source_case_id":2,"reason":"x"}`, "admin", 200, func() int { return fake.mergeCalls }},
		{"user preview merge forbidden", http.MethodPost, "/v1/alert-cases/1/merge-preview", `{"source_case_id":2}`, "user", 403, func() int { return 0 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := tt.calls()
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, caseRequest(tt.method, tt.path, tt.body, tt.role))
			require.Equal(t, tt.want, rec.Code, rec.Body.String())
			if tt.want == 403 {
				require.Equal(t, before, tt.calls(), "forbidden request must not reach service")
			}
		})
	}
}

func TestCaseHTTPEvaluatePriorityPassesEvidence(t *testing.T) {
	fake := &fakeCaseService{}
	h := NewHandler(nil, nil, nil).WithCases(fake)
	r := chi.NewRouter()
	h.Register(r)
	body := `{"policy_version":"m3-priority-v1","business_consistency":"consistent","core_business_all_paths_down":true,"production_target":true,"core_target":true,"independent_observation_corroborated":true,"confirm_downgrade":true,"expected_version":3,"reason":"verified","evidence_refs":["probe:e1"],"evidence_at":"2026-12-30T12:00:00Z","evidence_valid_until":"2026-12-30T12:10:00Z"}`
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, caseRequest(http.MethodPost, "/v1/alert-cases/1/priority/evaluate", body, "user"))
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Equal(t, 1, fake.prioCalls)
	require.Equal(t, "m3-priority-v1", fake.lastEvidence.PolicyVersion)
	require.True(t, fake.lastEvidence.CoreBusinessAllPathsDown)
	require.True(t, fake.lastEvidence.ConfirmDowngrade)
	require.EqualValues(t, 3, fake.lastEvidence.ExpectedVersion)
	require.Equal(t, []string{"probe:e1"}, fake.lastEvidence.EvidenceRefs)
	require.NotNil(t, fake.lastEvidence.EvidenceAt)
}

func TestCaseHTTPReportEvidenceEndpointNoStore(t *testing.T) {
	fake := &fakeCaseService{}
	h := NewHandler(nil, nil, nil).WithCases(fake)
	r := chi.NewRouter()
	h.Register(r)

	req := caseRequest(http.MethodGet, "/v1/alert-cases/1/reports/2/evidence/E1", "", "user")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Contains(t, rec.Body.String(), `"id":"E1"`)
	require.Equal(t, 1, fake.evidenceReads)

	unauth := httptest.NewRecorder()
	r.ServeHTTP(unauth, caseRequest(http.MethodGet, "/v1/alert-cases/1/reports/2/evidence/E1", "", ""))
	require.Equal(t, 401, unauth.Code)
	require.Equal(t, 1, fake.evidenceReads)
}
