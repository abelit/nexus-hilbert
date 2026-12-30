package alert

import "testing"

func TestIncidentSourceClassification(t *testing.T) {
	cases := []struct {
		source string
		native bool
	}{
		{"", true}, // historical native rows
		{RuleSourceBuiltin, true},
		{RuleSourceLegacyBuiltin, true},
		{RuleSourcePrometheus, false},
		{"prometheus:v1:abc", false},
		{"unknown/source", false},
	}
	for _, tc := range cases {
		if got := IsNativeIncidentSource(tc.source); got != tc.native {
			t.Errorf("IsNativeIncidentSource(%q) = %v, want %v", tc.source, got, tc.native)
		}
		inc := Incident{SourceType: tc.source}
		if got := inc.IsNativeSource(); got != tc.native {
			t.Errorf("Incident(%q).IsNativeSource() = %v, want %v", tc.source, got, tc.native)
		}
	}
	if IncidentSourceNative != RuleSourceBuiltin || IncidentSourceMirror != RuleSourcePrometheus {
		t.Fatalf("source constants diverged: native=%q mirror=%q", IncidentSourceNative, IncidentSourceMirror)
	}
}
