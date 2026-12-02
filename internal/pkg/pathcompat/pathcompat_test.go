package pathcompat

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDir(t *testing.T) {
	base := t.TempDir()
	newPath := filepath.Join(base, "new")
	legacyPath := filepath.Join(base, "legacy")

	cases := []struct {
		name       string
		newExists  bool
		oldExists  bool
		want       string
		wantLegacy bool
	}{
		{name: "new wins", newExists: true, oldExists: true, want: newPath},
		{name: "new only", newExists: true, want: newPath},
		{name: "legacy only", oldExists: true, want: legacyPath, wantLegacy: true},
		{name: "neither", want: newPath},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(newPath); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(legacyPath); err != nil {
				t.Fatal(err)
			}
			if tc.newExists {
				if err := os.MkdirAll(newPath, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if tc.oldExists {
				if err := os.MkdirAll(legacyPath, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			got, legacy := ResolveDir(newPath, legacyPath)
			if got != tc.want || legacy != tc.wantLegacy {
				t.Fatalf("ResolveDir = (%q, %v), want (%q, %v)", got, legacy, tc.want, tc.wantLegacy)
			}
		})
	}
}
