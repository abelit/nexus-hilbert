package acl

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeGate struct {
	mode     cibiz.ACLMode
	decision *cibiz.ACLDecision
	audits   []cibiz.AccessAuditEvent
}

func (f *fakeGate) ACLMode() cibiz.ACLMode { return f.mode }
func (f *fakeGate) AuthorizeGlobalAction(context.Context, cibiz.ACLSubject, string) (*cibiz.ACLDecision, error) {
	return f.decision, nil
}
func (f *fakeGate) RecordAccessAudit(_ context.Context, event cibiz.AccessAuditEvent) (*cibiz.AccessAuditEvent, error) {
	f.audits = append(f.audits, event)
	return &event, nil
}

func TestGuardEnforceShadowAndMethodAction(t *testing.T) {
	deny := &cibiz.ACLDecision{Allowed: false, Reason: "default_deny"}
	var lastAction string
	gate := &fakeGate{mode: cibiz.ACLModeEnforce, decision: deny}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAction = "next"
		w.WriteHeader(http.StatusNoContent)
	})
	writeErr := func(w http.ResponseWriter, err error) {
		status := http.StatusInternalServerError
		if errors.Is(err, errs.ErrForbidden) {
			status = http.StatusForbidden
		}
		w.WriteHeader(status)
	}
	h := Guard(gate, MethodAction(cibiz.ACLActionRead, cibiz.ACLActionWrite), "test", writeErr)(next)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 9, Role: "viewer"}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || lastAction == "next" || len(gate.audits) != 1 || gate.audits[0].Action != cibiz.ACLActionWrite {
		t.Fatalf("enforce status=%d action=%q audits=%+v", rec.Code, lastAction, gate.audits)
	}
	gate2 := &fakeGate{mode: cibiz.ACLModeShadow, decision: deny}
	lastAction = ""
	h2 := Guard(gate2, MethodAction(cibiz.ACLActionRead, cibiz.ACLActionWrite), "test", writeErr)(next)
	h2.ServeHTTP(httptest.NewRecorder(), req)
	if lastAction != "next" || len(gate2.audits) != 0 {
		t.Fatalf("shadow did not allow: action=%q audits=%+v", lastAction, gate2.audits)
	}
}
