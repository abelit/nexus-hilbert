//go:build edge_legacy

package plugins_test

import (
	"testing"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
)

func TestActiveProfileLegacyTag(t *testing.T) {
	if !plugins.ActiveProfile().Legacy {
		t.Fatal("edge_legacy build must select legacy profile")
	}
}
