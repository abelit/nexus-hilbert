package alert

import (
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestDefaultSourcePolicyNative(t *testing.T) {
	for _, source := range []string{model.IncidentSourceLegacy, model.IncidentSourceNative, model.RuleSourceLegacyBuiltin} {
		p := DefaultSourcePolicy(source)
		if !p.WriteFormalInstances || !p.AllowAutoNotify || !p.AllowAutoRetry ||
			!p.AllowAutoWorkflow || !p.AllowAutoInvestigation || !p.AllowBackfill ||
			!p.AllowLegacyQueries || !p.AllowManualSilence {
			t.Errorf("native policy for %q is too restrictive: %+v", source, p)
		}
		if p.Mode != SourceModeActive || p.PolicyVersion == "" {
			t.Errorf("native policy metadata = %+v", p)
		}
	}
}

func TestDefaultSourcePolicyMirrorShadow(t *testing.T) {
	p := DefaultSourcePolicy(model.IncidentSourceMirror)
	if p.Mode != SourceModeShadow {
		t.Fatalf("mirror default mode = %q, want shadow", p.Mode)
	}
	if p.WriteFormalInstances {
		t.Fatal("mirror shadow policy must not write formal instances")
	}
	if p.AllowAutoNotify || p.AllowAutoRetry || p.AllowAutoWorkflow ||
		p.AllowAutoInvestigation || p.AllowAutoTicket || p.AllowBackfill ||
		p.AllowLegacyQueries || p.AllowManualSilence {
		t.Errorf("mirror policy allows a forbidden action: %+v", p)
	}
}

func TestSourcePolicyForModeActiveMirror(t *testing.T) {
	p := SourcePolicyForMode(model.IncidentSourceMirror, SourceModeActive)
	if p.Mode != SourceModeActive || !p.WriteFormalInstances {
		t.Fatalf("mirror active policy = %+v", p)
	}
	if p.AllowAutoNotify || p.AllowAutoRetry || p.AllowAutoWorkflow ||
		p.AllowAutoInvestigation || p.AllowAutoTicket || p.AllowBackfill ||
		p.AllowLegacyQueries || p.AllowManualSilence {
		t.Errorf("mirror active policy allows a forbidden action: %+v", p)
	}
}

func TestDefaultSourcePolicyUnknownFailsClosed(t *testing.T) {
	p := DefaultSourcePolicy("mystery/source")
	if p.Mode != SourceModeOff || p.WriteFormalInstances {
		t.Fatalf("unknown source policy = %+v", p)
	}
	if p.AllowAutoNotify || p.AllowAutoRetry || p.AllowAutoWorkflow ||
		p.AllowAutoInvestigation || p.AllowAutoTicket || p.AllowBackfill ||
		p.AllowLegacyQueries || p.AllowManualSilence {
		t.Errorf("unknown source policy allows an action: %+v", p)
	}
}
