package store

import (
	"context"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

func TestCleanupLegacyK8sClusterRelations(t *testing.T) {
	repo, db := newWriteRepo(t)
	ctx := context.Background()
	attr := seedAttr(t, db, "hostname")
	node := mustType(t, repo, "k8s_node", attr.ID)
	workload := mustType(t, repo, "k8s_workload", attr.ID)
	k8sCluster := mustType(t, repo, "k8s_cluster", attr.ID)
	cluster := mustType(t, repo, "cluster", attr.ID)
	rt := seedRelationType(t, db, "DEPLOYED_TO")

	save := func(parent, child model.ID) {
		t.Helper()
		if _, err := repo.SaveTypeRelation(ctx, saveSpec(parent, child, rt.ID)); err != nil {
			t.Fatalf("save relation %d -> %d: %v", parent, child, err)
		}
	}
	save(node.ID, k8sCluster.ID)
	save(workload.ID, k8sCluster.ID)
	save(node.ID, cluster.ID)
	save(workload.ID, cluster.ID)

	dry, err := CleanupLegacyK8sClusterRelations(ctx, db, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.Planned != 2 || dry.Removed != 0 {
		t.Fatalf("dry report = %+v", dry)
	}
	if row, _ := repo.TypeRelationByPair(ctx, node.ID, cluster.ID); row == nil {
		t.Fatal("dry run deleted the old node rule")
	}

	applied, err := CleanupLegacyK8sClusterRelations(ctx, db, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.Removed != 2 || applied.Planned != 2 {
		t.Fatalf("apply report = %+v", applied)
	}
	if row, _ := repo.TypeRelationByPair(ctx, node.ID, cluster.ID); row != nil {
		t.Fatalf("old node rule still exists: %+v", row)
	}
	if row, _ := repo.TypeRelationByPair(ctx, workload.ID, cluster.ID); row != nil {
		t.Fatalf("old workload rule still exists: %+v", row)
	}
	if row, _ := repo.TypeRelationByPair(ctx, node.ID, k8sCluster.ID); row == nil {
		t.Fatal("new node -> k8s_cluster rule was removed")
	}
	if row, _ := repo.TypeRelationByPair(ctx, workload.ID, k8sCluster.ID); row == nil {
		t.Fatal("new workload -> k8s_cluster rule was removed")
	}

	again, err := CleanupLegacyK8sClusterRelations(ctx, db, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if again.Removed != 0 {
		t.Fatalf("second apply report = %+v", again)
	}
}

func TestCleanupLegacyK8sClusterRelationsRequiresNewRules(t *testing.T) {
	repo, db := newWriteRepo(t)
	ctx := context.Background()
	attr := seedAttr(t, db, "hostname")
	node := mustType(t, repo, "k8s_node", attr.ID)
	mustType(t, repo, "k8s_workload", attr.ID)
	mustType(t, repo, "k8s_cluster", attr.ID)
	cluster := mustType(t, repo, "cluster", attr.ID)
	rt := seedRelationType(t, db, "DEPLOYED_TO")
	if _, err := repo.SaveTypeRelation(ctx, saveSpec(node.ID, cluster.ID, rt.ID)); err != nil {
		t.Fatalf("seed old rule: %v", err)
	}
	if _, err := CleanupLegacyK8sClusterRelations(ctx, db, false); err == nil {
		t.Fatal("cleanup succeeded without the k8s_cluster rule")
	}
	if row, _ := repo.TypeRelationByPair(ctx, node.ID, cluster.ID); row == nil {
		t.Fatal("failed cleanup mutated the old rule")
	}
}

func TestCleanupLegacyK8sClusterRelationsRemovesImportedEdgesOnly(t *testing.T) {
	repo, db := newWriteRepo(t)
	ctx := context.Background()
	attr := seedAttr(t, db, "hostname")
	node := mustType(t, repo, "k8s_node", attr.ID)
	workload := mustType(t, repo, "k8s_workload", attr.ID)
	k8sCluster := mustType(t, repo, "k8s_cluster", attr.ID)
	cluster := mustType(t, repo, "cluster", attr.ID)
	rt := seedRelationType(t, db, "DEPLOYED_TO")
	if _, err := repo.SaveTypeRelation(ctx, saveSpec(node.ID, k8sCluster.ID, rt.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveTypeRelation(ctx, saveSpec(workload.ID, k8sCluster.ID, rt.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveTypeRelation(ctx, saveSpec(node.ID, cluster.ID, rt.ID)); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&cimodel.CI{}, &cimodel.Relation{}); err != nil {
		t.Fatal(err)
	}
	nodeCI := seedCI(t, db, node.ID)
	clusterCI := seedCI(t, db, cluster.ID)
	edge := cimodel.Relation{
		FirstCIID: nodeCI, SecondCIID: clusterCI, RelationTypeID: rt.ID,
		EvidenceSource: "import",
	}
	if err := db.Create(&edge).Error; err != nil {
		t.Fatal(err)
	}
	report, err := CleanupLegacyK8sClusterRelations(ctx, db, false)
	if err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if report.Removed != 1 || report.EdgesRemoved != 1 {
		t.Fatalf("report = %+v", report)
	}
	var got cimodel.Relation
	if err := db.Unscoped().First(&got, edge.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.DeleteMarker == 0 {
		t.Fatal("legacy imported edge was not soft-deleted")
	}
	// A live non-import edge blocks rule removal. Re-add the old rule first
	// because the successful cleanup above already removed it.
	if _, err := repo.SaveTypeRelation(ctx, saveSpec(node.ID, cluster.ID, rt.ID)); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&cimodel.Relation{
		FirstCIID: nodeCI, SecondCIID: clusterCI, RelationTypeID: rt.ID,
		EvidenceSource: "manual",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := CleanupLegacyK8sClusterRelations(ctx, db, false); err == nil {
		t.Fatal("cleanup did not block on a live non-import edge")
	}
}
