package store

import (
	"context"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// The topology walk's batch reads: both endpoints and both models in one query
// per direction, with deleted endpoints dropped.

func TestGraphChildrenAndParentsCarryBothModels(t *testing.T) {
	repo, _ := newRelationRepo(t, treeEdges)
	ctx := context.Background()

	children, err := repo.GraphChildren(ctx, []model.ID{1})
	if err != nil {
		t.Fatalf("GraphChildren: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("children = %+v, want 1→2 and 1→3", children)
	}
	for _, edge := range children {
		if edge.From != 1 || edge.FromTypeID != hostTypeID || edge.ToTypeID != hostTypeID {
			t.Fatalf("edge = %+v", edge)
		}
		if edge.RelationTypeID != 10 {
			t.Fatalf("relation type id = %d, want 10", edge.RelationTypeID)
		}
	}

	parents, err := repo.GraphParents(ctx, []model.ID{2})
	if err != nil {
		t.Fatalf("GraphParents: %v", err)
	}
	if len(parents) != 1 || parents[0].From != 1 || parents[0].To != 2 {
		t.Fatalf("parents = %+v, want 1→2", parents)
	}
}

func TestGraphNeighborCountsGroupsByAnchorAndFilters(t *testing.T) {
	repo, _ := newRelationRepo(t, treeEdges)
	ctx := context.Background()

	got, err := repo.GraphNeighborCounts(ctx, []model.ID{1, 2}, []model.ID{hostTypeID}, []model.ID{3}, false)
	if err != nil {
		t.Fatalf("GraphNeighborCounts: %v", err)
	}
	if got[1] != 1 || got[2] != 2 {
		t.Fatalf("counts = %+v, want 1:1 and 2:2 after excluding 3", got)
	}

	parents, err := repo.GraphNeighborCounts(ctx, []model.ID{2}, []model.ID{hostTypeID}, nil, true)
	if err != nil {
		t.Fatalf("GraphNeighborCounts parents: %v", err)
	}
	if parents[2] != 1 {
		t.Fatalf("parent counts = %+v, want 2:1", parents)
	}

	none, err := repo.GraphNeighborCounts(ctx, []model.ID{1}, []model.ID{999}, nil, false)
	if err != nil {
		t.Fatalf("GraphNeighborCounts empty types: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("counts for undeclared model = %+v, want empty", none)
	}
}
