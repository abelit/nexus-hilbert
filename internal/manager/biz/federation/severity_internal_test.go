package federation

import "testing"

func TestSeveritiesForFiveLevels(t *testing.T) {
	got := severitiesFor(KindExternalAlert)
	want := []string{"disaster", "critical", "important", "warning", "info"}
	if len(got) != len(want) {
		t.Fatalf("severitiesFor(external_alert) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("severitiesFor(external_alert)[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := severitiesFor(KindITSMTicket); got != nil {
		t.Fatalf("severitiesFor(itsm_ticket) = %v, want nil", got)
	}
}
