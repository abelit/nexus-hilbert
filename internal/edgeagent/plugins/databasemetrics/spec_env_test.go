package databasemetrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
)

// TestLegacyAllowlistsMatchPinnedExporters cross-checks the legacy allowlists
// against flags reported by the pinned Go 1.20 exporter binaries. CI generates
// the fixture directory via scripts/check-legacy-plugin-flags.sh.
func TestLegacyAllowlistsMatchPinnedExporters(t *testing.T) {
	dir := strings.TrimSpace(envcompat.Get("TEST_LEGACY_EXPORTER_FLAGS_DIR"))
	if dir == "" {
		t.Skip("TEST_LEGACY_EXPORTER_FLAGS_DIR is not set")
	}
	load := func(name string) map[string]struct{} {
		body, err := os.ReadFile(filepath.Join(dir, name+".txt"))
		if err != nil {
			t.Fatalf("read %s flags: %v", name, err)
		}
		flags := map[string]struct{}{}
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				flags[line] = struct{}{}
			}
		}
		return flags
	}
	for _, tc := range []struct {
		dbType string
		file   string
	}{
		{"mysql", "mysql"},
		{"postgresql", "postgres"},
		{"redis", "redis"},
	} {
		flags := load(tc.file)
		fields := allowedExporterFields(tc.dbType, legacyProfile)
		for _, m := range []map[string]string{fields.bools, fields.strings, fields.ints, fields.lists} {
			for _, flag := range m {
				if _, ok := flags[flag]; !ok {
					t.Errorf("%s legacy allowlist flag %q is absent from pinned exporter flags", tc.dbType, flag)
				}
			}
		}
	}
	mysqlFlags := load("mysql")
	for collector := range databaseCollectorFlags("mysql", legacyProfile) {
		if _, ok := mysqlFlags["collect."+collector]; !ok {
			t.Errorf("mysql legacy collector %q is absent from pinned mysqld_exporter flags", collector)
		}
	}
}
