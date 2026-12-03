package install

import "testing"

func TestWindowsServiceDisplayName(t *testing.T) {
	if serviceDisplayName != "Nexus Hilbert Edge Agent" {
		t.Fatalf("serviceDisplayName = %q, want Nexus Hilbert Edge Agent", serviceDisplayName)
	}
}
