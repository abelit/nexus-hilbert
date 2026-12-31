//go:build !edge_legacy

package plugins_test

import (
	"testing"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
)

func TestActiveProfileDefaultIsModern(t *testing.T) {
	p := plugins.ActiveProfile()
	if p.Legacy {
		t.Fatal("default build must select modern plugin profile")
	}
	if p.GOOS == "" {
		t.Fatal("GOOS must be populated")
	}
}
