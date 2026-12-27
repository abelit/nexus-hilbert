package k8s

import (
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/k8s"
)

func nodeVersion(labels, version string) *model.Node {
	return &model.Node{LabelsJSON: labels, KubeletVersion: version}
}

func TestDeriveClusterVersionPrefersControlPlaneNodes(t *testing.T) {
	nodes := []*model.Node{
		nodeVersion(`{"node-role.kubernetes.io/control-plane":""}`, "v1.38.0"),
		nodeVersion(`{"kubernetes.io/hostname":"w1"}`, "v1.37.1"),
		nodeVersion(`{"kubernetes.io/hostname":"w2"}`, "v1.37.1"),
		nodeVersion(`{"kubernetes.io/hostname":"w3"}`, "v1.37.1"),
	}
	if got := deriveClusterVersion(nodes); got != "v1.38.0" {
		t.Fatalf("deriveClusterVersion() = %q, want control-plane version v1.38.0", got)
	}
}

func TestDeriveClusterVersionFallsBackToDominantNodeVersion(t *testing.T) {
	nodes := []*model.Node{
		nodeVersion(`{}`, "v1.37.1"),
		nodeVersion(`{}`, "v1.37.1"),
		nodeVersion(`{}`, "v1.38.0"),
		nodeVersion(`{}`, ""),
	}
	if got := deriveClusterVersion(nodes); got != "v1.37.1" {
		t.Fatalf("deriveClusterVersion() = %q, want majority v1.37.1", got)
	}
	// During an upgrade the two versions can split evenly; keep the newer one.
	tie := []*model.Node{
		nodeVersion(`{}`, "v1.37.1"),
		nodeVersion(`{}`, "v1.38.0"),
	}
	if got := deriveClusterVersion(tie); got != "v1.38.0" {
		t.Fatalf("deriveClusterVersion(tie) = %q, want newer v1.38.0", got)
	}
	if got := deriveClusterVersion(nil); got != "" {
		t.Fatalf("deriveClusterVersion(nil) = %q, want empty", got)
	}
	if got := deriveClusterVersion([]*model.Node{nodeVersion(`not-json`, "")}); got != "" {
		t.Fatalf("deriveClusterVersion(empty) = %q, want empty", got)
	}
	// Numeric segments compare as numbers and a release beats its prerelease.
	numeric := []*model.Node{
		nodeVersion(`{}`, "v1.37.9"),
		nodeVersion(`{}`, "v1.37.10"),
	}
	if got := deriveClusterVersion(numeric); got != "v1.37.10" {
		t.Fatalf("deriveClusterVersion(numeric) = %q, want v1.37.10", got)
	}
	prerelease := []*model.Node{
		nodeVersion(`{}`, "v1.38.0-rc1"),
		nodeVersion(`{}`, "v1.38.0"),
	}
	if got := deriveClusterVersion(prerelease); got != "v1.38.0" {
		t.Fatalf("deriveClusterVersion(prerelease) = %q, want release v1.38.0", got)
	}
}

func TestDeriveClusterVersionRecognizesLegacyMasterLabel(t *testing.T) {
	nodes := []*model.Node{
		nodeVersion(`{"node-role.kubernetes.io/master":""}`, "v1.36.2"),
		nodeVersion(`{}`, "v1.37.1"),
		nodeVersion(`{}`, "v1.37.1"),
	}
	if got := deriveClusterVersion(nodes); got != "v1.36.2" {
		t.Fatalf("deriveClusterVersion() = %q, want master version v1.36.2", got)
	}
}
