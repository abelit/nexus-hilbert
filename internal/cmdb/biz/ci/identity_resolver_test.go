package ci

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type resolverProjectionFake struct {
	*projectionRepoFake
	calls      int
	gotSource  string
	gotQueries []IdentityResolveQuery
	res        []IdentityResolution
	err        error
}

func (r *resolverProjectionFake) ResolveExternalIdentities(_ context.Context, source string, queries []IdentityResolveQuery) ([]IdentityResolution, error) {
	r.calls++
	r.gotSource = source
	r.gotQueries = queries
	return r.res, r.err
}

func TestResolveExternalIdentitiesValidatesEnvelope(t *testing.T) {
	repo := &resolverProjectionFake{
		projectionRepoFake: newProjectionRepoFake(),
		res:                []IdentityResolution{{SourceID: "s1", Status: IdentityResolutionMatched}},
	}
	uc := NewUsecase(nil, nil, nil).WithProjectionRepo(repo)
	ctx := context.Background()

	got, err := uc.ResolveExternalIdentities(ctx, " vcenter ", []IdentityResolveQuery{{EntityType: " vm ", SourceID: " s1 "}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(got) != 1 || got[0].Status != IdentityResolutionMatched {
		t.Fatalf("result = %+v", got)
	}
	if repo.gotSource != "vcenter" || repo.gotQueries[0].EntityType != "vm" || repo.gotQueries[0].SourceID != "s1" {
		t.Fatalf("forwarded = %q %+v", repo.gotSource, repo.gotQueries)
	}

	if _, err := uc.ResolveExternalIdentities(ctx, "", []IdentityResolveQuery{{SourceID: "s1"}}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("missing source_system error = %v", err)
	}
	if _, err := uc.ResolveExternalIdentities(ctx, "vcenter", nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty items error = %v", err)
	}
	if _, err := uc.ResolveExternalIdentities(ctx, "vcenter", []IdentityResolveQuery{{SourceID: ""}}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty source_id error = %v", err)
	}
	tooMany := make([]IdentityResolveQuery, MaxIdentityResolveQueries+1)
	for i := range tooMany {
		tooMany[i] = IdentityResolveQuery{SourceID: "s"}
	}
	if _, err := uc.ResolveExternalIdentities(ctx, "vcenter", tooMany); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("too many items error = %v", err)
	}
}
