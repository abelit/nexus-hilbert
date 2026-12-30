package alert

import (
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func validRuleInput(severity string) RuleInput {
	return RuleInput{
		RuleKey:   "probe",
		Name:      "Probe",
		Kind:      model.RuleKindMetricRaw,
		ScopeType: model.RuleScopeGlobal,
		JoinMode:  model.RuleJoinModeAll,
		Severity:  severity,
		Enabled:   true,
		Spec:      map[string]any{"expr": "vector(1) > 0"},
	}
}

func TestBuildRuleRowSeverityContract(t *testing.T) {
	for _, sev := range []string{"info", "warning", "important", "critical", "disaster"} {
		row, err := buildRuleRow(validRuleInput(sev), true)
		if err != nil {
			t.Fatalf("severity %q rejected: %v", sev, err)
		}
		if row.Severity != sev {
			t.Errorf("severity %q stored as %q", sev, row.Severity)
		}
	}
	for _, tc := range []struct{ in, want string }{
		{"error", "important"},
		{"high", "important"},
		{" HIGH ", "important"},
	} {
		row, err := buildRuleRow(validRuleInput(tc.in), true)
		if err != nil {
			t.Fatalf("legacy alias %q rejected: %v", tc.in, err)
		}
		if row.Severity != tc.want {
			t.Errorf("legacy alias %q stored as %q, want %q", tc.in, row.Severity, tc.want)
		}
	}
	for _, bad := range []string{"", "none", "bogus", "warn"} {
		if _, err := buildRuleRow(validRuleInput(bad), true); err == nil {
			t.Errorf("severity %q should be rejected", bad)
		}
	}
}

func TestValidateFiringSeverityContract(t *testing.T) {
	base := FiringInput{Rule: "r", ScopeType: model.RuleScopeGlobal}
	for _, sev := range []string{"info", "warning", "important", "critical", "disaster", "error", "high"} {
		in := base
		in.Severity = sev
		if err := validateFiring(in); err != nil {
			t.Errorf("validateFiring(severity=%q) = %v, want nil", sev, err)
		}
	}
	for _, bad := range []string{"", "none", "bogus"} {
		in := base
		in.Severity = bad
		if err := validateFiring(in); err == nil {
			t.Errorf("validateFiring(severity=%q) should be rejected", bad)
		}
	}
}
