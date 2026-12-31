package logs

import (
	"reflect"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
)

func TestCollectorExtraArgsByProfile(t *testing.T) {
	if got := collectorExtraArgs(plugins.Profile{}); !reflect.DeepEqual(got, []string{"--feature-gates=transform.flatten.logs"}) {
		t.Fatalf("modern extra args = %#v", got)
	}
	if got := collectorExtraArgs(plugins.Profile{Legacy: true}); len(got) != 0 {
		t.Fatalf("legacy extra args = %#v, want empty", got)
	}
}
