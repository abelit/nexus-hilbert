package logs

import "testing"

func TestIsManagedLogsSecretRefAcceptsBothPrefixes(t *testing.T) {
	for _, ref := range []string{
		"nexus-hilbert-managed-logs-es-write-g1-abc",
		"ongrid-managed-logs-es-query-g1-abc",
	} {
		if !isManagedLogsSecretRef(ref) {
			t.Fatalf("managed ref rejected: %s", ref)
		}
	}
	if isManagedLogsSecretRef("operator-owned-ref") {
		t.Fatal("unmanaged ref accepted")
	}
}
