package projection

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
)

type aclFakeService struct {
	*fakeService
	mode     cibiz.ACLMode
	decision *cibiz.ACLDecision
	err      error
	audits   []cibiz.AccessAuditEvent
}

func (f *aclFakeService) ACLMode() cibiz.ACLMode { return f.mode }
func (f *aclFakeService) AuthorizeGlobalAction(context.Context, cibiz.ACLSubject, string) (*cibiz.ACLDecision, error) {
	return f.decision, f.err
}
func (f *aclFakeService) RecordAccessAudit(_ context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error) {
	f.audits = append(f.audits, event)
	return &event, nil
}

func TestProjectionAndIdentityRoutesEnforceGlobalACL(t *testing.T) {
	apiClaims := &auth.Claims{Kind: "api", TokenID: "tok_1", Scopes: []string{"cmdb:projection"}}
	adminClaims := &auth.Claims{UserID: 7, Role: "admin"}

	t.Run("projection write denied records audit and skips service", func(t *testing.T) {
		svc := &aclFakeService{
			fakeService: &fakeService{},
			mode:        cibiz.ACLModeEnforce,
			decision:    &cibiz.ACLDecision{Allowed: false, Reason: "acl_deny"},
		}
		rec := postBatch(t, newRouter(svc), validBatchBody, apiClaims)
		if rec.Code != http.StatusForbidden || svc.calls != 0 {
			t.Fatalf("status=%d calls=%d body=%s", rec.Code, svc.calls, rec.Body.String())
		}
		if len(svc.audits) != 1 || svc.audits[0].Action != cibiz.ACLActionProjectionWrite ||
			svc.audits[0].Result != cibiz.AccessAuditResultDeny || svc.audits[0].ReasonCode != "acl_deny" {
			t.Fatalf("audits = %+v", svc.audits)
		}
	})

	t.Run("shadow writes would deny but allows", func(t *testing.T) {
		svc := &aclFakeService{
			fakeService: &fakeService{},
			mode:        cibiz.ACLModeShadow,
			decision:    &cibiz.ACLDecision{Allowed: false, Reason: "default_deny"},
		}
		rec := postBatch(t, newRouter(svc), validBatchBody, apiClaims)
		if rec.Code != http.StatusOK || svc.calls != 1 || len(svc.audits) != 0 {
			t.Fatalf("status=%d calls=%d audits=%d", rec.Code, svc.calls, len(svc.audits))
		}
	})

	t.Run("off mode does not evaluate", func(t *testing.T) {
		svc := &aclFakeService{fakeService: &fakeService{}, mode: cibiz.ACLModeOff, decision: &cibiz.ACLDecision{Allowed: false}}
		rec := postBatch(t, newRouter(svc), validBatchBody, apiClaims)
		if rec.Code != http.StatusOK || svc.calls != 1 {
			t.Fatalf("status=%d calls=%d", rec.Code, svc.calls)
		}
	})

	t.Run("identity resolve and link use their own actions", func(t *testing.T) {
		for _, tc := range []struct {
			path     string
			claims   *auth.Claims
			action   string
			endpoint string
		}{
			{"/v1/cmdb/identities/resolve", apiClaims, cibiz.ACLActionResolveIdentity, "identities_resolve"},
			{"/v1/cmdb/identities/link", adminClaims, cibiz.ACLActionLinkIdentity, "identities_link"},
		} {
			svc := &aclFakeService{
				fakeService: &fakeService{},
				mode:        cibiz.ACLModeEnforce,
				decision:    &cibiz.ACLDecision{Allowed: false, Reason: "default_deny"},
			}
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{bad`))
			req = req.WithContext(auth.WithClaims(req.Context(), tc.claims))
			rec := httptest.NewRecorder()
			newRouter(svc).ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s status=%d body=%s", tc.path, rec.Code, rec.Body.String())
			}
			if len(svc.audits) != 1 || svc.audits[0].Action != tc.action ||
				svc.audits[0].Detail["endpoint"] != tc.endpoint {
				t.Fatalf("%s audits = %+v", tc.path, svc.audits)
			}
			if svc.resolveCalls != 0 || svc.linkCalls != 0 {
				t.Fatalf("%s service was called on deny", tc.path)
			}
		}
	})
}
