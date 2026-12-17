package value

import "testing"

func TestCanonicalKeyMatchesEquivalentStoredForms(t *testing.T) {
	tests := []struct {
		name string
		vt   ValueType
		a    any
		b    any
	}{
		{"int number and text", TypeInt, 1, "1"},
		{"float number and text", TypeFloat, 1.5, "1.5"},
		{"text", TypeText, "active", "active"},
		{"date with time", TypeDate, "2026-10-16", "2026-10-16 13:45:01"},
		{"datetime RFC3339", TypeDateTime, "2026-10-16T13:45:01Z", "2026-10-16 13:45:01"},
		{"time extracts token", TypeTime, "2026-10-16 13:45:01", "13:45:01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ka, err := CanonicalKey(tt.vt, tt.a)
			if err != nil {
				t.Fatalf("CanonicalKey(%v) error = %v", tt.a, err)
			}
			kb, err := CanonicalKey(tt.vt, tt.b)
			if err != nil {
				t.Fatalf("CanonicalKey(%v) error = %v", tt.b, err)
			}
			if ka != kb {
				t.Fatalf("keys differ: %q vs %q", ka, kb)
			}
		})
	}
}

func TestCanonicalKeyRejectsUnparsableValue(t *testing.T) {
	if _, err := CanonicalKey(TypeInt, "not-a-number"); err == nil {
		t.Fatal("expected an error for an unparsable integer")
	}
}
