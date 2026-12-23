package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	discoverybiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/discovery"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeACLGate struct {
	mode     cibiz.ACLMode
	decision *cibiz.ACLDecision
	err      error
	audits   []cibiz.AccessAuditEvent
}

func (f *fakeACLGate) ACLMode() cibiz.ACLMode { return f.mode }
func (f *fakeACLGate) AuthorizeGlobalAction(context.Context, cibiz.ACLSubject, string) (*cibiz.ACLDecision, error) {
	return f.decision, f.err
}
func (f *fakeACLGate) RecordAccessAudit(_ context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error) {
	f.audits = append(f.audits, event)
	return &event, nil
}

func discoveryACLRouter(gate ACLGate) chi.Router {
	r := chi.NewRouter()
	NewHandler(discoverybiz.NewUsecase(nil)).WithACL(gate).Register(r)
	return r
}

func TestDiscoveryRoutesEnforceGlobalACL(t *testing.T) {
	tenant := tenantctx.Tenant{UserID: 9, Role: "viewer"}
	do := func(gate ACLGate, method, path string) *httptest.ResponseRecorder {
		r := discoveryACLRouter(gate)
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req = req.WithContext(tenantctx.With(req.Context(), tenant))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	deny := &cibiz.ACLDecision{Allowed: false, Reason: "default_deny"}
	for _, tc := range []struct {
		name, method, path, action, endpoint string
	}{
		{"rules read", http.MethodGet, "/v1/cmdb/discovery/rules", cibiz.ACLActionRead, "discovery"},
		{"rules write", http.MethodPost, "/v1/cmdb/discovery/rules", cibiz.ACLActionWrite, "discovery"},
		{"template export", http.MethodGet, "/v1/cmdb/discovery/templates/export", cibiz.ACLActionExport, "discovery_templates_export"},
		{"target sync", http.MethodGet, "/v1/cmdb/discovery/sync", cibiz.ACLActionWrite, "discovery_targets"},
		{"adc write", http.MethodPut, "/v1/cmdb/discovery/adc/1/accept", cibiz.ACLActionWrite, "discovery_adc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &fakeACLGate{mode: cibiz.ACLModeEnforce, decision: deny}
			rec := do(gate, tc.method, tc.path)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if len(gate.audits) != 1 || gate.audits[0].Action != tc.action ||
				gate.audits[0].Result != cibiz.AccessAuditResultDeny ||
				gate.audits[0].Detail["endpoint"] != tc.endpoint {
				t.Fatalf("audits = %+v", gate.audits)
			}
		})
	}

	// Shadow mode logs would-deny but proceeds to the (unwired) use case.
	gate := &fakeACLGate{mode: cibiz.ACLModeShadow, decision: deny}
	if rec := do(gate, http.MethodGet, "/v1/cmdb/discovery/rules"); rec.Code == http.StatusForbidden {
		t.Fatalf("shadow mode denied: %d %s", rec.Code, rec.Body.String())
	}
	// Off mode does not evaluate decisions or write audits.
	gate = &fakeACLGate{mode: cibiz.ACLModeOff, decision: deny}
	if rec := do(gate, http.MethodGet, "/v1/cmdb/discovery/rules"); rec.Code == http.StatusForbidden || len(gate.audits) != 0 {
		t.Fatalf("off mode status=%d audits=%+v", rec.Code, gate.audits)
	}
}

type fakeResourceACLGate struct {
	*fakeACLGate
	resourceDecision *cibiz.ACLDecision
	resource         cibiz.ACLResource
}

func (f *fakeResourceACLGate) AuthorizeModelRef(context.Context, cibiz.ACLSubject, string, string) (*cibiz.ACLDecision, cibiz.ACLResource, error) {
	return f.resourceDecision, f.resource, nil
}
func (f *fakeResourceACLGate) AuthorizeCIAccess(context.Context, cibiz.ACLSubject, model.ID, string) (*cibiz.ACLDecision, cibiz.ACLResource, error) {
	return f.resourceDecision, f.resource, nil
}

func TestDiscoveryTargetRoutesEnforceModelACL(t *testing.T) {
	gate := &fakeResourceACLGate{
		fakeACLGate: &fakeACLGate{
			mode:     cibiz.ACLModeEnforce,
			decision: &cibiz.ACLDecision{Allowed: true, Reason: "role_default"},
		},
		resourceDecision: &cibiz.ACLDecision{Allowed: false, Reason: "acl_deny"},
		resource:         cibiz.ACLResource{Type: cibiz.ACLResourceModel, ID: 1},
	}
	r := chi.NewRouter()
	NewHandler(discoverybiz.NewUsecase(nil)).WithACL(gate).Register(r)
	req := httptest.NewRequest(http.MethodGet, "/v1/cmdb/discovery/ci-types/1/targets", nil)
	req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 9, Role: "viewer"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(gate.audits) != 1 || gate.audits[0].ResourceType != cibiz.ACLResourceModel || gate.audits[0].ResourceID != 1 {
		t.Fatalf("audits = %+v", gate.audits)
	}
}
