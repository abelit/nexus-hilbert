package store

import (
	"context"
	"errors"
	"testing"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestLinkExternalIdentityCreatesUpdatesAndConflicts(t *testing.T) {
	f := newProjectionFixture(t)
	ctx := context.Background()
	for _, id := range []model.ID{101, 102} {
		ci := cimodel.CI{Base: model.Base{ID: id}, TypeID: f.ct.ID, PropsJSON: "{}"}
		if err := f.db.Create(&ci).Error; err != nil {
			t.Fatalf("create CI %d: %v", id, err)
		}
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	in := cibiz.IdentityLinkInput{
		SourceSystem: "manager", EntityType: "topology_node", SourceID: "7", CIID: 101,
		IdentityKind: "topology_node",
	}
	first, err := f.repo.LinkExternalIdentity(ctx, in, now)
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if !first.Created || first.Updated || first.CIID != 101 || first.CanonicalKey != "manager:topology_node:7" || first.IdentityState != "active" {
		t.Fatalf("first = %+v", first)
	}
	res, err := f.repo.ResolveExternalIdentities(ctx, "manager", []cibiz.IdentityResolveQuery{{EntityType: "topology_node", SourceID: "7"}})
	if err != nil || len(res) != 1 || res[0].Status != cibiz.IdentityResolutionMatched || res[0].CIID == nil || *res[0].CIID != 101 {
		t.Fatalf("resolve = %+v, err = %v", res, err)
	}

	// Refresh the same mapping is idempotent.
	second, err := f.repo.LinkExternalIdentity(ctx, in, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("relink: %v", err)
	}
	if second.Created || !second.Updated || second.CIID != 101 {
		t.Fatalf("second = %+v", second)
	}

	// A key already mapped to another CI is a conflict, never a silent rebind.
	conflict := in
	conflict.CIID = 102
	if _, err := f.repo.LinkExternalIdentity(ctx, conflict, now); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("conflict error = %v, want ErrConflict", err)
	}
	res, err = f.repo.ResolveExternalIdentities(ctx, "manager", []cibiz.IdentityResolveQuery{{EntityType: "topology_node", SourceID: "7"}})
	if err != nil || len(res) != 1 || res[0].CIID == nil || *res[0].CIID != 101 {
		t.Fatalf("mapping changed after conflict: %+v, err = %v", res, err)
	}
}
