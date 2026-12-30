package notify

import "testing"

func TestBusinessSeveritiesOrder(t *testing.T) {
	want := []Severity{
		SeverityInfo,
		SeverityWarning,
		SeverityImportant,
		SeverityCritical,
		SeverityDisaster,
	}
	got := BusinessSeverities()
	if len(got) != len(want) {
		t.Fatalf("BusinessSeverities() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("BusinessSeverities()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	// Callers must not be able to mutate the shared order.
	got[0] = "mutated"
	if BusinessSeverities()[0] != SeverityInfo {
		t.Fatal("BusinessSeverities() exposed internal slice")
	}
}

func TestNormalizeSeverity(t *testing.T) {
	cases := []struct {
		raw  string
		want Severity
		ok   bool
	}{
		{"info", SeverityInfo, true},
		{" WARNING ", SeverityWarning, true},
		{"Important", SeverityImportant, true},
		{"critical", SeverityCritical, true},
		{"DISASTER", SeverityDisaster, true},
		{"error", SeverityImportant, true},
		{" high ", SeverityImportant, true},
		{"none", "", false},
		{"bogus", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeSeverity(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("NormalizeSeverity(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
		if IsBusinessSeverity(tc.raw) != tc.ok {
			t.Errorf("IsBusinessSeverity(%q) = %v, want %v", tc.raw, !tc.ok, tc.ok)
		}
	}
}

func TestSeverityRankAndAtLeast(t *testing.T) {
	ranks := []struct {
		raw  string
		rank int
		ok   bool
	}{
		{"info", 0, true},
		{"warning", 1, true},
		{"important", 2, true},
		{"critical", 3, true},
		{"disaster", 4, true},
		{"error", 2, true},
		{"high", 2, true},
		{"none", 0, false},
		{"bogus", 0, false},
		{"", 0, false},
	}
	for _, tc := range ranks {
		rank, ok := SeverityRank(tc.raw)
		if rank != tc.rank || ok != tc.ok {
			t.Errorf("SeverityRank(%q) = (%d, %v), want (%d, %v)", tc.raw, rank, ok, tc.rank, tc.ok)
		}
	}

	atLeast := []struct {
		actual, floor string
		want          bool
	}{
		{"disaster", "critical", true},
		{"critical", "critical", true},
		{"important", "critical", false},
		{"important", "warning", true},
		{"warning", "info", true},
		{"info", "warning", false},
		{"error", "warning", true},
		{"error", "critical", false},
		{"critical", "error", true},
		{"bogus", "warning", false},
		{"disaster", "", true},
		{"disaster", "bogus", true},
		{"none", "warning", false},
	}
	for _, tc := range atLeast {
		if got := SeverityAtLeast(tc.actual, tc.floor); got != tc.want {
			t.Errorf("SeverityAtLeast(%q, %q) = %v, want %v", tc.actual, tc.floor, got, tc.want)
		}
	}
}

func TestLegacySeverityAliases(t *testing.T) {
	aliases := LegacySeverityAliases()
	if len(aliases) != 2 {
		t.Fatalf("LegacySeverityAliases() = %v, want error/high only", aliases)
	}
	if aliases["error"] != SeverityImportant || aliases["high"] != SeverityImportant {
		t.Fatalf("LegacySeverityAliases() = %v, want error/high -> important", aliases)
	}
	aliases["error"] = SeverityInfo
	if LegacySeverityAliases()["error"] != SeverityImportant {
		t.Fatal("LegacySeverityAliases() exposed internal map")
	}
}
