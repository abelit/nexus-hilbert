package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeRecoveryCaseService struct {
	fakeCaseService
	policyCalls int
	checkCalls  int
	lastService string
}

func (f *fakeRecoveryCaseService) ListRecoveryPolicies(context.Context, svc.Caller) ([]*svc.CaseRecoveryPolicy, error) {
	return []*svc.CaseRecoveryPolicy{{DomainID: "default", ServiceKey: "device:1"}}, nil
}

func (f *fakeRecoveryCaseService) UpsertRecoveryPolicy(_ context.Context, _ svc.Caller, key string, _ svc.CaseRecoveryPolicyInput) (*svc.CaseRecoveryPolicy, error) {
	f.policyCalls++
	f.lastService = key
	return &svc.CaseRecoveryPolicy{DomainID: "default", ServiceKey: key, PolicyVersion: "m5-recovery-v1", Enabled: true}, nil
}

func (f *fakeRecoveryCaseService) ListRecoveryChecks(context.Context, svc.Caller, uint64) ([]*svc.CaseRecoveryCheck, error) {
	ch := &svc.CaseRecoveryCheck{ID: 1, CaseID: 9, Status: "passed"}
	return []*svc.CaseRecoveryCheck{ch}, nil
}

func (f *fakeRecoveryCaseService) CreateRecoveryCheck(_ context.Context, _ svc.Caller, caseID uint64, in svc.CaseRecoveryCheckInput) (*svc.CaseRecoveryCheck, error) {
	f.checkCalls++
	return &svc.CaseRecoveryCheck{ID: 2, CaseID: caseID, CheckType: in.CheckType, Status: in.Status}, nil
}

func recoveryRequest(method, path, body, role string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role != "" {
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 7, Role: role, TenantID: "default"}))
	}
	return req
}

func TestCaseRecoveryHTTPRoutesAndRoleGuards(t *testing.T) {
	fake := &fakeRecoveryCaseService{}
	h := NewHandler(nil, nil, nil).WithCases(fake)
	r := chi.NewRouter()
	h.Register(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, recoveryRequest(http.MethodGet, "/v1/alert-cases/recovery-policies", "", "viewer"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "device:1")

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, recoveryRequest(http.MethodPut, "/v1/alert-cases/recovery-policies/device:1", `{"require_availability_probe":true}`, "viewer"))
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, fake.policyCalls)

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, recoveryRequest(http.MethodPut, "/v1/alert-cases/recovery-policies/device:1", `{"require_availability_probe":true}`, "admin"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "device:1", fake.lastService)
	require.Equal(t, 1, fake.policyCalls)

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, recoveryRequest(http.MethodPost, "/v1/alert-cases/9/recovery-checks", `{"check_type":"availability_probe","status":"passed"}`, "user"))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, 1, fake.checkCalls)

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, recoveryRequest(http.MethodPost, "/v1/alert-cases/9/recovery-checks", `{}`, "viewer"))
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, 1, fake.checkCalls, "forbidden check must not reach service")
}
