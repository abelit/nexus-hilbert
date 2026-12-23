package file

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeFileGate struct {
	mode     cibiz.ACLMode
	decision *cibiz.ACLDecision
	audits   []cibiz.AccessAuditEvent
}

func (f *fakeFileGate) ACLMode() cibiz.ACLMode { return f.mode }
func (f *fakeFileGate) AuthorizeGlobalAction(context.Context, cibiz.ACLSubject, string) (*cibiz.ACLDecision, error) {
	return f.decision, nil
}
func (f *fakeFileGate) RecordAccessAudit(_ context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error) {
	f.audits = append(f.audits, event)
	return &event, nil
}

func TestFileRoutesEnforceGlobalACL(t *testing.T) {
	tenant := tenantctx.Tenant{UserID: 9, Role: "viewer"}
	deny := &cibiz.ACLDecision{Allowed: false, Reason: "default_deny"}
	for _, tc := range []struct {
		name, method, path, action string
	}{
		{"upload write", http.MethodPost, "/v1/cmdb/ci/files", cibiz.ACLActionWrite},
		{"download sensitive", http.MethodGet, "/v1/cmdb/ci/files?id=f1", cibiz.ACLActionReadSensitive},
		{"delete", http.MethodDelete, "/v1/cmdb/ci/files?id=f1", cibiz.ACLActionDelete},
		{"preview url", http.MethodPost, "/v1/cmdb/ci/files/preview-url", cibiz.ACLActionReadSensitive},
		{"preview config", http.MethodGet, "/v1/cmdb/file-preview", cibiz.ACLActionRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &fakeFileGate{mode: cibiz.ACLModeEnforce, decision: deny}
			r := chi.NewRouter()
			NewHandler(nil).WithACL(gate).Register(r)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
			req = req.WithContext(tenantctx.With(req.Context(), tenant))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if len(gate.audits) != 1 || gate.audits[0].Action != tc.action || gate.audits[0].Result != cibiz.AccessAuditResultDeny {
				t.Fatalf("audits = %+v", gate.audits)
			}
		})
	}
}
