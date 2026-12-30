package main

import (
	"log/slog"
	"testing"

	managerbizingest "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
)

func TestBuildAlertIngestBindingTokenRotationRequiresCurrentToken(t *testing.T) {
	current := managerbizingest.TokenDigest("current-token")
	previous := managerbizingest.TokenDigest("previous-token")

	b := buildAlertIngestBinding(config.AlertIngestConfig{
		Token:          " current-token ",
		PreviousTokens: []string{"previous-token", " current-token ", " "},
		DomainID:       "default",
		OriginID:       "origin-a",
		Mode:           "shadow",
		ClusterUID:     "cluster-a",
		ClusterMap:     "prod=cluster-a,badentry,=empty",
	}, slog.Default())
	if !b.CurrentTokenConfigured {
		t.Fatal("current token must mark binding as enabled-eligible")
	}
	if len(b.TokenDigests) != 2 || b.TokenDigests[0] != current || b.TokenDigests[1] != previous {
		t.Fatalf("token digests = %d/%v", len(b.TokenDigests), b.TokenDigests)
	}
	if len(b.ClusterMap) != 1 || b.ClusterMap["prod"] != "cluster-a" {
		t.Fatalf("cluster map = %v", b.ClusterMap)
	}

	previousOnly := buildAlertIngestBinding(config.AlertIngestConfig{
		PreviousTokens: []string{"previous-token"},
		DomainID:       "default",
		OriginID:       "origin-a",
		Mode:           "shadow",
	}, slog.Default())
	if previousOnly.CurrentTokenConfigured {
		t.Fatal("previous token alone must not enable the binding")
	}
	if len(previousOnly.TokenDigests) != 1 || previousOnly.TokenDigests[0] != previous {
		t.Fatalf("previous-only digests = %v", previousOnly.TokenDigests)
	}
}
