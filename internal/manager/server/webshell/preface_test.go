package webshell

import (
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/protocol"
)

func TestSelectTargetPreface(t *testing.T) {
	cases := []struct {
		policy  string
		version string
		want    string
	}{
		{policy: "auto", version: "v0.22.5", want: protocol.TargetPrefaceLegacy},
		{policy: "auto", version: "v0.23.0", want: protocol.TargetPreface},
		{policy: "auto", version: "", want: protocol.TargetPrefaceLegacy},
		{policy: "legacy", version: "v0.23.0", want: protocol.TargetPrefaceLegacy},
		{policy: "new", version: "v0.22.5", want: protocol.TargetPreface},
		{policy: "AUTO", version: "v0.24.0", want: protocol.TargetPreface},
	}
	for _, tc := range cases {
		if got := selectTargetPreface(tc.policy, tc.version); got != tc.want {
			t.Fatalf("selectTargetPreface(%q, %q) = %q, want %q", tc.policy, tc.version, got, tc.want)
		}
	}
}
